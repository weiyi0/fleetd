package proto

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// server accepts agents whose key equals allowed, and echoes the first envelope back.
func testServer(t *testing.T, allowed []byte) (url string, pub []byte, gotHello chan Hello) {
	t.Helper()
	key, err := GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	gotHello = make(chan Hello, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ws, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		c, hello, err := Accept(r.Context(), ws, key, func(peer []byte, h Hello) Welcome {
			if bytes.Equal(peer, allowed) {
				return Welcome{Status: StatusApproved}
			}
			return Welcome{Status: StatusPending}
		})
		if err != nil || c == nil {
			return
		}
		gotHello <- hello
		env, err := c.Recv(r.Context())
		if err != nil {
			return
		}
		c.Send(r.Context(), env.Type, env.Data)
		c.Recv(r.Context()) // wait for client close
	}))
	t.Cleanup(srv.Close)
	return "ws" + strings.TrimPrefix(srv.URL, "http"), key.Public, gotHello
}

func TestHandshakeAndRoundTrip(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	agent, _ := GenerateKey()
	url, serverPub, gotHello := testServer(t, agent.Public)

	c, w, err := Dial(ctx, url, agent, serverPub, Hello{Version: Version, Hostname: "h1"})
	if err != nil || w.Status != StatusApproved {
		t.Fatalf("dial: %v %+v", err, w)
	}
	defer c.Close()
	if h := <-gotHello; h.Hostname != "h1" {
		t.Fatalf("hello = %+v", h)
	}
	if err := c.Send(ctx, TypeReport, Report{CPU: 42}); err != nil {
		t.Fatal(err)
	}
	env, err := c.Recv(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var r Report
	json.Unmarshal(env.Data, &r)
	if env.Type != TypeReport || r.CPU != 42 {
		t.Fatalf("echo = %s %+v", env.Type, r)
	}
}

func TestUnknownAgentGetsPending(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	agent, _ := GenerateKey()
	url, serverPub, _ := testServer(t, nil)
	c, w, err := Dial(ctx, url, agent, serverPub, Hello{})
	if err != nil || c != nil || w.Status != StatusPending {
		t.Fatalf("got %v %v %+v", c, err, w)
	}
}

func TestWrongServerKeyFails(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	agent, _ := GenerateKey()
	impostor, _ := GenerateKey()
	url, _, _ := testServer(t, agent.Public)
	if c, _, err := Dial(ctx, url, agent, impostor.Public, Hello{}); err == nil || c != nil {
		t.Fatal("dial with wrong pinned key must fail")
	}
}

func TestFingerprint(t *testing.T) {
	if fp := Fingerprint(make([]byte, 32)); len(fp) != 19 || strings.Count(fp, "-") != 3 {
		t.Fatal(fp)
	}
}
