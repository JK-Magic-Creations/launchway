package engine

// The migration lint (docs/development/migrations.md, docs/development/growth-classes.md). It reads the SQL of every
// registered migration, with the growth class of each table from store.Tables, and refuses what the rules forbid. The
// migrations that shipped before the lint existed are on a shrink-only baseline (quality/migration-lint-baseline.json);
// a migration after the last shipped one has no baseline and must be clean.

import (
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/jk-magic-creations/launchway/internal/store"
)

// Rule names. Each is a stable identifier: the baseline and the documentation use it.
const (
	ruleAdditiveBreaks  = "additive-breaks-old-code"
	ruleLargeIndex      = "large-index-not-concurrent"
	ruleLargeRewrite    = "large-table-rewrite"
	ruleLargeConstraint = "large-constraint-one-step"
	ruleNewTableNoClass = "new-table-has-no-class"
	ruleDialectRawSQL   = "dialect-raw-sql"
	ruleConcurrentInMig = "concurrently-in-migration"
)

// lintMigration is one migration as the lint reads it.
type lintMigration struct {
	Number int
	Compat compat
	SQL    string
}

// lintFinding is one thing the lint refuses. Table may be empty for a rule that is about the statement.
type lintFinding struct {
	Migration int
	Rule      string
	Table     string
	Statement string // the first words of the statement, for the message
}

func (f lintFinding) key() string { return fmt.Sprintf("%d|%s|%s", f.Migration, f.Rule, f.Table) }

// Message says what is wrong and what to do instead.
func (f lintFinding) Message() string {
	where := fmt.Sprintf("migration %d", f.Migration)
	if f.Table != "" {
		where += ", table " + f.Table
	}
	return where + ": " + lintAdvice[f.Rule] + " [" + f.Rule + "] in: " + f.Statement
}

var lintAdvice = map[string]string{
	ruleAdditiveBreaks: "a migration marked additive must keep older code working, and this drops or renames something, narrows a type, or adds NOT NULL without a DEFAULT to a table that already exists; " +
		"mark the migration breaking (it raises the minimum code schema), or split it: add the new column with a default now and remove the old one in a later breaking migration",
	ruleLargeIndex: "this builds an index on a table that grows without CONCURRENTLY, which blocks writes for as long as the build takes; " +
		"create the index in the migration that creates the table (it is empty then), or leave it out until online migration steps exist",
	ruleLargeRewrite: "this rewrites, copies or empties a table that grows inside the one migration transaction, which holds a lock on it for as long as it takes; " +
		"add the column with a constant default and backfill in batches outside the migration, or create a new table and fill it in batches (online steps), never copy-drop-recreate",
	ruleLargeConstraint: "a foreign key, check or unique constraint added to a table that grows must be added in two steps so that writes are not blocked; " +
		"add it NOT VALID and VALIDATE it later (a foreign key or check), or build a unique index first and attach it with USING INDEX",
	ruleNewTableNoClass: "a table created here is not in the registry; add a line in internal/store/tables.go with its wall class, its Growth, its Bound and its BoundKey",
	ruleDialectRawSQL:   "this statement uses SQL that differs between SQLite and PostgreSQL without going through the dialect placeholders ({{ID}}, {{BIG}}, {{BYTES}}, {{RAND}}, {{INSTR}}, {{RLSOFF}}); use the placeholder, or add one to store.Render",
	ruleConcurrentInMig: "CONCURRENTLY is PostgreSQL only and cannot run inside the migration's transaction; online steps will own it, a migration cannot use it",
}

var (
	reComment   = regexp.MustCompile(`(?m)--[^\n]*`)
	reSpace     = regexp.MustCompile(`\s+`)
	reCreateTbl = regexp.MustCompile(`^CREATE TABLE (?:IF NOT EXISTS )?([A-Z_0-9]+)`)
	reDropTbl   = regexp.MustCompile(`^DROP TABLE (?:IF EXISTS )?([A-Z_0-9]+)`)
	reAlter     = regexp.MustCompile(`^ALTER TABLE (?:IF EXISTS )?(?:ONLY )?([A-Z_0-9]+) (.*)$`)
	reCreateIdx = regexp.MustCompile(`^CREATE (?:UNIQUE )?INDEX (?:CONCURRENTLY )?(?:IF NOT EXISTS )?[A-Z_0-9]+ ON ([A-Z_0-9]+)`)
	reInsertSel = regexp.MustCompile(`^INSERT (?:OR [A-Z]+ )?INTO ([A-Z_0-9]+)[^;]*? SELECT .*? FROM ([A-Z_0-9]+)`)
	reUpdate    = regexp.MustCompile(`^UPDATE (?:OR [A-Z]+ )?([A-Z_0-9]+) `)
	reDelete    = regexp.MustCompile(`^DELETE FROM ([A-Z_0-9]+)`)
	rePlace     = regexp.MustCompile(`\{\{[A-Z]+\}\}`)
	// Dialect tokens, compared on the SQL with the placeholders removed. The first group is a word, the second a symbol.
	reDialect = regexp.MustCompile(`\b(AUTOINCREMENT|BIGSERIAL|BYTEA|PRAGMA|JSONB|ILIKE|RANDOMBLOB|STRPOS|INSTR|GEN_RANDOM_UUID|MD5|CLOCK_TIMESTAMP|UNIXEPOCH|STRFTIME|DATE_TRUNC|TO_CHAR|UNNEST|GENERATED [A-Z ]*AS IDENTITY)\b|::`)
	// A type is a word after a column name: a column that is itself called blob or serial is not a dialect type.
	reDialectType = regexp.MustCompile(`[A-Z_0-9] (BLOB|SERIAL)\b`)
	reVolatile    = regexp.MustCompile(`DEFAULT\s*(\(|[A-Z_]+\s*\(|CURRENT_|\{\{RAND\}\})`)
)

// statements returns a migration's statements without comments, one line each, split as the engine splits them.
func lintStatements(sql string) []string {
	var out []string
	for _, s := range strings.Split(reComment.ReplaceAllString(sql, ""), ";\n") {
		s = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(s), ";"))
		if s != "" {
			out = append(out, reSpace.ReplaceAllString(s, " "))
		}
	}
	return out
}

func first(s string) string {
	if len(s) > 110 {
		return s[:110] + "..."
	}
	return s
}

// canGrow says whether a table's growth class lets it be large.
type growthOf func(table string) (store.Growth, bool)

func (g growthOf) large(table string) bool {
	c, ok := g(table)
	return ok && c != store.GrowthSmall
}

// lintMigrations returns the findings for a list of migrations in order. growth gives the class of a table by its name; a
// table it does not know is treated as small by the size rules (the new-table rule says it has no class).
func lintMigrations(ms []lintMigration, growth growthOf, registry func(string) bool) []lintFinding {
	var out []lintFinding
	existing := map[string]bool{} // tables created by an earlier migration
	final := finalTables(ms)
	for _, m := range ms {
		created := map[string]bool{} // created by this migration: empty, so any change to it is cheap
		add := func(rule, table, stmt string) {
			out = append(out, lintFinding{Migration: m.Number, Rule: rule, Table: table, Statement: first(stmt)})
		}
		for _, raw := range lintStatements(m.SQL) {
			up := strings.ToUpper(raw)
			// Dialect: the SQL as written, minus the placeholders.
			plain := rePlace.ReplaceAllString(up, "")
			if strings.Contains(plain, "CONCURRENTLY") {
				add(ruleConcurrentInMig, "", raw)
			}
			if reDialect.MatchString(plain) || reDialectType.MatchString(plain) {
				add(ruleDialectRawSQL, "", raw)
			}
			if t := reCreateTbl.FindStringSubmatch(up); t != nil {
				name := strings.ToLower(t[1])
				created[name] = true
				if final[name] && !registry(name) {
					add(ruleNewTableNoClass, name, raw)
				}
				continue
			}
			if t := reDropTbl.FindStringSubmatch(up); t != nil {
				name := strings.ToLower(t[1])
				if m.Compat == additive && existing[name] {
					add(ruleAdditiveBreaks, name, raw)
				}
				if growth.large(name) && existing[name] {
					add(ruleLargeRewrite, name, raw)
				}
				continue
			}
			if a := reAlter.FindStringSubmatch(up); a != nil {
				name, rest := strings.ToLower(a[1]), a[2]
				if !created[name] {
					lintAlter(m, name, rest, growth, add, raw)
				}
				continue
			}
			if i := reCreateIdx.FindStringSubmatch(up); i != nil {
				name := strings.ToLower(i[1])
				if !created[name] && growth.large(name) && !strings.Contains(up, "CONCURRENTLY") {
					add(ruleLargeIndex, name, raw)
				}
				continue
			}
			if i := reInsertSel.FindStringSubmatch(up); i != nil {
				to, from := strings.ToLower(i[1]), strings.ToLower(i[2])
				for _, n := range []string{to, from} {
					if growth.large(n) && !created[n] && existing[n] {
						add(ruleLargeRewrite, n, raw)
						break
					}
				}
				continue
			}
			if u := reUpdate.FindStringSubmatch(up); u != nil {
				if n := strings.ToLower(u[1]); growth.large(n) && !created[n] && existing[n] {
					add(ruleLargeRewrite, n, raw)
				}
				continue
			}
			if d := reDelete.FindStringSubmatch(up); d != nil {
				if n := strings.ToLower(d[1]); growth.large(n) && !created[n] && existing[n] {
					add(ruleLargeRewrite, n, raw)
				}
			}
		}
		for n := range created {
			existing[n] = true
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].key() < out[j].key() })
	return dedupe(out)
}

func dedupe(in []lintFinding) []lintFinding {
	var out []lintFinding
	seen := map[string]bool{}
	for _, f := range in {
		if k := f.key(); !seen[k] {
			seen[k] = true
			out = append(out, f)
		}
	}
	return out
}

var (
	reAddCol     = regexp.MustCompile(`^ADD (?:COLUMN )?(?:IF NOT EXISTS )?[A-Z_0-9]+ (.*)$`)
	reAddCons    = regexp.MustCompile(`^ADD (?:CONSTRAINT [A-Z_0-9]+ )?(FOREIGN KEY|CHECK|UNIQUE|PRIMARY KEY)\b(.*)$`)
	reTypeChange = regexp.MustCompile(`ALTER (?:COLUMN )?[A-Z_0-9]+ (?:SET DATA )?TYPE\b`)
)

// lintAlter reads one ALTER TABLE of a table an earlier migration made.
func lintAlter(m lintMigration, table, rest string, growth growthOf, add func(rule, table, stmt string), raw string) {
	large := growth.large(table)
	switch {
	case strings.HasPrefix(rest, "RENAME"):
		if m.Compat == additive {
			add(ruleAdditiveBreaks, table, raw)
		}
		if large {
			add(ruleLargeRewrite, table, raw)
		}
	case strings.HasPrefix(rest, "DROP COLUMN"):
		if m.Compat == additive {
			add(ruleAdditiveBreaks, table, raw)
		}
	case reTypeChange.MatchString(rest):
		if m.Compat == additive {
			add(ruleAdditiveBreaks, table, raw)
		}
		if large {
			add(ruleLargeRewrite, table, raw)
		}
	case strings.Contains(rest, "SET NOT NULL"):
		if m.Compat == additive {
			add(ruleAdditiveBreaks, table, raw)
		}
		if large {
			add(ruleLargeRewrite, table, raw)
		}
	case strings.HasPrefix(rest, "ADD"):
		if c := reAddCons.FindStringSubmatch(rest); c != nil {
			if large && !twoStep(c[1], rest) {
				add(ruleLargeConstraint, table, raw)
			}
			return
		}
		if c := reAddCol.FindStringSubmatch(rest); c != nil {
			def := c[1]
			if strings.Contains(def, "NOT NULL") && !strings.Contains(def, "DEFAULT") && m.Compat == additive {
				add(ruleAdditiveBreaks, table, raw)
			}
			if large && reVolatile.MatchString(def) {
				add(ruleLargeRewrite, table, raw)
			}
			if large && strings.Contains(def, "REFERENCES") && !strings.Contains(def, "NOT VALID") {
				add(ruleLargeConstraint, table, raw)
			}
			if large && regexp.MustCompile(`\b(UNIQUE|PRIMARY KEY)\b`).MatchString(def) {
				add(ruleLargeConstraint, table, raw)
			}
		}
	}
}

// twoStep says whether an ADD CONSTRAINT already has the form that does not block writes.
func twoStep(kind, rest string) bool {
	switch kind {
	case "FOREIGN KEY", "CHECK":
		return strings.Contains(rest, "NOT VALID")
	default:
		return strings.Contains(rest, "USING INDEX")
	}
}

// registeredMigrations returns the build's migrations as the lint reads them.
func registeredMigrations() []lintMigration {
	out := make([]lintMigration, len(migrations))
	for i, m := range migrations {
		out[i] = lintMigration{Number: i + 1, Compat: m.compat, SQL: m.sql}
	}
	return out
}

func registryGrowth(name string) (store.Growth, bool) {
	tb, ok := store.Lookup(name)
	return tb.Growth, ok
}

func inRegistry(name string) bool { _, ok := store.Lookup(name); return ok }

// finalTables returns the tables the migrations leave, in order: created, less those dropped, renamed to their new name.
func finalTables(ms []lintMigration) map[string]bool {
	final := map[string]bool{}
	rename := regexp.MustCompile(`^RENAME TO ([A-Z_0-9]+)`)
	for _, m := range ms {
		for _, s := range lintStatements(m.SQL) {
			up := strings.ToUpper(s)
			if t := reCreateTbl.FindStringSubmatch(up); t != nil {
				final[strings.ToLower(t[1])] = true
			}
			if t := reDropTbl.FindStringSubmatch(up); t != nil {
				delete(final, strings.ToLower(t[1]))
			}
			if a := reAlter.FindStringSubmatch(up); a != nil {
				if r := rename.FindStringSubmatch(a[2]); r != nil {
					delete(final, strings.ToLower(a[1]))
					final[strings.ToLower(r[1])] = true
				}
			}
		}
	}
	return final
}
