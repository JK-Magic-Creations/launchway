package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/jk-magic-creations/launchway/internal/change"
	"github.com/jk-magic-creations/launchway/internal/notify"
	"github.com/jk-magic-creations/launchway/internal/pipeline"
	"github.com/jk-magic-creations/launchway/internal/store"
)

// Risk, type and Clearance of a change (docs/guide/changes.md). The gate scores the change with the Organization's risk
// rules (CEL), finds out whether it is a standard change, and decides whether the Launch goes on or waits for a Clearance
// (or, for a high risk, the board). People give the Clearance through DecideChange.

// changePolicy reads the Organization's change policy: what it set, else the defaults. A stored policy that no longer
// passes its own check is an error, so that the gate holds the Launch back rather than judging it by something unreadable.
func (e *Engine) changePolicy() (change.Policy, error) {
	text, _, _, err := e.Changes().Policy(e.scope0())
	if err != nil {
		return change.Policy{}, err
	}
	if text == "" {
		return change.DefaultPolicy(), nil
	}
	var p change.Policy
	if err := json.Unmarshal([]byte(text), &p); err != nil {
		return change.Policy{}, fmt.Errorf("the change policy is not readable: %w", err)
	}
	p = p.WithDefaults()
	if err := p.Check(); err != nil {
		return change.Policy{}, fmt.Errorf("the change policy is not valid: %w", err)
	}
	return p, nil
}

// ChangePolicy is the Organization's change policy with the defaults filled in, and when and by whom it was last set (0
// and "" when it never was).
func (e *Engine) ChangePolicy() (change.Policy, int64, string, error) {
	p, err := e.changePolicy()
	_, at, by, err2 := e.Changes().Policy(e.scope0())
	if err == nil {
		err = err2
	}
	return p, at, by, err
}

// SetChangePolicy saves the Organization's change policy after checking it: every rule's condition must be CEL that
// compiles, weights and thresholds must make sense.
func (e *Engine) SetChangePolicy(p change.Policy, by string) error {
	if !e.knows(schemaChangeClearance) {
		return fmt.Errorf("%w: this database has no change policy yet", ErrConflict)
	}
	p = p.WithDefaults()
	if err := p.Check(); err != nil {
		return fmt.Errorf("%w: %v", ErrInvalid, err)
	}
	if t := p.Templates; t != nil && !pipeline.IsCommitID(t.Version) {
		return fmt.Errorf("%w: templates: version %q is not a full commit id; a tag can be moved, and a standard change goes without a Clearance, so it is pinned to the commit that was reviewed", ErrInvalid, t.Version)
	}
	b, err := json.Marshal(p)
	if err != nil {
		return err
	}
	return e.Changes().SetPolicy(e.scope0(), string(b), e.now().UnixMilli(), by)
}

// changeTemplates reads the standard changes.
func (e *Engine) changeTemplates() ([]change.Template, error) {
	list, err := e.Changes().Templates(e.scope0())
	if err != nil {
		return nil, err
	}
	out := make([]change.Template, 0, len(list))
	for _, t := range list {
		out = append(out, change.Template{Name: t.Name, When: t.When, Repositories: t.Repositories, Description: t.Description})
	}
	return out, nil
}

// StoreChangeTemplates makes the standard changes of a Git source exactly the ones given, after checking each one. A bad
// template refuses the whole set, so that a half-read file never widens what goes through unchecked.
func (e *Engine) StoreChangeTemplates(source, version string, ts []change.Template) error {
	if !e.knows(schemaChangeClearance) {
		return nil
	}
	seen := map[string]bool{}
	list := make([]store.Template, 0, len(ts))
	for _, t := range ts {
		if err := t.Check(); err != nil {
			return fmt.Errorf("%w: %v", ErrInvalid, err)
		}
		if seen[t.Name] {
			return fmt.Errorf("%w: the standard change %q is listed twice", ErrInvalid, t.Name)
		}
		seen[t.Name] = true
		list = append(list, store.Template{Name: t.Name, When: t.When, Repositories: t.Repositories, Description: t.Description, Version: version})
	}
	return e.Changes().ReplaceTemplates(e.scope0(), source, list, e.now().UnixMilli())
}

// changeContext is what a rule or a template is judged over.
func changeContext(ch store.Change, env Environment, pci bool, number int) change.Context {
	f := ch.Evidence.Facts
	return change.Context{
		Change: change.ChangeFacts{Type: ch.Type, Version: ch.Version, PreviousVersion: ch.PreviousVersion, FilesChanged: f.FilesChanged,
			Paths: nonNilStrings(f.Paths), Tests: f.Tests, TestsFailed: f.TestsFailed, Findings: change.Findings{Critical: f.FindingsCritical, High: f.FindingsHigh},
			OutsideBusinessHours: f.OutsideBusinessHours, Plan: change.Plan{Destroy: f.PlanDestroy}, Kinds: nonNilStrings(f.Kinds), Starter: ch.Starter,
			Authors: nonNilStrings(ch.Authors), KnownRange: f.KnownRange, ScansCouldNotRun: nonNilStrings(f.ScansCouldNotRun)},
		Service:     change.ServiceFacts{Repository: ch.Repository, Project: ch.Project, PCIScope: pci, ChangeFailRate90d: f.ChangeFailRate, CleanLaunches: f.CleanLaunches},
		Component:   map[string]any{"id": ch.ComponentID},
		Environment: change.EnvFacts{Name: env.Name, Tier: env.tier(), Protected: env.Protected},
		Run:         change.RunFacts{Number: number, Branch: ch.Branch, Commit: ch.CommitSHA},
	}
}

// decideChange scores a new change, finds its type and says what it needs: nothing (the Launch goes on), or a Clearance
// from the people the policy names, or the board for a high risk. A change that waits is written when the command commits,
// and the step waits with deploy.waiting_change.
func (c *cmd) decideChange(id string, ch *store.Change, env Environment, pci bool, hold *ChangeHold) (*store.Change, changeGateWord) {
	held := func(err error) (*store.Change, changeGateWord) {
		c.e.log.Warn("the change gate could not judge the change; the Launch is held back", "change", ch.ID, "err", err)
		c.failStep(id, "the change could not be judged just now (its policy or standard changes could not be read), so the Launch is held back; try again in a moment")
		return nil, changeStop
	}
	pol, err := c.e.changePolicy()
	if err != nil {
		return held(err)
	}
	templates, err := c.e.changeTemplates()
	if err != nil {
		return held(err)
	}
	people, err := c.e.Changes().People(c.e.scope0())
	if err != nil {
		return held(err)
	}
	ctx := context.Background()
	vars := change.Vars(changeContext(*ch, env, pci, c.st.Number))
	score := pol.Score(ctx, vars)
	ch.RiskScore, ch.RiskLevel = score.Total, score.Level
	ch.RiskReasons = make([]store.RiskFact, 0, len(score.Reasons))
	for _, r := range score.Reasons {
		ch.RiskReasons = append(ch.RiskReasons, store.RiskFact{Rule: r.Rule, Weight: r.Weight, Why: r.Why})
	}
	// A standard change goes without a Clearance, so it is matched only on commits that were read whole.
	if ch.Evidence.Facts.KnownRange {
		if name, ok := change.Match(ctx, templates, c.st.Project, vars); ok {
			ch.Type, ch.Template = store.ChangeTypeStandard, name
		}
	}
	conflicts, err := c.openConflicts(ch, env)
	if err != nil {
		return held(err)
	}
	need := changeNeed(ch, pol, pci, people)
	switch need.stage {
	case "":
		ch.State, ch.Receipt = store.ChangeImplementing, true
		if len(conflicts) > 0 {
			c.flagConflicts(ch, conflicts)
		}
		if hold != nil && ch.Type != store.ChangeTypeEmergency {
			return c.holdChange(id, ch, env, hold, false)
		}
		return ch, changeProceed
	case store.ApprovalStageCAB:
		ch.State = store.ChangeAwaitingCAB
	default:
		ch.State = store.ChangeAwaitingClearance
	}
	ch.Needed, ch.Receipt = need.count, false
	if len(conflicts) > 0 {
		c.flagConflicts(ch, conflicts)
	}
	if need.warning != "" {
		ch.RiskReasons = append(ch.RiskReasons, store.RiskFact{Rule: "No board named", Why: need.warning})
	}
	c.emit(DeployWaitingChange, Payload{Step: id, Requires: schemaChangeClearance, Deploy: &DeployEvent{Environment: env.Name, Service: ch.Service, Change: ch.ID, Needed: need.count}})
	tx, cs := c.storeTx(), c.e.Changes()
	_, err = cs.InsertIn(tx, *ch)
	if err == nil {
		err = cs.AddEventIn(tx, ch.ID, store.ChangeEvent{At: c.now, Kind: "assessed", Actor: ch.Starter,
			Detail: fmt.Sprintf("%s change, %s risk (%d); needs %d %s", ch.Type, ch.RiskLevel, ch.RiskScore, ch.Needed, stageWord(need.stage))})
	}
	if err != nil {
		c.dbFail(err)
	}
	return ch, changeStop
}

func stageWord(stage string) string {
	if stage == store.ApprovalStageCAB {
		return "approvals from the board"
	}
	return "Clearance(s)"
}

type changeNeeds struct {
	stage   string // "", clearance or cab
	count   int
	warning string
}

// changeNeed is the rule: which Clearance a change needs, from its type, its risk, whether it is in card-data scope and
// whether the Organization has one person or more.
//
//	record mode                              nothing (the risk is on the record)
//	standard                                 nothing, unless card-data scope: then a Clearance
//	one person, not card-data scope          nothing: a receipt
//	low risk, not card-data scope            nothing
//	medium risk, or card-data scope          a Clearance from the approvers
//	high risk                                the board's quorum if one is named; else a Clearance, with a warning
func changeNeed(ch *store.Change, pol change.Policy, pci bool, people int) changeNeeds {
	if ch.Mode != change.ModeRequired {
		return changeNeeds{}
	}
	if !pci && people <= 1 {
		return changeNeeds{} // D2: a one-person Organization's production change is a receipt
	}
	if ch.Type == store.ChangeTypeStandard && !pci {
		return changeNeeds{}
	}
	if ch.RiskLevel == change.LevelHigh {
		if pol.CAB.Restricts() {
			n := pol.CAB.Count
			if n < 2 {
				n = 2
			}
			return changeNeeds{stage: store.ApprovalStageCAB, count: n}
		}
		return changeNeeds{stage: store.ApprovalStageClearance, count: pol.Approvers.Needed(),
			warning: "this change is high risk and the Organization names no board, so a normal Clearance is all it needs: look harder"}
	}
	if ch.RiskLevel == change.LevelMedium || pci {
		return changeNeeds{stage: store.ApprovalStageClearance, count: pol.Approvers.Needed()}
	}
	return changeNeeds{}
}

// ChangeDecider is who decides on a change: the name the sign-in gave, the groups the identity provider gave them, and the
// e-mail addresses they are known by (a commit's author is matched by name or by e-mail).
type ChangeDecider struct {
	Actor  string
	Groups []string
	Emails []string
}

func (d ChangeDecider) isOneOf(names []string) bool {
	for _, n := range names {
		n = strings.TrimSpace(n)
		if n == "" {
			continue
		}
		if strings.EqualFold(n, d.Actor) {
			return true
		}
		for _, m := range d.Emails {
			if strings.EqualFold(n, m) {
				return true
			}
		}
	}
	return false
}

// madeIt says whether the person is the starter of the change or one of its authors (separation of duties: the author is
// the starter and every commit author).
func (d ChangeDecider) madeIt(ch store.Change) bool {
	return d.isOneOf(append([]string{ch.Starter}, ch.Authors...))
}

func (e *Engine) loadChange(id string) (store.Change, error) {
	ch, err := e.Changes().Get(e.scope0(), id)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return ch, fmt.Errorf("%w: change %s", ErrNotFound, id)
		}
		return ch, err
	}
	return ch, nil
}

// ChangeDecision says how a change stands after a decision.
type ChangeDecision struct {
	Change    store.Change     `json:"change"`
	Approvals []store.Approval `json:"approvals"`
	Needed    int              `json:"approvals_needed"`
	Done      bool             `json:"done"`
}

// DecideChange gives or refuses a Clearance on a change waiting for one. It is judged here, so that the API, the command
// line and the MCP server cannot differ: the person must be one the policy names for the stage; the person who made the
// change may not clear it unless the Organization has one person (or its policy allows it) and the Project is not in
// card-data scope; a person decides once. The last Clearance the change needs lets the Launch go on; a refusal ends it.
func (e *Engine) DecideChange(id string, approve bool, who ChangeDecider, comment string) (*ChangeDecision, error) {
	who.Actor, comment = strings.TrimSpace(who.Actor), strings.TrimSpace(comment)
	if who.Actor == "" {
		return nil, fmt.Errorf("%w: a decision needs someone to make it", ErrInvalid)
	}
	if len([]rune(comment)) > MaxCommentLen {
		return nil, fmt.Errorf("%w: the comment is longer than %d characters", ErrInvalid, MaxCommentLen)
	}
	ch, err := e.loadChange(id)
	if err != nil {
		return nil, err
	}
	stage, err := e.changeRefusal(ch, approve, who)
	if err != nil {
		return nil, err
	}
	now := e.now().UnixMilli()
	decision := "approve"
	if !approve {
		decision = "reject"
	}
	if err := e.Changes().AddApproval(e.scope0(), id, store.Approval{Actor: who.Actor, Decision: decision, Stage: stage, Comment: comment, At: now}); err != nil {
		if errors.Is(err, store.ErrConflict) {
			return nil, fmt.Errorf("%w: %s has already decided on %s; another person must", ErrConflict, who.Actor, id)
		}
		return nil, err
	}
	e.changeEvent(id, now, decision, who.Actor, comment)
	done := false
	if !approve {
		done = true
		reason := "the Clearance was refused by " + who.Actor
		if comment != "" {
			reason += ": " + comment
		}
		if err := e.endChange(id, store.ChangeCancelled, store.ChangeResultRejected, reason, now, true); err != nil {
			return nil, err
		}
	} else {
		list, err := e.Changes().Approvals(e.scope0(), id)
		if err != nil {
			return nil, err
		}
		got := 0
		for _, a := range list {
			if a.Decision == "approve" {
				got++
			}
		}
		if got >= max(ch.Needed, 1) {
			done = true
			if err := e.clearChange(id, who.Actor, list, now); err != nil {
				return nil, err
			}
		}
	}
	return e.changeDecision(id, done)
}

// changeRefusal is why this person may not make this decision on the change now, or nil, with the stage the decision
// would be for. It is the one place the rules of a change's Clearance are written: DecideChange asks it before deciding
// and MayDecide asks it to say, without deciding, whether a Clearance waits on someone.
func (e *Engine) changeRefusal(ch store.Change, approve bool, who ChangeDecider) (string, error) {
	stage, ap, rj := e.changeRefusals(ch, who)
	if approve {
		return stage, ap
	}
	return stage, rj
}

// changeRefusals is changeRefusal for both decisions at once: the policy, the card-data scope, the people and the decisions
// already given are read once, so a list that asks for both costs no more than one.
func (e *Engine) changeRefusals(ch store.Change, who ChangeDecider) (stage string, approve, reject error) {
	id := ch.ID
	stage = store.ApprovalStageClearance
	switch ch.State {
	case store.ChangeAwaitingClearance:
	case store.ChangeAwaitingCAB:
		stage = store.ApprovalStageCAB
	default:
		err := fmt.Errorf("%w: change %s is %s, not waiting for a decision", ErrConflict, id, strings.ReplaceAll(ch.State, "_", " "))
		return "", err, err
	}
	pol, err := e.changePolicy()
	if err != nil {
		return "", err, err
	}
	pci, err := e.projectPCI(ch.Project)
	if err != nil {
		return "", err, err
	}
	people, err := e.Changes().People(e.scope0())
	if err != nil {
		return "", err, err
	}
	list, err := e.Changes().Approvals(e.scope0(), id)
	if err != nil {
		return "", err, err
	}
	group := pol.Approvers
	if stage == store.ApprovalStageCAB {
		group = pol.CAB
	}
	each := func(isApprove bool) error {
		switch {
		case !group.Allows(who.Actor, who.Groups):
			return fmt.Errorf("%w: only %s may decide on %s", ErrForbidden, group.Describe(), id)
		case isApprove && pci && !ch.Evidence.Facts.KnownRange:
			return fmt.Errorf("%w: this Project is in card-data scope, and the commits of this change were not read whole (%s), so it cannot be told who wrote them or that you did not; it is held until they can be read (launch again once the Repository can be read)",
				ErrConflict, nonEmpty(ch.Evidence.Facts.RangeNote, "no reason was recorded"))
		case isApprove && pci && len(ch.Evidence.Unmapped) > 0:
			return fmt.Errorf("%w: this Project is in card-data scope, and %s wrote commits in this change but is not a person Launchway knows by that verified e-mail address, so it cannot be told that you did not write them; they must sign in with that address (or an administrator must set it on their account) before this can be cleared",
				ErrConflict, strings.Join(ch.Evidence.Unmapped, ", "))
		case isApprove && who.madeIt(ch) && !selfClearance(pol, pci, people):
			why := "someone else must clear it (you may still refuse it)"
			if pci {
				why = "this Project is in card-data scope, so the author, the one who clears and the one who launches must be different people (you may still refuse it)"
			}
			return fmt.Errorf("%w: %s made this change, so %s", ErrForbidden, who.Actor, why)
		}
		for _, a := range list {
			if a.Stage == stage && strings.EqualFold(a.Actor, who.Actor) {
				return fmt.Errorf("%w: %s has already decided on %s; another person must", ErrConflict, who.Actor, id)
			}
		}
		return nil
	}
	return stage, each(true), each(false)
}

// selfClearance says whether the person who made a change may clear it.
func selfClearance(pol change.Policy, pci bool, people int) bool {
	if pci {
		return false
	}
	if pol.AllowSelf != nil {
		return *pol.AllowSelf
	}
	return people <= 1
}

func (e *Engine) changeDecision(id string, done bool) (*ChangeDecision, error) {
	ch, err := e.loadChange(id)
	if err != nil {
		return nil, err
	}
	list, err := e.Changes().Approvals(e.scope0(), id)
	if err != nil {
		return nil, err
	}
	return &ChangeDecision{Change: ch, Approvals: list, Needed: max(ch.Needed, 1), Done: done}, nil
}

// clearChange moves a change whose last Clearance was given on, and lets its Launch go.
func (e *Engine) clearChange(id, last string, list []store.Approval, now int64) error {
	var names []string
	for _, a := range list {
		if a.Decision == "approve" {
			names = append(names, a.Actor)
		}
	}
	var runID, stepID string
	_, err := e.Changes().Update(e.scope0(), id, now, func(x *store.Change) error {
		if x.State != store.ChangeAwaitingClearance && x.State != store.ChangeAwaitingCAB {
			return errChangeUnchanged // another server cleared it first
		}
		x.State, x.ApprovedBy = store.ChangeImplementing, strings.Join(names, ", ")
		runID, stepID = x.RunID, x.StepID
		return nil
	})
	if errors.Is(err, errChangeUnchanged) {
		return nil
	}
	if err != nil {
		return err
	}
	e.changeEvent(id, now, "cleared", last, "the Clearance the change needed was given")
	return e.resumeChangeStep(id, runID, stepID, "")
}

// endChange closes a change that waited and will not go: refused, cancelled or withdrawn. With fail it also fails the
// Launch's step, which waits for it.
func (e *Engine) endChange(id, state, result, reason string, now int64, fail bool) error {
	var runID, stepID string
	_, err := e.Changes().Update(e.scope0(), id, now, func(x *store.Change) error {
		if x.State != store.ChangeAwaitingClearance && x.State != store.ChangeAwaitingCAB {
			return fmt.Errorf("%w: change %s is %s, not waiting", ErrConflict, id, strings.ReplaceAll(x.State, "_", " "))
		}
		x.State, x.Result, x.ResultDetail, x.ClosedAt = state, result, clipText(reason, 500), now
		runID, stepID = x.RunID, x.StepID
		return nil
	})
	if err != nil {
		return err
	}
	e.changeEvent(id, now, result, "", reason)
	if fail {
		return e.resumeChangeStep(id, runID, stepID, reason)
	}
	return nil
}

// resumeChangeStep wakes the deploy step waiting for a change: it goes on (failReason empty) or fails with the reason.
func (e *Engine) resumeChangeStep(changeID, runID, stepID, failReason string) error {
	err := e.withRun(e.scope0(), runID, func(c *cmd) error {
		s, def := c.st.Steps[stepID], c.st.Pipeline.Step(stepID)
		if s == nil || def == nil || s.Status != StepWaitingS || s.WaitKind != WaitChange || c.st.CancelRequested {
			return nil // the Flight ended or moved on while the change waited
		}
		if failReason != "" {
			c.failStep(stepID, "the change "+changeID+" did not go ahead: "+failReason)
		} else {
			c.startDeploy(stepID, def)
		}
		c.advance()
		return c.err
	})
	if errors.Is(err, ErrNeedsNewer) || errors.Is(err, ErrNotFound) {
		return nil // a newer server will wake it; or the Flight is gone (pruned), and there is nothing to wake
	}
	return err
}

// DeclareEmergency makes a change waiting for a Clearance an emergency: it goes on at once, and a review must follow. It
// needs a reason, and the person must be one who may launch to the Environment (the API checks that); it is the person who
// started the Launch, or anyone the API lets operate there.
func (e *Engine) DeclareEmergency(id, actor string, administrator bool, reason string) (store.Change, error) {
	reason, actor = strings.TrimSpace(reason), strings.TrimSpace(actor)
	switch {
	case !administrator:
		return store.Change{}, fmt.Errorf("%w: only an administrator can declare an emergency change, because it goes through its window, and its freeze, without a Clearance; ask one, or give the Clearance a person needs to give", ErrForbidden)
	case actor == "":
		return store.Change{}, fmt.Errorf("%w: an emergency needs someone to declare it", ErrInvalid)
	case reason == "":
		return store.Change{}, fmt.Errorf("%w: an emergency change needs a reason", ErrInvalid)
	case len([]rune(reason)) > 1000:
		return store.Change{}, fmt.Errorf("%w: the reason is longer than 1000 characters", ErrInvalid)
	}
	now := e.now().UnixMilli()
	var runID, stepID string
	frozen := false
	if before, err := e.Changes().Get(e.scope0(), id); err == nil {
		hold, herr := e.ChangeHold(before)
		frozen = herr != nil || (hold != nil && hold.Kind == HoldFreeze) // a calendar that cannot be read is told as a freeze
	}
	ch, err := e.Changes().Update(e.scope0(), id, now, func(x *store.Change) error {
		if x.State != store.ChangeAwaitingClearance && x.State != store.ChangeAwaitingCAB && x.State != store.ChangeScheduled {
			return fmt.Errorf("%w: change %s is %s: only a change that waits (for a Clearance, a window or a freeze) can be made an emergency", ErrConflict, id, strings.ReplaceAll(x.State, "_", " "))
		}
		x.Type, x.State, x.EmergencyReason, x.EmergencyBy, x.Receipt = store.ChangeTypeEmergency, store.ChangeImplementing, reason, actor, false
		runID, stepID = x.RunID, x.StepID
		return nil
	})
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return ch, fmt.Errorf("%w: change %s", ErrNotFound, id)
		}
		return ch, err
	}
	e.changeEvent(id, now, "emergency", actor, reason)
	if frozen {
		e.NotifyEvent(context.Background(), notify.Event{Kind: notify.ChangeBreakGlass, Project: ch.Repository, Environment: ch.Environment, RunID: ch.RunID, RunNumber: ch.RunNumber,
			Title: fmt.Sprintf("%s lifted a freeze for %s %s on %s", actor, ch.Repository, ch.Version, ch.Environment), Detail: "Reason: " + reason + ". The change must be reviewed by someone else.",
			Link: "/changes/" + ch.ID, Key: "breakglass:" + ch.ID})
	}
	if err := e.resumeChangeStep(id, runID, stepID, ""); err != nil {
		return ch, err
	}
	return ch, nil
}

// ReviewChange records the review an emergency change needs afterwards. The reviewer is not the person who declared it or
// the one who started the Launch.
func (e *Engine) ReviewChange(id string, who ChangeDecider, note string) (store.Change, error) {
	who.Actor, note = strings.TrimSpace(who.Actor), strings.TrimSpace(note)
	if who.Actor == "" {
		return store.Change{}, fmt.Errorf("%w: a review needs someone to make it", ErrInvalid)
	}
	now := e.now().UnixMilli()
	ch, err := e.Changes().Update(e.scope0(), id, now, func(x *store.Change) error {
		switch {
		case x.Type != store.ChangeTypeEmergency:
			return fmt.Errorf("%w: change %s is not an emergency change, so it has no review", ErrConflict, id)
		case x.ReviewedAt != 0:
			return fmt.Errorf("%w: change %s was reviewed already, by %s", ErrConflict, id, x.ReviewedBy)
		case who.madeIt(*x) || who.isOneOf([]string{x.EmergencyBy}):
			return fmt.Errorf("%w: %s made this change or declared it an emergency, so someone else must review it", ErrForbidden, who.Actor)
		}
		x.ReviewedBy, x.ReviewedAt, x.ReviewNote = who.Actor, now, clipText(note, 1000)
		return nil
	})
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return ch, fmt.Errorf("%w: change %s", ErrNotFound, id)
		}
		return ch, err
	}
	e.changeEvent(id, now, "reviewed", who.Actor, note)
	return ch, nil
}

// CancelChange withdraws a change that is waiting for a Clearance, and ends its Launch. Whoever may operate there may; the
// API checks.
func (e *Engine) CancelChange(id, actor, reason string) (store.Change, error) {
	actor = strings.TrimSpace(actor)
	if actor == "" {
		return store.Change{}, fmt.Errorf("%w: a withdrawal needs someone to make it", ErrInvalid)
	}
	text := "withdrawn by " + actor
	if reason = strings.TrimSpace(reason); reason != "" {
		text += ": " + reason
	}
	if err := e.endChange(id, store.ChangeCancelled, store.ChangeResultCancelled, text, e.now().UnixMilli(), true); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return store.Change{}, fmt.Errorf("%w: change %s", ErrNotFound, id)
		}
		return store.Change{}, err
	}
	return e.loadChange(id)
}

// OverdueReviews lists the emergency changes that nobody reviewed within the policy's time.
func (e *Engine) OverdueReviews() ([]store.Change, error) {
	pol, err := e.changePolicy()
	if err != nil {
		return nil, err
	}
	before := e.now().UnixMilli() - int64(pol.ReviewWithinHours)*60*60*1000
	return e.Changes().OverdueReviews(e.scope0(), before)
}

// openConflicts lists the other changes still going on to the same service in the same Environment.
func (c *cmd) openConflicts(ch *store.Change, env Environment) ([]store.Change, error) {
	open, err := c.e.Changes().List(c.e.scope0(), store.ChangeListFilter{Environment: env.Name, Open: true, Limit: 50})
	if err != nil {
		return nil, err
	}
	var out []store.Change
	for _, o := range open {
		if o.Source == store.ChangeSourceLaunch && o.Service == ch.Service && o.Repository == ch.Repository && o.ID != ch.ID && o.RunID != ch.RunID {
			out = append(out, o)
		}
	}
	return out, nil
}

// flagConflicts says on the new change, and on each one it conflicts with, that another is open to the same service here. It
// is a warning: it names the other change and who started it, and blocks nothing. It is written in the command's transaction.
func (c *cmd) flagConflicts(ch *store.Change, others []store.Change) {
	tx, cs := c.storeTx(), c.e.Changes()
	var theirs []string
	for _, o := range others {
		ch.RiskReasons = append(ch.RiskReasons, store.RiskFact{Rule: "Another change is open here",
			Why: fmt.Sprintf("%s: %s, started by %s", o.ID, o.Summary, nonEmpty(o.Starter, "someone"))})
		theirs = append(theirs, o.ID)
	}
	for _, id := range theirs {
		if err := cs.AddEventIn(tx, id, store.ChangeEvent{At: c.now, Kind: "conflict", Detail: "change " + ch.ID + " to the same service in the same Environment is open too"}); err != nil {
			c.dbFail(err)
			return
		}
	}
	// The new change's own entry is written once the change is (see the callers).
	ch.Evidence.Steps = append(ch.Evidence.Steps, store.StepFact{Step: "conflict", Kind: "conflict", Status: "open", Detail: strings.Join(theirs, ", ")})
}

// waitingChange finds the change a deploy step waits for a Clearance on, if it does.
func (e *Engine) waitingChange(runID, stepID string) (store.Change, bool) {
	if !e.knows(schemaChangeClearance) {
		return store.Change{}, false
	}
	ch, err := e.Changes().ForStep(e.scope0(), runID, stepID)
	if err != nil || (ch.State != store.ChangeAwaitingClearance && ch.State != store.ChangeAwaitingCAB) {
		return store.Change{}, false
	}
	return ch, true
}

// decideWaitingChange is DecideAs for a deploy step that waits for the Clearance of its change.
func (e *Engine) decideWaitingChange(ch store.Change, approve bool, who Decider, comment string) (*Decision, error) {
	d, err := e.DecideChange(ch.ID, approve, ChangeDecider{Actor: who.Actor, Groups: who.Groups, Emails: who.Emails}, comment)
	if err != nil {
		return nil, err
	}
	out := &Decision{Approvals: []ApprovalRecord{}, Needed: d.Needed, Done: d.Done}
	for _, a := range d.Approvals {
		if a.Decision == "approve" {
			out.Approvals = append(out.Approvals, ApprovalRecord{Actor: a.Actor, At: a.At, Comment: a.Comment})
		}
	}
	return out, nil
}

// changeApprovals lists the changes waiting for a Clearance as approvals, so that they are on the Approvals page and among the
// Clearances waiting on a person, and are decided through the same calls.
func (e *Engine) changeApprovals() []Approval {
	if !e.knows(schemaChangeClearance) {
		return nil
	}
	sc, cs := e.scope0(), e.Changes()
	var out []Approval
	pol, perr := e.changePolicy()
	for _, state := range []string{store.ChangeAwaitingClearance, store.ChangeAwaitingCAB} {
		list, err := cs.List(sc, store.ChangeListFilter{State: state, Limit: 200})
		if err != nil {
			e.log.Error("listing the changes waiting for a Clearance", "err", err)
			return out
		}
		for _, c := range list {
			if c.Source != store.ChangeSourceLaunch || c.RunID == "" {
				continue
			}
			a := Approval{RunID: c.RunID, Project: c.Repository, RunNumber: c.RunNumber, StepID: c.StepID, Kind: "change", ChangeID: c.ID,
				Message:   fmt.Sprintf("Launch %s to %s: %s change, %s risk (%d)", c.Version, c.Environment, c.Type, c.RiskLevel, c.RiskScore),
				StartedBy: c.Starter, CommitSubject: c.Why, ShortSHA: c.CommitSHA[:min(len(c.CommitSHA), 8)], Branch: c.Branch,
				WaitingSince: c.CreatedAt, ApprovalsNeeded: max(c.Needed, 1), Approvals: []ApprovalRecord{}}
			if perr == nil {
				g := pol.Approvers
				if state == store.ChangeAwaitingCAB {
					g = pol.CAB
				}
				if g.Restricts() {
					a.Approvers = &pipeline.Approvers{Users: g.Users, Groups: g.Groups, Count: g.Needed()}
				}
			}
			if list, err := cs.Approvals(sc, c.ID); err == nil {
				for _, x := range list {
					if x.Decision == "approve" {
						a.Approvals = append(a.Approvals, ApprovalRecord{Actor: x.Actor, At: x.At, Comment: x.Comment})
					}
				}
			}
			out = append(out, a)
		}
	}
	return out
}
