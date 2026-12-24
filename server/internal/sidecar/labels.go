package sidecar

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"sort"

	"github.com/V1ct0reo/qmember/server/internal/dataroot"
	"github.com/V1ct0reo/qmember/server/internal/slug"
	"github.com/V1ct0reo/qmember/server/internal/ulid"
)

// The print ledger (sidecar-schema §3, §3.1; ADR 0014, ADR 0025): one
// label.json per physical label, one print.json and the exact page per run.
// It is the durable answer to "which codes exist on paper".
const (
	SchemaLabelV1 = "qmember/label/v1"
	SchemaPrintV1 = "qmember/print/v1"

	LabelsDir     = "labels"
	BatchesDir    = "labels/batches"
	LabelFileName = "label.json"
	PrintFileName = "print.json"
	// SheetFileName is the page exactly as it went to the printer.
	SheetFileName = "sheet.html"
)

// StatusPrinted is a label's first status.
const StatusPrinted = "printed"

// Target is what a code opens: a memory or an album.
type Target struct {
	Scope string `json:"scope"`
	Slug  string `json:"slug"`
	ID    string `json:"id"`
}

// Label is label.json v1. Unknown fields are kept in Extra and written back.
type Label struct {
	Schema     string          `json:"schema"`
	ID         string          `json:"id"`
	Encoded    string          `json:"encoded"`
	Host       string          `json:"host"`
	Target     Target          `json:"target"`
	Manifest   []string        `json:"manifest,omitempty"`
	PrintBatch string          `json:"print_batch"`
	PrintedAt  string          `json:"printed_at"`
	QR         LabelQR         `json:"qr"`
	Status     string          `json:"status"`
	Placement  json.RawMessage `json:"placement,omitempty"`
	Caption    string          `json:"caption,omitempty"`
	ShelfID    string          `json:"shelf_id,omitempty"`

	Extra map[string]json.RawMessage `json:"-"`
}

// LabelQR is what it takes to make the same code again.
type LabelQR struct {
	Version  int     `json:"version"`
	EC       string  `json:"ec"`
	ModuleMM float64 `json:"module_mm"`
}

// Print is print.json v1. Unknown fields are kept in Extra and written back.
type Print struct {
	Schema    string `json:"schema"`
	ID        string `json:"id"`
	PrintedAt string `json:"printed_at"`
	PrintedBy string `json:"printed_by"`
	Note      string `json:"note,omitempty"`
	// ShelfID is the shelf album of the items that name none themselves.
	ShelfID string          `json:"shelf_id,omitempty"`
	Format  string          `json:"format"`
	Look    json.RawMessage `json:"look"`
	Base    string          `json:"base"`
	Items   []PrintItem     `json:"items"`

	Extra map[string]json.RawMessage `json:"-"`
}

// PrintItem is one label of a print. Title is what was printed, "" for none.
type PrintItem struct {
	LabelID string  `json:"label_id"`
	Target  Target  `json:"target"`
	Title   *string `json:"title,omitempty"`
	Line    string  `json:"line,omitempty"`
	ShelfID string  `json:"shelf_id,omitempty"`
}

// Dir returns the label's directory relative to the data root.
func (l *Label) Dir() string { return LabelsDir + "/" + l.ID }

// Dir returns the print's directory relative to the data root.
func (p *Print) Dir() string { return BatchesDir + "/" + p.ID }

// ItemShelf is the shelf album item i is for: its own, else the print's.
func (p *Print) ItemShelf(i int) string {
	if s := p.Items[i].ShelfID; s != "" {
		return s
	}
	return p.ShelfID
}

type (
	labelAlias Label
	printAlias Print
)

var (
	knownLabelFields = fieldSet("schema", "id", "encoded", "host", "target", "manifest", "print_batch", "printed_at",
		"qr", "status", "placement", "caption", "shelf_id")
	knownPrintFields = fieldSet("schema", "id", "printed_at", "printed_by", "note", "shelf_id", "format", "look", "base", "items")
)

func fieldSet(names ...string) map[string]bool {
	m := make(map[string]bool, len(names))
	for _, n := range names {
		m[n] = true
	}
	return m
}

// unknownFields returns the fields of the object b that aren't in known.
func unknownFields(b []byte, known map[string]bool) (map[string]json.RawMessage, error) {
	var all map[string]json.RawMessage
	if err := json.Unmarshal(b, &all); err != nil {
		return nil, err
	}
	for k := range all {
		if known[k] {
			delete(all, k)
		}
	}
	if len(all) == 0 {
		return nil, nil
	}
	return all, nil
}

// withUnknown encodes v and appends the unknown fields, sorted by name.
func withUnknown(v any, extra map[string]json.RawMessage, known map[string]bool) ([]byte, error) {
	out, err := marshalNoEscape(v)
	if err != nil {
		return nil, err
	}
	keys := make([]string, 0, len(extra))
	for k := range extra {
		if !known[k] {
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
		out = append(append(append(append(out, ','), kb...), ':'), extra[k]...)
	}
	return append(out, '}'), nil
}

// UnmarshalJSON decodes a label, keeping unknown fields in Extra.
func (l *Label) UnmarshalJSON(b []byte) error {
	var a labelAlias
	err := json.Unmarshal(b, &a)
	if err == nil {
		a.Extra, err = unknownFields(b, knownLabelFields)
	}
	*l = Label(a)
	return err
}

// MarshalJSON encodes a label with its unknown fields.
func (l Label) MarshalJSON() ([]byte, error) {
	return withUnknown(labelAlias(l), l.Extra, knownLabelFields)
}

// UnmarshalJSON decodes a print, keeping unknown fields in Extra.
func (p *Print) UnmarshalJSON(b []byte) error {
	var a printAlias
	err := json.Unmarshal(b, &a)
	if err == nil {
		a.Extra, err = unknownFields(b, knownPrintFields)
	}
	*p = Print(a)
	return err
}

// MarshalJSON encodes a print with its unknown fields.
func (p Print) MarshalJSON() ([]byte, error) {
	return withUnknown(printAlias(p), p.Extra, knownPrintFields)
}

func (t Target) validate() error {
	if (t.Scope != "memory" && t.Scope != "group") || !ulid.Valid(t.ID) || !slug.Valid(t.Slug) {
		return errors.New("target is not {scope, slug, id} of a memory or a group")
	}
	return nil
}

// Validate checks what every reader of the ledger relies on.
func (l *Label) Validate() error {
	var err error
	switch {
	case l.Schema != SchemaLabelV1:
		return fmt.Errorf("%w %q", ErrUnknownSchema, l.Schema)
	case !ulid.Valid(l.ID):
		err = errors.New("id is not a ULID")
	case l.Encoded == "" || l.Host == "" || l.Status == "":
		err = errors.New("encoded, host and status are required")
	default:
		if err = l.Target.validate(); err == nil {
			_, err = ParseTime(l.PrintedAt)
		}
	}
	if err != nil {
		return fmt.Errorf("label %s: %w", l.ID, err)
	}
	return nil
}

// Validate checks what every reader of the ledger relies on.
func (p *Print) Validate() error {
	var err error
	switch {
	case p.Schema != SchemaPrintV1:
		return fmt.Errorf("%w %q", ErrUnknownSchema, p.Schema)
	case !ulid.Valid(p.ID):
		err = errors.New("id is not a ULID")
	case p.PrintedBy == "" || p.Format == "" || p.Base == "" || len(p.Items) == 0:
		err = errors.New("printed_by, format, base and items are required")
	default:
		_, err = ParseTime(p.PrintedAt)
		for _, it := range p.Items {
			if err == nil {
				err = it.Target.validate()
			}
			if err == nil && !ulid.Valid(it.LabelID) {
				err = errors.New("an item's label_id is not a ULID")
			}
		}
	}
	if err != nil {
		return fmt.Errorf("print %s: %w", p.ID, err)
	}
	return nil
}

// encodeFile renders a ledger file by the rules of Encode.
func encodeFile(v any) ([]byte, error) {
	raw, err := marshalNoEscape(v)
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

// EncodePrint returns print.json as written to disk.
func EncodePrint(p *Print) ([]byte, error) { return encodeFile(p) }

// DecodePrint parses and validates a print.json.
func DecodePrint(b []byte) (*Print, error) {
	var p Print
	if err := json.Unmarshal(b, &p); err != nil {
		return nil, fmt.Errorf("print: %w", err)
	}
	return &p, p.Validate()
}

// ReadLabel loads and validates labels/<id>/label.json.
func ReadLabel(r *dataroot.Root, id string) (*Label, error) {
	b, err := readOwn(r, LabelsDir, id, LabelFileName)
	if err != nil {
		return nil, err
	}
	var l Label
	if err := json.Unmarshal(b, &l); err != nil {
		return nil, fmt.Errorf("label: %w", err)
	}
	if err := l.Validate(); err != nil {
		return nil, err
	}
	if l.ID != id {
		return nil, fmt.Errorf("label %s: id does not match its directory", l.ID)
	}
	return &l, nil
}

// ReadPrint loads and validates labels/batches/<id>/print.json.
func ReadPrint(r *dataroot.Root, id string) (*Print, error) {
	b, err := readOwn(r, BatchesDir, id, PrintFileName)
	if err != nil {
		return nil, err
	}
	p, err := DecodePrint(b)
	if err != nil {
		return nil, err
	}
	if p.ID != id {
		return nil, fmt.Errorf("print %s: id does not match its directory", p.ID)
	}
	return p, nil
}

func readOwn(r *dataroot.Root, dir, id, name string) ([]byte, error) {
	if !ulid.Valid(id) {
		return nil, fmt.Errorf("%s: %q is not a ULID", dir, id)
	}
	return os.ReadFile(r.Abs(path.Join(dir, id, name)))
}

// WriteLabel validates l and writes labels/<id>/label.json atomically.
func WriteLabel(r *dataroot.Root, l *Label) error {
	if err := l.Validate(); err != nil {
		return err
	}
	return writeOwn(r, l.Dir(), LabelFileName, l)
}

// WritePrint validates p and writes labels/batches/<id>/print.json
// atomically. It is written last of a run: once it exists, the labels and
// the page do too.
func WritePrint(r *dataroot.Root, p *Print) error {
	if err := p.Validate(); err != nil {
		return err
	}
	return writeOwn(r, p.Dir(), PrintFileName, p)
}

func writeOwn(r *dataroot.Root, dir, name string, v any) error {
	b, err := encodeFile(v)
	if err != nil {
		return err
	}
	if err := dataroot.MkdirAllSynced(r.Abs(dir)); err != nil {
		return err
	}
	return dataroot.WriteFileAtomic(r.Abs(path.Join(dir, name)), b)
}

// ScanLabels reads every labels/<ULID>/label.json, sorted by id, plus the
// problems it found.
func ScanLabels(r *dataroot.Root) ([]*Label, []Problem, error) {
	return scanDirs(r, LabelsDir, ReadLabel)
}

// ScanPrints reads every labels/batches/<ULID>/print.json, sorted by id,
// plus the problems it found.
func ScanPrints(r *dataroot.Root) ([]*Print, []Problem, error) {
	return scanDirs(r, BatchesDir, ReadPrint)
}

// scanDirs reads one file per ULID directory of dir. A missing dir is empty.
func scanDirs[T any](r *dataroot.Root, dir string, read func(*dataroot.Root, string) (T, error)) ([]T, []Problem, error) {
	ids, err := readDirs(r, dir) // sorted by name
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	var out []T
	var problems []Problem
	for _, id := range ids {
		if !ulid.Valid(id) {
			continue
		}
		v, err := read(r, id)
		switch {
		case errors.Is(err, os.ErrNotExist):
			problems = append(problems, Problem{Dir: dir + "/" + id, Kind: ProblemInterrupted})
		case err != nil:
			problems = append(problems, Problem{Dir: dir + "/" + id, Kind: ProblemUnreadable, Err: err})
		default:
			out = append(out, v)
		}
	}
	return out, problems, nil
}
