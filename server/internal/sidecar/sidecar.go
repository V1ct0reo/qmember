// Package sidecar reads and writes memory.json, the system of record for a
// memory (sidecar-schema.md v1, frozen 2026-12-13; ADR 0005).
package sidecar

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/V1ct0reo/qmember/server/internal/dataroot"
	"github.com/V1ct0reo/qmember/server/internal/slug"
	"github.com/V1ct0reo/qmember/server/internal/ulid"
)

// SchemaMemoryV1 is the only memory schema this server reads and writes.
const SchemaMemoryV1 = "qmember/memory/v1"

// FileName is the sidecar's name inside a memory directory.
const FileName = "memory.json"

// TimeLayout is how every timestamp is written: seconds and a numeric offset,
// never "Z" (sidecar-schema §1, api.md §2.1).
const TimeLayout = "2006-01-02T15:04:05-07:00"

// Kinds. image and document are v1.x additions (ADR 0024).
const (
	KindVideo    = "video"
	KindAudio    = "audio"
	KindImage    = "image"
	KindDocument = "document"
)

// contentTypes is the content_type column of the type whitelist
// (sidecar-schema §1.2), per kind. The value says whether the type is
// inline: handed to a browser under its own name to play or show. HEIC and
// office files are archived and offered as downloads only (ADR 0024 §4).
var contentTypes = map[string]map[string]bool{
	KindVideo: {"video/mp4": true, "video/webm": true, "video/ogg": true},
	KindAudio: {"audio/mp4": true, "audio/webm": true, "audio/mpeg": true, "audio/wav": true, "audio/flac": true, "audio/ogg": true},
	KindImage: {"image/jpeg": true, "image/png": true, "image/webp": true, "image/gif": true, "image/avif": true, "image/heic": false},
	KindDocument: {
		"application/pdf":                                                           true,
		"text/plain; charset=utf-8":                                                 true,
		"application/vnd.oasis.opendocument.text":                                   false,
		"application/vnd.oasis.opendocument.spreadsheet":                            false,
		"application/vnd.oasis.opendocument.presentation":                           false,
		"application/vnd.openxmlformats-officedocument.wordprocessingml.document":   false,
		"application/vnd.openxmlformats-officedocument.spreadsheetml.sheet":         false,
		"application/vnd.openxmlformats-officedocument.presentationml.presentation": false,
	},
}

// WhitelistedType reports whether contentType is on the type whitelist for
// kind (sidecar-schema §1.2). It is false for every kind this version
// doesn't know.
func WhitelistedType(kind, contentType string) bool {
	_, ok := contentTypes[kind][contentType]
	return ok
}

// KnownKind reports whether kind is one this version writes and checks.
func KnownKind(kind string) bool {
	_, ok := contentTypes[kind]
	return ok
}

// Inline reports whether the original may be handed to a browser to play or
// show: its kind and content_type are a whitelist row marked inline. Any
// other memory (a kind this version doesn't know, a HEIC photo, an office
// file) is offered as a download only (sidecar-schema §1.2, §4).
func (m *Memory) Inline() bool { return contentTypes[m.Kind][m.ContentType] }

// Link states (sidecar-schema §1.4). Any other value is treated as removed.
const (
	StateActive  = "active"
	StateRemoved = "removed"
)

// UploadedByOwner is the archive owner's handle, the uploader of everything
// imported or uploaded by the owner (and of every memory before M1b).
const UploadedByOwner = "owner"

// ErrUnknownSchema is returned for a sidecar whose schema this reader does not
// know. Readers reject unknown majors (sidecar-schema §4).
var ErrUnknownSchema = errors.New("sidecar: unknown schema")

// Memory is memory.json v1. Field order follows the schema's worked example.
// Fields this version doesn't know are kept in Extra and written back
// unchanged, so rewriting a v1.x sidecar (e.g. a link-state change) never
// drops a newer writer's additions.
type Memory struct {
	Schema           string   `json:"schema"`
	ID               string   `json:"id"`
	Slug             string   `json:"slug"`
	SHA256           string   `json:"sha256"`
	OriginalFile     string   `json:"original_file"`
	OriginalFilename string   `json:"original_filename,omitempty"`
	Kind             string   `json:"kind"`
	ContentType      string   `json:"content_type"`
	ProbedContainer  string   `json:"probed_container"`
	SizeBytes        int64    `json:"size_bytes"`
	DurationSeconds  *float64 `json:"duration_seconds,omitempty"`
	Title            string   `json:"title"`
	// TitleOrigin (v1.x, ADR 0027): the title began as a model's draft that
	// somebody accepted. Absent for a title somebody wrote.
	TitleOrigin *Origin `json:"title_origin,omitempty"`
	Note        string  `json:"note,omitempty"`
	// NoteBy (v1.x, ADR 0025) is the handle of the member who last wrote
	// Note. Absent means the uploader.
	NoteBy              string   `json:"note_by,omitempty"`
	RecordedAt          *string  `json:"recorded_at"`
	RecordedAtPrecision string   `json:"recorded_at_precision"`
	DateLabel           string   `json:"date_label,omitempty"`
	People              []string `json:"people,omitempty"`
	// Tags (v1.x, ADR 0025) are free words, lower case.
	Tags       []string `json:"tags,omitempty"`
	Place      string   `json:"place,omitempty"`
	Source     string   `json:"source,omitempty"`
	OwnerNote  string   `json:"owner_note,omitempty"`
	IngestedAt string   `json:"ingested_at"`
	UploadedBy string   `json:"uploaded_by"`
	// AlsoUploadedBy (v1.x, ADR 0023 §6): handles of members who finalised
	// the same bytes later.
	AlsoUploadedBy []string    `json:"also_uploaded_by,omitempty"`
	Groups         []string    `json:"groups"`
	LinkState      LinkState   `json:"link_state"`
	Derivative     *Derivative `json:"derivative,omitempty"`
	// Poster (v1.x, ADR 0025) is the state of the still pictures.
	Poster       *Poster  `json:"poster,omitempty"`
	PrintBatches []string `json:"print_batches,omitempty"`

	// Extra holds fields unknown to this version, written back verbatim.
	Extra map[string]json.RawMessage `json:"-"`
}

// Origin says which model drafted a text, and when it was accepted. Changed:
// not word for word.
type Origin struct {
	Model   string `json:"model"`
	At      string `json:"at"`
	Changed bool   `json:"changed,omitempty"`
}

// LinkState is the system of record for revocation (sidecar-schema §1.4).
type LinkState struct {
	State      string `json:"state"`
	ChangedAt  string `json:"changed_at"`
	NoticeText string `json:"notice_text,omitempty"`
}

// Playable reports whether bytes may be served: only "active" is. Unknown
// states fail closed (sidecar-schema §1.4).
func (l LinkState) Playable() bool { return l.State == StateActive }

// Derivative is the web-copy state (ADR 0006). Absent means "not decided yet".
type Derivative struct {
	Status        string `json:"status"`
	File          string `json:"file,omitempty"`
	FFmpegVersion string `json:"ffmpeg_version,omitempty"`
	Attempts      int    `json:"attempts,omitempty"`
}

// Poster states (sidecar-schema §1).
const (
	PosterDone   = "done"   // derived/<ULID>/poster.jpg and thumb.jpg exist
	PosterNone   = "none"   // this kind has no picture
	PosterFailed = "failed" // ffmpeg could not make one; retried while attempts allow
)

// The still pictures' names in derived/<ULID>/.
const (
	PosterFile = "poster.jpg"
	ThumbFile  = "thumb.jpg"
)

// Poster is the state of the pictures made from the original (ADR 0025).
// Width and Height are the original's as shown, its rotation applied.
// Absent means "not decided yet".
type Poster struct {
	Status        string `json:"status"`
	Width         int    `json:"width,omitempty"`
	Height        int    `json:"height,omitempty"`
	FFmpegVersion string `json:"ffmpeg_version,omitempty"`
	Attempts      int    `json:"attempts,omitempty"`
}

// HasPoster reports whether the sidecar says the still pictures exist.
func (m *Memory) HasPoster() bool { return m.Poster != nil && m.Poster.Status == PosterDone }

// DerivedDir is the directory of what is made from the original, relative
// to the data root (sidecar-schema §6). It is built from the ID, never read
// from a file.
func (m *Memory) DerivedDir() string { return dataroot.DerivedDir + "/" + m.ID }

type memoryAlias Memory

var knownFields = func() map[string]bool {
	m := map[string]bool{}
	for _, k := range []string{"schema", "id", "slug", "sha256", "original_file", "original_filename",
		"kind", "content_type", "probed_container", "size_bytes", "duration_seconds", "title", "title_origin", "note", "note_by",
		"recorded_at", "recorded_at_precision", "date_label", "people", "tags", "place", "source", "owner_note",
		"ingested_at", "uploaded_by", "also_uploaded_by", "groups", "link_state", "derivative", "poster", "print_batches"} {
		m[k] = true
	}
	return m
}()

// UnmarshalJSON decodes a sidecar, keeping unknown fields in Extra.
func (m *Memory) UnmarshalJSON(b []byte) error {
	var a memoryAlias
	if err := json.Unmarshal(b, &a); err != nil {
		return err
	}
	var all map[string]json.RawMessage
	if err := json.Unmarshal(b, &all); err != nil {
		return err
	}
	for k := range all {
		if knownFields[k] {
			delete(all, k)
		}
	}
	if len(all) == 0 {
		all = nil
	}
	*m = Memory(a)
	m.Extra = all
	return nil
}

// MarshalJSON encodes a sidecar: known fields in schema order, then unknown
// fields sorted by name. Groups is always an array, never null.
func (m Memory) MarshalJSON() ([]byte, error) {
	a := memoryAlias(m)
	if a.Groups == nil {
		a.Groups = []string{}
	}
	out, err := marshalNoEscape(a)
	if err != nil {
		return nil, err
	}
	if len(m.Extra) == 0 {
		return out, nil
	}
	keys := make([]string, 0, len(m.Extra))
	for k := range m.Extra {
		if !knownFields[k] {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	out = out[:len(out)-1] // drop the closing brace
	for _, k := range keys {
		kb, err := marshalNoEscape(k)
		if err != nil {
			return nil, err
		}
		out = append(out, ',')
		out = append(out, kb...)
		out = append(out, ':')
		out = append(out, m.Extra[k]...)
	}
	return append(out, '}'), nil
}

// marshalNoEscape is json.Marshal without HTML escaping: & < > stay literal,
// so a title like "Tom & Jerry" reads as written in any text editor.
func marshalNoEscape(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimRight(buf.Bytes(), "\n"), nil
}

// Encode returns the sidecar as written to disk: UTF-8, 2-space indent, LF line
// endings, a final newline, no BOM, and no HTML escaping (json.Marshal would
// re-escape & < > in MarshalJSON's output as \u0026, \u003c, \u003e).
func Encode(m *Memory) ([]byte, error) {
	raw, err := marshalNoEscape(m)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	if err := json.Indent(&buf, raw, "", "  "); err != nil {
		return nil, err
	}
	buf.WriteByte('\n')
	return buf.Bytes(), nil
}

// Decode parses and validates a sidecar. An absent recorded_at_precision is
// read as "exact" (sidecar-schema §1).
func Decode(b []byte) (*Memory, error) {
	b = bytes.TrimPrefix(b, []byte("\xef\xbb\xbf"))
	var probe struct {
		Schema *string `json:"schema"`
	}
	if err := json.Unmarshal(b, &probe); err != nil {
		return nil, fmt.Errorf("sidecar: %w", err)
	}
	if probe.Schema == nil || *probe.Schema != SchemaMemoryV1 {
		got := "<missing>"
		if probe.Schema != nil {
			got = *probe.Schema
		}
		return nil, fmt.Errorf("%w %q (this server reads %s)", ErrUnknownSchema, got, SchemaMemoryV1)
	}
	var m Memory
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, fmt.Errorf("sidecar: %w", err)
	}
	if m.RecordedAtPrecision == "" {
		m.RecordedAtPrecision = slug.PrecisionExact
	}
	if err := m.Validate(); err != nil {
		return nil, err
	}
	return &m, nil
}

var (
	sha256Re   = regexp.MustCompile(`^[0-9a-f]{64}$`)
	originalRe = regexp.MustCompile(`^original\.[a-z0-9]{1,8}$`)
)

// Validate checks the invariants every v1 reader relies on. It accepts
// unknown values of extensible enums (kind, link_state.state, precision); a
// memory of a known kind must carry a content_type whitelisted for it.
func (m *Memory) Validate() error {
	fail := func(format string, a ...any) error {
		return fmt.Errorf("sidecar %s: %s", m.ID, fmt.Sprintf(format, a...))
	}
	if m.Schema != SchemaMemoryV1 {
		return fmt.Errorf("%w %q", ErrUnknownSchema, m.Schema)
	}
	if !ulid.Valid(m.ID) {
		return fail("id is not a ULID")
	}
	if !slug.Valid(m.Slug) {
		return fail("slug is not a canonical slug with a valid check character")
	}
	if !sha256Re.MatchString(m.SHA256) {
		return fail("sha256 is not 64 lowercase hex characters")
	}
	if err := dataroot.CheckRel(m.OriginalFile); err != nil {
		return fail("original_file: %v", err)
	}
	if !originalRe.MatchString(path.Base(m.OriginalFile)) || path.Base(path.Dir(m.OriginalFile)) != m.ID {
		return fail("original_file must be original.<ext> in the memory's own directory")
	}
	if m.Kind == "" || m.ContentType == "" || m.ProbedContainer == "" {
		return fail("kind, content_type and probed_container are required")
	}
	if KnownKind(m.Kind) && !WhitelistedType(m.Kind, m.ContentType) {
		// The probe only ever writes whitelisted types (sidecar-schema §1.2);
		// anything else was not written by the type gate.
		return fail("content_type %q is not on the %s whitelist", m.ContentType, m.Kind)
	}
	if m.SizeBytes < 0 {
		return fail("size_bytes is negative")
	}
	if m.RecordedAtPrecision == slug.PrecisionUnknown {
		if m.RecordedAt != nil {
			return fail("recorded_at must be null when the precision is unknown")
		}
	} else {
		if m.RecordedAt == nil {
			return fail("recorded_at is null but the precision is %q", m.RecordedAtPrecision)
		}
		if _, err := ParseTime(*m.RecordedAt); err != nil {
			return fail("recorded_at: %v", err)
		}
	}
	if _, err := ParseTime(m.IngestedAt); err != nil {
		return fail("ingested_at: %v", err)
	}
	if m.UploadedBy == "" {
		return fail("uploaded_by is required")
	}
	if m.LinkState.State == "" {
		return fail("link_state.state is required")
	}
	if m.Derivative != nil && m.Derivative.File != "" {
		if err := dataroot.CheckRel(m.Derivative.File); err != nil {
			return fail("derivative.file: %v", err)
		}
	}
	return nil
}

// ParseTime parses an RFC 3339 timestamp (Z and fractional seconds accepted).
func ParseTime(s string) (time.Time, error) {
	return time.Parse(time.RFC3339Nano, s)
}

// FormatTime writes t as YYYY-MM-DDTHH:MM:SS±HH:MM in t's own offset.
func FormatTime(t time.Time) string { return t.Format(TimeLayout) }

// RecordedTime returns recorded_at as a time in its own offset, or nil.
func (m *Memory) RecordedTime() *time.Time {
	if m.RecordedAt == nil {
		return nil
	}
	t, err := ParseTime(*m.RecordedAt)
	if err != nil {
		return nil
	}
	return &t
}

// Dir returns the memory's directory relative to the data root.
func (m *Memory) Dir() string { return path.Dir(m.OriginalFile) }

// UploadedByHandle reports whether handle is one of the memory's uploaders:
// its uploaded_by or one of its also_uploaded_by (ADR 0023 §4).
func (m *Memory) UploadedByHandle(handle string) bool {
	if m.UploadedBy == handle {
		return true
	}
	for _, h := range m.AlsoUploadedBy {
		if h == handle {
			return true
		}
	}
	return false
}

// InGroup reports whether the memory is a member of the group id.
func (m *Memory) InGroup(id string) bool {
	for _, g := range m.Groups {
		if g == id {
			return true
		}
	}
	return false
}

// Ext returns the original's extension without the dot, e.g. "mp4".
func (m *Memory) Ext() string { return strings.TrimPrefix(path.Ext(m.OriginalFile), ".") }

// Read loads and validates the sidecar of the memory directory dir (relative
// to the data root). The sidecar's id must equal the directory name.
func Read(r *dataroot.Root, dir string) (*Memory, error) {
	b, err := os.ReadFile(r.Abs(path.Join(dir, FileName)))
	if err != nil {
		return nil, err
	}
	m, err := Decode(b)
	if err != nil {
		return nil, err
	}
	if path.Base(dir) != m.ID || m.Dir() != dir {
		return nil, fmt.Errorf("sidecar %s: id or original_file does not match its directory", m.ID)
	}
	return m, nil
}

// Write validates m and writes it atomically into its directory: memory.json.tmp,
// fsync, rename, fsync the directory. The directory must exist.
func Write(r *dataroot.Root, m *Memory) error {
	if err := m.Validate(); err != nil {
		return err
	}
	b, err := Encode(m)
	if err != nil {
		return err
	}
	return dataroot.WriteFileAtomic(r.Abs(path.Join(m.Dir(), FileName)), b)
}
