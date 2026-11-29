package store

import (
	"context"
	"database/sql"
)

// Sorting the credentials that migration 89 left unsorted (source ""): those made before the source was recorded, or
// by a build that does not record it. Each row is decided by what the database shows, and what cannot be decided is
// not guessed at but revoked.

// SortReport is what SortCredentialSources did.
type SortReport struct {
	Local, Provider int64           // rows given each source
	Revoked         []RevokedByName // ambiguous names, whose credentials were deleted
}

// RevokedByName is the credentials deleted for one name that a built-in account and the identity provider may both have
// used. Nothing in it is a secret.
type RevokedByName struct {
	Base, Name string
	Sessions   int64
	Tokens     []RevokedToken
	Keys       []RevokedKey
}

// hasAccount and providerRow are conditions on a row of table t whose person is in column u.
func hasAccount(t, u string) string {
	return `EXISTS (SELECT 1 FROM local_accounts a WHERE a.base_id = ` + t + `.base_id AND a.username = ` + t + `.` + u + `)`
}

func providerRow(t, u string) string {
	return `EXISTS (SELECT 1 FROM users u WHERE u.base_id = ` + t + `.base_id AND u.username = ` + t + `.` + u + ` AND u.group_list NOT LIKE '%launchway:local:%')`
}

// SortCredentialSources decides the source of every unsorted session, API token and person's SSH key in every
// Organization, in one transaction:
//
//   - the name has a built-in account and its latest sign-in is the account's (or there is none): local;
//   - the name has a built-in account and the latest sign-in under it is a provider's: ambiguous (a clash from before
//     such sign-ins were refused). Nothing says whose each credential is, so all of the name's unsorted sessions,
//     tokens and keys are deleted and reported, and both people make what they need again;
//   - the name has no built-in account: provider, which gives no built-in role (a service account's token, whose
//     name is no person's, is among them; its own record decides what it may do).
//
// It is safe to run at every start: it touches only unsorted rows.
func (e *Env) SortCredentialSources(_ context.Context) (SortReport, error) {
	var rep SortReport
	err := e.doGlobal(true, func(q Querier) error {
		rep = SortReport{}
		type name struct{ base, user string }
		var order []name
		ambiguous := map[name]bool{}
		for _, t := range []struct{ table, user, where string }{
			{"sessions", "username", ""}, {"api_tokens", "username", ""}, {"ssh_keys", "owner", " AND t.kind = 'user'"},
		} {
			rows, err := q.Query(`SELECT DISTINCT t.base_id, t.` + t.user + ` FROM ` + t.table + ` t WHERE t.source = ''` + t.where + ` AND ` +
				hasAccount("t", t.user) + ` AND ` + providerRow("t", t.user))
			if err != nil {
				return err
			}
			for rows.Next() {
				var n name
				if err := rows.Scan(&n.base, &n.user); err != nil {
					rows.Close()
					return err
				}
				if !ambiguous[n] {
					ambiguous[n] = true
					order = append(order, n)
				}
			}
			if err := rows.Err(); err != nil {
				return err
			}
			rows.Close()
		}
		for _, n := range order {
			r := RevokedByName{Base: n.base, Name: n.user}
			res, err := q.Exec(`DELETE FROM sessions WHERE base_id = ? AND username = ? AND source = ''`, n.base, n.user)
			if err != nil {
				return err
			}
			r.Sessions, _ = res.RowsAffected()
			if err := queryEach(q, `DELETE FROM api_tokens WHERE base_id = ? AND username = ? AND source = '' RETURNING id, name, role, expires_at, last_used, last_used_from`, []any{n.base, n.user},
				func(scan func(...any) error) error {
					var t RevokedToken
					if err := scan(&t.ID, &t.Name, &t.Role, &t.ExpiresAt, &t.LastUsed, &t.LastUsedFrom); err != nil {
						return err
					}
					r.Tokens = append(r.Tokens, t)
					return nil
				}); err != nil {
				return err
			}
			if err := queryEach(q, `DELETE FROM ssh_keys WHERE base_id = ? AND kind = 'user' AND owner = ? AND source = '' RETURNING fingerprint, name`, []any{n.base, n.user},
				func(scan func(...any) error) error {
					var k RevokedKey
					if err := scan(&k.Fingerprint, &k.Name); err != nil {
						return err
					}
					r.Keys = append(r.Keys, k)
					return nil
				}); err != nil {
				return err
			}
			rep.Revoked = append(rep.Revoked, r)
		}
		for _, t := range []struct{ table, user, where string }{
			{"sessions", "username", ""}, {"api_tokens", "username", ""}, {"ssh_keys", "owner", " AND kind = 'user'"},
		} {
			res, err := q.Exec(`UPDATE ` + t.table + ` SET source = 'local' WHERE source = ''` + t.where + ` AND ` +
				hasAccount(t.table, t.user))
			if err != nil {
				return err
			}
			n, _ := res.RowsAffected()
			rep.Local += n
			res, err = q.Exec(`UPDATE ` + t.table + ` SET source = 'provider' WHERE source = ''` + t.where)
			if err != nil {
				return err
			}
			n, _ = res.RowsAffected()
			rep.Provider += n
		}
		return nil
	})
	return rep, err
}

// queryEach is rowsOf for a Querier outside a Scope.
func queryEach(q Querier, query string, args []any, f func(scan func(...any) error) error) error {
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

// Clash is a name that a built-in account and a person of the identity provider both hold in one Organization.
type Clash struct{ Base, Name, Groups string }

// NameClashes lists, read-only, the names that exist both as a built-in account and as a person signed in through the
// identity provider (their latest sign-in is a provider's), in every Organization. A start-up check logs them.
func (e *Env) NameClashes(_ context.Context) ([]Clash, error) {
	var out []Clash
	err := e.doGlobal(false, func(q Querier) error {
		return queryEach(q, `SELECT u.base_id, u.username, u.group_list FROM users u JOIN local_accounts l ON l.base_id = u.base_id AND l.username = u.username
			WHERE u.group_list NOT LIKE '%launchway:local:%' ORDER BY u.base_id, u.username`, nil, func(scan func(...any) error) error {
			var c Clash
			var g sql.NullString
			if err := scan(&c.Base, &c.Name, &g); err != nil {
				return err
			}
			c.Groups = g.String
			out = append(out, c)
			return nil
		})
	})
	return out, err
}
