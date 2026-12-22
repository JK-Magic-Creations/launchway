package forwarded_test

import (
	"net/http"
	"net/netip"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/kernel/forwarded"
)

// A public proxy in front of a listener that passes TLS through: the server's one proxy is what connects, and the public proxy
// adds the visitor's address. A program on that proxy's own platform has an address in its networks. Named as a second proxy,
// those networks have it read past and the address it wrote believed; not named, it is counted as itself.
func TestAWorkerBehindAPassthroughCannotNameItsOwnAddressUnlessThePublicProxyIsNamed(t *testing.T) {
	ours := []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}
	public := []netip.Prefix{netip.MustParsePrefix("198.18.0.0/15")}
	r := &http.Request{RemoteAddr: "10.1.2.3:4000", Header: http.Header{"X-Forwarded-For": {"203.0.113.251, 198.18.0.9"}}}
	for _, c := range []struct {
		name    string
		proxies [][]netip.Prefix
		want    string
	}{
		{"one proxy, ours", [][]netip.Prefix{ours}, "198.18.0.9"},
		{"the public proxy named too, which is wrong here", [][]netip.Prefix{ours, public}, "203.0.113.251"},
	} {
		network, err := forwarded.New(c.proxies)
		if err != nil {
			t.Fatal(err)
		}
		if got := network.Client(r).String(); got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
	}
}
