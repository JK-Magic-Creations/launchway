package store

import "context"

// The webhooks of a repository or of an owner, and their log of deliveries, Organization tables from schema 87. What a
// hook is, how it is signed and sent is internal/forge/webhooks (which also seals the secret and the address, bound to
// the Organization); this file is storage. A hook ID that belongs to another Organization is ErrNotFound, as one that
// never existed is, and a delivery is reachable only through the Organization's own rows.

// RepoHookRow is one row of repo_webhooks; URL and SecretSealed are stored sealed.
type RepoHookRow struct {
	ID, RepoID, Owner, Name, URL, Events, SecretSealed string
	Active                                             bool
	Failures                                           int
	DisabledReason, CreatedBy                          string
	DisabledAt, CreatedAt                              int64
}

const repoHookCols = `id, repo_id, owner, name, url, events, secret_sealed, active, failures, disabled_reason, disabled_at, created_at, created_by`

func scanRepoHookRow(sc interface{ Scan(...any) error }) (RepoHookRow, error) {
	var h RepoHookRow
	var active int
	err := sc.Scan(&h.ID, &h.RepoID, &h.Owner, &h.Name, &h.URL, &h.Events, &h.SecretSealed, &active, &h.Failures, &h.DisabledReason, &h.DisabledAt, &h.CreatedAt, &h.CreatedBy)
	h.Active = active != 0
	return h, err
}

// RepoHookSealer seals a hook's secret and address bound to an Organization (internal/sealing's HookBox does); org is
// BindingOrg of the Scope. Enabled says whether new values can be sealed (the server has a root key): the address is
// then sealed, and without one it is kept as given, so that having no root key does not stop a hook being added.
type RepoHookSealer interface {
	SealIn(ctx context.Context, org, row string, plain []byte) (string, error)
	SealURLIn(ctx context.Context, org, row string, plain []byte) (string, error)
	Enabled() bool
}

// hookSeal is a sealer bound to one Organization.
type hookSeal struct {
	s   RepoHookSealer
	org string
}

func (h hookSeal) Seal(ctx context.Context, row string, plain []byte) (string, error) {
	return h.s.SealIn(ctx, h.org, row, plain)
}

func (h hookSeal) SealURL(ctx context.Context, row, url string) (string, error) {
	if !h.s.Enabled() {
		return url, nil
	}
	return h.s.SealURLIn(ctx, h.org, row, []byte(url))
}

// sealSecret seals a hook's secret (empty stays empty), then clears the copy of it.
func (h hookSeal) sealSecret(ctx context.Context, row, secret string) (string, error) {
	if secret == "" {
		return "", nil
	}
	b := []byte(secret)
	defer func() {
		for i := range b {
			b[i] = 0
		}
	}()
	return h.Seal(ctx, row, b)
}

// AddHook stores a hook. h.URL is the address as given and secret the plain secret (empty for none); both are sealed
// here, bound to the Organization. The row's SecretSealed reports whether there is one.
func (f *Forge) AddHook(ctx context.Context, sc Scope, seal RepoHookSealer, h RepoHookRow, secret string) (RepoHookRow, error) {
	hs := hookSeal{seal, BindingOrg(sc)}
	url, err := hs.SealURL(ctx, h.ID, h.URL)
	if err != nil {
		return h, err
	}
	sealed, err := hs.sealSecret(ctx, h.ID, secret)
	if err != nil {
		return h, err
	}
	h.SecretSealed = sealed
	err = f.env.Do(sc, true, func(q *Q) error {
		if h.RepoID != "" {
			if err := q.hasRepo(h.RepoID); err != nil {
				return err
			}
		}
		_, err := q.Exec(`INSERT INTO repo_webhooks(base_id, `+repoHookCols+`) VALUES(?,?,?,?,?,?,?,?,?,0,'',0,?,?)`,
			q.Base(), h.ID, h.RepoID, h.Owner, h.Name, url, h.Events, sealed, b2i(h.Active), h.CreatedAt, h.CreatedBy)
		return err
	})
	return h, err
}

// Hook returns a hook by ID, or ErrNotFound.
func (f *Forge) Hook(sc Scope, id string) (RepoHookRow, error) {
	var out RepoHookRow
	err := f.env.Do(sc, false, func(q *Q) error {
		h, err := scanRepoHookRow(q.QueryRow(`SELECT `+repoHookCols+` FROM repo_webhooks WHERE base_id = ? AND id = ?`, q.Base(), id))
		out = h
		return noRowsToNotFound(err)
	})
	return out, err
}

func (f *Forge) hooksWhere(sc Scope, where string, args ...any) ([]RepoHookRow, error) {
	var out []RepoHookRow
	err := f.env.Do(sc, false, func(q *Q) error {
		rows, err := q.Query(`SELECT `+repoHookCols+` FROM repo_webhooks WHERE base_id = ? AND `+where+` ORDER BY created_at, id`, append([]any{q.Base()}, args...)...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			h, err := scanRepoHookRow(rows)
			if err != nil {
				return err
			}
			out = append(out, h)
		}
		return rows.Err()
	})
	return out, err
}

// HooksOfRepository lists a repository's own hooks.
func (f *Forge) HooksOfRepository(sc Scope, repoID string) ([]RepoHookRow, error) {
	return f.hooksWhere(sc, `repo_id = ?`, repoID)
}

// HooksOfOwner lists the hooks that cover an owner's repositories.
func (f *Forge) HooksOfOwner(sc Scope, owner string) ([]RepoHookRow, error) {
	return f.hooksWhere(sc, `repo_id = '' AND owner = ?`, owner)
}

// ActiveHooksFor lists the active hooks an event on a repository of an owner reaches: its own and the owner's.
func (f *Forge) ActiveHooksFor(sc Scope, repoID, owner string) ([]RepoHookRow, error) {
	return f.hooksWhere(sc, `active = 1 AND (repo_id = ? OR (repo_id = '' AND owner = ?))`, repoID, owner)
}

// SaveHook writes a hook's settings (h.URL is the address as given, sealed here), and a new secret first when newSecret
// is not nil (an empty one removes the secret).
func (f *Forge) SaveHook(ctx context.Context, sc Scope, seal RepoHookSealer, h RepoHookRow, newSecret *string) error {
	hs := hookSeal{seal, BindingOrg(sc)}
	url, err := hs.SealURL(ctx, h.ID, h.URL)
	if err != nil {
		return err
	}
	var sealed string
	if newSecret != nil {
		if sealed, err = hs.sealSecret(ctx, h.ID, *newSecret); err != nil {
			return err
		}
	}
	return f.env.Do(sc, true, func(q *Q) error {
		if newSecret != nil {
			if err := affectedOne(q.Exec(`UPDATE repo_webhooks SET secret_sealed = ? WHERE base_id = ? AND id = ?`, sealed, q.Base(), h.ID)); err != nil {
				return err
			}
		}
		return affectedOne(q.Exec(`UPDATE repo_webhooks SET name = ?, url = ?, events = ?, active = ?, failures = ?, disabled_reason = ?, disabled_at = ? WHERE base_id = ? AND id = ?`,
			h.Name, url, h.Events, b2i(h.Active), h.Failures, h.DisabledReason, h.DisabledAt, q.Base(), h.ID))
	})
}

// DeleteRepoHook removes a hook and its log; ErrNotFound when the Organization has no such hook.
func (f *Forge) DeleteRepoHook(sc Scope, id string) error {
	return f.env.Do(sc, true, func(q *Q) error {
		if err := affectedOne(q.Exec(`DELETE FROM repo_webhooks WHERE base_id = ? AND id = ?`, q.Base(), id)); err != nil {
			return err
		}
		_, err := q.Exec(`DELETE FROM repo_hook_deliveries WHERE base_id = ? AND hook_id = ?`, q.Base(), id)
		return err
	})
}

// HookFailures adds delta to a hook's failure count (or zeroes it when reset) and returns the count.
func (f *Forge) HookFailures(sc Scope, id string, delta int, reset bool) (int, error) {
	var n int
	err := f.env.Do(sc, true, func(q *Q) error {
		if reset {
			_, err := q.Exec(`UPDATE repo_webhooks SET failures = 0 WHERE base_id = ? AND id = ?`, q.Base(), id)
			return err
		}
		if _, err := q.Exec(`UPDATE repo_webhooks SET failures = failures + ? WHERE base_id = ? AND id = ?`, delta, q.Base(), id); err != nil {
			return err
		}
		return noRowsToNotFound(q.QueryRow(`SELECT failures FROM repo_webhooks WHERE base_id = ? AND id = ?`, q.Base(), id).Scan(&n))
	})
	return n, err
}

// DeliveryRow is one row of repo_hook_deliveries.
type DeliveryRow struct {
	ID, HookID, Event, Payload, State, Error, Response, RedeliveryOf string
	CreatedAt, NextAttempt, DurationMS                               int64
	Test                                                             bool
	Attempts, Status                                                 int
}

const deliveryRowCols = `id, hook_id, event, payload, created_at, test, state, attempts, next_attempt_at, status, duration_ms, error, response, redelivery_of`

func scanDeliveryRow(sc interface{ Scan(...any) error }) (DeliveryRow, error) {
	var d DeliveryRow
	var test int
	err := sc.Scan(&d.ID, &d.HookID, &d.Event, &d.Payload, &d.CreatedAt, &test, &d.State, &d.Attempts, &d.NextAttempt, &d.Status, &d.DurationMS, &d.Error, &d.Response, &d.RedeliveryOf)
	d.Test = test != 0
	return d, err
}

// AddDelivery queues a delivery.
func (f *Forge) AddDelivery(sc Scope, d DeliveryRow) error {
	return f.env.Do(sc, true, func(q *Q) error {
		_, err := q.Exec(`INSERT INTO repo_hook_deliveries(base_id, `+deliveryRowCols+`, claimed_until) VALUES(?,?,?,?,?,?,?,?,0,?,0,0,'','',?,0)`,
			q.Base(), d.ID, d.HookID, d.Event, d.Payload, d.CreatedAt, b2i(d.Test), d.State, d.NextAttempt, d.RedeliveryOf)
		return err
	})
}

// Delivery returns one delivery, or ErrNotFound.
func (f *Forge) Delivery(sc Scope, id string) (DeliveryRow, error) {
	var out DeliveryRow
	err := f.env.Do(sc, false, func(q *Q) error {
		d, err := scanDeliveryRow(q.QueryRow(`SELECT `+deliveryRowCols+` FROM repo_hook_deliveries WHERE base_id = ? AND id = ?`, q.Base(), id))
		out = d
		return noRowsToNotFound(err)
	})
	return out, err
}

// DeliveriesOf returns the newest deliveries of a hook.
func (f *Forge) DeliveriesOf(sc Scope, hookID string, limit int) ([]DeliveryRow, error) {
	var out []DeliveryRow
	err := f.env.Do(sc, false, func(q *Q) error {
		rows, err := q.Query(`SELECT `+deliveryRowCols+` FROM repo_hook_deliveries WHERE base_id = ? AND hook_id = ? ORDER BY created_at DESC, id DESC LIMIT ?`, q.Base(), hookID, limit)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			d, err := scanDeliveryRow(rows)
			if err != nil {
				return err
			}
			out = append(out, d)
		}
		return rows.Err()
	})
	return out, err
}

// DueDeliveries returns the IDs of the Organization's deliveries in state pending that are waiting for an attempt.
func (f *Forge) DueDeliveries(sc Scope, pending string, now int64, limit int) ([]string, error) {
	var out []string
	err := f.env.Do(sc, false, func(q *Q) error {
		rows, err := q.Query(`SELECT id FROM repo_hook_deliveries WHERE base_id = ? AND state = ? AND next_attempt_at <= ? AND claimed_until < ? ORDER BY next_attempt_at LIMIT ?`,
			q.Base(), pending, now, now, limit)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				return err
			}
			out = append(out, id)
		}
		return rows.Err()
	})
	return out, err
}

// ClaimDelivery takes a pending delivery until the given time; only one server wins.
func (f *Forge) ClaimDelivery(sc Scope, id, pending string, until, now int64) (bool, error) {
	var won bool
	err := f.env.Do(sc, true, func(q *Q) error {
		res, err := q.Exec(`UPDATE repo_hook_deliveries SET claimed_until = ? WHERE base_id = ? AND id = ? AND state = ? AND claimed_until < ?`, until, q.Base(), id, pending, now)
		if err != nil {
			return err
		}
		n, _ := res.RowsAffected()
		won = n == 1
		return nil
	})
	return won, err
}

// RecordDeliveryAttempt writes the outcome of an attempt and releases the claim.
func (f *Forge) RecordDeliveryAttempt(sc Scope, d DeliveryRow) error {
	return f.env.Do(sc, true, func(q *Q) error {
		_, err := q.Exec(`UPDATE repo_hook_deliveries SET state = ?, attempts = ?, next_attempt_at = ?, claimed_until = 0, status = ?, duration_ms = ?, error = ?, response = ? WHERE base_id = ? AND id = ?`,
			d.State, d.Attempts, d.NextAttempt, d.Status, d.DurationMS, d.Error, d.Response, q.Base(), d.ID)
		return err
	})
}

// PruneRepoDeliveries keeps the newest keep deliveries of a hook and every pending one.
func (f *Forge) PruneRepoDeliveries(sc Scope, hookID, pending string, keep int) error {
	return f.env.Do(sc, true, func(q *Q) error {
		_, err := q.Exec(`DELETE FROM repo_hook_deliveries WHERE base_id = ? AND hook_id = ? AND state <> ? AND id NOT IN
		(SELECT id FROM (SELECT id FROM repo_hook_deliveries WHERE base_id = ? AND hook_id = ? ORDER BY created_at DESC, id DESC LIMIT ?) keep_)`,
			q.Base(), hookID, pending, q.Base(), hookID, keep)
		return err
	})
}
