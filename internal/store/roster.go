package store

// The Runners' roster of an Organization (runners, schema 2 and later; base_id from schema 82, keys from schema 90): which
// runners have been seen lately, what they say they are and what they may take. The roster is what the scheduler reads to
// tell a step why it waits; it is a record of what runners reported, not an identity (the identities and tokens are
// RunnerAuth). A runner of one Organization is never listed to, counted by, or forgotten by another.
//
// Which step a runner is given is the Flight engine's (runs, steps and leases are stage S2): the lease queries that join the
// roster to them are still in internal/engine and read the roster by the runner's id alone.

// RosterRow is one runner as the roster has it.
type RosterRow struct {
	ID, Name, Executor, Version string
	LastSeen                    int64
	Targets, Pool, Features     string
	Kind, Auth, Labels, Accept  string
	OS, Arch                    string
}

// Roster levels: which columns a build of an older schema writes (the engine says; the newest is RosterFull).
const (
	RosterBasic    = iota // id, name, executor, version, last_seen
	RosterDeploy          // + targets, pool
	RosterImages          // + features
	RosterIdentity        // + kind, auth, labels, accept, os, arch
)

// Roster is the store of the Runners' roster.
type Roster struct{ env *Env }

// NewRoster returns the roster store on the environment.
func NewRoster(env *Env) *Roster { return &Roster{env: env} }

// RosterTx is the roster of one Organization on one transaction.
type RosterTx struct{ q *Q }

// In is the roster of the Organization a transaction is bound to (see Env.Bind).
func (r *Roster) In(tx *ScopedTx) *RosterTx { return &RosterTx{r.env.In(tx)} }

// Do runs fn on the Organization's roster in a transaction of its own.
func (r *Roster) Do(sc Scope, write bool, fn func(*RosterTx) error) error {
	return r.env.Do(sc, write, func(q *Q) error { return fn(&RosterTx{q}) })
}

// Touch records that a runner is alive and what it says it is, adding it to the roster if it is new. When identity is
// true (the runner was enrolled with an identity) the identity's own last-seen record is updated in the same transaction:
// two statements, as before, and one transaction instead of two.
func (r *Roster) Touch(sc Scope, level int, row RosterRow, identity bool) error {
	return r.Do(sc, true, func(t *RosterTx) error {
		if identity && level == RosterIdentity && r.env.PG {
			// One statement for both, so that a write costs one statement on PostgreSQL (a data-modifying CTE always runs).
			_, err := t.q.Exec(`WITH up AS (INSERT INTO runners(base_id, id, name, executor, version, last_seen, targets, pool, features, kind, auth, labels, accept, os, arch)
				VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
				ON CONFLICT(base_id, id) DO UPDATE SET name = excluded.name, executor = excluded.executor, version = excluded.version,
					last_seen = excluded.last_seen, targets = excluded.targets, pool = excluded.pool, features = excluded.features,
					kind = excluded.kind, auth = excluded.auth, labels = excluded.labels, accept = excluded.accept, os = excluded.os, arch = excluded.arch
				RETURNING 1)
				UPDATE runner_identities SET last_seen = ?, version = ?, executor = ? WHERE base_id = ? AND id = ?`,
				t.q.Base(), row.ID, row.Name, row.Executor, row.Version, row.LastSeen, row.Targets, row.Pool, row.Features, row.Kind, row.Auth, row.Labels,
				row.Accept, row.OS, row.Arch, row.LastSeen, row.Version, row.Executor, t.q.Base(), row.ID)
			return err
		}
		if err := t.touch(level, row); err != nil {
			return err
		}
		if identity {
			_, err := t.q.Exec(`UPDATE runner_identities SET last_seen = ?, version = ?, executor = ? WHERE base_id = ? AND id = ?`,
				row.LastSeen, row.Version, row.Executor, t.q.Base(), row.ID)
			return err
		}
		return nil
	})
}

func (t *RosterTx) touch(level int, r RosterRow) error {
	var err error
	switch level {
	case RosterIdentity:
		_, err = t.q.Exec(`INSERT INTO runners(base_id, id, name, executor, version, last_seen, targets, pool, features, kind, auth, labels, accept, os, arch)
			VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
			ON CONFLICT(base_id, id) DO UPDATE SET name = excluded.name, executor = excluded.executor, version = excluded.version,
				last_seen = excluded.last_seen, targets = excluded.targets, pool = excluded.pool, features = excluded.features,
				kind = excluded.kind, auth = excluded.auth, labels = excluded.labels, accept = excluded.accept, os = excluded.os, arch = excluded.arch`,
			t.q.Base(), r.ID, r.Name, r.Executor, r.Version, r.LastSeen, r.Targets, r.Pool, r.Features, r.Kind, r.Auth, r.Labels, r.Accept, r.OS, r.Arch)
	case RosterImages:
		_, err = t.q.Exec(`INSERT INTO runners(base_id, id, name, executor, version, last_seen, targets, pool, features) VALUES(?,?,?,?,?,?,?,?,?)
			ON CONFLICT(base_id, id) DO UPDATE SET name = excluded.name, executor = excluded.executor, version = excluded.version,
				last_seen = excluded.last_seen, targets = excluded.targets, pool = excluded.pool, features = excluded.features`,
			t.q.Base(), r.ID, r.Name, r.Executor, r.Version, r.LastSeen, r.Targets, r.Pool, r.Features)
	case RosterDeploy:
		_, err = t.q.Exec(`INSERT INTO runners(base_id, id, name, executor, version, last_seen, targets, pool) VALUES(?,?,?,?,?,?,?,?)
			ON CONFLICT(base_id, id) DO UPDATE SET name = excluded.name, executor = excluded.executor,
				version = excluded.version, last_seen = excluded.last_seen, targets = excluded.targets, pool = excluded.pool`,
			t.q.Base(), r.ID, r.Name, r.Executor, r.Version, r.LastSeen, r.Targets, r.Pool)
	default:
		_, err = t.q.Exec(`INSERT INTO runners(base_id, id, name, executor, version, last_seen) VALUES(?,?,?,?,?,?)
			ON CONFLICT(base_id, id) DO UPDATE SET name = excluded.name, executor = excluded.executor,
				version = excluded.version, last_seen = excluded.last_seen`,
			t.q.Base(), r.ID, r.Name, r.Executor, r.Version, r.LastSeen)
	}
	return err
}

// Seen records that a runner was seen at now unless that was recorded after notBefore. A runner that has no row is not added.
func (t *RosterTx) Seen(id string, now, notBefore int64) error {
	_, err := t.q.Exec(`UPDATE runners SET last_seen = ? WHERE base_id = ? AND id = ? AND last_seen < ?`, now, t.q.Base(), id, notBefore)
	return err
}

// LastSeen is when a runner was last seen; ok is false when the roster has no such runner.
func (t *RosterTx) LastSeen(id string) (seen int64, ok bool, err error) {
	err = t.q.QueryRow(`SELECT last_seen FROM runners WHERE base_id = ? AND id = ?`, t.q.Base(), id).Scan(&seen)
	if isNoRows(err) {
		return 0, false, nil
	}
	return seen, err == nil, err
}

// Forget removes a runner from the roster.
func (t *RosterTx) Forget(id string) error {
	_, err := t.q.Exec(`DELETE FROM runners WHERE base_id = ? AND id = ?`, t.q.Base(), id)
	return err
}

// ForgetBefore removes the Organization's runners not seen since the time and says how many.
func (t *RosterTx) ForgetBefore(before int64) (int64, error) {
	res, err := t.q.Exec(`DELETE FROM runners WHERE base_id = ? AND last_seen < ?`, t.q.Base(), before)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// Revive moves the last-seen of runners that were seen between from and now to now: after the server's database was
// unreachable for a while, so that its runners are not taken for gone.
func (t *RosterTx) Revive(now, from int64) error {
	_, err := t.q.Exec(`UPDATE runners SET last_seen = ? WHERE base_id = ? AND last_seen < ? AND last_seen > ?`, now, t.q.Base(), now, from)
	return err
}

// List is the whole roster, the most recently seen first (identity: with the columns schema 20 added).
func (r *Roster) List(sc Scope, identity bool) ([]RosterRow, error) {
	var out []RosterRow
	err := r.env.Do(sc, false, func(q *Q) error {
		stmt := `SELECT id, name, executor, version, last_seen, pool, targets, features, '', '', '', '', '', '' FROM runners WHERE base_id = ? ORDER BY last_seen DESC`
		if identity {
			stmt = `SELECT id, name, executor, version, last_seen, pool, targets, features, kind, auth, labels, accept, os, arch FROM runners WHERE base_id = ? ORDER BY last_seen DESC`
		}
		rows, err := q.Query(stmt, q.Base())
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var x RosterRow
			if err := rows.Scan(&x.ID, &x.Name, &x.Executor, &x.Version, &x.LastSeen, &x.Pool, &x.Targets, &x.Features, &x.Kind, &x.Auth, &x.Labels, &x.Accept, &x.OS, &x.Arch); err != nil {
				return err
			}
			out = append(out, x)
		}
		return rows.Err()
	})
	return out, err
}

// Live lists the runners seen at or after since (id, name, pool, kind, auth, labels and accept filled).
func (r *Roster) Live(sc Scope, since int64) ([]RosterRow, error) {
	var out []RosterRow
	err := r.env.Do(sc, false, func(q *Q) error {
		rows, err := q.Query(`SELECT id, name, pool, kind, auth, labels, accept FROM runners WHERE base_id = ? AND last_seen >= ?`, q.Base(), since)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var x RosterRow
			if err := rows.Scan(&x.ID, &x.Name, &x.Pool, &x.Kind, &x.Auth, &x.Labels, &x.Accept); err != nil {
				return err
			}
			out = append(out, x)
		}
		return rows.Err()
	})
	return out, err
}

// CountWithFeature counts the runners seen at or after since whose features include one word (it is the whole text, or
// starts it, or is inside it, matched with the two patterns the caller built).
func (r *Roster) CountWithFeature(sc Scope, since int64, feature, prefixPattern, middlePattern string) (int, error) {
	var n int
	err := r.env.Do(sc, false, func(q *Q) error {
		return q.QueryRow(`SELECT COUNT(*) FROM runners WHERE base_id = ? AND last_seen >= ? AND (features = ? OR features LIKE ? OR features LIKE ?)`,
			q.Base(), since, feature, prefixPattern, middlePattern).Scan(&n)
	})
	return n, err
}

// Names counts the runners seen at or after since, by pool (the empty pool is "default"), for the metrics.
func (r *Roster) PoolCounts(sc Scope, since int64) (map[string]int64, error) {
	out := map[string]int64{}
	err := r.env.Do(sc, false, func(q *Q) error {
		rows, err := q.Query(`SELECT COALESCE(NULLIF(pool, ''), 'default'), COUNT(*) FROM runners WHERE base_id = ? AND last_seen >= ? GROUP BY 1`, q.Base(), since)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var p string
			var n int64
			if err := rows.Scan(&p, &n); err != nil {
				return err
			}
			out[p] = n
		}
		return rows.Err()
	})
	return out, err
}

// TargetObserver is who observes a deployment target: the Station's name from the roster, else the runner's id.
type TargetObserver struct {
	Target, Who string
	Until       int64
}

// TargetObservers lists who observes each deployment target (the targets are the Flight engine's, stage S2; the roster that
// names the Station is the Organization's).
func (r *Roster) TargetObservers(sc Scope) ([]TargetObserver, error) {
	var out []TargetObserver
	err := r.env.Do(sc, false, func(q *Q) error {
		rows, err := q.Query(`SELECT o.target, COALESCE(r.name, o.runner), o.expires_at FROM target_observers o
			LEFT JOIN runners r ON r.base_id = ? AND r.id = o.runner`, q.Base())
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var t TargetObserver
			if err := rows.Scan(&t.Target, &t.Who, &t.Until); err != nil {
				return err
			}
			out = append(out, t)
		}
		return rows.Err()
	})
	return out, err
}
