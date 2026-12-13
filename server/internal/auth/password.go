// Package auth holds the admin plane's auth material and its rules: the admin
// password (Argon2id, ADR 0007), admin sessions, the typed pairing code
// (ADR 0015) and device bearer tokens (api.md §2.4). Everything lives in the
// SQLite database (migrations/0002_auth.sql) and is read from it on every
// use, so the CLI (`qmember admin …`) and a running server always agree.
// Nothing secret is stored in clear, and nothing here logs a secret.
package auth

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"
)

// Params are Argon2id parameters.
type Params struct {
	MemoryKiB uint32
	Time      uint32
	Threads   uint8
}

// DefaultParams are ADR 0007's: 64 MiB, t=3, p=2.
var DefaultParams = Params{MemoryKiB: 64 * 1024, Time: 3, Threads: 2}

const (
	saltLen = 16
	keyLen  = 32
	// maxMemoryKiB bounds what a stored hash may ask for (1 GiB), so a
	// damaged row cannot make a login allocate without limit.
	maxMemoryKiB = 1 << 20
)

// Password length limits, in characters (MinPasswordLen) and bytes
// (MaxPasswordBytes).
const (
	MinPasswordLen   = 12
	MaxPasswordBytes = 1024
)

// ErrMismatch means the password does not match the hash.
var ErrMismatch = errors.New("auth: wrong password")

var b64 = base64.RawStdEncoding

// CheckNewPassword enforces the rules for a new admin password: at least
// MinPasswordLen characters, at most MaxPasswordBytes bytes, valid UTF-8, no
// control characters.
func CheckNewPassword(pw string) error {
	if !utf8.ValidString(pw) {
		return errors.New("the password is not valid UTF-8")
	}
	if len(pw) > MaxPasswordBytes {
		return fmt.Errorf("the password is longer than %d bytes", MaxPasswordBytes)
	}
	if utf8.RuneCountInString(pw) < MinPasswordLen {
		return fmt.Errorf("the password must have at least %d characters", MinPasswordLen)
	}
	for _, r := range pw {
		if r < 0x20 || r == 0x7f || (r >= 0x80 && r < 0xa0) {
			return errors.New("the password contains a control character")
		}
	}
	return nil
}

// HashPassword returns the PHC string of pw under DefaultParams with a fresh
// random salt: $argon2id$v=19$m=65536,t=3,p=2$<salt>$<key>.
func HashPassword(pw string) (string, error) { return HashPasswordParams(pw, DefaultParams) }

// HashPasswordParams is HashPassword with other parameters. Production code
// uses HashPassword; tests use cheap parameters to stay fast.
func HashPasswordParams(pw string, p Params) (string, error) {
	salt := make([]byte, saltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	key := argon2.IDKey([]byte(pw), salt, p.Time, p.MemoryKiB, p.Threads, keyLen)
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version, p.MemoryKiB, p.Time, p.Threads, b64.EncodeToString(salt), b64.EncodeToString(key)), nil
}

// VerifyPassword checks pw against a PHC string written by HashPassword,
// using the parameters stored in it. It returns ErrMismatch for a wrong
// password and another error for a malformed hash.
func VerifyPassword(phc, pw string) error {
	p, salt, key, err := parsePHC(phc)
	if err != nil {
		return err
	}
	got := argon2.IDKey([]byte(pw), salt, p.Time, p.MemoryKiB, p.Threads, uint32(len(key)))
	if subtle.ConstantTimeCompare(got, key) != 1 {
		return ErrMismatch
	}
	return nil
}

// ParamsOf returns the parameters a PHC string was made with.
func ParamsOf(phc string) (Params, error) {
	p, _, _, err := parsePHC(phc)
	return p, err
}

func parsePHC(phc string) (Params, []byte, []byte, error) {
	bad := func(why string) (Params, []byte, []byte, error) {
		return Params{}, nil, nil, fmt.Errorf("auth: malformed password hash: %s", why)
	}
	parts := strings.Split(phc, "$")
	if len(parts) != 6 || parts[0] != "" || parts[1] != "argon2id" {
		return bad("not an argon2id PHC string")
	}
	var v int
	if _, err := fmt.Sscanf(parts[2], "v=%d", &v); err != nil || v != argon2.Version {
		return bad("unsupported version")
	}
	var p Params
	if n, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &p.MemoryKiB, &p.Time, &p.Threads); err != nil || n != 3 {
		return bad("parameters")
	}
	if p.MemoryKiB < 8 || p.MemoryKiB > maxMemoryKiB || p.Time < 1 || p.Threads < 1 {
		return bad("parameters out of range")
	}
	salt, err := b64.DecodeString(parts[4])
	if err != nil || len(salt) < 8 {
		return bad("salt")
	}
	key, err := b64.DecodeString(parts[5])
	if err != nil || len(key) < 16 {
		return bad("key")
	}
	return p, salt, key, nil
}
