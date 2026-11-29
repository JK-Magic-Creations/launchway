package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
)

// BuiltInGroupSQL is a condition on a column holding a JSON list of groups: the whole list is exactly one built-in role
// group. Every writer of a built-in account's groups (its sign-in, a role change) wrote exactly that one element, so the
// whole stored text is compared, never a part of it: a provider group such as x"launchway:local:admin is stored as
// "x\"launchway:local:admin", which contains the quoted text of the built-in group, and a list ["staff","launchway:local:admin"]
// has it as an element, and neither is a built-in account's. Compared as text with IN, which is case-sensitive in SQLite
// and PostgreSQL alike.
func BuiltInGroupSQL(col string) string {
	return "(" + col + " IN ('[\"launchway:local:admin\"]', '[\"launchway:local:operator\"]', '[\"launchway:local:viewer\"]'))"
}

// reservedGroup says whether a group name contains the reserved text anywhere, which only a built-in account's role
// group may: a provider's groups with it are dropped, not just those that start with it.
func reservedGroup(g string) bool { return strings.Contains(g, localGroupPrefix) }

// StripReserved removes the groups that contain the reserved text, wherever it is in the name.
func StripReserved(groups []string) []string {
	out := make([]string, 0, len(groups))
	for _, g := range groups {
		if !reservedGroup(g) {
			out = append(out, g)
		}
	}
	return out
}

// Refused is a credential that is refused because of the name it was made under: it was made before the upgrade (or by an
// older server) under the name of a built-in account, and nothing shows that the account made it.
type Refused struct {
	Kind string // session, token or key
	ID   string
	User string
	Name string
}

// RefusedCredentials lists the sessions, API tokens and personal SSH keys under a built-in account's name that are not
// the account's own (source other than local), for one person or, with user "", for every built-in account.
func (i *Identity) RefusedCredentials(sc Scope, user string) ([]Refused, error) {
	var out []Refused
	err := i.env.Do(sc, false, func(q *Q) error {
		for _, t := range []struct{ kind, sql string }{
			{"session", `SELECT s.id_hash, s.username, '' FROM sessions s WHERE s.base_id = ? AND s.source <> 'local' AND (? = '' OR s.username = ?) AND EXISTS (SELECT 1 FROM local_accounts a WHERE a.base_id = s.base_id AND a.username = s.username)`},
			{"token", `SELECT s.id, s.username, s.name FROM api_tokens s WHERE s.base_id = ? AND s.source <> 'local' AND (? = '' OR s.username = ?) AND EXISTS (SELECT 1 FROM local_accounts a WHERE a.base_id = s.base_id AND a.username = s.username)`},
			{"key", `SELECT s.id, s.owner, s.name FROM ssh_keys s WHERE s.base_id = ? AND s.kind = 'user' AND s.source <> 'local' AND (? = '' OR s.owner = ?) AND EXISTS (SELECT 1 FROM local_accounts a WHERE a.base_id = s.base_id AND a.username = s.owner)`},
		} {
			if err := rowsOf(q, t.sql, []any{q.Base(), user, user}, func(scan func(...any) error) error {
				r := Refused{Kind: t.kind}
				if err := scan(&r.ID, &r.User, &r.Name); err != nil {
					return err
				}
				out = append(out, r)
				return nil
			}); err != nil {
				return err
			}
		}
		return nil
	})
	return out, err
}

// DeleteRefusedCredentials deletes what RefusedCredentials lists for one built-in account, and returns it as Revoked for
// the audit log.
func (i *Identity) DeleteRefusedCredentials(sc Scope, user string) (Revoked, error) {
	var out Revoked
	err := i.env.Do(sc, true, func(q *Q) error {
		out = Revoked{}
		exists := ` AND EXISTS (SELECT 1 FROM local_accounts a WHERE a.base_id = ? AND a.username = ?)`
		res, err := q.Exec(`DELETE FROM sessions WHERE base_id = ? AND username = ? AND source <> 'local'`+exists, q.Base(), user, q.Base(), user)
		if err != nil {
			return err
		}
		out.Sessions, _ = res.RowsAffected()
		if err := rowsOf(q, `DELETE FROM api_tokens WHERE base_id = ? AND username = ? AND source <> 'local'`+exists+` RETURNING id, name, role, expires_at, last_used, last_used_from`,
			[]any{q.Base(), user, q.Base(), user}, func(scan func(...any) error) error {
				var t RevokedToken
				if err := scan(&t.ID, &t.Name, &t.Role, &t.ExpiresAt, &t.LastUsed, &t.LastUsedFrom); err != nil {
					return err
				}
				out.Tokens = append(out.Tokens, t)
				return nil
			}); err != nil {
			return err
		}
		return rowsOf(q, `DELETE FROM ssh_keys WHERE base_id = ? AND kind = 'user' AND owner = ? AND source <> 'local'`+exists+` RETURNING fingerprint, name`,
			[]any{q.Base(), user, q.Base(), user}, func(scan func(...any) error) error {
				var k RevokedKey
				if err := scan(&k.Fingerprint, &k.Name); err != nil {
					return err
				}
				out.Keys = append(out.Keys, k)
				return nil
			})
	})
	return out, err
}

// UnknownMinter lists the tokens of service accounts whose minter was not recorded (made before it was), oldest first. The
// audit log does not name the account a token was made for in a field of its own, and its free text is not trusted, so
// nobody is guessed at: an administrator reviews them.
func (i *Identity) UnknownMinter(sc Scope) ([]APIToken, error) {
	out := []APIToken{}
	err := i.env.Do(sc, false, func(q *Q) error {
		rows, err := q.Query(`SELECT `+tokenColumns+` FROM api_tokens t WHERE t.base_id = ? AND t.username LIKE 'service:%' AND t.minted_by = '' ORDER BY t.created_at, t.id`, q.Base())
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

// Clash is a name that a built-in account and a person of the identity provider both hold in one Organization.
type Clash struct{ Name, Groups string }

// NameClashes lists, read-only, the names that exist both as a built-in account and as a person whose latest sign-in is a
// provider's (their groups are not a built-in role group, compared as exact elements).
func (i *Identity) NameClashes(sc Scope) ([]Clash, error) {
	var out []Clash
	err := i.env.Do(sc, false, func(q *Q) error {
		return rowsOf(q, `SELECT u.username, u.group_list FROM users u WHERE u.base_id = ? AND NOT `+BuiltInGroupSQL("u.group_list")+
			` AND EXISTS (SELECT 1 FROM local_accounts a WHERE a.base_id = u.base_id AND a.username = u.username) ORDER BY u.username`, []any{q.Base()},
			func(scan func(...any) error) error {
				var c Clash
				if err := scan(&c.Name, &c.Groups); err != nil {
					return err
				}
				out = append(out, c)
				return nil
			})
	})
	return out, err
}

// RecordProviderPerson makes sure a person who arrives with the identity provider's access token (no sign-in) has what a
// sign-in would have written, under the same name rule: a users row with their groups (kept when the token has none) and a
// place in the Organization. It writes only when something is missing or changed.
func (i *Identity) RecordProviderPerson(sc Scope, user string, groups []string, haveGroups bool, profile Profile, now int64) error {
	groups = StripReserved(groups)
	want, err := json.Marshal(groups)
	if err != nil {
		return err
	}
	var stale bool
	if err := i.env.Do(sc, false, func(q *Q) error {
		if err := checkProviderName(q, user); err != nil {
			return err
		}
		var g, name, email sql.NullString
		err := q.QueryRow(`SELECT group_list, display_name, email FROM users WHERE base_id = ? AND username = ?`, q.Base(), user).Scan(&g, &name, &email)
		var member int
		if e := q.QueryRow(`SELECT count(*) FROM memberships WHERE base_id = ? AND handle = ?`, q.Base(), user).Scan(&member); e != nil {
			return e
		}
		switch {
		case errors.Is(err, sql.ErrNoRows):
			stale = true
		case err != nil:
			return err
		default:
			stale = member == 0 || (haveGroups && g.String != string(want)) || (profile.Name != "" && name.String != profile.Name) || (profile.Email != "" && email.String != profile.Email)
		}
		return nil
	}); err != nil || !stale {
		return err
	}
	return i.env.Do(sc, true, func(q *Q) error {
		if err := checkProviderName(q, user); err != nil {
			return err
		}
		var g sql.NullString
		err := q.QueryRow(`SELECT group_list FROM users WHERE base_id = ? AND username = ?`, q.Base(), user).Scan(&g)
		switch {
		case errors.Is(err, sql.ErrNoRows):
			// last_login stays 0: this person has not signed in, and ProviderSignInSeen counts sign-ins only.
			if _, err := q.Exec(`INSERT INTO users(base_id, username, group_list, last_login, display_name, email) VALUES(?,?,?,?,?,?)`,
				q.Base(), user, string(want), 0, profile.Name, profile.Email); err != nil {
				return err
			}
		case err != nil:
			return err
		default:
			list := g.String
			if haveGroups {
				list = string(want)
			}
			if _, err := q.Exec(`UPDATE users SET group_list = ?, display_name = CASE WHEN ? <> '' THEN ? ELSE display_name END, email = CASE WHEN ? <> '' THEN ? ELSE email END WHERE base_id = ? AND username = ?`,
				list, profile.Name, profile.Name, profile.Email, profile.Email, q.Base(), user); err != nil {
				return err
			}
		}
		return ensureMember(q, user, "", "active", now)
	})
}

// SortSourceSQL is the whole decision for the rows that exist at the upgrade, with no guess: a row is "local" only when
// every one of these facts is in the database, and "provider" otherwise. "provider" is the safe answer and costs
// nothing that cannot be undone: a provider credential under a built-in account's name is refused, not deleted, and the
// person signs in again (or an administrator deletes it).
//
//   - the name has a built-in account in the row's Organization, and the row is not older than that account (a row made
//     before the account existed was made by somebody else);
//   - the audit trail reaches back to the account (if audit entries were ever pruned, the account is not older than the
//     oldest entry left), because otherwise "no provider sign-in on record" proves nothing;
//   - no sign-in through the identity provider is on record under the name: no users row for it whose groups lack a
//     built-in role group (the latest sign-in under a name is what a users row says), and no audit entry of a provider
//     callback sign-in (action auth.sign_in; a built-in sign-in is auth.local.sign_in) by that name, whenever it was;
//   - for an SSH key, the groups the key was registered with are a built-in role group, which only a built-in session
//     can have given it (a key registered through the provider's access token carries the provider's groups).
//
// A personal API token can only be made from a browser session (never from a token or the provider's access token), so
// a token under a built-in name is a provider's only if that person signed in through the provider, which the facts above
// show; and a token made for a service account is under that account's name, which no built-in account has.
func SortSourceSQL(table, who string, extra string) string {
	return `UPDATE ` + table + ` SET source = CASE WHEN
  EXISTS (SELECT 1 FROM local_accounts a WHERE a.base_id = ` + table + `.base_id AND a.username = ` + table + `.` + who + ` AND ` + table + `.created_at >= a.created_at
    AND (NOT EXISTS (SELECT 1 FROM meta WHERE key = 'audit_anchor') OR a.created_at >= (SELECT min(at) FROM audit)))
  AND NOT EXISTS (SELECT 1 FROM users u WHERE u.base_id = ` + table + `.base_id AND u.username = ` + table + `.` + who + ` AND NOT ` + BuiltInGroupSQL("u.group_list") + `)
  AND NOT EXISTS (SELECT 1 FROM audit x WHERE x.username = ` + table + `.` + who + ` AND x.action = 'auth.sign_in')` + extra + `
  THEN 'local' ELSE 'provider' END`
}
