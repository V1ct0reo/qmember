package sidecar

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"sort"
	"strings"

	"github.com/V1ct0reo/qmember/server/internal/dataroot"
	"github.com/V1ct0reo/qmember/server/internal/slug"
	"github.com/V1ct0reo/qmember/server/internal/ulid"
)

// SchemaGroupV1 is the group schema (sidecar-schema §2).
const SchemaGroupV1 = "qmember/group/v1"

// GroupFileName is the group sidecar's name inside its directory.
const GroupFileName = "group.json"

// GroupsDir is where group directories live, relative to the data root.
const GroupsDir = "groups"

// Group is group.json v1 (sidecar-schema §2), with the v1.x fields owner and
// shared_with of M1b albums (ADR 0023 §5). Field order follows the schema's
// table. Unknown fields are kept in Extra and written back unchanged.
type Group struct {
	Schema      string    `json:"schema"`
	ID          string    `json:"id"`
	Slug        string    `json:"slug"`
	Title       string    `json:"title"`
	CreatedAt   string    `json:"created_at"`
	LinkState   LinkState `json:"link_state"`
	Description string    `json:"description,omitempty"`
	Order       []string  `json:"order,omitempty"`
	// Shelf (v1.x, ADR 0025): the group stands for a real album on
	// somebody's shelf. SourceID is the shared album it was made from.
	Shelf        bool     `json:"shelf,omitempty"`
	SourceID     string   `json:"source_id,omitempty"`
	SealedAt     string   `json:"sealed_at,omitempty"`
	PrintBatches []string `json:"print_batches,omitempty"`
	// Owner is the handle of the member who created it. Absent (empty)
	// means the archive's owner.
	Owner string `json:"owner,omitempty"`
	// SharedWith are the handles it is shared with. Absent means none.
	SharedWith []string `json:"shared_with,omitempty"`

	Extra map[string]json.RawMessage `json:"-"`
}

type groupAlias Group

var knownGroupFields = map[string]bool{
	"schema": true, "id": true, "slug": true, "title": true, "created_at": true, "link_state": true,
	"description": true, "order": true, "shelf": true, "source_id": true, "sealed_at": true, "print_batches": true, "owner": true, "shared_with": true,
}

// OwnerHandle returns the group's owner, the archive's owner when absent.
func (g *Group) OwnerHandle() string {
	if g.Owner == "" {
		return UploadedByOwner
	}
	return g.Owner
}

// SharedWithHandle reports whether the group is shared with handle.
func (g *Group) SharedWithHandle(handle string) bool {
	for _, h := range g.SharedWith {
		if h == handle {
			return true
		}
	}
	return false
}

// Dir returns the group's directory relative to the data root.
func (g *Group) Dir() string { return GroupsDir + "/" + g.ID }

// UnmarshalJSON decodes a group sidecar, keeping unknown fields in Extra.
func (g *Group) UnmarshalJSON(b []byte) error {
	var a groupAlias
	if err := json.Unmarshal(b, &a); err != nil {
		return err
	}
	var all map[string]json.RawMessage
	if err := json.Unmarshal(b, &all); err != nil {
		return err
	}
	for k := range all {
		if knownGroupFields[k] {
			delete(all, k)
		}
	}
	if len(all) == 0 {
		all = nil
	}
	*g = Group(a)
	g.Extra = all
	return nil
}

// MarshalJSON encodes a group: known fields in schema order, then unknown
// fields sorted by name. A group with an owner (an album, written by M1b
// or later) always carries shared_with, [] when empty.
func (g Group) MarshalJSON() ([]byte, error) {
	a := groupAlias(g)
	out, err := marshalNoEscape(a)
	if err != nil {
		return nil, err
	}
	var extra []string
	if g.Owner != "" && len(g.SharedWith) == 0 {
		extra = append(extra, `"shared_with":[]`)
	}
	keys := make([]string, 0, len(g.Extra))
	for k := range g.Extra {
		if !knownGroupFields[k] {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	for _, k := range keys {
		kb, err := marshalNoEscape(k)
		if err != nil {
			return nil, err
		}
		extra = append(extra, string(kb)+":"+string(g.Extra[k]))
	}
	if len(extra) == 0 {
		return out, nil
	}
	out = out[:len(out)-1]
	return append(out, []byte(","+strings.Join(extra, ",")+"}")...), nil
}

// EncodeGroup returns group.json as written to disk (the same format rules
// as Encode).
func EncodeGroup(g *Group) ([]byte, error) {
	raw, err := marshalNoEscape(g)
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

// DecodeGroup parses and validates a group sidecar.
func DecodeGroup(b []byte) (*Group, error) {
	b = bytes.TrimPrefix(b, []byte("\xef\xbb\xbf"))
	var probe struct {
		Schema *string `json:"schema"`
	}
	if err := json.Unmarshal(b, &probe); err != nil {
		return nil, fmt.Errorf("group sidecar: %w", err)
	}
	if probe.Schema == nil || *probe.Schema != SchemaGroupV1 {
		got := "<missing>"
		if probe.Schema != nil {
			got = *probe.Schema
		}
		return nil, fmt.Errorf("%w %q (this server reads %s)", ErrUnknownSchema, got, SchemaGroupV1)
	}
	var g Group
	if err := json.Unmarshal(b, &g); err != nil {
		return nil, fmt.Errorf("group sidecar: %w", err)
	}
	if err := g.Validate(); err != nil {
		return nil, err
	}
	return &g, nil
}

// Validate checks the invariants of a group.
func (g *Group) Validate() error {
	fail := func(format string, a ...any) error {
		return fmt.Errorf("group sidecar %s: %s", g.ID, fmt.Sprintf(format, a...))
	}
	if g.Schema != SchemaGroupV1 {
		return fmt.Errorf("%w %q", ErrUnknownSchema, g.Schema)
	}
	if !ulid.Valid(g.ID) {
		return fail("id is not a ULID")
	}
	if !slug.Valid(g.Slug) {
		return fail("slug is not a canonical slug with a valid check character")
	}
	if g.Title == "" {
		return fail("title is required")
	}
	if _, err := ParseTime(g.CreatedAt); err != nil {
		return fail("created_at: %v", err)
	}
	if g.LinkState.State == "" {
		return fail("link_state.state is required")
	}
	return nil
}

// ReadGroup loads and validates groups/<id>/group.json.
func ReadGroup(r *dataroot.Root, id string) (*Group, error) {
	if !ulid.Valid(id) {
		return nil, fmt.Errorf("group sidecar: %q is not a ULID", id)
	}
	b, err := os.ReadFile(r.Abs(path.Join(GroupsDir, id, GroupFileName)))
	if err != nil {
		return nil, err
	}
	g, err := DecodeGroup(b)
	if err != nil {
		return nil, err
	}
	if g.ID != id {
		return nil, fmt.Errorf("group sidecar %s: id does not match its directory %s", g.ID, id)
	}
	return g, nil
}

// WriteGroup validates g and writes groups/<id>/group.json atomically,
// creating the directory (made durable) when it is new.
func WriteGroup(r *dataroot.Root, g *Group) error {
	if err := g.Validate(); err != nil {
		return err
	}
	b, err := EncodeGroup(g)
	if err != nil {
		return err
	}
	if err := dataroot.MkdirAllSynced(r.Abs(g.Dir())); err != nil {
		return err
	}
	return dataroot.WriteFileAtomic(r.Abs(path.Join(g.Dir(), GroupFileName)), b)
}

// ScanGroups reads every groups/<ULID>/group.json, sorted by id, plus the
// problems it found (a directory without group.json, or one that can't be
// read). A missing groups/ is no groups.
func ScanGroups(r *dataroot.Root) ([]*Group, []Problem, error) {
	ids, err := readDirs(r, GroupsDir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	var groups []*Group
	var problems []Problem
	for _, id := range ids {
		if !ulid.Valid(id) {
			continue
		}
		g, err := ReadGroup(r, id)
		switch {
		case errors.Is(err, os.ErrNotExist):
			problems = append(problems, Problem{Dir: GroupsDir + "/" + id, Kind: ProblemInterrupted})
		case err != nil:
			problems = append(problems, Problem{Dir: GroupsDir + "/" + id, Kind: ProblemUnreadable, Err: err})
		default:
			groups = append(groups, g)
		}
	}
	sort.Slice(groups, func(i, j int) bool { return groups[i].ID < groups[j].ID })
	return groups, problems, nil
}

// DisplayOrder returns the IDs of members (memories whose groups contain
// g.ID) in display order (sidecar-schema §2): order first, then the rest by
// recorded_at with unknown dates last, then by id.
func (g *Group) DisplayOrder(members []*Memory) []string {
	in := map[string]*Memory{}
	for _, m := range members {
		in[m.ID] = m
	}
	out := make([]string, 0, len(members))
	placed := map[string]bool{}
	for _, id := range g.Order {
		if in[id] != nil && !placed[id] {
			out = append(out, id)
			placed[id] = true
		}
	}
	var rest []*Memory
	for _, m := range members {
		if !placed[m.ID] {
			rest = append(rest, m)
		}
	}
	sort.SliceStable(rest, func(i, j int) bool {
		ti, tj := rest[i].RecordedTime(), rest[j].RecordedTime()
		switch {
		case ti == nil && tj == nil:
			return rest[i].ID < rest[j].ID
		case ti == nil:
			return false
		case tj == nil:
			return true
		case !ti.Equal(*tj):
			return ti.Before(*tj)
		}
		return rest[i].ID < rest[j].ID
	})
	for _, m := range rest {
		out = append(out, m.ID)
	}
	return out
}
