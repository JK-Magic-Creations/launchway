package access_test

import (
	"fmt"
	"math"
	"slices"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access/webauthn/webauthntest"
)

// BenchmarkAMemberSignInTakesAsLongWhetherTheOrganizationExists times the finish of a member's sign-in to an Organization that
// exists and to a slug no Organization has, interleaved, with a passkey the installation does not know and with a passkey of a
// person who is a member elsewhere. The two must not be told apart: it reports the median of each, in microseconds, and the
// Mann-Whitney z of each pair, and fails when a pair differs beyond chance (|z| of 5 or more over 1,000 samples or more). It is
// not a gate, because time on a shared machine is noisy; run it before changing the sign-in, and compare:
//
//	go test -run '^$' -bench AMemberSignInTakesAsLong -benchtime 2000x ./kernel/access/
func BenchmarkAMemberSignInTakesAsLongWhetherTheOrganizationExists(b *testing.B) {
	w := newWorld(b)
	s := w.server()
	s.owner("acme", webauthntest.New(origin, "launchway.test"))
	member := webauthntest.New(origin, "launchway.test")
	_, _, theirs := s.owner("beta", member)
	stranger := webauthntest.New(origin, "launchway.test")
	unknown, _, err := stranger.Register("AAAA", make([]byte, 32))
	if err != nil {
		b.Fatal(err)
	}
	type pair struct {
		name string
		a    *webauthntest.Authenticator
		p    *webauthntest.Passkey
	}
	pairs := []pair{{"unknown", stranger, unknown}, {"elsewhere", member, theirs}}
	took := map[string][]float64{}
	n := 0
	// finish times the finish of one sign-in to slug, from an address of its own so no try is ever slowed.
	finish := func(slug string, c pair) {
		n++
		br := newBrowser(fmt.Sprintf("10.%d.%d.%d", n>>16&255, n>>8&255, n&255))
		start := s.do(br, "POST", "/v1/access/member/sign-in/start", map[string]string{"organization": slug})
		as, aerr := c.a.Assert(request(b, start), c.p)
		if aerr != nil {
			b.Fatal(aerr)
		}
		at := time.Now()
		r := s.do(br, "POST", "/v1/access/member/sign-in/finish", map[string]any{"credential": as})
		took[c.name+"/"+slug] = append(took[c.name+"/"+slug], float64(time.Since(at).Microseconds()))
		if r.status != 401 {
			b.Fatalf("%s to %s: %d", c.name, slug, r.status)
		}
	}
	b.ResetTimer()
	for i := range b.N {
		for _, c := range pairs {
			if i%2 == 0 {
				finish("acme", c)
				finish("nobody", c)
			} else {
				finish("nobody", c)
				finish("acme", c)
			}
		}
	}
	for _, c := range pairs {
		exists, missing := took[c.name+"/acme"], took[c.name+"/nobody"]
		z := mannWhitneyZ(exists, missing)
		b.ReportMetric(median(exists), "µs-exists-"+c.name)
		b.ReportMetric(median(missing), "µs-missing-"+c.name)
		b.ReportMetric(z, "z-"+c.name)
		if len(exists) >= 1000 && math.Abs(z) >= 5 {
			b.Errorf("%s: an Organization that exists and one that does not are told apart: z = %.1f", c.name, z)
		}
	}
}

func median(xs []float64) float64 {
	s := slices.Clone(xs)
	slices.Sort(s)
	return s[len(s)/2]
}

// mannWhitneyZ is the z of the Mann-Whitney U test of a against b, ties ranked by their mean rank.
func mannWhitneyZ(a, b []float64) float64 {
	type v struct {
		x     float64
		fromA bool
	}
	all := make([]v, 0, len(a)+len(b))
	for _, x := range a {
		all = append(all, v{x, true})
	}
	for _, x := range b {
		all = append(all, v{x, false})
	}
	slices.SortFunc(all, func(p, q v) int {
		switch {
		case p.x < q.x:
			return -1
		case p.x > q.x:
			return 1
		}
		return 0
	})
	rankA := 0.0
	for i := 0; i < len(all); {
		j := i
		for j < len(all) && all[j].x == all[i].x {
			j++
		}
		rank := float64(i+j+1) / 2
		for k := i; k < j; k++ {
			if all[k].fromA {
				rankA += rank
			}
		}
		i = j
	}
	n1, n2 := float64(len(a)), float64(len(b))
	u := rankA - n1*(n1+1)/2
	return (u - n1*n2/2) / math.Sqrt(n1*n2*(n1+n2+1)/12)
}
