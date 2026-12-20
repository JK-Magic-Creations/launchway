package delivery

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/delivery/deliverydb"
)

// The values of the protection settings that follow the tier.
const (
	FollowTier = "tier"
	Protected  = "protected"
	Open       = "open"
)

// ProtectionChange is a change of the protection settings of an environment: each field that is not nil is the new value.
// ChangeMode is none, record, required or "tier" (follow the tier). Protection is "protected", "open" or "tier". A Window that is a
// pointer to a nil Window removes the window.
type ProtectionChange struct {
	Tier              *string
	ChangeMode        *string
	Protection        *string
	MinApprovals      *int
	SelfApproval      *string
	EmergencyRollback *string
	Window            **Window
}

// Protect changes the protection settings of an environment, made against version, and records each field changed with what it was
// and what it became, and whether the change weakens a protection (a looser tier or change setting, no longer protected, fewer
// approvals, self-approval allowed, an emergency rollback with no approval, a window removed or loosened).
func (r *Records) Protect(ctx context.Context, u *work.Unit, id uuid.UUID, version int64, c ProtectionChange) (Environment, error) {
	q, org := deliverydb.New(u.Tx()), u.Organization()
	row, err := lock(ctx, q, org, id, version)
	if err != nil {
		return Environment{}, err
	}
	cur := fromRow(row)
	meaning := func(key string) (bool, error) {
		pl, ok, merr := tierMeaning(ctx, q, org, key)
		if merr == nil && !ok {
			return false, refuse(ErrInvalid, fmt.Sprintf("there is no tier %q: define it, or use dev, test, staging or production", key))
		}
		return pl, merr
	}
	next, changes, err := applyProtection(cur, c, meaning)
	if err != nil || len(changes) == 0 {
		return cur, err
	}
	if err = validSettings(next.ChangeMode, next.MinApprovals, next.SelfApproval, next.EmergencyRollback); err != nil {
		return Environment{}, err
	}
	if err = next.Window.Check(); err != nil {
		return Environment{}, err
	}
	saved, err := save(ctx, q, org, version, next)
	if err != nil {
		return Environment{}, err
	}
	for _, ch := range changes {
		if err = u.Record(ctx, entry.Entry{Kind: KindProtectionChanged, Target: targetOf(TargetEnvironment, id), Facts: map[string]any{
			"field": ch.field, "from": ch.from, "to": ch.to, "weaker": ch.weaker,
		}}); err != nil {
			return Environment{}, err
		}
	}
	return saved, r.notify(ctx, u, saved.Name, "changed")
}

type fieldChange struct {
	field, from, to string
	weaker          bool
}

// applyProtection checks a change against an environment and returns the environment as it would be and the changes it makes.
// meaning says whether a tier is production-like, and fails for a tier that does not exist. Whether a change of the change setting or
// of protection weakens what applies is read from the settings that apply before and after, so that leaving the tier to follow, or
// moving to a tier that is not production-like, is told apart from a change that keeps what applies.
func applyProtection(e Environment, c ProtectionChange, meaning func(string) (bool, error)) (Environment, []fieldChange, error) {
	before := e
	var out []fieldChange
	add := func(field, from, to string, weaker bool) {
		if from != to {
			out = append(out, fieldChange{field, from, to, weaker})
		}
	}
	if c.Tier != nil && *c.Tier != e.Tier {
		if err := validTierKey(*c.Tier); err != nil {
			return e, nil, err
		}
		was, err := meaning(e.Tier)
		if err != nil {
			return e, nil, err
		}
		now, err := meaning(*c.Tier)
		if err != nil {
			return e, nil, err
		}
		add("tier", e.Tier, *c.Tier, was && !now)
		e.Tier = *c.Tier
	}
	if c.ChangeMode != nil {
		mode := *c.ChangeMode
		if mode == FollowTier {
			mode = ""
		}
		add("change", orTier(e.ChangeMode), orTier(mode), false)
		e.ChangeMode = mode
	}
	if c.Protection != nil {
		p, err := protectionOf(*c.Protection)
		if err != nil {
			return e, nil, err
		}
		add("protection", protectionText(e.Protected), protectionText(p), false)
		e.Protected = p
	}
	if c.MinApprovals != nil {
		add("approvals", strconv.Itoa(e.MinApprovals), strconv.Itoa(*c.MinApprovals), *c.MinApprovals < e.MinApprovals)
		e.MinApprovals = *c.MinApprovals
	}
	if c.SelfApproval != nil {
		add("self_approval", e.SelfApproval, *c.SelfApproval, *c.SelfApproval == Allow && e.SelfApproval != Allow)
		e.SelfApproval = *c.SelfApproval
	}
	if c.EmergencyRollback != nil {
		add("emergency_rollback", e.EmergencyRollback, *c.EmergencyRollback, *c.EmergencyRollback == Allow && e.EmergencyRollback != Allow)
		e.EmergencyRollback = *c.EmergencyRollback
	}
	if c.Window != nil {
		was, now := windowText(e.Window), windowText(*c.Window)
		add("window", was, now, *c.Window == nil || (e.Window != nil && now != was))
		e.Window = *c.Window
	}
	out, err := weakenedSettings(before, e, out, meaning)
	return e, out, err
}

// weakenedSettings marks the changes of the change setting and of protection that lower what applies to the environment.
func weakenedSettings(before, after Environment, changes []fieldChange, meaning func(string) (bool, error)) ([]fieldChange, error) {
	was, err := meaning(before.Tier)
	if err != nil {
		return nil, err
	}
	now, err := meaning(after.Tier)
	if err != nil {
		return nil, err
	}
	old, next := EffectiveOf(before, was), EffectiveOf(after, now)
	for i := range changes {
		switch changes[i].field {
		case "change":
			changes[i].weaker = modeRank(next.ChangeMode) < modeRank(old.ChangeMode)
		case "protection":
			changes[i].weaker = old.Protected && !next.Protected
		}
	}
	return changes, nil
}

func orTier(s string) string {
	if s == "" {
		return FollowTier
	}
	return s
}

// modeRank orders the change settings from the loosest to the strictest.
func modeRank(m string) int {
	switch m {
	case ModeRecord:
		return 1
	case ModeRequired:
		return 2
	}
	return 0
}

func protectionOf(s string) (*bool, error) {
	switch s {
	case FollowTier:
		return nil, nil
	case Protected:
		t := true
		return &t, nil
	case Open:
		f := false
		return &f, nil
	}
	return nil, refuse(ErrInvalid, `protection is "protected", "open" or "tier"`)
}

func protectionText(p *bool) string {
	switch {
	case p == nil:
		return FollowTier
	case *p:
		return Protected
	}
	return Open
}

func windowText(w *Window) string {
	if w == nil {
		return "none"
	}
	b, err := json.Marshal(w)
	if err != nil || len(b) > 80 {
		return "set"
	}
	return string(b)
}
