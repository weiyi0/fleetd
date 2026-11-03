package authz

import (
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/weiyi0/fleetd/proto"
)

var now = time.Unix(1_800_000_000, 0)

func sign(priv ed25519.PrivateKey, c any) proto.Signed {
	b, _ := json.Marshal(c)
	return proto.Signed{Payload: b, Sig: ed25519.Sign(priv, b), Signer: priv.Public().(ed25519.PublicKey)}
}

func cmd(mod func(*proto.Command)) proto.Command {
	c := proto.Command{
		V: 1, ID: "0123456789abcdef0123", Kind: proto.KindExec, Targets: []string{"other", "self"},
		Argv: []string{"uptime"}, IssuedAt: now.Unix(), ExpiresAt: now.Add(5 * time.Minute).Unix(),
	}
	if mod != nil {
		mod(&c)
	}
	return c
}

func TestAuthorize(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(nil)
	_, stranger, _ := ed25519.GenerateKey(nil)
	policy := func(level string) *Policy {
		seen, _ := OpenSeen("")
		return &Policy{Level: level, Self: "self", Signers: [][]byte{pub}, Seen: seen,
			Allowlist: map[string][]string{"restart-3xui": {"docker", "restart", "3xui_app"}}}
	}

	cases := []struct {
		name   string
		level  string
		kind   string
		signed proto.Signed
		want   string // error substring; "" = allowed
	}{
		{"full exec", LevelFull, proto.KindExec, sign(priv, cmd(nil)), ""},
		{"monitor refuses everything", LevelMonitor, proto.KindExec, sign(priv, cmd(nil)), "permission: monitor"},
		{"empty level means monitor", "", proto.KindExec, sign(priv, cmd(nil)), "permission: monitor"},
		{"untrusted signer", LevelFull, proto.KindExec, sign(stranger, cmd(nil)), "trusted_signers"},
		{"wrong target", LevelFull, proto.KindExec, sign(priv, cmd(func(c *proto.Command) { c.Targets = []string{"other"} })), "not addressed"},
		{"expired", LevelFull, proto.KindExec, sign(priv, cmd(func(c *proto.Command) { c.ExpiresAt = now.Add(-3 * time.Minute).Unix() })), "expired"},
		{"within clock skew", LevelFull, proto.KindExec, sign(priv, cmd(func(c *proto.Command) { c.ExpiresAt = now.Add(-time.Minute).Unix() })), ""},
		{"future", LevelFull, proto.KindExec, sign(priv, cmd(func(c *proto.Command) { c.IssuedAt = now.Add(5 * time.Minute).Unix() })), "future"},
		{"validity too long", LevelFull, proto.KindExec, sign(priv, cmd(func(c *proto.Command) { c.ExpiresAt = now.Add(time.Hour).Unix() })), "too long"},
		{"kind mismatch", LevelFull, proto.KindShell, sign(priv, cmd(nil)), "kind"},
		{"short id", LevelFull, proto.KindExec, sign(priv, cmd(func(c *proto.Command) { c.ID = "1" })), "too short"},
		{"bad version", LevelFull, proto.KindExec, sign(priv, cmd(func(c *proto.Command) { c.V = 2 })), "version"},
		{"empty argv", LevelFull, proto.KindExec, sign(priv, cmd(func(c *proto.Command) { c.Argv = nil })), "empty"},
		{"allowlist refuses argv", LevelAllowlist, proto.KindExec, sign(priv, cmd(nil)), "require permission: full"},
		{"allowlist action", LevelAllowlist, proto.KindExec, sign(priv, cmd(func(c *proto.Command) { c.Argv, c.Action = nil, "restart-3xui" })), ""},
		{"unknown action", LevelAllowlist, proto.KindExec, sign(priv, cmd(func(c *proto.Command) { c.Argv, c.Action = nil, "rm-rf" })), "not in this machine's allowlist"},
		{"action plus argv", LevelFull, proto.KindExec, sign(priv, cmd(func(c *proto.Command) { c.Action = "restart-3xui" })), "both"},
		{"shell needs full", LevelAllowlist, proto.KindShell, sign(priv, cmd(func(c *proto.Command) { c.Kind, c.Argv = proto.KindShell, nil })), "requires permission: full"},
		{"shell", LevelFull, proto.KindShell, sign(priv, cmd(func(c *proto.Command) { c.Kind, c.Argv = proto.KindShell, nil })), ""},
		{"unknown field", LevelFull, proto.KindExec, sign(priv, map[string]any{"v": 1, "id": "0123456789abcdef0123", "kind": "exec",
			"targets": []string{"self"}, "argv": []string{"id"}, "issued_at": now.Unix(), "expires_at": now.Unix() + 60, "shell": true}), "bad payload"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, _, err := policy(c.level).Authorize(c.signed, c.kind, now)
			if c.want == "" && err != nil || c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)) {
				t.Fatalf("err = %v, want %q", err, c.want)
			}
		})
	}

	t.Run("tampered payload", func(t *testing.T) {
		s := sign(priv, cmd(nil))
		s.Payload = []byte(strings.Replace(string(s.Payload), "uptime", "reboot", 1))
		if _, _, err := policy(LevelFull).Authorize(s, proto.KindExec, now); err == nil || !strings.Contains(err.Error(), "signature") {
			t.Fatal(err)
		}
	})

	t.Run("allowlist argv comes from config", func(t *testing.T) {
		_, argv, err := policy(LevelAllowlist).Authorize(sign(priv, cmd(func(c *proto.Command) { c.Argv, c.Action = nil, "restart-3xui" })), proto.KindExec, now)
		if err != nil || strings.Join(argv, " ") != "docker restart 3xui_app" {
			t.Fatal(argv, err)
		}
	})
}

func TestReplaySurvivesRestart(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(nil)
	path := filepath.Join(t.TempDir(), "seen.json")
	open := func() *Policy {
		seen, err := OpenSeen(path)
		if err != nil {
			t.Fatal(err)
		}
		return &Policy{Level: LevelFull, Self: "self", Signers: [][]byte{pub}, Seen: seen}
	}
	s := sign(priv, cmd(nil))
	if _, _, err := open().Authorize(s, proto.KindExec, now); err != nil {
		t.Fatal(err)
	}
	p := open() // agent restarted
	if _, _, err := p.Authorize(s, proto.KindExec, now); !errors.Is(err, ErrReplay) {
		t.Fatalf("replay after restart: %v", err)
	}
	// A rejected command must not burn its id.
	fresh := sign(priv, cmd(func(c *proto.Command) { c.ID = "ffffffffffffffffffff" }))
	p.Level = LevelMonitor
	p.Authorize(fresh, proto.KindExec, now)
	p.Level = LevelFull
	if _, _, err := p.Authorize(fresh, proto.KindExec, now); err != nil {
		t.Fatalf("id burned by rejection: %v", err)
	}
	// Expired ids are pruned.
	p.Seen.Add("other-id-00000000", now, now.Add(time.Hour))
	if _, ok := p.Seen.m["0123456789abcdef0123"]; ok {
		t.Fatal("expired id not pruned")
	}
}
