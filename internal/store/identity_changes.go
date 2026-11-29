package store

import (
	"database/sql"
	"encoding/json"
	"errors"
)

// Changes to a built-in account that end or alter what its credentials may do.

// RevokeTokenFrom deletes one of a person's tokens that was made with the given source (SourceLocal or SourceProvider), so
// that a person of the provider never reaches a built-in account's tokens of the same name. Anything else is not found.
func (i *Identity) RevokeTokenFrom(sc Scope, user, source, id string) (*APIToken, error) {
	t := &APIToken{}
	err := i.env.Do(sc, true, func(q *Q) error {
		return q.QueryRow(`DELETE FROM api_tokens WHERE base_id = ? AND id = ? AND username = ? AND source = ?
			RETURNING id, name, username, created_at, expires_at, last_used`, q.Base(), id, user, source).
			Scan(&t.ID, &t.Name, &t.User, &t.CreatedAt, &t.ExpiresAt, &t.LastUsed)
	})
	if errors.Is(err, sql.ErrNoRows) {
		return nil, notFound("token " + id)
	}
	return t, err
}

// SetRole changes the role of an account, in the account and in the
// membership.
func (i *Identity) SetRole(sc Scope, name, role string, opts ...ChangeOpt) error {
	o := optsOf(opts)
	return i.env.Do(sc, true, func(q *Q) error {
		if err := lockAdmins(q); err != nil {
			return err
		}
		before, err := o.admins(q)
		if err != nil {
			return err
		}
		res, err := q.Exec(`UPDATE local_accounts SET role = ? WHERE base_id = ? AND username = ?`, role, q.Base(), name)
		if err != nil {
			return err
		}
		if err := affected(res, name); err != nil {
			return err
		}
		if _, err = q.Exec(`UPDATE memberships SET role = ? WHERE base_id = ? AND handle = ?`, role, q.Base(), name); err != nil {
			return err
		}
		// What the person last signed in with says the same as the account now (every credential asks the account).
		g, _ := json.Marshal([]string{localGroupPrefix + role})
		if _, err = q.Exec(`UPDATE users SET group_list = ? WHERE base_id = ? AND username = ? AND group_list LIKE '%launchway:local:%'`, string(g), q.Base(), name); err != nil {
			return err
		}
		return o.checkAdmin(q, before)
	})
}

// SetDisabled turns an account off or on. Turning it off ends its sessions and deletes its API tokens, SSH keys, unused
// invite and reset links and runner join tokens (Reporting says what went): they
// are not suspended, because nothing here could tell later which were suspended by this and which by their owner, and
// an account that comes back must not bring back credentials someone may have forgotten. The account's role and its
// membership are untouched. Turning it on revives nothing.
func (i *Identity) SetDisabled(sc Scope, name string, disabled bool, opts ...ChangeOpt) error {
	state := "active"
	if disabled {
		state = "disabled"
	}
	o := optsOf(opts)
	return i.env.Do(sc, true, func(q *Q) error {
		if err := lockAdmins(q); err != nil {
			return err
		}
		before, err := o.admins(q)
		if err != nil {
			return err
		}
		res, err := q.Exec(`UPDATE local_accounts SET disabled = ? WHERE base_id = ? AND username = ?`, b2i(disabled), q.Base(), name)
		if err != nil {
			return err
		}
		if err := affected(res, name); err != nil {
			return err
		}
		if _, err := q.Exec(`UPDATE memberships SET state = ? WHERE base_id = ? AND handle = ?`, state, q.Base(), name); err != nil {
			return err
		}
		if disabled {
			if _, err = q.Exec(`DELETE FROM sessions WHERE base_id = ? AND username = ?`, q.Base(), name); err != nil {
				return err
			}
			r, err := revokeCredentials(q, name, o.at())
			if err != nil {
				return err
			}
			if o.report != nil {
				*o.report = r
			}
		}
		return o.checkAdmin(q, before)
	})
}

// DeleteLocalAccount removes an account, its recovery codes, its links, its
// sessions, its API tokens and SSH keys, and its place in the Base.
func (i *Identity) DeleteLocalAccount(sc Scope, name string, opts ...ChangeOpt) error {
	o := optsOf(opts)
	return i.env.Do(sc, true, func(q *Q) error {
		if err := lockAdmins(q); err != nil {
			return err
		}
		before, err := o.admins(q)
		if err != nil {
			return err
		}
		res, err := q.Exec(`DELETE FROM local_accounts WHERE base_id = ? AND username = ?`, q.Base(), name)
		if err != nil {
			return err
		}
		if err := affected(res, name); err != nil {
			return err
		}
		for _, stmt := range []string{
			`DELETE FROM local_recovery_codes WHERE base_id = ? AND username = ?`,
			`DELETE FROM local_links WHERE base_id = ? AND username = ?`,
			`DELETE FROM sessions WHERE base_id = ? AND username = ?`,
			`DELETE FROM users WHERE base_id = ? AND username = ?`, // the groups of its last sign-in
		} {
			if _, err := q.Exec(stmt, q.Base(), name); err != nil {
				return err
			}
		}
		r, err := revokeCredentials(q, name, o.at())
		if err != nil {
			return err
		}
		if o.report != nil {
			*o.report = r
		}
		if err := removeMember(q, name); err != nil {
			return err
		}
		return o.checkAdmin(q, before)
	})
}
