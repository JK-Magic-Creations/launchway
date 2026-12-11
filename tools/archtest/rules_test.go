// Package archtest holds the architecture tests: the import rules, the banned
// calls, the tolerated-list check and the pipeline check. Each gate runs on
// the repository and on fixtures that prove it refuses a violation.
package archtest

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
)

// rule is one banned thing, read from quality/rules.json.
type rule struct {
	ID      string   `json:"id"`
	Kind    string   `json:"kind"`
	Targets []string `json:"targets"`
	Scope   string   `json:"scope"`
	Home    []string `json:"home"`
	MainOK  bool     `json:"main_ok"`
	Reason  string   `json:"reason"`
	Use     string   `json:"use"`
}

type ruleFile struct {
	Bans []rule `json:"bans"`
}

var knownKinds = map[string]bool{
	"import": true, "ref": true, "complit": true, "errtext": true, "gostmt": true,
	"comment": true, "skip": true, "dotimport": true, "identwords": true,
}

var knownScopes = map[string]bool{"code": true, "tests": true, "all": true}

// loadRules reads and validates the rules file. Unknown fields are refused, so
// a list of tolerated offenders cannot be added to it.
func loadRules(path string) ([]rule, error) {
	data, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		return nil, fmt.Errorf("read rules: %w", err)
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var file ruleFile
	if err := dec.Decode(&file); err != nil {
		return nil, fmt.Errorf("decode rules: %w", err)
	}
	if err := validateRules(file.Bans); err != nil {
		return nil, err
	}
	return file.Bans, nil
}

func validateRules(rules []rule) error {
	seen := map[string]bool{}
	for _, r := range rules {
		switch {
		case r.ID == "" || seen[r.ID]:
			return fmt.Errorf("rule id %q is empty or repeated", r.ID)
		case !knownKinds[r.Kind]:
			return fmt.Errorf("rule %s: unknown kind %q", r.ID, r.Kind)
		case !knownScopes[r.Scope]:
			return fmt.Errorf("rule %s: unknown scope %q", r.ID, r.Scope)
		case r.Reason == "" || r.Use == "":
			return fmt.Errorf("rule %s: reason and use are required", r.ID)
		}
		seen[r.ID] = true
	}
	return nil
}

func repoRules(t *testing.T) []rule {
	t.Helper()
	rules, err := loadRules(filepath.Join(testlib.Root(t), "quality", "rules.json"))
	if err != nil {
		t.Fatal(err)
	}
	return rules
}

func TestRulesFileIsValid(t *testing.T) {
	if len(repoRules(t)) == 0 {
		t.Fatal("the rules file holds no rules")
	}
}

func TestRulesFileRefusesTolerance(t *testing.T) {
	dir := t.TempDir()
	cases := map[string]string{
		"offenders":  `{"bans":[{"id":"a","kind":"ref","scope":"all","reason":"r","use":"u","offenders":{"x.go":1}}]}`,
		"unknown":    `{"bans":[{"id":"a","kind":"nothing","scope":"all","reason":"r","use":"u"}]}`,
		"scope":      `{"bans":[{"id":"a","kind":"ref","scope":"some","reason":"r","use":"u"}]}`,
		"no reason":  `{"bans":[{"id":"a","kind":"ref","scope":"all"}]}`,
		"repeated":   `{"bans":[{"id":"a","kind":"ref","scope":"all","reason":"r","use":"u"},{"id":"a","kind":"ref","scope":"all","reason":"r","use":"u"}]}`,
		"not json":   `{`,
		"extra root": `{"bans":[],"baseline":{}}`,
	}
	for name, body := range cases {
		path := filepath.Join(dir, name+".json")
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := loadRules(path); err == nil {
			t.Errorf("%s: the rules file was accepted", name)
		}
	}
	if _, err := loadRules(filepath.Join(dir, "missing.json")); err == nil {
		t.Error("a missing rules file was accepted")
	}
}
