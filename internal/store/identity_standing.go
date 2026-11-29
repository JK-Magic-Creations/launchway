package store

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

// Who a credential acts as, and whether that person still may: the standing of a person in a Base now, as against what
// they were when a session, token or key was made.

// ErrAccountOff is returned for a person whose account is switched off (disabled or suspended) in the Base: nothing
// that acts as them works, whatever credential it holds.
var ErrAccountOff = errors.New("the account is switched off")

// ErrNameTaken is returned when a name would belong to a built-in account and to a person signed in through the
// identity provider at once: the provider's person is refused (or the account not made), so that nobody can take an
// account's role by choosing its name.
var ErrNameTaken = fmt.Errorf("%w: that name belongs to a built-in account and to a person of the identity provider", ErrConflict)

func hasLocalGroup(groups []string) bool {
	for _, g := range groups {
		if strings.HasPrefix(g, localGroupPrefix) {
			return true
		}
	}
	return false
}

// checkSignInName refuses a sign-in that says it is a built-in account's but has no account, and a provider's sign-in
// for a name that a built-in account has.
func checkSignInName(q *Q, user string, groups []string) error {
	var n int
	if err := q.QueryRow(`SELECT count(*) FROM local_accounts WHERE base_id = ? AND username = ?`, q.Base(), user).Scan(&n); err != nil {
		return err
	}
	if hasLocalGroup(groups) != (n > 0) {
		return ErrNameTaken
	}
	return nil
}

// checkAccountName refuses a built-in account for a name a provider's person already has.
func checkAccountName(q *Q, name string) error {
	var g sql.NullString
	err := q.QueryRow(`SELECT group_list FROM users WHERE base_id = ? AND username = ?`, q.Base(), name).Scan(&g)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if !hasLocalGroup(decodeGroups(g)) {
		return ErrNameTaken
	}
	return nil
}

// localGroupPrefix starts the names of the groups that carry a built-in account's role (auth.LocalGroupPrefix; a test
// keeps the two equal). Only the account itself gives them: a person without an account never has one.
const localGroupPrefix = "launchway:local:"

// liveGroups is the groups a person has now (provider: see LiveGroups), which every credential of theirs acts with, whatever it recorded when it
// was made. For a built-in account they are its current role's group; for anyone else the groups stored at their
// latest sign-in (with the built-in ones removed). A switched-off account or membership has none: ErrAccountOff.
// A name with no account and no membership (a service account, an agent) is passed through; its own record decides.
func liveGroups(q *Q, user string, stored []string, provider bool) ([]string, error) {
	var role string
	var disabled int
	err := q.QueryRow(`SELECT role, disabled FROM local_accounts WHERE base_id = ? AND username = ?`, q.Base(), user).Scan(&role, &disabled)
	local := err == nil
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	if local && disabled != 0 {
		return nil, ErrAccountOff
	}
	var state string
	switch err := q.QueryRow(`SELECT state FROM memberships WHERE base_id = ? AND handle = ?`, q.Base(), user).Scan(&state); {
	case err == nil:
		if state == "disabled" || state == "suspended" {
			return nil, ErrAccountOff
		}
	case !errors.Is(err, sql.ErrNoRows):
		return nil, err
	}
	if local && !provider {
		// The role is the account's own only while the name's latest sign-in is the account's: a row that a provider's
		// sign-in wrote (a clash from before such sign-ins were refused) is not the account, and has no built-in role.
		var g sql.NullString
		err := q.QueryRow(`SELECT group_list FROM users WHERE base_id = ? AND username = ?`, q.Base(), user).Scan(&g)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
		if err != nil || hasLocalGroup(decodeGroups(g)) {
			return []string{localGroupPrefix + role}, nil
		}
	}
	out := make([]string, 0, len(stored))
	for _, g := range stored {
		if !strings.HasPrefix(g, localGroupPrefix) {
			out = append(out, g)
		}
	}
	return out, nil
}

// LiveGroups is the groups a person acts with now: see liveGroups. With stored nil they are read from the person's
// latest sign-in (none if there never was one). With provider the person is one an identity provider vouched for (an
// access token): a built-in account of the same name is not them, so its role is not theirs, but its being switched off
// still refuses the name.
func (i *Identity) LiveGroups(sc Scope, user string, stored []string, provider bool) ([]string, error) {
	var out []string
	err := i.env.Do(sc, false, func(q *Q) error {
		if stored == nil {
			var g sql.NullString
			if err := q.QueryRow(`SELECT group_list FROM users WHERE base_id = ? AND username = ?`, q.Base(), user).Scan(&g); err != nil && !errors.Is(err, sql.ErrNoRows) {
				return err
			}
			stored = decodeGroups(g)
		}
		var err error
		out, err = liveGroups(q, user, stored, provider)
		return err
	})
	return out, err
}

// revokeCredentials deletes what acts as a person apart from their sessions: their API tokens and their SSH keys. The
// names of what went are returned for the audit trail.
func revokeCredentials(q *Q, user string) (tokens, keys []string, err error) {
	collect := func(query string) ([]string, error) {
		rows, err := q.Query(query, q.Base(), user)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		var names []string
		for rows.Next() {
			var n string
			if err := rows.Scan(&n); err != nil {
				return nil, err
			}
			names = append(names, n)
		}
		return names, rows.Err()
	}
	if tokens, err = collect(`DELETE FROM api_tokens WHERE base_id = ? AND username = ? RETURNING name`); err != nil {
		return nil, nil, err
	}
	keys, err = collect(`DELETE FROM ssh_keys WHERE base_id = ? AND kind = 'user' AND owner = ? RETURNING name`)
	return tokens, keys, err
}
