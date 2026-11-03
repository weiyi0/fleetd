// fleetd-server receives agent reports, serves the admin page and sends alerts.
package main

import (
	"bufio"
	"context"
	"encoding/base32"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"golang.org/x/term"

	"github.com/weiyi0/fleetd/proto"
	"github.com/weiyi0/fleetd/server/internal/server"
)

func main() {
	cfgPath := flag.String("config", "/etc/fleetd/server.yaml", "config file")
	flag.Usage = func() {
		fmt.Fprint(os.Stderr, `usage: fleetd-server [-config file] <command>

commands:
  serve               run the server (default)
  keygen              create the server key if missing and print its public key
  admin-add [-totp] <user>
                      create an admin, or reset its password; -totp enables two-factor
  version
`)
		flag.PrintDefaults()
	}
	flag.Parse()
	if flag.Arg(0) == "version" {
		fmt.Println(proto.Version)
		return
	}
	cfg, err := server.LoadConfig(*cfgPath)
	if err != nil {
		fatal(err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	switch flag.Arg(0) {
	case "", "serve":
		key, err := proto.LoadKey(cfg.KeyFile)
		if errors.Is(err, os.ErrNotExist) {
			fatal(fmt.Errorf("%s does not exist, run `fleetd-server keygen` first", cfg.KeyFile))
		}
		if err != nil {
			fatal(err)
		}
		db, err := server.OpenDB(ctx, cfg.Database)
		if err != nil {
			fatal(err)
		}
		defer db.Close()
		if err := server.New(cfg, db, key).Run(ctx); err != nil {
			fatal(err)
		}
	case "keygen":
		key, err := proto.LoadOrCreateKey(cfg.KeyFile)
		if err != nil {
			fatal(err)
		}
		fmt.Printf("server_key: %s\n", proto.EncodeKey(key.Public))
	case "admin-add":
		fs := flag.NewFlagSet("admin-add", flag.ExitOnError)
		totp := fs.Bool("totp", false, "enable two-factor (TOTP) for this admin")
		fs.Parse(flag.Args()[1:])
		if fs.NArg() != 1 {
			flag.Usage()
			os.Exit(2)
		}
		if err := adminAdd(ctx, cfg, fs.Arg(0), *totp); err != nil {
			fatal(err)
		}
	default:
		flag.Usage()
		os.Exit(2)
	}
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, "fleetd-server:", err)
	os.Exit(1)
}

var stdin = bufio.NewReader(os.Stdin)

func prompt(label string, secret bool) (string, error) {
	fmt.Fprint(os.Stderr, label)
	if secret && term.IsTerminal(int(os.Stdin.Fd())) {
		b, err := term.ReadPassword(int(os.Stdin.Fd()))
		fmt.Fprintln(os.Stderr)
		return string(b), err
	}
	s, err := stdin.ReadString('\n')
	return strings.TrimSpace(s), err
}

func adminAdd(ctx context.Context, cfg *server.Config, username string, withTOTP bool) error {
	pw, err := prompt("password (min 12 chars): ", true)
	if err != nil {
		return err
	}
	if len(pw) < 12 {
		return errors.New("password too short")
	}
	if again, err := prompt("repeat password: ", true); err != nil || again != pw {
		return errors.New("passwords do not match")
	}
	var secret []byte // nil: no two-factor
	var step int64
	if withTOTP {
		secret = server.NewTOTPSecret()
		fmt.Fprintf(os.Stderr, "\nAdd this to your authenticator app:\n  %s\n  secret: %s\n\n",
			server.TOTPURI(username, secret), base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(secret))
		code, err := prompt("enter the 6-digit code to confirm: ", false)
		if err != nil {
			return err
		}
		var ok bool
		if step, ok = server.VerifyTOTP(secret, code, 0, time.Now()); !ok {
			return errors.New("wrong code, nothing saved")
		}
	}
	db, err := server.OpenDB(ctx, cfg.Database)
	if err != nil {
		return err
	}
	defer db.Close()
	_, err = db.Exec(ctx, `INSERT INTO admins (username, password_hash, totp_secret, totp_last_step) VALUES ($1, $2, $3, $4)
		ON CONFLICT (username) DO UPDATE SET password_hash = $2, totp_secret = $3, totp_last_step = $4`,
		username, server.HashPassword(pw), secret, step)
	if err == nil {
		// Existing sessions of a reset admin must not survive.
		_, err = db.Exec(ctx, `DELETE FROM sessions WHERE admin_id = (SELECT id FROM admins WHERE username = $1)`, username)
		fmt.Fprintf(os.Stderr, "admin %q saved\n", username)
	}
	return err
}
