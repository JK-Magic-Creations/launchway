package stations_test

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access/stations"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

// fakeKeys makes the MACs the key service makes, with one key for each Organization: the label and the parts are what is MACed.
type fakeKeys struct{}

func (fakeKeys) key(scope tenancy.Scope) []byte {
	id := scope.Organization().ID()
	return id[:]
}

func (k fakeKeys) MAC(_ context.Context, _ tenancy.Tx, scope tenancy.Scope, label string, parts ...[]byte) ([]byte, error) {
	m := hmac.New(sha256.New, k.key(scope))
	m.Write([]byte(label))
	for _, p := range parts {
		m.Write([]byte(strconv.Itoa(len(p)) + ":"))
		m.Write(p)
	}
	return m.Sum([]byte{1}), nil
}

func (k fakeKeys) CheckMAC(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, label string, got []byte, parts ...[]byte) (bool, error) {
	want, err := k.MAC(ctx, tx, scope, label, parts...)
	return err == nil && bytes.Equal(want, got), err
}

// readWorld is a unit fixture whose queue has the key service of fakeKeys.
func readWorld(t *testing.T) *unitFixture {
	t.Helper()
	f := newUnitFixture(t)
	q, err := stations.New(stations.Config{Clock: f.clk, Recorder: f.rec, ModuleKinds: testKinds, Keys: fakeKeys{}})
	if err != nil {
		t.Fatal(err)
	}
	f.q = q
	return f
}

func (f *unitFixture) mint(st, item uuid.UUID, fence int64, repo uuid.UUID) (stations.ReadCredential, error) {
	var c stations.ReadCredential
	err := f.asStation(f.acme, st, func(ctx context.Context, u *work.Unit) (err error) {
		c, err = f.units().MintReadIn(ctx, u, st, item, fence, repo)
		return err
	})
	return c, err
}

func (f *unitFixture) verify(scope tenancy.Scope, text string) (grant stations.ReadGrant, err error) {
	f.t.Helper()
	f.inOrg(scope, func(ctx context.Context, tx tenancy.Tx) error {
		grant, err = f.q.VerifyRead(ctx, tx, scope, text)
		return nil
	})
	return grant, err
}

// A read credential reads the repository it was made for, for as long as the item is leased to the Station it was made for under the fence,
// and for no other repository, item, fence, Station or Organization; any change of its text, the end of the lease, the end of the item and
// a new claim end it, with nothing stored and nothing to revoke.
func TestAReadCredentialWorksOnlyWhileTheItemIsLeasedToItsStationUnderItsFence(t *testing.T) {
	f := readWorld(t)
	st := f.station(f.acme)
	repo := uuid.New()
	item := f.enqueueIn(f.acme, "ping.echo")
	claim := f.claim(f.acme, st)
	cred, err := f.mint(st, item, claim.Fence, repo)
	if err != nil || !strings.HasPrefix(cred.Text, stations.ReadPrefix) || !stations.IsReadCredential(cred.Text) {
		t.Fatalf("mint: %q %v", cred.Text, err)
	}
	checkLive(t, f, cred.Text, st, item, claim.Fence, repo)
	for name, text := range tamperings(cred.Text) {
		if _, err := f.verify(f.acme, text); !errors.Is(err, stations.ErrReadRefused) {
			t.Errorf("%s: %v, want ErrReadRefused", name, err)
		}
	}
	if _, err := f.verify(f.globex, cred.Text); !errors.Is(err, stations.ErrReadRefused) {
		t.Errorf("the credential of one Organization checked in another: %v", err)
	}
	// A lease that has ended ends the credential; a renewal that comes first keeps it.
	f.clk.Advance(time.Hour)
	if _, err := f.verify(f.acme, cred.Text); !errors.Is(err, stations.ErrReadRefused) {
		t.Errorf("after the lease ended: %v", err)
	}
}

// checkLive checks that a credential is live and says what it should: the item, the Station, the repository, the fence and the Organization.
func checkLive(t *testing.T, f *unitFixture, text string, st, item uuid.UUID, fence int64, repo uuid.UUID) {
	t.Helper()
	grant, err := f.verify(f.acme, text)
	if err != nil || grant.Item != item || grant.Station != st || grant.Repository != repo || grant.Fence != fence || grant.Organization != f.acme.Organization().ID() {
		t.Fatalf("a live credential: %+v %v", grant, err)
	}
	if org, ok := stations.ReadOrganization(text); !ok || org != f.acme.Organization().ID() {
		t.Errorf("the Organization the text names: %v %v", org, ok)
	}
}

// tamperings are changes of the text of a credential, each in another part of it, and each of them refused.
func tamperings(text string) map[string]string {
	p := len(stations.ReadPrefix)
	return map[string]string{
		"another repository": text[:p+64] + strings.Repeat("0", 32) + text[p+96:],
		"another fence":      text[:p+96] + "00000000000000ff" + text[p+112:],
		"a MAC changed":      text[:len(text)-1] + flip(text[len(text)-1]),
		"a MAC cut":          text[:len(text)-2],
		"no prefix":          "x" + text[1:],
		"upper case":         text[:p] + strings.ToUpper(text[p:]),
		"empty":              "",
	}
}

func flip(c byte) string {
	if c == '0' {
		return "1"
	}
	return "0"
}

func TestAReadCredentialEndsWithTheItemAndIsNotForAnotherStationOrAClaimAfterIt(t *testing.T) {
	f := readWorld(t)
	st, other := f.station(f.acme), f.station(f.acme)
	repo := uuid.New()
	item := f.enqueueIn(f.acme, "ping.echo")
	claim := f.claim(f.acme, st)
	// Another Station, or an item that is not the Station's, or a fence that is not the claim's, makes no credential.
	for name, run := range map[string]func() error{
		"a Station that does not hold the item": func() error { _, err := f.mint(other, item, claim.Fence, repo); return err },
		"another fence":                         func() error { _, err := f.mint(st, item, claim.Fence+1, repo); return err },
		"no repository":                         func() error { _, err := f.mint(st, item, claim.Fence, uuid.Nil); return err },
	} {
		if err := run(); err == nil {
			t.Errorf("%s made a credential", name)
		}
	}
	cred, err := f.mint(st, item, claim.Fence, repo)
	if err != nil {
		t.Fatal(err)
	}
	if err = f.asStation(f.acme, st, func(ctx context.Context, u *work.Unit) error {
		_, ferr := f.units().FinishIn(ctx, u, st, item, claim.Fence, stations.OutcomeSucceeded, "done")
		return ferr
	}); err != nil {
		t.Fatal(err)
	}
	if _, err = f.verify(f.acme, cred.Text); !errors.Is(err, stations.ErrReadRefused) {
		t.Errorf("after the item finished: %v, want ErrReadRefused", err)
	}
}

func TestAReadCredentialIsNotMadeOrAcceptedWithoutTheKeyService(t *testing.T) {
	f := newUnitFixture(t) // its queue has no key service
	st := f.station(f.acme)
	item := f.enqueueIn(f.acme, "ping.echo")
	claim := f.claim(f.acme, st)
	if _, err := f.mint(st, item, claim.Fence, uuid.New()); !errors.Is(err, stations.ErrConfig) {
		t.Errorf("a credential made with no key service: %v, want ErrConfig", err)
	}
}
