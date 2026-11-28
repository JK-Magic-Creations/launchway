package engine

// The adapter half of event sources (schema 75): a source may be fed by a queue, a stream, a bucket or a calendar. The
// statements are in internal/store; this is the engine's door to them, under the write lock.

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/jk-magic-creations/launchway/internal/store"
)

// AdapterSealer seals the credentials of an adapter for its source's row.
type AdapterSealer = store.AdapterSealer

// AdapterSource is a source with its adapter: what a runner needs.
type AdapterSource struct {
	ID, Project, Name, Kind string
	Settings                map[string]string
	HasSecrets              bool
	Fingerprint             string
}

func toAdapterSource(a store.AdapterRow) AdapterSource {
	s := AdapterSource{ID: a.ID, Project: a.Project, Name: a.Name, Kind: a.Kind, Settings: map[string]string{}, HasSecrets: a.HasSecrets, Fingerprint: a.Fingerprint}
	_ = json.Unmarshal([]byte(a.Settings), &s.Settings)
	return s
}

// SetEventSourceAdapter makes a source adapter-fed (kind other than webhook) with the settings and credentials given;
// nil secrets keep the credentials it has. The credentials are sealed here and never kept in the clear.
func (e *Engine) SetEventSourceAdapter(ctx context.Context, project, name, kind string, settings, secrets map[string]string, seal AdapterSealer) error {
	if !e.knows(schemaSourceAdapters) {
		return fmt.Errorf("%w: this server does not know adapter-fed event sources (schema %d)", ErrConflict, schemaSourceAdapters)
	}
	a, ok, err := store.AdapterOf(e.db, project, name)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("%w: event source %s of %s", ErrNotFound, name, project)
	}
	st, _ := json.Marshal(settings)
	sec := ""
	if secrets != nil {
		b, _ := json.Marshal(secrets)
		sec = string(b)
	}
	unlock := e.writeLock()
	defer unlock()
	return store.SetAdapter(ctx, e.db, seal, a.ID, kind, string(st), sec)
}

// EventSourceAdapterOf returns a source's adapter half; ok false when the server does not know them or the source is not there.
func (e *Engine) EventSourceAdapterOf(project, name string) (AdapterSource, bool, error) {
	if !e.knows(schemaSourceAdapters) {
		return AdapterSource{}, false, nil
	}
	a, ok, err := store.AdapterOf(e.db, project, name)
	if err != nil || !ok {
		return AdapterSource{}, false, err
	}
	return toAdapterSource(a), true, nil
}

// AdapterSources lists the enabled sources fed by adapters.
func (e *Engine) AdapterSources() ([]AdapterSource, error) {
	if !e.knows(schemaSourceAdapters) {
		return nil, nil
	}
	rows, err := store.AdapterSources(e.db)
	if err != nil {
		return nil, err
	}
	out := make([]AdapterSource, len(rows))
	for i, r := range rows {
		out[i] = toAdapterSource(r)
	}
	return out, nil
}

// AdapterSecrets opens an adapter's credentials.
func (e *Engine) AdapterSecrets(ctx context.Context, id string, seal AdapterSealer) (map[string]string, error) {
	js, err := store.AdapterSecrets(e.db, seal, ctx, id)
	out := map[string]string{}
	if err != nil || js == "" {
		return out, err
	}
	return out, json.Unmarshal([]byte(js), &out)
}

// EventSourceHealth is what an adapter last reported.
type EventSourceHealth = store.HealthRow

// SaveEventSourceHealth records what an adapter reports.
func (e *Engine) SaveEventSourceHealth(h EventSourceHealth) error {
	if !e.knows(schemaSourceAdapters) {
		return nil
	}
	h.UpdatedAt = e.now().UnixMilli()
	unlock := e.writeLock()
	defer unlock()
	return store.PutHealth(e.db, h)
}

// EventSourceHealthOf reads what an adapter last reported.
func (e *Engine) EventSourceHealthOf(id string) (EventSourceHealth, bool, error) {
	if !e.knows(schemaSourceAdapters) {
		return EventSourceHealth{}, false, nil
	}
	return store.HealthOf(e.db, id)
}

// ReleaseKey forgets a dedupe key: a message whose delivery failed after the key was claimed may come again.
func (e *Engine) ReleaseKey(project, scope, key string) error {
	unlock := e.writeLock()
	defer unlock()
	return store.ForgetKey(e.db, project, scope, key)
}
