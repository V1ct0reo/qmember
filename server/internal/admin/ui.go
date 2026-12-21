package admin

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/V1ct0reo/qmember/server/internal/auth"
	"github.com/V1ct0reo/qmember/server/internal/sidecar"
	"github.com/V1ct0reo/qmember/server/internal/ulid"
	"github.com/V1ct0reo/qmember/server/internal/viewer"
	"github.com/V1ct0reo/qmember/server/web"
)

// AdminCSP is sent with every /admin/ response: like the viewer's
// (api.md §4.2), nothing inline and nothing foreign, and forms may post to
// this origin only.
const AdminCSP = "default-src 'none'; img-src 'self'; style-src 'self'; form-action 'self'; frame-ancestors 'none'; base-uri 'none'"

// Cookie names. Over TLS they carry the __Host- prefix, which makes the
// browser insist on Secure, Path=/ and no Domain.
const (
	sessionCookie = "qmember_admin"
	loginCookie   = "qmember_login"
	hostPrefix    = "__Host-"
)

// maxForm bounds an admin form body.
const maxForm = 16 << 10

type adminPages struct {
	login, dashboard, message *template.Template
}

func loadAdminPages() (*adminPages, error) {
	load := func(name string) (*template.Template, error) {
		return template.ParseFS(web.AdminTemplates(), "admin/templates/layout.html", "admin/templates/"+name+".html")
	}
	var p adminPages
	var err error
	for name, dst := range map[string]**template.Template{"login": &p.login, "dashboard": &p.dashboard, "message": &p.message} {
		if *dst, err = load(name); err != nil {
			return nil, fmt.Errorf("admin: template %s: %w", name, err)
		}
	}
	return &p, nil
}

// pageData is what every admin template gets.
type pageData struct {
	PlainHTTP bool
	LoggedIn  bool
	CSRF      string

	// login
	NoPassword bool
	Message    string

	// message
	Heading string

	// dashboard
	NewCode        string
	NewCodeExpires string
	NewCodeMember  string
	Active         *activeRow
	Devices        []deviceRow
	Memories       []memoryRow
	Members        []memberRow
	ActiveMembers  []memberRow
	Invites        []inviteRow
	NewInvite      *newInvite
	InviteProblem  string
	InviteBase     string
	MaxInviteDays  int
}

type activeRow struct {
	Expires      string
	AttemptsLeft int
	Member       string
}

type deviceRow struct {
	ID, Name, PairedAt, LastSeen, UserAgent, RevokedAt, Member string
	Revoked                                                    bool
}

type memberRow struct {
	Handle, DisplayName, Role, RevokedAt string
	Owner, Revoked                       bool
	Devices                              int
}

type inviteRow struct {
	ID, Member, Expires string
}

// newInvite is an invite minted by this very request: the only time its
// link is shown.
type newInvite struct {
	Member, Expires, Link string
	QR                    template.HTML
}

type memoryRow struct {
	Heading, Date, Slug, PageURL string
	Removed                      bool
}

// adminUI is the HTML admin UI under /admin/ (ADR 0007): a local session
// for the one admin, server-rendered pages without script or inline style.
// Every state change is a POST that needs the session's synchroniser token;
// http.CrossOriginProtection refuses cross-origin browser POSTs on top.
func (s *server) adminUI() http.Handler {
	ui := http.NewServeMux()
	ui.HandleFunc("GET /admin", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/admin/", http.StatusSeeOther)
	})
	ui.HandleFunc("GET /admin/{$}", s.withSession(s.dashboard))
	ui.HandleFunc("GET /admin/login", s.loginPage)
	ui.HandleFunc("POST /admin/login", s.login)
	ui.HandleFunc("POST /admin/logout", s.withSession(s.logout))
	ui.HandleFunc("POST /admin/pairing-code", s.withSession(s.createPairingCode))
	ui.HandleFunc("POST /admin/devices/{id}/revoke", s.withSession(s.revokeDevice))
	ui.HandleFunc("POST /admin/members", s.withSession(s.createMember))
	ui.HandleFunc("POST /admin/members/{handle}/rename", s.withSession(s.renameMember))
	ui.HandleFunc("POST /admin/members/{handle}/revoke", s.withSession(s.revokeMember))
	ui.HandleFunc("POST /admin/invites", s.withSession(s.createInvite))
	ui.HandleFunc("POST /admin/invites/{id}/revoke", s.withSession(s.revokeInvite))
	ui.HandleFunc("GET /admin/static/{file}", s.adminStatic)
	// No catch-all: the mux answers an unknown /admin/ path with 404, and a
	// known one with the wrong method with 405 and Allow.
	return adminHeaders(http.NewCrossOriginProtection().Handler(ui))
}

// adminHeaders sets the admin pages' headers. Their Referrer-Policy is
// same-origin, not no-referrer: under no-referrer a browser sends
// "Origin: null" with the page's own form POSTs, and over plain HTTP to a
// LAN or overlay address it sends no Sec-Fetch-Site either (not a secure
// context), so CrossOriginProtection would refuse every login. same-origin
// still sends no referrer to other origins, such as the viewer's pages.
func adminHeaders(next http.Handler) http.Handler {
	return securityHeaders(next, "same-origin")
}

// inviteHeaders sets the invite landing page's headers: the token is in its
// URL and the page posts no form, so it sends no referrer at all.
func inviteHeaders(next http.Handler) http.Handler {
	return securityHeaders(next, "no-referrer")
}

func securityHeaders(next http.Handler, referrerPolicy string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", AdminCSP)
		h.Set("Referrer-Policy", referrerPolicy)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Robots-Tag", "noindex")
		h.Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}

// secureRequest reports whether the request arrived over TLS on this
// listener. No forwarding header is consulted: the admin plane is never
// behind a proxy (ADR 0007), and a client could send any header it likes.
//
// The session cookie is Secure exactly when this is true. Development runs
// the admin plane over plain HTTP on a private address (fail-closed bind,
// ADR 0009; the overlay's WireGuard encrypts it), and browsers refuse a
// Secure cookie set over plain HTTP to anything but localhost, so a Secure
// flag there would make logging in impossible without protecting anything:
// a plain-HTTP server has no TLS origin to keep the cookie away from. Over
// TLS (M3) the cookie is Secure and __Host- prefixed. The pages say when a
// connection is plain HTTP.
func secureRequest(r *http.Request) bool { return r.TLS != nil }

func cookieName(base string, r *http.Request) string {
	if secureRequest(r) {
		return hostPrefix + base
	}
	return base
}

// setCookie sets (maxAge > 0) or clears (maxAge 0) an admin cookie: Path=/
// (listener-scoped, ADR 0007: the M2 browser upload page calls
// /api/v1/uploads with it), HttpOnly, SameSite=Strict, no Domain, Secure
// over TLS.
func setCookie(w http.ResponseWriter, r *http.Request, base, value string, maxAge time.Duration) {
	c := &http.Cookie{
		Name:     cookieName(base, r),
		Value:    value,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
		Secure:   secureRequest(r),
		MaxAge:   -1,
	}
	if maxAge > 0 {
		c.MaxAge = int(maxAge / time.Second)
	}
	http.SetCookie(w, c)
}

func readCookie(r *http.Request, base string) string {
	c, err := r.Cookie(cookieName(base, r))
	if err != nil {
		return ""
	}
	return c.Value
}

func randomValue() (string, error) {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b[:]), nil
}

// csrfOK checks a form's synchroniser token against the cookie it belongs to.
func csrfOK(got, cookieValue string) bool {
	if cookieValue == "" || got == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(got), []byte(auth.DeriveCSRF(cookieValue))) == 1
}

func (s *server) base(r *http.Request) pageData {
	return pageData{PlainHTTP: !secureRequest(r)}
}

func (s *server) render(w http.ResponseWriter, status int, t *template.Template, data pageData) {
	var buf bytes.Buffer
	if err := t.ExecuteTemplate(&buf, "layout", data); err != nil {
		s.log.Error("rendering an admin page", "err", err)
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

// message renders a short page. sess is the session cookie value when the
// admin is logged in (for the logout button), else "".
func (s *server) message(w http.ResponseWriter, r *http.Request, status int, heading, msg, sess string) {
	d := s.base(r)
	d.Heading, d.Message = heading, msg
	if sess != "" {
		d.LoggedIn, d.CSRF = true, auth.DeriveCSRF(sess)
	}
	s.render(w, status, s.pages.message, d)
}

func (s *server) serverError(w http.ResponseWriter, r *http.Request, err error) {
	s.log.Error("admin request failed", "path", r.URL.Path, "err", err)
	s.message(w, r, http.StatusInternalServerError, "Something went wrong",
		"The server could not do this. Try again; the server log has the details.", "")
}

func (s *server) parseForm(w http.ResponseWriter, r *http.Request) bool {
	r.Body = http.MaxBytesReader(w, r.Body, maxForm)
	if err := r.ParseForm(); err != nil {
		s.message(w, r, http.StatusBadRequest, "Request refused", "The form could not be read.", "")
		return false
	}
	return true
}

// currentSession returns the session cookie's value if it names a live
// session, and counts the request against the idle timeout.
func (s *server) currentSession(r *http.Request) (string, bool, error) {
	v := readCookie(r, sessionCookie)
	if v == "" {
		return "", false, nil
	}
	ok, err := s.auth.CheckSession(r.Context(), v, s.now(), s.session)
	return v, ok, err
}

// withSession admits only requests with a live admin session; others are
// sent to the login page. A POST must also carry the session's synchroniser
// token (ADR 0007), or nothing happens.
func (s *server) withSession(next func(w http.ResponseWriter, r *http.Request, sess string)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		sess, ok, err := s.currentSession(r)
		if err != nil {
			s.serverError(w, r, err)
			return
		}
		if !ok {
			if sess != "" {
				setCookie(w, r, sessionCookie, "", 0) // expired or unknown: drop it
			}
			http.Redirect(w, r, "/admin/login", http.StatusSeeOther)
			return
		}
		if r.Method == http.MethodPost {
			if !s.parseForm(w, r) {
				return
			}
			if !csrfOK(r.PostForm.Get("csrf"), sess) {
				s.log.Warn("admin form without a valid CSRF token refused", "path", r.URL.Path, "client", clientAddr(r))
				s.message(w, r, http.StatusForbidden, "Request refused",
					"The form was out of date. Go back, reload the page and try again.", sess)
				return
			}
		}
		next(w, r, sess)
	}
}

// ---- login and logout ----

func (s *server) loginPage(w http.ResponseWriter, r *http.Request) {
	if _, ok, err := s.currentSession(r); err == nil && ok {
		http.Redirect(w, r, "/admin/", http.StatusSeeOther)
		return
	}
	s.renderLogin(w, r, http.StatusOK, "", false)
}

// renderLogin shows the login form with a pre-login CSRF token: a random
// cookie whose derived token the form carries (double submit, bound to this
// browser). fresh replaces the cookie even if one exists. Without an admin
// password the page says how to set one, and shows no form.
func (s *server) renderLogin(w http.ResponseWriter, r *http.Request, status int, msg string, fresh bool) {
	_, set, err := s.auth.PasswordHash(r.Context())
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	d := s.base(r)
	if !set {
		d.NoPassword = true
		s.render(w, status, s.pages.login, d)
		return
	}
	nonce := readCookie(r, loginCookie)
	if nonce == "" || fresh {
		if nonce, err = randomValue(); err != nil {
			s.serverError(w, r, err)
			return
		}
		setCookie(w, r, loginCookie, nonce, time.Hour)
	}
	d.CSRF, d.Message = auth.DeriveCSRF(nonce), msg
	s.render(w, status, s.pages.login, d)
}

// login serves POST /admin/login: rate-limited per client address before any
// work, CSRF-checked, then one Argon2id verification at a time. Success
// starts a new session (a new ID every login) and ends the one the browser
// had.
func (s *server) login(w http.ResponseWriter, r *http.Request) {
	now := s.now()
	if wait, ok := s.loginLimit.allow(clientAddr(r), now); !ok {
		w.Header().Set("Retry-After", retryAfter(wait))
		s.message(w, r, http.StatusTooManyRequests, "Please wait",
			"Too many login attempts from here. Wait a minute, then try again.", "")
		return
	}
	if !s.parseForm(w, r) {
		return
	}
	if !csrfOK(r.PostForm.Get("csrf"), readCookie(r, loginCookie)) {
		s.renderLogin(w, r, http.StatusForbidden, "The login form had expired. Enter the password again.", true)
		return
	}
	phc, set, err := s.auth.PasswordHash(r.Context())
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	if !set {
		s.renderLogin(w, r, http.StatusForbidden, "", false)
		return
	}
	ok, err := s.checkPassword(r.Context(), phc, r.PostForm.Get("password"))
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	if !ok {
		s.log.Warn("admin login failed", "client", clientAddr(r))
		s.renderLogin(w, r, http.StatusUnauthorized, "Wrong password.", false)
		return
	}
	if old := readCookie(r, sessionCookie); old != "" {
		if err := s.auth.DeleteSession(r.Context(), old); err != nil {
			s.serverError(w, r, err)
			return
		}
	}
	id, err := s.auth.CreateSession(r.Context(), now, s.session)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	setCookie(w, r, sessionCookie, id, s.session.Max)
	setCookie(w, r, loginCookie, "", 0)
	s.log.Info("admin logged in", "client", clientAddr(r))
	http.Redirect(w, r, "/admin/", http.StatusSeeOther)
}

func (s *server) checkPassword(ctx context.Context, phc, pw string) (bool, error) {
	if pw == "" || len(pw) > auth.MaxPasswordBytes {
		return false, nil // never the stored password; no hashing needed
	}
	select {
	case s.kdf <- struct{}{}:
	case <-ctx.Done():
		return false, ctx.Err()
	}
	defer func() { <-s.kdf }()
	err := auth.VerifyPassword(phc, pw)
	if errors.Is(err, auth.ErrMismatch) {
		return false, nil
	}
	return err == nil, err
}

func (s *server) logout(w http.ResponseWriter, r *http.Request, sess string) {
	if err := s.auth.DeleteSession(r.Context(), sess); err != nil {
		s.serverError(w, r, err)
		return
	}
	setCookie(w, r, sessionCookie, "", 0)
	s.log.Info("admin logged out")
	http.Redirect(w, r, "/admin/login", http.StatusSeeOther)
}

// ---- the admin page ----

func fmtTime(t time.Time) string { return t.Local().Format("2006-01-02 15:04") }

func (s *server) dashboard(w http.ResponseWriter, r *http.Request, sess string) {
	s.renderDashboard(w, r, sess, shown{})
}

// shown is a secret minted by this very request, shown on the page once.
type shown struct {
	code, codeMember string
	expires          time.Time
	invite           *newInvite
}

// renderDashboard shows the members, invites, pairing, devices and memories.
func (s *server) renderDashboard(w http.ResponseWriter, r *http.Request, sess string, once shown) {
	ctx := r.Context()
	d := s.base(r)
	d.LoggedIn, d.CSRF = true, auth.DeriveCSRF(sess)
	d.InviteProblem, d.InviteBase, d.MaxInviteDays = s.inviteProblem, s.inviteBase, auth.InviteMaxDays
	d.NewInvite = once.invite
	members, err := s.auth.Members(ctx)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	names := map[string]string{}
	for _, m := range members {
		names[m.Handle] = m.DisplayName
	}
	label := func(handle string) string {
		if n := names[handle]; n != "" && n != handle {
			return n + " (" + handle + ")"
		}
		return handle
	}
	if once.code != "" {
		d.NewCode, d.NewCodeExpires, d.NewCodeMember = auth.FormatPairingCode(once.code), fmtTime(once.expires), label(once.codeMember)
	} else {
		a, err := s.auth.ActivePairingCode(ctx, s.now())
		if err != nil {
			s.serverError(w, r, err)
			return
		}
		if a != nil {
			d.Active = &activeRow{Expires: fmtTime(a.ExpiresAt), AttemptsLeft: a.AttemptsLeft, Member: label(a.Member)}
		}
	}
	invites, err := s.auth.OpenInvites(ctx, s.now())
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	for _, inv := range invites {
		d.Invites = append(d.Invites, inviteRow{ID: inv.ID, Member: label(inv.Member), Expires: fmtTime(inv.ExpiresAt)})
	}
	devs, err := s.auth.Devices(ctx)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	active := map[string]int{}
	for _, dev := range devs {
		if !dev.Revoked() {
			active[dev.Member]++
		}
	}
	for _, m := range members {
		row := memberRow{Handle: m.Handle, DisplayName: m.DisplayName, Role: m.Role, Owner: m.IsOwner(),
			Revoked: m.Revoked(), Devices: active[m.Handle]}
		if m.RevokedAt != nil {
			row.RevokedAt = fmtTime(*m.RevokedAt)
		}
		d.Members = append(d.Members, row)
		if !m.Revoked() {
			d.ActiveMembers = append(d.ActiveMembers, row)
		}
	}
	for _, dev := range devs {
		row := deviceRow{ID: dev.ID, Name: dev.Name, PairedAt: fmtTime(dev.PairedAt), LastSeen: "never",
			UserAgent: dev.LastUserAgent, Revoked: dev.Revoked(), Member: label(dev.Member)}
		if dev.LastSeenAt != nil {
			row.LastSeen = fmtTime(*dev.LastSeenAt)
		}
		if dev.RevokedAt != nil {
			row.RevokedAt = fmtTime(*dev.RevokedAt)
		}
		d.Devices = append(d.Devices, row)
	}
	mems, err := s.opts.Index.List(ctx)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	base := s.viewerBaseURL(r)
	for _, m := range mems {
		row := memoryRow{Heading: m.Title, Slug: m.Slug, PageURL: base + "/m/" + m.Slug,
			Removed: m.LinkState.State != sidecar.StateActive}
		if date := viewer.DateText(m); row.Heading == "" {
			row.Heading = date
		} else {
			row.Date = date
		}
		d.Memories = append(d.Memories, row)
	}
	s.render(w, http.StatusOK, s.pages.dashboard, d)
}

// createPairingCode mints the active pairing code (ADR 0015) for the chosen
// member (default: the owner, ADR 0023 §2) and shows it in this response
// only; the database keeps its hash. The code is not logged.
func (s *server) createPairingCode(w http.ResponseWriter, r *http.Request, sess string) {
	member := r.PostForm.Get("member")
	if member == "" {
		member = auth.OwnerHandle
	}
	code, expires, err := s.auth.MintPairingCodeFor(r.Context(), member, s.now())
	if errors.Is(err, auth.ErrUnknownMember) {
		s.message(w, r, http.StatusBadRequest, "No such member", "Pick a member from the list.", sess)
		return
	}
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	s.log.Info("pairing code created", "member", member, "expires", expires.Format(time.RFC3339))
	s.renderDashboard(w, r, sess, shown{code: code, codeMember: member, expires: expires})
}

// createMember adds a member (ADR 0023 §3): a handle, which never changes,
// and a display name.
func (s *server) createMember(w http.ResponseWriter, r *http.Request, sess string) {
	handle := strings.TrimSpace(r.PostForm.Get("handle"))
	name, ok := displayName(r.PostForm.Get("display_name"))
	if !ok {
		s.message(w, r, http.StatusBadRequest, "Member not created", "The display name must have 1 to 64 characters.", sess)
		return
	}
	_, err := s.auth.CreateMember(r.Context(), handle, name, s.now())
	switch {
	case errors.Is(err, auth.ErrInvalidHandle):
		s.message(w, r, http.StatusBadRequest, "Member not created",
			"A handle is a lowercase letter followed by up to 31 lowercase letters, digits or hyphens, for example anna or ben-2.", sess)
		return
	case errors.Is(err, auth.ErrHandleTaken):
		s.message(w, r, http.StatusConflict, "Member not created",
			"This handle is taken. Handles are never reused, not even after a member was revoked.", sess)
		return
	case err != nil:
		s.serverError(w, r, err)
		return
	}
	s.log.Info("member created", "member", handle)
	http.Redirect(w, r, "/admin/", http.StatusSeeOther)
}

// displayName cleans a display name: 1 to 64 characters.
func displayName(v string) (string, bool) {
	v = cleanText(v)
	n := utf8.RuneCountInString(v)
	return v, n >= 1 && n <= auth.MaxDisplayNameLen
}

func (s *server) renameMember(w http.ResponseWriter, r *http.Request, sess string) {
	name, ok := displayName(r.PostForm.Get("display_name"))
	if !ok {
		s.message(w, r, http.StatusBadRequest, "Not renamed", "The display name must have 1 to 64 characters.", sess)
		return
	}
	found, err := s.auth.RenameMember(r.Context(), r.PathValue("handle"), name)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	if !found {
		s.message(w, r, http.StatusNotFound, "No such member", "This member is not in the list.", sess)
		return
	}
	http.Redirect(w, r, "/admin/", http.StatusSeeOther)
}

// revokeMember revokes a member and with them every device, open invite and
// pairing code of theirs (ADR 0023 §3).
func (s *server) revokeMember(w http.ResponseWriter, r *http.Request, sess string) {
	handle := r.PathValue("handle")
	found, err := s.auth.RevokeMember(r.Context(), handle, s.now())
	switch {
	case errors.Is(err, auth.ErrOwnerMember):
		s.message(w, r, http.StatusBadRequest, "Not revoked", "The owner can't be revoked; revoke single devices instead.", sess)
		return
	case err != nil:
		s.serverError(w, r, err)
		return
	case !found:
		s.message(w, r, http.StatusNotFound, "No such member", "This member is not in the list.", sess)
		return
	}
	s.log.Info("member revoked", "member", handle)
	http.Redirect(w, r, "/admin/", http.StatusSeeOther)
}

// createInvite mints an invite (ADR 0023 §2) and shows its link, as text and
// as a QR code, in this response only. It refuses while the invite address
// is unusable. The token is not logged.
func (s *server) createInvite(w http.ResponseWriter, r *http.Request, sess string) {
	if s.inviteProblem != "" {
		s.message(w, r, http.StatusConflict, "No invite made", s.inviteProblem, sess)
		return
	}
	days, ok := inviteDays(r.PostForm.Get("days"))
	if !ok {
		s.message(w, r, http.StatusBadRequest, "No invite made", "An invite is valid for 1 to 30 days.", sess)
		return
	}
	member := r.PostForm.Get("member")
	token, inv, err := s.auth.MintInvite(r.Context(), member, days, s.now())
	if errors.Is(err, auth.ErrUnknownMember) {
		s.message(w, r, http.StatusBadRequest, "No invite made", "Pick a member from the list, or create the member first.", sess)
		return
	}
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	link := InviteLink(s.inviteBase, token)
	qr, err := QRSVG(link)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	s.log.Info("invite created", "invite", inv.ID, "member", member, "expires", inv.ExpiresAt.Format(time.RFC3339))
	m, _, _ := s.auth.Member(r.Context(), member)
	s.renderDashboard(w, r, sess, shown{invite: &newInvite{Member: m.DisplayName, Expires: fmtTime(inv.ExpiresAt), Link: link, QR: qr}})
}

func (s *server) revokeInvite(w http.ResponseWriter, r *http.Request, sess string) {
	id := r.PathValue("id")
	if !ulid.Valid(id) {
		s.message(w, r, http.StatusNotFound, "No such invite", "This invite is not in the list.", sess)
		return
	}
	found, err := s.auth.RevokeInvite(r.Context(), id, s.now())
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	if !found {
		s.message(w, r, http.StatusNotFound, "No such invite", "This invite is not in the list.", sess)
		return
	}
	s.log.Info("invite revoked", "invite", id)
	http.Redirect(w, r, "/admin/", http.StatusSeeOther)
}

// revokeDevice revokes a device: its token gets 401 from the next request on.
func (s *server) revokeDevice(w http.ResponseWriter, r *http.Request, sess string) {
	id := r.PathValue("id")
	if !ulid.Valid(id) {
		s.message(w, r, http.StatusNotFound, "No such device", "This device is not in the list.", sess)
		return
	}
	found, err := s.auth.Revoke(r.Context(), id, s.now())
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	if !found {
		s.message(w, r, http.StatusNotFound, "No such device", "This device is not in the list.", sess)
		return
	}
	s.log.Info("device revoked", "device", id)
	http.Redirect(w, r, "/admin/", http.StatusSeeOther)
}

// adminStatic serves the admin stylesheet (no directory listing).
func (s *server) adminStatic(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("file")
	b, err := fs.ReadFile(web.AdminStatic(), name)
	if err != nil || strings.HasPrefix(name, ".") {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "private, max-age=3600")
	http.ServeContent(w, r, name, time.Time{}, bytes.NewReader(b))
}
