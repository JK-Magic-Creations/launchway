package store

import (
	"context"
	"database/sql"
	"errors"
)

// ---- the CMDB connection ----

// Connection returns the Base's CMDB connection; with none saved it is the built-in inventory.
func (i *Inventory) Connection(sc Scope) (Connection, error) {
	c := Connection{Provider: "builtin"}
	err := i.env.Do(sc, false, func(q *Q) error {
		return q.QueryRow(`SELECT provider, config, config_sealed, last_synced_at, last_status, last_error, last_counts, updated_at, updated_by FROM cmdb_connection WHERE base_id = ?`, q.Base()).
			Scan(&c.Provider, &c.Config, &c.ConfigSealed, &c.LastSyncedAt, &c.LastStatus, &c.LastError, &c.LastCounts, &c.UpdatedAt, &c.UpdatedBy)
	})
	if errors.Is(err, sql.ErrNoRows) {
		return Connection{Provider: "builtin"}, nil
	}
	return c, err
}

// SaveConnection replaces the connection's provider and settings; the sync outcome is kept. With secret (JSON) the
// credentials are sealed here, bound to the Base's row, and replace the ones kept; with none the kept ones stay.
func (i *Inventory) SaveConnection(ctx context.Context, sc Scope, c Connection, secret []byte, seal AdapterSealer) error {
	sealed := ""
	if len(secret) > 0 {
		var err error
		if sealed, err = sealFor(seal, sc).seal(ctx, secret); err != nil {
			return err
		}
	}
	return i.env.Do(sc, true, func(q *Q) error {
		if sealed == "" {
			res, err := q.Exec(`UPDATE cmdb_connection SET provider = ?, config = ?, updated_at = ?, updated_by = ? WHERE base_id = ?`, c.Provider, c.Config, c.UpdatedAt, c.UpdatedBy, q.Base())
			if err != nil {
				return err
			}
			if n, _ := res.RowsAffected(); n > 0 {
				return nil
			}
		}
		_, err := q.Exec(`INSERT INTO cmdb_connection(base_id, provider, config, config_sealed, updated_at, updated_by) VALUES(?,?,?,?,?,?)
			ON CONFLICT (base_id) DO UPDATE SET provider = excluded.provider, config = excluded.config, config_sealed = excluded.config_sealed, updated_at = excluded.updated_at, updated_by = excluded.updated_by`,
			q.Base(), c.Provider, c.Config, sealed, c.UpdatedAt, c.UpdatedBy)
		return err
	})
}

// ConnectionSecret opens the connection's credentials (nil when none are kept).
func (i *Inventory) ConnectionSecret(ctx context.Context, sc Scope, c Connection, seal AdapterSealer) ([]byte, error) {
	if c.ConfigSealed == "" {
		return nil, nil
	}
	return sealFor(seal, sc).open(ctx, c.ConfigSealed)
}

// RecordSync stores what the last sync did.
func (i *Inventory) RecordSync(sc Scope, at int64, status, errText, counts string) error {
	return i.env.Do(sc, true, func(q *Q) error {
		res, err := q.Exec(`UPDATE cmdb_connection SET last_synced_at = ?, last_status = ?, last_error = ?, last_counts = ? WHERE base_id = ?`, at, status, errText, counts, q.Base())
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			_, err = q.Exec(`INSERT INTO cmdb_connection(base_id, provider, last_synced_at, last_status, last_error, last_counts) VALUES(?,?,?,?,?,?)`, q.Base(), "builtin", at, status, errText, counts)
		}
		return err
	})
}

// ---- conflicts ----

// AddConflict records a difference a sync left alone. The same open difference is not recorded twice; its values
// are brought up to date.
func (i *Inventory) AddConflict(sc Scope, c Conflict) error {
	return i.env.Do(sc, true, func(q *Q) error {
		res, err := q.Exec(`UPDATE cmdb_conflicts SET ours = ?, theirs = ? WHERE base_id = ? AND entity = ? AND subject = ? AND field = ? AND resolved_at = 0`,
			c.Ours, c.Theirs, q.Base(), c.Entity, c.Key, c.Field)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n > 0 {
			return nil
		}
		_, err = q.Exec(`INSERT INTO cmdb_conflicts(base_id, id, entity, subject, field, ours, theirs, found_at, resolved_at) VALUES(?,?,?,?,?,?,?,?,0)`,
			q.Base(), c.ID, c.Entity, c.Key, c.Field, c.Ours, c.Theirs, c.FoundAt)
		return err
	})
}

// Conflicts lists the differences; open limits it to the ones not resolved.
func (i *Inventory) Conflicts(sc Scope, open bool) ([]Conflict, error) {
	out := []Conflict{}
	err := i.env.Do(sc, false, func(q *Q) error {
		query := `SELECT id, entity, subject, field, ours, theirs, found_at, resolved_at FROM cmdb_conflicts WHERE base_id = ?`
		if open {
			query += ` AND resolved_at = 0`
		}
		rows, err := q.Query(query+` ORDER BY found_at DESC, id`, q.Base())
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var c Conflict
			if err := rows.Scan(&c.ID, &c.Entity, &c.Key, &c.Field, &c.Ours, &c.Theirs, &c.FoundAt, &c.ResolvedAt); err != nil {
				return err
			}
			out = append(out, c)
		}
		return rows.Err()
	})
	return out, err
}

// ResolveConflict marks a difference as dealt with.
func (i *Inventory) ResolveConflict(sc Scope, id string, at int64) error {
	return i.env.Do(sc, true, func(q *Q) error {
		res, err := q.Exec(`UPDATE cmdb_conflicts SET resolved_at = ? WHERE base_id = ? AND id = ? AND resolved_at = 0`, at, q.Base(), id)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return notFound("difference " + id)
		}
		return nil
	})
}

// ---- changes and incidents ----

// AddChange records a change record against a Project.
func (i *Inventory) AddChange(sc Scope, c ChangeLink) error {
	return i.env.Do(sc, true, func(q *Q) error {
		_, err := q.Exec(`INSERT INTO inventory_changes(base_id, id, external_id, project, component_id, deployment_id, run_id, summary, state, approved_by, source, created_by, created_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			q.Base(), c.ID, c.ExternalID, c.Project, c.ComponentID, c.DeploymentID, c.RunID, c.Summary, c.State, c.ApprovedBy, c.Source, c.CreatedBy, c.CreatedAt)
		return err
	})
}

// Changes lists a Project's change records created in [from, to) (0 means no bound), newest first.
func (i *Inventory) Changes(sc Scope, project string, from, to int64) ([]ChangeLink, error) {
	out := []ChangeLink{}
	err := i.env.Do(sc, false, func(q *Q) error {
		rows, err := q.Query(`SELECT id, external_id, project, component_id, deployment_id, run_id, summary, state, approved_by, source, created_by, created_at FROM inventory_changes
			WHERE base_id = ? AND project = ? AND created_at >= ? AND (? = 0 OR created_at < ?) ORDER BY created_at DESC, id`, q.Base(), project, from, to, to)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var c ChangeLink
			if err := rows.Scan(&c.ID, &c.ExternalID, &c.Project, &c.ComponentID, &c.DeploymentID, &c.RunID, &c.Summary, &c.State, &c.ApprovedBy, &c.Source, &c.CreatedBy, &c.CreatedAt); err != nil {
				return err
			}
			out = append(out, c)
		}
		return rows.Err()
	})
	return out, err
}

// AddIncident records an incident against a Project.
func (i *Inventory) AddIncident(sc Scope, n Incident) error {
	return i.env.Do(sc, true, func(q *Q) error {
		_, err := q.Exec(`INSERT INTO inventory_incidents(base_id, id, external_id, title, severity, state, project, component_id, caused_by, source, opened_at, closed_at, created_by) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			q.Base(), n.ID, n.ExternalID, n.Title, n.Severity, n.State, n.Project, n.ComponentID, n.CausedBy, n.Source, n.OpenedAt, n.ClosedAt, n.CreatedBy)
		return err
	})
}

// Incidents lists a Project's incidents opened in [from, to) (0 means no bound), newest first.
func (i *Inventory) Incidents(sc Scope, project string, from, to int64) ([]Incident, error) {
	out := []Incident{}
	err := i.env.Do(sc, false, func(q *Q) error {
		rows, err := q.Query(`SELECT id, external_id, title, severity, state, project, component_id, caused_by, source, opened_at, closed_at, created_by FROM inventory_incidents
			WHERE base_id = ? AND project = ? AND opened_at >= ? AND (? = 0 OR opened_at < ?) ORDER BY opened_at DESC, id`, q.Base(), project, from, to, to)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var n Incident
			if err := rows.Scan(&n.ID, &n.ExternalID, &n.Title, &n.Severity, &n.State, &n.Project, &n.ComponentID, &n.CausedBy, &n.Source, &n.OpenedAt, &n.ClosedAt, &n.CreatedBy); err != nil {
				return err
			}
			out = append(out, n)
		}
		return rows.Err()
	})
	return out, err
}

// CloseIncident marks an incident closed at the time.
func (i *Inventory) CloseIncident(sc Scope, id string, at int64) error {
	return i.env.Do(sc, true, func(q *Q) error {
		res, err := q.Exec(`UPDATE inventory_incidents SET state = 'closed', closed_at = ? WHERE base_id = ? AND id = ?`, at, q.Base(), id)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return notFound("incident " + id)
		}
		return nil
	})
}

// orgSealer is a sealer that can seal under an Organization's own keys (internal/sealing's Box).
type orgSealer interface {
	SealIn(ctx context.Context, org, row string, plain []byte) (string, error)
	OpenIn(ctx context.Context, org, row, stored string) ([]byte, error)
}

type connSealer struct {
	s  AdapterSealer
	sc Scope
}

func sealFor(s AdapterSealer, sc Scope) connSealer { return connSealer{s, sc} }

// seal seals the connection's credentials for the Organization's row, under that Organization's keys when the sealer
// can (every Organization but the default one has its own; the default one's stay under the installation's).
func (c connSealer) seal(ctx context.Context, plain []byte) (string, error) {
	if o, ok := c.s.(orgSealer); ok {
		return o.SealIn(ctx, BindingOrg(c.sc), string(c.sc.id), plain)
	}
	return c.s.Seal(ctx, string(c.sc.id), plain)
}

func (c connSealer) open(ctx context.Context, stored string) ([]byte, error) {
	if o, ok := c.s.(orgSealer); ok {
		return o.OpenIn(ctx, BindingOrg(c.sc), string(c.sc.id), stored)
	}
	return c.s.Open(ctx, string(c.sc.id), stored)
}
