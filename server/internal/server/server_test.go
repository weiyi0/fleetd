package server

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/weiyi0/fleetd/proto"
)

func TestPassword(t *testing.T) {
	h := HashPassword("correct horse battery")
	if !checkPassword(h, "correct horse battery") || checkPassword(h, "wrong") || checkPassword("garbage", "x") {
		t.Fatal("password check broken")
	}
}

func TestTOTP(t *testing.T) {
	secret := []byte("12345678901234567890") // RFC 6238 appendix B, SHA-1
	if got := totpCode(secret, 59/30); got != "287082" {
		t.Fatalf("code at T=59 = %s", got)
	}
	now := time.Unix(1111111109, 0) // RFC: 07081804
	step, ok := VerifyTOTP(secret, "081804", 0, now)
	if !ok {
		t.Fatal("valid code rejected")
	}
	if _, ok := VerifyTOTP(secret, "081804", step, now); ok {
		t.Fatal("code reused")
	}
	if _, ok := VerifyTOTP(secret, "000000", 0, now); ok {
		t.Fatal("wrong code accepted")
	}
	if _, ok := VerifyTOTP(secret, "081804", 0, now.Add(2*time.Minute)); ok {
		t.Fatal("stale code accepted")
	}
}

func TestLimiter(t *testing.T) {
	l := limiter{m: map[string]*failures{}}
	for range maxFailures - 1 {
		l.fail("ip:1")
	}
	if l.locked("ip:1") {
		t.Fatal("locked too early")
	}
	l.fail("ip:1")
	if !l.locked("ip:1") || l.locked("ip:2") {
		t.Fatal("lockout broken")
	}
}

func TestSlowAlerts(t *testing.T) {
	a := Alerts{DiskPercent: 90, InodePercent: 90, WGHandshake: 5 * time.Minute}
	got := slowAlerts(a, proto.Slow{
		Disks:       []proto.Disk{{Mount: "/", Total: 100, Used: 95, Inodes: 10, InodesUsed: 1}, {Mount: "/data", Total: 100, Used: 10}},
		FailedUnits: []string{"fwupd-refresh.service"},
		Containers: []proto.Container{
			{Name: "ok", State: "running", Status: "Up 1 hour (healthy)"},
			{Name: "sick", State: "running", Status: "Up 1 hour (unhealthy)"},
			{Name: "done", State: "exited", Status: "Exited (0) 2 days ago"},
			{Name: "crashed", State: "exited", Status: "Exited (137) 1 minute ago"},
		},
		WireGuard: []proto.WGPeer{
			{Iface: "wg0", PublicKey: "AAAAAAAAstale", LastHandshake: 1000},
			{Iface: "wg0", PublicKey: "BBBBBBBBfresh", LastHandshake: 1000 + 290},
			{Iface: "wg0", PublicKey: "CCCCCCCCnever", LastHandshake: 0},
		},
	}, 1000+400)
	want := []string{"disk:/", "unit:fwupd-refresh.service", "container:sick", "container:crashed", "wg:wg0:AAAAAAAA"}
	if len(got) != len(want) {
		t.Fatalf("got %v", got)
	}
	for _, k := range want {
		if _, ok := got[k]; !ok {
			t.Errorf("missing %s in %v", k, got)
		}
	}
}

func TestMailHeaderInjection(t *testing.T) {
	name := sanitizeName("evil\r\nBcc: victim@example.com")
	msg := string(buildMessage("a@x", []string{"b@x"}, "[fleetd] "+name, "body", time.Unix(0, 0)))
	header, _, _ := strings.Cut(msg, "\r\n\r\n")
	if strings.Contains(header, "\r\nBcc:") {
		t.Fatalf("header injection:\n%s", header)
	}
	if sanitizeName("  ") != "unnamed" || len([]rune(sanitizeName(strings.Repeat("长", 100)))) != 64 {
		t.Fatal("sanitizeName limits")
	}
}

func TestTranslationsKeepArguments(t *testing.T) {
	args := []any{"A", "B", "C"}
	for en, zh := range zhText {
		got, want := fmt.Sprintf(zh, args...), fmt.Sprintf(en, args...)
		if strings.Contains(got, "%!") != strings.Contains(want, "%!") || strings.Contains(got, "EXTRA") != strings.Contains(want, "EXTRA") {
			t.Errorf("%q / %q: %q vs %q", en, zh, got, want)
		}
	}
	lang = "zh"
	defer func() { lang = "" }()
	if got := fmt.Sprintf(tr("CPU above the limit for %s: over %.0f%%"), "5m0s", 90.0); got != "CPU 持续 5m0s 高于 90%" {
		t.Fatalf("zh = %q", got)
	}
	lang = "en"
	if got := fmt.Sprintf(tr("CPU above the limit for %s: over %.0f%%"), "5m0s", 90.0); got != "CPU above the limit for 5m0s: over 90%" {
		t.Fatalf("en = %q", got)
	}
}
