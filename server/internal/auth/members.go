package auth

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"time"

	"github.com/V1ct0reo/qmember/server/internal/ulid"
)

// Members (ADR 0023 §3, api.md §3.8). A member is a person; every device
// belongs to one. The owner is the member with the handle "owner".
const (
	OwnerHandle = "owner"
	RoleOwner   = "owner"
	RoleMember  = "member"
	// MaxDisplayNameLen is the longest display name, in characters.
	MaxDisplayNameLen = 64
)

var (
	// ErrInvalidHandle: not [a-z][a-z0-9-]{0,31}.
	ErrInvalidHandle = errors.New("auth: a handle is a lowercase letter followed by up to 31 lowercase letters, digits or hyphens")
	// ErrHandleTaken: a member with this handle exists, or existed (handles
	// are never reused).
	ErrHandleTaken = errors.New("auth: this handle is taken (handles are never reused)")
	// ErrUnknownMember: no active member has this handle.
	ErrUnknownMember = errors.New("auth: no active member has this handle")
	// ErrOwnerMember: the owner can't be revoked.
	ErrOwnerMember = errors.New("auth: the owner can't be revoked")
)

var handleRe = regexp.MustCompile(`^[a-z][a-z0-9-]{0,31}$`)

// ValidHandle reports whether h is a well-formed handle.
func ValidHandle(h string) bool { return handleRe.MatchString(h) }

// Member is a person (api.md §3.8).
type Member struct {
	Handle      string
	DisplayName string
	Role        string
	CreatedAt   time.Time
	RevokedAt   *time.Time
}

// Revoked reports whether the member was revoked.
func (m Member) Revoked() bool { return m.RevokedAt != nil }

// IsOwner reports whether the member is the archive's owner.
func (m Member) IsOwner() bool { return m.Role == RoleOwner }

const memberColumns = `m.handle, m.display_name, m.role, m.created_at, m.revoked_at`

type memberCols struct {
	m       Member
	created int64
	revoked sql.NullInt64
}

func (c *memberCols) dest() []any {
	return []any{&c.m.Handle, &c.m.DisplayName, &c.m.Role, &c.created, &c.revoked}
}

func (c *memberCols) member() Member {
	m := c.m
	m.CreatedAt = fromUnix(c.created)
	if c.revoked.Valid {
		t := fromUnix(c.revoked.Int64)
		m.RevokedAt = &t
	}
	return m
}

type querier interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// activeMember returns ErrUnknownMember unless handle names an unrevoked
// member.
func activeMember(ctx context.Context, q querier, handle string) error {
	var one int
	err := q.QueryRowContext(ctx, `SELECT 1 FROM members WHERE handle = ? AND revoked_at IS NULL`, handle).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrUnknownMember
	}
	return err
}

// CreateMember adds a member with the role "member". The display name must
// already be clean (1 to MaxDisplayNameLen characters); the caller checks it.
func (s *Store) CreateMember(ctx context.Context, handle, displayName string, now time.Time) (Member, error) {
	if !ValidHandle(handle) {
		return Member{}, ErrInvalidHandle
	}
	if displayName == "" {
		return Member{}, errors.New("auth: a member needs a display name")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Member{}, err
	}
	defer tx.Rollback()
	var one int
	err = tx.QueryRowContext(ctx, `SELECT 1 FROM members WHERE handle = ?`, handle).Scan(&one)
	if err == nil {
		return Member{}, ErrHandleTaken
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return Member{}, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO members (handle, display_name, role, created_at) VALUES (?, ?, ?, ?)`,
		handle, displayName, RoleMember, unix(now)); err != nil {
		return Member{}, err
	}
	if err := tx.Commit(); err != nil {
		return Member{}, err
	}
	return Member{Handle: handle, DisplayName: displayName, Role: RoleMember, CreatedAt: fromUnix(unix(now))}, nil
}

// Members lists every member, revoked ones included, in the order they were
// created (the owner first).
func (s *Store) Members(ctx context.Context) ([]Member, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+memberColumns+` FROM members m ORDER BY m.rowid`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Member
	for rows.Next() {
		var c memberCols
		if err := rows.Scan(c.dest()...); err != nil {
			return nil, err
		}
		out = append(out, c.member())
	}
	return out, rows.Err()
}

// Member returns the member with this handle, revoked or not.
func (s *Store) Member(ctx context.Context, handle string) (Member, bool, error) {
	var c memberCols
	err := s.db.QueryRowContext(ctx, `SELECT `+memberColumns+` FROM members m WHERE m.handle = ?`, handle).Scan(c.dest()...)
	if errors.Is(err, sql.ErrNoRows) {
		return Member{}, false, nil
	}
	if err != nil {
		return Member{}, false, err
	}
	return c.member(), true, nil
}

// RenameMember changes a member's display name (already clean). found is
// false for an unknown handle.
func (s *Store) RenameMember(ctx context.Context, handle, displayName string) (found bool, err error) {
	if displayName == "" {
		return false, errors.New("auth: a member needs a display name")
	}
	res, err := s.db.ExecContext(ctx, `UPDATE members SET display_name = ? WHERE handle = ?`, displayName, handle)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// RevokeMember revokes a member, in one transaction: the member, every one
// of their devices, their open invites, and the pairing code if it is
// theirs. Their devices get 401 from the next request on (Authenticate also
// checks the member). The handle stays taken. found is false for an unknown
// handle; revoking twice keeps the first time. The owner can't be revoked.
func (s *Store) RevokeMember(ctx context.Context, handle string, now time.Time) (found bool, err error) {
	if handle == OwnerHandle {
		return true, ErrOwnerMember
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	var role string
	err = tx.QueryRowContext(ctx, `SELECT role FROM members WHERE handle = ?`, handle).Scan(&role)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if role == RoleOwner {
		return true, ErrOwnerMember
	}
	n := unix(now)
	for _, q := range []string{
		`UPDATE members SET revoked_at = ? WHERE handle = ? AND revoked_at IS NULL`,
		`UPDATE devices SET revoked_at = ? WHERE member = ? AND revoked_at IS NULL`,
		`UPDATE invites SET revoked_at = ? WHERE member = ? AND revoked_at IS NULL AND used_at IS NULL`,
	} {
		if _, err := tx.ExecContext(ctx, q, n, handle); err != nil {
			return false, fmt.Errorf("auth: revoking member %s: %w", handle, err)
		}
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM pairing_code WHERE member = ?`, handle); err != nil {
		return false, err
	}
	return true, tx.Commit()
}

// ---- invites ----

// Invite rules (ADR 0023 §2, api.md §3.11).
const (
	InviteDefaultDays = 7
	InviteMaxDays     = 30
)

// ErrInviteInvalid is the one answer for a wrong, malformed, expired, used
// or revoked invite and for one whose member was revoked (api.md §3.2).
var ErrInviteInvalid = errors.New("auth: invite invalid")

// Invite is an invite as the admin page lists it. The token is never kept.
type Invite struct {
	ID        string
	Member    string
	CreatedAt time.Time
	ExpiresAt time.Time
	UsedAt    *time.Time
	RevokedAt *time.Time
}

// MintInvite creates an invite for an active member, valid for days days
// (1 to InviteMaxDays). It returns the token, shown once; only its hash is
// stored.
func (s *Store) MintInvite(ctx context.Context, member string, days int, now time.Time) (string, Invite, error) {
	if days < 1 || days > InviteMaxDays {
		return "", Invite{}, fmt.Errorf("auth: an invite is valid for 1 to %d days", InviteMaxDays)
	}
	token, err := NewInviteToken()
	if err != nil {
		return "", Invite{}, err
	}
	id, err := ulid.New(now, nil)
	if err != nil {
		return "", Invite{}, err
	}
	expires := now.Add(time.Duration(days) * 24 * time.Hour)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", Invite{}, err
	}
	defer tx.Rollback()
	if err := activeMember(ctx, tx, member); err != nil {
		return "", Invite{}, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO invites (id, token_sha256, member, created_at, expires_at) VALUES (?, ?, ?, ?, ?)`,
		id, hashHex(token), member, unix(now), unix(expires)); err != nil {
		return "", Invite{}, err
	}
	if err := tx.Commit(); err != nil {
		return "", Invite{}, err
	}
	return token, Invite{ID: id, Member: member, CreatedAt: fromUnix(unix(now)), ExpiresAt: fromUnix(unix(expires))}, nil
}

// OpenInvites lists the invites that still work at now, oldest first.
func (s *Store) OpenInvites(ctx context.Context, now time.Time) ([]Invite, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT i.id, i.member, i.created_at, i.expires_at
		FROM invites i JOIN members m ON m.handle = i.member
		WHERE i.used_at IS NULL AND i.revoked_at IS NULL AND i.expires_at > ? AND m.revoked_at IS NULL
		ORDER BY i.created_at, i.id`, unix(now))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Invite
	for rows.Next() {
		var inv Invite
		var created, expires int64
		if err := rows.Scan(&inv.ID, &inv.Member, &created, &expires); err != nil {
			return nil, err
		}
		inv.CreatedAt, inv.ExpiresAt = fromUnix(created), fromUnix(expires)
		out = append(out, inv)
	}
	return out, rows.Err()
}

// RevokeInvite revokes an open invite. found is false for an unknown ID;
// revoking a used or revoked invite changes nothing.
func (s *Store) RevokeInvite(ctx context.Context, id string, now time.Time) (found bool, err error) {
	res, err := s.db.ExecContext(ctx, `UPDATE invites SET revoked_at = ? WHERE id = ? AND revoked_at IS NULL AND used_at IS NULL`, unix(now), id)
	if err != nil {
		return false, err
	}
	if n, _ := res.RowsAffected(); n > 0 {
		return true, nil
	}
	var one int
	err = s.db.QueryRowContext(ctx, `SELECT 1 FROM invites WHERE id = ?`, id).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

// openInvite finds the open invite for token inside q and the member it is
// for. Every reason it doesn't work is ErrInviteInvalid.
func openInvite(ctx context.Context, q querier, token string, now time.Time) (Invite, Member, error) {
	if !WellFormedInvite(token) {
		return Invite{}, Member{}, ErrInviteInvalid
	}
	h := hashHex(token)
	var inv Invite
	var created, expires int64
	var used, revoked sql.NullInt64
	var c memberCols
	err := q.QueryRowContext(ctx, `SELECT i.id, i.member, i.created_at, i.expires_at, i.used_at, i.revoked_at, `+memberColumns+`
		FROM invites i JOIN members m ON m.handle = i.member WHERE i.token_sha256 = ?`, h).
		Scan(append([]any{&inv.ID, &inv.Member, &created, &expires, &used, &revoked}, c.dest()...)...)
	if errors.Is(err, sql.ErrNoRows) {
		return Invite{}, Member{}, ErrInviteInvalid
	}
	if err != nil {
		return Invite{}, Member{}, err
	}
	m := c.member()
	if used.Valid || revoked.Valid || unix(now) >= expires || m.Revoked() {
		return Invite{}, Member{}, ErrInviteInvalid
	}
	inv.CreatedAt, inv.ExpiresAt = fromUnix(created), fromUnix(expires)
	return inv, m, nil
}

// LookupInvite returns the open invite for token and its member, for the
// landing page; it does not use the invite up. Every reason it doesn't work
// is ErrInviteInvalid.
func (s *Store) LookupInvite(ctx context.Context, token string, now time.Time) (Invite, Member, error) {
	return openInvite(ctx, s.db, token, now)
}

// RedeemInvite pairs a new device with an invite (api.md §3.2): checking
// the invite, using it up and creating the device of its member happen in
// one write transaction, so two requests can never both redeem one invite.
// Every failure of the invite itself is ErrInviteInvalid.
func (s *Store) RedeemInvite(ctx context.Context, token, deviceName, userAgent string, now time.Time) (string, Device, Member, error) {
	if !WellFormedInvite(token) {
		return "", Device{}, Member{}, ErrInviteInvalid
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", Device{}, Member{}, err
	}
	defer tx.Rollback()
	inv, m, err := openInvite(ctx, tx, token, now)
	if err != nil {
		return "", Device{}, Member{}, err
	}
	devToken, d, err := insertDevice(ctx, tx, m.Handle, deviceName, userAgent, now)
	if err != nil {
		return "", Device{}, Member{}, err
	}
	res, err := tx.ExecContext(ctx, `UPDATE invites SET used_at = ?, used_by_device = ? WHERE id = ? AND used_at IS NULL AND revoked_at IS NULL`,
		unix(now), d.ID, inv.ID)
	if err != nil {
		return "", Device{}, Member{}, err
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		// Unreachable with one writer, kept as the guard of single use.
		return "", Device{}, Member{}, ErrInviteInvalid
	}
	if err := tx.Commit(); err != nil {
		return "", Device{}, Member{}, err
	}
	return devToken, d, m, nil
}
