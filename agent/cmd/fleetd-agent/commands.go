package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"sync"
	"time"

	"github.com/creack/pty"

	"github.com/weiyi0/fleetd/agent/internal/authz"
	"github.com/weiyi0/fleetd/proto"
)

const (
	maxRunning    = 4
	maxShells     = 4
	maxOutput     = 1 << 20
	outputChunk   = 32 << 10
	defaultTimout = 60 * time.Second
	maxTimeout    = time.Hour
)

// commander runs signed commands and terminals for one server connection.
// Everything it starts is killed when ctx (the connection) ends.
type commander struct {
	ctx     context.Context
	policy  *authz.Policy
	send    func(typ string, v any) error
	running chan struct{}

	mu     sync.Mutex
	shells map[string]*os.File // sid → pty
}

func newCommander(ctx context.Context, p *authz.Policy, send func(string, any) error) *commander {
	return &commander{ctx: ctx, policy: p, send: send, running: make(chan struct{}, maxRunning), shells: map[string]*os.File{}}
}

func (cm *commander) handle(env proto.Envelope) {
	switch env.Type {
	case proto.TypeExec:
		var s proto.Signed
		if json.Unmarshal(env.Data, &s) == nil {
			cm.exec(s)
		}
	case proto.TypeShellOpen:
		var o proto.ShellOpen
		if json.Unmarshal(env.Data, &o) == nil {
			cm.openShell(o)
		}
	case proto.TypeShellData:
		var d proto.ShellData
		if json.Unmarshal(env.Data, &d) == nil {
			if f := cm.shell(d.SID); f != nil {
				f.Write(d.Data)
			}
		}
	case proto.TypeShellResize:
		var r proto.ShellResize
		if json.Unmarshal(env.Data, &r) == nil {
			if f := cm.shell(r.SID); f != nil {
				pty.Setsize(f, &pty.Winsize{Rows: r.Rows, Cols: r.Cols})
			}
		}
	case proto.TypeShellClose:
		var c proto.ShellClose
		if json.Unmarshal(env.Data, &c) == nil {
			if f := cm.shell(c.SID); f != nil {
				f.Close() // the read loop then reaps the process
			}
		}
	}
}

// unverifiedID is only used to address a rejection back to the sender.
func unverifiedID(payload []byte) string {
	var c struct{ ID string }
	json.Unmarshal(payload, &c)
	return c.ID
}

func (cm *commander) exec(s proto.Signed) {
	c, argv, err := cm.policy.Authorize(s, proto.KindExec, time.Now())
	if err != nil {
		id := unverifiedID(s.Payload)
		slog.Warn("command rejected", "id", id, "err", err)
		cm.send(proto.TypeExecDone, proto.ExecDone{ID: id, ExitCode: -1, Error: "rejected: " + err.Error()})
		return
	}
	select {
	case cm.running <- struct{}{}:
	default:
		cm.send(proto.TypeExecDone, proto.ExecDone{ID: c.ID, ExitCode: -1, Error: "too many commands running"})
		return
	}
	// Audit trail on the machine itself (journald), out of reach of a compromised server.
	slog.Info("exec", "id", c.ID, "signer", proto.Fingerprint(s.Signer), "argv", argv)
	go func() {
		defer func() { <-cm.running }()
		cm.send(proto.TypeExecDone, cm.run(c, argv))
	}()
}

func (cm *commander) run(c proto.Command, argv []string) proto.ExecDone {
	timeout := defaultTimout
	if c.Timeout > 0 {
		timeout = min(time.Duration(c.Timeout)*time.Second, maxTimeout)
	}
	ctx, cancel := context.WithTimeout(cm.ctx, timeout)
	defer cancel()
	start := time.Now()
	out := &outputWriter{id: c.ID, send: cm.send}
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Stdout, cmd.Stderr = out, out // same writer: exec serializes writes
	cmd.WaitDelay = 5 * time.Second
	err := cmd.Run()
	out.flush()

	done := proto.ExecDone{ID: c.ID, Truncated: out.truncated, DurationMS: time.Since(start).Milliseconds()}
	var exitErr *exec.ExitError
	switch {
	case ctx.Err() == context.DeadlineExceeded:
		done.ExitCode, done.Error = -1, fmt.Sprintf("timed out after %s", timeout)
	case errors.As(err, &exitErr):
		done.ExitCode = exitErr.ExitCode()
	case err != nil:
		done.ExitCode, done.Error = -1, err.Error()
	}
	slog.Info("exec done", "id", c.ID, "exit", done.ExitCode, "err", done.Error)
	return done
}

// outputWriter streams combined output in chunks, keeping at most maxOutput bytes.
type outputWriter struct {
	id        string
	send      func(string, any) error
	buf       []byte
	total     int
	truncated bool
}

func (w *outputWriter) Write(p []byte) (int, error) {
	n := len(p)
	if keep := maxOutput - w.total; len(p) > keep {
		p, w.truncated = p[:max(keep, 0)], true
	}
	w.total += len(p)
	w.buf = append(w.buf, p...)
	for len(w.buf) >= outputChunk {
		w.send(proto.TypeExecOutput, proto.ExecOutput{ID: w.id, Data: w.buf[:outputChunk]})
		w.buf = w.buf[outputChunk:]
	}
	return n, nil
}

func (w *outputWriter) flush() {
	if len(w.buf) > 0 {
		w.send(proto.TypeExecOutput, proto.ExecOutput{ID: w.id, Data: w.buf})
		w.buf = nil
	}
}

func (cm *commander) shell(sid string) *os.File {
	cm.mu.Lock()
	defer cm.mu.Unlock()
	return cm.shells[sid]
}

func (cm *commander) openShell(o proto.ShellOpen) {
	c, _, err := cm.policy.Authorize(o.Signed, proto.KindShell, time.Now())
	if err != nil {
		id := unverifiedID(o.Signed.Payload)
		slog.Warn("terminal rejected", "id", id, "err", err)
		cm.send(proto.TypeShellClose, proto.ShellClose{SID: id, Reason: "rejected: " + err.Error()})
		return
	}
	cm.mu.Lock()
	full := len(cm.shells) >= maxShells
	cm.mu.Unlock()
	if full {
		cm.send(proto.TypeShellClose, proto.ShellClose{SID: c.ID, Reason: "too many terminals open"})
		return
	}

	home := os.Getenv("HOME")
	if home == "" {
		home = "/root"
	}
	cmd := exec.CommandContext(cm.ctx, loginShell(), "-l")
	cmd.Dir = home
	cmd.Env = append(os.Environ(), "TERM=xterm-256color", "HOME="+home)
	size := &pty.Winsize{Rows: o.Rows, Cols: o.Cols}
	if size.Rows == 0 || size.Cols == 0 {
		size.Rows, size.Cols = 24, 80
	}
	f, err := pty.StartWithSize(cmd, size)
	if err != nil {
		cm.send(proto.TypeShellClose, proto.ShellClose{SID: c.ID, Reason: err.Error()})
		return
	}
	cm.mu.Lock()
	cm.shells[c.ID] = f
	cm.mu.Unlock()
	slog.Info("terminal opened", "id", c.ID, "signer", proto.Fingerprint(o.Signed.Signer))

	go func() {
		<-cm.ctx.Done() // connection gone: unblock the read below
		f.Close()
	}()
	go func() {
		buf := make([]byte, 16<<10)
		for {
			n, err := f.Read(buf)
			if n > 0 {
				cm.send(proto.TypeShellData, proto.ShellData{SID: c.ID, Data: append([]byte(nil), buf[:n]...)})
			}
			if err != nil {
				break
			}
		}
		f.Close()
		cmd.Process.Kill()
		cmd.Wait()
		cm.mu.Lock()
		delete(cm.shells, c.ID)
		cm.mu.Unlock()
		slog.Info("terminal closed", "id", c.ID)
		cm.send(proto.TypeShellClose, proto.ShellClose{SID: c.ID, Reason: "exited"})
	}()
}

func loginShell() string {
	for _, p := range []string{"/bin/bash", "/bin/sh"} {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return "sh"
}
