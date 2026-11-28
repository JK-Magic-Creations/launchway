package store

import (
	"database/sql"
	"errors"
	"strings"
)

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

// maxScopeParams is how many statement parameters a scope may use; more than that is read unscoped and filtered here, so
// a large inventory never meets a database's limit on parameters.
const maxScopeParams = 2000

// PipelineHeads returns up to limit pipelines after the cursor (nil: from the start), in order. Projects limits it to
// the runs of those Repositories (nil: any), and Pairs adds single pipelines of other Repositories. A draft run, which
// belongs to no file in Git, is not a pipeline's newest run.
func PipelineHeads(q Queryer, projects []string, pairs []PipelineKey, after *PipelineKey, limit int) ([]PipelineHead, error) {
	if projects != nil && len(projects) == 0 && len(pairs) == 0 {
		return []PipelineHead{}, nil
	}
	if len(projects)+2*len(pairs) <= maxScopeParams {
		return pipelineHeadsPage(q, projects, pairs, after, limit)
	}
	in := map[string]bool{}
	for _, p := range projects {
		in[p] = true
	}
	want := map[PipelineKey]bool{}
	for _, p := range pairs {
		want[p] = true
	}
	var out []PipelineHead
	for len(out) < limit {
		page, err := pipelineHeadsPage(q, nil, nil, after, 500)
		if err != nil {
			return nil, err
		}
		for _, h := range page {
			if (in[h.Project] || want[h.PipelineKey]) && len(out) < limit {
				out = append(out, h)
			}
		}
		if len(page) < 500 || len(out) >= limit {
			break
		}
		after = &page[len(page)-1].PipelineKey
	}
	if out == nil {
		out = []PipelineHead{}
	}
	return out, nil
}

func pipelineHeadsPage(q Queryer, projects []string, pairs []PipelineKey, after *PipelineKey, limit int) ([]PipelineHead, error) {
	var args []any
	where := `event <> 'draft'`
	if projects != nil || len(pairs) > 0 {
		var scope []string
		if len(projects) > 0 {
			scope = append(scope, "project IN ("+strings.TrimSuffix(strings.Repeat("?,", len(projects)), ",")+")")
			for _, p := range projects {
				args = append(args, p)
			}
		}
		for _, p := range pairs {
			scope = append(scope, "(project = ? AND pipeline_file = ?)")
			args = append(args, p.Project, p.File)
		}
		where += " AND (" + strings.Join(scope, " OR ") + ")"
	}
	// The cursor is on the partition keys, so it is applied before the runs are numbered, not after.
	if after != nil {
		where += ` AND (project > ? OR (project = ? AND pipeline_file > ?))`
		args = append(args, after.Project, after.Project, after.File)
	}
	query := `SELECT project, pipeline_file, id FROM (SELECT project, pipeline_file, id,
		ROW_NUMBER() OVER (PARTITION BY project, pipeline_file ORDER BY created_at DESC, id DESC) AS rn FROM runs WHERE ` + where + `) AS t WHERE rn = 1 ORDER BY project, pipeline_file LIMIT ?`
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

// RunsByID reads the given columns of the runs with these IDs (at most 500 of them): the caller scans the rows.
func RunsByID(q Queryer, cols string, ids []string) (*sql.Rows, error) {
	if len(ids) == 0 || len(ids) > 500 {
		return nil, errors.New("RunsByID reads between 1 and 500 runs")
	}
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	return q.Query(`SELECT `+cols+` FROM runs WHERE id IN (`+strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")+`)`, args...)
}
