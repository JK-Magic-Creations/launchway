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
	"github.com/jk-magic-creations/launchway/internal/store/online"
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
	// The rules of the online kinds (online_kinds.go).
	ruleBackfillUnbounded = "online-backfill-unbounded"
	ruleContractNoTerms   = "contract-without-conditions"
	ruleOnlineNoSteps     = "online-without-steps"
)

// lintMigration is one migration as the lint reads it.
type lintMigration struct {
	Number int
	Compat compat
	SQL    string // the statements of the migration's own transaction
	// Kind is "online" or "contract" for a migration with steps, "" for an ordinary one. Needs are the online migrations a contract
	// migration waits for.
	Kind  string
	Needs []int
	Steps []lintStep
}

// lintStep is one step of an online or contract migration, as the lint reads it: the statements it runs (on PostgreSQL), and for a
// batched backfill the batch bound it declares.
type lintStep struct {
	Name     string
	RunsAs   string
	SQL      string
	Backfill bool
	Batch    int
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
		"create the index in the migration that creates the table (it is empty then), or make the migration an online one and build it in a step with CREATE INDEX CONCURRENTLY (docs/development/migrations.md)",
	ruleLargeRewrite: "this rewrites, copies or empties a table that grows inside the one migration transaction, which holds a lock on it for as long as it takes; " +
		"add the column with a constant default and backfill in batches outside the migration, or create a new table and fill it in batches (online steps), never copy-drop-recreate",
	ruleLargeConstraint: "a foreign key, check or unique constraint added to a table that grows must be added in two steps so that writes are not blocked; " +
		"add it NOT VALID and VALIDATE it later (a foreign key or check), or build a unique index first and attach it with USING INDEX",
	ruleNewTableNoClass: "a table created here is not in the registry; add a line in internal/store/tables.go with its wall class, its Growth, its Bound and its BoundKey",
	ruleDialectRawSQL:   "this statement uses SQL that differs between SQLite and PostgreSQL without going through the dialect placeholders ({{ID}}, {{BIG}}, {{BYTES}}, {{RAND}}, {{INSTR}}, {{RLSOFF}}); use the placeholder, or add one to store.Render",
	ruleConcurrentInMig: "CONCURRENTLY is PostgreSQL only and cannot run inside the migration's transaction; build the index in a step of an online migration (an indexStep), which runs outside it",
	ruleBackfillUnbounded: "a step changes the rows of a table that grows with one statement, or declares a backfill with no batch bound or one above the limit; " +
		"use a backfillStep, which walks the table by its key in batches of at most 10000 rows, each its own short transaction, resumable from its cursor",
	ruleContractNoTerms: "a contract migration removes what older builds need, so it must be breaking and must name the online migrations whose steps have to be complete first (needs); " +
		"it then waits for them and for the servers older than it to be gone, and raises the minimum code schema only when its steps are done",
	ruleOnlineNoSteps: "a migration of the online or contract kind with no steps is an ordinary migration; list it with the others, or give it the steps it needs",
}

const nameRe = `(?:ONLY )?(?:[A-Z_0-9]+\.)?([A-Z_0-9]+)` // a table, with an optional schema before it (the schema is dropped)

var (
	reSpace     = regexp.MustCompile(`\s+`)
	reCreateTbl = regexp.MustCompile(`^CREATE (?:(?:GLOBAL |LOCAL )?TEMP(?:ORARY)? |UNLOGGED )?TABLE (?:IF NOT EXISTS )?` + nameRe)
	reDropTbl   = regexp.MustCompile(`^DROP TABLE (?:IF EXISTS )?` + nameRe)
	reAlter     = regexp.MustCompile(`^ALTER TABLE (?:IF EXISTS )?` + nameRe + ` (.*)$`)
	reRenameTo  = regexp.MustCompile(`^RENAME TO ([A-Z_0-9]+)`)
	reCreateIdx = regexp.MustCompile(`^CREATE (?:UNIQUE )?INDEX (?:CONCURRENTLY )?(?:IF NOT EXISTS )?(?:[A-Z_0-9]+ )?ON ` + nameRe)
	reConcur    = regexp.MustCompile(`^CREATE (?:UNIQUE )?INDEX CONCURRENTLY\b`)
	reCtas      = regexp.MustCompile(`\bAS \(?SELECT\b.*? FROM ` + nameRe)
	reInsertSel = regexp.MustCompile(`(?:^|\) )(?:INSERT (?:OR [A-Z]+ )?|REPLACE )INTO ` + nameRe + `\b.*? SELECT\b.*? FROM ` + nameRe)
	reUpdate    = regexp.MustCompile(`(?:^|\) )UPDATE (?:OR [A-Z]+ )?` + nameRe + ` `)
	reDelete    = regexp.MustCompile(`(?:^|\) )DELETE FROM ` + nameRe)
	rePlace     = regexp.MustCompile(`\{\{[A-Z]+\}\}`)
	// Dialect SQL, on a statement whose string literals are emptied and whose placeholders are removed. A word is a dialect
	// type only in the place of a type (before a comma, a bracket or a constraint), so a column that is itself called blob or
	// serial is not one; a function only when it is called.
	reDialect          = regexp.MustCompile(`\bAUTOINCREMENT\b|^PRAGMA\b| ILIKE |::|\b(?:MD5|STRPOS|INSTR|DATE_TRUNC|TO_CHAR|UNNEST|STRFTIME|UNIXEPOCH|RANDOMBLOB|GEN_RANDOM_UUID|CLOCK_TIMESTAMP|HEX)\s*\(|GENERATED [A-Z ]*AS IDENTITY|[A-Z_0-9] (?:BLOB|SERIAL|BIGSERIAL|BYTEA|JSONB)(?:,|\)|$| NOT NULL| NULL| DEFAULT| PRIMARY| UNIQUE| CHECK| REFERENCES)`)
	reDefault          = regexp.MustCompile(`\bDEFAULT (.*?)(?: NOT NULL| NULL| CHECK| REFERENCES| UNIQUE| PRIMARY| CONSTRAINT|$)`)
	reVolatile         = regexp.MustCompile(`\{\{RAND\}\}|\bCURRENT_|\b[A-Z_]+\s*\(`)
	reInlineConstraint = regexp.MustCompile(`\b(?:REFERENCES|UNIQUE|PRIMARY KEY|CHECK)\b`)
	reAddCol           = regexp.MustCompile(`^ADD (?:COLUMN )?(?:IF NOT EXISTS )?[A-Z_0-9]+ (.*)$`)
	reAddCons          = regexp.MustCompile(`^ADD (?:CONSTRAINT [A-Z_0-9]+ )?(FOREIGN KEY|CHECK|UNIQUE|PRIMARY KEY)\b(.*)$`)
	reTypeChange       = regexp.MustCompile(`ALTER (?:COLUMN )?[A-Z_0-9]+ (?:SET DATA )?TYPE\b`)
)

// lintStatements returns a migration's statements, one line each: comments (`--` and `/* */`) removed, string literals
// emptied, quoted identifiers unquoted, and split at each `;` that is not inside a literal, a quoted identifier or a comment.
func lintStatements(sql string) []string {
	var out []string
	var b strings.Builder
	flush := func() {
		if s := strings.TrimSpace(reSpace.ReplaceAllString(b.String(), " ")); s != "" {
			out = append(out, s)
		}
		b.Reset()
	}
	r := []rune(sql)
	for i := 0; i < len(r); i++ {
		c := r[i]
		switch {
		case c == '-' && i+1 < len(r) && r[i+1] == '-':
			for i < len(r) && r[i] != '\n' {
				i++
			}
			b.WriteRune(' ')
		case c == '/' && i+1 < len(r) && r[i+1] == '*':
			i += 2
			for i+1 < len(r) && !(r[i] == '*' && r[i+1] == '/') {
				i++
			}
			i++
			b.WriteRune(' ')
		case c == '\'':
			for i++; i < len(r); i++ {
				if r[i] == '\'' {
					if i+1 < len(r) && r[i+1] == '\'' {
						i++
						continue
					}
					break
				}
			}
			b.WriteString("''")
		case c == '"':
			for i++; i < len(r) && r[i] != '"'; i++ {
				b.WriteRune(r[i])
			}
		case c == ';':
			flush()
		default:
			b.WriteRune(c)
		}
	}
	flush()
	return out
}

// splitTop splits s at the commas that are not inside brackets.
func splitTop(s string) []string {
	var out []string
	depth, start := 0, 0
	for i, c := range s {
		switch c {
		case '(':
			depth++
		case ')':
			depth--
		case ',':
			if depth == 0 {
				out = append(out, strings.TrimSpace(s[start:i]))
				start = i + 1
			}
		}
	}
	return append(out, strings.TrimSpace(s[start:]))
}

func first(s string) string {
	if len(s) > 110 {
		return s[:110] + "..."
	}
	return s
}

// growthOf gives the growth class of a table by name.
type growthOf func(table string) (store.Growth, bool)

// large says whether a table's growth class lets it be large.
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
		// lintBlock reads the statements of the migration's own transaction (step nil) or of one of its steps. A step runs after the
		// transaction, when the tables of the migration hold rows: nothing it touches is "created here", and what the transaction
		// created counts as existing.
		validated := false // a VALIDATE CONSTRAINT has been run by an earlier statement of a step: SET NOT NULL then has its proof
		lintBlock := func(sql string, step *lintStep) {
			made, before := created, existing
			if step != nil {
				made, before = map[string]bool{}, map[string]bool{}
				for n := range existing {
					before[n] = true
				}
				for n := range created {
					before[n] = true
				}
			}
			bigExisting := func(n string) bool { return growth.large(n) && !made[n] && before[n] }
			for _, raw := range lintStatements(sql) {
				up := strings.ToUpper(raw)
				if step != nil && strings.Contains(up, " VALIDATE CONSTRAINT ") {
					validated = true
				}
				if step == nil && reConcur.MatchString(up) {
					add(ruleConcurrentInMig, "", raw)
				}
				if step == nil && reDialect.MatchString(rePlace.ReplaceAllString(up, "")) {
					add(ruleDialectRawSQL, "", raw)
				}
				switch {
				case reCreateTbl.MatchString(up):
					name := strings.ToLower(reCreateTbl.FindStringSubmatch(up)[1])
					if c := reCtas.FindStringSubmatch(up); c != nil && bigExisting(strings.ToLower(c[1])) {
						add(ruleLargeRewrite, strings.ToLower(c[1]), raw) // a copy of a large table
					}
					created[name] = true
					if final[name] && !registry(name) {
						add(ruleNewTableNoClass, name, raw)
					}
				case reDropTbl.MatchString(up):
					name := strings.ToLower(reDropTbl.FindStringSubmatch(up)[1])
					if m.Compat == additive && before[name] {
						add(ruleAdditiveBreaks, name, raw)
					}
					if bigExisting(name) {
						add(ruleLargeRewrite, name, raw)
					}
				case reAlter.MatchString(up):
					a := reAlter.FindStringSubmatch(up)
					name := strings.ToLower(a[1])
					if made[name] {
						continue
					}
					for _, action := range splitTop(a[2]) {
						if step != nil && validated && strings.Contains(action, "SET NOT NULL") {
							continue // a validated CHECK proves it: PostgreSQL does not scan
						}
						lintAlter(m, name, action, growth.large(name), add, raw)
					}
				case reCreateIdx.MatchString(up):
					name := strings.ToLower(reCreateIdx.FindStringSubmatch(up)[1])
					if !made[name] && growth.large(name) && !reConcur.MatchString(up) {
						add(ruleLargeIndex, name, raw)
					}
				default:
					if step != nil {
						lintStepDML(up, raw, step, add, bigExisting)
					} else {
						lintDML(up, raw, add, bigExisting)
					}
				}
			}
		}
		lintBlock(m.SQL, nil)
		for i := range m.Steps {
			lintBlock(m.Steps[i].SQL, &m.Steps[i])
			if st := m.Steps[i]; st.Backfill && (st.Batch <= 0 || st.Batch > online.MaxBatchRows || !strings.Contains(st.SQL, "<batch end>")) {
				add(ruleBackfillUnbounded, "", st.SQL)
			}
		}
		if m.Kind != "" && len(m.Steps) == 0 {
			add(ruleOnlineNoSteps, "", m.SQL)
		}
		if m.Kind == "contract" && (len(m.Needs) == 0 || m.Compat != breaking) {
			add(ruleContractNoTerms, "", "contract migration")
		}
		for n := range created {
			existing[n] = true
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].key() < out[j].key() })
	return dedupe(out)
}

// lintStepDML reads the statements of a step that write rows. Only a declared backfill may, and its statement must carry the bounds of
// a batch; any other UPDATE, DELETE or INSERT ... SELECT on a table that grows is one statement over every row.
func lintStepDML(up, raw string, step *lintStep, add func(rule, table, stmt string), bigExisting func(string) bool) {
	var found []string
	if i := reInsertSel.FindStringSubmatch(up); i != nil {
		found = append(found, strings.ToLower(i[1]), strings.ToLower(i[2]))
	}
	if u := reUpdate.FindStringSubmatch(up); u != nil {
		found = append(found, strings.ToLower(u[1]))
	}
	if d := reDelete.FindStringSubmatch(up); d != nil {
		found = append(found, strings.ToLower(d[1]))
	}
	for _, n := range found {
		if bigExisting(n) && !step.Backfill {
			add(ruleBackfillUnbounded, n, raw)
			return
		}
	}
}

// lintDML reads INSERT ... SELECT, REPLACE INTO ... SELECT, UPDATE and DELETE, also behind a WITH, for a large table that
// already exists: each is one statement in the migration's transaction over a table that can have millions of rows.
func lintDML(up, raw string, add func(rule, table, stmt string), bigExisting func(string) bool) {
	if i := reInsertSel.FindStringSubmatch(up); i != nil {
		for _, n := range []string{strings.ToLower(i[1]), strings.ToLower(i[2])} {
			if bigExisting(n) {
				add(ruleLargeRewrite, n, raw)
				return
			}
		}
	}
	if u := reUpdate.FindStringSubmatch(up); u != nil && bigExisting(strings.ToLower(u[1])) {
		add(ruleLargeRewrite, strings.ToLower(u[1]), raw)
	}
	if d := reDelete.FindStringSubmatch(up); d != nil && bigExisting(strings.ToLower(d[1])) {
		add(ruleLargeRewrite, strings.ToLower(d[1]), raw)
	}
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

// lintAlter reads one action of an ALTER TABLE of a table an earlier migration made.
func lintAlter(m lintMigration, table, action string, large bool, add func(rule, table, stmt string), raw string) {
	switch {
	case strings.HasPrefix(action, "RENAME"):
		if m.Compat == additive {
			add(ruleAdditiveBreaks, table, raw)
		}
		if large {
			add(ruleLargeRewrite, table, raw)
		}
	case strings.HasPrefix(action, "DROP COLUMN"):
		if m.Compat == additive {
			add(ruleAdditiveBreaks, table, raw)
		}
	case reTypeChange.MatchString(action), strings.Contains(action, "SET NOT NULL"):
		if m.Compat == additive {
			add(ruleAdditiveBreaks, table, raw)
		}
		if large {
			add(ruleLargeRewrite, table, raw)
		}
	case strings.HasPrefix(action, "ADD"):
		if c := reAddCons.FindStringSubmatch(action); c != nil {
			if large && !twoStep(c[1], action) {
				add(ruleLargeConstraint, table, raw)
			}
			return
		}
		c := reAddCol.FindStringSubmatch(action)
		if c == nil {
			return
		}
		def := c[1]
		if strings.Contains(def, "NOT NULL") && !strings.Contains(def, "DEFAULT") && m.Compat == additive {
			add(ruleAdditiveBreaks, table, raw)
		}
		if !large {
			return
		}
		if d := reDefault.FindStringSubmatch(def); d != nil && reVolatile.MatchString(d[1]) {
			add(ruleLargeRewrite, table, raw)
		}
		if reInlineConstraint.MatchString(def) && !strings.Contains(def, "NOT VALID") {
			add(ruleLargeConstraint, table, raw)
		}
	}
}

// twoStep says whether an ADD CONSTRAINT already has the form that does not block writes.
func twoStep(kind, action string) bool {
	switch kind {
	case "FOREIGN KEY", "CHECK":
		return strings.Contains(action, "NOT VALID")
	default:
		return strings.Contains(action, "USING INDEX")
	}
}

// registeredMigrations returns the build's migrations as the lint reads them.
func registeredMigrations() []lintMigration {
	out := make([]lintMigration, len(migrations))
	for i, m := range migrations {
		out[i] = lintMigration{Number: i + 1, Compat: m.compat, SQL: m.sql}
		if om := onlineOf(i + 1); om != nil {
			out[i].Kind, out[i].Needs = om.kind, om.needs
			for _, st := range om.steps {
				out[i].Steps = append(out[i].Steps, lintStep{Name: st.Name, RunsAs: st.RunsAs, SQL: strings.Join(st.Text, ";\n"), Backfill: st.Backfill, Batch: st.Batch})
			}
		}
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
	rename := reRenameTo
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
