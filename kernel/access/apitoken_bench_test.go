package access_test

import (
	"bytes"
	"errors"
	"math"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access"
)

// BenchmarkATokenLookupTakesAsLongForAMissingIdAsForAWrongSecret times the judgement of the text of a token whose id no token has
// and of one with a wrong secret, in an Organization that exists, interleaved and each from a memory that does not hold the token.
// The two must not be told apart: it reports the median of each, in microseconds, and the Mann-Whitney z, and fails when they
// differ beyond chance (|z| of 5 or more over 1,000 samples or more). It is not a gate, because time on a shared machine is noisy;
// run it before changing the lookup, and compare:
//
//	go test -run '^$' -bench ATokenLookupTakesAsLong -benchtime 2000x ./kernel/access/
func BenchmarkATokenLookupTakesAsLongForAMissingIdAsForAWrongSecret(b *testing.B) {
	tw := newTokenWorld(b, "acme")
	m := tw.mint(b, tw.a, tw.member, "viewer", access.PersonalLife)
	p, _ := access.ParseAPIToken(m.Text)
	wrong, missing := p, p
	wrong.Secret = bytes.Repeat([]byte{3}, 32)
	wrongText, _ := access.APITokenText(wrong)
	took := map[string][]float64{}
	judge := func(name, text string) {
		tw.a.svc.ForgetTokensForTest()
		at := time.Now()
		_, err := tw.a.svc.VerifyTokenForTest(b.Context(), text)
		took[name] = append(took[name], float64(time.Since(at).Microseconds()))
		if !errors.Is(err, access.ErrTokenRefused) {
			b.Fatalf("%s: %v", name, err)
		}
	}
	b.ResetTimer()
	for i := range b.N {
		missing.ID = uuid.New()
		missingText, _ := access.APITokenText(missing)
		if i%2 == 0 {
			judge("wrong", wrongText)
			judge("missing", missingText)
		} else {
			judge("missing", missingText)
			judge("wrong", wrongText)
		}
	}
	z := mannWhitneyZ(took["wrong"], took["missing"])
	b.ReportMetric(median(took["wrong"]), "µs-wrong-secret")
	b.ReportMetric(median(took["missing"]), "µs-missing-id")
	b.ReportMetric(z, "z")
	if len(took["wrong"]) >= 1000 && math.Abs(z) >= 5 {
		b.Errorf("a missing id and a wrong secret are told apart: z = %.1f", z)
	}
}
