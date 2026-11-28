package engine

import (
	"fmt"
	"strings"
)

// MayDecide says, without deciding anything, whether this person may approve and whether they may reject the Clearance
// that waits at this step: the error for each is why not (nil: they may). It runs the very checks DecideAs runs (the
// step is waiting and its deadline has not passed, the approvers list, not the person who started the Flight unless
// self-approval is allowed, not the author of a change that asks for a different person, not already approved), because
// DecideAs asks the same functions. The checks that belong to the web layer (the operator role and the role on the
// environment) are made by its caller before this one; this one needs the person only by name, groups and e-mail.
//
// A Clearance WAITS ON a person when they may approve it. One they may only reject does not wait on them.
func (e *Engine) MayDecide(runID, stepID string, who Decider) (approve, reject error) {
	who.Actor = strings.TrimSpace(who.Actor)
	both := func(err error) (error, error) { return err, err }
	if who.Actor == "" {
		return both(fmt.Errorf("%w: a decision needs someone to make it", ErrInvalid))
	}
	if ch, ok := e.waitingChange(runID, stepID); ok {
		_, approve = e.changeRefusal(ch, true, ChangeDecider{Actor: who.Actor, Groups: who.Groups, Emails: who.Emails})
		_, reject = e.changeRefusal(ch, false, ChangeDecider{Actor: who.Actor, Groups: who.Groups, Emails: who.Emails})
		return approve, reject
	}
	err := e.readRun(runID, func(c *cmd) error {
		def := c.st.Pipeline.Step(stepID)
		switch {
		case def == nil:
			return fmt.Errorf("%w: step %s", ErrNotFound, stepID)
		case def.IsVerify() && c.e.knows(schemaVerify):
			outcome := "passed"
			approve = c.verifyRefusal(stepID, def, outcome, who.Actor)
			reject = c.verifyRefusal(stepID, def, "failed", who.Actor)
			return nil
		case def.IsInput():
			return fmt.Errorf("%w: %s asks for answers, not a decision: answer it (launchway runs answer)", ErrConflict, stepID)
		case !def.IsApproval():
			return fmt.Errorf("%w: %s is not an approval step", ErrConflict, stepID)
		}
		approve = c.approvalRefusal(stepID, def, true, who)
		reject = c.approvalRefusal(stepID, def, false, who)
		return nil
	})
	if err != nil {
		return both(err)
	}
	return approve, reject
}
