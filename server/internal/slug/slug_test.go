package slug

import (
	"bytes"
	"crypto/rand"
	"strings"
	"testing"
	"time"
)

// The ADR 0003 test vectors, verbatim.
var adr0003Vectors = []struct {
	data  string // 20 data symbols, shown with hyphen
	check byte
	full  string
}{
	{"20261212-000000000000", '6', "20261212-0000000000006"},
	{"20261212-ZZZZZZZZZZZZ", 'J', "20261212-ZZZZZZZZZZZZJ"},
	{"20261212-7Q2M9XHP4RT0", 'M', "20261212-7Q2M9XHP4RT0M"},
	{"19870600-4K8D2W5NB3XG", '4', "19870600-4K8D2W5NB3XG4"},
	{"19870000-M1RZ6T0Q9HCE", 'C', "19870000-M1RZ6T0Q9HCEC"},
	{"20261212-0Z2M9XHP4RT0", 'B', "20261212-0Z2M9XHP4RT0B"},
}

func TestADR0003Vectors(t *testing.T) {
	for _, v := range adr0003Vectors {
		data := strings.ReplaceAll(v.data, "-", "")
		got, err := CheckSymbol(data)
		if err != nil {
			t.Fatalf("CheckSymbol(%s): %v", v.data, err)
		}
		if got != v.check {
			t.Errorf("CheckSymbol(%s) = %c, ADR 0003 says %c", v.data, got, v.check)
		}
		full, err := FromParts(data[:8], data[8:])
		if err != nil {
			t.Fatal(err)
		}
		if full != v.full {
			t.Errorf("FromParts(%s) = %s, ADR 0003 says %s", v.data, full, v.full)
		}
		if !Valid(v.full) {
			t.Errorf("Valid(%s) = false", v.full)
		}
		if !CheckOK(Key(v.full)) {
			t.Errorf("CheckOK(%s) = false", v.full)
		}
	}
}

// ADR 0003 documents one blind spot: the adjacent transposition 0Z <-> Z0. CI
// asserts it so nobody "fixes" the algorithm silently.
func TestADR0003KnownMiss(t *testing.T) {
	if !Valid("20261212-0Z2M9XHP4RT0B") {
		t.Fatal("20261212-0Z2M9XHP4RT0B must validate")
	}
	if !Valid("20261212-Z02M9XHP4RT0B") {
		t.Fatal("the documented 0Z<->Z0 miss: 20261212-Z02M9XHP4RT0B must also validate")
	}
}

// Every single-symbol substitution and every adjacent transposition except
// 0Z<->Z0 is detected (ADR 0003, "Verified exhaustively"). Checked on the
// schema example vector.
func TestChecksumDetectsTypos(t *testing.T) {
	key := Key("20261212-7Q2M9XHP4RT0M")
	for i := 0; i < len(key); i++ {
		for j := 0; j < len(Alphabet); j++ {
			if Alphabet[j] == key[i] {
				continue
			}
			mut := key[:i] + string(Alphabet[j]) + key[i+1:]
			if CheckOK(mut) {
				t.Errorf("substitution at %d (%c→%c) not detected", i, key[i], Alphabet[j])
			}
		}
	}
	for a := 0; a < len(Alphabet); a++ {
		for b := 0; b < len(Alphabet); b++ {
			if a == b {
				continue
			}
			pair := string(Alphabet[a]) + string(Alphabet[b])
			base := "20261212" + pair + "2M9XHP4RT0"
			c, err := CheckSymbol(base)
			if err != nil {
				t.Fatal(err)
			}
			swapped := "20261212" + string(Alphabet[b]) + string(Alphabet[a]) + "2M9XHP4RT0" + string(c)
			miss := CheckOK(swapped)
			known := pair == "0Z" || pair == "Z0"
			if miss != known {
				t.Errorf("transposition %s: detected=%v, want detected=%v", pair, !miss, !known)
			}
		}
	}
}

func TestNormalise(t *testing.T) {
	const want = "202612127Q2M9XHP4RT0M"
	same := []string{
		"20261212-7Q2M9XHP4RT0M",
		"20261212-7q2m9xhp4rt0m",
		"202612127Q2M9XHP4RT0M",
		"2O26I2I2-7Q2M9XHP4RT0M", // the api.md §4.1 example (O→0, I→1)
		"2o26l2i2 7q2m9xhp4rtom", // lowercase look-alikes, space instead of hyphen
		"2026-1212-7Q2M-9XHP-4RT0M",
		"  20261212 - 7Q2M9XHP4RT0M ",
	}
	for _, in := range same {
		got, ok := Normalise(in)
		if !ok || got != want {
			t.Errorf("Normalise(%q) = %q, %v; want %q", in, got, ok, want)
		}
	}
	bad := []string{
		"",
		"20261212-7Q2M9XHP4RT0",    // 20 symbols
		"20261212-7Q2M9XHP4RT0MM",  // 22 symbols
		"2026121A-7Q2M9XHP4RT0M",   // letter in the date
		"20261212-7Q2M9XHP4RT0U",   // U is not Crockford
		"20261212_7Q2M9XHP4RT0M",   // underscore is not stripped
		"20261212-7Q2M9XHP4RT0M\n", // control character
		"20261212-7Q2M9XHP4RT0Ä",
		strings.Repeat("-", 60) + "20261212-7Q2M9XHP4RT0M", // over 64 characters
	}
	for _, in := range bad {
		if got, ok := Normalise(in); ok {
			t.Errorf("Normalise(%q) = %q, ok; want malformed", in, got)
		}
	}
	// A well-formed key with a bad check symbol normalises (lookup uses all 21
	// symbols) but fails CheckOK ("looks mistyped").
	key, ok := Normalise("20261212-7Q2M9XHP4RT0N")
	if !ok {
		t.Fatal("well-formed key with a bad check symbol must normalise")
	}
	if CheckOK(key) {
		t.Fatal("bad check symbol must fail CheckOK")
	}
	if Canonical(want) != "20261212-7Q2M9XHP4RT0M" {
		t.Fatalf("Canonical = %s", Canonical(want))
	}
}

func TestValidRejectsNonCanonical(t *testing.T) {
	for _, s := range []string{
		"202612127Q2M9XHP4RT0M",  // no hyphen
		"20261212-7q2m9xhp4rt0m", // lowercase
		"20261212-7Q2M9XHP4RT0N", // bad check
		"2026121-27Q2M9XHP4RT0M", // hyphen misplaced
	} {
		if Valid(s) {
			t.Errorf("Valid(%q) = true", s)
		}
	}
}

func mustTime(t *testing.T, s string) *time.Time {
	t.Helper()
	tm, err := time.Parse(time.RFC3339, s)
	if err != nil {
		t.Fatal(err)
	}
	return &tm
}

func TestDatePartPerPrecision(t *testing.T) {
	cases := []struct {
		at        string
		precision string
		want      string
	}{
		{"2026-12-12T15:04:12+01:00", PrecisionExact, "20261212"},
		{"2026-12-12T00:00:00+01:00", PrecisionDay, "20261212"},
		{"1987-06-01T00:00:00+02:00", PrecisionMonth, "19870600"},
		{"1987-01-01T00:00:00+01:00", PrecisionYear, "19870000"},
		{"1980-01-01T00:00:00+01:00", PrecisionDecade, "19800000"},
		// The calendar date in the timestamp's own offset, not UTC: this
		// instant is 2026-12-12 23:30 UTC but 13 December in +02:00.
		{"2026-12-13T01:30:00+02:00", PrecisionExact, "20261213"},
		// And the other way round: 12 December in -08:00, 13 December in UTC.
		{"2026-12-12T20:00:00-08:00", PrecisionExact, "20261212"},
		{"2026-12-12T23:59:59Z", PrecisionExact, "20261212"},
	}
	for _, c := range cases {
		got, err := DatePart(mustTime(t, c.at), c.precision)
		if err != nil || got != c.want {
			t.Errorf("DatePart(%s, %s) = %q, %v; want %q", c.at, c.precision, got, err, c.want)
		}
	}
	got, err := DatePart(nil, PrecisionUnknown)
	if err != nil || got != "00000000" {
		t.Errorf("DatePart(nil, unknown) = %q, %v", got, err)
	}
	if _, err := DatePart(mustTime(t, "2026-12-12T15:04:12+01:00"), PrecisionUnknown); err == nil {
		t.Error("unknown precision with a recorded_at must fail")
	}
	if _, err := DatePart(nil, PrecisionExact); err == nil {
		t.Error("exact precision without recorded_at must fail")
	}
	if _, err := DatePart(mustTime(t, "2026-12-12T15:04:12+01:00"), "fortnight"); err == nil {
		t.Error("an unknown precision must fail at minting")
	}
}

func TestMint(t *testing.T) {
	// Deterministic random part: 8 bytes whose low 60 bits encode the vector's
	// random symbols reproduce the vector.
	data := "7Q2M9XHP4RT0"
	var v uint64
	for i := 0; i < len(data); i++ {
		v = v<<5 | uint64(strings.IndexByte(Alphabet, data[i]))
	}
	buf := make([]byte, 8)
	for i := 7; i >= 0; i-- {
		buf[i] = byte(v)
		v >>= 8
	}
	buf[0] |= 0xF0 // the top 4 bits are discarded
	got, err := Mint(mustTime(t, "2026-12-12T15:04:12+01:00"), PrecisionExact, bytes.NewReader(buf))
	if err != nil {
		t.Fatal(err)
	}
	if got != "20261212-7Q2M9XHP4RT0M" {
		t.Fatalf("Mint = %s, want the ADR 0003 vector", got)
	}

	seen := map[string]bool{}
	for i := 0; i < 1000; i++ {
		s, err := Mint(nil, PrecisionUnknown, rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		if !Valid(s) || !strings.HasPrefix(s, "00000000-") {
			t.Fatalf("Mint produced %q", s)
		}
		if seen[s] {
			t.Fatalf("duplicate slug %s", s)
		}
		seen[s] = true
	}
}
