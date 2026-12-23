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

// Purpose is why a launch is checked: a launch, or a rollback, which a window and a freeze never hold. It cannot be made from a string:
// only the module builds one, from the facts of the run it is launching (PurposeOfRun), so that no surface can pass a purpose a caller
// chose. The zero value is a launch, the stricter purpose. The read that previews an admission builds its own from the caller's word,
// inside the module, and labels the answer a preview.
type Purpose struct{ rollback bool }

const (
	purposeLaunch   = "launch"
	purposeRollback = "rollback"
)

// RunFacts are the facts of a run that decide its purpose, read by the module's own launch path from what the run holds, never from
// what a caller said.
type RunFacts struct {
	// EarlierRelease says the target is a release that was deployed to this environment before.
	EarlierRelease bool
}

// LaunchPurpose is the purpose of an ordinary launch.
func LaunchPurpose() Purpose { return Purpose{} }

// PurposeOfRun is the purpose of a run with the facts: a rollback when it takes the environment back to a release it had.
func PurposeOfRun(f RunFacts) Purpose { return Purpose{rollback: f.EarlierRelease} }

// previewPurpose reads the purpose a caller of the preview asked about.
func previewPurpose(word string) (Purpose, bool) {
	switch word {
	case "", purposeLaunch:
		return Purpose{}, true
	case purposeRollback:
		return Purpose{rollback: true}, true
	}
	return Purpose{}, false
}

// String is the word of the purpose in an answer.
func (p Purpose) String() string {
	if p.rollback {
		return purposeRollback
	}
	return purposeLaunch
}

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
	// SelfApproval is allow or deny: the environment's own, else what inherit resolves to (see EffectiveOf).
	SelfApproval string
	// EmergencyRollback is allow or require_approval, resolved the same way.
	EmergencyRollback string
}

// resolve is what a self-approval or emergency rollback setting comes to: its own value, else (inherit) the Organization's default in a
// production-like tier, and allow below it, where nothing is guarded.
func resolve(own string, productionLike bool, org, open string) string {
	switch {
	case own != "" && own != Inherit:
		return own
	case productionLike:
		return org
	}
	return open
}

// EffectiveOf fills in the defaults of an environment from the meaning of its tier and the Organization's defaults (change setting record
// or required, self-approval deny or allow, emergency rollback require_approval or allow; an empty one is the built-in one, which is
// record, deny and allow). What "inherit" and "tier" resolve to is always read here: the environment's own setting, else the
// tier's, else the Organization's.
//
// Seam: a compliance scope that forces required (a payment-data scope on a Project, say) is read here too when the completeness slice
// brings it: it raises ChangeMode to required for the environments it covers, and nothing may lower it. No scope exists yet, so nothing
// is read.
func EffectiveOf(e Environment, productionLike bool, org Defaults) Effective {
	org = org.filled()
	out := Effective{ProductionLike: productionLike, ChangeInherited: e.ChangeMode == "", ProtectedInherited: e.Protected == nil}
	switch {
	case e.ChangeMode != "":
		out.ChangeMode = e.ChangeMode
	case productionLike && org.ChangeMode == ModeRequired:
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
	out.SelfApproval = resolve(e.SelfApproval, productionLike, org.SelfApproval, Allow)
	out.EmergencyRollback = resolve(e.EmergencyRollback, productionLike, org.EmergencyRollback, Allow)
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
func Admit(e Environment, freezes []Freeze, at time.Time, purpose Purpose) Admission {
	if e.Archived {
		return Admission{State: StateRefused, Reason: ReasonArchived, Detail: "the environment is archived"}
	}
	if purpose.rollback {
		return Admission{State: StateOpen, Exempt: true, Detail: "a rollback is not held by a window or a freeze"}
	}
	if e.WindowUnreadable {
		return Admission{State: StateRefused, Reason: ReasonWindowClosed, Detail: "the stored window cannot be read, so the check refuses"}
	}
	for i := range freezes {
		f := freezes[i]
		if f.LiftedAt == nil && f.EnvironmentDeletedAt == nil && !at.Before(f.StartsAt) && at.Before(f.EndsAt) {
			return Admission{State: StateRefused, Reason: ReasonFrozen, Freeze: &f, Detail: "a freeze covers this time, until " + f.EndsAt.UTC().Format(time.RFC3339) + ": " + f.Reason}
		}
	}
	c, err := e.Window.compile()
	if err != nil {
		return Admission{State: StateRefused, Reason: ReasonWindowClosed, Detail: "the window cannot be read, so the check refuses"}
	}
	if c.open(at) {
		return Admission{State: StateOpen, Detail: "the environment is open"}
	}
	if c.refuse {
		return Admission{State: StateRefused, Reason: ReasonWindowClosed, Detail: "the time is outside the window, which says to refuse: " + e.Window.Describe()}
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
