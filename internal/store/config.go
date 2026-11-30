package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
)

func parseInt(s string) int64  { n, _ := strconv.ParseInt(s, 10, 64); return n }
func formatInt(n int64) string { return strconv.FormatInt(n, 10) }

// The configuration of an Organization: objects, their history, the imports
// and the revision counter (schema 23, base_id from schema 80). What the objects
// mean, how they are checked and how they are applied is internal/settings; this
// file is only storage, and every method takes the Scope of the Organization it is for.
//
// config_changes is the log, appended to in the same transaction as each change
// and never rewritten; config_objects is the state the log folds to. Every
// change raises the Organization's revision in config_revisions; a writer says
// which revision it checked its change against, and the change is refused
// (ErrConfigMoved) if another change came first.

// ErrConfigMoved: the configuration changed since the revision a write was
// checked against. The writer checks again and retries.
var ErrConfigMoved = errors.New("the configuration changed meanwhile")

// ConfigObject is one stored configuration object.
type ConfigObject struct {
	Kind string `json:"kind"`
	Name string `json:"name"`
	// Unit is the unit the object belongs to ("" is the organisation): for
	// a project, the unit it is in; for anything else, the level it is
	// defined at, which it applies to.
	Unit      string          `json:"unit"`
	Spec      json.RawMessage `json:"spec"`
	Version   int64           `json:"version"`
	ManagedBy string          `json:"managed_by"`
	CreatedAt int64           `json:"created_at"`
	CreatedBy string          `json:"created_by"`
	UpdatedAt int64           `json:"updated_at"`
	UpdatedBy string          `json:"updated_by"`
	// DeletedAt is set on a deleted object, which can be restored.
	DeletedAt int64  `json:"deleted_at,omitempty"`
	DeletedBy string `json:"deleted_by,omitempty"`
}

// Deleted reports whether the object is deleted.
func (o ConfigObject) Deleted() bool { return o.DeletedAt != 0 }

// ConfigChange is one entry of an object's history.
type ConfigChange struct {
	ID         int64           `json:"id"`
	Revision   int64           `json:"revision"`
	Kind       string          `json:"kind"`
	Name       string          `json:"name"`
	Version    int64           `json:"version"`
	Action     string          `json:"action"`
	Actor      string          `json:"actor"`
	At         int64           `json:"at"`
	ManagedBy  string          `json:"managed_by"`
	UnitBefore string          `json:"unit_before"`
	UnitAfter  string          `json:"unit_after"`
	Before     json.RawMessage `json:"before,omitempty"`
	After      json.RawMessage `json:"after,omitempty"`
	ImportID   string          `json:"import_id,omitempty"`
	Comment    string          `json:"comment,omitempty"`
}

// ConfigImport is an import recorded with the changes it made.
type ConfigImport struct {
	ID       string          `json:"id"`
	At       int64           `json:"at"`
	Actor    string          `json:"actor"`
	Origin   string          `json:"origin"` // the file, or what sent it
	Digest   string          `json:"digest"`
	Summary  json.RawMessage `json:"summary"`
	Revision int64           `json:"revision"`
}

// ConfigHistoryFilter narrows the history. Empty fields match everything.
type ConfigHistoryFilter struct {
	Kind, Name, ImportID string
	Before               int64 // only changes with a smaller ID: the next page
	Limit                int
}

// Config is the store of an Organization's configuration.
type Config struct{ env *Env }

// NewConfig returns the configuration store on the environment.
func NewConfig(env *Env) *Config { return &Config{env: env} }

// configGroup is the Group slot of the configuration tables: one Group per
// Organization, as ever.
const configGroup = ""

const configCols = `kind, name, unit, spec, version, managed_by, created_at, created_by, updated_at, updated_by, deleted_at, deleted_by`

func scanConfig(sc interface{ Scan(...any) error }) (ConfigObject, error) {
	var o ConfigObject
	var spec string
	err := sc.Scan(&o.Kind, &o.Name, &o.Unit, &spec, &o.Version, &o.ManagedBy, &o.CreatedAt, &o.CreatedBy, &o.UpdatedAt, &o.UpdatedBy,
		&o.DeletedAt, &o.DeletedBy)
	o.Spec = json.RawMessage(spec)
	return o, err
}

// Revision returns the Organization's configuration revision: 0 when nothing
// was ever stored.
func (c *Config) Revision(sc Scope) (int64, error) {
	var rev int64
	err := c.env.Do(sc, false, func(q *Q) error { return configRevision(q, &rev) })
	return rev, err
}

func configRevision(q *Q, rev *int64) error {
	err := q.QueryRow(`SELECT revision FROM config_revisions WHERE base_id = ? AND org = ?`, q.Base(), configGroup).Scan(rev)
	if errors.Is(err, sql.ErrNoRows) {
		*rev = 0
		return nil
	}
	return err
}

// ErrConfigChurn says the configuration kept changing while it was being read, so no consistent set of objects was
// obtained. The caller keeps the configuration it has and asks again later; it never uses what was read.
var ErrConfigChurn = errors.New("the configuration kept changing while it was being read")

// configSnapshotAttempts is how many times Snapshot reads again when a write commits while it reads.
const configSnapshotAttempts = 5

// Snapshot returns every object, deleted ones too, and the revision they are at, read together. The objects are read in
// pages, and on PostgreSQL each statement is its own bound transaction, so a write may commit between two pages (every write
// moves the revision in the transaction that changes the objects). The revision is therefore read again after the last page:
// if it moved, what was read may match no stored revision (a policy replaced across a page boundary could be missing in both
// forms), so it is thrown away and read again, a few times, and then ErrConfigChurn is returned with nothing else. A caller
// that gets an error keeps the configuration it has.
func (c *Config) Snapshot(sc Scope) (int64, []ConfigObject, error) {
	var rev int64
	var out []ConfigObject
	err := c.env.Do(sc, false, func(q *Q) error {
		for attempt := 0; attempt < configSnapshotAttempts; attempt++ {
			var first int64
			if err := configRevision(q, &first); err != nil {
				return err
			}
			var objs []ConfigObject
			err := rowsScanPaged(q, configCols, `config_objects WHERE base_id = ? AND org = ?`, []any{q.Base(), configGroup}, []string{"kind", "name"}, func(r Row) error {
				o, err := scanConfig(r)
				if err != nil {
					return err
				}
				objs = append(objs, o)
				return nil
			})
			if err != nil {
				return err
			}
			var again int64
			if err := configRevision(q, &again); err != nil {
				return err
			}
			if again == first {
				rev, out = first, objs
				return nil
			}
		}
		return ErrConfigChurn
	})
	if err != nil {
		return 0, nil, err
	}
	return rev, out, nil
}

// ConfigTx is the handle a write gets: the statements of one change, in the
// transaction that holds the revision.
type ConfigTx struct{ q *Q }

// Object returns the object, or nil if there is none.
func (t *ConfigTx) Object(kind, name string) (*ConfigObject, error) {
	o, err := scanConfig(t.q.QueryRow(`SELECT `+configCols+` FROM config_objects WHERE base_id = ? AND org = ? AND kind = ? AND name = ?`,
		t.q.Base(), configGroup, kind, name))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &o, nil
}

// Create stores a new object at version 1.
func (t *ConfigTx) Create(o ConfigObject, now int64, actor string) error {
	_, err := t.q.Exec(`INSERT INTO config_objects(base_id, org, `+configCols+`) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,0,'')`,
		t.q.Base(), configGroup, o.Kind, o.Name, o.Unit, string(o.Spec), 1, o.ManagedBy, now, actor, now, actor)
	return err
}

// Update replaces what an object says and brings it back if it was deleted.
func (t *ConfigTx) Update(o ConfigObject, now int64, actor string) error {
	_, err := t.q.Exec(`UPDATE config_objects SET unit = ?, spec = ?, version = ?, managed_by = ?, updated_at = ?, updated_by = ?,
		deleted_at = 0, deleted_by = '' WHERE base_id = ? AND org = ? AND kind = ? AND name = ?`,
		o.Unit, string(o.Spec), o.Version, o.ManagedBy, now, actor, t.q.Base(), configGroup, o.Kind, o.Name)
	return err
}

// MarkDeleted marks an object deleted (it can be restored).
func (t *ConfigTx) MarkDeleted(kind, name string, version, now int64, actor string) error {
	_, err := t.q.Exec(`UPDATE config_objects SET version = ?, updated_at = ?, updated_by = ?, deleted_at = ?, deleted_by = ?
		WHERE base_id = ? AND org = ? AND kind = ? AND name = ?`, version, now, actor, now, actor, t.q.Base(), configGroup, kind, name)
	return err
}

// MarkRestored brings a deleted object back.
func (t *ConfigTx) MarkRestored(kind, name string, version, now int64, actor string) error {
	_, err := t.q.Exec(`UPDATE config_objects SET version = ?, updated_at = ?, updated_by = ?, deleted_at = 0, deleted_by = ''
		WHERE base_id = ? AND org = ? AND kind = ? AND name = ?`, version, now, actor, t.q.Base(), configGroup, kind, name)
	return err
}

// AddChange appends to the history and sets c.ID. The ids count from 1 in each
// Organization, so one never shows how much another has done.
func (t *ConfigTx) AddChange(c *ConfigChange) error {
	var next int64
	if err := t.q.QueryRow(`SELECT COALESCE(MAX(id), 0) + 1 FROM config_changes WHERE base_id = ?`, t.q.Base()).Scan(&next); err != nil {
		return err
	}
	if _, err := t.q.Exec(`INSERT INTO config_changes(base_id, id, org, revision, kind, name, version, action, actor, at, managed_by, unit_before, unit_after,
		spec_before, spec_after, import_id, comment) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		t.q.Base(), next, configGroup, c.Revision, c.Kind, c.Name, c.Version, c.Action, c.Actor, c.At, c.ManagedBy, c.UnitBefore, c.UnitAfter,
		string(c.Before), string(c.After), c.ImportID, c.Comment); err != nil {
		return err
	}
	c.ID = next
	return nil
}

// AddImport records an import.
func (t *ConfigTx) AddImport(i ConfigImport) error {
	_, err := t.q.Exec(`INSERT INTO config_imports(base_id, id, org, at, actor, origin, digest, summary, revision) VALUES(?,?,?,?,?,?,?,?,?)`,
		t.q.Base(), i.ID, configGroup, i.At, i.Actor, i.Origin, i.Digest, string(i.Summary), i.Revision)
	return err
}

// Write makes changes, all or none, if the configuration is still at revision
// base. It takes the revision's row first, so writers of one Organization queue,
// calls fn with the handle and the revision the changes are made at, and commits
// only if fn says something changed; otherwise the revision stays where it was and
// the first return value is it.
func (c *Config) Write(sc Scope, base, now int64, fn func(tx *ConfigTx, next int64) (changed bool, err error)) (rev int64, committed bool, err error) {
	err = c.env.Do(sc, true, func(q *Q) error {
		if err := configRevision(q, &rev); err != nil {
			return err
		}
		var have int
		if err := q.QueryRow(`SELECT COUNT(*) FROM config_revisions WHERE base_id = ? AND org = ?`, q.Base(), configGroup).Scan(&have); err != nil {
			return err
		}
		if have == 0 {
			// The first change: create the row, or find that another server just did (its change came first).
			res, err := q.Exec(`INSERT INTO config_revisions(base_id, org, revision, updated_at) VALUES(?, ?, 0, ?) ON CONFLICT(base_id, org) DO NOTHING`,
				q.Base(), configGroup, now)
			if err != nil {
				return err
			}
			if n, _ := res.RowsAffected(); n == 0 {
				return ErrConfigMoved
			}
		}
		if rev != base {
			return ErrConfigMoved
		}
		next := rev + 1
		// Taking the row first serialises writers on PostgreSQL; the check that it is still at rev catches one that
		// committed in between.
		res, err := q.Exec(`UPDATE config_revisions SET revision = ?, updated_at = ? WHERE base_id = ? AND org = ? AND revision = ?`,
			next, now, q.Base(), configGroup, rev)
		if err != nil {
			if IsConflict(err) {
				return ErrConfigMoved
			}
			return err
		}
		if n, _ := res.RowsAffected(); n != 1 {
			return ErrConfigMoved
		}
		changed, err := fn(&ConfigTx{q: q}, next)
		if err != nil {
			return err
		}
		if !changed {
			return errNothingChanged
		}
		rev, committed = next, true
		return nil
	})
	if errors.Is(err, errNothingChanged) {
		return rev, false, nil
	}
	if err != nil && IsConflict(err) && !errors.Is(err, ErrConfigMoved) {
		return 0, false, ErrConfigMoved
	}
	return rev, committed, err
}

var errNothingChanged = errors.New("nothing changed")

// History returns changes, newest first.
func (c *Config) History(sc Scope, f ConfigHistoryFilter) ([]ConfigChange, error) {
	if f.Limit <= 0 || f.Limit > 500 {
		f.Limit = 100
	}
	out := []ConfigChange{}
	err := c.env.Do(sc, false, func(q *Q) error {
		var where []string
		args := []any{q.Base(), configGroup}
		for _, w := range []struct{ cond, val string }{{"kind = ?", f.Kind}, {"name = ?", f.Name}, {"import_id = ?", f.ImportID}} {
			if w.val != "" {
				where = append(where, " AND "+w.cond)
				args = append(args, w.val)
			}
		}
		if f.Before > 0 {
			where = append(where, " AND id < ?")
			args = append(args, f.Before)
		}
		args = append(args, f.Limit)
		rows, err := q.Query(`SELECT id, revision, kind, name, version, action, actor, at, managed_by, unit_before, unit_after,
		spec_before, spec_after, import_id, comment FROM config_changes WHERE base_id = ? AND org = ?`+strings.Join(where, "")+` ORDER BY id DESC LIMIT ?`, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var c ConfigChange
			var before, after string
			if err := rows.Scan(&c.ID, &c.Revision, &c.Kind, &c.Name, &c.Version, &c.Action, &c.Actor, &c.At, &c.ManagedBy, &c.UnitBefore,
				&c.UnitAfter, &before, &after, &c.ImportID, &c.Comment); err != nil {
				return err
			}
			if before != "" {
				c.Before = json.RawMessage(before)
			}
			if after != "" {
				c.After = json.RawMessage(after)
			}
			out = append(out, c)
		}
		return rows.Err()
	})
	return out, err
}

// Imports lists the imports, newest first.
func (c *Config) Imports(sc Scope) ([]ConfigImport, error) {
	out := []ConfigImport{}
	err := c.env.Do(sc, false, func(q *Q) error {
		rows, err := q.Query(`SELECT id, at, actor, origin, digest, summary, revision FROM config_imports WHERE base_id = ? AND org = ?
			ORDER BY at DESC, id DESC LIMIT 200`, q.Base(), configGroup)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var i ConfigImport
			var sum string
			if err := rows.Scan(&i.ID, &i.At, &i.Actor, &i.Origin, &i.Digest, &sum, &i.Revision); err != nil {
				return err
			}
			i.Summary = json.RawMessage(sum)
			out = append(out, i)
		}
		return rows.Err()
	})
	return out, err
}

// ImportByOrigin returns the first import from this origin, nil if there was none.
func (c *Config) ImportByOrigin(sc Scope, origin string) (*ConfigImport, error) {
	var out *ConfigImport
	err := c.env.Do(sc, false, func(q *Q) error {
		var i ConfigImport
		var sum string
		err := q.QueryRow(`SELECT id, at, actor, origin, digest, summary, revision FROM config_imports WHERE base_id = ? AND org = ? AND origin = ?
			ORDER BY at, id LIMIT 1`, q.Base(), configGroup, origin).Scan(&i.ID, &i.At, &i.Actor, &i.Origin, &i.Digest, &sum, &i.Revision)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		i.Summary = json.RawMessage(sum)
		out = &i
		return nil
	})
	return out, err
}

// FoldedChange is the part of a history entry the state at a revision is worked out from.
type FoldedChange struct {
	Kind, Name, Action, Unit, Spec, ManagedBy, Actor string
	At, Version                                      int64
}

// ChangesUpTo returns the history up to a revision in the order it was made.
func (c *Config) ChangesUpTo(sc Scope, rev int64) ([]FoldedChange, error) {
	var out []FoldedChange
	err := c.env.Do(sc, false, func(q *Q) error {
		return rowsScanPaged(q, `kind, name, action, unit_after, spec_after, managed_by, at, actor, version`, `config_changes WHERE base_id = ? AND org = ? AND revision <= ?`,
			[]any{q.Base(), configGroup, rev}, []string{"id"}, func(r Row) error {
				var f FoldedChange
				if err := r.Scan(&f.Kind, &f.Name, &f.Action, &f.Unit, &f.Spec, &f.ManagedBy, &f.At, &f.Actor, &f.Version); err != nil {
					return err
				}
				out = append(out, f)
				return nil
			})
	})
	return out, err
}

// metaPruned is the meta key that records, for the default Organization, up to which revision the history was
// removed by the retention setting; another Organization's key carries its id.
func metaPruned(sc Scope) string {
	if sc.id == DefaultBaseID {
		return "config_history_pruned_revision"
	}
	return "config_history_pruned_revision:" + string(sc.id)
}

// PrunedRevision returns the revision up to which the history was removed (0: none).
func (c *Config) PrunedRevision(sc Scope) (int64, error) {
	var v string
	err := c.env.doGlobal(false, func(q Querier) error {
		return q.QueryRow(`SELECT value FROM meta WHERE key = ?`, metaPruned(sc)).Scan(&v)
	})
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	return parseInt(v), nil
}

// Prune removes changes made before cutoff (Unix ms), except the newest change
// of every object, which is what the state folds from. It returns how many it
// removed. Revisions up to the newest one removed can then no longer be put back.
func (c *Config) Prune(sc Scope, cutoff int64) (int, error) {
	n := 0
	err := c.env.Do(sc, true, func(q *Q) error {
		const old = `FROM config_changes WHERE base_id = ? AND org = ? AND at < ? AND id NOT IN (SELECT MAX(id) FROM config_changes WHERE base_id = ? AND org = ? GROUP BY kind, name)`
		args := []any{q.Base(), configGroup, cutoff, q.Base(), configGroup}
		var top sql.NullInt64
		if err := q.QueryRow(`SELECT MAX(revision) `+old, args...).Scan(&top); err != nil {
			return err
		}
		if !top.Valid {
			return nil
		}
		res, err := q.Exec(`DELETE `+old, args...)
		if err != nil {
			return err
		}
		// The marker lives in meta, a table of the installation: the key names the Organization.
		if _, err := q.Exec(`INSERT INTO meta(key, value) VALUES(?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`, metaPruned(sc), formatInt(top.Int64)); err != nil {
			return err
		}
		c, _ := res.RowsAffected()
		n = int(c)
		return nil
	})
	return n, err
}
