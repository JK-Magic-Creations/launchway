package store

// The conversation of a pull request (comments and reviews), its merge queue, the files a person marked viewed, a
// repository's pull request settings and the lists that wait on a person. See forge_pulls.go for the rules every
// statement here follows.

import "database/sql"

// PullCommentRow is one row of pull_comments.
type PullCommentRow struct {
	ID, ReviewID, ThreadID, Author, Body, Path, CommitSHA, Side string
	StartLine, Line, OrigLine                                   int
	Suggestion                                                  string
	HasSuggestion                                               bool
	AppliedSHA                                                  string
	Outdated, Resolved                                          bool
	ResolvedBy                                                  string
	Deleted                                                     bool
	CreatedAt, UpdatedAt                                        int64
}

const pullCommentCols = `id, review_id, thread_id, author, body, path, commit_sha, side, start_line, line, orig_line, suggestion, has_suggestion, applied_sha, outdated, resolved, resolved_by, deleted, created_at, updated_at`

func scanPullComment(sc interface{ Scan(...any) error }) (PullCommentRow, error) {
	var c PullCommentRow
	var hs, out, res, del int
	err := sc.Scan(&c.ID, &c.ReviewID, &c.ThreadID, &c.Author, &c.Body, &c.Path, &c.CommitSHA, &c.Side, &c.StartLine, &c.Line, &c.OrigLine, &c.Suggestion, &hs,
		&c.AppliedSHA, &out, &res, &c.ResolvedBy, &del, &c.CreatedAt, &c.UpdatedAt)
	c.HasSuggestion, c.Outdated, c.Resolved, c.Deleted = hs != 0, out != 0, res != 0, del != 0
	return c, err
}

// AddPullComment stores a comment of a pull request of the Organization.
func (p *Pulls) AddPullComment(sc Scope, pullID string, c PullCommentRow) error {
	return p.env.Do(sc, true, func(q *Q) error {
		if err := q.hasPull(pullID); err != nil {
			return err
		}
		_, err := q.Exec(`INSERT INTO pull_comments(base_id, id, pull_id, review_id, thread_id, author, body, path, commit_sha, side, start_line, line, orig_line, suggestion, has_suggestion, created_at, updated_at)
			VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, q.Base(), c.ID, pullID, c.ReviewID, c.ThreadID, c.Author, c.Body, c.Path, c.CommitSHA, c.Side, c.StartLine, c.Line, c.OrigLine,
			c.Suggestion, b2i(c.HasSuggestion), c.CreatedAt, c.UpdatedAt)
		return err
	})
}

// PullComment finds a comment of a pull request.
func (p *Pulls) PullComment(sc Scope, pullID, id string) (PullCommentRow, error) {
	var c PullCommentRow
	err := p.env.Do(sc, false, func(q *Q) error {
		var err error
		c, err = scanPullComment(q.QueryRow(`SELECT `+pullCommentCols+` FROM pull_comments WHERE base_id = ? AND pull_id = ? AND id = ?`, q.Base(), pullID, id))
		return noRowsToNotFound(err)
	})
	return c, err
}

// PullComments lists every comment of a pull request, oldest first.
func (p *Pulls) PullComments(sc Scope, pullID string) ([]PullCommentRow, error) {
	out := []PullCommentRow{}
	err := p.env.Do(sc, false, func(q *Q) error {
		rows, err := q.Query(`SELECT `+pullCommentCols+` FROM pull_comments WHERE base_id = ? AND pull_id = ? ORDER BY created_at, id`, q.Base(), pullID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			c, err := scanPullComment(rows)
			if err != nil {
				return err
			}
			out = append(out, c)
		}
		return rows.Err()
	})
	return out, err
}

// EditPullComment changes a comment's text and suggestion.
func (p *Pulls) EditPullComment(sc Scope, pullID, id, body, sugg string, hasSugg bool, now int64) error {
	return p.env.Do(sc, true, func(q *Q) error {
		res, err := q.Exec(`UPDATE pull_comments SET body = ?, suggestion = ?, has_suggestion = ?, updated_at = ? WHERE base_id = ? AND pull_id = ? AND id = ?`,
			body, sugg, b2i(hasSugg), now, q.Base(), pullID, id)
		return noRowsAffected(res, err)
	})
}

// DeletePullComment removes a comment's text (the thread keeps its shape).
func (p *Pulls) DeletePullComment(sc Scope, pullID, id string, now int64) error {
	return p.env.Do(sc, true, func(q *Q) error {
		_, err := q.Exec(`UPDATE pull_comments SET deleted = 1, updated_at = ? WHERE base_id = ? AND pull_id = ? AND id = ?`, now, q.Base(), pullID, id)
		return err
	})
}

// ResolvePullThread marks every comment of a thread resolved (or open again); ErrNotFound if the thread has none.
func (p *Pulls) ResolvePullThread(sc Scope, pullID, thread, by string, on bool, now int64) error {
	return p.env.Do(sc, true, func(q *Q) error {
		res, err := q.Exec(`UPDATE pull_comments SET resolved = ?, resolved_by = ?, updated_at = ? WHERE base_id = ? AND pull_id = ? AND thread_id = ?`, b2i(on), by, now, q.Base(), pullID, thread)
		return noRowsAffected(res, err)
	})
}

// ReanchorPullComment moves a review comment's anchor.
func (p *Pulls) ReanchorPullComment(sc Scope, pullID, id string, line, start int, sha string, outdated bool) error {
	return p.env.Do(sc, true, func(q *Q) error {
		_, err := q.Exec(`UPDATE pull_comments SET line = ?, start_line = ?, commit_sha = ?, outdated = ? WHERE base_id = ? AND pull_id = ? AND id = ?`, line, start, sha, b2i(outdated), q.Base(), pullID, id)
		return err
	})
}

// MarkPullCommentApplied records the commit that applied a suggestion.
func (p *Pulls) MarkPullCommentApplied(sc Scope, pullID, id, sha string) error {
	return p.env.Do(sc, true, func(q *Q) error {
		res, err := q.Exec(`UPDATE pull_comments SET applied_sha = ? WHERE base_id = ? AND pull_id = ? AND id = ?`, sha, q.Base(), pullID, id)
		return noRowsAffected(res, err)
	})
}

// PullReviewRow is one row of pull_reviews (Groups is the JSON list).
type PullReviewRow struct {
	ID, Author, Verdict, Body, CommitSHA, Role, State string
	DismissedBy, DismissedReason, Groups              string
	CreatedAt                                         int64
}

const pullReviewCols = `id, author, verdict, body, commit_sha, author_role, state, dismissed_by, dismissed_reason, created_at, reviewer_groups`

func scanPullReview(sc interface{ Scan(...any) error }) (PullReviewRow, error) {
	var r PullReviewRow
	err := sc.Scan(&r.ID, &r.Author, &r.Verdict, &r.Body, &r.CommitSHA, &r.Role, &r.State, &r.DismissedBy, &r.DismissedReason, &r.CreatedAt, &r.Groups)
	return r, err
}

// AddPullReview stores a review of a pull request of the Organization.
func (p *Pulls) AddPullReview(sc Scope, pullID string, r PullReviewRow) error {
	return p.env.Do(sc, true, func(q *Q) error {
		if err := q.hasPull(pullID); err != nil {
			return err
		}
		_, err := q.Exec(`INSERT INTO pull_reviews(base_id, id, pull_id, author, verdict, body, commit_sha, author_role, created_at, reviewer_groups) VALUES(?,?,?,?,?,?,?,?,?,?)`,
			q.Base(), r.ID, pullID, r.Author, r.Verdict, r.Body, r.CommitSHA, r.Role, r.CreatedAt, r.Groups)
		return err
	})
}

// PullReview finds a review of a pull request.
func (p *Pulls) PullReview(sc Scope, pullID, id string) (PullReviewRow, error) {
	var r PullReviewRow
	err := p.env.Do(sc, false, func(q *Q) error {
		var err error
		r, err = scanPullReview(q.QueryRow(`SELECT `+pullReviewCols+` FROM pull_reviews WHERE base_id = ? AND pull_id = ? AND id = ?`, q.Base(), pullID, id))
		return noRowsToNotFound(err)
	})
	return r, err
}

// PullReviews lists the reviews of a pull request, oldest first.
func (p *Pulls) PullReviews(sc Scope, pullID string) ([]PullReviewRow, error) {
	out := []PullReviewRow{}
	err := p.env.Do(sc, false, func(q *Q) error {
		rows, err := q.Query(`SELECT `+pullReviewCols+` FROM pull_reviews WHERE base_id = ? AND pull_id = ? ORDER BY created_at, id`, q.Base(), pullID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			r, err := scanPullReview(rows)
			if err != nil {
				return err
			}
			out = append(out, r)
		}
		return rows.Err()
	})
	return out, err
}

// DismissPullReview marks a submitted review dismissed; ErrNotFound if there is none to dismiss.
func (p *Pulls) DismissPullReview(sc Scope, pullID, id, by, reason string) error {
	return p.env.Do(sc, true, func(q *Q) error {
		res, err := q.Exec(`UPDATE pull_reviews SET state = 'dismissed', dismissed_by = ?, dismissed_reason = ? WHERE base_id = ? AND pull_id = ? AND id = ? AND state = 'submitted'`,
			by, reason, q.Base(), pullID, id)
		return noRowsAffected(res, err)
	})
}

// ---- the merge queue ----

// PullQueueRow is an entry of a branch's merge queue with its pull request's number and title.
type PullQueueRow struct {
	Seq                                    int64
	PullID                                 string
	Number                                 int
	Title, Branch, State, Method, QueuedBy string
	Priority                               int
	HeadSHA, TestedSHA, RunIDs, Reason     string
	QueuedAt, UpdatedAt                    int64
	Position                               int // 1 for the front; 0 for a removed entry (PullQueueEntry only)
}

const pullQueueCols = `q.seq, q.pull_id, pr.number, pr.title, q.branch, q.state, q.method, q.queued_by, q.priority, q.head_sha, q.tested_sha, q.run_ids, q.reason, q.queued_at, q.updated_at`

func scanPullQueue(sc interface{ Scan(...any) error }) (PullQueueRow, error) {
	var e PullQueueRow
	err := sc.Scan(&e.Seq, &e.PullID, &e.Number, &e.Title, &e.Branch, &e.State, &e.Method, &e.QueuedBy, &e.Priority, &e.HeadSHA, &e.TestedSHA, &e.RunIDs, &e.Reason, &e.QueuedAt, &e.UpdatedAt)
	return e, err
}

func (q *Q) pullQueue(repoID, branch string) ([]PullQueueRow, error) {
	rows, err := q.Query(`SELECT `+pullQueueCols+` FROM pull_queue q JOIN pull_requests pr ON pr.base_id = q.base_id AND pr.id = q.pull_id
		WHERE q.base_id = ? AND q.repo_id = ? AND q.branch = ? AND q.state <> 'removed' ORDER BY q.priority DESC, q.seq`, q.Base(), repoID, branch)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []PullQueueRow{}
	for rows.Next() {
		e, err := scanPullQueue(rows)
		if err != nil {
			return nil, err
		}
		e.Position = len(out) + 1
		out = append(out, e)
	}
	return out, rows.Err()
}

// PullQueue lists a branch's queue: those waiting and being tested, in the order they will be taken, with positions.
func (p *Pulls) PullQueue(sc Scope, repoID, branch string) ([]PullQueueRow, error) {
	var out []PullQueueRow
	err := p.env.Do(sc, false, func(q *Q) error {
		var err error
		out, err = q.pullQueue(repoID, branch)
		return err
	})
	return out, err
}

// PullQueueEntry finds a pull request's entry (a removed one too, with its reason) and its position in its branch's
// queue; nil when it was never queued (or is not the Organization's).
func (p *Pulls) PullQueueEntry(sc Scope, pullID string) (*PullQueueRow, error) {
	var out *PullQueueRow
	err := p.env.Do(sc, false, func(q *Q) error {
		e, err := scanPullQueue(q.QueryRow(`SELECT `+pullQueueCols+` FROM pull_queue q JOIN pull_requests pr ON pr.base_id = q.base_id AND pr.id = q.pull_id WHERE q.base_id = ? AND q.pull_id = ?`, q.Base(), pullID))
		if isNoRows(err) {
			return nil
		}
		if err != nil {
			return err
		}
		e.Position = 0
		if e.State != "removed" {
			var repoID string
			if err := q.QueryRow(`SELECT repo_id FROM pull_queue WHERE base_id = ? AND pull_id = ?`, q.Base(), pullID).Scan(&repoID); err != nil {
				return err
			}
			list, err := q.pullQueue(repoID, e.Branch)
			if err != nil {
				return err
			}
			for _, x := range list {
				if x.PullID == pullID {
					e.Position = x.Position
				}
			}
		}
		out = &e
		return nil
	})
	return out, err
}

// QueuedPullBranches lists every repository and branch of the Organization that has entries to handle.
func (p *Pulls) QueuedPullBranches(sc Scope) ([][2]string, error) {
	var out [][2]string
	err := p.env.Do(sc, false, func(q *Q) error {
		return rowsScanPaged(q, `t.repo_id, t.branch`, `(SELECT DISTINCT repo_id, branch FROM pull_queue WHERE base_id = ? AND state <> 'removed') t WHERE 1 = 1`, []any{q.Base()},
			[]string{"t.repo_id", "t.branch"}, func(rw Row) error {
				var r [2]string
				if err := rw.Scan(&r[0], &r[1]); err != nil {
					return err
				}
				out = append(out, r)
				return nil
			})
	})
	return out, err
}

// SetPullQueue moves an entry to a state, with the head it was tested at and the reason.
func (p *Pulls) SetPullQueue(sc Scope, pullID, state, tested, reason string, now int64) error {
	return p.env.Do(sc, true, func(q *Q) error {
		_, err := q.Exec(`UPDATE pull_queue SET state = ?, tested_sha = ?, reason = ?, updated_at = ? WHERE base_id = ? AND pull_id = ?`, state, tested, reason, now, q.Base(), pullID)
		return err
	})
}

// SetPullQueueRuns records the runs (ids, as JSON) that tested a queued head.
func (p *Pulls) SetPullQueueRuns(sc Scope, pullID, runs string, now int64) error {
	return p.env.Do(sc, true, func(q *Q) error {
		_, err := q.Exec(`UPDATE pull_queue SET run_ids = ?, updated_at = ? WHERE base_id = ? AND pull_id = ?`, runs, now, q.Base(), pullID)
		return err
	})
}

// EnqueuePull puts a pull request of the Organization at the end of its branch's queue (replacing an earlier entry of
// its own). The entries of an Organization are numbered here once the keys are rebuilt, and by the database before.
func (p *Pulls) EnqueuePull(sc Scope, pullID, repoID, branch, method, by string, priority int, head, state string, now int64) error {
	var err error
	for try := 0; try < 4; try++ {
		err = p.env.Do(sc, true, func(q *Q) error {
			if err := q.hasPull(pullID); err != nil {
				return err
			}
			if _, err := q.Exec(`DELETE FROM pull_queue WHERE base_id = ? AND pull_id = ?`, q.Base(), pullID); err != nil {
				return err
			}
			// Until the keys are rebuilt the database numbers the entries itself (an older build inserts without a seq, and a
			// number taken here would collide with, or jump ahead of, what its identity hands out); after, the keys
			// begin with base_id, nothing generates seq, and the Organization's entries are numbered here.
			var v string
			if err := q.QueryRow(`SELECT value FROM meta WHERE key = 'wall_keys_s3_pulls'`).Scan(&v); err != nil && !isNoRows(err) {
				return err
			}
			if v != "composite" {
				_, err := q.Exec(`INSERT INTO pull_queue(base_id, pull_id, repo_id, branch, method, queued_by, queued_at, priority, state, head_sha, tested_sha, run_ids, reason, updated_at)
					VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, '', '[]', '', ?)`, q.Base(), pullID, repoID, branch, method, by, now, priority, state, head, now)
				return err
			}
			_, err := q.Exec(`INSERT INTO pull_queue(base_id, seq, pull_id, repo_id, branch, method, queued_by, queued_at, priority, state, head_sha, tested_sha, run_ids, reason, updated_at)
				SELECT ?, COALESCE(MAX(seq), 0) + 1, ?, ?, ?, ?, ?, ?, ?, ?, ?, '', '[]', '', ? FROM pull_queue WHERE base_id = ?`,
				q.Base(), pullID, repoID, branch, method, by, now, priority, state, head, now, q.Base())
			return err
		})
		if !IsConflict(err) {
			return err
		}
	}
	return err
}

// DeletePullQueueEntry removes a pull request's entry.
func (p *Pulls) DeletePullQueueEntry(sc Scope, pullID string) error {
	return p.env.Do(sc, true, func(q *Q) error {
		_, err := q.Exec(`DELETE FROM pull_queue WHERE base_id = ? AND pull_id = ?`, q.Base(), pullID)
		return err
	})
}

// ---- viewed marks ----

// PullViewedRow is a file a person marked viewed, with the blob it had then.
type PullViewedRow struct{ Path, Blob string }

// PullViewed lists the files a person marked viewed on a pull request, by path.
func (p *Pulls) PullViewed(sc Scope, pullID, person string) ([]PullViewedRow, error) {
	var out []PullViewedRow
	err := p.env.Do(sc, false, func(q *Q) error {
		rows, err := q.Query(`SELECT path, blob FROM pull_viewed WHERE base_id = ? AND pull_id = ? AND person = ? ORDER BY path`, q.Base(), pullID, person)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var r PullViewedRow
			if err := rows.Scan(&r.Path, &r.Blob); err != nil {
				return err
			}
			out = append(out, r)
		}
		return rows.Err()
	})
	return out, err
}

// ClearPullViewed removes a person's viewed marks on the paths.
func (p *Pulls) ClearPullViewed(sc Scope, pullID, person string, paths []string) error {
	return p.env.Do(sc, true, func(q *Q) error {
		for _, path := range paths {
			if _, err := q.Exec(`DELETE FROM pull_viewed WHERE base_id = ? AND pull_id = ? AND person = ? AND path = ?`, q.Base(), pullID, person, path); err != nil {
				return err
			}
		}
		return nil
	})
}

// SetPullViewed marks the paths viewed at the blobs given (a pull request of the Organization only).
func (p *Pulls) SetPullViewed(sc Scope, pullID, person string, blobs map[string]string, paths []string, now int64) error {
	return p.env.Do(sc, true, func(q *Q) error {
		if err := q.hasPull(pullID); err != nil {
			return err
		}
		for _, path := range paths {
			if _, err := q.Exec(`INSERT INTO pull_viewed(base_id, pull_id, person, path, blob, viewed_at) VALUES(?,?,?,?,?,?)
				ON CONFLICT(base_id, pull_id, person, path) DO UPDATE SET blob = excluded.blob, viewed_at = excluded.viewed_at`, q.Base(), pullID, person, path, blobs[path], now); err != nil {
				return err
			}
		}
		return nil
	})
}

// ---- a repository's pull request settings ----

// PullSettingsRow is one row of repo_pull_settings (Extra is the JSON object of settings that have no column).
type PullSettingsRow struct {
	AllowMerge, AllowSquash, AllowRebase bool
	DefaultMethod                        string
	DeleteBranch, DismissStale           bool
	MergeTemplate, SquashTemplate, Extra string
}

// PullSettings reads a repository's settings; nil when none were ever saved for it in the Organization.
func (p *Pulls) PullSettings(sc Scope, repoID string) (*PullSettingsRow, error) {
	var out *PullSettingsRow
	err := p.env.Do(sc, false, func(q *Q) error {
		var s PullSettingsRow
		var m, sq, rb, del, dis int
		err := q.QueryRow(`SELECT allow_merge, allow_squash, allow_rebase, default_method, delete_branch, dismiss_stale, merge_template, squash_template, extra
			FROM repo_pull_settings WHERE base_id = ? AND repo_id = ?`, q.Base(), repoID).Scan(&m, &sq, &rb, &s.DefaultMethod, &del, &dis, &s.MergeTemplate, &s.SquashTemplate, &s.Extra)
		if isNoRows(err) {
			return nil
		}
		if err != nil {
			return err
		}
		s.AllowMerge, s.AllowSquash, s.AllowRebase, s.DeleteBranch, s.DismissStale = m != 0, sq != 0, rb != 0, del != 0, dis != 0
		out = &s
		return nil
	})
	return out, err
}

// SetPullSettings saves a repository's settings; the repository must be the Organization's.
func (p *Pulls) SetPullSettings(sc Scope, repoID string, s PullSettingsRow, by string, now int64) error {
	return p.env.Do(sc, true, func(q *Q) error {
		if err := q.hasRepo(repoID); err != nil {
			return err
		}
		_, err := q.Exec(`INSERT INTO repo_pull_settings(base_id, repo_id, allow_merge, allow_squash, allow_rebase, default_method, delete_branch, dismiss_stale, merge_template, squash_template, updated_at, updated_by, extra)
			VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT(base_id, repo_id) DO UPDATE SET allow_merge = excluded.allow_merge, allow_squash = excluded.allow_squash, allow_rebase = excluded.allow_rebase,
			default_method = excluded.default_method, delete_branch = excluded.delete_branch, dismiss_stale = excluded.dismiss_stale, merge_template = excluded.merge_template,
			squash_template = excluded.squash_template, updated_at = excluded.updated_at, updated_by = excluded.updated_by, extra = excluded.extra`,
			q.Base(), repoID, b2i(s.AllowMerge), b2i(s.AllowSquash), b2i(s.AllowRebase), s.DefaultMethod, b2i(s.DeleteBranch), b2i(s.DismissStale), s.MergeTemplate, s.SquashTemplate, now, by, s.Extra)
		return err
	})
}

// ---- what waits on a person ----

// PullInboxRow is one pull request that waits on a person, with the time and the one extra word the reason is made of.
type PullInboxRow struct {
	RepoID, Title, Extra string
	Number               int
	At                   int64
}

// PullInboxRequested lists the open pull requests (not drafts, not the person's own) in which kind ("reviewer" for a
// person, "reviewer_group" for a group) name was asked to review; Extra is who asked (or the group's name).
func (p *Pulls) PullInboxRequested(sc Scope, kind, name, user string) ([]PullInboxRow, error) {
	extra := "pp.added_by"
	if kind == "reviewer_group" {
		extra = "pp.name"
	}
	var out []PullInboxRow
	err := p.env.Do(sc, false, func(q *Q) error {
		rows, err := q.Query(`SELECT pr.repo_id, pr.number, pr.title, pp.added_at, `+extra+` FROM pull_people pp JOIN pull_requests pr ON pr.base_id = pp.base_id AND pr.id = pp.pull_id
			WHERE pp.base_id = ? AND pp.kind = ? AND pp.name = ? AND pr.state = 'open' AND pr.draft = 0 AND pr.author <> ? ORDER BY pp.added_at DESC LIMIT 100`, q.Base(), kind, name, user)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var r PullInboxRow
			if err := rows.Scan(&r.RepoID, &r.Number, &r.Title, &r.At, &r.Extra); err != nil {
				return err
			}
			out = append(out, r)
		}
		return rows.Err()
	})
	return out, err
}

// PullInboxQueueFailed lists the person's open pull requests the merge queue took out on its own.
func (p *Pulls) PullInboxQueueFailed(sc Scope, user string) ([]PullInboxRow, error) {
	var out []PullInboxRow
	err := p.env.Do(sc, false, func(q *Q) error {
		rows, err := q.Query(`SELECT q.repo_id, pr.number, pr.title, q.updated_at, q.reason FROM pull_queue q JOIN pull_requests pr ON pr.base_id = q.base_id AND pr.id = q.pull_id
			WHERE q.base_id = ? AND q.state = 'removed' AND q.queued_by = ? AND pr.state = 'open' AND q.reason <> '' AND q.reason NOT LIKE 'taken out of the queue by %' ORDER BY q.updated_at DESC LIMIT 100`, q.Base(), user)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var r PullInboxRow
			if err := rows.Scan(&r.RepoID, &r.Number, &r.Title, &r.At, &r.Extra); err != nil {
				return err
			}
			out = append(out, r)
		}
		return rows.Err()
	})
	return out, err
}

// PullOwn is one of a person's own open pull requests.
type PullOwn struct {
	ID, RepoID, Title string
	Number            int
}

// OwnOpenPulls lists the person's open pull requests, the most recently updated first.
func (p *Pulls) OwnOpenPulls(sc Scope, author string) ([]PullOwn, error) {
	var out []PullOwn
	err := p.env.Do(sc, false, func(q *Q) error {
		rows, err := q.Query(`SELECT id, repo_id, number, title FROM pull_requests WHERE base_id = ? AND author = ? AND state = 'open' ORDER BY updated_at DESC LIMIT 200`, q.Base(), author)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var m PullOwn
			if err := rows.Scan(&m.ID, &m.RepoID, &m.Number, &m.Title); err != nil {
				return err
			}
			out = append(out, m)
		}
		return rows.Err()
	})
	return out, err
}

// OpenPull is one open pull request, for the dashboard's list of pull requests across Repositories.
type OpenPull struct {
	RepoID    string
	Number    int
	Title     string
	Author    string
	Draft     bool
	UpdatedAt int64
}

// OpenPullsPage lists the Organization's open pull requests, most recently changed first, a page at a time. With paths not nil
// only the pull requests of repositories at those paths are listed (and none for an empty list), so a person's list pages inside
// what they may read. The caller asks for the next page while it has fewer than it wants, up to its own maximum, so a request reads
// a bounded number of rows however many pull requests an installation holds.
func (p *Pulls) OpenPullsPage(sc Scope, paths []string, limit, offset int) ([]OpenPull, error) {
	var out []OpenPull
	if paths != nil && len(paths) == 0 {
		return out, nil
	}
	err := p.env.Do(sc, false, func(q *Q) error {
		var rows *sql.Rows
		var err error
		if paths == nil {
			rows, err = q.Query(`SELECT pr.repo_id, pr.number, pr.title, pr.author, pr.draft, pr.updated_at FROM pull_requests pr WHERE pr.base_id = ? AND pr.state = 'open'
				ORDER BY pr.updated_at DESC, pr.repo_id, pr.number LIMIT ? OFFSET ?`, q.Base(), limit, offset)
		} else {
			c, a := WhereIn("fr.path", paths)
			rows, err = q.Query(`SELECT pr.repo_id, pr.number, pr.title, pr.author, pr.draft, pr.updated_at FROM pull_requests pr
				JOIN forge_repositories fr ON fr.base_id = pr.base_id AND fr.id = pr.repo_id WHERE pr.base_id = ? AND pr.state = 'open' AND `+c+`
				ORDER BY pr.updated_at DESC, pr.repo_id, pr.number LIMIT ? OFFSET ?`, append(append([]any{q.Base()}, a...), limit, offset)...)
		}
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var o OpenPull
			var draft int
			if err := rows.Scan(&o.RepoID, &o.Number, &o.Title, &o.Author, &draft, &o.UpdatedAt); err != nil {
				return err
			}
			o.Draft = draft != 0
			out = append(out, o)
		}
		return rows.Err()
	})
	return out, err
}
