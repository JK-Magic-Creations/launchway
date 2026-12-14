package stationkey

import (
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

var limits = Limits{MaxLife: 60 * time.Second, MaxSkew: 2 * time.Minute}

func TestAnAssertionIsRefusedForAnotherKeyOperationTimeLifeOrAlgorithm(t *testing.T) {
	pk, k, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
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
	if _, err = Verify(a, pk, "finishStationItem", now, limits); !errors.Is(err, ErrAudience) {
		t.Fatalf("audience: %v", err)
	}
	other, otherKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = Verify(a, other, "claimStationItems", now, limits); !errors.Is(err, ErrSignature) {
		t.Fatalf("other key: %v", err)
	}
	if _, err = Verify(a, pk, "claimStationItems", now.Add(5*time.Minute), limits); !errors.Is(err, ErrSkew) {
		t.Fatalf("late: %v", err)
	}
	if _, err = Verify(a, pk, "claimStationItems", now.Add(-5*time.Minute), limits); !errors.Is(err, ErrSkew) {
		t.Fatalf("early: %v", err)
	}
	parts := strings.Split(a, ".")
	forged := Claims{Issuer: uuid.NewString(), Organization: org.String(), KeyVersion: 1, Audience: "claimStationItems", IssuedAt: now.Unix(), Expires: now.Unix() + 30, ID: "j"}
	forged.Subject = forged.Issuer
	fake, err := Sign(otherKey, forged)
	if err != nil {
		t.Fatal(err)
	}
	tampered := parts[0] + "." + strings.Split(fake, ".")[1] + "." + parts[2]
	if _, err = Verify(tampered, pk, "claimStationItems", now, limits); !errors.Is(err, ErrSignature) {
		t.Fatalf("tampered: %v", err)
	}
	long, err := Sign(k, Claims{Issuer: station.String(), Subject: station.String(), Organization: org.String(), KeyVersion: 1, Audience: "claimStationItems", IssuedAt: now.Unix(), Expires: now.Add(time.Hour).Unix(), ID: "j"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = Verify(long, pk, "claimStationItems", now, limits); !errors.Is(err, ErrLifetime) {
		t.Fatalf("long: %v", err)
	}
	none := b64().EncodeToString([]byte(`{"alg":"none"}`)) + "." + parts[1] + "."
	for _, bad := range []string{none, "", "a.b", strings.Repeat("a", maxToken+1), parts[0] + ".e30." + parts[2]} {
		if _, err = Verify(bad, pk, "claimStationItems", now, limits); !errors.Is(err, ErrMalformed) {
			t.Fatalf("%q: %v", bad, err)
		}
	}
	if until := KeepUntil(c, limits); !until.Equal(time.Unix(c.Expires, 0).Add(limits.MaxSkew)) {
		t.Fatalf("keep until %v", until)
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
