package main

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/weiyi0/fleetd/proto"
)

const maxBundle = 128 << 20

func handleUpdate(ctx context.Context, cfg config, data []byte, send func(string, any) error, c *proto.Conn) {
	var u proto.Update
	if err := json.Unmarshal(data, &u); err != nil {
		return
	}
	slog.Info("update requested", "release", u.ReleaseID, "version", u.Version)
	exe, err := os.Executable()
	if err == nil {
		exe, err = filepath.EvalSymlinks(exe)
	}
	var ver string
	if err == nil {
		ver, err = install(ctx, cfg, u, exe)
	}
	res := proto.UpdateResult{Version: u.Version}
	if err != nil {
		slog.Error("update failed", "err", err)
		res.Error = err.Error()
		send(proto.TypeUpdateResult, res)
		return
	}
	res.Version = ver
	send(proto.TypeUpdateResult, res)
	slog.Info("updated, exiting so the supervisor restarts the new version", "version", ver)
	c.Close()
	os.Exit(0)
}

// install downloads a release, verifies it against the pinned release key and replaces exe.
// The caller exits afterwards and the supervisor (systemd / procd) restarts it.
func install(ctx context.Context, cfg config, u proto.Update, exe string) (string, error) {
	if cfg.ReleaseKey == "" {
		return "", errors.New("updates disabled: release_key not set in agent.yaml")
	}
	pub, err := proto.DecodeKey(cfg.ReleaseKey) // also 32 bytes, base64
	if err != nil {
		return "", fmt.Errorf("release_key: %w", err)
	}
	bundle, err := download(ctx, releaseURL(cfg.ServerURL, u.ReleaseID))
	if err != nil {
		return "", err
	}
	m, bin, err := proto.VerifyRelease(ed25519.PublicKey(pub), bundle)
	if err != nil {
		return "", err
	}
	if m.Arch != runtime.GOARCH {
		return "", fmt.Errorf("release is for %s, this machine is %s", m.Arch, runtime.GOARCH)
	}
	if !proto.NewerVersion(m.Version, proto.Version) {
		return "", fmt.Errorf("release %s is not newer than %s", m.Version, proto.Version)
	}

	tmp := exe + ".new"
	if err := os.WriteFile(tmp, bin, 0o755); err != nil {
		return "", err
	}
	if err := selfTest(ctx, tmp, m.Version); err != nil {
		os.Remove(tmp)
		return "", err
	}
	// Keep the running version for manual rollback: mv fleetd-agent.old fleetd-agent
	old := exe + ".old"
	os.Remove(old)
	if err := os.Link(exe, old); err != nil {
		if b, rerr := os.ReadFile(exe); rerr == nil {
			os.WriteFile(old, b, 0o755)
		}
	}
	if err := os.Rename(tmp, exe); err != nil { // atomic: exe is never missing
		os.Remove(tmp)
		return "", err
	}
	return m.Version, nil
}

// releaseURL maps ws(s)://host/agent/ws to http(s)://host/agent/release/<id>.
func releaseURL(serverURL string, id int64) string {
	u, err := url.Parse(serverURL)
	if err != nil {
		return ""
	}
	u.Scheme = strings.Replace(u.Scheme, "ws", "http", 1)
	u.Path = "/agent/release/" + strconv.FormatInt(id, 10)
	u.RawQuery = ""
	return u.String()
}

func download(ctx context.Context, url string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("download %s: %s", url, resp.Status)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxBundle+1))
	if len(b) > maxBundle {
		return nil, errors.New("release too large")
	}
	return b, err
}

// selfTest runs the new binary once; a corrupt or mis-built file fails here instead of after the swap.
func selfTest(ctx context.Context, path, want string) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, path, "version").Output()
	if err != nil {
		return fmt.Errorf("new binary failed to run: %w", err)
	}
	if got := strings.TrimSpace(string(out)); got != want {
		return fmt.Errorf("new binary reports version %q, manifest says %q", got, want)
	}
	return nil
}
