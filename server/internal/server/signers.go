package server

import (
	"context"
	"crypto/ed25519"
	"net/http"
	"time"

	"github.com/weiyi0/fleetd/proto"
)

func (s *Server) signerKeys(ctx context.Context) ([]string, error) {
	rows, err := s.db.Query(ctx, `SELECT pubkey FROM signers ORDER BY created_at`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var keys []string
	for rows.Next() {
		var k []byte
		if err := rows.Scan(&k); err != nil {
			return nil, err
		}
		keys = append(keys, proto.EncodeKey(k))
	}
	return keys, rows.Err()
}

func (s *Server) handleSigners(w http.ResponseWriter, r *http.Request) {
	rows, err := s.db.Query(r.Context(), `SELECT pubkey, name, created_at FROM signers ORDER BY created_at`)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "server error")
		return
	}
	defer rows.Close()
	type signer struct {
		PublicKey   string    `json:"public_key"`
		Fingerprint string    `json:"fingerprint"`
		Name        string    `json:"name"`
		CreatedAt   time.Time `json:"created_at"`
	}
	out := []signer{}
	for rows.Next() {
		var k []byte
		var sg signer
		if err := rows.Scan(&k, &sg.Name, &sg.CreatedAt); err != nil {
			writeErr(w, http.StatusInternalServerError, "server error")
			return
		}
		sg.PublicKey, sg.Fingerprint = proto.EncodeKey(k), proto.Fingerprint(k)
		out = append(out, sg)
	}
	writeJSON(w, out)
}

func (s *Server) handleAddSigner(w http.ResponseWriter, r *http.Request) {
	var req struct {
		PublicKey string `json:"public_key"`
		Name      string `json:"name"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	k, err := proto.DecodeKey(req.PublicKey)
	if err != nil || len(k) != ed25519.PublicKeySize {
		writeErr(w, http.StatusBadRequest, tr("Invalid public key"))
		return
	}
	if _, err := s.db.Exec(r.Context(), `INSERT INTO signers (pubkey, name) VALUES ($1, $2) ON CONFLICT (pubkey) DO NOTHING`,
		k, sanitizeName(req.Name)); err != nil {
		writeErr(w, http.StatusInternalServerError, "server error")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleDeleteSigner(w http.ResponseWriter, r *http.Request) {
	k, err := proto.DecodeKey(r.URL.Query().Get("public_key"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, tr("Invalid public key"))
		return
	}
	if _, err := s.db.Exec(r.Context(), `DELETE FROM signers WHERE pubkey = $1`, k); err != nil {
		writeErr(w, http.StatusInternalServerError, "server error")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
