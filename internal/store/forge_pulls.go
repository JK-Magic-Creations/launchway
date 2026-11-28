package store

import (
	"database/sql"
	"strings"
)

// Pull requests of hosted repositories and everything that hangs on one (their numbers, people, revisions, links to
// Flights, reviews, comments, merge queue entries, viewed marks and a repository's pull request settings), Organization
// tables from schema 88. Every statement names base_id, so a pull request, a comment, a review or a queue entry of
// another Organization finds no rows and changes none, exactly as one that does not exist; and a row that points at a
// repository or a pull request is only written for one the Organization has (hasRepo, hasPull), so no ID of another
// Organization can be attached to anything. A pull request's number belongs to its repository's counter, and the
// repository belongs to the Organization, so the same path and number can exist in two Organizations.
//
// pull_runs.run_id is a plain id of a Flight's run: the run tables are not in this stage (S2), so nothing here checks
// that the run belongs to the Organization; the id is only kept and listed back to the same Organization.

// Pulls is the store of pull requests.
type Pulls struct{ env *Env }

// NewPulls returns the pull request store on the environment.
func NewPulls(env *Env) *Pulls { return &Pulls{env: env} }

// hasPull is ErrNotFound unless the Organization has a pull request with that ID.
func (q *Q) hasPull(pullID string) error {
	var one int
	return noRowsToNotFound(q.QueryRow(`SELECT 1 FROM pull_requests WHERE base_id = ? AND id = ?`, q.Base(), pullID).Scan(&one))
}

// PullPersonRow is an assignee, a requested reviewer or a requested reviewer group of a pull request.
type PullPersonRow struct {
	Kind, Name, By string
	At             int64
}

// PullRow is one row of pull_requests with the people, the number of revisions and the linked runs the lookups fill.
type PullRow struct {
	ID, RepoID                                      string
	Number                                          int
	Title, Body, Author, SourceRepo, SourceBranch   string
	TargetBranch, State                             string
	Draft                                           bool
	Labels, HeadSHA, BaseSHA, MergeBase, MergeState string
	MergeFiles                                      string
	MergeBehind, MergeAhead                         int
	CheckedHead, CheckedBase                        string
	CheckedAt                                       int64
	MergeReason, MergeCommit, MergeMethod, MergedBy string
	Reverts                                         int
	AutoMerge, AutoMergeBy                          string
	CreatedAt, UpdatedAt, MergedAt, ClosedAt        int64
	ClosedBy                                        string
	AllowMaintainerEdits                            bool
	RunApprovedHead                                 string
	People                                          []PullPersonRow
	Revisions                                       int
	Runs                                            []string
}

const pullRowCols = `id, repo_id, number, title, body, author, source_repo_id, source_branch, target_branch, state, draft, labels,
 head_sha, base_sha, merge_base, merge_state, merge_files, merge_behind, merge_ahead, merge_checked_head, merge_checked_base, merge_checked_at, merge_reason,
 merge_commit, merge_method, merged_by, reverts, auto_merge, auto_merge_by, created_at, updated_at, merged_at, closed_at, closed_by,
 allow_maintainer_edits, run_approved_head`

func scanPullRow(sc interface{ Scan(...any) error }) (PullRow, error) {
	var p PullRow
	var draft, edits int
	err := sc.Scan(&p.ID, &p.RepoID, &p.Number, &p.Title, &p.Body, &p.Author, &p.SourceRepo, &p.SourceBranch, &p.TargetBranch, &p.State, &draft, &p.Labels,
		&p.HeadSHA, &p.BaseSHA, &p.MergeBase, &p.MergeState, &p.MergeFiles, &p.MergeBehind, &p.MergeAhead, &p.CheckedHead, &p.CheckedBase, &p.CheckedAt, &p.MergeReason,
		&p.MergeCommit, &p.MergeMethod, &p.MergedBy, &p.Reverts, &p.AutoMerge, &p.AutoMergeBy, &p.CreatedAt, &p.UpdatedAt, &p.MergedAt, &p.ClosedAt, &p.ClosedBy,
		&edits, &p.RunApprovedHead)
	p.Draft, p.AllowMaintainerEdits = draft != 0, edits != 0
	return p, err
}

// fill adds the people, the number of revisions and the linked runs of each row, in the same transaction.
func (q *Q) fillPulls(rows []PullRow) error {
	for i := range rows {
		p := &rows[i]
		pr, err := q.Query(`SELECT kind, name, added_by, added_at FROM pull_people WHERE base_id = ? AND pull_id = ? ORDER BY added_at, name`, q.Base(), p.ID)
		if err != nil {
			return err
		}
		for pr.Next() {
			var x PullPersonRow
			if err := pr.Scan(&x.Kind, &x.Name, &x.By, &x.At); err != nil {
				pr.Close()
				return err
			}
			p.People = append(p.People, x)
		}
		if err := pr.Err(); err != nil {
			pr.Close()
			return err
		}
		pr.Close()
		if err := q.QueryRow(`SELECT count(*) FROM pull_revisions WHERE base_id = ? AND pull_id = ?`, q.Base(), p.ID).Scan(&p.Revisions); err != nil {
			return err
		}
		rr, err := q.Query(`SELECT run_id FROM pull_runs WHERE base_id = ? AND pull_id = ? ORDER BY created_at, run_id`, q.Base(), p.ID)
		if err != nil {
			return err
		}
		for rr.Next() {
			var id string
			if err := rr.Scan(&id); err != nil {
				rr.Close()
				return err
			}
			p.Runs = append(p.Runs, id)
		}
		if err := rr.Err(); err != nil {
			rr.Close()
			return err
		}
		rr.Close()
	}
	return nil
}

// pullRows reads rows of pullRowCols selected by the statement and fills them.
func (q *Q) pullRows(stmt string, args ...any) ([]PullRow, error) {
	rows, err := q.Query(stmt, args...)
	if err != nil {
		return nil, err
	}
	var got []PullRow
	for rows.Next() {
		p, err := scanPullRow(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		got = append(got, p)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	return got, q.fillPulls(got)
}

// PullNew is what a pull request is opened with.
type PullNew struct {
	ID, RepoID, Author, Title, Body, SourceRepo, SourceBranch, TargetBranch string
	Number                                                                  int // 0: the next number of the repository
	Draft, AllowMaintainerEdits                                             bool
	Labels, HeadSHA, BaseSHA, MergeBase                                     string
	Reverts                                                                 int
	Assignees, Reviewers                                                    []string
}

// CreatePull opens a pull request and returns its ID and number. The repository (and the source repository of a pull
// request from a fork) must be the Organization's, or it is ErrNotFound; the number, the people and the first revision
// are written in the same transaction.
func (p *Pulls) CreatePull(sc Scope, n PullNew, now int64) (id string, number int, err error) {
	err = p.env.Do(sc, true, func(q *Q) error {
		if err := q.hasRepo(n.RepoID); err != nil {
			return err
		}
		if n.SourceRepo != "" {
			if err := q.hasRepo(n.SourceRepo); err != nil {
				return err
			}
		}
		number = n.Number
		if number == 0 {
			var next int
			if err := q.QueryRow(`INSERT INTO pull_counters(base_id, repo_id, next_number) VALUES(?, ?, 2)
				ON CONFLICT(base_id, repo_id) DO UPDATE SET next_number = pull_counters.next_number + 1 RETURNING next_number`, q.Base(), n.RepoID).Scan(&next); err != nil {
				return err
			}
			number = next - 1
		}
		id = n.ID
		if _, err := q.Exec(`INSERT INTO pull_requests(base_id, id, repo_id, number, title, body, author, source_branch, target_branch, state, draft, labels,
			head_sha, base_sha, merge_base, reverts, created_at, updated_at, source_repo_id, allow_maintainer_edits) VALUES(?,?,?,?,?,?,?,?,?, 'open', ?,?,?,?,?,?,?,?,?,?)`,
			q.Base(), id, n.RepoID, number, n.Title, n.Body, n.Author, n.SourceBranch, n.TargetBranch, b2i(n.Draft), n.Labels, n.HeadSHA, n.BaseSHA, n.MergeBase, n.Reverts,
			now, now, n.SourceRepo, b2i(n.AllowMaintainerEdits)); err != nil {
			return err
		}
		for _, a := range n.Assignees {
			if err := q.addPerson(id, "assignee", a, n.Author, now); err != nil {
				return err
			}
		}
		for _, r := range n.Reviewers {
			if err := q.addPerson(id, "reviewer", r, n.Author, now); err != nil {
				return err
			}
		}
		return q.addRevision(id, n.HeadSHA, n.BaseSHA, false, n.Author, now)
	})
	return id, number, err
}

// PullByNumber finds a pull request of a repository by its number.
func (p *Pulls) PullByNumber(sc Scope, repoID string, number int) (PullRow, error) {
	var out PullRow
	err := p.env.Do(sc, false, func(q *Q) error {
		rows, err := q.pullRows(`SELECT `+pullRowCols+` FROM pull_requests WHERE base_id = ? AND repo_id = ? AND number = ?`, q.Base(), repoID, number)
		if err != nil {
			return err
		}
		if len(rows) == 0 {
			return ErrNotFound
		}
		out = rows[0]
		return nil
	})
	return out, err
}

// PullByID finds a pull request by its ID.
func (p *Pulls) PullByID(sc Scope, id string) (PullRow, error) {
	var out PullRow
	err := p.env.Do(sc, false, func(q *Q) error {
		rows, err := q.pullRows(`SELECT `+pullRowCols+` FROM pull_requests WHERE base_id = ? AND id = ?`, q.Base(), id)
		if err != nil {
			return err
		}
		if len(rows) == 0 {
			return ErrNotFound
		}
		out = rows[0]
		return nil
	})
	return out, err
}

// PullFilter narrows a list; State is "open", "merged", "closed" or "" for all (the caller has checked it).
type PullFilter struct {
	State, Author, Assignee, Reviewer, Label, Source, Target, Query string
	Limit, Offset                                                   int
}

// ListPulls returns a repository's pull requests, newest first, and how many match.
func (p *Pulls) ListPulls(sc Scope, repoID string, f PullFilter) ([]PullRow, int, error) {
	var out []PullRow
	var total int
	err := p.env.Do(sc, false, func(q *Q) error {
		where, args := []string{"p.repo_id = ?"}, []any{q.Base(), repoID}
		add := func(cond string, v ...any) { where, args = append(where, cond), append(args, v...) }
		if f.State != "" {
			add("p.state = ?", f.State)
		}
		if f.Author != "" {
			add("p.author = ?", f.Author)
		}
		if f.Assignee != "" {
			add("EXISTS (SELECT 1 FROM pull_people q WHERE q.base_id = p.base_id AND q.pull_id = p.id AND q.kind = 'assignee' AND q.name = ?)", f.Assignee)
		}
		if f.Reviewer != "" {
			add("EXISTS (SELECT 1 FROM pull_people q WHERE q.base_id = p.base_id AND q.pull_id = p.id AND q.kind = 'reviewer' AND q.name = ?)", f.Reviewer)
		}
		if f.Label != "" {
			add("p.labels LIKE ?", `%`+strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(`"`+strings.ReplaceAll(f.Label, `"`, `\"`)+`"`)+`%`)
		}
		if f.Source != "" {
			add("p.source_branch = ?", f.Source)
		}
		if f.Target != "" {
			add("p.target_branch = ?", f.Target)
		}
		if f.Query != "" {
			add(`LOWER(p.title) LIKE ? ESCAPE '\'`, `%`+strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(strings.ToLower(f.Query))+`%`)
		}
		cond := strings.Join(where, " AND ")
		if err := q.QueryRow(`SELECT count(*) FROM pull_requests p WHERE p.base_id = ? AND `+cond, args...).Scan(&total); err != nil {
			return err
		}
		cols := strings.Split(pullRowCols, ",")
		for i, c := range cols {
			cols[i] = "p." + strings.TrimSpace(c)
		}
		rows, err := q.pullRows(`SELECT `+strings.Join(cols, ", ")+` FROM pull_requests p WHERE p.base_id = ? AND `+cond+` ORDER BY p.number DESC LIMIT ? OFFSET ?`, append(args, f.Limit, f.Offset)...)
		out = rows
		return err
	})
	return out, total, err
}

// PullBy says which column of a pull request an open-pull-request lookup compares.
type PullBy int

// The columns OpenPulls can look at.
const (
	PullBySource PullBy = iota // the branch the pull request comes from
	PullByTarget               // the branch it goes into
	PullByHead                 // the commit its head is at
)

// OpenPulls returns the open pull requests of a repository whose source branch, target branch or head commit is value.
func (p *Pulls) OpenPulls(sc Scope, repoID string, by PullBy, value string) ([]PullRow, error) {
	col := map[PullBy]string{PullBySource: "source_branch", PullByTarget: "target_branch", PullByHead: "head_sha"}[by]
	if col == "" {
		return nil, ErrNotFound
	}
	var out []PullRow
	err := p.env.Do(sc, false, func(q *Q) error {
		rows, err := q.pullRows(`SELECT `+pullRowCols+` FROM pull_requests WHERE base_id = ? AND repo_id = ? AND `+col+` = ? AND state = 'open' ORDER BY number`, q.Base(), repoID, value)
		out = rows
		return err
	})
	return out, err
}

// PullEdit is what a person changed on a pull request; nil stays (Labels is the JSON list).
type PullEdit struct {
	Title, Body, Labels, Target *string
	Draft                       *bool
}

// EditPull writes an edit.
func (p *Pulls) EditPull(sc Scope, id string, e PullEdit, now int64) error {
	return p.env.Do(sc, true, func(q *Q) error {
		sets, args := []string{"updated_at = ?"}, []any{now}
		if e.Title != nil {
			sets, args = append(sets, "title = ?"), append(args, *e.Title)
		}
		if e.Body != nil {
			sets, args = append(sets, "body = ?"), append(args, *e.Body)
		}
		if e.Draft != nil {
			sets, args = append(sets, "draft = ?"), append(args, b2i(*e.Draft))
		}
		if e.Labels != nil {
			sets, args = append(sets, "labels = ?"), append(args, *e.Labels)
		}
		if e.Target != nil {
			sets, args = append(sets, "target_branch = ?"), append(args, *e.Target)
		}
		res, err := q.Exec(`UPDATE pull_requests SET `+strings.Join(sets, ", ")+` WHERE base_id = ? AND id = ?`, append(args, q.Base(), id)...)
		return noRowsAffected(res, err)
	})
}

func (q *Q) addPerson(pullID, kind, name, by string, now int64) error {
	_, err := q.Exec(`INSERT INTO pull_people(base_id, pull_id, kind, name, added_by, added_at) VALUES(?,?,?,?,?,?) ON CONFLICT(base_id, pull_id, kind, name) DO NOTHING`,
		q.Base(), pullID, kind, name, by, now)
	return err
}

// AddPullPerson adds an assignee, a requested reviewer or a requested group; adding one again changes nothing. The pull
// request must be the Organization's.
func (p *Pulls) AddPullPerson(sc Scope, pullID, kind, name, by string, now int64) error {
	return p.env.Do(sc, true, func(q *Q) error {
		if err := q.hasPull(pullID); err != nil {
			return err
		}
		return q.addPerson(pullID, kind, name, by, now)
	})
}

// RemovePullPerson removes one.
func (p *Pulls) RemovePullPerson(sc Scope, pullID, kind, name string) error {
	return p.env.Do(sc, true, func(q *Q) error {
		_, err := q.Exec(`DELETE FROM pull_people WHERE base_id = ? AND pull_id = ? AND kind = ? AND name = ?`, q.Base(), pullID, kind, name)
		return err
	})
}

func (q *Q) addRevision(pullID, head, base string, forced bool, actor string, now int64) error {
	_, err := q.Exec(`INSERT INTO pull_revisions(base_id, pull_id, seq, head_sha, base_sha, forced, actor, created_at)
		SELECT ?, ?, COALESCE(MAX(seq), 0) + 1, ?, ?, ?, ?, ? FROM pull_revisions WHERE base_id = ? AND pull_id = ?`,
		q.Base(), pullID, head, base, b2i(forced), actor, now, q.Base(), pullID)
	return err
}

// AddPullRevision records the head and base at an update.
func (p *Pulls) AddPullRevision(sc Scope, pullID, head, base string, forced bool, actor string, now int64) error {
	return p.env.Do(sc, true, func(q *Q) error {
		if err := q.hasPull(pullID); err != nil {
			return err
		}
		return q.addRevision(pullID, head, base, forced, actor, now)
	})
}

// PullRevisionRow is one revision of a pull request.
type PullRevisionRow struct {
	Seq              int
	HeadSHA, BaseSHA string
	Forced           bool
	Actor            string
	CreatedAt        int64
}

// PullRevisions lists a pull request's revisions, oldest first.
func (p *Pulls) PullRevisions(sc Scope, pullID string) ([]PullRevisionRow, error) {
	out := []PullRevisionRow{}
	err := p.env.Do(sc, false, func(q *Q) error {
		rows, err := q.Query(`SELECT seq, head_sha, base_sha, forced, actor, created_at FROM pull_revisions WHERE base_id = ? AND pull_id = ? ORDER BY seq`, q.Base(), pullID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var r PullRevisionRow
			var forced int
			if err := rows.Scan(&r.Seq, &r.HeadSHA, &r.BaseSHA, &forced, &r.Actor, &r.CreatedAt); err != nil {
				return err
			}
			r.Forced = forced != 0
			out = append(out, r)
		}
		return rows.Err()
	})
	return out, err
}

// MovePullTips records the tips a pull request now has.
func (p *Pulls) MovePullTips(sc Scope, id, head, base, mergeBase string, now int64) error {
	return p.env.Do(sc, true, func(q *Q) error {
		_, err := q.Exec(`UPDATE pull_requests SET head_sha = ?, base_sha = ?, merge_base = ?, updated_at = ? WHERE base_id = ? AND id = ?`, head, base, mergeBase, now, q.Base(), id)
		return err
	})
}

// PullJudgment is a judgment of mergeability (Files is the JSON list).
type PullJudgment struct {
	State, Files, Reason string
	Behind, Ahead        int
}

// SetPullJudgment stores a judgment with the tips it was made for; it is kept only if the pull request is still at them.
func (p *Pulls) SetPullJudgment(sc Scope, id, head, base string, m PullJudgment, now int64) error {
	return p.env.Do(sc, true, func(q *Q) error {
		_, err := q.Exec(`UPDATE pull_requests SET merge_state = ?, merge_files = ?, merge_behind = ?, merge_ahead = ?, merge_checked_head = ?, merge_checked_base = ?,
			merge_checked_at = ?, merge_reason = ? WHERE base_id = ? AND id = ? AND head_sha = ? AND base_sha = ?`,
			m.State, m.Files, m.Behind, m.Ahead, head, base, now, m.Reason, q.Base(), id, head, base)
		return err
	})
}

// ClosePull closes an open pull request; ReopenPull opens a closed one again.
func (p *Pulls) ClosePull(sc Scope, id, by string, now int64) error {
	return p.env.Do(sc, true, func(q *Q) error {
		_, err := q.Exec(`UPDATE pull_requests SET state = 'closed', closed_at = ?, closed_by = ?, auto_merge = '', updated_at = ? WHERE base_id = ? AND id = ? AND state = 'open'`, now, by, now, q.Base(), id)
		return err
	})
}

// ReopenPull opens a closed pull request again.
func (p *Pulls) ReopenPull(sc Scope, id string, now int64) error {
	return p.env.Do(sc, true, func(q *Q) error {
		_, err := q.Exec(`UPDATE pull_requests SET state = 'open', closed_at = 0, closed_by = '', updated_at = ? WHERE base_id = ? AND id = ? AND state = 'closed'`, now, q.Base(), id)
		return err
	})
}

// MergePull records that an open pull request landed; false means it was not open (or not the Organization's).
func (p *Pulls) MergePull(sc Scope, id, commit, method, by string, now int64) (bool, error) {
	var landed bool
	err := p.env.Do(sc, true, func(q *Q) error {
		res, err := q.Exec(`UPDATE pull_requests SET state = 'merged', merge_commit = ?, merge_method = ?, merged_by = ?, merged_at = ?, auto_merge = '', updated_at = ?
			WHERE base_id = ? AND id = ? AND state = 'open'`, commit, method, by, now, now, q.Base(), id)
		if err != nil {
			return err
		}
		n, _ := res.RowsAffected()
		landed = n == 1
		return nil
	})
	return landed, err
}

// SetPullAutoMerge turns auto-merge on (with a method) or off ("").
func (p *Pulls) SetPullAutoMerge(sc Scope, id, method, by string, now int64) error {
	return p.env.Do(sc, true, func(q *Q) error {
		_, err := q.Exec(`UPDATE pull_requests SET auto_merge = ?, auto_merge_by = ?, updated_at = ? WHERE base_id = ? AND id = ? AND state = 'open'`, method, by, now, q.Base(), id)
		return err
	})
}

// LinkPullRun records that a run (an id of the run tables, which are not in the wall yet) belongs to a pull request.
func (p *Pulls) LinkPullRun(sc Scope, pullID, runID, head string, now int64) error {
	return p.env.Do(sc, true, func(q *Q) error {
		if err := q.hasPull(pullID); err != nil {
			return err
		}
		_, err := q.Exec(`INSERT INTO pull_runs(base_id, pull_id, run_id, head_sha, created_at) VALUES(?,?,?,?,?) ON CONFLICT(base_id, pull_id, run_id) DO NOTHING`,
			q.Base(), pullID, runID, head, now)
		return err
	})
}

// PullCandidate is an open pull request that asked for auto-merge.
type PullCandidate struct{ RepoID, ID string }

// AutoMergeCandidates lists the Organization's open pull requests that asked for auto-merge.
func (p *Pulls) AutoMergeCandidates(sc Scope) ([]PullCandidate, error) {
	var out []PullCandidate
	err := p.env.Do(sc, false, func(q *Q) error {
		rows, err := q.Query(`SELECT repo_id, id FROM pull_requests WHERE base_id = ? AND state = 'open' AND auto_merge <> '' ORDER BY updated_at LIMIT 500`, q.Base())
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var c PullCandidate
			if err := rows.Scan(&c.RepoID, &c.ID); err != nil {
				return err
			}
			out = append(out, c)
		}
		return rows.Err()
	})
	return out, err
}

// OpenReviewRequests counts the open pull requests of a repository a person has been asked to review.
func (p *Pulls) OpenReviewRequests(sc Scope, repoID, name string) (int, error) {
	var n int
	err := p.env.Do(sc, false, func(q *Q) error {
		return q.QueryRow(`SELECT count(*) FROM pull_people pp JOIN pull_requests pr ON pr.base_id = pp.base_id AND pr.id = pp.pull_id
			WHERE pp.base_id = ? AND pr.repo_id = ? AND pr.state = 'open' AND pp.kind = 'reviewer' AND pp.name = ?`, q.Base(), repoID, name).Scan(&n)
	})
	return n, err
}

// noRowsAffected turns a statement that changed nothing into ErrNotFound (what it was told to change is not the
// Organization's, or is not there).
func noRowsAffected(res sql.Result, err error) error {
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// UnlinkPullRun removes the Organization's links from pull requests to a run that is gone.
func (p *Pulls) UnlinkPullRun(sc Scope, runID string) error {
	return p.env.Do(sc, true, func(q *Q) error {
		_, err := q.Exec(`DELETE FROM pull_runs WHERE base_id = ? AND run_id = ?`, q.Base(), runID)
		return err
	})
}
