package stationkey

import (
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

var limits = Limits{MaxLife: 60 * time.Second, MaxSkew: 2 * time.Minute}

// keyPair is a fresh Ed25519 key pair.
func keyPair(t *testing.T) (ed25519.PublicKey, ed25519.PrivateKey) {
	t.Helper()
	pk, k, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return pk, k
}

func signed(t *testing.T, k ed25519.PrivateKey, c Claims) string {
	t.Helper()
	a, err := Sign(k, c)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func TestAnAssertionIsAcceptedForItsKeyOperationAndTime(t *testing.T) {
	pk, k := keyPair(t)
	org, station := uuid.New(), uuid.New()
	now := time.Unix(1_800_000_000, 0)
	a, err := New(k, org, station, 1, "claimStationItems", now, limits.MaxLife)
	if err != nil {
		t.Fatal(err)
	}
	c, err := Verify(a, pk, "claimStationItems", now, limits)
	if err != nil || c.Issuer != station.String() || c.Organization != org.String() || c.KeyVersion != 1 {
		t.Fatalf("%+v %v", c, err)
	}
	if _, gotOrg, gotStation, perr := Peek(a); perr != nil || gotOrg != org || gotStation != station {
		t.Fatalf("peek: %v %v %v", gotOrg, gotStation, perr)
	}
	if until := AcceptedUntil(c, limits); !until.Equal(time.Unix(c.Expires, 0).Add(limits.MaxSkew + time.Second)) {
		t.Fatalf("accepted until %v", until)
	}
	if keep := KeepUntil(c, limits); !keep.Equal(AcceptedUntil(c, limits).Add(limits.MaxSkew)) {
		t.Fatalf("keep until %v", keep)
	}
}

func TestAnAssertionIsRefusedForAnotherKeyOperationTimeLifeOrAlgorithm(t *testing.T) {
	pk, k := keyPair(t)
	other, otherKey := keyPair(t)
	org, station := uuid.New(), uuid.New()
	now := time.Unix(1_800_000_000, 0)
	a, err := New(k, org, station, 1, "claimStationItems", now, limits.MaxLife)
	if err != nil {
		t.Fatal(err)
	}
	parts := strings.Split(a, ".")
	forged := Claims{Issuer: uuid.NewString(), Organization: org.String(), KeyVersion: 1, Audience: "claimStationItems", IssuedAt: now.Unix(), Expires: now.Unix() + 30, ID: "j"}
	forged.Subject = forged.Issuer
	tampered := parts[0] + "." + strings.Split(signed(t, otherKey, forged), ".")[1] + "." + parts[2]
	long := signed(t, k, Claims{Issuer: station.String(), Subject: station.String(), Organization: org.String(), KeyVersion: 1, Audience: "claimStationItems", IssuedAt: now.Unix(), Expires: now.Add(time.Hour).Unix(), ID: "j"})
	none := b64().EncodeToString([]byte(`{"alg":"none"}`)) + "." + parts[1] + "."
	for _, c := range []struct {
		name, token, audience string
		key                   ed25519.PublicKey
		at                    time.Time
		want                  error
	}{
		{"another operation", a, "finishStationItem", pk, now, ErrAudience},
		{"another key", a, "claimStationItems", other, now, ErrSignature},
		{"late", a, "claimStationItems", pk, now.Add(5 * time.Minute), ErrSkew},
		{"early", a, "claimStationItems", pk, now.Add(-5 * time.Minute), ErrSkew},
		{"tampered", tampered, "claimStationItems", pk, now, ErrSignature},
		{"too long a life", long, "claimStationItems", pk, now, ErrLifetime},
		{"no algorithm", none, "claimStationItems", pk, now, ErrMalformed},
		{"empty", "", "claimStationItems", pk, now, ErrMalformed},
		{"two parts", "a.b", "claimStationItems", pk, now, ErrMalformed},
		{"too long", strings.Repeat("a", maxToken+1), "claimStationItems", pk, now, ErrMalformed},
		{"empty claims", parts[0] + ".e30." + parts[2], "claimStationItems", pk, now, ErrMalformed},
	} {
		if _, err := Verify(c.token, c.key, c.audience, c.at, limits); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", c.name, err, c.want)
		}
	}
}

func TestTheJoinAndRotationProofsBindTheirKeyAndWhatTheySign(t *testing.T) {
	pk, k, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	code := "lwj_code"
	p := JoinProof(k, code)
	if !VerifyJoinProof(pk, code, p) || VerifyJoinProof(pk, code+"x", p) || VerifyJoinProof(pk, code, "!") {
		t.Fatal("join proof")
	}
	other, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	if VerifyJoinProof(other, code, p) {
		t.Fatal("a join proof verifies under another key")
	}
	if !VerifyRotateProof(pk, "assertion", RotateProof(k, "assertion")) || VerifyRotateProof(pk, "other", RotateProof(k, "assertion")) {
		t.Fatal("rotate proof")
	}
	enc := EncodeKey(pk)
	if back, derr := DecodeKey(enc); derr != nil || !back.Equal(pk) {
		t.Fatalf("decode: %v", derr)
	}
	if _, derr := DecodeKey("short"); !errors.Is(derr, ErrKey) {
		t.Fatalf("short key: %v", derr)
	}
}

// A request has one written form: the same query in another order is the same text, a query that asks something else is another,
// and a query that cannot be read is refused.
func TestTheCanonicalFormOfARequestIsOneText(t *testing.T) {
	a, err := Audience("GET", "/v1/organizations/acme/station-claims", "wait=0&limit=2")
	if err != nil {
		t.Fatal(err)
	}
	b, err := Audience("GET", "/v1/organizations/acme/station-claims", "limit=2&wait=0")
	if err != nil || a != b || a != "GET /v1/organizations/acme/station-claims?limit=2&wait=0" {
		t.Fatalf("the same query in two orders: %q and %q (%v)", a, b, err)
	}
	if c, cerr := Audience("GET", "/v1/organizations/acme/station-claims", "wait=0&limit=3"); cerr != nil || c == a {
		t.Errorf("two queries that ask different things: %q and %q (%v)", c, a, cerr)
	}
	if d, derr := Audience("GET", "/p", ""); derr != nil || d != "GET /p" {
		t.Errorf("a request with no query is %q (%v)", d, derr)
	}
	if _, err = Audience("GET", "/p", "a=%zz"); err == nil {
		t.Error("a query that cannot be read was accepted")
	}
}

// The digest of a body is of its exact bytes, and claims bind exactly the body and the key they were made for.
func TestTheDigestOfABodyIsOfItsExactBytesAndClaimsBindThem(t *testing.T) {
	if BodyDigest([]byte(`{"a":1}`)) == BodyDigest([]byte(`{"a": 1}`)) || BodyDigest(nil) != BodyDigest([]byte{}) {
		t.Error("the digest of a body is not of its exact bytes, or the empty body has two")
	}
	c := Claims{BodyDigest: BodyDigest([]byte("x")), IdempotencyKey: "k"}
	if !c.BindsBody([]byte("x")) || c.BindsBody([]byte("y")) || !c.BindsKey("k") || c.BindsKey("") || c.BindsKey("j") {
		t.Error("the claims do not bind exactly their body and key")
	}
}

// One cutoff of acceptance: an assertion is accepted at any instant before AcceptedUntil, whatever the fraction of the second, and
// refused from it. The record of an assertion outlasts it by the skew between servers, so it is never dropped while a server whose
// clock is behind by up to that could still accept the assertion.
func TestTheCutoffOfAcceptanceIsOneInstantAndTheRecordOutlastsIt(t *testing.T) {
	pk, k := keyPair(t)
	now := time.Unix(1_800_000_000, 0)
	a, err := New(k, uuid.New(), uuid.New(), 1, "x", now, limits.MaxLife)
	if err != nil {
		t.Fatal(err)
	}
	c, _, _, err := Peek(a)
	if err != nil {
		t.Fatal(err)
	}
	end := AcceptedUntil(c, limits)
	for name, at := range map[string]time.Time{
		"the second the expiry and the skew reach": time.Unix(c.Expires, 0).Add(limits.MaxSkew),
		"a fraction into that second":              time.Unix(c.Expires, 0).Add(limits.MaxSkew + 999*time.Millisecond),
		"the last nanosecond before the cutoff":    end.Add(-time.Nanosecond),
	} {
		if _, verr := Verify(a, pk, "x", at, limits); verr != nil {
			t.Errorf("%s: %v", name, verr)
		}
		if !KeepUntil(c, limits).After(at.Add(limits.MaxSkew - time.Nanosecond)) {
			t.Errorf("%s: the record would be dropped by a server whose clock is ahead by the skew", name)
		}
	}
	for name, at := range map[string]time.Time{"the cutoff": end, "after it": end.Add(time.Second)} {
		if _, verr := Verify(a, pk, "x", at, limits); !errors.Is(verr, ErrSkew) {
			t.Errorf("%s: %v", name, verr)
		}
	}
}

// A signed expiry and issue time chosen so that their difference overflows is refused for its lifetime, not accepted as a short one.
func TestALifetimeThatOverflowsIsRefused(t *testing.T) {
	pk, k := keyPair(t)
	now := time.Unix(1_800_000_000, 0)
	for name, c := range map[string]Claims{
		"expiry at the largest, issue just before zero": {IssuedAt: -1, Expires: math.MaxInt64},
		"issue at the smallest, expiry positive":        {IssuedAt: math.MinInt64, Expires: 1},
		"both at the extremes":                          {IssuedAt: math.MinInt64, Expires: math.MaxInt64},
	} {
		c.Issuer, c.Subject, c.Organization, c.KeyVersion, c.Audience, c.ID = uuid.NewString(), "", uuid.NewString(), 1, "x", "id"
		c.Subject = c.Issuer
		a, err := Sign(k, c)
		if err != nil {
			t.Fatal(err)
		}
		if _, verr := Verify(a, pk, "x", now, limits); !errors.Is(verr, ErrLifetime) {
			t.Errorf("%s: %v", name, verr)
		}
	}
}
