package store

// The mirrors of a hosted repository (schema 30, base_id from schema 89): a pull mirror keeps a repository current from
// an outside address, a push mirror copies every accepted update to one. Every statement names base_id, so another
// Organization's mirror is found, changed, claimed, synced and deleted by no one else, and a repository path or an
// address that two Organizations share is two mirrors.
//
// A mirror's credential is a reference (the name of an environment variable, a file, or a sealed token of the server),
// never a value, so there is nothing in the row to seal; what the reference may name is decided by the mirror service.

// MirrorRow is one row of repo_mirrors, with its times in Unix milliseconds.
type MirrorRow struct {
	ID, RepoID, Direction, URL, Username, CredEnv, CredFile string
	IntervalSecs                                            int64
	Enabled, Prune                                          bool
	State                                                   string
	LastTryAt, LastOKAt                                     int64
	LastError                                               string
	Failures                                                int
	NextAt, SyncedGen, DirtySince                           int64
	RefCount                                                int
	LeaseUntil, CreatedAt                                   int64
	CreatedBy                                               string
	PublishReleases                                         bool
	OutsideAPI                                              string
}

const mirrorCols = `id, repo_id, direction, url, username, cred_env, cred_file, interval_secs, enabled, prune, state, last_try_at, last_ok_at,
	last_error, failures, next_at, synced_gen, dirty_since, ref_count, lease_until, created_at, created_by, publish_releases, outside_api`

func scanMirrorRow(sc Row) (MirrorRow, error) {
	var m MirrorRow
	var enabled, prune, publish int
	err := sc.Scan(&m.ID, &m.RepoID, &m.Direction, &m.URL, &m.Username, &m.CredEnv, &m.CredFile, &m.IntervalSecs, &enabled, &prune, &m.State,
		&m.LastTryAt, &m.LastOKAt, &m.LastError, &m.Failures, &m.NextAt, &m.SyncedGen, &m.DirtySince, &m.RefCount, &m.LeaseUntil, &m.CreatedAt, &m.CreatedBy, &publish, &m.OutsideAPI)
	m.Enabled, m.Prune, m.PublishReleases = enabled != 0, prune != 0, publish != 0
	return m, err
}

// InsertMirror makes a mirror of a repository of the Organization. ErrConflict says the repository has that mirror (or
// a pull mirror) already.
func (f *Forge) InsertMirror(sc Scope, m MirrorRow) error {
	return f.env.Do(sc, true, func(q *Q) error {
		if err := q.hasRepo(m.RepoID); err != nil {
			return err
		}
		_, err := q.Exec(`INSERT INTO repo_mirrors(base_id, id, repo_id, direction, url, username, cred_env, cred_file, interval_secs, enabled, prune, state,
			next_at, created_at, created_by, publish_releases, outside_api) VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			q.Base(), m.ID, m.RepoID, m.Direction, m.URL, m.Username, m.CredEnv, m.CredFile, m.IntervalSecs, b2i(m.Enabled), b2i(m.Prune),
			m.State, m.NextAt, m.CreatedAt, m.CreatedBy, b2i(m.PublishReleases), m.OutsideAPI)
		if IsConflict(err) {
			return ErrConflict
		}
		return err
	})
}

// Mirror returns a mirror by its ID, or ErrNotFound.
func (f *Forge) Mirror(sc Scope, id string) (MirrorRow, error) {
	var out MirrorRow
	err := f.env.Do(sc, false, func(q *Q) error {
		m, err := scanMirrorRow(q.QueryRow(`SELECT `+mirrorCols+` FROM repo_mirrors WHERE base_id = ? AND id = ?`, q.Base(), id))
		out = m
		return noRowsToNotFound(err)
	})
	return out, err
}

func (f *Forge) mirrorsWhere(sc Scope, where string, args ...any) ([]MirrorRow, error) {
	var out []MirrorRow
	err := f.env.Do(sc, false, func(q *Q) error {
		rows, err := q.Query(`SELECT `+mirrorCols+` FROM repo_mirrors WHERE base_id = ? AND `+where, append([]any{q.Base()}, args...)...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			m, err := scanMirrorRow(rows)
			if err != nil {
				return err
			}
			out = append(out, m)
		}
		return rows.Err()
	})
	return out, err
}

// MirrorsOf lists the mirrors of a repository, pull first.
func (f *Forge) MirrorsOf(sc Scope, repoID string) ([]MirrorRow, error) {
	return f.mirrorsWhere(sc, `repo_id = ? ORDER BY direction DESC, created_at, id`, repoID)
}

// Mirrors lists every mirror of the Organization.
func (f *Forge) Mirrors(sc Scope) ([]MirrorRow, error) {
	var out []MirrorRow
	err := f.env.Do(sc, false, func(q *Q) error {
		return rowsScanPaged(q, mirrorCols, `repo_mirrors WHERE base_id = ?`, []any{q.Base()}, []string{"repo_id", "direction DESC", "created_at", "id"}, func(r Row) error {
			m, err := scanMirrorRow(r)
			if err != nil {
				return err
			}
			out = append(out, m)
			return nil
		})
	})
	return out, err
}

// PullMirrorOf returns a repository's pull mirror, or ErrNotFound.
func (f *Forge) PullMirrorOf(sc Scope, repoID string) (MirrorRow, error) {
	ms, err := f.mirrorsWhere(sc, `repo_id = ? AND direction = 'pull'`, repoID)
	if err != nil {
		return MirrorRow{}, err
	}
	if len(ms) == 0 {
		return MirrorRow{}, ErrNotFound
	}
	return ms[0], nil
}

// DueMirrors lists the Organization's enabled mirrors that are due and not leased, the one waiting longest first.
func (f *Forge) DueMirrors(sc Scope, now int64, limit int) ([]MirrorRow, error) {
	return f.mirrorsWhere(sc, `enabled = 1 AND next_at <= ? AND lease_until < ? ORDER BY next_at LIMIT ?`, now, now, limit)
}

// ClaimMirror takes a mirror's lease; false means another run holds it (or the mirror is not the Organization's).
func (f *Forge) ClaimMirror(sc Scope, id, holder string, until, now int64) (bool, error) {
	var ok bool
	err := f.env.Do(sc, true, func(q *Q) error {
		res, err := q.Exec(`UPDATE repo_mirrors SET lease_holder = ?, lease_until = ? WHERE base_id = ? AND id = ? AND lease_until < ?`, holder, until, q.Base(), id, now)
		if err != nil {
			return err
		}
		n, _ := res.RowsAffected()
		ok = n == 1
		return nil
	})
	return ok, err
}

// ReleaseMirror gives a mirror's lease back.
func (f *Forge) ReleaseMirror(sc Scope, id string) error {
	return f.env.Do(sc, true, func(q *Q) error {
		_, err := q.Exec(`UPDATE repo_mirrors SET lease_holder = '', lease_until = 0 WHERE base_id = ? AND id = ?`, q.Base(), id)
		return err
	})
}

// ChangePullMirror points an existing pull mirror at an address and runs it soon.
func (f *Forge) ChangePullMirror(sc Scope, id string, m MirrorRow, nextAt int64) error {
	return f.env.Do(sc, true, func(q *Q) error {
		_, err := q.Exec(`UPDATE repo_mirrors SET url = ?, username = ?, cred_env = ?, cred_file = ?, interval_secs = ?, enabled = ?, prune = ?,
			next_at = ?, failures = 0 WHERE base_id = ? AND id = ?`, m.URL, m.Username, m.CredEnv, m.CredFile, m.IntervalSecs, b2i(m.Enabled), b2i(m.Prune), nextAt, q.Base(), id)
		if IsConflict(err) {
			return ErrConflict
		}
		return err
	})
}

// UpdateMirror changes whether a mirror runs, how often, whether it prunes and its outside-release settings.
func (f *Forge) UpdateMirror(sc Scope, m MirrorRow, nextAt int64) error {
	return f.env.Do(sc, true, func(q *Q) error {
		_, err := q.Exec(`UPDATE repo_mirrors SET enabled = ?, prune = ?, interval_secs = ?, next_at = ?, publish_releases = ?, outside_api = ? WHERE base_id = ? AND id = ?`,
			b2i(m.Enabled), b2i(m.Prune), m.IntervalSecs, nextAt, b2i(m.PublishReleases), m.OutsideAPI, q.Base(), m.ID)
		return err
	})
}

// DeleteMirror removes a mirror.
func (f *Forge) DeleteMirror(sc Scope, id string) error {
	return f.env.Do(sc, true, func(q *Q) error {
		_, err := q.Exec(`DELETE FROM repo_mirrors WHERE base_id = ? AND id = ?`, q.Base(), id)
		return err
	})
}

// MirrorPullDone records a pull mirror's success.
func (f *Forge) MirrorPullDone(sc Scope, id, state string, started, now, next int64, refs int) error {
	return f.env.Do(sc, true, func(q *Q) error {
		_, err := q.Exec(`UPDATE repo_mirrors SET state = ?, last_try_at = ?, last_ok_at = ?, last_error = '', failures = 0, next_at = ?, ref_count = ? WHERE base_id = ? AND id = ?`,
			state, started, now, next, refs, q.Base(), id)
		return err
	})
}

// MirrorPullFailed records a pull mirror's failure and when to try again.
func (f *Forge) MirrorPullFailed(sc Scope, id, state string, started int64, msg string, next int64) error {
	return f.env.Do(sc, true, func(q *Q) error {
		_, err := q.Exec(`UPDATE repo_mirrors SET state = ?, last_try_at = ?, last_error = ?, failures = failures + 1, next_at = ? WHERE base_id = ? AND id = ?`,
			state, started, msg, next, q.Base(), id)
		return err
	})
}

// MirrorPushDone records a push mirror's success: the generation it pushed and, when something was accepted meanwhile,
// since when it has been behind.
func (f *Forge) MirrorPushDone(sc Scope, id, state string, started, now, next int64, refs int, gen, dirty int64) error {
	return f.env.Do(sc, true, func(q *Q) error {
		_, err := q.Exec(`UPDATE repo_mirrors SET state = ?, last_try_at = ?, last_ok_at = ?, last_error = '', failures = 0, next_at = ?, ref_count = ?,
			synced_gen = ?, dirty_since = ? WHERE base_id = ? AND id = ?`, state, started, now, next, refs, gen, dirty, q.Base(), id)
		return err
	})
}

// MirrorPushFailed records a push mirror's failure.
func (f *Forge) MirrorPushFailed(sc Scope, id, state string, started int64, msg string, next, now int64) error {
	return f.env.Do(sc, true, func(q *Q) error {
		_, err := q.Exec(`UPDATE repo_mirrors SET state = ?, last_try_at = ?, last_error = ?, failures = failures + 1, next_at = ?,
			dirty_since = CASE WHEN dirty_since = 0 THEN ? ELSE dirty_since END WHERE base_id = ? AND id = ?`, state, started, msg, next, now, q.Base(), id)
		return err
	})
}

// MarkMirrorsDirty notes that a repository changed, so that its enabled push mirrors copy the change.
func (f *Forge) MarkMirrorsDirty(sc Scope, repoID string, now int64) error {
	return f.env.Do(sc, true, func(q *Q) error {
		_, err := q.Exec(`UPDATE repo_mirrors SET dirty_since = CASE WHEN dirty_since = 0 THEN ? ELSE dirty_since END, next_at = CASE WHEN failures = 0 THEN ? ELSE next_at END
			WHERE base_id = ? AND repo_id = ? AND direction = 'push' AND enabled = 1`, now, now, q.Base(), repoID)
		return err
	})
}

// MirrorLagMS is the longest time (milliseconds) an enabled mirror of the Organization has gone since its last success;
// 0 when none has succeeded yet.
func (f *Forge) MirrorLagMS(sc Scope, nowMS int64) (int64, error) {
	var n int64
	err := f.env.Do(sc, false, func(q *Q) error {
		return q.QueryRow(`SELECT COALESCE(MAX(? - last_ok_at), 0) FROM repo_mirrors WHERE base_id = ? AND enabled = 1 AND last_ok_at > 0`, nowMS, q.Base()).Scan(&n)
	})
	return n, err
}
