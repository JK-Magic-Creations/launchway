package migcheck

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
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
}

var qualifiedName = regexp.MustCompile(`^[a-z][a-z0-9_]*\.[a-z][a-z0-9_]*$`)

// LoadRules reads the "migrations" object of the rules file. An unknown field is refused, so the list cannot grow a
// second kind of exemption.
func LoadRules(path string) (Rules, error) {
	data, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		return Rules{}, fmt.Errorf("read rules: %w", err)
	}
	return ParseRules(path, data)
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
		case !qualifiedName.MatchString(g.Table):
			return fmt.Errorf("global table %q is not schema.table in lower case", g.Table)
		case g.Reason == "":
			return fmt.Errorf("global table %s has no reason", g.Table)
		case seen[g.Table]:
			return fmt.Errorf("global table %s is listed twice", g.Table)
		}
		seen[g.Table] = true
	}
	return nil
}

func (r Rules) isGlobal(table string) bool {
	for _, g := range r.GlobalTables {
		if g.Table == table {
			return true
		}
	}
	return false
}
