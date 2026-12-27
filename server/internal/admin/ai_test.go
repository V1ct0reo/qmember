package admin

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/V1ct0reo/qmember/server/internal/ai"
	"github.com/V1ct0reo/qmember/server/internal/dataroot"
	"github.com/V1ct0reo/qmember/server/internal/sidecar"
)

func unit(x ...float64) string {
	var n float64
	for _, f := range x {
		n += f * f
	}
	b := make([]byte, 4*len(x))
	for i, f := range x {
		binary.LittleEndian.PutUint32(b[4*i:], math.Float32bits(float32(f/math.Sqrt(n))))
	}
	return base64.StdEncoding.EncodeToString(b)
}

// fakeAI stands in for the processing service. A picture's bytes say what is
// in it: "beach elsa", "snow karl elsa", "bad" can't be read.
type fakeAI struct {
	*httptest.Server
	embeds, texts, faces, drafts atomic.Int64
	off                          atomic.Bool
	version                      atomic.Value
	lastDraft                    atomic.Value
	mu                           sync.Mutex
	order                        []string // the models titles were asked of
}

func newFakeAI(t *testing.T) *fakeAI {
	f := &fakeAI{}
	f.version.Store("v1")
	point := func(s string) string {
		has := func(w string) float64 {
			if strings.Contains(s, w) {
				return 1
			}
			return 0.01
		}
		return unit(has("beach"), has("snow"), 0.2)
	}
	who := map[string]string{"elsa": unit(1, 0.05, 0), "karl": unit(0, 1, 0.05)}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if f.off.Load() {
			panic(http.ErrAbortHandler)
		}
		body, _ := io.ReadAll(r.Body)
		run := map[string]any{"version": f.version.Load(), "device": "cuda", "ms": 7}
		if string(body) == "bad" {
			w.WriteHeader(422)
			io.WriteString(w, `{"error": {"code": "bad_picture", "message": "not a picture"}}`)
			return
		}
		switch r.URL.Path {
		case "/v1/info":
			var models []map[string]any
			for _, m := range [][2]string{{"siglip2-so400m", "embed"}, {"siglip2-base", "embed"}, {"yunet-auraface", "faces"}, {"yunet-sface", "faces"}, {"qwen3.5-4b", "describe"}, {"qwen3.5-2b", "describe"}} {
				models = append(models, map[string]any{"id": m[0], "task": m[1], "name": m[0], "version": f.version.Load(), "installed": true, "needs_gb": 4})
			}
			json.NewEncoder(w).Encode(map[string]any{"version": "t", "gpu": map[string]any{"name": "Test card", "total_mb": 6144}, "models": models})
			return
		case "/v1/embed":
			if r.Header.Get("Content-Type") == "application/json" {
				f.texts.Add(1)
			} else {
				f.embeds.Add(1)
			}
			run["vector"] = point(string(body))
		case "/v1/faces":
			f.faces.Add(1)
			list := []any{}
			for i, name := range []string{"elsa", "karl"} {
				if strings.Contains(string(body), name) {
					list = append(list, map[string]any{"box": []float64{0.1 + 0.4*float64(i), 0.1, 0.2, 0.2}, "score": 0.9, "vector": who[name]})
				}
			}
			run["faces"] = list
		case "/v1/describe":
			f.drafts.Add(1)
			var d ai.DraftRequest
			json.Unmarshal(body, &d)
			f.lastDraft.Store(d)
			f.mu.Lock()
			f.order = append(f.order, d.Model)
			f.mu.Unlock()
			run["title"], run["description"], run["tags"] = "Low tide by "+d.Model, "A beach.", []string{"beach"}
		}
		json.NewEncoder(w).Encode(run)
	}))
	t.Cleanup(f.Close)
	return f
}

// aiEnv is an env with a processing service; its loop doesn't run by itself.
func aiEnv(t *testing.T) (*env, *fakeAI) {
	f := newFakeAI(t)
	cfg := testConfig()
	cfg.AIURL = f.URL
	return newEnv(t, cfg), f
}

// picture is a memory with a still picture.
func (e *env) picture(content, by string, groups ...string) *sidecar.Memory {
	e.t.Helper()
	m := e.putMemory("", by, nil, groups...)
	dir := e.s.opts.Root.Abs(m.DerivedDir())
	if err := dataroot.MkdirAllSynced(dir); err != nil {
		e.t.Fatal(err)
	}
	if err := os.WriteFile(dir+"/"+sidecar.PosterFile, []byte(content), 0o600); err != nil {
		e.t.Fatal(err)
	}
	m, err := e.s.updateMemory(context.Background(), m.Dir(), func(m *sidecar.Memory) bool {
		m.Poster = &sidecar.Poster{Status: sidecar.PosterDone, Width: 100, Height: 100}
		return true
	})
	if err != nil {
		e.t.Fatal(err)
	}
	return m
}

// ask sends a request, wants the status, and decodes the answer.
func ask[T any](e *env, token, method, target, body string, status int) T {
	e.t.Helper()
	rec := e.api(token, method, target, body)
	if rec.Code != status {
		e.t.Fatalf("%s %s = %d %s, want %d", method, target, rec.Code, rec.Body, status)
	}
	var v T
	if status < 300 && rec.Body.Len() > 0 {
		if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
			e.t.Fatal(err)
		}
	}
	return v
}

func settingsBody(t *testing.T, change func(*ai.Settings)) string {
	t.Helper()
	s := ai.DefaultSettings()
	s.Embed.On, s.Faces.On, s.Describe.On = true, true, true
	if change != nil {
		change(&s)
	}
	b, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestAIWithoutService(t *testing.T) {
	e := newEnv(t, testConfig())
	owner := e.memberDevice("owner")
	for _, p := range []string{"/api/v1/ai", "/api/v1/ai/search?q=x", "/api/v1/ai/people"} {
		ask[any](e, owner, "GET", p, "", 404)
	}
}

func TestAIOffAtFirstAndOwnerOnly(t *testing.T) {
	e, f := aiEnv(t)
	owner, anna := e.memberDevice("owner"), e.memberDevice("anna")
	e.picture("beach elsa", "owner")
	e.s.sweepAI(context.Background())
	if n := f.embeds.Load() + f.faces.Load(); n != 0 {
		t.Fatalf("%d pictures were sent before anybody switched it on", n)
	}
	st := ask[AIStatus](e, anna, "GET", "/api/v1/ai", "", 200)
	if !st.Reachable || st.MayChange || st.MyFaces || st.Settings.Embed.On || st.Pictures != 1 || st.FacePictures != 0 || len(st.Models) != 6 {
		t.Fatalf("status = %+v", st)
	}
	ask[any](e, "", "GET", "/api/v1/ai", "", 401)
	ask[any](e, anna, "PUT", "/api/v1/ai/settings", settingsBody(t, nil), 403)
	ask[any](e, owner, "GET", "/api/v1/ai/search?q=beach", "", 409)
	ask[any](e, owner, "GET", "/api/v1/ai/people", "", 409)
	for name, change := range map[string]func(*ai.Settings){
		"unknown model":    func(s *ai.Settings) { s.Embed.Model = "nope" },
		"of another task":  func(s *ai.Settings) { s.Embed.Model = "yunet-sface" },
		"compare unknown":  func(s *ai.Settings) { s.Faces.Compare = []string{"nope"} },
		"unknown language": func(s *ai.Settings) { s.Language = "xx" },
	} {
		if rec := e.api(owner, "PUT", "/api/v1/ai/settings", settingsBody(t, change)); rec.Code != 400 {
			t.Errorf("%s = %d %s", name, rec.Code, rec.Body)
		}
	}
	st = ask[AIStatus](e, owner, "PUT", "/api/v1/ai/settings", settingsBody(t, func(s *ai.Settings) { s.Embed.Compare = []string{"siglip2-so400m", "siglip2-base"} }), 200)
	if !st.MayChange || !st.Settings.Embed.On || !slices.Equal(st.Settings.Embed.Compare, []string{"siglip2-so400m"}) {
		t.Fatalf("settings = %+v", st.Settings)
	}
}

func TestAISearch(t *testing.T) {
	e, f := aiEnv(t)
	ctx := context.Background()
	owner, anna, ben := e.memberDevice("owner"), e.memberDevice("anna"), e.memberDevice("ben")
	g := e.createAlbum(anna, "Shared", "ben")
	beach, snow := e.picture("beach", "anna", g.ID), e.picture("snow", "anna")
	e.picture("bad", "owner")
	noPicture := e.putMemory("sound", "anna", nil)
	ask[AIStatus](e, owner, "PUT", "/api/v1/ai/settings", settingsBody(t, func(s *ai.Settings) { s.Embed.Compare = []string{"siglip2-so400m"}; s.Faces.On = false }), 200)
	e.s.sweepAI(ctx)
	if n := f.embeds.Load(); n != 4 || f.faces.Load() != 0 {
		t.Fatalf("%d pictures embedded, want 2 with 2 models; faces %d", n, f.faces.Load())
	}
	// Done is done; the bad one is tried three times in all.
	for range 5 {
		e.s.sweepAI(ctx)
	}
	if n := f.embeds.Load(); n != 4 {
		t.Fatalf("done pictures were sent again: %d", n)
	}
	st := ask[AIStatus](e, owner, "GET", "/api/v1/ai", "", 200)
	for _, m := range st.Models {
		if m.Task == "embed" && (m.Done != 2 || m.Failed != 1 || m.MedianMS != 7) {
			t.Fatalf("stat = %+v", m)
		}
	}

	ids := func(h AIHits) (out []string) {
		for _, r := range h.Results {
			out = append(out, r.MemoryID)
		}
		return out
	}
	q := "/api/v1/ai/search?q=" + url.QueryEscape("a day at the beach")
	if h := ask[AIHits](e, anna, "GET", q, "", 200); !slices.Equal(ids(h), []string{beach.ID, snow.ID}) || h.Model != "siglip2-base" || h.Searched != 2 {
		t.Fatalf("anna finds %+v", h)
	}
	if h := ask[AIHits](e, anna, "GET", q+"&model=siglip2-so400m&limit=1", "", 200); !slices.Equal(ids(h), []string{beach.ID}) || h.Model != "siglip2-so400m" {
		t.Fatalf("with a limit %+v", h)
	}
	// The same words again need no model.
	n := f.texts.Load()
	if ask[AIHits](e, anna, "GET", q, "", 200); f.texts.Load() != n {
		t.Fatal("the same words were sent twice")
	}
	// ben sees the shared one only, also when he asks for what is like it.
	if h := ask[AIHits](e, ben, "GET", strings.Replace(q, "beach", "snow", 1), "", 200); !slices.Equal(ids(h), []string{beach.ID}) || h.Searched != 1 {
		t.Fatalf("ben finds %+v", h)
	}
	if h := ask[AIHits](e, anna, "GET", "/api/v1/ai/search?like="+snow.ID, "", 200); !slices.Equal(ids(h), []string{beach.ID}) {
		t.Fatalf("like = %+v", h)
	}
	ask[any](e, ben, "GET", "/api/v1/ai/search?like="+snow.ID, "", 404)
	ask[any](e, anna, "GET", "/api/v1/ai/search?like="+noPicture.ID, "", 404)
	for _, bad := range []string{"?q=", "?q=x&limit=0", "?q=x&limit=201", "?q=x&model=yunet-sface", "?q=" + strings.Repeat("x", 501)} {
		ask[any](e, anna, "GET", "/api/v1/ai/search"+bad, "", 400)
	}
	// What somebody searched for is in no log.
	if strings.Contains(e.logs.String(), "at the") {
		t.Fatal("a search was logged")
	}
	// A removed memory is no longer found.
	if _, err := e.s.updateMemory(ctx, beach.Dir(), func(m *sidecar.Memory) bool { m.LinkState.State = sidecar.StateRemoved; return true }); err != nil {
		t.Fatal(err)
	}
	if h := ask[AIHits](e, anna, "GET", q, "", 200); !slices.Equal(ids(h), []string{snow.ID}) {
		t.Fatalf("a removed memory is found: %+v", h)
	}
	// Other weights under the same name: everything is looked at again.
	f.version.Store("v2")
	e.s.ai.client = ai.NewClient(f.URL)
	e.s.sweepAI(ctx)
	if n := f.embeds.Load(); n != 6 {
		t.Fatalf("%d after a new version, want 6", n)
	}
	// The service is off: remembered words still work, new ones say why not.
	f.off.Store(true)
	ask[AIHits](e, anna, "GET", q, "", 200)
	if rec := e.api(anna, "GET", "/api/v1/ai/search?q=new", ""); rec.Code != 503 || !strings.Contains(rec.Body.String(), "processing_unavailable") {
		t.Fatalf("service off = %d %s", rec.Code, rec.Body)
	}
	e.s.ai.client = ai.NewClient(f.URL)
	if st := ask[AIStatus](e, anna, "GET", "/api/v1/ai", "", 200); st.Reachable || len(st.Models) != 0 {
		t.Fatalf("service off: %+v", st)
	}
}

func TestAIFacesNeedConsent(t *testing.T) {
	e, f := aiEnv(t)
	ctx := context.Background()
	owner, anna, ben := e.memberDevice("owner"), e.memberDevice("anna"), e.memberDevice("ben")
	for range 3 {
		e.picture("elsa karl", "anna")
		e.picture("elsa", "owner")
	}
	ask[AIStatus](e, owner, "PUT", "/api/v1/ai/settings", settingsBody(t, func(s *ai.Settings) { s.Embed.On = false }), 200)
	e.s.sweepAI(ctx)
	if n := f.faces.Load(); n != 0 {
		t.Fatalf("faces in %d pictures without anybody's consent", n)
	}
	ask[any](e, anna, "PUT", "/api/v1/ai/me", `{}`, 400)
	if st := ask[AIStatus](e, anna, "PUT", "/api/v1/ai/me", `{"faces": true}`, 200); !st.MyFaces || st.FacePictures != 3 {
		t.Fatalf("status = %+v", st)
	}
	e.s.sweepAI(ctx)
	if n := f.faces.Load(); n != 3 {
		t.Fatalf("faces in %d pictures, want anna's 3", n)
	}
	p := ask[AIPeople](e, anna, "GET", "/api/v1/ai/people", "", 200)
	if len(p.Groups) != 2 || p.Faces != 6 || p.Unsure != 0 || p.Conflicts != 0 || p.Pictures != 3 || p.Groups[0].Person != nil {
		t.Fatalf("people = %+v", p)
	}
	if p := ask[AIPeople](e, ben, "GET", "/api/v1/ai/people", "", 200); len(p.Groups) != 0 || p.Faces != 0 {
		t.Fatalf("ben sees faces: %+v", p)
	}
	for _, bad := range []string{"max_distance=0", "max_distance=x", "max_distance=NaN", "min_faces=0", "model=siglip2-base"} {
		ask[any](e, anna, "GET", "/api/v1/ai/people?"+bad, "", 400)
	}
	// Off again: the numbers are gone, not just hidden.
	ask[AIStatus](e, anna, "PUT", "/api/v1/ai/me", `{"faces": false}`, 200)
	if f.texts.Load() != 0 {
		t.Fatal("a search model was loaded although search is off")
	}
	var n int
	if err := e.ix.DB().QueryRow("SELECT count(*) FROM ai_faces").Scan(&n); err != nil || n != 0 {
		t.Fatalf("%d faces kept, %v", n, err)
	}
	e.s.sweepAI(ctx)
	if f.faces.Load() != 3 {
		t.Fatal("faces were looked for after the switch was off")
	}
}

func TestAINames(t *testing.T) {
	e, _ := aiEnv(t)
	ctx := context.Background()
	owner, anna, ben := e.memberDevice("owner"), e.memberDevice("anna"), e.memberDevice("ben")
	var mems []*sidecar.Memory
	for range 3 {
		mems = append(mems, e.picture("elsa karl", "anna"))
	}
	ask[AIStatus](e, owner, "PUT", "/api/v1/ai/settings", settingsBody(t, func(s *ai.Settings) { s.Faces.Compare = []string{"yunet-auraface"} }), 200)
	ask[AIStatus](e, anna, "PUT", "/api/v1/ai/me", `{"faces": true}`, 200)
	e.s.sweepAI(ctx)
	groups := ask[AIPeople](e, anna, "GET", "/api/v1/ai/people", "", 200).Groups
	faces := func(g AIGroup) string {
		var ids []string
		for _, f := range g.Faces {
			ids = append(ids, f.ID)
		}
		b, _ := json.Marshal(ids)
		return string(b)
	}
	for _, body := range []string{`{"name": "", "faces": ["x"]}`, `{"name": "Elsa", "faces": []}`, `{"faces": ["x"]}`} {
		ask[any](e, anna, "POST", "/api/v1/ai/people", body, 400)
	}
	named := fmt.Sprintf(`{"name": "Elsa", "faces": %s}`, faces(groups[0]))
	ask[any](e, ben, "POST", "/api/v1/ai/people", named, 404) // not his to see
	ask[any](e, anna, "POST", "/api/v1/ai/people", `{"name": "Elsa", "faces": ["01M9NB4PXRV8N2QK4R7T1W9XAB"]}`, 404)
	r := ask[AINamed](e, anna, "POST", "/api/v1/ai/people", named, 200)
	if r.Person.Name != "Elsa" || len(r.Memories) != 3 || !slices.Equal(e.onDisk(mems[0]).People, []string{"Elsa"}) {
		t.Fatalf("named = %+v, on disk %v", r, e.onDisk(mems[0]).People)
	}
	// The name holds for another model too: it is about a place in a picture.
	count := func(model string) (out []string) {
		for _, g := range ask[AIPeople](e, anna, "GET", "/api/v1/ai/people?model="+model, "", 200).Groups {
			if g.Person != nil {
				out = append(out, fmt.Sprint(g.Person.Name, len(g.Faces)))
			}
		}
		return out
	}
	if a, b := count("yunet-auraface"), count("yunet-sface"); !slices.Equal(a, []string{"Elsa3"}) || !slices.Equal(b, a) {
		t.Fatalf("named groups %v, %v", a, b)
	}
	// The same name again is the same person, however it is written.
	again := ask[AINamed](e, anna, "POST", "/api/v1/ai/people", strings.Replace(named, "Elsa", "elsa", 1), 200)
	if again.Person.ID != r.Person.ID || len(e.onDisk(mems[0]).People) != 1 {
		t.Fatalf("again = %+v, %v", again.Person, e.onDisk(mems[0]).People)
	}
	ask[any](e, ben, "DELETE", "/api/v1/ai/people/"+r.Person.ID, "", 404)
	// ben sees one of the three: there he may take the name back, and only there.
	g := e.createAlbum(anna, "Shared", "ben")
	if rec := e.api(anna, "PUT", "/api/v1/groups/"+g.ID+"/memories/"+mems[0].ID, ""); rec.Code != 200 {
		t.Fatalf("sharing = %d %s", rec.Code, rec.Body)
	}
	ask[any](e, ben, "DELETE", "/api/v1/ai/people/"+r.Person.ID, "", 204)
	if a, b := e.onDisk(mems[0]).People, e.onDisk(mems[1]).People; len(a) != 0 || !slices.Equal(b, []string{"Elsa"}) {
		t.Fatalf("after ben: shared %v, not shared %v", a, b)
	}
	ask[any](e, anna, "DELETE", "/api/v1/ai/people/"+r.Person.ID, "", 204)
	if p := e.onDisk(mems[1]).People; len(p) != 0 || len(count("yunet-sface")) != 0 {
		t.Fatalf("after taking the name back: %v", p)
	}
	ask[any](e, anna, "DELETE", "/api/v1/ai/people/"+r.Person.ID, "", 404)
}

// Two pictures with two models each: every model is loaded once.
func TestAIDraftsByModel(t *testing.T) {
	e, f := aiEnv(t)
	owner := e.memberDevice("owner")
	ask[AIStatus](e, owner, "PUT", "/api/v1/ai/settings", settingsBody(t, func(s *ai.Settings) { s.Embed.On, s.Faces.On = false, false }), 200)
	for range 2 {
		m := e.picture("beach", "owner")
		ask[AIDrafts](e, owner, "POST", "/api/v1/memories/"+m.ID+"/drafts", `{"models": ["qwen3.5-4b", "qwen3.5-2b"]}`, 202)
	}
	e.s.sweepAI(context.Background())
	if want := []string{"qwen3.5-4b", "qwen3.5-4b", "qwen3.5-2b", "qwen3.5-2b"}; !slices.Equal(f.order, want) {
		t.Fatalf("order = %v", f.order)
	}
}

func TestAIDrafts(t *testing.T) {
	e, f := aiEnv(t)
	ctx := context.Background()
	owner, anna, ben := e.memberDevice("owner"), e.memberDevice("anna"), e.memberDevice("ben")
	g := e.createAlbum(anna, "Holiday", "ben")
	private := e.createAlbum(owner, "Surprise for Anna")
	m := e.picture("beach", "anna", g.ID, private.ID)
	path := "/api/v1/memories/" + m.ID + "/drafts"
	ask[any](e, anna, "POST", path, `{}`, 409) // off
	ask[AIStatus](e, owner, "PUT", "/api/v1/ai/settings", settingsBody(t, func(s *ai.Settings) { s.Embed.On, s.Faces.On = false, false }), 200)
	for _, bad := range []string{`{"models": ["nope"]}`, `{"language": "xx"}`, `{"longest": 100}`, `{"temperature": 9}`, `{"device": "tpu"}`} {
		ask[any](e, anna, "POST", path, bad, 400)
	}
	other := e.picture("snow", "anna")
	ask[any](e, ben, "POST", "/api/v1/memories/"+other.ID+"/drafts", `{}`, 404)
	ask[any](e, ben, "GET", "/api/v1/memories/"+other.ID+"/drafts", "", 404)

	waiting := ask[AIDrafts](e, anna, "POST", path, `{"models": ["qwen3.5-4b", "qwen3.5-2b"], "language": "de"}`, 202)
	if len(waiting.Drafts) != 2 || waiting.Drafts[0].State != ai.DraftWaiting || waiting.Drafts[0].Words != nil {
		t.Fatalf("waiting = %+v", waiting)
	}
	e.s.sweepAI(ctx)
	d := f.lastDraft.Load().(ai.DraftRequest)
	if d.Language != "de" || d.Facts["albums"] != "Holiday" || d.Facts["date"] == "" || string(d.Image) != "beach" {
		t.Fatalf("the model was told %+v", d)
	}
	ready := ask[AIDrafts](e, anna, "GET", path, "", 200).Drafts
	if len(ready) != 2 || ready[0].State != ai.DraftOpen || ready[0].Title != "Low tide by qwen3.5-4b" || ready[0].MS != 7 {
		t.Fatalf("ready = %+v", ready[0])
	}
	if e.onDisk(m).Title != "" {
		t.Fatal("a draft was saved before anybody accepted it")
	}
	verdict := func(d *ai.Draft) string { return path + "/" + d.ID + "/verdict" }
	ask[any](e, anna, "PUT", verdict(ready[0]), `{"state": "open"}`, 400)
	ask[any](e, anna, "PUT", path+"/nope/verdict", `{"state": "accepted"}`, 404)
	ask[MemoryResponse](e, anna, "PUT", verdict(ready[1]), `{"state": "dismissed"}`, 200)
	got := ask[MemoryResponse](e, anna, "PUT", verdict(ready[0]), `{"state": "accepted", "title": "Low tide with Elsa"}`, 200).Memory
	sc := e.onDisk(m)
	if got.Title != "Low tide with Elsa" || sc.Title != got.Title || sc.TitleOrigin == nil || !sc.TitleOrigin.Changed || sc.TitleOrigin.Model != "v1" {
		t.Fatalf("accepted: %+v, origin %+v", got.Title, sc.TitleOrigin)
	}
	after := ask[AIDrafts](e, anna, "GET", path, "", 200).Drafts
	if after[0].State != ai.DraftChanged || after[0].DecidedBy != "anna" || after[1].State != ai.DraftDismissed {
		t.Fatalf("verdicts = %+v %+v", after[0], after[1])
	}
	for _, model := range ask[AIStatus](e, owner, "GET", "/api/v1/ai", "", 200).Models {
		if model.Task == "describe" && (model.Drafts != 1 || model.Picked != map[string]int{after[0].Model: 1}[model.ID]) {
			t.Fatalf("tally = %+v", model)
		}
	}
	// Written by hand from here on: no longer the model's.
	e.edit(anna, m.ID, `{"title": "Ebb"}`)
	if sc := e.onDisk(m); sc.TitleOrigin != nil {
		t.Fatalf("origin kept: %+v", sc.TitleOrigin)
	}
	// A service that is off is an answer, not a wait without end.
	e.clock.Advance(time.Second)
	ask[AIDrafts](e, anna, "POST", path, `{}`, 202)
	f.off.Store(true)
	e.s.sweepAI(ctx)
	if d := ask[AIDrafts](e, anna, "GET", path, "", 200).Drafts[0]; d.State != ai.DraftFailed || !strings.Contains(d.Error, "reached") {
		t.Fatalf("service off = %+v", d)
	}
}
