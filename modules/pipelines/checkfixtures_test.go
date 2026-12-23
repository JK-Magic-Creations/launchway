package pipelines_test

import (
	"context"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/definition"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/plan"
)

// fixtures are the definition files the module ships to test its parser with, by directory.
func fixtures(t *testing.T, kind string) map[string][]byte {
	t.Helper()
	root, err := os.OpenRoot("definition/testdata/" + kind)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if cerr := root.Close(); cerr != nil {
			t.Error(cerr)
		}
	}()
	names, err := filepath.Glob("definition/testdata/" + kind + "/*.yaml")
	if err != nil || len(names) == 0 {
		t.Fatalf("no %s fixtures: %v", kind, err)
	}
	out := map[string][]byte{}
	for _, n := range names {
		data, rerr := root.ReadFile(filepath.Base(n))
		if rerr != nil {
			t.Fatal(rerr)
		}
		out[filepath.Base(n)] = data
	}
	return out
}

// Every valid definition the module ships is a text a check calls valid, with the graph the planner makes of it: the same steps, in the same
// order, with the clone step the planner adds, and the stages cover every step once.
func TestEveryValidFixtureIsCheckedAsValidWithThePlannersGraph(t *testing.T) {
	for name, data := range fixtures(t, "valid") {
		got, err := pipelines.Check(t.Context(), string(data), "", "")
		if err != nil || !got.Valid {
			t.Errorf("%s: %+v, %v", name, got.Problems, err)
			continue
		}
		parsed := definition.Parse(data, definition.Options{File: definition.DefaultPath})
		planned, perr := plan.Manual(parsed.Definition)
		if perr != nil {
			t.Fatalf("%s: %v", name, perr)
		}
		var want, have []string
		for _, n := range planned.Nodes {
			want = append(want, n.Name)
		}
		staged := 0
		for _, s := range got.Steps {
			have = append(have, s.Name)
		}
		for _, st := range got.Stages {
			staged += len(st)
		}
		if !slices.Equal(have, want) || staged != len(want) || got.Name != parsed.Definition.Name {
			t.Errorf("%s: steps %v, stages %v, name %q; the planner makes %v for %q", name, have, got.Stages, got.Name, want, parsed.Definition.Name)
		}
		for _, s := range got.Steps {
			for _, need := range s.Needs {
				if i := slices.IndexFunc(got.Steps, func(x pipelines.CheckedStep) bool { return x.Name == need }); i < 0 || got.Steps[i].Stage >= s.Stage {
					t.Errorf("%s: step %s needs %s, which is not in an earlier stage", name, s.Name, need)
				}
			}
		}
	}
}

// Every invalid definition the module ships is a text a check calls invalid, with the very problems the parser renders for it (the golden
// text of the fixture), and no graph.
func TestEveryInvalidFixtureIsCheckedWithTheProblemsTheParserRenders(t *testing.T) {
	root, err := os.OpenRoot("definition/testdata/invalid")
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if cerr := root.Close(); cerr != nil {
			t.Error(cerr)
		}
	}()
	for name, data := range fixtures(t, "invalid") {
		got, cerr := pipelines.Check(t.Context(), string(data), "", "")
		golden, rerr := root.ReadFile(strings.TrimSuffix(name, ".yaml") + ".txt")
		if cerr != nil || rerr != nil {
			t.Fatalf("%s: %v %v", name, cerr, rerr)
		}
		if got.Valid || len(got.Steps) != 0 || len(got.Problems) == 0 {
			t.Errorf("%s: valid %v, %d steps, %d problems", name, got.Valid, len(got.Steps), len(got.Problems))
		}
		if rendered := definition.Problems(got.Problems).Format(data); rendered != string(golden) {
			t.Errorf("%s: the check reports\n%s\nthe parser's golden file says\n%s", name, rendered, golden)
		}
	}
}

// A check names the definition as the planner does: by the file's own name, else the key its path gives, else the pipeline's name.
func TestACheckNamesTheDefinitionAsThePlannerDoes(t *testing.T) {
	const body = "steps:\n  build:\n    image: registry.example.com/acme/builder:1\n    run: make\n"
	for name, c := range map[string]struct{ path, pipeline, want string }{
		"a file in the folder of pipelines": {".launchway/pipelines/release.yaml", "", "release"},
		"another path takes the pipeline":   {"ci/pipeline.yaml", "payments", "payments"},
	} {
		got, err := pipelines.Check(t.Context(), body, c.path, c.pipeline)
		if err != nil || !got.Valid || got.Name != c.want {
			t.Errorf("%s: %q valid %v %v (%v)", name, got.Name, got.Valid, got.Problems, err)
		}
	}
}

// A check stops at once for a request that was already given up.
func TestACheckOfAGivenUpRequestDoesNoWork(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := pipelines.Check(ctx, "name: x", "", ""); !errors.Is(err, context.Canceled) {
		t.Errorf("a check ran for a request that was over: %v", err)
	}
}

// A check says which steps run after a failure, or always, and what they wait for.
func TestACheckSaysWhatRunsAfterAFailure(t *testing.T) {
	got, err := pipelines.Check(t.Context(), string(fixtures(t, "valid")["after.yaml"]), "", "")
	if err != nil || !got.Valid {
		t.Fatalf("%+v, %v", got.Problems, err)
	}
	after := map[string]string{}
	for _, s := range got.Steps {
		if s.After != "" {
			after[s.Name] = s.After + " " + strings.Join(s.Needs, ",") + " " + s.Condition
		}
	}
	want := map[string]string{"tell": "failed lint,test ", "clean": "always publish flight.branch == 'main'", "only-build": "failed build "}
	if !maps.Equal(after, want) {
		t.Errorf("%v, want %v", after, want)
	}
}
