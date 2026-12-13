package uploads

import (
	"encoding/base64"
	"strings"
	"testing"
	"time"
)

const sha = "26b6da4aac54c89cc177f7fa80c006b4cb584fee539aa0b80b5f57f7916b1c07"

func b64(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }

// header builds an Upload-Metadata value from key/value pairs, in order.
func header(kv ...string) string {
	var parts []string
	for i := 0; i+1 < len(kv); i += 2 {
		parts = append(parts, kv[i]+" "+b64(kv[i+1]))
	}
	return strings.Join(parts, ",")
}

// The worked example of api.md §3.3, verbatim.
func TestParseHeaderAPIExample(t *testing.T) {
	h := "sha256 MjZiNmRhNGFhYzU0Yzg5Y2MxNzdmN2ZhODBjMDA2YjRjYjU4NGZlZTUzOWFhMGI4MGI1ZjU3Zjc5MTZiMWMwNw==,recorded_at MjAyNi0xMi0xMlQxNTowNDoxMiswMTowMA==,recorded_at_precision ZXhhY3Q=,filename VklEXzIwMjYxMjEyXzE1MDQxMi5tcDQ="
	pairs, err := ParseHeader(h)
	if err != nil {
		t.Fatal(err)
	}
	md, err := FromMap(pairs)
	if err != nil {
		t.Fatal(err)
	}
	if md.SHA256 != sha || md.Precision != "exact" || md.Filename != "VID_20261212_150412.mp4" ||
		md.RecordedAt == nil || md.RecordedAt.Format(time.RFC3339) != "2026-12-12T15:04:12+01:00" {
		t.Fatalf("metadata = %+v", md)
	}
	st := md.Stored("01M9NAMB64H3M6P0R2S8T4V5W7")
	if st[keyDevice] != "01M9NAMB64H3M6P0R2S8T4V5W7" || st[KeySHA256] != sha || st[KeyRecordedAt] != "2026-12-12T15:04:12+01:00" {
		t.Fatalf("stored = %v", st)
	}
	// What is stored validates again, as finalise reads it.
	if again, err := FromMap(st); err != nil || again.SHA256 != sha || !again.RecordedAt.Equal(*md.RecordedAt) {
		t.Fatalf("stored metadata does not round-trip: %+v %v", again, err)
	}
}

func TestParseHeaderRejects(t *testing.T) {
	for _, c := range []struct {
		name, header, key string
	}{
		{"bad base64", "sha256 not*base64", "sha256"},
		{"missing padding", "filename " + strings.TrimRight(b64("ab"), "="), "filename"},
		{"two spaces", "filename " + b64("a") + " " + b64("b"), "filename"},
		{"duplicate key", header("filename", "a", "filename", "b"), "filename"},
		{"not UTF-8", "filename " + base64.StdEncoding.EncodeToString([]byte{0xff, 0xfe}), "filename"},
		{"empty pair", header("sha256", sha) + ",,filename " + b64("a"), ""},
		{"trailing comma", header("sha256", sha) + ",", ""},
		{"a lone comma", " , ", ""},
		{"control character in key", "file\x01name " + b64("a"), ""},
		{"non-ASCII key", "fïlename " + b64("a"), ""},
		{"URL-safe alphabet", "filename " + base64.URLEncoding.EncodeToString([]byte("??>")), "filename"},
	} {
		_, err := ParseHeader(c.header)
		if err == nil || err.Key != c.key {
			t.Errorf("%s: err = %v, want key %q", c.name, err, c.key)
		}
	}
	// Spaces around pairs are allowed; a key alone is the empty value.
	pairs, err := ParseHeader(" sha256 " + b64(sha) + " , note ,filename " + b64("x"))
	if err != nil || pairs["sha256"] != sha || pairs["note"] != "" || pairs["filename"] != "x" {
		t.Fatalf("pairs = %v, %v", pairs, err)
	}
}

func TestFromMap(t *testing.T) {
	ok := func(kv ...string) Metadata {
		t.Helper()
		m := map[string]string{}
		for i := 0; i+1 < len(kv); i += 2 {
			m[kv[i]] = kv[i+1]
		}
		md, err := FromMap(m)
		if err != nil {
			t.Fatalf("%v: %v", kv, err)
		}
		return md
	}
	bad := func(key string, kv ...string) {
		t.Helper()
		m := map[string]string{}
		for i := 0; i+1 < len(kv); i += 2 {
			m[kv[i]] = kv[i+1]
		}
		if _, err := FromMap(m); err == nil || err.Key != key {
			t.Errorf("%v: err = %v, want key %s", kv, err, key)
		}
	}

	// Upper-case hex is lowercased; Z and fractions are accepted; unknown
	// keys are ignored; the file name keeps its last segment.
	md := ok("sha256", strings.ToUpper(sha), "recorded_at", "2026-12-12T14:04:12.734Z", "filename", `C:\DCIM\Camera/VID 1.mp4`, "future_key", "x")
	if md.SHA256 != sha || md.Precision != "exact" || md.Filename != "VID 1.mp4" || md.RecordedAt.UTC().Hour() != 14 {
		t.Fatalf("%+v", md)
	}
	if md := ok("sha256", sha, "recorded_at_precision", "unknown"); md.RecordedAt != nil || md.Precision != "unknown" {
		t.Fatalf("unknown precision: %+v", md)
	}
	if md := ok("sha256", sha, "recorded_at_precision", "unknown", "recorded_at", ""); md.RecordedAt != nil {
		t.Fatal("an empty recorded_at counts as absent")
	}
	if md := ok("sha256", sha, "recorded_at", "1987-06-01T00:00:00+02:00", "recorded_at_precision", "month"); md.Precision != "month" {
		t.Fatalf("month: %+v", md)
	}
	if md := ok("sha256", sha, "recorded_at", "2026-12-12T15:04:12+01:00", "filename", strings.Repeat("ä", 200)); len(md.Filename) > 255 {
		t.Fatalf("filename not truncated: %d bytes", len(md.Filename))
	}

	bad("sha256")
	bad("sha256", "sha256", "", "recorded_at", "2026-12-12T15:04:12+01:00")
	bad("sha256", "sha256", sha[:63], "recorded_at", "2026-12-12T15:04:12+01:00")
	bad("sha256", "sha256", sha+"0", "recorded_at", "2026-12-12T15:04:12+01:00")
	bad("sha256", "sha256", "g"+sha[1:], "recorded_at", "2026-12-12T15:04:12+01:00")
	bad("recorded_at", "sha256", sha)
	bad("recorded_at", "sha256", sha, "recorded_at_precision", "day")
	bad("recorded_at", "sha256", sha, "recorded_at", "2026-12-12T15:04:12")  // no offset
	bad("recorded_at", "sha256", sha, "recorded_at", "2026-12-12")           // a date only
	bad("recorded_at", "sha256", sha, "recorded_at", "12/12/2026 15:04")     // not RFC 3339
	bad("recorded_at", "sha256", sha, "recorded_at", "0000-06-01T00:00:00Z") // no slug date for year 0
	bad("recorded_at", "sha256", sha, "recorded_at", "2026-12-12T15:04:12Z", "recorded_at_precision", "unknown")
	bad("recorded_at_precision", "sha256", sha, "recorded_at", "2026-12-12T15:04:12Z", "recorded_at_precision", "fortnight")
	bad("recorded_at_precision", "sha256", sha, "recorded_at", "2026-12-12T15:04:12Z", "recorded_at_precision", "Exact")
}
