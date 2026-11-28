package store

// What the Repositories list adds to a page of rows. Each is ONE statement for the whole page (never one for each row).

// RepoPipelineCounts counts, for each of these Repositories, the pipeline files that have a Flight (a draft run belongs to
// no file in Git). A Repository with none is absent from the answer.
func RepoPipelineCounts(q Queryer, projects []string) (map[string]int, error) {
	out := map[string]int{}
	if len(projects) == 0 {
		return out, nil
	}
	args := make([]any, len(projects))
	for i, p := range projects {
		args[i] = p
	}
	rows, err := q.Query(`SELECT project, COUNT(DISTINCT pipeline_file) FROM runs WHERE event <> 'draft' AND project IN (`+placeholders(len(projects))+`) GROUP BY project`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var p string
		var n int
		if err := rows.Scan(&p, &n); err != nil {
			return nil, err
		}
		out[p] = n
	}
	return out, rows.Err()
}

// FailedSteps names, for each of these runs, the step that failed first. A run with no failed step is absent.
func FailedSteps(q Queryer, runIDs []string) (map[string]string, error) {
	out := map[string]string{}
	if len(runIDs) == 0 {
		return out, nil
	}
	args := make([]any, len(runIDs))
	for i, id := range runIDs {
		args[i] = id
	}
	rows, err := q.Query(`SELECT run_id, step_id FROM steps WHERE status = 'failed' AND run_id IN (`+placeholders(len(runIDs))+`) ORDER BY run_id, finished_at, step_id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, step string
		if err := rows.Scan(&id, &step); err != nil {
			return nil, err
		}
		if _, seen := out[id]; !seen {
			out[id] = step
		}
	}
	return out, rows.Err()
}
