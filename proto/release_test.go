package proto

import (
	"crypto/ed25519"
	"testing"
)

func TestRelease(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(nil)
	bin := []byte("\x7fELF pretend binary")
	bundle := SignRelease(priv, "0.2.0", "amd64", bin)

	m, got, err := VerifyRelease(pub, bundle)
	if err != nil || m.Version != "0.2.0" || m.Arch != "amd64" || string(got) != string(bin) {
		t.Fatalf("verify: %v %+v", err, m)
	}

	otherPub, _, _ := ed25519.GenerateKey(nil)
	if _, _, err := VerifyRelease(otherPub, bundle); err == nil {
		t.Error("accepted bundle signed by another key")
	}
	tampered := append([]byte{}, bundle...)
	tampered[len(tampered)-1] ^= 1
	if _, _, err := VerifyRelease(pub, tampered); err == nil {
		t.Error("accepted tampered binary")
	}
	// A self-consistent bundle signed by anyone else is rejected.
	_, otherPriv, _ := ed25519.GenerateKey(nil)
	forged := SignRelease(otherPriv, "9.9.9", "amd64", bin)
	if _, _, err := VerifyRelease(pub, forged); err == nil {
		t.Error("accepted forged manifest")
	}
	for _, b := range [][]byte{nil, []byte("FLEETDR1"), bundle[:20], []byte("garbage-garbage-garbage")} {
		if _, _, err := VerifyRelease(pub, b); err == nil {
			t.Errorf("accepted malformed bundle %q", b)
		}
	}
	if m, err := PeekManifest(bundle); err != nil || m.Version != "0.2.0" {
		t.Errorf("peek: %v %+v", err, m)
	}
}

func TestNewerVersion(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{
		{"0.2.0", "0.1.9", true},
		{"0.10.0", "0.9.0", true},
		{"1.0.0", "0.99.99", true},
		{"0.1.0", "0.1.0", false},
		{"0.1.0", "0.2.0", false},
		{"0.1.0", "0.0.0-dev", true},
		{"garbage", "0.1.0", false},
		{"0.1.0", "garbage", false},
	} {
		if got := NewerVersion(c.a, c.b); got != c.want {
			t.Errorf("NewerVersion(%q, %q) = %v", c.a, c.b, got)
		}
	}
}
