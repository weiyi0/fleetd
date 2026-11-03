package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"
	"unicode"

	"github.com/coder/websocket"
	"github.com/jackc/pgx/v5"

	"github.com/weiyi0/fleetd/proto"
)

type agentConn struct {
	cancel context.CancelFunc
	conn   *proto.Conn
}

type admitted struct {
	id       int64
	name     string
	remoteIP string
}

func (s *Server) handleAgent(w http.ResponseWriter, r *http.Request) {
	ws, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	ip := s.clientIP(r)
	var m admitted
	hctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	c, _, err := proto.Accept(hctx, ws, s.key, func(peer []byte, h proto.Hello) proto.Welcome {
		var wl proto.Welcome
		m, wl = s.admit(hctx, peer, h, ip)
		if wl.Status != proto.StatusApproved {
			slog.Info("agent not admitted", "fingerprint", proto.Fingerprint(peer), "ip", ip, "status", wl.Status, "msg", wl.Message)
		}
		return wl
	})
	cancel()
	if err != nil {
		slog.Debug("agent handshake failed", "ip", ip, "err", err)
		return
	}
	if c == nil {
		return
	}
	defer c.Close()

	ctx, stop := context.WithCancel(r.Context())
	defer stop()
	me := &agentConn{stop, c}
	s.mu.Lock()
	if old := s.conns[m.id]; old != nil {
		old.cancel() // a newer connection from the same machine wins
	}
	s.conns[m.id] = me
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		if s.conns[m.id] == me {
			delete(s.conns, m.id)
		}
		s.mu.Unlock()
	}()

	if m.remoteIP != ip {
		if _, err := s.db.Exec(ctx, `UPDATE machines SET remote_ip = $2 WHERE id = $1`, m.id, ip); err != nil {
			slog.Error("update remote ip", "err", err)
		}
		if m.remoteIP != "" {
			s.event(ctx, m.id, m.name, "ip_change", fmt.Sprintf(tr("Connection IP changed from %s to %s"), m.remoteIP, ip))
		}
	}
	slog.Info("agent connected", "machine", m.name, "id", m.id, "ip", ip)

	go func() {
		t := time.NewTicker(proto.PingEvery)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				if c.Send(ctx, proto.TypePing, nil) != nil {
					stop()
					return
				}
			}
		}
	}()

	err = s.agentLoop(ctx, c, m)
	s.agentGone(m.id)
	slog.Info("agent disconnected", "machine", m.name, "id", m.id, "err", err)
}

// maxPending caps unapproved machines: anyone who can reach the server can knock.
const maxPending = 50

// admit decides whether an authenticated agent key may connect. Unknown keys are
// added as pending; nothing they send is accepted until an admin approves them.
func (s *Server) admit(ctx context.Context, peer []byte, h proto.Hello, ip string) (admitted, proto.Welcome) {
	var m admitted
	var approved bool
	err := s.db.QueryRow(ctx, `SELECT id, name, approved, remote_ip FROM machines WHERE pubkey = $1`, peer).
		Scan(&m.id, &m.name, &approved, &m.remoteIP)
	switch {
	case err == nil && approved:
		return m, proto.Welcome{Status: proto.StatusApproved}
	case err == nil:
		return m, proto.Welcome{Status: proto.StatusPending}
	case !errors.Is(err, pgx.ErrNoRows):
		slog.Error("admit", "err", err)
		return m, proto.Welcome{Status: proto.StatusRejected, Message: "server error"}
	}

	var blocked, pending int
	if err := s.db.QueryRow(ctx, `SELECT (SELECT count(*) FROM blocked_keys WHERE pubkey = $1),
		(SELECT count(*) FROM machines WHERE NOT approved)`, peer).Scan(&blocked, &pending); err != nil {
		slog.Error("admit", "err", err)
		return m, proto.Welcome{Status: proto.StatusRejected, Message: "server error"}
	}
	switch {
	case blocked > 0:
		return m, proto.Welcome{Status: proto.StatusRejected, Message: "rejected by the admin"}
	case pending >= maxPending:
		return m, proto.Welcome{Status: proto.StatusRejected, Message: "too many machines waiting for approval"}
	}
	err = s.db.QueryRow(ctx, `INSERT INTO machines (pubkey, name, remote_ip) VALUES ($1, $2, $3)
		ON CONFLICT (pubkey) DO UPDATE SET pubkey = EXCLUDED.pubkey RETURNING id`,
		peer, sanitizeName(h.Hostname), ip).Scan(&m.id)
	if err != nil {
		slog.Error("register", "err", err)
		return m, proto.Welcome{Status: proto.StatusRejected, Message: "server error"}
	}
	m.remoteIP = ip
	slog.Info("new agent registered, waiting for approval", "id", m.id, "fingerprint", proto.Fingerprint(peer), "ip", ip)
	return m, proto.Welcome{Status: proto.StatusPending}
}

func (s *Server) agentLoop(ctx context.Context, c *proto.Conn, m admitted) error {
	id := m.id
	for {
		rctx, cancel := context.WithTimeout(ctx, proto.RecvTimeout)
		env, err := c.Recv(rctx)
		cancel()
		if err != nil {
			return err
		}
		switch env.Type {
		case proto.TypeInfo:
			var info proto.HostInfo
			if err := json.Unmarshal(env.Data, &info); err != nil {
				return err
			}
			b, _ := json.Marshal(info)
			if _, err := s.db.Exec(ctx, `UPDATE machines SET info = $2 WHERE id = $1`, id, b); err != nil {
				return err
			}
		case proto.TypeReport:
			var rep proto.Report
			if err := json.Unmarshal(env.Data, &rep); err != nil {
				return err
			}
			if err := s.storeReport(ctx, id, rep); err != nil {
				return err
			}
		case proto.TypeExecOutput:
			var o proto.ExecOutput
			if err := json.Unmarshal(env.Data, &o); err != nil {
				return err
			}
			if _, err := s.db.Exec(ctx, `UPDATE commands SET output = output || $3
				WHERE id = $1 AND machine_id = $2 AND finished_at IS NULL AND length(output) < $4`,
				o.ID, id, o.Data, maxStoredOutput); err != nil {
				return err
			}
		case proto.TypeExecDone:
			var d proto.ExecDone
			if err := json.Unmarshal(env.Data, &d); err != nil {
				return err
			}
			s.finishCommand(ctx, d.ID, id, d)
		case proto.TypeShellData, proto.TypeShellClose:
			s.handleAgentShell(ctx, id, env)
		case proto.TypeUpdateResult:
			var res proto.UpdateResult
			if err := json.Unmarshal(env.Data, &res); err != nil {
				return err
			}
			if res.Error != "" {
				s.event(ctx, id, m.name, "update", fmt.Sprintf(tr("Agent update to %s failed: %s"), res.Version, res.Error))
			} else {
				s.event(ctx, id, m.name, "update", fmt.Sprintf(tr("Agent installed %s and is restarting"), res.Version))
			}
		}
	}
}

var errGone = errors.New("machine deleted or no longer approved")

func (s *Server) storeReport(ctx context.Context, id int64, rep proto.Report) error {
	var slow []byte // nil → SQL NULL → keep the previous value
	if rep.Slow != nil {
		slow, _ = json.Marshal(rep.Slow)
		rep.Slow = nil
	}
	b, _ := json.Marshal(rep)
	tag, err := s.db.Exec(ctx, `UPDATE machines SET last_seen = now(), report = $2, slow = COALESCE($3, slow)
		WHERE id = $1 AND approved`, id, b, slow)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return errGone
	}
	var mem, rx, tx float64
	if rep.MemTotal > 0 && rep.MemAvailable <= rep.MemTotal {
		mem = 100 * float64(rep.MemTotal-rep.MemAvailable) / float64(rep.MemTotal)
	}
	for _, n := range rep.Net {
		if n.Name == rep.DefaultIface {
			rx, tx = n.RxRate, n.TxRate
		}
	}
	_, err = s.db.Exec(ctx, `INSERT INTO metrics (machine_id, ts, cpu, mem, load1, rx, tx)
		VALUES ($1, now(), $2, $3, $4, $5, $6) ON CONFLICT DO NOTHING`, id, rep.CPU, mem, rep.Load[0], rx, tx)
	return err
}

// sendTo delivers an envelope to a connected agent.
func (s *Server) sendTo(ctx context.Context, id int64, typ string, v any) error {
	s.mu.Lock()
	c := s.conns[id]
	s.mu.Unlock()
	if c == nil {
		return errOffline
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	return c.conn.Send(ctx, typ, v)
}

var errOffline = errors.New("agent not connected")

// kick disconnects a machine's agent, if connected.
func (s *Server) kick(id int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if c := s.conns[id]; c != nil {
		c.cancel()
	}
}

// sanitizeName makes an agent-supplied hostname safe for the UI and mail headers.
func sanitizeName(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, strings.TrimSpace(s))
	if r := []rune(s); len(r) > 64 {
		s = string(r[:64])
	}
	if s == "" {
		s = "unnamed"
	}
	return s
}
