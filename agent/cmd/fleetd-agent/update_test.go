package main

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/weiyi0/fleetd/proto"
)

func TestInstall(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs an executable shell script")
	}
	pub, priv, _ := ed25519.GenerateKey(nil)
	_, otherPriv, _ := ed25519.GenerateKey(nil)
	script := func(v string) []byte { return []byte("#!/bin/sh\necho " + v + "\n") }
	bundles := map[string][]byte{
		"/agent/release/1": proto.SignRelease(priv, "9.0.0", runtime.GOARCH, script("9.0.0")),
		"/agent/release/2": proto.SignRelease(otherPriv, "9.0.0", runtime.GOARCH, script("9.0.0")),
		"/agent/release/3": proto.SignRelease(priv, "0.0.0", runtime.GOARCH, script("0.0.0")), // not newer
		"/agent/release/4": proto.SignRelease(priv, "9.0.0", runtime.GOARCH, script("1.2.3")), // lies about version
		"/agent/release/5": proto.SignRelease(priv, "9.0.0", "riscv-nope", script("9.0.0")),   // wrong arch
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if b, ok := bundles[r.URL.Path]; ok {
			w.Write(b)
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()

	exe := filepath.Join(t.TempDir(), "fleetd-agent")
	os.WriteFile(exe, []byte("old"), 0o755)
	cfg := config{
		ServerURL:  "ws" + strings.TrimPrefix(srv.URL, "http") + "/agent/ws",
		ReleaseKey: base64.StdEncoding.EncodeToString(pub),
	}
	ctx := context.Background()

	for id, want := range map[int64]string{2: "signature", 3: "not newer", 4: "reports version", 5: "riscv", 404: "404"} {
		if _, err := install(ctx, cfg, proto.Update{ReleaseID: id}, exe); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("release %d: err = %v, want %q", id, err, want)
		}
		if b, _ := os.ReadFile(exe); string(b) != "old" {
			t.Fatalf("release %d replaced the binary", id)
		}
	}
	if _, err := install(ctx, config{ServerURL: cfg.ServerURL}, proto.Update{ReleaseID: 1}, exe); err == nil {
		t.Error("installed without release_key")
	}

	ver, err := install(ctx, cfg, proto.Update{ReleaseID: 1}, exe)
	if err != nil || ver != "9.0.0" {
		t.Fatalf("install: %v %q", err, ver)
	}
	if b, _ := os.ReadFile(exe); string(b) != string(script("9.0.0")) {
		t.Error("binary not replaced")
	}
	if b, _ := os.ReadFile(exe + ".old"); string(b) != "old" {
		t.Error("old binary not kept")
	}
	if _, err := os.Stat(exe + ".new"); !os.IsNotExist(err) {
		t.Error("temp file left behind")
	}
}

func TestReleaseURL(t *testing.T) {
	for in, want := range map[string]string{
		"wss://ops.example.com/agent/ws":  "https://ops.example.com/agent/release/7",
		"ws://10.0.0.1:8480/agent/ws?x=1": "http://10.0.0.1:8480/agent/release/7",
	} {
		if got := releaseURL(in, 7); got != want {
			t.Errorf("%s → %s", in, got)
		}
	}
}
