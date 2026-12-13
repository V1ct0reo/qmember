package ulid

import (
	"bytes"
	"testing"
	"time"
)

func TestRoundTrip(t *testing.T) {
	tm := time.Date(2026, 12, 12, 14, 40, 3, 123_000_000, time.UTC)
	id, err := New(tm, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !Valid(id) {
		t.Fatalf("%s not valid", id)
	}
	got, err := Time(id)
	if err != nil || !got.Equal(tm) {
		t.Fatalf("Time(%s) = %v, %v; want %v", id, got, err, tm)
	}
}

// Known encoding from the ULID spec's reference implementation: the timestamp
// 1469918176385 with zero entropy encodes as 01ARYZ6S41 + 16 zeros.
func TestKnownEncoding(t *testing.T) {
	id, err := New(time.UnixMilli(1469918176385), bytes.NewReader(make([]byte, 10)))
	if err != nil {
		t.Fatal(err)
	}
	if id != "01ARYZ6S410000000000000000" {
		t.Fatalf("got %s", id)
	}
	max, err := New(time.UnixMilli(1<<48-1), bytes.NewReader(bytes.Repeat([]byte{0xFF}, 10)))
	if err != nil {
		t.Fatal(err)
	}
	if max != "7ZZZZZZZZZZZZZZZZZZZZZZZZZ" {
		t.Fatalf("got %s", max)
	}
}

func TestValid(t *testing.T) {
	for _, s := range []string{"01M9NB4PXRV8N2QK4R7T1W9XAB", "01M9QATDR5B4C6D8E2F1G3H5J7"} {
		if !Valid(s) {
			t.Errorf("Valid(%s) = false", s)
		}
	}
	for _, s := range []string{"", "01m9nb4pxrv8n2qk4r7t1w9xab", "81M9NB4PXRV8N2QK4R7T1W9XAB", "01M9NB4PXRV8N2QK4R7T1W9XAU", "01M9NB4PXRV8N2QK4R7T1W9XA"} {
		if Valid(s) {
			t.Errorf("Valid(%s) = true", s)
		}
	}
}
