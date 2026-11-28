package pipeline

import (
	"encoding/json"
	"errors"
	"os"
	"regexp"
	"slices"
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

// parserKinds reads the step kinds out of the parser's own "unknown kind"
// message, so that no list is repeated in a test.
func parserKinds(t *testing.T) []string {
	t.Helper()
	_, err := Parse([]byte("pipeline: a\nsteps:\n  s: { kind: zzz }\n"))
	m := regexp.MustCompile(`use ([^"\n]*)`).FindStringSubmatch(err.Error())
	if m == nil {
		t.Fatalf("cannot read the kinds from: %v", err)
	}
	return strings.Split(strings.Replace(m[1], " or ", ", ", 1), ", ")
}

// The editor schema lists every kind the parser accepts, and its help for
// when names every key a condition may hold.
func TestSchemaKindsAndWhenHelpMatchParser(t *testing.T) {
	enum := keyHelp["kind"]["enum"].([]string)
	kinds := parserKinds(t)
	if len(kinds) < 10 {
		t.Fatalf("read only %v from the parser", kinds)
	}
	for _, k := range kinds {
		if !slices.Contains(enum, k) {
			t.Errorf("the schema's kind list lacks %q", k)
		}
	}
	for _, e := range enum {
		if !slices.Contains(kinds, e) {
			t.Errorf("the schema lists kind %q, which the parser does not name", e)
		}
	}
	help := keyHelp["when"]["description"].(string)
	for _, k := range []string{"branch", "tag", "event", "input", "output", "equals", "upstream", "changed"} {
		if !strings.Contains(help, k) {
			t.Errorf("the help for when does not name %q", k)
		}
	}
}

// Every key the parser accepts in a step of any kind is in the schema, so an
// editor never flags a valid step.
func TestSchemaHasEveryKeyOfEveryKind(t *testing.T) {
	steps := Schema()["properties"].(obj)["steps"].(obj)["additionalProperties"].(obj)["properties"].(obj)
	re := regexp.MustCompile(`expected one of: ([^)\n]*)`)
	for _, kind := range parserKinds(t) {
		_, err := Parse([]byte("pipeline: a\nsteps:\n  s: { kind: " + kind + ", zzzzzzzz: 1 }\n"))
		if err == nil {
			t.Fatalf("%s: the probe key was accepted", kind)
		}
		found := false
		for _, m := range re.FindAllStringSubmatch(err.Error(), -1) {
			found = true
			for _, k := range strings.Split(m[1], ", ") {
				if _, ok := steps[k]; !ok {
					t.Errorf("kind %s: the parser accepts %q but the schema lacks it", kind, k)
				}
			}
		}
		if !found {
			t.Errorf("kind %s: no key list in %v", kind, err)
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
