package store

import "strings"

// The query behind the Pipelines list: for each pipeline file of each Repository, the newest run of it. A page of the
// list is read in the order of (Repository, file), after a cursor, so no page has to read the whole table's runs.

// PipelineKey names one pipeline: a Repository and the key of its pipeline file ("" is the default file).
type PipelineKey struct{ Project, File string }

// Less says whether k comes before o in the list's order.
func (k PipelineKey) Less(o PipelineKey) bool {
	return k.Project < o.Project || (k.Project == o.Project && k.File < o.File)
}

// PipelineHead is a pipeline with the ID of its newest run.
type PipelineHead struct {
	PipelineKey
	Run string
}

// PipelineHeads returns up to limit pipelines after the cursor (nil: from the start), in order. Projects limits it to
// the runs of those Repositories (nil: any), and Pairs adds single pipelines of other Repositories. A draft run, which
// belongs to no file in Git, is not a pipeline's newest run.
func PipelineHeads(q Queryer, projects []string, pairs []PipelineKey, after *PipelineKey, limit int) ([]PipelineHead, error) {
	var args []any
	var scope []string
	if projects != nil || len(pairs) > 0 {
		if len(projects) > 0 {
			marks := strings.TrimSuffix(strings.Repeat("?,", len(projects)), ",")
			scope = append(scope, "project IN ("+marks+")")
			for _, p := range projects {
				args = append(args, p)
			}
		}
		for _, p := range pairs {
			scope = append(scope, "(project = ? AND pipeline_file = ?)")
			args = append(args, p.Project, p.File)
		}
		if len(scope) == 0 {
			return []PipelineHead{}, nil
		}
	}
	where := `event <> 'draft'`
	if len(scope) > 0 {
		where += " AND (" + strings.Join(scope, " OR ") + ")"
	}
	query := `SELECT project, pipeline_file, id FROM (SELECT project, pipeline_file, id,
		ROW_NUMBER() OVER (PARTITION BY project, pipeline_file ORDER BY created_at DESC, id DESC) AS rn FROM runs WHERE ` + where + `) AS t WHERE rn = 1`
	if after != nil {
		query += ` AND (project > ? OR (project = ? AND pipeline_file > ?))`
		args = append(args, after.Project, after.Project, after.File)
	}
	query += ` ORDER BY project, pipeline_file LIMIT ?`
	args = append(args, limit)
	rows, err := q.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []PipelineHead{}
	for rows.Next() {
		var h PipelineHead
		if err := rows.Scan(&h.Project, &h.File, &h.Run); err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	return out, rows.Err()
}
