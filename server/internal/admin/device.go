package admin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/V1ct0reo/qmember/server/internal/auth"
	"github.com/V1ct0reo/qmember/server/internal/sidecar"
)

// Limits on JSON request bodies (api.md §2.1). A sheet, or a print of one,
// holds up to 200 labels with their words.
const (
	maxJSONBody  = 64 << 10
	maxSheetBody = 1 << 20
)

// Device names (api.md §3.2).
const (
	DefaultDeviceName = "Android device"
	MaxDeviceNameLen  = 64
)

// PairResponse is the 201 body of POST /api/v1/devices/pair (api.md §3.2).
type PairResponse struct {
	Token         string       `json:"token"`
	Device        PairDevice   `json:"device"`
	ViewerBaseURL string       `json:"viewer_base_url"`
	Member        MemberObject `json:"member"`
}

// PairDevice is the device object of PairResponse.
type PairDevice struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	PairedAt string `json:"paired_at"`
}

func invalidRequest(w http.ResponseWriter, message, field string) {
	var details map[string]any
	if field != "" {
		details = map[string]any{"field": field}
	}
	WriteError(w, http.StatusBadRequest, "invalid_request", message, details)
}

func internalError(w http.ResponseWriter) {
	WriteError(w, http.StatusInternalServerError, "internal", "Server fault; retry later.", nil)
}

// readJSON reads a JSON request body (api.md §2.1): Content-Type
// application/json, at most 64 KiB, one JSON object. It writes the error
// answer itself and returns ok == false.
func readJSON(w http.ResponseWriter, r *http.Request, into any) bool {
	return readJSONMax(w, r, into, maxJSONBody)
}

func readJSONMax(w http.ResponseWriter, r *http.Request, into any, max int64) bool {
	mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mt != "application/json" {
		invalidRequest(w, "The body must be JSON, sent with Content-Type: application/json.", "")
		return false
	}
	b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, max))
	var tooBig *http.MaxBytesError
	if errors.As(err, &tooBig) {
		WriteError(w, http.StatusRequestEntityTooLarge, "too_large", fmt.Sprintf("JSON bodies are limited to %d KiB here.", max>>10), nil)
		return false
	}
	if err != nil {
		invalidRequest(w, "The body could not be read.", "")
		return false
	}
	// Anything but an object (or null) fails to decode into the struct.
	if err := json.Unmarshal(b, into); err != nil {
		invalidRequest(w, "The body must be one JSON object.", "")
		return false
	}
	return true
}

// pair serves POST /api/v1/devices/pair (api.md §3.2, ADR 0015, ADR 0023
// §2): a typed pairing code, or an invite, for a device token. Rate-limited
// per client address before anything else, one limit for both. Every kind
// of wrong code gets the same 401, and so does every kind of unusable
// invite; malformed code input gets 400 and costs the code no attempt. The
// code, the invite and the token are never logged.
func (s *server) pair(w http.ResponseWriter, r *http.Request) {
	now := s.now()
	if wait, ok := s.pairLimit.allow(clientAddr(r), now); !ok {
		w.Header().Set("Retry-After", retryAfter(wait))
		WriteError(w, http.StatusTooManyRequests, "rate_limited", "Too many pairing attempts; wait and retry.", nil)
		return
	}
	var req struct {
		Code       json.RawMessage `json:"code"`
		Invite     json.RawMessage `json:"invite"`
		DeviceName json.RawMessage `json:"device_name"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	present := func(m json.RawMessage) bool { return len(m) > 0 && string(m) != "null" }
	var code, invite string
	switch {
	case present(req.Code) && present(req.Invite):
		invalidRequest(w, "Send either code or invite, not both.", "invite")
		return
	case present(req.Invite):
		if json.Unmarshal(req.Invite, &invite) != nil {
			invalidRequest(w, "invite must be a string.", "invite")
			return
		}
	case present(req.Code):
		if json.Unmarshal(req.Code, &code) != nil {
			invalidRequest(w, "code must be a string.", "code")
			return
		}
	default:
		invalidRequest(w, "code (or invite) is required.", "code")
		return
	}
	name := DefaultDeviceName
	if len(req.DeviceName) > 0 && string(req.DeviceName) != "null" {
		var typed string
		if json.Unmarshal(req.DeviceName, &typed) != nil {
			invalidRequest(w, "device_name must be a string.", "device_name")
			return
		}
		typed = cleanText(typed)
		if utf8.RuneCountInString(typed) > MaxDeviceNameLen {
			invalidRequest(w, "device_name has more than 64 characters.", "device_name")
			return
		}
		if typed != "" {
			name = typed
		}
	}

	ua := truncateUTF8(cleanText(r.Header.Get("User-Agent")), maxUserAgent)
	if present(req.Invite) {
		s.pairWithInvite(w, r, invite, name, ua, now)
		return
	}
	token, dev, err := s.auth.Pair(r.Context(), code, name, ua, now)
	switch {
	case errors.Is(err, auth.ErrMalformedCode):
		invalidRequest(w, "code must be 8 characters of the pairing alphabet (XXXX-XXXX).", "code")
		return
	case errors.Is(err, auth.ErrPairingCodeInvalid):
		WriteError(w, http.StatusUnauthorized, "pairing_code_invalid",
			"The pairing code is not valid. Retype it, or create a new one on the admin page.", nil)
		return
	case err != nil:
		s.log.Error("pairing failed", "err", err)
		internalError(w)
		return
	}
	m, found, err := s.auth.Member(r.Context(), dev.Member)
	if err != nil || !found {
		s.log.Error("pairing: the new device's member is missing", "device", dev.ID, "err", err)
		internalError(w)
		return
	}
	s.paired(w, r, token, dev, m, now)
}

// pairWithInvite redeems an invite (api.md §3.2, §3.11). Every reason the
// invite doesn't work is the same 401.
func (s *server) pairWithInvite(w http.ResponseWriter, r *http.Request, invite, name, ua string, now time.Time) {
	token, dev, m, err := s.auth.RedeemInvite(r.Context(), invite, name, ua, now)
	switch {
	case errors.Is(err, auth.ErrInviteInvalid):
		WriteError(w, http.StatusUnauthorized, "invite_invalid",
			"This invite no longer works. Ask the owner for a new one.", nil)
		return
	case err != nil:
		s.log.Error("pairing with an invite failed", "err", err)
		internalError(w)
		return
	}
	s.paired(w, r, token, dev, m, now)
}

func (s *server) paired(w http.ResponseWriter, r *http.Request, token string, dev auth.Device, m auth.Member, now time.Time) {
	s.log.Info("device paired", "device", dev.ID, "member", m.Handle)
	writeJSON(w, http.StatusCreated, PairResponse{
		Token:         token,
		Device:        pairDevice(dev, now),
		ViewerBaseURL: s.viewerBaseURL(r),
		Member:        memberObject(m),
	})
}

func pairDevice(dev auth.Device, now time.Time) PairDevice {
	return PairDevice{ID: dev.ID, Name: dev.Name, PairedAt: sidecar.FormatTime(dev.PairedAt.In(now.Location()))}
}

// cleanText removes control and bidirectional-override characters (they
// could disguise a name in the admin's list) and surrounding white space.
func cleanText(s string) string {
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		switch {
		case unicode.IsControl(r):
			return -1
		case r == '‎' || r == '‏' || (r >= '‪' && r <= '‮') || (r >= '⁦' && r <= '⁩'):
			return -1
		}
		return r
	}, s))
}

type callerKey struct{}

type caller struct {
	dev auth.Device
	mem auth.Member
}

// DeviceFrom returns the device that authenticated the request (set by the
// bearer middleware on routes registered with handleDevice).
func DeviceFrom(ctx context.Context) (auth.Device, bool) {
	c, ok := ctx.Value(callerKey{}).(caller)
	return c.dev, ok
}

// MemberFrom returns the member whose device authenticated the request.
func MemberFrom(ctx context.Context) (auth.Member, bool) {
	c, ok := ctx.Value(callerKey{}).(caller)
	return c.mem, ok
}

// bearerToken extracts the token of an "Authorization: Bearer <token>"
// header (the scheme is case-insensitive, RFC 9110 §11.1).
func bearerToken(r *http.Request) (string, bool) {
	h := r.Header.Get("Authorization")
	scheme, tok, ok := strings.Cut(h, " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") {
		return "", false
	}
	tok = strings.TrimSpace(tok)
	return tok, tok != ""
}

func unauthenticated(w http.ResponseWriter) {
	w.Header().Set("WWW-Authenticate", "Bearer")
	WriteError(w, http.StatusUnauthorized, "unauthenticated", "Missing, unknown or revoked device token; pair again.", nil)
}

// lastSeenEvery throttles the device's last-seen write to one per minute
// (or a changed User-Agent).
const lastSeenEvery = 60

const maxUserAgent = 256

// requireDevice admits only requests with the bearer token of a paired,
// unrevoked device of an unrevoked member (api.md §2.4). Cookies are never consulted: M1's
// /api/v1 is bearer-only. A database fault is 500, never 401, so a phone is
// not told to re-pair because of a server problem.
func (s *server) requireDevice(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tok, ok := bearerToken(r)
		if !ok {
			unauthenticated(w)
			return
		}
		dev, mem, ok, err := s.auth.AuthenticateMember(r.Context(), tok)
		if err != nil {
			s.log.Error("device authentication failed", "err", err)
			internalError(w)
			return
		}
		if !ok {
			unauthenticated(w)
			return
		}
		now := s.now()
		ua := truncateUTF8(cleanText(r.Header.Get("User-Agent")), maxUserAgent)
		if dev.LastSeenAt == nil || now.Unix()-dev.LastSeenAt.Unix() >= lastSeenEvery || ua != dev.LastUserAgent {
			if err := s.auth.Touch(r.Context(), dev.ID, now, ua); err != nil {
				s.log.Warn("recording the device's last request failed", "device", dev.ID, "err", err)
			}
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), callerKey{}, caller{dev: dev, mem: mem})))
	})
}

func truncateUTF8(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}
