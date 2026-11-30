package engine

import (
	"bytes"
	"encoding/json"
	"fmt"

	"github.com/jk-magic-creations/launchway/internal/ids"
	"github.com/jk-magic-creations/launchway/internal/store"
)

// Configuration in the database (schema 23). This file is only storage:
// objects, their history and a revision counter. What the objects mean,
// how they are checked and how they are applied is internal/settings.
//
// config_changes is the log, appended to in the same transaction as each
// change and never rewritten; config_objects is the state the log folds to.
// Every change raises the organisation's revision in config_revisions; a
// writer says which revision it checked its change against, and the change
// is refused (ErrConfigMoved) if another change came first. That makes the
// whole configuration the unit of validation: two changes that are each
// valid but not together (deleting an environment while a pool is pointed
// at it) cannot both commit.

// schemaConfig is the schema that brought configuration in the database.
const schemaConfig = 23

// ErrConfigMoved: the configuration changed since the revision a write was
// checked against. The writer checks again and retries.
var ErrConfigMoved = store.ErrConfigMoved

// Config managers: who owns an object (see ConfigObject.ManagedBy).
const (
	ManagedByAPI       = "api"
	ManagedByImport    = "import"
	ManagedByTerraform = "terraform"
	// ManagedByGit: kept in step with a file in Git by a pipeline of its own.
	ManagedByGit = "git"
)

// Config actions, in the history.
const (
	ConfigCreate  = "create"
	ConfigUpdate  = "update"
	ConfigDelete  = "delete"
	ConfigRestore = "restore"
)

// ConfigObject is one stored configuration object (the store's type).
type ConfigObject = store.ConfigObject

// ConfigChange is one entry of an object's history.
type ConfigChange = store.ConfigChange

// ConfigWrite is one change to make.
type ConfigWrite struct {
	Kind, Name string
	Action     string // ConfigCreate or ConfigUpdate (both: put), ConfigDelete, ConfigRestore
	Unit       string
	Spec       json.RawMessage
	// IfVersion: -1 writes whatever the version; 0 only creates (the
	// object must not exist, or be deleted); otherwise the object's version
	// must be this.
	IfVersion int64
	ManagedBy string
	Comment   string
}

// ConfigImport is an import recorded with the changes it made.
type ConfigImport = store.ConfigImport

// ConfigKnown reports whether this build and its database keep
// configuration in the database.
func (e *Engine) ConfigKnown() bool { return e.knows(schemaConfig) }

func (e *Engine) configCheck() error {
	if !e.knows(schemaConfig) {
		return fmt.Errorf("%w: this server does not keep configuration in the database (schema %d)", ErrConflict, schemaConfig)
	}
	return nil
}

// ConfigRevision returns the Organization's configuration revision: 0 when
// nothing was ever stored.
func (e *Engine) ConfigRevision(sc store.Scope) (int64, error) {
	if err := e.configCheck(); err != nil {
		return 0, err
	}
	return e.wall.config.Revision(sc)
}

// ConfigSnapshot returns every object, deleted ones too, and the revision
// they are at, read together.
func (e *Engine) ConfigSnapshot(sc store.Scope) (int64, []ConfigObject, error) {
	if err := e.configCheck(); err != nil {
		return 0, nil, err
	}
	return e.wall.config.Snapshot(sc)
}

// WriteConfig makes changes, all or none, if the configuration is still at
// revision base. It returns the new revision and the changes recorded; a
// put that changes nothing records nothing (so applying the same thing
// twice is quiet). imp, if given, is recorded as the import that made them.
func (e *Engine) WriteConfig(sc store.Scope, base int64, actor string, writes []ConfigWrite, imp *ConfigImport) (int64, []ConfigChange, error) {
	if err := e.configCheck(); err != nil {
		return 0, nil, err
	}
	now := e.now().UnixMilli()
	var changes []ConfigChange
	rev, committed, err := e.wall.config.Write(sc, base, now, func(tx *store.ConfigTx, next int64) (bool, error) {
		impID := ""
		if imp != nil {
			if imp.ID == "" {
				imp.ID = ids.New("imp")
			}
			impID = imp.ID
		}
		for _, w := range writes {
			c, err := e.writeOne(tx, w, actor, now, next, impID)
			if err != nil {
				return false, err
			}
			if c != nil {
				changes = append(changes, *c)
			}
		}
		if imp != nil {
			imp.At, imp.Actor, imp.Revision = now, actor, next
			if len(imp.Summary) == 0 {
				imp.Summary = json.RawMessage("{}")
			}
			if err := tx.AddImport(*imp); err != nil {
				return false, err
			}
		}
		// Nothing changed: leave the revision where it was.
		return len(changes) > 0 || imp != nil, nil
	})
	if err != nil || !committed {
		return rev, nil, err
	}
	// Other servers learn of it once it is committed; they also poll the revision, as notifications can be lost.
	if e.db.pg {
		n := note{Kind: noteConfig, From: e.instance}
		if data, err := fitNote(n); err == nil {
			_, _ = e.db.Exec(`SELECT pg_notify(?, ?)`, e.channel, string(data))
		}
	}
	e.configChanged()
	return rev, changes, nil
}

// PlanConfigWrite works out what a write does to an object, without storing
// anything: the object's state after it, the action recorded in its history
// and whether anything changes. cur is nil if the object does not exist. The
// store applies it inside its transaction and a dry run applies it to a copy,
// so the two cannot disagree about what a write means.
func PlanConfigWrite(cur *ConfigObject, w ConfigWrite) (next ConfigObject, action string, changed bool, err error) {
	what := w.Kind + " " + w.Name
	exists := cur != nil
	switch {
	case w.IfVersion > 0 && (!exists || cur.Version != w.IfVersion):
		have := int64(0)
		if exists {
			have = cur.Version
		}
		return next, "", false, fmt.Errorf("%w: %s is at version %d, not %d: someone changed it meanwhile; read it again", ErrConflict, what, have, w.IfVersion)
	case w.IfVersion == 0 && exists && !cur.Deleted() && (w.Action == ConfigCreate || w.Action == ConfigUpdate):
		return next, "", false, fmt.Errorf("%w: %s already exists", ErrConflict, what)
	}
	if w.ManagedBy == "" {
		w.ManagedBy = ManagedByAPI
	}
	if exists {
		next = *cur
	}
	next.Kind, next.Name = w.Kind, w.Name
	switch w.Action {
	case ConfigCreate, ConfigUpdate:
		spec := compactJSON(w.Spec)
		if exists && !cur.Deleted() && cur.Unit == w.Unit && bytes.Equal(compactJSON(cur.Spec), spec) && cur.ManagedBy == w.ManagedBy {
			return next, "", false, nil // nothing changes
		}
		next.Unit, next.Spec, next.ManagedBy, next.DeletedAt, next.DeletedBy = w.Unit, spec, w.ManagedBy, 0, ""
		switch {
		case !exists:
			action, next.Version = ConfigCreate, 1
		case cur.Deleted():
			action, next.Version = ConfigCreate, cur.Version+1 // made again, keeping its history
		default:
			action, next.Version = ConfigUpdate, cur.Version+1
		}
	case ConfigDelete:
		if !exists || cur.Deleted() {
			return next, "", false, fmt.Errorf("%w: %s", ErrNotFound, what)
		}
		action, next.Version, next.DeletedAt = ConfigDelete, cur.Version+1, 1
	case ConfigRestore:
		if !exists {
			return next, "", false, fmt.Errorf("%w: %s", ErrNotFound, what)
		}
		if !cur.Deleted() {
			return next, "", false, fmt.Errorf("%w: %s is not deleted", ErrConflict, what)
		}
		action, next.Version, next.DeletedAt, next.DeletedBy = ConfigRestore, cur.Version+1, 0, ""
	default:
		return next, "", false, fmt.Errorf("%w: unknown action %q", ErrInvalid, w.Action)
	}
	return next, action, true, nil
}

func (e *Engine) writeOne(tx *store.ConfigTx, w ConfigWrite, actor string, now, rev int64, impID string) (*ConfigChange, error) {
	curp, err := tx.Object(w.Kind, w.Name)
	if err != nil {
		return nil, err
	}
	exists := curp != nil
	next, action, changed, err := PlanConfigWrite(curp, w)
	if err != nil || !changed {
		return nil, err
	}
	c := &ConfigChange{Revision: rev, Kind: w.Kind, Name: w.Name, Actor: actor, At: now, ManagedBy: next.ManagedBy, ImportID: impID, Comment: w.Comment,
		Action: action, Version: next.Version}
	if exists {
		c.UnitBefore, c.Before = curp.Unit, curp.Spec
		if curp.Deleted() {
			c.Before = nil
		}
	}
	switch action {
	case ConfigCreate, ConfigUpdate:
		c.UnitAfter, c.After = next.Unit, next.Spec
		if !exists {
			err = tx.Create(next, now, actor)
		} else {
			err = tx.Update(next, now, actor)
		}
	case ConfigDelete:
		c.UnitAfter = curp.Unit
		err = tx.MarkDeleted(w.Kind, w.Name, next.Version, now, actor)
	case ConfigRestore:
		c.UnitAfter, c.After, c.Before = curp.Unit, curp.Spec, nil
		err = tx.MarkRestored(w.Kind, w.Name, next.Version, now, actor)
	}
	if err != nil {
		return nil, err
	}
	if err := tx.AddChange(c); err != nil {
		return nil, err
	}
	return c, nil
}

func compactJSON(b json.RawMessage) json.RawMessage {
	if len(b) == 0 {
		return json.RawMessage("{}")
	}
	var buf bytes.Buffer
	if err := json.Compact(&buf, b); err != nil {
		return b
	}
	return buf.Bytes()
}

// ConfigHistoryFilter narrows the history. Empty fields match everything.
type ConfigHistoryFilter = store.ConfigHistoryFilter

// ConfigHistory returns changes, newest first.
func (e *Engine) ConfigHistory(sc store.Scope, f ConfigHistoryFilter) ([]ConfigChange, error) {
	if err := e.configCheck(); err != nil {
		return nil, err
	}
	return e.wall.config.History(sc, f)
}

// ConfigImports lists the imports, newest first.
func (e *Engine) ConfigImports(sc store.Scope) ([]ConfigImport, error) {
	if err := e.configCheck(); err != nil {
		return nil, err
	}
	return e.wall.config.Imports(sc)
}

// ConfigImportByOrigin returns the first import from this origin, if
// there was one.
func (e *Engine) ConfigImportByOrigin(sc store.Scope, origin string) (*ConfigImport, error) {
	if err := e.configCheck(); err != nil {
		return nil, err
	}
	return e.wall.config.ImportByOrigin(sc, origin)
}

// OnConfigChange registers fn to be called (on its own goroutine, never
// twice at once) whenever the configuration may have changed: on this
// server at once, on others when the notification arrives. Watchers should
// also poll ConfigRevision, as notifications can be lost.
func (e *Engine) OnConfigChange(fn func()) {
	e.cfgMu.Lock()
	defer e.cfgMu.Unlock()
	e.cfgWatchers = append(e.cfgWatchers, fn)
}

func (e *Engine) configChanged() {
	e.cfgMu.Lock()
	ws := append([]func(){}, e.cfgWatchers...)
	e.cfgMu.Unlock()
	for _, fn := range ws {
		go fn()
	}
}

// artifactsFromDatabase lets the stored installation settings decide where
// artifacts are kept (Options.ArtifactsFromDatabase).
func (e *Engine) artifactsFromDatabase(from func([]byte) (ArtifactOptions, error)) error {
	if from == nil || !e.ConfigKnown() {
		return nil
	}
	_, objs, err := e.ConfigSnapshot(e.scope0())
	if err != nil {
		return err
	}
	for _, o := range objs {
		if o.Kind != "installation" || o.Deleted() {
			continue
		}
		opts, err := from(o.Spec)
		if err != nil {
			return fmt.Errorf("the artifact settings stored in the database: %w", err)
		}
		arts, err := opts.withDefaults()
		if err != nil {
			return err
		}
		e.arts = arts
	}
	return nil
}

// ConfigAtRevision returns the objects as they were once the configuration
// reached revision rev, worked out from the log (deleted ones included, with
// DeletedAt set). It is what an offline restore puts back.
func (e *Engine) ConfigAtRevision(sc store.Scope, rev int64) ([]ConfigObject, error) {
	if err := e.configCheck(); err != nil {
		return nil, err
	}
	cur, err := e.ConfigRevision(sc)
	if err != nil {
		return nil, err
	}
	if rev < 0 || rev > cur {
		return nil, fmt.Errorf("%w: revision %d: the configuration is at revision %d", ErrNotFound, rev, cur)
	}
	if p, err := e.wall.config.PrunedRevision(sc); err == nil && rev < p {
		return nil, fmt.Errorf("%w: revision %d: the history up to revision %d was removed by the history retention setting; the oldest revision that can be put back is %d", ErrNotFound, rev, p, p)
	}
	changes, err := e.wall.config.ChangesUpTo(sc, rev)
	if err != nil {
		return nil, err
	}
	idx := map[string]int{}
	var out []ConfigObject
	for _, ch := range changes {
		i, ok := idx[ch.Kind+"\x00"+ch.Name]
		if !ok {
			i = len(out)
			idx[ch.Kind+"\x00"+ch.Name] = i
			out = append(out, ConfigObject{Kind: ch.Kind, Name: ch.Name, Spec: json.RawMessage("{}"), CreatedAt: ch.At, CreatedBy: ch.Actor})
		}
		o := &out[i]
		o.Version, o.ManagedBy, o.UpdatedAt, o.UpdatedBy = ch.Version, ch.ManagedBy, ch.At, ch.Actor
		switch ch.Action {
		case ConfigCreate, ConfigUpdate, ConfigRestore:
			o.Unit, o.DeletedAt = ch.Unit, 0
			if ch.Spec != "" {
				o.Spec = json.RawMessage(ch.Spec)
			}
		case ConfigDelete:
			o.DeletedAt, o.DeletedBy = ch.At, ch.Actor
		}
	}
	return out, nil
}

// ConfigInUse says what active runs depend on a project, an environment or
// a runner pool: one sentence each, at most ten. Deleting such an object
// from under them would change what they were allowed to do.
func (e *Engine) ConfigInUse(kind, name string) ([]string, error) {
	var q string
	switch kind {
	case "project":
		q = `SELECT 'run #' || number || ' of ' || project || ' is ' || status FROM runs WHERE project = ? AND status IN ('queued','running') ORDER BY created_at LIMIT 10`
	case "environment":
		q = `SELECT 'run #' || run_number || ' of ' || project || ' is deploying ' || service || ' to ' || environment FROM deploy_locks WHERE environment = ?
			UNION ALL SELECT 'run #' || run_number || ' of ' || project || ' waits to deploy ' || service || ' to ' || environment FROM deploy_queue WHERE environment = ? LIMIT 10`
	case "runner-pool":
		q = `SELECT 'run ' || l.run_id || ' step ' || l.step_id || ' is running on runner ' || r.name FROM leases l JOIN runners r ON r.base_id = ? AND r.id = l.runner WHERE r.pool = ? LIMIT 10`
	default:
		return nil, nil
	}
	args := []any{name}
	if kind == "environment" {
		args = append(args, name)
	}
	if kind == "runner-pool" {
		args = []any{string(e.scope0().ID()), name}
	}
	var out []string
	err := e.rosterRead(e.scope0(), func(rd rosterReader) error {
		rows, err := rd.Query(q, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var s string
			if err := rows.Scan(&s); err != nil {
				return err
			}
			out = append(out, s)
		}
		return rows.Err()
	})
	return out, err
}

// PruneConfigHistory removes changes made before cutoff (Unix ms), except
// the newest change of every object, which is what the state folds from.
// It returns how many it removed. Revisions up to the newest one removed
// can then no longer be put back (ConfigAtRevision says so).
func (e *Engine) PruneConfigHistory(sc store.Scope, cutoff int64) (int, error) {
	if err := e.configCheck(); err != nil {
		return 0, err
	}
	return e.wall.config.Prune(sc, cutoff)
}
