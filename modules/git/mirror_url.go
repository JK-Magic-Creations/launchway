package git

import (
	"fmt"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strings"
)

// numberForm matches a host written as numbers in any of the forms a resolver reads as an address: decimal, octal (a leading zero) and
// hexadecimal parts, with or without dots (0x7f.0.0.1, 017700000001, 2130706433, 127.1).
var numberForm = regexp.MustCompile(`^(0x[0-9a-f]*|[0-9]+)(\.(0x[0-9a-f]*|[0-9]+))*$`)

// validMirrorURL checks where a mirror pushes: an https address with no user part and a host that is public. Only https is served
// by a Station today, so an ssh address and Git's short ssh form are refused here and not left to be tried again for ever. A token
// written as the user (https://ghp_xxx@host/o/r) would be kept in the record, shown by the API and written to the ledger, none of
// which may hold a credential; the credential is the reference the mirror names. The host must be a public name or address (see
// validTargetHost). The Station that pushes resolves the name and checks every address it got, and pins the one it checked.
func validMirrorURL(raw string, internal bool) error {
	bad := func(why string) error { return refuse(ErrInvalid, fmt.Sprintf("the address of a mirror %s", why)) }
	switch {
	case raw == "" || len(raw) > 256:
		return bad("is 1 to 256 characters")
	case hasControls.MatchString(raw):
		return bad("holds a space or a control character")
	case strings.HasPrefix(raw, "-"):
		return bad("starts with '-'")
	}
	u, err := url.Parse(raw)
	switch {
	case err != nil || u.Hostname() == "" || u.Scheme != "https":
		return bad("is not an https address: a Station pushes only to https addresses")
	case u.User != nil:
		return bad("holds a user part: an https address has none, and the credential is the reference the mirror names")
	case u.RawQuery != "" || u.Fragment != "":
		return bad("holds a query or a fragment")
	}
	return validTargetHost(u.Hostname(), internal)
}

// validTargetHost (with internal false) refuses a host that is the installation's own side of the network: a literal address of a range that is not public,
// a number written in a form other than four decimal parts, a name with no dot, and the names a cluster or a network gives itself.
func validTargetHost(host string, internal bool) error {
	bad := func(why string) error { return refuse(ErrInvalid, fmt.Sprintf("the host of a mirror %s", why)) }
	h := strings.ToLower(strings.TrimSuffix(host, "."))
	if strings.HasPrefix(h, "-") {
		return bad("starts with '-'")
	}
	if ip, err := netip.ParseAddr(h); err == nil {
		if internal && insideAddress(ip) {
			return nil // a private address, chosen on purpose; loopback, link-local, a cloud's metadata address and the rest stay refused
		}
		if blockedAddress(ip) {
			return bad("is an address that is not public: loopback, link-local, private, shared, reserved, multicast, or one that embeds another")
		}
		return nil
	}
	if numberForm.MatchString(h) || strings.HasPrefix(h, "0x") {
		return bad("is a number that is not four decimal parts: a resolver may read it as an address of this installation's side of the network")
	}
	if internal {
		if h == "localhost" || strings.HasSuffix(h, ".localhost") || slices.Contains(metadataNames(), h) {
			return bad("is this machine or a cloud's metadata service, which no choice allows")
		}
		return nil // a name inside a network, chosen on purpose
	}
	if !strings.Contains(h, ".") {
		return bad("is a name with no dot, which names a host inside a cluster or a network")
	}
	for _, suffix := range []string{".svc", ".cluster.local", ".local", ".internal", ".localhost", ".home.arpa"} {
		if strings.HasSuffix(h, suffix) {
			return bad("is a name inside a cluster or a network")
		}
	}
	return nil
}

// metadataNames are the names a cloud gives its metadata service, which hands out credentials: no choice allows a mirror to push to them.
func metadataNames() []string {
	return []string{"metadata", "metadata.google.internal", "metadata.goog", "instance-data", "instance-data.ec2.internal", "metadata.tencentyun.com", "metadata.azure.internal"}
}

// insideAddress says whether an address is one a person may choose a mirror to push to: private (RFC 1918), unique local and shared
// (CGNAT), but not the metadata addresses inside those ranges.
func insideAddress(ip netip.Addr) bool {
	ip = ip.Unmap()
	if ip == netip.MustParseAddr("fd00:ec2::254") || ip == netip.MustParseAddr("100.100.100.200") {
		return false
	}
	return ip.IsPrivate() || netip.MustParsePrefix("100.64.0.0/10").Contains(ip)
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

// blockedAddress says whether an address is one a mirror may not be pushed to. An IPv4 address written in IPv6 (::ffff:a.b.c.d) is
// judged as the IPv4 address.
func blockedAddress(ip netip.Addr) bool {
	ip = ip.Unmap()
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsInterfaceLocalMulticast() || ip.IsUnspecified() || ip.IsMulticast() {
		return true
	}
	for _, p := range blockedPrefixes() {
		if p.Contains(ip) {
			return true
		}
	}
	return false
}
