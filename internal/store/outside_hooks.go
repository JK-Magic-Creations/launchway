package store

import (
	"context"
	"fmt"
	"strconv"
	"strings"
)

// The webhooks Launchway makes on outside Git hosts (outside_hooks, schema 74). A row is one repository of one
// connection: where the hook is on the host, its state and why, and its signing secret, which is sealed under the root
// key and bound to the row (the registered column outside_hooks.secret_sealed). The statements are here; what to do
// with them is internal/forge/hosts.

// HookSealer seals and opens a hook's secret for its row (internal/sealing's box of outside hook secrets).
type HookSealer interface {
	Seal(ctx context.Context, row string, plain []byte) (string, error)
	Open(ctx context.Context, row, stored string) ([]byte, error)
}

// HookRow is one row of outside_hooks. The secret is not part of it.
type HookRow struct {
	ID           string
	ConnectionID string
	Repository   string
	State        string
	Reason       string
	HostHookID   string
	HostExtra    string
	Events       string
	Fails        int
	CreatedAt    int64
	VerifiedAt   int64
	RekeyedAt    int64
	CheckedAt    int64
	HasSecret    bool
}

const hookCols = `id, connection_id, repo_path, state, reason, host_hook_id, host_extra, events, fails, created_at, verified_at, rekeyed_at, checked_at, secret_sealed`

func scanHook(sc interface{ Scan(...any) error }) (HookRow, error) {
	var h HookRow
	var sealed string
	err := sc.Scan(&h.ID, &h.ConnectionID, &h.Repository, &h.State, &h.Reason, &h.HostHookID, &h.HostExtra, &h.Events, &h.Fails,
		&h.CreatedAt, &h.VerifiedAt, &h.RekeyedAt, &h.CheckedAt, &sealed)
	h.HasSecret = sealed != ""
	return h, err
}

// HookSecrets are the secrets a hook's deliveries may be signed with: the current one, and for a while after a re-key
// the one before it (the host is changed first and the database second, and a delivery in flight is signed with
// either). They are sealed together as one value.
type HookSecrets struct {
	Current       string
	Previous      string
	PreviousUntil int64 // Unix ms
}

func (s HookSecrets) encode() string {
	return s.Current + "\x00" + s.Previous + "\x00" + strconv.FormatInt(s.PreviousUntil, 10)
}

func decodeSecrets(v string) HookSecrets {
	parts := strings.SplitN(v, "\x00", 3)
	s := HookSecrets{Current: parts[0]}
	if len(parts) == 3 {
		s.Previous = parts[1]
		s.PreviousUntil, _ = strconv.ParseInt(parts[2], 10, 64)
	}
	return s
}

// sealerFor seals and opens a hook's secrets for a row under the Organization's own keys when the sealer can
// (internal/sealing's Box; every Organization but the default one has its own keys, the default one's stay under the
// installation's), so that a secret sealed for one Organization does not open for another.
func sealerFor(s HookSealer, sc Scope) rowSealer { return rowSealer{s, sc} }

type rowSealer struct {
	s  HookSealer
	sc Scope
}

func (r rowSealer) seal(ctx context.Context, row string, plain []byte) (string, error) {
	if o, ok := r.s.(orgSealer); ok {
		return o.SealIn(ctx, BindingOrg(r.sc), row, plain)
	}
	return r.s.Seal(ctx, row, plain)
}

func (r rowSealer) open(ctx context.Context, row, stored string) ([]byte, error) {
	if o, ok := r.s.(orgSealer); ok {
		return o.OpenIn(ctx, BindingOrg(r.sc), row, stored)
	}
	return r.s.Open(ctx, row, stored)
}

// PutHook writes the row of a repository's hook, sealing sec (when not nil) for the row; a row that exists is
// replaced, keeping its ID and, when sec is nil, its secrets. The caller gives the ID it will use for a new row.
func (f *Forge) PutHook(ctx context.Context, sc Scope, seal HookSealer, h HookRow, sec *HookSecrets) error {
	sealed := ""
	if sec != nil {
		var err error
		if sealed, err = sealerFor(seal, sc).seal(ctx, h.ID, []byte(sec.encode())); err != nil {
			return err
		}
	}
	keep := `outside_hooks.secret_sealed`
	if sec != nil {
		keep = `excluded.secret_sealed`
	}
	return f.env.Do(sc, true, func(q *Q) error {
		_, err := q.Exec(`INSERT INTO outside_hooks(base_id, id, connection_id, repo_path, state, reason, host_hook_id, host_extra, secret_sealed, events, fails, created_at, verified_at, rekeyed_at, checked_at)
			VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT(base_id, connection_id, repo_path) DO UPDATE SET state = excluded.state, reason = excluded.reason, host_hook_id = excluded.host_hook_id,
			host_extra = excluded.host_extra, secret_sealed = `+keep+`, events = excluded.events, fails = excluded.fails, verified_at = excluded.verified_at,
			rekeyed_at = excluded.rekeyed_at, checked_at = excluded.checked_at`,
			q.Base(), h.ID, h.ConnectionID, h.Repository, h.State, h.Reason, h.HostHookID, h.HostExtra, sealed, h.Events, h.Fails, h.CreatedAt, h.VerifiedAt, h.RekeyedAt, h.CheckedAt)
		return err
	})
}

func (f *Forge) hooks(sc Scope, where string, args ...any) ([]HookRow, error) {
	var out []HookRow
	err := f.env.Do(sc, false, func(q *Q) error {
		rows, err := q.Query(`SELECT `+hookCols+` FROM outside_hooks WHERE base_id = ? `+where, append([]any{q.Base()}, args...)...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			h, err := scanHook(rows)
			if err != nil {
				return err
			}
			out = append(out, h)
		}
		return rows.Err()
	})
	return out, err
}

// HookOf returns the hook of a repository of a connection; false when there is none.
func (f *Forge) HookOf(sc Scope, connection, repo string) (HookRow, bool, error) {
	hs, err := f.hooks(sc, `AND connection_id = ? AND repo_path = ?`, connection, repo)
	if err != nil || len(hs) == 0 {
		return HookRow{}, false, err
	}
	return hs[0], true, nil
}

// HookByID returns a hook by its ID; false when there is none.
func (f *Forge) HookByID(sc Scope, id string) (HookRow, bool, error) {
	hs, err := f.hooks(sc, `AND id = ?`, id)
	if err != nil || len(hs) == 0 {
		return HookRow{}, false, err
	}
	return hs[0], true, nil
}

// HooksOfConnection lists the hooks of a connection, by repository.
func (f *Forge) HooksOfConnection(sc Scope, connection string) ([]HookRow, error) {
	return f.hooks(sc, `AND connection_id = ? ORDER BY repo_path`, connection)
}

// AllHooks lists every hook of the Organization, by connection and repository.
func (f *Forge) AllHooks(sc Scope) ([]HookRow, error) {
	var out []HookRow
	err := f.env.Do(sc, false, func(q *Q) error {
		return rowsScanPaged(q, hookCols, `outside_hooks WHERE base_id = ?`, []any{q.Base()}, []string{"connection_id", "repo_path", "id"}, func(r Row) error {
			h, err := scanHook(r)
			if err != nil {
				return err
			}
			out = append(out, h)
			return nil
		})
	})
	return out, err
}

// HookSecretsOf opens the secrets of a hook.
func (f *Forge) HookSecretsOf(ctx context.Context, sc Scope, seal HookSealer, id string) (HookSecrets, error) {
	var sealed string
	err := f.env.Do(sc, false, func(q *Q) error {
		return q.QueryRow(`SELECT secret_sealed FROM outside_hooks WHERE base_id = ? AND id = ?`, q.Base(), id).Scan(&sealed)
	})
	if isNoRows(err) {
		return HookSecrets{}, fmt.Errorf("no hook %s", id)
	}
	if err != nil || sealed == "" {
		return HookSecrets{}, err
	}
	b, err := sealerFor(seal, sc).open(ctx, id, sealed)
	if err != nil {
		return HookSecrets{}, err
	}
	return decodeSecrets(string(b)), nil
}

// MarkHookVerified records the first signed delivery of a hook (and the state it makes it), and returns whether this
// was the first.
func (f *Forge) MarkHookVerified(sc Scope, id string, at int64) (bool, error) {
	var first bool
	err := f.env.Do(sc, true, func(q *Q) error {
		res, err := q.Exec(`UPDATE outside_hooks SET verified_at = ?, state = 'active', reason = '', fails = 0 WHERE base_id = ? AND id = ? AND verified_at = 0`, at, q.Base(), id)
		if err != nil {
			return err
		}
		n, _ := res.RowsAffected()
		first = n > 0
		return nil
	})
	return first, err
}

// DeleteHook removes a hook's row.
func (f *Forge) DeleteHook(sc Scope, id string) error {
	return f.env.Do(sc, true, func(q *Q) error {
		_, err := q.Exec(`DELETE FROM outside_hooks WHERE base_id = ? AND id = ?`, q.Base(), id)
		return err
	})
}
