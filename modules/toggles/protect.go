package toggles

import (
	"context"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/toggles/eval"
	"github.com/jk-magic-creations/launchway-kernel/modules/toggles/togglesdb"
)

// The one rule of the module for a change of a toggle itself (its states are SetState's): a making, an archiving or a removal that can
// alter what a production-like environment answers is a protected change, as a change of a state there is. It can only when the
// Organization has such an environment, which the delivery module says: one that is not archived, in a tier that is production-like, the
// notion togglesSetProtectedState goes by. Nothing records whether a toggle was ever asked for, so with one every toggle is taken to be
// asked for in it.

// ProtectedStep says whether the caller of a change may make a protected one, and why not when they may not. Records asks it only of a
// change that the rule below says is protected.
type ProtectedStep func() error

// altersMaking says whether making the toggle can alter what production answers: it serves something other than false at rest, or its
// key was removed before, so a program that asks for it may still count on what the old toggle answered. An ordinary new toggle serves
// false, and is not protected.
func altersMaking(t Toggle, keyWasRemoved bool) bool {
	v, boolean := restingState(t).Fallthrough.Value.(bool)
	return keyWasRemoved || !boolean || v
}

// altersArchiving says whether archiving the toggle can alter what production answers. An archived kill switch answers its safe value,
// which is what it answered off, and one that is on there is not archived at all (archivable). Another toggle is not found once
// archived, and the application's own default, which the server cannot know, applies.
func altersArchiving(t Toggle) bool { return t.Kind != eval.KindKill }

// protect takes the protected step of a change that could alter what production answers, when the Organization has a production-like
// environment, and says whether it did. A removal always could: it frees the key, and an archived kill switch stops answering its safe
// value.
func (r *Records) protect(ctx context.Context, u *work.Unit, could bool, step ProtectedStep) (bool, error) {
	if !could {
		return false, nil
	}
	if r.envs == nil {
		return false, ErrNoLookup
	}
	_, production, err := r.envs.Find(ctx, u, LookupProduction, u.Organization())
	if err != nil || !production {
		return false, err
	}
	return true, step()
}

// making is protect for the making of the toggle.
func (r *Records) making(ctx context.Context, u *work.Unit, t Toggle, step ProtectedStep) (bool, error) {
	removed, err := togglesdb.New(u.Tx()).KeyWasRemoved(ctx, togglesdb.KeyWasRemovedParams{OrgID: u.Organization(), ProjectID: t.Project, Key: t.Key})
	if err != nil {
		return false, err
	}
	return r.protect(ctx, u, altersMaking(t, removed), step)
}

// protectedRoute is the operation that changes a toggle's state in a production-like environment: whoever could call it may make a
// protected change.
const protectedRoute = "togglesSetProtectedState"

// stepOf is the protected step of a call. It holds the caller to what protectedRoute holds them to: no token (and so no tool and no
// delegation), the permission toggles.protect, as the server answered it for that operation (api.May), and the step-up of that
// operation (api.SteppedUp). What it answers says who can make the change and where, since a command line prints it as it is.
func stepOf(call *api.OrgCall) ProtectedStep {
	const who = "This change can alter what a production-like environment answers. A maintainer or an owner makes it (they hold toggles.protect), signed in to Launchway in a browser with a passkey used in the last five minutes"
	const where = "; no token, command or tool can. There is no page for toggles yet, so it is sent to the API from that browser session."
	return func() error {
		if call.Principal.Via == entry.ViaToken {
			return api.NewError("sign_in_required", "This operation needs a signed-in person: an API token cannot call it. "+who+where)
		}
		if !api.May(call.Call, protectedRoute) {
			return api.NewError("forbidden", who+where)
		}
		return api.SteppedUp(call.Call, protectedRoute)
	}
}
