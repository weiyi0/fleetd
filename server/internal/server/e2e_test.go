package server

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	neturl "net/url"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/flynn/noise"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/weiyi0/fleetd/proto"
)

// TestEndToEnd runs enroll → approve → report → alert → delete against a real PostgreSQL.
// Set FLEETD_TEST_DB=postgres://... to run it; everything happens in a throwaway schema.
func TestEndToEnd(t *testing.T) {
	url := os.Getenv("FLEETD_TEST_DB")
	if url == "" {
		t.Skip("FLEETD_TEST_DB not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	admin, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	schemaName := fmt.Sprintf("fleetd_test_%d", time.Now().UnixNano())
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+schemaName); err != nil {
		t.Fatal(err)
	}
	defer admin.Exec(context.Background(), "DROP SCHEMA "+schemaName+" CASCADE")
	sep := "?"
	if strings.Contains(url, "?") {
		sep = "&"
	}
	db, err := OpenDB(ctx, url+sep+"search_path="+schemaName)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	key, _ := proto.GenerateKey()
	relPub, relPriv, _ := ed25519.GenerateKey(nil)
	cfg := &Config{ReleaseKey: base64.StdEncoding.EncodeToString(relPub), Alerts: Alerts{Offline: 40 * time.Second, DiskPercent: 90, InodePercent: 90, CPUPercent: 90, MemPercent: 90, Sustain: time.Minute}}
	srv := New(cfg, db, key)
	hs := httptest.NewServer(srv.Handler())
	defer hs.Close()
	wsURL := "ws" + strings.TrimPrefix(hs.URL, "http") + "/agent/ws"

	agent, _ := proto.GenerateKey()
	dialAs := func(k noise.DHKey) (*proto.Conn, proto.Welcome) {
		t.Helper()
		c, w, err := proto.Dial(ctx, wsURL, k, key.Public, proto.Hello{Version: proto.Version, Hostname: "box1"})
		if err != nil {
			t.Fatal(err)
		}
		return c, w
	}
	dial := func() (*proto.Conn, proto.Welcome) { t.Helper(); return dialAs(agent) }

	// Any new key registers as pending; reconnecting does not create duplicates.
	if _, w := dial(); w.Status != proto.StatusPending {
		t.Fatalf("register: %+v", w)
	}
	if _, w := dial(); w.Status != proto.StatusPending {
		t.Fatalf("reconnect while pending: %+v", w)
	}
	other, _ := proto.GenerateKey()
	if _, w := dialAs(other); w.Status != proto.StatusPending {
		t.Fatalf("second machine: %+v", w)
	}
	var pendingCount int
	db.QueryRow(ctx, `SELECT count(*) FROM machines WHERE NOT approved`).Scan(&pendingCount)
	if pendingCount != 2 {
		t.Fatalf("pending machines = %d", pendingCount)
	}

	// Admin login with password + TOTP.
	secret := NewTOTPSecret()
	if _, err := db.Exec(ctx, `INSERT INTO admins (username, password_hash, totp_secret) VALUES ('root', $1, $2)`,
		HashPassword("a-long-password"), secret); err != nil {
		t.Fatal(err)
	}
	api := func(method, path, cookie, csrf string, body any) *http.Response {
		t.Helper()
		b, ok := body.([]byte)
		if !ok {
			b, _ = json.Marshal(body)
		}
		req, _ := http.NewRequestWithContext(ctx, method, hs.URL+path, bytes.NewReader(b))
		if cookie != "" {
			req.Header.Set("Cookie", sessionCookie+"="+cookie)
		}
		if csrf != "" {
			req.Header.Set(csrfHeader, csrf)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { resp.Body.Close() })
		return resp
	}
	code := totpCode(secret, time.Now().Unix()/30)
	if r := api("POST", "/api/login", "", "", map[string]string{"username": "root", "password": "wrong", "totp": code}); r.StatusCode != 401 {
		t.Fatalf("wrong password: %d", r.StatusCode)
	}
	r := api("POST", "/api/login", "", "", map[string]string{"username": "root", "password": "a-long-password", "totp": code})
	if r.StatusCode != 200 {
		t.Fatalf("login: %d", r.StatusCode)
	}
	var login struct{ CSRF string }
	json.NewDecoder(r.Body).Decode(&login)
	var cookie string
	for _, c := range r.Cookies() {
		if c.Name == sessionCookie {
			cookie = c.Value
		}
	}
	if r := api("POST", "/api/login", "", "", map[string]string{"username": "root", "password": "a-long-password", "totp": code}); r.StatusCode != 401 {
		t.Fatalf("TOTP code reused: %d", r.StatusCode)
	}
	// An admin without two-factor logs in with the password alone.
	if _, err := db.Exec(ctx, `INSERT INTO admins (username, password_hash) VALUES ('plain', $1)`, HashPassword("another-password")); err != nil {
		t.Fatal(err)
	}
	if r := api("POST", "/api/login", "", "", map[string]string{"username": "plain", "password": "another-password"}); r.StatusCode != 200 {
		t.Fatalf("login without TOTP: %d", r.StatusCode)
	}
	if r := api("POST", "/api/login", "", "", map[string]string{"username": "plain", "password": "wrong"}); r.StatusCode != 401 {
		t.Fatalf("wrong password without TOTP: %d", r.StatusCode)
	}
	if r := api("GET", "/api/machines", "", "", nil); r.StatusCode != 401 {
		t.Fatalf("unauthenticated: %d", r.StatusCode)
	}

	var id int64
	db.QueryRow(ctx, `SELECT id FROM machines WHERE pubkey = $1`, agent.Public).Scan(&id)
	approve := fmt.Sprintf("/api/machines/%d/approve", id)
	if r := api("POST", approve, cookie, "", nil); r.StatusCode != 403 {
		t.Fatalf("approve without CSRF: %d", r.StatusCode)
	}
	if r := api("POST", approve, cookie, login.CSRF, nil); r.StatusCode != 204 {
		t.Fatalf("approve: %d", r.StatusCode)
	}

	// Rejecting a pending machine blocks its key until it is unblocked.
	var otherID int64
	db.QueryRow(ctx, `SELECT id FROM machines WHERE pubkey = $1`, other.Public).Scan(&otherID)
	if r := api("POST", fmt.Sprintf("/api/machines/%d/reject", otherID), cookie, login.CSRF, nil); r.StatusCode != 204 {
		t.Fatalf("reject: %d", r.StatusCode)
	}
	if _, w := dialAs(other); w.Status != proto.StatusRejected {
		t.Fatalf("rejected key reconnected: %+v", w)
	}
	unblock := "/api/blocked?public_key=" + neturl.QueryEscape(proto.EncodeKey(other.Public))
	if r := api("DELETE", unblock, cookie, login.CSRF, nil); r.StatusCode != 204 {
		t.Fatalf("unblock: %d", r.StatusCode)
	}
	if _, w := dialAs(other); w.Status != proto.StatusPending {
		t.Fatalf("unblocked key: %+v", w)
	}

	// Approved agent reports; the full disk raises an alert.
	c, w := dial()
	if w.Status != proto.StatusApproved {
		t.Fatalf("after approve: %+v", w)
	}
	c.Send(ctx, proto.TypeInfo, proto.HostInfo{Hostname: "box1", Cores: 4})
	c.Send(ctx, proto.TypeReport, proto.Report{
		Time: time.Now().Unix(), CPU: 12, MemTotal: 1000, MemAvailable: 250,
		DefaultIface: "eth0", Net: []proto.NetIface{{Name: "eth0", RxRate: 100, TxRate: 50}},
		Slow: &proto.Slow{Disks: []proto.Disk{{Mount: "/", Total: 100, Used: 95}}},
	})
	deadline := time.Now().Add(5 * time.Second)
	var mem float64
	for db.QueryRow(ctx, `SELECT mem FROM metrics WHERE machine_id = $1`, id).Scan(&mem) != nil {
		if time.Now().After(deadline) {
			t.Fatal("report never stored")
		}
		time.Sleep(50 * time.Millisecond)
	}
	if mem != 75 {
		t.Fatalf("mem = %v", mem)
	}
	var ms []machineJSON
	json.NewDecoder(api("GET", "/api/machines", cookie, "", nil).Body).Decode(&ms)
	i := slices.IndexFunc(ms, func(m machineJSON) bool { return m.ID == id })
	if len(ms) != 2 || i < 0 || !ms[i].Online || !ms[i].Approved || ms[i].Fingerprint != proto.Fingerprint(agent.Public) {
		t.Fatalf("machines = %+v", ms)
	}
	if err := srv.evaluate(ctx); err != nil {
		t.Fatal(err)
	}
	var kind string
	if err := db.QueryRow(ctx, `SELECT kind FROM alerts WHERE machine_id = $1 AND resolved_at IS NULL`, id).Scan(&kind); err != nil || kind != "disk:/" {
		t.Fatalf("alert = %q %v", kind, err)
	}

	// Signed commands: the server relays the exact signed bytes and records the result.
	recv := func(typ string) proto.Envelope {
		t.Helper()
		for {
			env, err := c.Recv(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if env.Type == typ {
				return env
			}
		}
	}
	_, admPriv, _ := ed25519.GenerateKey(nil)
	signCmd := func(kind string, argv []string) proto.Signed {
		b, _ := json.Marshal(proto.Command{V: 1, ID: randToken()[:24], Kind: kind, Targets: []string{proto.Fingerprint(agent.Public)},
			Argv: argv, IssuedAt: time.Now().Unix(), ExpiresAt: time.Now().Add(5 * time.Minute).Unix()})
		return proto.Signed{Payload: b, Sig: ed25519.Sign(admPriv, b), Signer: admPriv.Public().(ed25519.PublicKey)}
	}
	sc := signCmd(proto.KindExec, []string{"sh", "-c", "echo hi"})
	bad := sc
	bad.Sig = append([]byte{}, sc.Sig...)
	bad.Sig[0] ^= 1
	if r := api("POST", "/api/exec", cookie, login.CSRF, bad); r.StatusCode != 400 {
		t.Fatalf("bad signature accepted: %d", r.StatusCode)
	}
	if r := api("POST", "/api/exec", cookie, login.CSRF, sc); r.StatusCode != 200 {
		t.Fatalf("exec: %d", r.StatusCode)
	}
	if r := api("POST", "/api/exec", cookie, login.CSRF, sc); r.StatusCode != 409 {
		t.Fatalf("resubmitted command: %d", r.StatusCode)
	}
	var got proto.Signed
	json.Unmarshal(recv(proto.TypeExec).Data, &got)
	if !bytes.Equal(got.Payload, sc.Payload) || !bytes.Equal(got.Sig, sc.Sig) {
		t.Fatal("server altered the signed command")
	}
	var cmdID struct{ ID string }
	json.Unmarshal(sc.Payload, &cmdID)
	c.Send(ctx, proto.TypeExecOutput, proto.ExecOutput{ID: cmdID.ID, Data: []byte("hi\n")})
	c.Send(ctx, proto.TypeExecDone, proto.ExecDone{ID: cmdID.ID, ExitCode: 0})
	var rows []commandJSON
	for {
		rows = nil
		json.NewDecoder(api("GET", "/api/commands/"+cmdID.ID, cookie, "", nil).Body).Decode(&rows)
		if len(rows) == 1 && rows[0].FinishedAt != nil {
			break
		}
		if time.Now().After(deadline.Add(10 * time.Second)) {
			t.Fatalf("command never finished: %+v", rows)
		}
		time.Sleep(50 * time.Millisecond)
	}
	if *rows[0].Output != "hi\n" || *rows[0].ExitCode != 0 || rows[0].Summary != "echo hi" {
		t.Fatalf("command row = %+v", rows[0])
	}

	// Web terminal relay.
	shellURL := fmt.Sprintf("%s/api/machines/%d/shell?csrf=%s", wsURL[:strings.Index(wsURL, "/agent")], id, login.CSRF)
	if _, _, err := websocket.Dial(ctx, shellURL[:strings.Index(shellURL, "?")]+"?csrf=wrong", &websocket.DialOptions{
		HTTPHeader: http.Header{"Cookie": {sessionCookie + "=" + cookie}}}); err == nil {
		t.Fatal("terminal opened without CSRF token")
	}
	bws, _, err := websocket.Dial(ctx, shellURL, &websocket.DialOptions{HTTPHeader: http.Header{"Cookie": {sessionCookie + "=" + cookie}}})
	if err != nil {
		t.Fatal(err)
	}
	shell := signCmd(proto.KindShell, nil)
	openMsg, _ := json.Marshal(proto.ShellOpen{Signed: shell, Rows: 30, Cols: 100})
	bws.Write(ctx, websocket.MessageText, openMsg)
	var so proto.ShellOpen
	json.Unmarshal(recv(proto.TypeShellOpen).Data, &so)
	var sid struct{ ID string }
	json.Unmarshal(shell.Payload, &sid)
	if so.Rows != 30 || !bytes.Equal(so.Signed.Payload, shell.Payload) {
		t.Fatalf("shell_open = %+v", so)
	}
	bws.Write(ctx, websocket.MessageBinary, []byte("ls\r"))
	var in proto.ShellData
	json.Unmarshal(recv(proto.TypeShellData).Data, &in)
	if in.SID != sid.ID || string(in.Data) != "ls\r" {
		t.Fatalf("keystrokes = %+v", in)
	}
	c.Send(ctx, proto.TypeShellData, proto.ShellData{SID: sid.ID, Data: []byte("file1\r\n")})
	if _, b, err := bws.Read(ctx); err != nil || string(b) != "file1\r\n" {
		t.Fatalf("terminal output = %q %v", b, err)
	}
	c.Send(ctx, proto.TypeShellClose, proto.ShellClose{SID: sid.ID, Reason: "exited"})
	if _, _, err := bws.Read(ctx); websocket.CloseStatus(err) != websocket.StatusNormalClosure {
		t.Fatalf("terminal not closed: %v", err)
	}

	// Releases: only bundles signed by the configured key are accepted; update reaches the agent.
	_, badPriv, _ := ed25519.GenerateKey(nil)
	if r := api("POST", "/api/releases", cookie, login.CSRF, proto.SignRelease(badPriv, "9.0.0", "amd64", []byte("bin"))); r.StatusCode != 400 {
		t.Fatalf("upload with wrong key: %d", r.StatusCode)
	}
	bundle := proto.SignRelease(relPriv, "9.0.0", "amd64", []byte("bin"))
	r = api("POST", "/api/releases", cookie, login.CSRF, bundle)
	var rel struct{ ID int64 }
	if json.NewDecoder(r.Body).Decode(&rel); r.StatusCode != 200 || rel.ID == 0 {
		t.Fatalf("upload: %d", r.StatusCode)
	}
	if r := api("POST", "/api/releases", cookie, login.CSRF, bundle); r.StatusCode != 409 {
		t.Fatalf("duplicate upload: %d", r.StatusCode)
	}
	if got, _ := io.ReadAll(api("GET", fmt.Sprintf("/agent/release/%d", rel.ID), "", "", nil).Body); !bytes.Equal(got, bundle) {
		t.Fatal("download differs from upload")
	}
	// One-line installer: script carries this server's key, the binary comes from the newest signed release.
	signerB64 := base64.StdEncoding.EncodeToString(admPriv.Public().(ed25519.PublicKey))
	if r := api("POST", "/api/signers", cookie, login.CSRF, map[string]string{"public_key": signerB64, "name": "test"}); r.StatusCode != 204 {
		t.Fatalf("register signer: %d", r.StatusCode)
	}
	if r := api("POST", "/api/signers", cookie, login.CSRF, map[string]string{"public_key": "short", "name": "bad"}); r.StatusCode != 400 {
		t.Fatalf("bad signer accepted: %d", r.StatusCode)
	}
	script, _ := io.ReadAll(api("GET", "/install.sh", "", "", nil).Body)
	if !bytes.Contains(script, []byte(proto.EncodeKey(key.Public))) || !bytes.Contains(script, []byte("ws://")) || bytes.Contains(script, []byte("\r")) {
		t.Fatalf("install.sh not rendered correctly:\n%.300s", script)
	}
	if !bytes.Contains(script, []byte("SIGNERS=' "+signerB64+"'")) {
		t.Fatal("install.sh does not include the registered signer")
	}
	if got, _ := io.ReadAll(api("GET", "/agent/download/amd64", "", "", nil).Body); string(got) != "bin" {
		t.Fatalf("agent download = %q", got)
	}
	if r := api("GET", "/agent/download/arm64", "", "", nil); r.StatusCode != 404 {
		t.Fatalf("download without release: %d", r.StatusCode)
	}
	if r := api("POST", fmt.Sprintf("/api/machines/%d/update", id), cookie, login.CSRF, map[string]int64{"release_id": rel.ID}); r.StatusCode != 202 {
		t.Fatalf("trigger update: %d", r.StatusCode)
	}
	for {
		env, err := c.Recv(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if env.Type == proto.TypeUpdate {
			var u proto.Update
			if json.Unmarshal(env.Data, &u); u.ReleaseID != rel.ID || u.Version != "9.0.0" {
				t.Fatalf("update = %+v", u)
			}
			break
		}
	}
	c.Send(ctx, proto.TypeUpdateResult, proto.UpdateResult{Version: "9.0.0", Error: "boom"})
	var msg string
	for db.QueryRow(ctx, `SELECT message FROM alerts WHERE machine_id = $1 AND kind = 'update'`, id).Scan(&msg) != nil {
		if time.Now().After(deadline.Add(10 * time.Second)) {
			t.Fatal("update result not recorded")
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !strings.Contains(msg, "boom") {
		t.Fatalf("update event = %q", msg)
	}

	// Deleting the machine disconnects the agent and revokes its key.
	if r := api("DELETE", fmt.Sprintf("/api/machines/%d", id), cookie, login.CSRF, nil); r.StatusCode != 204 {
		t.Fatalf("delete: %d", r.StatusCode)
	}
	rctx, rcancel := context.WithTimeout(ctx, 5*time.Second)
	defer rcancel()
	for {
		env, err := c.Recv(rctx)
		if err != nil {
			break
		}
		if env.Type != proto.TypePing {
			t.Fatalf("unexpected %s", env.Type)
		}
	}
	if rctx.Err() != nil {
		t.Fatal("agent not disconnected after delete")
	}
	// A deleted machine whose agent still runs simply shows up as pending again.
	if _, w := dial(); w.Status != proto.StatusPending {
		t.Fatalf("deleted key: %+v", w)
	}
}
