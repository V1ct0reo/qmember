package admin

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.org/x/time/rate"

	"github.com/V1ct0reo/qmember/server/internal/auth"
	"github.com/V1ct0reo/qmember/server/internal/dataroot"
	"github.com/V1ct0reo/qmember/server/internal/ulid"
)

const adminHost = "dev.example.invalid:8781"

// pairReq builds POST /api/v1/devices/pair with a JSON body.
func pairReq(body string) *http.Request {
	req := httptest.NewRequest("POST", "/api/v1/devices/pair", strings.NewReader(body))
	req.Host = adminHost
	req.Header.Set("Content-Type", "application/json")
	return req
}

func (e *env) serve(req *http.Request) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, req)
	return rec
}

func (e *env) pair(code, name string) *httptest.ResponseRecorder {
	body := map[string]any{"code": code}
	if name != "" {
		body["device_name"] = name
	}
	b, _ := json.Marshal(body)
	req := pairReq(string(b))
	req.Header.Set("User-Agent", "qmember-app/0.1.0 (android; api v1)")
	return e.serve(req)
}

func (e *env) mint() string {
	e.t.Helper()
	code, _, err := e.store.MintPairingCode(context.Background(), e.clock.Now())
	if err != nil {
		e.t.Fatal(err)
	}
	return code
}

func errCode(t *testing.T, rec *httptest.ResponseRecorder) (string, map[string]any) {
	t.Helper()
	var eb struct {
		Error struct {
			Code    string         `json:"code"`
			Message string         `json:"message"`
			Details map[string]any `json:"details"`
		} `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &eb); err != nil || eb.Error.Message == "" {
		t.Fatalf("not the JSON error shape (%d): %s", rec.Code, rec.Body)
	}
	return eb.Error.Code, eb.Error.Details
}

func wrongCode(code string) string {
	if code[0] == 'A' {
		return "B" + code[1:]
	}
	return "A" + code[1:]
}

var offsetTime = regexp.MustCompile(`^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d[+-]\d\d:\d\d$`)

func TestPairHappyPath(t *testing.T) {
	e := newEnv(t, dataroot.DefaultConfig())
	code := e.mint()
	// As typed: lower case, with the hyphen.
	rec := e.pair(strings.ToLower(auth.FormatPairingCode(code)), "Pixel 8")
	if rec.Code != 201 || rec.Header().Get("Content-Type") != "application/json" || rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("pair = %d %v %s", rec.Code, rec.Header(), rec.Body)
	}
	var raw map[string]any
	json.Unmarshal(rec.Body.Bytes(), &raw)
	for _, k := range []string{"token", "device", "viewer_base_url"} {
		if _, ok := raw[k]; !ok {
			t.Errorf("response lacks %q", k)
		}
	}
	var pr PairResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &pr); err != nil {
		t.Fatal(err)
	}
	if !auth.WellFormedToken(pr.Token) || !ulid.Valid(pr.Device.ID) || pr.Device.Name != "Pixel 8" ||
		!offsetTime.MatchString(pr.Device.PairedAt) || pr.ViewerBaseURL != "http://dev.example.invalid:8780" {
		t.Fatalf("pair response = %+v", pr)
	}
	if got, err := time.Parse(time.RFC3339, pr.Device.PairedAt); err != nil || !got.Equal(e.clock.Now().Truncate(time.Second)) {
		t.Fatalf("paired_at = %s", pr.Device.PairedAt)
	}
	// The token authenticates that device, whose User-Agent the admin's
	// device list shows from the pairing on (api.md §2.1, §2.6).
	if d, ok, err := e.store.Authenticate(context.Background(), pr.Token); !ok || err != nil || d.ID != pr.Device.ID ||
		d.LastUserAgent != "qmember-app/0.1.0 (android; api v1)" || d.LastSeenAt == nil {
		t.Fatalf("token does not authenticate, or the pairing was not recorded: %+v %v %v", d, ok, err)
	}
	// Neither the code nor the token is logged.
	logs := e.logs.String()
	if strings.Contains(logs, code) || strings.Contains(logs, auth.FormatPairingCode(code)) || strings.Contains(logs, pr.Token) ||
		strings.Contains(logs, pr.Token[4:20]) {
		t.Fatalf("a secret reached the log:\n%s", logs)
	}
	if !strings.Contains(logs, "device paired") {
		t.Fatalf("pairing not logged:\n%s", logs)
	}

	// Device names: default, trimmed, control and bidi characters removed;
	// 64 characters are fine, 65 are not.
	for _, c := range []struct{ body, want string }{
		{`{"code":"%s"}`, DefaultDeviceName},
		{`{"code":"%s","device_name":null}`, DefaultDeviceName},
		{`{"code":"%s","device_name":"   "}`, DefaultDeviceName},
		{`{"code":"%s","device_name":" Tab\tlet \u202eevil "}`, "Tablet evil"},
		{`{"code":"%s","device_name":"` + strings.Repeat("ä", 64) + `","unknown_field":[1,2]}`, strings.Repeat("ä", 64)},
	} {
		rec := e.serve(pairReq(fmt.Sprintf(c.body, e.mint())))
		var pr PairResponse
		json.Unmarshal(rec.Body.Bytes(), &pr)
		if rec.Code != 201 || pr.Device.Name != c.want {
			t.Errorf("%s: %d name %q, want %q", c.body, rec.Code, pr.Device.Name, c.want)
		}
	}
	// Content-Type with a charset parameter is JSON too.
	req := pairReq(fmt.Sprintf(`{"code":"%s"}`, e.mint()))
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	if rec := e.serve(req); rec.Code != 201 {
		t.Fatalf("charset parameter: %d", rec.Code)
	}
	// Pairing the same phone again is a new device.
	devs, _ := e.store.Devices(context.Background())
	if len(devs) != 7 {
		t.Fatalf("%d devices", len(devs))
	}
}

// api.md §3.2: wrong, expired, used and exhausted codes and "no active
// code" get one and the same answer, so the endpoint reveals nothing.
func TestPairUniform401(t *testing.T) {
	e := newEnv(t, dataroot.DefaultConfig())
	type answer struct {
		status int
		header http.Header
		body   string
	}
	capture := func(rec *httptest.ResponseRecorder) answer {
		h := rec.Header().Clone()
		h.Del("Date")
		return answer{rec.Code, h, rec.Body.String()}
	}
	cases := map[string]answer{}

	cases["no active code"] = capture(e.pair("ABCD-EFGH", ""))

	code := e.mint()
	cases["wrong"] = capture(e.pair(wrongCode(code), ""))

	code = e.mint()
	e.clock.Advance(10 * time.Minute)
	cases["expired"] = capture(e.pair(code, ""))

	code = e.mint()
	if rec := e.pair(code, ""); rec.Code != 201 {
		t.Fatalf("first use = %d", rec.Code)
	}
	cases["used"] = capture(e.pair(code, ""))

	code = e.mint()
	for i := 0; i < 5; i++ {
		e.pair(wrongCode(code), "")
	}
	cases["exhausted"] = capture(e.pair(code, ""))

	old := e.mint()
	e.mint()
	cases["replaced by a newer code"] = capture(e.pair(old, ""))

	ref := cases["no active code"]
	if ref.status != 401 {
		t.Fatalf("no active code = %d %s", ref.status, ref.body)
	}
	rec := httptest.NewRecorder()
	rec.Body.WriteString(ref.body)
	rec.Code = ref.status
	if c, _ := errCode(t, rec); c != "pairing_code_invalid" {
		t.Fatalf("code = %q", c)
	}
	for name, got := range cases {
		if got.status != ref.status || got.body != ref.body || fmt.Sprint(got.header) != fmt.Sprint(ref.header) {
			t.Errorf("%s answers differently:\n%d %v %s\nwant\n%d %v %s", name, got.status, got.header, got.body, ref.status, ref.header, ref.body)
		}
	}
}

func TestPairAttempts(t *testing.T) {
	e := newEnv(t, dataroot.DefaultConfig())
	// Four wrong tries, then the right code: paired.
	code := e.mint()
	for i := 0; i < 4; i++ {
		if rec := e.pair(wrongCode(code), ""); rec.Code != 401 {
			t.Fatalf("wrong #%d = %d", i+1, rec.Code)
		}
	}
	if rec := e.pair(code, ""); rec.Code != 201 {
		t.Fatalf("right after 4 wrong = %d", rec.Code)
	}
	// Five wrong tries end the code.
	code = e.mint()
	for i := 0; i < 5; i++ {
		e.pair(wrongCode(code), "")
	}
	if rec := e.pair(code, ""); rec.Code != 401 {
		t.Fatalf("right after 5 wrong = %d", rec.Code)
	}
}

// Malformed requests get 400 and cost the code no attempt (api.md §3.2).
func TestPairMalformedDoesNotCount(t *testing.T) {
	e := newEnv(t, dataroot.DefaultConfig())
	code := e.mint()
	check := func(what string, rec *httptest.ResponseRecorder, status int, wantCode, field string) {
		t.Helper()
		if rec.Code != status {
			t.Errorf("%s: %d %s", what, rec.Code, rec.Body)
			return
		}
		c, details := errCode(t, rec)
		if c != wantCode {
			t.Errorf("%s: code %q", what, c)
		}
		if field != "" && (details == nil || details["field"] != field) {
			t.Errorf("%s: details %v", what, details)
		}
	}
	for _, bad := range []string{"", "ABC", "ABCD-EFG", "ABCD-EFGHJ", "ABCD-EFGU", "ABCD_EFGH", "ABCD\tEFGH", "ÄBCD-EFGH", strings.Repeat("A", 100)} {
		for i := 0; i < 2; i++ {
			check(fmt.Sprintf("code %q", bad), e.pair(bad, ""), 400, "invalid_request", "code")
		}
	}
	check("missing code", e.serve(pairReq(`{"device_name":"x"}`)), 400, "invalid_request", "code")
	check("numeric code", e.serve(pairReq(`{"code":12345678}`)), 400, "invalid_request", "code")
	check("null body", e.serve(pairReq(`null`)), 400, "invalid_request", "code")
	check("array body", e.serve(pairReq(`["ABCD-EFGH"]`)), 400, "invalid_request", "")
	check("broken JSON", e.serve(pairReq(`{"code":`)), 400, "invalid_request", "")
	check("trailing data", e.serve(pairReq(`{"code":"`+code+`"} x`)), 400, "invalid_request", "")
	check("numeric name", e.serve(pairReq(`{"code":"`+code+`","device_name":7}`)), 400, "invalid_request", "device_name")
	check("long name", e.pair(code, strings.Repeat("n", 65)), 400, "invalid_request", "device_name")
	req := pairReq(`{"code":"` + code + `"}`)
	req.Header.Set("Content-Type", "text/plain")
	check("text/plain", e.serve(req), 400, "invalid_request", "")
	req = pairReq(`{"code":"` + code + `"}`)
	req.Header.Del("Content-Type")
	check("no Content-Type", e.serve(req), 400, "invalid_request", "")
	check("65 KiB body", e.serve(pairReq(`{"code":"`+code+`","pad":"`+strings.Repeat("x", 65<<10)+`"}`)), 413, "too_large", "")

	if a, _ := e.store.ActivePairingCode(context.Background(), e.clock.Now()); a == nil || a.AttemptsLeft != 5 {
		t.Fatalf("malformed requests counted: %+v", a)
	}
	if rec := e.pair(code, ""); rec.Code != 201 {
		t.Fatalf("right code after malformed requests = %d %s", rec.Code, rec.Body)
	}

	// Other methods: 405 with Allow: POST.
	rec := e.serve(httptest.NewRequest("GET", "/api/v1/devices/pair", nil))
	if rec.Code != 405 || rec.Header().Get("Allow") != "POST" {
		t.Fatalf("GET pair = %d %v", rec.Code, rec.Header())
	}
	if c, _ := errCode(t, rec); c != "method_not_allowed" {
		t.Fatalf("GET pair code %q", c)
	}
}

// The pairing endpoint is rate-limited per client address (ADR 0015); a
// refused request is not evaluated, so it costs the code nothing.
func TestPairRateLimit(t *testing.T) {
	e := newEnv(t, dataroot.DefaultConfig(), func(o *Options) {
		o.PairRate, o.PairBurst = rate.Every(time.Minute), 3
	})
	code := e.mint()
	e.pair(wrongCode(code), "")
	e.pair(wrongCode(code), "")
	e.pair("malformed", "")
	rec := e.pair(code, "")
	if rec.Code != 429 {
		t.Fatalf("4th request = %d", rec.Code)
	}
	if c, _ := errCode(t, rec); c != "rate_limited" {
		t.Fatalf("code %q", c)
	}
	if ra, err := strconv.Atoi(rec.Header().Get("Retry-After")); err != nil || ra < 1 || ra > 60 {
		t.Fatalf("Retry-After = %q", rec.Header().Get("Retry-After"))
	}
	// Another client is not affected.
	req := pairReq(`{"code":"x"}`)
	req.RemoteAddr = "192.0.2.77:4000"
	if rec := e.serve(req); rec.Code != 400 {
		t.Fatalf("other client = %d", rec.Code)
	}
	// The refused request did not count: two wrong tries used, three left.
	if a, _ := e.store.ActivePairingCode(context.Background(), e.clock.Now()); a == nil || a.AttemptsLeft != 3 {
		t.Fatalf("attempts after 429: %+v", a)
	}
	e.clock.Advance(time.Minute)
	if rec := e.pair(code, ""); rec.Code != 201 {
		t.Fatalf("after the wait = %d", rec.Code)
	}
}

// The bearer middleware (api.md §2.4), through a probe route registered on
// the real mux the way the device API's routes are.
func TestBearerAuth(t *testing.T) {
	e := newEnv(t, dataroot.DefaultConfig())
	e.s.handleDevice("GET /api/v1/test-probe", func(w http.ResponseWriter, r *http.Request) {
		d, ok := DeviceFrom(r.Context())
		if !ok {
			t.Error("no device in the context")
		}
		w.Write([]byte(d.ID))
	})
	probe := func(authz string, mods ...func(*http.Request)) *httptest.ResponseRecorder {
		req := httptest.NewRequest("GET", "/api/v1/test-probe", nil)
		if authz != "" {
			req.Header.Set("Authorization", authz)
		}
		for _, m := range mods {
			m(req)
		}
		return e.serve(req)
	}
	var pr PairResponse
	json.Unmarshal(e.pair(e.mint(), "Pixel 8").Body.Bytes(), &pr)
	var other PairResponse
	json.Unmarshal(e.pair(e.mint(), "Tablet").Body.Bytes(), &other)
	if pr.Token == "" || other.Token == "" {
		t.Fatal("pairing failed")
	}

	unauth := func(what string, rec *httptest.ResponseRecorder) {
		t.Helper()
		if rec.Code != 401 || rec.Header().Get("WWW-Authenticate") != "Bearer" {
			t.Errorf("%s: %d %v", what, rec.Code, rec.Header())
			return
		}
		if c, _ := errCode(t, rec); c != "unauthenticated" {
			t.Errorf("%s: code %q", what, c)
		}
	}
	unknown, _ := auth.NewDeviceToken()
	unauth("no header", probe(""))
	unauth("basic", probe("Basic YWRtaW46YWRtaW4="))
	unauth("empty bearer", probe("Bearer "))
	unauth("garbage", probe("Bearer not-a-token"))
	unauth("token without scheme", probe(pr.Token))
	unauth("unknown token", probe("Bearer "+unknown))
	unauth("token with a changed character", probe("Bearer "+pr.Token[:10]+flip(pr.Token[10])+pr.Token[11:]))

	// A newer app version (pairing recorded 0.1.0): the middleware records it.
	e.clock.Advance(time.Second)
	rec := probe("Bearer "+pr.Token, func(r *http.Request) { r.Header.Set("User-Agent", "qmember-app/0.2.0 (android; api v1)") })
	if rec.Code != 200 || rec.Body.String() != pr.Device.ID {
		t.Fatalf("valid token = %d %s", rec.Code, rec.Body)
	}
	// The last request and User-Agent are recorded for the device list.
	if d, _, _ := e.store.Authenticate(context.Background(), pr.Token); d.LastSeenAt == nil ||
		!d.LastSeenAt.Equal(e.clock.Now().Truncate(time.Second)) || d.LastUserAgent != "qmember-app/0.2.0 (android; api v1)" {
		t.Fatalf("last seen not recorded: %+v", d)
	}
	if rec := probe("bearer  " + pr.Token); rec.Code != 200 {
		t.Fatalf("lower-case scheme = %d", rec.Code)
	}

	// Revocation: the next request gets the same 401 as an unknown token;
	// the other device keeps working.
	unknownAnswer := probe("Bearer " + unknown)
	if _, err := e.store.Revoke(context.Background(), pr.Device.ID, e.clock.Now()); err != nil {
		t.Fatal(err)
	}
	rec = probe("Bearer " + pr.Token)
	unauth("revoked", rec)
	if rec.Body.String() != unknownAnswer.Body.String() {
		t.Errorf("revoked and unknown tokens answer differently: %s vs %s", rec.Body, unknownAnswer.Body)
	}
	if rec := probe("Bearer " + other.Token); rec.Code != 200 || rec.Body.String() != other.Device.ID {
		t.Fatalf("other device after revoke = %d", rec.Code)
	}

	// Cookies never authenticate /api/v1 in M1, not even a live admin session.
	setPassword(t, e, "the admin password")
	sess := login(t, e, "the admin password", false)
	unauth("admin session cookie", probe("", func(r *http.Request) { r.AddCookie(&http.Cookie{Name: sessionCookie, Value: sess}) }))

	// Unknown /api/v1 paths stay 404 not_found, token or not (api.md §3).
	if rec := probe("", func(r *http.Request) { r.URL.Path = "/api/v1/nothing-here" }); rec.Code != 404 {
		t.Fatalf("unknown path = %d", rec.Code)
	}

	// A database fault is 500, never 401: the phone must not be told to re-pair.
	e.ix.Close()
	rec = probe("Bearer " + other.Token)
	if rec.Code != 500 {
		t.Fatalf("database fault = %d %s", rec.Code, rec.Body)
	}
	if c, _ := errCode(t, rec); c != "internal" {
		t.Fatalf("database fault code %q", c)
	}
}

func flip(c byte) string {
	if c == 'A' {
		return "B"
	}
	return "A"
}
