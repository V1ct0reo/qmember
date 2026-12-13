package auth

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestHandles(t *testing.T) {
	for _, ok := range []string{"a", "owner", "anna", "ben-2", "z0123456789012345678901234567890"} {
		if !ValidHandle(ok) {
			t.Errorf("ValidHandle(%q) = false", ok)
		}
	}
	for _, bad := range []string{"", "Anna", "2ben", "-a", "a_b", "a b", "anna!", "ä", "z01234567890123456789012345678901"} {
		if ValidHandle(bad) {
			t.Errorf("ValidHandle(%q) = true", bad)
		}
	}
}

// The owner exists from the start (migration 0003); handles are unique and
// never reused, also after a revoke.
func TestMembers(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	ms, err := s.Members(ctx)
	if err != nil || len(ms) != 1 || ms[0].Handle != OwnerHandle || !ms[0].IsOwner() || ms[0].Revoked() {
		t.Fatalf("members of a fresh database = %+v, %v", ms, err)
	}
	if _, err := s.CreateMember(ctx, "anna", "Anna", t0); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateMember(ctx, "ben", "Ben", t0); err != nil {
		t.Fatal(err)
	}
	for _, h := range []string{"anna", "owner"} {
		if _, err := s.CreateMember(ctx, h, "Again", t0); !errors.Is(err, ErrHandleTaken) {
			t.Errorf("CreateMember(%q) twice = %v", h, err)
		}
	}
	if _, err := s.CreateMember(ctx, "Bad Handle", "x", t0); !errors.Is(err, ErrInvalidHandle) {
		t.Errorf("bad handle: %v", err)
	}
	if found, err := s.RenameMember(ctx, "anna", "Anna S."); !found || err != nil {
		t.Fatalf("rename = %v %v", found, err)
	}
	if found, _ := s.RenameMember(ctx, "nobody", "x"); found {
		t.Fatal("renamed an unknown member")
	}
	if found, err := s.RevokeMember(ctx, "ben", t0); !found || err != nil {
		t.Fatalf("revoke = %v %v", found, err)
	}
	if _, err := s.RevokeMember(ctx, OwnerHandle, t0); !errors.Is(err, ErrOwnerMember) {
		t.Fatalf("revoking the owner: %v", err)
	}
	if _, err := s.CreateMember(ctx, "ben", "Another Ben", t0); !errors.Is(err, ErrHandleTaken) {
		t.Fatalf("a revoked handle was reused: %v", err)
	}
	ms, _ = s.Members(ctx)
	var got []string
	for _, m := range ms {
		got = append(got, m.Handle+"/"+m.DisplayName+"/"+m.Role+map[bool]string{true: "/revoked", false: ""}[m.Revoked()])
	}
	if strings.Join(got, " ") != "owner/Owner/owner anna/Anna S./member ben/Ben/member/revoked" {
		t.Fatalf("members = %v", got)
	}
}

// The typed code pairs a device of the member it was minted for; a revoked
// member gets no code.
func TestPairingCodeForMember(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	s.CreateMember(ctx, "anna", "Anna", t0)
	code, _, err := s.MintPairingCodeFor(ctx, "anna", t0)
	if err != nil {
		t.Fatal(err)
	}
	if a, _ := s.ActivePairingCode(ctx, t0); a == nil || a.Member != "anna" {
		t.Fatalf("active code = %+v", a)
	}
	token, d, err := s.Pair(ctx, code, "Anna's phone", "", t0)
	if err != nil || d.Member != "anna" {
		t.Fatalf("pair = %+v %v", d, err)
	}
	if d2, m, ok, err := s.AuthenticateMember(ctx, token); !ok || err != nil || d2.Member != "anna" || m.Handle != "anna" || m.IsOwner() {
		t.Fatalf("authenticate = %+v %+v %v %v", d2, m, ok, err)
	}
	if _, _, err := s.MintPairingCodeFor(ctx, "nobody", t0); !errors.Is(err, ErrUnknownMember) {
		t.Fatalf("code for an unknown member: %v", err)
	}
	// The owner's code, as before.
	code, _, _ = s.MintPairingCode(ctx, t0)
	if _, d, err := s.Pair(ctx, code, "Owner's phone", "", t0); err != nil || d.Member != OwnerHandle {
		t.Fatalf("owner pair = %+v %v", d, err)
	}
}

// Revoking a member revokes all of their devices on the next request, ends
// their open invites and their pairing code, and leaves others alone.
func TestRevokeMemberKillsDevices(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	s.CreateMember(ctx, "anna", "Anna", t0)
	var annaTokens []string
	for i := 0; i < 2; i++ {
		code, _, _ := s.MintPairingCodeFor(ctx, "anna", t0)
		tok, _, err := s.Pair(ctx, code, "phone", "", t0)
		if err != nil {
			t.Fatal(err)
		}
		annaTokens = append(annaTokens, tok)
	}
	inv, _, err := s.MintInvite(ctx, "anna", 7, t0)
	if err != nil {
		t.Fatal(err)
	}
	code, _, _ := s.MintPairingCode(ctx, t0)
	ownerTok, _, _ := s.Pair(ctx, code, "owner phone", "", t0)
	pending, _, _ := s.MintPairingCodeFor(ctx, "anna", t0)

	if found, err := s.RevokeMember(ctx, "anna", t0.Add(time.Minute)); !found || err != nil {
		t.Fatalf("revoke = %v %v", found, err)
	}
	for _, tok := range annaTokens {
		if _, ok, err := s.Authenticate(ctx, tok); ok || err != nil {
			t.Fatalf("a revoked member's device still authenticates (%v)", err)
		}
	}
	if _, ok, _ := s.Authenticate(ctx, ownerTok); !ok {
		t.Fatal("revoking a member revoked the owner's device")
	}
	devs, _ := s.Devices(ctx)
	for _, d := range devs {
		if d.Member == "anna" && !d.Revoked() {
			t.Fatalf("device %s of the revoked member is not marked revoked", d.ID)
		}
	}
	if _, _, _, err := s.RedeemInvite(ctx, inv, "x", "", t0.Add(2*time.Minute)); !errors.Is(err, ErrInviteInvalid) {
		t.Fatalf("a revoked member's invite still works: %v", err)
	}
	if _, _, err := s.Pair(ctx, pending, "x", "", t0.Add(2*time.Minute)); !errors.Is(err, ErrPairingCodeInvalid) {
		t.Fatalf("a revoked member's pairing code still works: %v", err)
	}
	if _, _, err := s.MintInvite(ctx, "anna", 7, t0); !errors.Is(err, ErrUnknownMember) {
		t.Fatalf("invite for a revoked member: %v", err)
	}
	// Even a device row whose member was revoked by hand, without the
	// device sweep, gets nothing: Authenticate checks the member.
	s.CreateMember(ctx, "ben", "Ben", t0)
	code, _, _ = s.MintPairingCodeFor(ctx, "ben", t0)
	benTok, _, _ := s.Pair(ctx, code, "ben", "", t0)
	if _, err := s.db.ExecContext(ctx, `UPDATE members SET revoked_at = 1 WHERE handle = 'ben'`); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := s.Authenticate(ctx, benTok); ok {
		t.Fatal("a device of a revoked member authenticates")
	}
}

func TestInviteTokenShape(t *testing.T) {
	tok, err := NewInviteToken()
	if err != nil || !strings.HasPrefix(tok, "qmi_") || len(tok) != 47 || !WellFormedInvite(tok) {
		t.Fatalf("token %q %v", tok, err)
	}
	if WellFormedInvite("qmd_" + tok[4:]) || WellFormedToken(tok) || WellFormedInvite(tok[:46]) || WellFormedInvite(tok+"A") {
		t.Fatal("shape check too lax")
	}
}

// An invite works once, until it expires or is revoked; the token is never
// stored; every failure is the same error.
func TestInviteLifecycle(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	s.CreateMember(ctx, "anna", "Anna", t0)
	if _, _, err := s.MintInvite(ctx, "anna", 0, t0); err == nil {
		t.Fatal("0 days accepted")
	}
	if _, _, err := s.MintInvite(ctx, "anna", InviteMaxDays+1, t0); err == nil {
		t.Fatal("31 days accepted")
	}
	tok, inv, err := s.MintInvite(ctx, "anna", InviteDefaultDays, t0)
	if err != nil || inv.Member != "anna" || !inv.ExpiresAt.Equal(t0.Add(7*24*time.Hour)) {
		t.Fatalf("mint = %+v %v", inv, err)
	}
	var n int
	s.db.QueryRowContext(ctx, `SELECT count(*) FROM invites WHERE token_sha256 = ?`, hashHex(tok)).Scan(&n)
	if n != 1 {
		t.Fatal("the invite is not stored by its hash")
	}
	var stored string
	s.db.QueryRowContext(ctx, `SELECT token_sha256 || id || member FROM invites`).Scan(&stored)
	if strings.Contains(stored, tok[4:]) {
		t.Fatal("the token is stored in clear")
	}
	open, _ := s.OpenInvites(ctx, t0)
	if len(open) != 1 || open[0].ID != inv.ID {
		t.Fatalf("open invites = %+v", open)
	}
	if _, m, err := s.LookupInvite(ctx, tok, t0); err != nil || m.Handle != "anna" {
		t.Fatalf("lookup = %+v %v", m, err)
	}
	// Looking it up doesn't use it up; redeeming does, once.
	devTok, d, m, err := s.RedeemInvite(ctx, tok, "Anna's phone", "ua", t0.Add(time.Hour))
	if err != nil || d.Member != "anna" || m.Handle != "anna" || !WellFormedToken(devTok) {
		t.Fatalf("redeem = %+v %+v %v", d, m, err)
	}
	if _, ok, _ := s.Authenticate(ctx, devTok); !ok {
		t.Fatal("the new device does not authenticate")
	}
	if _, _, _, err := s.RedeemInvite(ctx, tok, "again", "", t0.Add(time.Hour)); !errors.Is(err, ErrInviteInvalid) {
		t.Fatalf("second redeem: %v", err)
	}
	if _, _, err := s.LookupInvite(ctx, tok, t0.Add(time.Hour)); !errors.Is(err, ErrInviteInvalid) {
		t.Fatalf("lookup of a used invite: %v", err)
	}
	if open, _ := s.OpenInvites(ctx, t0.Add(time.Hour)); len(open) != 0 {
		t.Fatalf("a used invite is listed as open: %+v", open)
	}

	// Expiry: the last valid second, then not.
	tok2, _, _ := s.MintInvite(ctx, "anna", 1, t0)
	if _, _, err := s.LookupInvite(ctx, tok2, t0.Add(24*time.Hour-time.Second)); err != nil {
		t.Fatalf("lookup before expiry: %v", err)
	}
	if _, _, _, err := s.RedeemInvite(ctx, tok2, "x", "", t0.Add(24*time.Hour)); !errors.Is(err, ErrInviteInvalid) {
		t.Fatalf("redeem at expiry: %v", err)
	}

	// Revoked.
	tok3, inv3, _ := s.MintInvite(ctx, "anna", 7, t0)
	if found, err := s.RevokeInvite(ctx, inv3.ID, t0); !found || err != nil {
		t.Fatalf("revoke invite = %v %v", found, err)
	}
	if _, _, _, err := s.RedeemInvite(ctx, tok3, "x", "", t0); !errors.Is(err, ErrInviteInvalid) {
		t.Fatalf("redeem revoked: %v", err)
	}
	if found, _ := s.RevokeInvite(ctx, "01M9NAMB64H3M6P0R2S8T4V5W7", t0); found {
		t.Fatal("revoked an unknown invite")
	}

	// Wrong and malformed tokens.
	wrong, _ := NewInviteToken()
	for _, bad := range []string{wrong, "", "qmi_short", tok3 + "x", "qmd_" + tok3[4:]} {
		if _, _, _, err := s.RedeemInvite(ctx, bad, "x", "", t0); !errors.Is(err, ErrInviteInvalid) {
			t.Fatalf("redeem %q: %v", bad, err)
		}
	}
}

// Single use also under concurrency: of many parallel redemptions of one
// invite, exactly one gets a device.
func TestInviteConcurrentSingleUse(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	s.CreateMember(ctx, "anna", "Anna", t0)
	tok, _, _ := s.MintInvite(ctx, "anna", 7, t0)
	const n = 16
	var wg sync.WaitGroup
	var mu sync.Mutex
	wins, invalid := 0, 0
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _, _, err := s.RedeemInvite(ctx, tok, "phone", "", t0)
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				wins++
			case errors.Is(err, ErrInviteInvalid):
				invalid++
			default:
				t.Errorf("redeem: %v", err)
			}
		}()
	}
	wg.Wait()
	if wins != 1 || invalid != n-1 {
		t.Fatalf("%d redemptions succeeded, %d were refused", wins, invalid)
	}
	devs, _ := s.Devices(ctx)
	if len(devs) != 1 {
		t.Fatalf("%d devices", len(devs))
	}
}
