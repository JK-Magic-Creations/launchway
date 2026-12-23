package git

import (
	"fmt"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"github.com/jk-magic-creations/launchway-kernel/kernel/httpclient"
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
		if internal && httpclient.Inside(ip) {
			return nil // a private address, chosen on purpose; loopback, link-local, a cloud's metadata address and the rest stay refused
		}
		if httpclient.Blocked(ip) {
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
