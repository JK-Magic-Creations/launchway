package forwarded_test

import (
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/kernel/forwarded"
)

func network(t *testing.T, proxies ...string) forwarded.Network {
	t.Helper()
	var named [][]netip.Prefix
	for _, p := range proxies {
		named = append(named, []netip.Prefix{netip.MustParsePrefix(p)})
	}
	n, err := forwarded.New(named)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func from(peer string, forwardedFor ...string) *http.Request {
	return &http.Request{RemoteAddr: peer, Header: http.Header{"X-Forwarded-For": forwardedFor}}
}

// What the server says of its proxies, at its start and on the operator's page, is what it was given.
func TestTheProxiesAreSaidAsNamed(t *testing.T) {
	none := network(t)
	if len(none.Proxies()) != 0 || !strings.Contains(none.Describe(), "no proxy is named") {
		t.Errorf("none: %v, %q", none.Proxies(), none.Describe())
	}
	two := network(t, "10.0.0.0/8", "198.18.0.0/15")
	if got := two.Proxies(); len(got) != 2 || !slices.Equal(got[0], []string{"10.0.0.0/8"}) || !slices.Equal(got[1], []string{"198.18.0.0/15"}) {
		t.Errorf("two: %v", got)
	}
	for _, part := range []string{"from [10.0.0.0/8]", "one entry in [198.18.0.0/15] is skipped", "the next entry is the client"} {
		if !strings.Contains(two.Describe(), part) {
			t.Errorf("%q does not say %q", two.Describe(), part)
		}
	}
}

// A reading holds who connected, who the client was taken to be and the last entries of the header, each cut to a length.
func TestAReadingSaysWhoConnectedAndWhoWasBelieved(t *testing.T) {
	n := network(t, "10.0.0.0/8")
	got := n.Read(from("10.1.2.3:4000", "203.0.113.7"))
	if got.Peer != "10.1.2.3" || got.Client != "203.0.113.7" || got.Proxies != 1 || !slices.Equal(got.ForwardedFor, []string{"203.0.113.7"}) {
		t.Errorf("through a proxy: %+v", got)
	}
	got = n.Read(from("198.51.100.1:4000", "203.0.113.7"))
	if got.Peer != "198.51.100.1" || got.Client != "198.51.100.1" {
		t.Errorf("a header from a stranger: %+v", got)
	}
	long := strings.Repeat("9", 100)
	entries := strings.Repeat("203.0.113.9, ", 40) + long
	got = n.Read(from("10.1.2.3:4000", entries))
	if len(got.ForwardedFor) != 16 || len(got.ForwardedFor[15]) != 64 || got.Client != "10.1.2.3" {
		t.Errorf("a long header: %d entries, client %s", len(got.ForwardedFor), got.Client)
	}
	got = n.Read(from("not an address"))
	if got.Peer != "" || got.Client != "" || got.ForwardedFor == nil {
		t.Errorf("a peer that cannot be read: %+v", got)
	}
}

// A header whose every entry is in the proxies' networks leaves the leftmost as the client, and one that is empty leaves the
// peer; a proxy that is not the first named one is never short.
func TestTheEndsOfTheHeader(t *testing.T) {
	n := network(t, "10.0.0.0/8", "198.18.0.0/15")
	if got := n.Client(from("10.0.0.1:1", "198.18.0.1, 198.18.0.2")); got.String() != "198.18.0.1" {
		t.Errorf("all entries are proxies': %v", got)
	}
	if got := n.Client(from("10.0.0.1:1")); got.String() != "10.0.0.1" {
		t.Errorf("no header: %v", got)
	}
	if n.Short(from("203.0.113.1:1", "203.0.113.2")) {
		t.Error("a request from a stranger is called short")
	}
	if !n.Short(from("10.0.0.1:1", "203.0.113.2, nonsense")) {
		t.Error("a request whose last entry is no address is not called short")
	}
	if network(t, "10.0.0.0/8").Short(from("10.0.0.1:1", "203.0.113.2")) {
		t.Error("one proxy alone cannot be short")
	}
}
