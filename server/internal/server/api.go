package server

import (
	"encoding/json"
	"net/http"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/weiyi0/fleetd/proto"
)

func (s *Server) routes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/login", s.handleLogin)
	mux.HandleFunc("POST /api/logout", s.handleLogout)
	mux.HandleFunc("GET /api/me", s.auth(s.handleMe))
	mux.HandleFunc("GET /api/server-info", s.auth(s.handleServerInfo))
	mux.HandleFunc("GET /api/machines", s.auth(s.handleMachines))
	mux.HandleFunc("GET /api/machines/{id}", s.auth(s.handleMachine))
	mux.HandleFunc("PATCH /api/machines/{id}", s.auth(s.handleRename))
	mux.HandleFunc("POST /api/machines/{id}/approve", s.auth(s.handleApprove))
	mux.HandleFunc("DELETE /api/machines/{id}", s.auth(s.handleDelete))
	mux.HandleFunc("GET /api/machines/{id}/metrics", s.auth(s.handleMetrics))
	mux.HandleFunc("GET /api/alerts", s.auth(s.handleAlerts))
	mux.HandleFunc("POST /api/machines/{id}/reject", s.auth(s.handleReject))
	mux.HandleFunc("GET /api/blocked", s.auth(s.handleBlocked))
	mux.HandleFunc("DELETE /api/blocked", s.auth(s.handleUnblock))
	mux.HandleFunc("GET /api/releases", s.auth(s.handleReleases))
	mux.HandleFunc("POST /api/releases", s.auth(s.handleUpload))
	mux.HandleFunc("DELETE /api/releases/{id}", s.auth(s.handleDeleteRelease))
	mux.HandleFunc("POST /api/machines/{id}/update", s.auth(s.handleUpdate))
	mux.HandleFunc("POST /api/exec", s.auth(s.handleExec))
	mux.HandleFunc("GET /api/signers", s.auth(s.handleSigners))
	mux.HandleFunc("POST /api/signers", s.auth(s.handleAddSigner))
	mux.HandleFunc("DELETE /api/signers", s.auth(s.handleDeleteSigner))
	mux.HandleFunc("GET /api/commands", s.auth(s.handleCommands))
	mux.HandleFunc("GET /api/commands/{id}", s.auth(s.handleCommand))
	mux.HandleFunc("GET /api/machines/{id}/shell", s.auth(s.handleShell))
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) { writeErr(w, http.StatusNotFound, "not found") })
}

func readJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<16)
	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON")
		return false
	}
	return true
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, code int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(map[string]string{"error": msg})
}

func pathID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "bad id")
	}
	return id, err == nil
}

func (s *Server) handleServerInfo(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, map[string]string{"server_key": proto.EncodeKey(s.key.Public), "version": proto.Version,
		"release_key": s.cfg.ReleaseKey, "internal_agent_url": s.cfg.InternalAgentURL})
}

type machineJSON struct {
	ID          int64           `json:"id"`
	Name        string          `json:"name"`
	Fingerprint string          `json:"fingerprint"`
	Approved    bool            `json:"approved"`
	Online      bool            `json:"online"`
	CreatedAt   time.Time       `json:"created_at"`
	LastSeen    *time.Time      `json:"last_seen"`
	RemoteIP    string          `json:"remote_ip"`
	Info        json.RawMessage `json:"info"`
	Report      json.RawMessage `json:"report"`
	Slow        json.RawMessage `json:"slow"`
	Alerts      int             `json:"alerts"`
}

const machineCols = `m.id, m.name, m.pubkey, m.approved, m.created_at, m.last_seen, m.remote_ip,
	m.info, m.report, m.slow,
	(SELECT count(*) FROM alerts a WHERE a.machine_id = m.id AND a.resolved_at IS NULL)`

type scanner interface{ Scan(...any) error }

func (s *Server) scanMachine(row scanner) (machineJSON, error) {
	var m machineJSON
	var pub []byte
	err := row.Scan(&m.ID, &m.Name, &pub, &m.Approved, &m.CreatedAt, &m.LastSeen, &m.RemoteIP,
		&m.Info, &m.Report, &m.Slow, &m.Alerts)
	m.Fingerprint = proto.Fingerprint(pub)
	m.Online = m.LastSeen != nil && time.Since(*m.LastSeen) < s.cfg.Alerts.Offline
	return m, err
}

func (s *Server) handleMachines(w http.ResponseWriter, r *http.Request) {
	rows, err := s.db.Query(r.Context(), `SELECT `+machineCols+` FROM machines m ORDER BY m.approved, m.name`)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "server error")
		return
	}
	defer rows.Close()
	out := []machineJSON{}
	for rows.Next() {
		m, err := s.scanMachine(rows)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, "server error")
			return
		}
		out = append(out, m)
	}
	writeJSON(w, out)
}

func (s *Server) handleMachine(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	m, err := s.scanMachine(s.db.QueryRow(r.Context(), `SELECT `+machineCols+` FROM machines m WHERE m.id = $1`, id))
	if err != nil {
		writeErr(w, http.StatusNotFound, "not found")
		return
	}
	writeJSON(w, m)
}

func (s *Server) handleRename(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	var req struct{ Name string }
	if !ok || !readJSON(w, r, &req) {
		return
	}
	name := sanitizeName(req.Name)
	if _, err := s.db.Exec(r.Context(), `UPDATE machines SET name = $2 WHERE id = $1`, id, name); err != nil {
		writeErr(w, http.StatusInternalServerError, "server error")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleApprove(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if _, err := s.db.Exec(r.Context(), `UPDATE machines SET approved = true, approved_at = now() WHERE id = $1 AND NOT approved`, id); err != nil {
		writeErr(w, http.StatusInternalServerError, "server error")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleDelete(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if _, err := s.db.Exec(r.Context(), `DELETE FROM machines WHERE id = $1`, id); err != nil {
		writeErr(w, http.StatusInternalServerError, "server error")
		return
	}
	s.kick(id)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleMetrics(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	hours, _ := strconv.Atoi(r.URL.Query().Get("hours"))
	hours = min(max(hours, 1), 168)
	bucket := max(hours*3600/300, 10) // ~300 points per chart
	rows, err := s.db.Query(r.Context(), `
		SELECT floor(extract(epoch FROM ts) / $3)::bigint * $3 AS t,
		       avg(cpu), avg(mem), avg(load1), avg(rx), avg(tx)
		FROM metrics WHERE machine_id = $1 AND ts > now() - make_interval(hours => $2)
		GROUP BY t ORDER BY t`, id, hours, bucket)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "server error")
		return
	}
	defer rows.Close()
	type point struct {
		T                      int64 `json:"t"`
		CPU, Mem, Load, Rx, Tx float64
	}
	out := []point{}
	for rows.Next() {
		var p point
		if err := rows.Scan(&p.T, &p.CPU, &p.Mem, &p.Load, &p.Rx, &p.Tx); err != nil {
			writeErr(w, http.StatusInternalServerError, "server error")
			return
		}
		out = append(out, p)
	}
	writeJSON(w, out)
}

func (s *Server) handleAlerts(w http.ResponseWriter, r *http.Request) {
	q := `SELECT a.id, a.machine_id, m.name, a.kind, a.message, a.started_at, a.resolved_at
		FROM alerts a JOIN machines m ON m.id = a.machine_id`
	if r.URL.Query().Get("active") == "1" {
		q += ` WHERE a.resolved_at IS NULL`
	}
	rows, err := s.db.Query(r.Context(), q+` ORDER BY a.started_at DESC LIMIT 500`)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "server error")
		return
	}
	defer rows.Close()
	type alert struct {
		ID         int64      `json:"id"`
		MachineID  int64      `json:"machine_id"`
		Machine    string     `json:"machine"`
		Kind       string     `json:"kind"`
		Message    string     `json:"message"`
		StartedAt  time.Time  `json:"started_at"`
		ResolvedAt *time.Time `json:"resolved_at"`
	}
	out := []alert{}
	for rows.Next() {
		var a alert
		if err := rows.Scan(&a.ID, &a.MachineID, &a.Machine, &a.Kind, &a.Message, &a.StartedAt, &a.ResolvedAt); err != nil {
			writeErr(w, http.StatusInternalServerError, "server error")
			return
		}
		out = append(out, a)
	}
	writeJSON(w, out)
}

// handleReject removes a pending machine and refuses its key from now on.
func (s *Server) handleReject(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	err := pgx.BeginFunc(r.Context(), s.db, func(tx pgx.Tx) error {
		if _, err := tx.Exec(r.Context(), `INSERT INTO blocked_keys (pubkey, name, remote_ip)
			SELECT pubkey, name, remote_ip FROM machines WHERE id = $1 AND NOT approved ON CONFLICT DO NOTHING`, id); err != nil {
			return err
		}
		_, err := tx.Exec(r.Context(), `DELETE FROM machines WHERE id = $1 AND NOT approved`, id)
		return err
	})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "server error")
		return
	}
	s.kick(id)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleBlocked(w http.ResponseWriter, r *http.Request) {
	rows, err := s.db.Query(r.Context(), `SELECT pubkey, name, remote_ip, blocked_at FROM blocked_keys ORDER BY blocked_at DESC`)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "server error")
		return
	}
	defer rows.Close()
	type blocked struct {
		PublicKey   string    `json:"public_key"`
		Fingerprint string    `json:"fingerprint"`
		Name        string    `json:"name"`
		RemoteIP    string    `json:"remote_ip"`
		BlockedAt   time.Time `json:"blocked_at"`
	}
	out := []blocked{}
	for rows.Next() {
		var k []byte
		var b blocked
		if err := rows.Scan(&k, &b.Name, &b.RemoteIP, &b.BlockedAt); err != nil {
			writeErr(w, http.StatusInternalServerError, "server error")
			return
		}
		b.PublicKey, b.Fingerprint = proto.EncodeKey(k), proto.Fingerprint(k)
		out = append(out, b)
	}
	writeJSON(w, out)
}

func (s *Server) handleUnblock(w http.ResponseWriter, r *http.Request) {
	k, err := proto.DecodeKey(r.URL.Query().Get("public_key"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, tr("Invalid public key"))
		return
	}
	if _, err := s.db.Exec(r.Context(), `DELETE FROM blocked_keys WHERE pubkey = $1`, k); err != nil {
		writeErr(w, http.StatusInternalServerError, "server error")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
