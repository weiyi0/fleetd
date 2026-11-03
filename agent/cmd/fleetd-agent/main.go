// fleetd-agent runs on every managed machine: it connects out to fleetd-server
// and reports metrics. It never opens a listening port.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/flynn/noise"
	"go.yaml.in/yaml/v3"

	"github.com/weiyi0/fleetd/agent/internal/authz"
	"github.com/weiyi0/fleetd/agent/internal/collect"
	"github.com/weiyi0/fleetd/proto"
)

type config struct {
	ServerURL  string `yaml:"server_url"` // wss://<domain>/agent/ws, or ws://<private-ip>:8480/agent/ws
	ServerKey  string `yaml:"server_key"` // server public key, base64 (pinned)
	KeyFile    string `yaml:"key_file"`
	ReleaseKey string `yaml:"release_key"` // Ed25519 public key of fleetd-release; empty disables remote updates

	// What signed commands may do here. The server cannot change any of this.
	Permission     string              `yaml:"permission"`      // monitor (default) | allowlist | full
	Allowlist      map[string][]string `yaml:"allowlist"`       // action name → argv, e.g. restart-3xui: [docker, restart, 3xui_app]
	TrustedSigners []string            `yaml:"trusted_signers"` // admin public keys from the admin page, Settings
	StateDir       string              `yaml:"state_dir"`       // replay protection state
}

const (
	reportEvery  = 10 * time.Second
	slowEvery    = 6 // reports, i.e. ~60 s
	infoEvery    = time.Hour
	pendingRetry = time.Minute
)

func main() {
	cfgPath := flag.String("config", "/etc/fleetd/agent.yaml", "config file")
	flag.Usage = func() {
		fmt.Fprintf(os.Stderr, "usage: fleetd-agent [-config file] [run|fingerprint|version]\n")
		flag.PrintDefaults()
	}
	flag.Parse()

	if flag.Arg(0) == "version" {
		fmt.Println(proto.Version)
		return
	}
	cfg, err := loadConfig(*cfgPath)
	if err != nil {
		fatal(err)
	}
	key, err := proto.LoadOrCreateKey(cfg.KeyFile)
	if err != nil {
		fatal(fmt.Errorf("agent key: %w", err))
	}
	switch flag.Arg(0) {
	case "fingerprint":
		fmt.Println(proto.Fingerprint(key.Public))
	case "", "run":
		policy, err := newPolicy(cfg, key.Public)
		if err != nil {
			fatal(err)
		}
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		run(ctx, cfg, key, policy)
	default:
		flag.Usage()
		os.Exit(2)
	}
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, "fleetd-agent:", err)
	os.Exit(1)
}

func loadConfig(path string) (config, error) {
	cfg := config{KeyFile: "/etc/fleetd/agent.key", Permission: authz.LevelMonitor, StateDir: "/var/lib/fleetd"}
	raw, err := os.ReadFile(path)
	if err != nil {
		return cfg, err
	}
	if err := yaml.Unmarshal(raw, &cfg); err != nil {
		return cfg, fmt.Errorf("%s: %w", path, err)
	}
	if cfg.ServerURL == "" || cfg.ServerKey == "" {
		return cfg, fmt.Errorf("%s: server_url and server_key are required", path)
	}
	if _, err := proto.DecodeKey(cfg.ServerKey); err != nil {
		return cfg, fmt.Errorf("%s: server_key: %w", path, err)
	}
	switch cfg.Permission {
	case authz.LevelMonitor, authz.LevelAllowlist, authz.LevelFull:
	default:
		return cfg, fmt.Errorf("%s: permission must be monitor, allowlist or full", path)
	}
	return cfg, nil
}

func newPolicy(cfg config, pub []byte) (*authz.Policy, error) {
	p := &authz.Policy{Level: cfg.Permission, Allowlist: cfg.Allowlist, Self: proto.Fingerprint(pub)}
	for _, k := range cfg.TrustedSigners {
		b, err := proto.DecodeKey(k) // Ed25519 public keys are 32 bytes too
		if err != nil {
			return nil, fmt.Errorf("trusted_signers: %w", err)
		}
		p.Signers = append(p.Signers, b)
	}
	seen, err := authz.OpenSeen(filepath.Join(cfg.StateDir, "seen.json"))
	p.Seen = seen
	return p, err
}

var errPending = errors.New("waiting for approval")

func run(ctx context.Context, cfg config, key noise.DHKey, policy *authz.Policy) {
	serverPub, _ := proto.DecodeKey(cfg.ServerKey)
	fp := proto.Fingerprint(key.Public)
	slog.Info("starting", "version", proto.Version, "fingerprint", fp, "server", cfg.ServerURL,
		"permission", policy.Level, "trusted_signers", len(policy.Signers))

	var col collect.Collector
	backoff := time.Second
	for {
		start := time.Now()
		err := session(ctx, cfg, key, serverPub, &col, policy)
		if ctx.Err() != nil {
			return
		}
		wait := backoff
		switch {
		case errors.Is(err, errPending):
			slog.Warn("not approved yet, approve this fingerprint in the admin page", "fingerprint", fp)
			wait = pendingRetry
		default:
			slog.Error("disconnected", "err", err)
			if time.Since(start) > time.Minute {
				backoff = time.Second
			}
			wait = backoff + rand.N(backoff/2+1)
			backoff = min(backoff*2, time.Minute)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}

func session(ctx context.Context, cfg config, key noise.DHKey, serverPub []byte, col *collect.Collector, policy *authz.Policy) error {
	host, _ := os.Hostname()
	dctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	c, w, err := proto.Dial(dctx, cfg.ServerURL, key, serverPub,
		proto.Hello{Version: proto.Version, Hostname: host})
	cancel()
	if err != nil {
		return err
	}
	switch w.Status {
	case proto.StatusApproved:
	case proto.StatusPending:
		return errPending
	default:
		return fmt.Errorf("rejected by server: %s %s", w.Status, w.Message)
	}
	defer c.Close()
	slog.Info("connected")

	ctx, stop := context.WithCancelCause(ctx)
	defer stop(nil)
	send := func(typ string, v any) error {
		sctx, scancel := context.WithTimeout(ctx, 10*time.Second)
		defer scancel()
		return c.Send(sctx, typ, v)
	}
	cm := newCommander(ctx, policy, send)
	go func() {
		// A silent link times out and triggers a reconnect.
		for {
			rctx, rcancel := context.WithTimeout(ctx, proto.RecvTimeout)
			env, err := c.Recv(rctx)
			rcancel()
			if err != nil {
				stop(err)
				return
			}
			if env.Type == proto.TypeUpdate {
				handleUpdate(ctx, cfg, env.Data, send, c)
			} else {
				cm.handle(env)
			}
		}
	}()
	if err := send(proto.TypeInfo, collect.Info()); err != nil {
		return err
	}
	tick := time.NewTicker(reportEvery)
	defer tick.Stop()
	lastInfo := time.Now()
	for n := 0; ; n++ {
		if time.Since(lastInfo) > infoEvery {
			if err := send(proto.TypeInfo, collect.Info()); err != nil {
				return err
			}
			lastInfo = time.Now()
		}
		if err := send(proto.TypeReport, col.Report(ctx, n%slowEvery == 0)); err != nil {
			return err
		}
		select {
		case <-ctx.Done():
			return context.Cause(ctx)
		case <-tick.C:
		}
	}
}
