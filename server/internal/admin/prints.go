package admin

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/V1ct0reo/qmember/server/internal/dataroot"
	"github.com/V1ct0reo/qmember/server/internal/label"
	"github.com/V1ct0reo/qmember/server/internal/sidecar"
	"github.com/V1ct0reo/qmember/server/internal/ulid"
)

const maxPrintNoteLen = 500

// PrintRendered is the body of POST /api/v1/prints/render.
type PrintRendered struct {
	HTML  string   `json:"html"`
	Slugs []string `json:"slugs"`
	Pages int      `json:"pages"`
}

// PrintObject is a print as the API shows it (api.md §3.16).
type PrintObject struct {
	ID        string            `json:"id"`
	PrintedAt string            `json:"printed_at"`
	PrintedBy string            `json:"printed_by"`
	Note      string            `json:"note,omitempty"`
	Format    string            `json:"format"`
	Look      json.RawMessage   `json:"look"`
	Items     []PrintItemObject `json:"items"`
}

// PrintItemObject is one label of a PrintObject.
type PrintItemObject struct {
	Target  sidecar.Target `json:"target"`
	Title   *string        `json:"title,omitempty"`
	Line    string         `json:"line,omitempty"`
	ShelfID string         `json:"shelf_id,omitempty"`
}

// PrintResponse is the body of the single-print answers.
type PrintResponse struct {
	Print PrintObject `json:"print"`
}

// PrintList is the body of GET /api/v1/prints.
type PrintList struct {
	Count  int           `json:"count"`
	Prints []PrintObject `json:"prints"`
}

// printRequest is a decoded body of prints/render or prints.
type printRequest struct {
	items   []SheetItem
	format  label.Format
	look    label.Look
	slugs   []string
	note    string
	shelfID string
}

// decodePrint reads and checks the body; record is true for POST /prints,
// which has more in it. It writes the error answer itself.
func decodePrint(w http.ResponseWriter, r *http.Request, record bool) (printRequest, bool) {
	var raw struct {
		Items   []rawItem       `json:"items"`
		Format  json.RawMessage `json:"format"`
		Look    json.RawMessage `json:"look"`
		Slugs   json.RawMessage `json:"slugs"`
		Note    json.RawMessage `json:"note"`
		ShelfID json.RawMessage `json:"shelf_id"`
	}
	var req printRequest
	if !readJSONMax(w, r, &raw, maxSheetBody) {
		return req, false
	}
	decode := func() (ferr *fieldError) {
		if req.items, ferr = decodeItems(raw.Items, 1); ferr != nil {
			return ferr
		}
		if req.format, ferr = formatField(raw.Format, "format", ""); ferr != nil {
			return ferr
		}
		if req.look, ferr = lookField(raw.Look, "look"); ferr != nil || !record {
			return ferr
		}
		if json.Unmarshal(raw.Slugs, &req.slugs) != nil || len(req.slugs) != len(req.items) {
			return &fieldError{"slugs", "slugs must be the list prints/render answered with."}
		}
		note, ferr := textField(raw.Note, "note", maxPrintNoteLen, cleanNote)
		if ferr != nil {
			return ferr
		}
		if note != nil {
			req.note = *note
		}
		req.shelfID, ferr = shelfField(raw.ShelfID, "shelf_id")
		return ferr
	}
	if ferr := decode(); ferr != nil {
		ferr.write(w)
		return req, false
	}
	return req, true
}

// run is one print as it was drawn: the page, and what the ledger has to
// know about each label.
type run struct {
	base   string
	html   string
	pages  int
	slugs  []string
	labels []drawnLabel
}

type drawnLabel struct {
	encoded string
	title   string // as printed
	qr      sidecar.LabelQR
}

// runs remembers the last pages handed out, so that the ledger keeps the
// very page that went to the printer: between the two calls somebody may
// have changed a title, or the phone may reach the server by another
// address. It is a convenience of a few minutes; without it (a restart) the
// page is drawn again from what is known then.
type runs struct {
	mu   sync.Mutex
	keys [][32]byte
	byID map[[32]byte]*run
}

const maxRuns = 4

func (c *runs) put(key [32]byte, r *run) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.byID == nil {
		c.byID = map[[32]byte]*run{}
	}
	if c.byID[key] == nil {
		c.keys = append(c.keys, key)
	}
	c.byID[key] = r
	if len(c.keys) > maxRuns {
		delete(c.byID, c.keys[0])
		c.keys = slices.Delete(c.keys, 0, 1)
	}
}

func (c *runs) get(key [32]byte) *run {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.byID[key]
}

// runKey identifies a page: who asked, what for, and the codes in it.
func runKey(member string, req printRequest, slugs []string) [32]byte {
	items := slices.Clone(req.items)
	for i := range items {
		items[i].ShelfID = "" // not on the page
	}
	b, _ := json.Marshal([]any{member, items, req.format.Name, req.look, slugs})
	return sha256.Sum256(b)
}

// preparePrint does what both print calls check, in the contract's order:
// the targets (404), the gate (409), the labels (422). It writes the error
// answer itself.
func (s *server) preparePrint(w http.ResponseWriter, r *http.Request, v *view, req printRequest) ([]target, bool) {
	refs := make([]TargetRef, len(req.items))
	for i, it := range req.items {
		refs[i] = it.Target
	}
	ts, ok, err := s.targets(r.Context(), v, refs)
	if err != nil {
		s.log.Error("prints: reading the targets failed", "err", err)
		internalError(w)
		return nil, false
	}
	if !ok {
		notFound(w)
		return nil, false
	}
	// ADR 0014: printing is the step that can't be taken back, so nothing is
	// printed before it is in the offsite backup. Until backups exist (M3)
	// that is nothing at all.
	if s.opts.Config.PrintGate != dataroot.PrintGateOff {
		ids := []string{}
		for _, t := range ts {
			if !backedUp(t) {
				ids = append(ids, t.ref.ID)
			}
		}
		if len(ids) > 0 {
			WriteError(w, http.StatusConflict, "not_backed_up", "A code is printed only once what it opens is in the offsite backup.",
				map[string]any{"ids": ids})
			return nil, false
		}
	}
	return ts, true
}

// backedUp reports whether a target is in the offsite backup: never, until
// M3 brings backups and their stamps (backed_up_at).
func backedUp(target) bool { return false }

// drawRun draws the page. It writes the error answer itself.
func (s *server) drawRun(w http.ResponseWriter, base string, req printRequest, ts []target) (*run, bool) {
	out := &run{base: base}
	svgs := make([]string, len(ts))
	for i, t := range ts {
		l, encoded, err := draw(base, t, req.items[i].Title, req.items[i].Line, req.format, req.look)
		if err != nil {
			s.badAddress(w, err)
			return nil, false
		}
		if l.Problem != "" {
			WriteError(w, http.StatusUnprocessableEntity, "unsafe_label", "This label might not scan; change its look.",
				map[string]any{"index": i, "problem": l.Problem})
			return nil, false
		}
		title := t.title
		if req.items[i].Title != nil {
			title = *req.items[i].Title
		}
		svgs[i] = l.SVG
		out.slugs = append(out.slugs, t.slug)
		out.labels = append(out.labels, drawnLabel{encoded: encoded, title: title,
			qr: sidecar.LabelQR{Version: l.Version, EC: l.EC, ModuleMM: l.ModuleMM}})
	}
	out.html, out.pages = label.Page(req.format, svgs)
	return out, true
}

// renderPrint serves POST /api/v1/prints/render (api.md §3.16): the page to
// hand to the printer. Nothing is recorded.
func (s *server) renderPrint(w http.ResponseWriter, r *http.Request) {
	v, ok := s.callerView(w, r)
	if !ok {
		return
	}
	req, ok := decodePrint(w, r, false)
	if !ok {
		return
	}
	ts, ok := s.preparePrint(w, r, v, req)
	if !ok {
		return
	}
	run, ok := s.drawRun(w, s.viewerBaseURL(r), req, ts)
	if !ok {
		return
	}
	s.runs.put(runKey(v.mem.Handle, req, run.slugs), run)
	writeJSON(w, http.StatusOK, PrintRendered{HTML: run.html, Slugs: run.slugs, Pages: run.pages})
}

func conflict(w http.ResponseWriter, ids []string) {
	WriteError(w, http.StatusConflict, "conflict", "A code has changed since the page was drawn; render it again.",
		map[string]any{"ids": ids})
}

// recordPrint serves POST /api/v1/prints: the person says it was printed.
//
// The order is the point (ADR 0003, ADR 0014). First, under the lock that
// also guards every edit, the slugs are compared and frozen: from here on no
// corrected date changes a code that is on paper. Then the ledger: the
// labels, the page, print.json last. If it stops in between, a slug is
// frozen that needn't be, never the other way round.
func (s *server) recordPrint(w http.ResponseWriter, r *http.Request) {
	v, ok := s.callerView(w, r)
	if !ok {
		return
	}
	req, ok := decodePrint(w, r, true)
	if !ok {
		return
	}
	ts, ok := s.preparePrint(w, r, v, req)
	if !ok {
		return
	}
	var changed []string
	for i, t := range ts {
		if t.slug != req.slugs[i] {
			changed = append(changed, t.ref.ID)
		}
	}
	if changed != nil {
		conflict(w, changed)
		return
	}
	run := s.runs.get(runKey(v.mem.Handle, req, req.slugs))
	if run == nil {
		if run, ok = s.drawRun(w, s.viewerBaseURL(r), req, ts); !ok {
			return
		}
	}

	ctx := context.WithoutCancel(r.Context())
	now := s.now()
	batch, err := ulid.New(now, nil)
	if err != nil {
		internalError(w)
		return
	}
	look, err := json.Marshal(req.look)
	if err != nil {
		internalError(w)
		return
	}
	p := &sidecar.Print{
		Schema: sidecar.SchemaPrintV1, ID: batch, PrintedAt: sidecar.FormatTime(now.Truncate(time.Second)),
		PrintedBy: v.mem.Handle, Note: req.note, Format: req.format.Name, Look: look, Base: run.base,
	}
	// A shelf album that went away, or was never one the caller sees, is
	// skipped: the paper is out of the printer already.
	if v.shelf(req.shelfID) != nil {
		p.ShelfID = req.shelfID
	}
	for i, it := range req.items {
		id, err := ulid.New(now, nil)
		if err != nil {
			internalError(w)
			return
		}
		item := sidecar.PrintItem{LabelID: id, Line: it.Line, Title: &run.labels[i].title,
			Target: sidecar.Target{Scope: it.Target.Scope, ID: it.Target.ID, Slug: req.slugs[i]}}
		if v.shelf(it.ShelfID) != nil {
			item.ShelfID = it.ShelfID
		}
		p.Items = append(p.Items, item)
	}

	changed, err = s.freeze(ctx, v, p, ts)
	if err != nil {
		s.log.Error("prints: freezing the slugs failed", "print", batch, "err", err)
		internalError(w)
		return
	}
	if changed != nil {
		conflict(w, changed)
		return
	}
	if err := s.writeLedger(p, run, ts); err != nil {
		s.log.Error("prints: writing the ledger failed", "print", batch, "err", err)
		internalError(w)
		return
	}
	if err := s.opts.Index.UpsertPrint(ctx, p); err != nil {
		// The ledger has it. A 500 would make the app record it twice.
		s.log.Error("prints: recorded, but not in the index (qmember reindex repairs it)", "print", batch, "err", err)
	}
	s.log.Info("print recorded", "print", batch, "member", v.mem.Handle, "labels", len(p.Items))
	s.answerPrint(w, ctx, http.StatusCreated, v, p)
}

// freeze puts the print on every target's print_batches, after making sure
// that none of the slugs has changed: it reads the sidecars, not the index.
// Memories go into their shelf album in the same write. changed names the
// targets whose slug isn't the printed one; then nothing was written.
func (s *server) freeze(ctx context.Context, v *view, p *sidecar.Print, ts []target) (changed []string, err error) {
	s.meta.Lock()
	defer s.meta.Unlock()
	groups := map[string]*sidecar.Group{}
	for i, t := range ts {
		current := ""
		if t.group != nil {
			g, err := sidecar.ReadGroup(s.opts.Root, t.group.ID)
			if err != nil {
				return nil, err
			}
			groups[g.ID], current = g, g.Slug
		} else {
			m, err := sidecar.Read(s.opts.Root, t.memory.Dir())
			if err != nil {
				return nil, err
			}
			current = m.Slug
		}
		if current != p.Items[i].Target.Slug {
			changed = append(changed, t.ref.ID)
		}
	}
	if changed != nil {
		return changed, nil
	}
	for i, t := range ts {
		if g := groups[t.ref.ID]; g != nil {
			g.PrintBatches = append(g.PrintBatches, p.ID)
			if err := s.writeGroup(ctx, g); err != nil {
				return nil, err
			}
			continue
		}
		shelf := p.ItemShelf(i)
		if _, err := s.updateMemoryLocked(ctx, t.memory.Dir(), func(m *sidecar.Memory) (bool, error) {
			m.PrintBatches = append(m.PrintBatches, p.ID)
			v.shelve(m, shelf)
			return true, nil
		}); err != nil {
			return nil, err
		}
	}
	return nil, nil
}

// shelve puts a memory into a shelf album where §3.10 allows the caller to,
// and reports whether that changed it.
func (v *view) shelve(m *sidecar.Memory, shelf string) bool {
	if v.shelf(shelf) == nil || m.InGroup(shelf) || !v.memoryVisible(m) || (!v.mem.IsOwner() && !m.UploadedByHandle(v.mem.Handle)) {
		return false
	}
	m.Groups = append(m.Groups, shelf)
	return true
}

// writeLedger writes the labels, the page and then print.json.
func (s *server) writeLedger(p *sidecar.Print, run *run, ts []target) error {
	for i, it := range p.Items {
		d := run.labels[i]
		_, rest, _ := strings.Cut(d.encoded, "://")
		host, _, _ := strings.Cut(rest, "/")
		var words []string
		for _, s := range []string{d.title, it.Line} {
			if s != "" {
				words = append(words, s)
			}
		}
		l := &sidecar.Label{
			Schema: sidecar.SchemaLabelV1, ID: it.LabelID, Encoded: d.encoded, Host: host, Target: it.Target,
			PrintBatch: p.ID, PrintedAt: p.PrintedAt, QR: d.qr, Status: sidecar.StatusPrinted,
			Caption: strings.Join(words, "\n"), ShelfID: p.ItemShelf(i),
		}
		for _, m := range ts[i].members {
			l.Manifest = append(l.Manifest, m.Slug)
		}
		if err := sidecar.WriteLabel(s.opts.Root, l); err != nil {
			return err
		}
	}
	if err := dataroot.MkdirAllSynced(s.opts.Root.Abs(p.Dir())); err != nil {
		return err
	}
	if err := dataroot.WriteFileAtomic(s.opts.Root.Abs(path.Join(p.Dir(), sidecar.SheetFileName)), []byte(run.html)); err != nil {
		return err
	}
	return sidecar.WritePrint(s.opts.Root, p)
}

// printObject is the print with only what the caller can see of it. seen
// and all say whether that is anything, and whether it is everything.
func (v *view) printObject(p *sidecar.Print, visible map[string]bool) (o PrintObject, seen, all bool) {
	o = PrintObject{ID: p.ID, PrintedAt: p.PrintedAt, PrintedBy: p.PrintedBy, Note: p.Note, Format: p.Format, Look: p.Look, Items: []PrintItemObject{}}
	for i, it := range p.Items {
		if !v.targetVisible(TargetRef{Scope: it.Target.Scope, ID: it.Target.ID}, visible) {
			continue
		}
		shelf := p.ItemShelf(i)
		if v.shelf(shelf) == nil {
			shelf = ""
		}
		o.Items = append(o.Items, PrintItemObject{Target: it.Target, Title: it.Title, Line: it.Line, ShelfID: shelf})
	}
	return o, len(o.Items) > 0, len(o.Items) == len(p.Items)
}

func (s *server) answerPrint(w http.ResponseWriter, ctx context.Context, status int, v *view, p *sidecar.Print) {
	mems, err := s.opts.Index.List(ctx)
	if err != nil {
		s.log.Error("prints: listing memories failed", "err", err)
		internalError(w)
		return
	}
	o, _, _ := v.printObject(p, v.visibleMemories(mems))
	writeJSON(w, status, PrintResponse{Print: o})
}

// listPrints serves GET /api/v1/prints: newest first, what the caller can
// see of them.
func (s *server) listPrints(w http.ResponseWriter, r *http.Request) {
	v, ok := s.callerView(w, r)
	if !ok {
		return
	}
	prints, err := s.opts.Index.Prints(r.Context())
	var mems []*sidecar.Memory
	if err == nil {
		mems, err = s.opts.Index.List(r.Context())
	}
	if err != nil {
		s.log.Error("listing prints failed", "err", err)
		internalError(w)
		return
	}
	visible := v.visibleMemories(mems)
	out := PrintList{Prints: []PrintObject{}}
	for _, p := range prints {
		if o, seen, _ := v.printObject(p, visible); seen {
			out.Prints = append(out.Prints, o)
		}
	}
	out.Count = len(out.Prints)
	writeJSON(w, http.StatusOK, out)
}

// visiblePrint is the print {id} as its file has it, if the caller can see
// something of it; otherwise it writes the 404 itself.
func (s *server) visiblePrint(w http.ResponseWriter, r *http.Request, v *view) (p *sidecar.Print, all, ok bool) {
	id := r.PathValue("id")
	if !ulid.Valid(id) {
		notFound(w)
		return nil, false, false
	}
	p, err := sidecar.ReadPrint(s.opts.Root, id)
	if errors.Is(err, os.ErrNotExist) {
		notFound(w)
		return nil, false, false
	}
	var mems []*sidecar.Memory
	if err == nil {
		mems, err = s.opts.Index.List(r.Context())
	}
	if err != nil {
		s.log.Error("reading a print failed", "print", id, "err", err)
		internalError(w)
		return nil, false, false
	}
	_, seen, all := v.printObject(p, v.visibleMemories(mems))
	if !seen {
		notFound(w)
		return nil, false, false
	}
	return p, all, true
}

// printHTML serves GET /api/v1/prints/{id}/html: the stored page. It shows
// every label at once, so the caller has to be able to see them all.
func (s *server) printHTML(w http.ResponseWriter, r *http.Request) {
	v, ok := s.callerView(w, r)
	if !ok {
		return
	}
	p, all, ok := s.visiblePrint(w, r, v)
	if !ok {
		return
	}
	if !all {
		notFound(w)
		return
	}
	b, err := os.ReadFile(s.opts.Root.Abs(path.Join(p.Dir(), sidecar.SheetFileName)))
	if errors.Is(err, fs.ErrNotExist) {
		s.log.Error("a print has lost its page (qmember verify)", "print", p.ID)
		notFound(w)
		return
	}
	if err != nil {
		s.log.Error("reading a print's page failed", "print", p.ID, "err", err)
		internalError(w)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"html": string(b)})
}

// patchPrint serves PATCH /api/v1/prints/{id}: what the labels are for, for
// whoever printed them and the archive's owner. The order of checks is that
// of the albums: visible (404), allowed (403), body (400).
func (s *server) patchPrint(w http.ResponseWriter, r *http.Request) {
	v, ok := s.callerView(w, r)
	if !ok {
		return
	}
	p, _, ok := s.visiblePrint(w, r, v)
	if !ok {
		return
	}
	if !v.mem.IsOwner() && p.PrintedBy != v.mem.Handle {
		forbidden(w, "Only whoever printed it can change its note.")
		return
	}
	var raw struct {
		Note    json.RawMessage `json:"note"`
		ShelfID json.RawMessage `json:"shelf_id"`
	}
	if !readJSON(w, r, &raw) {
		return
	}
	note, ferr := textField(raw.Note, "note", maxPrintNoteLen, cleanNote)
	var shelf string
	if ferr == nil {
		shelf, ferr = shelfField(raw.ShelfID, "shelf_id")
	}
	if ferr == nil && shelf != "" && v.shelf(shelf) == nil {
		ferr = &fieldError{"shelf_id", "shelf_id names no shelf album you can see."}
	}
	if ferr != nil {
		ferr.write(w)
		return
	}
	ctx := context.WithoutCancel(r.Context())
	p, err := s.changePrint(ctx, v, p.ID, note, present(raw.ShelfID), shelf)
	if err != nil {
		s.log.Error("changing a print failed", "print", r.PathValue("id"), "err", err)
		internalError(w)
		return
	}
	s.answerPrint(w, ctx, http.StatusOK, v, p)
}

// changePrint writes the note and, if setShelf, the print's shelf album: it
// counts for the items that name none themselves. Their memories go into it
// and their labels say so; the memories stay in an earlier one.
func (s *server) changePrint(ctx context.Context, v *view, id string, note *string, setShelf bool, shelf string) (*sidecar.Print, error) {
	s.meta.Lock()
	defer s.meta.Unlock()
	p, err := sidecar.ReadPrint(s.opts.Root, id)
	if err != nil {
		return nil, err
	}
	if note != nil {
		p.Note = *note
	}
	if setShelf {
		p.ShelfID = shelf
		for i, it := range p.Items {
			if it.ShelfID != "" {
				continue
			}
			if err := s.setLabelShelf(it.LabelID, p.ItemShelf(i)); err != nil {
				return nil, err
			}
			if it.Target.Scope != scopeMemory || shelf == "" {
				continue
			}
			dir, found, err := s.opts.Index.MemoryDir(ctx, it.Target.ID)
			if err != nil {
				return nil, err
			}
			if !found {
				continue
			}
			if _, err := s.updateMemoryLocked(ctx, dir, func(m *sidecar.Memory) (bool, error) { return v.shelve(m, shelf), nil }); err != nil {
				return nil, err
			}
		}
	}
	if err := sidecar.WritePrint(s.opts.Root, p); err != nil {
		return nil, err
	}
	if err := s.opts.Index.UpsertPrint(ctx, p); err != nil {
		return nil, fmt.Errorf("print %s written, but its index row was not (a retry or qmember reindex repairs it): %w", p.ID, err)
	}
	return p, nil
}

func (s *server) setLabelShelf(id, shelf string) error {
	l, err := sidecar.ReadLabel(s.opts.Root, id)
	if errors.Is(err, fs.ErrNotExist) {
		return nil // qmember verify reports it; the print is still right
	}
	if err != nil || l.ShelfID == shelf {
		return err
	}
	l.ShelfID = shelf
	return sidecar.WriteLabel(s.opts.Root, l)
}
