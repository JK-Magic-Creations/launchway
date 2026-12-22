package api_test

import (
	"bytes"
	"log/slog"
	"net/netip"
	"strconv"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
)

// The limit on all the refused credentials of an address stops guessing; it never shuts out a credential that was lately
// accepted, so one bad program behind a company's address does not stop its people or its Stations.
func TestAnAcceptedCredentialIsNotShutOutByOthersRefusedFromItsAddress(t *testing.T) {
	w, _, _ := addressWorld(t, api.BucketConfig{Caller: generous(), Organization: generous(), Address: generous(), AuthFailure: generous(), AuthFailureAddress: api.Bucket{PerSecond: 1, Burst: 6}, MaxKeys: 100})
	if got := w.from("192.0.2.1:1", "alice").Code; got != 200 {
		t.Fatalf("alice: %d", got)
	}
	for i := range 6 {
		w.from("192.0.2.1:1", "guess-"+strconv.Itoa(i))
	}
	if got := w.from("192.0.2.1:1", "guess-again").Code; got != 429 {
		t.Fatalf("a new guess past the limit of the address: %d, want 429", got)
	}
	if got := w.from("192.0.2.1:1", "alice").Code; got != 200 {
		t.Errorf("alice, lately accepted, from the same address: %d, want 200", got)
	}
}

// Two proxies in a row, both named: the visitor is the nearest address that is neither, whatever the visitor wrote to the left
// of it. With no proxy named, the header says nothing.
func TestTheVisitorBehindTwoProxiesIsBelievedAndAForgedHopIsNot(t *testing.T) {
	for name, c := range map[string]struct {
		trusted []string
		want    string
	}{
		"both proxies named":    {[]string{"10.0.0.0/8", "198.51.100.0/24"}, "203.0.113.7"},
		"only the nearer named": {[]string{"10.0.0.0/8"}, "198.51.100.9"},
		"no proxy named":        {nil, "10.1.1.1"},
	} {
		w, lim, _ := addressWorld(t, api.BucketConfig{Caller: generous(), Organization: generous(), Address: generous(), AuthFailure: generous(), AuthFailureAddress: generous(), MaxKeys: 100}, c.trusted...)
		w.from("10.1.1.1:443", "", "X-Forwarded-For", "192.0.2.66, 203.0.113.7", "X-Forwarded-For", "198.51.100.9")
		if got := lim.last(); got != c.want {
			t.Errorf("%s: counted against %s, want %s", name, got, c.want)
		}
	}
}

// Every line of a request says where it came from, and through which proxy.
func TestTheLogSaysWhereARequestCameFrom(t *testing.T) {
	var out bytes.Buffer
	w := newWorld(t, options{tweak: func(_ *world, cfg *api.Config) {
		cfg.Logger = slog.New(slog.NewJSONHandler(&out, nil))
		cfg.TrustedProxies = prefixesOf("10.0.0.0/8")
	}})
	w.from("10.1.1.1:443", "alice", "X-Forwarded-For", "2001:db8::17")
	for _, want := range []string{`"client":"2001:db8::17"`, `"peer":"10.1.1.1"`} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("the log does not say %s: %s", want, out.String())
		}
	}
}

func prefixesOf(all ...string) []netip.Prefix {
	var out []netip.Prefix
	for _, p := range all {
		out = append(out, netip.MustParsePrefix(p))
	}
	return out
}
