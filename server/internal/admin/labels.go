package admin

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"

	"github.com/V1ct0reo/qmember/server/internal/label"
	"github.com/V1ct0reo/qmember/server/internal/sidecar"
)

// maxRenderLabels bounds one POST /api/v1/labels/render (api.md §3.14).
const maxRenderLabels = 48

// LabelObject is one drawn label in the answer of labels/render.
type LabelObject struct {
	SVG      string  `json:"svg"`
	WidthMM  float64 `json:"width_mm"`
	HeightMM float64 `json:"height_mm"`
	CodeMM   float64 `json:"code_mm"`
	ModuleMM float64 `json:"module_mm"`
	Problem  *string `json:"problem"`
}

// LabelsResponse is the body of POST /api/v1/labels/render.
type LabelsResponse struct {
	Labels []LabelObject `json:"labels"`
}

func (s *server) routeLabels() {
	s.handleDevice("POST /api/v1/labels/render", s.renderLabels)
	s.mux.HandleFunc("/api/v1/labels/render", methodNotAllowed("POST"))
	s.handleDevice("POST /api/v1/prints/render", s.renderPrint)
	s.handleDevice("GET /api/v1/prints", s.listPrints)
	s.handleDevice("POST /api/v1/prints", s.recordPrint)
	s.mux.HandleFunc("/api/v1/prints", methodNotAllowed("GET, HEAD, POST"))
	s.handleDevice("PATCH /api/v1/prints/{id}", s.patchPrint)
	s.mux.HandleFunc("/api/v1/prints/{id}", func(w http.ResponseWriter, r *http.Request) {
		allow := "PATCH"
		if r.PathValue("id") == "render" {
			allow = "POST" // the mux takes no route of its own for it beside PATCH {id}
		}
		methodNotAllowed(allow)(w, r)
	})
	s.handleDevice("GET /api/v1/prints/{id}/html", s.printHTML)
	s.mux.HandleFunc("/api/v1/prints/{id}/html", methodNotAllowed("GET, HEAD"))
}

// target is a memory or an album a code points at, as the caller sees it.
type target struct {
	ref     TargetRef
	slug    string
	title   string
	date    string // the label's date line
	year    int    // for its decade's colours, 0 without a date
	memory  *sidecar.Memory
	group   *sidecar.Group
	members []*sidecar.Memory // of the album, in display order
}

// targets looks up what the refs name, in their order. ok is false when the
// caller can't see one of them: unknown and invisible are the same (api.md
// §3.9).
func (s *server) targets(ctx context.Context, v *view, refs []TargetRef) (out []target, ok bool, err error) {
	mems, err := s.opts.Index.List(ctx)
	if err != nil {
		return nil, false, err
	}
	byID := make(map[string]*sidecar.Memory, len(mems))
	for _, m := range mems {
		byID[m.ID] = m
	}
	visible := v.visibleMemories(mems)
	for _, ref := range refs {
		if !v.targetVisible(ref, visible) {
			return nil, false, nil
		}
		if ref.Scope == scopeMemory {
			m := byID[ref.ID]
			out = append(out, target{ref: ref, slug: m.Slug, title: m.Title, date: m.LabelDate(), year: m.Year(), memory: m})
			continue
		}
		g := v.groups[ref.ID]
		t := target{ref: ref, slug: g.Slug, title: g.Title, group: g}
		var in, active []*sidecar.Memory
		for _, m := range mems {
			if m.InGroup(g.ID) {
				in = append(in, m)
				if m.LinkState.Playable() {
					active = append(active, m)
				}
			}
		}
		for _, id := range g.DisplayOrder(in) {
			t.members = append(t.members, byID[id])
		}
		// As the album's page counts them: without the removed ones.
		t.date = count(len(active), "memory", "memories")
		if span := sidecar.YearSpan(active); span != "" {
			t.date += " · " + span
		}
		t.year = commonDecade(active)
		out = append(out, t)
	}
	return out, true, nil
}

func count(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}

// commonDecade is a year in the decade most of the memories are from, the
// earlier one of two; 0 if most have no date.
func commonDecade(mems []*sidecar.Memory) int {
	n := map[int]int{}
	for _, m := range mems {
		n[m.Year()/10*10]++
	}
	best := 0
	for d, c := range n {
		if c > n[best] || (c == n[best] && d < best) {
			best = d
		}
	}
	return best
}

// draw draws one label for a target. title nil means the target's own.
func draw(base string, t target, title *string, line string, f label.Format, look label.Look) (label.Label, string, error) {
	kind := "m"
	if t.ref.Scope == scopeGroup {
		kind = "g"
	}
	text, err := label.URL(base, kind, t.slug)
	if err != nil {
		return label.Label{}, "", err
	}
	u, err := url.Parse(base)
	if err != nil {
		return label.Label{}, "", err
	}
	own := t.title
	if title != nil {
		own = *title
	}
	l, err := label.Render(label.Spec{
		URL: text, Address: u.Host + "/c", Slug: t.slug, Title: own, Line: line,
		Date: t.date, Year: t.year, Look: look, Format: f,
	})
	return l, text, err
}

// badAddress answers for a viewer address no code can carry (an IPv6
// literal, a path): better no code than one that can't be scanned.
func (s *server) badAddress(w http.ResponseWriter, err error) {
	s.log.Error("drawing a label failed", "err", err)
	invalidRequest(w, "This server's viewer address can't be put into a QR code; set viewer_base_url.", "viewer_base_url")
}

// renderLabels serves POST /api/v1/labels/render (api.md §3.14): previews.
// The print gate doesn't apply, nothing is recorded.
func (s *server) renderLabels(w http.ResponseWriter, r *http.Request) {
	v, ok := s.callerView(w, r)
	if !ok {
		return
	}
	var raw struct {
		Labels []struct {
			rawItem
			Format json.RawMessage `json:"format"`
			Look   json.RawMessage `json:"look"`
		} `json:"labels"`
	}
	if !readJSONMax(w, r, &raw, maxSheetBody) {
		return
	}
	n := len(raw.Labels)
	if n < 1 || n > maxRenderLabels {
		invalidRequest(w, fmt.Sprintf("labels must hold 1 to %d labels.", maxRenderLabels), "labels")
		return
	}
	items, refs := make([]SheetItem, n), make([]TargetRef, n)
	formats, looks := make([]label.Format, n), make([]label.Look, n)
	for i, rl := range raw.Labels {
		at := fmt.Sprintf("labels[%d]", i)
		var ferr *fieldError
		items[i], ferr = rl.decode(at)
		if ferr == nil {
			formats[i], ferr = formatField(rl.Format, at+".format", "")
		}
		if ferr == nil {
			looks[i], ferr = lookField(rl.Look, at+".look")
		}
		if ferr != nil {
			ferr.write(w)
			return
		}
		refs[i] = items[i].Target
	}
	ts, ok, err := s.targets(r.Context(), v, refs)
	if err != nil {
		s.log.Error("labels: reading the targets failed", "err", err)
		internalError(w)
		return
	}
	if !ok {
		notFound(w)
		return
	}
	out := LabelsResponse{Labels: make([]LabelObject, n)}
	base := s.viewerBaseURL(r)
	for i, t := range ts {
		l, _, err := draw(base, t, items[i].Title, items[i].Line, formats[i], looks[i])
		if err != nil {
			s.badAddress(w, err)
			return
		}
		o := LabelObject{SVG: l.SVG, WidthMM: formats[i].W, HeightMM: formats[i].H, CodeMM: l.CodeMM, ModuleMM: l.ModuleMM}
		if l.Problem != "" {
			o.Problem = &l.Problem
		}
		out.Labels[i] = o
	}
	writeJSON(w, http.StatusOK, out)
}
