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
		"64:ff9b::a00:1": true, "64:ff9b:1::a00:1": true, "2002:a00:1::1": true, "2001:0:a00:1::1": true, "::a00:1": true, "2001:db8::1": true, "fec0::1": true,
		"0.1.2.3": true, "192.0.0.8": true, "192.0.2.1": true, "192.88.99.1": true, "198.18.0.1": true, "198.19.255.255": true, "198.51.100.1": true,
		"203.0.113.1": true, "240.0.0.1": true, "255.255.255.255": true,
		"192.0.1.1": false, "198.20.0.1": false, "223.255.255.254": false, "2001:4860:4860::8888": false, "2003::1": false,
		"fec0::1%lo": true, "64:ff9b::a9fe:a9fe%lo": true, "::ffff:0:a9fe:a9fe": true, "3fff::1": true, "2001:2::1": true, "5f00::1": true,
		"8.8.8.8": false, "1.1.1.1": false, "2606:4700::1111": false, "100.128.0.1": false,
	} {
		if got := Blocked(netip.MustParseAddr(addr)); got != want {
			t.Errorf("Blocked(%s) = %v, want %v", addr, got, want)
		}
	}
}

func TestControlRefusesAnAddressItCannotRead(t *testing.T) {
	s := &settings{}
	if err := s.control("tcp", "not-an-address", nil); err == nil {
		t.Fatal("an unreadable address was let through")
	}
	// Naming a zone does not take an address out of the ranges.
	for _, address := range []string{"[fec0::1%lo]:443", "[64:ff9b::a9fe:a9fe%lo]:443"} {
		if err := s.control("tcp", address, nil); err == nil {
			t.Errorf("%s was let through", address)
		}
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
