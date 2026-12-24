package linkstate

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/V1ct0reo/qmember/server/internal/dataroot"
	"github.com/V1ct0reo/qmember/server/internal/sidecar"
	"github.com/V1ct0reo/qmember/server/internal/slug"
)

// The ADR 0003 vector and the sidecar-schema worked example's IDs.
const (
	slugA = "20261212-7Q2M9XHP4RT0M"
	idA   = "01M9NB4PXRV8N2QK4R7T1W9XAB"
	slugB = "19870600-4K8D2W5NB3XG4"
	idB   = "01M9QATDR5B4C6D8E2F1G3H5J7"
	// A well-formed key with a valid check character that no memory has.
	keyNobody = "202612120000000000006"
)

var (
	keyA = slug.Key(slugA)
	keyB = slug.Key(slugB)
)

func strp(s string) *string { return &s }

// newRoot returns a data root holding memories A and B, both active.
func newRoot(t *testing.T) *dataroot.Root {
	t.Helper()
	r, err := dataroot.Init(filepath.Join(t.TempDir(), "data"))
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range []struct{ id, slug string }{{idA, slugA}, {idB, slugB}} {
		writeMemory(t, r, memory(m.id, m.slug))
	}
	return r
}

func memory(id, s string) *sidecar.Memory {
	dir := "media/2026/12/" + id
	return &sidecar.Memory{
		Schema: sidecar.SchemaMemoryV1, ID: id, Slug: s, SHA256: strings.Repeat("ab", 32),
		OriginalFile: dir + "/original.mp4", Kind: "video", ContentType: "video/mp4",
		ProbedContainer: "mp4/h264/aac", SizeBytes: 4, RecordedAt: strp("2026-12-12T15:04:12+01:00"),
		RecordedAtPrecision: "exact", IngestedAt: "2026-12-12T15:40:03+01:00", UploadedBy: "owner",
		Groups: []string{}, LinkState: sidecar.LinkState{State: "active", ChangedAt: "2026-12-12T15:40:03+01:00"},
	}
}

func writeMemory(t *testing.T, r *dataroot.Root, m *sidecar.Memory) {
	t.Helper()
	if err := dataroot.MkdirAllSynced(r.Abs(m.Dir())); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(r.Abs(m.OriginalFile), []byte("data"), 0o640); err != nil {
		t.Fatal(err)
	}
	if err := sidecar.Write(r, m); err != nil {
		t.Fatal(err)
	}
}

// mapLocator is a fixed hint: key → directory.
type mapLocator map[string]string

func (l mapLocator) Locate(_ context.Context, key string) (string, bool, error) {
	dir, ok := l[key]
	return dir, ok, nil
}

// errLocator always fails, like an index that can't be read.
type errLocator struct{ err error }

func (l errLocator) Locate(context.Context, string) (string, bool, error) { return "", false, l.err }

func (l errLocator) LocateGroup(context.Context, string) (string, bool, error) {
	return "", false, l.err
}

func (l errLocator) Members(context.Context, string) ([]string, error) { return nil, l.err }

func (l mapLocator) LocateGroup(ctx context.Context, key string) (string, bool, error) {
	return l.Locate(ctx, key)
}

func (l mapLocator) Members(context.Context, string) ([]string, error) {
	var dirs []string
	for _, dir := range l {
		dirs = append(dirs, dir)
	}
	return dirs, nil
}

var (
	errIndex = errors.New("index: database disk image is malformed")
	errOther = errors.New("second locator down")
)

func hints() mapLocator {
	return mapLocator{keyA: "media/2026/12/" + idA, keyB: "media/2026/12/" + idB}
}

func TestChainFallsBackAndFailsClosed(t *testing.T) {
	r := newRoot(t)
	ctx := context.Background()
	cases := []struct {
		name    string
		chain   Chain
		key     string
		outcome Outcome
		id      string
	}{
		{"every locator errors", Chain{Locators: []Locator{errLocator{errIndex}, errLocator{errOther}}}, keyA, Broken, ""},
		{"the only locator errors", Chain{Locators: []Locator{errLocator{errIndex}}}, keyA, Broken, ""},
		{"the index errors, the sidecar map finds it", Chain{Locators: []Locator{errLocator{errIndex}, hints()}}, keyA, Allow, idA},
		{"the index finds it, the map is never asked", Chain{Locators: []Locator{hints(), errLocator{errOther}}}, keyB, Allow, idB},
		{"the first misses, the second finds it", Chain{Locators: []Locator{mapLocator{}, hints()}}, keyB, Allow, idB},
		{"one errors, the other answers: a plain miss", Chain{Locators: []Locator{errLocator{errIndex}, hints()}}, keyNobody, Unknown, ""},
		{"one errors, the other answers: mistyped", Chain{Locators: []Locator{hints(), errLocator{errIndex}}}, "20261212" + "7Q2M9XHP4RT0N", Mistyped, ""},
		{"no locators", Chain{}, keyA, Unknown, ""},
	}
	for _, c := range cases {
		res := &Resolver{Root: r, Locator: c.chain}
		d := res.Resolve(ctx, c.key)
		if d.Outcome != c.outcome {
			t.Errorf("%s: outcome %d, want %d (err %v)", c.name, d.Outcome, c.outcome, d.Err)
			continue
		}
		if c.outcome == Broken && !errors.Is(d.Err, errOther) && !errors.Is(d.Err, errIndex) {
			t.Errorf("%s: Broken without the locator's error: %v", c.name, d.Err)
		}
		if c.id != "" && (d.Memory == nil || d.Memory.ID != c.id) {
			t.Errorf("%s: memory %v, want %s", c.name, d.Memory, c.id)
		}
		if c.outcome != Allow && c.outcome != Gone && d.Memory != nil {
			t.Errorf("%s: a %d decision carries a memory", c.name, d.Outcome)
		}
	}
}

// A locator is only a hint; the sidecar decides (ADR 0007).
func TestResolveTrustsTheSidecarNotTheHint(t *testing.T) {
	r := newRoot(t)
	ctx := context.Background()
	// A stale hint: the key's directory now holds a memory with another
	// slug (a re-minted slug, or a hint that was simply wrong).
	stale := mapLocator{keyNobody: "media/2026/12/" + idA, "202612127Q2M9XHP4RT0N": "media/2026/12/" + idA}
	res := &Resolver{Root: r, Locator: stale}
	if d := res.Resolve(ctx, keyNobody); d.Outcome != Unknown || d.Memory != nil {
		t.Errorf("stale hint: outcome %d, memory %v; want a plain miss", d.Outcome, d.Memory)
	}
	if d := res.Resolve(ctx, "202612127Q2M9XHP4RT0N"); d.Outcome != Mistyped || d.Memory != nil {
		t.Errorf("stale hint, bad check character: outcome %d; want Mistyped", d.Outcome)
	}
	// A hint to a directory without a sidecar (an interrupted ingest, or a
	// directory that is gone): not a memory.
	if err := os.MkdirAll(r.Abs("media/2026/12/01M9QB0000000000000000000C"), 0o750); err != nil {
		t.Fatal(err)
	}
	res.Locator = mapLocator{keyA: "media/2026/12/01M9QB0000000000000000000C", keyB: "media/2026/12/01M9QB0000000000000000000D"}
	for _, k := range []string{keyA, keyB} {
		if d := res.Resolve(ctx, k); d.Outcome != Unknown {
			t.Errorf("hint without a sidecar: outcome %d, want Unknown", d.Outcome)
		}
	}
	// The link state comes from the sidecar on every call.
	res.Locator = hints()
	m := memory(idA, slugA)
	for _, state := range []string{"removed", "gated"} {
		m.LinkState = sidecar.LinkState{State: state, ChangedAt: "2026-12-13T11:00:00+01:00"}
		writeMemory(t, r, m)
		if d := res.Resolve(ctx, keyA); d.Outcome != Gone || d.Memory == nil || d.Memory.LinkState.State != state {
			t.Errorf("%s: outcome %d, want Gone with the memory", state, d.Outcome)
		}
	}
	m.LinkState.State = "active"
	writeMemory(t, r, m)
	if d := res.Resolve(ctx, keyA); d.Outcome != Allow {
		t.Errorf("active again: outcome %d", d.Outcome)
	}
}

// A sidecar that exists but can't be read fails closed: Broken, no memory,
// and never a miss (a miss would tell the client the code is wrong).
func TestUnreadableSidecarIsBroken(t *testing.T) {
	r := newRoot(t)
	ctx := context.Background()
	res := &Resolver{Root: r, Locator: hints()}
	sidecarA := r.Abs("media/2026/12/" + idA + "/memory.json")
	for name, content := range map[string]string{
		"not JSON":         "{\"schema\": \"qmember/memory/v1\", ",
		"unknown major":    `{"schema": "qmember/memory/v2", "id": "` + idA + `"}`,
		"fails validation": strings.Replace(mustEncode(t, memory(idA, slugA)), `"video/mp4"`, `"text/html"`, 1),
		"another memory's": mustEncode(t, memory(idB, slugB)),
		"empty":            "",
		"binary garbage":   "\x00\x01",
	} {
		if err := os.WriteFile(sidecarA, []byte(content), 0o640); err != nil {
			t.Fatal(err)
		}
		d := res.Resolve(ctx, keyA)
		if d.Outcome != Broken || d.Err == nil || d.Memory != nil {
			t.Errorf("%s: outcome %d err %v, want Broken", name, d.Outcome, d.Err)
		}
	}
	// A sidecar the server may not read is Broken too, not a miss.
	if os.Geteuid() != 0 {
		writeMemory(t, r, memory(idA, slugA))
		if err := os.Chmod(sidecarA, 0); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { os.Chmod(sidecarA, 0o640) })
		if d := res.Resolve(ctx, keyA); d.Outcome != Broken {
			t.Errorf("unreadable file: outcome %d, want Broken", d.Outcome)
		}
	}
	// The other memory is unaffected.
	if d := res.Resolve(ctx, keyB); d.Outcome != Allow {
		t.Errorf("memory B: outcome %d", d.Outcome)
	}
}

func mustEncode(t *testing.T, m *sidecar.Memory) string {
	t.Helper()
	b, err := sidecar.Encode(m)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// Guard calls the handler only for Allow, with the memory it resolved, and
// hands every other decision to deny.
func TestGuard(t *testing.T) {
	r := newRoot(t)
	m := memory(idB, slugB)
	m.LinkState.State = "removed"
	writeMemory(t, r, m)
	res := &Resolver{Root: r, Locator: Chain{Locators: []Locator{hints()}}}
	var allowed []string
	var denied []Outcome
	h := Guard(res, func(r *http.Request) string { return r.PathValue("key") },
		func(_ http.ResponseWriter, _ *http.Request, d Decision) { denied = append(denied, d.Outcome) },
		func(_ http.ResponseWriter, _ *http.Request, a Allowed) { allowed = append(allowed, a.Memory().ID) })
	mux := http.NewServeMux()
	mux.Handle("GET /m/{key}", h)
	for _, k := range []string{keyA, keyB, keyNobody, "202612127Q2M9XHP4RT0N"} {
		mux.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/m/"+k, nil))
	}
	if len(allowed) != 1 || allowed[0] != idA {
		t.Errorf("allowed %v, want only %s", allowed, idA)
	}
	if want := []Outcome{Gone, Unknown, Mistyped}; len(denied) != 3 || denied[0] != want[0] || denied[1] != want[1] || denied[2] != want[2] {
		t.Errorf("denied %v, want %v", denied, want)
	}
}

// OriginalPath re-checks original_file even though the sidecar validated
// it: a byte route never leaves the memory's own directory under media/.
func TestOriginalPathRefusesPathsOutsideTheMemory(t *testing.T) {
	r := newRoot(t)
	good := "media/2026/12/" + idA + "/original.mp4"
	a := Allowed{m: &sidecar.Memory{ID: idA, OriginalFile: good}, root: r}
	p, err := a.OriginalPath()
	if err != nil || p != r.Abs(good) || !strings.HasPrefix(p, r.Dir()+string(filepath.Separator)) {
		t.Fatalf("good original_file: %q, %v", p, err)
	}
	for _, bad := range []string{
		"",
		"/etc/passwd",
		"/" + good,
		r.Abs(good), // an absolute host path, even into the right file
		"media/2026/12/" + idA + "/../../../../config/original.toml",
		"media/2026/12/../12/" + idA + "/original.mp4",
		"../" + good,
		"./" + good,
		"media//2026/12/" + idA + "/original.mp4",
		`media\2026\12\` + idA + `\original.mp4`,
		"C:/media/2026/12/" + idA + "/original.mp4",
		"config/original.toml",                       // outside media/
		"db/" + idA + "/original.mp4",                // outside media/, right directory name
		"var/incoming/" + idA + "/original.mp4",      // outside media/
		"mediaX/2026/12/" + idA + "/original.mp4",    // a sibling of media/
		"original.mp4",                               // the data root itself
		"media/original.mp4",                         // media/ itself
		"media/2026/12/" + idB + "/original.mp4",     // another memory's original
		"media/2026/12/" + idA + "/memory.json",      // not the original
		"media/2026/12/" + idA + "/original.",        // no extension
		"media/2026/12/" + idA + "/original.mp4/x",   // below it
		"media/2026/12/" + idA + "/original.MP4",     // not a probe-derived extension
		"media/2026/12/" + idA + "/original.mp4.tmp", // a temp file
	} {
		a := Allowed{m: &sidecar.Memory{ID: idA, OriginalFile: bad}, root: r}
		if p, err := a.OriginalPath(); err == nil {
			t.Errorf("original_file %q accepted as %s", bad, p)
		}
	}
	// Without an ID, nothing is the memory's own directory.
	if _, err := (Allowed{m: &sidecar.Memory{OriginalFile: "media/2026/12/original.mp4"}, root: r}).OriginalPath(); err == nil {
		t.Error("a memory without an ID was given a path")
	}
}

// Albums resolve by the rules of memories: hints don't decide, the group's
// own file does, and every kind of doubt ends without a page. Their members
// are what the sidecars say now, whatever the hint claims.
func TestResolveGroup(t *testing.T) {
	r, err := dataroot.Init(filepath.Join(t.TempDir(), "data"))
	if err != nil {
		t.Fatal(err)
	}
	const id, sl = "01M9QBZ3K4D7N8P2R5S6T9V0WX", "20261213-2VB5DNH6AWH0D"
	at := "2026-12-13T18:02:41+01:00"
	g := &sidecar.Group{Schema: sidecar.SchemaGroupV1, ID: id, Slug: sl, Title: "Christmas", CreatedAt: at,
		LinkState: sidecar.LinkState{State: "active", ChangedAt: at}}
	write := func() {
		t.Helper()
		if err := sidecar.WriteGroup(r, g); err != nil {
			t.Fatal(err)
		}
	}
	write()
	key := slug.Key(sl)
	ctx := context.Background()
	scan, err := NewScanLocator(r)
	if err != nil {
		t.Fatal(err)
	}
	res := &Resolver{Root: r, Locator: scan}
	if d := res.ResolveGroup(ctx, key); d.Outcome != Allow || d.Group.ID != id {
		t.Fatalf("active = %+v", d)
	}
	if d := res.Resolve(ctx, key); d.Outcome != Unknown {
		t.Fatalf("an album opened as a memory: %+v", d)
	}
	if d := res.ResolveGroup(ctx, "202612132VB5DNH6AWH0E"); d.Outcome != Mistyped {
		t.Fatalf("bad check character = %+v", d)
	}
	for _, state := range []string{"removed", "gated"} {
		g.LinkState.State, g.LinkState.NoticeText = state, "Gone."
		write()
		if d := res.ResolveGroup(ctx, key); d.Outcome != Gone || d.Notice() != "Gone." {
			t.Fatalf("%s = %+v", state, d)
		}
	}
	g.LinkState.State = "active"
	write()
	for name, l := range map[string]Locator{
		"stale key":    mapLocator{"202612127Q2M9XHP4RT0M": id},
		"no such file": mapLocator{"202612127Q2M9XHP4RT0M": "01M9QBZ3K4D7N8P2R5S6T9V0WY"},
	} {
		if d := (&Resolver{Root: r, Locator: l}).ResolveGroup(ctx, "202612127Q2M9XHP4RT0M"); d.Outcome != Unknown {
			t.Errorf("%s = %+v", name, d)
		}
	}
	if d := (&Resolver{Root: r, Locator: Chain{Locators: []Locator{errLocator{errors.New("x")}}}}).ResolveGroup(ctx, key); d.Outcome != Broken {
		t.Errorf("no locator answers = %+v", d)
	}
	chain := Chain{Locators: []Locator{errLocator{errors.New("x")}, scan}}
	if d := (&Resolver{Root: r, Locator: chain}).ResolveGroup(ctx, key); d.Outcome != Allow {
		t.Errorf("fallback = %+v", d)
	}
	if dirs, err := chain.Members(ctx, id); err != nil || dirs != nil {
		t.Errorf("fallback members = %v %v", dirs, err)
	}
	if err := os.WriteFile(r.Abs(g.Dir()+"/group.json"), []byte("{"), 0o640); err != nil {
		t.Fatal(err)
	}
	if d := res.ResolveGroup(ctx, key); d.Outcome != Broken {
		t.Errorf("damaged group.json = %+v", d)
	}
}
