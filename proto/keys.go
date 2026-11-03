package proto

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/flynn/noise"
	"golang.org/x/crypto/curve25519"
)

// Keys are Curve25519, encoded as standard base64 like WireGuard keys.

func GenerateKey() (noise.DHKey, error) { return noise.DH25519.GenerateKeypair(rand.Reader) }

func EncodeKey(b []byte) string { return base64.StdEncoding.EncodeToString(b) }

func DecodeKey(s string) ([]byte, error) {
	b, err := base64.StdEncoding.DecodeString(strings.TrimSpace(s))
	if err != nil || len(b) != 32 {
		return nil, errors.New("invalid key: want 32 bytes base64")
	}
	return b, nil
}

// LoadKey reads a private key file and derives the public key.
func LoadKey(path string) (noise.DHKey, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return noise.DHKey{}, err
	}
	priv, err := DecodeKey(string(raw))
	if err != nil {
		return noise.DHKey{}, fmt.Errorf("%s: %w", path, err)
	}
	pub, err := curve25519.X25519(priv, curve25519.Basepoint)
	if err != nil {
		return noise.DHKey{}, err
	}
	return noise.DHKey{Private: priv, Public: pub}, nil
}

// LoadOrCreateKey loads path, or generates a new key there (mode 0600) if it does not exist.
func LoadOrCreateKey(path string) (noise.DHKey, error) {
	k, err := LoadKey(path)
	if !errors.Is(err, os.ErrNotExist) {
		return k, err
	}
	if k, err = GenerateKey(); err != nil {
		return k, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return k, err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return k, err
	}
	defer f.Close()
	_, err = f.WriteString(EncodeKey(k.Private) + "\n")
	return k, err
}

// Fingerprint is a short human-comparable digest of a public key, e.g. "3f2a-91c0-77de-0b14".
func Fingerprint(pub []byte) string {
	sum := sha256.Sum256(pub)
	h := hex.EncodeToString(sum[:8])
	return h[0:4] + "-" + h[4:8] + "-" + h[8:12] + "-" + h[12:16]
}
