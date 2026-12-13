package ingest

import (
	"context"
	"errors"
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/V1ct0reo/qmember/server/internal/dataroot"
	"github.com/V1ct0reo/qmember/server/internal/index"
	"github.com/V1ct0reo/qmember/server/internal/sidecar"
	"github.com/V1ct0reo/qmember/server/internal/slug"
	"github.com/V1ct0reo/qmember/server/internal/testmedia"
)

func newIngester(t *testing.T) *Ingester {
	t.Helper()
	r, err := dataroot.Init(filepath.Join(t.TempDir(), "data"))
	if err != nil {
		t.Fatal(err)
	}
	ix, err := index.Open(context.Background(), r)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ix.Close() })
	return &Ingester{Root: r, Index: ix}
}

func recordedAt(t *testing.T, s string) *time.Time {
	t.Helper()
	tm, err := time.Parse(time.RFC3339, s)
	if err != nil {
		t.Fatal(err)
	}
	return &tm
}

func incomingEmpty(t *testing.T, r *dataroot.Root) {
	t.Helper()
	entries, err := os.ReadDir(r.Abs(dataroot.IncomingDir))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("var/incoming/ not cleaned up: %v", entries)
	}
}

func TestImportVideo(t *testing.T) {
	src := testmedia.Video(t, t.TempDir(), "VID_20261212_150412.mp4")
	in := newIngester(t)
	ctx := context.Background()
	res, err := in.ImportFile(ctx, src, ImportOptions{RecordedAt: recordedAt(t, "2026-12-13T00:30:00+01:00")})
	if err != nil {
		t.Fatal(err)
	}
	if !res.Created || len(res.Warnings) != 0 {
		t.Fatalf("res = %+v", res)
	}
	m := res.Memory
	wantSum, wantSize, err := HashFile(src)
	if err != nil {
		t.Fatal(err)
	}
	checks := map[string][2]any{
		"kind":             {m.Kind, "video"},
		"content_type":     {m.ContentType, "video/mp4"},
		"probed_container": {m.ProbedContainer, "mp4/mpeg4/aac"},
		"ext":              {m.Ext(), "mp4"},
		"sha256":           {m.SHA256, wantSum},
		"size":             {m.SizeBytes, wantSize},
		"title":            {m.Title, ""},
		"uploaded_by":      {m.UploadedBy, "owner"},
		"precision":        {m.RecordedAtPrecision, "exact"},
		"recorded_at":      {*m.RecordedAt, "2026-12-13T00:30:00+01:00"},
		"filename":         {m.OriginalFilename, "VID_20261212_150412.mp4"},
		"state":            {m.LinkState.State, "active"},
		"changed_at":       {m.LinkState.ChangedAt, m.IngestedAt},
		"groups":           {len(m.Groups), 0},
	}
	for name, c := range checks {
		if c[0] != c[1] {
			t.Errorf("%s = %v, want %v", name, c[0], c[1])
		}
	}
	// The slug's date is the calendar date in recorded_at's own offset.
	if !strings.HasPrefix(m.Slug, "20261213-") || !slug.Valid(m.Slug) {
		t.Errorf("slug = %s", m.Slug)
	}
	if m.Derivative != nil {
		t.Error("M1 leaves derivative absent")
	}
	if m.DurationSeconds == nil || *m.DurationSeconds < 0.5 || *m.DurationSeconds > 2 {
		t.Errorf("duration = %v", m.DurationSeconds)
	}
	// Layout: media/<UTC year>/<UTC month of the ULID>/<ULID>/original.mp4 + memory.json.
	if !strings.HasPrefix(m.OriginalFile, "media/") || path.Base(path.Dir(m.OriginalFile)) != m.ID {
		t.Errorf("original_file = %s", m.OriginalFile)
	}
	onDisk, err := sidecar.Read(in.Root, m.Dir())
	if err != nil {
		t.Fatal(err)
	}
	if onDisk.Slug != m.Slug {
		t.Fatal("sidecar on disk differs")
	}
	if got, _, _ := HashFile(in.Root.Abs(m.OriginalFile)); got != wantSum {
		t.Fatal("the stored original is not byte-identical")
	}
	if _, err := os.Stat(src); err != nil {
		t.Fatal("import must not move or delete the source")
	}
	incomingEmpty(t, in.Root)
	if dir, found, _ := in.Index.LookupKey(ctx, slug.Key(m.Slug)); !found || dir != m.Dir() {
		t.Fatal("index not updated")
	}
	csv, _ := os.ReadFile(in.Root.Abs(dataroot.IndexCSV))
	if !strings.Contains(string(csv), m.Slug+",2026-12-13T00:30:00+01:00,exact,,video,active,"+m.OriginalFile) {
		t.Fatalf("INDEX.csv = %q", csv)
	}

	// Idempotency: the same bytes again are the same memory (200, not 201).
	again, err := in.ImportFile(ctx, src, ImportOptions{RecordedAt: recordedAt(t, "1999-01-01T00:00:00Z"), Title: "ignored"})
	if err != nil {
		t.Fatal(err)
	}
	if again.Created || again.Memory.ID != m.ID || again.Memory.Title != "" {
		t.Fatalf("duplicate import = %+v", again)
	}
	mems, _, _ := sidecar.Scan(in.Root)
	if len(mems) != 1 {
		t.Fatalf("%d memories after a duplicate import", len(mems))
	}
	incomingEmpty(t, in.Root)
}

func TestAudioKinds(t *testing.T) {
	dir := t.TempDir()
	cases := []struct {
		src, ext, ctype, container string
	}{
		{testmedia.AudioM4A(t, dir, "a.m4a"), "m4a", "audio/mp4", "mp4/none/aac"},
		{testmedia.AudioWAV(t, dir, "a.wav"), "wav", "audio/wav", "wav/none/pcm_s16le"},
		{testmedia.AudioFLAC(t, dir, "a.flac"), "flac", "audio/flac", "flac/none/flac"},
	}
	in := newIngester(t)
	for _, c := range cases {
		res, err := in.ImportFile(context.Background(), c.src, ImportOptions{Precision: "unknown"})
		if err != nil {
			t.Fatalf("%s: %v", c.src, err)
		}
		m := res.Memory
		if m.Kind != "audio" || m.Ext() != c.ext || m.ContentType != c.ctype || m.ProbedContainer != c.container {
			t.Errorf("%s: kind=%s ext=%s type=%s container=%s", filepath.Base(c.src), m.Kind, m.Ext(), m.ContentType, m.ProbedContainer)
		}
		if m.RecordedAt != nil || m.RecordedAtPrecision != "unknown" || !strings.HasPrefix(m.Slug, "00000000-") {
			t.Errorf("unknown date: recorded_at=%v precision=%s slug=%s", m.RecordedAt, m.RecordedAtPrecision, m.Slug)
		}
	}
}

// ROADMAP M1 acceptance: an unidentifiable upload is rejected, not silently
// accepted (ADR 0006 §3). Nothing lands in media/.
func TestTypeGateRejects(t *testing.T) {
	testmedia.Require(t)
	dir := t.TempDir()
	cases := []struct {
		name, src, reason string
	}{
		{"garbage", testmedia.Garbage(t, dir, "clip.mp4"), ReasonUnrecognised},
		{"matroska with mpeg4", testmedia.MatroskaMPEG4(t, dir, "clip.mkv"), ReasonContainerNotAllowed},
		{"avi", testmedia.AVI(t, dir, "clip.avi"), ReasonContainerNotAllowed},
		{"subtitles only", testmedia.SubtitlesOnlyMP4(t, dir, "subs.mp4"), ReasonNoAudioOrVideo},
	}
	in := newIngester(t)
	for _, c := range cases {
		_, err := in.ImportFile(context.Background(), c.src, ImportOptions{Precision: "unknown"})
		var ue *UnsupportedError
		if !errors.As(err, &ue) || !errors.Is(err, ErrUnsupported) {
			t.Errorf("%s: err = %v, want unsupported media", c.name, err)
			continue
		}
		if ue.Reason != c.reason {
			t.Errorf("%s: reason = %s, want %s", c.name, ue.Reason, c.reason)
		}
	}
	mems, problems, err := sidecar.Scan(in.Root)
	if err != nil || len(mems) != 0 || len(problems) != 0 {
		t.Fatalf("rejected files left traces: %v %v %v", mems, problems, err)
	}
	incomingEmpty(t, in.Root)
}

func TestHashMismatchKeepsUploadForCaller(t *testing.T) {
	in := newIngester(t)
	p := testmedia.Video(t, in.Root.Abs(dataroot.IncomingDir), "upload-1")
	_, err := in.Ingest(context.Background(), Request{
		Path: p, DeclaredSHA256: strings.Repeat("ab", 32), Precision: "unknown",
	})
	var hm *HashMismatchError
	if !errors.As(err, &hm) || hm.Declared != strings.Repeat("ab", 32) || len(hm.Received) != 64 {
		t.Fatalf("err = %v", err)
	}
	if _, err := os.Stat(p); err != nil {
		t.Fatal("Ingest must leave the upload for the caller to delete")
	}
}

func TestRequestValidation(t *testing.T) {
	in := newIngester(t)
	p := testmedia.Video(t, in.Root.Abs(dataroot.IncomingDir), "upload-1")
	bad := []Request{
		{Path: p, Precision: "fortnight", RecordedAt: recordedAt(t, "2026-12-12T15:04:12+01:00")},
		{Path: p, Precision: "unknown", RecordedAt: recordedAt(t, "2026-12-12T15:04:12+01:00")},
		{Path: p, Precision: "month"},
		{Path: p, Precision: "unknown", DeclaredSHA256: "xyz"},
	}
	for _, req := range bad {
		if _, err := in.Ingest(context.Background(), req); !errors.Is(err, ErrInvalidRequest) {
			t.Errorf("%+v: err = %v", req, err)
		}
	}
}

func TestFreeSpaceGuardOnImport(t *testing.T) {
	src := testmedia.Video(t, t.TempDir(), "clip.mp4")
	in := newIngester(t)
	_, err := in.ImportFile(context.Background(), src, ImportOptions{Precision: "unknown", MinFreeBytes: 1 << 62})
	if !errors.Is(err, dataroot.ErrInsufficientStorage) {
		t.Fatalf("err = %v", err)
	}
	incomingEmpty(t, in.Root)
}

func TestCleanFilename(t *testing.T) {
	cases := map[string]string{
		"/sdcard/DCIM/VID_1.mp4":    "VID_1.mp4",
		`C:\Users\x\clip.mov`:       "clip.mov",
		"a\nb\x00c.mp4":             "abc.mp4",
		strings.Repeat("ä", 200):    strings.Repeat("ä", 127),
		"Kassette 1987 Seite A.m4a": "Kassette 1987 Seite A.m4a",
	}
	for in, want := range cases {
		if got := CleanFilename(in); got != want {
			t.Errorf("CleanFilename(%q) = %q, want %q", in, got, want)
		}
	}
}
