package uploads

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tus/tusd/v2/pkg/handler"

	"github.com/V1ct0reo/qmember/server/internal/dataroot"
)

const device = "01M9NAMB64H3M6P0R2S8T4V5W7"

type storeEnv struct {
	t   *testing.T
	s   *Store
	now time.Time
}

func newStore(t *testing.T) *storeEnv {
	t.Helper()
	r, err := dataroot.Init(filepath.Join(t.TempDir(), "data"))
	if err != nil {
		t.Fatal(err)
	}
	s, err := New(r)
	if err != nil {
		t.Fatal(err)
	}
	e := &storeEnv{t: t, s: s, now: time.Now()}
	s.Now = func() time.Time { return e.now }
	return e
}

// create makes an upload through tusd's store, as a creation would.
func (e *storeEnv) create(size int64) string {
	e.t.Helper()
	md, merr := FromMap(map[string]string{KeySHA256: sha, KeyRecordedAt: "2026-12-12T15:04:12+01:00", KeyFilename: "clip.mp4"})
	if merr != nil {
		e.t.Fatal(merr)
	}
	up, err := e.s.fs.NewUpload(context.Background(), handler.FileInfo{Size: size, MetaData: md.Stored(device)})
	if err != nil {
		e.t.Fatal(err)
	}
	info, _ := up.GetInfo(context.Background())
	return info.ID
}

// age sets both files of an upload to have last changed d before now.
func (e *storeEnv) age(id string, d time.Duration) {
	e.t.Helper()
	for _, p := range []string{e.s.Path(id), e.s.infoPath(id)} {
		if err := os.Chtimes(p, e.now.Add(-d), e.now.Add(-d)); err != nil && !errors.Is(err, os.ErrNotExist) {
			e.t.Fatal(err)
		}
	}
}

func (e *storeEnv) exists(id string) bool {
	_, err1 := os.Stat(e.s.Path(id))
	_, err2 := os.Stat(e.s.infoPath(id))
	return err1 == nil || err2 == nil
}

func TestGet(t *testing.T) {
	e := newStore(t)
	ctx := context.Background()
	id := e.create(10)
	if !ValidID(id) {
		t.Fatalf("tusd minted %q, not the expected 32 lowercase hex", id)
	}
	if err := os.WriteFile(e.s.Path(id), []byte("hello"), 0o640); err != nil {
		t.Fatal(err)
	}
	u, err := e.s.Get(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if u.ID != id || u.Device != device || u.Size != 10 || u.Offset != 5 || u.Complete() || u.MetaErr != nil ||
		u.Meta.SHA256 != sha || u.Meta.Filename != "clip.mp4" || u.Meta.Precision != "exact" {
		t.Fatalf("upload = %+v", u)
	}
	// Only IDs of tusd's form name an upload: nothing reaches outside
	// var/incoming/, whatever the ID.
	for _, bad := range []string{"", strings.ToUpper(id), id[:31], id + "0", "../" + id, id + ".info", "..", "/etc/passwd", "../../db/qmember"} {
		if _, err := e.s.Get(ctx, bad); !errors.Is(err, ErrNotFound) {
			t.Errorf("Get(%q) = %v", bad, err)
		}
	}
	if _, err := e.s.Get(ctx, strings.Repeat("0", 32)); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown upload: %v", err)
	}

	// An .info file that puts the bytes anywhere else is not an upload of
	// this store (e.g. a data root copied while an upload was open, ADR
	// 0022). tusd's file store would use whatever file that names, and the
	// file exists, so only this store's check stands in the way.
	other := e.create(10)
	foreign := filepath.Join(t.TempDir(), other)
	if err := os.WriteFile(foreign, []byte("hello"), 0o640); err != nil {
		t.Fatal(err)
	}
	rewriteInfo(t, e.s.infoPath(other), func(info map[string]any) {
		info["Storage"].(map[string]any)["Path"] = foreign
	})
	if _, err := e.s.Get(ctx, other); !errors.Is(err, ErrNotFound) {
		t.Fatalf("foreign path: %v", err)
	}
	// Nor is one with a deferred length (api.md §3.3: Upload-Length is
	// required).
	deferred := e.create(10)
	rewriteInfo(t, e.s.infoPath(deferred), func(info map[string]any) { info["SizeIsDeferred"] = true })
	if _, err := e.s.Get(ctx, deferred); !errors.Is(err, ErrNotFound) {
		t.Fatalf("deferred length: %v", err)
	}
}

// rewriteInfo changes an upload's .info file as JSON.
func rewriteInfo(t *testing.T, path string, change func(info map[string]any)) {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var info map[string]any
	if err := json.Unmarshal(b, &info); err != nil {
		t.Fatal(err)
	}
	change(info)
	if b, err = json.Marshal(info); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b, 0o640); err != nil {
		t.Fatal(err)
	}
}

// api.md §3.3: an upload that isn't finalised is deleted 7 days after its
// last activity; after that HEAD, PATCH and finalise answer 404, swept or not.
func TestExpiry(t *testing.T) {
	e := newStore(t)
	ctx := context.Background()
	if e.s.Expiry != 7*24*time.Hour {
		t.Fatalf("expiry = %v", e.s.Expiry)
	}
	fresh := e.create(10)
	e.age(fresh, 7*24*time.Hour-time.Minute)
	old := e.create(10)
	e.age(old, 7*24*time.Hour+time.Minute)
	if _, err := e.s.Get(ctx, fresh); err != nil {
		t.Fatalf("an upload younger than 7 days: %v", err)
	}
	if _, err := e.s.Get(ctx, old); !errors.Is(err, ErrNotFound) || e.exists(old) {
		t.Fatalf("an expired upload: err %v, files left %v", err, e.exists(old))
	}

	// The last PATCH counts as activity, even on an old creation.
	active := e.create(10)
	e.age(active, 30*24*time.Hour)
	os.Chtimes(e.s.Path(active), e.now.Add(-time.Hour), e.now.Add(-time.Hour))

	// The sweep: expired uploads (complete or not, and half-deleted ones)
	// go; everything else stays, including files that aren't tusd's.
	expired := e.create(4)
	os.WriteFile(e.s.Path(expired), []byte("full"), 0o640)
	e.age(expired, 8*24*time.Hour)
	lonelyInfo := e.create(10)
	os.Remove(e.s.Path(lonelyInfo))
	e.age(lonelyInfo, 8*24*time.Hour)
	foreign := []string{"import-0123456789abcdef", "notes.txt", strings.Repeat("A", 32)}
	for _, name := range foreign {
		p := filepath.Join(e.s.dir, name)
		os.WriteFile(p, []byte("x"), 0o640)
		os.Chtimes(p, e.now.Add(-30*24*time.Hour), e.now.Add(-30*24*time.Hour))
	}
	// A locked upload is left for the next sweep.
	locked := e.create(10)
	e.age(locked, 8*24*time.Hour)
	unlock, err := e.s.Lock(ctx, locked)
	if err != nil {
		t.Fatal(err)
	}
	n, err := e.s.Sweep(ctx)
	if err != nil || n != 2 {
		t.Fatalf("sweep removed %d (%v), want 2", n, err)
	}
	if e.exists(expired) || e.exists(lonelyInfo) || !e.exists(fresh) || !e.exists(active) || !e.exists(locked) {
		t.Fatal("the sweep removed the wrong uploads")
	}
	for _, name := range foreign {
		if _, err := os.Stat(filepath.Join(e.s.dir, name)); err != nil {
			t.Errorf("the sweep removed %s", name)
		}
	}
	unlock()
	if n, _ := e.s.Sweep(ctx); n != 1 || e.exists(locked) {
		t.Fatalf("the next sweep removed %d", n)
	}
}
