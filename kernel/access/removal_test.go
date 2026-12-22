package access_test

import (
	"context"
	"errors"
	"net/http"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/stationkey"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/webauthn/webauthntest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

const (
	members       = "/v1/organizations/acme/members"
	formerMembers = "/v1/organizations/acme/former-members"
)

func (s *server) remove(b *browser, member uuid.UUID) reply {
	s.t.Helper()
	return s.do(b, "DELETE", members+"/"+member.String(), nil)
}

func (s *server) former(b *browser) []access.FormerMemberJSON {
	s.t.Helper()
	return read[access.FormerMemberPage](s.t, must(s.t, s.do(b, "GET", formerMembers, nil), http.StatusOK)).Items
}

func (s *server) memberIDs(b *browser) []uuid.UUID {
	s.t.Helper()
	var ids []uuid.UUID
	for _, m := range read[access.MemberPage](s.t, must(s.t, s.do(b, "GET", members, nil), http.StatusOK)).Items {
		ids = append(ids, m.ID)
	}
	return ids
}

// entryOf is the only entry of the kind in the Organization's ledger.
func (w *world) entryOf(scope tenancy.Scope, kind entry.Kind) entry.Row {
	w.t.Helper()
	var found []entry.Row
	for _, row := range w.ledger(scope) {
		if row.Kind == kind {
			found = append(found, row)
		}
	}
	if len(found) != 1 {
		w.t.Fatalf("%d entries of %s", len(found), kind)
	}
	return found[0]
}

func TestARemovedMemberOpensNothingOnAnyServer(t *testing.T) {
	w := newWorld(t)
	s, other := w.server(), w.server()
	s.run()
	other.run()
	w.tick(s, other)
	scope, owner, _ := s.owner("acme", webauthntest.New(origin, "launchway.test"))
	sam, a, key, me := s.invited(owner, "Sam Example", "owner")
	s.memberStepUp(sam, a, key)
	token, _ := s.token(sam, "/v1/organizations/acme/tokens")
	_, link := s.inviteTo(sam, "Lee", "viewer")
	for _, on := range []*server{s, other} {
		if status, _ := on.memberMe(sam); status != http.StatusOK || on.tokenStatus(token) == http.StatusUnauthorized {
			t.Fatal("a member's session or token is refused")
		}
	}

	must(t, s.remove(owner, me.Member), http.StatusNoContent)
	w.tick(s, other)
	w.tick(s, other)
	for _, on := range []*server{s, other} {
		if status, _ := on.memberMe(sam); status != http.StatusUnauthorized {
			t.Errorf("their session: %d", status)
		}
		if status := on.tokenStatus(token); status != http.StatusUnauthorized {
			t.Errorf("their token: %d", status)
		}
	}
	if r := s.memberSignIn(newBrowser("192.0.2.81"), "acme", a, key); r.status != http.StatusUnauthorized {
		t.Errorf("their passkey signs in: %d %s", r.status, r.body)
	}
	if p, _ := s.accept(newBrowser("192.0.2.82"), webauthntest.New(origin, "launchway.test"), link); p != nil {
		t.Error("their invitation still works")
	}
	if slices.Contains(s.memberIDs(owner), me.Member) {
		t.Error("they are still listed")
	}
	row := w.entryOf(scope, access.KindMemberRemoved)
	text := string(mustJSON(t, row))
	if strings.Contains(text, "Sam") || !strings.Contains(text, me.Member.String()) {
		t.Errorf("recorded %s", text)
	}
}

func TestAProvidersAccountOfARemovedMemberSignsNobodyIn(t *testing.T) {
	w, s := newProviderWorld(t)
	_, owner, c, a, key := w.linked(s)
	_, first := s.memberMe(owner)
	second, _, _, _ := s.invited(owner, "Second Owner", "owner")
	needsPasskey(t, "remove a member", s.remove(func() *browser { w.idp.SignInAs("sub-alex"); return w.throughProvider(s, c, "192.0.2.83") }(), first.Member))
	must(t, s.remove(second, first.Member), http.StatusNoContent)
	w.idp.SignInAs("sub-alex")
	b := newBrowser("192.0.2.84")
	if r := s.finish(b, w.signInTrip(s, b, c)); r.status == http.StatusOK {
		t.Error("the account still signs in")
	}
	if r := s.memberSignIn(newBrowser("192.0.2.85"), "acme", a, key); r.status != http.StatusUnauthorized {
		t.Errorf("the passkey: %d", r.status)
	}
}

func TestARemovedMemberStaysInTheirOtherOrganizations(t *testing.T) {
	w := newWorld(t)
	s := w.server()
	_, owner, _ := s.owner("acme", webauthntest.New(origin, "launchway.test"))
	a := webauthntest.New(origin, "launchway.test")
	_, theirs, key := s.owner("beta", a)
	there := newBrowser("192.0.2.86")
	must(t, s.memberSignIn(there, "beta", a, key), http.StatusNoContent)
	_, text := s.inviteTo(owner, "Kim Example", "viewer")
	must(t, s.acceptHeld(theirs, a, key, text), http.StatusNoContent)
	_, me := s.memberMe(theirs)
	must(t, s.remove(owner, me.Member), http.StatusNoContent)
	if status, _ := s.memberMe(theirs); status != http.StatusUnauthorized {
		t.Errorf("the session in acme: %d", status)
	}
	if status, m := s.memberMe(there); status != http.StatusOK || m.Organization.Slug != "beta" {
		t.Errorf("the session in beta: %d %+v", status, m)
	}
	// They come back as a new member: the old id stays with what the trail says of it.
	_, again := s.inviteTo(owner, "Kim Example", "viewer")
	must(t, s.acceptHeld(there, a, key, again), http.StatusNoContent)
	if _, back := s.memberMe(there); back.Member == me.Member || back.Organization.Slug != "acme" {
		t.Errorf("back as %+v", back)
	}
}

// A sign-in that began before a removal and ended after it leaves a session of nobody, which opens nothing.
func TestASessionMadeBesideARemovalOpensNothing(t *testing.T) {
	w := newWorld(t)
	s := w.server()
	scope, owner, _ := s.owner("acme", webauthntest.New(origin, "launchway.test"))
	_, _, _, me := s.invited(owner, "Sam Example", "viewer")
	org := scope.Organization().ID()
	person, err := s.svc.PersonOf(t.Context(), org, me.Member)
	if err != nil {
		t.Fatal(err)
	}
	must(t, s.remove(owner, me.Member), http.StatusNoContent)
	late := newBrowser("192.0.2.87")
	if late.cookies[access.PersonCookie], err = s.svc.StartSessionForTest(t.Context(), person, org, me.Member); err != nil {
		t.Fatal(err)
	}
	for method, path := range map[string]string{"GET": members, "POST": "/v1/access/member/passkeys/start"} {
		if r := s.do(late, method, path, map[string]any{}); r.status != http.StatusUnauthorized && r.status != http.StatusNotFound {
			t.Errorf("%s %s: %d %s", method, path, r.status, r.body)
		}
	}
	if status, _ := s.memberMe(late); status != http.StatusUnauthorized {
		t.Errorf("who am I: %d", status)
	}
}

func TestWhoMayNotRemoveOrDemoteAMember(t *testing.T) {
	w := newWorld(t)
	s := w.server()
	scope, owner, _ := s.owner("acme", webauthntest.New(origin, "launchway.test"))
	_, boss := s.memberMe(owner)
	viewer, va, vk, vm := s.invited(owner, "Sam Example", "viewer")
	s.memberStepUp(viewer, va, vk)
	role := func(b *browser, m uuid.UUID, to string) reply {
		return s.do(b, "PUT", members+"/"+m.String()+"/role", map[string]string{"role": to})
	}
	for name, r := range map[string]reply{
		"a viewer removes the Owner":  s.remove(viewer, boss.Member),
		"a viewer removes themselves": s.remove(viewer, vm.Member),
		"a viewer promotes":           role(viewer, vm.Member, "owner"),
		"a viewer lists the former":   s.do(viewer, "GET", formerMembers, nil),
		"a viewer lists what is made": s.do(viewer, "GET", members+"/"+boss.Member.String()+"/made", nil),
		"a viewer forgets":            s.do(viewer, "DELETE", formerMembers+"/"+boss.Member.String(), nil),
	} {
		if r.status != http.StatusNotFound && r.status != http.StatusForbidden {
			t.Errorf("%s: %d %s", name, r.status, r.body)
		}
	}
	if r := s.remove(owner, boss.Member); r.code(t) != "conflict" {
		t.Errorf("the last Owner removes themselves: %d %s", r.status, r.body)
	}
	if r := s.remove(owner, uuid.New()); r.status != http.StatusNotFound {
		t.Errorf("nobody: %d", r.status)
	}
	w.clk.Advance(6 * time.Minute)
	for name, r := range map[string]reply{"remove": s.remove(owner, vm.Member), "forget": s.do(owner, "DELETE", formerMembers+"/"+vm.Member.String(), nil)} {
		if r.code(t) != "step_up_required" {
			t.Errorf("%s without a fresh passkey: %d %s", name, r.status, r.body)
		}
	}
	if n := len(s.memberIDs(owner)); n != 2 || w.ledgerKinds(scope)[access.KindMemberRemoved] != 0 {
		t.Errorf("%d members are left", n)
	}
}

// The permission to manage members does not reach beyond the caller's own role: a member who held it and was no Owner could still not
// remove or demote an Owner, make one, or have a name forgotten. No role a member can have today is such a one, so the parts are asked
// themselves, as a viewer.
func TestManagingMembersDoesNotReachBeyondTheCallersOwnRole(t *testing.T) {
	w := newWorld(t)
	s := w.server()
	scope, owner, _ := s.owner("acme", webauthntest.New(origin, "launchway.test"))
	_, boss := s.memberMe(owner)
	_, _, _, second := s.invited(owner, "Second Owner", "owner")
	_, _, _, vm := s.invited(owner, "Sam Example", "viewer")
	_, _, _, gone := s.invited(owner, "Kim Example", "viewer")
	must(t, s.remove(owner, gone.Member), http.StatusNoContent)
	for name, ask := range map[string]func(ctx context.Context, tx tenancy.Tx) error{
		"remove an Owner": func(ctx context.Context, tx tenancy.Tx) error {
			return s.svc.RemoveMember(ctx, tx, scope, vm.Member, second.Member)
		},
		"demote an Owner": func(ctx context.Context, tx tenancy.Tx) error {
			return s.svc.MayChangeForTest(ctx, tx, scope, vm.Member, second.Member, access.RoleViewer)
		},
		"make an Owner": func(ctx context.Context, tx tenancy.Tx) error {
			return s.svc.MayChangeForTest(ctx, tx, scope, vm.Member, vm.Member, access.RoleOwner)
		},
		"forget a name": func(ctx context.Context, tx tenancy.Tx) error {
			return s.svc.ForgetFormerMember(ctx, tx, scope, vm.Member, gone.Member)
		},
	} {
		if err := wall.InOrg(asOperator(t), scope, tenancy.Options{}, ask); !errors.Is(err, access.ErrBeyondOwnRole) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if err := wall.InOrg(asOperator(t), scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		return s.svc.RemoveMember(ctx, tx, scope, gone.Member, boss.Member)
	}); !errors.Is(err, access.ErrNotFound) {
		t.Errorf("one who left removes an Owner: %v", err)
	}
}

func TestTwoOwnersWhoRemoveEachOtherLeaveOne(t *testing.T) {
	w := newWorld(t)
	s := w.server()
	scope, owner, _ := s.owner("acme", webauthntest.New(origin, "launchway.test"))
	_, one := s.memberMe(owner)
	_, _, _, two := s.invited(owner, "Second Owner", "owner")
	remove := func(by, member uuid.UUID, then func()) error {
		return wall.InOrg(asOperator(t), scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
			err := s.svc.RemoveMember(ctx, tx, scope, by, member)
			then()
			return err
		})
	}
	second := make(chan error, 1)
	watch := testlib.Watch(t, w.url)
	if err := remove(one.Member, two.Member, func() {
		go func() { second <- remove(two.Member, one.Member, func() {}) }()
		for len(second) == 0 && !watch.LockWaiting(t.Context()) {
			runtime.Gosched()
		}
	}); err != nil {
		t.Fatal(err)
	}
	if err := <-second; !errors.Is(err, access.ErrNotFound) {
		t.Errorf("the one who was removed removes the other: %v", err)
	}
	if ids := s.memberIDs(owner); !slices.Equal(ids, []uuid.UUID{one.Member}) {
		t.Errorf("left are %v", ids)
	}
}

func TestAnOwnerIsNotRemovedWhenNobodyElseCouldSignIn(t *testing.T) {
	w := newWorld(t)
	s := w.server()
	scope, owner, _ := s.owner("acme", webauthntest.New(origin, "launchway.test"))
	_, me := s.memberMe(owner)
	if _, err := s.svc.AddBareMemberForTest(asOperator(t), scope.Organization().ID(), access.RoleOwner); err != nil {
		t.Fatal(err)
	}
	if r := s.remove(owner, me.Member); r.code(t) != "conflict" || !strings.Contains(string(r.body), "sign in") {
		t.Errorf("the only Owner who can sign in leaves: %d %s", r.status, r.body)
	}
}

// readsFormerPageByPage reads the two former members a page of one at a time.
func (s *server) readsFormerPageByPage(owner *browser) {
	t := s.t
	t.Helper()
	first := read[access.FormerMemberPage](t, must(t, s.do(owner, "GET", formerMembers+"?limit=1", nil), http.StatusOK))
	if len(first.Items) != 1 || first.NextCursor == nil {
		t.Fatalf("a page of one: %+v", first)
	}
	next := read[access.FormerMemberPage](t, must(t, s.do(owner, "GET", formerMembers+"?limit=1&cursor="+*first.NextCursor, nil), http.StatusOK))
	if len(next.Items) != 1 || next.NextCursor != nil || next.Items[0].ID == first.Items[0].ID {
		t.Errorf("the next page: %+v", next)
	}
}

func TestAFormerMembersNameIsKeptAYearOrForgottenSooner(t *testing.T) {
	w := newWorld(t)
	s := w.server()
	a := webauthntest.New(origin, "launchway.test")
	scope, owner, key := s.owner("acme", a)
	_, _, _, sam := s.invited(owner, "Sam Example", "viewer")
	_, _, _, kim := s.invited(owner, "Kim Example", "viewer")
	if r := s.do(owner, "DELETE", formerMembers+"/"+sam.Member.String(), nil); r.status != http.StatusNotFound {
		t.Errorf("a member's name is forgotten: %d", r.status)
	}
	must(t, s.remove(owner, sam.Member), http.StatusNoContent)
	must(t, s.remove(owner, kim.Member), http.StatusNoContent)
	left := s.former(owner)
	if len(left) != 2 || !slices.ContainsFunc(left, func(m access.FormerMemberJSON) bool {
		return m.ID == sam.Member && m.Name == "Sam Example" && m.LeftAt.Equal(w.clk.Now())
	}) {
		t.Errorf("former members %+v", left)
	}
	s.readsFormerPageByPage(owner)

	must(t, s.do(owner, "DELETE", formerMembers+"/"+sam.Member.String(), nil), http.StatusNoContent)
	if text := string(mustJSON(t, w.entryOf(scope, access.KindFormerNameForgotten))); strings.Contains(text, "Sam") || !strings.Contains(text, sam.Member.String()) {
		t.Errorf("recorded %s", text)
	}
	w.clk.Advance(access.FormerNameKept - time.Hour)
	w.sweepMembers(scope)
	s.signInAgain(owner, a, key)
	if left = s.former(owner); len(left) != 1 || left[0].ID != kim.Member {
		t.Errorf("before the year is over: %+v", left)
	}
	w.clk.Advance(2 * time.Hour)
	w.sweepMembers(scope)
	s.signInAgain(owner, a, key)
	if left = s.former(owner); len(left) != 0 {
		t.Errorf("after the year: %+v", left)
	}
}

func TestWhatAMemberMadeStaysAndIsListed(t *testing.T) {
	w := newWorld(t)
	s := w.server()
	scope, owner, _ := s.owner("acme", webauthntest.New(origin, "launchway.test"))
	sam, a, key, me := s.invited(owner, "Sam Example", "owner")
	s.memberStepUp(sam, a, key)
	account := read[access.ServiceAccountJSON](t, must(t, s.do(sam, "POST", "/v1/organizations/acme/service-accounts", map[string]string{"name": "deployer", "kind": "service", "role": "viewer"}), http.StatusCreated))
	must(t, s.do(sam, "POST", "/v1/organizations/acme/service-accounts/"+account.ID.String()+"/tokens", map[string]any{"name": "nightly", "role": "viewer"}), http.StatusCreated)
	must(t, s.do(sam, "POST", "/v1/organizations/acme/tokens", map[string]any{"name": "their own", "role": "viewer"}), http.StatusCreated)
	must(t, s.do(sam, "POST", connections, map[string]string{"name": "Example ID", "issuer": "https://id.example.com", "client_id": "launchway", "client_secret": "a-sample-secret"}), http.StatusCreated)
	must(t, s.do(sam, "POST", "/v1/organizations/acme/station-pools", map[string]string{"name": "builders"}), http.StatusCreated)
	must(t, s.do(owner, "POST", "/v1/organizations/acme/station-pools", map[string]string{"name": "others"}), http.StatusCreated)
	at := members + "/" + me.Member.String() + "/made"
	names := func(p access.MadePage) (out []string) {
		for _, m := range p.Items {
			out = append(out, m.Kind+" "+m.Name)
		}
		slices.Sort(out)
		return out
	}
	want := []string{"identity_connection Example ID", "service_account deployer", "service_token nightly", "station_pool builders"}
	made := read[access.MadePage](t, must(t, s.do(owner, "GET", at, nil), http.StatusOK))
	if !slices.Equal(names(made), want) || made.Unrecorded {
		t.Errorf("made %+v", made)
	}
	one := read[access.MadePage](t, must(t, s.do(owner, "GET", at+"?limit=1", nil), http.StatusOK))
	if len(one.Items) != 1 || one.NextCursor == nil {
		t.Fatalf("a page of one: %+v", one)
	}
	rest := read[access.MadePage](t, must(t, s.do(owner, "GET", at+"?limit=3&cursor="+*one.NextCursor, nil), http.StatusOK))
	if both := (access.MadePage{Items: append(one.Items, rest.Items...)}); !slices.Equal(names(both), want) || rest.NextCursor != nil {
		t.Errorf("page by page %+v", both)
	}

	must(t, s.remove(owner, me.Member), http.StatusNoContent)
	made = read[access.MadePage](t, must(t, s.do(owner, "GET", at, nil), http.StatusOK))
	if !slices.Equal(names(made), want) {
		t.Errorf("after they left %+v", made)
	}
	write(t, scope, func(ctx context.Context, tx tenancy.Tx) error {
		_, err := s.svc.AddServiceAccountForTest(ctx, tx, scope, "service", "older", "viewer")
		return err
	})
	if made = read[access.MadePage](t, must(t, s.do(owner, "GET", at, nil), http.StatusOK)); !made.Unrecorded {
		t.Error("an account whose maker is not recorded is not told")
	}
}

// The Stations that joined with a code a member issued go on when that member leaves, and are listed, so that an Owner can revoke each. A
// Station or an open code whose maker was not recorded is told, and nothing of it ends by itself.
func TestTheStationsAMemberBroughtStayAndAreListed(t *testing.T) {
	w := newWorld(t)
	s := w.server()
	scope, owner, _ := s.owner("acme", webauthntest.New(origin, "launchway.test"))
	sam, a, key, me := s.invited(owner, "Sam Example", "owner")
	s.memberStepUp(sam, a, key)
	pool := read[access.Pool](t, must(t, s.do(owner, "POST", inAcme+"/station-pools", map[string]string{"name": "builders"}), http.StatusCreated))
	code := func(b *browser) string {
		t.Helper()
		return read[access.JoinCode](t, must(t, s.do(b, "POST", inAcme+"/station-pools/"+pool.ID.String()+"/join-codes", map[string]any{"labels": []string{}, "uses": 1}), http.StatusCreated)).Code
	}
	join := func(code string) uuid.UUID {
		t.Helper()
		st := newStationKey(t)
		joined := read[access.Joined](t, must(t, s.do(newBrowser("192.0.2.90"), "POST", "/v1/stations/join", map[string]any{"code": code, "public_key": stationkey.EncodeKey(st.pub), "proof": stationkey.JoinProof(st.key, code)}, access.CSRFHeader, ""), http.StatusOK))
		return joined.Station
	}
	made := func() access.MadePage {
		t.Helper()
		return read[access.MadePage](t, must(t, s.do(owner, "GET", members+"/"+me.Member.String()+"/made", nil), http.StatusOK))
	}
	theirs, gone := join(code(sam)), join(code(sam))
	join(code(owner))
	must(t, s.do(owner, "DELETE", inAcme+"/stations/"+gone.String(), nil), http.StatusNoContent)
	want := func(when string, got access.MadePage, things, codes bool) {
		t.Helper()
		if len(got.Items) != 1 || got.Items[0].ID != theirs || got.Items[0].Kind != access.MadeStation || got.Items[0].Name != "builders" || got.Unrecorded != things || got.OpenCodes != codes {
			t.Errorf("%s: %+v", when, got)
		}
	}
	want("before they leave", made(), false, false)
	must(t, s.remove(owner, me.Member), http.StatusNoContent)
	want("after they left", made(), false, false)

	var unmade access.JoinCode
	write(t, scope, func(ctx context.Context, tx tenancy.Tx) (err error) {
		unmade, err = s.svc.IssueJoinCode(entry.WithActor(ctx, entry.Actor{Kind: entry.ActorService, Ref: uuid.New(), Via: entry.ViaToken, TokenRef: uuid.New()}), tx, scope, pool.ID, nil, 1, time.Hour)
		return err
	})
	want("with an open code nobody is recorded for", made(), false, true)
	join(unmade.Code)
	want("with a Station nobody is recorded for", made(), true, false)
	must(t, s.do(owner, "DELETE", inAcme+"/stations/"+theirs.String(), nil), http.StatusNoContent)
	if left := made(); len(left.Items) != 0 {
		t.Errorf("a Station that was revoked is still listed: %+v", left)
	}
}
