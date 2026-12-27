package admin

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/V1ct0reo/qmember/server/internal/ai"
	"github.com/V1ct0reo/qmember/server/internal/sidecar"
	"github.com/V1ct0reo/qmember/server/internal/ulid"
)

// Limits of §3.17.
const (
	maxQueryLen     = 500
	defaultHits     = 60
	maxHits         = 200
	maxCompare      = 6
	maxDraftModels  = 6
	maxNamedFaces   = 2000
	defaultMinFaces = 3
)

// aiLanguages are the languages titles are drafted in.
var aiLanguages = []string{"en", "de"}

func (s *server) routeAI() {
	if s.ai == nil {
		return // no such routes: the feature isn't listed either
	}
	for path, methods := range map[string]map[string]http.HandlerFunc{
		"/api/v1/ai":                   {"GET": s.aiStatus},
		"/api/v1/ai/settings":          {"PUT": s.putAISettings},
		"/api/v1/ai/me":                {"PUT": s.putAIMe},
		"/api/v1/ai/search":            {"GET": s.aiSearch},
		"/api/v1/ai/people":            {"GET": s.aiPeople, "POST": s.namePerson},
		"/api/v1/ai/people/{id}":       {"DELETE": s.unnamePerson},
		"/api/v1/memories/{id}/drafts": {"GET": s.listDrafts, "POST": s.askDrafts},
		"/api/v1/memories/{id}/drafts/{draft_id}/verdict": {"PUT": s.decideDraft},
	} {
		var allow []string
		for m, h := range methods {
			s.handleDevice(m+" "+path, h)
			allow = append(allow, m)
		}
		if slices.Contains(allow, "GET") {
			allow = append(allow, "HEAD")
		}
		slices.Sort(allow)
		s.mux.HandleFunc(path, methodNotAllowed(strings.Join(allow, ", ")))
	}
}

// AIModel is a model as the API shows it: the service's entry, how it is
// used and how it has done here.
type AIModel struct {
	ai.Model
	ai.Stat
}

// AIStatus is the body of GET /api/v1/ai.
type AIStatus struct {
	Reachable  bool        `json:"reachable"`
	GPU        *ai.GPU     `json:"gpu"`
	MeasuredOn string      `json:"measured_on,omitempty"`
	Settings   ai.Settings `json:"settings"`
	// MayChange: the caller is the archive's owner.
	MayChange bool `json:"may_change"`
	// MyFaces is the caller's own switch for faces.
	MyFaces bool `json:"my_faces"`
	// Pictures and FacePictures are how many memories there are to look at,
	// for search and for faces.
	Pictures      int       `json:"pictures"`
	FacePictures  int       `json:"face_pictures"`
	WaitingDrafts int       `json:"waiting_drafts"`
	Models        []AIModel `json:"models"`
}

func (s *server) aiFailed(w http.ResponseWriter, what string, err error) {
	var se *ai.ServiceError
	switch {
	case errors.Is(err, ai.ErrUnreachable):
		WriteError(w, http.StatusServiceUnavailable, "processing_unavailable", "The processing service can't be reached.", nil)
	case errors.As(err, &se):
		s.log.Warn("ai: "+what+" failed", "err", err)
		WriteError(w, http.StatusServiceUnavailable, "processing_failed", draftProblem(err), nil)
	default:
		s.log.Error("ai: "+what+" failed", "err", err)
		internalError(w)
	}
}

func (s *server) aiStatus(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	mem, _ := MemberFrom(ctx)
	set, err := s.ai.store.Settings(ctx)
	if err != nil {
		s.aiFailed(w, "reading the settings", err)
		return
	}
	on, err := s.ai.store.FaceMembers(ctx)
	if err != nil {
		s.aiFailed(w, "reading the members", err)
		return
	}
	stats, err := s.ai.store.Stats(ctx)
	if err != nil {
		s.aiFailed(w, "reading the results", err)
		return
	}
	mems, err := s.opts.Index.List(ctx)
	if err != nil {
		s.aiFailed(w, "listing memories", err)
		return
	}
	st := AIStatus{Settings: set, MayChange: mem.IsOwner(), MyFaces: on[mem.Handle], Models: []AIModel{}}
	for _, m := range mems {
		if processable(m) {
			st.Pictures++
			if wantsFaces(m, on) {
				st.FacePictures++
			}
		}
	}
	s.ai.mu.Lock()
	st.WaitingDrafts = len(s.ai.drafts)
	s.ai.mu.Unlock()
	info, err := s.ai.client.Info(ctx)
	if err == nil {
		st.Reachable, st.GPU, st.MeasuredOn = true, info.GPU, info.MeasuredOn
		for _, m := range info.Models {
			st.Models = append(st.Models, AIModel{Model: m, Stat: stats[[2]string{m.Task, m.ID}]})
		}
	} else if !errors.Is(err, ai.ErrUnreachable) {
		s.log.Warn("ai: the service answers oddly", "err", err)
	}
	writeJSON(w, http.StatusOK, st)
}

// putAISettings replaces the settings as a whole; the owner only.
func (s *server) putAISettings(w http.ResponseWriter, r *http.Request) {
	mem, _ := MemberFrom(r.Context())
	if !mem.IsOwner() {
		forbidden(w, "Only the archive's owner may change what is processed.")
		return
	}
	var set ai.Settings
	if !readJSON(w, r, &set) {
		return
	}
	if !slices.Contains(aiLanguages, set.Language) {
		invalidRequest(w, "language must be en or de.", "language")
		return
	}
	info, err := s.ai.client.Info(r.Context())
	if err != nil {
		s.aiFailed(w, "asking for the models", err)
		return
	}
	for name, t := range map[string]*ai.Task{ai.TaskEmbed: &set.Embed, ai.TaskFaces: &set.Faces, ai.TaskDescribe: &set.Describe} {
		if _, ok := info.Model(name, t.Model); !ok {
			invalidRequest(w, "There is no such model for "+name+".", name+".model")
			return
		}
		t.Compare = slices.DeleteFunc(slices.Compact(slices.Clone(t.Compare)), func(id string) bool { return id == t.Model })
		if t.Compare == nil {
			t.Compare = []string{}
		}
		if len(t.Compare) > maxCompare || slices.ContainsFunc(t.Compare, func(id string) bool { _, ok := info.Model(name, id); return !ok }) {
			invalidRequest(w, "compare must hold at most 6 models of "+name+".", name+".compare")
			return
		}
	}
	if err := s.ai.store.SaveSettings(r.Context(), set, s.now()); err != nil {
		s.aiFailed(w, "saving the settings", err)
		return
	}
	s.log.Info("processing settings changed", "embed", set.Embed.On, "faces", set.Faces.On, "describe", set.Describe.On)
	s.ai.mu.Lock()
	s.ai.changed = true
	s.ai.mu.Unlock()
	s.wakeAI()
	s.aiStatus(w, r)
}

// putAIMe is the caller's own switch for faces. Off also deletes what was
// found: numbers that recognise a face are not kept against somebody's will.
func (s *server) putAIMe(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Faces *bool `json:"faces"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	if body.Faces == nil {
		invalidRequest(w, "faces must be true or false.", "faces")
		return
	}
	mem, _ := MemberFrom(r.Context())
	ctx := context.WithoutCancel(r.Context())
	if err := s.ai.store.SetFaceMember(ctx, mem.Handle, *body.Faces); err != nil {
		s.aiFailed(w, "saving the switch", err)
		return
	}
	if !*body.Faces {
		mems, err := s.opts.Index.List(ctx)
		if err != nil {
			s.aiFailed(w, "listing memories", err)
			return
		}
		var ids []string
		for _, m := range mems {
			if m.UploadedByHandle(mem.Handle) {
				ids = append(ids, m.ID)
			}
		}
		if err := s.ai.store.ForgetFaces(ctx, ids); err != nil {
			s.aiFailed(w, "forgetting faces", err)
			return
		}
	}
	s.ai.mu.Lock()
	s.ai.changed = true
	s.ai.mu.Unlock()
	s.wakeAI()
	s.aiStatus(w, r)
}

// visibleIDs are the memories this caller may see and that aren't removed
// (api.md §3.9): the filter of everything a model found.
func (s *server) visibleIDs(ctx context.Context, v *view) (map[string]*sidecar.Memory, error) {
	mems, err := s.opts.Index.List(ctx)
	if err != nil {
		return nil, err
	}
	out := make(map[string]*sidecar.Memory, len(mems))
	for _, m := range mems {
		if m.LinkState.Playable() && v.memoryVisible(m) {
			out[m.ID] = m
		}
	}
	return out, nil
}

// AIHits is the body of GET /api/v1/ai/search.
type AIHits struct {
	Model string `json:"model"`
	// Searched is how many memories were compared.
	Searched int `json:"searched"`
	// Mean is the mean score of all of them: about that of a picture that
	// has nothing to do with the words.
	Mean     float64  `json:"mean"`
	EncodeMS int64    `json:"encode_ms"`
	SearchMS float64  `json:"search_ms"`
	Results  []ai.Hit `json:"results"`
}

func (s *server) aiSearch(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	v, ok := s.callerView(w, r)
	if !ok {
		return
	}
	set, err := s.ai.store.Settings(ctx)
	if err != nil {
		s.aiFailed(w, "reading the settings", err)
		return
	}
	if !set.Embed.On {
		WriteError(w, http.StatusConflict, "task_off", "Search by meaning is switched off.", nil)
		return
	}
	model, limit := set.Embed.Model, defaultHits
	if m := r.FormValue("model"); m != "" {
		if !slices.Contains(set.Embed.Models(), m) {
			invalidRequest(w, "This model isn't in use or compared.", "model")
			return
		}
		model = m
	}
	if l := r.FormValue("limit"); l != "" {
		if limit, err = strconv.Atoi(l); err != nil || limit < 1 || limit > maxHits {
			invalidRequest(w, "limit must be 1 to 200.", "limit")
			return
		}
	}
	vis, err := s.visibleIDs(ctx, v)
	if err != nil {
		s.aiFailed(w, "listing memories", err)
		return
	}
	out := AIHits{Model: model}
	var point []float32
	like := r.FormValue("like")
	if like != "" {
		found := false
		if vis[like] != nil {
			if point, found, err = s.ai.store.Point(ctx, model, like); err != nil {
				s.aiFailed(w, "reading a point", err)
				return
			}
		}
		if !found {
			notFound(w)
			return
		}
	} else {
		q := strings.Join(strings.Fields(cleanText(r.FormValue("q"))), " ")
		if q == "" || utf8.RuneCountInString(q) > maxQueryLen {
			invalidRequest(w, "q must be 1 to 500 characters.", "q")
			return
		}
		start := time.Now()
		if point, err = s.textPoint(ctx, model, q); err != nil {
			s.aiFailed(w, "searching", err)
			return
		}
		out.EncodeMS = time.Since(start).Milliseconds()
	}
	start := time.Now()
	out.Results, out.Searched, out.Mean, err = s.ai.store.Search(ctx, model, point, limit, func(id string) bool { return vis[id] != nil && id != like })
	if err != nil {
		s.aiFailed(w, "searching", err)
		return
	}
	out.SearchMS = float64(time.Since(start).Microseconds()) / 1000
	writeJSON(w, http.StatusOK, out)
}

// textPoint asks the model, or remembers.
func (s *server) textPoint(ctx context.Context, model, q string) ([]float32, error) {
	key := [2]string{model, q}
	s.ai.mu.Lock()
	v := s.ai.texts[key]
	s.ai.mu.Unlock()
	if v != nil {
		return v, nil
	}
	v, _, err := s.ai.client.EmbedText(ctx, model, q)
	if err != nil {
		return nil, err
	}
	s.ai.mu.Lock()
	defer s.ai.mu.Unlock()
	if len(s.ai.texts) >= 200 {
		clear(s.ai.texts)
	}
	s.ai.texts[key] = v
	return v, nil
}

// AIFace is a face as the API shows it, without its numbers.
type AIFace struct {
	ID       string  `json:"id"`
	MemoryID string  `json:"memory_id"`
	Box      ai.Box  `json:"box"`
	Score    float64 `json:"score"`
}

// AIPerson is a named person.
type AIPerson struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// AIGroup is a set of faces of one person, named or not.
type AIGroup struct {
	Person *AIPerson `json:"person"`
	Faces  []AIFace  `json:"faces"`
}

// AIPeople is the body of GET /api/v1/ai/people.
type AIPeople struct {
	Model       string  `json:"model"`
	MaxDistance float64 `json:"max_distance"`
	MinFaces    int     `json:"min_faces"`
	Faces       int     `json:"faces"`
	Pictures    int     `json:"pictures"`
	// Unsure faces are in no group; Conflicts share one with another face
	// of the same picture, which is always a mistake.
	Unsure    int       `json:"unsure"`
	Conflicts int       `json:"conflicts"`
	Groups    []AIGroup `json:"groups"`
}

func (s *server) aiPeople(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	v, ok := s.callerView(w, r)
	if !ok {
		return
	}
	set, err := s.ai.store.Settings(ctx)
	if err != nil {
		s.aiFailed(w, "reading the settings", err)
		return
	}
	if !set.Faces.On {
		WriteError(w, http.StatusConflict, "task_off", "Recognising faces is switched off.", nil)
		return
	}
	out := AIPeople{Model: set.Faces.Model, MinFaces: defaultMinFaces, MaxDistance: 0.5, Groups: []AIGroup{}}
	if m := r.FormValue("model"); m != "" {
		if !slices.Contains(set.Faces.Models(), m) {
			invalidRequest(w, "This model isn't in use or compared.", "model")
			return
		}
		out.Model = m
	}
	if info, err := s.ai.client.Info(ctx); err == nil {
		if m, ok := info.Model(ai.TaskFaces, out.Model); ok && m.MaxDistance > 0 {
			out.MaxDistance = m.MaxDistance
		}
	}
	if d := r.FormValue("max_distance"); d != "" {
		if out.MaxDistance, err = strconv.ParseFloat(d, 64); err != nil || !(out.MaxDistance >= 0.1 && out.MaxDistance <= 1) {
			invalidRequest(w, "max_distance must be 0.1 to 1.", "max_distance")
			return
		}
	}
	if n := r.FormValue("min_faces"); n != "" {
		if out.MinFaces, err = strconv.Atoi(n); err != nil || out.MinFaces < 1 || out.MinFaces > 20 {
			invalidRequest(w, "min_faces must be 1 to 20.", "min_faces")
			return
		}
	}
	vis, err := s.visibleIDs(ctx, v)
	if err != nil {
		s.aiFailed(w, "listing memories", err)
		return
	}
	faces, err := s.ai.store.Faces(ctx, out.Model, func(id string) bool { return vis[id] != nil })
	if err != nil {
		s.aiFailed(w, "reading faces", err)
		return
	}
	people, err := ai.ReadPeople(s.opts.Root)
	if err != nil {
		s.log.Warn("ai: some person.json can't be read", "err", err)
	}
	named, byID := map[int]string{}, map[string]*AIPerson{}
	pictures := map[string]bool{}
	for i, f := range faces {
		pictures[f.MemoryID] = true
		for _, p := range people {
			if p.Has(f.MemoryID, f.Box) {
				named[i], byID[p.ID] = p.ID, &AIPerson{ID: p.ID, Name: p.Name}
				break
			}
		}
	}
	groups := ai.GroupFaces(faces, named, out.MaxDistance, out.MinFaces)
	out.Faces, out.Pictures, out.Unsure, out.Conflicts = len(faces), len(pictures), len(faces), ai.Conflicts(faces, groups)
	for _, g := range groups {
		out.Unsure -= len(g.Faces)
		ag := AIGroup{Person: byID[g.Person], Faces: make([]AIFace, 0, len(g.Faces))}
		for _, i := range g.Faces {
			f := faces[i]
			ag.Faces = append(ag.Faces, AIFace{ID: f.ID, MemoryID: f.MemoryID, Box: f.Box, Score: f.Score})
		}
		out.Groups = append(out.Groups, ag)
	}
	writeJSON(w, http.StatusOK, out)
}

// AINamed is the body of POST /api/v1/ai/people: the person, and the
// memories that now carry the name.
type AINamed struct {
	Person   AIPerson       `json:"person"`
	Memories []MemoryObject `json:"memories"`
}

// namePerson says who these faces are. The same name again is the same
// person, which is also how two groups are merged. The name goes to
// person.json and onto the back of each memory, where the search by words
// finds it: somebody has decided it, so it is their word (ADR 0026 §5).
func (s *server) namePerson(w http.ResponseWriter, r *http.Request) {
	v, ok := s.callerView(w, r)
	if !ok {
		return
	}
	var raw struct {
		Name  json.RawMessage `json:"name"`
		Faces []string        `json:"faces"`
	}
	if !readJSONMax(w, r, &raw, 256<<10) {
		return
	}
	name, ferr := textField(raw.Name, "name", maxPersonLen, cleanText)
	if ferr != nil {
		ferr.write(w)
		return
	}
	if name == nil || *name == "" {
		invalidRequest(w, "name is required.", "name")
		return
	}
	if len(raw.Faces) == 0 || len(raw.Faces) > maxNamedFaces {
		invalidRequest(w, "faces must hold 1 to 2000 face IDs.", "faces")
		return
	}
	ctx := context.WithoutCancel(r.Context())
	vis, err := s.visibleIDs(ctx, v)
	if err != nil {
		s.aiFailed(w, "listing memories", err)
		return
	}
	set, err := s.ai.store.Settings(ctx)
	if err != nil {
		s.aiFailed(w, "reading the settings", err)
		return
	}
	want := map[string]bool{}
	for _, id := range raw.Faces {
		want[id] = true
	}
	var chosen []ai.Face
	for _, model := range set.Faces.Models() {
		fs, err := s.ai.store.Faces(ctx, model, func(id string) bool { return vis[id] != nil })
		if err != nil {
			s.aiFailed(w, "reading faces", err)
			return
		}
		for _, f := range fs {
			if want[f.ID] {
				chosen = append(chosen, f)
			}
		}
	}
	if len(chosen) != len(want) {
		notFound(w)
		return
	}

	s.ai.people.Lock()
	defer s.ai.people.Unlock()
	people, err := ai.ReadPeople(s.opts.Root)
	if err != nil {
		s.log.Warn("ai: some person.json can't be read", "err", err)
	}
	now := s.now()
	at := sidecar.FormatTime(now)
	var p *ai.Person
	for _, x := range people {
		if strings.EqualFold(x.Name, *name) {
			p = x
		}
	}
	if p == nil {
		id, err := ulid.New(now, nil)
		if err != nil {
			s.aiFailed(w, "making an ID", err)
			return
		}
		p = &ai.Person{Schema: ai.SchemaPersonV1, ID: id, Name: *name, CreatedAt: at}
	}
	for _, x := range people {
		if x == p {
			continue
		}
		before := len(x.Faces)
		x.Faces = slices.DeleteFunc(x.Faces, func(f ai.PersonFace) bool {
			return slices.ContainsFunc(chosen, func(c ai.Face) bool { return c.MemoryID == f.MemoryID && ai.Overlap(c.Box, f.Box) >= 0.4 })
		})
		if len(x.Faces) != before { // corrected: it was somebody else
			if err := ai.WritePerson(s.opts.Root, x); err != nil {
				s.aiFailed(w, "writing a person", err)
				return
			}
		}
	}
	for _, f := range chosen {
		if !p.Has(f.MemoryID, f.Box) {
			p.Faces = append(p.Faces, ai.PersonFace{MemoryID: f.MemoryID, Box: f.Box, By: v.mem.Handle, At: at})
		}
	}
	if err := ai.WritePerson(s.opts.Root, p); err != nil {
		s.aiFailed(w, "writing a person", err)
		return
	}
	out := AINamed{Person: AIPerson{ID: p.ID, Name: p.Name}, Memories: []MemoryObject{}}
	done := map[string]bool{}
	for _, f := range chosen {
		if done[f.MemoryID] {
			continue
		}
		done[f.MemoryID] = true
		m, err := s.updateMemory(ctx, vis[f.MemoryID].Dir(), func(m *sidecar.Memory) bool {
			if len(m.People) >= maxPeople || slices.ContainsFunc(m.People, func(n string) bool { return strings.EqualFold(n, p.Name) }) {
				return false
			}
			m.People = append(m.People, p.Name)
			return true
		})
		if err != nil {
			s.aiFailed(w, "writing a name", err)
			return
		}
		out.Memories = append(out.Memories, v.object(m))
	}
	s.log.Info("a person was named", "id", p.ID, "faces", len(chosen), "member", v.mem.Handle)
	writeJSON(w, http.StatusOK, out)
}

// unnamePerson takes a name back in the memories the caller can see: from
// the faces, and from the backs. Elsewhere it stays; the person is gone when
// no face is left.
func (s *server) unnamePerson(w http.ResponseWriter, r *http.Request) {
	v, ok := s.callerView(w, r)
	if !ok {
		return
	}
	ctx := context.WithoutCancel(r.Context())
	vis, err := s.visibleIDs(ctx, v)
	if err != nil {
		s.aiFailed(w, "listing memories", err)
		return
	}
	s.ai.people.Lock()
	defer s.ai.people.Unlock()
	people, err := ai.ReadPeople(s.opts.Root)
	if err != nil {
		s.log.Warn("ai: some person.json can't be read", "err", err)
	}
	i := slices.IndexFunc(people, func(p *ai.Person) bool { return p.ID == r.PathValue("id") })
	// Whoever can see one of the faces may correct the name.
	if i < 0 || !slices.ContainsFunc(people[i].Faces, func(f ai.PersonFace) bool { return vis[f.MemoryID] != nil }) {
		notFound(w)
		return
	}
	p := people[i]
	for _, f := range p.Faces {
		m := vis[f.MemoryID]
		if m == nil {
			continue
		}
		if _, err := s.updateMemory(ctx, m.Dir(), func(m *sidecar.Memory) bool {
			before := len(m.People)
			m.People = slices.DeleteFunc(m.People, func(n string) bool { return n == p.Name })
			return len(m.People) != before
		}); err != nil {
			s.aiFailed(w, "taking a name back", err)
			return
		}
	}
	p.Faces = slices.DeleteFunc(p.Faces, func(f ai.PersonFace) bool { return vis[f.MemoryID] != nil })
	if len(p.Faces) > 0 {
		err = ai.WritePerson(s.opts.Root, p)
	} else {
		err = ai.RemovePerson(s.opts.Root, p.ID)
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		s.aiFailed(w, "removing a person", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// AIDrafts is the body of the drafts' answers, the newest first.
type AIDrafts struct {
	Drafts []*ai.Draft `json:"drafts"`
}

// draftMemory is the memory of a drafts route, if the caller may see it.
func (s *server) draftMemory(w http.ResponseWriter, r *http.Request) (*view, *sidecar.Memory, bool) {
	v, ok := s.callerView(w, r)
	if !ok {
		return nil, nil, false
	}
	m, found, err := s.visibleMemory(r.Context(), v, r.PathValue("id"))
	if err != nil {
		s.aiFailed(w, "reading a memory", err)
		return nil, nil, false
	}
	if !found {
		notFound(w)
		return nil, nil, false
	}
	return v, m, true
}

func (s *server) answerDrafts(w http.ResponseWriter, r *http.Request, status int, memoryID string) {
	stored, err := s.ai.store.Drafts(r.Context(), memoryID)
	if err != nil {
		s.aiFailed(w, "reading drafts", err)
		return
	}
	out := AIDrafts{Drafts: []*ai.Draft{}}
	have := map[string]bool{}
	for _, d := range stored {
		have[d.ID] = true
	}
	s.ai.mu.Lock()
	for _, j := range s.ai.drafts {
		if d := j.draft; d.MemoryID == memoryID && !have[d.ID] {
			c := *d
			out.Drafts = append(out.Drafts, &c)
		}
	}
	s.ai.mu.Unlock()
	out.Drafts = append(out.Drafts, stored...)
	slices.SortFunc(out.Drafts, func(a, b *ai.Draft) int { return strings.Compare(b.ID, a.ID) })
	writeJSON(w, status, out)
}

func (s *server) listDrafts(w http.ResponseWriter, r *http.Request) {
	if _, m, ok := s.draftMemory(w, r); ok {
		s.answerDrafts(w, r, http.StatusOK, m.ID)
	}
}

// askDrafts asks for titles, one per model, and answers at once: a large
// model takes a minute. The app asks for the list until they are there.
func (s *server) askDrafts(w http.ResponseWriter, r *http.Request) {
	v, m, ok := s.draftMemory(w, r)
	if !ok {
		return
	}
	body := struct {
		Models      []string `json:"models"`
		Language    string   `json:"language"`
		Longest     int      `json:"longest"`
		Temperature *float64 `json:"temperature"`
		Device      string   `json:"device"`
		// Facts: tell the model what is known about the memory.
		Facts *bool `json:"facts"`
	}{}
	if !readJSON(w, r, &body) {
		return
	}
	set, err := s.ai.store.Settings(r.Context())
	if err != nil {
		s.aiFailed(w, "reading the settings", err)
		return
	}
	if !set.Describe.On {
		WriteError(w, http.StatusConflict, "task_off", "Drafting titles is switched off.", nil)
		return
	}
	if !processable(m) {
		WriteError(w, http.StatusConflict, "no_picture", "There is no picture of this memory to look at.", nil)
		return
	}
	if len(body.Models) == 0 {
		body.Models = []string{set.Describe.Model}
	}
	if body.Language == "" {
		body.Language = set.Language
	}
	if body.Longest == 0 {
		body.Longest = 1024
	}
	switch {
	case len(body.Models) > maxDraftModels:
		invalidRequest(w, "models must hold at most 6 models.", "models")
		return
	case !slices.Contains(aiLanguages, body.Language):
		invalidRequest(w, "language must be en or de.", "language")
		return
	case body.Longest < 256 || body.Longest > 1600:
		invalidRequest(w, "longest must be 256 to 1600.", "longest")
		return
	case body.Temperature != nil && !(*body.Temperature >= 0 && *body.Temperature <= 1.5):
		invalidRequest(w, "temperature must be 0 to 1.5.", "temperature")
		return
	case body.Device != "" && body.Device != "cpu" && body.Device != "cuda":
		invalidRequest(w, "device must be cpu or cuda.", "device")
		return
	}
	info, err := s.ai.client.Info(r.Context())
	if err != nil {
		s.aiFailed(w, "asking for the models", err)
		return
	}
	facts := map[string]string{}
	useFacts := body.Facts == nil || *body.Facts
	if useFacts {
		facts = v.facts(m)
	}
	var jobs []*draftJob
	for i, id := range body.Models {
		model, ok := info.Model(ai.TaskDescribe, id)
		if !ok || !model.Installed {
			invalidRequest(w, "The model "+strconv.Quote(cleanText(id))+" isn't there.", "models")
			return
		}
		// A millisecond apart, so they are listed in the order asked for.
		did, err := ulid.New(s.now().Add(-time.Duration(i)*time.Millisecond), nil)
		if err != nil {
			s.aiFailed(w, "making an ID", err)
			return
		}
		jobs = append(jobs, &draftJob{
			draft: &ai.Draft{ID: did, MemoryID: m.ID, Model: id, State: ai.DraftWaiting, Language: body.Language, Longest: body.Longest,
				FactsUsed: useFacts, AskedAt: sidecar.FormatTime(s.now())},
			req: ai.DraftRequest{Model: id, Language: body.Language, Longest: body.Longest, Temperature: body.Temperature, Device: body.Device, Facts: facts},
			dir: m.DerivedDir(),
		})
	}
	s.ai.mu.Lock()
	full := len(s.ai.drafts)+len(jobs) > maxWaitingDrafts
	if !full {
		s.ai.drafts = append(s.ai.drafts, jobs...)
	}
	s.ai.mu.Unlock()
	if full {
		w.Header().Set("Retry-After", "60")
		WriteError(w, http.StatusTooManyRequests, "rate_limited", "Too many titles are waiting already.", nil)
		return
	}
	s.wakeAI()
	s.answerDrafts(w, r, http.StatusAccepted, m.ID)
}

// facts are what is known about a memory and may help to name it. They go
// to the family's own service only (ADR 0027).
func (v *view) facts(m *sidecar.Memory) map[string]string {
	out := map[string]string{"people": strings.Join(m.People, ", "), "place": m.Place}
	switch t := m.RecordedTime(); {
	case m.DateLabel != "":
		out["date"] = m.DateLabel
	case t == nil:
	case m.RecordedAtPrecision == "exact" || m.RecordedAtPrecision == "day":
		out["date"] = t.Format("2006-01-02")
	case m.RecordedAtPrecision == "month":
		out["date"] = t.Format("2006-01")
	case m.RecordedAtPrecision == "year":
		out["date"] = t.Format("2006")
	}
	var albums []string
	for _, id := range m.Groups {
		if g := v.groups[id]; g != nil && v.albumVisible(g) {
			albums = append(albums, g.Title)
		}
	}
	out["albums"] = strings.Join(albums, ", ")
	for k, x := range out {
		if x == "" {
			delete(out, k)
		}
	}
	return out
}

// decideDraft is what somebody made of a draft. Accepting it, as it is or
// changed, writes the title with a note of its origin; from then on it is
// that person's word (ADR 0026 §5).
func (s *server) decideDraft(w http.ResponseWriter, r *http.Request) {
	v, m, ok := s.draftMemory(w, r)
	if !ok {
		return
	}
	var raw struct {
		State string          `json:"state"`
		Title json.RawMessage `json:"title"`
	}
	if !readJSON(w, r, &raw) {
		return
	}
	title, ferr := textField(raw.Title, "title", MaxTitleLen, cleanText)
	if ferr != nil {
		ferr.write(w)
		return
	}
	drafts, err := s.ai.store.Drafts(r.Context(), m.ID)
	if err != nil {
		s.aiFailed(w, "reading drafts", err)
		return
	}
	i := slices.IndexFunc(drafts, func(d *ai.Draft) bool { return d.ID == r.PathValue("draft_id") })
	if i < 0 || drafts[i].Words == nil {
		notFound(w)
		return
	}
	d, state := drafts[i], raw.State
	switch state {
	case ai.DraftAccepted:
		text := cleanText(d.Title)
		if title != nil && *title != "" && *title != text {
			text, state = *title, ai.DraftChanged
		}
		ctx := context.WithoutCancel(r.Context())
		m, err = s.updateMemory(ctx, m.Dir(), func(m *sidecar.Memory) bool {
			if m.Title == text {
				return false
			}
			m.Title = text
			m.TitleOrigin = &sidecar.Origin{Model: d.Version, At: sidecar.FormatTime(s.now()), Changed: state == ai.DraftChanged}
			return true
		})
		if err != nil {
			s.aiFailed(w, "writing a title", err)
			return
		}
	case ai.DraftDismissed:
	default:
		invalidRequest(w, "state must be accepted or dismissed.", "state")
		return
	}
	if err := s.ai.store.Decide(context.WithoutCancel(r.Context()), d.ID, state, v.mem.Handle, s.now()); err != nil {
		s.aiFailed(w, "recording a verdict", err)
		return
	}
	writeJSON(w, http.StatusOK, MemoryResponse{Memory: v.object(m)})
}
