// Package uploads is the tus upload area in var/incoming/ (api.md §3.3,
// ADR 0008, sidecar-schema §6): the Upload-Metadata contract, tusd's file
// store and its locks, which device owns an upload, and expiry.
//
// The HTTP side (authentication, the JSON rejections in front of tusd, and
// finalise) is in package admin.
package uploads

import (
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/V1ct0reo/qmember/server/internal/ingest"
	"github.com/V1ct0reo/qmember/server/internal/sidecar"
	"github.com/V1ct0reo/qmember/server/internal/slug"
)

// Upload-Metadata keys (api.md §3.3).
const (
	KeySHA256     = "sha256"
	KeyRecordedAt = "recorded_at"
	KeyPrecision  = "recorded_at_precision"
	KeyFilename   = "filename"
	// keyDevice is written by the server, never taken from the client: the
	// device that created the upload (api.md §3.3 "Ownership").
	keyDevice = "qmember_device"
)

// Metadata is a validated Upload-Metadata: the file's facts, declared at
// creation and used by finalise.
type Metadata struct {
	// SHA256 is the declared hash, lowercase hex.
	SHA256 string
	// RecordedAt is nil exactly when Precision is "unknown". It keeps the
	// client's offset (the slug's date is the calendar date in it).
	RecordedAt *time.Time
	Precision  string
	// Filename is the client's file name, cleaned (last path segment, at
	// most 255 bytes); "" if none was sent.
	Filename string
}

// MetadataError is a rejected Upload-Metadata (400 invalid_metadata,
// api.md §2.3). Key names the offending key; it is empty when the header
// has a pair without a usable key.
type MetadataError struct {
	Key    string
	Reason string
}

func (e *MetadataError) Error() string {
	if e.Key == "" {
		return "Upload-Metadata: " + e.Reason
	}
	return fmt.Sprintf("Upload-Metadata %s: %s", e.Key, e.Reason)
}

// ParseHeader decodes an Upload-Metadata header as tus 1.0.0 defines it and
// api.md §3.3 requires: comma-separated pairs of a key and a value
// separated by one space, each value standard base64 with padding of UTF-8
// text. A key alone has the empty value. Keys must be unique. Unlike tusd's
// own parser, which silently drops a pair it can't decode, every malformed
// pair is an error, so a bad value is refused at creation and never becomes
// a missing one.
//
// Values are returned, never logged (api.md §2.7).
func ParseHeader(h string) (map[string]string, *MetadataError) {
	out := map[string]string{}
	if strings.TrimSpace(h) == "" {
		return out, nil
	}
	for _, elem := range strings.Split(h, ",") {
		elem = strings.Trim(elem, " \t")
		key, value, _ := strings.Cut(elem, " ")
		if key == "" {
			return nil, &MetadataError{Reason: "a pair has no key"}
		}
		for _, c := range key {
			if c <= ' ' || c >= 0x7f {
				return nil, &MetadataError{Reason: "a key holds a character other than printable ASCII"}
			}
		}
		if _, dup := out[key]; dup {
			return nil, &MetadataError{Key: key, Reason: "the key appears twice"}
		}
		dec, err := base64.StdEncoding.Strict().DecodeString(value)
		if err != nil || strings.ContainsAny(value, "\r\n") {
			return nil, &MetadataError{Key: key, Reason: "the value is not standard base64 with padding"}
		}
		if !utf8.Valid(dec) {
			return nil, &MetadataError{Key: key, Reason: "the value is not UTF-8 text"}
		}
		out[key] = string(dec)
	}
	return out, nil
}

// FromMap validates decoded metadata against api.md §3.3. Unknown keys are
// ignored (§2.6); an empty value counts as absent.
//
//   - sha256: required, 64 hexadecimal characters (lowercased here).
//   - recorded_at_precision: exact (default), day, month, year, decade or
//     unknown.
//   - recorded_at: required unless the precision is unknown, and then it
//     must be absent. RFC 3339 with an offset; Z and fractional seconds are
//     accepted (the fraction is dropped when it is stored). Its date must
//     give a slug date (years 1 to 9999).
//   - filename: optional; the last path segment is kept, at most 255 bytes.
func FromMap(m map[string]string) (Metadata, *MetadataError) {
	var md Metadata
	sha := strings.ToLower(m[KeySHA256])
	if sha == "" {
		return md, &MetadataError{Key: KeySHA256, Reason: "required"}
	}
	if _, err := hex.DecodeString(sha); err != nil || len(sha) != 64 {
		return md, &MetadataError{Key: KeySHA256, Reason: "must be 64 hexadecimal characters"}
	}
	md.SHA256 = sha

	md.Precision = m[KeyPrecision]
	if md.Precision == "" {
		md.Precision = slug.PrecisionExact
	}
	if !slug.KnownPrecision(md.Precision) {
		return md, &MetadataError{Key: KeyPrecision, Reason: "must be exact, day, month, year, decade or unknown"}
	}

	ra := m[KeyRecordedAt]
	switch {
	case md.Precision == slug.PrecisionUnknown && ra != "":
		return md, &MetadataError{Key: KeyRecordedAt, Reason: "must be absent when the precision is unknown"}
	case md.Precision == slug.PrecisionUnknown:
	case ra == "":
		return md, &MetadataError{Key: KeyRecordedAt, Reason: "required unless the precision is unknown"}
	default:
		t, err := sidecar.ParseTime(ra)
		if err != nil {
			return md, &MetadataError{Key: KeyRecordedAt, Reason: "must be RFC 3339 with an offset"}
		}
		if _, err := slug.DatePart(&t, md.Precision); err != nil {
			return md, &MetadataError{Key: KeyRecordedAt, Reason: "the year must be between 1 and 9999"}
		}
		md.RecordedAt = &t
	}

	md.Filename = ingest.CleanFilename(m[KeyFilename])
	return md, nil
}

// Stored is what the server keeps with an upload: the validated values in
// canonical form, plus the owning device. Nothing the client sent beyond
// the known keys is kept, so a client can't set the owner.
func (md Metadata) Stored(device string) map[string]string {
	out := map[string]string{
		KeySHA256:    md.SHA256,
		KeyPrecision: md.Precision,
		keyDevice:    device,
	}
	if md.RecordedAt != nil {
		out[KeyRecordedAt] = md.RecordedAt.Format(time.RFC3339Nano)
	}
	if md.Filename != "" {
		out[KeyFilename] = md.Filename
	}
	return out
}
