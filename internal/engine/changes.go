package engine

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/jk-magic-creations/launchway/internal/change"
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
	held := func(why string, err error) (*store.Change, changeGateWord) {
		c.e.log.Warn("the change gate could not read what it needs; the Launch is held back", "project", st.Project, "why", why, "err", err)
		c.failStep(id, why+" could not be read just now, so the Launch is held back; try again in a moment")
		return nil, changeStop
	}
	project, comp := "", ""
	if c.e.knows(schemaInventory) {
		var err error
		if project, comp, err = c.e.wall.inventory.FlightProject(c.e.scope0(), st.Project); err != nil {
			return held("the Project of the Repository", err)
		}
	}
	pci, err := c.e.projectPCI(project)
	if err != nil {
		return held("the Project's change rules", err)
	}
	mode := env.changeMode(pci)
	hold, err := c.e.launchHold(env, time.UnixMilli(c.now))
	if err != nil {
		return held("the calendar of windows and freezes", err)
	}
	if mode == change.ModeNone {
		if hold == nil {
			return nil, changeProceed
		}
		mode = change.ModeRecord // a Launch that waits needs a record to wait in
	}
	sc, cs := c.e.scope0(), c.e.Changes()
	chID := changeID(st.ID, id)
	rec, err := cs.Get(sc, chID)
	switch {
	case err == nil:
		return c.changeResumed(id, rec, env, hold)
	case !errors.Is(err, store.ErrNotFound):
		return held("the change record", err)
	}
	ch, err := c.newChange(chID, id, env, u, version, mode, project, comp)
	if err != nil {
		return held("what the change record needs", err)
	}
	return c.decideChange(id, ch, env, pci, hold)
}

// changeResumed handles a Launch whose record already exists: the command is tried again, a Clearance came, or a hold is over.
// A cleared change still meets its window and its freeze; an emergency does not.
func (c *cmd) changeResumed(id string, rec store.Change, env Environment, hold *ChangeHold) (*store.Change, changeGateWord) {
	switch rec.State {
	case store.ChangeImplementing, store.ChangeScheduled, store.ChangeWatching:
		// A freeze holds a change in every state it can be in when its Launch is about to go. Only an emergency an administrator
		// declared goes through one.
		if hold != nil && !(rec.Type == store.ChangeTypeEmergency && rec.EmergencyBy != "") {
			if rec.State == store.ChangeScheduled && c.st.Steps[id].Status == StepWaitingS && c.st.Steps[id].WaitKind == WaitChange {
				return &rec, changeStop // already waiting for it
			}
			return c.holdChange(id, &rec, env, hold, true)
		}
		return &rec, changeProceed
	case store.ChangeCancelled, store.ChangeClosedFailed, store.ChangeClosedRolledBack, store.ChangeClosedSuccess:
		c.failStep(id, fmt.Sprintf("the change %s is %s, so this Launch does not go ahead; start a new Flight", rec.ID, strings.ReplaceAll(rec.State, "_", " ")))
		return nil, changeStop
	}
	return &rec, changeStop // still waiting for a Clearance: nothing to do until it comes
}

// newChange builds the record of a Launch about to happen: what, why, who and the evidence.
func (c *cmd) newChange(chID, stepID string, env Environment, u unit, version, mode, project, comp string) (*store.Change, error) {
	st := c.st
	t := st.Trigger
	prev, err := c.previous(u)
	if err != nil {
		return nil, err
	}
	ev, err := c.changeEvidence(stepID, env, u)
	if err != nil {
		return nil, err
	}
	ch := &store.Change{ID: chID, Provider: store.ChangeProviderBuiltin, Project: project, Repository: st.Project, ComponentID: comp, Environment: env.Name, Service: u.service, Tier: env.tier(),
		RunID: st.ID, RunNumber: st.Number, StepID: stepID, Version: version, CommitSHA: t.SHA, Branch: t.Branch,
		Summary: fmt.Sprintf("Launch %s %s to %s", st.Project, version, env.Name), Why: clipText(t.Message, 500),
		Type: store.ChangeTypeNormal, Mode: mode, Receipt: mode == change.ModeRecord, State: store.ChangeAssess,
		Starter: t.Actor, Authors: withCommitAuthors(changeAuthors(t), ev), Evidence: ev, Source: store.ChangeSourceLaunch, CreatedBy: t.Actor,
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
		if id == stepID || s == nil || def == nil {
			continue
		}
		if s.Status == StepSkippedS && isCheckStepID(id) {
			// A check left out of the Flight did not look: the change was not checked by it.
			ev.Facts.ScansCouldNotRun = append(ev.Facts.ScansCouldNotRun, id)
			continue
		}
		if !(s.Status == StepSucceeded || s.Status == StepFailed) {
			continue
		}
		fact := store.StepFact{Step: id, Kind: def.Kind, Status: string(s.Status)}
		// A check that failed without the could-not-run exit (it failed with exit 1, or ran out of time) did no work either.
		failedCheck := s.Status == StepFailed && isCheckStepID(id) && !couldNotRunStep(s, def)
		if failedCheck {
			ev.Facts.ScansCouldNotRun = append(ev.Facts.ScansCouldNotRun, id)
			_, fact.Detail = notRunReason(s, def)
			fact.Detail = "could not run: " + fact.Detail
		} else if couldNotRunStep(s, def) && (def.Reports != nil && len(def.Reports.Findings) > 0 || isCheckStepID(id) || isUnreadAudit(def)) {
			ev.Facts.ScansCouldNotRun = append(ev.Facts.ScansCouldNotRun, id)
			_, fact.Detail = couldNotRunReason(s)
			fact.Detail = "could not run: " + fact.Detail
		}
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
	if h := c.e.changeRangeHook(); h != nil {
		if r, ok := h(st.Project, st.Trigger.SHA, c.prevCommit(u)); ok {
			ev.Facts.FilesChanged, ev.Facts.Paths, ev.Facts.KnownRange = r.Files, r.Paths, !r.Partial
			ev.Facts.PlanDestroy = r.PlanDestroy
			ev.Facts.Kinds = r.Kinds
			if r.Partial {
				ev.Facts.RangeNote = "only part of the history could be read (" + r.Note + "), so the commits are treated as unknown"
			}
			c.mapAuthors(&ev, r.Authors)
		} else {
			ev.Facts.RangeNote = "the commits could not be read from the Repository, so they are treated as unknown"
		}
	} else {
		ev.Facts.RangeNote = "this server reads no commits, so they are treated as unknown"
	}
	ev.Facts.PlanDestroy += c.plannedDestroys()
	return ev, nil
}

// prevCommit is the commit the unit last launched, if the engine knows it.
func (c *cmd) prevCommit(u unit) string {
	sha, _ := c.e.Changes().LastCommit(c.e.scope0(), u.env, u.project, u.service)
	return sha
}

// ChangeRange is what a hook can say about the commits of a change: how many files, which paths, which kinds of thing
// they touch (such as database), how many resources an infrastructure plan destroys.
type ChangeRange struct {
	Files       int
	Paths       []string
	Kinds       []string
	PlanDestroy int
	Authors     []CommitAuthor // everyone who wrote or committed a commit in the range, or is named as a co-author
	// Partial says the history was longer than could be read (Note says by how much): what was read is not the whole range,
	// so the change is judged as if the range were unknown.
	Partial bool
	Note    string
}

// CommitAuthor is a commit's author as Git records them.
type CommitAuthor struct {
	Name  string
	Email string
}

// SetChangeRange sets the hook that reads the commits of a change (the Project, the commit launched and the commit
// the Environment ran before, which may be empty). Without it a change is judged on what the Flight knows, and says
// so (known_range is false).
func (e *Engine) SetChangeRange(f func(project, to, from string) (ChangeRange, bool)) {
	if f == nil {
		changeRanges.Delete(e)
		return
	}
	changeRanges.Store(e, f)
}

// changeRanges holds each Engine's hook (kept here, not on the Engine, so that the change code stays in its own files).
var changeRanges sync.Map // *Engine → func(project, to, from string) (ChangeRange, bool)

func (e *Engine) changeRangeHook() func(project, to, from string) (ChangeRange, bool) {
	if f, ok := changeRanges.Load(e); ok {
		return f.(func(project, to, from string) (ChangeRange, bool))
	}
	return nil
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

// changeLaunched finishes a change whose Launch has opened a deployment: the record gets the deployment and its
// timeline its first entries.
func (c *cmd) changeLaunched(ch *store.Change, depID string) {
	if ch == nil {
		return
	}
	rec, tx, cs := *ch, c.storeTx(), c.e.Changes()
	rec.DeploymentID, rec.State = depID, store.ChangeImplementing
	inserted, err := cs.InsertIn(tx, rec)
	if err == nil && !inserted {
		err = cs.LaunchedIn(tx, rec.ID, depID, c.now) // it waited for a Clearance or a window first
	}
	kind, detail := "opened", rec.Summary
	if !inserted {
		kind, detail = "launched", "the Launch went on and opened a deployment"
	}
	if err == nil {
		err = cs.AddEventIn(tx, rec.ID, store.ChangeEvent{At: c.now, Kind: kind, Actor: rec.Starter, Detail: detail})
	}
	if err != nil {
		c.dbFail(err)
	}
}

// storeTx is the command's transaction as the store takes it: the change record is written in it, with the events that make the
// Launch wait or go, so that there is never a Launch without its record or a record of a Launch that did not happen.
func (c *cmd) storeTx() *store.ScopedTx {
	t, err := c.e.bindTx(c.tx, c.scope)
	if err != nil { // the command's transaction was begun for c.scope, so this is a programming error
		panic("engine: a command's transaction is not bound to the command's Organization: " + err.Error())
	}
	return t
}

// changeEvent adds an entry to a change's timeline; a failure is logged, never fatal, because the record is evidence
// and the Launch has happened.
func (e *Engine) changeEvent(id string, at int64, kind, actor, detail string) {
	if err := e.Changes().AddEvent(e.scope0(), id, store.ChangeEvent{At: at, Kind: kind, Actor: actor, Detail: detail}); err != nil {
		e.log.Error("adding to a change's timeline", "change", id, "err", err)
	}
}

// changeStepEvents keeps the records in step with the command's events: a deploy step that ended without opening a
// deployment cancels its record; a verification of a deployment adds its verdict to the record.
func (c *cmd) changeStepEvents() {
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
		if def == nil || s == nil {
			continue
		}
		if ev.Type == StepFinished && def.IsVerify() {
			c.changeVerified(ev, def)
			continue
		}
		if !def.IsDeploy() || s.Dep.Opened() {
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

// closeChange ends the change of a deployment with the deployment's verdict. A verification that failed earlier (the
// result is already failed) keeps the change failed even when the deployment itself was not rolled back.
func (e *Engine) closeChange(depID, verdict string, at int64) {
	sc, cs := e.scope0(), e.Changes()
	rec, err := cs.ForDeployment(sc, depID)
	if err != nil {
		if !errors.Is(err, store.ErrNotFound) {
			e.log.Error("finding the change of a deployment", "deployment", depID, "err", err)
		}
		return
	}
	if _, err := cs.Update(sc, rec.ID, at, func(x *store.Change) error {
		if !store.ChangeOpen(x.State) {
			return errChangeUnchanged
		}
		x.State, x.Result = finalState(verdict, x.Result)
		x.ClosedAt = at
		return nil
	}); err != nil {
		if !errors.Is(err, errChangeUnchanged) {
			e.log.Error("closing a change record", "change", rec.ID, "err", err)
		}
		return
	}
	e.changeEvent(rec.ID, at, "closed", "", "the Launch ended "+strings.ReplaceAll(verdict, "_", " "))
}

// finalState is how a change ends, from how its deployment ended and what was found while it ran (a failed verification
// or a watch breach leaves the result failed or caused_incident).
func finalState(verdict, found string) (state, result string) {
	switch verdict {
	case VerdictFailed, VerdictRollbackFailed:
		return store.ChangeClosedFailed, store.ChangeResultFailed
	case VerdictRolledBack:
		return store.ChangeClosedRolledBack, store.ChangeResultRolledBack
	case VerdictAbandoned:
		return store.ChangeCancelled, store.ChangeResultAbandoned
	}
	if found == store.ChangeResultFailed || found == store.ChangeResultCausedIssue {
		return store.ChangeClosedFailed, found
	}
	return store.ChangeClosedSuccess, store.ChangeResultSucceeded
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

// applyWaitingChange folds deploy.waiting_change: the step waits, holding no lock, for the Clearance its change needs.
func (st *RunState) applyWaitingChange(ev Event, s *StepState) {
	d := ev.Data.Deploy
	s.Status, s.WaitKind = StepWaitingS, WaitChange
	if s.Dep == nil || s.Dep.Opened() {
		s.QueuedAt, s.StartedAt, s.FinishedAt = ev.At, ev.At, 0
	}
	s.Error, s.Deadline = "", 0
	s.Dep = &DeployState{Environment: d.Environment, Service: d.Service, Change: d.Change}
	if st.Status == RunQueued {
		st.Status, st.StartedAt = RunRunning, ev.At
	}
}

// mapAuthors tells which people the commit authors are: by the verified e-mail a person signed in with. Those that are
// known are named on the change; the others are listed as unmapped on the record, with their e-mail, and are matched by it.
func (c *cmd) mapAuthors(ev *store.ChangeEvidence, authors []CommitAuthor) {
	if len(authors) == 0 {
		return
	}
	emails := make([]string, 0, len(authors))
	for _, a := range authors {
		emails = append(emails, a.Email)
	}
	people, err := c.e.Changes().PeopleByEmail(c.e.scope0(), emails)
	if err != nil {
		people = nil // not known: every author is listed unmapped, and the record says so
	}
	for _, a := range authors {
		if u, ok := people[strings.ToLower(a.Email)]; ok {
			ev.Mapped = append(ev.Mapped, store.MappedAuthor{Email: a.Email, User: u})
		} else {
			ev.Unmapped = append(ev.Unmapped, a.Email)
		}
	}
}

// plannedDestroys adds up the resources the infrastructure plans of this Flight say they will destroy.
func (c *cmd) plannedDestroys() int {
	reports, err := c.e.CacReportsOfRun(context.Background(), c.st.ID)
	if err != nil {
		return 0
	}
	n := 0
	for _, r := range reports {
		if r.Kind != CacPlan {
			continue
		}
		var s struct {
			Counts struct {
				Destroy int `json:"destroy"`
			} `json:"counts"`
		}
		if json.Unmarshal([]byte(r.Summary), &s) == nil {
			n += s.Counts.Destroy
		}
	}
	return n
}

// withCommitAuthors adds the commit authors to who made a change: the people they are, and their e-mail, so that a person is
// recognised by either.
func withCommitAuthors(base []string, ev store.ChangeEvidence) []string {
	seen := map[string]bool{}
	for _, a := range base {
		seen[strings.ToLower(a)] = true
	}
	add := func(v string) {
		if v = strings.TrimSpace(v); v != "" && !seen[strings.ToLower(v)] {
			seen[strings.ToLower(v)] = true
			base = append(base, v)
		}
	}
	for _, m := range ev.Mapped {
		add(m.User)
		add(m.Email)
	}
	for _, u := range ev.Unmapped {
		add(u)
	}
	return base
}
