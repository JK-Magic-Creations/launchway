package pipeline

import (
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"
)

const schemaFile = "../../docs/public/pipeline.schema.json"

// The schema published in docs/public is the one the parser's key lists make;
// LAUNCHWAY_UPDATE_DOCS=1 rewrites it.
func TestPublishedSchemaIsCurrent(t *testing.T) {
	want, err := json.MarshalIndent(Schema(), "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	want = append(want, '\n')
	if os.Getenv("LAUNCHWAY_UPDATE_DOCS") != "" {
		if err := os.WriteFile(schemaFile, want, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got, err := os.ReadFile(schemaFile)
	if err != nil || string(got) != string(want) {
		t.Fatalf("docs/public/pipeline.schema.json is out of date: run LAUNCHWAY_UPDATE_DOCS=1 go test ./internal/pipeline -run TestPublishedSchemaIsCurrent")
	}
}

// Every key the parser accepts in a step is in the schema, and a key it does
// not know is not.
func TestSchemaKnowsTheKeysOfSteps(t *testing.T) {
	s := Schema()
	steps := s["properties"].(obj)["steps"].(obj)["additionalProperties"].(obj)["properties"].(obj)
	for _, k := range append(append([]string{}, stepKeys...), imageKeys...) {
		if _, ok := steps[k]; !ok {
			t.Errorf("the schema lacks the step key %q", k)
		}
	}
	for _, k := range []string{"runs_on", "matrix", "runs-on"} {
		if _, ok := steps[k]; ok {
			t.Errorf("the schema accepts %q, which the parser does not", k)
		}
	}
	top := s["properties"].(obj)
	for _, k := range topKeys {
		if _, ok := top[k]; !ok || !strings.Contains(strings.Join(topKeys, " "), k) {
			t.Errorf("the schema lacks the top-level key %q", k)
		}
	}
}

// The editor schema lists every kind the parser accepts, and its help for
// when names every key a condition may hold.
func TestSchemaKindsAndWhenHelpMatchParser(t *testing.T) {
	enum := keyHelp["kind"]["enum"].([]string)
	for _, k := range []string{"step", "approval", "input", "lookup", "image", "deploy", "rollout", "rollback", "verify", "ai"} {
		found := false
		for _, e := range enum {
			found = found || e == k
		}
		if !found {
			t.Errorf("the schema's kind list lacks %q", k)
		}
		// The parser must really accept it.
		_, err := Parse([]byte("pipeline: a\nsteps:\n  s: { kind: " + k + " }\n"))
		for _, p := range problemsOfMaybe(err) {
			if strings.Contains(p.Message, "unknown kind") {
				t.Errorf("kind %q is in the schema but the parser says: %s", k, p.Message)
			}
		}
	}
	if len(enum) != 10 {
		t.Errorf("the schema lists %d kinds; the parser accepts 10", len(enum))
	}
	help := keyHelp["when"]["description"].(string)
	for _, k := range []string{"branch", "tag", "event", "input", "output", "equals", "upstream", "changed"} {
		if !strings.Contains(help, k) {
			t.Errorf("the help for when does not name %q", k)
		}
	}
}

func problemsOfMaybe(err error) Problems {
	var ps Problems
	if errors.As(err, &ps) {
		return ps
	}
	return nil
}
