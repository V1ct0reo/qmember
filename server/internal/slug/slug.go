// Package slug mints, validates and normalises memory slugs (ADR 0003).
//
// A slug is YYYYMMDD + 12 random Crockford base32 symbols + 1 Luhn-mod-32 check
// symbol. The canonical (stored, emitted) form puts a hyphen after the date:
// 20261212-7Q2M9XHP4RT0M. The hyphen is not part of the identity: the 21 symbols
// without it are the lookup key.
package slug

import (
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
)

// Alphabet is Crockford base32: no I, L, O, U. A symbol's code point is its index.
const Alphabet = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"

const (
	// DateLen is the number of date digits.
	DateLen = 8
	// RandomLen is the number of random symbols (60 bits).
	RandomLen = 12
	// KeyLen is the number of symbols in a slug without its hyphen.
	KeyLen = DateLen + RandomLen + 1
	// CanonicalLen is the length of the canonical form, hyphen included.
	CanonicalLen = KeyLen + 1
)

// Date precisions (sidecar-schema §1.1).
const (
	PrecisionExact   = "exact"
	PrecisionDay     = "day"
	PrecisionMonth   = "month"
	PrecisionYear    = "year"
	PrecisionDecade  = "decade"
	PrecisionUnknown = "unknown"
)

// KnownPrecision reports whether p is one of the v1 precision values.
func KnownPrecision(p string) bool {
	switch p {
	case PrecisionExact, PrecisionDay, PrecisionMonth, PrecisionYear, PrecisionDecade, PrecisionUnknown:
		return true
	}
	return false
}

var codePoint [256]int8

func init() {
	for i := range codePoint {
		codePoint[i] = -1
	}
	for i := 0; i < len(Alphabet); i++ {
		codePoint[Alphabet[i]] = int8(i)
	}
}

// luhnSum walks s from the right and returns the Luhn mod 32 sum. When
// doubleFirst is true the rightmost symbol is doubled (computing a check
// symbol); when false the second from the right is (validating with the check
// symbol in place). ok is false if s contains a symbol outside the alphabet.
func luhnSum(s string, doubleFirst bool) (sum int, ok bool) {
	double := doubleFirst
	for i := len(s) - 1; i >= 0; i-- {
		cp := codePoint[s[i]]
		if cp < 0 {
			return 0, false
		}
		v := int(cp)
		if double {
			v *= 2
		}
		sum += v/32 + v%32
		double = !double
	}
	return sum, true
}

// CheckSymbol returns the Luhn-mod-32 check symbol over the given data symbols
// (date + random, hyphen removed).
func CheckSymbol(data string) (byte, error) {
	sum, ok := luhnSum(data, true)
	if !ok {
		return 0, fmt.Errorf("slug: %q contains a symbol outside the Crockford alphabet", data)
	}
	return Alphabet[(32-sum%32)%32], nil
}

// CheckOK reports whether a key (date + random + check, no hyphen) carries a
// valid check symbol. It does not check the shape; use Normalise for that.
func CheckOK(key string) bool {
	if len(key) < 2 {
		return false
	}
	sum, ok := luhnSum(key, false)
	return ok && sum%32 == 0
}

// Normalise turns typed, scanned or path input into the 21-symbol lookup key:
// uppercase, hyphens and spaces removed, O→0 and I/L→1. ok is false when the
// result is not 8 digits followed by 13 Crockford symbols. The check symbol is
// not verified here: a lookup uses all 21 symbols whether or not it is valid
// (ADR 0003); use CheckOK to tell "looks mistyped" from "unknown".
func Normalise(input string) (key string, ok bool) {
	if len(input) > 64 {
		return "", false
	}
	var b strings.Builder
	b.Grow(KeyLen)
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
		b.WriteByte(c)
	}
	key = b.String()
	if !wellFormedKey(key) {
		return "", false
	}
	return key, true
}

func wellFormedKey(key string) bool {
	if len(key) != KeyLen {
		return false
	}
	for i := 0; i < DateLen; i++ {
		if key[i] < '0' || key[i] > '9' {
			return false
		}
	}
	for i := DateLen; i < KeyLen; i++ {
		if codePoint[key[i]] < 0 {
			return false
		}
	}
	return true
}

// Canonical returns the canonical form of a well-formed key: the date, a
// hyphen, then the 13 remaining symbols.
func Canonical(key string) string {
	if len(key) != KeyLen {
		return key
	}
	return key[:DateLen] + "-" + key[DateLen:]
}

// Key returns the 21-symbol lookup key of a canonical slug.
func Key(canonical string) string {
	return strings.ReplaceAll(canonical, "-", "")
}

// Valid reports whether s is a slug in canonical form (hyphen after the date,
// uppercase, Crockford symbols) with a valid check symbol. This is what a
// sidecar's `slug` field must hold.
func Valid(s string) bool {
	if len(s) != CanonicalLen || s[DateLen] != '-' {
		return false
	}
	key := s[:DateLen] + s[DateLen+1:]
	return wellFormedKey(key) && CheckOK(key)
}

// ErrBadDate is returned when a date can't be derived for minting.
var ErrBadDate = errors.New("slug: cannot derive the slug date")

// DatePart derives the 8 date digits from recorded_at at its precision
// (sidecar-schema §1.1). The calendar date is taken in t's own offset, never
// in UTC. For "unknown", t must be nil and the result is 00000000.
func DatePart(t *time.Time, precision string) (string, error) {
	if precision == PrecisionUnknown {
		if t != nil {
			return "", fmt.Errorf("%w: precision %q requires no recorded_at", ErrBadDate, precision)
		}
		return "00000000", nil
	}
	if t == nil {
		return "", fmt.Errorf("%w: precision %q requires recorded_at", ErrBadDate, precision)
	}
	y, m, d := t.Date()
	if y < 1 || y > 9999 {
		return "", fmt.Errorf("%w: year %d out of range", ErrBadDate, y)
	}
	switch precision {
	case PrecisionExact, PrecisionDay:
		return fmt.Sprintf("%04d%02d%02d", y, int(m), d), nil
	case PrecisionMonth:
		return fmt.Sprintf("%04d%02d00", y, int(m)), nil
	case PrecisionYear, PrecisionDecade:
		return fmt.Sprintf("%04d0000", y), nil
	}
	return "", fmt.Errorf("%w: unknown precision %q", ErrBadDate, precision)
}

// RandomPart returns 12 Crockford symbols built from 60 bits read from r.
func RandomPart(r io.Reader) (string, error) {
	var buf [8]byte
	if _, err := io.ReadFull(r, buf[:]); err != nil {
		return "", fmt.Errorf("slug: reading random bits: %w", err)
	}
	v := binary.BigEndian.Uint64(buf[:]) & (1<<60 - 1)
	out := make([]byte, RandomLen)
	for i := RandomLen - 1; i >= 0; i-- {
		out[i] = Alphabet[v&31]
		v >>= 5
	}
	return string(out), nil
}

// FromParts builds the canonical slug from 8 date digits and 12 random
// symbols, appending the check symbol.
func FromParts(date, random string) (string, error) {
	if len(date) != DateLen || len(random) != RandomLen {
		return "", fmt.Errorf("slug: want %d date digits and %d random symbols", DateLen, RandomLen)
	}
	data := date + random
	check, err := CheckSymbol(data)
	if err != nil {
		return "", err
	}
	return date + "-" + random + string(check), nil
}

// Mint returns a new canonical slug for a memory recorded at t with the given
// precision, drawing the random part from r (crypto/rand when r is nil).
func Mint(t *time.Time, precision string, r io.Reader) (string, error) {
	if r == nil {
		r = rand.Reader
	}
	date, err := DatePart(t, precision)
	if err != nil {
		return "", err
	}
	random, err := RandomPart(r)
	if err != nil {
		return "", err
	}
	return FromParts(date, random)
}
