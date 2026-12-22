package definition

import (
	"bytes"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"
)

func fuzzSeeds() []string {
	return []string{
		"", "\x00", "\xff\xfe", "&a [*a]", "a: &a\n  b: *a\n", "{", "[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[",
		"pipeline: a\nsteps:\n  a: { image: registry.example/t:1, run: x, needs: [a] }\n",
		"pipeline: a\nsteps:\n  a: { image: registry.example/t:1, run: x, needs: [b] }\n  b: { image: registry.example/t:1, run: x, needs: [a] }\n",
		"pipeline: a\nsteps:\n  a: { image: registry.example/t:1, run: x, when: { if: \"flight.branch == 'a' && flight[\" } }\n",
		"pipeline: a\nsteps:\n  a: { image: \"registry.example/t@sha256:" + strings.Repeat("0", 64) + "\", run: x, env: { A: ${{ x }} } }\n",
		"pipeline: a\n<<: *x\nsteps: !!map {}\n",
		"---\n---\n",
		"pipeline: a\nsteps:\n  a:\n\timage: x\n",
	}
}

// The parser reads text that anyone with push access controls. Whatever the text, it gives a definition or
// problems, never a panic, a hang, or both or neither; every problem points inside the file and says what is
// wrong; and a definition it gives holds what the rules promise. `go test` runs the seeds and any input saved
// under testdata/fuzz; `go test -fuzz FuzzParse` mutates them.
func FuzzParse(f *testing.F) {
	for _, name := range fixtureNames(f, "testdata/*/*.yaml") {
		f.Add(readFixture(f, name))
	}
	for _, s := range fuzzSeeds() {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		r := Parse(data, Options{File: DefaultPath})
		if hasErr := r.Err() != nil; hasErr == (r.Definition != nil) {
			t.Fatalf("errors: %v, definition: %v", hasErr, r.Definition != nil)
		}
		checkProblems(t, r.Problems, data)
		if r.Definition == nil {
			return
		}
		checkDefinition(t, r.Definition)
		checkRoundTrip(t, r.Definition, Parse(data, Options{File: DefaultPath}).Definition)
	})
}

// checkProblems holds every problem to what a problem promises.
func checkProblems(t *testing.T, ps Problems, data []byte) {
	t.Helper()
	lines := splitLines(string(data))
	for i, p := range ps {
		checkProblem(t, p, lines)
		if i > 0 && ps[i-1].Line > p.Line {
			t.Fatalf("problems are not in order of position")
		}
	}
	_ = ps.Format(data)
}

// checkProblem holds one problem to what a problem promises: it is complete, and its position is inside its line.
func checkProblem(t *testing.T, p Problem, lines []string) {
	t.Helper()
	if p.Code == "" || p.Message == "" || p.File != DefaultPath || (p.Severity != SeverityError && p.Severity != SeverityWarning) {
		t.Fatalf("an incomplete problem: %+v", p)
	}
	if p.Line == 0 && p.Column != 0 {
		t.Fatalf("a column without a line: %+v", p)
	}
	if p.Line < 0 || p.Line > len(lines) {
		t.Fatalf("a position outside the file (%d lines): %+v", len(lines), p)
	}
	if p.Line > 0 && (p.Column < 1 || p.Column > utf8.RuneCountInString(lines[p.Line-1])+1) {
		t.Fatalf("a column outside its line: %+v", p)
	}
	if !utf8.ValidString(p.Message + p.Suggestion + p.Path) {
		t.Fatalf("a problem holds text that is not valid UTF-8: %+v", p)
	}
}

// checkRoundTrip holds a definition to being the same when read twice and when stored and read back.
func checkRoundTrip(t *testing.T, d, again *Definition) {
	t.Helper()
	a, b := mustJSON(t, d), mustJSON(t, again)
	if !bytes.Equal(a, b) {
		t.Fatal("reading the same text twice gave two definitions")
	}
	back, err := Decode(a)
	if err != nil {
		t.Fatalf("the definition does not read back: %v", err)
	}
	if !bytes.Equal(a, mustJSON(t, back)) {
		t.Fatal("the definition changed on a round trip")
	}
	if kind, _ := findSecret(string(a)); kind != "" {
		t.Fatalf("a credential reached the definition: %s", kind)
	}
}

// checkDefinition holds a definition to what the rules promise.
func checkDefinition(t *testing.T, d *Definition) {
	t.Helper()
	lim := DefaultLimits()
	if d.Schema < 1 || d.Schema > SchemaVersion || !pipelineNameRe.MatchString(d.Name) {
		t.Fatalf("bad header: %+v", d)
	}
	if len(d.Steps) == 0 || len(d.Steps) > lim.Steps {
		t.Fatalf("%d steps", len(d.Steps))
	}
	index := map[string]bool{}
	for _, s := range d.Steps {
		if index[s.Name] || !stepNameRe.MatchString(s.Name) || s.Name == "gate" {
			t.Fatalf("bad or repeated step name %q", s.Name)
		}
		index[s.Name] = true
	}
	for _, s := range d.Steps {
		checkStep(t, s, index, lim)
	}
	checkNoLoop(t, d)
}

func checkStep(t *testing.T, s Step, index map[string]bool, lim Limits) {
	t.Helper()
	checkStepBasics(t, s, lim)
	if s.Needs == nil || s.Env == nil || s.Secrets == nil || s.Artifacts == nil {
		t.Fatalf("a list is null in step %s", s.Name)
	}
	if !slices.IsSorted(s.Needs) {
		t.Fatalf("needs are not sorted: %v", s.Needs)
	}
	for _, n := range s.Needs {
		if !index[n] || n == s.Name {
			t.Fatalf("step %s needs %q", s.Name, n)
		}
	}
	checkStepVariables(t, s)
	if s.When != nil && (s.When.If == "" || s.When.Language < 1) {
		t.Fatalf("a condition without text or language: %+v", s.When)
	}
}

func checkStepBasics(t *testing.T, s Step, lim Limits) {
	t.Helper()
	img := s.Image
	if s.Kind != "" {
		if img != (Image{}) || s.Run != "" {
			t.Fatalf("a step of kind %s that has an image or commands: %+v", s.Kind, s)
		}
		return
	}
	if img.Registry == "" || img.Repository == "" || (img.Tag == "" && img.Digest == "") || img.Pinned != (img.Digest != "") {
		t.Fatalf("an image that is not pinned or pinnable: %+v", img)
	}
	if strings.TrimSpace(s.Run) == "" {
		t.Fatalf("step %s has no commands", s.Name)
	}
	if s.TimeoutSeconds < int(lim.MinTimeout.Seconds()) || s.TimeoutSeconds > int(lim.MaxTimeout.Seconds()) {
		t.Fatalf("timeout %d", s.TimeoutSeconds)
	}
}

func checkStepVariables(t *testing.T, s Step) {
	t.Helper()
	for name := range s.Env {
		if !envNameRe.MatchString(name) || strings.HasPrefix(strings.ToUpper(name), "LAUNCHWAY_") {
			t.Fatalf("bad variable %q", name)
		}
		if _, both := s.Secrets[name]; both {
			t.Fatalf("%s is both a variable and a secret", name)
		}
	}
	for name, ref := range s.Secrets {
		if !envNameRe.MatchString(name) || ref.Store == "" || ref.Key == "" {
			t.Fatalf("bad secret reference %q: %+v", name, ref)
		}
	}
}

// checkNoLoop holds that every step can be put after the ones it needs.
func checkNoLoop(t *testing.T, d *Definition) {
	t.Helper()
	done := map[string]bool{}
	for progress := true; progress && len(done) < len(d.Steps); {
		progress = false
		for _, s := range d.Steps {
			if done[s.Name] || slices.ContainsFunc(s.Needs, func(n string) bool { return !done[n] }) {
				continue
			}
			done[s.Name], progress = true, true
		}
	}
	if len(done) != len(d.Steps) {
		t.Fatal("the steps need each other in a loop")
	}
}

func FuzzFlightReads(f *testing.F) {
	for _, s := range []string{"flight.branch", "'flight.x' + flight.y", `r'a\' + flight["z"]`, "flight // flight.x\n.y", "'''", "\"", "flight.?", "flight[", "flight ["} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, text string) {
		for _, r := range flightReads(text) {
			if r.line < 1 || r.column < 1 || (r.key == "") != r.bad {
				t.Fatalf("bad read %+v in %q", r, text)
			}
		}
		_, _ = text, flightKeyProblems(text)
	})
}
