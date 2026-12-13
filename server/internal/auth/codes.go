package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"strings"
)

// crockford is the Crockford base32 alphabet (no I, L, O, U), the same as
// the slug's (ADR 0003).
const crockford = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"

// PairingCodeLen is the number of symbols in a pairing code: 8 × 5 = 40 bits
// (ADR 0015).
const PairingCodeLen = 8

// NewPairingCode returns 8 Crockford symbols from 40 bits of crypto/rand.
func NewPairingCode() (string, error) {
	var b [5]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	var v uint64
	for _, x := range b {
		v = v<<8 | uint64(x)
	}
	out := make([]byte, PairingCodeLen)
	for i := PairingCodeLen - 1; i >= 0; i-- {
		out[i] = crockford[v&31]
		v >>= 5
	}
	return string(out), nil
}

// NormalisePairingCode normalises a typed code like a slug (api.md §3.2):
// uppercase, hyphens and spaces removed, O→0 and I/L→1. ok is false unless
// the result is exactly 8 Crockford symbols.
func NormalisePairingCode(input string) (code string, ok bool) {
	if len(input) > 64 {
		return "", false
	}
	var b strings.Builder
	for i := 0; i < len(input); i++ {
		c := input[i]
		switch {
		case c == '-' || c == ' ':
			continue
		case c >= 'a' && c <= 'z':
			c -= 'a' - 'A'
		}
		switch c {
		case 'O':
			c = '0'
		case 'I', 'L':
			c = '1'
		}
		if strings.IndexByte(crockford, c) < 0 {
			return "", false
		}
		b.WriteByte(c)
	}
	if b.Len() != PairingCodeLen {
		return "", false
	}
	return b.String(), true
}

// FormatPairingCode shows a code as the admin page does: XXXX-XXXX.
func FormatPairingCode(code string) string {
	if len(code) != PairingCodeLen {
		return code
	}
	return code[:4] + "-" + code[4:]
}

// TokenPrefix starts every device token, so secret scanners can find a
// leaked one (api.md §2.4).
const TokenPrefix = "qmd_"

// tokenBodyLen is the base64url length of 32 bytes without padding.
const tokenBodyLen = 43

// NewDeviceToken returns qmd_ + 43 base64url characters of 32 random bytes.
func NewDeviceToken() (string, error) {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return TokenPrefix + base64.RawURLEncoding.EncodeToString(b[:]), nil
}

// WellFormedToken reports whether s has the device token's shape. It says
// nothing about whether the token is known.
func WellFormedToken(s string) bool { return wellFormed(s, TokenPrefix) }

// InvitePrefix starts every invite token (api.md §3.11), for secret
// scanners like TokenPrefix.
const InvitePrefix = "qmi_"

// NewInviteToken returns qmi_ + 43 base64url characters of 32 random bytes.
func NewInviteToken() (string, error) {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return InvitePrefix + base64.RawURLEncoding.EncodeToString(b[:]), nil
}

// WellFormedInvite reports whether s has the invite token's shape.
func WellFormedInvite(s string) bool { return wellFormed(s, InvitePrefix) }

func wellFormed(s, prefix string) bool {
	if len(s) != len(prefix)+tokenBodyLen || !strings.HasPrefix(s, prefix) {
		return false
	}
	_, err := base64.RawURLEncoding.Strict().DecodeString(s[len(prefix):])
	return err == nil
}

// newSecret returns 32 random bytes as base64url, for session IDs.
func newSecret() (string, error) {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b[:]), nil
}

// hashHex is the hex SHA-256 under which a high-entropy secret is stored.
func hashHex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

// DeriveCSRF returns the synchroniser token for a session (or a pre-login
// form) cookie value: a one-way function of it, so the database needs no
// copy and the page never shows the cookie itself.
func DeriveCSRF(cookieValue string) string {
	sum := sha256.Sum256([]byte("qmember admin csrf v1\x00" + cookieValue))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}
