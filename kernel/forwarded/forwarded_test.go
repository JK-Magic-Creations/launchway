package forwarded_test

import (
	"crypto/tls"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/kernel/forwarded"
)

func request(t *testing.T, peer string, headers map[string][]string) *http.Request {
	t.Helper()
	r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil)
	r.RemoteAddr = peer
	for k, vs := range headers {
		for _, v := range vs {
			r.Header.Add(k, v)
		}
	}
	return r
}

// The cases are the ones kept in kernel/api/testdata/forwarded.json, which the API's tests read as well.
func TestTheClientAddressIsReadOnlyThroughTrustedProxiesFromTheRightHand(t *testing.T) {
	raw, err := os.ReadFile("../api/testdata/forwarded.json")
	if err != nil {
		t.Fatal(err)
	}
	var table struct {
		Trusted [][]netip.Prefix `json:"trusted"`
		Cases   []struct {
			Name      string   `json:"name"`
			Peer      string   `json:"peer"`
			Forwarded []string `json:"forwarded"`
			Want      string   `json:"want"`
		} `json:"cases"`
	}
	if err = json.Unmarshal(raw, &table); err != nil {
		t.Fatal(err)
	}
	network, err := forwarded.New(table.Trusted)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range table.Cases {
		if got := network.Client(request(t, c.Peer, map[string][]string{"X-Forwarded-For": c.Forwarded})).String(); got != c.Want {
			t.Errorf("%s: the client is %s, want %s", c.Name, got, c.Want)
		}
	}
	if got := (forwarded.Network{}).Client(request(t, "10.1.1.1:1", map[string][]string{"X-Forwarded-For": {"203.0.113.5"}})); got.String() != "10.1.1.1" {
		t.Errorf("no proxies are trusted and the header was read: %s", got)
	}
	if got := network.Client(request(t, "not an address", nil)); got.IsValid() {
		t.Errorf("a peer that cannot be read has the address %s", got)
	}
}

func TestARequestIsSecureOnlyOnTLSOrByTheWordOfTheNearestTrustedProxy(t *testing.T) {
	network, err := forwarded.New([][]netip.Prefix{{netip.MustParsePrefix("10.0.0.0/8")}})
	if err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct {
		peer  string
		proto []string
		tls   bool
		want  bool
	}{
		"a trusted proxy that ended TLS":     {"10.1.1.1:1", []string{"https"}, false, true},
		"a trusted proxy that did not":       {"10.1.1.1:1", []string{"http"}, false, false},
		"a trusted proxy that said nothing":  {"10.1.1.1:1", nil, false, false},
		"a stranger that wrote the header":   {"192.0.2.1:1", []string{"https"}, false, false},
		"the nearest proxy says http":        {"10.1.1.1:1", []string{"https, http"}, false, false},
		"the nearest proxy says https":       {"10.1.1.1:1", []string{"http, https"}, false, true},
		"two header lines, the last decides": {"10.1.1.1:1", []string{"https", "http"}, false, false},
		"case and spacing":                   {"10.1.1.1:1", []string{" HTTPS "}, false, true},
		"a connection that is TLS itself":    {"192.0.2.1:1", nil, true, true},
		"a peer that cannot be read":         {"nonsense", []string{"https"}, false, false},
	} {
		r := request(t, tc.peer, map[string][]string{"X-Forwarded-Proto": tc.proto})
		if tc.tls {
			r.TLS = &tls.ConnectionState{}
		}
		if got := network.Secure(r); got != tc.want {
			t.Errorf("%s: secure %v, want %v", name, got, tc.want)
		}
	}
}

func TestTheListOfProxiesIsCheckedAndCopied(t *testing.T) {
	for _, bad := range []string{"0.0.0.0/0", "::/0", "0.0.0.0/7", "2000::/15", "::ffff:10.0.0.0/104", "10.1.2.3/8", "fd00::1/16"} {
		if err := forwarded.Check(netip.MustParsePrefix(bad)); err == nil {
			t.Errorf("%s was accepted", bad)
		}
	}
	for _, ok := range []string{"10.0.0.0/8", "fd00::/16", "192.0.2.7/32"} {
		if err := forwarded.Check(netip.MustParsePrefix(ok)); err != nil {
			t.Errorf("%s: %v", ok, err)
		}
	}
	if err := forwarded.Check(netip.MustParsePrefix("10.1.2.3/8")); !errors.Is(err, forwarded.ErrHostBits) {
		t.Errorf("a network with host bits set: %v, want ErrHostBits", err)
	}
	if err := forwarded.Check(netip.Prefix{}); err == nil {
		t.Error("no network was accepted")
	}
	proxies := []netip.Prefix{netip.MustParsePrefix("127.0.0.0/8")}
	network, err := forwarded.New([][]netip.Prefix{proxies})
	if err != nil {
		t.Fatal(err)
	}
	proxies[0] = netip.MustParsePrefix("10.0.0.0/8")
	if got := network.Client(request(t, "127.0.0.1:1", map[string][]string{"X-Forwarded-For": {"203.0.113.5"}})); got.String() != "203.0.113.5" {
		t.Errorf("the caller changed the proxies after the Network was made: %s", got)
	}
	for _, p := range []netip.Prefix{{}, netip.MustParsePrefix("127.0.0.1/8")} {
		if _, err = forwarded.New([][]netip.Prefix{{p}}); err == nil {
			t.Errorf("trusted proxy %q was accepted; want an invalid or unmasked network refused", p)
		}
	}
}

func TestAProxyWithNoNetworkIsRefused(t *testing.T) {
	if _, err := forwarded.New([][]netip.Prefix{{netip.MustParsePrefix("10.0.0.0/8")}, {}}); err == nil {
		t.Error("an empty proxy was accepted")
	}
}
