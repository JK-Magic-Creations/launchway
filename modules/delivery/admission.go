package delivery

import (
	"time"

	"github.com/google/uuid"
)

// The change settings of an environment: none makes no change record, record makes one and does not wait, required makes one and
// waits for the Clearance its risk asks for.
const (
	ModeNone     = "none"
	ModeRecord   = "record"
	ModeRequired = "required"
)

// The settings of the approval policy that an environment may leave to the Organization.
const (
	Inherit = "inherit"
	Allow   = "allow"
	Deny    = "deny"
	// RequireApproval is the setting of an emergency rollback that waits for a reviewer.
	RequireApproval = "require_approval"
)

// Purposes of a check of whether a launch may go to an environment.
const (
	PurposeLaunch   = "launch"
	PurposeRollback = "rollback"
)

// Effective is what applies to an environment once the defaults of its tier are filled in.
type Effective struct {
	// ProductionLike is the meaning of the environment's tier: what the rules that guard production key on.
	ProductionLike bool
	// ChangeMode is none, record or required: the environment's own, else the Organization's default (record until it says required) in a
	// production-like tier, and none below it. Record makes a change record and nothing waits for a person.
	ChangeMode string
	// ChangeInherited says the mode follows the tier.
	ChangeInherited bool
	// Protected says approvals apply: the environment's own, else whether its tier is production-like.
	Protected bool
	// ProtectedInherited says it follows the tier.
	ProtectedInherited bool
}

// EffectiveOf fills in the defaults of an environment from the meaning of its tier and the Organization's default change setting (record
// or required; an empty one is record). What "inherit" and "tier" resolve to is always read here: the environment's own setting, else the
// tier's, else the Organization's.
//
// Seam: a compliance scope that forces required (a payment-data scope on a Project, say) is read here too when the completeness slice
// brings it: it raises ChangeMode to required for the environments it covers, and nothing may lower it. No scope exists yet, so nothing
// is read.
func EffectiveOf(e Environment, productionLike bool, orgChange string) Effective {
	out := Effective{ProductionLike: productionLike, ChangeInherited: e.ChangeMode == "", ProtectedInherited: e.Protected == nil}
	switch {
	case e.ChangeMode != "":
		out.ChangeMode = e.ChangeMode
	case productionLike && orgChange == ModeRequired:
		out.ChangeMode = ModeRequired
	case productionLike:
		out.ChangeMode = ModeRecord
	default:
		out.ChangeMode = ModeNone
	}
	if e.Protected != nil {
		out.Protected = *e.Protected
	} else {
		out.Protected = productionLike
	}
	return out
}

// The states of an Admission.
const (
	StateOpen    = "open"    // the launch may go now
	StateWaiting = "waiting" // the window is closed: it goes when the window opens
	StateRefused = "refused" // it does not go: the environment is archived, in a freeze, or its window is closed and refuses
)

// The reasons of an Admission that is not open.
const (
	ReasonArchived      = "archived"
	ReasonFrozen        = "frozen"
	ReasonWindowClosed  = "window_closed"
	ReasonWindowNeverOn = "window_never_opens"
)

// Admission says whether a launch to an environment may go at a time, and if not, why and until when.
type Admission struct {
	State  string
	Reason string
	// Detail says it in a sentence.
	Detail string
	// NextOpen is when a waiting launch may go; the zero time when it never does or the state is not waiting.
	NextOpen time.Time
	// Freeze is the freeze that holds the launch, when the reason is frozen.
	Freeze *Freeze
	// Exempt says the purpose is not held by the window or by a freeze: a rollback always goes.
	Exempt bool
}

// Admit decides whether a launch to the environment may go at the time, given the freezes in force then. A rollback is never held by
// a freeze or by a window, so that a bad change can always be taken back; an archived environment holds nothing. A freeze refuses a
// launch; a closed window makes it wait or refuses it, as the window says. A window that cannot be read refuses: the check fails
// closed.
func Admit(e Environment, freezes []Freeze, at time.Time, purpose string) Admission {
	if e.Archived {
		return Admission{State: StateRefused, Reason: ReasonArchived, Detail: "the environment is archived"}
	}
	if purpose == PurposeRollback {
		return Admission{State: StateOpen, Exempt: true, Detail: "a rollback is not held by a window or a freeze"}
	}
	if e.WindowUnreadable {
		return Admission{State: StateRefused, Reason: ReasonWindowClosed, Detail: "the stored window cannot be read, so launches are refused"}
	}
	for i := range freezes {
		f := freezes[i]
		if f.LiftedAt == nil && f.EnvironmentDeletedAt == nil && !at.Before(f.StartsAt) && at.Before(f.EndsAt) {
			return Admission{State: StateRefused, Reason: ReasonFrozen, Freeze: &f, Detail: "launches are frozen until " + f.EndsAt.UTC().Format(time.RFC3339) + ": " + f.Reason}
		}
	}
	c, err := e.Window.compile()
	if err != nil {
		return Admission{State: StateRefused, Reason: ReasonWindowClosed, Detail: "the window cannot be read, so launches are refused"}
	}
	if c.open(at) {
		return Admission{State: StateOpen, Detail: "the environment is open"}
	}
	if c.refuse {
		return Admission{State: StateRefused, Reason: ReasonWindowClosed, Detail: "launches are refused outside the window: " + e.Window.Describe()}
	}
	next := c.nextOpen(at)
	if next.IsZero() {
		return Admission{State: StateRefused, Reason: ReasonWindowNeverOn, Detail: "the window does not open in the next eight days"}
	}
	return Admission{State: StateWaiting, Reason: ReasonWindowClosed, NextOpen: next, Detail: "the window opens at " + next.UTC().Format(time.RFC3339)}
}

// Freeze is a period when no launch is allowed.
type Freeze struct {
	ID uuid.UUID
	// EnvironmentID is the environment frozen; the nil id freezes every environment of the Organization.
	EnvironmentID uuid.UUID
	// Environment is the name the environment had when the freeze was set, kept after the environment is removed; empty for every environment.
	Environment string
	Reason      string
	StartsAt    time.Time
	EndsAt      time.Time
	// LiftedAt is when the freeze was lifted before its end; nil if it was not.
	LiftedAt *time.Time
	// EnvironmentDeletedAt is when the environment was removed for good; the freeze holds nothing from then on and stays as history.
	EnvironmentDeletedAt *time.Time
	CreatedAt            time.Time
}
