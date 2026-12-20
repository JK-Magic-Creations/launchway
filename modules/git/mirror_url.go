package git

import (
	"fmt"
	"net/netip"
	"net/url"
	"regexp"
	"strings"
)

var (
	scpURL      = regexp.MustCompile(`^([A-Za-z0-9._-]{1,64})@([A-Za-z0-9][A-Za-z0-9.-]{0,253}):[A-Za-z0-9._~/-]{1,200}$`)
	numericHost = regexp.MustCompile(`^[0-9.]+$`)
)

// validMirrorURL checks where a mirror pushes: an https address, an ssh address, or Git's short ssh form. An https address has no user
// part at all, because a token written as the user name (https://ghp_xxx@host/o/r) would be kept in the record, shown by the API
// and written to the ledger, none of which may hold a credential; the credential is the reference the mirror names. An ssh address
// may name the account (git@github.com) and never a password. The host must be a public name or address: a literal loopback,
// link-local, private or unspecified address, a name with no dot (a cluster's own short names), a name under .svc, .cluster.local,
// .local, .internal or .localhost, and a host that starts with '-' are refused, so a mirror cannot be pointed at the installation's
// own services. The Station that pushes resolves the name, and checks the address it got again.
func validMirrorURL(raw string) error {
	bad := func(why string) error { return refuse(ErrInvalid, fmt.Sprintf("the address of a mirror %s", why)) }
	switch {
	case raw == "" || len(raw) > 256:
		return bad("is 1 to 256 characters")
	case hasControls.MatchString(raw):
		return bad("holds a space or a control character")
	case strings.HasPrefix(raw, "-"):
		return bad("starts with '-'")
	}
	if m := scpURL.FindStringSubmatch(raw); m != nil {
		return validTargetHost(m[2])
	}
	u, err := url.Parse(raw)
	switch {
	case err != nil || u.Hostname() == "":
		return bad("is not an https or ssh address")
	case u.Scheme != "https" && u.Scheme != "ssh":
		return bad("is not an https or ssh address")
	case u.RawQuery != "" || u.Fragment != "":
		return bad("holds a query or a fragment")
	case u.User != nil && u.Scheme == "https":
		return bad("holds a user part: an https address has none, and the credential is the reference the mirror names")
	case u.User != nil:
		if _, has := u.User.Password(); has {
			return bad("holds a password: give the credential as a reference to a store")
		}
	}
	return validTargetHost(u.Hostname())
}

// validTargetHost refuses a host that is the installation's own side of the network.
func validTargetHost(host string) error {
	bad := func(why string) error { return refuse(ErrInvalid, fmt.Sprintf("the host of a mirror %s", why)) }
	h := strings.ToLower(strings.TrimSuffix(host, "."))
	if strings.HasPrefix(h, "-") {
		return bad("starts with '-'")
	}
	if ip, err := netip.ParseAddr(h); err == nil {
		ip = ip.Unmap()
		if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified() || ip.IsMulticast() {
			return bad("is a loopback, link-local, private or unspecified address")
		}
		return nil
	}
	if numericHost.MatchString(h) {
		return bad("is a number that is not a full IP address")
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
