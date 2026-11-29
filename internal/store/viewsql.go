package store

import "strings"

// The pieces of SQL that the dashboard's viewing filter adds to the queries behind the widgets (runs, Launches,
// Clearances, findings). They are fragments of a WHERE clause for the engine's list queries to join with AND, so the
// filter is part of the query and never a loop over everything in Go. The rule they express is written once, in
// internal/api/view.go; the fragments are only its translation.

// maxMarks is the most `?` in one IN list: far under SQLite's and PostgreSQL's limits of bound values per statement.
const maxMarks = 500

// WhereIn is "col IN (...)" for these values, split into several lists joined by OR when there are many, so that the
// number of bound values stays inside what the databases accept. An empty list matches nothing.
func WhereIn(col string, vals []string) (string, []any) {
	if len(vals) == 0 {
		return "1 = 0", nil
	}
	var parts []string
	args := make([]any, 0, len(vals))
	for i := 0; i < len(vals); i += maxMarks {
		end := min(i+maxMarks, len(vals))
		parts = append(parts, col+" IN ("+marks(end-i)+")")
		for _, v := range vals[i:end] {
			args = append(args, v)
		}
	}
	if len(parts) == 1 {
		return parts[0], args
	}
	return "(" + strings.Join(parts, " OR ") + ")", args
}

// WhereMadeBy is "the run was started by this person or its commit was written by one of the names they are known by"
// for the columns of a runs table (or an alias of it). No names matches nothing.
func WhereMadeBy(actorCol, authorCol, user string, names []string) (string, []any) {
	if user == "" {
		return "1 = 0", nil
	}
	if len(names) == 0 {
		return actorCol + " = ?", []any{user}
	}
	args := []any{user}
	for _, n := range names {
		args = append(args, n)
	}
	return "(" + actorCol + " = ? OR " + authorCol + " IN (" + marks(len(names)) + "))", args
}

// WhereRunMadeBy is WhereMadeBy for a table that points at its run: the rows whose run it is.
func WhereRunMadeBy(runCol, user string, names []string) (string, []any) {
	cond, args := WhereMadeBy("actor", "author", user, names)
	return runCol + " IN (SELECT id FROM runs WHERE " + cond + ")", args
}

// LaunchRepositories lists, of the Repositories in within, those that have a Launch to this application and/or environment (either may
// be empty for any). The narrowing is in the query (within is split into chunks, one query each), so no name is dropped by a cap:
// the answer is at most as long as within. It runs on the engine's connection until the Flight tables move into the store.
func LaunchRepositories(q Queryer, application, environment string, within []string) ([]string, error) {
	out := []string{}
	for i := 0; i < len(within); i += maxMarks {
		chunk := within[i:min(i+maxMarks, len(within))]
		c, args := WhereIn("project", chunk)
		query := `SELECT DISTINCT project FROM deployments WHERE ` + c
		if application != "" {
			query += ` AND application = ?`
			args = append(args, application)
		}
		if environment != "" {
			query += ` AND environment = ?`
			args = append(args, environment)
		}
		rows, err := q.Query(query+` ORDER BY project`, args...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var p string
			if err := rows.Scan(&p); err != nil {
				rows.Close()
				return nil, err
			}
			out = append(out, p)
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

// AttentionRunRow is one run as the attention rule reads it.
type AttentionRunRow struct {
	ID, Project            string
	Number                 int
	Status, Event, Ref     string
	Branch, Actor, Message string
	Author                 string
	CreatedAt, StartedAt   int64
	FinishedAt             int64
	RerunOf                string
}

// AttentionRuns reads the newest runs created since a time, at most limit of them (the rule's window), with the commit's
// author so that "mine" means the same here as in every other list. withRerun says the database knows the re-run column.
// It runs on the engine's connection until the Flight tables move into the store.
func AttentionRuns(q Queryer, since int64, limit int, withRerun bool) ([]AttentionRunRow, error) {
	cols := `id, project, number, status, event, ref, branch, actor, message, author, created_at, started_at, finished_at`
	if withRerun {
		cols += `, rerun_of`
	}
	rows, err := q.Query(`SELECT `+cols+` FROM runs WHERE created_at >= ? ORDER BY created_at DESC, id DESC LIMIT ?`, since, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AttentionRunRow
	for rows.Next() {
		var r AttentionRunRow
		dst := []any{&r.ID, &r.Project, &r.Number, &r.Status, &r.Event, &r.Ref, &r.Branch, &r.Actor, &r.Message, &r.Author, &r.CreatedAt, &r.StartedAt, &r.FinishedAt}
		if withRerun {
			dst = append(dst, &r.RerunOf)
		}
		if err := rows.Scan(dst...); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// WhereLatestPerPipeline is the condition "this run is the newest of its pipeline" (a Repository's pipeline file) for a runs table
// whose columns are not aliased: what the security summary reads findings from, the latest Flight of each pipeline. The newest is
// the one with the greatest creation time and, at the same time, the greatest id, so the choice is the same every time.
func WhereLatestPerPipeline() string {
	return `NOT EXISTS (SELECT 1 FROM runs n WHERE n.project = runs.project AND n.pipeline_file = runs.pipeline_file AND (n.created_at > runs.created_at OR (n.created_at = runs.created_at AND n.id > runs.id)))`
}

// CountRuns counts the runs that meet a condition made by the pieces above (nothing is counted without one).
func CountRuns(q Queryer, where string, args []any) (int, error) {
	rows, err := q.Query(`SELECT COUNT(*) FROM runs WHERE `+where, args...)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	var n int
	if rows.Next() {
		err = rows.Scan(&n)
	}
	if err == nil {
		err = rows.Err()
	}
	return n, err
}
