package auth

import (
	"context"
	"crypto/subtle"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/V1ct0reo/qmember/server/internal/ulid"
)

// Pairing code rules (ADR 0015, api.md §3.2).
const (
	PairingTTL      = 10 * time.Minute
	PairingAttempts = 5
)

var (
	// ErrPairingCodeInvalid is the one answer for a wrong, expired, used or
	// exhausted code and for "no active code" (api.md §3.2).
	ErrPairingCodeInvalid = errors.New("auth: pairing code invalid")
	// ErrMalformedCode means the input does not normalise to 8 Crockford
	// symbols. It does not count as an attempt.
	ErrMalformedCode = errors.New("auth: pairing code malformed")
)

// Store reads and writes the auth tables. It keeps no state of its own:
// every answer comes from the database, so a code minted by the CLI or a
// password set by it holds for a running server at once.
type Store struct {
	db *sql.DB
}

// NewStore returns a Store over the qmember database (index.Index.DB).
func NewStore(db *sql.DB) *Store { return &Store{db: db} }

func unix(t time.Time) int64 { return t.Unix() }

func fromUnix(s int64) time.Time { return time.Unix(s, 0) }

// ---- admin password ----

// SetPassword stores a new admin password hash (a PHC string from
// HashPassword) and ends every admin session, in one transaction.
func (s *Store) SetPassword(ctx context.Context, phc string, now time.Time) error {
	if _, err := ParamsOf(phc); err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `INSERT INTO admin_password (id, phc, set_at) VALUES (1, ?, ?)
		ON CONFLICT (id) DO UPDATE SET phc = excluded.phc, set_at = excluded.set_at`, phc, unix(now)); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM admin_sessions`); err != nil {
		return err
	}
	return tx.Commit()
}

// PasswordHash returns the stored PHC string; set is false when no admin
// password exists yet.
func (s *Store) PasswordHash(ctx context.Context) (phc string, set bool, err error) {
	err = s.db.QueryRowContext(ctx, `SELECT phc FROM admin_password WHERE id = 1`).Scan(&phc)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return phc, true, nil
}

// ---- admin sessions ----

// SessionPolicy bounds a session's life: Idle since its last request, Max
// since login.
type SessionPolicy struct {
	Idle time.Duration
	Max  time.Duration
}

// CreateSession starts a session and returns the cookie value (32 random
// bytes, base64url). Only its hash is stored. Expired sessions are swept.
func (s *Store) CreateSession(ctx context.Context, now time.Time, pol SessionPolicy) (string, error) {
	id, err := newSecret()
	if err != nil {
		return "", err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `DELETE FROM admin_sessions WHERE created_at <= ? OR last_seen_at <= ?`,
		unix(now.Add(-pol.Max)), unix(now.Add(-pol.Idle))); err != nil {
		return "", err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO admin_sessions (id_sha256, created_at, last_seen_at) VALUES (?, ?, ?)`,
		hashHex(id), unix(now), unix(now)); err != nil {
		return "", err
	}
	return id, tx.Commit()
}

// CheckSession reports whether the cookie value names a live session, and
// records the request for the idle timeout. An expired session is deleted.
func (s *Store) CheckSession(ctx context.Context, cookieValue string, now time.Time, pol SessionPolicy) (bool, error) {
	if cookieValue == "" {
		return false, nil
	}
	h := hashHex(cookieValue)
	var created, seen int64
	err := s.db.QueryRowContext(ctx, `SELECT created_at, last_seen_at FROM admin_sessions WHERE id_sha256 = ?`, h).Scan(&created, &seen)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	n := unix(now)
	if n-created >= int64(pol.Max/time.Second) || n-seen >= int64(pol.Idle/time.Second) {
		_, err := s.db.ExecContext(ctx, `DELETE FROM admin_sessions WHERE id_sha256 = ?`, h)
		return false, err
	}
	_, err = s.db.ExecContext(ctx, `UPDATE admin_sessions SET last_seen_at = ? WHERE id_sha256 = ?`, n, h)
	return err == nil, err
}

// DeleteSession ends the session with this cookie value (logout).
func (s *Store) DeleteSession(ctx context.Context, cookieValue string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM admin_sessions WHERE id_sha256 = ?`, hashHex(cookieValue))
	return err
}

// ---- pairing codes ----

// ActiveCode describes the active pairing code without revealing it.
type ActiveCode struct {
	ExpiresAt    time.Time
	AttemptsLeft int
	// Member is the handle of the member a device paired with it belongs to.
	Member string
}

// MintPairingCode creates a new pairing code for the owner (MintPairingCodeFor).
func (s *Store) MintPairingCode(ctx context.Context, now time.Time) (code string, expires time.Time, err error) {
	return s.MintPairingCodeFor(ctx, OwnerHandle, now)
}

// MintPairingCodeFor creates a new pairing code, valid for PairingTTL with
// PairingAttempts attempts, for the given member (ADR 0023 §2: the owner
// picks the member), and makes it the only active one: the old code, if
// any, stops working. It returns the 8 symbols; only their hash is stored.
// An unknown or revoked member is ErrUnknownMember.
func (s *Store) MintPairingCodeFor(ctx context.Context, member string, now time.Time) (code string, expires time.Time, err error) {
	code, err = NewPairingCode()
	if err != nil {
		return "", time.Time{}, err
	}
	expires = now.Add(PairingTTL)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", time.Time{}, err
	}
	defer tx.Rollback()
	if err := activeMember(ctx, tx, member); err != nil {
		return "", time.Time{}, err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO pairing_code (id, code_sha256, created_at, expires_at, attempts_left, member)
		VALUES (1, ?, ?, ?, ?, ?)
		ON CONFLICT (id) DO UPDATE SET code_sha256 = excluded.code_sha256, created_at = excluded.created_at,
		  expires_at = excluded.expires_at, attempts_left = excluded.attempts_left, member = excluded.member`,
		hashHex(code), unix(now), unix(expires), PairingAttempts, member)
	if err != nil {
		return "", time.Time{}, err
	}
	if err := tx.Commit(); err != nil {
		return "", time.Time{}, err
	}
	return code, fromUnix(unix(expires)), nil
}

// ActivePairingCode returns the active code's expiry and remaining attempts,
// or nil when no usable code exists.
func (s *Store) ActivePairingCode(ctx context.Context, now time.Time) (*ActiveCode, error) {
	var expires int64
	var left int
	var member string
	err := s.db.QueryRowContext(ctx, `SELECT expires_at, attempts_left, member FROM pairing_code WHERE id = 1`).Scan(&expires, &left, &member)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if unix(now) >= expires || left <= 0 {
		return nil, nil
	}
	return &ActiveCode{ExpiresAt: fromUnix(expires), AttemptsLeft: left, Member: member}, nil
}

// Pair redeems a typed pairing code for a new device (api.md §3.2). The
// input is normalised first; one that isn't 8 Crockford symbols gives
// ErrMalformedCode and costs no attempt. Every other failure is
// ErrPairingCodeInvalid. Checking, counting the attempt and consuming the
// code happen in one write transaction, so two requests can never both
// redeem one code. On success the code is gone (single use), and the token
// is returned once; only its hash is stored. The pairing request is the
// device's first request: its time and User-Agent are recorded as the
// last seen (api.md §2.1). The device belongs to the member the code was
// minted for (Device.Member).
func (s *Store) Pair(ctx context.Context, typed, deviceName, userAgent string, now time.Time) (string, Device, error) {
	code, ok := NormalisePairingCode(typed)
	if !ok {
		return "", Device{}, ErrMalformedCode
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", Device{}, err
	}
	defer tx.Rollback()
	var stored, member string
	var expires int64
	var left int
	err = tx.QueryRowContext(ctx, `SELECT code_sha256, expires_at, attempts_left, member FROM pairing_code WHERE id = 1`).Scan(&stored, &expires, &left, &member)
	if errors.Is(err, sql.ErrNoRows) {
		return "", Device{}, ErrPairingCodeInvalid
	}
	if err != nil {
		return "", Device{}, err
	}
	invalid := func(update string, args ...any) (string, Device, error) {
		if _, err := tx.ExecContext(ctx, update, args...); err != nil {
			return "", Device{}, err
		}
		if err := tx.Commit(); err != nil {
			return "", Device{}, err
		}
		return "", Device{}, ErrPairingCodeInvalid
	}
	if unix(now) >= expires || left <= 0 {
		return invalid(`DELETE FROM pairing_code WHERE id = 1`)
	}
	if subtle.ConstantTimeCompare([]byte(hashHex(code)), []byte(stored)) != 1 {
		if left-1 <= 0 {
			return invalid(`DELETE FROM pairing_code WHERE id = 1`)
		}
		return invalid(`UPDATE pairing_code SET attempts_left = ? WHERE id = 1`, left-1)
	}

	if _, err := tx.ExecContext(ctx, `DELETE FROM pairing_code WHERE id = 1`); err != nil {
		return "", Device{}, err
	}
	if err := activeMember(ctx, tx, member); errors.Is(err, ErrUnknownMember) {
		// The member was revoked after the code was minted (revoking deletes
		// their code, so this is belt and braces): the code is used up.
		if err := tx.Commit(); err != nil {
			return "", Device{}, err
		}
		return "", Device{}, ErrPairingCodeInvalid
	} else if err != nil {
		return "", Device{}, err
	}
	token, d, err := insertDevice(ctx, tx, member, deviceName, userAgent, now)
	if err != nil {
		return "", Device{}, err
	}
	if err := tx.Commit(); err != nil {
		return "", Device{}, err
	}
	return token, d, nil
}

// insertDevice creates a device of member inside tx and returns its token
// (shown once; only the hash is stored).
func insertDevice(ctx context.Context, tx *sql.Tx, member, deviceName, userAgent string, now time.Time) (string, Device, error) {
	token, err := NewDeviceToken()
	if err != nil {
		return "", Device{}, err
	}
	id, err := ulid.New(now, nil)
	if err != nil {
		return "", Device{}, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO devices (id, name, token_sha256, paired_at, last_seen_at, last_user_agent, member)
		VALUES (?, ?, ?, ?, ?, ?, ?)`, id, deviceName, hashHex(token), unix(now), unix(now), userAgent, member); err != nil {
		return "", Device{}, err
	}
	at := fromUnix(unix(now))
	return token, Device{ID: id, Name: deviceName, PairedAt: at, LastSeenAt: &at, LastUserAgent: userAgent, Member: member}, nil
}

// ---- devices ----

// Device is a paired device as the admin's list shows it.
type Device struct {
	ID            string
	Name          string
	PairedAt      time.Time
	LastSeenAt    *time.Time
	LastUserAgent string
	RevokedAt     *time.Time
	// Member is the handle of the member the device belongs to.
	Member string
}

// Revoked reports whether the device was revoked.
func (d Device) Revoked() bool { return d.RevokedAt != nil }

const deviceColumns = `d.id, d.name, d.paired_at, d.last_seen_at, d.last_user_agent, d.revoked_at, d.member`

type scanner interface{ Scan(dest ...any) error }

// scanDevice scans deviceColumns, then extra destinations.
func scanDevice(sc scanner, extra ...any) (Device, error) {
	var d Device
	var paired int64
	var seen, revoked sql.NullInt64
	var ua sql.NullString
	if err := sc.Scan(append([]any{&d.ID, &d.Name, &paired, &seen, &ua, &revoked, &d.Member}, extra...)...); err != nil {
		return Device{}, err
	}
	d.PairedAt = fromUnix(paired)
	if seen.Valid {
		t := fromUnix(seen.Int64)
		d.LastSeenAt = &t
	}
	if revoked.Valid {
		t := fromUnix(revoked.Int64)
		d.RevokedAt = &t
	}
	d.LastUserAgent = ua.String
	return d, nil
}

// Authenticate returns the device whose token this is (AuthenticateMember
// without the member).
func (s *Store) Authenticate(ctx context.Context, token string) (d Device, ok bool, err error) {
	d, _, ok, err = s.AuthenticateMember(ctx, token)
	return d, ok, err
}

// AuthenticateMember returns the device whose token this is and the member
// it belongs to. Unknown, malformed and revoked tokens, and the token of a
// device whose member was revoked, all give ok == false; err is only for
// database faults.
func (s *Store) AuthenticateMember(ctx context.Context, token string) (d Device, m Member, ok bool, err error) {
	if !WellFormedToken(token) {
		return Device{}, Member{}, false, nil
	}
	row := s.db.QueryRowContext(ctx, `SELECT `+deviceColumns+`, `+memberColumns+`
		FROM devices d JOIN members m ON m.handle = d.member
		WHERE d.token_sha256 = ? AND d.revoked_at IS NULL AND m.revoked_at IS NULL`, hashHex(token))
	var mc memberCols
	d, err = scanDevice(row, mc.dest()...)
	if errors.Is(err, sql.ErrNoRows) {
		return Device{}, Member{}, false, nil
	}
	if err != nil {
		return Device{}, Member{}, false, err
	}
	return d, mc.member(), true, nil
}

// Touch records a device's latest request and User-Agent (api.md §2.1).
func (s *Store) Touch(ctx context.Context, id string, now time.Time, userAgent string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE devices SET last_seen_at = ?, last_user_agent = ? WHERE id = ?`,
		unix(now), userAgent, id)
	return err
}

// Devices lists every device, revoked ones included, oldest first.
func (s *Store) Devices(ctx context.Context) ([]Device, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+deviceColumns+` FROM devices d ORDER BY d.paired_at, d.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Device
	for rows.Next() {
		d, err := scanDevice(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// Revoke revokes a device: its token stops authenticating at once. found is
// false for an unknown ID; revoking twice keeps the first time.
func (s *Store) Revoke(ctx context.Context, id string, now time.Time) (found bool, err error) {
	res, err := s.db.ExecContext(ctx, `UPDATE devices SET revoked_at = ? WHERE id = ? AND revoked_at IS NULL`, unix(now), id)
	if err != nil {
		return false, err
	}
	if n, _ := res.RowsAffected(); n > 0 {
		return true, nil
	}
	var one int
	err = s.db.QueryRowContext(ctx, `SELECT 1 FROM devices WHERE id = ?`, id).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("auth: revoking %s: %w", id, err)
	}
	return true, nil
}
