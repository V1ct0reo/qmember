package dataroot

import (
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"os"
	"regexp"
	"sort"
	"strings"

	"github.com/BurntSushi/toml"
)

// GiB is the unit of min_free_gb and max_upload_gb.
const GiB int64 = 1 << 30

// DefaultInviteAppScheme is the dev build's URL scheme (ADR 0023 §2).
const DefaultInviteAppScheme = "qmember-dev"

var schemeRe = regexp.MustCompile(`^[a-z][a-z0-9+.-]{0,31}$`)

// Dev ports (ADR 0022 §3): 8080–8082 and 8888 are taken on the dev box.
const (
	DefaultViewerPort = 8780
	DefaultAdminPort  = 8781
)

// Config is config/config.toml. It holds no paths and no secrets
// (sidecar-schema §6 rule 3); in particular there is no data_dir key.
type Config struct {
	// ViewerListen are the viewer plane's listen addresses (host:port).
	ViewerListen []string `toml:"viewer_listen"`
	// ViewerBaseURL is what health and pairing report as viewer_base_url.
	// Empty: derived from the request's Host header and the viewer port
	// (api.md §1.2).
	ViewerBaseURL string `toml:"viewer_base_url"`
	// AdminListen are the admin plane's listen addresses. Empty means the
	// admin plane refuses to start (fail-closed, ADR 0009).
	AdminListen []string `toml:"admin_listen"`
	// AdminBaseURL is the admin plane's address as the family's phones
	// reach it, for invite links (api.md §3.11). Empty: the first admin
	// listen address. Never derived from a request's Host header.
	AdminBaseURL string `toml:"admin_base_url"`
	// InviteAppScheme is the custom URL scheme of the app build that invite
	// links open (qmember-dev during M1b, qmember in production).
	InviteAppScheme string `toml:"invite_app_scheme"`
	// MinFreeGB is the free-space guard (ADR 0022 §5), in GiB.
	MinFreeGB int64 `toml:"min_free_gb"`
	// MaxUploadGB is the largest accepted upload (api.md §3.1), in GiB.
	MaxUploadGB int64 `toml:"max_upload_gb"`
	// Transcode is "off" | "qsv" | "software" (ADR 0022 §5). M1 implements "off".
	Transcode string `toml:"transcode"`
	// PrintGate is "backup" | "off" (ADR 0014, ADR 0025): whether a code may
	// only be printed once what it opens is in the offsite backup.
	PrintGate string `toml:"print_gate"`
	// AIURL is the processing service (ADR 0027), "" for none.
	AIURL string `toml:"ai_url"`
}

// Print gates (ADR 0025).
const (
	PrintGateBackup = "backup"
	PrintGateOff    = "off"
)

// DefaultConfig returns the defaults used when config.toml is missing or a key
// is absent.
func DefaultConfig() Config {
	return Config{
		ViewerListen:    []string{fmt.Sprintf("127.0.0.1:%d", DefaultViewerPort)},
		InviteAppScheme: DefaultInviteAppScheme,
		MinFreeGB:       15,
		MaxUploadGB:     16,
		Transcode:       "off",
		PrintGate:       PrintGateBackup,
	}
}

// DefaultConfigTOML is written to config/config.toml when the data root is
// created. It names no admin address on purpose: the admin plane stays down
// until one is configured.
const DefaultConfigTOML = `# Qmember server configuration (sidecar-schema.md §6, ADR 0022).
# No paths and no secrets belong here. The data root is the --data argument.

# Viewer plane: printed codes, browsers, playback. Plain HTTP in development.
# In development, list the dev box's LAN and/or overlay (NetBird) addresses.
viewer_listen = ["127.0.0.1:8780"]

# The viewer address the app is told about (health, pairing). Empty: derived
# from the Host header of the app's request plus the viewer port.
viewer_base_url = ""

# Admin plane (/api/v1). Explicit private addresses only, never a wildcard.
# While this list is empty the admin plane refuses to start (fail-closed).
# Example: admin_listen = ["127.0.0.1:8781"]
admin_listen = []

# The admin plane's address as the family's phones reach it, used in invite
# links (http://<host>:<port>, no trailing slash). Empty: the first
# admin_listen address. Over plain http the host must be a private IP address
# or a name ending in .local, .lan, .home.arpa, .internal or .netbird.cloud;
# never a loopback address. Example: admin_base_url = "http://box.lan:8781"
admin_base_url = ""

# The URL scheme of the app build that invite links open: "qmember-dev" for
# the dev build (M1b), "qmember" for production builds.
invite_app_scheme = "qmember-dev"

# Free-space guard: refuse new uploads when less than this many GiB would be
# left on the data root's filesystem (ADR 0022 §5).
min_free_gb = 15

# Largest accepted upload, in GiB.
max_upload_gb = 16

# Web copies: "off" (development default; originals are served as they are).
transcode = "off"

# Printing QR codes: "backup" prints a code only once what it opens is in the
# offsite backup (ADR 0014). Backups arrive in M3, so until then this refuses
# every print. "off" is for test servers only: codes printed there are for
# trying out, because the address in them isn't permanent.
print_gate = "backup"

# The optional processing service (ai/README.md): search by meaning, faces, drafted titles.
# Empty: none, and the app doesn't show any of it. It gets the family's pictures, so only a
# loopback or private address is accepted. Example: ai_url = "http://127.0.0.1:8795"
ai_url = ""
`

// LoadConfig reads config/config.toml from the data root. A missing file gives
// the defaults. Unknown keys are an error, so a typo in admin_listen cannot
// silently leave the admin plane on a default.
func LoadConfig(r *Root) (Config, error) {
	cfg := DefaultConfig()
	data, err := os.ReadFile(r.Abs(ConfigFile))
	if errors.Is(err, os.ErrNotExist) {
		return cfg, nil
	}
	if err != nil {
		return cfg, err
	}
	return ParseConfig(data)
}

// ParseConfig parses config.toml content on top of the defaults.
func ParseConfig(data []byte) (Config, error) {
	cfg := DefaultConfig()
	md, err := toml.Decode(string(data), &cfg)
	if err != nil {
		return cfg, fmt.Errorf("%s: %w", ConfigFile, err)
	}
	if undecoded := md.Undecoded(); len(undecoded) > 0 {
		keys := make([]string, 0, len(undecoded))
		for _, k := range undecoded {
			keys = append(keys, k.String())
		}
		sort.Strings(keys)
		msg := fmt.Sprintf("%s: unknown key(s): %s", ConfigFile, strings.Join(keys, ", "))
		for _, k := range keys {
			if k == "data_dir" {
				msg += " (the data root is the --data argument; the config holds no paths)"
			}
		}
		return cfg, errors.New(msg)
	}
	return cfg, cfg.Validate()
}

// Validate checks value ranges.
func (c Config) Validate() error {
	if c.MinFreeGB < 0 {
		return fmt.Errorf("%s: min_free_gb must be >= 0", ConfigFile)
	}
	if c.MaxUploadGB < 1 {
		return fmt.Errorf("%s: max_upload_gb must be >= 1", ConfigFile)
	}
	switch c.Transcode {
	case "off":
	case "qsv", "software":
		return fmt.Errorf("%s: transcode = %q is not implemented yet; use \"off\"", ConfigFile, c.Transcode)
	default:
		return fmt.Errorf("%s: transcode must be \"off\", \"qsv\" or \"software\"", ConfigFile)
	}
	if c.PrintGate != PrintGateBackup && c.PrintGate != PrintGateOff {
		return fmt.Errorf("%s: print_gate must be \"backup\" or \"off\"", ConfigFile)
	}
	if c.AdminBaseURL != "" {
		u, err := url.Parse(c.AdminBaseURL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.Hostname() == "" ||
			(u.Path != "" && u.Path != "/") || strings.HasSuffix(c.AdminBaseURL, "/") || u.RawQuery != "" || u.Fragment != "" || u.User != nil {
			return fmt.Errorf("%s: admin_base_url must be an http(s) origin such as http://box.lan:8781, without a path or trailing slash", ConfigFile)
		}
	}
	if !schemeRe.MatchString(c.InviteAppScheme) || c.InviteAppScheme == "http" || c.InviteAppScheme == "https" {
		return fmt.Errorf("%s: invite_app_scheme must be a URL scheme such as \"qmember-dev\" or \"qmember\"", ConfigFile)
	}
	if c.ViewerBaseURL != "" {
		u, err := url.Parse(c.ViewerBaseURL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" ||
			strings.HasSuffix(c.ViewerBaseURL, "/") || u.RawQuery != "" || u.Fragment != "" {
			return fmt.Errorf("%s: viewer_base_url must be an http(s) base URL without a trailing slash", ConfigFile)
		}
	}
	if c.AIURL != "" && !privateOrigin(c.AIURL) {
		return fmt.Errorf("%s: ai_url must be an http(s) origin on this machine or in the private network, such as http://127.0.0.1:8795: the family's pictures are sent there", ConfigFile)
	}
	return nil
}

// overlay is 100.64.0.0/10, the range of NetBird and Tailscale.
var overlay = netip.MustParsePrefix("100.64.0.0/10")

// privateOrigin reports whether s is an http(s) origin whose host is a
// loopback, private or overlay address. Names are refused: what one resolves
// to can change, and with it who gets the pictures.
func privateOrigin(s string) bool {
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Port() == "" ||
		u.Path != "" || u.RawQuery != "" || u.Fragment != "" || u.User != nil {
		return false
	}
	ip, err := netip.ParseAddr(u.Hostname())
	if err != nil {
		return false
	}
	ip = ip.Unmap()
	return ip.IsLoopback() || ip.IsPrivate() || overlay.Contains(ip)
}

// MaxUploadBytes is max_upload_gb in bytes.
func (c Config) MaxUploadBytes() int64 { return c.MaxUploadGB * GiB }

// MinFreeBytes is min_free_gb in bytes.
func (c Config) MinFreeBytes() int64 { return c.MinFreeGB * GiB }
