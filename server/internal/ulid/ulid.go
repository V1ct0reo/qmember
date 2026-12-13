// Package ulid makes and parses ULIDs: a 48-bit millisecond timestamp and 80
// random bits, written as 26 uppercase Crockford base32 characters. Memory and
// device IDs are ULIDs (sidecar-schema §1, api.md §2.1).
package ulid

import (
	"crypto/rand"
	"errors"
	"io"
	"time"
)

const alphabet = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"

// Len is the length of a ULID string.
const Len = 26

var decode [256]int8

func init() {
	for i := range decode {
		decode[i] = -1
	}
	for i := 0; i < len(alphabet); i++ {
		decode[alphabet[i]] = int8(i)
	}
}

// New returns the ULID for t with 80 random bits from r (crypto/rand when r is
// nil).
func New(t time.Time, r io.Reader) (string, error) {
	if r == nil {
		r = rand.Reader
	}
	ms := t.UnixMilli()
	if ms < 0 || ms >= 1<<48 {
		return "", errors.New("ulid: time out of range")
	}
	var b [16]byte
	for i := 5; i >= 0; i-- {
		b[i] = byte(ms)
		ms >>= 8
	}
	if _, err := io.ReadFull(r, b[6:]); err != nil {
		return "", err
	}
	return encode(b), nil
}

// encode writes 128 bits as 26 symbols; the first symbol carries the top 3 bits.
func encode(b [16]byte) string {
	out := make([]byte, Len)
	// Treat b as a big-endian 128-bit number and emit 5 bits at a time from the
	// least significant end.
	var hi, lo uint64
	for i := 0; i < 8; i++ {
		hi = hi<<8 | uint64(b[i])
		lo = lo<<8 | uint64(b[8+i])
	}
	for i := Len - 1; i >= 0; i-- {
		out[i] = alphabet[lo&31]
		lo = lo>>5 | (hi&31)<<59
		hi >>= 5
	}
	return string(out)
}

// Valid reports whether s is a ULID in canonical (uppercase) form.
func Valid(s string) bool {
	if len(s) != Len {
		return false
	}
	for i := 0; i < Len; i++ {
		if decode[s[i]] < 0 {
			return false
		}
	}
	// 26 symbols hold 130 bits; a ULID uses 128, so the first symbol is 0–7.
	return decode[s[0]] <= 7
}

// Time returns the timestamp encoded in a ULID.
func Time(s string) (time.Time, error) {
	if !Valid(s) {
		return time.Time{}, errors.New("ulid: invalid")
	}
	// The 26 symbols are a 130-bit number whose top 2 bits are zero. The first
	// 10 symbols are its bits 129..80: two zero bits, then the 48-bit timestamp.
	var v uint64
	for i := 0; i < 10; i++ {
		v = v<<5 | uint64(decode[s[i]])
	}
	return time.UnixMilli(int64(v)), nil
}
