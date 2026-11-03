package server

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/subtle"
	"encoding/base32"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"golang.org/x/crypto/argon2"
)

// ---- passwords: argon2id (RFC 9106 second recommended option) ----

const (
	argonTime    = 3
	argonMemory  = 64 * 1024
	argonThreads = 4
)

func HashPassword(pw string) string {
	salt := make([]byte, 16)
	rand.Read(salt)
	key := argon2.IDKey([]byte(pw), salt, argonTime, argonMemory, argonThreads, 32)
	b64 := base64.RawStdEncoding.EncodeToString
	return fmt.Sprintf("$argon2id$v=19$m=%d,t=%d,p=%d$%s$%s", argonMemory, argonTime, argonThreads, b64(salt), b64(key))
}

func checkPassword(encoded, pw string) bool {
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[1] != "argon2id" {
		return false
	}
	var m, t uint32
	var p uint8
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &m, &t, &p); err != nil {
		return false
	}
	salt, err1 := base64.RawStdEncoding.DecodeString(parts[4])
	want, err2 := base64.RawStdEncoding.DecodeString(parts[5])
	if err1 != nil || err2 != nil {
		return false
	}
	got := argon2.IDKey([]byte(pw), salt, t, m, p, uint32(len(want)))
	return subtle.ConstantTimeCompare(got, want) == 1
}

// dummyHash keeps login timing the same for unknown usernames.
var dummyHash = HashPassword("fleetd-dummy-password")

// ---- TOTP (RFC 6238: SHA-1, 30 s, 6 digits) ----

func NewTOTPSecret() []byte {
	b := make([]byte, 20)
	rand.Read(b)
	return b
}

func TOTPURI(username string, secret []byte) string {
	enc := base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(secret)
	return fmt.Sprintf("otpauth://totp/fleetd:%s?secret=%s&issuer=fleetd", url.PathEscape(username), enc)
}

func totpCode(secret []byte, step int64) string {
	mac := hmac.New(sha1.New, secret)
	binary.Write(mac, binary.BigEndian, step)
	sum := mac.Sum(nil)
	off := sum[len(sum)-1] & 0x0f
	n := binary.BigEndian.Uint32(sum[off:]) & 0x7fffffff
	return fmt.Sprintf("%06d", n%1_000_000)
}

// VerifyTOTP accepts the code for the current step ±1 if that step is newer than lastStep
// (each code works once). It returns the matched step.
func VerifyTOTP(secret []byte, code string, lastStep int64, now time.Time) (int64, bool) {
	cur := now.Unix() / 30
	for _, step := range []int64{cur - 1, cur, cur + 1} {
		if step > lastStep && subtle.ConstantTimeCompare([]byte(totpCode(secret, step)), []byte(code)) == 1 {
			return step, true
		}
	}
	return 0, false
}

// ---- login rate limiting ----

const (
	maxFailures = 5
	lockout     = 15 * time.Minute
)

type failures struct {
	n     int
	until time.Time
}

// limiter locks a username or IP after repeated failures.
// ponytail: in memory, resets on restart; fine for a single admin behind Cloudflare.
type limiter struct {
	mu sync.Mutex
	m  map[string]*failures
}

func (l *limiter) locked(keys ...string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, k := range keys {
		if f := l.m[k]; f != nil && time.Now().Before(f.until) {
			return true
		}
	}
	return false
}

func (l *limiter) fail(keys ...string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, k := range keys {
		f := l.m[k]
		if f == nil || (!f.until.IsZero() && time.Now().After(f.until)) {
			f = &failures{}
			l.m[k] = f
		}
		if f.n++; f.n >= maxFailures {
			f.until = time.Now().Add(lockout)
		}
	}
}

func (l *limiter) reset(keys ...string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, k := range keys {
		delete(l.m, k)
	}
}

// ---- sessions ----

const (
	sessionCookie = "fleetd_session"
	sessionTTL    = 12 * time.Hour
	csrfHeader    = "X-CSRF-Token"
)

type session struct {
	adminID  int64
	username string
	csrf     string
}

type ctxKey struct{}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	var req struct{ Username, Password, TOTP string }
	if !readJSON(w, r, &req) {
		return
	}
	ip := s.clientIP(r)
	keys := []string{"ip:" + ip, "user:" + req.Username}
	if s.limiter.locked(keys...) {
		writeErr(w, http.StatusTooManyRequests, tr("Too many failed sign-ins. Try again in 15 minutes."))
		return
	}

	var id, lastStep int64
	var hash string
	var secret []byte
	err := s.db.QueryRow(r.Context(), `SELECT id, password_hash, totp_secret, totp_last_step FROM admins WHERE username = $1`,
		req.Username).Scan(&id, &hash, &secret, &lastStep)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		writeErr(w, http.StatusInternalServerError, "server error")
		return
	}
	if err != nil {
		checkPassword(dummyHash, req.Password)
	}
	useTOTP := secret != nil // admins created without -totp have no second factor
	step, totpOK := VerifyTOTP(secret, strings.TrimSpace(req.TOTP), lastStep, time.Now())
	if err != nil || !checkPassword(hash, req.Password) || (useTOTP && !totpOK) {
		s.limiter.fail(keys...)
		writeErr(w, http.StatusUnauthorized, tr("Wrong username, password or code"))
		return
	}
	if useTOTP {
		// Conditional update makes a code single-use even under concurrent logins.
		tag, err := s.db.Exec(r.Context(), `UPDATE admins SET totp_last_step = $2 WHERE id = $1 AND totp_last_step < $2`, id, step)
		if err != nil || tag.RowsAffected() == 0 {
			s.limiter.fail(keys...)
			writeErr(w, http.StatusUnauthorized, tr("Wrong username, password or code"))
			return
		}
	}
	s.limiter.reset("user:" + req.Username)

	token, csrf := randToken(), randToken()
	exp := time.Now().Add(sessionTTL)
	if _, err := s.db.Exec(r.Context(), `INSERT INTO sessions (token_hash, admin_id, csrf, expires_at) VALUES ($1, $2, $3, $4)`,
		hashToken(token), id, csrf, exp); err != nil {
		writeErr(w, http.StatusInternalServerError, "server error")
		return
	}
	// Secure only over HTTPS, so a plain-HTTP trial (http://host:8480) can still log in.
	secure := s.isHTTPS(r)
	if !secure {
		slog.Warn("admin login over plain HTTP; put fleetd behind HTTPS before exposing it", "ip", ip)
	}
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookie, Value: token, Path: "/", Expires: exp,
		HttpOnly: true, Secure: secure, SameSite: http.SameSiteStrictMode,
	})
	writeJSON(w, map[string]string{"username": req.Username, "csrf": csrf})
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(sessionCookie); err == nil {
		s.db.Exec(r.Context(), `DELETE FROM sessions WHERE token_hash = $1`, hashToken(c.Value))
	}
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Path: "/", MaxAge: -1, HttpOnly: true, Secure: s.isHTTPS(r), SameSite: http.SameSiteStrictMode})
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	sess := r.Context().Value(ctxKey{}).(session)
	writeJSON(w, map[string]string{"username": sess.username, "csrf": sess.csrf})
}

// auth requires a valid session, and a matching CSRF header for anything but GET.
func (s *Server) auth(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie(sessionCookie)
		if err != nil {
			writeErr(w, http.StatusUnauthorized, tr("Not signed in"))
			return
		}
		var sess session
		err = s.db.QueryRow(r.Context(), `SELECT s.admin_id, a.username, s.csrf FROM sessions s JOIN admins a ON a.id = s.admin_id
			WHERE s.token_hash = $1 AND s.expires_at > now()`, hashToken(c.Value)).Scan(&sess.adminID, &sess.username, &sess.csrf)
		if err != nil {
			writeErr(w, http.StatusUnauthorized, tr("Not signed in"))
			return
		}
		if r.Method != http.MethodGet && subtle.ConstantTimeCompare([]byte(r.Header.Get(csrfHeader)), []byte(sess.csrf)) != 1 {
			writeErr(w, http.StatusForbidden, tr("CSRF check failed"))
			return
		}
		h(w, r.WithContext(context.WithValue(r.Context(), ctxKey{}, sess)))
	}
}
