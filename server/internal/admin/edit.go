package admin

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/V1ct0reo/qmember/server/internal/sidecar"
	"github.com/V1ct0reo/qmember/server/internal/slug"
	"github.com/V1ct0reo/qmember/server/internal/ulid"
)

// Limits of what a member writes on the back of a memory (api.md §3.12).
const (
	MaxDateLabelLen = 100
	maxPeople       = 50
	maxPersonLen    = 100
	maxTags         = 50
	maxTagLen       = 60
)

// present reports whether an optional field was sent: absent and null are
// the same (api.md §3.12, §3.10).
func present(m json.RawMessage) bool {
	m = bytes.TrimSpace(m)
	return len(m) > 0 && !bytes.Equal(m, []byte("null"))
}

// fieldError is a 400 invalid_request that names its field (api.md §2.3).
type fieldError struct{ field, message string }

func (e *fieldError) write(w http.ResponseWriter) { invalidRequest(w, e.message, e.field) }

// memoryEdit is a decoded PATCH body; a nil field stays as it is.
type memoryEdit struct {
	title, note  *string
	people, tags *[]string
	date         *memoryDate
}

// memoryDate is the date as a whole: sending the precision replaces all
// three of its fields.
type memoryDate struct {
	at        *time.Time
	precision string
	label     string
}

// decodeEdit reads and checks the body of PATCH /api/v1/memories/{id}. It
// writes the error answer itself.
func decodeEdit(w http.ResponseWriter, r *http.Request) (memoryEdit, bool) {
	var raw struct {
		Title     json.RawMessage `json:"title"`
		Note      json.RawMessage `json:"note"`
		At        json.RawMessage `json:"recorded_at"`
		Precision json.RawMessage `json:"recorded_at_precision"`
		Label     json.RawMessage `json:"date_label"`
		People    json.RawMessage `json:"people"`
		Tags      json.RawMessage `json:"tags"`
	}
	var e memoryEdit
	if !readJSON(w, r, &raw) {
		return e, false
	}
	var ferr *fieldError
	if e.title, ferr = textField(raw.Title, "title", MaxTitleLen, cleanText); ferr != nil {
		ferr.write(w)
		return e, false
	}
	if e.note, ferr = textField(raw.Note, "note", MaxNoteLen, cleanNote); ferr != nil {
		ferr.write(w)
		return e, false
	}
	if e.date, ferr = dateFields(raw.At, raw.Precision, raw.Label); ferr != nil {
		ferr.write(w)
		return e, false
	}
	if e.people, ferr = listField(raw.People, "people", maxPeople, maxPersonLen, cleanText); ferr != nil {
		ferr.write(w)
		return e, false
	}
	lower := func(s string) string { return strings.ToLower(cleanText(s)) }
	if e.tags, ferr = listField(raw.Tags, "tags", maxTags, maxTagLen, lower); ferr != nil {
		ferr.write(w)
		return e, false
	}
	return e, true
}

// textField decodes an optional string of at most max characters, cleaned.
func textField(m json.RawMessage, field string, max int, clean func(string) string) (*string, *fieldError) {
	if !present(m) {
		return nil, nil
	}
	var s string
	if json.Unmarshal(m, &s) != nil {
		return nil, &fieldError{field, field + " must be a string."}
	}
	if s = clean(s); utf8.RuneCountInString(s) > max {
		return nil, &fieldError{field, field + " is too long."}
	}
	return &s, nil
}

// listField decodes an optional array of strings of 1 to maxLen characters,
// at most max of them. Duplicates are dropped, the order is kept.
func listField(m json.RawMessage, field string, max, maxLen int, clean func(string) string) (*[]string, *fieldError) {
	if !present(m) {
		return nil, nil
	}
	var in []string
	if json.Unmarshal(m, &in) != nil {
		return nil, &fieldError{field, field + " must be an array of strings."}
	}
	out, seen := []string{}, map[string]bool{}
	for _, s := range in {
		s = clean(s)
		if s == "" || utf8.RuneCountInString(s) > maxLen {
			return nil, &fieldError{field, field + " has an entry that is empty or too long."}
		}
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	if len(out) > max {
		return nil, &fieldError{field, field + " has too many entries."}
	}
	return &out, nil
}

// dateFields decodes the date, which is always replaced as a whole (api.md
// §3.12): without the precision neither of the others may be sent.
func dateFields(rawAt, rawPrecision, rawLabel json.RawMessage) (*memoryDate, *fieldError) {
	const atField, precisionField = "recorded_at", "recorded_at_precision"
	if !present(rawPrecision) {
		if present(rawAt) || present(rawLabel) {
			return nil, &fieldError{precisionField, "A date is replaced as a whole: send recorded_at_precision with it."}
		}
		return nil, nil
	}
	var d memoryDate
	if json.Unmarshal(rawPrecision, &d.precision) != nil || !slug.KnownPrecision(d.precision) {
		return nil, &fieldError{precisionField, "recorded_at_precision must be exact, day, month, year, decade or unknown."}
	}
	label, ferr := textField(rawLabel, "date_label", MaxDateLabelLen, cleanText)
	if ferr != nil {
		return nil, ferr
	}
	if label != nil {
		d.label = *label
	}
	if d.precision == slug.PrecisionUnknown {
		if present(rawAt) {
			return nil, &fieldError{atField, "recorded_at must be absent when the precision is unknown."}
		}
		return &d, nil
	}
	var at string
	if !present(rawAt) || json.Unmarshal(rawAt, &at) != nil {
		return nil, &fieldError{atField, "recorded_at is required unless the precision is unknown."}
	}
	t, err := sidecar.ParseTime(at)
	if err != nil {
		return nil, &fieldError{atField, "recorded_at must be RFC 3339 with an offset."}
	}
	if _, err := slug.DatePart(&t, d.precision); err != nil {
		return nil, &fieldError{atField, "recorded_at: the year must be between 1 and 9999."}
	}
	d.at = &t
	return &d, nil
}

// apply makes the edit on m and reports whether anything changed. The slug
// is not touched here.
func (e memoryEdit) apply(m *sidecar.Memory, by string) (changed bool) {
	if e.title != nil && *e.title != m.Title {
		// Written by hand now, whoever drafted it before (ADR 0027).
		m.Title, m.TitleOrigin, changed = *e.title, nil, true
	}
	if e.note != nil && *e.note != m.Note {
		// The story carries its writer's name, set here and never taken
		// from the client (ADR 0025).
		m.Note, m.NoteBy, changed = *e.note, by, true
		if m.Note == "" {
			m.NoteBy = ""
		}
	}
	if d := e.date; d != nil {
		var at *string
		if d.at != nil {
			s := sidecar.FormatTime(*d.at)
			at = &s
		}
		if !equalPtr(at, m.RecordedAt) || d.precision != m.RecordedAtPrecision || d.label != m.DateLabel {
			m.RecordedAt, m.RecordedAtPrecision, m.DateLabel, changed = at, d.precision, d.label, true
		}
	}
	if e.people != nil && !equalStrings(*e.people, m.People) {
		m.People, changed = *e.people, true
	}
	if e.tags != nil && !equalStrings(*e.tags, m.Tags) {
		m.Tags, changed = *e.tags, true
	}
	return changed
}

func equalPtr(a, b *string) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

// patchMemory serves PATCH /api/v1/memories/{id} (api.md §3.12): whoever
// can see the memory may write on its back. Checks in the order of §3.10:
// visible (404), then the body (400).
func (s *server) patchMemory(w http.ResponseWriter, r *http.Request) {
	v, ok := s.callerView(w, r)
	if !ok {
		return
	}
	m, found, err := s.visibleMemory(r.Context(), v, r.PathValue("id"))
	if err != nil {
		s.log.Error("reading a memory failed", "err", err)
		internalError(w)
		return
	}
	if !found {
		notFound(w)
		return
	}
	edit, ok := decodeEdit(w, r)
	if !ok {
		return
	}
	ctx := context.WithoutCancel(r.Context())
	changed, reminted := false, false
	s.meta.Lock()
	m, err = s.updateMemoryLocked(ctx, m.Dir(), func(m *sidecar.Memory) (bool, error) {
		if changed = edit.apply(m, v.mem.Handle); !changed || edit.date == nil {
			return changed, nil
		}
		date, err := slug.DatePart(edit.date.at, edit.date.precision)
		if err != nil {
			return false, err
		}
		// ADR 0003: a corrected date re-mints the slug until the first
		// print. From then on paper carries it, and it never changes.
		if len(m.PrintBatches) == 0 && date != m.Slug[:slug.DateLen] {
			if m.Slug, err = s.mintSlug(ctx, edit.date.at, edit.date.precision); err != nil {
				return false, err
			}
			reminted = true
		}
		return true, nil
	})
	s.meta.Unlock()
	if err != nil {
		s.log.Error("changing a memory failed", "id", r.PathValue("id"), "err", err)
		internalError(w)
		return
	}
	if changed {
		s.log.Info("memory changed", "id", m.ID, "member", v.mem.Handle, "new_slug", reminted)
	}
	writeJSON(w, http.StatusOK, MemoryResponse{Memory: v.object(m)})
}

// visibleMemory reads the memory with this ID if the caller can see it. A
// malformed ID, an unknown one and an invisible memory are all "not found"
// (api.md §3.9).
func (s *server) visibleMemory(ctx context.Context, v *view, id string) (*sidecar.Memory, bool, error) {
	if !ulid.Valid(id) {
		return nil, false, nil
	}
	dir, found, err := s.opts.Index.MemoryDir(ctx, id)
	if err != nil || !found {
		return nil, false, err
	}
	m, err := sidecar.Read(s.opts.Root, dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil || !v.memoryVisible(m) {
		return nil, false, err
	}
	return m, true, nil
}

// mintSlug mints a slug that no memory and no group uses (one namespace,
// sidecar-schema §1).
func (s *server) mintSlug(ctx context.Context, at *time.Time, precision string) (string, error) {
	for i := 0; i < 8; i++ {
		sl, err := slug.Mint(at, precision, nil)
		if err != nil {
			return "", err
		}
		taken, err := s.opts.Index.SlugTaken(ctx, slug.Key(sl))
		if err != nil {
			return "", err
		}
		if !taken {
			return sl, nil
		}
	}
	return "", errors.New("could not mint an unused slug")
}
