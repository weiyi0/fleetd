package proto

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// A release bundle is one file:
//
//	"FLEETDR1" | uint32 BE manifest length | manifest JSON | 64-byte Ed25519 signature of the manifest | binary
//
// The signature covers the manifest bytes exactly as stored; the manifest pins the binary by SHA-256.
const bundleMagic = "FLEETDR1"

type Manifest struct {
	Version string `json:"version"`
	Arch    string `json:"arch"`
	Size    int64  `json:"size"`
	SHA256  string `json:"sha256"`
}

func SignRelease(priv ed25519.PrivateKey, version, arch string, bin []byte) []byte {
	sum := sha256.Sum256(bin)
	manifest, _ := json.Marshal(Manifest{Version: version, Arch: arch, Size: int64(len(bin)), SHA256: hex.EncodeToString(sum[:])})
	var b bytes.Buffer
	b.WriteString(bundleMagic)
	binary.Write(&b, binary.BigEndian, uint32(len(manifest)))
	b.Write(manifest)
	b.Write(ed25519.Sign(priv, manifest))
	b.Write(bin)
	return b.Bytes()
}

// PeekManifest parses the manifest WITHOUT checking the signature; only for display.
func PeekManifest(bundle []byte) (Manifest, error) {
	var m Manifest
	raw, _, _, err := splitBundle(bundle)
	if err == nil {
		err = json.Unmarshal(raw, &m)
	}
	return m, err
}

// VerifyRelease checks the signature, then the binary against the signed manifest.
func VerifyRelease(pub ed25519.PublicKey, bundle []byte) (Manifest, []byte, error) {
	var m Manifest
	raw, sig, bin, err := splitBundle(bundle)
	if err != nil {
		return m, nil, err
	}
	if len(pub) != ed25519.PublicKeySize || !ed25519.Verify(pub, raw, sig) {
		return m, nil, errors.New("release signature invalid")
	}
	if err := json.Unmarshal(raw, &m); err != nil {
		return m, nil, err
	}
	sum := sha256.Sum256(bin)
	if int64(len(bin)) != m.Size || hex.EncodeToString(sum[:]) != m.SHA256 {
		return m, nil, errors.New("release binary does not match its manifest")
	}
	return m, bin, nil
}

func splitBundle(b []byte) (manifest, sig, bin []byte, err error) {
	if len(b) < len(bundleMagic)+4 || string(b[:len(bundleMagic)]) != bundleMagic {
		return nil, nil, nil, errors.New("not a fleetd release bundle")
	}
	b = b[len(bundleMagic):]
	n := int(binary.BigEndian.Uint32(b))
	b = b[4:]
	if n > 4096 || len(b) < n+ed25519.SignatureSize {
		return nil, nil, nil, errors.New("truncated release bundle")
	}
	return b[:n], b[n : n+ed25519.SignatureSize], b[n+ed25519.SignatureSize:], nil
}

// NewerVersion reports whether a is a higher MAJOR.MINOR.PATCH than b. Suffixes such as "-dev" are ignored.
func NewerVersion(a, b string) bool {
	pa, errA := parseVersion(a)
	pb, errB := parseVersion(b)
	if errA != nil || errB != nil {
		return false
	}
	for i := range pa {
		if pa[i] != pb[i] {
			return pa[i] > pb[i]
		}
	}
	return false
}

func parseVersion(v string) ([3]int, error) {
	var out [3]int
	core, _, _ := strings.Cut(v, "-")
	parts := strings.Split(core, ".")
	if len(parts) != 3 {
		return out, fmt.Errorf("bad version %q", v)
	}
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return out, fmt.Errorf("bad version %q", v)
		}
		out[i] = n
	}
	return out, nil
}
