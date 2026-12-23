package access_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/worktest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

// What a member holds is asked in the unit, whoever acts in it: it follows their role and their removal at once, and is no for an account
// that is no person of the Organization, a member of another one and an id nobody has.
func TestWhatAnotherMemberHoldsFollowsTheirRole(t *testing.T) {
	tw := newTokenWorld(t, "acme")
	other := tw.a.org("beta")
	second := tw.secondOwner(t)
	units := worktest.Units{Module: "git", Recorder: tw.w.rec, Checker: wall.Checker(t, tw.w.cell)}
	holds := func(scope tenancy.Scope, member uuid.UUID, permission string) bool {
		t.Helper()
		var held bool
		err := units.Do(asMemberOf(t), scope, false, func(ctx context.Context, u *work.Unit) (err error) {
			if held, err = tw.a.svc.MemberHolds(ctx, u, member, permission); err != nil {
				return err
			}
			return errRollBack
		})
		if !errors.Is(err, errRollBack) {
			t.Fatal(err)
		}
		return held
	}
	if !holds(tw.scope, second, "member.manage") || holds(tw.scope, second, "") {
		t.Error("an Owner: what they hold is not what their role says")
	}
	if holds(other, second, "member.read") || holds(tw.scope, uuid.New(), "member.read") || holds(tw.scope, tw.service.ID, "member.read") {
		t.Error("somebody who is no member holds a permission")
	}
	write(t, tw.scope, func(ctx context.Context, tx tenancy.Tx) error {
		_, err := tw.a.svc.ChangeRole(ctx, tx, tw.scope, second, access.RoleViewer)
		return err
	})
	if holds(tw.scope, second, "member.manage") || !holds(tw.scope, second, "member.read") {
		t.Error("a lowered role is not what is answered")
	}
	write(t, tw.scope, func(ctx context.Context, tx tenancy.Tx) error {
		return tw.a.svc.RemoveMember(ctx, tx, tw.scope, tw.member.ID, second)
	})
	if holds(tw.scope, second, "member.read") {
		t.Error("a removed member holds a permission")
	}
}
