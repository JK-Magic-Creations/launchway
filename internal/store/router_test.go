package store

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
)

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

func TestCloneHostAsksForOneOrganizationOutsideTheLockAndRemembersIt(t *testing.T) {
	reg := &Registry{multi: true}
	rt := &Router{reg: reg, suffix: ".example.test"}
	var calls atomic.Int32
	slow, release := make(chan struct{}), make(chan struct{})
	rt.lookup = func(_ context.Context, id BaseID) (Base, error) {
		calls.Add(1)
		switch id {
		case "bs_slow":
			close(slow)
			<-release
			return Base{ID: id, Handle: "slow"}, nil
		case "bs_down":
			return Base{}, errors.New("the database is down")
		}
		return Base{ID: id, Handle: string(id)[3:]}, nil
	}
	sc := func(id string) Scope { return Scope{id: BaseID(id)} }
	done := make(chan struct{})
	go func() { rt.CloneHost(context.Background(), sc("bs_slow"), "https://x.example.test:8443"); close(done) }()
	<-slow
	// Another Organization is answered while the slow lookup is still out.
	h, ok := rt.CloneHost(context.Background(), sc("bs_fast"), "https://x.example.test:8443")
	if !ok || h.HTTPSBase != "https://fast.example.test:8443" || h.SSHUser != "git+fast" {
		t.Errorf("another Organization behind a slow lookup: %+v %v", h, ok)
	}
	close(release)
	<-done
	// Asked again, it is remembered; a failure is remembered too, for a short while.
	before := calls.Load()
	rt.CloneHost(context.Background(), sc("bs_fast"), "https://x.example.test")
	if _, ok := rt.CloneHost(context.Background(), sc("bs_down"), "https://x.example.test"); ok {
		t.Error("an Organization that could not be looked up was given an address")
	}
	rt.CloneHost(context.Background(), sc("bs_down"), "https://x.example.test")
	if got := calls.Load() - before; got != 1 {
		t.Errorf("%d lookups for one remembered Organization and one remembered failure, want 1", got)
	}
	// Many at once is safe.
	var wg sync.WaitGroup
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); rt.CloneHost(context.Background(), sc("bs_many"), "https://x.example.test") }()
	}
	wg.Wait()
}
