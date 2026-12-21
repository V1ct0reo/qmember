package admin

import (
	"bytes"
	"errors"
	"html/template"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"

	"github.com/V1ct0reo/qmember/server/internal/auth"
	"github.com/V1ct0reo/qmember/server/internal/dataroot"
	"github.com/V1ct0reo/qmember/server/web"
)

// PrivateNameSuffixes are the host-name endings the app accepts over plain
// HTTP (OPEN-QUESTIONS #28 (b), ADR 0023 §7, api.md §1.2). The app enforces
// the rule; the server only refuses to mint invite links that break it.
var PrivateNameSuffixes = []string{".local", ".lan", ".home.arpa", ".internal", ".netbird.cloud"}

// InviteBase returns the admin base URL that invite links carry (api.md
// §3.11): the config's admin_base_url, or else the first admin listen
// address (bound, with the port the kernel chose for :0, before the
// configured one). Never a request's Host header. problem is non-empty, and
// says why for the admin page and the CLI, when invites must not be made
// with it.
func InviteBase(cfg dataroot.Config, bound []string) (base, problem string) {
	if cfg.AdminBaseURL != "" {
		base = cfg.AdminBaseURL
	} else {
		addrs := append(append([]string{}, bound...), cfg.AdminListen...)
		if len(addrs) == 0 {
			return "", "No admin address is configured: set admin_base_url (or admin_listen) in config/config.toml."
		}
		host, port, err := net.SplitHostPort(addrs[0])
		if err != nil {
			return "", "The admin listen address " + addrs[0] + " can't be used for invite links: set admin_base_url in config/config.toml."
		}
		base = "http://" + net.JoinHostPort(host, port)
	}
	return base, CheckInviteBase(base)
}

// CheckInviteBase says why an admin base URL must not go into invite links,
// or returns "": a loopback or wildcard host (the invitee's phone would try
// to reach itself), or over plain HTTP a host the app refuses (a public IP
// address, or a name without a private suffix).
func CheckInviteBase(base string) string {
	u, err := url.Parse(base)
	if err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return "The invite address " + base + " is not an http(s) address. Set admin_base_url in config/config.toml."
	}
	host := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	plain := u.Scheme == "http"
	const fix = " Set admin_base_url in config/config.toml to the address the family's phones use (the server's LAN or NetBird address), or bind the admin plane to it with --admin-listen."
	if ip, err := netip.ParseAddr(host); err == nil {
		ip = ip.Unmap()
		switch {
		case ip.IsLoopback():
			return "Invites need an address other phones can reach, but " + host + " is this machine's loopback address: an invitee's phone would try to connect to itself." + fix
		case ip.IsUnspecified():
			return "Invites need one definite address, but " + host + " is a wildcard." + fix
		case plain && !(ip.IsPrivate() || cgnat.Contains(ip)):
			return "The app refuses plain HTTP to " + host + ", which is not a private or NetBird address (OPEN-QUESTIONS #28)." + fix
		}
		return ""
	}
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return "Invites need an address other phones can reach, but " + host + " is this machine itself." + fix
	}
	if plain {
		for _, suf := range PrivateNameSuffixes {
			if strings.HasSuffix(host, suf) && len(host) > len(suf) {
				return ""
			}
		}
		return "The app refuses plain HTTP to the name " + host + ": over plain HTTP a name must end in " +
			strings.Join(PrivateNameSuffixes, ", ") + " (OPEN-QUESTIONS #28). Use such a name, a private IP address, or HTTPS." + fix
	}
	return ""
}

// InviteLink is the link to an invite's landing page.
func InviteLink(base, token string) string { return base + "/invite/" + token }

// AppLink is the deep link the landing page's button opens (api.md §3.11).
func AppLink(scheme, base, token string) string {
	return scheme + "://join?server=" + url.QueryEscape(base) + "&invite=" + url.QueryEscape(token)
}

type invitePage struct {
	Valid     bool
	Invitee   string
	Inviter   string
	AppLink   template.URL
	Server    string
	Expires   string
	TooMany   bool
	ServerErr bool
}

func loadInvitePage() (*template.Template, error) {
	return template.ParseFS(web.AdminTemplates(), "admin/templates/invite.html")
}

func (s *server) routeInvite() {
	s.mux.Handle("GET /invite/{token}", inviteHeaders(http.HandlerFunc(s.invitePage)))
	s.mux.Handle("/invite/{token}", inviteHeaders(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "405 method not allowed", http.StatusMethodNotAllowed)
	})))
}

// invitePage serves GET /invite/{token} (api.md §3.11): who is invited and
// the Open in Qmember button for an open invite, one friendly 404 for every
// other case. Rate-limited per client address; it doesn't use the invite
// up; the token is never logged (accessLog redacts the path).
func (s *server) invitePage(w http.ResponseWriter, r *http.Request) {
	now := s.now()
	if wait, ok := s.inviteLimit.allow(clientAddr(r), now); !ok {
		w.Header().Set("Retry-After", retryAfter(wait))
		s.renderInvite(w, http.StatusTooManyRequests, invitePage{TooMany: true})
		return
	}
	token := r.PathValue("token")
	inv, m, err := s.auth.LookupInvite(r.Context(), token, now)
	switch {
	case errors.Is(err, auth.ErrInviteInvalid):
		s.renderInvite(w, http.StatusNotFound, invitePage{})
		return
	case err != nil:
		s.log.Error("invite page: looking up the invite failed", "err", err)
		s.renderInvite(w, http.StatusInternalServerError, invitePage{ServerErr: true})
		return
	}
	if s.inviteProblem != "" {
		// The address changed since the invite was made; a link the app
		// refuses would only confuse.
		s.log.Warn("invite page: invites can't be used with the current admin address", "problem", s.inviteProblem)
		s.renderInvite(w, http.StatusNotFound, invitePage{})
		return
	}
	inviter := "The archive's owner"
	if o, found, err := s.auth.Member(r.Context(), auth.OwnerHandle); err == nil && found {
		inviter = o.DisplayName
	}
	s.renderInvite(w, http.StatusOK, invitePage{
		Valid: true, Invitee: m.DisplayName, Inviter: inviter,
		// Built from the configured scheme, the base URL and a well-formed
		// token, each escaped: a safe URL whatever html/template thinks of
		// a custom scheme.
		AppLink: template.URL(AppLink(s.opts.Config.InviteAppScheme, s.inviteBase, token)),
		Server:  s.inviteBase,
		Expires: inv.ExpiresAt.Local().Format("2 January 2006, 15:04"),
	})
}

func (s *server) renderInvite(w http.ResponseWriter, status int, p invitePage) {
	var buf bytes.Buffer
	if err := s.invite.ExecuteTemplate(&buf, "invite", p); err != nil {
		s.log.Error("rendering the invite page", "err", err)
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

// redactAdminPath keeps secrets out of the admin access log (api.md §2.7):
// an invite landing page is logged as /invite/…, and any segment that holds
// a qmi_ or qmd_ token is masked.
func redactAdminPath(p string) string {
	if p == "/invite" || strings.HasPrefix(p, "/invite/") {
		return "/invite/…"
	}
	segs := strings.Split(p, "/")
	for i, s := range segs {
		if strings.Contains(s, auth.InvitePrefix) || strings.Contains(s, auth.TokenPrefix) {
			segs[i] = "…"
		}
	}
	return strings.Join(segs, "/")
}

// inviteDays parses the admin form's validity, 1 to 30 days.
func inviteDays(v string) (int, bool) {
	if v == "" {
		return auth.InviteDefaultDays, true
	}
	n, err := strconv.Atoi(v)
	return n, err == nil && n >= 1 && n <= auth.InviteMaxDays
}
