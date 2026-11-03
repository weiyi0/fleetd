package server

import (
	"crypto/ed25519"
	_ "embed"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"text/template"

	"github.com/weiyi0/fleetd/proto"
)

//go:embed install.sh.tmpl
var installScript string

// CRs are stripped so a Windows checkout cannot break the script with "set: Illegal option -".
var installTmpl = template.Must(template.New("install").Parse(strings.ReplaceAll(installScript, "\r", "")))

var validHost = regexp.MustCompile(`^[A-Za-z0-9.-]+(:[0-9]+)?$`)

// handleInstallScript serves the one-line installer with this server's address and keys filled in.
// Unauthenticated: it holds no secrets; enrolling still needs a one-time token.
func (s *Server) handleInstallScript(w http.ResponseWriter, r *http.Request) {
	if !validHost.MatchString(r.Host) {
		http.Error(w, "bad host", http.StatusBadRequest)
		return
	}
	scheme, ws := "http", "ws"
	if s.isHTTPS(r) {
		scheme, ws = "https", "wss"
	}
	signers, err := s.signerKeys(r.Context())
	if err != nil {
		http.Error(w, "server error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/x-shellscript; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	installTmpl.Execute(w, map[string]any{
		"Base":       scheme + "://" + r.Host,
		"AgentURL":   ws + "://" + r.Host + "/agent/ws",
		"ServerKey":  proto.EncodeKey(s.key.Public),
		"ReleaseKey": s.cfg.ReleaseKey,
		"Signers":    signers,
	})
}

// handleAgentBinary serves the newest uploaded agent for an architecture, unpacked from its signed bundle.
// The first install trusts this server and HTTPS, the same as the server_key in the script;
// later updates are verified by the agent against release_key.
func (s *Server) handleAgentBinary(w http.ResponseWriter, r *http.Request) {
	pub, err := proto.DecodeKey(s.cfg.ReleaseKey)
	if err != nil {
		http.Error(w, "release_key is not configured on the server", http.StatusNotFound)
		return
	}
	rows, err := s.db.Query(r.Context(), `SELECT version, bundle FROM releases WHERE arch = $1`, r.PathValue("arch"))
	if err != nil {
		http.Error(w, "server error", http.StatusInternalServerError)
		return
	}
	defer rows.Close()
	var best string
	var bin []byte
	for rows.Next() {
		var v string
		var bundle []byte
		if err := rows.Scan(&v, &bundle); err != nil {
			http.Error(w, "server error", http.StatusInternalServerError)
			return
		}
		if best != "" && !proto.NewerVersion(v, best) {
			continue
		}
		if m, b, err := proto.VerifyRelease(ed25519.PublicKey(pub), bundle); err == nil && m.Version == v {
			best, bin = v, b
		}
	}
	if bin == nil {
		http.Error(w, "no release uploaded for this architecture", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Length", strconv.Itoa(len(bin)))
	w.Header().Set("X-Fleetd-Version", best)
	w.Write(bin)
}
