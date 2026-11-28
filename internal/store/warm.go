package store

// WaitingRuns returns the ids of runs that have steps waiting, at most limit: runs with a step queued for a Station
// first, then runs whose waiting steps wait for other steps, each group oldest first. Fast start uses it to find
// the images worth keeping ready; it reads no step's content.
func WaitingRuns(q Queryer, limit int) ([]string, error) {
	rows, err := q.Query(`SELECT s.run_id, MIN(CASE WHEN s.status = 'queued' THEN 0 ELSE 1 END) AS urgency, MIN(s.queued_at) AS since
		FROM steps s JOIN runs r ON r.id = s.run_id
		WHERE s.status IN ('queued', 'pending') AND r.status IN ('queued', 'running')
		GROUP BY s.run_id ORDER BY urgency, since, s.run_id LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id string
		var urgency, since int64
		if err := rows.Scan(&id, &urgency, &since); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// MarkStepKind sets what steps.kind holds for a step: the queue reads it to let steps on the release lane go
// first (docs/guide/fast-start.md).
func MarkStepKind(q Execer, runID, stepID, kind string) error {
	_, err := q.Exec(`UPDATE steps SET kind = ? WHERE run_id = ? AND step_id = ?`, kind, runID, stepID)
	return err
}
