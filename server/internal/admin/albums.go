package admin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"sort"
	"time"
	"unicode/utf8"

	"github.com/V1ct0reo/qmember/server/internal/auth"
	"github.com/V1ct0reo/qmember/server/internal/index"
	"github.com/V1ct0reo/qmember/server/internal/sidecar"
	"github.com/V1ct0reo/qmember/server/internal/slug"
	"github.com/V1ct0reo/qmember/server/internal/ulid"
)

// Limits of an album's text (api.md §3.10).
const (
	MaxAlbumTitleLen       = 200
	MaxAlbumDescriptionLen = 4000
	maxSharedWith          = 1000
)

// AlbumObject is a group as the API shows it, as an album (api.md §3.10).
type AlbumObject struct {
	ID          string `json:"id"`
	Slug        string `json:"slug"`
	Title       string `json:"title"`
	Description string `json:"description,omitempty"`
	// Shelf and SourceID: an album that stands for a real one (ADR 0025).
	Shelf      bool              `json:"shelf,omitempty"`
	SourceID   string            `json:"source_id,omitempty"`
	Owner      string            `json:"owner"`
	SharedWith []string          `json:"shared_with"`
	CreatedAt  string            `json:"created_at"`
	MemoryIDs  []string          `json:"memory_ids"`
	LinkState  sidecar.LinkState `json:"link_state"`
}

// AlbumResponse is the body of the single-album answers.
type AlbumResponse struct {
	Group AlbumObject `json:"group"`
}

// AlbumList is the body of GET /api/v1/groups.
type AlbumList struct {
	Count  int           `json:"count"`
	Groups []AlbumObject `json:"groups"`
}

// albumObject is the album for this caller. source_id is left out when it
// names an album they can't see (api.md §3.9).
func (v *view) albumObject(g *sidecar.Group, mems []*sidecar.Memory) AlbumObject {
	var members []*sidecar.Memory
	for _, m := range mems {
		if m.InGroup(g.ID) {
			members = append(members, m)
		}
	}
	shared := append([]string{}, g.SharedWith...)
	source := g.SourceID
	if src := v.groups[source]; src == nil || !v.albumVisible(src) {
		source = ""
	}
	return AlbumObject{
		Shelf: g.Shelf, SourceID: source,
		ID: g.ID, Slug: g.Slug, Title: g.Title, Description: g.Description,
		Owner: g.OwnerHandle(), SharedWith: shared, CreatedAt: g.CreatedAt,
		MemoryIDs: g.DisplayOrder(members), LinkState: g.LinkState,
	}
}

func (s *server) routeAlbums() {
	s.handleDevice("GET /api/v1/groups", s.listAlbums)
	s.handleDevice("POST /api/v1/groups", s.createAlbum)
	s.mux.HandleFunc("/api/v1/groups", methodNotAllowed("GET, HEAD, POST"))
	s.handleDevice("GET /api/v1/groups/{id}", s.getAlbum)
	s.handleDevice("PATCH /api/v1/groups/{id}", s.patchAlbum)
	s.mux.HandleFunc("/api/v1/groups/{id}", methodNotAllowed("GET, HEAD, PATCH"))
	s.handleDevice("PUT /api/v1/groups/{id}/memories/{memory_id}", s.addToAlbum)
	s.handleDevice("DELETE /api/v1/groups/{id}/memories/{memory_id}", s.removeFromAlbum)
	s.mux.HandleFunc("/api/v1/groups/{id}/memories/{memory_id}", methodNotAllowed("PUT, DELETE"))
}

func notFound(w http.ResponseWriter) {
	WriteError(w, http.StatusNotFound, "not_found", "No such album or memory.", nil)
}

func forbidden(w http.ResponseWriter, message string) {
	WriteError(w, http.StatusForbidden, "forbidden", message, nil)
}

// callerView is the view of the request's member; it writes the 500 itself.
func (s *server) callerView(w http.ResponseWriter, r *http.Request) (*view, bool) {
	mem, _ := MemberFrom(r.Context())
	v, err := s.viewFor(r.Context(), mem)
	if err != nil {
		s.log.Error("reading the albums failed", "err", err)
		internalError(w)
		return nil, false
	}
	return v, true
}

// visibleAlbum is the album {id} if the caller can see it; otherwise it
// writes the 404 itself (api.md §3.9: invisible is nonexistent).
func (v *view) visibleAlbum(w http.ResponseWriter, r *http.Request) (*sidecar.Group, bool) {
	g := v.groups[r.PathValue("id")]
	if g == nil || !v.albumVisible(g) {
		notFound(w)
		return nil, false
	}
	return g, true
}

func (s *server) answerAlbum(w http.ResponseWriter, ctx context.Context, status int, v *view, g *sidecar.Group) {
	mems, err := s.opts.Index.List(ctx)
	if err != nil {
		s.log.Error("listing memories failed", "err", err)
		internalError(w)
		return
	}
	writeJSON(w, status, AlbumResponse{Group: v.albumObject(g, mems)})
}

// listAlbums serves GET /api/v1/groups: the albums the caller can see,
// ordered by id.
func (s *server) listAlbums(w http.ResponseWriter, r *http.Request) {
	v, ok := s.callerView(w, r)
	if !ok {
		return
	}
	gs, err := s.opts.Index.Groups(r.Context())
	if err != nil {
		s.log.Error("listing albums failed", "err", err)
		internalError(w)
		return
	}
	mems, err := s.opts.Index.List(r.Context())
	if err != nil {
		s.log.Error("listing memories failed", "err", err)
		internalError(w)
		return
	}
	out := AlbumList{Groups: []AlbumObject{}}
	for _, g := range gs {
		if v.albumVisible(g) {
			out.Groups = append(out.Groups, v.albumObject(g, mems))
		}
	}
	out.Count = len(out.Groups)
	writeJSON(w, http.StatusOK, out)
}

// getAlbum serves GET /api/v1/groups/{id}.
func (s *server) getAlbum(w http.ResponseWriter, r *http.Request) {
	v, ok := s.callerView(w, r)
	if !ok {
		return
	}
	g, ok := v.visibleAlbum(w, r)
	if !ok {
		return
	}
	s.answerAlbum(w, r.Context(), http.StatusOK, v, g)
}

// albumFields are the decoded fields of a create or patch body; a nil
// pointer is an absent (or null) field.
type albumFields struct {
	title, description *string
	sharedWith         *[]string
	// Creation only: a shelf album is one from the start or never.
	shelf    bool
	sourceID string
	// id is the caller's own ID for the album, "" when the server picks it.
	id string
}

// decodeAlbum reads and checks the body (api.md §3.10). It writes the 400
// itself.
func (s *server) decodeAlbum(w http.ResponseWriter, r *http.Request, create bool) (albumFields, bool) {
	var raw struct {
		Title       json.RawMessage `json:"title"`
		Description json.RawMessage `json:"description"`
		SharedWith  json.RawMessage `json:"shared_with"`
		Shelf       json.RawMessage `json:"shelf"`
		SourceID    json.RawMessage `json:"source_id"`
		ID          json.RawMessage `json:"id"`
	}
	var f albumFields
	if !readJSON(w, r, &raw) {
		return f, false
	}
	if present(raw.Title) {
		var t string
		if json.Unmarshal(raw.Title, &t) != nil {
			invalidRequest(w, "title must be a string.", "title")
			return f, false
		}
		t = cleanText(t)
		if t == "" || utf8.RuneCountInString(t) > MaxAlbumTitleLen {
			invalidRequest(w, "title must have 1 to 200 characters.", "title")
			return f, false
		}
		f.title = &t
	} else if create {
		invalidRequest(w, "title is required.", "title")
		return f, false
	}
	if present(raw.Description) {
		var d string
		if json.Unmarshal(raw.Description, &d) != nil {
			invalidRequest(w, "description must be a string.", "description")
			return f, false
		}
		d = cleanNote(d)
		if utf8.RuneCountInString(d) > MaxAlbumDescriptionLen {
			invalidRequest(w, "description has more than 4000 characters.", "description")
			return f, false
		}
		f.description = &d
	}
	if !create && present(raw.SharedWith) {
		var hs []string
		if json.Unmarshal(raw.SharedWith, &hs) != nil || len(hs) > maxSharedWith {
			invalidRequest(w, "shared_with must be an array of member handles.", "shared_with")
			return f, false
		}
		f.sharedWith = &hs
	}
	if create && present(raw.Shelf) && json.Unmarshal(raw.Shelf, &f.shelf) != nil {
		invalidRequest(w, "shelf must be true or false.", "shelf")
		return f, false
	}
	if create && present(raw.SourceID) {
		if json.Unmarshal(raw.SourceID, &f.sourceID) != nil || !f.shelf {
			invalidRequest(w, "source_id is the ID of the album a shelf album is made from.", "source_id")
			return f, false
		}
	}
	if create && present(raw.ID) {
		if json.Unmarshal(raw.ID, &f.id) != nil || !ulid.Valid(f.id) {
			invalidRequest(w, "id must be a ULID.", "id")
			return f, false
		}
	}
	return f, true
}

// createAlbum serves POST /api/v1/groups: any member creates an album and
// owns it. The group sidecar is written first, then its index row. With an ID
// of the caller's own the call can be repeated: a phone that shares pictures
// into a new album while the server is out of reach sends it later, and again
// when the answer got lost.
func (s *server) createAlbum(w http.ResponseWriter, r *http.Request) {
	v, ok := s.callerView(w, r)
	if !ok {
		return
	}
	mem := v.mem
	f, ok := s.decodeAlbum(w, r, true)
	if !ok {
		return
	}
	if src := v.groups[f.sourceID]; f.sourceID != "" && (src == nil || !v.albumVisible(src)) {
		invalidRequest(w, "source_id names no album you can see.", "source_id")
		return
	}
	ctx := context.WithoutCancel(r.Context())
	now := s.now()
	id := f.id
	if id == "" {
		var err error
		if id, err = ulid.New(now, nil); err != nil {
			internalError(w)
			return
		}
	}
	s.meta.Lock()
	defer s.meta.Unlock()
	if f.id != "" {
		// The file decides, not v: v was read before the lock.
		switch g, err := sidecar.ReadGroup(s.opts.Root, id); {
		case err == nil && g.OwnerHandle() == mem.Handle:
			// The first call may have written the file and not the row, and a memory goes only
			// into albums that have one.
			if err := s.opts.Index.UpsertGroup(ctx, g); err != nil {
				s.log.Error("creating an album again: writing its index row failed", "err", err)
				internalError(w)
				return
			}
			s.answerAlbum(w, ctx, http.StatusOK, v, g)
			return
		case err == nil:
			// Somebody else's: say no more than that it can't be used.
			invalidRequest(w, "id can't be used for a new album.", "id")
			return
		case !errors.Is(err, fs.ErrNotExist):
			s.log.Error("creating an album: reading its ID's sidecar failed", "err", err)
			internalError(w)
			return
		}
	}
	// An empty group's slug carries the day it was minted (sidecar-schema §2).
	sl, err := s.mintSlug(ctx, &now, slug.PrecisionDay)
	if err != nil {
		s.log.Error("creating an album: minting its slug failed", "err", err)
		internalError(w)
		return
	}
	created := sidecar.FormatTime(now.Truncate(time.Second))
	g := &sidecar.Group{
		Schema: sidecar.SchemaGroupV1, ID: id, Slug: sl, Title: *f.title, CreatedAt: created,
		LinkState: sidecar.LinkState{State: sidecar.StateActive, ChangedAt: created},
		Owner:     mem.Handle,
		Shelf:     f.shelf, SourceID: f.sourceID,
	}
	if f.description != nil {
		g.Description = *f.description
	}
	if err := s.writeGroup(ctx, g); err != nil {
		s.log.Error("creating an album failed", "err", err)
		internalError(w)
		return
	}
	s.log.Info("album created", "id", g.ID, "member", mem.Handle)
	s.answerAlbum(w, ctx, http.StatusCreated, v, g)
}

// writeGroup writes group.json, then the index row (ADR 0005 order).
func (s *server) writeGroup(ctx context.Context, g *sidecar.Group) error {
	if err := sidecar.WriteGroup(s.opts.Root, g); err != nil {
		return err
	}
	if err := s.opts.Index.UpsertGroup(ctx, g); err != nil {
		return fmt.Errorf("album %s written, but its index row was not (qmember reindex repairs it): %w", g.ID, err)
	}
	return nil
}

// patchAlbum serves PATCH /api/v1/groups/{id}: title, description and
// shared_with, for the album's owner or the archive's owner. The order of
// checks: visible (404), allowed (403), body (400).
func (s *server) patchAlbum(w http.ResponseWriter, r *http.Request) {
	v, ok := s.callerView(w, r)
	if !ok {
		return
	}
	g, ok := v.visibleAlbum(w, r)
	if !ok {
		return
	}
	if !v.albumEditable(g) {
		forbidden(w, "Only the album's owner can change it.")
		return
	}
	f, ok := s.decodeAlbum(w, r, false)
	if !ok {
		return
	}
	ctx := context.WithoutCancel(r.Context())
	var shared []string
	if f.sharedWith != nil {
		var bad string
		var err error
		shared, bad, err = s.cleanSharedWith(ctx, *f.sharedWith, g.OwnerHandle())
		if err != nil {
			s.log.Error("reading the members failed", "err", err)
			internalError(w)
			return
		}
		if bad != "" {
			WriteError(w, http.StatusBadRequest, "invalid_request", "shared_with names a member who doesn't exist.",
				map[string]any{"field": "shared_with", "handle": bad})
			return
		}
	}
	s.meta.Lock()
	defer s.meta.Unlock()
	// The sidecar decides: read it again, under the lock.
	g, err := sidecar.ReadGroup(s.opts.Root, g.ID)
	if err != nil {
		s.log.Error("reading an album's sidecar failed", "id", r.PathValue("id"), "err", err)
		internalError(w)
		return
	}
	changed := false
	if f.title != nil && *f.title != g.Title {
		g.Title, changed = *f.title, true
	}
	if f.description != nil && *f.description != g.Description {
		g.Description, changed = *f.description, true
	}
	if f.sharedWith != nil {
		if g.Owner == "" {
			g.Owner = sidecar.UploadedByOwner // an album from now on
		}
		shared = removeHandle(shared, g.OwnerHandle())
		if !equalStrings(shared, g.SharedWith) {
			g.SharedWith, changed = shared, true
		}
	}
	if changed {
		if err := s.writeGroup(ctx, g); err != nil {
			s.log.Error("changing an album failed", "id", g.ID, "err", err)
			internalError(w)
			return
		}
		mem, _ := MemberFrom(r.Context())
		s.log.Info("album changed", "id", g.ID, "member", mem.Handle)
	}
	s.answerAlbum(w, ctx, http.StatusOK, v, g)
}

// cleanSharedWith sorts and dedupes handles and drops the album owner's own;
// bad is the first handle that names no member (revoked members count as
// existing).
func (s *server) cleanSharedWith(ctx context.Context, handles []string, owner string) (out []string, bad string, err error) {
	ms, err := s.auth.Members(ctx)
	if err != nil {
		return nil, "", err
	}
	known := map[string]bool{}
	for _, m := range ms {
		known[m.Handle] = true
	}
	seen := map[string]bool{}
	for _, h := range handles {
		if !auth.ValidHandle(h) || !known[h] {
			return nil, h, nil
		}
		if !seen[h] && h != owner {
			seen[h] = true
			out = append(out, h)
		}
	}
	sort.Strings(out)
	return out, "", nil
}

func removeHandle(hs []string, h string) []string {
	out := hs[:0:0]
	for _, x := range hs {
		if x != h {
			out = append(out, x)
		}
	}
	return out
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// albumMemory resolves {id} and {memory_id} for the membership routes, in
// the contract's order: an album the caller can't see, then a memory they
// can't see, is 404 (api.md §3.10). It writes the error itself.
func (s *server) albumMemory(w http.ResponseWriter, r *http.Request) (*view, *sidecar.Group, *sidecar.Memory, bool) {
	v, ok := s.callerView(w, r)
	if !ok {
		return nil, nil, nil, false
	}
	g, ok := v.visibleAlbum(w, r)
	if !ok {
		return nil, nil, nil, false
	}
	m, found, err := s.visibleMemory(r.Context(), v, r.PathValue("memory_id"))
	if err != nil {
		s.log.Error("reading a memory failed", "err", err)
		internalError(w)
		return nil, nil, nil, false
	}
	if !found {
		notFound(w)
		return nil, nil, nil, false
	}
	return v, g, m, true
}

// addToAlbum serves PUT /api/v1/groups/{id}/memories/{memory_id}: a member
// puts their own upload into an album they can see; the archive's owner
// puts in any memory. Idempotent.
func (s *server) addToAlbum(w http.ResponseWriter, r *http.Request) {
	v, g, m, ok := s.albumMemory(w, r)
	if !ok {
		return
	}
	if !v.mem.IsOwner() && !m.UploadedByHandle(v.mem.Handle) {
		forbidden(w, "Only the memory's uploader can put it into an album.")
		return
	}
	s.changeMembership(w, r, v, g, m, true)
}

// removeFromAlbum serves DELETE /api/v1/groups/{id}/memories/{memory_id}:
// the album's owner or the archive's owner takes a memory out. Idempotent.
func (s *server) removeFromAlbum(w http.ResponseWriter, r *http.Request) {
	v, g, m, ok := s.albumMemory(w, r)
	if !ok {
		return
	}
	if !v.albumEditable(g) {
		forbidden(w, "Only the album's owner can take memories out of it.")
		return
	}
	s.changeMembership(w, r, v, g, m, false)
}

func (s *server) changeMembership(w http.ResponseWriter, r *http.Request, v *view, g *sidecar.Group, m *sidecar.Memory, add bool) {
	ctx := context.WithoutCancel(r.Context())
	_, err := s.updateMemory(ctx, m.Dir(), func(m *sidecar.Memory) bool {
		if m.InGroup(g.ID) == add {
			return false
		}
		if add {
			m.Groups = append(m.Groups, g.ID)
		} else {
			m.Groups = removeHandle(m.Groups, g.ID)
		}
		return true
	})
	if err != nil {
		s.log.Error("changing an album's memories failed", "album", g.ID, "memory", m.ID, "err", err)
		internalError(w)
		return
	}
	s.answerAlbum(w, ctx, http.StatusOK, v, g)
}

// updateMemory is updateMemoryLocked for a caller that doesn't hold s.meta,
// with a change that can't fail.
func (s *server) updateMemory(ctx context.Context, dir string, fn func(*sidecar.Memory) bool) (*sidecar.Memory, error) {
	s.meta.Lock()
	defer s.meta.Unlock()
	return s.updateMemoryLocked(ctx, dir, func(m *sidecar.Memory) (bool, error) { return fn(m), nil })
}

// updateMemoryLocked rewrites the sidecar of the memory in dir: read from
// disk (the system of record), change by fn, written atomically, then its
// index row (ADR 0005: sidecar first), then INDEX.csv when one of its
// columns changed (sidecar-schema §7). fn returns false when nothing
// changes; then no file is written. All such rewrites, and album writes,
// are serialised by s.meta, which the caller holds, so two of them never
// lose each other's change.
func (s *server) updateMemoryLocked(ctx context.Context, dir string, fn func(*sidecar.Memory) (bool, error)) (*sidecar.Memory, error) {
	m, err := sidecar.Read(s.opts.Root, dir)
	if err != nil {
		return nil, err
	}
	before := index.CSVRow(m)
	changed, err := fn(m)
	if err != nil {
		return nil, err
	}
	if changed {
		if err := sidecar.Write(s.opts.Root, m); err != nil {
			return nil, err
		}
	}
	// Also when nothing changed: a retry after a failed index write finds
	// the sidecar as it should be and has to repair the row.
	refreshed, err := s.opts.Index.Refresh(ctx, m)
	if err != nil {
		return nil, fmt.Errorf("memory %s written, but its index row was not (a retry or qmember reindex repairs it): %w", m.ID, err)
	}
	if !equalStrings(before, index.CSVRow(m)) || (refreshed && !changed) {
		if err := index.WriteCSV(s.opts.Root); err != nil {
			// A derived file, rewritten by the next change and at start.
			s.log.Warn("INDEX.csv not rewritten", "err", err)
		}
	}
	return m, nil
}
