package engine

import (
	"errors"
	"fmt"
	"strings"

	"github.com/jk-magic-creations/launchway/internal/change"
	"github.com/jk-magic-creations/launchway/internal/pipeline"
	"github.com/jk-magic-creations/launchway/internal/store"
)

// How a change ended (docs/guide/changes.md): the verification of the Launch, a rollback, a breach found by a watch.

// changeVerified adds the verdict of a verification of a deployment to its change. A pass moves the change to watching
// (the Launch is out and being looked at); a fail marks it failed, and the deployment's own end, a rollback or not, closes it.
func (c *cmd) changeVerified(ev Event, def *pipeline.Step) {
	d := c.st.Steps[def.Deployment]
	if d == nil || !d.Dep.Opened() {
		return
	}
	depID, stepID, e, at := d.Dep.ID, ev.Data.Step, c.e, ev.At
	passed := ev.Data.Outcome == string(StepSucceeded)
	summary := nonEmpty(ev.Data.Outputs["summary"], ev.Data.Reason)
	c.after(func() { e.recordVerification(depID, stepID, passed, summary, at) })
}

func (e *Engine) recordVerification(depID, stepID string, passed bool, summary string, at int64) {
	sc, cs := e.scope0(), e.Changes()
	rec, err := cs.ForDeployment(sc, depID)
	if err != nil {
		if !errors.Is(err, store.ErrNotFound) {
			e.log.Error("finding the change of a verified deployment", "deployment", depID, "err", err)
		}
		return
	}
	status, kind := "failed", "verification_failed"
	if passed {
		status, kind = "passed", "verified"
	}
	if _, err := cs.Update(sc, rec.ID, at, func(x *store.Change) error {
		if !store.ChangeOpen(x.State) {
			return errChangeUnchanged
		}
		x.Evidence.Steps = append(x.Evidence.Steps, store.StepFact{Step: stepID, Kind: "verify", Status: status, Detail: clipText(summary, 300)})
		switch {
		case !passed:
			x.Result, x.ResultDetail = store.ChangeResultFailed, clipText("the verification "+stepID+" failed: "+summary, 500)
		case x.State == store.ChangeImplementing:
			x.State = store.ChangeWatching
		}
		return nil
	}); err != nil {
		if !errors.Is(err, errChangeUnchanged) {
			e.log.Error("recording a verification on a change", "change", rec.ID, "err", err)
		}
		return
	}
	e.changeEvent(rec.ID, at, kind, "", clipText(summary, 500))
	if !passed {
		if out, err := cs.Get(sc, rec.ID); err == nil {
			e.incidentFromChange(out, store.IncidentFromVerification, "the verification "+stepID+" failed: "+clipText(summary, 500), at)
		}
	}
}

// ChangeWatchBreach marks the change of a deployment as having a problem found after it launched (a breach of its watch): the
// change failed, and says what, and an incident is opened for it. It is how a watch phase tells the record. It reports the
// change it marked, or ErrNotFound if the deployment has none.
func (e *Engine) ChangeWatchBreach(depID, detail string) (store.Change, error) {
	rec, err := e.Changes().ForDeployment(e.scope0(), depID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return rec, fmt.Errorf("%w: a change for deployment %s", ErrNotFound, depID)
		}
		return rec, err
	}
	now := e.now().UnixMilli()
	out := e.markCaused(rec, detail, now)
	e.incidentFromChange(out, store.IncidentFromWatch, detail, now)
	return out, nil
}

// markCaused marks a change as having caused trouble found after it launched: its result is caused_incident, and it counts
// as a failure. A change that has already failed or been rolled back is left as it is. A change that closed clean is closed
// failed instead: the Launch outlived its own check and a fault was found in it.
func (e *Engine) markCaused(rec store.Change, detail string, now int64) store.Change {
	sc, cs := e.scope0(), e.Changes()
	out, err := cs.Update(sc, rec.ID, now, func(x *store.Change) error {
		switch {
		case x.Result == store.ChangeResultFailed || x.Result == store.ChangeResultRolledBack || x.Result == store.ChangeResultCausedIssue:
			return errChangeUnchanged
		case !store.ChangeOpen(x.State) && x.State != store.ChangeClosedSuccess:
			return errChangeUnchanged
		}
		x.Result, x.ResultDetail = store.ChangeResultCausedIssue, clipText(detail, 500)
		if x.State == store.ChangeClosedSuccess {
			x.State = store.ChangeClosedFailed
		}
		return nil
	})
	if errors.Is(err, errChangeUnchanged) {
		return rec
	}
	if err != nil {
		e.log.Error("marking a change as having caused trouble", "change", rec.ID, "err", err)
		return rec
	}
	e.changeEvent(out.ID, now, "breach", "", detail)
	return out
}

// changeRestored is called when a rollback run opens its deployment. The changes whose Launches it undoes are closed as
// rolled back, each pointing at the rollback's Flight; and the rollback itself gets a short record of its own, an emergency
// that needs no Clearance (a rollback never waits for a board) and carries the reason the person gave. The Environment's
// own rollback review stays the review.
func (c *cmd) changeRestored(def *pipeline.Step, env Environment, depID string) {
	if !c.e.knows(schemaChanges) {
		return
	}
	st, r := c.st, def.Restore
	pci := false
	project, comp := "", ""
	if c.e.knows(schemaInventory) {
		var err error
		if project, comp, err = c.e.wall.inventory.FlightProject(c.e.scope0(), st.Project); err == nil {
			pci, _ = c.e.projectPCI(project)
		}
	}
	var undone []string
	undone = append(undone, r.From.Deployment)
	for _, rv := range r.Reverts {
		if rv.Deployment != r.From.Deployment {
			undone = append(undone, rv.Deployment)
		}
	}
	e, now, runID := c.e, c.now, st.ID
	var child *store.Change
	if mode := env.changeMode(pci); mode != change.ModeNone {
		child = &store.Change{ID: changeID(st.ID, def.ID), Provider: store.ChangeProviderBuiltin, Project: project, Repository: st.Project, ComponentID: comp,
			Environment: env.Name, Service: def.Service, Tier: env.tier(), RunID: st.ID, RunNumber: st.Number, StepID: def.ID, DeploymentID: depID,
			Version: r.To.Version, PreviousVersion: r.From.Version, Summary: fmt.Sprintf("Roll back %s in %s from %s to %s", def.Service, env.Name, r.From.Version, r.To.Version),
			Why: clipText(r.Reason, 500), Type: store.ChangeTypeEmergency, Mode: mode, Receipt: true, State: store.ChangeImplementing, Starter: r.Actor,
			Authors: []string{r.Actor}, EmergencyReason: clipText(r.Reason, 1000), EmergencyBy: r.Actor, BackOut: "Roll forward to " + r.From.Version, Source: store.ChangeSourceLaunch,
			CreatedBy: r.Actor, CreatedAt: now, UpdatedAt: now,
			Evidence: store.ChangeEvidence{Facts: store.ChangeFacts{Tests: "none", Paths: []string{}, Kinds: []string{}}}}
	}
	c.after(func() { e.recordRollback(undone, runID, r.Actor, r.Reason, child, now) })
}

func (e *Engine) recordRollback(undone []string, runID, actor, reason string, child *store.Change, now int64) {
	sc, cs := e.scope0(), e.Changes()
	for _, depID := range undone {
		rec, err := cs.ForDeployment(sc, depID)
		if err != nil {
			if !errors.Is(err, store.ErrNotFound) {
				e.log.Error("finding the change a rollback undoes", "deployment", depID, "err", err)
			}
			continue
		}
		if _, err := cs.Update(sc, rec.ID, now, func(x *store.Change) error {
			if x.State == store.ChangeClosedRolledBack || x.State == store.ChangeCancelled {
				return errChangeUnchanged
			}
			x.State, x.Result, x.RollbackRun, x.ClosedAt = store.ChangeClosedRolledBack, store.ChangeResultRolledBack, runID, now
			x.ResultDetail = clipText("rolled back by "+actor+": "+reason, 500)
			return nil
		}); err != nil {
			if !errors.Is(err, errChangeUnchanged) {
				e.log.Error("closing the change a rollback undoes", "change", rec.ID, "err", err)
			}
			continue
		}
		e.changeEvent(rec.ID, now, "rolled_back", actor, strings.TrimSpace(reason))
	}
	if child == nil {
		return
	}
	if _, err := cs.Insert(sc, *child); err != nil {
		e.log.Error("writing the change record of a rollback", "change", child.ID, "err", err)
		return
	}
	e.changeEvent(child.ID, now, "opened", actor, child.Summary+": "+reason)
}
