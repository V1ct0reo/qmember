package viewer

import (
	"bytes"
	"context"
	"net/http"
	"os"
	"strings"
	"testing"

	"golang.org/x/time/rate"

	"github.com/V1ct0reo/qmember/server/internal/index"
	"github.com/V1ct0reo/qmember/server/internal/linkstate"
	"github.com/V1ct0reo/qmember/server/internal/sidecar"
	"github.com/V1ct0reo/qmember/server/internal/slug"
)

const (
	slugG = "20261213-2VB5DNH6AWH0D"
	idG   = "01M9QBZ3K4D7N8P2R5S6T9V0WX"
	idC   = "01M9QATDR5B4C6D8E2F1G3H5J8"
	slugC = "19870000-M1RZ6T0Q9HCEC"
)

// album adds an album with idA and idB in it.
func (f *fixture) album(t *testing.T) *sidecar.Group {
	t.Helper()
	at := "2026-12-13T18:02:41+01:00"
	g := &sidecar.Group{Schema: sidecar.SchemaGroupV1, ID: idG, Slug: slugG, Title: "Christmas <1987>", Description: "At Grandma's.",
		CreatedAt: at, LinkState: sidecar.LinkState{State: "active", ChangedAt: at}, Owner: "PRIVATE-owner", SharedWith: []string{"PRIVATE-ben"}}
	if err := sidecar.WriteGroup(f.root, g); err != nil {
		t.Fatal(err)
	}
	f.join(t, idA)
	f.join(t, idB)
	return g
}

func (f *fixture) join(t *testing.T, id string) {
	t.Helper()
	m := f.mems[id]
	m.Groups = []string{idG}
	if err := sidecar.Write(f.root, m); err != nil {
		t.Fatal(err)
	}
}

// refresh brings an index up to date with the sidecars, as the admin plane
// does after each change.
func (f *fixture) refresh(t *testing.T) {
	t.Helper()
	if _, err := index.Reindex(context.Background(), f.root); err != nil {
		t.Fatal(err)
	}
}

// The album page (api.md §4.10), found through the index and through the
// sidecars alone: in display order, with what was added after the code was
// printed, and without a trace of what was removed.
func TestAlbumPage(t *testing.T) {
	for _, how := range []string{"index", "scan"} {
		t.Run(how, func(t *testing.T) {
			f := newFixture(t, func(o *Options) {
				if how == "index" {
					ix, err := index.Open(context.Background(), o.Root)
					if err != nil {
						t.Fatal(err)
					}
					t.Cleanup(func() { ix.Close() })
					o.Locator = linkstate.IndexLocator{Index: ix}
				}
			})
			g := f.album(t)
			f.picture(t, idA)
			f.refresh(t)
			resp := f.do(t, "GET", "/g/"+slugG)
			page := body(t, resp)
			if resp.StatusCode != 200 || resp.Header.Get("Content-Security-Policy") != CSP || resp.Header.Get("Cache-Control") != "no-store" || !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/html") {
				t.Fatalf("%d %v", resp.StatusCode, resp.Header)
			}
			for _, want := range []string{"Christmas &lt;1987&gt;", "At Grandma&#39;s.", "1987 to 2026", `href="/m/` + slugA + `"`, `src="/m/` + slugA + `/thumb.jpg"`, "Grandpa tells the 1963 winter story", "12 December 2026<", `href="/m/` + slugB + `"`, "Recording", "June 1987"} {
				if !strings.Contains(page, want) {
					t.Errorf("the page lacks %q", want)
				}
			}
			if strings.Contains(page, "PRIVATE") || strings.Contains(page, "<script") || strings.Contains(page, "style=") || strings.Contains(page, slugB+"/thumb.jpg") || strings.Contains(page, slugA+"/media") {
				t.Errorf("the page shows too much:\n%s", page)
			}
			if strings.Index(page, slugB) > strings.Index(page, slugA) {
				t.Error("1987 comes after 2026")
			}

			// Added later; and an order of the album's own.
			f.add(t, idC, slugC, "image", "image/jpeg", "jpg", "Added after printing", 10)
			f.join(t, idC)
			g.Order = []string{idA}
			sidecar.WriteGroup(f.root, g)
			f.refresh(t)
			page = body(t, f.do(t, "GET", "/g/"+slugG))
			if !strings.Contains(page, "Added after printing") || !strings.Contains(page, "Photo") || strings.Index(page, slugA) > strings.Index(page, slugB) {
				t.Errorf("after adding:\n%s", page)
			}

			// Removed: gone on the next request, although the index still
			// thinks otherwise.
			for _, state := range []string{"removed", "gated"} {
				f.setState(t, idA, state, "A notice.")
				page = body(t, f.do(t, "GET", "/g/"+slugG))
				if strings.Contains(page, slugA) || strings.Contains(page, "Grandpa") || strings.Contains(page, "removed") || strings.Contains(page, "notice") || !strings.Contains(page, slugB) {
					t.Errorf("%s memory left a trace:\n%s", state, page)
				}
			}
			// Unreadable counts as removed.
			os.WriteFile(f.root.Abs(f.mems[idB].Dir()+"/memory.json"), []byte("{"), 0o640)
			if resp := f.do(t, "GET", "/g/"+slugG); resp.StatusCode != 200 || strings.Contains(body(t, resp), slugB) {
				t.Errorf("with an unreadable memory = %d", resp.StatusCode)
			}
			// Taken out of the album, index or not.
			f.mems[idC].Groups = []string{}
			sidecar.Write(f.root, f.mems[idC])
			if page := body(t, f.do(t, "GET", "/g/"+slugG)); strings.Contains(page, slugC) || !strings.Contains(page, "nothing in this album yet") {
				t.Errorf("emptied:\n%s", page)
			}

			// The album itself removed.
			for notice, want := range map[string]string{"": DefaultAlbumNotice, "Not here any more.": "Not here any more."} {
				g.LinkState.State, g.LinkState.NoticeText = "removed", notice
				sidecar.WriteGroup(f.root, g)
				resp = f.do(t, "GET", "/g/"+slugG)
				if page := body(t, resp); resp.StatusCode != 410 || !strings.Contains(page, want) || strings.Contains(page, "Christmas") || strings.Contains(page, "/m/") {
					t.Errorf("removed album = %d\n%s", resp.StatusCode, page)
				}
			}
		})
	}
}

// Routing of albums: the forms of a printed code, /c, one namespace that
// is never crossed, methods, and the miss limit.
func TestAlbumRoutes(t *testing.T) {
	f := newFixture(t)
	f.album(t)
	key := slug.Key(slugG)
	for _, p := range []string{"/g/" + slugG, "/G/" + slugG, "/G/" + key, "/g/" + strings.ToLower(slugG) + "/", "/G/" + strings.ReplaceAll(strings.ReplaceAll(key, "0", "O"), "1", "l")} {
		if resp := f.do(t, "GET", p); resp.StatusCode != 200 {
			t.Errorf("%s = %d", p, resp.StatusCode)
		}
	}
	if resp := f.do(t, "GET", "/c?code="+strings.ToLower(key)); resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != "/g/"+slugG {
		t.Errorf("/c = %d %q", resp.StatusCode, resp.Header.Get("Location"))
	}
	if resp := f.do(t, "GET", "/c?code="+slugA); resp.Header.Get("Location") != "/m/"+slugA {
		t.Errorf("/c of a memory = %q", resp.Header.Get("Location"))
	}
	for _, p := range []string{"/m/" + slugG, "/g/" + slugA, "/m/" + slugG + "/media", "/g/hello", "/g/20261213-2VB5DNH6AWH0E"} {
		if resp := f.do(t, "GET", p); resp.StatusCode != 404 {
			t.Errorf("%s = %d, want 404", p, resp.StatusCode)
		}
	}
	for _, p := range []string{"/g/" + slugG + "/media", "/g/" + slugG + "/thumb.jpg", "/g/" + slugG + "/x/y", "/g", "/g/"} {
		if resp := f.do(t, "GET", p); resp.StatusCode != 404 || strings.HasPrefix(resp.Header.Get("Content-Type"), "text/html") && p != "/g/" {
			t.Errorf("%s = %d %s, want a plain 404", p, resp.StatusCode, resp.Header.Get("Content-Type"))
		}
	}
	if resp := f.do(t, "POST", "/g/"+slugG); resp.StatusCode != 405 || resp.Header.Get("Allow") != "GET, HEAD" {
		t.Errorf("POST = %d", resp.StatusCode)
	}

	// Guessing albums is as slow as guessing memories, and a typed code that
	// is neither costs one miss, not two.
	f = newFixture(t, func(o *Options) { o.MissRate, o.MissBurst = rate.Every(3600e9), 3 })
	f.album(t)
	miss, err := slug.FromParts("20261213", "000000000000")
	if err != nil {
		t.Fatal(err)
	}
	for i, p := range []string{"/g/" + miss, "/c?code=" + miss, "/c?code=" + miss} {
		if resp := f.do(t, "GET", p); resp.StatusCode != 404 {
			t.Fatalf("miss %d = %d", i, resp.StatusCode)
		}
	}
	for _, p := range []string{"/g/" + slugG, "/g/" + miss, "/m/" + slugA} {
		if resp := f.do(t, "GET", p); resp.StatusCode != 429 || resp.Header.Get("Retry-After") == "" {
			t.Errorf("over the limit: %s = %d", p, resp.StatusCode)
		}
	}
}

func TestAlbumLogHoldsNoSlug(t *testing.T) {
	var buf bytes.Buffer
	f := newFixture(t, func(o *Options) { o.Log = newTextLogger(&buf) })
	f.album(t)
	f.do(t, "GET", "/G/"+slugG)
	f.do(t, "GET", "/c?code="+slugG)
	os.WriteFile(f.root.Abs("groups/"+idG+"/group.json"), []byte("{"), 0o640)
	if resp := f.do(t, "GET", "/g/"+slugG); resp.StatusCode != 500 {
		t.Errorf("a damaged album = %d", resp.StatusCode)
	}
	if out := foldCode(buf.String()); strings.Contains(out, foldCode(slugG)) || strings.Contains(out, foldCode(slugG[9:])) {
		t.Errorf("log:\n%s", buf.String())
	}
}
