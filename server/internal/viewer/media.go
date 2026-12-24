package viewer

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"os"
	"time"

	"github.com/V1ct0reo/qmember/server/internal/linkstate"
)

// media serves the playable bytes (api.md §4.6). M1 serves the original
// (transcode = "off"); web copies arrive in M2. Only a video or audio memory
// with a whitelisted content_type is ever served inline; anything else is a
// plain 404 here and a download on /original (sidecar-schema §1.2, §4).
func (v *viewer) media(w http.ResponseWriter, r *http.Request, a linkstate.Allowed) {
	if !a.Memory().Inline() {
		// A hit, not a miss: the code is right, the type is not playable.
		w.Header().Set("Cache-Control", "no-store")
		http.Error(w, "404 not playable here; download the original", http.StatusNotFound)
		return
	}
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
	// before ServeContent so nothing is sniffed. A type off the whitelist is
	// never handed to a browser under its own name, not even as a download.
	if m.Inline() {
		h.Set("Content-Type", m.ContentType)
	} else {
		h.Set("Content-Type", "application/octet-stream")
	}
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

// picture serves a still picture (api.md §4.9) with the rules of the media:
// the link state is read per request, a removed memory answers 410 before
// this runs, and clients revalidate on every use.
func (v *viewer) picture(name string) linkstate.Handler {
	return func(w http.ResponseWriter, r *http.Request, a linkstate.Allowed) {
		var b []byte
		p, err := a.PicturePath(name)
		if err == nil && a.Memory().HasPoster() {
			b, err = os.ReadFile(p)
		}
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			v.broken(w, r, linkstate.Decision{Outcome: linkstate.Broken, Err: err}, true)
			return
		}
		if len(b) == 0 {
			// A hit, not a miss: the code is right, there is no picture.
			w.Header().Set("Cache-Control", "no-store")
			http.Error(w, "404 no picture", http.StatusNotFound)
			return
		}
		sum := sha256.Sum256(b)
		h := w.Header()
		h.Set("Content-Type", "image/jpeg")
		h.Set("Cache-Control", "private, no-cache")
		h.Set("ETag", `"`+hex.EncodeToString(sum[:])+`"`)
		http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(b))
	}
}
