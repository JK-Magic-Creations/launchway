package access_test

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// tokenWorld is an Organization with a member and a service account, on servers that share a database and a clock.
type tokenWorld struct {
	w       *world
	a       *server
	scope   tenancy.Scope
	org     uuid.UUID
	member  access.TokenHolder
	service access.TokenHolder
	agent   access.TokenHolder
}

func newTokenWorld(t testing.TB, slug string) *tokenWorld {
	t.Helper()
	w := newWorld(t)
	a := w.server()
	scope := a.org(slug)
	org := scope.Organization().ID()
	member, err := a.svc.AddBareMemberForTest(asOperator(t), org, "owner")
	if err != nil {
		t.Fatal(err)
	}
	tw := &tokenWorld{w: w, a: a, scope: scope, org: org, member: access.TokenHolder{Kind: access.HolderMember, ID: member}}
	write(t, scope, func(ctx context.Context, tx tenancy.Tx) error {
		var err error
		if tw.service.ID, err = a.svc.AddServiceAccountForTest(ctx, tx, scope, "service", "deployer", "developer"); err != nil {
			return err
		}
		tw.agent.ID, err = a.svc.AddServiceAccountForTest(ctx, tx, scope, "agent", "reviewer", "reporter")
		return err
	})
	tw.service.Kind, tw.agent.Kind = access.HolderService, access.HolderService
	return tw
}

// mint makes a token for the holder as a member would, on the server.
func (tw *tokenWorld) mint(t testing.TB, s *server, h access.TokenHolder, role string, life time.Duration) access.Minted {
	t.Helper()
	m, err := tw.tryMint(t, s, h, role, life)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func (tw *tokenWorld) tryMint(t testing.TB, s *server, h access.TokenHolder, role string, life time.Duration) (access.Minted, error) {
	t.Helper()
	var m access.Minted
	maker := access.NewToken{Holder: h, Name: "laptop", Role: role, Life: life, CreatedByKind: access.MadeByMember, CreatedBy: tw.member.ID}
	err := wall.InOrg(asMemberOf(t), tw.scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		var err error
		m, err = s.svc.MintToken(ctx, tx, tw.scope, maker)
		return err
	})
	return m, err
}

func (tw *tokenWorld) revoke(t *testing.T, s *server, id uuid.UUID) {
	t.Helper()
	write(t, tw.scope, func(ctx context.Context, tx tenancy.Tx) error {
		return s.svc.RevokeToken(ctx, tx, tw.scope, id, access.RevokedByMaker)
	})
}

// everyChangedCharacterIsRefused changes each character of a token's text to each other character of the alphabet and wants every
// result refused.
func everyChangedCharacterIsRefused(t *testing.T, text string) {
	t.Helper()
	const alphabet = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"
	for i := range len(text) {
		for j := range len(alphabet) {
			if alphabet[j] == text[i] {
				continue
			}
			if got, read := access.ParseAPIToken(text[:i] + string(alphabet[j]) + text[i+1:]); read {
				t.Fatalf("character %d changed to %c still reads as %+v", i, alphabet[j], got)
			}
		}
	}
}

// A token's text reads back as the Organization, token and secret it was made from; a changed character, anywhere and to anything
// in the alphabet, is no token; and a text that reads (its checksum made again) with another secret is refused by the comparison.
func TestATokenRoundTripsAndOneChangedCharacterIsRefused(t *testing.T) {
	tw := newTokenWorld(t, "acme")
	m := tw.mint(t, tw.a, tw.member, "viewer", access.PersonalLife)
	p, read := access.ParseAPIToken(m.Text)
	if !read || p.Org != tw.org || p.ID != m.ID || len(p.Secret) != 32 || p.Prefix != access.PrefixPersonal || len(m.Text) != 98 {
		t.Fatalf("%q reads as %+v %v", m.Text, p, read)
	}
	if again, made := access.APITokenText(p); !made || again != m.Text {
		t.Fatalf("the text did not come back: %q %v", again, made)
	}
	everyChangedCharacterIsRefused(t, m.Text)
	if _, err := tw.a.svc.VerifyTokenForTest(t.Context(), m.Text); err != nil {
		t.Fatalf("the token itself: %v", err)
	}
	other := p
	other.Secret = bytes.Repeat([]byte{7}, 32)
	forged, made := access.APITokenText(other)
	if !made {
		t.Fatal("no text")
	}
	if _, err := tw.a.svc.VerifyTokenForTest(t.Context(), forged); !errors.Is(err, access.ErrTokenRefused) {
		t.Fatalf("a text with another secret: %v", err)
	}
	textsThatAreNoToken(t, m.Text, p)
}

// textsThatAreNoToken wants a text cut, lengthened, given another prefix, or made from an Organization id that is not of version 7, a
// nil token id, to read as no token.
func textsThatAreNoToken(t *testing.T, text string, p access.ParsedToken) {
	t.Helper()
	for _, bad := range []string{"", "lwp_", strings.Repeat("a", 98), "lwc_" + text[4:], "lwh_" + text[4:], text + "0", text[:97]} {
		if _, read := access.ParseAPIToken(bad); read {
			t.Errorf("%q reads as a token", bad)
		}
	}
	// An Organization id that is not a UUID of version 7, a token id that is nil and a version other than 1 are no token either.
	for name, mutate := range map[string]func(*access.ParsedToken){
		"an Organization of version 4": func(p *access.ParsedToken) { p.Org = uuid.New() },
		"a nil Organization":           func(p *access.ParsedToken) { p.Org = uuid.Nil },
		"a nil token id":               func(p *access.ParsedToken) { p.ID = uuid.Nil },
	} {
		bad := p
		mutate(&bad)
		if made, ok := access.APITokenText(bad); ok {
			if _, read := access.ParseAPIToken(made); read {
				t.Errorf("%s reads as a token", name)
			}
		}
	}
}

// A text that is no token is refused before any read of the database and any use of a key: with every place to read taken, the
// refusal is still the refusal; a text that is a token but unknown, with the places taken, is answered busy, which shows the test
// would see a read.
func TestATokenWithABadChecksumCostsNoDatabaseRead(t *testing.T) {
	tw := newTokenWorld(t, "acme")
	m := tw.mint(t, tw.a, tw.member, "viewer", access.PersonalLife)
	crypts := 0
	tw.a.svc.CountTokenCryptForTest(func(string) { crypts++ })
	tw.a.svc.ForgetTokensForTest()
	release := tw.a.svc.HoldTokenReads()
	defer release()
	last := m.Text[len(m.Text)-1]
	bad := m.Text[:len(m.Text)-1] + string(map[bool]byte{true: '1', false: '0'}[last == '0'])
	if _, err := tw.a.svc.VerifyTokenForTest(t.Context(), bad); !errors.Is(err, access.ErrTokenRefused) {
		t.Fatalf("a bad checksum: %v", err)
	}
	if crypts != 0 {
		t.Fatalf("a bad checksum used a key %d times", crypts)
	}
	if _, err := tw.a.svc.VerifyTokenForTest(t.Context(), m.Text); !errors.Is(err, access.ErrBusy) {
		t.Fatalf("a good text, every place to read taken: %v", err)
	}
}

// A token's life is within the bounds of its holder's kind: at least a day, a personal token's at most a year, a service account's
// at most 90 days and an agent's at most 30; a life of nothing is no token.
func TestATokenNeedsAnExpiryWithinItsKindsBounds(t *testing.T) {
	tw := newTokenWorld(t, "acme")
	day := 24 * time.Hour
	for _, c := range []struct {
		name string
		who  access.TokenHolder
		life time.Duration
		ok   bool
	}{
		{"a personal token of no life", tw.member, 0, false}, {"a negative life", tw.member, -day, false},
		{"under a day", tw.member, day - time.Second, false}, {"a day", tw.member, day, true},
		{"the default", tw.member, access.PersonalLife, true}, {"a year", tw.member, 365 * day, true}, {"a year and a day", tw.member, 366 * day, false},
		{"a service for 90 days", tw.service, 90 * day, true}, {"a service for 91 days", tw.service, 91 * day, false}, {"a service of no life", tw.service, 0, false},
		{"an agent for 30 days", tw.agent, 30 * day, true}, {"an agent for 31 days", tw.agent, 31 * day, false}, {"an agent of no life", tw.agent, 0, false},
	} {
		m, err := tw.tryMint(t, tw.a, c.who, "viewer", c.life)
		if c.ok != (err == nil) || !c.ok && !errors.Is(err, access.ErrLife) {
			t.Errorf("%s: %v", c.name, err)
		}
		if c.ok && !m.ExpiresAt.Equal(tw.w.clk.Now().Add(c.life)) {
			t.Errorf("%s ends at %v", c.name, m.ExpiresAt)
		}
	}
	if _, err := tw.tryMint(t, tw.a, tw.member, "root", access.PersonalLife); !errors.Is(err, access.ErrTokenRole) {
		t.Errorf("a role that is not built in: %v", err)
	}
	if _, err := tw.tryMint(t, tw.a, access.TokenHolder{Kind: access.HolderMember, ID: uuid.New()}, "viewer", access.PersonalLife); !errors.Is(err, access.ErrHolder) {
		t.Errorf("a member that is not there: %v", err)
	}
	if _, err := tw.tryMint(t, tw.a, access.TokenHolder{Kind: access.HolderService, ID: uuid.New()}, "viewer", access.ServiceLife); !errors.Is(err, access.ErrHolder) {
		t.Errorf("a service account that is not there: %v", err)
	}
	if _, err := tw.tryMint(t, tw.a, access.TokenHolder{Kind: "robot", ID: uuid.New()}, "viewer", access.ServiceLife); !errors.Is(err, access.ErrHolder) {
		t.Errorf("a holder of a kind there is none of: %v", err)
	}
}

// The text of a token reaches no row, no entry of the ledger and no line of the log, through making it, using it, refusing it and
// revoking it: only the sealed verifier is kept, and the facts of its entries are ids, counts and names.
func TestATokensSecretReachesNoRowLogOrLedger(t *testing.T) {
	tw := newTokenWorld(t, "acme")
	m := tw.mint(t, tw.a, tw.member, "viewer", access.PersonalLife)
	p, ok := access.ParseAPIToken(m.Text)
	if !ok {
		t.Fatal("no token")
	}
	wrong := p
	wrong.Secret = bytes.Repeat([]byte{9}, 32)
	wrongText, _ := access.APITokenText(wrong)
	for _, text := range []string{m.Text, wrongText, "lwp_" + strings.Repeat("x", 94)} {
		if _, err := tw.a.svc.VerifyTokenForTest(t.Context(), text); err != nil && !errors.Is(err, access.ErrTokenRefused) {
			t.Fatal(err)
		}
	}
	tw.revoke(t, tw.a, m.ID)
	var row access.TokenRow
	if err := wall.InOrg(t.Context(), tw.scope, tenancy.Options{ReadOnly: true}, func(ctx context.Context, tx tenancy.Tx) error {
		var err error
		row, err = access.TokenRowForTest(ctx, tx, tw.org, m.ID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	tw.noSecretIn(t, m, wrongText, p, row)
	kinds := tw.w.ledgerKinds(tw.scope)
	if kinds[access.KindTokenIssued] != 1 || kinds[access.KindTokenRevoked] != 1 {
		t.Fatalf("the ledger holds %v", kinds)
	}
	for _, e := range tw.w.ledger(tw.scope) {
		if e.Kind == access.KindTokenIssued && (e.Actor.Kind != entry.ActorPerson || !strings.Contains(string(e.Facts), `"prefix":"lwp"`) || !strings.Contains(string(e.Facts), m.ID.String())) {
			t.Errorf("the issue is recorded as %s by %v", e.Facts, e.Actor)
		}
	}
}

// noSecretIn wants no spelling of a token's secret in the ledger, the log or the row.
func (tw *tokenWorld) noSecretIn(t *testing.T, m access.Minted, wrongText string, p access.ParsedToken, row access.TokenRow) {
	t.Helper()
	body := m.Text[4 : len(m.Text)-6]
	var texts []string
	for _, e := range tw.w.ledger(tw.scope) {
		texts = append(texts, string(e.Facts))
	}
	texts = append(texts, tw.w.logs.String(), string(row.Sealed), row.Scheme, row.Role)
	for _, secret := range []string{m.Text, body, wrongText, string(p.Secret), b64(p.Secret), strings.ToLower(m.Text[4:])} {
		if contains(secret, texts...) || bytes.Contains(row.Sealed, []byte(secret)) {
			t.Errorf("a secret of %d characters reached a row, the ledger or the log", len(secret))
		}
	}
}

// An id no token has and a wrong secret of a token that exists are answered the same, with the same work: one use of the
// Organization's key for each (a seal of a verifier no token has, an open of the token's), and no use of a key for an Organization
// that does not exist.
func TestAMissingTokenIdAndAWrongSecretDoTheSameWork(t *testing.T) {
	tw := newTokenWorld(t, "acme")
	m := tw.mint(t, tw.a, tw.member, "viewer", access.PersonalLife)
	p, _ := access.ParseAPIToken(m.Text)
	var uses []string
	tw.a.svc.CountTokenCryptForTest(func(use string) { uses = append(uses, use) })
	tw.a.svc.ForgetTokensForTest()
	try := func(name string, mutate func(*access.ParsedToken)) ([]string, error) {
		uses = nil
		q := p
		mutate(&q)
		text, ok := access.APITokenText(q)
		if !ok {
			t.Fatalf("%s: no text", name)
		}
		_, err := tw.a.svc.VerifyTokenForTest(t.Context(), text)
		tw.a.svc.ForgetTokensForTest()
		return uses, err
	}
	wrongUse, wrongErr := try("a wrong secret", func(q *access.ParsedToken) { q.Secret = bytes.Repeat([]byte{3}, 32) })
	missingUse, missingErr := try("a missing id", func(q *access.ParsedToken) { q.ID = uuid.New() })
	noOrgUse, noOrgErr := try("no Organization", func(q *access.ParsedToken) { q.Org = uuid.Must(uuid.NewV7()) })
	if len(wrongUse) != 1 || wrongUse[0] != "open" || len(missingUse) != 1 || missingUse[0] != "seal" {
		t.Errorf("a wrong secret used %v, a missing id used %v", wrongUse, missingUse)
	}
	if len(noOrgUse) != 0 {
		t.Errorf("an Organization that does not exist used a key: %v", noOrgUse)
	}
	for name, err := range map[string]error{"a wrong secret": wrongErr, "a missing id": missingErr, "no Organization": noOrgErr} {
		if !errors.Is(err, access.ErrTokenRefused) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// A token revoked on one server is refused on every other within two seconds: at the latest at the next read of the feed, which
// each server makes every second, and on a server that has not read the feed for two seconds at once, since it then reads every
// token from the database.
func TestARevokedTokenIsRefusedOnEveryServerWithinTwoSeconds(t *testing.T) {
	for _, polling := range []bool{true, false} {
		t.Run(map[bool]string{true: "the other servers read the feed", false: "the other servers cannot read the feed"}[polling], func(t *testing.T) {
			tw := newTokenWorld(t, "acme")
			a := tw.a
			b, c := tw.w.server(), tw.w.server()
			a.run()
			b.run()
			c.run()
			m := tw.mint(t, a, tw.member, "viewer", access.PersonalLife)
			tw.w.tick(a, b, c)
			for _, s := range []*server{a, b, c} {
				if _, err := s.svc.VerifyTokenForTest(t.Context(), m.Text); err != nil {
					t.Fatalf("a server before the revoke: %v", err)
				}
			}
			tw.revoke(t, a, m.ID)
			if _, err := a.svc.VerifyTokenForTest(t.Context(), m.Text); !errors.Is(err, access.ErrTokenRefused) {
				t.Errorf("the server that revoked: %v", err)
			}
			running := []*server{a}
			if polling {
				running = append(running, b, c)
			}
			refused := map[*server]bool{}
			for elapsed := time.Second; elapsed <= 2*time.Second; elapsed += time.Second {
				tw.w.tick(running...)
				for _, s := range []*server{b, c} {
					if _, err := s.svc.VerifyTokenForTest(t.Context(), m.Text); errors.Is(err, access.ErrTokenRefused) {
						refused[s] = true
					}
				}
			}
			if !refused[b] || !refused[c] {
				t.Errorf("a token revoked two seconds ago is still let in: %v", refused)
			}
		})
	}
}

// A token the memory holds is read again from the database once it was read thirty seconds ago, so an end that never reached the
// feed is still seen.
func TestATokenInMemoryIsReadAgainAfterThirtySeconds(t *testing.T) {
	tw := newTokenWorld(t, "acme")
	b := tw.w.server()
	m := tw.mint(t, tw.a, tw.member, "viewer", access.PersonalLife)
	poll := func() {
		tw.w.clk.Advance(time.Second)
		if err := b.svc.Poll(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	poll()
	if _, err := b.svc.VerifyTokenForTest(t.Context(), m.Text); err != nil {
		t.Fatalf("before: %v", err)
	}
	if err := tw.a.svc.RevokeTokenUnfedForTest(asMemberOf(t), tw.org, m.ID); err != nil {
		t.Fatal(err)
	}
	for range 29 {
		poll()
	}
	if _, err := b.svc.VerifyTokenForTest(t.Context(), m.Text); err != nil {
		t.Fatalf("a read twenty-nine seconds ago, with the memory trusted: %v", err)
	}
	poll()
	if _, err := b.svc.VerifyTokenForTest(t.Context(), m.Text); !errors.Is(err, access.ErrTokenRefused) {
		t.Errorf("thirty seconds after an end the feed never told: %v", err)
	}
}

// A token is found by its id in its own Organization only: the text of one Organization's token with another Organization's id is
// refused, a read of a token's row bound to the other Organization finds nothing, and every holder and expiry is the token's own.
func TestATokenIsFoundByItsIdInItsOwnOrganizationOnly(t *testing.T) {
	tw := newTokenWorld(t, "acme")
	other := tw.a.org("beta")
	otherOrg := other.Organization().ID()
	m := tw.mint(t, tw.a, tw.member, "viewer", access.PersonalLife)
	got, err := tw.a.svc.VerifyTokenForTest(t.Context(), m.Text)
	if err != nil || got.Org != tw.org || got.ID != m.ID || got.Holder != tw.member || got.Role != "viewer" || got.Prefix != access.PrefixPersonal || !got.ExpiresAt.Equal(m.ExpiresAt) {
		t.Fatalf("the token: %+v %v", got, err)
	}
	p, _ := access.ParseAPIToken(m.Text)
	p.Org = otherOrg
	moved, ok := access.APITokenText(p)
	if !ok {
		t.Fatal("no text")
	}
	if _, err = tw.a.svc.VerifyTokenForTest(t.Context(), moved); !errors.Is(err, access.ErrTokenRefused) {
		t.Errorf("the token through another Organization: %v", err)
	}
	err = wall.InOrg(t.Context(), other, tenancy.Options{ReadOnly: true}, func(ctx context.Context, tx tenancy.Tx) error {
		_, rerr := access.TokenRowForTest(ctx, tx, otherOrg, m.ID)
		if !tenancy.IsNoRows(rerr) {
			t.Errorf("the other Organization reads the row: %v", rerr)
		}
		_, rerr = access.TokenRowForTest(ctx, tx, tw.org, m.ID)
		if !tenancy.IsNoRows(rerr) {
			t.Errorf("the other Organization's transaction reads the row by naming its owner: %v", rerr)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if err = wall.InOrg(asMemberOf(t), other, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		return tw.a.svc.RevokeToken(ctx, tx, other, m.ID, access.RevokedByMaker)
	}); !errors.Is(err, access.ErrNotFound) {
		t.Errorf("revoking another Organization's token: %v", err)
	}
	if _, err = tw.a.svc.VerifyTokenForTest(t.Context(), m.Text); err != nil {
		t.Errorf("the token after another Organization tried to revoke it: %v", err)
	}
}

// Revoking is recorded once, repeats change nothing and record nothing, and ending a holder ends every token it holds on every
// server at once, whether they were in memory or not, and drops what the servers knew of it.
func TestEndingAHoldersTokensEndsThemOnEveryServer(t *testing.T) {
	tw := newTokenWorld(t, "acme")
	b := tw.w.server()
	first := tw.mint(t, tw.a, tw.service, "viewer", access.ServiceLife)
	second := tw.mint(t, tw.a, tw.service, "reporter", access.ServiceLife)
	mine := tw.mint(t, tw.a, tw.member, "viewer", access.PersonalLife)
	poll := func() {
		tw.w.clk.Advance(time.Second)
		if err := b.svc.Poll(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	poll()
	for _, m := range []access.Minted{first, mine} {
		if _, err := b.svc.VerifyTokenForTest(t.Context(), m.Text); err != nil {
			t.Fatalf("before: %v", err)
		}
	}
	tw.revoke(t, tw.a, first.ID)
	tw.revoke(t, tw.a, first.ID)
	if n := tw.w.ledgerKinds(tw.scope)[access.KindTokenRevoked]; n != 1 {
		t.Fatalf("a repeated revoke is recorded %d times", n)
	}
	var ended int64
	write(t, tw.scope, func(ctx context.Context, tx tenancy.Tx) error {
		var err error
		ended, err = tw.a.svc.EndHolderTokens(ctx, tx, tw.scope, tw.service, access.RevokedHolderGone)
		return err
	})
	if ended != 1 {
		t.Fatalf("%d tokens ended, want the one left", ended)
	}
	poll()
	for _, m := range []access.Minted{first, second} {
		if _, err := b.svc.VerifyTokenForTest(t.Context(), m.Text); !errors.Is(err, access.ErrTokenRefused) {
			t.Errorf("a token of an ended holder: %v", err)
		}
	}
	if _, err := b.svc.VerifyTokenForTest(t.Context(), mine.Text); err != nil {
		t.Errorf("a token of another holder: %v", err)
	}
	if n := tw.w.ledgerKinds(tw.scope)[access.KindTokenRevoked]; n != 2 {
		t.Errorf("%d revocations recorded, want one for each token ended", n)
	}
	// Nothing is ended, nothing is recorded, a feed row is still written: a holder's rights are forgotten.
	write(t, tw.scope, func(ctx context.Context, tx tenancy.Tx) error {
		n, err := tw.a.svc.EndHolderTokens(ctx, tx, tw.scope, tw.service, access.RevokedHolderGone)
		if n != 0 {
			t.Errorf("%d tokens ended the second time", n)
		}
		return err
	})
	for _, bad := range []struct {
		h      access.TokenHolder
		reason string
	}{{access.TokenHolder{Kind: "robot", ID: uuid.New()}, access.RevokedByMaker}, {tw.service, "because"}, {access.TokenHolder{Kind: access.HolderService}, access.RevokedByMaker}} {
		err := wall.InOrg(asMemberOf(t), tw.scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
			_, err := tw.a.svc.EndHolderTokens(ctx, tx, tw.scope, bad.h, bad.reason)
			return err
		})
		if !errors.Is(err, access.ErrTokenRequest) {
			t.Errorf("%+v: %v", bad, err)
		}
	}
	if err := wall.InOrg(asMemberOf(t), tw.scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		return tw.a.svc.RevokeToken(ctx, tx, tw.scope, mine.ID, "because")
	}); !errors.Is(err, access.ErrTokenRequest) {
		t.Errorf("a reason that is none: %v", err)
	}
}

// A token expires, is refused after, and an expired or revoked token's text, the wrong prefix of a token that exists, a token of a
// holder that is gone and the names that are not valid are all refused.
func TestAnExpiredTokenAndTheWrongPrefixAreRefused(t *testing.T) {
	tw := newTokenWorld(t, "acme")
	m := tw.mint(t, tw.a, tw.service, "viewer", 2*24*time.Hour)
	if _, err := tw.a.svc.VerifyTokenForTest(t.Context(), m.Text); err != nil {
		t.Fatal(err)
	}
	p, _ := access.ParseAPIToken(m.Text)
	p.Prefix = access.PrefixPersonal
	personal, _ := access.APITokenText(p)
	if _, err := tw.a.svc.VerifyTokenForTest(t.Context(), personal); !errors.Is(err, access.ErrTokenRefused) {
		t.Errorf("a service token's secret under the personal prefix: %v", err)
	}
	for _, name := range []string{"", strings.Repeat("n", 61), "bad\xffname"} {
		maker := access.NewToken{Holder: tw.member, Name: name, Role: "viewer", Life: access.PersonalLife, CreatedByKind: access.MadeByMember, CreatedBy: tw.member.ID}
		err := wall.InOrg(asMemberOf(t), tw.scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
			_, merr := tw.a.svc.MintToken(ctx, tx, tw.scope, maker)
			return merr
		})
		if !errors.Is(err, access.ErrTokenRequest) {
			t.Errorf("the name %q: %v", name, err)
		}
	}
	host := access.NewToken{Holder: tw.service, Name: "ci", Role: "viewer", Life: access.ServiceLife, CreatedByKind: access.MadeByHost}
	if err := wall.InOrg(asMemberOf(t), tw.scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		_, merr := tw.a.svc.MintToken(ctx, tx, tw.scope, host)
		return merr
	}); err == nil || errors.Is(err, access.ErrTokenRequest) || !tenancy.IsViolation(err) {
		t.Errorf("a token the host makes, on the application's login: %v", err)
	}
	host.CreatedBy = tw.member.ID
	if err := wall.InOrg(asMemberOf(t), tw.scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		_, merr := tw.a.svc.MintToken(ctx, tx, tw.scope, host)
		return merr
	}); !errors.Is(err, access.ErrTokenRequest) {
		t.Errorf("a token the host makes that names a member: %v", err)
	}
	tw.w.clk.Advance(2*24*time.Hour - time.Second)
	if err := tw.a.svc.Poll(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.a.svc.VerifyTokenForTest(t.Context(), m.Text); err != nil {
		t.Errorf("a second before it ends: %v", err)
	}
	tw.w.clk.Advance(time.Second)
	if _, err := tw.a.svc.VerifyTokenForTest(t.Context(), m.Text); !errors.Is(err, access.ErrTokenRefused) {
		t.Errorf("at its end: %v", err)
	}
}
