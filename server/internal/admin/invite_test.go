package admin

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"image"
	"image/color"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	qr "github.com/piglig/go-qr"
	"golang.org/x/time/rate"

	"github.com/V1ct0reo/qmember/server/internal/auth"
	"github.com/V1ct0reo/qmember/server/internal/dataroot"
)

// inviteConfig has a usable invite address: a host name with a private
// suffix (OPEN-QUESTIONS #28 (b)).
func inviteConfig() dataroot.Config {
	cfg := testConfig()
	cfg.AdminBaseURL = "http://box.lan:8781"
	return cfg
}

// The invite address (api.md §3.11): from admin_base_url, else the first
// admin listen address, never from Host; loopback, wildcard and hosts the
// app refuses over plain HTTP are refused with a reason.
func TestInviteAddressRules(t *testing.T) {
	ok := []string{
		"http://box.lan:8781", "http://nas.local:8781", "http://box.home.arpa:8781", "http://srv.internal",
		"http://peer-1.netbird.cloud:8781", "http://BOX.LAN.:8781", "http://10.1.2.3:8781", "http://172.16.0.5:8781",
		"http://192.168.10.20:8781", "http://100.64.0.10:8781", "http://[fd00::1]:8781",
		"https://admin.example.invalid", "https://203.0.113.7",
	}
	for _, b := range ok {
		if p := CheckInviteBase(b); p != "" {
			t.Errorf("CheckInviteBase(%q) = %q", b, p)
		}
	}
	bad := map[string]string{
		"http://127.0.0.1:8781":           "loopback",
		"http://[::1]:8781":               "loopback",
		"https://127.0.0.1:8781":          "loopback",
		"http://localhost:8781":           "this machine",
		"http://app.localhost:8781":       "this machine",
		"http://0.0.0.0:8781":             "wildcard",
		"http://[::]:8781":                "wildcard",
		"http://203.0.113.7:8781":         "not a private",
		"http://169.254.1.1:8781":         "not a private",
		"http://dev.example.invalid:8781": "must end in",
		"http://lan:8781":                 "must end in",
		"http://box.lan.example.com:8781": "must end in",
		"http://netbird.cloud:8781":       "must end in",
		"ftp://box.lan":                   "not an http",
		"http://":                         "not an http",
	}
	for b, want := range bad {
		if p := CheckInviteBase(b); !strings.Contains(p, want) {
			t.Errorf("CheckInviteBase(%q) = %q, want it to say %q", b, p, want)
		}
	}
	// Where the base comes from.
	cfg := testConfig()
	if base, p := InviteBase(cfg, nil); base != "" || !strings.Contains(p, "admin_base_url") {
		t.Errorf("no address: %q %q", base, p)
	}
	cfg.AdminListen = []string{"127.0.0.1:8781"}
	if base, p := InviteBase(cfg, nil); base != "http://127.0.0.1:8781" || !strings.Contains(p, "loopback") || !strings.Contains(p, "admin_base_url") {
		t.Errorf("loopback listen: %q %q", base, p)
	}
	cfg.AdminListen = []string{"100.64.0.10:0", "127.0.0.1:8781"}
	if base, p := InviteBase(cfg, []string{"100.64.0.10:40123"}); base != "http://100.64.0.10:40123" || p != "" {
		t.Errorf("bound port: %q %q", base, p)
	}
	cfg.AdminListen = []string{"[fd00::1]:8781"}
	if base, p := InviteBase(cfg, nil); base != "http://[fd00::1]:8781" || p != "" {
		t.Errorf("IPv6 listen: %q %q", base, p)
	}
	cfg.AdminBaseURL = "http://box.lan:8781"
	if base, p := InviteBase(cfg, []string{"127.0.0.1:1"}); base != "http://box.lan:8781" || p != "" {
		t.Errorf("admin_base_url wins: %q %q", base, p)
	}
	// The request's Host never matters: the admin page shows the configured
	// address whatever the browser used.
	e := newEnv(t, inviteConfig())
	setPassword(t, e, "a long admin password")
	b, _ := loginBrowser(t, e, "a long admin password", false)
	page := b.do("GET", "/admin/", nil, func(r *http.Request) { r.Host = "127.0.0.1:8781" }).Body.String()
	if !strings.Contains(page, "<code>http://box.lan:8781</code>") || strings.Contains(page, "127.0.0.1") {
		t.Fatalf("admin page:\n%s", page)
	}
}

func (e *env) invitePage(token string, mods ...func(*http.Request)) *httptest.ResponseRecorder {
	req := httptest.NewRequest("GET", "/invite/"+token, nil)
	req.Host = adminHost
	for _, m := range mods {
		m(req)
	}
	return e.serve(req)
}

func (e *env) mintInvite(handle string, days int) string {
	e.t.Helper()
	ctx := context.Background()
	if _, found, _ := e.store.Member(ctx, handle); !found {
		if _, err := e.store.CreateMember(ctx, handle, strings.ToUpper(handle[:1])+handle[1:], e.clock.Now()); err != nil {
			e.t.Fatal(err)
		}
	}
	tok, _, err := e.store.MintInvite(ctx, handle, days, e.clock.Now())
	if err != nil {
		e.t.Fatal(err)
	}
	return tok
}

var appLinkRe = regexp.MustCompile(`href="(qmember-dev://[^"]+)"`)

// The landing page (api.md §3.11): who is invited, the deep link, the
// fallback; the admin plane's headers; one 404 for every unusable invite;
// opening it doesn't use the invite up; the token never reaches the log.
func TestInviteLandingPage(t *testing.T) {
	e := newEnv(t, inviteConfig())
	e.store.RenameMember(context.Background(), "owner", "Grandpa")
	tok := e.mintInvite("anna", 7)

	for _, method := range []string{"GET", "HEAD"} {
		req := httptest.NewRequest(method, "/invite/"+tok, nil)
		rec := e.serve(req)
		if rec.Code != 200 {
			t.Fatalf("%s = %d", method, rec.Code)
		}
		h := rec.Header()
		for k, want := range map[string]string{
			"Content-Security-Policy": AdminCSP, "Cache-Control": "no-store", "Referrer-Policy": "no-referrer",
			"X-Content-Type-Options": "nosniff", "X-Robots-Tag": "noindex", "Content-Type": "text/html; charset=utf-8",
		} {
			if h.Get(k) != want {
				t.Errorf("%s: %s = %q, want %q", method, k, h.Get(k), want)
			}
		}
	}
	page := e.invitePage(tok).Body.String()
	for _, want := range []string{"You're invited, Anna", "Grandpa invites you", "Open in Qmember",
		"<code>http://box.lan:8781</code>", "works once"} {
		if !strings.Contains(page, want) {
			t.Errorf("page lacks %q:\n%s", want, page)
		}
	}
	if strings.Contains(strings.ToLower(page), "<script") || strings.Contains(page, "style=") {
		t.Fatal("the page has script or inline style")
	}
	m := appLinkRe.FindStringSubmatch(page)
	if m == nil {
		t.Fatalf("no deep link:\n%s", page)
	}
	u, err := url.Parse(html.UnescapeString(m[1]))
	if err != nil || u.Scheme != "qmember-dev" || u.Host != "join" || u.Query().Get("server") != "http://box.lan:8781" ||
		u.Query().Get("invite") != tok {
		t.Fatalf("deep link %q: %+v %v", m[1], u, err)
	}
	if !strings.Contains(m[1], "server=http%3A%2F%2Fbox.lan%3A8781") {
		t.Fatalf("server is not percent-encoded: %s", m[1])
	}
	// The scheme is configurable (production builds).
	cfg := inviteConfig()
	cfg.InviteAppScheme = "qmember"
	e2 := newEnv(t, cfg)
	tok2 := e2.mintInvite("anna", 7)
	if !strings.Contains(e2.invitePage(tok2).Body.String(), `href="qmember://join?server=`) {
		t.Fatal("invite_app_scheme not used")
	}

	// Opening the page did not use the invite.
	if _, _, err := e.store.LookupInvite(context.Background(), tok, e.clock.Now()); err != nil {
		t.Fatalf("the page used the invite up: %v", err)
	}

	// Every unusable invite gets the same page and status.
	gone := e.invitePage("qmi_" + strings.Repeat("A", 43))
	if gone.Code != 404 || !strings.Contains(gone.Body.String(), "This invite no longer works") || gone.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("unknown invite = %d\n%s", gone.Code, gone.Body)
	}
	used := e.mintInvite("ben", 7)
	if rec := e.pairInvite(used, "Ben's phone"); rec.Code != 201 {
		t.Fatalf("pairing = %d %s", rec.Code, rec.Body)
	}
	expired := e.mintInvite("carla", 1)
	revoked := e.mintInvite("dora", 7)
	for _, inv := range mustOpenInvites(t, e) {
		if inv.Member == "dora" {
			e.store.RevokeInvite(context.Background(), inv.ID, e.clock.Now())
		}
	}
	memberGone := e.mintInvite("ed", 7)
	e.store.RevokeMember(context.Background(), "ed", e.clock.Now())
	e.clock.Advance(24 * time.Hour)
	for name, tk := range map[string]string{"used": used, "expired": expired, "revoked": revoked, "member revoked": memberGone,
		"malformed": "not-a-token", "device token shape": "qmd_" + strings.Repeat("A", 43)} {
		rec := e.invitePage(tk)
		if rec.Code != 404 || rec.Body.String() != gone.Body.String() {
			t.Errorf("%s: %d, not the uniform page", name, rec.Code)
		}
	}
	// Other methods: 405.
	for _, method := range []string{"POST", "PUT", "DELETE"} {
		req := httptest.NewRequest(method, "/invite/"+tok, nil)
		if rec := e.serve(req); rec.Code != 405 || rec.Header().Get("Allow") != "GET, HEAD" {
			t.Errorf("%s = %d %q", method, rec.Code, rec.Header().Get("Allow"))
		}
	}
	// No token, of any of these invites, reached the log; the paths were
	// logged redacted.
	logs := e.logs.String()
	for _, tk := range []string{tok, used, expired, revoked, memberGone} {
		if strings.Contains(logs, tk[4:16]) {
			t.Fatalf("an invite token reached the log:\n%s", logs)
		}
	}
	if !strings.Contains(logs, "path=/invite/…") {
		t.Fatalf("the invite page is not in the access log, redacted:\n%s", logs)
	}
}

func mustOpenInvites(t *testing.T, e *env) []auth.Invite {
	t.Helper()
	invs, err := e.store.OpenInvites(context.Background(), e.clock.Now())
	if err != nil {
		t.Fatal(err)
	}
	return invs
}

func TestRedactAdminPath(t *testing.T) {
	tok := "qmi_" + strings.Repeat("x", 43)
	for in, want := range map[string]string{
		"/invite/" + tok:             "/invite/…",
		"/invite/" + tok + "/x":      "/invite/…",
		"/invite":                    "/invite/…",
		"/api/v1/memories":           "/api/v1/memories",
		"/api/v1/x/" + tok:           "/api/v1/x/…",
		"/admin/qmd_abc/y":           "/admin/…/y",
		"/admin/members/anna/rename": "/admin/members/anna/rename",
	} {
		if got := redactAdminPath(in); got != want {
			t.Errorf("redactAdminPath(%q) = %q, want %q", in, got, want)
		}
	}
}

// The landing page is rate-limited per client address.
func TestInvitePageRateLimit(t *testing.T) {
	e := newEnv(t, inviteConfig(), func(o *Options) { o.InviteRate, o.InviteBurst = rate.Every(time.Minute), 3 })
	tok := e.mintInvite("anna", 7)
	from := func(addr string) func(*http.Request) { return func(r *http.Request) { r.RemoteAddr = addr } }
	for i := 0; i < 3; i++ {
		if rec := e.invitePage(tok, from("192.0.2.7:1")); rec.Code != 200 {
			t.Fatalf("request %d = %d", i, rec.Code)
		}
	}
	rec := e.invitePage(tok, from("192.0.2.7:2"))
	if rec.Code != 429 || rec.Header().Get("Retry-After") == "" || !strings.Contains(rec.Body.String(), "Please wait") ||
		rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("over the limit = %d %v", rec.Code, rec.Header())
	}
	if rec := e.invitePage(tok, from("192.0.2.8:1")); rec.Code != 200 {
		t.Fatalf("another client = %d", rec.Code)
	}
}

// pairInvite pairs with an invite over HTTP.
func (e *env) pairInvite(token, name string) *httptest.ResponseRecorder {
	b, _ := json.Marshal(map[string]any{"invite": token, "device_name": name})
	return e.serve(pairReq(string(b)))
}

// Pairing with an invite (api.md §3.2): 201 with the member; single use,
// also under concurrency; one 401 for every unusable invite; code and
// invite are exclusive; the token is never logged.
func TestPairWithInvite(t *testing.T) {
	e := newEnv(t, inviteConfig())
	tok := e.mintInvite("anna", 7)
	rec := e.pairInvite(tok, "Anna's Pixel")
	if rec.Code != 201 {
		t.Fatalf("pair = %d %s", rec.Code, rec.Body)
	}
	var pr PairResponse
	json.Unmarshal(rec.Body.Bytes(), &pr)
	if pr.Member != (MemberObject{"anna", "Anna", "member"}) || pr.Device.Name != "Anna's Pixel" || !auth.WellFormedToken(pr.Token) ||
		pr.ViewerBaseURL != "http://dev.example.invalid:8780" {
		t.Fatalf("pair response = %+v", pr)
	}
	if rec := e.api(pr.Token, "GET", "/api/v1/me", ""); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"handle":"anna"`) {
		t.Fatalf("me = %d %s", rec.Code, rec.Body)
	}
	// The typed code's answer carries the member too.
	var cp PairResponse
	json.Unmarshal(e.pair(e.mint(), "Owner's phone").Body.Bytes(), &cp)
	if cp.Member != (MemberObject{"owner", "Owner", "owner"}) {
		t.Fatalf("code pairing's member = %+v", cp.Member)
	}

	// Every unusable invite: the same 401.
	expired := e.mintInvite("ben", 1)
	e.clock.Advance(24 * time.Hour)
	var first string
	for name, tk := range map[string]string{"used": tok, "expired": expired, "wrong": "qmi_" + strings.Repeat("B", 43),
		"malformed": "qmi_short", "empty": ""} {
		rec := e.pairInvite(tk, "x")
		code, _ := errCode(t, rec)
		if rec.Code != 401 || code != "invite_invalid" || rec.Header().Get("WWW-Authenticate") != "" {
			t.Errorf("%s: %d %s", name, rec.Code, code)
		}
		if first == "" {
			first = rec.Body.String()
		} else if rec.Body.String() != first {
			t.Errorf("%s: a different body", name)
		}
	}
	// Code and invite together, or neither: 400.
	for body, field := range map[string]string{
		`{"code": "ABCD-EFGH", "invite": "qmi_x"}`: "invite",
		`{"device_name": "x"}`:                     "code",
		`{"code": null, "invite": null}`:           "code",
		`{"invite": 5}`:                            "invite",
	} {
		rec := e.serve(pairReq(body))
		code, details := errCode(t, rec)
		if rec.Code != 400 || code != "invalid_request" || details["field"] != field {
			t.Errorf("%s = %d %s %v", body, rec.Code, code, details)
		}
	}
	// Concurrency: one winner.
	race := e.mintInvite("carla", 7)
	var wg sync.WaitGroup
	var mu sync.Mutex
	statuses := map[int]int{}
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			b, _ := json.Marshal(map[string]any{"invite": race, "device_name": "p" + strconv.Itoa(i)})
			req := pairReq(string(b))
			req.RemoteAddr = fmt.Sprintf("192.0.2.%d:1", 10+i)
			rec := e.serve(req)
			mu.Lock()
			statuses[rec.Code]++
			mu.Unlock()
		}(i)
	}
	wg.Wait()
	if statuses[201] != 1 || statuses[401] != 11 {
		t.Fatalf("concurrent redemptions: %v", statuses)
	}
	logs := e.logs.String()
	for _, tk := range []string{tok, race, pr.Token} {
		if strings.Contains(logs, tk[4:16]) {
			t.Fatalf("a token reached the log:\n%s", logs)
		}
	}
}

// Codes and invites share the pairing rate limit.
func TestPairInviteRateLimit(t *testing.T) {
	e := newEnv(t, inviteConfig(), func(o *Options) { o.PairRate, o.PairBurst = rate.Every(time.Minute), 2 })
	e.pairInvite("qmi_"+strings.Repeat("C", 43), "x")
	e.serve(pairReq(`{"code": "ABCD-EFGH"}`))
	rec := e.pairInvite(e.mintInvite("anna", 7), "x")
	if code, _ := errCode(t, rec); rec.Code != 429 || code != "rate_limited" || rec.Header().Get("Retry-After") == "" {
		t.Fatalf("third attempt = %d %s", rec.Code, code)
	}
}

// svgModules turns the admin page's QR SVG back into a module grid.
var svgRunRe = regexp.MustCompile(`M(\d+) (\d+)h(\d+)v1h-(\d+)z`)
var svgViewRe = regexp.MustCompile(`viewBox="0 0 (\d+) (\d+)"`)

func svgImage(t *testing.T, svg string) image.Image {
	t.Helper()
	vb := svgViewRe.FindStringSubmatch(svg)
	if vb == nil {
		t.Fatalf("no viewBox: %s", svg)
	}
	n, _ := strconv.Atoi(vb[1])
	const scale = 8
	img := image.NewGray(image.Rect(0, 0, n*scale, n*scale))
	for i := range img.Pix {
		img.Pix[i] = 0xff
	}
	for _, m := range svgRunRe.FindAllStringSubmatch(svg, -1) {
		x, _ := strconv.Atoi(m[1])
		y, _ := strconv.Atoi(m[2])
		w, _ := strconv.Atoi(m[3])
		for dx := 0; dx < w*scale; dx++ {
			for dy := 0; dy < scale; dy++ {
				img.SetGray(x*scale+dx, y*scale+dy, color.Gray{})
			}
		}
	}
	return img
}

// The QR code the admin page shows decodes to exactly the invite link, with
// the 4-module quiet zone (ADR 0014's one encoder, ADR 0023 §2).
func TestInviteQRDecodes(t *testing.T) {
	link := "http://box.lan:8781/invite/qmi_" + strings.Repeat("Ab3-_", 8) + "xyz"
	svg, err := QRSVG(link)
	if err != nil {
		t.Fatal(err)
	}
	s := string(svg)
	if strings.Contains(s, "style") || strings.Contains(s, "script") || !strings.HasPrefix(s, "<svg") {
		t.Fatalf("svg = %s", s)
	}
	got, err := qr.Decode(svgImage(t, s))
	if err != nil || got != link {
		t.Fatalf("decoded %q, %v", got, err)
	}
	mods, _ := QRModules(link)
	if vb := svgViewRe.FindStringSubmatch(s); vb[1] != strconv.Itoa(len(mods)+8) {
		t.Fatalf("viewBox %s for %d modules", vb[1], len(mods))
	}
	term, err := QRTerminal(link)
	if err != nil || strings.Count(term, "\n") != (len(mods)+8+1)/2 {
		t.Fatalf("terminal QR: %d lines, %v", strings.Count(term, "\n"), err)
	}
}

// The admin page: members (create, rename, revoke), invites (create with the
// link and QR shown once, list, revoke), the pairing code's member, and the
// devices' members.
func TestAdminMembersAndInvites(t *testing.T) {
	e := newEnv(t, inviteConfig())
	const pw = "a long admin password"
	setPassword(t, e, pw)
	b, csrf := loginBrowser(t, e, pw, false)
	post := func(path string, form url.Values) *httptest.ResponseRecorder {
		form.Set("csrf", csrf)
		return b.do("POST", path, form)
	}
	if rec := post("/admin/members", url.Values{"handle": {"anna"}, "display_name": {"  Anna  "}}); rec.Code != 303 {
		t.Fatalf("create member = %d %s", rec.Code, rec.Body)
	}
	for _, c := range []struct {
		form url.Values
		code int
		want string
	}{
		{url.Values{"handle": {"anna"}, "display_name": {"Again"}}, 409, "never reused"},
		{url.Values{"handle": {"Anna B"}, "display_name": {"x"}}, 400, "lowercase letter"},
		{url.Values{"handle": {"ben"}, "display_name": {""}}, 400, "1 to 64"},
	} {
		if rec := post("/admin/members", c.form); rec.Code != c.code || !strings.Contains(rec.Body.String(), c.want) {
			t.Errorf("create %v = %d", c.form, rec.Code)
		}
	}
	if rec := post("/admin/members/anna/rename", url.Values{"display_name": {"Anna S."}}); rec.Code != 303 {
		t.Fatalf("rename = %d", rec.Code)
	}
	if m, _, _ := e.store.Member(context.Background(), "anna"); m.DisplayName != "Anna S." {
		t.Fatalf("member = %+v", m)
	}

	// An invite: link and QR once, then only listed.
	rec := post("/admin/invites", url.Values{"member": {"anna"}, "days": {"3"}})
	page := rec.Body.String()
	link := regexp.MustCompile(`<p class="link">([^<]+)</p>`).FindStringSubmatch(page)
	if rec.Code != 200 || link == nil || !strings.HasPrefix(link[1], "http://box.lan:8781/invite/qmi_") || !strings.Contains(page, `<svg xmlns="http://www.w3.org/2000/svg" class="qr"`) {
		t.Fatalf("create invite = %d\n%s", rec.Code, page)
	}
	svg := regexp.MustCompile(`<svg[^>]*class="qr".*?</svg>`).FindString(page)
	if got, err := qr.Decode(svgImage(t, svg)); err != nil || got != link[1] {
		t.Fatalf("the page's QR decodes to %q, %v", got, err)
	}
	tok := strings.TrimPrefix(link[1], "http://box.lan:8781/invite/")
	if strings.Contains(e.logs.String(), tok[4:16]) {
		t.Fatal("the invite token was logged")
	}
	page = b.do("GET", "/admin/", nil).Body.String()
	if strings.Contains(page, tok) || !strings.Contains(page, "Open invite for") || !strings.Contains(page, "Anna S. (anna)") {
		t.Fatalf("admin page after the invite:\n%s", page)
	}
	invs := mustOpenInvites(t, e)
	if len(invs) != 1 || !invs[0].ExpiresAt.Equal(e.clock.Now().Add(72*time.Hour).Truncate(time.Second)) {
		t.Fatalf("open invites = %+v", invs)
	}
	for _, days := range []string{"0", "31", "x"} {
		if rec := post("/admin/invites", url.Values{"member": {"anna"}, "days": {days}}); rec.Code != 400 {
			t.Errorf("days %s = %d", days, rec.Code)
		}
	}
	if rec := post("/admin/invites", url.Values{"member": {"nobody"}}); rec.Code != 400 {
		t.Errorf("invite for nobody = %d", rec.Code)
	}
	if rec := post("/admin/invites/"+invs[0].ID+"/revoke", url.Values{}); rec.Code != 303 {
		t.Fatalf("revoke invite = %d", rec.Code)
	}
	if rec := e.pairInvite(tok, "x"); rec.Code != 401 {
		t.Fatalf("a revoked invite pairs: %d", rec.Code)
	}

	// The pairing code's member.
	rec = post("/admin/pairing-code", url.Values{"member": {"anna"}})
	m := codeRe.FindStringSubmatch(rec.Body.String())
	if rec.Code != 200 || m == nil || !strings.Contains(rec.Body.String(), "belong to Anna S. (anna)") {
		t.Fatalf("pairing code for anna = %d\n%s", rec.Code, rec.Body)
	}
	var pr PairResponse
	json.Unmarshal(e.pair(m[1], "Anna's tablet").Body.Bytes(), &pr)
	if pr.Member.Handle != "anna" {
		t.Fatalf("paired member = %+v", pr.Member)
	}
	page = b.do("GET", "/admin/", nil).Body.String()
	if !strings.Contains(page, "<td>Anna&#39;s tablet</td>\n<td>Anna S. (anna)</td>") {
		t.Fatalf("devices don't show the member:\n%s", page)
	}

	// Revoking the member: their device stops, the owner can't be revoked.
	if rec := post("/admin/members/owner/revoke", url.Values{}); rec.Code != 400 {
		t.Fatalf("revoke owner = %d", rec.Code)
	}
	if rec := post("/admin/members/anna/revoke", url.Values{}); rec.Code != 303 {
		t.Fatalf("revoke anna = %d", rec.Code)
	}
	if rec := e.api(pr.Token, "GET", "/api/v1/memories", ""); rec.Code != 401 {
		t.Fatalf("revoked member's device = %d", rec.Code)
	}
	if rec := post("/admin/members/nobody/revoke", url.Values{}); rec.Code != 404 {
		t.Fatalf("revoke nobody = %d", rec.Code)
	}
}

// With an unusable invite address the admin page explains, and refuses.
func TestAdminRefusesInvitesWithoutAnAddress(t *testing.T) {
	cfg := testConfig()
	cfg.AdminListen = []string{"127.0.0.1:8781"}
	e := newEnv(t, cfg)
	const pw = "a long admin password"
	setPassword(t, e, pw)
	b, csrf := loginBrowser(t, e, pw, false)
	page := b.do("GET", "/admin/", nil).Body.String()
	if !strings.Contains(page, "loopback address") || strings.Contains(page, `action="/admin/invites"`) {
		t.Fatalf("admin page:\n%s", page)
	}
	e.store.CreateMember(context.Background(), "anna", "Anna", e.clock.Now())
	rec := b.do("POST", "/admin/invites", url.Values{"csrf": {csrf}, "member": {"anna"}})
	if rec.Code != 409 || !strings.Contains(rec.Body.String(), "admin_base_url") {
		t.Fatalf("create invite = %d\n%s", rec.Code, rec.Body)
	}
	if invs := mustOpenInvites(t, e); len(invs) != 0 {
		t.Fatal("an invite was made")
	}
}
