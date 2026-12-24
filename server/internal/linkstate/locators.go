package linkstate

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/V1ct0reo/qmember/server/internal/dataroot"
	"github.com/V1ct0reo/qmember/server/internal/index"
	"github.com/V1ct0reo/qmember/server/internal/sidecar"
	"github.com/V1ct0reo/qmember/server/internal/slug"
)

// IndexLocator locates memories through the SQLite index (read-only in the
// viewer, ADR 0009).
type IndexLocator struct{ Index *index.Index }

// Locate implements Locator.
func (l IndexLocator) Locate(ctx context.Context, key string) (string, bool, error) {
	return l.Index.LookupKey(ctx, key)
}

// LocateGroup implements Locator.
func (l IndexLocator) LocateGroup(ctx context.Context, key string) (string, bool, error) {
	return l.Index.GroupByKey(ctx, key)
}

// Members implements Locator.
func (l IndexLocator) Members(ctx context.Context, group string) ([]string, error) {
	return l.Index.MemberDirs(ctx, group)
}

// ScanLocator locates memories through a slug map built from the sidecars.
// It is what `serve --viewer-only` uses (no database at all) and the
// fallback when the index can't be opened. On a miss it rescans the tree, at
// most once per MinRescan, so memories ingested after start are found.
type ScanLocator struct {
	Root      *dataroot.Root
	MinRescan time.Duration
	Log       *slog.Logger

	mu       sync.Mutex
	byKey    map[string]string // memories: slug key → directory
	groups   map[string]string // albums: slug key → ID
	lastScan time.Time
}

// NewScanLocator builds the slug map now.
func NewScanLocator(r *dataroot.Root) (*ScanLocator, error) {
	l := &ScanLocator{Root: r, MinRescan: 5 * time.Second}
	l.mu.Lock()
	defer l.mu.Unlock()
	if err := l.scanLocked(); err != nil {
		return nil, err
	}
	return l, nil
}

// Len returns the number of memories in the map.
func (l *ScanLocator) Len() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.byKey)
}

func (l *ScanLocator) scanLocked() error {
	mems, problems, err := sidecar.Scan(l.Root)
	if err != nil {
		return err
	}
	m := make(map[string]string, len(mems))
	for _, mem := range mems {
		m[slug.Key(mem.Slug)] = mem.Dir()
	}
	if l.Log != nil {
		for _, p := range problems {
			l.Log.Warn("sidecar scan", "problem", p.Kind, "dir", p.Dir)
		}
	}
	groups, gproblems, err := sidecar.ScanGroups(l.Root)
	if err != nil {
		return err
	}
	g := make(map[string]string, len(groups))
	for _, gr := range groups {
		g[slug.Key(gr.Slug)] = gr.ID
	}
	if l.Log != nil {
		for _, p := range gproblems {
			l.Log.Warn("sidecar scan", "problem", p.Kind, "dir", p.Dir)
		}
	}
	l.byKey, l.groups = m, g
	l.lastScan = time.Now()
	return nil
}

// Locate implements Locator.
func (l *ScanLocator) Locate(_ context.Context, key string) (string, bool, error) {
	return l.find(key, func() map[string]string { return l.byKey })
}

// LocateGroup implements Locator.
func (l *ScanLocator) LocateGroup(_ context.Context, key string) (string, bool, error) {
	return l.find(key, func() map[string]string { return l.groups })
}

// find looks key up in the map in returns, and once more after a rescan.
func (l *ScanLocator) find(key string, in func() map[string]string) (string, bool, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if v, ok := in()[key]; ok {
		return v, true, nil
	}
	if time.Since(l.lastScan) < l.MinRescan {
		return "", false, nil
	}
	if err := l.scanLocked(); err != nil {
		return "", false, err
	}
	v, ok := in()[key]
	return v, ok, nil
}

// Members implements Locator. It reads the tree on every call: an album's
// page shows what is in it now, and nothing tells this locator when a
// memory was added. Only somebody who holds an album's code gets here.
func (l *ScanLocator) Members(_ context.Context, group string) ([]string, error) {
	mems, _, err := sidecar.Scan(l.Root)
	if err != nil {
		return nil, err
	}
	var dirs []string
	for _, m := range mems {
		if m.InGroup(group) {
			dirs = append(dirs, m.Dir())
		}
	}
	return dirs, nil
}

// Chain asks each locator in turn and returns the first hit. An error from
// one locator is logged and the next one is asked, so a broken index falls
// back to the sidecars.
type Chain struct {
	Locators []Locator
	Log      *slog.Logger
}

// Locate implements Locator.
func (c Chain) Locate(ctx context.Context, key string) (string, bool, error) {
	return c.first(func(l Locator) (string, bool, error) { return l.Locate(ctx, key) })
}

// LocateGroup implements Locator.
func (c Chain) LocateGroup(ctx context.Context, key string) (string, bool, error) {
	return c.first(func(l Locator) (string, bool, error) { return l.LocateGroup(ctx, key) })
}

// Members implements Locator: the answer of the first locator that has one.
func (c Chain) Members(ctx context.Context, group string) (dirs []string, err error) {
	for _, l := range c.Locators {
		if dirs, err = l.Members(ctx, group); err == nil {
			return dirs, nil
		}
		c.failed(err)
	}
	return nil, err
}

func (c Chain) failed(err error) {
	if c.Log != nil {
		c.Log.Warn("locator failed; trying the next", "err", err)
	}
}

func (c Chain) first(ask func(Locator) (string, bool, error)) (string, bool, error) {
	var lastErr error
	failed := 0
	for _, l := range c.Locators {
		v, found, err := ask(l)
		if err != nil {
			lastErr = err
			failed++
			c.failed(err)
			continue
		}
		if found {
			return v, true, nil
		}
	}
	if failed > 0 && failed == len(c.Locators) {
		return "", false, lastErr // nobody could answer: fail closed
	}
	return "", false, nil
}
