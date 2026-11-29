package store

import (
	"context"
	"strconv"
)

// The statements of the repository Overview (schema 67): the cached languages of a repository, the contributors job's
// state and answer per period, and the rows of the activity feed that live in tables of their own (the audit trail's
// pushes and tags, and pull requests). Like parity.go's they run on the connection the caller hands in.

// ---- languages ----
//
// repo_languages and repo_contributors are Organization tables from schema 89: every statement names base_id, and a
// repository ID of another Organization has no answer here, exactly as one that does not exist.

// LanguagesGet returns the cached languages answer (JSON) and the commit it was made for.
func (f *Forge) LanguagesGet(sc Scope, repoID string) (commit, data string, ok bool, err error) {
	err = f.env.Do(sc, false, func(q *Q) error {
		e := q.QueryRow(`SELECT commit_sha, data FROM repo_languages WHERE base_id = ? AND repo_id = ?`, q.Base(), repoID).Scan(&commit, &data)
		if isNoRows(e) {
			return nil
		}
		ok = e == nil
		return e
	})
	return commit, data, ok, err
}

// LanguagesPut keeps the answer for a commit, replacing the earlier one. The repository must be the Organization's.
func (f *Forge) LanguagesPut(sc Scope, repoID, commit, data string, now int64) error {
	return f.env.Do(sc, true, func(q *Q) error {
		if err := q.hasRepo(repoID); err != nil {
			return err
		}
		_, err := q.Exec(`INSERT INTO repo_languages(base_id, repo_id, commit_sha, data, computed_at) VALUES(?,?,?,?,?)
			ON CONFLICT(base_id, repo_id) DO UPDATE SET commit_sha = excluded.commit_sha, data = excluded.data, computed_at = excluded.computed_at`,
			q.Base(), repoID, commit, data, now)
		return err
	})
}

// LanguagesGetMany returns the cached languages answers (JSON) of the repositories that have one, by repository id.
func (f *Forge) LanguagesGetMany(sc Scope, repoIDs []string) (map[string]string, error) {
	out := map[string]string{}
	if len(repoIDs) == 0 {
		return out, nil
	}
	ph := ""
	args := []any{nil}
	for i, id := range repoIDs {
		if i > 0 {
			ph += ","
		}
		ph += "?"
		args = append(args, id)
	}
	err := f.env.Do(sc, false, func(q *Q) error {
		args[0] = q.Base()
		rows, err := q.Query(`SELECT repo_id, data FROM repo_languages WHERE base_id = ? AND repo_id IN (`+ph+`)`, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id, data string
			if err := rows.Scan(&id, &data); err != nil {
				return err
			}
			out[id] = data
		}
		return rows.Err()
	})
	return out, err
}

// ---- contributors ----

// ContributorsRow is the job of one repository and period.
type ContributorsRow struct {
	Commit      string
	State       string // pending, running, done or failed
	Data        string
	RequestedAt int64
	ComputedAt  int64
}

// ContributorsGet returns the row of a repository and period.
func (f *Forge) ContributorsGet(sc Scope, repoID, period string) (ContributorsRow, bool, error) {
	var r ContributorsRow
	var ok bool
	err := f.env.Do(sc, false, func(q *Q) error {
		e := q.QueryRow(`SELECT commit_sha, state, data, requested_at, computed_at FROM repo_contributors WHERE base_id = ? AND repo_id = ? AND period = ?`, q.Base(), repoID, period).
			Scan(&r.Commit, &r.State, &r.Data, &r.RequestedAt, &r.ComputedAt)
		if isNoRows(e) {
			return nil
		}
		ok = e == nil
		return e
	})
	return r, ok, err
}

// ContributorsRequest notes that the answer for a commit is wanted: a row with another commit, or none, becomes
// pending (the old answer stays in it, marked stale by its commit, until the job replaces it). A row that is already
// pending or running for this commit, or done for it, is left as it is. It says whether the job needs to run.
func (f *Forge) ContributorsRequest(sc Scope, repoID, period, commit string, now int64) (bool, error) {
	var started bool
	err := f.env.Do(sc, true, func(q *Q) error {
		if err := q.hasRepo(repoID); err != nil {
			return err
		}
		res, err := q.Exec(`INSERT INTO repo_contributors(base_id, repo_id, period, commit_sha, state, data, requested_at, computed_at) VALUES(?,?,?,?,'pending','{}',?,0)
			ON CONFLICT(base_id, repo_id, period) DO UPDATE SET commit_sha = excluded.commit_sha, state = 'pending', requested_at = excluded.requested_at
			WHERE repo_contributors.commit_sha <> excluded.commit_sha OR repo_contributors.state = 'failed'`,
			q.Base(), repoID, period, commit, now)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		started = n > 0
		return err
	})
	return started, err
}

// ContributorsStart marks a job as running for the commit; false when the row moved on to another commit or is done. A
// row already running is taken again: the process that holds the job guards against two at once, and one a stopped
// server left must not stay running for ever.
func (f *Forge) ContributorsStart(sc Scope, repoID, period, commit string) (bool, error) {
	var started bool
	err := f.env.Do(sc, true, func(q *Q) error {
		res, err := q.Exec(`UPDATE repo_contributors SET state = 'running' WHERE base_id = ? AND repo_id = ? AND period = ? AND commit_sha = ? AND state IN ('pending','running')`, q.Base(), repoID, period, commit)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		started = n > 0
		return err
	})
	return started, err
}

// ContributorsFinish keeps the answer (state done) or the failure (state failed, data holds the reason) of a job that
// was running for the commit.
func (f *Forge) ContributorsFinish(sc Scope, repoID, period, commit, state, data string, now int64) error {
	return f.env.Do(sc, true, func(q *Q) error {
		_, err := q.Exec(`UPDATE repo_contributors SET state = ?, data = ?, computed_at = ? WHERE base_id = ? AND repo_id = ? AND period = ? AND commit_sha = ? AND state = 'running'`,
			state, data, now, q.Base(), repoID, period, commit)
		return err
	})
}

// ---- activity ----

// ActivityRow is one thing that happened, as the tables hold it: Key is unique inside its Kind.
type ActivityRow struct {
	Kind   string // audit action, or pull_opened, pull_merged, pull_closed
	Key    string
	At     int64
	Who    string
	Target string // the repository path (audit) or repository id (pull requests)
	Detail string
	Number int // pull request number
	Title  string
}

// AuditActivity returns the audit entries of the given actions that succeeded, on the given targets, at or before
// `until` (milliseconds, 0 for no limit), newest first; who, when given, keeps the entries of that person.
func AuditActivity(ctx context.Context, q CtxQueryer, targets, actions []string, who string, until int64, limit int) ([]ActivityRow, error) {
	if len(targets) == 0 || len(actions) == 0 {
		return nil, nil
	}
	args := []any{}
	in := func(vals []string) string {
		s := ""
		for i, v := range vals {
			if i > 0 {
				s += ","
			}
			s += "?"
			args = append(args, v)
		}
		return s
	}
	text := `SELECT id, at, username, action, target, detail FROM audit WHERE outcome = 'ok' AND target IN (` + in(targets) + `) AND action IN (` + in(actions) + `)`
	if who != "" {
		text += ` AND username = ?`
		args = append(args, who)
	}
	if until > 0 {
		text += ` AND at <= ?`
		args = append(args, until)
	}
	rows, err := q.Query(ctx, text+` ORDER BY at DESC, id DESC LIMIT ?`, append(args, limit)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ActivityRow
	for rows.Next() {
		var r ActivityRow
		var id int64
		if err := rows.Scan(&id, &r.At, &r.Who, &r.Kind, &r.Target, &r.Detail); err != nil {
			return nil, err
		}
		r.Key = strconv.FormatInt(id, 10)
		out = append(out, r)
	}
	return out, rows.Err()
}
