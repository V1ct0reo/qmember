package admin

import (
	"context"
	"encoding/json"
	"html/template"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.org/x/time/rate"

	"github.com/V1ct0reo/qmember/server/internal/auth"
	"github.com/V1ct0reo/qmember/server/internal/dataroot"
	"github.com/V1ct0reo/qmember/server/internal/sidecar"
)

// cheapParams keep the admin tests fast; the CLI test checks that real
// passwords get ADR 0007's parameters.
var cheapParams = auth.Params{MemoryKiB: 64, Time: 1, Threads: 1}

func setPassword(t *testing.T, e *env, pw string) {
	t.Helper()
	phc, err := auth.HashPasswordParams(pw, cheapParams)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.store.SetPassword(context.Background(), phc, e.clock.Now()); err != nil {
		t.Fatal(err)
	}
}

// browser keeps cookies the way a browser would, for one client address.
type browser struct {
	e       *env
	tls     bool
	remote  string
	cookies map[string]string
}

func newBrowser(e *env, tls bool) *browser {
	return &browser{e: e, tls: tls, remote: "192.0.2.1:1234", cookies: map[string]string{}}
}

func (b *browser) do(method, path string, form url.Values, mods ...func(*http.Request)) *httptest.ResponseRecorder {
	target := path
	if b.tls {
		target = "https://" + adminHost + path
	}
	var body io.Reader
	if form != nil {
		body = strings.NewReader(form.Encode())
	}
	req := httptest.NewRequest(method, target, body)
	req.Host = adminHost
	req.RemoteAddr = b.remote
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	for n, v := range b.cookies {
		req.AddCookie(&http.Cookie{Name: n, Value: v})
	}
	for _, m := range mods {
		m(req)
	}
	rec := b.e.serve(req)
	for _, c := range rec.Result().Cookies() {
		if c.MaxAge < 0 {
			delete(b.cookies, c.Name)
		} else {
			b.cookies[c.Name] = c.Value
		}
	}
	return rec
}

var csrfRe = regexp.MustCompile(`name="csrf" value="([^"]+)"`)

func csrfFrom(t *testing.T, body string) string {
	t.Helper()
	m := csrfRe.FindStringSubmatch(body)
	if m == nil {
		t.Fatalf("no CSRF token in:\n%s", body)
	}
	return m[1]
}

// loginBrowser logs in and returns the browser and the CSRF token of the
// admin page.
func loginBrowser(t *testing.T, e *env, pw string, tls bool) (*browser, string) {
	t.Helper()
	b := newBrowser(e, tls)
	rec := b.do("GET", "/admin/login", nil)
	rec = b.do("POST", "/admin/login", url.Values{"csrf": {csrfFrom(t, rec.Body.String())}, "password": {pw}})
	if rec.Code != 303 || rec.Header().Get("Location") != "/admin/" {
		t.Fatalf("login = %d %s", rec.Code, rec.Body)
	}
	rec = b.do("GET", "/admin/", nil)
	if rec.Code != 200 {
		t.Fatalf("admin page after login = %d", rec.Code)
	}
	return b, csrfFrom(t, rec.Body.String())
}

// login returns the session cookie's value.
func login(t *testing.T, e *env, pw string, tls bool) string {
	t.Helper()
	b, _ := loginBrowser(t, e, pw, tls)
	return b.cookies[sessionCookie]
}

func setCookieHeader(rec *httptest.ResponseRecorder, name string) string {
	for _, h := range rec.Header().Values("Set-Cookie") {
		if strings.HasPrefix(h, name+"=") {
			return h
		}
	}
	return ""
}

func TestAdminNoPassword(t *testing.T) {
	e := newEnv(t, dataroot.DefaultConfig())
	b := newBrowser(e, false)
	if rec := b.do("GET", "/admin/", nil); rec.Code != 303 || rec.Header().Get("Location") != "/admin/login" {
		t.Fatalf("admin page without a session = %d %v", rec.Code, rec.Header())
	}
	rec := b.do("GET", "/admin/login", nil)
	body := rec.Body.String()
	if rec.Code != 200 || !strings.Contains(body, "qmember admin set-password --data") || strings.Contains(body, `action="/admin/login"`) {
		t.Fatalf("login page without a password = %d\n%s", rec.Code, body)
	}
	rec = b.do("POST", "/admin/login", url.Values{"csrf": {"x"}, "password": {""}})
	if rec.Code != 403 || setCookieHeader(rec, sessionCookie) != "" {
		t.Fatalf("login without a password = %d", rec.Code)
	}
	b.cookies[loginCookie] = "made-up"
	rec = b.do("POST", "/admin/login", url.Values{"csrf": {auth.DeriveCSRF("made-up")}, "password": {"anything at all"}})
	if rec.Code != 403 || setCookieHeader(rec, sessionCookie) != "" || !strings.Contains(rec.Body.String(), "set-password") {
		t.Fatalf("login without a password, valid form = %d", rec.Code)
	}
}

func TestAdminLogin(t *testing.T) {
	e := newEnv(t, dataroot.DefaultConfig())
	const pw = "a long admin password"
	setPassword(t, e, pw)
	b := newBrowser(e, false)

	rec := b.do("GET", "/admin/login", nil)
	h := rec.Header()
	if rec.Code != 200 || h.Get("Content-Security-Policy") != AdminCSP || h.Get("Referrer-Policy") != "same-origin" ||
		h.Get("X-Content-Type-Options") != "nosniff" || h.Get("Cache-Control") != "no-store" ||
		!strings.HasPrefix(h.Get("Content-Type"), "text/html") {
		t.Fatalf("login page = %d %v", rec.Code, h)
	}
	body := rec.Body.String()
	if strings.Contains(body, "<script") || strings.Contains(body, "style=") || strings.Contains(body, "<style") {
		t.Fatal("inline script or style on the login page")
	}
	if !strings.Contains(body, "plain HTTP") {
		t.Fatal("no plain-HTTP notice")
	}
	lc := setCookieHeader(rec, loginCookie)
	for _, want := range []string{"HttpOnly", "SameSite=Strict", "Path=/"} {
		if !strings.Contains(lc, want) {
			t.Errorf("login cookie %q lacks %s", lc, want)
		}
	}
	if strings.Contains(lc, "Secure") || strings.Contains(lc, "Domain") {
		t.Errorf("login cookie over plain HTTP: %q", lc)
	}
	csrfFrom(t, body) // the form carries a token
	if strings.Contains(body, b.cookies[loginCookie]) {
		t.Fatal("the page shows the cookie value")
	}

	// No token, a wrong token, or a token without its cookie: refused.
	firstNonce := b.cookies[loginCookie]
	rec = b.do("POST", "/admin/login", url.Values{"password": {pw}})
	if rec.Code != 403 || setCookieHeader(rec, sessionCookie) != "" || !strings.Contains(rec.Body.String(), "expired") {
		t.Fatalf("login without CSRF token = %d", rec.Code)
	}
	if b.cookies[loginCookie] == firstNonce {
		t.Fatal("the refused form's cookie was kept")
	}
	csrfFrom(t, rec.Body.String()) // a fresh form
	rec = b.do("POST", "/admin/login", url.Values{"csrf": {auth.DeriveCSRF("another browser")}, "password": {pw}})
	if rec.Code != 403 || setCookieHeader(rec, sessionCookie) != "" {
		t.Fatalf("login with a foreign CSRF token = %d", rec.Code)
	}
	csrf := csrfFrom(t, rec.Body.String())
	other := newBrowser(e, false)
	if rec := other.do("POST", "/admin/login", url.Values{"csrf": {csrf}, "password": {pw}}); rec.Code != 403 || setCookieHeader(rec, sessionCookie) != "" {
		t.Fatalf("login with a token but without its cookie = %d", rec.Code)
	}

	// Wrong password.
	rec = b.do("POST", "/admin/login", url.Values{"csrf": {csrf}, "password": {pw + "!"}})
	if rec.Code != 401 || setCookieHeader(rec, sessionCookie) != "" || !strings.Contains(rec.Body.String(), "Wrong password") {
		t.Fatalf("wrong password = %d", rec.Code)
	}
	if rec := b.do("GET", "/admin/", nil); rec.Code != 303 {
		t.Fatalf("admin page after a wrong password = %d", rec.Code)
	}

	// Right password: a session cookie, HttpOnly, SameSite=Strict, Path=/,
	// not Secure over plain HTTP; the login cookie is cleared.
	rec = b.do("POST", "/admin/login", url.Values{"csrf": {csrf}, "password": {pw}})
	if rec.Code != 303 || rec.Header().Get("Location") != "/admin/" {
		t.Fatalf("login = %d %s", rec.Code, rec.Body)
	}
	sc := setCookieHeader(rec, sessionCookie)
	for _, want := range []string{"HttpOnly", "SameSite=Strict", "Path=/", "Max-Age=43200"} {
		if !strings.Contains(sc, want) {
			t.Errorf("session cookie %q lacks %s", sc, want)
		}
	}
	if strings.Contains(sc, "Secure") || strings.Contains(sc, "Domain") {
		t.Errorf("session cookie over plain HTTP: %q", sc)
	}
	if _, ok := b.cookies[loginCookie]; ok {
		t.Error("login cookie not cleared")
	}
	rec = b.do("GET", "/admin/", nil)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "Pair a phone") || rec.Header().Get("Content-Security-Policy") != AdminCSP {
		t.Fatalf("admin page = %d", rec.Code)
	}
	if rec := b.do("GET", "/admin/login", nil); rec.Code != 303 || rec.Header().Get("Location") != "/admin/" {
		t.Fatalf("login page while logged in = %d", rec.Code)
	}

	// A login from a browser that still has a session cookie gets a new
	// session ID and ends the old session (no session fixation).
	old := b.cookies[sessionCookie]
	f := newBrowser(e, false)
	csrf = csrfFrom(t, f.do("GET", "/admin/login", nil).Body.String())
	f.cookies[sessionCookie] = old
	if rec := f.do("POST", "/admin/login", url.Values{"csrf": {csrf}, "password": {pw}}); rec.Code != 303 {
		t.Fatalf("second login = %d", rec.Code)
	}
	if f.cookies[sessionCookie] == old || f.cookies[sessionCookie] == "" {
		t.Fatal("login kept the session ID")
	}
	if rec := b.do("GET", "/admin/", nil); rec.Code != 303 {
		t.Fatalf("the replaced session still works: %d", rec.Code)
	}
	if rec := f.do("GET", "/admin/", nil); rec.Code != 200 {
		t.Fatalf("the new session does not work: %d", rec.Code)
	}

	logs := e.logs.String()
	if strings.Contains(logs, pw) || !strings.Contains(logs, "admin login failed") || !strings.Contains(logs, "admin logged in") {
		t.Fatalf("log:\n%s", logs)
	}
}

var codeRe = regexp.MustCompile(`<p class="code">([0-9A-Z]{4}-[0-9A-Z]{4})</p>`)

// Every state change needs the session's synchroniser token (ADR 0007).
func TestAdminCSRF(t *testing.T) {
	e := newEnv(t, dataroot.DefaultConfig())
	const pw = "a long admin password"
	setPassword(t, e, pw)
	b, csrf := loginBrowser(t, e, pw, false)
	_, otherCSRF := loginBrowser(t, e, pw, false)
	active := func() *auth.ActiveCode {
		a, err := e.store.ActivePairingCode(context.Background(), e.clock.Now())
		if err != nil {
			t.Fatal(err)
		}
		return a
	}

	refused := func(what string, rec *httptest.ResponseRecorder) {
		t.Helper()
		if rec.Code != 403 {
			t.Errorf("%s: %d", what, rec.Code)
		}
		if active() != nil {
			t.Fatalf("%s: a pairing code was created", what)
		}
	}
	refused("no token", b.do("POST", "/admin/pairing-code", url.Values{}))
	refused("empty token", b.do("POST", "/admin/pairing-code", url.Values{"csrf": {""}}))
	refused("another session's token", b.do("POST", "/admin/pairing-code", url.Values{"csrf": {otherCSRF}}))
	refused("token in the query string", b.do("POST", "/admin/pairing-code?csrf="+url.QueryEscape(csrf), nil))
	// Cross-origin browser requests are refused even with the right token.
	refused("cross-site", b.do("POST", "/admin/pairing-code", url.Values{"csrf": {csrf}},
		func(r *http.Request) { r.Header.Set("Sec-Fetch-Site", "cross-site") }))
	refused("foreign origin", b.do("POST", "/admin/pairing-code", url.Values{"csrf": {csrf}},
		func(r *http.Request) { r.Header.Set("Origin", "http://attacker.example.invalid") }))

	// What a browser sends over plain HTTP to a LAN or overlay address: no
	// Sec-Fetch-Site (not a secure context), only Origin, which is the page's
	// own origin because the admin pages' Referrer-Policy is same-origin.
	if rec := b.do("POST", "/admin/pairing-code", url.Values{"csrf": {csrf}},
		func(r *http.Request) { r.Header.Set("Origin", "http://"+adminHost) }); rec.Code != 200 {
		t.Fatalf("same-origin POST without Sec-Fetch-Site = %d\n%s", rec.Code, rec.Body)
	}
	rec := b.do("POST", "/admin/pairing-code", url.Values{"csrf": {csrf}},
		func(r *http.Request) {
			r.Header.Set("Origin", "http://"+adminHost)
			r.Header.Set("Sec-Fetch-Site", "same-origin")
		})
	m := codeRe.FindStringSubmatch(rec.Body.String())
	if rec.Code != 200 || m == nil {
		t.Fatalf("create pairing code = %d\n%s", rec.Code, rec.Body)
	}
	if a := active(); a == nil || a.AttemptsLeft != 5 || !a.ExpiresAt.Equal(e.clock.Now().Add(10*time.Minute).Truncate(time.Second)) {
		t.Fatalf("active code = %+v", a)
	}
	if strings.Contains(e.logs.String(), m[1]) || strings.Contains(e.logs.String(), strings.ReplaceAll(m[1], "-", "")) {
		t.Fatal("the pairing code was logged")
	}
	// The admin page later says a code is active, without showing it.
	page := b.do("GET", "/admin/", nil).Body.String()
	if !strings.Contains(page, "A pairing code is active") || strings.Contains(page, m[1]) {
		t.Fatalf("admin page with an active code:\n%s", page)
	}
	// The code shown on the page pairs a phone.
	if rec := e.pair(m[1], "Pixel 8"); rec.Code != 201 {
		t.Fatalf("pairing with the page's code = %d", rec.Code)
	}
	if !strings.Contains(b.do("GET", "/admin/", nil).Body.String(), "No pairing code is active") {
		t.Fatal("the used code still shows as active")
	}

	// Revoke and logout need the token too.
	devs, _ := e.store.Devices(context.Background())
	if rec := b.do("POST", "/admin/devices/"+devs[0].ID+"/revoke", url.Values{"csrf": {otherCSRF}}); rec.Code != 403 {
		t.Fatalf("revoke without the token = %d", rec.Code)
	}
	if devs, _ := e.store.Devices(context.Background()); devs[0].Revoked() {
		t.Fatal("revoked without the token")
	}
	if rec := b.do("POST", "/admin/logout", url.Values{}); rec.Code != 403 {
		t.Fatalf("logout without the token = %d", rec.Code)
	}
	if rec := b.do("GET", "/admin/", nil); rec.Code != 200 {
		t.Fatal("logout without the token ended the session")
	}
	sess := b.cookies[sessionCookie]
	rec = b.do("POST", "/admin/logout", url.Values{"csrf": {csrf}})
	if rec.Code != 303 || rec.Header().Get("Location") != "/admin/login" {
		t.Fatalf("logout = %d", rec.Code)
	}
	if _, ok := b.cookies[sessionCookie]; ok {
		t.Fatal("logout kept the cookie")
	}
	stale := newBrowser(e, false)
	stale.cookies[sessionCookie] = sess
	if rec := stale.do("GET", "/admin/", nil); rec.Code != 303 {
		t.Fatalf("session after logout = %d", rec.Code)
	}
	// Without a session, a POST does nothing and goes to the login page.
	if rec := stale.do("POST", "/admin/pairing-code", url.Values{"csrf": {csrf}}); rec.Code != 303 || active() != nil {
		t.Fatalf("POST without a session = %d", rec.Code)
	}
}

// Revoking a device on the admin page stops its token at the next request.
func TestAdminRevokeDevice(t *testing.T) {
	e := newEnv(t, dataroot.DefaultConfig())
	e.s.handleDevice("GET /api/v1/test-probe", func(w http.ResponseWriter, r *http.Request) {})
	probe := func(tok string) int {
		req := httptest.NewRequest("GET", "/api/v1/test-probe", nil)
		req.Header.Set("Authorization", "Bearer "+tok)
		return e.serve(req).Code
	}
	var pr, keep PairResponse
	json.Unmarshal(e.pair(e.mint(), "Pixel 8").Body.Bytes(), &pr)
	json.Unmarshal(e.pair(e.mint(), "Tablet").Body.Bytes(), &keep)
	if probe(pr.Token) != 200 || probe(keep.Token) != 200 {
		t.Fatal("tokens do not work before revocation")
	}
	const pw = "a long admin password"
	setPassword(t, e, pw)
	b, csrf := loginBrowser(t, e, pw, false)
	page := b.do("GET", "/admin/", nil).Body.String()
	if !strings.Contains(page, "Pixel 8") || !strings.Contains(page, `action="/admin/devices/`+pr.Device.ID+`/revoke"`) {
		t.Fatalf("device list:\n%s", page)
	}
	rec := b.do("POST", "/admin/devices/"+pr.Device.ID+"/revoke", url.Values{"csrf": {csrf}})
	if rec.Code != 303 || rec.Header().Get("Location") != "/admin/" {
		t.Fatalf("revoke = %d %s", rec.Code, rec.Body)
	}
	if code := probe(pr.Token); code != 401 {
		t.Fatalf("revoked token = %d", code)
	}
	if code := probe(keep.Token); code != 200 {
		t.Fatalf("other token after revoke = %d", code)
	}
	page = b.do("GET", "/admin/", nil).Body.String()
	if !strings.Contains(page, "Revoked ") || strings.Contains(page, `action="/admin/devices/`+pr.Device.ID+`/revoke"`) {
		t.Fatalf("device list after revoke:\n%s", page)
	}
	if !strings.Contains(e.logs.String(), "device revoked") {
		t.Fatal("revocation not logged")
	}
	for _, id := range []string{"01M9NAMB64H3M6P0R2S8T4V5W7", "not-a-ulid"} {
		if rec := b.do("POST", "/admin/devices/"+id+"/revoke", url.Values{"csrf": {csrf}}); rec.Code != 404 {
			t.Errorf("revoke %s = %d", id, rec.Code)
		}
	}
}

func TestAdminSessionExpiry(t *testing.T) {
	e := newEnv(t, dataroot.DefaultConfig())
	const pw = "a long admin password"
	setPassword(t, e, pw)

	// Idle: 30 minutes without a request.
	b, _ := loginBrowser(t, e, pw, false)
	e.clock.Advance(29 * time.Minute)
	if rec := b.do("GET", "/admin/", nil); rec.Code != 200 {
		t.Fatalf("after 29 idle minutes = %d", rec.Code)
	}
	e.clock.Advance(30 * time.Minute)
	rec := b.do("GET", "/admin/", nil)
	if rec.Code != 303 || rec.Header().Get("Location") != "/admin/login" {
		t.Fatalf("after 30 idle minutes = %d", rec.Code)
	}
	if _, ok := b.cookies[sessionCookie]; ok {
		t.Fatal("the expired session's cookie was kept")
	}

	// Absolute: 12 hours after login, however active.
	b, _ = loginBrowser(t, e, pw, false)
	start := e.clock.Now()
	for e.clock.Now().Sub(start) < 12*time.Hour-20*time.Minute {
		e.clock.Advance(20 * time.Minute)
		if rec := b.do("GET", "/admin/", nil); rec.Code != 200 {
			t.Fatalf("active session refused after %v", e.clock.Now().Sub(start))
		}
	}
	e.clock.Advance(start.Add(12 * time.Hour).Sub(e.clock.Now()))
	if rec := b.do("GET", "/admin/", nil); rec.Code != 303 {
		t.Fatalf("session older than 12 hours = %d", rec.Code)
	}
}

// The Secure flag follows the connection: set over TLS (with the __Host-
// prefix), never over plain HTTP, and never because of a forwarding header.
func TestAdminCookieSecureOnlyOverTLS(t *testing.T) {
	e := newEnv(t, dataroot.DefaultConfig())
	const pw = "a long admin password"
	setPassword(t, e, pw)

	b := newBrowser(e, true)
	rec := b.do("GET", "/admin/login", nil)
	lc := setCookieHeader(rec, hostPrefix+loginCookie)
	if !strings.Contains(lc, "Secure") || !strings.Contains(lc, "Path=/") || strings.Contains(lc, "Domain") {
		t.Fatalf("TLS login cookie %q", lc)
	}
	if strings.Contains(rec.Body.String(), "plain HTTP") {
		t.Fatal("plain-HTTP notice over TLS")
	}
	rec = b.do("POST", "/admin/login", url.Values{"csrf": {csrfFrom(t, rec.Body.String())}, "password": {pw}})
	sc := setCookieHeader(rec, hostPrefix+sessionCookie)
	if rec.Code != 303 || !strings.Contains(sc, "Secure") || !strings.Contains(sc, "HttpOnly") || !strings.Contains(sc, "SameSite=Strict") {
		t.Fatalf("TLS session cookie: %d %q", rec.Code, sc)
	}
	if rec := b.do("GET", "/admin/", nil); rec.Code != 200 {
		t.Fatalf("TLS admin page = %d", rec.Code)
	}
	// The session cookie under its plain-HTTP name does nothing over TLS.
	renamed := newBrowser(e, true)
	renamed.cookies[sessionCookie] = b.cookies[hostPrefix+sessionCookie]
	if rec := renamed.do("GET", "/admin/", nil); rec.Code != 303 {
		t.Fatalf("plain-named cookie over TLS = %d", rec.Code)
	}

	// Plain HTTP that claims to have been forwarded from HTTPS: no Secure.
	p := newBrowser(e, false)
	rec = p.do("GET", "/admin/login", nil, func(r *http.Request) {
		r.Header.Set("X-Forwarded-Proto", "https")
		r.Header.Set("X-Forwarded-Ssl", "on")
		r.Header.Set("Forwarded", "proto=https")
	})
	lc = setCookieHeader(rec, loginCookie)
	if lc == "" || strings.Contains(lc, "Secure") || setCookieHeader(rec, hostPrefix+loginCookie) != "" {
		t.Fatalf("forwarded-header login cookie %q", lc)
	}
}

func TestAdminLoginRateLimit(t *testing.T) {
	e := newEnv(t, dataroot.DefaultConfig(), func(o *Options) {
		o.LoginRate, o.LoginBurst = rate.Every(time.Minute), 2
	})
	const pw = "a long admin password"
	setPassword(t, e, pw)
	b := newBrowser(e, false)
	csrf := csrfFrom(t, b.do("GET", "/admin/login", nil).Body.String())
	for i := 0; i < 2; i++ {
		if rec := b.do("POST", "/admin/login", url.Values{"csrf": {csrf}, "password": {"wrong password " + strconv.Itoa(i)}}); rec.Code != 401 {
			t.Fatalf("wrong #%d = %d", i+1, rec.Code)
		}
	}
	rec := b.do("POST", "/admin/login", url.Values{"csrf": {csrf}, "password": {pw}})
	if rec.Code != 429 || setCookieHeader(rec, sessionCookie) != "" {
		t.Fatalf("over the limit = %d", rec.Code)
	}
	if ra, err := strconv.Atoi(rec.Header().Get("Retry-After")); err != nil || ra < 1 {
		t.Fatalf("Retry-After %q", rec.Header().Get("Retry-After"))
	}
	// Another client is not affected.
	o := newBrowser(e, false)
	o.remote = "192.0.2.99:5555"
	oc := csrfFrom(t, o.do("GET", "/admin/login", nil).Body.String())
	if rec := o.do("POST", "/admin/login", url.Values{"csrf": {oc}, "password": {pw}}); rec.Code != 303 {
		t.Fatalf("other client = %d", rec.Code)
	}
	e.clock.Advance(time.Minute)
	if rec := b.do("POST", "/admin/login", url.Values{"csrf": {csrf}, "password": {pw}}); rec.Code != 303 {
		t.Fatalf("after the wait = %d", rec.Code)
	}
}

func adminExampleMemories() []*sidecar.Memory {
	p := func(s string) *string { return &s }
	return []*sidecar.Memory{
		{
			Schema: sidecar.SchemaMemoryV1, ID: "01M9NB4PXRV8N2QK4R7T1W9XAB", Slug: "20261212-7Q2M9XHP4RT0M",
			SHA256:       "26b6da4aac54c89cc177f7fa80c006b4cb584fee539aa0b80b5f57f7916b1c07",
			OriginalFile: "media/2026/12/01M9NB4PXRV8N2QK4R7T1W9XAB/original.mp4",
			Kind:         "video", ContentType: "video/mp4", ProbedContainer: "mp4/hevc/aac", SizeBytes: 6913442816,
			Title: "Grandpa tells the 1963 winter story", RecordedAt: p("2026-12-12T15:04:12+01:00"),
			RecordedAtPrecision: "exact", IngestedAt: "2026-12-12T15:40:03+01:00", UploadedBy: "owner",
			Groups:    []string{},
			LinkState: sidecar.LinkState{State: "active", ChangedAt: "2026-12-12T15:40:03+01:00"},
		},
		{
			Schema: sidecar.SchemaMemoryV1, ID: "01M9QATDR5B4C6D8E2F1G3H5J7", Slug: "19870600-4K8D2W5NB3XG4",
			SHA256:       "a45c752bf627e429e5508fb6b4ddcaa7f8c8119457fdb1dde29f8233ecb18c7f",
			OriginalFile: "media/2026/12/01M9QATDR5B4C6D8E2F1G3H5J7/original.m4a",
			Kind:         "audio", ContentType: "audio/mp4", ProbedContainer: "mp4/none/aac", SizeBytes: 28710512,
			Title: "", RecordedAt: p("1987-06-01T00:00:00+02:00"),
			RecordedAtPrecision: "month", IngestedAt: "2026-12-13T10:12:55+01:00", UploadedBy: "owner",
			Groups: []string{},
			LinkState: sidecar.LinkState{State: "removed", ChangedAt: "2026-12-13T11:00:00+01:00",
				NoticeText: "This memory was removed by the family."},
		},
	}
}

func TestAdminDashboardLists(t *testing.T) {
	e := newEnv(t, dataroot.DefaultConfig())
	ctx := context.Background()
	if err := e.ix.Rebuild(ctx, adminExampleMemories()); err != nil {
		t.Fatal(err)
	}
	var a, z PairResponse
	json.Unmarshal(e.pair(e.mint(), "Pixel 8").Body.Bytes(), &a)
	json.Unmarshal(e.pair(e.mint(), `<b>Tablet</b> & "co"`).Body.Bytes(), &z)
	e.store.Touch(ctx, a.Device.ID, e.clock.Now(), "qmember-app/0.1.0 (android; api v1)")
	e.store.Revoke(ctx, z.Device.ID, e.clock.Now())
	const pw = "a long admin password"
	setPassword(t, e, pw)
	b, _ := loginBrowser(t, e, pw, false)
	page := b.do("GET", "/admin/", nil).Body.String()
	for _, want := range []string{
		"Grandpa tells the 1963 winter story", "December 2026", // title, with the date below
		"June 1987", "(removed)", // no title: the date is the heading
		"20261212-7Q2M9XHP4RT0M", "19870600-4K8D2W5NB3XG4",
		`href="http://dev.example.invalid:8780/m/20261212-7Q2M9XHP4RT0M"`, `rel="noreferrer"`,
		"Pixel 8", "qmember-app/0.1.0 (android; api v1)",
		"&lt;b&gt;Tablet&lt;/b&gt; &amp; &#34;co&#34;", "Revoked ",
	} {
		if !strings.Contains(page, want) {
			t.Errorf("admin page lacks %q", want)
		}
	}
	if strings.Contains(page, "<b>Tablet</b>") {
		t.Error("a device name was rendered as HTML")
	}
	if strings.Contains(page, "<script") || strings.Contains(page, "style=") {
		t.Error("inline script or style")
	}
}

// ENGINEERING.md §3: every admin template renders, given representative data.
func TestAdminTemplatesRender(t *testing.T) {
	e := newEnv(t, dataroot.DefaultConfig())
	full := pageData{PlainHTTP: true, LoggedIn: true, CSRF: "token",
		NewCode: "ABCD-EFGH", NewCodeExpires: "2026-12-12 15:40",
		Devices: []deviceRow{{ID: "01M9NAMB64H3M6P0R2S8T4V5W7", Name: "Pixel 8", PairedAt: "2026-12-12 15:31", LastSeen: "never"},
			{ID: "01M9NAMB64H3M6P0R2S8T4V5W8", Name: "Old", Revoked: true, RevokedAt: "2026-12-12 16:00"}},
		Memories: []memoryRow{{Heading: "A title", Date: "June 1987", Slug: "19870600-4K8D2W5NB3XG4", PageURL: "http://dev.example.invalid:8780/m/19870600-4K8D2W5NB3XG4"},
			{Heading: "Date unknown", Slug: "00000000-0000000000000", PageURL: "http://x/m/0", Removed: true}}}
	p := e.s.pages
	cases := map[string]struct {
		tmpl *template.Template
		d    pageData
		want string
	}{
		"login, no password": {p.login, pageData{NoPassword: true}, "set-password"},
		"login, form":        {p.login, pageData{CSRF: "t", Message: "Wrong password."}, "Wrong password."},
		"dashboard, full":    {p.dashboard, full, "ABCD-EFGH"},
		"dashboard, active":  {p.dashboard, pageData{LoggedIn: true, Active: &activeRow{Expires: "15:40", AttemptsLeft: 3}}, "3 of 5 tries"},
		"dashboard, empty":   {p.dashboard, pageData{LoggedIn: true}, "No phone is paired yet."},
		"message":            {p.message, pageData{Heading: "Request refused", Message: "Nope."}, "Nope."},
	}
	for name, c := range cases {
		rec := httptest.NewRecorder()
		e.s.render(rec, 200, c.tmpl, c.d)
		if rec.Code != 200 || !strings.Contains(rec.Body.String(), c.want) || !strings.Contains(rec.Body.String(), "</html>") {
			t.Errorf("%s: %d\n%s", name, rec.Code, rec.Body)
		}
	}
}

func TestAdminRoutes(t *testing.T) {
	e := newEnv(t, dataroot.DefaultConfig())
	b := newBrowser(e, false)
	if rec := b.do("GET", "/admin", nil); rec.Code != 303 || rec.Header().Get("Location") != "/admin/" {
		t.Fatalf("GET /admin = %d %v", rec.Code, rec.Header())
	}
	if rec := b.do("GET", "/admin/nothing", nil); rec.Code != 404 || rec.Header().Get("Content-Security-Policy") != AdminCSP {
		t.Fatalf("unknown admin path = %d", rec.Code)
	}
	for _, p := range []string{"/admin/logout", "/admin/pairing-code", "/admin/devices/01M9NAMB64H3M6P0R2S8T4V5W7/revoke"} {
		if rec := b.do("GET", p, nil); rec.Code != 405 || rec.Header().Get("Allow") != "POST" {
			t.Errorf("GET %s = %d %v", p, rec.Code, rec.Header())
		}
	}
	if rec := b.do("POST", "/admin/", url.Values{}); rec.Code != 405 {
		t.Errorf("POST /admin/ = %d", rec.Code)
	}
	rec := b.do("GET", "/admin/static/admin.css", nil)
	if rec.Code != 200 || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/css") || !strings.Contains(rec.Body.String(), "--accent") {
		t.Fatalf("stylesheet = %d %v", rec.Code, rec.Header())
	}
	// The icons every page links to (nosniff is set, so the type must be right).
	for p, typ := range map[string]string{"/admin/static/icon.svg": "image/svg+xml", "/admin/static/touch-icon.png": "image/png"} {
		if rec := b.do("GET", p, nil); rec.Code != 200 || rec.Header().Get("Content-Type") != typ {
			t.Errorf("GET %s = %d %q", p, rec.Code, rec.Header().Get("Content-Type"))
		}
		if page := b.do("GET", "/admin/login", nil).Body.String(); !strings.Contains(page, `href="`+p+`"`) {
			t.Errorf("the login page does not link to %s", p)
		}
	}
	for _, p := range []string{"/admin/static/nope.css", "/admin/static/.hidden", "/admin/static/"} {
		if rec := b.do("GET", p, nil); rec.Code != 404 {
			t.Errorf("GET %s = %d", p, rec.Code)
		}
	}
}
