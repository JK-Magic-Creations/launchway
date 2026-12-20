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
	FollowStage = "tier"
	Protected   = "protected"
	Open        = "open"
)

// ProtectionChange is a change of the protection settings of an environment: each field that is not nil is the new value.
// ChangeMode is none, record, required or "tier" (follow the tier). Protection is "protected", "open" or "tier". A Window that is a
// pointer to a nil Window removes the window.
type ProtectionChange struct {
	Stage             *string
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
		pl, ok, merr := stageMeaning(ctx, q, org, key)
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

// protector applies a ProtectionChange to an environment field by field and keeps the changes it makes.
type protector struct {
	e   Environment
	out []fieldChange
}

func (p *protector) add(field, from, to string, weaker bool) {
	if from != to {
		p.out = append(p.out, fieldChange{field, from, to, weaker})
	}
}

// applyProtection checks a change against an environment and returns the environment as it would be and the changes it makes.
// meaning says whether a tier is production-like, and fails for a tier that does not exist. Whether a change of the change setting or
// of protection weakens what applies is read from the settings that apply before and after, so that leaving the tier to follow, or
// moving to a tier that is not production-like, is told apart from a change that keeps what applies.
func applyProtection(e Environment, c ProtectionChange, meaning func(string) (bool, error)) (Environment, []fieldChange, error) {
	p := &protector{e: e}
	for _, err := range []error{p.stage(c.Stage, meaning), p.changeMode(c.ChangeMode), p.protection(c.Protection)} {
		if err != nil {
			return e, nil, err
		}
	}
	p.approvals(c.MinApprovals)
	p.selfApproval(c.SelfApproval)
	p.emergencyRollback(c.EmergencyRollback)
	p.window(c.Window)
	out, err := weakenedSettings(e, p.e, p.out, meaning)
	return p.e, out, err
}

func (p *protector) stage(key *string, meaning func(string) (bool, error)) error {
	if key == nil || *key == p.e.Stage {
		return nil
	}
	if err := validStageKey(*key); err != nil {
		return err
	}
	was, err := meaning(p.e.Stage)
	if err != nil {
		return err
	}
	now, err := meaning(*key)
	if err != nil {
		return err
	}
	p.add("tier", p.e.Stage, *key, was && !now)
	p.e.Stage = *key
	return nil
}

func (p *protector) changeMode(mode *string) error {
	if mode == nil {
		return nil
	}
	m := *mode
	if m == FollowStage {
		m = ""
	}
	p.add("change", orStage(p.e.ChangeMode), orStage(m), false)
	p.e.ChangeMode = m
	return nil
}

func (p *protector) protection(text *string) error {
	if text == nil {
		return nil
	}
	prot, err := protectionOf(*text)
	if err != nil {
		return err
	}
	p.add("protection", protectionText(p.e.Protected), protectionText(prot), false)
	p.e.Protected = prot
	return nil
}

func (p *protector) approvals(n *int) {
	if n == nil {
		return
	}
	p.add("approvals", strconv.Itoa(p.e.MinApprovals), strconv.Itoa(*n), *n < p.e.MinApprovals)
	p.e.MinApprovals = *n
}

func (p *protector) selfApproval(v *string) {
	if v == nil {
		return
	}
	p.add("self_approval", p.e.SelfApproval, *v, *v == Allow && p.e.SelfApproval != Allow)
	p.e.SelfApproval = *v
}

func (p *protector) emergencyRollback(v *string) {
	if v == nil {
		return
	}
	p.add("emergency_rollback", p.e.EmergencyRollback, *v, *v == Allow && p.e.EmergencyRollback != Allow)
	p.e.EmergencyRollback = *v
}

func (p *protector) window(w **Window) {
	if w == nil {
		return
	}
	was, now := windowText(p.e.Window), windowText(*w)
	p.add("window", was, now, *w == nil || (p.e.Window != nil && now != was))
	p.e.Window = *w
}

// weakenedSettings marks the changes of the change setting and of protection that lower what applies to the environment.
func weakenedSettings(before, after Environment, changes []fieldChange, meaning func(string) (bool, error)) ([]fieldChange, error) {
	was, err := meaning(before.Stage)
	if err != nil {
		return nil, err
	}
	now, err := meaning(after.Stage)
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

func orStage(s string) string {
	if s == "" {
		return FollowStage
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
	case FollowStage:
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
		return FollowStage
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
