package engine

import (
	"time"

	"github.com/jk-magic-creations/launchway/internal/pipeline"
	"github.com/jk-magic-creations/launchway/internal/store"
)

// laneUrgent is what steps.kind holds for a step on the release lane (pipeline.Pipeline.Urgent). Nothing else reads
// the column for such a step: an ai step keeps its own kind.
const laneUrgent = "urgent"

// DefaultReleaseFirstMaxWait is how long a build step may wait before it is treated as urgent too, where a pool
// gives the release lane precedence.
const DefaultReleaseFirstMaxWait = 2 * time.Minute

// laneOrder is the start of the ORDER BY that gives steps on the release lane a Station before build steps, and
// its arguments, or "" when the Station's pool does not give the lane precedence or the database does not hold the
// lane yet. A step that has waited longer than the cap counts as urgent too, so it is ordered among them by the
// time it was queued and builds cannot starve.
func (e *Engine) laneOrder(r RunnerInfo, now time.Time) (string, []any) {
	if !e.knows(schemaVerify) || !e.live().pools[runnerPoolName(r)].ReleaseFirst {
		return "", nil
	}
	wait := e.live().queues.ReleaseFirstMaxWait
	switch {
	case wait == 0:
		wait = DefaultReleaseFirstMaxWait
	case wait < 0:
		return "CASE WHEN s.kind = '" + laneUrgent + "' THEN 0 ELSE 1 END, ", nil
	}
	return "CASE WHEN s.kind = '" + laneUrgent + "' OR s.queued_at <= ? THEN 0 ELSE 1 END, ", []any{now.Add(-wait).UnixMilli()}
}

// markStepKind records what the queue needs to know about a step: an ai step, which any runner that calls models
// may take whoever holds the run's workspace (see tryLease), or a step on the release lane, which goes first.
func (c *cmd) markStepKind(id string, def *pipeline.Step) error {
	switch {
	case def == nil:
		return nil
	case def.IsAI():
		return store.MarkStepKind(c.tx, c.st.ID, id, pipeline.KindAI)
	case c.st.Pipeline.Urgent(def):
		return store.MarkStepKind(c.tx, c.st.ID, id, laneUrgent)
	}
	return nil
}
