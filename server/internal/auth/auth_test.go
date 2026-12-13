package auth

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/V1ct0reo/qmember/server/internal/dataroot"
	"github.com/V1ct0reo/qmember/server/internal/index"
	"github.com/V1ct0reo/qmember/server/internal/ulid"
)

// cheap are Argon2id parameters for tests that only need some valid hash.
var cheap = Params{MemoryKiB: 64, Time: 1, Threads: 1}

func newStore(t *testing.T) *Store {
	t.Helper()
	r, err := dataroot.Init(filepath.Join(t.TempDir(), "data"))
	if err != nil {
		t.Fatal(err)
	}
	ix, err := index.Open(context.Background(), r)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ix.Close() })
	return NewStore(ix.DB())
}

var t0 = time.Date(2026, 12, 12, 15, 30, 0, 0, time.UTC)

func TestPasswordHash(t *testing.T) {
	phc, err := HashPassword("correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	// ADR 0007's parameters, in the stored string.
	if !strings.HasPrefix(phc, "$argon2id$v=19$m=65536,t=3,p=2$") {
		t.Fatalf("phc = %s", phc)
	}
	if p, err := ParamsOf(phc); err != nil || p != DefaultParams {
		t.Fatalf("params = %+v %v", p, err)
	}
	if err := VerifyPassword(phc, "correct horse battery"); err != nil {
		t.Fatalf("verify: %v", err)
	}
	if err := VerifyPassword(phc, "correct horse batterY"); !errors.Is(err, ErrMismatch) {
		t.Fatalf("wrong password: %v", err)
	}
	other, _ := HashPassword("correct horse battery")
	if other == phc {
		t.Fatal("two hashes of one password share a salt")
	}
	for _, bad := range []string{"", "plain", "$argon2i$v=19$m=65536,t=3,p=2$c2FsdHNhbHQ$a2V5a2V5a2V5a2V5a2V5",
		"$argon2id$v=19$m=999999999,t=3,p=2$c2FsdHNhbHQ$a2V5a2V5a2V5a2V5a2V5",
		"$argon2id$v=18$m=65536,t=3,p=2$c2FsdHNhbHQ$a2V5a2V5a2V5a2V5a2V5"} {
		if err := VerifyPassword(bad, "x"); err == nil || errors.Is(err, ErrMismatch) {
			t.Errorf("malformed hash %q: %v", bad, err)
		}
	}
}

func TestCheckNewPassword(t *testing.T) {
	for _, ok := range []string{"twelve chars", "äöü ß ÄÖÜ 12€", strings.Repeat("x", MaxPasswordBytes)} {
		if err := CheckNewPassword(ok); err != nil {
			t.Errorf("%q: %v", ok, err)
		}
	}
	for _, bad := range []string{"", "short", "eleven char", "tab\tinside the password", strings.Repeat("x", MaxPasswordBytes+1), "bad utf8 \xff\xfe xxxx"} {
		if err := CheckNewPassword(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestPairingCodeShape(t *testing.T) {
	seen := map[string]bool{}
	for i := 0; i < 200; i++ {
		c, err := NewPairingCode()
		if err != nil {
			t.Fatal(err)
		}
		if n, ok := NormalisePairingCode(c); !ok || n != c || len(c) != 8 {
			t.Fatalf("code %q", c)
		}
		seen[c] = true
	}
	if len(seen) < 199 {
		t.Fatalf("only %d distinct codes in 200", len(seen))
	}
	cases := map[string]string{
		"ABCD-EFGH": "ABCDEFGH", "abcd efgh": "ABCDEFGH", "0OIL-1abc": "00111ABC", " A-B-C-D-E-F-G-H ": "ABCDEFGH",
	}
	for in, want := range cases {
		if got, ok := NormalisePairingCode(in); !ok || got != want {
			t.Errorf("Normalise(%q) = %q %v, want %q", in, got, ok, want)
		}
	}
	for _, bad := range []string{"", "ABCDEFG", "ABCDEFGHJ", "ABCD-EFGU", "ABCD_EFGH", "ABCD\tEFGH", "ÄBCDEFGH", strings.Repeat("-", 70) + "ABCDEFGH"} {
		if got, ok := NormalisePairingCode(bad); ok {
			t.Errorf("Normalise(%q) = %q, want malformed", bad, got)
		}
	}
	if FormatPairingCode("ABCDEFGH") != "ABCD-EFGH" {
		t.Fatal("format")
	}
}

func TestDeviceTokenShape(t *testing.T) {
	tok, err := NewDeviceToken()
	if err != nil {
		t.Fatal(err)
	}
	if len(tok) != 47 || !strings.HasPrefix(tok, "qmd_") || !WellFormedToken(tok) {
		t.Fatalf("token shape: len %d", len(tok))
	}
	for _, c := range tok[4:] {
		if !(c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-' || c == '_') {
			t.Fatalf("token has %q", c)
		}
	}
	other, _ := NewDeviceToken()
	if other == tok {
		t.Fatal("two equal tokens")
	}
	for _, bad := range []string{"", tok[:46], tok + "A", "qmx_" + tok[4:], tok[:20] + "+" + tok[21:], tok[:20] + "=" + tok[21:]} {
		if WellFormedToken(bad) {
			t.Errorf("WellFormedToken(%q) = true", bad)
		}
	}
}

func TestPairHappyPathAndSingleUse(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	code, exp, err := s.MintPairingCode(ctx, t0)
	if err != nil {
		t.Fatal(err)
	}
	if !exp.Equal(t0.Add(10 * time.Minute)) {
		t.Fatalf("expires %v", exp)
	}
	if a, _ := s.ActivePairingCode(ctx, t0); a == nil || a.AttemptsLeft != 5 || !a.ExpiresAt.Equal(exp) {
		t.Fatalf("active = %+v", a)
	}
	// Typed with a hyphen and in lower case.
	tok, dev, err := s.Pair(ctx, strings.ToLower(FormatPairingCode(code)), "Pixel 8", "qmember-app/0.1.0 (android; api v1)", t0.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if !WellFormedToken(tok) || !ulid.Valid(dev.ID) || dev.Name != "Pixel 8" || !dev.PairedAt.Equal(t0.Add(time.Minute)) {
		t.Fatalf("pair = %+v", dev)
	}
	// The pairing request is the device's last request so far.
	if got, ok, err := s.Authenticate(ctx, tok); err != nil || !ok || got.ID != dev.ID || got.LastSeenAt == nil ||
		!got.LastSeenAt.Equal(t0.Add(time.Minute)) || got.LastUserAgent != "qmember-app/0.1.0 (android; api v1)" {
		t.Fatalf("authenticate = %+v %v %v", got, ok, err)
	}
	// Single use.
	if _, _, err := s.Pair(ctx, code, "again", "", t0.Add(2*time.Minute)); !errors.Is(err, ErrPairingCodeInvalid) {
		t.Fatalf("second use: %v", err)
	}
	if a, _ := s.ActivePairingCode(ctx, t0); a != nil {
		t.Fatal("a used code is still active")
	}
	// The token is stored only as its hash.
	var n int
	s.db.QueryRow(`SELECT count(*) FROM devices WHERE token_sha256 = ?`, tok).Scan(&n)
	if n != 0 {
		t.Fatal("the token is stored in clear")
	}
}

func TestPairFailures(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	wrongOf := func(code string) string {
		if code[0] == 'A' {
			return "B" + code[1:]
		}
		return "A" + code[1:]
	}

	// No active code.
	if _, _, err := s.Pair(ctx, "ABCDEFGH", "", "", t0); !errors.Is(err, ErrPairingCodeInvalid) {
		t.Fatalf("no code: %v", err)
	}

	// Expired: valid until exactly 10 minutes, not after.
	code, _, _ := s.MintPairingCode(ctx, t0)
	if _, _, err := s.Pair(ctx, code, "", "", t0.Add(10*time.Minute)); !errors.Is(err, ErrPairingCodeInvalid) {
		t.Fatalf("expired: %v", err)
	}
	code, _, _ = s.MintPairingCode(ctx, t0)
	if _, _, err := s.Pair(ctx, code, "", "", t0.Add(10*time.Minute-time.Second)); err != nil {
		t.Fatalf("just before expiry: %v", err)
	}

	// Four wrong attempts, then the right code: paired.
	code, _, _ = s.MintPairingCode(ctx, t0)
	for i := 0; i < 4; i++ {
		if _, _, err := s.Pair(ctx, wrongOf(code), "", "", t0); !errors.Is(err, ErrPairingCodeInvalid) {
			t.Fatalf("wrong #%d: %v", i+1, err)
		}
	}
	if a, _ := s.ActivePairingCode(ctx, t0); a == nil || a.AttemptsLeft != 1 {
		t.Fatalf("after 4 wrong: %+v", a)
	}
	if _, _, err := s.Pair(ctx, code, "", "", t0); err != nil {
		t.Fatalf("right after 4 wrong: %v", err)
	}

	// Five wrong attempts exhaust the code: the right one no longer works.
	code, _, _ = s.MintPairingCode(ctx, t0)
	for i := 0; i < 5; i++ {
		s.Pair(ctx, wrongOf(code), "", "", t0)
	}
	if _, _, err := s.Pair(ctx, code, "", "", t0); !errors.Is(err, ErrPairingCodeInvalid) {
		t.Fatalf("right after 5 wrong: %v", err)
	}

	// Malformed input costs no attempt.
	code, _, _ = s.MintPairingCode(ctx, t0)
	for _, bad := range []string{"", "ABC", "ABCD-EFGU", "ABCDEFGHJK", strings.Repeat("Z", 9)} {
		for i := 0; i < 3; i++ {
			if _, _, err := s.Pair(ctx, bad, "", "", t0); !errors.Is(err, ErrMalformedCode) {
				t.Fatalf("malformed %q: %v", bad, err)
			}
		}
	}
	if a, _ := s.ActivePairingCode(ctx, t0); a == nil || a.AttemptsLeft != 5 {
		t.Fatalf("malformed input counted: %+v", a)
	}

	// A new code replaces the old one.
	old := code
	code, _, _ = s.MintPairingCode(ctx, t0)
	if code == old {
		t.Skip("two equal random codes")
	}
	if _, _, err := s.Pair(ctx, old, "", "", t0); !errors.Is(err, ErrPairingCodeInvalid) {
		t.Fatalf("replaced code: %v", err)
	}
	if _, _, err := s.Pair(ctx, code, "", "", t0); err != nil {
		t.Fatalf("new code after a wrong try with the old one: %v", err)
	}
}

// Two requests with the right code race: exactly one pairs.
func TestPairConcurrentSingleUse(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	code, _, _ := s.MintPairingCode(ctx, t0)
	var wg sync.WaitGroup
	var mu sync.Mutex
	ok, invalid := 0, 0
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _, err := s.Pair(ctx, code, "racer", "", t0)
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				ok++
			case errors.Is(err, ErrPairingCodeInvalid):
				invalid++
			default:
				t.Errorf("pair: %v", err)
			}
		}()
	}
	wg.Wait()
	if ok != 1 || invalid != 7 {
		t.Fatalf("ok %d, invalid %d", ok, invalid)
	}
}

func TestRevoke(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	code, _, _ := s.MintPairingCode(ctx, t0)
	tok, dev, err := s.Pair(ctx, code, "Pixel 8", "", t0)
	if err != nil {
		t.Fatal(err)
	}
	code, _, _ = s.MintPairingCode(ctx, t0)
	tok2, dev2, _ := s.Pair(ctx, code, "Tablet", "", t0.Add(time.Second))
	if found, err := s.Revoke(ctx, dev.ID, t0.Add(time.Hour)); !found || err != nil {
		t.Fatalf("revoke: %v %v", found, err)
	}
	if _, ok, err := s.Authenticate(ctx, tok); ok || err != nil {
		t.Fatalf("revoked token authenticates: %v %v", ok, err)
	}
	if d, ok, _ := s.Authenticate(ctx, tok2); !ok || d.ID != dev2.ID {
		t.Fatal("the other device was revoked too")
	}
	devs, _ := s.Devices(ctx)
	if len(devs) != 2 || !devs[0].Revoked() || !devs[0].RevokedAt.Equal(t0.Add(time.Hour)) || devs[1].Revoked() {
		t.Fatalf("devices = %+v", devs)
	}
	// Revoking again keeps the first time; an unknown ID is not found.
	if found, _ := s.Revoke(ctx, dev.ID, t0.Add(2*time.Hour)); !found {
		t.Fatal("second revoke: not found")
	}
	if devs, _ := s.Devices(ctx); !devs[0].RevokedAt.Equal(t0.Add(time.Hour)) {
		t.Fatal("second revoke moved the time")
	}
	if found, _ := s.Revoke(ctx, "01M9NAMB64H3M6P0R2S8T4V5W7", t0); found {
		t.Fatal("unknown device found")
	}
	// Touch records the last request.
	if err := s.Touch(ctx, dev2.ID, t0.Add(3*time.Hour), "qmember-app/0.1.0 (android; api v1)"); err != nil {
		t.Fatal(err)
	}
	if d, _, _ := s.Authenticate(ctx, tok2); d.LastSeenAt == nil || !d.LastSeenAt.Equal(t0.Add(3*time.Hour)) || d.LastUserAgent != "qmember-app/0.1.0 (android; api v1)" {
		t.Fatalf("touch: %+v", d)
	}
	// Malformed and unknown tokens.
	for _, bad := range []string{"", "qmd_", "Bearer " + tok2, tok2[:46] + "x"} {
		if _, ok, _ := s.Authenticate(ctx, bad); ok {
			t.Errorf("%q authenticates", bad)
		}
	}
}

func TestSessions(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	pol := SessionPolicy{Idle: 30 * time.Minute, Max: 12 * time.Hour}

	id, err := s.CreateSession(ctx, t0, pol)
	if err != nil {
		t.Fatal(err)
	}
	if ok, _ := s.CheckSession(ctx, id, t0.Add(29*time.Minute), pol); !ok {
		t.Fatal("live session refused")
	}
	// Idle: 30 minutes after the last request.
	if ok, _ := s.CheckSession(ctx, id, t0.Add(29*time.Minute+30*time.Minute), pol); ok {
		t.Fatal("idle session accepted")
	}
	if ok, _ := s.CheckSession(ctx, id, t0.Add(30*time.Minute), pol); ok {
		t.Fatal("an expired session came back")
	}

	// Absolute: active every 20 minutes, still over after 12 hours.
	id, _ = s.CreateSession(ctx, t0, pol)
	at := t0
	for at.Before(t0.Add(12*time.Hour - 20*time.Minute)) {
		at = at.Add(20 * time.Minute)
		if ok, _ := s.CheckSession(ctx, id, at, pol); !ok {
			t.Fatalf("active session refused at %v", at.Sub(t0))
		}
	}
	if ok, _ := s.CheckSession(ctx, id, t0.Add(12*time.Hour), pol); ok {
		t.Fatal("session outlived the absolute limit")
	}

	// Logout, and a new password ends every session.
	a, _ := s.CreateSession(ctx, t0, pol)
	b, _ := s.CreateSession(ctx, t0, pol)
	s.DeleteSession(ctx, a)
	if ok, _ := s.CheckSession(ctx, a, t0, pol); ok {
		t.Fatal("logged-out session accepted")
	}
	phc, _ := HashPasswordParams("a new password!", cheap)
	if err := s.SetPassword(ctx, phc, t0); err != nil {
		t.Fatal(err)
	}
	if ok, _ := s.CheckSession(ctx, b, t0, pol); ok {
		t.Fatal("session survived a password change")
	}
	if got, set, _ := s.PasswordHash(ctx); !set || got != phc {
		t.Fatal("password not stored")
	}
	if ok, _ := s.CheckSession(ctx, "", t0, pol); ok {
		t.Fatal("empty cookie accepted")
	}
	// Only the hash of a session ID is stored.
	c, _ := s.CreateSession(ctx, t0, pol)
	var n int
	s.db.QueryRow(`SELECT count(*) FROM admin_sessions WHERE id_sha256 = ?`, c).Scan(&n)
	if n != 0 {
		t.Fatal("session ID stored in clear")
	}
	if err := s.SetPassword(ctx, "not a hash", t0); err == nil {
		t.Fatal("SetPassword stored garbage")
	}
}
