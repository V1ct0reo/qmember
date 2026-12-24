// Package index is the SQLite database of the data root (ADR 0005). Its
// memories table is a cache of the sidecars that `qmember reindex` rebuilds
// from them alone; it also writes INDEX.csv (sidecar-schema §7). The same
// file holds the auth tables (migrations/0002_auth.sql and the members and
// invites of 0003_members.sql, package auth), which are not rebuildable:
// reindex never touches them.
package index

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"sort"
	"strconv"
	"strings"

	_ "modernc.org/sqlite" // pure-Go SQLite driver, CGO_ENABLED=0

	"github.com/V1ct0reo/qmember/server/internal/dataroot"
	"github.com/V1ct0reo/qmember/server/internal/sidecar"
	"github.com/V1ct0reo/qmember/server/internal/slug"
	"github.com/V1ct0reo/qmember/server/migrations"
)

// ErrNewerSchema means the database was written by a newer qmember. Run
// `qmember reindex` to rebuild it for this version.
var ErrNewerSchema = errors.New("index: the database schema is newer than this binary")

// ErrNotMigrated means a read-only open found a database that is missing or
// not at this binary's schema version.
var ErrNotMigrated = errors.New("index: database missing or not at this version's schema")

// Index is an open SQLite index.
type Index struct {
	db *sql.DB
}

func dsn(path string, params ...string) string {
	return "file:" + (&url.URL{Path: path}).EscapedPath() + "?" + strings.Join(params, "&")
}

// Open opens the index read-write, creating and migrating it as needed
// (WAL, synchronous=FULL, one writer).
func Open(ctx context.Context, r *dataroot.Root) (*Index, error) {
	if err := dataroot.MkdirAllSynced(r.Abs(dataroot.DBDir)); err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", dsn(r.Abs(dataroot.DBFile),
		"_pragma=busy_timeout(10000)",
		"_pragma=journal_mode(WAL)",
		"_pragma=synchronous(FULL)",
		"_pragma=foreign_keys(1)",
		"_txlock=immediate"))
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1) // one writer
	ix := &Index{db: db}
	if err := ix.migrate(ctx); err != nil {
		db.Close()
		return nil, err
	}
	return ix, nil
}

// OpenReadOnly opens an existing, current index read-only, as the viewer
// plane does (ADR 0009). It never creates or migrates anything.
func OpenReadOnly(ctx context.Context, r *dataroot.Root) (*Index, error) {
	db, err := sql.Open("sqlite", dsn(r.Abs(dataroot.DBFile), "mode=ro", "_pragma=busy_timeout(10000)"))
	if err != nil {
		return nil, err
	}
	v, err := userVersion(ctx, db)
	if err == nil && v != Latest() {
		err = fmt.Errorf("%w (found %d, want %d)", ErrNotMigrated, v, Latest())
	}
	if err == nil {
		// The table must actually be readable (not just the header).
		_, err = db.ExecContext(ctx, "SELECT 1 FROM memories LIMIT 1")
	}
	if err != nil {
		db.Close()
		return nil, err
	}
	return &Index{db: db}, nil
}

// Close closes the database.
func (ix *Index) Close() error { return ix.db.Close() }

// DB returns the underlying database, for the tables other packages own (the
// auth tables of package auth). It has one connection: a caller must not
// start a query while it holds a transaction open.
func (ix *Index) DB() *sql.DB { return ix.db }

type migration struct {
	version int
	name    string
	sql     string
}

func loadMigrations() ([]migration, error) {
	entries, err := fs.ReadDir(migrations.FS, ".")
	if err != nil {
		return nil, err
	}
	var out []migration
	for _, e := range entries {
		name := e.Name()
		if !strings.HasSuffix(name, ".sql") {
			continue
		}
		n, err := strconv.Atoi(strings.SplitN(name, "_", 2)[0])
		if err != nil || n < 1 {
			return nil, fmt.Errorf("index: migration %s has no NNNN_ prefix", name)
		}
		b, err := fs.ReadFile(migrations.FS, name)
		if err != nil {
			return nil, err
		}
		out = append(out, migration{version: n, name: name, sql: string(b)})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].version < out[j].version })
	for i, m := range out {
		if m.version != i+1 {
			return nil, fmt.Errorf("index: migrations must be numbered 1..N without gaps; %s is #%d", m.name, i+1)
		}
	}
	return out, nil
}

// Latest is the schema version this binary migrates to.
func Latest() int {
	ms, err := loadMigrations()
	if err != nil {
		return -1
	}
	return len(ms)
}

func userVersion(ctx context.Context, db *sql.DB) (int, error) {
	var v int
	err := db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&v)
	return v, err
}

// migrate applies the missing migrations, each in its own transaction with
// its user_version bump (ADR 0012). A newer database is refused.
func (ix *Index) migrate(ctx context.Context) error {
	ms, err := loadMigrations()
	if err != nil {
		return err
	}
	cur, err := userVersion(ctx, ix.db)
	if err != nil {
		return fmt.Errorf("index: reading user_version: %w", err)
	}
	if cur > len(ms) {
		return fmt.Errorf("%w (database %d, binary %d)", ErrNewerSchema, cur, len(ms))
	}
	for _, m := range ms[cur:] {
		tx, err := ix.db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, m.sql); err != nil {
			tx.Rollback()
			return fmt.Errorf("index: migration %s: %w", m.name, err)
		}
		if _, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", m.version)); err != nil {
			tx.Rollback()
			return fmt.Errorf("index: migration %s: %w", m.name, err)
		}
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("index: migration %s: %w", m.name, err)
		}
	}
	return nil
}

// Version returns the database's user_version.
func (ix *Index) Version(ctx context.Context) (int, error) { return userVersion(ctx, ix.db) }

type execer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

func upsert(ctx context.Context, e execer, m *sidecar.Memory) error {
	b, err := sidecar.Encode(m)
	if err != nil {
		return err
	}
	var recordedAt any
	if m.RecordedAt != nil {
		recordedAt = *m.RecordedAt
	}
	_, err = e.ExecContext(ctx, `INSERT INTO memories
		(id, slug, slug_key, sha256, dir, kind, recorded_at, recorded_at_precision, title, link_state, sidecar)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (id) DO UPDATE SET
		  slug = excluded.slug, slug_key = excluded.slug_key, sha256 = excluded.sha256, dir = excluded.dir,
		  kind = excluded.kind, recorded_at = excluded.recorded_at,
		  recorded_at_precision = excluded.recorded_at_precision, title = excluded.title,
		  link_state = excluded.link_state, sidecar = excluded.sidecar`,
		m.ID, m.Slug, slug.Key(m.Slug), m.SHA256, m.Dir(), m.Kind, recordedAt,
		m.RecordedAtPrecision, m.Title, m.LinkState.State, string(b))
	if err != nil {
		return fmt.Errorf("index: upserting %s: %w", m.ID, err)
	}
	return nil
}

// Upsert stores or refreshes one memory's row from its sidecar.
func (ix *Index) Upsert(ctx context.Context, m *sidecar.Memory) error {
	return upsert(ctx, ix.db, m)
}

// Refresh is Upsert only when the row differs from the sidecar (or is
// missing). It reports whether it wrote.
func (ix *Index) Refresh(ctx context.Context, m *sidecar.Memory) (bool, error) {
	b, err := sidecar.Encode(m)
	if err != nil {
		return false, err
	}
	var cached string
	err = ix.db.QueryRowContext(ctx, "SELECT sidecar FROM memories WHERE id = ?", m.ID).Scan(&cached)
	if err == nil && cached == string(b) {
		return false, nil
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return false, err
	}
	return true, ix.Upsert(ctx, m)
}

// Rebuild replaces every memory row with the given sidecars in one
// transaction, leaving the group rows alone. Two sidecars with the same
// slug are an error.
func (ix *Index) Rebuild(ctx context.Context, mems []*sidecar.Memory) error {
	return ix.rebuild(ctx, mems, nil, nil, false)
}

// RebuildAll replaces every memory, group and print row with the given
// sidecars in one transaction (`qmember reindex`). Memory and group slugs
// share one namespace: two sidecars of either kind with the same slug are
// an error.
func (ix *Index) RebuildAll(ctx context.Context, mems []*sidecar.Memory, groups []*sidecar.Group, prints []*sidecar.Print) error {
	return ix.rebuild(ctx, mems, groups, prints, true)
}

func (ix *Index) rebuild(ctx context.Context, mems []*sidecar.Memory, groups []*sidecar.Group, prints []*sidecar.Print, all bool) error {
	seen := map[string]string{}
	claim := func(s, id, what string) error {
		k := slug.Key(s)
		if other, dup := seen[k]; dup {
			return fmt.Errorf("index: %s and %s carry the same slug; fix one sidecar by hand", other, id)
		}
		seen[k] = what + " " + id
		return nil
	}
	for _, m := range mems {
		if err := claim(m.Slug, m.ID, "memory"); err != nil {
			return err
		}
	}
	for _, g := range groups {
		if err := claim(g.Slug, g.ID, "group"); err != nil {
			return err
		}
	}
	tx, err := ix.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, "DELETE FROM memories"); err != nil {
		return err
	}
	for _, m := range mems {
		if err := upsert(ctx, tx, m); err != nil {
			return err
		}
	}
	if all {
		if _, err := tx.ExecContext(ctx, "DELETE FROM group_index"); err != nil {
			return err
		}
		for _, g := range groups {
			if err := upsertGroup(ctx, tx, g); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM print_index"); err != nil {
			return err
		}
		for _, p := range prints {
			if err := upsertPrint(ctx, tx, p); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}

func upsertGroup(ctx context.Context, e execer, g *sidecar.Group) error {
	b, err := sidecar.EncodeGroup(g)
	if err != nil {
		return err
	}
	_, err = e.ExecContext(ctx, `INSERT INTO group_index (id, slug, slug_key, sidecar) VALUES (?, ?, ?, ?)
		ON CONFLICT (id) DO UPDATE SET slug = excluded.slug, slug_key = excluded.slug_key, sidecar = excluded.sidecar`,
		g.ID, g.Slug, slug.Key(g.Slug), string(b))
	if err != nil {
		return fmt.Errorf("index: upserting group %s: %w", g.ID, err)
	}
	return nil
}

// UpsertGroup stores or refreshes one group's row from its sidecar.
func (ix *Index) UpsertGroup(ctx context.Context, g *sidecar.Group) error {
	return upsertGroup(ctx, ix.db, g)
}

func upsertPrint(ctx context.Context, e execer, p *sidecar.Print) error {
	b, err := sidecar.EncodePrint(p)
	if err != nil {
		return err
	}
	_, err = e.ExecContext(ctx, `INSERT INTO print_index (id, sidecar) VALUES (?, ?)
		ON CONFLICT (id) DO UPDATE SET sidecar = excluded.sidecar`, p.ID, string(b))
	if err != nil {
		return fmt.Errorf("index: upserting print %s: %w", p.ID, err)
	}
	return nil
}

// UpsertPrint stores or refreshes one print's row from its print.json.
func (ix *Index) UpsertPrint(ctx context.Context, p *sidecar.Print) error {
	return upsertPrint(ctx, ix.db, p)
}

// Prints returns every print (cached print.json files), newest first.
func (ix *Index) Prints(ctx context.Context) ([]*sidecar.Print, error) {
	rows, err := ix.db.QueryContext(ctx, "SELECT id, sidecar FROM print_index ORDER BY id DESC")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*sidecar.Print
	for rows.Next() {
		var id, js string
		if err := rows.Scan(&id, &js); err != nil {
			return nil, err
		}
		p, err := sidecar.DecodePrint([]byte(js))
		if err != nil {
			return nil, fmt.Errorf("index: cached print %s: %w", id, err)
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// Groups returns every group (cached sidecars), ordered by id.
func (ix *Index) Groups(ctx context.Context) ([]*sidecar.Group, error) {
	rows, err := ix.db.QueryContext(ctx, "SELECT id, sidecar FROM group_index ORDER BY id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*sidecar.Group
	for rows.Next() {
		var id, js string
		if err := rows.Scan(&id, &js); err != nil {
			return nil, err
		}
		g, err := sidecar.DecodeGroup([]byte(js))
		if err != nil {
			return nil, fmt.Errorf("index: cached group sidecar of %s: %w", id, err)
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

// MemoryDir returns the directory (relative) of the memory with this ID.
func (ix *Index) MemoryDir(ctx context.Context, id string) (dir string, found bool, err error) {
	err = ix.db.QueryRowContext(ctx, "SELECT dir FROM memories WHERE id = ?", id).Scan(&dir)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return dir, true, nil
}

// LookupKey returns the directory (relative) of the memory whose slug has the
// given 21-symbol key.
func (ix *Index) LookupKey(ctx context.Context, key string) (dir string, found bool, err error) {
	err = ix.db.QueryRowContext(ctx, "SELECT dir FROM memories WHERE slug_key = ?", key).Scan(&dir)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return dir, true, nil
}

// GroupByKey returns the ID of the group whose slug has the given 21-symbol
// key.
func (ix *Index) GroupByKey(ctx context.Context, key string) (id string, found bool, err error) {
	err = ix.db.QueryRowContext(ctx, "SELECT id FROM group_index WHERE slug_key = ?", key).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	return id, err == nil, err
}

// MemberDirs returns the directories (relative) of the memories whose groups
// hold this group.
func (ix *Index) MemberDirs(ctx context.Context, group string) ([]string, error) {
	rows, err := ix.db.QueryContext(ctx, `SELECT dir FROM memories
		WHERE EXISTS (SELECT 1 FROM json_each(memories.sidecar, '$.groups') WHERE json_each.value = ?)`, group)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var dir string
		if err := rows.Scan(&dir); err != nil {
			return nil, err
		}
		out = append(out, dir)
	}
	return out, rows.Err()
}

// SlugTaken reports whether any memory or group uses the slug with this key
// (they share one namespace: /c resolves both, api.md §4.4).
func (ix *Index) SlugTaken(ctx context.Context, key string) (bool, error) {
	var n int
	err := ix.db.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM memories WHERE slug_key = ?) +
		(SELECT count(*) FROM group_index WHERE slug_key = ?)`, key, key).Scan(&n)
	return n > 0, err
}

func decodeRow(id, js string) (*sidecar.Memory, error) {
	m, err := sidecar.Decode([]byte(js))
	if err != nil {
		return nil, fmt.Errorf("index: cached sidecar of %s: %w", id, err)
	}
	return m, nil
}

// BySHA256 returns the memory (the cached sidecar) with this hash, the oldest
// first if several exist.
func (ix *Index) BySHA256(ctx context.Context, sha string) (*sidecar.Memory, bool, error) {
	var id, js string
	err := ix.db.QueryRowContext(ctx, "SELECT id, sidecar FROM memories WHERE sha256 = ? ORDER BY id LIMIT 1", sha).Scan(&id, &js)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	m, err := decodeRow(id, js)
	return m, err == nil, err
}

// List returns every memory (cached sidecars), removed ones included, ordered
// by id.
func (ix *Index) List(ctx context.Context) ([]*sidecar.Memory, error) {
	rows, err := ix.db.QueryContext(ctx, "SELECT id, sidecar FROM memories ORDER BY id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*sidecar.Memory
	for rows.Next() {
		var id, js string
		if err := rows.Scan(&id, &js); err != nil {
			return nil, err
		}
		m, err := decodeRow(id, js)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}
