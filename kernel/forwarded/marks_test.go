package forwarded_test

import (
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/forwarded"
)

// A request that came through the public proxy and whose marks show a program on that proxy's platform is counted under the shared
// address, whatever that program wrote in X-Forwarded-For.
func TestARequestRelayedByAProgramOfThePublicProxyIsCountedAsShared(t *testing.T) {
	named, err := forwarded.New([][]netip.Prefix{{netip.MustParsePrefix("10.0.0.0/8")}, {netip.MustParsePrefix("198.51.100.0/24")}})
	if err != nil {
		t.Fatal(err)
	}
	marked := named.With(forwarded.Marks{Client: "X-Visitor", Relayed: "X-Program"})
	for name, c := range map[string]struct {
		header map[string]string
		want   string
	}{
		"a visitor":                       {map[string]string{"X-Forwarded-For": "203.0.113.7, 198.51.100.1", "X-Visitor": "203.0.113.7"}, "203.0.113.7"},
		"no mark at all":                  {map[string]string{"X-Forwarded-For": "203.0.113.7, 198.51.100.1"}, forwarded.Shared().String()},
		"an address the program chose":    {map[string]string{"X-Forwarded-For": "203.0.113.99, 198.51.100.1", "X-Visitor": "2001:db8::5"}, forwarded.Shared().String()},
		"a mark that is not an address":   {map[string]string{"X-Forwarded-For": "203.0.113.7, 198.51.100.1", "X-Visitor": "203.0.113.7, 1.2.3.4"}, forwarded.Shared().String()},
		"the program's own mark":          {map[string]string{"X-Forwarded-For": "203.0.113.7, 198.51.100.1", "X-Visitor": "203.0.113.7", "X-Program": "evil.example"}, forwarded.Shared().String()},
		"not through the public proxy":    {map[string]string{"X-Forwarded-For": "10.9.9.9", "X-Program": "x", "X-Visitor": "203.0.113.99"}, "10.9.9.9"},
		"an IPv4 visitor written as IPv6": {map[string]string{"X-Forwarded-For": "203.0.113.7, 198.51.100.1", "X-Visitor": "::ffff:203.0.113.7"}, "203.0.113.7"},
	} {
		r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil)
		r.RemoteAddr = "10.1.2.3:4000"
		for k, v := range c.header {
			r.Header.Set(k, v)
		}
		if got := marked.Client(r).String(); got != c.want {
			t.Errorf("%s: the client is %s, want %s", name, got, c.want)
		}
		if name == "the program's own mark" && named.Client(r).String() != "203.0.113.7" {
			t.Errorf("with no marks named the headers are not read")
		}
	}
	// A missing client header is said, at most once a minute.
	var watch forwarded.Watch
	r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil)
	r.RemoteAddr = "10.1.2.3:4000"
	r.Header.Set("X-Forwarded-For", "203.0.113.7, 198.51.100.1")
	now := time.Unix(1_000_000, 0)
	for i, c := range []struct {
		after time.Duration
		want  string
	}{{0, forwarded.UnmarkedWarning}, {time.Second, ""}, {2 * time.Minute, forwarded.UnmarkedWarning}} {
		if got := watch.Warning(marked, r, now.Add(c.after)); got != c.want {
			t.Errorf("warning %d: %q, want %q", i, got, c.want)
		}
	}
}
