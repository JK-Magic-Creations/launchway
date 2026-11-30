package engine

// Input steps (kind: input) pause a Sortie and ask named people for typed
// answers. They wait the way an approval does, and an answer ends the wait the
// way an approval does: with step.approved, which carries the answers as the
// step's outputs. Nobody answering in time either ends it the same way, with the
// defaults, or rejects it, as the step says. No new event or table is needed: a
// server that does not know input steps does not understand the Sortie (the kind
// is unknown to it) and leaves it alone.

import (
	"fmt"
	"github.com/jk-magic-creations/launchway/internal/store"
	"sort"
	"strings"

	"github.com/jk-magic-creations/launchway/internal/pipeline"
)

// InputDefaultActor is who a step is recorded as answered by when nobody answered in time and its defaults were used.
const InputDefaultActor = "(defaults, after the deadline)"

// InputAnswer is what an answer came to.
type InputAnswer struct {
	// Answers are the values the step now has as outputs, canonical.
	Answers map[string]string `json:"answers"`
}

// Answer answers an input step that is waiting. The values are checked against
// the step's fields as the inputs of a Sortie are, and the error is
// pipeline.InputErrors when they do not fit. It fails with ErrConflict if the step
// is not waiting (including when its deadline has passed: from then on only expiry
// decides), and with ErrForbidden if the person is not one the step names.
func (e *Engine) Answer(sc store.Scope, runID, stepID string, who Decider, values map[string]string) (*InputAnswer, error) {
	who.Actor = strings.TrimSpace(who.Actor)
	if who.Actor == "" {
		return nil, fmt.Errorf("%w: an answer needs someone to give it", ErrInvalid)
	}
	var out *InputAnswer
	err := e.withRun(sc, runID, func(c *cmd) error {
		def := c.st.Pipeline.Step(stepID)
		if def == nil {
			return fmt.Errorf("%w: step %s", ErrNotFound, stepID)
		}
		if !def.IsInput() {
			return fmt.Errorf("%w: %s is not an input step", ErrConflict, stepID)
		}
		s := c.st.Steps[stepID]
		switch {
		case s.Status != StepWaitingS:
			return fmt.Errorf("%w: %s is not waiting for answers (it is %s)", ErrConflict, stepID, s.Status)
		case c.now >= s.Deadline:
			return fmt.Errorf("%w: %s is no longer waiting: nobody answered within %s", ErrConflict, stepID, def.Timeout.Short())
		case def.Approvers.Restricts() && !def.Approvers.Allows(who.Actor, who.Groups):
			return fmt.Errorf("%w: only %s may answer %s", ErrForbidden, def.Approvers.Describe(), stepID)
		}
		// An input step that names who answers is a gate like an approval: whoever started the Sortie does not
		// answer it unless the installation lets people approve their own runs. A step that names nobody may be
		// answered by anyone who may operate the Flight, the starter included.
		if def.Approvers.Restricts() && who.Actor == c.st.Trigger.Actor && !c.st.selfApproval(c.e) {
			return fmt.Errorf("%w: %s started this Flight, so someone else must answer %s", ErrForbidden, who.Actor, stepID)
		}
		answers, err := def.Answers(values)
		if err != nil {
			return err
		}
		c.emit(StepApproved, Payload{Step: stepID, Attempt: s.Attempt, Actor: who.Actor, Outputs: answers,
			Comment: "answered: " + describeAnswers(answers)})
		c.advance()
		out = &InputAnswer{Answers: answers}
		return nil
	})
	return out, err
}

// InputStep returns the definition of an input step of a run, for a form that
// asks for its answers (the fields), or an error if there is none.
func (e *Engine) InputStep(sc store.Scope, runID, stepID string) (*pipeline.Step, error) {
	var def *pipeline.Step
	err := e.withRun(sc, runID, func(c *cmd) error {
		def = c.st.Pipeline.Step(stepID)
		return nil
	})
	if err != nil {
		return nil, err
	}
	if def == nil || !def.IsInput() {
		return nil, fmt.Errorf("%w: %s is not an input step of this Flight", ErrNotFound, stepID)
	}
	return def, nil
}

func describeAnswers(a map[string]string) string {
	names := make([]string, 0, len(a))
	for n := range a {
		names = append(names, n)
	}
	sort.Strings(names)
	parts := make([]string, len(names))
	for i, n := range names {
		v := a[n]
		if len(v) > 40 {
			v = v[:40] + "…"
		}
		parts[i] = n + "=" + v
	}
	return strings.Join(parts, " ")
}
