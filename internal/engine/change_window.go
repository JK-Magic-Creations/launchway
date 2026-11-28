package engine

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/jk-magic-creations/launchway/internal/ids"
	"github.com/jk-magic-creations/launchway/internal/pipeline"
	"github.com/jk-magic-creations/launchway/internal/store"
)

// Windows and freezes (docs/guide/changes.md). A Launch to an Environment goes only when its window is open and no freeze is
// in force. Outside the window it waits until the window opens, or is refused if the window says so. In a freeze it waits
// for the freeze to end; only an emergency, declared with a reason by an administrator, goes through one. A Launch that waits
// holds no lock, and its change is in the state scheduled.

// The kinds of hold.
const (
	HoldWindow = "window"
	HoldFreeze = "freeze"
)

// ChangeHold is why a Launch to an Environment may not go now.
type ChangeHold struct {
	Kind   string        `json:"kind"`
	Why    string        `json:"why"`
	Until  int64         `json:"until,omitempty"` // when it ends or opens, Unix milliseconds, if known
	Refuse bool          `json:"refuse,omitempty"`
	Freeze *store.Freeze `json:"freeze,omitempty"`
}

// launchHold says why a Launch to the Environment may not go at the time, or nil. A freeze is looked at first. An error is
// returned for the caller to hold the Launch back on: a calendar that cannot be read lets nothing through.
func (e *Engine) launchHold(env Environment, at time.Time) (*ChangeHold, error) {
	if e.knows(schemaChangeFreezes) {
		f, err := e.Changes().ActiveFreeze(e.scope0(), env.Name, at.UnixMilli())
		switch {
		case err == nil:
			where := "every Environment"
			if f.Environment != "" {
				where = f.Environment
			}
			return &ChangeHold{Kind: HoldFreeze, Freeze: &f, Until: f.EndsAt,
				Why: fmt.Sprintf("a freeze on %s until %s: %s", where, time.UnixMilli(f.EndsAt).UTC().Format("2006-01-02 15:04 MST"), f.Reason)}, nil
		case !errors.Is(err, store.ErrNotFound):
			return nil, err
		}
	}
	if w := env.Window; w != nil && !w.Open(at) {
		h := &ChangeHold{Kind: HoldWindow, Refuse: w.Refuses(), Why: fmt.Sprintf("%s is open only %s", env.Name, w.Describe())}
		if next := w.NextOpen(at); !next.IsZero() {
			h.Until = next.UnixMilli()
		}
		return h, nil
	}
	return nil, nil
}

// ChangeHold says why the Launch of a change may not go now, or nil.
func (e *Engine) ChangeHold(c store.Change) (*ChangeHold, error) {
	env, ok := e.live().envs[c.Environment]
	if !ok {
		return nil, fmt.Errorf("environment %s is not configured on this server, so what holds a Launch to it cannot be told", c.Environment)
	}
	return e.launchHold(env, e.now())
}

// holdChange makes the Launch wait for its window or its freeze: the change is scheduled, the step waits holding no lock, and
// the reason is on the timeline. exists says whether the change is already a record (it waited for a Clearance first).
func (c *cmd) holdChange(id string, ch *store.Change, env Environment, hold *ChangeHold, exists bool) (*store.Change, changeGateWord) {
	if hold.Refuse {
		c.failStep(id, "this Launch is refused: "+hold.Why+", and the window says to refuse a Launch outside it; start the Flight again when it is open")
		return nil, changeStop
	}
	ch.State, ch.Receipt = store.ChangeScheduled, false
	c.emit(DeployWaitingChange, Payload{Step: id, Requires: schemaChangeClearance, Deploy: &DeployEvent{Environment: env.Name, Service: ch.Service, Change: ch.ID}})
	tx, cs, sc := c.storeTx(), c.e.Changes(), c.e.scope0()
	var err error
	if exists {
		err = cs.SetStateIn(sc, tx, ch.ID, store.ChangeScheduled, c.now, store.ChangeImplementing, store.ChangeScheduled)
	} else {
		_, err = cs.InsertIn(sc, tx, *ch)
	}
	if err == nil {
		err = cs.AddEventIn(sc, tx, ch.ID, store.ChangeEvent{At: c.now, Kind: "held", Actor: ch.Starter, Detail: hold.Why})
	}
	if err != nil {
		c.dbFail(err)
	}
	return ch, changeStop
}

// restoreFrozen says whether a rollback must wait: in a freeze a rollback does not go either, unless an administrator asked
// for it with break-glass (the reason a rollback always has is recorded with it). It fails the step, saying so. A calendar that
// cannot be read holds it back.
func (c *cmd) restoreFrozen(id string, def *pipeline.Step, env Environment) bool {
	if !c.e.knows(schemaChangeFreezes) {
		return false
	}
	hold, err := c.e.launchHold(env, time.UnixMilli(c.now))
	switch {
	case err != nil:
		c.e.log.Warn("the calendar of freezes could not be read; the rollback is held back", "err", err)
		c.failStep(id, "the calendar of freezes could not be read just now, so the rollback is held back; ask again in a moment")
		return true
	case hold != nil && hold.Kind == HoldFreeze && !def.Restore.BreakGlass:
		c.failStep(id, "this rollback is refused: "+hold.Why+". An administrator can ask for it again with break-glass, giving the reason; it is then recorded as an emergency")
		return true
	}
	return false
}

// holdsChecked remembers, for each Engine, when it last looked for held Launches whose hold is over.
var holdsChecked sync.Map // *Engine → int64

// openHolds lets the Launches go whose window has opened or whose freeze has ended. Every server does it, a few seconds apart;
// each change is released exactly once, because the change moves on a compare-and-set.
func (e *Engine) openHolds() {
	if !e.knows(schemaChangeFreezes) {
		return
	}
	now := e.now()
	if last, ok := holdsChecked.Load(e); ok && now.UnixMilli()-last.(int64) < 5000 {
		return
	}
	holdsChecked.Store(e, now.UnixMilli())
	list, err := e.Changes().List(e.scope0(), store.ChangeListFilter{State: store.ChangeScheduled, Limit: 500})
	if err != nil {
		e.log.Error("looking for held Launches", "err", err)
		return
	}
	for _, c := range list {
		if c.Source != store.ChangeSourceLaunch {
			continue
		}
		hold, err := e.ChangeHold(c)
		if err != nil || hold != nil {
			continue
		}
		var runID, stepID string
		_, err = e.Changes().Update(e.scope0(), c.ID, now.UnixMilli(), func(x *store.Change) error {
			if x.State != store.ChangeScheduled {
				return errChangeUnchanged
			}
			x.State, runID, stepID = store.ChangeImplementing, x.RunID, x.StepID
			return nil
		})
		if err != nil {
			if !errors.Is(err, errChangeUnchanged) {
				e.log.Error("releasing a held Launch", "change", c.ID, "err", err)
			}
			continue
		}
		e.changeEvent(c.ID, now.UnixMilli(), "released", "", "the window is open and no freeze is in force")
		if err := e.resumeChangeStep(c.ID, runID, stepID, ""); err != nil {
			e.log.Error("letting a held Launch go", "change", c.ID, "err", err)
		}
	}
}

// Freeze is a freeze as people give it.
type FreezeRequest struct {
	Environment string
	StartsAt    int64
	EndsAt      int64
	Reason      string
	Actor       string
}

// AddFreeze records a freeze: Launches to the Environment (or to every one) wait while it lasts.
func (e *Engine) AddFreeze(r FreezeRequest) (store.Freeze, error) {
	r.Reason, r.Environment = strings.TrimSpace(r.Reason), strings.TrimSpace(r.Environment)
	switch {
	case !e.knows(schemaChangeFreezes):
		return store.Freeze{}, fmt.Errorf("%w: this database has no freezes yet", ErrConflict)
	case r.Reason == "" || len(r.Reason) > 500:
		return store.Freeze{}, fmt.Errorf("%w: a freeze needs a reason of at most 500 characters", ErrInvalid)
	case r.EndsAt <= r.StartsAt || r.StartsAt <= 0:
		return store.Freeze{}, fmt.Errorf("%w: a freeze needs a start, and an end after it", ErrInvalid)
	case r.EndsAt-r.StartsAt > 366*24*60*60*1000:
		return store.Freeze{}, fmt.Errorf("%w: a freeze lasts at most a year", ErrInvalid)
	}
	if r.Environment != "" {
		if _, ok := e.live().envs[r.Environment]; !ok {
			return store.Freeze{}, fmt.Errorf("%w: environment %s", ErrNotFound, r.Environment)
		}
	}
	f := store.Freeze{ID: ids.New("frz"), Environment: r.Environment, StartsAt: r.StartsAt, EndsAt: r.EndsAt, Reason: r.Reason, CreatedBy: r.Actor, CreatedAt: e.now().UnixMilli()}
	return f, e.Changes().AddFreeze(e.scope0(), f)
}

// DeleteFreeze lifts a freeze; the Launches it held go on at once.
func (e *Engine) DeleteFreeze(id string) error {
	err := e.Changes().DeleteFreeze(e.scope0(), id)
	if errors.Is(err, store.ErrNotFound) {
		return fmt.Errorf("%w: freeze %s", ErrNotFound, id)
	}
	holdsChecked.Delete(e) // look at once
	return err
}

// EnvironmentChangeView is what an Environment says about changes, as the calendar draws it.
type EnvironmentChangeView struct {
	Name   string      `json:"name"`
	Tier   string      `json:"tier"`
	Change string      `json:"change"`
	Window *windowView `json:"window,omitempty"`
	Hold   *ChangeHold `json:"hold,omitempty"` // why a Launch could not go right now
}

type windowView struct {
	Days    []string `json:"days,omitempty"`
	From    string   `json:"from,omitempty"`
	To      string   `json:"to,omitempty"`
	Zone    string   `json:"zone,omitempty"`
	Outside string   `json:"outside,omitempty"`
	Words   string   `json:"words"`
}

// EnvironmentChanges lists the Environments with their tier, change setting and window, and whether a Launch could go now.
func (e *Engine) EnvironmentChanges() []EnvironmentChangeView {
	out := []EnvironmentChangeView{}
	for _, env := range e.Environments() {
		v := EnvironmentChangeView{Name: env.Name, Tier: env.tier(), Change: env.changeSetting()}
		if w := env.Window; w != nil {
			v.Window = &windowView{Days: w.Days, From: w.From, To: w.To, Zone: w.Zone, Outside: w.Outside, Words: w.Describe()}
		}
		v.Hold, _ = e.launchHold(env, e.now())
		out = append(out, v)
	}
	return out
}
