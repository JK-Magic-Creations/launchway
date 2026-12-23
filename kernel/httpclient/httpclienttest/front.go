// Package httpclienttest is what a test needs in front of a server that only the home of HTTP may make.
package httpclienttest

import (
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"testing"
)

// BehindTLS puts a proxy that ends TLS in front of the server at base, as one stands where the platform is installed, and returns
// its address. It tells the server, as a trusted proxy does, that the request came over HTTPS. It ends with the test.
func BehindTLS(t testing.TB, base string) string {
	t.Helper()
	to, err := url.Parse(base)
	if err != nil {
		t.Fatal(err)
	}
	front := httptest.NewTLSServer(&httputil.ReverseProxy{Rewrite: func(p *httputil.ProxyRequest) {
		p.SetURL(to)
		p.Out.Host = p.In.Host
		p.Out.Header.Set("X-Forwarded-Proto", "https")
	}})
	t.Cleanup(front.Close)
	return front.Listener.Addr().String()
}
