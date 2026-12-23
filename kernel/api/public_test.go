package api_test

import (
	"bytes"
	"log/slog"
	"net/netip"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/forwarded"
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

// Two proxies in a row, both named: one entry is read past for the second and no more, whatever the visitor wrote to the left.
// A visitor whose own address is in the second proxy's networks (a program run on a public proxy) is itself the client. With
// no proxy named, the header says nothing.
func TestTheVisitorBehindTwoProxiesIsBelievedAndAForgedHopIsNot(t *testing.T) {
	for name, c := range map[string]struct {
		trusted []string
		sent    string
		want    string
	}{
		"both proxies named":            {[]string{"10.0.0.0/8", "198.51.100.0/24"}, "192.0.2.66, 203.0.113.7", "203.0.113.7"},
		"a visitor inside the second's": {[]string{"10.0.0.0/8", "198.51.100.0/24"}, "192.0.2.66, 198.51.100.77", "198.51.100.77"},
		"only the nearer named":         {[]string{"10.0.0.0/8"}, "192.0.2.66, 203.0.113.7", "198.51.100.9"},
		"no proxy named":                {nil, "192.0.2.66, 203.0.113.7", "10.1.1.1"},
	} {
		w, lim, _ := addressWorld(t, api.BucketConfig{Caller: generous(), Organization: generous(), Address: generous(), AuthFailure: generous(), AuthFailureAddress: generous(), MaxKeys: 100}, c.trusted...)
		w.from("10.1.1.1:443", "", "X-Forwarded-For", c.sent, "X-Forwarded-For", "198.51.100.9")
		if got := lim.last(); got != c.want {
			t.Errorf("%s: counted against %s, want %s", name, got, c.want)
		}
	}
}

// A server with no proxy named says loudly, and not on every request, that one is in front of it.
func TestAProxyNobodyNamedIsSaidOnce(t *testing.T) {
	var out bytes.Buffer
	w := newWorld(t, options{tweak: func(_ *world, cfg *api.Config) { cfg.Logger = slog.New(slog.NewJSONHandler(&out, nil)) }})
	said := func() int { return strings.Count(out.String(), forwarded.UnnamedWarning) }
	w.from("10.1.1.1:443", "alice")
	if said() != 0 {
		t.Error("said for a request with no header")
	}
	for range 5 {
		w.from("10.1.1.1:443", "alice", "X-Forwarded-For", "203.0.113.7")
	}
	if said() != 1 {
		t.Errorf("said %d times in a moment", said())
	}
	w.clk.Advance(2 * time.Minute)
	w.from("10.1.1.1:443", "alice", "X-Forwarded-For", "203.0.113.7")
	if said() != 2 {
		t.Errorf("said %d times after a while", said())
	}
}

// A cookie beside a credential, which anybody may set and a proxy in front may change, makes it no other credential: one with
// a valid token cannot push the others out of the memory of accepted ones.
func TestACookieBesideACredentialMakesItNoOther(t *testing.T) {
	w, _, _ := addressWorld(t, api.BucketConfig{Caller: generous(), Organization: generous(), Address: generous(), AuthFailure: generous(), AuthFailureAddress: api.Bucket{PerSecond: 1, Burst: 6}, MaxKeys: 100})
	if got := w.from("192.0.2.1:1", "alice", "Cookie", "a=1").Code; got != 200 {
		t.Fatalf("alice: %d", got)
	}
	for i := range 7 {
		w.from("192.0.2.1:1", "guess-"+strconv.Itoa(i))
	}
	if got := w.from("192.0.2.1:1", "alice", "Cookie", "a=2").Code; got != 200 {
		t.Errorf("alice with another cookie beside her token: %d", got)
	}
}

// Every line of a request says where it came from, and through which proxy.
func TestTheLogSaysWhereARequestCameFrom(t *testing.T) {
	var out bytes.Buffer
	w := newWorld(t, options{tweak: func(_ *world, cfg *api.Config) {
		cfg.Logger = slog.New(slog.NewJSONHandler(&out, nil))
		cfg.TrustedProxies = [][]netip.Prefix{prefixesOf("10.0.0.0/8")}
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
