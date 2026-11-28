package store

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
)

func fingerprint(config, sealed string) string {
	h := sha256.Sum256([]byte(config + "\x00" + sealed))
	return hex.EncodeToString(h[:6])
}

// Event sources fed by adapters (schema 75): the kind of a source, its settings (no credential in them), its
// credentials sealed under the root key and bound to the source's row (the registered column
// event_sources.config_sealed), and what its adapter last reported (event_source_health).

// AdapterSealer seals and opens an adapter's credentials for its source's row.
type AdapterSealer interface {
	Seal(ctx context.Context, row string, plain []byte) (string, error)
	Open(ctx context.Context, row, stored string) ([]byte, error)
}

// AdapterRow is the adapter half of an event source.
type AdapterRow struct {
	ID, Project, Name, Kind string
	Settings                string // JSON
	HasSecrets              bool
	// Fingerprint changes when the settings or the credentials do.
	Fingerprint string
	Enabled     bool
}

// SetAdapter sets a source's kind and settings, and its credentials when secrets (JSON) is not empty; the credentials
// are sealed here, for the row.
func SetAdapter(ctx context.Context, x Execer, seal AdapterSealer, id, kind, settings, secrets string) error {
	if secrets != "" {
		sealed, err := seal.Seal(ctx, id, []byte(secrets))
		if err != nil {
			return err
		}
		_, err = x.Exec(`UPDATE event_sources SET kind = ?, config = ?, config_sealed = ? WHERE id = ?`, kind, settings, sealed, id)
		return err
	}
	_, err := x.Exec(`UPDATE event_sources SET kind = ?, config = ? WHERE id = ?`, kind, settings, id)
	return err
}

// AdapterOf reads the adapter half of one source by project and name.
func AdapterOf(q Queryer, project, name string) (AdapterRow, bool, error) {
	rows, err := q.Query(`SELECT id, project, name, kind, config, config_sealed, enabled FROM event_sources WHERE project = ? AND name = ?`, project, name)
	if err != nil {
		return AdapterRow{}, false, err
	}
	defer rows.Close()
	if !rows.Next() {
		return AdapterRow{}, false, rows.Err()
	}
	var a AdapterRow
	var sealed string
	var en int
	if err := rows.Scan(&a.ID, &a.Project, &a.Name, &a.Kind, &a.Settings, &sealed, &en); err != nil {
		return a, false, err
	}
	a.HasSecrets, a.Enabled, a.Fingerprint = sealed != "", en == 1, fingerprint(a.Settings, sealed)
	return a, true, nil
}

// AdapterSources lists every enabled source that is fed by an adapter.
func AdapterSources(q Queryer) ([]AdapterRow, error) {
	rows, err := q.Query(`SELECT id, project, name, kind, config, config_sealed, enabled FROM event_sources WHERE kind <> 'webhook' AND enabled = 1 ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AdapterRow
	for rows.Next() {
		var a AdapterRow
		var sealed string
		var en int
		if err := rows.Scan(&a.ID, &a.Project, &a.Name, &a.Kind, &a.Settings, &sealed, &en); err != nil {
			return nil, err
		}
		a.HasSecrets, a.Enabled, a.Fingerprint = sealed != "", en == 1, fingerprint(a.Settings, sealed)
		out = append(out, a)
	}
	return out, rows.Err()
}

// AdapterSecrets opens a source's credentials (JSON); empty when it has none.
func AdapterSecrets(q Queryer, seal AdapterSealer, ctx context.Context, id string) (string, error) {
	rows, err := q.Query(`SELECT config_sealed FROM event_sources WHERE id = ?`, id)
	if err != nil {
		return "", err
	}
	var sealed string
	if rows.Next() {
		err = rows.Scan(&sealed)
	}
	rows.Close()
	if err != nil || sealed == "" {
		return "", err
	}
	b, err := seal.Open(ctx, id, sealed)
	return string(b), err
}

// HealthRow is what an adapter last reported.
type HealthRow struct {
	SourceID, State, LastError              string
	LastMessage                             int64
	Received, Delivered, Duplicates, Failed int64
	UpdatedAt                               int64
}

// PutHealth writes a source's health.
func PutHealth(x Execer, h HealthRow) error {
	_, err := x.Exec(`INSERT INTO event_source_health(source_id, state, last_error, last_message, received, delivered, duplicates, failed, updated_at) VALUES(?,?,?,?,?,?,?,?,?)
		ON CONFLICT(source_id) DO UPDATE SET state = excluded.state, last_error = excluded.last_error, last_message = excluded.last_message, received = excluded.received,
		delivered = excluded.delivered, duplicates = excluded.duplicates, failed = excluded.failed, updated_at = excluded.updated_at`,
		h.SourceID, h.State, h.LastError, h.LastMessage, h.Received, h.Delivered, h.Duplicates, h.Failed, h.UpdatedAt)
	return err
}

// HealthOf reads a source's health.
func HealthOf(q Queryer, id string) (HealthRow, bool, error) {
	var h HealthRow
	rows, err := q.Query(`SELECT source_id, state, last_error, last_message, received, delivered, duplicates, failed, updated_at FROM event_source_health WHERE source_id = ?`, id)
	if err != nil {
		return h, false, err
	}
	defer rows.Close()
	if !rows.Next() {
		return h, false, rows.Err()
	}
	err = rows.Scan(&h.SourceID, &h.State, &h.LastError, &h.LastMessage, &h.Received, &h.Delivered, &h.Duplicates, &h.Failed, &h.UpdatedAt)
	return h, err == nil, err
}

// ForgetKey removes a dedupe key, so a message whose delivery failed after it was claimed can be offered again.
func ForgetKey(x Execer, project, scope, key string) error {
	_, err := x.Exec(`DELETE FROM event_dedupe WHERE project = ? AND scope = ? AND dkey = ?`, project, scope, key)
	return err
}

// DeleteHealth forgets a source's health.
func DeleteHealth(x Execer, id string) error {
	_, err := x.Exec(`DELETE FROM event_source_health WHERE source_id = ?`, id)
	return err
}
