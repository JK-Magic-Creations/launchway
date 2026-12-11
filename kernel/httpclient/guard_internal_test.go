package httpclient

import (
	"net/http"
	"net/netip"
	"net/url"
	"testing"
)

func TestBlockedCoversTheInsideAddresses(t *testing.T) {
	for addr, want := range map[string]bool{
		"127.0.0.1": true, "::1": true, "169.254.169.254": true, "fe80::1": true, "10.1.2.3": true, "172.16.0.1": true,
		"192.168.1.1": true, "fd00::1": true, "100.64.0.1": true, "0.0.0.0": true, "::": true, "224.0.0.1": true, "ff02::1": true,
		"::ffff:127.0.0.1": true, "::ffff:10.0.0.1": true,
		"8.8.8.8": false, "1.1.1.1": false, "2606:4700::1111": false, "100.128.0.1": false,
	} {
		if got := blocked(netip.MustParseAddr(addr)); got != want {
			t.Errorf("blocked(%s) = %v, want %v", addr, got, want)
		}
	}
}

func TestControlRefusesAnAddressItCannotRead(t *testing.T) {
	s := &settings{}
	if err := s.control("tcp", "not-an-address", nil); err == nil {
		t.Fatal("an unreadable address was let through")
	}
	if err := s.control("tcp", "8.8.8.8:443", nil); err != nil {
		t.Fatalf("a public address was refused: %v", err)
	}
}

func request(t *testing.T, raw string) *http.Request {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	return &http.Request{URL: u}
}

func TestRedirectNeverLeavesHTTPSForHTTP(t *testing.T) {
	s := &settings{redirects: 5}
	via := []*http.Request{request(t, "https://a.example/x")}
	if err := s.redirect(request(t, "http://a.example/y"), via); err == nil {
		t.Fatal("a redirect from https to http was followed")
	}
	if err := s.redirect(request(t, "https://a.example/y"), via); err != nil {
		t.Fatalf("a redirect on the same host was refused: %v", err)
	}
	if err := s.redirect(request(t, "https://b.example/y"), via); err == nil {
		t.Fatal("a redirect to another host was followed")
	}
	if err := s.redirect(request(t, "https://a.example/y"), make([]*http.Request, 6)); err == nil {
		t.Fatal("more redirects than allowed were followed")
	}
}
