package server

import (
	"crypto/ed25519"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/weiyi0/fleetd/proto"
)

const maxBundle = 128 << 20

// handleUpload stores a bundle built by `fleetd-release sign`. The request body is the raw file.
func (s *Server) handleUpload(w http.ResponseWriter, r *http.Request) {
	bundle, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBundle))
	if err != nil {
		writeErr(w, http.StatusRequestEntityTooLarge, tr("File too large"))
		return
	}
	var m proto.Manifest
	if s.cfg.ReleaseKey != "" {
		pub, err := proto.DecodeKey(s.cfg.ReleaseKey)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, "server release_key invalid")
			return
		}
		m, _, err = proto.VerifyRelease(ed25519.PublicKey(pub), bundle)
		if err != nil {
			writeErr(w, http.StatusBadRequest, tr("Signature check failed: ")+err.Error())
			return
		}
	} else if m, err = proto.PeekManifest(bundle); err != nil {
		writeErr(w, http.StatusBadRequest, tr("Not a fleetd release: ")+err.Error())
		return
	}
	var id int64
	err = s.db.QueryRow(r.Context(), `INSERT INTO releases (version, arch, size, bundle) VALUES ($1, $2, $3, $4)
		ON CONFLICT (version, arch) DO NOTHING RETURNING id`, m.Version, m.Arch, m.Size, bundle).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		writeErr(w, http.StatusConflict, fmt.Sprintf(tr("%s (%s) was already uploaded"), m.Version, m.Arch))
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "server error")
		return
	}
	writeJSON(w, map[string]any{"id": id, "version": m.Version, "arch": m.Arch})
}

func (s *Server) handleReleases(w http.ResponseWriter, r *http.Request) {
	rows, err := s.db.Query(r.Context(), `SELECT id, version, arch, size, uploaded_at FROM releases ORDER BY uploaded_at DESC`)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "server error")
		return
	}
	defer rows.Close()
	type release struct {
		ID         int64     `json:"id"`
		Version    string    `json:"version"`
		Arch       string    `json:"arch"`
		Size       int64     `json:"size"`
		UploadedAt time.Time `json:"uploaded_at"`
	}
	out := []release{}
	for rows.Next() {
		var rl release
		if err := rows.Scan(&rl.ID, &rl.Version, &rl.Arch, &rl.Size, &rl.UploadedAt); err != nil {
			writeErr(w, http.StatusInternalServerError, "server error")
			return
		}
		out = append(out, rl)
	}
	writeJSON(w, out)
}

func (s *Server) handleDeleteRelease(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if _, err := s.db.Exec(r.Context(), `DELETE FROM releases WHERE id = $1`, id); err != nil {
		writeErr(w, http.StatusInternalServerError, "server error")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleDownload serves a bundle to agents. Unauthenticated on purpose: the binary is not
// secret, and agents trust only the signature, never this endpoint.
func (s *Server) handleDownload(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	var bundle []byte
	if err := s.db.QueryRow(r.Context(), `SELECT bundle FROM releases WHERE id = $1`, id).Scan(&bundle); err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Length", strconv.Itoa(len(bundle)))
	w.Write(bundle)
}

// handleUpdate tells one online agent to install a release.
func (s *Server) handleUpdate(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	var req struct {
		ReleaseID int64 `json:"release_id"`
	}
	if !ok || !readJSON(w, r, &req) {
		return
	}
	var version string
	if err := s.db.QueryRow(r.Context(), `SELECT version FROM releases WHERE id = $1`, req.ReleaseID).Scan(&version); err != nil {
		writeErr(w, http.StatusNotFound, tr("No such release"))
		return
	}
	err := s.sendTo(r.Context(), id, proto.TypeUpdate, proto.Update{ReleaseID: req.ReleaseID, Version: version})
	if errors.Is(err, errOffline) {
		writeErr(w, http.StatusConflict, tr("Machine is offline"))
		return
	}
	if err != nil {
		writeErr(w, http.StatusBadGateway, tr("Send failed: ")+err.Error())
		return
	}
	w.WriteHeader(http.StatusAccepted)
}
