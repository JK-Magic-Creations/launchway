package store

import "testing"

func TestHostChecksRefuseTakeoverAndPunycode(t *testing.T) {
	r := &Registry{suffix: ".example.test"}
	for _, c := range []struct {
		handle, host string
		idn, ok      bool
	}{
		{"acme", "", false, true},
		{"acme", "ci.acme.io", false, true},
		{"acme", "acme.example.test", false, true},   // its own label under the wildcard domain
		{"acme", "bravo.example.test", false, false}, // another Organization's address
		{"acme", "admin.example.test", false, false}, // a reserved one
		{"acme", "example.test", false, false},       // the bare domain
		{"acme", "a.b.example.test", false, false},   // deeper under it
		{"acme", "xn--acme-9ua.io", false, false},    // punycode, not asked for
		{"acme", "xn--acme-9ua.io", true, true},      // asked for
		{"acme", "bad_host.io", false, false},        // not a domain name
		{"acme", "-bad.io", false, false},
	} {
		err := r.checkHost(c.handle, c.host, c.idn)
		if (err == nil) != c.ok {
			t.Errorf("checkHost(%q, %q, idn=%v): %v", c.handle, c.host, c.idn, err)
		}
	}
}
