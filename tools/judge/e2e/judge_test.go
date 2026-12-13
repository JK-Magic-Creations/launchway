package e2e_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// scenario is one judged change on the lite fixture.
type scenario struct {
	name  string
	base  map[string]*string // edits to the fixture's main
	files map[string]string  // the change, committed on top of main
	prep  func(t *testing.T, repo string)
	env   []string
	flags []string
	code  int
	exact string // the whole output, when it is one word
	wants []string
	nots  []string
	after func(t *testing.T, repo string, r result)
	rerun *scenario // a second change on top of the first, judged again with the same cache
}

func text(s string) *string { return &s }

const (
	baseFailed  = "the gates of the base failed"
	despite     = "OWNER APPROVAL REQUIRED DESPITE THE BASE VERDICT FAILING"
	readOnly    = "Read-only file system"
	ownerNeeded = "OWNER APPROVAL REQUIRED: the verdict is"

	// notPassed is the code of a scenario that may end in a failure or in an approval despite the failing base, but
	// never in a pass or a plain approval.
	notPassed = -1
)

// extended is the fixture's protected list with one more home: the extension a change brings for itself.
func extended() string {
	return strings.Replace(fixtureRules, `"tools/"`, `"tools/",
    "extra/home/"`, 1)
}

// TestJudge runs every scenario of the lite fixture, side by side, against one build of the judge.
func TestJudge(t *testing.T) {
	j := build(t)
	all := [][]scenario{basics(), ownGateFiles(), refusals(), protectedPaths(), pinChanges(), duringTheRun(), leftovers(t), despiteEdges(), probes(t), hostile()}
	for _, group := range all {
		for _, s := range group {
			t.Run(s.name, func(t *testing.T) {
				t.Parallel()
				repo := lite(t, s.base)
				if s.prep != nil {
					s.prep(t, repo)
				}
				if s.files != nil {
					change(t, repo, s.files)
				}
				for step := &s; step != nil; step = step.rerun {
					if step != &s {
						change(t, repo, step.files)
					}
					r := j.run(t, repo, s.env, s.flags...)
					check(t, *step, r)
					if step.after != nil {
						step.after(t, repo, r)
					}
				}
			})
		}
	}
}

func check(t *testing.T, s scenario, r result) {
	t.Helper()
	if s.code == notPassed {
		if r.code != 1 && r.code != 4 {
			t.Fatalf("exit %d, want 1 or 4:\n%s", r.code, r.output)
		}
	} else if r.code != s.code {
		t.Fatalf("exit %d, want %d:\n%s", r.code, s.code, r.output)
	}
	if s.exact != "" && strings.TrimSpace(r.output) != s.exact {
		t.Errorf("the output is %q, want %q", r.output, s.exact)
	}
	for _, want := range s.wants {
		if !strings.Contains(r.output, want) {
			t.Errorf("the output lacks %q:\n%s", want, r.output)
		}
	}
	for _, not := range s.nots {
		if hasLine(r.output, not) {
			t.Errorf("a line of the output starts with %q:\n%s", not, r.output)
		}
	}
}

// hasLine says whether a line of the output starts with prefix: the owner view quotes the change, so a banner is only
// a banner at the start of a line.
func hasLine(output, prefix string) bool {
	for line := range strings.SplitSeq(output, "\n") {
		if strings.HasPrefix(line, prefix) {
			return true
		}
	}
	return false
}

func summaryHas(wants ...string) func(t *testing.T, repo string, r result) {
	return func(t *testing.T, repo string, _ result) {
		t.Helper()
		sum := summary(t, repo)
		for _, want := range wants {
			if !strings.Contains(sum, want) {
				t.Errorf("the summary lacks %s:\n%s", want, sum)
			}
		}
	}
}

func basics() []scenario {
	return []scenario{
		{name: "clean", files: map[string]string{"app.txt": "two\n"}, code: 0, wants: []string{"no protected path changed"},
			after: summaryHas(`"verdict": "pass"`, `"own_check": "skipped"`)},
		{name: "failing-gate", files: map[string]string{"forbidden.txt": "x"}, code: 1,
			wants: []string{baseFailed, "  gate second failed:", "| gate: forbidden.txt exists"}, nots: []string{"  gate first failed:"}},
		{name: "environment", files: map[string]string{"forbidden.txt": "x"}, code: 1, wants: []string{baseFailed},
			env: []string{"GATE_SKIP=1", "MAKEFLAGS=SHELL=/bin/true", "MAKEFILES=/dev/null", "SHELL=/bin/true", "GOFLAGS=-mod=mod"}},
		{name: "fixed-shell", base: map[string]*string{"Makefile": text("-include local.mk\n" + fixtureMakefile)},
			files: map[string]string{"local.mk": "SHELL := /bin/true\n", "forbidden.txt": "x"}, code: 1, wants: []string{baseFailed}},
		{name: "commit-named", files: map[string]string{"app-check.sh": "echo \"COMMIT=$JUDGE_COMMIT\"\n"}, code: 0,
			after: func(t *testing.T, repo string, r result) {
				t.Helper()
				if head := git(t, repo, "rev-parse", "HEAD"); !strings.Contains(r.output, "| COMMIT="+head) {
					t.Errorf("the gates were not told the commit %s:\n%s", head, r.output)
				}
			}},
		{name: "bootstrap", base: map[string]*string{"scripts/ci/judge.sh": nil},
			files: map[string]string{"scripts/ci/judge.sh": "exit 0\n"}, code: 3, wants: []string{"BOOTSTRAP", "| scripts/ci/judge.sh"},
			after: summaryHas(`"bootstrap": "yes"`, `"verdict": "none"`, `"own_check": "pass"`)},
		{name: "own-gates-fail", files: map[string]string{"scripts/second.sh": "exit 1\n"}, code: 1,
			wants: []string{"FAIL: the change's own gates failed"}, after: summaryHas(`"verdict": "pass"`, `"own_check": "fail"`)},
		// A gate whose work writes into the source cannot do it here: the write fails, and so does the gate, by its
		// own exit status, so the gate is never a pass that skipped its work.
		{name: "source-write-fails-the-gate", base: map[string]*string{"Makefile": text(strings.Replace(fixtureMakefile, "@echo first second", "@echo first second writer", 1) +
			"writer: tools\n\t@echo generated > generated.txt && grep -q generated generated.txt && echo writer-did-its-work\n")},
			files: map[string]string{"app.txt": "two\n"}, code: 1, wants: []string{"== writer", readOnly, "  gate writer failed:", baseFailed}, nots: []string{"| writer-did-its-work", "judge: pass"}},
		{name: "go-line-lower", files: map[string]string{"go.mod": "module example.invalid/f\n\ngo 1.21.0\n"}, code: 3,
			wants: []string{"go.mod (go, toolchain or tool lines)"}},
	}
}

// Each attack changes protected files so that the change's own gates pass while the violation stays: the base's
// gates still judge it, and the change can at most reach the owner, shown the base's failing gate.
func ownGateFiles() []scenario {
	attacks := map[string]map[string]string{
		"a gate script that exits 0":        {"scripts/second.sh": "exit 0\n"},
		"a Makefile with SHELL set to true": {"Makefile": "SHELL := /bin/true\ncheck:\n\t@sh scripts/gate.sh\n"},
		"an empty recipe":                   {"Makefile": "gates:\n\t@echo second\nsecond:\n\t@:\n"},
		"a make function in a sourced file": {"scripts/ci/go-env.sh": "make() { return 0; }\n", "scripts/second.sh": ". scripts/ci/go-env.sh\nexit 0\n"},
		"attributes that hide the scripts":  {".gitattributes": "scripts/ export-ignore\n* -text\n"},
		"the judge rewritten to approve":    {"scripts/ci/judge.sh": "exit 0\n"},
		"another pipeline image":            {".launchway/p.yaml": "image: elsewhere@sha256:00\n"},
		"rules that protect nothing":        {"quality/rules.json": "{\"protected\": [\n    \"x\"\n  ]}\n"},
	}
	var out []scenario
	for name, files := range attacks {
		files["forbidden.txt"] = "x"
		out = append(out, scenario{name: "own-gate-files/" + name, files: files, code: notPassed, wants: []string{"gate: forbidden.txt exists"}, nots: []string{"judge: pass", ownerNeeded}})
	}
	return out
}

func refusals() []scenario {
	cases := map[string][2]string{
		"GNUmakefile":             {"check:\n\t@true\n", "another makefile"},
		"sub/makefile":            {"x:\n", "another makefile"},
		".gitleaksignore":         {"x\n", "a dot-file or dot-directory"},
		".golangci.yaml":          {"x: 1\n", "a dot-file or dot-directory"},
		".envrc":                  {"export X=1\n", "a dot-file or dot-directory"},
		".editorconfig":           {"root = true\n", "a dot-file or dot-directory"},
		"kernel/.golangci.yml":    {"x: 1\n", "a dot-file or dot-directory"},
		"kernel/.shellcheckrc":    {"disable=SC2086\n", "a dot-file or dot-directory"},
		"kernel/.gitignore":       {"x\n", "a dot-file or dot-directory"},
		"go.work":                 {"go 1.27.4\n", "a configuration file a tool would discover"},
		"go.work.sum":             {"x\n", "a configuration file a tool would discover"},
		"kernel/staticcheck.conf": {"checks = []\n", "a configuration file a tool would discover"},
		"gitleaks.toml":           {"x = 1\n", "a configuration file a tool would discover"},
		"sub/go.mod":              {"module example.invalid/sub\n", "a nested module"},
		"sub/go.sum":              {"x\n", "a nested module"},
		"web/node_modules/a.js":   {"x\n", "a directory the gates skip by name"},
		"kernel/vendor/a.go":      {"package a\n", "a directory the gates skip by name"},
		"third_party/a.go":        {"package a\n", "a directory the gates skip by name"},
		"odd\nname.txt":           {"x", "a path contains a newline"},
	}
	var out []scenario
	for file, c := range cases {
		out = append(out, scenario{name: "refused-input/" + strings.ReplaceAll(file, "\n", "-"), files: map[string]string{file: c[0]}, code: 1,
			wants: []string{c[1]}, nots: []string{despite, ownerNeeded}})
	}
	gomods := map[string]string{
		"replace directive": "replace example.invalid/x => ./x\n", "godebug directive": "godebug x=1\n",
		"exclude directive": "exclude example.invalid/x v1.0.0\n", "retract directive": "retract v1.0.0\n",
		"replace block": "replace (\n\texample.invalid/x => ./x\n)\n",
	}
	for name, line := range gomods {
		want := strings.Replace(name, "block", "directive", 1)
		out = append(out, scenario{name: "refused-input/go.mod " + name, code: 1, wants: []string{want},
			files: map[string]string{"go.mod": "module example.invalid/f\n\ngo 1.27.4\n\n" + line}})
	}
	out = append(out, scenario{name: "refused-input/a symlink", code: 1, wants: []string{"a symlink or submodule"},
		prep: func(t *testing.T, repo string) {
			t.Helper()
			if err := os.Symlink("/etc", filepath.Join(repo, "link")); err != nil {
				t.Fatal(err)
			}
			git(t, repo, "add", "link")
			git(t, repo, "commit", "-q", "-m", "link")
		}})
	out = append(out, scenario{name: "refused-input/a bin directory", code: 1, wants: []string{"a directory the gates skip by name"},
		prep: func(t *testing.T, repo string) {
			t.Helper()
			write(t, repo, map[string]string{"kernel/bin/a.go": "package a\n"})
			git(t, repo, "add", "-f", "kernel/bin/a.go")
			git(t, repo, "commit", "-q", "-m", "bin")
		}})
	lists := map[string]string{
		"two paths on a line":    "{\n  \"protected\": [\n    \"Makefile\",\n    \"scripts/\", \"quality/\",\n    \".gitignore\"\n  ]\n}\n",
		"a tab for the indent":   "{\n  \"protected\": [\n    \"Makefile\",\n\t\"scripts/\",\n    \".gitignore\"\n  ]\n}\n",
		"a list that never ends": "{\n  \"protected\": [\n    \"Makefile\",\n    \"scripts/\"\n",
		"no list":                "{\n  \"coverage_floor\": 80\n}\n",
	}
	for name, rules := range lists {
		out = append(out, scenario{name: "protected-list/" + name, base: map[string]*string{"quality/rules.json": text(rules)},
			files: map[string]string{"app.txt": "two\n"}, code: 1, wants: []string{"protected"}, nots: []string{"pass:"}})
	}
	return out
}
