// fleetd-release creates the offline release signing key and signs agent binaries.
// Run it on the admin's own computer only: the release key must never be on the server.
package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/weiyi0/fleetd/proto"
)

func main() {
	if len(os.Args) < 2 {
		usage()
	}
	switch os.Args[1] {
	case "keygen":
		fs := flag.NewFlagSet("keygen", flag.ExitOnError)
		key := fs.String("key", "release.key", "private key file to create")
		fs.Parse(os.Args[2:])
		check(keygen(*key))
	case "pubkey":
		fs := flag.NewFlagSet("pubkey", flag.ExitOnError)
		key := fs.String("key", "release.key", "private key file")
		fs.Parse(os.Args[2:])
		priv, err := loadKey(*key)
		check(err)
		fmt.Printf("release_key: %s\n", base64.StdEncoding.EncodeToString(priv.Public().(ed25519.PublicKey)))
	case "sign":
		fs := flag.NewFlagSet("sign", flag.ExitOnError)
		key := fs.String("key", "release.key", "private key file")
		version := fs.String("version", "", "version embedded in the binary, e.g. 0.2.0")
		arch := fs.String("arch", "amd64", "GOARCH of the binary")
		out := fs.String("o", "", "output bundle (default <binary>-<version>.release)")
		fs.Parse(os.Args[2:])
		if fs.NArg() != 1 || *version == "" {
			usage()
		}
		priv, err := loadKey(*key)
		check(err)
		bin, err := os.ReadFile(fs.Arg(0))
		check(err)
		if *out == "" {
			*out = fmt.Sprintf("%s-%s.release", strings.TrimSuffix(fs.Arg(0), ".exe"), *version)
		}
		check(os.WriteFile(*out, proto.SignRelease(priv, *version, *arch, bin), 0o644))
		fmt.Println(*out)
	default:
		usage()
	}
}

func usage() {
	fmt.Fprint(os.Stderr, `usage:
  fleetd-release keygen [-key release.key]       create the signing key, print release_key for agent.yaml
  fleetd-release pubkey [-key release.key]       print release_key again
  fleetd-release sign [-key release.key] -version X [-arch amd64] [-o out] <binary>
`)
	os.Exit(2)
}

func check(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, "fleetd-release:", err)
		os.Exit(1)
	}
}

func keygen(path string) error {
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	if _, err := f.WriteString(base64.StdEncoding.EncodeToString(priv.Seed()) + "\n"); err != nil {
		return err
	}
	fmt.Printf("release_key: %s\n", base64.StdEncoding.EncodeToString(priv.Public().(ed25519.PublicKey)))
	fmt.Fprintf(os.Stderr, "keep %s offline and backed up; losing it means agents can no longer be updated remotely\n", path)
	return nil
}

func loadKey(path string) (ed25519.PrivateKey, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	seed, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(raw)))
	if err != nil || len(seed) != ed25519.SeedSize {
		return nil, errors.New(path + ": not a release key")
	}
	return ed25519.NewKeyFromSeed(seed), nil
}
