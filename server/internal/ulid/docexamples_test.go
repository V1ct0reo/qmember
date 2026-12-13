package ulid

import (
	"testing"
	"time"
)

// The example IDs in sidecar-schema.md and api.md encode their ingest instant;
// the media/<YYYY>/<MM>/ directory derives from it.
func TestDocExampleIDsEncodeIngestTime(t *testing.T) {
	cases := map[string]string{
		"01M9NB4PXRV8N2QK4R7T1W9XAB": "2026-12-12T14:40:03Z", // ingested_at 15:40:03+01:00
		"01M9QATDR5B4C6D8E2F1G3H5J7": "2026-12-13T09:12:55Z", // ingested_at 10:12:55+01:00
		"01M9NAMB64H3M6P0R2S8T4V5W7": "2026-12-12T14:31:07Z", // device paired_at 15:31:07+01:00
	}
	for id, want := range cases {
		got, err := Time(id)
		if err != nil {
			t.Fatal(err)
		}
		w, _ := time.Parse(time.RFC3339, want)
		if !got.Truncate(time.Second).Equal(w) {
			t.Errorf("Time(%s) = %v, want %v", id, got.UTC(), w)
		}
	}
}
