package migcheck

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// GlobalTable is a table that belongs to the installation, not to an Organization, with the reason it is exempt
// from the Organization column and the row-level security that goes with it.
type GlobalTable struct {
	Table  string `json:"table"`
	Reason string `json:"reason"`
}

// Rules is the part of quality/rules.json the migration check reads.
type Rules struct {
	// ScopeColumn is the name of the Organization column.
	ScopeColumn string `json:"scope_column"`
	// GlobalTables is the short, explicit list of tables with no Organization.
	GlobalTables []GlobalTable `json:"global_tables"`
	// UnscopedIndexes lists the indexes of a table of an Organization that do not lead with the Organization column,
	// each with the reason. The list is short and pinned by a test.
	UnscopedIndexes []UnscopedIndex `json:"unscoped_indexes"`
	// KernelStatements is the short list of extra kinds of statement the kernel's own migrations may hold, each with
	// the reason. Modules may not use them.
	KernelStatements []KernelStatement `json:"kernel_statements"`
	// QueryDirs lists the directories of query files that may call more than the application's list of functions, each with
	// its kind ("system": catalogue reads and the migration lock; "tenancy": the system's and the binding of an Organization; "idempotency": the idempotency keys of the API part, a walled table of the kernel's schema read with application functions only; "directory": the identity part's tables of the installation, named in a list and read with application functions only; "unitcheck": the end of a unit of work, which reads the catalogue and the transaction's own mark of the tables it wrote; "fixture": the test fixture) and the reason.
	QueryDirs []QueryDir `json:"query_dirs"`
	// WrappedKeyTables lists the tables that may hold a column of wrapped keys (enc=wrapped), each with the reason. The list is
	// pinned by a test.
	WrappedKeyTables []WrappedKeyTable `json:"wrapped_key_tables"`
	// Stores are the kinds of stored object registered in the file quality/stores.json beside the rules (LoadRules reads it).
	Stores []StoreKind `json:"-"`
}

// UnscopedIndex is an index, as schema.name, that may start with another column, with the reason.
type UnscopedIndex struct {
	Index  string `json:"index"`
	Reason string `json:"reason"`
}

// KernelStatement is a kind of statement only the kernel's own migrations may hold.
type KernelStatement struct {
	Statement string `json:"statement"`
	Reason    string `json:"reason"`
}

// QueryDir is a directory of query files that may call more than the application may, with the reason.
type QueryDir struct {
	Dir    string `json:"dir"`
	Out    string `json:"out"`
	Kind   string `json:"kind"`
	Reason string `json:"reason"`
	// Tables is the allow-list of a directory of the "idempotency" or "directory" kind, and of a "system" directory that gives one:
	// the only tables its queries may name, each with what they may do to it. A query that names another table, or does more to
	// one, is refused.
	Tables []QueryTable `json:"tables"`
}

// QueryTable is a table a directory of queries may use, as schema.name, with the statements it may run on it and the reason.
type QueryTable struct {
	Table  string   `json:"table"`
	Ops    []string `json:"ops"`
	Reason string   `json:"reason"`
}

func qualifiedName() *regexp.Regexp { return regexp.MustCompile(`^[a-z][a-z0-9_]*\.[a-z][a-z0-9_]*$`) }

// LoadRules reads the "migrations" object of the rules file. An unknown field is refused, so the list cannot grow a
// second kind of exemption.
func LoadRules(path string) (Rules, error) {
	data, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		return Rules{}, fmt.Errorf("read rules: %w", err)
	}
	rules, err := ParseRules(path, data)
	if err != nil {
		return rules, err
	}
	rules.Stores, err = LoadStores(filepath.Join(filepath.Dir(path), "stores.json"))
	return rules, err
}

// ParseRules reads the "migrations" object out of the text of a rules file; name is used in messages.
func ParseRules(name string, data []byte) (Rules, error) {
	var file struct {
		Bans       json.RawMessage `json:"bans"`
		Migrations json.RawMessage `json:"migrations"`
	}
	if err := json.Unmarshal(data, &file); err != nil {
		return Rules{}, fmt.Errorf("decode rules: %w", err)
	}
	if len(file.Migrations) == 0 {
		return Rules{}, fmt.Errorf("%s has no \"migrations\" section", name)
	}
	dec := json.NewDecoder(bytes.NewReader(file.Migrations))
	dec.DisallowUnknownFields()
	var rules Rules
	if err := dec.Decode(&rules); err != nil {
		return Rules{}, fmt.Errorf("decode the migrations rules: %w", err)
	}
	return rules, rules.validate()
}

func (r Rules) validate() error {
	if r.ScopeColumn == "" {
		return fmt.Errorf("the migrations rules name no scope_column")
	}
	seen := map[string]bool{}
	for _, g := range r.GlobalTables {
		switch {
		case !qualifiedName().MatchString(g.Table):
			return fmt.Errorf("global table %q is not schema.table in lower case", g.Table)
		case g.Reason == "":
			return fmt.Errorf("global table %s has no reason", g.Table)
		case seen[g.Table]:
			return fmt.Errorf("global table %s is listed twice", g.Table)
		}
		seen[g.Table] = true
	}
	return r.validateLists()
}

// validateLists reads the lists after the global tables: each entry has its name and a reason.
func (r Rules) validateLists() error {
	for _, u := range r.UnscopedIndexes {
		if !qualifiedName().MatchString(u.Index) || u.Reason == "" {
			return fmt.Errorf("an unscoped index needs its schema.name and a reason")
		}
	}
	for _, k := range r.KernelStatements {
		if k.Statement == "" || k.Reason == "" {
			return fmt.Errorf("a kernel statement needs its kind and a reason")
		}
	}
	for _, d := range r.QueryDirs {
		if err := d.validate(); err != nil {
			return err
		}
	}
	for _, w := range r.WrappedKeyTables {
		if !qualifiedName().MatchString(w.Table) || w.Reason == "" {
			return fmt.Errorf("a table of wrapped keys needs its schema.table and a reason")
		}
	}
	return nil
}

func (r Rules) kernelMay(statement string) bool {
	for _, k := range r.KernelStatements {
		if k.Statement == statement {
			return true
		}
	}
	return false
}

func (r Rules) isGlobal(table string) bool {
	for _, g := range r.GlobalTables {
		if g.Table == table {
			return true
		}
	}
	return false
}

func (r Rules) isUnscopedIndex(index string) bool {
	for _, u := range r.UnscopedIndexes {
		if u.Index == index {
			return true
		}
	}
	return false
}

// kindOfDir returns the kind of a directory of query files: "application" unless the rules list it.
func (r Rules) kindOfDir(dir string) string {
	for _, d := range r.QueryDirs {
		if d.Dir == dir {
			return d.Kind
		}
	}
	return "application"
}

// validate binds a kind to the places it may live: the fixture's queries and generated code under internal/testlib, the
// system's generated code under the data layer, the tenancy part or the migration check.
func (d QueryDir) validate() error {
	if d.Dir == "" || d.Out == "" || d.Reason == "" {
		return fmt.Errorf("a query directory needs its queries path, its output path and a reason")
	}
	var homes []string
	switch d.Kind {
	case "fixture":
		homes = []string{"internal/testlib/"}
	case "system":
		homes = []string{"kernel/blob/", "kernel/crypt/", "kernel/data/", "kernel/jobs/", "kernel/profile/", "kernel/projects/", "kernel/records/", "tools/migcheck/"}
	case "tenancy":
		homes = []string{"kernel/tenancy/"}
	case "idempotency":
		homes = []string{"kernel/api/"}
	case "directory":
		homes = []string{"kernel/access/"}
	case "unitcheck":
		homes = []string{"kernel/work/"}
	default:
		return fmt.Errorf("query directory %s has kind %q: system, tenancy, idempotency, directory, unitcheck or fixture", d.Dir, d.Kind)
	}
	if err := d.validateTables(); err != nil {
		return err
	}
	for _, p := range []string{d.Dir, d.Out} {
		if !slices.ContainsFunc(homes, func(h string) bool { return strings.HasPrefix(p, h) }) {
			return fmt.Errorf("query directory %s of kind %s: %s must be under %s", d.Dir, d.Kind, p, strings.Join(homes, " or "))
		}
	}
	return nil
}

// listed says whether a directory of this kind must name the tables its queries may use, and may use no other.
func listed(kind string) bool { return kind == "idempotency" || kind == "directory" }

// validateTables reads the allow-list of tables: a directory of the "idempotency" or "directory" kind has one, a directory of the
// "system" kind may have one and is then held to it, and no other kind has one.
func (d QueryDir) validateTables() error {
	switch {
	case listed(d.Kind) && len(d.Tables) == 0:
		return fmt.Errorf("query directory %s of kind %s needs the list of the tables it may use", d.Dir, d.Kind)
	case !listed(d.Kind) && d.Kind != "system" && len(d.Tables) > 0:
		return fmt.Errorf("query directory %s has a list of tables, which only the idempotency, directory and system kinds have", d.Dir)
	case d.Tables != nil && len(d.Tables) == 0:
		return fmt.Errorf("query directory %s has an empty list of tables", d.Dir)
	}
	for _, t := range d.Tables {
		if !qualifiedName().MatchString(t.Table) || t.Reason == "" || len(t.Ops) == 0 {
			return fmt.Errorf("query directory %s: a table needs its schema.name, the statements allowed on it and a reason", d.Dir)
		}
		for _, op := range t.Ops {
			if !slices.Contains([]string{"select", "insert", "update", "delete"}, op) {
				return fmt.Errorf("query directory %s: table %s allows %q, which is not select, insert, update or delete", d.Dir, t.Table, op)
			}
		}
	}
	return nil
}

// dirOf returns the entry for a directory of queries, if the rules list it.
func (r Rules) dirOf(dir string) (QueryDir, bool) {
	for _, d := range r.QueryDirs {
		if d.Dir == dir {
			return d, true
		}
	}
	return QueryDir{}, false
}
