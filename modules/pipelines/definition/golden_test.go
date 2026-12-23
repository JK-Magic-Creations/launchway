package definition

import (
	"bytes"
	"errors"
	"flag"
	"path/filepath"
	"strings"
	"testing"
)

// update rewrites the golden files: go test ./modules/pipelines/definition -update. Review the diff.
var update = flag.Bool("update", false, "rewrite the golden files")

func golden(t *testing.T, name string, got []byte) {
	t.Helper()
	if *update {
		if err := openRoot(t, ".").WriteFile(name, got, 0o600); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := openRoot(t, ".").ReadFile(name)
	if err != nil {
		t.Fatalf("%v (run with -update to write it)", err)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("%s differs from what the parser gives:\n--- got\n%s\n--- want\n%s", name, got, want)
	}
}

func TestNormalizedDefinitionsMatchTheirGoldenFiles(t *testing.T) {
	goldenDefinitions(t, "testdata/valid/*.yaml", Parse, SchemaVersion)
}

// The files under testdata/held use what is written ahead of what runs it: the platform refuses them, and their
// normalized form is held here so that the slice that runs a setting finds it as it was.
func TestTheNormalizedFormOfWhatIsNotRunYet(t *testing.T) {
	goldenDefinitions(t, "testdata/held/*.yaml", openParse, heldSchema)
	for _, f := range fixtureNames(t, "testdata/held/*.yaml") {
		data := readFixture(t, f)
		refusedAsNotYet(t, string(data))
		// a stored form that holds such a setting is not read, so nothing runs it with the setting left out
		if _, err := Decode(mustJSON(t, openParse(data, Options{File: DefaultPath}).Definition)); !errors.Is(err, ErrNewerSchema) {
			t.Errorf("%s: Decode gave %v", f, err)
		}
	}
}

func goldenDefinitions(t *testing.T, pattern string, parse func([]byte, Options) Result, newest int) {
	t.Helper()
	files := fixtureNames(t, pattern)
	if len(files) == 0 {
		t.Fatal("no fixtures")
	}
	for _, f := range files {
		t.Run(strings.TrimSuffix(filepath.Base(f), ".yaml"), func(t *testing.T) {
			data := readFixture(t, f)
			r := parse(data, Options{File: DefaultPath})
			if r.Definition == nil || len(blocking(r.Problems)) != 0 {
				t.Fatalf("a valid fixture was refused:\n%s", r.Problems.Format(data))
			}
			out := mustJSON(t, r.Definition)
			golden(t, strings.TrimSuffix(f, ".yaml")+".json", out)
			// the stored form reads back to the same definition
			back, err := decode(out, newest)
			if err != nil {
				t.Fatal(err)
			}
			again, err := back.JSON()
			if err != nil || !bytes.Equal(again, out) {
				t.Errorf("the JSON form did not survive a round trip (%v)", err)
			}
		})
	}
}

func TestTheSameMeaningGivesTheSameBytes(t *testing.T) {
	read := func(name string) []byte {
		r := Parse(readFixture(t, name), Options{File: DefaultPath})
		if r.Definition == nil {
			t.Fatalf("%s: %v", name, r.Problems)
		}
		return mustJSON(t, r.Definition)
	}
	if !bytes.Equal(read("testdata/valid/full.yaml"), read("testdata/valid/reordered.yaml")) {
		t.Fatal("keys in another order, other quoting and flow style gave another definition")
	}
}

func TestRefusedFilesMatchTheirRenderedProblems(t *testing.T) {
	files := fixtureNames(t, "testdata/invalid/*.yaml")
	if len(files) == 0 {
		t.Fatal("no invalid fixtures")
	}
	for _, f := range files {
		t.Run(strings.TrimSuffix(filepath.Base(f), ".yaml"), func(t *testing.T) {
			data := readFixture(t, f)
			r := Parse(data, Options{File: DefaultPath})
			if r.Definition != nil || r.Err() == nil {
				t.Fatal("an invalid fixture was accepted")
			}
			golden(t, strings.TrimSuffix(f, ".yaml")+".txt", []byte(r.Problems.Format(data)))
		})
	}
}

func TestProblemsPrintWithTheLineAndAMark(t *testing.T) {
	src := "pipeline: a\nsteps:\n  s:\n    image: registry.example/t:1\n    run: x\n    colour: blue\n"
	r := parseText(src)
	got := r.Problems.Format([]byte(src))
	if !strings.Contains(got, "  6 |     colour: blue\n    |     ^^^^^^\n") {
		t.Fatalf("got:\n%s", got)
	}
	if !strings.HasPrefix(got, ".launchway/pipeline.yaml:6:5: steps.s.colour: ") {
		t.Fatalf("got:\n%s", got)
	}
}

func TestProblemsAreJSON(t *testing.T) {
	r := parseText("pipeline: a\nsteps:\n  s: { image: alpine, run: x }\n")
	out, err := marshal(r.Problems)
	if err != nil {
		t.Fatal(err)
	}
	for _, part := range []string{`"severity": "error"`, `"code": "image_invalid"`, `"file": ".launchway/pipeline.yaml"`, `"line": 3`, `"column": 15`, `"path": "steps.s.image"`} {
		if !strings.Contains(string(out), part) {
			t.Errorf("missing %s in %s", part, out)
		}
	}
}
