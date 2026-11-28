package store

import (
	"database/sql"
	"errors"
	"strings"
)

// AppConfig is the store of application configuration (schema 81): the
// definitions of settings, their layers, the history of changes, the keys
// applications read live values with, and what was delivered to runtimes.
// Every method takes the Scope of the Base it is for.
type AppConfig struct{ env *Env }

// NewAppConfig returns the store on the environment.
func NewAppConfig(env *Env) *AppConfig { return &AppConfig{env: env} }

// AppConfigDef is a setting's definition as stored; Rules and Safe are JSON text.
type AppConfigDef struct {
	Project, Service, Name, Type, Mode, Description, Rules, Safe string
	Version                                                      int
	UpdatedAt                                                    int64
	UpdatedBy                                                    string
}

// AppConfigLayer is one value of a setting for a place; Value is JSON text. An
// empty Service is the Repository's layer.
type AppConfigLayer struct {
	Project, Service, Name, Environment, Zone, Value string
	Version                                          int
	UpdatedAt                                        int64
	UpdatedBy                                        string
}

// AppConfigChange is a line of the history, or a change waiting for approval.
type AppConfigChange struct {
	ID                                                          int64
	At                                                          int64
	Project, Service, Environment, Zone, Name, Action, Old, New string
	Actor, Reason, Via, Status, Approvals, DecidedBy, ChangeRef string
	Retreat                                                     bool
	DecidedAt                                                   int64
	Version                                                     int
}

// AppConfigKey is a key an application reads live values with. Only a hash of
// the secret is kept.
type AppConfigKey struct {
	ID, Project, Service, Environment, Kind, Name, Prefix, SecretHash, CreatedBy, RotatedTo string
	CreatedAt, ExpiresAt, RevokedAt, LastUsedAt                                             int64
}

// AppConfigDelivery is what was last asked of one runtime for one place, and what
// a runner reported seeing there.
type AppConfigDelivery struct {
	Project, Service, Environment, Zone, Runtime, Target, Spec, Desired, Hash string
	State, Result, DeliveredHash, Observed, ObservedHash                      string
	TakenUntil, DeliveredAt, ObservedAt, UpdatedAt                            int64
}

// ---- definitions ----

const defCols = `project, service, name, type, mode, description, rules, safe, version, updated_at, updated_by`

func scanDef(r interface{ Scan(...any) error }) (AppConfigDef, error) {
	var d AppConfigDef
	err := r.Scan(&d.Project, &d.Service, &d.Name, &d.Type, &d.Mode, &d.Description, &d.Rules, &d.Safe, &d.Version, &d.UpdatedAt, &d.UpdatedBy)
	return d, err
}

// PutDef adds or changes a definition; the version counts the changes.
func (a *AppConfig) PutDef(sc Scope, d AppConfigDef) (int, error) {
	var v int
	err := a.env.Do(sc, true, func(q *Q) error {
		_ = q.QueryRow(`SELECT version FROM appcfg_defs WHERE base_id = ? AND project = ? AND service = ? AND name = ?`, q.Base(), d.Project, d.Service, d.Name).Scan(&v)
		v++
		_, err := q.Exec(`INSERT INTO appcfg_defs(base_id, project, service, name, type, mode, description, rules, safe, version, updated_at, updated_by) VALUES(?,?,?,?,?,?,?,?,?,?,?,?)
			ON CONFLICT (base_id, project, service, name) DO UPDATE SET type = excluded.type, mode = excluded.mode, description = excluded.description,
			rules = excluded.rules, safe = excluded.safe, version = excluded.version, updated_at = excluded.updated_at, updated_by = excluded.updated_by`,
			q.Base(), d.Project, d.Service, d.Name, d.Type, d.Mode, d.Description, d.Rules, d.Safe, v, d.UpdatedAt, d.UpdatedBy)
		return err
	})
	return v, err
}

// Def returns one definition.
func (a *AppConfig) Def(sc Scope, project, service, name string) (*AppConfigDef, error) {
	var out *AppConfigDef
	err := a.env.Do(sc, false, func(q *Q) error {
		d, err := scanDef(q.QueryRow(`SELECT `+defCols+` FROM appcfg_defs WHERE base_id = ? AND project = ? AND service = ? AND name = ?`, q.Base(), project, service, name))
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		out = &d
		return err
	})
	return out, err
}

// Defs lists the definitions of an application by name.
func (a *AppConfig) Defs(sc Scope, project, service string) ([]AppConfigDef, error) {
	out := []AppConfigDef{}
	err := a.env.Do(sc, false, func(q *Q) error {
		rows, err := q.Query(`SELECT `+defCols+` FROM appcfg_defs WHERE base_id = ? AND project = ? AND service = ? ORDER BY name`, q.Base(), project, service)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			d, err := scanDef(rows)
			if err != nil {
				return err
			}
			out = append(out, d)
		}
		return rows.Err()
	})
	return out, err
}

// DeleteDef removes a definition and every layer of the setting.
func (a *AppConfig) DeleteDef(sc Scope, project, service, name string) error {
	return a.env.Do(sc, true, func(q *Q) error {
		if _, err := q.Exec(`DELETE FROM appcfg_layers WHERE base_id = ? AND project = ? AND service = ? AND name = ?`, q.Base(), project, service, name); err != nil {
			return err
		}
		_, err := q.Exec(`DELETE FROM appcfg_defs WHERE base_id = ? AND project = ? AND service = ? AND name = ?`, q.Base(), project, service, name)
		return err
	})
}

// ---- layers ----

const layerCols = `project, service, name, environment, zone, value, version, updated_at, updated_by`

// Layers returns the layers that can apply to an application: its own and its
// Repository's (service empty). A name limits them to one setting.
func (a *AppConfig) Layers(sc Scope, project, service, name string) ([]AppConfigLayer, error) {
	out := []AppConfigLayer{}
	err := a.env.Do(sc, false, func(q *Q) error {
		stmt := `SELECT ` + layerCols + ` FROM appcfg_layers WHERE base_id = ? AND project = ? AND service IN (?, '')`
		args := []any{q.Base(), project, service}
		if name != "" {
			stmt += ` AND name = ?`
			args = append(args, name)
		}
		rows, err := q.Query(stmt+` ORDER BY name, service, environment, zone`, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var l AppConfigLayer
			if err := rows.Scan(&l.Project, &l.Service, &l.Name, &l.Environment, &l.Zone, &l.Value, &l.Version, &l.UpdatedAt, &l.UpdatedBy); err != nil {
				return err
			}
			out = append(out, l)
		}
		return rows.Err()
	})
	return out, err
}

// Write is what one change does, all in one transaction: put or delete a layer
// and record the change. PutLayer and DeleteLayer are the layer's key and value.
type Write struct {
	PutLayer    *AppConfigLayer
	DeleteLayer *AppConfigLayer
	Change      AppConfigChange
	// CompleteID, when set, finishes this waiting change (its row is updated)
	// instead of adding one.
	CompleteID int64
}

// Apply makes the write and returns the id of the change and the layer's new
// version (0 for a delete).
func (a *AppConfig) Apply(sc Scope, w Write) (id int64, version int, err error) {
	err = withRetry(func() error {
		return a.env.Do(sc, true, func(q *Q) error {
			switch {
			case w.PutLayer != nil:
				l := w.PutLayer
				var v int
				_ = q.QueryRow(`SELECT version FROM appcfg_layers WHERE base_id = ? AND project = ? AND service = ? AND name = ? AND environment = ? AND zone = ?`,
					q.Base(), l.Project, l.Service, l.Name, l.Environment, l.Zone).Scan(&v)
				version = v + 1
				if _, err := q.Exec(`INSERT INTO appcfg_layers(base_id, project, service, name, environment, zone, value, version, updated_at, updated_by) VALUES(?,?,?,?,?,?,?,?,?,?)
				ON CONFLICT (base_id, project, service, name, environment, zone) DO UPDATE SET value = excluded.value, version = excluded.version,
				updated_at = excluded.updated_at, updated_by = excluded.updated_by`,
					q.Base(), l.Project, l.Service, l.Name, l.Environment, l.Zone, l.Value, version, l.UpdatedAt, l.UpdatedBy); err != nil {
					return err
				}
			case w.DeleteLayer != nil:
				l := w.DeleteLayer
				if _, err := q.Exec(`DELETE FROM appcfg_layers WHERE base_id = ? AND project = ? AND service = ? AND name = ? AND environment = ? AND zone = ?`,
					q.Base(), l.Project, l.Service, l.Name, l.Environment, l.Zone); err != nil {
					return err
				}
			}
			c := w.Change
			c.Version = version
			if w.CompleteID != 0 {
				res, err := q.Exec(`UPDATE appcfg_changes SET status = ?, decided_by = ?, decided_at = ?, old_value = ?, new_value = ?, approvals = ?, version = ?, change_ref = ?
				WHERE base_id = ? AND id = ? AND status = 'pending'`, c.Status, c.DecidedBy, c.DecidedAt, c.Old, c.New, c.Approvals, c.Version, c.ChangeRef, q.Base(), w.CompleteID)
				if err != nil {
					return err
				}
				if n, _ := res.RowsAffected(); n == 0 {
					return ErrConflict
				}
				id = w.CompleteID
				return nil
			}
			id, err = insertChange(q, c)
			return err
		})
	})
	return id, version, err
}

// insertChange adds a line of history with the next number of this Base (the
// key begins with base_id like every Base table's, so the number is the
// Base's own and not a sequence of the installation). Two writers on
// PostgreSQL may pick the same number; the caller retries (see withRetry).
func insertChange(q *Q, c AppConfigChange) (int64, error) {
	var id int64
	if err := q.QueryRow(`SELECT COALESCE(MAX(id), 0) + 1 FROM appcfg_changes WHERE base_id = ?`, q.Base()).Scan(&id); err != nil {
		return 0, err
	}
	_, err := q.Exec(`INSERT INTO appcfg_changes(base_id, id, at, project, service, environment, zone, name, action, old_value, new_value, actor, reason, via, status, retreat, approvals, decided_by, decided_at, version, change_ref)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		q.Base(), id, c.At, c.Project, c.Service, c.Environment, c.Zone, c.Name, c.Action, c.Old, c.New, c.Actor, c.Reason, c.Via, c.Status, b2i(c.Retreat), c.Approvals, c.DecidedBy, c.DecidedAt, c.Version, c.ChangeRef)
	return id, err
}

// withRetry runs a write again when it lost a race for a change number.
func withRetry(fn func() error) error {
	var err error
	for i := 0; i < 5; i++ {
		if err = fn(); err == nil || !isDuplicate(err) {
			return err
		}
	}
	return err
}

func isDuplicate(err error) bool {
	m := strings.ToLower(err.Error())
	return strings.Contains(m, "duplicate key") || strings.Contains(m, "unique constraint")
}

// AddChange records a change that is not applied yet (waiting) or a line of
// history that touches no layer.
func (a *AppConfig) AddChange(sc Scope, c AppConfigChange) (int64, error) {
	var id int64
	err := withRetry(func() error {
		return a.env.Do(sc, true, func(q *Q) error {
			var err error
			id, err = insertChange(q, c)
			return err
		})
	})
	return id, err
}

const changeCols = `id, at, project, service, environment, zone, name, action, old_value, new_value, actor, reason, via, status, retreat, approvals, decided_by, decided_at, version, change_ref`

func scanChange(r interface{ Scan(...any) error }) (AppConfigChange, error) {
	var c AppConfigChange
	var retreat int
	err := r.Scan(&c.ID, &c.At, &c.Project, &c.Service, &c.Environment, &c.Zone, &c.Name, &c.Action, &c.Old, &c.New, &c.Actor, &c.Reason, &c.Via, &c.Status, &retreat, &c.Approvals, &c.DecidedBy, &c.DecidedAt, &c.Version, &c.ChangeRef)
	c.Retreat = retreat != 0
	return c, err
}

// Change returns one change.
func (a *AppConfig) Change(sc Scope, id int64) (*AppConfigChange, error) {
	var out *AppConfigChange
	err := a.env.Do(sc, false, func(q *Q) error {
		c, err := scanChange(q.QueryRow(`SELECT `+changeCols+` FROM appcfg_changes WHERE base_id = ? AND id = ?`, q.Base(), id))
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		out = &c
		return err
	})
	return out, err
}

// ChangeFilter selects changes; empty fields match anything.
type ChangeFilter struct {
	Project, Service, Environment, Name, Status string
	Limit                                       int
}

// Changes lists changes, newest first.
func (a *AppConfig) Changes(sc Scope, f ChangeFilter) ([]AppConfigChange, error) {
	out := []AppConfigChange{}
	err := a.env.Do(sc, false, func(q *Q) error {
		var where []string
		args := []any{q.Base()}
		for _, c := range []struct{ col, v string }{{"project", f.Project}, {"service", f.Service}, {"environment", f.Environment}, {"name", f.Name}, {"status", f.Status}} {
			if c.v != "" {
				where = append(where, c.col+" = ?")
				args = append(args, c.v)
			}
		}
		w := ""
		if len(where) > 0 {
			w = " AND " + strings.Join(where, " AND ")
		}
		lim := f.Limit
		if lim <= 0 || lim > 500 {
			lim = 100
		}
		rows, err := q.Query(`SELECT `+changeCols+` FROM appcfg_changes WHERE base_id = ?`+w+` ORDER BY id DESC LIMIT `+itoa(lim), args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			c, err := scanChange(rows)
			if err != nil {
				return err
			}
			out = append(out, c)
		}
		return rows.Err()
	})
	return out, err
}

// Decide ends or advances a waiting change without touching a layer: its
// approvals are updated, and with a status other than pending it is closed.
func (a *AppConfig) Decide(sc Scope, id int64, status, approvals, by, comment string, at int64) error {
	return a.env.Do(sc, true, func(q *Q) error {
		res, err := q.Exec(`UPDATE appcfg_changes SET status = ?, approvals = ?, decided_by = CASE WHEN ? = 'pending' THEN decided_by ELSE ? END,
			decided_at = CASE WHEN ? = 'pending' THEN decided_at ELSE ? END, reason = CASE WHEN ? = '' THEN reason ELSE reason || ' | ' || ? END
			WHERE base_id = ? AND id = ? AND status = 'pending'`, status, approvals, status, by, status, at, comment, comment, q.Base(), id)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrConflict
		}
		return nil
	})
}

// ---- keys ----

// PutKey stores a new key.
func (a *AppConfig) PutKey(sc Scope, k AppConfigKey) error {
	return a.env.Do(sc, true, func(q *Q) error {
		_, err := q.Exec(`INSERT INTO appcfg_keys(base_id, id, project, service, environment, kind, name, prefix, secret_hash, created_at, created_by, expires_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`,
			q.Base(), k.ID, k.Project, k.Service, k.Environment, k.Kind, k.Name, k.Prefix, k.SecretHash, k.CreatedAt, k.CreatedBy, k.ExpiresAt)
		return err
	})
}

const keyCols = `id, project, service, environment, kind, name, prefix, secret_hash, created_at, created_by, expires_at, revoked_at, rotated_to, last_used_at`

func scanKey(r interface{ Scan(...any) error }) (AppConfigKey, error) {
	var k AppConfigKey
	err := r.Scan(&k.ID, &k.Project, &k.Service, &k.Environment, &k.Kind, &k.Name, &k.Prefix, &k.SecretHash, &k.CreatedAt, &k.CreatedBy, &k.ExpiresAt, &k.RevokedAt, &k.RotatedTo, &k.LastUsedAt)
	return k, err
}

// Key returns a key by its id.
func (a *AppConfig) Key(sc Scope, id string) (*AppConfigKey, error) {
	var out *AppConfigKey
	err := a.env.Do(sc, false, func(q *Q) error {
		k, err := scanKey(q.QueryRow(`SELECT `+keyCols+` FROM appcfg_keys WHERE base_id = ? AND id = ?`, q.Base(), id))
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		out = &k
		return err
	})
	return out, err
}

// Keys lists the keys of an application's environment ("" for every environment).
func (a *AppConfig) Keys(sc Scope, project, service, environment string) ([]AppConfigKey, error) {
	out := []AppConfigKey{}
	err := a.env.Do(sc, false, func(q *Q) error {
		stmt := `SELECT ` + keyCols + ` FROM appcfg_keys WHERE base_id = ? AND project = ? AND service = ?`
		args := []any{q.Base(), project, service}
		if environment != "" {
			stmt += ` AND environment = ?`
			args = append(args, environment)
		}
		rows, err := q.Query(stmt+` ORDER BY created_at, id`, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			k, err := scanKey(rows)
			if err != nil {
				return err
			}
			out = append(out, k)
		}
		return rows.Err()
	})
	return out, err
}

// EndKey revokes a key at a time, or sets when it stops working and which key
// replaced it (rotation).
func (a *AppConfig) EndKey(sc Scope, id string, revokedAt, expiresAt int64, rotatedTo string) error {
	return a.env.Do(sc, true, func(q *Q) error {
		res, err := q.Exec(`UPDATE appcfg_keys SET revoked_at = ?, expires_at = ?, rotated_to = ? WHERE base_id = ? AND id = ?`, revokedAt, expiresAt, rotatedTo, q.Base(), id)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrNotFound
		}
		return nil
	})
}

// TouchKey notes when a key was last used.
func (a *AppConfig) TouchKey(sc Scope, id string, at int64) error {
	return a.env.Do(sc, true, func(q *Q) error {
		_, err := q.Exec(`UPDATE appcfg_keys SET last_used_at = ? WHERE base_id = ? AND id = ?`, at, q.Base(), id)
		return err
	})
}

// ---- deliveries ----

const delCols = `project, service, environment, zone, runtime, target, spec, desired, hash, state, taken_until, result, delivered_hash, delivered_at, observed, observed_hash, observed_at, updated_at`

func scanDel(r interface{ Scan(...any) error }) (AppConfigDelivery, error) {
	var d AppConfigDelivery
	err := r.Scan(&d.Project, &d.Service, &d.Environment, &d.Zone, &d.Runtime, &d.Target, &d.Spec, &d.Desired, &d.Hash, &d.State, &d.TakenUntil, &d.Result, &d.DeliveredHash, &d.DeliveredAt, &d.Observed, &d.ObservedHash, &d.ObservedAt, &d.UpdatedAt)
	return d, err
}

// Delivery returns the delivery of a place, or ErrNotFound.
func (a *AppConfig) Delivery(sc Scope, project, service, environment, zone string) (*AppConfigDelivery, error) {
	var out *AppConfigDelivery
	err := a.env.Do(sc, false, func(q *Q) error {
		d, err := scanDel(q.QueryRow(`SELECT `+delCols+` FROM appcfg_deliveries WHERE base_id = ? AND project = ? AND service = ? AND environment = ? AND zone = ?`, q.Base(), project, service, environment, zone))
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		out = &d
		return err
	})
	return out, err
}

// Deliveries lists the deliveries of a Repository (service "" for all its applications).
func (a *AppConfig) Deliveries(sc Scope, project, service string) ([]AppConfigDelivery, error) {
	out := []AppConfigDelivery{}
	err := a.env.Do(sc, false, func(q *Q) error {
		stmt := `SELECT ` + delCols + ` FROM appcfg_deliveries WHERE base_id = ? AND project = ?`
		args := []any{q.Base(), project}
		if service != "" {
			stmt += ` AND service = ?`
			args = append(args, service)
		}
		rows, err := q.Query(stmt+` ORDER BY service, environment, zone`, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			d, err := scanDel(rows)
			if err != nil {
				return err
			}
			out = append(out, d)
		}
		return rows.Err()
	})
	return out, err
}

// PutDelivery records what is wanted at a place: a new hash makes the delivery
// pending; the same hash leaves it as it is.
func (a *AppConfig) PutDelivery(sc Scope, d AppConfigDelivery) error {
	return a.env.Do(sc, true, func(q *Q) error {
		_, err := q.Exec(`INSERT INTO appcfg_deliveries(base_id, project, service, environment, zone, runtime, target, spec, desired, hash, state, updated_at) VALUES(?,?,?,?,?,?,?,?,?,?,'pending',?)
			ON CONFLICT (base_id, project, service, environment, zone) DO UPDATE SET runtime = excluded.runtime, target = excluded.target, spec = excluded.spec,
			state = CASE WHEN appcfg_deliveries.hash = excluded.hash AND appcfg_deliveries.state IN ('done', 'taken') THEN appcfg_deliveries.state ELSE 'pending' END,
			desired = excluded.desired, hash = excluded.hash, updated_at = excluded.updated_at`,
			q.Base(), d.Project, d.Service, d.Environment, d.Zone, d.Runtime, d.Target, d.Spec, d.Desired, d.Hash, d.UpdatedAt)
		return err
	})
}

// TakeDelivery gives a runner the oldest pending delivery for its targets (or
// one whose take ran out) and keeps it until the time given.
func (a *AppConfig) TakeDelivery(sc Scope, targets []string, now, until int64) (*AppConfigDelivery, error) {
	if len(targets) == 0 {
		return nil, nil
	}
	var out *AppConfigDelivery
	err := a.env.Do(sc, true, func(q *Q) error {
		in := strings.TrimSuffix(strings.Repeat("?,", len(targets)), ",")
		args := []any{q.Base(), now}
		for _, t := range targets {
			args = append(args, t)
		}
		d, err := scanDel(q.QueryRow(`SELECT `+delCols+` FROM appcfg_deliveries WHERE base_id = ? AND (state = 'pending' OR (state = 'taken' AND taken_until < ?))
			AND target IN (`+in+`) ORDER BY updated_at, project, service, environment, zone LIMIT 1`, args...))
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if _, err := q.Exec(`UPDATE appcfg_deliveries SET state = 'taken', taken_until = ? WHERE base_id = ? AND project = ? AND service = ? AND environment = ? AND zone = ?`,
			until, q.Base(), d.Project, d.Service, d.Environment, d.Zone); err != nil {
			return err
		}
		d.State, d.TakenUntil = "taken", until
		out = &d
		return nil
	})
	return out, err
}

// FinishDelivery records what a runner did and what it saw. hash is the
// delivery's hash the runner worked from; a delivery that moved on meanwhile
// stays pending.
func (a *AppConfig) FinishDelivery(sc Scope, project, service, environment, zone, hash string, ok bool, result, observed, observedHash string, now int64) error {
	return a.env.Do(sc, true, func(q *Q) error {
		state := "failed"
		if ok {
			state = "done"
		}
		res, err := q.Exec(`UPDATE appcfg_deliveries SET state = ?, result = ?, delivered_hash = CASE WHEN ? = 'done' THEN hash ELSE delivered_hash END,
			delivered_at = CASE WHEN ? = 'done' THEN ? ELSE delivered_at END, observed = ?, observed_hash = ?, observed_at = ?, taken_until = 0
			WHERE base_id = ? AND project = ? AND service = ? AND environment = ? AND zone = ? AND hash = ?`,
			state, result, state, state, now, observed, observedHash, now, q.Base(), project, service, environment, zone, hash)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrConflict
		}
		return nil
	})
}

// Observe records what a runner saw at a place, without a delivery (a drift
// check).
func (a *AppConfig) Observe(sc Scope, project, service, environment, zone, observed, observedHash string, now int64) error {
	return a.env.Do(sc, true, func(q *Q) error {
		_, err := q.Exec(`UPDATE appcfg_deliveries SET observed = ?, observed_hash = ?, observed_at = ? WHERE base_id = ? AND project = ? AND service = ? AND environment = ? AND zone = ?`,
			observed, observedHash, now, q.Base(), project, service, environment, zone)
		return err
	})
}

// TakeObservation gives a runner a delivered place nobody has looked at since
// before the time given, and marks it looked at now, so that no other runner
// takes it for the same period.
func (a *AppConfig) TakeObservation(sc Scope, targets []string, now, olderThan int64) (*AppConfigDelivery, error) {
	if len(targets) == 0 {
		return nil, nil
	}
	var out *AppConfigDelivery
	err := a.env.Do(sc, true, func(q *Q) error {
		in := strings.TrimSuffix(strings.Repeat("?,", len(targets)), ",")
		args := []any{q.Base(), olderThan}
		for _, t := range targets {
			args = append(args, t)
		}
		d, err := scanDel(q.QueryRow(`SELECT `+delCols+` FROM appcfg_deliveries WHERE base_id = ? AND state = 'done' AND observed_at < ?
			AND target IN (`+in+`) ORDER BY observed_at, project, service, environment, zone LIMIT 1`, args...))
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if _, err := q.Exec(`UPDATE appcfg_deliveries SET observed_at = ? WHERE base_id = ? AND project = ? AND service = ? AND environment = ? AND zone = ?`,
			now, q.Base(), d.Project, d.Service, d.Environment, d.Zone); err != nil {
			return err
		}
		out = &d
		return nil
	})
	return out, err
}
