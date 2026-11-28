package store

import (
	"errors"
	"fmt"
)

// The Runners' identities of an Organization (schema 20, base_id from schema 81): the join tokens a person makes, the
// identities a runner gets by using one, the short-lived access tokens it gets for a signed assertion, and the
// assertions that were used. A runner enrolled in one Organization is known only there: its access token, its key and
// its identity are rows of that Organization, so another Organization's address does not know them and an Organization
// cannot make a runner of another's. What an identity may do (the pool's work, the labels, the leases) is internal/engine;
// this file is storage, and every method takes the Scope of the Organization it is for.

// RunnerAuth is the store of the Runners' identities.
type RunnerAuth struct{ env *Env }

// NewRunnerAuth returns the store on the environment.
func NewRunnerAuth(env *Env) *RunnerAuth { return &RunnerAuth{env: env} }

// ErrJoinToken is what using a join token that is unknown, used up, expired or revoked gives, all alike.
var ErrJoinToken = errors.New("the join token cannot be used")

// ErrReplayed is what using an assertion a second time gives.
var ErrReplayed = errors.New("the assertion has been used before")

// JoinTokenRow is one join token; the secret is never stored, only its hash.
type JoinTokenRow struct {
	ID, Pool, Labels, Description string
	MaxUses, Uses                 int
	Ephemeral                     bool
	CreatedBy                     string
	CreatedAt, ExpiresAt          int64
	LastUsedAt                    int64
	RevokedBy                     string
	RevokedAt                     int64
}

// RunnerIdentityRow is one enrolled runner.
type RunnerIdentityRow struct {
	ID, Name, Pool, PublicKey  string
	KeyCreatedAt               int64
	JoinToken, EnrolledBy      string
	EnrolledAt                 int64
	Labels, Hostname, OS, Arch string
	Version, Executor          string
	Ephemeral                  bool
	LastSeen, RevokedAt        int64
	RevokedBy, RevokeReason    string
	RotateAsked                int64
}

const runnerIdentityCols = `id, name, pool, public_key, key_created_at, join_token, enrolled_by, enrolled_at, labels, hostname, os, arch,
	version, executor, ephemeral, last_seen, revoked_at, revoked_by, revoke_reason, rotate_asked`

func scanRunnerIdentity(sc interface{ Scan(...any) error }) (RunnerIdentityRow, error) {
	var r RunnerIdentityRow
	var eph int
	err := sc.Scan(&r.ID, &r.Name, &r.Pool, &r.PublicKey, &r.KeyCreatedAt, &r.JoinToken, &r.EnrolledBy, &r.EnrolledAt, &r.Labels, &r.Hostname, &r.OS,
		&r.Arch, &r.Version, &r.Executor, &eph, &r.LastSeen, &r.RevokedAt, &r.RevokedBy, &r.RevokeReason, &r.RotateAsked)
	r.Ephemeral = eph != 0
	return r, err
}

// CreateJoinToken stores a join token under the hash of its secret.
func (a *RunnerAuth) CreateJoinToken(sc Scope, hash string, t JoinTokenRow) error {
	return a.env.Do(sc, true, func(q *Q) error {
		_, err := q.Exec(`INSERT INTO runner_join_tokens(base_id, id, hash, pool, labels, description, max_uses, ephemeral, created_by, created_at, expires_at)
			VALUES(?,?,?,?,?,?,?,?,?,?,?)`, q.Base(), t.ID, hash, t.Pool, t.Labels, t.Description, t.MaxUses, b2i(t.Ephemeral), t.CreatedBy, t.CreatedAt, t.ExpiresAt)
		return err
	})
}

// JoinTokens lists the join tokens made since a time (Unix ms), newest first.
func (a *RunnerAuth) JoinTokens(sc Scope, since int64) ([]JoinTokenRow, error) {
	out := []JoinTokenRow{}
	err := a.env.Do(sc, false, func(q *Q) error {
		rows, err := q.Query(`SELECT id, pool, labels, description, max_uses, uses, ephemeral, created_by, created_at, expires_at, last_used_at, revoked_by, revoked_at
			FROM runner_join_tokens WHERE base_id = ? AND created_at >= ? ORDER BY created_at DESC LIMIT 500`, q.Base(), since)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var t JoinTokenRow
			var eph int
			if err := rows.Scan(&t.ID, &t.Pool, &t.Labels, &t.Description, &t.MaxUses, &t.Uses, &eph, &t.CreatedBy, &t.CreatedAt, &t.ExpiresAt, &t.LastUsedAt,
				&t.RevokedBy, &t.RevokedAt); err != nil {
				return err
			}
			t.Ephemeral = eph != 0
			out = append(out, t)
		}
		return rows.Err()
	})
	return out, err
}

// RevokeJoinToken stops a join token from enrolling more runners; ErrNotFound when there is no such token that is not
// revoked already.
func (a *RunnerAuth) RevokeJoinToken(sc Scope, id, actor string, at int64) error {
	return a.env.Do(sc, true, func(q *Q) error {
		return affectedOne(q.Exec(`UPDATE runner_join_tokens SET revoked_at = ?, revoked_by = ? WHERE base_id = ? AND id = ? AND revoked_at = 0`, at, actor, q.Base(), id))
	})
}

// Enrol uses up one use of the join token whose secret has this hash and, in the same transaction, stores the identity
// that mint makes of the token's row, so that a token is never used more often than it allows whichever servers the
// runners reach. ErrJoinToken when the token cannot be used; mint's error undoes the use.
func (a *RunnerAuth) Enrol(sc Scope, hash string, now int64, mint func(t JoinTokenRow) (RunnerIdentityRow, error)) (RunnerIdentityRow, error) {
	var out RunnerIdentityRow
	err := a.env.Do(sc, true, func(q *Q) error {
		var t JoinTokenRow
		var eph int
		err := q.QueryRow(`UPDATE runner_join_tokens SET uses = uses + 1, last_used_at = ?
			WHERE base_id = ? AND hash = ? AND revoked_at = 0 AND expires_at > ? AND uses < max_uses
			RETURNING id, pool, labels, ephemeral, created_by`, now, q.Base(), hash, now).Scan(&t.ID, &t.Pool, &t.Labels, &eph, &t.CreatedBy)
		if isNoRows(err) {
			return ErrJoinToken
		}
		if err != nil {
			return err
		}
		t.Ephemeral = eph != 0
		id, err := mint(t)
		if err != nil {
			return err
		}
		if _, err := q.Exec(`INSERT INTO runner_identities(base_id, id, name, pool, public_key, key_created_at, join_token, enrolled_by, enrolled_at,
			labels, hostname, os, arch, version, executor, ephemeral, last_seen) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			q.Base(), id.ID, id.Name, id.Pool, id.PublicKey, id.KeyCreatedAt, id.JoinToken, id.EnrolledBy, id.EnrolledAt, id.Labels, id.Hostname, id.OS,
			id.Arch, id.Version, id.Executor, b2i(id.Ephemeral), id.LastSeen); err != nil {
			return err
		}
		out = id
		return nil
	})
	return out, err
}

// Identity reads an enrolled runner, or ErrNotFound.
func (a *RunnerAuth) Identity(sc Scope, id string) (RunnerIdentityRow, error) {
	var out RunnerIdentityRow
	err := a.env.Do(sc, false, func(q *Q) error {
		r, err := scanRunnerIdentity(q.QueryRow(`SELECT `+runnerIdentityCols+` FROM runner_identities WHERE base_id = ? AND id = ?`, q.Base(), id))
		out = r
		return noRowsToNotFound(err)
	})
	return out, err
}

// Identities lists the Organization's enrolled runners, those revoked since a time (Unix ms) included, newest first.
func (a *RunnerAuth) Identities(sc Scope, revokedSince int64) ([]RunnerIdentityRow, error) {
	var out []RunnerIdentityRow
	err := a.env.Do(sc, false, func(q *Q) error {
		rows, err := q.Query(`SELECT `+runnerIdentityCols+` FROM runner_identities WHERE base_id = ? AND (revoked_at = 0 OR revoked_at >= ?) ORDER BY enrolled_at DESC`,
			q.Base(), revokedSince)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			r, err := scanRunnerIdentity(rows)
			if err != nil {
				return err
			}
			out = append(out, r)
		}
		return rows.Err()
	})
	return out, err
}

// IsEnrolled says whether the runner ID belongs to an enrolled runner of the Organization.
func (a *RunnerAuth) IsEnrolled(sc Scope, id string) (bool, error) {
	var n int
	err := a.env.Do(sc, false, func(q *Q) error {
		return q.QueryRow(`SELECT COUNT(*) FROM runner_identities WHERE base_id = ? AND id = ?`, q.Base(), id).Scan(&n)
	})
	return n > 0, err
}

// RevokedAt is when an identity was revoked (0: it is not), or ErrNotFound.
func (a *RunnerAuth) RevokedAt(sc Scope, id string) (int64, error) {
	var at int64
	err := a.env.Do(sc, false, func(q *Q) error {
		return noRowsToNotFound(q.QueryRow(`SELECT revoked_at FROM runner_identities WHERE base_id = ? AND id = ?`, q.Base(), id).Scan(&at))
	})
	return at, err
}

// useAssertion records that an assertion was used; a second use is ErrReplayed.
func useAssertion(q *Q, id string, until int64) error {
	res, err := q.Exec(`INSERT INTO runner_assertions(base_id, id, expires_at) VALUES(?,?,?) ON CONFLICT(base_id, id) DO NOTHING`, q.Base(), id, until)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrReplayed
	}
	return nil
}

// IssueAccessToken uses an assertion (once), stores the access token under its hash for the runner and notes that the
// runner was seen, in one transaction.
func (a *RunnerAuth) IssueAccessToken(sc Scope, assertionID string, assertionUntil int64, tokenHash, runner string, tokenExpires, now int64) error {
	return a.env.Do(sc, true, func(q *Q) error {
		if err := useAssertion(q, assertionID, assertionUntil); err != nil {
			return err
		}
		if _, err := q.Exec(`INSERT INTO runner_access_tokens(base_id, hash, runner, expires_at) VALUES(?,?,?,?)`, q.Base(), tokenHash, runner, tokenExpires); err != nil {
			return err
		}
		_, err := q.Exec(`UPDATE runner_identities SET last_seen = ? WHERE base_id = ? AND id = ?`, now, q.Base(), runner)
		return err
	})
}

// RotateKey moves a runner to a new key, from the key that was checked only (two rotations at once cannot both win), uses
// the assertion and ends the runner's access tokens. ErrConflict when the key changed meanwhile or the runner was revoked.
func (a *RunnerAuth) RotateKey(sc Scope, assertionID string, assertionUntil int64, runner, oldKey, newKey string, now int64) error {
	return a.env.Do(sc, true, func(q *Q) error {
		if err := useAssertion(q, assertionID, assertionUntil); err != nil {
			return err
		}
		res, err := q.Exec(`UPDATE runner_identities SET public_key = ?, key_created_at = ?, rotate_asked = 0, last_seen = ?
			WHERE base_id = ? AND id = ? AND public_key = ? AND revoked_at = 0`, newKey, now, now, q.Base(), runner, oldKey)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrConflict
		}
		_, err = q.Exec(`DELETE FROM runner_access_tokens WHERE base_id = ? AND runner = ?`, q.Base(), runner)
		return err
	})
}

// AskRotation asks a runner to move to a new key and ends its access tokens; ErrNotFound when there is no such runner
// that is not revoked.
func (a *RunnerAuth) AskRotation(sc Scope, runner string, at int64) error {
	return a.env.Do(sc, true, func(q *Q) error {
		if err := affectedOne(q.Exec(`UPDATE runner_identities SET rotate_asked = ? WHERE base_id = ? AND id = ? AND revoked_at = 0`, at, q.Base(), runner)); err != nil {
			return err
		}
		_, err := q.Exec(`DELETE FROM runner_access_tokens WHERE base_id = ? AND runner = ?`, q.Base(), runner)
		return err
	})
}

// RevokeIdentity revokes an identity and ends its access tokens; ErrNotFound when there is no such runner that is not
// revoked already.
func (a *RunnerAuth) RevokeIdentity(sc Scope, runner, actor, reason string, at int64) error {
	return a.env.Do(sc, true, func(q *Q) error {
		if err := affectedOne(q.Exec(`UPDATE runner_identities SET revoked_at = ?, revoked_by = ?, revoke_reason = ? WHERE base_id = ? AND id = ? AND revoked_at = 0`,
			at, actor, reason, q.Base(), runner)); err != nil {
			return err
		}
		_, err := q.Exec(`DELETE FROM runner_access_tokens WHERE base_id = ? AND runner = ?`, q.Base(), runner)
		return err
	})
}

// RunnerOfAccessToken is the runner an access token (by hash) belongs to, while it has not expired; ErrNotFound for one
// that is unknown here, expired, or another Organization's.
func (a *RunnerAuth) RunnerOfAccessToken(sc Scope, hash string, now int64) (string, error) {
	var runner string
	err := a.env.Do(sc, false, func(q *Q) error {
		return noRowsToNotFound(q.QueryRow(`SELECT runner FROM runner_access_tokens WHERE base_id = ? AND hash = ? AND expires_at > ?`, q.Base(), hash, now).Scan(&runner))
	})
	return runner, err
}

// Prune forgets the Organization's assertion IDs and access tokens that can no longer be used.
func (a *RunnerAuth) Prune(sc Scope, now int64) error {
	return a.env.Do(sc, true, func(q *Q) error {
		if _, err := q.Exec(`DELETE FROM runner_assertions WHERE base_id = ? AND expires_at < ?`, q.Base(), now); err != nil {
			return fmt.Errorf("forgetting old runner assertions: %w", err)
		}
		if _, err := q.Exec(`DELETE FROM runner_access_tokens WHERE base_id = ? AND expires_at < ?`, q.Base(), now); err != nil {
			return fmt.Errorf("forgetting expired runner access tokens: %w", err)
		}
		return nil
	})
}
