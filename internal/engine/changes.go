package engine

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jk-magic-creations/launchway/internal/pipeline"
	"github.com/jk-magic-creations/launchway/internal/store"
)

// Change records, as the engine makes them (docs/guide/changes.md). A Launch to an Environment whose change setting is
// record or required makes a record before it moves: what, why, who and the evidence. The record is written after the
// command's transaction commits (the store is the one place with SQL, and it has a transaction of its own); the gate
// reads it, so that a Launch whose record cannot be read is held, not let through.

// Changes is the store of change records. Its methods take the scope InventoryScope gives.
func (e *Engine) Changes() *store.Changes { return store.NewChanges(e.wall.env) }

// changeID is the record's id for a deploy step of a run: the same every time the command is tried, so that a record is
// made once.
func changeID(runID, stepID string) string {
	h := sha256.Sum256([]byte(runID + "/" + stepID))
	return "chg_" + hex.EncodeToString(h[:8])
}

// changeBusinessHours are the hours (in the Environment's window zone, else UTC) outside which a Launch is a risk factor.
const changeBusinessStart, changeBusinessEnd = 9, 17

// changeGateWord says what the gate decided.
type changeGateWord int

const (
	changeProceed changeGateWord = iota // go on to take the lock and open the deployment
	changeStop                          // the step failed, or waits: stop here
)

// changeGate is the change management of a Launch. It runs in startDeploy once the lock is free and the policies have
// judged the run. It returns the record the Launch belongs to (nil when the Environment asks for none) and whether
// startDeploy must stop.
func (c *cmd) changeGate(id string, def *pipeline.Step, env Environment, u unit, version string) (*store.Change, changeGateWord) {
	if !c.e.knows(schemaChanges) {
		return nil, changeProceed
	}
	st := c.st
	pci, err := c.e.projectPCI(st.Project)
	if err != nil {
		c.e.log.Warn("the change gate could not read the Project; the Launch is held back", "project", st.Project, "err", err)
		c.failStep(id, "the Project's change rules could not be read just now, so the Launch is held back; try again in a moment")
		return nil, changeStop
	}
	mode := env.changeMode(pci)
	if mode == "none" {
		return nil, changeProceed
	}
	sc, cs := c.e.scope0(), c.e.Changes()
	chID := changeID(st.ID, id)
	rec, err := cs.Get(sc, chID)
	switch {
	case err == nil:
		return c.changeResumed(id, rec)
	case !errors.Is(err, store.ErrNotFound):
		c.e.log.Warn("the change gate could not read the change record; the Launch is held back", "change", chID, "err", err)
		c.failStep(id, "the change record could not be read just now, so the Launch is held back; try again in a moment")
		return nil, changeStop
	}
	ch, err := c.newChange(chID, id, def, env, u, version, mode)
	if err != nil {
		c.e.log.Warn("the change gate could not read what it needs; the Launch is held back", "err", err)
		c.failStep(id, "what the change record needs could not be read just now, so the Launch is held back; try again in a moment")
		return nil, changeStop
	}
	return c.decideChange(id, ch, env)
}

// changeResumed handles a Launch whose record already exists: the command is tried again, or a Clearance came.
func (c *cmd) changeResumed(id string, rec store.Change) (*store.Change, changeGateWord) {
	switch rec.State {
	case store.ChangeImplementing, store.ChangeScheduled, store.ChangeWatching:
		return &rec, changeProceed
	case store.ChangeCancelled, store.ChangeClosedFailed, store.ChangeClosedRolledBack, store.ChangeClosedSuccess:
		c.failStep(id, fmt.Sprintf("the change %s is %s, so this Launch does not go ahead; start a new Flight", rec.ID, strings.ReplaceAll(rec.State, "_", " ")))
		return nil, changeStop
	}
	return &rec, changeStop // still waiting for a Clearance: nothing to do until it comes
}

// newChange builds the record of a Launch about to happen: what, why, who and the evidence.
func (c *cmd) newChange(chID, stepID string, def *pipeline.Step, env Environment, u unit, version, mode string) (*store.Change, error) {
	st := c.st
	t := st.Trigger
	prev, err := c.previous(u)
	if err != nil {
		return nil, err
	}
	people, err := c.e.Changes().People(c.e.scope0())
	if err != nil {
		return nil, err
	}
	ev, err := c.changeEvidence(stepID, env, u)
	if err != nil {
		return nil, err
	}
	project, comp := "", ""
	if c.e.knows(schemaInventory) {
		if project, comp, err = c.e.wall.inventory.FlightProject(c.e.scope0(), st.Project); err != nil {
			return nil, err
		}
	}
	ch := &store.Change{ID: chID, Provider: store.ChangeProviderBuiltin, Project: project, Repository: st.Project, ComponentID: comp, Environment: env.Name, Service: u.service, Tier: env.tier(),
		RunID: st.ID, RunNumber: st.Number, StepID: stepID, Version: version, CommitSHA: t.SHA, Branch: t.Branch,
		Summary: fmt.Sprintf("Launch %s %s to %s", st.Project, version, env.Name), Why: clipText(t.Message, 500),
		Type: store.ChangeTypeNormal, Mode: mode, Receipt: mode == "record" || people <= 1, State: store.ChangeAssess,
		Starter: t.Actor, Authors: changeAuthors(t), Evidence: ev, Source: store.ChangeSourceLaunch, CreatedBy: t.Actor,
		CreatedAt: c.now, UpdatedAt: c.now}
	if prev != nil {
		ch.PreviousVersion = prev.Version
		ch.BackOut = "Roll back to " + prev.Version + " (the Launch before this one)"
	}
	return ch, nil
}

// changeAuthors are the people who made the change as far as the Flight knows: the commit's author and who started it.
func changeAuthors(t Trigger) []string {
	out := []string{}
	seen := map[string]bool{}
	for _, a := range []string{t.Author, t.Actor} {
		a = strings.TrimSpace(a)
		if a != "" && !seen[strings.ToLower(a)] {
			seen[strings.ToLower(a)] = true
			out = append(out, a)
		}
	}
	return out
}

// changeEvidence reads what the Flight's earlier steps reported, and the history of the service here.
func (c *cmd) changeEvidence(stepID string, env Environment, u unit) (store.ChangeEvidence, error) {
	st := c.st
	ev := store.ChangeEvidence{Facts: store.ChangeFacts{Tests: "none", Paths: []string{}, Kinds: []string{}}}
	tested := false
	for _, id := range st.Order {
		s, def := st.Steps[id], st.Pipeline.Step(id)
		if id == stepID || s == nil || def == nil || !(s.Status == StepSucceeded || s.Status == StepFailed) {
			continue
		}
		fact := store.StepFact{Step: id, Kind: def.Kind, Status: string(s.Status)}
		if e := s.Evidence; e != nil {
			if e.Tests != nil {
				tested = true
				ev.Facts.TestsFailed += e.Tests.Failed + e.Tests.Errored
				fact.Detail = fmt.Sprintf("%d tests, %d failed", e.Tests.Total, e.Tests.Failed+e.Tests.Errored)
			}
			if e.Findings != nil {
				ev.Facts.FindingsCritical += e.Findings.Critical
				ev.Facts.FindingsHigh += e.Findings.High
				if fact.Detail == "" {
					fact.Detail = fmt.Sprintf("%d findings (%d critical, %d high)", e.Findings.Total, e.Findings.Critical, e.Findings.High)
				}
			}
		}
		ev.Steps = append(ev.Steps, fact)
	}
	switch {
	case tested && ev.Facts.TestsFailed == 0:
		ev.Facts.Tests = "passed"
	case tested:
		ev.Facts.Tests = "failed"
	}
	cs, sc := c.e.Changes(), c.e.scope0()
	f, err := cs.Failures(sc, "", st.Project, c.now-90*24*60*60*1000)
	if err != nil {
		return ev, err
	}
	if f.Changes > 0 {
		ev.Facts.ChangeFailRate = float64(f.Failed) / float64(f.Changes)
	}
	if ev.Facts.CleanLaunches, err = cs.CleanStreak(sc, st.Project, env.Name, 5); err != nil {
		return ev, err
	}
	ev.Facts.OutsideBusinessHours = outsideBusinessHours(time.UnixMilli(c.now), env)
	if h := c.e.changeRange; h != nil {
		if r, ok := h(st.Project, st.Trigger.SHA, c.prevCommit(u)); ok {
			ev.Facts.FilesChanged, ev.Facts.Paths, ev.Facts.KnownRange = r.Files, r.Paths, true
			ev.Facts.PlanDestroy = r.PlanDestroy
			ev.Facts.Kinds = r.Kinds
		}
	}
	return ev, nil
}

// prevCommit is the commit the unit last launched, if the engine knows it.
func (c *cmd) prevCommit(u unit) string {
	var sha string
	_ = c.tx.QueryRow(`SELECT d.commit_sha FROM environment_state s JOIN deployments d ON d.id = s.current_deployment
		WHERE s.environment = ? AND s.project = ? AND s.service = ?`, u.env, u.project, u.service).Scan(&sha)
	return sha
}

// ChangeRange is what a hook can say about the commits of a change: how many files, which paths, which kinds of thing
// they touch (such as database), how many resources an infrastructure plan destroys.
type ChangeRange struct {
	Files       int
	Paths       []string
	Kinds       []string
	PlanDestroy int
	Authors     []string // everyone who wrote a commit in the range, by verified e-mail where known
}

// SetChangeRange sets the hook that reads the commits of a change (the Project, the commit launched and the commit
// the Environment ran before, which may be empty). Without it a change is judged on what the Flight knows, and says
// so (known_range is false).
func (e *Engine) SetChangeRange(f func(project, to, from string) (ChangeRange, bool)) {
	e.changeRange = f
}

func outsideBusinessHours(at time.Time, env Environment) bool {
	loc := time.UTC
	if env.Window != nil && env.Window.Zone != "" {
		if l, err := time.LoadLocation(env.Window.Zone); err == nil {
			loc = l
		}
	}
	at = at.In(loc)
	if wd := at.Weekday(); wd == time.Saturday || wd == time.Sunday {
		return true
	}
	return at.Hour() < changeBusinessStart || at.Hour() >= changeBusinessEnd
}

// decideChange says what happens to a new change: it goes on, or waits for a Clearance. The record is written when the
// command commits.
func (c *cmd) decideChange(id string, ch *store.Change, env Environment) (*store.Change, changeGateWord) {
	ch.State = store.ChangeImplementing
	return ch, changeProceed
}

// changeLaunched finishes a change whose Launch has opened a deployment: the record gets the deployment and its
// timeline its first entries.
func (c *cmd) changeLaunched(ch *store.Change, depID string) {
	if ch == nil {
		return
	}
	rec, now, e := *ch, c.now, c.e
	rec.DeploymentID = depID
	c.after(func() {
		sc, cs := e.scope0(), e.Changes()
		if _, err := cs.Insert(sc, rec); err != nil {
			e.log.Error("writing a change record", "change", rec.ID, "err", err)
			return
		}
		_, err := cs.Update(sc, rec.ID, now, func(x *store.Change) error {
			x.DeploymentID = depID
			if x.State == store.ChangeAssess || x.State == store.ChangeDraft {
				x.State = store.ChangeImplementing
			}
			return nil
		})
		if err != nil {
			e.log.Error("updating a change record", "change", rec.ID, "err", err)
			return
		}
		e.changeEvent(rec.ID, now, "opened", rec.Starter, rec.Summary)
	})
}

// changeEvent adds an entry to a change's timeline; a failure is logged, never fatal, because the record is evidence
// and the Launch has happened.
func (e *Engine) changeEvent(id string, at int64, kind, actor, detail string) {
	if err := e.Changes().AddEvent(e.scope0(), id, store.ChangeEvent{At: at, Kind: kind, Actor: actor, Detail: detail}); err != nil {
		e.log.Error("adding to a change's timeline", "change", id, "err", err)
	}
}

// changeStepEnds closes the record of a deploy step that ended without opening a deployment (it was cancelled,
// skipped or failed first).
func (c *cmd) changeStepEnds() {
	if !c.e.knows(schemaChanges) {
		return
	}
	for _, ev := range c.events {
		switch ev.Type {
		case StepCanceled, StepSkipped, StepFinished:
		default:
			continue
		}
		def := c.st.Pipeline.Step(ev.Data.Step)
		s := c.st.Steps[ev.Data.Step]
		if def == nil || s == nil || !def.IsDeploy() || s.Dep.Opened() {
			continue
		}
		if ev.Type == StepFinished && ev.Data.Outcome == string(StepSucceeded) {
			continue
		}
		chID, reason, e, at := changeID(c.st.ID, ev.Data.Step), nonEmpty(ev.Data.Reason, string(ev.Type)), c.e, ev.At
		c.after(func() { e.cancelChange(chID, at, reason) })
	}
}

// cancelChange ends an open change that never launched.
func (e *Engine) cancelChange(chID string, at int64, reason string) {
	sc, cs := e.scope0(), e.Changes()
	var was string
	_, err := cs.Update(sc, chID, at, func(x *store.Change) error {
		if !store.ChangeOpen(x.State) || x.DeploymentID != "" {
			return errChangeUnchanged
		}
		was = x.State
		x.State, x.Result, x.ResultDetail, x.ClosedAt = store.ChangeCancelled, store.ChangeResultCancelled, clipText(reason, 500), at
		return nil
	})
	switch {
	case err == nil:
		e.changeEvent(chID, at, "cancelled", "", fmt.Sprintf("%s: %s", was, reason))
	case errors.Is(err, errChangeUnchanged), errors.Is(err, store.ErrNotFound):
	default:
		e.log.Error("cancelling a change record", "change", chID, "err", err)
	}
}

var errChangeUnchanged = errors.New("the change is not open")

// changeClosed records how a deployment ended on the change it belongs to.
func (c *cmd) changeClosed(ev Event) {
	if !c.e.knows(schemaChanges) || ev.Data.Deploy == nil {
		return
	}
	depID, verdict, at, e := ev.Data.Deploy.ID, ev.Data.Deploy.Verdict, ev.At, c.e
	c.after(func() { e.closeChange(depID, verdict, at) })
}

// closeChange ends the change of a deployment with the deployment's verdict. A change that is still watching is closed
// by the watch (see changeWatch).
func (e *Engine) closeChange(depID, verdict string, at int64) {
	sc, cs := e.scope0(), e.Changes()
	rec, err := cs.ForDeployment(sc, depID)
	if err != nil {
		if !errors.Is(err, store.ErrNotFound) {
			e.log.Error("finding the change of a deployment", "deployment", depID, "err", err)
		}
		return
	}
	state, result := store.ChangeClosedSuccess, store.ChangeResultSucceeded
	switch verdict {
	case VerdictFailed, VerdictRollbackFailed:
		state, result = store.ChangeClosedFailed, store.ChangeResultFailed
	case VerdictRolledBack:
		state, result = store.ChangeClosedRolledBack, store.ChangeResultRolledBack
	case VerdictAbandoned:
		state, result = store.ChangeCancelled, store.ChangeResultAbandoned
	}
	if _, err := cs.Update(sc, rec.ID, at, func(x *store.Change) error {
		if !store.ChangeOpen(x.State) {
			return errChangeUnchanged
		}
		x.State, x.Result, x.ClosedAt = state, result, at
		return nil
	}); err != nil {
		if !errors.Is(err, errChangeUnchanged) {
			e.log.Error("closing a change record", "change", rec.ID, "err", err)
		}
		return
	}
	e.changeEvent(rec.ID, at, "closed", "", "the Launch ended "+strings.ReplaceAll(verdict, "_", " "))
}

// projectPCI says whether a Project is in the scope of card-data rules. A Project the inventory does not know is not.
// An error is returned for the caller to fail closed on.
func (e *Engine) projectPCI(project string) (bool, error) {
	if !e.knows(schemaInventory) {
		return false, nil
	}
	svc, err := e.wall.inventory.Service(e.scope0(), project)
	switch {
	case err == nil:
		return svc.PCIScope, nil
	case errors.Is(err, store.ErrNotFound):
		return false, nil
	}
	return false, err
}
