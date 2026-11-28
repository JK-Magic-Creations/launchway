package store

// The rules of a hosted repository (protected branches and their merge rules, the pipeline writers of a branch, the
// protected tags), Organization tables from schema 87. Every statement names base_id, so a repository ID that belongs
// to another Organization finds no rows and changes none, as one that does not exist.

// hasRepo is ErrNotFound unless the Organization has a repository with that ID: a rule or a hook is only ever written
// for a repository of the Organization writing it, so a repository ID of another Organization can be given a rule by
// no one (the API finds the repository through its own scope first; this is the second check).
func (q *Q) hasRepo(repoID string) error {
	var one int
	return noRowsToNotFound(q.QueryRow(`SELECT 1 FROM forge_repositories WHERE base_id = ? AND id = ?`, q.Base(), repoID).Scan(&one))
}

// BranchRuleRow is one row of branch_rules: a protected pattern and its merge rules.
type BranchRuleRow struct {
	ID, Pattern, PushRole, CreatedBy                         string
	CreatedAt                                                int64
	RequiredApprovals                                        int
	ApprovalRole, RequiredChecks, Extra                      string
	UpToDate, Resolved, NoSelfApproval, Signed, BypassAdmins bool
}

const branchRuleCols = `pattern, required_approvals, approval_role, required_checks, require_up_to_date, require_resolved, no_self_approval, require_signed, bypass_admins, extra`

// BranchRules lists a repository's rules by pattern.
func (f *Forge) BranchRules(sc Scope, repoID string) ([]BranchRuleRow, error) {
	var out []BranchRuleRow
	err := f.env.Do(sc, false, func(q *Q) error {
		rows, err := q.Query(`SELECT `+branchRuleCols+` FROM branch_rules WHERE base_id = ? AND repo_id = ? ORDER BY pattern`, q.Base(), repoID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var r BranchRuleRow
			var up, res, self, sig, byp int
			if err := rows.Scan(&r.Pattern, &r.RequiredApprovals, &r.ApprovalRole, &r.RequiredChecks, &up, &res, &self, &sig, &byp, &r.Extra); err != nil {
				return err
			}
			r.UpToDate, r.Resolved, r.NoSelfApproval, r.Signed, r.BypassAdmins = up != 0, res != 0, self != 0, sig != 0, byp != 0
			out = append(out, r)
		}
		return rows.Err()
	})
	return out, err
}

// BranchPatterns returns a repository's protected patterns, sorted.
func (f *Forge) BranchPatterns(sc Scope, repoID string) ([]string, error) {
	out := []string{}
	err := f.env.Do(sc, false, func(q *Q) error {
		rows, err := q.Query(`SELECT pattern FROM branch_rules WHERE base_id = ? AND repo_id = ? ORDER BY pattern`, q.Base(), repoID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var p string
			if err := rows.Scan(&p); err != nil {
				return err
			}
			out = append(out, p)
		}
		return rows.Err()
	})
	return out, err
}

// SetBranchPatterns makes the repository's protected patterns exactly clean in one transaction: a pattern that stays
// keeps its row (and its merge rules), one that goes is deleted, a new one is added with the ID newID gives.
func (f *Forge) SetBranchPatterns(sc Scope, repoID string, clean []string, now int64, by string, newID func() string) error {
	return f.env.Do(sc, true, func(q *Q) error {
		if err := q.hasRepo(repoID); err != nil {
			return err
		}
		rows, err := q.Query(`SELECT pattern FROM branch_rules WHERE base_id = ? AND repo_id = ?`, q.Base(), repoID)
		if err != nil {
			return err
		}
		had := map[string]bool{}
		for rows.Next() {
			var p string
			if err := rows.Scan(&p); err != nil {
				rows.Close()
				return err
			}
			had[p] = true
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return err
		}
		rows.Close()
		keep := map[string]bool{}
		for _, p := range clean {
			keep[p] = true
		}
		for p := range had {
			if !keep[p] {
				if _, err := q.Exec(`DELETE FROM branch_rules WHERE base_id = ? AND repo_id = ? AND pattern = ?`, q.Base(), repoID, p); err != nil {
					return err
				}
			}
		}
		for _, p := range clean {
			if had[p] {
				continue
			}
			if _, err := q.Exec(`INSERT INTO branch_rules(base_id, id, repo_id, pattern, push_role, created_at, created_by) VALUES(?,?,?,?,?,?,?)`,
				q.Base(), newID(), repoID, p, "admin", now, by); err != nil {
				return err
			}
		}
		return nil
	})
}

// SetBranchRule writes the merge rules of one pattern, protecting the pattern if it was not protected yet.
func (f *Forge) SetBranchRule(sc Scope, repoID string, r BranchRuleRow) error {
	return f.env.Do(sc, true, func(q *Q) error {
		if err := q.hasRepo(repoID); err != nil {
			return err
		}
		res, err := q.Exec(`UPDATE branch_rules SET required_approvals = ?, approval_role = ?, required_checks = ?, require_up_to_date = ?, require_resolved = ?,
		no_self_approval = ?, require_signed = ?, bypass_admins = ?, extra = ? WHERE base_id = ? AND repo_id = ? AND pattern = ?`,
			r.RequiredApprovals, r.ApprovalRole, r.RequiredChecks, b2i(r.UpToDate), b2i(r.Resolved), b2i(r.NoSelfApproval), b2i(r.Signed), b2i(r.BypassAdmins), r.Extra,
			q.Base(), repoID, r.Pattern)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n > 0 {
			return nil
		}
		_, err = q.Exec(`INSERT INTO branch_rules(base_id, id, repo_id, pattern, push_role, created_at, created_by, required_approvals, approval_role, required_checks,
		require_up_to_date, require_resolved, no_self_approval, require_signed, bypass_admins, extra) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			q.Base(), r.ID, repoID, r.Pattern, "admin", r.CreatedAt, r.CreatedBy, r.RequiredApprovals, r.ApprovalRole, r.RequiredChecks,
			b2i(r.UpToDate), b2i(r.Resolved), b2i(r.NoSelfApproval), b2i(r.Signed), b2i(r.BypassAdmins), r.Extra)
		return err
	})
}

// BranchWriterRow is one row of branch_writers; Projects and Files are the JSON lists the columns hold.
type BranchWriterRow struct {
	ID, Branch, Projects, Files string
	CreatedAt                   int64
}

// BranchWriters returns a repository's pipeline writer rules in the order they were made.
func (f *Forge) BranchWriters(sc Scope, repoID string) ([]BranchWriterRow, error) {
	var out []BranchWriterRow
	err := f.env.Do(sc, false, func(q *Q) error {
		rows, err := q.Query(`SELECT branch, projects, files FROM branch_writers WHERE base_id = ? AND repo_id = ? ORDER BY created_at, id`, q.Base(), repoID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var w BranchWriterRow
			if err := rows.Scan(&w.Branch, &w.Projects, &w.Files); err != nil {
				return err
			}
			out = append(out, w)
		}
		return rows.Err()
	})
	return out, err
}

// ReplaceBranchWriters replaces a repository's pipeline writer rules in one transaction.
func (f *Forge) ReplaceBranchWriters(sc Scope, repoID string, ws []BranchWriterRow, by string) error {
	return f.env.Do(sc, true, func(q *Q) error {
		if err := q.hasRepo(repoID); err != nil {
			return err
		}
		if _, err := q.Exec(`DELETE FROM branch_writers WHERE base_id = ? AND repo_id = ?`, q.Base(), repoID); err != nil {
			return err
		}
		for _, w := range ws {
			if _, err := q.Exec(`INSERT INTO branch_writers(base_id, id, repo_id, branch, projects, files, created_at, created_by) VALUES(?,?,?,?,?,?,?,?)`,
				q.Base(), w.ID, repoID, w.Branch, w.Projects, w.Files, w.CreatedAt, by); err != nil {
				return err
			}
		}
		return nil
	})
}

// TagRuleRow is one row of tag_rules; Pipelines is the JSON list the column holds.
type TagRuleRow struct {
	ID, Pattern, CreateRole, ChangeRole, Pipelines string
	CreatedAt                                      int64
}

// TagRules returns a repository's protected tag rules in the order they were made.
func (f *Forge) TagRules(sc Scope, repoID string) ([]TagRuleRow, error) {
	var out []TagRuleRow
	err := f.env.Do(sc, false, func(q *Q) error {
		rows, err := q.Query(`SELECT pattern, create_role, change_role, pipelines FROM tag_rules WHERE base_id = ? AND repo_id = ? ORDER BY created_at, pattern`, q.Base(), repoID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var r TagRuleRow
			if err := rows.Scan(&r.Pattern, &r.CreateRole, &r.ChangeRole, &r.Pipelines); err != nil {
				return err
			}
			out = append(out, r)
		}
		return rows.Err()
	})
	return out, err
}

// ReplaceTagRules replaces a repository's tag rules in one transaction.
func (f *Forge) ReplaceTagRules(sc Scope, repoID string, rs []TagRuleRow, by string) error {
	return f.env.Do(sc, true, func(q *Q) error {
		if err := q.hasRepo(repoID); err != nil {
			return err
		}
		if _, err := q.Exec(`DELETE FROM tag_rules WHERE base_id = ? AND repo_id = ?`, q.Base(), repoID); err != nil {
			return err
		}
		for _, r := range rs {
			if _, err := q.Exec(`INSERT INTO tag_rules(base_id, id, repo_id, pattern, create_role, change_role, pipelines, created_at, created_by) VALUES(?,?,?,?,?,?,?,?,?)`,
				q.Base(), r.ID, repoID, r.Pattern, r.CreateRole, r.ChangeRole, r.Pipelines, r.CreatedAt, by); err != nil {
				return err
			}
		}
		return nil
	})
}
