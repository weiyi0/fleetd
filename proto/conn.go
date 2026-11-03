package proto

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"

	"github.com/coder/websocket"
	"github.com/flynn/noise"
)

const (
	prologue       = "fleetd/1"
	maxNoiseMsg    = 65535
	maxPlaintext   = maxNoiseMsg - 16 // ChaChaPoly tag
	handshakeLimit = 4096
)

var suite = noise.NewCipherSuite(noise.DH25519, noise.CipherChaChaPoly, noise.HashBLAKE2s)

// Conn is an authenticated, encrypted channel over a WebSocket.
type Conn struct {
	ws      *websocket.Conn
	sendMu  sync.Mutex
	send    *noise.CipherState
	recv    *noise.CipherState
	PeerKey []byte // remote static public key, authenticated by the handshake
}

// Dial connects to the server, pins its static key and performs the IK handshake.
// The returned Welcome must be checked: only StatusApproved yields a usable Conn.
func Dial(ctx context.Context, url string, key noise.DHKey, serverPub []byte, hello Hello) (*Conn, Welcome, error) {
	var w Welcome
	hs, err := noise.NewHandshakeState(noise.Config{
		CipherSuite:   suite,
		Pattern:       noise.HandshakeIK,
		Initiator:     true,
		Prologue:      []byte(prologue),
		StaticKeypair: key,
		PeerStatic:    serverPub,
	})
	if err != nil {
		return nil, w, err
	}
	ws, _, err := websocket.Dial(ctx, url, nil)
	if err != nil {
		return nil, w, err
	}
	ws.SetReadLimit(maxNoiseMsg)
	fail := func(err error) (*Conn, Welcome, error) {
		ws.CloseNow()
		return nil, w, err
	}

	payload, err := json.Marshal(hello)
	if err != nil {
		return fail(err)
	}
	msg1, _, _, err := hs.WriteMessage(nil, payload)
	if err != nil {
		return fail(err)
	}
	if err := ws.Write(ctx, websocket.MessageBinary, msg1); err != nil {
		return fail(err)
	}
	_, msg2, err := ws.Read(ctx)
	if err != nil {
		return fail(err)
	}
	payload, send, recv, err := hs.ReadMessage(nil, msg2)
	if err != nil {
		return fail(fmt.Errorf("handshake (wrong server key?): %w", err))
	}
	if err := json.Unmarshal(payload, &w); err != nil {
		return fail(err)
	}
	if w.Status != StatusApproved {
		ws.Close(websocket.StatusNormalClosure, "")
		return nil, w, nil
	}
	return &Conn{ws: ws, send: send, recv: recv, PeerKey: serverPub}, w, nil
}

// Accept performs the responder side of the handshake on an accepted WebSocket.
// decide sees the authenticated agent key and its Hello, and returns the Welcome
// to send. If the Welcome is not StatusApproved the socket is closed and Conn is nil.
func Accept(ctx context.Context, ws *websocket.Conn, key noise.DHKey,
	decide func(peer []byte, hello Hello) Welcome) (*Conn, Hello, error) {
	var hello Hello
	fail := func(err error) (*Conn, Hello, error) {
		ws.CloseNow()
		return nil, hello, err
	}
	hs, err := noise.NewHandshakeState(noise.Config{
		CipherSuite:   suite,
		Pattern:       noise.HandshakeIK,
		Prologue:      []byte(prologue),
		StaticKeypair: key,
	})
	if err != nil {
		return fail(err)
	}
	ws.SetReadLimit(handshakeLimit)
	_, msg1, err := ws.Read(ctx)
	if err != nil {
		return fail(err)
	}
	payload, _, _, err := hs.ReadMessage(nil, msg1)
	if err != nil {
		return fail(fmt.Errorf("handshake: %w", err))
	}
	if err := json.Unmarshal(payload, &hello); err != nil {
		return fail(err)
	}
	peer := hs.PeerStatic()
	w := decide(peer, hello)
	reply, _ := json.Marshal(w)
	msg2, recv, send, err := hs.WriteMessage(nil, reply)
	if err != nil {
		return fail(err)
	}
	if err := ws.Write(ctx, websocket.MessageBinary, msg2); err != nil {
		return fail(err)
	}
	if w.Status != StatusApproved {
		ws.Close(websocket.StatusNormalClosure, w.Status)
		return nil, hello, nil
	}
	ws.SetReadLimit(maxNoiseMsg)
	return &Conn{ws: ws, send: send, recv: recv, PeerKey: peer}, hello, nil
}

// Send encrypts and writes one envelope. Safe for concurrent use.
func (c *Conn) Send(ctx context.Context, typ string, v any) error {
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	pt, err := json.Marshal(Envelope{Type: typ, Data: data})
	if err != nil {
		return err
	}
	if len(pt) > maxPlaintext {
		return fmt.Errorf("message %q too large: %d bytes", typ, len(pt))
	}
	c.sendMu.Lock()
	defer c.sendMu.Unlock()
	ct, err := c.send.Encrypt(nil, nil, pt)
	if err != nil {
		return err
	}
	return c.ws.Write(ctx, websocket.MessageBinary, ct)
}

// Recv reads and decrypts one envelope. Must be called from a single goroutine.
func (c *Conn) Recv(ctx context.Context) (Envelope, error) {
	var env Envelope
	typ, ct, err := c.ws.Read(ctx)
	if err != nil {
		return env, err
	}
	if typ != websocket.MessageBinary {
		return env, errors.New("unexpected text frame")
	}
	pt, err := c.recv.Decrypt(nil, nil, ct)
	if err != nil {
		return env, fmt.Errorf("decrypt: %w", err)
	}
	err = json.Unmarshal(pt, &env)
	return env, err
}

func (c *Conn) Close() error { return c.ws.Close(websocket.StatusNormalClosure, "") }
