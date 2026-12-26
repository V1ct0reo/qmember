package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	neturl "net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/V1ct0reo/qmember/server/internal/auth"
	"github.com/V1ct0reo/qmember/server/internal/dataroot"
	"github.com/V1ct0reo/qmember/server/internal/index"
	"github.com/V1ct0reo/qmember/server/internal/testmedia"
)

var pairingCodeRe = regexp.MustCompile(`(?m)^pairing code: ([0-9A-Z]{4}-[0-9A-Z]{4})$`)

// qmemberCLI runs `qmember <args>` as a separate process with the given
// standard input.
func qmemberCLI(t *testing.T, stdin string, args ...string) (stdout, stderr string, code int) {
	t.Helper()
	cmd := exec.Command(os.Args[0], args...)
	cmd.Env = append(os.Environ(), "QMEMBER_TEST_MAIN=1")
	cmd.Stdin = strings.NewReader(stdin)
	var o, e strings.Builder
	cmd.Stdout, cmd.Stderr = &o, &e
	err := cmd.Run()
	code = 0
	if ee, ok := err.(*exec.ExitError); ok {
		code = ee.ExitCode()
	} else if err != nil {
		t.Fatal(err)
	}
	return o.String(), e.String(), code
}

func openDB(t *testing.T, data string) (*index.Index, *auth.Store) {
	t.Helper()
	r, err := dataroot.Open(data)
	if err != nil {
		t.Fatal(err)
	}
	ix, err := index.Open(context.Background(), r)
	if err != nil {
		t.Fatal(err)
	}
	return ix, auth.NewStore(ix.DB())
}

func postJSON(t *testing.T, u, body string) (*http.Response, []byte) {
	t.Helper()
	resp, err := http.Post(u, "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp, b
}

var csrfFieldRe = regexp.MustCompile(`name="csrf" value="([^"]+)"`)

// adminClient is a browser-like client: a cookie jar, no redirects followed.
func adminClient(t *testing.T) *http.Client {
	t.Helper()
	jar, _ := cookiejar.New(nil)
	return &http.Client{Jar: jar, Timeout: 30 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

func clientDo(t *testing.T, c *http.Client, method, u string, form neturl.Values) (*http.Response, string) {
	t.Helper()
	var body io.Reader
	if form != nil {
		body = strings.NewReader(form.Encode())
	}
	req, _ := http.NewRequest(method, u, body)
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	resp, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp, string(b)
}

// The admin CLI and a running server share one store: a password set and a
// pairing code minted from the command line, in other processes, hold for
// the server at once (ROADMAP M1: headless development, the contract test).
func TestAdminCLIWithRunningServer(t *testing.T) {
	tmp := t.TempDir()
	data := filepath.Join(tmp, "data")
	slug := importClip(t, data, testmedia.Video(t, tmp, "clip.mp4"), "--title", "A test clip")
	const pw = "correct horse battery staple"

	if out, errOut, code := qmemberCLI(t, pw+"\n", "admin", "set-password", "--data", data); code != 0 || !strings.Contains(out, "admin password set") {
		t.Fatalf("set-password: %d %s %s", code, out, errOut)
	}
	// ADR 0007's Argon2id parameters, as stored by the CLI.
	ix, store := openDB(t, data)
	phc, set, err := store.PasswordHash(context.Background())
	ix.Close()
	if err != nil || !set || !strings.HasPrefix(phc, "$argon2id$v=19$m=65536,t=3,p=2$") {
		t.Fatalf("stored hash %q %v %v", phc, set, err)
	}

	p := startQmember(t, []string{"viewer", "admin"}, "serve", "--plane=all", "--data", data,
		"--viewer-listen", "127.0.0.1:0", "--admin-listen", "127.0.0.1:0")
	p.waitReady()
	aa, va := p.addr("admin"), p.addr("viewer")

	// Health lists exactly what is served: pairing, uploads, the list.
	resp, b := httpGet(t, url(aa, "/api/v1/health"))
	var health struct {
		Features []string `json:"features"`
	}
	if resp.StatusCode != 200 || json.Unmarshal(b, &health) != nil || strings.Join(health.Features, ",") != "pairing,uploads,memories,invites,members,albums,images,documents,memory_edit,shelves,posters,labels,album_ids" {
		t.Fatalf("health = %d %s", resp.StatusCode, b)
	}

	mint := func() string {
		t.Helper()
		out, errOut, code := qmemberCLI(t, "", "admin", "pairing-code", "--data", data)
		m := pairingCodeRe.FindStringSubmatch(out)
		if code != 0 || m == nil {
			t.Fatalf("pairing-code: %d %s %s", code, out, errOut)
		}
		return m[1]
	}
	code := mint()
	resp, b = postJSON(t, url(aa, "/api/v1/devices/pair"), `{"code":"`+strings.ToLower(code)+`","device_name":"Pixel 8"}`)
	var pr struct {
		Token  string `json:"token"`
		Device struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"device"`
		ViewerBaseURL string `json:"viewer_base_url"`
	}
	if resp.StatusCode != 201 || json.Unmarshal(b, &pr) != nil || !auth.WellFormedToken(pr.Token) ||
		pr.Device.Name != "Pixel 8" || pr.ViewerBaseURL != "http://"+va {
		t.Fatalf("pair with the CLI's code = %d %s", resp.StatusCode, b)
	}
	if resp, _ := postJSON(t, url(aa, "/api/v1/devices/pair"), `{"code":"`+code+`"}`); resp.StatusCode != 401 {
		t.Fatalf("second use = %d", resp.StatusCode)
	}
	// One active code across processes: a newer one replaces the older.
	older, newer := mint(), mint()
	if resp, _ := postJSON(t, url(aa, "/api/v1/devices/pair"), `{"code":"`+older+`"}`); older != newer && resp.StatusCode != 401 {
		t.Fatalf("replaced code = %d", resp.StatusCode)
	}
	if resp, b := postJSON(t, url(aa, "/api/v1/devices/pair"), `{"code":"`+newer+`","device_name":"Tablet"}`); resp.StatusCode != 201 {
		t.Fatalf("newest code = %d %s", resp.StatusCode, b)
	}

	// The CLI's password logs in to the running server's admin page, which
	// lists the devices and the memory.
	c := adminClient(t)
	resp, page := clientDo(t, c, "GET", url(aa, "/admin/login"), nil)
	m := csrfFieldRe.FindStringSubmatch(page)
	if resp.StatusCode != 200 || m == nil {
		t.Fatalf("login page = %d\n%s", resp.StatusCode, page)
	}
	resp, _ = clientDo(t, c, "POST", url(aa, "/admin/login"), neturl.Values{"csrf": {m[1]}, "password": {pw}})
	if resp.StatusCode != 303 {
		t.Fatalf("login = %d", resp.StatusCode)
	}
	resp, page = clientDo(t, c, "GET", url(aa, "/admin/"), nil)
	for _, want := range []string{"Pixel 8", "Tablet", "A test clip", slug, "http://" + va + "/m/" + slug} {
		if !strings.Contains(page, want) {
			t.Errorf("admin page lacks %q", want)
		}
	}
	if resp.StatusCode != 200 {
		t.Fatalf("admin page = %d", resp.StatusCode)
	}
	// The viewer plane has no admin UI.
	if resp, _ := httpGet(t, url(va, "/admin/login")); resp.StatusCode != 404 {
		t.Fatalf("viewer /admin/login = %d", resp.StatusCode)
	}

	// A new password from the CLI signs the running server's session out.
	if _, errOut, code := qmemberCLI(t, pw+" again\n", "admin", "set-password", "--data", data); code != 0 {
		t.Fatalf("second set-password: %s", errOut)
	}
	if resp, _ := clientDo(t, c, "GET", url(aa, "/admin/"), nil); resp.StatusCode != 303 {
		t.Fatalf("session after a new password = %d", resp.StatusCode)
	}

	p.stop()
	logs := p.log()
	for _, secret := range []string{code, strings.ReplaceAll(code, "-", ""), older, newer, pr.Token, pr.Token[4:24], pw} {
		if strings.Contains(logs, secret) {
			t.Fatalf("the server logged a secret (%d chars):\n%s", len(secret), logs)
		}
	}
	if strings.Contains(logs, slug) {
		t.Fatal("the server logged a slug")
	}
}

// ADR 0005: the auth tables are not rebuildable from the sidecars, so
// `qmember reindex` keeps them. Only a database it cannot open is set
// aside, and then it says what was lost.
func TestReindexPreservesAuth(t *testing.T) {
	tmp := t.TempDir()
	data := filepath.Join(tmp, "data")
	importClip(t, data, testmedia.AudioM4A(t, tmp, "a.m4a"), "--precision", "unknown")
	if _, errOut, code := runCLIStdin(t, "an admin password for reindex\n", "admin", "set-password", "--data", data); code != 0 {
		t.Fatal(errOut)
	}
	ctx := context.Background()
	ix, store := openDB(t, data)
	now := time.Now()
	code, _, _ := store.MintPairingCode(ctx, now)
	token, dev, err := store.Pair(ctx, code, "Pixel 8", "", now)
	if err != nil {
		t.Fatal(err)
	}
	pol := auth.SessionPolicy{Idle: time.Hour, Max: 12 * time.Hour}
	sess, _ := store.CreateSession(ctx, now, pol)
	pending, _, _ := store.MintPairingCode(ctx, now)
	phc, _, _ := store.PasswordHash(ctx)
	ix.Close()

	if out, errOut, code := runCLI(t, "reindex", "--data", data); code != 0 || !strings.Contains(out, "reindexed 1 memories") || strings.Contains(errOut, "moved to") {
		t.Fatalf("reindex: %d %s %s", code, out, errOut)
	}
	ix, store = openDB(t, data)
	if got, set, _ := store.PasswordHash(ctx); !set || got != phc {
		t.Error("reindex lost the admin password")
	}
	if d, ok, _ := store.Authenticate(ctx, token); !ok || d.ID != dev.ID {
		t.Error("reindex lost the paired device")
	}
	if ok, _ := store.CheckSession(ctx, sess, now, pol); !ok {
		t.Error("reindex lost the admin session")
	}
	if a, _ := store.ActivePairingCode(ctx, now); a == nil {
		t.Error("reindex lost the pending pairing code")
	}
	mems, _ := ix.List(ctx)
	if len(mems) != 1 {
		t.Errorf("%d memories after reindex", len(mems))
	}
	// A database from a newer qmember is set aside, auth tables and all,
	// and reindex says so.
	if _, err := ix.DB().ExecContext(ctx, "PRAGMA user_version = 99"); err != nil {
		t.Fatal(err)
	}
	ix.Close()
	out, errOut, exit := runCLI(t, "reindex", "--data", data)
	if exit != 0 || !strings.Contains(errOut, "moved to db/qmember.db.unreadable-1") || !strings.Contains(errOut, "set-password") {
		t.Fatalf("reindex of a newer database: %d %s %s", exit, out, errOut)
	}
	ix, store = openDB(t, data)
	defer ix.Close()
	if _, set, _ := store.PasswordHash(ctx); set {
		t.Error("a fresh database has an admin password")
	}
	if _, ok, _ := store.Authenticate(ctx, token); ok {
		t.Error("a fresh database knows the device")
	}
	if _, _, err := store.Pair(ctx, pending, "x", "", now); err == nil {
		t.Error("a fresh database knows the pending code")
	}
}

// The admin subcommands open the database like `serve` does: on a data root
// without one, they rebuild it from the sidecars first, so running one
// before the first serve never hides the archive from the server.
func TestAdminCLIRebuildsMissingIndex(t *testing.T) {
	tmp := t.TempDir()
	data := filepath.Join(tmp, "data")
	importClip(t, data, testmedia.AudioM4A(t, tmp, "a.m4a"), "--precision", "unknown")
	for _, f := range []string{"qmember.db", "qmember.db-wal", "qmember.db-shm"} {
		os.Remove(filepath.Join(data, "db", f))
	}
	if out, errOut, code := runCLI(t, "admin", "pairing-code", "--data", data); code != 0 || pairingCodeRe.FindString(out) == "" {
		t.Fatalf("pairing-code: %d %s %s", code, out, errOut)
	}
	ix, _ := openDB(t, data)
	defer ix.Close()
	if mems, _ := ix.List(context.Background()); len(mems) != 1 {
		t.Fatalf("%d memories in the index the CLI created", len(mems))
	}
}

func TestSetPasswordCLI(t *testing.T) {
	data := filepath.Join(t.TempDir(), "data")
	for _, c := range []struct {
		stdin, want string
	}{
		{"", "no password on standard input"},
		{"\n", "no password on standard input"},
		{"too short\n", "at least 12 characters"},
		{strings.Repeat("x", auth.MaxPasswordBytes+5) + "\n", "longer than"},
	} {
		if _, errOut, code := runCLIStdin(t, c.stdin, "admin", "set-password", "--data", data); code != 1 || !strings.Contains(errOut, c.want) {
			t.Errorf("stdin %.20q: %d %s", c.stdin, code, errOut)
		}
	}
	// Only the line ending is removed: spaces belong to the password; a
	// second line is ignored.
	if _, errOut, code := runCLIStdin(t, " spaced  password \r\nsecond line\n", "admin", "set-password", "--data", data); code != 0 {
		t.Fatal(errOut)
	}
	ix, store := openDB(t, data)
	phc, _, _ := store.PasswordHash(context.Background())
	ix.Close()
	if auth.VerifyPassword(phc, " spaced  password ") != nil {
		t.Fatal("the stored password is not the first line without its line ending")
	}
	for _, args := range [][]string{
		{"admin"}, {"admin", "frobnicate"}, {"admin", "set-password"}, {"admin", "pairing-code"},
		{"admin", "set-password", "--data", data, "extra"},
	} {
		if _, _, code := runCLI(t, args...); code != 2 {
			t.Errorf("%v: exit %d, want 2", args, code)
		}
	}
}

var inviteLinkRe = regexp.MustCompile(`(?m)^(http://[^ ]+/invite/(qmi_[A-Za-z0-9_-]{43}))$`)

// `qmember admin invite` and `qmember admin members` (the owner runs the
// server on another machine): the invite address is checked before
// anything is created; a new handle becomes a member; the link works once.
func TestInviteAndMembersCLI(t *testing.T) {
	data := filepath.Join(t.TempDir(), "data")
	if _, errOut, code := runCLI(t, "admin", "members", "--data", data); code != 0 {
		t.Fatal(errOut)
	}
	// No usable address (the default config has none): refused, nothing made.
	_, errOut, code := runCLI(t, "admin", "invite", "anna", "--data", data)
	if code != 1 || !strings.Contains(errOut, "admin_base_url") {
		t.Fatalf("invite without an address: %d %s", code, errOut)
	}
	_, errOut, code = runCLI(t, "admin", "invite", "anna", "--data", data, "--admin-listen", "127.0.0.1:8781")
	if code != 1 || !strings.Contains(errOut, "loopback") {
		t.Fatalf("invite with a loopback address: %d %s", code, errOut)
	}
	ix, store := openDB(t, data)
	if _, found, _ := store.Member(context.Background(), "anna"); found {
		t.Fatal("a refused invite created the member")
	}
	ix.Close()

	// From --admin-listen (an overlay address), and a new member.
	out, errOut, code := runCLI(t, "admin", "invite", "anna", "--data", data, "--display-name", "Anna", "--days", "3",
		"--admin-listen", "100.64.0.10:8781")
	m := inviteLinkRe.FindStringSubmatch(out)
	if code != 0 || m == nil || !strings.HasPrefix(m[1], "http://100.64.0.10:8781/invite/") ||
		!strings.Contains(out, "new member anna (Anna)") || !strings.Contains(out, "█") {
		t.Fatalf("invite: %d\n%s\n%s", code, out, errOut)
	}
	if strings.Contains(errOut, m[2]) {
		t.Fatal("the token went to standard error")
	}
	// From admin_base_url in the config.
	if err := os.WriteFile(filepath.Join(data, "config", "config.toml"), []byte(`admin_base_url = "http://box.lan:8781"`+"\n"), 0o640); err != nil {
		t.Fatal(err)
	}
	out2, errOut, code := runCLI(t, "admin", "invite", "anna", "--data", data, "--no-qr")
	m2 := inviteLinkRe.FindStringSubmatch(out2)
	if code != 0 || m2 == nil || !strings.HasPrefix(m2[1], "http://box.lan:8781/invite/") || strings.Contains(out2, "new member") ||
		strings.Contains(out2, "█") {
		t.Fatalf("second invite: %d\n%s\n%s", code, out2, errOut)
	}

	ctx := context.Background()
	ix, store = openDB(t, data)
	inv, mem, err := store.LookupInvite(ctx, m[2], time.Now())
	if err != nil || mem.Handle != "anna" || mem.DisplayName != "Anna" || time.Until(inv.ExpiresAt) > 72*time.Hour {
		t.Fatalf("lookup = %+v %+v %v", inv, mem, err)
	}
	if _, _, _, err := store.RedeemInvite(ctx, m[2], "Anna's phone", "", time.Now()); err != nil {
		t.Fatal(err)
	}
	ix.Close()

	// A pairing code for a member.
	out, _, code = runCLI(t, "admin", "pairing-code", "--data", data, "--member", "anna")
	if code != 0 || pairingCodeRe.FindStringSubmatch(out) == nil || !strings.Contains(out, "for a phone of anna") {
		t.Fatalf("pairing-code --member: %d %s", code, out)
	}
	if _, errOut, code := runCLI(t, "admin", "pairing-code", "--data", data, "--member", "nobody"); code != 1 || errOut == "" {
		t.Fatalf("pairing-code for nobody: %d %s", code, errOut)
	}

	out, _, code = runCLI(t, "admin", "members", "--data", data)
	if code != 0 || !regexp.MustCompile(`(?m)^owner\s+Owner\s+owner\s+0\s+0\s+active$`).MatchString(out) ||
		!regexp.MustCompile(`(?m)^anna\s+Anna\s+member\s+1\s+1\s+active$`).MatchString(out) {
		t.Fatalf("members:\n%s", out)
	}

	// A revoked member can't be invited again, and bad input is refused.
	ix, store = openDB(t, data)
	store.RevokeMember(ctx, "anna", time.Now())
	ix.Close()
	if _, errOut, code := runCLI(t, "admin", "invite", "anna", "--data", data); code != 1 || !strings.Contains(errOut, "revoked") {
		t.Fatalf("invite a revoked member: %d %s", code, errOut)
	}
	for _, args := range [][]string{{"Anna"}, {"ben", "--days", "31"}, {"ben", "--days", "0"}} {
		if _, _, code := runCLI(t, append([]string{"admin", "invite", "--data", data}, args...)...); code != 1 {
			t.Errorf("invite %v = %d", args, code)
		}
	}
	if _, _, code := runCLI(t, "admin", "invite", "--data", data); code != 2 {
		t.Errorf("invite without a handle = %d", code)
	}
}
