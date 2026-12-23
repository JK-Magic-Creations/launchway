package toggles

import (
	"context"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/toggles/eval"
	"github.com/jk-magic-creations/launchway-kernel/modules/toggles/togglesdb"
)

// The one rule of the module for a change of a toggle itself (its states are SetState's): a making, an archiving or a removal that can
// alter what a production-like environment answers is a protected change, as a change of a state there is. The module cannot ask which
// environments there are, and nothing records whether a toggle was ever asked for, so every Organization is taken to have a
// production-like environment and every toggle to be asked for in it.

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

// making takes the protected step of making the toggle when it needs one, and says whether it did.
func making(ctx context.Context, u *work.Unit, t Toggle, step ProtectedStep) (bool, error) {
	removed, err := togglesdb.New(u.Tx()).KeyWasRemoved(ctx, togglesdb.KeyWasRemovedParams{OrgID: u.Organization(), ProjectID: t.Project, Key: t.Key})
	if err != nil {
		return false, err
	}
	protected := altersMaking(t, removed)
	return protected, protectedStep(protected, step)
}

// altersArchiving says whether archiving the toggle can alter what production answers. An archived kill switch answers its safe value,
// which is what it answered off, and one that is on there is not archived at all (archivable). Another toggle is not found once
// archived, and the application's own default, which the server cannot know, applies.
func altersArchiving(t Toggle) bool { return t.Kind != eval.KindKill }

// protectedStep takes the step only for a protected change. A removal is always one (it frees the key, and an archived kill switch stops
// answering its safe value), so Records.Remove takes the step without asking.
func protectedStep(protected bool, step ProtectedStep) error {
	if !protected {
		return nil
	}
	return step()
}

// protectedRoute is the operation that changes a toggle's state in a production-like environment: whoever could call it may make a
// protected change.
const protectedRoute = "togglesSetProtectedState"

// protectedWithin is how old the passkey of a protected change may be, the step-up of protectedRoute in the contract.
const protectedWithin = 5 * time.Minute

// stepOf is the protected step of a call. It holds the caller to what protectedRoute holds them to: no token (and so no tool and no
// delegation), the permission toggles.protect, as the server answered it for that operation (api.May), and a passkey just used.
func stepOf(call *api.OrgCall) ProtectedStep {
	return func() error {
		if call.Principal.Via == entry.ViaToken {
			return api.NewError("sign_in_required", "This operation needs a signed-in person: an API token cannot call it. This change can alter what a production-like environment answers, so a person makes it, with toggles.protect and a passkey.")
		}
		if !api.May(call.Call, protectedRoute) {
			return api.NewError("forbidden", "This change can alter what a production-like environment answers: it needs toggles.protect.")
		}
		return api.FreshPasskey(call.Call, protectedWithin)
	}
}
