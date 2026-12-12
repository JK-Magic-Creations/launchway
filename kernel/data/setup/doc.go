// Package setup holds the SQL that prepares a database for the three logins of the data layer. An operator (the
// chart's setup job, a test helper) renders each script with the names of the logins, which are configuration and
// not part of the scripts, and runs, as the database's administrator after the three logins exist and before the
// first migration, access.sql and then database.sql.
package setup

import (
	"embed"
	"fmt"
	"regexp"
	"strings"
)

// Files holds the setup scripts, plain .sql files with placeholders ({{.Owner}}, {{.App}}, {{.Read}}, {{.Schema}} and
// {{.Index}}) for the names of the logins and of the schema, and two for the pinned list of the tables that only grow
// ({{.AppendOnly}}, all of them, and {{.Erased}}, those whose rows of a deleted Organization are removed; see AppendOnly).
//
//go:embed *.sql
var Files embed.FS

// Access is the script that says who may use the database at all and sets the limits of the logins. It sets rights of
// the database itself, which a database cloned from a template does not inherit, so it runs on every database.
const Access = "access.sql"

// Database is the script that prepares one database: the owner login may create what it migrates, the application
// and read logins may only use it, and a trigger, in a schema only the administrator owns, refuses any DDL from them.
const Database = "database.sql"

// Grants is the script the migration runner runs after each migration of a source, for the schema of that source.
const Grants = "grants.sql"

// Ledger is the script of the rights only the kernel's own schema has (the ledger, the functions the application runs). It follows Grants for the
// kernel's own schema, the one that holds the ledger.
const Ledger = "ledger.sql"

// Schema is the script that makes the schema of a source, and DropIndex the one that drops an index a failed build left.
const (
	Schema    = "schema.sql"
	DropIndex = "drop_index.sql"
)

// Logins names the three database logins.
type Logins struct {
	// Owner migrates and owns every table.
	Owner string
	// App is what the server connects as: it reads and writes rows and runs no DDL.
	App string
	// Read only reads rows.
	Read string
}

func identifier() *regexp.Regexp { return regexp.MustCompile(`^[a-z][a-z0-9_]{0,39}$`) }

// Validate refuses names that are not plain lower-case identifiers (the scripts write them without quoting) and
// names that are not three different logins.
func (l Logins) Validate() error {
	for _, n := range []string{l.Owner, l.App, l.Read} {
		if !identifier().MatchString(n) {
			return fmt.Errorf("setup: login name %q is not lower-case words joined by underscores", n)
		}
	}
	if l.Owner == l.App || l.Owner == l.Read || l.App == l.Read {
		return fmt.Errorf("setup: the owner, application and read logins are three different logins")
	}
	return nil
}

// Vars are the names a script about one schema (and perhaps one index in it) is filled in with.
type Vars struct {
	Schema string
	Index  string
}

// Render fills in a script with the names of the logins and the names in vars.
func Render(name string, l Logins, vars Vars) (string, error) {
	if err := l.Validate(); err != nil {
		return "", err
	}
	for _, n := range []string{vars.Schema, vars.Index} {
		if n != "" && !identifier().MatchString(n) {
			return "", fmt.Errorf("setup: name %q is not lower-case words joined by underscores", n)
		}
	}
	text, err := Files.ReadFile(name)
	if err != nil {
		return "", fmt.Errorf("setup: %w", err)
	}
	all, erased := appendOnlyArrays()
	out := strings.NewReplacer("{{.Owner}}", l.Owner, "{{.App}}", l.App, "{{.Read}}", l.Read,
		"{{.Schema}}", vars.Schema, "{{.Index}}", vars.Index, "{{.AppendOnly}}", all, "{{.Erased}}", erased).Replace(string(text))
	if i := strings.Index(out, "{{"); i >= 0 {
		return "", fmt.Errorf("setup: %s holds a placeholder that nothing fills in: %.20s", name, out[i:])
	}
	return out, nil
}
