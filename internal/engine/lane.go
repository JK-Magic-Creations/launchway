package engine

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
