package engine

import (
	"github.com/jk-magic-creations/launchway/internal/pipeline"
	"github.com/jk-magic-creations/launchway/internal/store"
)

// laneUrgent is what steps.kind holds for a step on the release lane (pipeline.Pipeline.Urgent). Nothing else reads
// the column for such a step: an ai step keeps its own kind.
const laneUrgent = "urgent"

// releaseFirst says whether the queue lets release-lane steps go first (queues.release_first, default true).
func (q QueueSettings) releaseFirst() bool { return q.ReleaseFirst == nil || *q.ReleaseFirst }

// laneOrder is the start of the ORDER BY that gives steps on the release lane a Station before build steps, or
// "" when the setting is off or the database does not hold the lane yet.
func (e *Engine) laneOrder() string {
	if !e.knows(schemaVerify) || !e.live().queues.releaseFirst() {
		return ""
	}
	return "CASE WHEN s.kind = '" + laneUrgent + "' THEN 0 ELSE 1 END, "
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
