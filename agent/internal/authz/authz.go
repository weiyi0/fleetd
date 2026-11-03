// Package authz decides whether a signed command may run on this machine.
// Everything here is local policy: the server cannot change it.
package authz

import (
	"bytes"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/weiyi0/fleetd/proto"
)

const (
	LevelMonitor   = "monitor"   // no commands at all (default)
	LevelAllowlist = "allowlist" // only named actions from the agent config
	LevelFull      = "full"      // any command, and the web terminal

	clockSkew   = 2 * time.Minute
	maxValidity = 10 * time.Minute
)

type Policy struct {
	Level     string
	Allowlist map[string][]string // action name → argv
	Signers   [][]byte            // trusted Ed25519 public keys
	Self      string              // this agent's fingerprint
	Seen      *Seen
}

// Authorize verifies s for the given kind and returns the parsed command and, for exec, the argv to run.
func (p *Policy) Authorize(s proto.Signed, kind string, now time.Time) (proto.Command, []string, error) {
	var c proto.Command
	if p.Level != LevelAllowlist && p.Level != LevelFull {
		return c, nil, errors.New("commands are disabled on this machine (permission: monitor)")
	}
	if !slices.ContainsFunc(p.Signers, func(k []byte) bool { return bytes.Equal(k, s.Signer) }) {
		return c, nil, errors.New("signer is not in trusted_signers")
	}
	if len(s.Signer) != ed25519.PublicKeySize || !ed25519.Verify(s.Signer, s.Payload, s.Sig) {
		return c, nil, errors.New("bad signature")
	}
	dec := json.NewDecoder(bytes.NewReader(s.Payload))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&c); err != nil {
		return c, nil, fmt.Errorf("bad payload: %w", err)
	}
	switch {
	case c.V != 1:
		return c, nil, fmt.Errorf("unsupported command version %d", c.V)
	case c.Kind != kind:
		return c, nil, fmt.Errorf("command kind %q, expected %q", c.Kind, kind)
	case len(c.ID) < 16:
		return c, nil, errors.New("command id too short")
	case !slices.Contains(c.Targets, p.Self):
		return c, nil, errors.New("command is not addressed to this machine")
	case time.Unix(c.IssuedAt, 0).After(now.Add(clockSkew)):
		return c, nil, errors.New("command issued in the future (check clocks)")
	case now.After(time.Unix(c.ExpiresAt, 0).Add(clockSkew)):
		return c, nil, errors.New("command expired")
	case time.Duration(c.ExpiresAt-c.IssuedAt)*time.Second > maxValidity:
		return c, nil, errors.New("command validity too long")
	}

	var argv []string
	switch {
	case kind == proto.KindShell:
		if p.Level != LevelFull {
			return c, nil, errors.New("terminal requires permission: full")
		}
	case c.Action != "" && len(c.Argv) > 0:
		return c, nil, errors.New("command has both action and argv")
	case c.Action != "":
		if argv = p.Allowlist[c.Action]; len(argv) == 0 {
			return c, nil, fmt.Errorf("action %q is not in this machine's allowlist", c.Action)
		}
	case p.Level != LevelFull:
		return c, nil, errors.New("arbitrary commands require permission: full")
	case len(c.Argv) == 0:
		return c, nil, errors.New("empty command")
	default:
		argv = c.Argv
	}

	// Last, so a rejected command does not burn its id.
	if err := p.Seen.Add(c.ID, time.Unix(c.ExpiresAt, 0).Add(clockSkew), now); err != nil {
		return c, nil, err
	}
	return c, argv, nil
}

// Seen remembers used command ids until they expire, persisted so a restart cannot reopen a replay window.
type Seen struct {
	mu   sync.Mutex
	path string // "" = memory only
	m    map[string]int64
}

var ErrReplay = errors.New("command already used (replay)")

func OpenSeen(path string) (*Seen, error) {
	s := &Seen{path: path, m: map[string]int64{}}
	if path == "" {
		return s, nil
	}
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(b, &s.m); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return s, nil
}

func (s *Seen) Add(id string, until, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for k, exp := range s.m {
		if exp < now.Unix() {
			delete(s.m, k)
		}
	}
	if _, ok := s.m[id]; ok {
		return ErrReplay
	}
	s.m[id] = until.Unix()
	if s.path == "" {
		return nil
	}
	// Fail closed: if the id cannot be persisted, the command does not run (it stays blocked in memory).
	b, _ := json.Marshal(s.m)
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}
