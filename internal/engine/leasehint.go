package engine

import "github.com/jk-magic-creations/launchway/internal/pipeline"

// wakeHint says who may take steps that were just queued, so that the
// Stations waiting in Lease that cannot take them stay asleep. It is sent to
// other servers inside the notification, and made the same way for the
// waiters of this server.
type wakeHint struct {
	// Holder is the runner that holds the run's workspace. Unless Any is set, only it may take the
	// run's steps while it is alive, so only it is woken.
	Holder string `json:"holder,omitempty"`
	// Any says that a step may go to any runner whoever holds the run: an ai step, or a step with a
	// runner of its own.
	Any     bool     `json:"any,omitempty"`
	Project string   `json:"project,omitempty"`
	Event   string   `json:"event,omitempty"`
	Pool    string   `json:"pool,omitempty"`   // the pool the pipeline asks for
	Labels  []string `json:"labels,omitempty"` // the labels the pipeline asks for
	N       int      `json:"n,omitempty"`      // how many steps were queued
}

// wakeHint describes the steps this command queued.
func (c *cmd) wakeHint() *wakeHint {
	h := &wakeHint{Holder: c.st.Runner, Project: c.st.Project, Event: c.st.Trigger.Event}
	for _, ev := range c.events {
		if ev.Type != StepQueued {
			continue
		}
		h.N++
		if def := c.st.Pipeline.Step(ev.Data.Step); def == nil || def.HasOwnRunner() || def.IsAI() {
			h.Any = true
		}
	}
	if sel := c.st.Pipeline.Runner; sel != nil && !h.Any {
		// A step with a runner of its own is matched on its own selector, not the run's.
		h.Pool, h.Labels = sel.Pool, sel.Labels
	}
	h.N = max(h.N, 1)
	return h
}

// selector is what the pipeline asked of a runner, or nil.
func (h wakeHint) selector() *pipeline.RunnerSelector {
	if h.Pool == "" && len(h.Labels) == 0 {
		return nil
	}
	return &pipeline.RunnerSelector{Pool: h.Pool, Labels: h.Labels}
}

// runNote is the notification of a command's changes. When it queued steps it
// carries the hint.
func (c *cmd) runNote(changed []string) note {
	n := note{Kind: noteRun, Run: c.runID, Steps: changed, Queued: c.queued}
	if c.queued {
		n.Hint = c.wakeHint()
	}
	return n
}
