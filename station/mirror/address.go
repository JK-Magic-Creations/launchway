package mirror

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"slices"
	"strings"
)

var (
	errAddressRefused = errors.New("mirror: the address is one this Station does not push to")
	errUnresolved     = errors.New("mirror: the host did not resolve")
)

// Resolver looks a host up and returns its addresses.
type Resolver func(ctx context.Context, host string) ([]netip.Addr, error)

func systemResolver(ctx context.Context, host string) ([]netip.Addr, error) {
	return net.DefaultResolver.LookupNetIP(ctx, "ip", host)
}

// blockedPrefixes are the ranges besides those netip names that are not public: this network, shared address space (CGNAT), the
// protocol and benchmark ranges, the documentation ranges, reserved and broadcast, NAT64, the old IPv4-compatible form and 6to4.
func blockedPrefixes() []netip.Prefix {
	var out []netip.Prefix
	for _, p := range []string{"0.0.0.0/8", "100.64.0.0/10", "192.0.0.0/24", "192.0.2.0/24", "198.18.0.0/15", "198.51.100.0/24", "203.0.113.0/24", "240.0.0.0/4",
		"64:ff9b::/96", "64:ff9b:1::/48", "::/96", "2002::/16", "2001:db8::/32", "100::/64"} {
		out = append(out, netip.MustParsePrefix(p))
	}
	return out
}

// blocked says whether an address is one this Station does not push to unless the operator allowed the host: loopback, private (RFC 1918
// and unique local), link-local (169.254.169.254 of a cloud's metadata among them), shared, reserved, multicast and unspecified
// addresses, and the forms that embed another address (IPv4-mapped, IPv4-compatible, NAT64, 6to4), judged as the address they hold.
func blocked(ip netip.Addr) bool {
	ip = ip.Unmap()
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsInterfaceLocalMulticast() || ip.IsUnspecified() || ip.IsMulticast() {
		return true
	}
	return slices.ContainsFunc(blockedPrefixes(), func(p netip.Prefix) bool { return p.Contains(ip) })
}

// metadataV6 is the metadata address of a cloud's IPv6 network, which is inside the unique local range.
func metadataV6() netip.Addr { return netip.MustParseAddr("fd00:ec2::254") }

// allowable says whether an address is one an operator may allow a host to be at: private (RFC 1918), unique local and shared (CGNAT)
// addresses, an in-house network, and nothing else. Loopback, link-local (the metadata address among them), unspecified and multicast
// addresses, the reserved and documentation ranges and every form that embeds another address are never allowable, whatever the list says.
func allowable(ip netip.Addr) bool {
	ip = ip.Unmap()
	if ip == metadataV6() || ip == netip.MustParseAddr("100.100.100.200") {
		return false // a cloud's metadata addresses, inside the private and shared ranges
	}
	return ip.IsPrivate() || netip.MustParsePrefix("100.64.0.0/10").Contains(ip)
}

// refusedAddress says whether the Station refuses to push to an address: any that is not public, but an allowable one when the host was
// named by the operator AND the mirror's own settings say it may be inside a network (both must agree).
func refusedAddress(ip netip.Addr, mayBeInside bool) bool {
	if allowable(ip) {
		return !mayBeInside
	}
	return blocked(ip)
}

// checkedPins resolves the host of the mirror's address, refuses it when any address it gave is not public (unless the operator named the
// host), and returns the pins for git (http.curloptResolve entries) that make git connect to the addresses that were checked and to no
// other, so a name that answers differently a moment later cannot lead the push somewhere else. A literal address needs no pin.
func (h *Handler) checkedPins(ctx context.Context, raw string, insideChosen bool) ([]string, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" {
		return nil, errAddressRefused
	}
	host, port := strings.ToLower(u.Hostname()), u.Port()
	if port == "" {
		port = "443"
	}
	allowed := insideChosen && slices.Contains(h.AllowHosts, host)
	if ip, perr := netip.ParseAddr(host); perr == nil {
		if refusedAddress(ip, allowed) {
			return nil, fmt.Errorf("%w: %s", errAddressRefused, "a literal address that is not public")
		}
		return nil, nil
	}
	resolve := h.Resolve
	if resolve == nil {
		resolve = systemResolver
	}
	addrs, err := resolve(ctx, host)
	if err != nil || len(addrs) == 0 {
		return nil, fmt.Errorf("%w: %w", errUnresolved, err)
	}
	list := make([]string, 0, len(addrs))
	for _, a := range addrs {
		if refusedAddress(a, allowed) {
			return nil, fmt.Errorf("%w: %s resolves to an address that is not public", errAddressRefused, host)
		}
		if a.Is6() && !a.Is4In6() {
			list = append(list, "["+a.String()+"]")
		} else {
			list = append(list, a.Unmap().String())
		}
	}
	return []string{host + ":" + port + ":" + strings.Join(list, ",")}, nil
}
