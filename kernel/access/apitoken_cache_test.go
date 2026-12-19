package access_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/webauthn/webauthntest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/crypt"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// pollNow makes the server read the feed once, so its memory is trusted for the next two seconds.
func pollNow(t testing.TB, s *server) {
	t.Helper()
	if err := s.svc.Poll(t.Context()); err != nil {
		t.Fatal(err)
	}
}

// A token the memory holds is the token of its own Organization only: the same id and secret under another Organization's id (with
// the checksum made again) is refused on a server that answers from memory, as on one that reads.
func TestACachedTokenIsRefusedUnderAnotherOrganizationsId(t *testing.T) {
	tw := newTokenWorld(t, "acme")
	m := tw.mint(t, tw.a, tw.member, "viewer", access.PersonalLife)
	b := tw.w.server()
	pollNow(t, b)
	if _, err := b.svc.VerifyTokenForTest(t.Context(), m.Text); err != nil {
		t.Fatalf("the token: %v", err)
	}
	if !b.svc.TokenCachedForTest(m.ID) {
		t.Fatal("the memory does not hold the token, so the test would not see the cache")
	}
	p, ok := access.ParseAPIToken(m.Text)
	if !ok {
		t.Fatal("no token")
	}
	for range 3 {
		p.Org = uuid.Must(uuid.NewV7())
		moved, made := access.APITokenText(p)
		if !made {
			t.Fatal("no text")
		}
		if _, err := b.svc.VerifyTokenForTest(t.Context(), moved); !errors.Is(err, access.ErrTokenRefused) {
			t.Fatalf("the token under another Organization's id, from memory: %v", err)
		}
	}
	if _, err := b.svc.VerifyTokenForTest(t.Context(), m.Text); err != nil {
		t.Errorf("the token itself afterwards: %v", err)
	}
}

// When an Organization's end reaches a server through the feed, the tokens of the Organization it holds are forgotten and refused
// within two seconds, on every server, and are not kept again.
func TestADeletedOrganizationsCachedTokensAreRefusedWithinTwoSeconds(t *testing.T) {
	tw := newTokenWorld(t, "acme")
	b, c := tw.w.server(), tw.w.server()
	b.run()
	c.run()
	tw.w.tick(b, c)
	m := tw.mint(t, tw.a, tw.member, "viewer", access.PersonalLife)
	for _, s := range []*server{b, c} {
		if _, err := s.svc.VerifyTokenForTest(t.Context(), m.Text); err != nil {
			t.Fatal(err)
		}
		if !s.svc.TokenCachedForTest(m.ID) {
			t.Fatal("the memory does not hold the token")
		}
	}
	if _, err := tw.w.cell.BeginDeletionAlso(t.Context(), tw.org, func(ctx context.Context, tx tenancy.Tx, o tenancy.Organization) error {
		return tw.a.svc.OrganizationGoneIn(ctx, tx, o.ID())
	}); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		tw.w.tick(b, c)
	}
	for _, s := range []*server{b, c} {
		if s.svc.TokenCachedForTest(m.ID) {
			t.Error("a server still holds a token of an Organization being deleted")
		}
		if _, err := s.svc.VerifyTokenForTest(t.Context(), m.Text); !errors.Is(err, access.ErrTokenRefused) {
			t.Errorf("a token of an Organization being deleted, two seconds after: %v", err)
		}
		if s.svc.TokenCachedForTest(m.ID) {
			t.Error("a token of an Organization being deleted was kept again")
		}
	}
}

// guesser returns a function that presents the token with its secret changed ("wrong") or with another id ("missing") and says which
// uses of the Organization's key that took.
func guesser(t *testing.T, tw *tokenWorld, m access.Minted) func(kind string) ([]string, error) {
	t.Helper()
	p, _ := access.ParseAPIToken(m.Text)
	var uses []string
	tw.a.svc.CountTokenCryptForTest(func(use string) { uses = append(uses, use) })
	return func(kind string) ([]string, error) {
		uses = nil
		q := p
		q.Secret = append([]byte(nil), p.Secret...)
		if kind == "wrong" {
			q.Secret[0] ^= 1
		} else {
			q.ID = uuid.New()
		}
		text, ok := access.APITokenText(q)
		if !ok {
			t.Fatal("no text")
		}
		_, err := tw.a.svc.VerifyTokenForTest(t.Context(), text)
		return uses, err
	}
}

// A secret that is not the token's is never kept: each guess costs the read and the use of the key a guess at a missing id costs, the
// first and the second.
func TestAWrongSecretIsAlwaysAnsweredWithTheWorkOfAMissingId(t *testing.T) {
	tw := newTokenWorld(t, "acme")
	m := tw.mint(t, tw.a, tw.member, "viewer", access.PersonalLife)
	try := guesser(t, tw, m)
	pollNow(t, tw.a)
	for i := range 2 {
		if u, err := try("wrong"); !errors.Is(err, access.ErrTokenRefused) || len(u) != 1 || u[0] != "open" {
			t.Errorf("wrong secret, try %d, token not in memory: %v, %v", i, u, err)
		}
		if tw.a.svc.TokenCachedForTest(m.ID) {
			t.Fatal("a wrong secret put the token in memory")
		}
		if u, err := try("missing"); !errors.Is(err, access.ErrTokenRefused) || len(u) != 1 || u[0] != "seal" {
			t.Errorf("missing id, try %d: %v, %v", i, u, err)
		}
	}
}

// And never answered from memory: while the real token is held, a wrong secret still costs the read and the opening.
func TestAWrongSecretOfATokenInMemoryStillCostsTheRead(t *testing.T) {
	tw := newTokenWorld(t, "acme")
	m := tw.mint(t, tw.a, tw.member, "viewer", access.PersonalLife)
	try := guesser(t, tw, m)
	pollNow(t, tw.a)
	if _, err := tw.a.svc.VerifyTokenForTest(t.Context(), m.Text); err != nil || !tw.a.svc.TokenCachedForTest(m.ID) {
		t.Fatalf("the real token is not in memory: %v", err)
	}
	for i := range 2 {
		if u, err := try("wrong"); !errors.Is(err, access.ErrTokenRefused) || len(u) != 1 || u[0] != "open" {
			t.Errorf("wrong secret, try %d, token in memory: %v, %v", i, u, err)
		}
	}
}

// A token is refused at once on the server that revokes it, even in the transaction that has not committed; if the transaction
// rolls back the token is let in again once the local mark ran out.
func TestATokenIsRefusedAtOnceOnTheRevokingServerAndReturnsOnRollback(t *testing.T) {
	tw := newTokenWorld(t, "acme")
	m := tw.mint(t, tw.a, tw.member, "viewer", access.PersonalLife)
	pollNow(t, tw.a)
	if _, err := tw.a.svc.VerifyTokenForTest(t.Context(), m.Text); err != nil {
		t.Fatal(err)
	}
	rollback := errors.New("rolled back")
	err := wall.InOrg(asMemberOf(t), tw.scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		if err := tw.a.svc.RevokeToken(ctx, tx, tw.scope, m.ID, access.RevokedByMaker); err != nil {
			return err
		}
		// Another request, reading the database in its own transaction, would still see the token: the memory refuses it.
		if _, err := tw.a.svc.VerifyTokenForTest(ctx, m.Text); !errors.Is(err, access.ErrTokenRefused) {
			t.Errorf("the token in the transaction that revokes it: %v", err)
		}
		return rollback
	})
	if !errors.Is(err, rollback) {
		t.Fatalf("the transaction: %v", err)
	}
	if _, err := tw.a.svc.VerifyTokenForTest(t.Context(), m.Text); !errors.Is(err, access.ErrTokenRefused) {
		t.Errorf("the token just after a rollback, while the mark holds: %v", err)
	}
	tw.w.clk.Advance(11 * time.Second)
	if _, err := tw.a.svc.VerifyTokenForTest(t.Context(), m.Text); err != nil {
		t.Errorf("the token after the mark ran out on a rolled back revocation: %v", err)
	}
}

// Tokens are read through places of their own: with all of them taken, a session is still read.
func TestASprayOfTokensCannotStarveSessionReads(t *testing.T) {
	w := newWorld(t)
	s := w.server()
	auth := webauthntest.New(origin, "launchway.test")
	user := newBrowser("192.0.2.120")
	s.setup(user, auth)
	release := s.svc.HoldTokenReads()
	defer release()
	if status, _ := s.me(user); status != 200 {
		t.Errorf("a session read with every place for tokens taken: %d", status)
	}
}

// A key destroyed is a token that does not exist; a key service that cannot be reached is the server's trouble, the busy error.
func TestAKeyThatIsGoneRefusesAndAKeyServiceThatIsDownIsBusy(t *testing.T) {
	tw := newTokenWorld(t, "acme")
	m := tw.mint(t, tw.a, tw.member, "viewer", access.PersonalLife)
	defer tw.a.svc.FailTokenCryptForTest(nil)
	for _, err := range []error{crypt.ErrDestroyed, crypt.ErrNoKey, crypt.ErrKeyRevoked} {
		tw.a.svc.FailTokenCryptForTest(err)
		if _, got := tw.a.svc.VerifyTokenForTest(t.Context(), m.Text); !errors.Is(got, access.ErrTokenRefused) {
			t.Errorf("%v: %v", err, got)
		}
	}
	for _, err := range []error{crypt.ErrKeyUnavailable, crypt.ErrKeyRefused, crypt.ErrConflict} {
		tw.a.svc.FailTokenCryptForTest(err)
		if _, got := tw.a.svc.VerifyTokenForTest(t.Context(), m.Text); !errors.Is(got, access.ErrBusy) {
			t.Errorf("%v: %v", err, got)
		}
	}
}

// And the other way: with every place for sessions taken, a token is still read.
func TestAFloodOfSessionReadsCannotStarveTokenReads(t *testing.T) {
	tw := newTokenWorld(t, "acme")
	m := tw.mint(t, tw.a, tw.member, "viewer", access.PersonalLife)
	release := tw.a.svc.HoldReads()
	defer release()
	if _, err := tw.a.svc.VerifyTokenForTest(t.Context(), m.Text); err != nil {
		t.Errorf("a token read with every place for sessions taken: %v", err)
	}
}

// The database holds the bounds the code holds: a grant that is no built-in role, a service token that holds a role no service
// account holds, and a life of more than 366 days are refused by the table itself.
func TestTheTableRefusesAGrantAndALifeTheCodeWouldRefuse(t *testing.T) {
	tw := newTokenWorld(t, "acme")
	day := 24 * time.Hour
	now := tw.w.clk.Now()
	cases := map[string]struct {
		scheme, kind, role string
		holder             uuid.UUID
		life               time.Duration
		ok                 bool
	}{
		"a built-in role, a year":           {"lwp", access.HolderMember, "viewer", tw.member.ID, 365 * day, true},
		"an owner's personal token":         {"lwp", access.HolderMember, "owner", tw.member.ID, 30 * day, true},
		"a role no one has":                 {"lwp", access.HolderMember, "wizard", tw.member.ID, 30 * day, false},
		"a service token with owner":        {"lws", access.HolderService, "owner", tw.service.ID, 30 * day, false},
		"a life of more than 366 days":      {"lwp", access.HolderMember, "viewer", tw.member.ID, 367 * day, false},
		"a life that is not after its make": {"lwp", access.HolderMember, "viewer", tw.member.ID, 0, false},
	}
	for name, c := range cases {
		err := wall.InOrg(t.Context(), tw.scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
			return access.InsertTokenRawForTest(ctx, tx, tw.org, c.scheme, c.kind, c.holder, c.role, c.life, now)
		})
		if c.ok != (err == nil) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
