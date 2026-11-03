package server

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/coder/websocket"

	"github.com/weiyi0/fleetd/proto"
)

const maxStoredOutput = 1 << 20

// parseSigned checks what the server can check: a well-formed command with a valid signature.
// This only gives early, readable errors; every agent verifies again against its own trusted_signers.
func parseSigned(s proto.Signed, kind string) (proto.Command, error) {
	var c proto.Command
	if len(s.Signer) != ed25519.PublicKeySize || !ed25519.Verify(s.Signer, s.Payload, s.Sig) {
		return c, errors.New(tr("Invalid signature"))
	}
	if err := json.Unmarshal(s.Payload, &c); err != nil || c.Kind != kind || c.ID == "" {
		return c, errors.New(tr("Malformed command"))
	}
	return c, nil
}

func summarize(c proto.Command) string {
	switch {
	case c.Kind == proto.KindShell:
		return tr("Terminal")
	case c.Action != "":
		return tr("Action ") + c.Action
	case len(c.Argv) == 3 && c.Argv[0] == "sh" && c.Argv[1] == "-c":
		return c.Argv[2]
	}
	return strings.Join(c.Argv, " ")
}

// machinesByFingerprint maps the targets of a command to approved machine ids.
func (s *Server) machinesByFingerprint(ctx context.Context, fps []string) (map[string]int64, error) {
	rows, err := s.db.Query(ctx, `SELECT id, pubkey FROM machines WHERE approved`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	want := map[string]bool{}
	for _, fp := range fps {
		want[fp] = true
	}
	out := map[string]int64{}
	for rows.Next() {
		var id int64
		var pub []byte
		if err := rows.Scan(&id, &pub); err != nil {
			return nil, err
		}
		if fp := proto.Fingerprint(pub); want[fp] {
			out[fp] = id
		}
	}
	return out, rows.Err()
}

func (s *Server) audit(ctx context.Context, c proto.Command, machine int64, sg proto.Signed) error {
	_, err := s.db.Exec(ctx, `INSERT INTO commands (id, machine_id, kind, summary, signer, payload, sig) VALUES ($1, $2, $3, $4, $5, $6, $7)`,
		c.ID, machine, c.Kind, summarize(c), proto.Fingerprint(sg.Signer), sg.Payload, sg.Sig)
	return err
}

func (s *Server) finishCommand(ctx context.Context, id string, machine int64, d proto.ExecDone) {
	if _, err := s.db.Exec(ctx, `UPDATE commands SET finished_at = now(), exit_code = $3, error = NULLIF($4, ''), truncated = $5
		WHERE id = $1 AND machine_id = $2 AND finished_at IS NULL`, id, machine, d.ExitCode, d.Error, d.Truncated); err != nil {
		slog.Error("finish command", "err", err)
	}
}

// handleExec relays one signed command to every machine it targets.
func (s *Server) handleExec(w http.ResponseWriter, r *http.Request) {
	var sg proto.Signed
	if !readJSON(w, r, &sg) {
		return
	}
	c, err := parseSigned(sg, proto.KindExec)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	ids, err := s.machinesByFingerprint(r.Context(), c.Targets)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "server error")
		return
	}
	if len(ids) == 0 {
		writeErr(w, http.StatusBadRequest, tr("None of the command's target machines exist"))
		return
	}
	for _, id := range ids {
		if err := s.audit(r.Context(), c, id, sg); err != nil {
			writeErr(w, http.StatusConflict, tr("This command was already submitted"))
			return
		}
		if err := s.sendTo(r.Context(), id, proto.TypeExec, sg); err != nil {
			msg := tr("Send failed: ") + err.Error()
			if errors.Is(err, errOffline) {
				msg = tr("Machine is offline")
			}
			s.finishCommand(r.Context(), c.ID, id, proto.ExecDone{ExitCode: -1, Error: msg})
		}
	}
	writeJSON(w, map[string]any{"id": c.ID, "machines": len(ids)})
}

type commandJSON struct {
	ID         string     `json:"id"`
	MachineID  int64      `json:"machine_id"`
	Machine    string     `json:"machine"`
	Kind       string     `json:"kind"`
	Summary    string     `json:"summary"`
	Signer     string     `json:"signer"`
	StartedAt  time.Time  `json:"started_at"`
	FinishedAt *time.Time `json:"finished_at"`
	ExitCode   *int       `json:"exit_code"`
	Error      *string    `json:"error"`
	Truncated  bool       `json:"truncated"`
	Output     *string    `json:"output,omitempty"`
}

func (s *Server) queryCommands(ctx context.Context, withOutput bool, where string, args ...any) ([]commandJSON, error) {
	out := "NULL::bytea"
	if withOutput {
		out = "c.output"
	}
	rows, err := s.db.Query(ctx, `SELECT c.id, c.machine_id, m.name, c.kind, c.summary, c.signer, c.started_at, c.finished_at,
		c.exit_code, c.error, c.truncated, `+out+` FROM commands c JOIN machines m ON m.id = c.machine_id `+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []commandJSON{}
	for rows.Next() {
		var c commandJSON
		var output []byte
		if err := rows.Scan(&c.ID, &c.MachineID, &c.Machine, &c.Kind, &c.Summary, &c.Signer, &c.StartedAt, &c.FinishedAt,
			&c.ExitCode, &c.Error, &c.Truncated, &output); err != nil {
			return nil, err
		}
		if withOutput {
			text := strings.ToValidUTF8(string(output), "�")
			c.Output = &text
		}
		list = append(list, c)
	}
	return list, rows.Err()
}

func (s *Server) handleCommands(w http.ResponseWriter, r *http.Request) {
	list, err := s.queryCommands(r.Context(), false, `ORDER BY c.started_at DESC, m.name LIMIT 500`)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "server error")
		return
	}
	writeJSON(w, list)
}

func (s *Server) handleCommand(w http.ResponseWriter, r *http.Request) {
	list, err := s.queryCommands(r.Context(), true, `WHERE c.id = $1 ORDER BY m.name`, r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "server error")
		return
	}
	writeJSON(w, list)
}

// ---- web terminal relay: browser WebSocket ⇄ server ⇄ agent Noise channel ----

type shellRelay struct {
	machine int64
	ws      *websocket.Conn
	done    chan string // close reason, from the agent side
}

func (s *Server) relay(sid string) *shellRelay {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.shells[sid]
}

func (r *shellRelay) close(reason string) {
	select {
	case r.done <- reason:
	default:
	}
}

// handleShell is a WebSocket. First text message: proto.ShellOpen. Then binary = keystrokes,
// text = {"rows":..,"cols":..} resize. Server → browser: binary = terminal output.
func (s *Server) handleShell(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	sess := r.Context().Value(ctxKey{}).(session)
	if r.URL.Query().Get("csrf") != sess.csrf {
		writeErr(w, http.StatusForbidden, tr("CSRF check failed"))
		return
	}
	ws, err := websocket.Accept(w, r, nil) // rejects cross-origin pages
	if err != nil {
		return
	}
	defer ws.CloseNow()
	ws.SetReadLimit(1 << 16)
	ctx := r.Context()

	closeWith := func(reason string) {
		if len(reason) > 120 {
			reason = reason[:120]
		}
		ws.Close(websocket.StatusNormalClosure, strings.ToValidUTF8(reason, ""))
	}
	_, msg, err := ws.Read(ctx)
	if err != nil {
		return
	}
	var open proto.ShellOpen
	if err := json.Unmarshal(msg, &open); err != nil {
		closeWith(tr("Malformed request"))
		return
	}
	c, err := parseSigned(open.Signed, proto.KindShell)
	if err != nil {
		closeWith(err.Error())
		return
	}
	rl := &shellRelay{machine: id, ws: ws, done: make(chan string, 1)}
	s.mu.Lock()
	if s.shells[c.ID] != nil {
		s.mu.Unlock()
		closeWith(tr("This signature was already used"))
		return
	}
	s.shells[c.ID] = rl
	s.mu.Unlock()
	reason := tr("Closed")
	defer func() {
		s.mu.Lock()
		delete(s.shells, c.ID)
		s.mu.Unlock()
		s.sendTo(context.WithoutCancel(ctx), id, proto.TypeShellClose, proto.ShellClose{SID: c.ID})
		s.finishCommand(context.WithoutCancel(ctx), c.ID, id, proto.ExecDone{Error: reason})
		closeWith(reason)
	}()
	if err := s.audit(ctx, c, id, open.Signed); err != nil {
		reason = tr("This signature was already used")
		return
	}
	if err := s.sendTo(ctx, id, proto.TypeShellOpen, open); err != nil {
		reason = tr("Machine is offline")
		return
	}

	browser := make(chan error, 1)
	go func() {
		for {
			typ, data, err := ws.Read(ctx)
			if err != nil {
				browser <- err
				return
			}
			if typ == websocket.MessageBinary {
				err = s.sendTo(ctx, id, proto.TypeShellData, proto.ShellData{SID: c.ID, Data: data})
			} else {
				var sz struct{ Rows, Cols uint16 }
				if json.Unmarshal(data, &sz) == nil {
					err = s.sendTo(ctx, id, proto.TypeShellResize, proto.ShellResize{SID: c.ID, Rows: sz.Rows, Cols: sz.Cols})
				}
			}
			if err != nil {
				browser <- err
				return
			}
		}
	}()
	select {
	case reason = <-rl.done:
	case <-browser:
	}
}

// handleAgentShell routes terminal traffic coming from an agent to the browser that opened it.
func (s *Server) handleAgentShell(ctx context.Context, machine int64, env proto.Envelope) {
	switch env.Type {
	case proto.TypeShellData:
		var d proto.ShellData
		if json.Unmarshal(env.Data, &d) != nil {
			return
		}
		if rl := s.relay(d.SID); rl != nil && rl.machine == machine {
			wctx, cancel := context.WithTimeout(ctx, 5*time.Second)
			if rl.ws.Write(wctx, websocket.MessageBinary, d.Data) != nil {
				rl.close(tr("Browser disconnected"))
			}
			cancel()
		}
	case proto.TypeShellClose:
		var c proto.ShellClose
		if json.Unmarshal(env.Data, &c) != nil {
			return
		}
		if rl := s.relay(c.SID); rl != nil && rl.machine == machine {
			rl.close(c.Reason)
		}
	}
}

// agentGone ends everything that was running through a machine's connection.
func (s *Server) agentGone(machine int64) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := s.db.Exec(ctx, `UPDATE commands SET finished_at = now(), exit_code = -1, error = $2
		WHERE machine_id = $1 AND finished_at IS NULL AND kind = 'exec'`, machine, tr("Agent disconnected")); err != nil {
		slog.Error("fail commands", "err", err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, rl := range s.shells {
		if rl.machine == machine {
			rl.close(tr("Agent disconnected"))
		}
	}
}
