package store

import (
	"context"
	"fmt"
	"strings"
)

// The second lock: PostgreSQL row-level security on every Scoped table. A
// scoped transaction sets app.base_id for itself (Env.Do); the policy lets a
// statement see and write only rows whose base_id equals it. With the setting
// unset the comparison is null and nothing matches, so a statement that
// forgot its predicate (or a connection that never set one) finds nothing.
//
// The policy is restrictive, so no other policy can widen it; a permissive
// policy that admits everything sits beside it because row security with only
// restrictive policies would admit nothing at all. The application must
// connect as a role that does not own the tables and has no BYPASSRLS. FORCE
// binds the owner too: only a superuser or a role with BYPASSRLS is exempt. So a
// statement that must see every Organization's rows (a migration has no
// app.base_id) has to run as such a role, or turn row security off for its own
// transaction with SET LOCAL row_security = off ({{RLSOFF}} in a migration),
// which fails loudly for a role that may not, instead of changing no rows.

const (
	policyOpen = "base_open"
	policyWall = "base_wall"
)

// RLSStatements are the statements that put the wall on one table. They are
// generated from the registry's table names only.
func RLSStatements(table string) []string {
	// A pooled connection reads the empty string, not NULL, once a transaction that bound an Organization has ended: NULLIF makes
	// that the same as unset, so nothing matches.
	const pred = `base_id = NULLIF(current_setting('app.base_id', true), '')`
	return []string{
		`ALTER TABLE ` + table + ` ENABLE ROW LEVEL SECURITY`,
		`ALTER TABLE ` + table + ` FORCE ROW LEVEL SECURITY`,
		`DROP POLICY IF EXISTS ` + policyOpen + ` ON ` + table,
		`CREATE POLICY ` + policyOpen + ` ON ` + table + ` AS PERMISSIVE FOR ALL USING (true) WITH CHECK (true)`,
		`DROP POLICY IF EXISTS ` + policyWall + ` ON ` + table,
		`CREATE POLICY ` + policyWall + ` ON ` + table + ` AS RESTRICTIVE FOR ALL USING (` + pred + `) WITH CHECK (` + pred + `)`,
	}
}

// EnsureRLS puts the wall on every Scoped table that lacks any of it (see WallState) and changes nothing on a table that has
// all of it, so on a database whose wall is whole it runs no statement and needs no right to change tables. It is a no-op on
// SQLite. It is safe to repeat, and it must be run as the table owner (the build of the wall), never as the application's
// role. (The owner is bound by FORCE like anyone but a superuser.)
func (e *Env) EnsureRLS(ctx context.Context) error {
	if !e.PG {
		return nil
	}
	st, err := e.WallState(ctx)
	if err != nil {
		return err
	}
	if len(st.Policies) == 0 {
		return nil
	}
	pol, err := e.policyShapes()
	if err != nil {
		return err
	}
	return e.doGlobal(true, func(q Querier) error {
		for _, gap := range st.Policies {
			for name := range pol[gap.Table].policies {
				if name != policyOpen && name != policyWall { // a policy that is not the wall's is dropped by name
					if _, err := q.Exec(`DROP POLICY "` + strings.ReplaceAll(name, `"`, `""`) + `" ON ` + gap.Table); err != nil {
						return fmt.Errorf("dropping the policy %s of %s: %w", name, gap.Table, err)
					}
				}
			}
			for _, stmt := range RLSStatements(gap.Table) {
				if _, err := q.Exec(stmt); err != nil {
					return fmt.Errorf("putting row-level security on %s: %w", gap.Table, err)
				}
			}
		}
		return nil
	})
}

// RLSState says, for each Scoped table, whether row-level security is on and forced and both policies exist as
// RLSStatements writes them. It reads the catalogs of the current schema; empty on SQLite.
func (e *Env) RLSState(_ context.Context) (map[string]bool, error) {
	out := map[string]bool{}
	if !e.PG {
		return out, nil
	}
	pol, err := e.policyShapes()
	if err != nil {
		return nil, err
	}
	for name := range pol {
		out[name] = pol.gap(name) == ""
	}
	return out, nil
}

// RoleInfo describes the database role the store is connected as.
type RoleInfo struct {
	Name        string
	Superuser   bool
	BypassRLS   bool
	OwnsTables  bool
	CanSetRole  bool
	Restricted  bool // none of the above: the wall applies to it
	Description string
}

// CheckRole reads what the connected role may do. The wall (row-level
// security) holds only for a role that is not a superuser, has no BYPASSRLS
// and owns none of the Scoped tables; a hosted installation must refuse to
// start otherwise (Stage 7 makes that refusal; Stage 1 reports it).
func (e *Env) CheckRole(_ context.Context) (RoleInfo, error) {
	var r RoleInfo
	if !e.PG {
		r.Description = "SQLite has no row-level security: the wall there is the store and the architecture test"
		return r, nil
	}
	if err := e.DB.QueryRow(`SELECT r.rolname, r.rolsuper, r.rolbypassrls FROM pg_roles r WHERE r.rolname = current_user`).
		Scan(&r.Name, &r.Superuser, &r.BypassRLS); err != nil {
		return r, err
	}
	var owned int
	if err := e.DB.QueryRow(`SELECT count(*) FROM pg_tables WHERE schemaname = current_schema() AND tableowner = current_user AND tablename = 'sessions'`).Scan(&owned); err != nil {
		return r, err
	}
	r.OwnsTables = owned > 0
	r.Restricted = !r.Superuser && !r.BypassRLS && !r.OwnsTables
	var why []string
	if r.Superuser {
		why = append(why, "a superuser")
	}
	if r.BypassRLS {
		why = append(why, "has BYPASSRLS")
	}
	if r.OwnsTables {
		why = append(why, "owns the tables")
	}
	if len(why) > 0 {
		r.Description = r.Name + " " + strings.Join(why, ", ") + ": row-level security does not bind it"
	}
	return r, nil
}
