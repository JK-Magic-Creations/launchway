package store

import (
	"fmt"
	"strconv"
	"strings"
)

// What pull requests from forks, the repository overview and the pipelines' gate for a fork's pull request need of
// the pull request tables. Every statement is for one Organization (a fork and its parent are repositories of the same
// Organization, and a pull request is found through its repository in the Organization's own tables).

// NextPullNumber reserves the next number of a repository (the repository must be the Organization's).
func (p *Pulls) NextPullNumber(sc Scope, repoID string) (int, error) {
	var number int
	err := p.env.Do(sc, true, func(q *Q) error {
		if err := q.hasRepo(repoID); err != nil {
			return err
		}
		var next int
		if err := q.QueryRow(`INSERT INTO pull_counters(base_id, repo_id, next_number) VALUES(?, ?, 2)
			ON CONFLICT(base_id, repo_id) DO UPDATE SET next_number = pull_counters.next_number + 1 RETURNING next_number`, q.Base(), repoID).Scan(&next); err != nil {
			return err
		}
		number = next - 1
		return nil
	})
	return number, err
}

// SetPullEdits sets whether maintainers of the target repository may push to a pull request's source branch in the fork.
func (p *Pulls) SetPullEdits(sc Scope, repoID string, number int, on bool) error {
	return p.env.Do(sc, true, func(q *Q) error {
		res, err := q.Exec(`UPDATE pull_requests SET allow_maintainer_edits = ? WHERE base_id = ? AND repo_id = ? AND number = ?`, b2i(on), q.Base(), repoID, number)
		return noPullAffected(res, err, number)
	})
}

// ApproveRunHead records the head commit a person approved to run the pipeline of a pull request from a fork.
func (p *Pulls) ApproveRunHead(sc Scope, repoID string, number int, head string) error {
	return p.env.Do(sc, true, func(q *Q) error {
		res, err := q.Exec(`UPDATE pull_requests SET run_approved_head = ? WHERE base_id = ? AND repo_id = ? AND number = ?`, head, q.Base(), repoID, number)
		return noPullAffected(res, err, number)
	})
}

// ForkPull is what the gate that starts pipelines for a fork's pull request needs of it.
type ForkPull struct {
	Number       int
	Author       string
	SourceRepo   string // the fork's repository ID; empty: not from a fork
	HeadSHA      string
	ApprovedHead string
	State        string
}

// ForkPullOf reads a pull request of a repository by number.
func (p *Pulls) ForkPullOf(sc Scope, repoID string, number int) (ForkPull, error) {
	var f ForkPull
	err := p.env.Do(sc, false, func(q *Q) error {
		err := q.QueryRow(`SELECT number, author, source_repo_id, head_sha, run_approved_head, state FROM pull_requests WHERE base_id = ? AND repo_id = ? AND number = ?`,
			q.Base(), repoID, number).Scan(&f.Number, &f.Author, &f.SourceRepo, &f.HeadSHA, &f.ApprovedHead, &f.State)
		if isNoRows(err) {
			return fmt.Errorf("no pull request %d", number)
		}
		return err
	})
	return f, err
}

// AuthorHasMergedPull reports whether a person has a pull request merged into the repository: a contributor whose work
// was accepted before is not a first-timer.
func (p *Pulls) AuthorHasMergedPull(sc Scope, repoID, author string) (bool, error) {
	var n int
	err := p.env.Do(sc, false, func(q *Q) error {
		return q.QueryRow(`SELECT count(*) FROM pull_requests WHERE base_id = ? AND repo_id = ? AND author = ? AND state = 'merged'`, q.Base(), repoID, author).Scan(&n)
	})
	return n > 0, err
}

// ForkSourceRef is an open pull request that takes its head from a branch of a fork: the repository it is in and its number.
type ForkSourceRef struct {
	RepoID string
	Number int
}

// OpenPullsFromFork finds the open pull requests of the Organization that take their head from a branch of the fork.
func (p *Pulls) OpenPullsFromFork(sc Scope, fork, branch string) ([]ForkSourceRef, error) {
	var out []ForkSourceRef
	err := p.env.Do(sc, false, func(q *Q) error {
		rows, err := q.Query(`SELECT repo_id, number FROM pull_requests WHERE base_id = ? AND source_repo_id = ? AND source_branch = ? AND state = 'open'`, q.Base(), fork, branch)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var r ForkSourceRef
			if err := rows.Scan(&r.RepoID, &r.Number); err != nil {
				return err
			}
			out = append(out, r)
		}
		return rows.Err()
	})
	return out, err
}

func noPullAffected(res interface{ RowsAffected() (int64, error) }, err error, number int) error {
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return fmt.Errorf("no pull request %d", number)
	}
	return nil
}

// PullActivity returns when pull requests of the repositories were opened, merged and closed (without merging), at or
// before `until`, newest first.
func (p *Pulls) PullActivity(sc Scope, repoIDs []string, actor string, until int64, limit int) ([]ActivityRow, error) {
	if len(repoIDs) == 0 {
		return nil, nil
	}
	var out []ActivityRow
	err := p.env.Do(sc, false, func(q *Q) error {
		ph := strings.TrimSuffix(strings.Repeat("?,", len(repoIDs)), ",")
		if until == 0 {
			until = 1<<62 - 1
		}
		// One row per event: the three dates of a pull request are three events. who keeps the events a person made.
		branch := func(kind, who, at, extra string) (string, []any) {
			text := `SELECT '` + kind + `', repo_id, number, title, ` + who + `, ` + at + ` FROM pull_requests WHERE base_id = ? AND repo_id IN (` + ph + `) AND ` + at + ` > 0 AND ` + at + ` <= ?` + extra
			a := []any{q.Base()}
			for _, id := range repoIDs {
				a = append(a, id)
			}
			a = append(a, until)
			if actor != "" {
				text += ` AND ` + who + ` = ?`
				a = append(a, actor)
			}
			return text, a
		}
		t1, a1 := branch("pull_opened", "author", "created_at", "")
		t2, a2 := branch("pull_merged", "merged_by", "merged_at", "")
		t3, a3 := branch("pull_closed", "closed_by", "closed_at", ` AND merged_at = 0`)
		text := t1 + ` UNION ALL ` + t2 + ` UNION ALL ` + t3 + ` ORDER BY 6 DESC, 3 DESC LIMIT ?`
		all := append(append(a1, a2...), a3...)
		rows, err := q.Query(text, append(all, limit)...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var r ActivityRow
			if err := rows.Scan(&r.Kind, &r.Target, &r.Number, &r.Title, &r.Who, &r.At); err != nil {
				return err
			}
			r.Key = r.Target + "#" + strconv.Itoa(r.Number)
			out = append(out, r)
		}
		return rows.Err()
	})
	return out, err
}

// OpenPullCounts returns how many pull requests are open in each of the Organization's repositories (the ones with none are left out).
func (p *Pulls) OpenPullCounts(sc Scope) (map[string]int, error) {
	out := map[string]int{}
	err := p.env.Do(sc, false, func(q *Q) error {
		return rowsScanPaged(q, `t.repo_id, t.n`, `(SELECT repo_id, count(*) AS n FROM pull_requests WHERE base_id = ? AND state = 'open' GROUP BY repo_id) t WHERE 1 = 1`, []any{q.Base()}, []string{"t.repo_id"}, func(r Row) error {
			var id string
			var n int
			if err := r.Scan(&id, &n); err != nil {
				return err
			}
			out[id] = n
			return nil
		})
	})
	return out, err
}
