package viewer

import (
	"bytes"
	"fmt"
	"html/template"
	"io/fs"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/V1ct0reo/qmember/server/internal/linkstate"
	"github.com/V1ct0reo/qmember/server/internal/sidecar"
	"github.com/V1ct0reo/qmember/server/internal/slug"
	"github.com/V1ct0reo/qmember/server/web"
)

// DefaultNotice is shown on a removed memory's page when it has no
// notice_text, DefaultAlbumNotice on an album's. Their final wording needs
// the owner's sign-off (OPEN-QUESTIONS #8).
const (
	DefaultNotice      = "This memory was removed by the family."
	DefaultAlbumNotice = "This album was removed by the family."
)

type pages struct {
	home, miss, memory, album, gone, limited, errorPage *template.Template
}

func loadPages() (*pages, error) {
	load := func(name string) (*template.Template, error) {
		return template.ParseFS(web.Templates(), "templates/layout.html", "templates/"+name+".html")
	}
	var p pages
	var err error
	for name, dst := range map[string]**template.Template{
		"home": &p.home, "miss": &p.miss, "memory": &p.memory, "album": &p.album, "gone": &p.gone,
		"limited": &p.limited, "error": &p.errorPage,
	} {
		if *dst, err = load(name); err != nil {
			return nil, fmt.Errorf("viewer: template %s: %w", name, err)
		}
	}
	return &p, nil
}

// render writes an HTML page. HTML responses are never cached (api.md §4.2).
func (v *viewer) render(w http.ResponseWriter, status int, t *template.Template, data any) {
	var buf bytes.Buffer
	if err := t.ExecuteTemplate(&buf, "layout", data); err != nil {
		v.log.Error("rendering a page", "err", err)
		http.Error(w, "500 internal server error", http.StatusInternalServerError)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	h.Set("Content-Length", strconv.Itoa(buf.Len()))
	w.WriteHeader(status)
	w.Write(buf.Bytes())
}

type missData struct {
	Mistyped bool
	WithForm bool
}

// home serves GET / (api.md §4.3).
func (v *viewer) home(w http.ResponseWriter, r *http.Request) {
	v.render(w, http.StatusOK, v.pages.home, nil)
}

// typedCode serves GET /c and /c?code=… (api.md §4.4, ADR 0020 §4).
func (v *viewer) typedCode(w http.ResponseWriter, r *http.Request) {
	code := r.URL.Query().Get("code")
	if strings.TrimSpace(code) == "" {
		v.render(w, http.StatusOK, v.pages.home, nil)
		return
	}
	if retry, over := v.misses.over(r); over {
		v.tooMany(w, r, retry, false)
		return
	}
	key, ok := slug.Normalise(code)
	if !ok || !slug.CheckOK(key) {
		v.miss(w, r, linkstate.Decision{Outcome: linkstate.Mistyped}, false)
		return
	}
	path, d := "/m/", v.resolver.Resolve(r.Context(), key)
	if d.Outcome.Miss() {
		path, d = "/g/", v.resolver.ResolveGroup(r.Context(), key) // one namespace
	}
	switch d.Outcome {
	case linkstate.Allow, linkstate.Gone:
		// What was removed still resolves; its page says so.
		w.Header().Set("Location", path+slug.Canonical(key))
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusSeeOther)
	case linkstate.Broken:
		v.broken(w, r, d, false)
	default:
		v.miss(w, r, linkstate.Decision{Outcome: linkstate.Unknown}, false)
	}
}

// miss answers an unknown, malformed or mistyped code and counts it against
// the client's miss limit (ADR 0007).
func (v *viewer) miss(w http.ResponseWriter, r *http.Request, d linkstate.Decision, bytes bool) {
	if retry, over := v.misses.over(r); over {
		v.tooMany(w, r, retry, bytes)
		return
	}
	v.misses.count(r)
	if bytes {
		w.Header().Set("Cache-Control", "no-store")
		http.Error(w, "404 unknown code", http.StatusNotFound)
		return
	}
	onC := r.URL.Path == "/c"
	v.render(w, http.StatusNotFound, v.pages.miss, missData{Mistyped: d.Outcome == linkstate.Mistyped, WithForm: onC})
}

func (v *viewer) tooMany(w http.ResponseWriter, r *http.Request, retry time.Duration, bytes bool) {
	w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(retry.Seconds()))))
	if bytes {
		w.Header().Set("Cache-Control", "no-store")
		http.Error(w, "429 too many requests", http.StatusTooManyRequests)
		return
	}
	v.render(w, http.StatusTooManyRequests, v.pages.limited, nil)
}

func (v *viewer) broken(w http.ResponseWriter, r *http.Request, d linkstate.Decision, bytes bool) {
	// Fail closed: no bytes. The log names the memory directory, never the slug.
	v.log.Error("unreadable memory", "err", d.Err)
	if bytes {
		w.Header().Set("Cache-Control", "no-store")
		http.Error(w, "500 internal server error", http.StatusInternalServerError)
		return
	}
	v.render(w, http.StatusInternalServerError, v.pages.errorPage, nil)
}

// denyPage renders every non-Allow decision for the page routes.
func (v *viewer) denyPage(w http.ResponseWriter, r *http.Request, d linkstate.Decision) {
	switch d.Outcome {
	case linkstate.Gone:
		what, notice := "memory", DefaultNotice
		if d.Group != nil {
			what, notice = "album", DefaultAlbumNotice
		}
		if n := d.Notice(); n != "" {
			notice = n
		}
		v.render(w, http.StatusGone, v.pages.gone, struct{ What, Notice string }{what, notice})
	case linkstate.Broken:
		v.broken(w, r, d, false)
	default:
		v.miss(w, r, d, false)
	}
}

// denyBytes answers every non-Allow decision for the byte routes: no media
// bytes, short text/plain bodies (api.md §4.6).
func (v *viewer) denyBytes(w http.ResponseWriter, r *http.Request, d linkstate.Decision) {
	switch d.Outcome {
	case linkstate.Gone:
		w.Header().Set("Cache-Control", "no-store")
		http.Error(w, "410 this memory was removed", http.StatusGone)
	case linkstate.Broken:
		v.broken(w, r, d, true)
	default:
		v.miss(w, r, d, true)
	}
}

type memoryData struct {
	Heading  string
	DateLine string
	// Player is "video", "audio", "image" or "document" for an inline
	// memory, else "" (the page then offers the download only).
	Player string
	// Format names a file that is archived but not shown here (a HEIC
	// photo, an office file), e.g. "Word document"; "" if unknown.
	Format      string
	Note        string
	People      string
	Place       string
	Duration    string
	MediaURL    string
	PosterURL   string // for a video; "" if there is none
	OriginalURL string
}

// memoryPage serves an active memory's page (api.md §4.5). It shows only the
// public fields of the visibility rule (sidecar-schema §1.3).
func (v *viewer) memoryPage(w http.ResponseWriter, r *http.Request, a linkstate.Allowed) {
	m := a.Memory()
	date := m.DateText()
	d := memoryData{
		Heading:     m.Title,
		Note:        m.Note,
		People:      strings.Join(m.People, ", "),
		Place:       m.Place,
		Duration:    DurationText(m.DurationSeconds),
		OriginalURL: "/m/" + m.Slug + "/original",
	}
	if m.Inline() {
		d.Player, d.MediaURL = m.Kind, "/m/"+m.Slug+"/media"
		if m.Kind == sidecar.KindVideo && m.HasPoster() {
			d.PosterURL = "/m/" + m.Slug + "/" + sidecar.PosterFile
		}
	} else {
		d.Format = formatNames[m.ContentType]
	}
	if d.Heading == "" {
		d.Heading = date
	} else {
		d.DateLine = date
	}
	v.render(w, http.StatusOK, v.pages.memory, d)
}

type albumData struct {
	Title, Description, Span string
	Items                    []albumItem
}

type albumItem struct {
	URL, Title, Date string
	ThumbURL         string // "" if it has no still picture
	Kind             string // what it is, in a word
}

// albumPage serves an album's page (api.md §4.10), what a printed album code
// opens. It is put together anew on every request, so what was added since
// the code was printed is there and what was removed is not (ADR 0025). It
// links to the memories' own pages, which decide again for themselves.
func (v *viewer) albumPage(w http.ResponseWriter, r *http.Request, a linkstate.AllowedGroup) {
	g := a.Group()
	mems, unreadable, err := a.Members(r.Context())
	if err != nil {
		v.broken(w, r, linkstate.Decision{Outcome: linkstate.Broken, Err: err}, false)
		return
	}
	if unreadable > 0 {
		v.log.Error("an album has unreadable memories (qmember verify)", "album", g.ID, "count", unreadable)
	}
	d := albumData{Title: g.Title, Description: g.Description, Span: sidecar.YearSpan(mems)}
	for _, m := range mems {
		it := albumItem{URL: "/m/" + m.Slug, Title: m.Title, Date: m.LabelDate(), Kind: kindNames[m.Kind]}
		if m.HasPoster() {
			it.ThumbURL = it.URL + "/" + sidecar.ThumbFile
		}
		if it.Kind == "" {
			it.Kind = "Memory"
		}
		if it.Title == "" {
			it.Title, it.Date = it.Date, ""
		}
		if it.Title == "" {
			it.Title = it.Kind
		}
		d.Items = append(d.Items, it)
	}
	v.render(w, http.StatusOK, v.pages.album, d)
}

// kindNames are the words for a memory without a picture.
var kindNames = map[string]string{
	sidecar.KindVideo: "Video", sidecar.KindAudio: "Recording", sidecar.KindImage: "Photo", sidecar.KindDocument: "Document",
}

// formatNames name the whitelisted types that are not inline (ADR 0024 §4),
// so the page can say what the download is.
var formatNames = map[string]string{
	"image/heic": "HEIC photo",
	"application/vnd.oasis.opendocument.text":                                   "OpenDocument text",
	"application/vnd.oasis.opendocument.spreadsheet":                            "OpenDocument spreadsheet",
	"application/vnd.oasis.opendocument.presentation":                           "OpenDocument presentation",
	"application/vnd.openxmlformats-officedocument.wordprocessingml.document":   "Word document",
	"application/vnd.openxmlformats-officedocument.spreadsheetml.sheet":         "Excel spreadsheet",
	"application/vnd.openxmlformats-officedocument.presentationml.presentation": "PowerPoint presentation",
}

// DurationText renders seconds as m:ss or h:mm:ss.
func DurationText(sec *float64) string {
	if sec == nil || *sec <= 0 {
		return ""
	}
	s := int(math.Round(*sec))
	if s < 1 {
		s = 1
	}
	if s >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", s/3600, s/60%60, s%60)
	}
	return fmt.Sprintf("%d:%02d", s/60, s%60)
}

// static serves the embedded files under /static/ (no directory listing).
func (v *viewer) static(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("file")
	b, err := fs.ReadFile(web.Static(), name)
	if err != nil || strings.HasPrefix(name, ".") {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "public, max-age=86400")
	http.ServeContent(w, r, name, time.Time{}, bytes.NewReader(b))
}
