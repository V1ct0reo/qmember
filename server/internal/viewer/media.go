package viewer

import (
	"net/http"
	"os"
	"time"

	"github.com/V1ct0reo/qmember/server/internal/linkstate"
)

// media serves the playable bytes (api.md §4.6). M1 serves the original
// (transcode = "off"); web copies arrive in M2.
func (v *viewer) media(w http.ResponseWriter, r *http.Request, a linkstate.Allowed) {
	v.serveOriginal(w, r, a, false)
}

// original serves the archival master as a download (api.md §4.7).
func (v *viewer) original(w http.ResponseWriter, r *http.Request, a linkstate.Allowed) {
	v.serveOriginal(w, r, a, true)
}

func (v *viewer) serveOriginal(w http.ResponseWriter, r *http.Request, a linkstate.Allowed, attachment bool) {
	m := a.Memory()
	p, err := a.OriginalPath()
	if err != nil {
		v.broken(w, r, linkstate.Decision{Outcome: linkstate.Broken, Err: err}, true)
		return
	}
	f, err := os.Open(p)
	if err != nil {
		v.broken(w, r, linkstate.Decision{Outcome: linkstate.Broken, Err: err}, true)
		return
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil || !fi.Mode().IsRegular() {
		v.broken(w, r, linkstate.Decision{Outcome: linkstate.Broken, Err: err}, true)
		return
	}
	h := w.Header()
	// The type comes from the probe, never from the client (ADR 0006); set it
	// before ServeContent so nothing is sniffed.
	h.Set("Content-Type", m.ContentType)
	h.Set("Cache-Control", "private, no-cache")
	if fi.Size() == m.SizeBytes {
		// A strong validator of the bytes served: the original's SHA-256.
		h.Set("ETag", `"`+m.SHA256+`"`)
	} else {
		// The sidecar promises other bytes than the disk holds: damaged media
		// (ADR 0005, `qmember verify`). Serve what is there, without claiming
		// it is the hashed original.
		v.log.Error("original size differs from its sidecar", "id", m.ID, "sidecar", m.SizeBytes, "disk", fi.Size())
	}
	if attachment {
		// Never the client's file name (owner-only metadata).
		h.Set("Content-Disposition", `attachment; filename="`+m.Slug+"."+m.Ext()+`"`)
	}
	http.ServeContent(w, r, "", time.Time{}, f)
}
