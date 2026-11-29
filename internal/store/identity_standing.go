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

// How a credential was made: by a built-in account's own sign-in (SourceLocal) or through the identity provider
// (SourceProvider). It is written when the credential is made and never changed; only a credential made by a built-in
// sign-in can carry a built-in role. "" is a credential not yet sorted (made by a build that did not record it): it is
// not built-in for good: the migration that added the column sorted what existed, once, and what an older server writes is left as it is.
const (
	SourceLocal    = "local"
	SourceProvider = "provider"
)

// ErrReservedName is returned for a person of the identity provider whose name starts like a service account's or an
// agent's, which are made by Launchway and never by a sign-in.
var ErrReservedName = errors.New("that name is reserved for service accounts and agents")

// hasLocalGroup says whether a group list holds a built-in role group, exactly (never as part of a longer name).
func hasLocalGroup(groups []string) bool {
	for _, g := range groups {
		if g == localGroupPrefix+"admin" || g == localGroupPrefix+"operator" || g == localGroupPrefix+"viewer" {
			return true
		}
	}
	return false
}

// IsRefused says whether err is a refusal of a credential for who it says it is: the account is off, or the name is a
// built-in account's and the credential is not.
func IsRefused(err error) bool { return errors.Is(err, ErrAccountOff) || errors.Is(err, ErrNameTaken) }

// checkProviderName is the one rule for a person the identity provider vouches for (a sign-in, a provider access
// token): the name must not be a service account's or an agent's, and must not be a built-in account's in this Base.
func checkProviderName(q *Q, user string) error {
	if strings.HasPrefix(user, "service:") || strings.HasPrefix(user, "agent:") {
		return ErrReservedName
	}
	var n int
	if err := q.QueryRow(`SELECT count(*) FROM local_accounts WHERE base_id = ? AND username = ?`, q.Base(), user).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return ErrNameTaken
	}
	return nil
}

// CheckProviderPerson applies checkProviderName for a caller with no sign-in to make (a provider access token).
func (i *Identity) CheckProviderPerson(sc Scope, user string) error {
	return i.env.Do(sc, false, func(q *Q) error { return checkProviderName(q, user) })
}

// checkSignIn refuses a sign-in that says it is a built-in account's but has no account, and a provider's sign-in for
// a name the rule above refuses. It returns the source of the session that follows.
func checkSignIn(q *Q, user string, groups []string) (string, error) {
	if hasLocalGroup(groups) {
		var n int
		if err := q.QueryRow(`SELECT count(*) FROM local_accounts WHERE base_id = ? AND username = ?`, q.Base(), user).Scan(&n); err != nil {
			return "", err
		}
		if n == 0 {
			return "", ErrNameTaken
		}
		return SourceLocal, nil
	}
	return SourceProvider, checkProviderName(q, user)
}

// checkAccountName refuses a built-in account for a name that anything of a provider's person already holds: a session,
// an API token, an SSH key or a place in the Base (an account made for it, or a membership), so that nothing made by
// someone else under the name becomes the account's.
func checkAccountName(q *Q, name string) error {
	for _, stmt := range []string{
		`SELECT count(*) FROM sessions WHERE base_id = ? AND username = ?`,
		`SELECT count(*) FROM api_tokens WHERE base_id = ? AND username = ?`,
		`SELECT count(*) FROM ssh_keys WHERE base_id = ? AND kind = 'user' AND owner = ?`,
		`SELECT count(*) FROM memberships WHERE base_id = ? AND handle = ?`,
		`SELECT count(*) FROM users WHERE base_id = ? AND username = ?`,
	} {
		var n int
		if err := q.QueryRow(stmt, q.Base(), name).Scan(&n); err != nil {
			return err
		}
		if n > 0 {
			return ErrNameTaken
		}
	}
	return nil
}

// localGroupPrefix starts the names of the groups that carry a built-in account's role (auth.LocalGroupPrefix; a test
// keeps the two equal). Only the account itself gives them.
const localGroupPrefix = "launchway:local:"

// liveGroups is the groups a credential acts with now, whatever the person had when it was made. A built-in account's
// role comes only to a credential made by that account's own sign-in (source local), and is its current role. A
// credential of the provider's (any other source) for a name a built-in account holds is refused, as is a built-in
// credential whose account is gone. For anyone else the groups of the latest sign-in are used, with built-in ones
// removed. A switched-off account or membership is ErrAccountOff. A name with no account and no membership (a service
// account) is passed through; its own record decides.
func liveGroups(q *Q, user string, stored []string, source string) ([]string, error) {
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
	if err := memberOn(q, user); err != nil {
		return nil, err
	}
	switch {
	case local && source == SourceLocal:
		return []string{localGroupPrefix + role}, nil
	case local:
		return nil, ErrNameTaken
	case source == SourceLocal:
		return nil, ErrAccountOff // made by an account that is gone
	}
	return StripReserved(stored), nil
}

// memberOn is ErrAccountOff for a membership that is switched off.
func memberOn(q *Q, user string) error {
	var state string
	switch err := q.QueryRow(`SELECT state FROM memberships WHERE base_id = ? AND handle = ?`, q.Base(), user).Scan(&state); {
	case err == nil:
		if state == "disabled" || state == "suspended" {
			return ErrAccountOff
		}
	case !errors.Is(err, sql.ErrNoRows):
		return err
	}
	return nil
}

// LiveGroups is the groups a credential of the given source acts with now: see liveGroups. With stored nil they are
// read from the person's latest sign-in (none if there never was one).
func (i *Identity) LiveGroups(sc Scope, user string, stored []string, source string) ([]string, error) {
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
		out, err = liveGroups(q, user, stored, source)
		return err
	})
	return out, err
}

// PersonStanding says whether the Base knows a person of this name at all (an account, a membership or a sign-in),
// and returns ErrAccountOff if their account or membership is switched off. It judges no credential.
func (i *Identity) PersonStanding(sc Scope, user string) (known bool, err error) {
	err = i.env.Do(sc, false, func(q *Q) error {
		for _, stmt := range []string{
			`SELECT count(*) FROM local_accounts WHERE base_id = ? AND username = ? AND disabled = 0`,
			`SELECT count(*) FROM memberships WHERE base_id = ? AND handle = ?`,
			`SELECT count(*) FROM users WHERE base_id = ? AND username = ?`,
		} {
			var n int
			if err := q.QueryRow(stmt, q.Base(), user).Scan(&n); err != nil {
				return err
			}
			known = known || n > 0
		}
		var off int
		if err := q.QueryRow(`SELECT count(*) FROM local_accounts WHERE base_id = ? AND username = ? AND disabled <> 0`, q.Base(), user).Scan(&off); err != nil {
			return err
		}
		if off > 0 {
			return ErrAccountOff
		}
		return memberOn(q, user)
	})
	return known, err
}

// ErrLastAdmin is returned by a change that would leave the Base with no enabled built-in administrator, when the caller
// asked for one to be kept (KeepAnAdmin).
var ErrLastAdmin = errors.New("this would leave no administrator")

// Revoked is what ending a built-in account's standing took away, as it was when it went, for the audit trail. Nothing in
// it is a secret.
type Revoked struct {
	Tokens     []RevokedToken
	Keys       []RevokedKey
	Sessions   int64 // sessions deleted (when a call that deletes only some says so)
	Links      int64 // invite and reset links not yet used
	JoinTokens []RevokedJoin
	Agents     []string // agents they owned, now switched off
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
	now       int64 // the caller's clock, Unix ms; 0 means the machine's
}

// At gives the change the caller's clock (Unix ms), so that what it records follows the server's clock.
func At(now int64) ChangeOpt { return func(o *ChangeOpts) { o.now = now } }

func (o ChangeOpts) at() int64 {
	if o.now != 0 {
		return o.now
	}
	return time.Now().UnixMilli()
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

// admins counts the administrators there are: enabled and with a password chosen (an invitation not accepted is not one).
// A temporary lock is ignored: anyone can lock an account by failing its password, and the rule must not go off with it.
func (o ChangeOpts) admins(q *Q) (int, error) {
	var n int
	err := q.QueryRow(`SELECT count(*) FROM local_accounts WHERE base_id = ? AND role = 'admin' AND disabled = 0 AND password_hash <> ''`,
		q.Base()).Scan(&n)
	return n, err
}

// checkAdmin refuses a change that itself took the last such administrator away: there was one before (counted after the
// rows were taken) and there is none now. An installation whose administrators all come from the identity provider has
// none before, and its built-in accounts can be changed freely.
func (o ChangeOpts) checkAdmin(q *Q, before int) error {
	if !o.keepAdmin || before == 0 {
		return nil
	}
	after, err := o.admins(q)
	if err != nil {
		return err
	}
	if after == 0 {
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
func revokeCredentials(q *Q, user string, now int64) (Revoked, error) {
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
	if q.Base() == string(DefaultBaseID) {
		// The agents of an installation belong to its own Organization (they are not yet kept per Organization): a person
		// of the default Organization takes the ones they own with them.
		if err := rowsOf(q, `UPDATE work_agents SET disabled = 1 WHERE owner = ? AND disabled = 0 RETURNING name`, []any{user},
			func(scan func(...any) error) error {
				var n string
				if err := scan(&n); err != nil {
					return err
				}
				out.Agents = append(out.Agents, n)
				return nil
			}); err != nil {
			return out, err
		}
	}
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

// MintedBy lists the live tokens that a person made for someone else (a service account, a repository), by the token's
// own record, newest first. The owner of each is in User.
func (i *Identity) MintedBy(sc Scope, user string) ([]APIToken, error) {
	out := []APIToken{}
	err := i.env.Do(sc, false, func(q *Q) error {
		rows, err := q.Query(`SELECT `+tokenColumns+` FROM api_tokens t WHERE t.base_id = ? AND t.minted_by = ? ORDER BY t.created_at DESC, t.id DESC`, q.Base(), user)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			t, err := scanToken(rows)
			if err != nil {
				return err
			}
			out = append(out, *t)
		}
		return rows.Err()
	})
	return out, err
}

// SetMintedBy records who made a token that was made before that was recorded (the audit trail says so); a token that
// already says is left alone.
func (i *Identity) SetMintedBy(sc Scope, owner, name, by string) error {
	return i.env.Do(sc, true, func(q *Q) error {
		_, err := q.Exec(`UPDATE api_tokens SET minted_by = ? WHERE base_id = ? AND username = ? AND name = ? AND minted_by = ''`, by, q.Base(), owner, name)
		return err
	})
}
