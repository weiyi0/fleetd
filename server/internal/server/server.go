// Package server is fleetd-server: agent ingest, admin API, embedded web UI and alerting.
package server

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	_ "embed"
	"encoding/base64"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/flynn/noise"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/weiyi0/fleetd/proto"
)

//go:embed schema.sql
var schema string

type Server struct {
	cfg     *Config
	db      *pgxpool.Pool
	key     noise.DHKey
	started time.Time
	limiter limiter
	mailer  mailer

	mu     sync.Mutex
	conns  map[int64]*agentConn   // connected agents by machine id
	shells map[string]*shellRelay // open web terminals by session id
}

// OpenDB connects and applies the schema.
func OpenDB(ctx context.Context, url string) (*pgxpool.Pool, error) {
	db, err := pgxpool.New(ctx, url)
	if err != nil {
		return nil, err
	}
	if _, err := db.Exec(ctx, schema); err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

func New(cfg *Config, db *pgxpool.Pool, key noise.DHKey) *Server {
	lang = cfg.Language
	return &Server{
		cfg: cfg, db: db, key: key, started: time.Now(),
		limiter: limiter{m: map[string]*failures{}},
		mailer:  mailer{cfg.SMTP},
		conns:   map[int64]*agentConn{},
		shells:  map[string]*shellRelay{},
	}
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /agent/ws", s.handleAgent)
	mux.HandleFunc("GET /agent/release/{id}", s.handleDownload)
	mux.HandleFunc("GET /agent/download/{arch}", s.handleAgentBinary)
	mux.HandleFunc("GET /install.sh", s.handleInstallScript)
	s.routes(mux)
	mux.Handle("/", webUI())
	return securityHeaders(mux)
}

// Run serves on every configured address until ctx is cancelled.
func (s *Server) Run(ctx context.Context) error {
	slog.Info("fleetd-server starting", "version", proto.Version,
		"server_key", proto.EncodeKey(s.key.Public), "listen", s.cfg.Listen)
	go s.alertLoop(ctx)
	go s.cleanupLoop(ctx)

	h := s.Handler()
	errc := make(chan error, len(s.cfg.Listen))
	var srvs []*http.Server
	for _, addr := range s.cfg.Listen {
		// No WriteTimeout: agent WebSockets are long-lived.
		srv := &http.Server{Addr: addr, Handler: h, ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 2 * time.Minute}
		srvs = append(srvs, srv)
		go func() { errc <- srv.ListenAndServe() }()
	}
	var err error
	select {
	case <-ctx.Done():
	case err = <-errc:
	}
	sctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for _, srv := range srvs {
		srv.Shutdown(sctx)
	}
	if errors.Is(err, http.ErrServerClosed) {
		err = nil
	}
	return err
}

func (s *Server) cleanupLoop(ctx context.Context) {
	t := time.NewTicker(time.Hour)
	defer t.Stop()
	for {
		// ponytail: raw metrics kept 7 days, no 5-minute rollups; charts downsample on read.
		// Add a rollup table when 90-day history is actually needed.
		for _, q := range []string{
			`DELETE FROM metrics WHERE ts < now() - interval '7 days'`,
			`DELETE FROM sessions WHERE expires_at < now()`,
			`DELETE FROM alerts WHERE resolved_at < now() - interval '90 days'`,
		} {
			if _, err := s.db.Exec(ctx, q); err != nil && ctx.Err() == nil {
				slog.Error("cleanup", "err", err)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func securityHeaders(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hd := w.Header()
		// Arco sets inline style attributes, hence 'unsafe-inline' for styles only.
		hd.Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
		hd.Set("X-Content-Type-Options", "nosniff")
		hd.Set("Referrer-Policy", "no-referrer")
		h.ServeHTTP(w, r)
	})
}

// isHTTPS reports whether the browser reached us over HTTPS, directly or via a trusted loopback proxy.
func (s *Server) isHTTPS(r *http.Request) bool {
	if host, _, _ := net.SplitHostPort(r.RemoteAddr); s.cfg.TrustLoopbackProxy && net.ParseIP(host).IsLoopback() {
		return r.Header.Get("X-Forwarded-Proto") == "https"
	}
	return r.TLS != nil
}

// clientIP returns the peer address, or the proxy-supplied one when the peer is a trusted loopback proxy.
func (s *Server) clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	if ip := net.ParseIP(host); s.cfg.TrustLoopbackProxy && ip != nil && ip.IsLoopback() {
		if v := r.Header.Get("CF-Connecting-IP"); v != "" {
			return v
		}
		if v := r.Header.Get("X-Forwarded-For"); v != "" {
			parts := strings.Split(v, ",")
			return strings.TrimSpace(parts[len(parts)-1])
		}
	}
	return host
}

func randToken() string {
	b := make([]byte, 32)
	rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

func hashToken(t string) []byte {
	h := sha256.Sum256([]byte(t))
	return h[:]
}
