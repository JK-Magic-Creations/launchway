package store

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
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

// ErrLastAdmin is returned by a change that would leave the Base with no enabled built-in administrator, when the caller
// asked for one to be kept (KeepAnAdmin).
var ErrLastAdmin = errors.New("this would leave no administrator")

// Revoked is what ending a built-in account's standing took away, as it was when it went, for the audit trail. Nothing in
// it is a secret.
type Revoked struct {
	Tokens     []RevokedToken
	Keys       []RevokedKey
	Links      int64 // invite and reset links not yet used
	JoinTokens []RevokedJoin
	Runners    []string // runners the person enrolled, which stay (the names are for the administrator to review)
}

// RevokedToken is an API token that was deleted: its id (never its value), name, role cap, expiry and last use.
type RevokedToken struct {
	ID, Name, Role, LastUsedFrom string
	ExpiresAt, LastUsed          int64
}

// RevokedKey is an SSH key that was deleted.
type RevokedKey struct{ Fingerprint, Name string }

// RevokedJoin is a runner join token that could still enrol runners and was revoked.
type RevokedJoin struct {
	ID, Pool string
	Uses     int
}

// ChangeOpt adjusts a change to a built-in account.
type ChangeOpt func(*ChangeOpts)

type ChangeOpts struct {
	keepAdmin bool
	report    *Revoked
}

// KeepAnAdmin makes the change refuse, inside its own transaction, when it would leave no enabled administrator
// (ErrLastAdmin). The check is made after taking the administrators' rows, so two changes at once cannot both pass.
func KeepAnAdmin() ChangeOpt { return func(o *ChangeOpts) { o.keepAdmin = true } }

// Reporting stores in r what the change revoked.
func Reporting(r *Revoked) ChangeOpt { return func(o *ChangeOpts) { o.report = r } }

func optsOf(opts []ChangeOpt) ChangeOpts {
	var o ChangeOpts
	for _, f := range opts {
		f(&o)
	}
	return o
}

// lockAdmins takes the rows of the Base's administrators for the rest of the transaction (a write that changes nothing),
// so that a count made after it sees every earlier change and the next change waits for this one.
func lockAdmins(q *Q) error {
	_, err := q.Exec(`UPDATE local_accounts SET role = role WHERE base_id = ? AND role = 'admin'`, q.Base())
	return err
}

func (o ChangeOpts) checkAdmin(q *Q) error {
	if !o.keepAdmin {
		return nil
	}
	var n int
	if err := q.QueryRow(`SELECT count(*) FROM local_accounts WHERE base_id = ? AND role = 'admin' AND disabled = 0`, q.Base()).Scan(&n); err != nil {
		return err
	}
	if n == 0 {
		return ErrLastAdmin
	}
	return nil
}

// rowsOf runs a statement with RETURNING and scans each row with f.
func rowsOf(q *Q, query string, args []any, f func(scan func(...any) error) error) error {
	rows, err := q.Query(query, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		if err := f(rows.Scan); err != nil {
			return err
		}
	}
	return rows.Err()
}

// revokeCredentials deletes what acts as a person apart from their sessions, in the caller's transaction: their API
// tokens, SSH keys, unused invite and reset links and runner join tokens that can still enrol. It reports what went.
func revokeCredentials(q *Q, user string) (Revoked, error) {
	var out Revoked
	if err := rowsOf(q, `DELETE FROM api_tokens WHERE base_id = ? AND username = ? RETURNING id, name, role, expires_at, last_used, last_used_from`, []any{q.Base(), user},
		func(scan func(...any) error) error {
			var t RevokedToken
			if err := scan(&t.ID, &t.Name, &t.Role, &t.ExpiresAt, &t.LastUsed, &t.LastUsedFrom); err != nil {
				return err
			}
			out.Tokens = append(out.Tokens, t)
			return nil
		}); err != nil {
		return out, err
	}
	if err := rowsOf(q, `DELETE FROM ssh_keys WHERE base_id = ? AND kind = 'user' AND owner = ? RETURNING fingerprint, name`, []any{q.Base(), user},
		func(scan func(...any) error) error {
			var k RevokedKey
			if err := scan(&k.Fingerprint, &k.Name); err != nil {
				return err
			}
			out.Keys = append(out.Keys, k)
			return nil
		}); err != nil {
		return out, err
	}
	res, err := q.Exec(`DELETE FROM local_links WHERE base_id = ? AND username = ? AND used_at = 0`, q.Base(), user)
	if err != nil {
		return out, err
	}
	out.Links, _ = res.RowsAffected()
	now := time.Now().UnixMilli()
	if err := rowsOf(q, `UPDATE runner_join_tokens SET revoked_at = ?, revoked_by = ? WHERE base_id = ? AND created_by = ? AND revoked_at = 0 AND expires_at > ? AND uses < max_uses RETURNING id, pool, uses`,
		[]any{now, user, q.Base(), user, now}, func(scan func(...any) error) error {
			var j RevokedJoin
			if err := scan(&j.ID, &j.Pool, &j.Uses); err != nil {
				return err
			}
			out.JoinTokens = append(out.JoinTokens, j)
			return nil
		}); err != nil {
		return out, err
	}
	err = rowsOf(q, `SELECT name FROM runner_identities WHERE base_id = ? AND enrolled_by = ? AND revoked_at = 0`, []any{q.Base(), user},
		func(scan func(...any) error) error {
			var n string
			if err := scan(&n); err != nil {
				return err
			}
			out.Runners = append(out.Runners, n)
			return nil
		})
	return out, err
}
