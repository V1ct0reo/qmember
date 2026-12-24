// Package linkstate is the one resolver in front of every /m/ and /g/ route
// (page, media, original, pictures; albums; later /s/): it turns a slug into a typed
// allow/deny decision that handlers cannot bypass (ADR 0007).
//
// The link state is read from the sidecar on every request and never cached
// (ADR 0009), so a removal written by the admin plane stops the viewer's bytes
// on the next request, whatever process the viewer runs in.
package linkstate

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path"
	"regexp"
	"strings"

	"github.com/V1ct0reo/qmember/server/internal/dataroot"
	"github.com/V1ct0reo/qmember/server/internal/sidecar"
	"github.com/V1ct0reo/qmember/server/internal/slug"
	"github.com/V1ct0reo/qmember/server/internal/ulid"
)

// Locator finds what a slug key names. It is only a hint (an index or a
// map); the sidecar decides. Memories and albums share one namespace of
// slugs but are asked for separately: /m/ never opens an album, nor /g/ a
// memory.
type Locator interface {
	// Locate finds a memory's directory.
	Locate(ctx context.Context, key string) (dir string, found bool, err error)
	// LocateGroup finds an album's ID.
	LocateGroup(ctx context.Context, key string) (id string, found bool, err error)
	// Members are the directories of the memories in an album.
	Members(ctx context.Context, group string) (dirs []string, err error)
}

// Outcome of a resolution.
type Outcome int

const (
	// Unknown: no memory has this slug (a miss).
	Unknown Outcome = iota
	// Mistyped: no memory has this slug, and its check character is wrong
	// (a miss; the page says "looks mistyped").
	Mistyped
	// Gone: the memory exists but is removed, or in a state this server
	// doesn't know (fail closed, sidecar-schema §1.4).
	Gone
	// Broken: the sidecar couldn't be read. Fail closed: no bytes.
	Broken
	// Allow: active; bytes may be served.
	Allow
)

// Miss reports whether the outcome counts against the slug-miss rate limit.
func (o Outcome) Miss() bool { return o == Unknown || o == Mistyped }

// Decision is the resolver's verdict for one request.
type Decision struct {
	Outcome Outcome
	Key     string          // the 21-symbol key that was looked up
	Memory  *sidecar.Memory // set for Gone and Allow of a memory
	Group   *sidecar.Group  // set for Gone and Allow of an album
	Err     error           // set for Broken
}

// Notice is the link state's own text about a removal, "" if it has none.
func (d Decision) Notice() string {
	switch {
	case d.Memory != nil:
		return d.Memory.LinkState.NoticeText
	case d.Group != nil:
		return d.Group.LinkState.NoticeText
	}
	return ""
}

// Resolver resolves slug keys against the data root.
type Resolver struct {
	Root    *dataroot.Root
	Locator Locator
}

// Resolve looks up a well-formed 21-symbol key. The check character is not
// needed for the lookup (ADR 0003); it only picks Mistyped over Unknown.
func (res *Resolver) Resolve(ctx context.Context, key string) Decision {
	miss := Decision{Outcome: Unknown, Key: key}
	if !slug.CheckOK(key) {
		miss.Outcome = Mistyped
	}
	dir, found, err := res.Locator.Locate(ctx, key)
	if err != nil {
		return Decision{Outcome: Broken, Key: key, Err: err}
	}
	if !found {
		return miss
	}
	m, err := sidecar.Read(res.Root, dir)
	if errors.Is(err, os.ErrNotExist) {
		return miss // stale hint, or an interrupted ingest: not a memory
	}
	if err != nil {
		return Decision{Outcome: Broken, Key: key, Err: err}
	}
	if slug.Key(m.Slug) != key {
		return miss // the hint is stale (e.g. a re-minted slug)
	}
	if !m.LinkState.Playable() {
		return Decision{Outcome: Gone, Key: key, Memory: m}
	}
	return Decision{Outcome: Allow, Key: key, Memory: m}
}

// ResolveGroup looks up an album's key by the same rules (api.md §4.10).
func (res *Resolver) ResolveGroup(ctx context.Context, key string) Decision {
	miss := Decision{Outcome: Unknown, Key: key}
	if !slug.CheckOK(key) {
		miss.Outcome = Mistyped
	}
	id, found, err := res.Locator.LocateGroup(ctx, key)
	if err != nil {
		return Decision{Outcome: Broken, Key: key, Err: err}
	}
	if !found {
		return miss
	}
	g, err := sidecar.ReadGroup(res.Root, id)
	if errors.Is(err, os.ErrNotExist) {
		return miss
	}
	if err != nil {
		return Decision{Outcome: Broken, Key: key, Err: err}
	}
	if slug.Key(g.Slug) != key {
		return miss
	}
	if !g.LinkState.Playable() {
		return Decision{Outcome: Gone, Key: key, Group: g}
	}
	return Decision{Outcome: Allow, Key: key, Group: g}
}

// AllowedGroup is proof that the resolver allowed a request for an album.
type AllowedGroup struct {
	g   *sidecar.Group
	res *Resolver
}

// Group returns the allowed album's sidecar, as read for this request.
func (a AllowedGroup) Group() *sidecar.Group { return a.g }

// Members returns the album's memories in display order: those whose own
// sidecar, read now, says that they are in it and active. A removed one is
// left out without a trace (ADR 0007), and so is one that can't be read:
// what can't be read may be removed. unreadable counts those, for the log.
func (a AllowedGroup) Members(ctx context.Context) (mems []*sidecar.Memory, unreadable int, err error) {
	dirs, err := a.res.Locator.Members(ctx, a.g.ID)
	if err != nil {
		return nil, 0, err
	}
	byID := map[string]*sidecar.Memory{}
	for _, dir := range dirs {
		m, err := sidecar.Read(a.res.Root, dir)
		if err != nil {
			if !errors.Is(err, os.ErrNotExist) {
				unreadable++
			}
			continue
		}
		if m.InGroup(a.g.ID) && m.LinkState.Playable() {
			byID[m.ID] = m
			mems = append(mems, m)
		}
	}
	for i, id := range a.g.DisplayOrder(mems) {
		mems[i] = byID[id]
	}
	return mems, unreadable, nil
}

// Allowed is proof that the resolver allowed a request. Only this package can
// make one, so a byte-serving handler can't be reached without the check.
type Allowed struct {
	m    *sidecar.Memory
	root *dataroot.Root
}

// Memory returns the allowed memory's sidecar, as read for this request.
func (a Allowed) Memory() *sidecar.Memory { return a.m }

var originalName = regexp.MustCompile(`^original\.[a-z0-9]{1,8}$`)

// OriginalPath returns the host path of the original. It checks again what
// the sidecar's validation promised, so no byte route can be pointed outside
// the memory's own directory under media/: a clean relative path, below
// media/, named original.<ext>, in a directory named by the memory's ID.
func (a Allowed) OriginalPath() (string, error) {
	p := a.m.OriginalFile
	if err := dataroot.CheckRel(p); err != nil ||
		!strings.HasPrefix(p, dataroot.MediaDir+"/") ||
		!originalName.MatchString(path.Base(p)) ||
		a.m.ID == "" || path.Base(path.Dir(p)) != a.m.ID {
		return "", fmt.Errorf("linkstate: refusing original_file %q", p)
	}
	return a.root.Abs(p), nil
}

// PicturePath returns the host path of a still picture (poster.jpg or
// thumb.jpg, sidecar-schema §6). It is built from the memory's ID alone.
func (a Allowed) PicturePath(name string) (string, error) {
	if !ulid.Valid(a.m.ID) || (name != sidecar.PosterFile && name != sidecar.ThumbFile) {
		return "", fmt.Errorf("linkstate: refusing picture %q", name)
	}
	return a.root.Abs(path.Join(a.m.DerivedDir(), name)), nil
}

// Handler serves an allowed request.
type Handler func(w http.ResponseWriter, r *http.Request, a Allowed)

// Guard wraps h: it resolves the key keyOf(r), calls h only for Allow, and
// hands every other decision to deny.
func Guard(res *Resolver, keyOf func(*http.Request) string, deny func(http.ResponseWriter, *http.Request, Decision), h Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		d := res.Resolve(r.Context(), keyOf(r))
		if d.Outcome != Allow {
			deny(w, r, d)
			return
		}
		h(w, r, Allowed{m: d.Memory, root: res.Root})
	})
}

// GuardGroup is Guard for an album's page.
func GuardGroup(res *Resolver, keyOf func(*http.Request) string, deny func(http.ResponseWriter, *http.Request, Decision), h func(http.ResponseWriter, *http.Request, AllowedGroup)) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		d := res.ResolveGroup(r.Context(), keyOf(r))
		if d.Outcome != Allow {
			deny(w, r, d)
			return
		}
		h(w, r, AllowedGroup{g: d.Group, res: res})
	})
}
