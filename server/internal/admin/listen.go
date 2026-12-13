package admin

import (
	"errors"
	"fmt"
	"net"
	"net/netip"
	"strconv"
)

// ErrNoAdminAddress is the fail-closed refusal of ADR 0009: without an
// explicitly configured address the admin plane does not start.
var ErrNoAdminAddress = errors.New("admin plane: no listen address configured (admin_listen in config/config.toml, or --admin-listen); refusing to start (fail-closed, ADR 0009)")

// cgnat is 100.64.0.0/10, the range overlay networks (NetBird, Tailscale)
// assign from.
var cgnat = netip.MustParsePrefix("100.64.0.0/10")

// CheckListen validates the admin plane's listen addresses: at least one,
// each an explicit IP literal with a port, never a wildcard, and private
// (loopback, RFC 1918, the 100.64/10 overlay range, or IPv6 ULA). A
// hostname is refused: the address must not depend on name resolution.
func CheckListen(addrs []string) error {
	if len(addrs) == 0 {
		return ErrNoAdminAddress
	}
	for _, a := range addrs {
		host, port, err := net.SplitHostPort(a)
		if err != nil {
			return fmt.Errorf("admin plane: listen address %q: %w", a, err)
		}
		if p, err := strconv.Atoi(port); err != nil || p < 0 || p > 65535 {
			return fmt.Errorf("admin plane: listen address %q: bad port", a)
		}
		if host == "" {
			return fmt.Errorf("admin plane: listen address %q has no host; a wildcard bind is never allowed (ADR 0009)", a)
		}
		ip, err := netip.ParseAddr(host)
		if err != nil {
			return fmt.Errorf("admin plane: listen address %q: the host must be an IP address, not a name", a)
		}
		ip = ip.Unmap()
		if ip.IsUnspecified() {
			return fmt.Errorf("admin plane: listen address %q is a wildcard; bind an explicit private address (ADR 0009)", a)
		}
		if !(ip.IsLoopback() || ip.IsPrivate() || cgnat.Contains(ip)) {
			return fmt.Errorf("admin plane: listen address %q is not a private address (loopback, LAN, or overlay); refusing (ADR 0009)", a)
		}
	}
	return nil
}
