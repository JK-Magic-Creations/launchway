package engine

import (
	"fmt"
	"github.com/jk-magic-creations/launchway/internal/store"
	"maps"
	"slices"
	"strings"

	"github.com/jk-magic-creations/launchway/internal/ids"
	"github.com/jk-magic-creations/launchway/internal/pipeline"
)

// Re-running from a step. A re-run is a new run of a finished one, at the
// same commit with the same graph, libraries (at the commits the original
// recorded) and trigger. The step it starts from and every step after it
// (that needs it, directly or not) run again; every other step is reused:
// recorded as it ended in the original, with its outputs, by a step.reused
// event, and never handed to a runner. So steps that run again receive the
// outputs of reused steps exactly as they were.
//
// Files that reused steps wrote to the workspace are not there: a re-run
// starts from a fresh checkout. Steps that need such files must be re-run.
//
// Resume is different: it continues the same run, running again only the
// steps that did not succeed.

// RerunRequest asks for a re-run.
type RerunRequest struct {
	Run  string // the run to re-run; it must have finished
	From string // the step to start from
	// Froms are further steps to start from (schema 24): the steps that run
	// again are those after any of From and Froms.
	Froms []string
	// Failed asks for the smallest set of starting steps that covers every
	// step that failed or was canceled, instead of naming them.
	Failed bool
	Actor  string // who asked: the re-run's trigger names them
	// DraftSecrets, for a draft run only, says whether the re-run's steps
	// may read secrets, as the configuration says now.
	DraftSecrets *bool
}

// starts is every starting step a request names, in the order written,
// without repeats.
func (rq RerunRequest) starts() []string {
	var out []string
	for _, f := range append([]string{rq.From}, rq.Froms...) {
		if f != "" && !slices.Contains(out, f) {
			out = append(out, f)
		}
	}
	return out
}

// RerunPlan says what a re-run would do.
type RerunPlan struct {
	From  []string `json:"from"`  // the steps it starts from (those asked for, or found for failed)
	Run   []string `json:"run"`   // those steps and everything after them, in pipeline order
	Reuse []string `json:"reuse"` // every other step
	// Reused says, for each reused step, how it ended in the original and
	// what it left (an image step's digest, for one); Approvals are the
	// approvals among the steps that run again, which ask again.
	Reused    []ReusedInfo `json:"reused"`
	Approvals []string     `json:"approvals_again"`
	// Run is the number of the run planned from; Deployment says that a
	// deploy step runs again, so a new deployment of the same version is made.
	RunNumber  int  `json:"run_number"`
	Deployment bool `json:"deployment"`
}

// ReusedInfo is a step a re-run would reuse, as the original left it.
type ReusedInfo struct {
	ID        string            `json:"id"`
	Kind      string            `json:"kind,omitempty"`
	Status    StepStatus        `json:"status"`
	DecidedBy string            `json:"decided_by,omitempty"` // an approval: who decided it
	DecidedAt int64             `json:"decided_at,omitempty"`
	Outputs   map[string]string `json:"outputs,omitempty"`
	// Approvers are everyone who approved it, when more than one did.
	Approvers []string `json:"approvers,omitempty"`
}

// after returns the step and every step that needs it, directly or not.
func after(p *pipeline.Pipeline, from string) map[string]bool {
	out := map[string]bool{from: true}
	for changed := true; changed; {
		changed = false
		for _, s := range p.Steps {
			if out[s.ID] {
				continue
			}
			for _, n := range s.Needs {
				if out[n] {
					out[s.ID], changed = true, true
					break
				}
			}
		}
	}
	return out
}

// before returns every step the step needs, directly or not.
func before(p *pipeline.Pipeline, from string) map[string]bool {
	out := map[string]bool{}
	var walk func(id string)
	walk = func(id string) {
		def := p.Step(id)
		if def == nil {
			return
		}
		for _, n := range def.Needs {
			if !out[n] {
				out[n] = true
				walk(n)
			}
		}
	}
	walk(from)
	return out
}

// failedStarts finds the smallest set of steps to start a re-run from so
// that every step that failed or was canceled runs again: those that no
// other such step comes before. A failure its step allows (on_failure:
// continue) blocked nothing and is not one. A failed or canceled member of a deployment (its verify step, say) counts as the
// deploy step that made it, since a deployment is made again from its deploy step and the planner refuses any other start.
func failedStarts(orig *RunState) []string {
	bad := map[string]bool{}
	for _, id := range orig.Order {
		if s := orig.Steps[id]; (s.Status == StepFailed && !s.Allowed) || s.Status == StepCanceledS {
			bad[deployStepOf(orig.Pipeline, id)] = true
		}
	}
	var out []string
	for id := range bad {
		covered := false
		for other := range bad {
			if other != id && before(orig.Pipeline, id)[other] {
				covered = true
				break
			}
		}
		if !covered {
			out = append(out, id)
		}
	}
	slices.SortFunc(out, func(a, b string) int { return orig.Steps[a].Position - orig.Steps[b].Position })
	return out
}

// deployStepOf is the deploy step whose deployment the step belongs to (checks, rolls back or is on the way to one), or the step
// itself when it belongs to none or is a deploy step.
func deployStepOf(p *pipeline.Pipeline, id string) string {
	for _, d := range p.Steps {
		if d.IsDeploy() && d.ID != id && slices.Contains(p.DeploymentScope(d.ID), id) {
			return d.ID
		}
	}
	return id
}

// skipReusedOnRerun says whether a step skipped for this kind of reason is
// reused by a re-run (it blocked nothing, so there is nothing to run again)
// or counts as a step that did not succeed. A step that decided to skip by
// its own rule is reused; a skip caused by something that went wrong, or by
// the circumstances of that one run, is not. Every known kind is decided
// here, and a test fails when a new kind is added without a decision.
func skipReusedOnRerun(kind string) bool {
	switch kind {
	case "condition": // its when expression said no: it would say the same
		return true
	case SkipNotNeeded: // a rollback nothing called for: nothing was undone, nothing to redo
		return true
	case SkipPaths: // its path rule kept it out for this commit's changes, which a re-run keeps
		return true
	case "upstream": // a step it needs failed or was canceled: it never got its turn
		return false
	case SkipSuperseded: // a newer run took its place in the environment's queue, so it never deployed
		return false
	case SkipRestricted: // the run was restricted; an approval since may lift that, so it is not settled
		return false
	}
	return false // a kind this code does not know is not reused
}

// planRerun works out a re-run of a finished run from steps (or, with failed,
// from the failed and canceled ones), or explains why there can be none.
func planRerun(orig *RunState, froms []string, failed bool) (RerunPlan, error) {
	return planRerunAdvised(orig, froms, failed, true)
}

// planRerunAdvised is planRerun; advise says whether a refusal ends with advice (rerun_advice.go), which is itself found by
// planning other re-runs, with advise off, so that the search ends.
func planRerunAdvised(orig *RunState, froms []string, failed, advise bool) (RerunPlan, error) {
	plan := RerunPlan{From: []string{}, Run: []string{}, Reuse: []string{}, Reused: []ReusedInfo{}, Approvals: []string{}, RunNumber: orig.Number}
	if failed {
		for _, f := range failedStarts(orig) {
			if !slices.Contains(froms, f) {
				froms = append(froms, f)
			}
		}
		if len(froms) == 0 {
			return plan, fmt.Errorf("%w: run #%d has no step that failed or was canceled, so there is nothing to run again", ErrConflict, orig.Number)
		}
	}
	if len(froms) == 0 {
		return plan, fmt.Errorf("%w: say which step to re-run from", ErrInvalid)
	}
	again, needed := map[string]bool{}, map[string]bool{}
	for _, from := range froms {
		if orig.Pipeline.Step(from) == nil {
			return plan, fmt.Errorf("%w: run #%d has no step %s", ErrNotFound, orig.Number, from)
		}
		maps.Copy(again, after(orig.Pipeline, from))
		maps.Copy(needed, before(orig.Pipeline, from))
	}
	plan.From = slices.Clone(froms)
	named := strings.Join(froms, ", ")
	var upstream, others []string
	for _, id := range orig.Order {
		if again[id] {
			plan.Run = append(plan.Run, id)
			continue
		}
		plan.Reuse = append(plan.Reuse, id)
		s := orig.Steps[id]
		if s.Status == StepSucceeded || (s.Status == StepSkippedS && skipReusedOnRerun(s.SkipKind)) || (s.Status == StepFailed && s.Allowed) {
			continue // an allowed failure is reused too: it blocked nothing
		}
		desc := fmt.Sprintf("%s (%s)", id, s.Status)
		if needed[id] {
			upstream = append(upstream, desc)
		} else {
			others = append(others, desc)
		}
	}
	// Deployments: a re-run starts a deployment from its deploy step, and
	// never reuses one that did not finish well. A deploy step that
	// succeeded earlier may be reused (its deployment is closed and stays
	// the original run's) so long as nothing that belongs to that
	// deployment runs again. Re-running from a failed deploy step is a new
	// deployment attempt of the same version, made by the new run.
	for _, from := range froms {
		for _, s := range orig.Pipeline.Steps {
			if s.IsDeploy() && s.ID != from && slices.Contains(orig.Pipeline.DeploymentScope(s.ID), from) {
				return plan, fmt.Errorf("%w: cannot re-run from %s: it is part of deployment %s, which must be made again; %s",
					ErrConflict, from, s.ID, rerunInstead(orig, s.ID, advise))
			}
		}
	}
	if err := checkDeployReuse(orig, plan, named, advise); err != nil {
		return plan, err
	}
	plan.describe(orig)
	switch {
	case len(upstream) > 0:
		return plan, fmt.Errorf("%w: cannot re-run from %s: it needs %s, which did not succeed in run #%d, so there is nothing to reuse. "+
			"Re-run from an earlier step%s", ErrConflict, named, strings.Join(upstream, ", "), orig.Number, planAlternative(orig, failed, advise))
	case len(others) > 0:
		return plan, fmt.Errorf("%w: cannot re-run from %s: %s did not succeed in run #%d and does not come after %s, so it can be neither reused nor run again. "+
			"Re-run from a step it needs%s", ErrConflict, named, strings.Join(others, ", "), orig.Number, named, planAlternative(orig, failed, advise))
	}
	return plan, nil
}

// PlanRerun says what re-running a run from a step would run and reuse, or
// why it cannot be re-run from there.
func (e *Engine) PlanRerun(runID, from string) (RerunPlan, error) {
	return e.PlanRerunFrom(runID, []string{from}, false)
}

// PlanRerunFrom is PlanRerun from several steps, or from the failed ones.
func (e *Engine) PlanRerunFrom(runID string, froms []string, failed bool) (RerunPlan, error) {
	orig, err := e.finishedRun(runID)
	if err != nil {
		return RerunPlan{From: []string{}, Run: []string{}, Reuse: []string{}}, err
	}
	return planRerun(orig, froms, failed)
}

// finishedRun reads a run that may be re-run: one this server understands
// fully, that has finished.
func (e *Engine) finishedRun(runID string) (*RunState, error) {
	if !e.knows(schemaReruns) {
		return nil, fmt.Errorf("%w: this server does not know re-runs (schema %d)", ErrConflict, schemaReruns)
	}
	evs, _, err := loadEvents(e.db, runID)
	if err != nil {
		return nil, err
	}
	orig := e.fold(evs)
	if orig == nil {
		return nil, fmt.Errorf("%w: run %s", ErrNotFound, runID)
	}
	if err := needsNewer(orig); err != nil {
		return nil, err
	}
	if !orig.Status.Terminal() {
		return nil, fmt.Errorf("%w: run #%d is %s; only a finished run can be re-run", ErrConflict, orig.Number, orig.Status)
	}
	if orig.isRollbackRun() {
		return nil, fmt.Errorf("%w: %s", ErrConflict, orig.rollbackRunRefusal())
	}
	return orig, nil
}

// Rerun creates a re-run of a finished run, from a step (see the top of
// this file). It refuses if a step that would be reused did not succeed
// (or was skipped for a reason that a re-run reuses: its condition, its path
// rule, or nothing calling for a rollback; skipReusedOnRerun) in the original. Approvals after
// the step wait for a decision again; approvals before it are reused with
// the decision made in the original. A draft run's re-run is a draft run
// of the same text.
func (e *Engine) Rerun(sc store.Scope, rq RerunRequest) (*RunSummary, error) {
	orig, err := e.finishedRun(rq.Run)
	if err != nil {
		return nil, err
	}
	plan, err := planRerun(orig, rq.starts(), rq.Failed)
	if err != nil {
		return nil, err
	}
	var draft *Draft
	switch {
	case orig.Draft != nil && rq.DraftSecrets == nil:
		return nil, fmt.Errorf("%w: run #%d is a draft run: say whether its steps may read secrets", ErrConflict, orig.Number)
	case orig.Draft == nil && rq.DraftSecrets != nil:
		return nil, fmt.Errorf("%w: run #%d is not a draft run", ErrConflict, orig.Number)
	case orig.Draft != nil:
		draft = &Draft{Text: orig.Draft.Text, Hash: orig.Draft.Hash, Secrets: *rq.DraftSecrets}
	}
	if err := checkLibraries(orig.Pipeline, orig.Source); err != nil {
		return nil, err
	}
	// The limit may have been lowered since the run was made.
	if ps := e.CheckRunLimits(orig.Pipeline); len(ps) > 0 {
		return nil, ps
	}
	// The same trigger, but started by whoever asked, so that approvals
	// after the step are not theirs to approve if self-approval is off.
	trig, src := orig.Trigger, orig.Source
	trig.Actor = rq.Actor
	rerun := &Rerun{Of: orig.ID, OfNumber: orig.Number, From: plan.From[0]}
	requires := 0
	if len(plan.From) > 1 {
		// Servers that do not know the list would read a re-run from the
		// first step alone: they leave this run to one that does.
		rerun.Froms, requires = plan.From, schemaFlow
	}
	runID := ids.New("run")
	err = e.runTx(sc, runID, true, func(c *cmd) error {
		var number int
		if err := c.tx.QueryRow(`INSERT INTO run_counters(project, last) VALUES(?, 1)
			ON CONFLICT(project) DO UPDATE SET last = run_counters.last + 1 RETURNING last`, orig.Project).Scan(&number); err != nil {
			return err
		}
		var prSecrets *bool
		if trig.Event == pipeline.EventPullRequest {
			// A pull-request run's re-run may read secrets only if the
			// original could: it runs the same code.
			allowed := orig.PullRequestSecrets
			prSecrets = &allowed
		}
		poolRequires := 0
		if e.knows(schemaPools) && e.buildPoolsConfigured() {
			poolRequires = schemaPools // as in CreateRun
		}
		c.emit(RunCreated, Payload{Project: orig.Project, Number: number, Pipeline: c.e.withStoreRequires(orig.Pipeline), Trigger: &trig, Source: &src,
			Draft: draft, Rerun: rerun, Restricted: orig.restrictedEvent(), PullRequestSecrets: prSecrets, SelfApproval: c.e.selfApprovalNow(), Requires: max(poolRequires, requires)})
		for _, id := range plan.Reuse {
			s := orig.Steps[id]
			from := &Reused{Run: orig.ID, Number: orig.Number, Attempt: s.Attempt, DecidedAt: s.DecidedAt}
			if s.ReusedFrom != "" {
				from.Run, from.Number, from.Attempt = s.ReusedFrom, s.ReusedNumber, s.ReusedAttempt
			}
			p := Payload{Step: id, Outcome: string(s.Status), Outputs: s.Outputs, Reused: from, Actor: s.DecidedBy, Comment: s.Comment}
			switch s.Status {
			case StepSkippedS:
				p.SkipKind, p.Reason = s.SkipKind, s.Error
			case StepFailed:
				p.Allowed, p.Reason = true, s.Error
			}
			if len(s.Approvals) > 1 {
				p.Approvals, p.Requires = s.Approvals, schemaParity2 // the people who approved are kept with the decision
			}
			c.emit(StepReused, p)
		}
		c.advance()
		return nil
	})
	if err != nil {
		return nil, err
	}
	return e.runSummary(runID)
}

// describe fills in what a plan says about the steps it reuses and the
// approvals that ask again.
func (plan *RerunPlan) describe(orig *RunState) {
	for _, id := range plan.Run {
		if def := orig.Pipeline.Step(id); def.WaitsForPerson() {
			plan.Approvals = append(plan.Approvals, id)
		} else if def.IsDeploy() {
			plan.Deployment = true
		}
	}
	for _, id := range plan.Reuse {
		s, def := orig.Steps[id], orig.Pipeline.Step(id)
		ri := ReusedInfo{ID: id, Kind: def.Kind, Status: s.Status, DecidedBy: s.DecidedBy, DecidedAt: s.DecidedAt, Outputs: s.Outputs}
		for _, a := range s.Approvals {
			ri.Approvers = append(ri.Approvers, a.Actor)
		}
		plan.Reused = append(plan.Reused, ri)
	}
}

// checkDeployReuse refuses to reuse a deploy step that did not succeed, or
// whose deployment something that runs again belongs to.
func checkDeployReuse(orig *RunState, plan RerunPlan, named string, advise bool) error {
	for _, id := range plan.Reuse {
		def := orig.Pipeline.Step(id)
		if !def.IsDeployKind() || orig.Steps[id].Status == StepSkippedS {
			continue
		}
		if orig.Steps[id].Status != StepSucceeded {
			return fmt.Errorf("%w: cannot re-run from %s: deploy step %s did not succeed in run #%d, so it cannot be reused; %s",
				ErrConflict, named, id, orig.Number, rerunInstead(orig, id, advise))
		}
		for _, m := range orig.Pipeline.DeploymentScope(id) {
			if m != id && slices.Contains(plan.Run, m) {
				return fmt.Errorf("%w: cannot re-run from %s: it would run %s again, which belongs to deployment %s that run #%d made and this run would reuse; "+
					"%s so that the deployment is made again", ErrConflict, named, m, id, orig.Number, rerunInstead(orig, id, advise))
			}
		}
	}
	return nil
}
