package access_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/worktest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

// errRollBack ends a unit of a test without its changes.
var errRollBack = errors.New("roll back")

// askWithin asks, inside a unit of work of the scope, whether the principal holds the permission in the Organization of the question, as the
// kit of a module does. before, when given, runs in the unit first. The unit is rolled back.
func (tw *tokenWorld) askWithin(t *testing.T, scope tenancy.Scope, p api.Principal, permission string, before func(ctx context.Context, u *work.Unit) error) error {
	t.Helper()
	units := worktest.Units{Module: "git", Recorder: tw.w.rec, Checker: wall.Checker(t, tw.w.cell)}
	var answer error
	err := units.Do(asMemberOf(t), scope, false, func(ctx context.Context, u *work.Unit) error {
		if before != nil {
			if err := before(ctx, u); err != nil {
				return err
			}
		}
		answer = tw.a.svc.AuthorizeIn(ctx, u, api.AuthzRequest{Principal: p, OperationID: "module/git", Method: "UNIT", Permission: permission, Safety: "read", Organization: tw.scope.Organization()})
		return errRollBack
	})
	if err != nil && !errors.Is(err, errRollBack) {
		t.Fatalf("the unit: %v", err)
	}
	return answer
}

func (tw *tokenWorld) memberPrincipal(member uuid.UUID, via string, ref uuid.UUID) api.Principal {
	return api.Principal{ID: member, Kind: entry.ActorPerson, Via: via, TokenRef: ref, Organization: tw.org.String()}
}

// secondOwner makes another Owner of the Organization, with a person behind them, so that they can be removed.
func (tw *tokenWorld) secondOwner(t *testing.T) uuid.UUID {
	t.Helper()
	if _, err := tw.a.svc.AddMemberForTest(asOperator(t), tw.org, "owner"); err != nil {
		t.Fatal(err)
	}
	var second uuid.UUID
	if err := wall.InOrg(asMemberOf(t), tw.scope, tenancy.Options{ReadOnly: true}, func(ctx context.Context, tx tenancy.Tx) error {
		all, err := tw.a.svc.ListMembers(ctx, tx, tw.scope, uuid.Nil, 10)
		for _, m := range all {
			if m.ID != tw.member.ID {
				second = m.ID
			}
		}
		return err
	}); err != nil || second == uuid.Nil {
		t.Fatalf("the second Owner: %v %v", second, err)
	}
	return second
}

// A question asked inside a unit of work is answered in the unit's transaction, though the memory of the server is not trusted (no feed was
// read here): for a session, a member's token and a service account's token, yes and no as the roles say, and no for a unit of another
// Organization, for a principal of another one, and for the credentials that hold no permission of an Organization.
func TestAQuestionInsideAUnitIsAnsweredInTheUnit(t *testing.T) {
	tw := newTokenWorld(t, "acme")
	other := tw.a.org("beta")
	member, service := tw.mint(t, tw.a, tw.member, "owner", access.PersonalLife), tw.mint(t, tw.a, tw.service, "developer", access.ServiceLife)
	narrow := tw.mint(t, tw.a, tw.member, "viewer", access.PersonalLife)
	session := tw.memberPrincipal(tw.member.ID, entry.ViaSession, uuid.New())
	owner := tw.memberPrincipal(tw.member.ID, entry.ViaToken, member.ID)
	machine := api.Principal{ID: tw.service.ID, Kind: entry.ActorService, Via: entry.ViaToken, TokenRef: service.ID, Organization: tw.org.String()}
	elsewhere := owner
	elsewhere.Organization = other.Organization().ID().String()
	for name, c := range map[string]struct {
		who        api.Principal
		permission string
		in         tenancy.Scope
		want       error
	}{
		"an Owner's session":                   {session, "member.manage", tw.scope, nil},
		"an Owner's token":                     {owner, "member.manage", tw.scope, nil},
		"an Owner's token made for less":       {tw.memberPrincipal(tw.member.ID, entry.ViaToken, narrow.ID), "member.manage", tw.scope, api.ErrDenied},
		"a service account's token":            {machine, "member.read", tw.scope, nil},
		"a service account that holds less":    {machine, "member.manage", tw.scope, api.ErrDenied},
		"a token nobody made":                  {tw.memberPrincipal(tw.member.ID, entry.ViaToken, uuid.New()), "member.read", tw.scope, api.ErrDenied},
		"a member who is none":                 {tw.memberPrincipal(uuid.New(), entry.ViaSession, uuid.New()), "member.read", tw.scope, api.ErrDenied},
		"no permission":                        {session, "", tw.scope, api.ErrDenied},
		"a unit of another Organization":       {session, "member.read", other, api.ErrDenied},
		"a token, in a unit of another":        {owner, "member.read", other, api.ErrDenied},
		"a principal of another Organization":  {elsewhere, "member.read", tw.scope, api.ErrDenied},
		"the token of a principal without one": {tw.memberPrincipal(tw.member.ID, entry.ViaToken, uuid.Nil), "member.read", tw.scope, api.ErrDenied},
		"a deploy key":                         {api.Principal{ID: service.ID, Kind: entry.ActorDeployKey, Via: entry.ViaToken, TokenRef: service.ID, Organization: tw.org.String()}, "git.read", tw.scope, api.ErrDenied},
		"an item":                              {api.Principal{ID: service.ID, Kind: entry.ActorItem, Via: entry.ViaToken, TokenRef: service.ID, Organization: tw.org.String()}, "git.read", tw.scope, api.ErrDenied},
	} {
		if err := tw.askWithin(t, c.in, c.who, c.permission, nil); !errors.Is(err, c.want) {
			t.Errorf("%s asks for %q: %v, want %v", name, c.permission, err, c.want)
		}
	}
}

// Inside a unit as outside it: a token that was revoked or has expired, an account that was disabled, a member whose role was lowered and one
// who was removed are refused, by a server whose memory is not trusted and by one whose memory still holds what they were.
func TestAQuestionInsideAUnitRefusesWhatHasEnded(t *testing.T) {
	for name, trusted := range map[string]bool{"with no memory": false, "with a memory": true} {
		t.Run(name, func(t *testing.T) {
			tw := newTokenWorld(t, "acme")
			if trusted {
				tw.a.run()
				tw.w.tick(tw.a)
			}
			second := tw.secondOwner(t)
			revoked, brief := tw.mint(t, tw.a, tw.member, "owner", access.PersonalLife), tw.mint(t, tw.a, tw.member, "owner", 48*time.Hour)
			service := tw.mint(t, tw.a, tw.service, "developer", access.ServiceLife)
			session := tw.memberPrincipal(second, entry.ViaSession, uuid.New())
			ofRevoked, ofBrief := tw.memberPrincipal(tw.member.ID, entry.ViaToken, revoked.ID), tw.memberPrincipal(tw.member.ID, entry.ViaToken, brief.ID)
			machine := api.Principal{ID: tw.service.ID, Kind: entry.ActorService, Via: entry.ViaToken, TokenRef: service.ID, Organization: tw.org.String()}
			wants := func(what string, p api.Principal, permission string, want error) {
				t.Helper()
				if err := tw.askWithin(t, tw.scope, p, permission, nil); !errors.Is(err, want) {
					t.Errorf("%s, %s: %v, want %v", what, permission, err, want)
				}
			}
			for what, p := range map[string]api.Principal{"the session": session, "the token": ofRevoked, "the brief token": ofBrief, "the account": machine} {
				if err := tw.a.svc.Authorize(t.Context(), api.AuthzRequest{Principal: p, Permission: "member.read", Organization: tw.scope.Organization()}); err != nil {
					t.Fatalf("%s, asked with no unit: %v", what, err)
				}
				wants(what+" while it stands", p, "member.read", nil)
			}
			// Each change is made in the database only, or on this server and not yet in its memory: no feed is read in between.
			if err := tw.a.svc.RevokeTokenUnfedForTest(t.Context(), tw.org, revoked.ID); err != nil {
				t.Fatal(err)
			}
			wants("a revoked token", ofRevoked, "member.read", api.ErrDenied)
			write(t, tw.scope, func(ctx context.Context, tx tenancy.Tx) error {
				if err := tw.a.svc.DisableServiceAccountWithoutItsTokensForTest(ctx, tx, tw.scope, tw.service.ID); err != nil {
					return err
				}
				_, err := tw.a.svc.ChangeRole(ctx, tx, tw.scope, second, access.RoleViewer)
				return err
			})
			wants("a disabled account", machine, "member.read", api.ErrDenied)
			wants("a lowered role", session, "member.manage", api.ErrDenied)
			wants("a lowered role", session, "member.read", nil)
			write(t, tw.scope, func(ctx context.Context, tx tenancy.Tx) error {
				return tw.a.svc.RemoveMember(ctx, tx, tw.scope, tw.member.ID, second)
			})
			wants("a removed member", session, "member.read", api.ErrDenied)
			tw.w.clk.Advance(48 * time.Hour)
			wants("an expired token", ofBrief, "member.read", api.ErrDenied)
		})
	}
}

// A token this server is ending is refused inside a unit at once, before the change that ends it is committed, as it is outside.
func TestAQuestionInsideAUnitRefusesATokenThisServerIsEnding(t *testing.T) {
	tw := newTokenWorld(t, "acme")
	m := tw.mint(t, tw.a, tw.member, "owner", access.PersonalLife)
	p := tw.memberPrincipal(tw.member.ID, entry.ViaToken, m.ID)
	if err := tw.askWithin(t, tw.scope, p, "member.read", nil); err != nil {
		t.Fatalf("while it stands: %v", err)
	}
	err := wall.InOrg(asMemberOf(t), tw.scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		if err := tw.a.svc.RevokeToken(ctx, tx, tw.scope, m.ID, access.RevokedByMaker); err != nil {
			return err
		}
		return errRollBack
	})
	if !errors.Is(err, errRollBack) {
		t.Fatal(err)
	}
	if err := tw.askWithin(t, tw.scope, p, "member.read", nil); !errors.Is(err, api.ErrDenied) {
		t.Errorf("a token this server began to end: %v", err)
	}
}

// What a unit reads of a role it changed itself is not kept: when the unit is rolled back, the next question is answered with the role as it is.
func TestAQuestionInsideAUnitLeavesNothingInTheMemory(t *testing.T) {
	tw := newTokenWorld(t, "acme")
	tw.a.run()
	tw.w.tick(tw.a)
	second, err := tw.a.svc.AddBareMemberForTest(asOperator(t), tw.org, "viewer")
	if err != nil {
		t.Fatal(err)
	}
	p := tw.memberPrincipal(second, entry.ViaSession, uuid.New())
	raise := func(ctx context.Context, u *work.Unit) error {
		_, err := tw.a.svc.ChangeRole(ctx, u.Tx(), tw.scope, second, access.RoleOwner)
		return err
	}
	if err := tw.askWithin(t, tw.scope, p, "member.manage", raise); err != nil {
		t.Fatalf("in the unit that raised the role: %v", err)
	}
	if err := tw.a.svc.Authorize(t.Context(), api.AuthzRequest{Principal: p, Permission: "member.manage", Organization: tw.scope.Organization()}); !errors.Is(err, api.ErrDenied) {
		t.Errorf("after the unit was rolled back: %v", err)
	}
}

// A unit that is none, was never begun or has ended answers nothing: the question is an error, not a no and not a yes.
func TestAQuestionInsideNoUnitOrOneThatHasEndedIsAnError(t *testing.T) {
	tw := newTokenWorld(t, "acme")
	req := api.AuthzRequest{Principal: tw.memberPrincipal(tw.member.ID, entry.ViaSession, uuid.New()), OperationID: "module/git", Method: "UNIT", Permission: "member.read", Safety: "read", Organization: tw.scope.Organization()}
	fails := func(what string, err error) {
		t.Helper()
		if err == nil || errors.Is(err, api.ErrDenied) {
			t.Errorf("%s: %v, want an error that is no refusal", what, err)
		}
	}
	fails("no unit", tw.a.svc.AuthorizeIn(t.Context(), nil, req))
	fails("the zero unit", tw.a.svc.AuthorizeIn(t.Context(), &work.Unit{}, req))
	units := worktest.Units{Module: "git", Recorder: tw.w.rec, Checker: wall.Checker(t, tw.w.cell)}
	var ended *work.Unit
	if err := units.Do(asMemberOf(t), tw.scope, true, func(ctx context.Context, u *work.Unit) error {
		ended = u
		if err := tw.a.svc.AuthorizeIn(ctx, u, req); err != nil {
			t.Errorf("a unit that only reads, on the database itself: %v", err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	fails("a unit that has ended", tw.a.svc.AuthorizeIn(t.Context(), ended, req))
}

// On a copy that follows the database, and where the database does not say what it is, a question inside a unit that only reads fails: what
// has ended may still stand there.
func TestAQuestionOnACopyOfTheDatabaseIsAnError(t *testing.T) {
	silent := errors.New("no answer")
	if err := access.NotACopyForTest(true, nil); err == nil || errors.Is(err, api.ErrDenied) {
		t.Errorf("a copy: %v, want an error that is no refusal", err)
	}
	if err := access.NotACopyForTest(false, silent); !errors.Is(err, silent) {
		t.Errorf("a database that does not say: %v", err)
	}
	if err := access.NotACopyForTest(false, nil); err != nil {
		t.Errorf("the database itself: %v", err)
	}
}
