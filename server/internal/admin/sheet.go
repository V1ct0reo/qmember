package admin

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"github.com/V1ct0reo/qmember/server/internal/label"
	"github.com/V1ct0reo/qmember/server/internal/sidecar"
	"github.com/V1ct0reo/qmember/server/internal/ulid"
)

// Limits of labels (api.md §3.14–§3.16).
const (
	maxSheetItems   = 200
	maxLabelTextLen = 200
)

// Target scopes: what a code points at (sidecar-schema §3).
const (
	scopeMemory = "memory"
	scopeGroup  = "group"
)

// TargetRef names a memory or an album.
type TargetRef struct {
	Scope string `json:"scope"`
	ID    string `json:"id"`
}

// SheetItem is one label waiting to be printed (api.md §3.15). A nil Title
// is the target's own title, "" is none.
type SheetItem struct {
	Target  TargetRef `json:"target"`
	Title   *string   `json:"title,omitempty"`
	Line    string    `json:"line,omitempty"`
	ShelfID string    `json:"shelf_id,omitempty"`
}

// Sheet is the body of GET and PUT /api/v1/me/sheet (api.md §3.15).
type Sheet struct {
	Items    []SheetItem `json:"items"`
	Format   string      `json:"format"`
	Look     *label.Look `json:"look"`
	Paper    string      `json:"paper"`
	LastLook *label.Look `json:"last_look"`
}

func (s *server) routeSheet() {
	s.handleDevice("GET /api/v1/me/sheet", s.getSheet)
	s.handleDevice("PUT /api/v1/me/sheet", s.putSheet)
	s.mux.HandleFunc("/api/v1/me/sheet", methodNotAllowed("GET, HEAD, PUT"))
}

// rawItem is a label as it is sent, on a sheet or to be drawn.
type rawItem struct {
	Target  json.RawMessage `json:"target"`
	Title   json.RawMessage `json:"title"`
	Line    json.RawMessage `json:"line"`
	ShelfID json.RawMessage `json:"shelf_id"`
}

// decode checks the item's form. at is its place in the body, for
// details.field ("items[3]").
func (raw rawItem) decode(at string) (SheetItem, *fieldError) {
	var it SheetItem
	if !present(raw.Target) || json.Unmarshal(raw.Target, &it.Target) != nil ||
		(it.Target.Scope != scopeMemory && it.Target.Scope != scopeGroup) || it.Target.ID == "" {
		return it, &fieldError{at + ".target", `target must be {"scope": "memory" or "group", "id"}.`}
	}
	var ferr *fieldError
	if it.Title, ferr = textField(raw.Title, at+".title", maxLabelTextLen, cleanText); ferr != nil {
		return it, ferr
	}
	line, ferr := textField(raw.Line, at+".line", maxLabelTextLen, cleanText)
	if ferr != nil {
		return it, ferr
	}
	if line != nil {
		it.Line = *line
	}
	it.ShelfID, ferr = shelfField(raw.ShelfID, at+".shelf_id")
	return it, ferr
}

// shelfField is an optional album ID; "" when absent.
func shelfField(m json.RawMessage, field string) (string, *fieldError) {
	var id string
	if present(m) && (json.Unmarshal(m, &id) != nil || (id != "" && !ulid.Valid(id))) {
		return "", &fieldError{field, "shelf_id must be an album's ID."}
	}
	return id, nil
}

// decodeItems checks a sheet's items: at least min, at most 200, a target
// only once.
func decodeItems(raw []rawItem, min int) ([]SheetItem, *fieldError) {
	if len(raw) < min || len(raw) > maxSheetItems {
		return nil, &fieldError{"items", fmt.Sprintf("items must hold %d to %d labels.", min, maxSheetItems)}
	}
	items, seen := make([]SheetItem, 0, len(raw)), map[TargetRef]bool{}
	for i, ri := range raw {
		at := fmt.Sprintf("items[%d]", i)
		it, ferr := ri.decode(at)
		if ferr != nil {
			return nil, ferr
		}
		if seen[it.Target] {
			return nil, &fieldError{at + ".target", "A target can be on a sheet only once."}
		}
		seen[it.Target] = true
		items = append(items, it)
	}
	return items, nil
}

// lookField reads a look; its errors name the field inside it, e.g.
// "look.ink".
func lookField(m json.RawMessage, at string) (label.Look, *fieldError) {
	l, err := label.ParseLook(m)
	if err != nil {
		field := at
		if err.Field != "" {
			field += "." + err.Field
		}
		return l, &fieldError{field, field + " " + err.Message + "."}
	}
	return l, nil
}

func optionalLook(m json.RawMessage, at string) (*label.Look, *fieldError) {
	if !present(m) {
		return nil, nil
	}
	l, ferr := lookField(m, at)
	return &l, ferr
}

// formatField reads a format's name; an absent one is def ("" for required).
func formatField(m json.RawMessage, field, def string) (label.Format, *fieldError) {
	name := def
	if present(m) && json.Unmarshal(m, &name) != nil {
		name = ""
	}
	f, ok := label.FormatByName(name)
	if !ok {
		return f, &fieldError{field, field + " names no label format."}
	}
	return f, nil
}

// getSheet serves GET /api/v1/me/sheet (api.md §3.15): the caller's sheet,
// the same on all of their phones.
func (s *server) getSheet(w http.ResponseWriter, r *http.Request) {
	v, ok := s.callerView(w, r)
	if !ok {
		return
	}
	sh := Sheet{Format: label.DefaultSheetFormat, Paper: label.DefaultPaper}
	var js string
	err := s.opts.Index.DB().QueryRowContext(r.Context(), "SELECT sheet FROM member_sheets WHERE member = ?", v.mem.Handle).Scan(&js)
	if err == nil {
		err = json.Unmarshal([]byte(js), &sh)
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		s.log.Error("reading a sheet failed", "member", v.mem.Handle, "err", err)
		internalError(w)
		return
	}
	s.answerSheet(w, r.Context(), v, sh)
}

// putSheet serves PUT /api/v1/me/sheet: replaces the whole of it.
func (s *server) putSheet(w http.ResponseWriter, r *http.Request) {
	v, ok := s.callerView(w, r)
	if !ok {
		return
	}
	var raw struct {
		Items    []rawItem       `json:"items"`
		Format   json.RawMessage `json:"format"`
		Look     json.RawMessage `json:"look"`
		Paper    json.RawMessage `json:"paper"`
		LastLook json.RawMessage `json:"last_look"`
	}
	if !readJSONMax(w, r, &raw, maxSheetBody) {
		return
	}
	var sh Sheet
	var ferr *fieldError
	if sh.Items, ferr = decodeItems(raw.Items, 0); ferr != nil {
		ferr.write(w)
		return
	}
	f, ferr := formatField(raw.Format, "format", label.DefaultSheetFormat)
	if ferr == nil && !f.Sheet() {
		ferr = &fieldError{"format", "format must be a size for an A4 page."}
	}
	if ferr != nil {
		ferr.write(w)
		return
	}
	paper, ferr := formatField(raw.Paper, "paper", label.DefaultPaper)
	if ferr == nil && paper.Sheet() {
		ferr = &fieldError{"paper", "paper must be a format for one label."}
	}
	if ferr != nil {
		ferr.write(w)
		return
	}
	sh.Format, sh.Paper = f.Name, paper.Name
	if sh.Look, ferr = optionalLook(raw.Look, "look"); ferr != nil {
		ferr.write(w)
		return
	}
	if sh.LastLook, ferr = optionalLook(raw.LastLook, "last_look"); ferr != nil {
		ferr.write(w)
		return
	}
	js, err := json.Marshal(sh)
	if err == nil {
		_, err = s.opts.Index.DB().ExecContext(r.Context(), `INSERT INTO member_sheets (member, sheet, updated_at) VALUES (?, ?, ?)
			ON CONFLICT (member) DO UPDATE SET sheet = excluded.sheet, updated_at = excluded.updated_at`,
			v.mem.Handle, string(js), s.now().Unix())
	}
	if err != nil {
		s.log.Error("storing a sheet failed", "member", v.mem.Handle, "err", err)
		internalError(w)
		return
	}
	s.answerSheet(w, r.Context(), v, sh)
}

// answerSheet leaves out what the caller can't see (any more), without a
// word about it: unknown and invisible look the same (api.md §3.9). They
// stay in the table, so an album shared again brings its labels back.
func (s *server) answerSheet(w http.ResponseWriter, ctx context.Context, v *view, sh Sheet) {
	visible := map[string]bool{}
	if len(sh.Items) > 0 {
		mems, err := s.opts.Index.List(ctx)
		if err != nil {
			s.log.Error("listing memories failed", "err", err)
			internalError(w)
			return
		}
		visible = v.visibleMemories(mems)
	}
	items := make([]SheetItem, 0, len(sh.Items))
	for _, it := range sh.Items {
		if !v.targetVisible(it.Target, visible) {
			continue
		}
		if v.shelf(it.ShelfID) == nil {
			it.ShelfID = ""
		}
		items = append(items, it)
	}
	if sh.Items = items; len(items) == 0 {
		sh.Look = nil // an empty sheet has no look; its first label brings one
	}
	writeJSON(w, http.StatusOK, sh)
}

// visibleMemories are the IDs of the memories the caller can see.
func (v *view) visibleMemories(mems []*sidecar.Memory) map[string]bool {
	out := make(map[string]bool, len(mems))
	for _, m := range mems {
		if v.memoryVisible(m) {
			out[m.ID] = true
		}
	}
	return out
}

func (v *view) targetVisible(t TargetRef, memories map[string]bool) bool {
	if t.Scope == scopeGroup {
		g := v.groups[t.ID]
		return g != nil && v.albumVisible(g)
	}
	return memories[t.ID]
}

// shelf is the shelf album with this ID if the caller can see it, else nil.
func (v *view) shelf(id string) *sidecar.Group {
	if g := v.groups[id]; g != nil && g.Shelf && v.albumVisible(g) {
		return g
	}
	return nil
}
