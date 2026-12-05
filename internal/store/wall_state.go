package store

import (
	"context"
	"fmt"
	"sort"
	"strings"
)

// What the wall is, read from the catalog and not from the markers the rebuilds leave in meta: a marker only says that a
// rebuild ran once, and says nothing about a table that was made again since, restored from a dump or changed by hand.
//
// The wall of a database is whole when, for every table of the eight contracted groups, the primary key begins with base_id
// and base_id has no default, and, for every Scoped table, row-level security is enabled and forced and both policies exist
// as RLSStatements writes them. Opening an engine for several Organizations only checks this; building it is the work of
// the table owner (Env.BuildWall's callers).

// contractedGroup is one of the eight rebuilds: the marker it leaves in meta (unused by the check below, kept for the tests
// that look at the markers), the advisory lock that serialises it and the tables it rebuilds.
type contractedGroup struct {
	marker string
	lock   int
	tables []rebuild
	list   string
}

// contractedGroups are the eight groups, in the order the engine builds them.
func contractedGroups() []contractedGroup {
	return []contractedGroup{
		{"wall_keys", LockContractIdentity, contractIdentityTables, "contractIdentityTables"},
		{"wall_keys_s4", LockContractSettings, contractSettingsTables, "contractSettingsTables"},
		{"wall_keys_s3", LockContractGit, contractGitTables, "contractGitTables"},
		{"wall_keys_s3_rules", LockContractGitRules, contractGitRulesTables, "contractGitRulesTables"},
		{"wall_keys_s3_pulls", LockContractPulls, contractPullsTables, "contractPullsTables"},
		{"wall_keys_s3_rest", LockContractGitRest, contractGitRestTables, "contractGitRestTables"},
		{"wall_keys_s5_runners", LockContractRunners, contractRunnersCachesTables, "contractRunnersCachesTables"},
		{"wall_keys_s4_work", LockContractWork, contractWorkTables, "contractWorkTables"},
	}
}

// ContractedTables are the names of the tables whose keys the wall makes composite, sorted.
func ContractedTables() []string {
	var out []string
	for _, g := range contractedGroups() {
		for _, t := range g.tables {
			out = append(out, t.name)
		}
	}
	sort.Strings(out)
	return out
}

// WallGap is one thing the wall lacks.
type WallGap struct {
	Table string
	Why   string
}

func (g WallGap) String() string { return g.Table + ": " + g.Why }

// WallState is what a database lacks of the wall. Both lists are empty when it is whole.
type WallState struct {
	Keys     []WallGap // a contracted table whose key does not begin with base_id, or whose base_id has a default, or that is missing
	Policies []WallGap // a Scoped table without forced row-level security or without a policy as RLSStatements writes it
}

// Whole says whether nothing is missing. With policies false only the keys count (see Options.WallWithoutPolicies).
func (s WallState) Whole(policies bool) bool {
	return len(s.Keys) == 0 && (!policies || len(s.Policies) == 0)
}

// Missing lists what is missing, for a message.
func (s WallState) Missing(policies bool) []string {
	var out []string
	for _, g := range s.Keys {
		out = append(out, g.String())
	}
	if policies {
		for _, g := range s.Policies {
			out = append(out, g.String())
		}
	}
	return out
}

// Tables are the tables a build would change: the ones with a gap.
func (s WallState) Tables(policies bool) []string {
	seen := map[string]bool{}
	var out []string
	add := func(gs []WallGap) {
		for _, g := range gs {
			if !seen[g.Table] {
				seen[g.Table] = true
				out = append(out, g.Table)
			}
		}
	}
	add(s.Keys)
	if policies {
		add(s.Policies)
	}
	sort.Strings(out)
	return out
}

// The text the catalog prints for the two policies RLSStatements writes (pg_get_expr, PostgreSQL 14 and later).
const (
	policyWallExpr = `(base_id = NULLIF(current_setting('app.base_id'::text, true), ''::text))`
	policyOpenExpr = `true`
)

// WallState reads the catalog of the current schema. It is empty on SQLite, which has neither row-level security nor the
// catalog to read; there the markers are what there is (the contractions still run at open).
func (e *Env) WallState(_ context.Context) (WallState, error) {
	var st WallState
	if !e.PG {
		return st, nil
	}
	keys, err := e.keyShapes()
	if err != nil {
		return st, err
	}
	for _, name := range ContractedTables() {
		k, ok := keys[name]
		switch {
		case !ok:
			st.Keys = append(st.Keys, WallGap{name, "the table is missing"})
		case k.first != "base_id":
			st.Keys = append(st.Keys, WallGap{name, "the primary key does not begin with base_id"})
		case k.hasDefault:
			st.Keys = append(st.Keys, WallGap{name, "base_id has a default"})
		}
	}
	pol, err := e.policyShapes()
	if err != nil {
		return st, err
	}
	for _, name := range Names(Scoped) {
		if why := pol.gap(name); why != "" {
			st.Policies = append(st.Policies, WallGap{name, why})
		}
	}
	return st, nil
}

type keyShape struct {
	first      string
	hasDefault bool
}

func (e *Env) keyShapes() (map[string]keyShape, error) {
	rows, err := e.DB.Query(`SELECT c.relname,
		COALESCE((SELECT a.attname FROM pg_constraint k JOIN pg_attribute a ON a.attrelid = k.conrelid AND a.attnum = k.conkey[1]
			WHERE k.conrelid = c.oid AND k.contype = 'p'), ''),
		EXISTS (SELECT 1 FROM pg_attrdef d JOIN pg_attribute a ON a.attrelid = d.adrelid AND a.attnum = d.adnum
			WHERE d.adrelid = c.oid AND a.attname = 'base_id')
		FROM pg_class c WHERE c.relkind IN ('r', 'p') AND c.relnamespace = (SELECT oid FROM pg_namespace WHERE nspname = current_schema())`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]keyShape{}
	for rows.Next() {
		var name string
		var k keyShape
		if err := rows.Scan(&name, &k.first, &k.hasDefault); err != nil {
			return nil, err
		}
		out[name] = k
	}
	return out, rows.Err()
}

type policyShape struct {
	enabled, forced bool
	policies        map[string]policyDef
}

type policyDef struct {
	permissive bool
	command    string // '*' is every command
	public     bool   // for every role
	using      string
	check      string
}

type policyShapes map[string]*policyShape

func (e *Env) policyShapes() (policyShapes, error) {
	out := policyShapes{}
	rows, err := e.DB.Query(`SELECT c.relname, c.relrowsecurity, c.relforcerowsecurity FROM pg_class c
		WHERE c.relkind IN ('r', 'p') AND c.relnamespace = (SELECT oid FROM pg_namespace WHERE nspname = current_schema())`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var name string
		s := &policyShape{policies: map[string]policyDef{}}
		if err := rows.Scan(&name, &s.enabled, &s.forced); err != nil {
			rows.Close()
			return nil, err
		}
		out[name] = s
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	prows, err := e.DB.Query(`SELECT c.relname, p.polname, p.polpermissive, p.polcmd::text, p.polroles = '{0}'::oid[],
		COALESCE(pg_get_expr(p.polqual, p.polrelid), ''), COALESCE(pg_get_expr(p.polwithcheck, p.polrelid), '')
		FROM pg_policy p JOIN pg_class c ON c.oid = p.polrelid
		WHERE c.relnamespace = (SELECT oid FROM pg_namespace WHERE nspname = current_schema())`)
	if err != nil {
		return nil, err
	}
	defer prows.Close()
	for prows.Next() {
		var table, name string
		var d policyDef
		if err := prows.Scan(&table, &name, &d.permissive, &d.command, &d.public, &d.using, &d.check); err != nil {
			return nil, err
		}
		if s := out[table]; s != nil {
			s.policies[name] = d
		}
	}
	return out, prows.Err()
}

// gap says what a table lacks of the wall's row-level security, or "" when it has all of it.
func (p policyShapes) gap(table string) string {
	s, ok := p[table]
	switch {
	case !ok:
		return "the table is missing"
	case !s.enabled:
		return "row-level security is not enabled"
	case !s.forced:
		return "row-level security is not forced"
	}
	for _, want := range []struct {
		name       string
		permissive bool
		expr       string
	}{{policyOpen, true, policyOpenExpr}, {policyWall, false, policyWallExpr}} {
		d, ok := s.policies[want.name]
		switch {
		case !ok:
			return "the policy " + want.name + " is missing"
		case d.permissive != want.permissive || d.command != "*" || !d.public || d.using != want.expr || d.check != want.expr:
			return "the policy " + want.name + " is not as this build writes it"
		}
	}
	for name := range s.policies {
		if name != policyOpen && name != policyWall {
			// A policy that is not the wall's can widen what the restrictive one allows, or change what a command sees.
			return "the policy " + name + " is not one of the wall's"
		}
	}
	return ""
}

// MayBuildWall says whether the connected role may change every table in tables and, when keys are among what is to be built,
// create tables in the schema: it owns each of them (or is a member of the role that does) or is a superuser. It is decided by
// every table the build would change and never by one of them (CheckRole looks at sessions alone), so a role that owns some
// tables and not others may not build, and says which it lacks.
func (e *Env) MayBuildWall(_ context.Context, tables []string, creates bool) (bool, string, error) {
	if !e.PG || len(tables) == 0 {
		return true, "", nil
	}
	var super bool
	if err := e.DB.QueryRow(`SELECT rolsuper FROM pg_roles WHERE rolname = current_user`).Scan(&super); err != nil {
		return false, "", err
	}
	if super {
		return true, "", nil
	}
	if creates {
		var ok bool
		if err := e.DB.QueryRow(`SELECT has_schema_privilege(current_user, current_schema(), 'CREATE')`).Scan(&ok); err != nil {
			return false, "", err
		}
		if !ok {
			return false, "the role may not create tables in the schema", nil
		}
	}
	rows, err := e.DB.Query(`SELECT c.relname FROM pg_class c WHERE c.relkind IN ('r', 'p')
		AND c.relnamespace = (SELECT oid FROM pg_namespace WHERE nspname = current_schema()) AND pg_has_role(current_user, c.relowner, 'USAGE')`)
	if err != nil {
		return false, "", err
	}
	defer rows.Close()
	owned := map[string]bool{}
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			return false, "", err
		}
		owned[n] = true
	}
	if err := rows.Err(); err != nil {
		return false, "", err
	}
	var lacks []string
	for _, t := range tables {
		if !owned[t] {
			lacks = append(lacks, t)
		}
	}
	if len(lacks) > 0 {
		return false, fmt.Sprintf("the role does not own %d of the tables the wall would change (%s)", len(lacks), strings.Join(firstN(lacks, 4), ", ")), nil
	}
	return true, "", nil
}

func firstN(s []string, n int) []string {
	if len(s) <= n {
		return s
	}
	return append(append([]string(nil), s[:n]...), "...")
}

// groupIsWhole says whether every table of a contracted group has its keys, by the catalog.
func (e *Env) groupIsWhole(tables []rebuild) (bool, error) {
	keys, err := e.keyShapes()
	if err != nil {
		return false, err
	}
	for _, t := range tables {
		if k, ok := keys[t.name]; !ok || k.first != "base_id" || k.hasDefault {
			return false, nil
		}
	}
	return true, nil
}
