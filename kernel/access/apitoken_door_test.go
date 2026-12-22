package access_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api/contract"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

const (
	membersPath = "/v1/organizations/acme/members"
	roleStepUp  = "/v1/organizations/acme/members/%s/role"
)

// as is the header of a request that carries the token.
func as(m access.Minted) []string { return []string{"Authorization", "Bearer " + m.Text} }

// problemOf is the answer of a refusal without what differs from one request to the next (the request's id).
func problemOf(t *testing.T, r reply) map[string]any {
	t.Helper()
	var p map[string]any
	if err := json.Unmarshal(r.body, &p); err != nil {
		t.Fatalf("%d %s: %v", r.status, r.body, err)
	}
	for _, k := range []string{"request_id", "instance", "trace_id"} {
		delete(p, k)
	}
	return p
}

// A bearer token is served only where the contract says it is accepted: on a route that says so it is the holder, and on one that
// does not (a route that asks for a recent passkey) a good token is told that the operation needs a signed-in person, and a bad one
// gets the answer of no credential.
func TestABearerIsRefusedOnARouteThatDoesNotSayItAccepts(t *testing.T) {
	tw := newTokenWorld(t, "acme")
	m := tw.mint(t, tw.a, tw.member, "owner", access.PersonalLife)
	b := newBrowser("192.0.2.30")
	if r := tw.a.do(b, "GET", membersPath, nil, as(m)...); r.status != 200 {
		t.Fatalf("a token on a route that accepts one: %d %s", r.status, r.body)
	}
	path := strings.Replace(roleStepUp, "%s", tw.member.ID.String(), 1)
	none := tw.a.do(newBrowser("192.0.2.31"), "PUT", path, map[string]string{"role": "viewer"})
	got := tw.a.do(b, "PUT", path, map[string]string{"role": "viewer"}, as(m)...)
	if got.status != 403 || got.code(t) != "sign_in_required" || none.status != 401 {
		t.Fatalf("a token on a route that does not accept one: %d %s", got.status, got.body)
	}
	bad := m
	bad.Text = m.Text[:len(m.Text)-1] + "0"
	if bad.Text == m.Text {
		bad.Text = m.Text[:len(m.Text)-1] + "1"
	}
	refused := tw.a.do(newBrowser("192.0.2.32"), "PUT", path, map[string]string{"role": "viewer"}, as(bad)...)
	if a, b := problemOf(t, refused), problemOf(t, none); refused.status != 401 || !equal(a, b) {
		t.Errorf("a refused token is not the answer of no credential:\n%v\n%v", a, b)
	}
	// A token for a route of the person's own account is told the same.
	if r := tw.a.do(b, "GET", "/v1/access/member/me", nil, as(m)...); r.status != 403 || r.code(t) != "sign_in_required" {
		t.Errorf("a token on the member's own account: %d %s", r.status, r.body)
	}
}

func equal(a, b map[string]any) bool {
	x, errA := json.Marshal(a)
	y, errB := json.Marshal(b)
	return errA == nil && errB == nil && string(x) == string(y)
}

// A request with a bearer token and a cookie of the route's kind, or the other kind, is refused whichever the cookie holds: a program
// never acts as two callers, and the browser's cookie is not taken for the token's holder.
func TestACookieAndABearerTogetherAreRefused(t *testing.T) {
	tw := newTokenWorld(t, "acme")
	m := tw.mint(t, tw.a, tw.member, "owner", access.PersonalLife)
	session, err := tw.a.svc.AddMemberForTest(t.Context(), tw.org, "owner")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{access.PersonCookie, access.SessionCookie} {
		for _, value := range []string{session, "not-a-session", access.NewTokenText(t)} {
			b := newBrowser("192.0.2.32")
			b.cookies[name] = value
			if r := tw.a.do(b, "GET", membersPath, nil, as(m)...); r.status != 401 {
				t.Errorf("a token and the cookie %s with %.8q: %d %s", name, value, r.status, r.body)
			}
		}
	}
	// Neither alone is refused: the cookie is a session, the token a token.
	b := newBrowser("192.0.2.33")
	b.cookies[access.PersonCookie] = session
	if r := tw.a.do(b, "GET", membersPath, nil); r.status != 200 {
		t.Errorf("the session alone: %d %s", r.status, r.body)
	}
	if r := tw.a.do(newBrowser("192.0.2.34"), "GET", membersPath, nil, as(m)...); r.status != 200 {
		t.Errorf("the token alone: %d %s", r.status, r.body)
	}
	// Two Authorization headers are no token, and nor is one that is not a bearer's.
	two := newBrowser("192.0.2.35")
	if r := tw.a.do(two, "GET", membersPath, nil, "Authorization", "Basic "+m.Text); r.status != 401 {
		t.Errorf("the token as a basic credential: %d", r.status)
	}
	if r := tw.a.do(two, "GET", membersPath, nil, "Authorization", "Bearer "+m.Text+" x"); r.status != 401 {
		t.Errorf("the token and a word after it: %d", r.status)
	}
}

// A bearer token needs neither an Origin nor the CSRF header, which defend a cookie; the same request with the session cookie
// still needs both.
func TestABearerNeedsNoOriginOrCSRFHeader(t *testing.T) {
	tw := newTokenWorld(t, "acme")
	m := tw.mint(t, tw.a, tw.member, "owner", access.PersonalLife)
	session, err := tw.a.svc.AddMemberForTest(t.Context(), tw.org, "owner")
	if err != nil {
		t.Fatal(err)
	}
	pools := "/v1/organizations/acme/station-pools"
	bare := []string{"Origin", "", access.CSRFHeader, ""}
	if r := tw.a.do(newBrowser("192.0.2.36"), "POST", pools, map[string]string{"name": "build"}, append(as(m), bare...)...); r.status != 201 {
		t.Errorf("a token with no Origin and no CSRF header: %d %s", r.status, r.body)
	}
	b := newBrowser("192.0.2.37")
	b.cookies[access.PersonCookie] = session
	if r := tw.a.do(b, "POST", pools, map[string]string{"name": "other"}, bare...); r.status != 401 {
		t.Errorf("a session with no Origin and no CSRF header: %d %s", r.status, r.body)
	}
	if r := tw.a.do(b, "POST", pools, map[string]string{"name": "other"}); r.status != 201 {
		t.Errorf("a session with both: %d %s", r.status, r.body)
	}
}

func catalogueHolds(catalogue []contract.Permission, role, perm string) bool {
	for _, p := range catalogue {
		if p.Name == perm && slices.Contains(p.Roles, role) {
			return true
		}
	}
	return false
}

// rightsHolder is a holder of tokens and the role it holds now.
type rightsHolder struct {
	who  access.TokenHolder
	kind entry.ActorKind
	role string
}

// rightsHolders are the Owner, a viewer and a service account of each role the Organization may give one.
func rightsHolders(t *testing.T, tw *tokenWorld) []rightsHolder {
	t.Helper()
	holders := []rightsHolder{{tw.member, entry.ActorPerson, "owner"}}
	viewer, err := tw.a.svc.AddBareMemberForTest(asOperator(t), tw.org, "viewer")
	if err != nil {
		t.Fatal(err)
	}
	holders = append(holders, rightsHolder{access.TokenHolder{Kind: access.HolderMember, ID: viewer}, entry.ActorPerson, "viewer"})
	for _, role := range []string{"viewer", "reporter", "developer", "maintainer", "billing", "auditor"} {
		var id uuid.UUID
		write(t, tw.scope, func(ctx context.Context, tx tenancy.Tx) error {
			var err error
			id, err = tw.a.svc.AddServiceAccountForTest(ctx, tx, tw.scope, "service", "svc-"+role, role)
			return err
		})
		holders = append(holders, rightsHolder{access.TokenHolder{Kind: access.HolderService, ID: id}, entry.ActorService, role})
	}
	return holders
}

// What a token may do is its grant within its holder's rights, as both are now: for every role a token was made with, every role
// its holder holds and every permission of the catalogue, it is allowed exactly what both roles hold, never what the grant alone holds.
func TestATokensRightsAreItsGrantWithinItsHoldersRights(t *testing.T) {
	tw := newTokenWorld(t, "acme")
	tw.a.svc.GrantAnyRoleForTest()
	catalogue := permissions(t)
	holds := func(role, perm string) bool { return catalogueHolds(catalogue, role, perm) }
	org := tw.scope.Organization()
	holders := rightsHolders(t, tw)
	checked := 0
	for _, h := range holders {
		for _, grant := range contract.BuiltInRoles() {
			if h.who.Kind == access.HolderService && (grant == "owner" || grant == "people_admin") {
				continue // a service token is never made with them: the table refuses it
			}
			m := tw.mint(t, tw.a, h.who, grant, access.ServiceLife)
			p := api.Principal{ID: h.who.ID, Kind: h.kind, Via: entry.ViaToken, TokenRef: m.ID, Organization: tw.org.String()}
			for _, perm := range catalogue {
				if perm.Held != "organization" {
					continue
				}
				want := holds(grant, perm.Name) && holds(h.role, perm.Name)
				err := tw.a.svc.Authorize(t.Context(), api.AuthzRequest{Principal: p, Permission: perm.Name, Organization: org})
				if want != (err == nil) {
					t.Errorf("%s holding %s, a token of %s, %s: allowed %v, want %v (%v)", h.kind, h.role, grant, perm.Name, err == nil, want, err)
				}
				checked++
			}
		}
	}
	if checked < 300 {
		t.Fatalf("only %d cases were checked", checked)
	}
}

// A service account that is disabled is refused on every server within two seconds: its tokens end with it, and what a server knew of
// its role is forgotten.
func TestADisabledServiceAccountsTokensAreRefusedOnEveryServer(t *testing.T) {
	tw := newTokenWorld(t, "acme")
	servers := []*server{tw.a, tw.w.server(), tw.w.server()}
	for _, s := range servers {
		s.run()
	}
	tw.w.tick(servers...)
	m := tw.mint(t, tw.a, tw.service, "developer", access.ServiceLife)
	for i, s := range servers {
		if r := s.do(newBrowser("192.0.2.40"), "GET", membersPath, nil, as(m)...); r.status != 200 {
			t.Fatalf("server %d, before: %d %s", i, r.status, r.body)
		}
	}
	write(t, tw.scope, func(ctx context.Context, tx tenancy.Tx) error {
		return tw.a.svc.DisableServiceAccountForTest(ctx, tx, tw.scope, tw.service.ID)
	})
	tw.w.tick(servers...)
	tw.w.tick(servers...)
	for i, s := range servers {
		if r := s.do(newBrowser("192.0.2.41"), "GET", membersPath, nil, as(m)...); r.status != 401 {
			t.Errorf("server %d, two seconds after: %d %s", i, r.status, r.body)
		}
	}
}

// The check of the token itself does not say whether its holder is still active: the request does. A token whose holder is gone, or
// whose account is disabled, with the token itself not ended, is refused by the Authorizer at the first request that reads the holder
// again, and by none that answers from memory for longer than the memory is trusted.
func TestATokenOfAHolderThatIsNoLongerActiveIsRefusedByTheAuthorizer(t *testing.T) {
	tw := newTokenWorld(t, "acme")
	m := tw.mint(t, tw.a, tw.service, "developer", access.ServiceLife)
	p := api.Principal{ID: tw.service.ID, Kind: entry.ActorService, Via: entry.ViaToken, TokenRef: m.ID, Organization: tw.org.String()}
	ask := api.AuthzRequest{Principal: p, Permission: "member.read", Organization: tw.scope.Organization()}
	if err := tw.a.svc.Authorize(t.Context(), ask); err != nil {
		t.Fatalf("an active account: %v", err)
	}
	write(t, tw.scope, func(ctx context.Context, tx tenancy.Tx) error {
		return tw.a.svc.DisableServiceAccountWithoutItsTokensForTest(ctx, tx, tw.scope, tw.service.ID)
	})
	// The role was read less than maxAge ago and the memory is trusted only while the feed is read; with no feed, it is read again.
	tw.w.clk.Advance(time.Minute)
	if _, err := tw.a.svc.VerifyTokenForTest(t.Context(), m.Text); err != nil {
		t.Fatalf("the token itself is still good, which is why the Authorizer must refuse: %v", err)
	}
	if err := tw.a.svc.Authorize(t.Context(), ask); !errors.Is(err, api.ErrDenied) {
		t.Errorf("a disabled account: %v", err)
	}
	if r := tw.a.do(newBrowser("192.0.2.42"), "GET", membersPath, nil, as(m)...); r.status != 404 {
		t.Errorf("a disabled account's token on a route: %d %s", r.status, r.body)
	}
}

// A member's token follows its holder: an Owner whose token was made with the Owner's own role loses what only an Owner may do when
// demoted: the tokens it held end with the change on every server, and a token made with a grant above its role holds no more than
// the role. A token made with a lesser role never held more.
func TestAMembersTokenFollowsTheirRoleOnEveryServer(t *testing.T) {
	tw := newTokenWorld(t, "acme")
	b := tw.w.server()
	tw.a.run()
	b.run()
	tw.w.tick(tw.a, b)
	second, err := tw.a.svc.AddBareMemberForTest(asOperator(t), tw.org, "owner")
	if err != nil {
		t.Fatal(err)
	}
	holder := access.TokenHolder{Kind: access.HolderMember, ID: second}
	grantsOwner := tw.mint(t, tw.a, holder, "owner", access.PersonalLife)
	grantsViewer := tw.mint(t, tw.a, holder, "viewer", access.PersonalLife)
	pools := "/v1/organizations/acme/station-pools"
	for name, m := range map[string]access.Minted{"an owner's token": grantsOwner, "a viewer's": grantsViewer} {
		for _, s := range []*server{tw.a, b} {
			if r := s.do(newBrowser("192.0.2.43"), "GET", pools, nil, as(m)...); name == "an owner's token" && r.status != 200 {
				t.Fatalf("%s before the demotion: %d %s", name, r.status, r.body)
			}
		}
	}
	write(t, tw.scope, func(ctx context.Context, tx tenancy.Tx) error {
		_, err := tw.a.svc.ChangeRole(ctx, tx, tw.scope, second, access.RoleViewer)
		return err
	})
	tw.w.tick(tw.a, b)
	tw.w.tick(tw.a, b)
	// The demotion ended the member's tokens, whatever they were made with.
	for i, s := range []*server{tw.a, b} {
		for _, m := range []access.Minted{grantsOwner, grantsViewer} {
			if r := s.do(newBrowser("192.0.2.44"), "GET", membersPath, nil, as(m)...); r.status != 401 {
				t.Errorf("server %d: a token of a demoted member: %d %s", i, r.status, r.body)
			}
		}
	}
	// A token made afterwards with the grant of an Owner holds no more than the member's role now: the grant is a ceiling, and the
	// holder's rights as they are at the request are another.
	tw.a.svc.GrantAnyRoleForTest()
	late := tw.mint(t, tw.a, holder, "owner", access.PersonalLife)
	for i, s := range []*server{tw.a, b} {
		if r := s.do(newBrowser("192.0.2.45"), "GET", pools, nil, as(late)...); r.status != 404 {
			t.Errorf("server %d: a demoted owner's new token on a route only an Owner may call: %d %s", i, r.status, r.body)
		}
		if r := s.do(newBrowser("192.0.2.46"), "GET", membersPath, nil, as(late)...); r.status != 200 {
			t.Errorf("server %d: a demoted owner's new token on a route a viewer may call: %d %s", i, r.status, r.body)
		}
	}
}

// useOf reads what the database holds of a token's use; ok is false when no row is there.
func (tw *tokenWorld) useOf(t *testing.T, id uuid.UUID) (use access.TokenUse, ok bool) {
	t.Helper()
	err := wall.InOrg(t.Context(), tw.scope, tenancy.Options{ReadOnly: true}, func(ctx context.Context, tx tenancy.Tx) error {
		var err error
		use, err = tw.a.svc.TokenUseForTest(ctx, tx, tw.scope, id)
		return err
	})
	if tenancy.IsNoRows(err) {
		return use, false
	}
	if err != nil {
		t.Fatal(err)
	}
	return use, true
}

// flush has the server write what it noted of the use of tokens.
func (tw *tokenWorld) flush(t *testing.T) {
	t.Helper()
	if err := tw.a.svc.FlushTokenUse(t.Context()); err != nil {
		t.Fatal(err)
	}
}

// checkUsedEntry sees that the ledger holds one entry of the use of the token, in the holder's name, with counts and no address.
func (tw *tokenWorld) checkUsedEntry(t *testing.T, m access.Minted, requests, networks int64) {
	t.Helper()
	var used []entry.Row
	for _, e := range tw.w.ledger(tw.scope) {
		if e.Kind == access.KindTokenUsed {
			used = append(used, e)
		}
	}
	if len(used) != 1 {
		t.Fatalf("%d entries for one closed hour, flushed twice", len(used))
	}
	var facts struct {
		Token    uuid.UUID `json:"token"`
		Requests int64     `json:"requests"`
		Networks int64     `json:"networks"`
	}
	if err := json.Unmarshal(used[0].Facts, &facts); err != nil || facts.Token != m.ID || facts.Requests != requests || facts.Networks != networks {
		t.Errorf("the entry says %s (%v)", used[0].Facts, err)
	}
	if used[0].Actor.Kind != entry.ActorPerson || used[0].Actor.Via != entry.ViaToken || used[0].Actor.Ref != tw.member.ID || used[0].Actor.TokenRef != m.ID {
		t.Errorf("the entry is in the name of %+v", used[0].Actor)
	}
	if strings.Contains(string(used[0].Facts), "192.0.2") || strings.Contains(string(used[0].Facts), "2001") {
		t.Errorf("an address reached the ledger: %s", used[0].Facts)
	}
}

// A token's use is bookkeeping: each server counts it in memory and writes it once a minute (when it was last used, how many requests
// in the hour), with no entry for any request; when the hour has closed, one entry says how many requests and from how many networks,
// as counts, and the same hour is never recorded twice. An IPv6 address counts as its /64.
func TestATokensUseIsFlushedAndRecordedOncePerHour(t *testing.T) {
	tw := newTokenWorld(t, "acme")
	m := tw.mint(t, tw.a, tw.member, "owner", access.PersonalLife)
	hour := time.Date(2026, 5, 6, 7, 0, 0, 0, time.UTC)
	use := func(address string, n int) {
		for range n {
			if r := tw.a.do(newBrowser(address), "GET", membersPath, nil, as(m)...); r.status != 200 {
				t.Fatalf("%s: %d %s", address, r.status, r.body)
			}
		}
	}
	use("192.0.2.50", 3)
	use("192.0.2.51", 2)
	use("[2001:db8:0:1::5]", 1)
	use("[2001:db8:0:1::9]", 1)
	if _, ok := tw.useOf(t, m.ID); ok {
		t.Fatal("a use is in the database before the server wrote it")
	}
	tw.flush(t)
	got, ok := tw.useOf(t, m.ID)
	if !ok || got.UsesHour != 7 || !got.HourAt.Equal(hour) || !got.UsedAt.Equal(tw.w.clk.Now()) {
		t.Fatalf("after the first write: %+v %v", got, ok)
	}
	use("192.0.2.50", 2)
	tw.flush(t)
	if got, _ = tw.useOf(t, m.ID); got.UsesHour != 9 {
		t.Errorf("the second write of the same hour: %+v", got)
	}
	if n := tw.w.ledgerKinds(tw.scope)[access.KindTokenUsed]; n != 0 {
		t.Fatalf("%d entries before the hour closed: one for a request, or one for a write", n)
	}
	tw.w.clk.Advance(time.Hour)
	for range 2 {
		if err := tw.a.svc.FlushTokenUse(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	tw.checkUsedEntry(t, m, 9, 3)
	// An hour in which the token was not used is no entry.
	tw.w.clk.Advance(time.Hour)
	tw.flush(t)
	if n := tw.w.ledgerKinds(tw.scope)[access.KindTokenUsed]; n != 1 {
		t.Errorf("%d entries after an hour of no use", n)
	}
	if n := tw.a.svc.UsedTokensForTest(); n != 0 {
		t.Errorf("%d tokens are still held in memory with nothing to write", n)
	}
}

// A read of a token that began before an Organization's end reached a server, and finishes after, cannot put the token back in the
// memory: the Organization's end the feed told the server is remembered, and the token the read brings is not kept.
func TestAReadThatFinishesAfterAnOrganizationsEndCannotKeepItsToken(t *testing.T) {
	tw := newTokenWorld(t, "acme")
	b := tw.w.server()
	b.run()
	tw.w.tick(b)
	m := tw.mint(t, tw.a, tw.member, "viewer", access.PersonalLife)
	opened, release, done := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	var once sync.Once
	b.svc.CountTokenCryptForTest(func(use string) {
		if use == "open" {
			once.Do(func() { close(opened) })
			<-release
		}
	})
	go func() {
		_, err := b.svc.VerifyTokenForTest(t.Context(), m.Text)
		done <- err
	}()
	<-opened
	if _, err := tw.w.cell.BeginDeletionAlso(t.Context(), tw.org, func(ctx context.Context, tx tenancy.Tx, o tenancy.Organization) error {
		return tw.a.svc.OrganizationGoneIn(ctx, tx, o.ID())
	}); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		tw.w.tick(b)
	}
	close(release)
	if err := <-done; err != nil {
		t.Logf("the read that was under way: %v", err)
	}
	if b.svc.TokenCachedForTest(m.ID) {
		t.Error("a read that began before the Organization's end was applied kept its token")
	}
}

// A write of an older use never puts its address or its time over a newer one: two servers noted the use of one token, the later use
// is written first, and the earlier one after it moves nothing but the count.
func TestAnOlderUseNeverOverwritesANewerUsesAddress(t *testing.T) {
	tw := newTokenWorld(t, "acme")
	b := tw.w.server()
	m := tw.mint(t, tw.a, tw.member, "owner", access.PersonalLife)
	if r := b.do(newBrowser("192.0.2.60"), "GET", membersPath, nil, as(m)...); r.status != 200 {
		t.Fatalf("the earlier use: %d %s", r.status, r.body)
	}
	tw.w.clk.Advance(10 * time.Second)
	if r := tw.a.do(newBrowser("192.0.2.61"), "GET", membersPath, nil, as(m)...); r.status != 200 {
		t.Fatalf("the later use: %d %s", r.status, r.body)
	}
	tw.flush(t)
	later := tw.w.clk.Now()
	if err := b.svc.FlushTokenUse(t.Context()); err != nil {
		t.Fatal(err)
	}
	got, ok := tw.useOf(t, m.ID)
	if !ok || got.UsesHour != 2 || !got.UsedAt.Equal(later) || !strings.Contains(got.Address, "192.0.2.61") {
		t.Fatalf("after the older use was written: %+v %v", got, ok)
	}
}

// The use noted for an Organization that is being deleted is dropped after the first try, with one line in the log, and is not tried
// again every minute: the Organization's directory door refuses a write for it for good. A suspended one is still written.
func TestTheUseOfADeletedOrganizationIsDroppedWithOneLine(t *testing.T) {
	tw := newTokenWorld(t, "acme")
	m := tw.mint(t, tw.a, tw.member, "owner", access.PersonalLife)
	if r := tw.a.do(newBrowser("192.0.2.62"), "GET", membersPath, nil, as(m)...); r.status != 200 {
		t.Fatalf("a use: %d %s", r.status, r.body)
	}
	if _, err := tw.w.cell.Suspend(t.Context(), tw.org); err != nil {
		t.Fatal(err)
	}
	tw.flush(t)
	if _, ok := tw.useOf(t, m.ID); !ok {
		t.Fatal("the use of a suspended Organization was not written")
	}
	if r := tw.a.do(newBrowser("192.0.2.63"), "GET", membersPath, nil, as(m)...); r.status != 200 {
		t.Fatalf("a use of a suspended Organization: %d %s", r.status, r.body)
	}
	if _, err := tw.w.cell.BeginDeletionAlso(t.Context(), tw.org, func(ctx context.Context, tx tenancy.Tx, o tenancy.Organization) error {
		return tw.a.svc.OrganizationGoneIn(ctx, tx, o.ID())
	}); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		tw.flush(t)
	}
	if n := strings.Count(tw.w.logs.String(), "was dropped"); n != 1 {
		t.Errorf("%d lines about a use that was dropped, want 1:\n%s", n, tw.w.logs.String())
	}
}

// The use of many tokens of one Organization is written a batch of tokens to a transaction, and every batch is written.
func TestTheUseOfManyTokensIsWrittenInBatches(t *testing.T) {
	tw := newTokenWorld(t, "acme")
	tw.a.svc.SetUseBatchForTest(2)
	var ids []uuid.UUID
	for i := range 5 {
		m := tw.mint(t, tw.a, tw.member, "owner", access.PersonalLife)
		ids = append(ids, m.ID)
		if r := tw.a.do(newBrowser(fmt.Sprintf("192.0.2.%d", 70+i)), "GET", membersPath, nil, as(m)...); r.status != 200 {
			t.Fatalf("a use: %d %s", r.status, r.body)
		}
	}
	tw.flush(t)
	for _, id := range ids {
		if got, ok := tw.useOf(t, id); !ok || got.UsesHour != 1 {
			t.Errorf("the use of token %s: %+v %v", id, got, ok)
		}
	}
}
