package check_test

import (
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/tools/protect/check"
)

const baseRules = `{"coverage_floor":80,"licenses":["MIT","ISC"],"layers":["kernel","modules"],"protected":["Makefile","scripts/"],"bans":[
{"id":"sleep","kind":"ref","targets":["time.Sleep","time.After"],"scope":"all","home":["kernel/wait"]},
{"id":"gen","kind":"generated","targets":["a/gen.go"],"scope":"all","home":[]}]}`

const baseLint = `version: "2"
run:
  timeout: 10m
  tests: true
  modules-download-mode: readonly
linters:
  default: none
  enable: [errcheck, errorlint, govet, staticcheck, ineffassign, unused, gosec, bodyclose, contextcheck, noctx, sqlclosecheck, rowserrcheck, nilerr, unconvert, revive, gocyclo, funlen, dupl, misspell]
  exclusions:
    generated: disable
  settings:
    errcheck: {check-type-assertions: true, check-blank: true}
    govet: {enable-all: true, disable: [fieldalignment]}
    gocyclo: {min-complexity: 15}
    funlen: {lines: 70, statements: 45}
    dupl: {threshold: 100}
    revive:
      rules:
        - name: exported
        - name: unused-parameter
formatters:
  enable: [gofmt, goimports]
  settings:
    goimports:
      local-prefixes: [example.test/fx]
issues:
  max-issues-per-linter: 0
  max-same-issues: 0
  uniq-by-line: false
`

const baseMake = `GATES := fmt test

.PHONY: fmt test

fmt: tools
	sh scripts/quality/go-hygiene.sh fmt

test: tools
	go test -count=1 -race -cover ./... > report.txt
	go run ./tools/covercheck < report.txt
`

const baseScript = "#!/bin/sh\nset -eu\nexec golangci-lint run --config \"$root/.golangci.yml\" ./...\n"

const basePipeline = `pipeline: x
on:
  push: { branches: [main, "feat/*"] }
  pull_request: {}
steps:
  format:
    description: d
    run: |
      make fmt
    timeout: 10m
  test:
    needs: [format]
    cache:
      - name: go
        paths: [a]
        key: { files: [go.sum], text: t }
    run: |
      make test
    resources: { cpu: 1, memory: 1Gi }
`

func baseTree() check.Tree {
	return check.Tree{
		"quality/rules.json":          baseRules,
		".golangci.yml":               baseLint,
		"Makefile":                    baseMake,
		"scripts/quality/lint-go.sh":  baseScript,
		"scripts/quality/protect.sh":  "#!/bin/sh\nset -eu\ngo build ./tools/protect\n",
		".launchway/pipeline.yaml":    basePipeline,
		"tools/protect/check/file.go": "package check\n",
	}
}

// change is one edit to the base tree and the text its refusal must hold, or "" when the edit must pass.
type change struct {
	name string
	path string
	from string // text replaced in the base file; empty means the whole file is replaced by to
	to   string
	want string
}

func (c change) apply(t *testing.T) check.Tree {
	t.Helper()
	head := check.Tree{}
	for k, v := range baseTree() {
		head[k] = v
	}
	switch {
	case c.to == "<delete>":
		delete(head, c.path)
	case c.from == "":
		head[c.path] = c.to
	default:
		if !strings.Contains(head[c.path], c.from) {
			t.Fatalf("%s: the base of %s does not contain %q", c.name, c.path, c.from)
		}
		head[c.path] = strings.Replace(head[c.path], c.from, c.to, 1)
	}
	return head
}

func run(t *testing.T, changes []change) {
	t.Helper()
	for _, c := range changes {
		t.Run(c.name, func(t *testing.T) {
			got := strings.Join(check.Compare(baseTree(), c.apply(t)), "\n")
			if c.want == "" && got != "" {
				t.Fatalf("a change that only tightens was refused:\n%s", got)
			}
			if !strings.Contains(got, c.want) {
				t.Fatalf("expected a refusal containing %q, got:\n%s", c.want, got)
			}
		})
	}
}

// edit is a change to one file: the name, the text replaced, the text put in its place, and the refusal wanted.
type edit struct{ name, from, to, want string }

func runEdits(t *testing.T, path string, edits []edit) {
	t.Helper()
	changes := make([]change, len(edits))
	for i, e := range edits {
		changes[i] = change{e.name, path, e.from, e.to, e.want}
	}
	run(t, changes)
}

// mk is a change to the Makefile.
func mk(name, from, to, want string) change { return change{name, "Makefile", from, to, want} }

// rl is a change to the rules file.
func rl(name, from, to, want string) change {
	return change{name, "quality/rules.json", from, to, want}
}

func TestNothingChangedPasses(t *testing.T) {
	if got := check.Compare(baseTree(), baseTree()); len(got) != 0 {
		t.Fatalf("an unchanged tree was refused: %v", got)
	}
}

func TestRulesLoosening(t *testing.T) {
	run(t, []change{
		rl("a rule removed", `{"id":"sleep","kind":"ref","targets":["time.Sleep","time.After"],"scope":"all","home":["kernel/wait"]},`, "", "rule sleep was removed"),
		rl("a target removed", `"time.Sleep","time.After"`, `"time.Sleep"`, "targets removed: time.After"),
		rl("a home added", `"home":["kernel/wait"]`, `"home":["kernel/wait","kernel/other"]`, "homes added: kernel/other"),
		rl("a scope narrowed", `"targets":["time.Sleep","time.After"],"scope":"all"`, `"targets":["time.Sleep","time.After"],"scope":"code"`, "scope narrowed"),
		rl("a kind changed", `"kind":"ref"`, `"kind":"import"`, "kind changed"),
		rl("main exempted", `"scope":"all","home":["kernel/wait"]`, `"scope":"all","main_ok":true,"home":["kernel/wait"]`, "package main is now exempt"),
		rl("the floor lowered", `"coverage_floor":80`, `"coverage_floor":70`, "coverage floor was lowered"),
		rl("a licence added", `"MIT","ISC"`, `"MIT","ISC","GPL-3.0"`, "licences added"),
		rl("a layer added", `"kernel","modules"`, `"kernel","modules","pkg"`, "layers added"),
		rl("a generator output added", `"targets":["a/gen.go"]`, `"targets":["a/gen.go","b/gen.go"]`, "generator outputs added"),
		rl("a file that does not parse", "", "{", "does not parse"),
		rl("the rules file deleted", "", "<delete>", "a protected file was deleted"),
		// Tightening passes.
		rl("the floor raised", `"coverage_floor":80`, `"coverage_floor":90`, ""),
		rl("a target added", `"time.Sleep","time.After"`, `"time.Sleep","time.After","time.Tick"`, ""),
		rl("a home removed", `"home":["kernel/wait"]`, `"home":[]`, ""),
		rl("a licence removed", `"MIT","ISC"`, `"MIT"`, ""),
		rl("a rule added", `"bans":[`, `"bans":[{"id":"new","kind":"ref","targets":["a.B"],"scope":"all","home":[]},`, ""),
		rl("a scope widened", `{"id":"gen","kind":"generated","targets":["a/gen.go"],"scope":"all"`, `{"id":"gen","kind":"generated","targets":["a/gen.go"],"scope":"all"`, ""),
	})
}

func TestLintLoosening(t *testing.T) {
	runEdits(t, ".golangci.yml", []edit{
		{"a linter disabled", "errcheck, errorlint", "errorlint", "linters disabled: errcheck"},
		{"a formatter disabled", "[gofmt, goimports]", "[gofmt]", "formatters disabled: goimports"},
		{"a limit raised", "min-complexity: 15", "min-complexity: 25", "gocyclo.min-complexity was raised"},
		{"the function length raised", "lines: 70", "lines: 90", "funlen.lines was raised"},
		{"the duplicate threshold raised", "threshold: 100", "threshold: 150", "dupl.threshold was raised"},
		{"an analyzer disabled", "disable: [fieldalignment]", "disable: [fieldalignment, shadow]", "govet analyzers disabled: shadow"},
		{"a revive rule removed", "        - name: exported\n", "", "revive rules removed: exported"},
		{"tests no longer linted", "tests: true", "tests: false", "run.tests"},
		{"generated files no longer linted", "generated: disable", "generated: lax", "generated files are no longer linted"},
		{"a setting turned off", "check-blank: true", "check-blank: false", "errcheck.check-blank was turned off"},
		{"all analyzers no longer enabled", "enable-all: true", "enable-all: false", "govet.enable-all was turned off"},
		{"the default changed", "default: none", "default: all", "linters.default is no longer none"},
		{"a local prefix removed", "local-prefixes: [example.test/fx]", "local-prefixes: [other]", "local prefixes removed"},
		{"a preset", "linters:\n", "linters:\n  presets: [style]\n", "closed schema"},
		{"an exclusion path", "    generated: disable\n", "    generated: disable\n    paths: [x]\n", "closed schema"},
		{"a skip setting", "run:\n", "run:\n  skip-dirs: [x]\n", "closed schema"},
		{"a baseline", "issues:\n", "issues:\n  new-from-rev: HEAD\n", "closed schema"},
		{"a limit lowered", "min-complexity: 15", "min-complexity: 10", ""},
		{"a linter added", "misspell]", "misspell, prealloc]", ""},
		{"a revive rule added", "        - name: exported\n", "        - name: exported\n        - name: range\n", ""},
	})
}

func TestMakefileLoosening(t *testing.T) {
	run(t, []change{
		mk("a gate removed from the list", "GATES := fmt test", "GATES := fmt", "gates removed from GATES: test"),
		mk("a target removed", "fmt: tools\n\tsh scripts/quality/go-hygiene.sh fmt\n\n", "", "target fmt was removed"),
		mk("a prerequisite dropped", "test: tools", "test:", "prerequisites removed: tools"),
		mk("the race detector dropped", " -race", "", "the flag -race"),
		mk("a flag dropped", " -count=1", "", "the flag -count"),
		mk("the coverage check dropped", "\tgo run ./tools/covercheck < report.txt\n", "", "./tools/covercheck"),
		mk("a recipe made to ignore failure", "\tgo run ./tools/covercheck", "\t-go run ./tools/covercheck", "starts with -"),
		mk("a recipe made to ignore failure after @", "\tgo run ./tools/covercheck", "\t@-go run ./tools/covercheck", "starts with -"),
		mk("a recipe replaced by echo", "\tsh scripts/quality/go-hygiene.sh fmt\n", "\t@echo fmt\n", "only prints"),
		mk("a script no longer run", "sh scripts/quality/go-hygiene.sh fmt", "sh scripts/quality/other.sh fmt", "go-hygiene.sh"),
		mk("ignore", "GATES :=", ".IGNORE:\nGATES :=", ".IGNORE"),
		mk("shell flags", "GATES :=", ".SHELLFLAGS := -c\nGATES :=", ".SHELLFLAGS"),
		mk("a recipe replaced by printf", "\tsh scripts/quality/go-hygiene.sh fmt\n", "\t@printf fmt\n", "only prints"),
		mk("a recipe replaced by true", "\tsh scripts/quality/go-hygiene.sh fmt\n", "\t@true\n", "only prints"),
		mk("make flags", "GATES :=", "MAKEFLAGS += -k\nGATES :=", "MAKEFLAGS"),
		mk("one shell", "GATES :=", ".ONESHELL:\nGATES :=", ".ONESHELL"),
		mk("a failure passed", "-cover ./... > report.txt", "-cover ./... > report.txt || true", "|| true"),
		mk("a gate added", "GATES := fmt test", "GATES := fmt vet test", ""),
		mk("a target added", "test: tools", "vet:\n\tgo vet ./...\n\ntest: tools", ""),
		mk("a flag added", "-cover ./...", "-cover -shuffle=on ./...", ""),
	})
}

func TestScriptLoosening(t *testing.T) {
	const s = "scripts/quality/lint-go.sh"
	run(t, []change{
		{"a script deleted", s, "", "<delete>", "a protected file was deleted"},
		{"the tool replaced", s, "golangci-lint run", "echo run", "golangci-lint"},
		{"a flag dropped", s, " --config \"$root/.golangci.yml\"", "", "the flag --config"},
		{"set e dropped", s, "set -eu", "set -u", "set -e is gone"},
		{"set plus e", s, "set -eu\n", "set -eu\nset +e\n", "`set +e`"},
		{"exit zero", s, "run --config", "run --exit-zero --config", "`--exit-zero`"},
		{"exit code zero", s, "run --config", "run --issues-exit-code=0 --exit-code=0 --config", "`--exit-code 0`"},
		{"or true", s, "./...\n", "./... || true\n", "`|| true`"},
		{"or colon", s, "./...\n", "./... || :\n", "`|| :`"},
		{"or exit zero", s, "./...\n", "./... || exit 0\n", "`|| exit 0`"},
		{"an environment override", s, "set -eu\n", "set -eu\nconfig=\"${LINT_CONFIG:-x}\"\n", "environment override"},
		{"a shell check switched off", s, "set -eu\n", "set -eu\n# shellcheck disable=SC2086\n", "`shellcheck disable`"},
		{"continue on error", s, "set -eu\n", "set -eu\ncontinue-on-error: true\n", "`continue-on-error`"},
		{"on failure", s, "set -eu\n", "set -eu\non_failure: ignore\n", "`on_failure`"},
		{"allow failure", s, "set -eu\n", "set -eu\nallow_failure: true\n", "`allow_failure`"},
		{"exit code zero with a space", s, "run --config", "run --exit-code 0 --config", "`--exit-code 0`"},
		{"a new script with a failure passed", "scripts/quality/new.sh", "", "#!/bin/sh\nfalse || true\n", "`|| true`"},
		{"the launcher loses a line", "scripts/quality/protect.sh", "go build ./tools/protect\n", "", "may only grow"},
		{"the launcher grows", "scripts/quality/protect.sh", "go build ./tools/protect\n", "go build ./tools/protect\ngo vet ./tools/protect\n", ""},
		{"a comment that mentions a failure way", s, "set -eu\n", "set -eu\n# never write || true here\n", ""},
		{"a script grows", s, "set -eu\n", "set -eu\necho more\n", ""},
		{"the judge deleted", "tools/protect/check/file.go", "", "<delete>", "a protected file was deleted"},
	})
}

func TestPipelineLoosening(t *testing.T) {
	const p = ".launchway/pipeline.yaml"
	run(t, []change{
		{"a step removed", p, "  format:\n    description: d\n    run: |\n      make fmt\n    timeout: 10m\n", "", "step format was removed"},
		{"a target removed from a step", p, "      make test", "      echo test", "no longer runs make test"},
		{"a wait removed", p, "    needs: [format]\n", "", "no longer waits for format"},
		{"a trigger removed", p, "  pull_request: {}\n", "", "triggers removed"},
		{"a branch removed", p, `[main, "feat/*"]`, `[main]`, "triggers removed"},
		{"a when filter", p, "    description: d\n", "    description: d\n    when: branch == main\n", `the key "when"`},
		{"an if filter", p, "    description: d\n", "    description: d\n    if: false\n", `the key "if"`},
		{"a branch filter on a step", p, "    description: d\n", "    description: d\n    branches: [main]\n", `the key "branches"`},
		{"a step that may fail", p, "    description: d\n", "    description: d\n    allow_failure: true\n", "allow_failure"},
		{"an on_failure key", p, "    description: d\n", "    description: d\n    on_failure: continue\n", "on_failure"},
		{"an unknown top key", p, "steps:\n", "retries: 3\nsteps:\n", `the key "retries"`},
		{"an unknown cache key", p, "        paths: [a]\n", "        paths: [a]\n        skip: true\n", `the key "skip"`},
		{"an unknown resource key", p, "{ cpu: 1, memory: 1Gi }", "{ cpu: 1, gpu: 1 }", `the key "gpu"`},
		{"an unknown cache key key", p, "{ files: [go.sum], text: t }", "{ files: [go.sum], when: x }", `the key "when"`},
		{"a defaults key, which the platform does not have", p, "steps:\n", "defaults:\n  image: x\nsteps:\n", `the key "defaults"`},
		{"a services key, which the platform does not have", p, "    description: d\n", "    description: d\n    services: []\n", `the key "services"`},
		{"a max_age key, which the platform does not have", p, "        paths: [a]\n", "        paths: [a]\n        max_age: 7d\n", `the key "max_age"`},
		{"an image that is not pinned", p, "    description: d\n", "    description: d\n    image: golang:1.27\n", "not pinned by digest"},
		{"a container the pipeline lacks", p, "    description: d\n", "    description: d\n    container: nothing\n", "not a container of the pipeline"},
		{"a pipeline that does not parse", p, "", "steps: [\n", "does not parse"},
		{"a step added", p, "steps:\n", "steps:\n  extra:\n    run: |\n      make fmt\n", ""},
		{"a branch added", p, `[main, "feat/*"]`, `[main, "feat/*", "fix/*"]`, ""},
	})
}

func TestLintFindingsJudgeOneFile(t *testing.T) {
	if got := check.LintFindings(baseLint); len(got) != 0 {
		t.Fatalf("the complete configuration was refused: %v", got)
	}
	bad := map[string]string{
		"not json yaml":      "version: [",
		"no tests":           strings.Replace(baseLint, "tests: true", "tests: false", 1),
		"download mode":      strings.Replace(baseLint, "readonly", "mod", 1),
		"default":            strings.Replace(baseLint, "default: none", "default: standard", 1),
		"generated excluded": strings.Replace(baseLint, "generated: disable", "generated: lax", 1),
		"no generated key":   strings.Replace(baseLint, "  exclusions:\n    generated: disable\n", "", 1),
		"errcheck":           strings.Replace(baseLint, "check-blank: true", "check-blank: false", 1),
		"govet":              strings.Replace(baseLint, "enable-all: true", "enable-all: false", 1),
		"no limits":          strings.Replace(baseLint, "dupl: {threshold: 100}", "dupl: {threshold: 0}", 1),
		"hidden issues":      strings.Replace(baseLint, "max-issues-per-linter: 0", "max-issues-per-linter: 50", 1),
		"a linter missing":   strings.Replace(baseLint, "gosec, ", "", 1),
		"a formatter":        strings.Replace(baseLint, "[gofmt, goimports]", "[gofmt]", 1),
		"no prefix":          strings.Replace(baseLint, "local-prefixes: [example.test/fx]", "local-prefixes: []", 1),
		"version":            strings.Replace(baseLint, `version: "2"`, `version: "1"`, 1),
	}
	for name, text := range bad {
		if len(check.LintFindings(text)) == 0 {
			t.Errorf("%s: an incomplete configuration was accepted", name)
		}
	}
}

func TestPipelineFindingsAcceptTheBase(t *testing.T) {
	if got := check.PipelineFindings(basePipeline); len(got) != 0 {
		t.Fatalf("the base pipeline was refused: %v", got)
	}
	if got := check.PipelineFindings("steps: ["); len(got) == 0 {
		t.Fatal("a pipeline that does not parse was accepted")
	}
}

const pinnedService = "docker.io/library/postgres:17@sha256:57a828ad76b719bbed499fc30f71754bbe37d78c8c4c990a1a2096380b8d7ca5"

// withService adds a container and a step that names it to the base pipeline.
func withService(image, extra string) string {
	return strings.Replace(basePipeline, "steps:\n", "containers:\n  db:\n    image: "+image+"\n    service: true\n"+extra+"steps:\n", 1)
}

func TestPipelineAcceptsServicesPinnedByDigest(t *testing.T) {
	ready := "    ready:\n      run: x\n      every: 2s\n      within: 120s\n    cpu: 1\n    memory: 1Gi\n    env: {A: b}\n    command: [sh]\n"
	if got := check.PipelineFindings(withService(pinnedService, ready)); len(got) != 0 {
		t.Fatalf("a pinned service was refused: %v", got)
	}
}

func TestPipelineRefusesAServiceThatIsNotPinnedOrNotPermitted(t *testing.T) {
	for name, c := range map[string]struct{ pipeline, want string }{
		"a tag only":        {withService("docker.io/library/postgres:17", ""), "not pinned by digest"},
		"no image":          {withService("''", ""), "not pinned by digest"},
		"a short digest":    {withService("docker.io/library/postgres@sha256:abc", ""), "not pinned by digest"},
		"another key":       {withService(pinnedService, "    privileged: true\n"), `the key "privileged"`},
		"another ready key": {withService(pinnedService, "    ready:\n      skip: true\n"), `the key "skip"`},
	} {
		got := strings.Join(check.PipelineFindings(c.pipeline), "\n")
		if !strings.Contains(got, c.want) {
			t.Errorf("%s: findings %q lack %q", name, got, c.want)
		}
	}
}

func TestReadTreeReadsOnlyProtectedFiles(t *testing.T) {
	dir := testlib.WriteTree(t, map[string]string{
		"quality/rules.json": "{}", "Makefile": "x", "main.go": "package main", "scripts/a.sh": "x",
		"quality/other.json": "y", "tools/protect/main.go": "package main",
	})
	tree, err := check.ReadTree(dir)
	if err != nil || len(tree) != 4 || tree["quality/other.json"] != "" {
		t.Fatalf("got %v, %v", tree, err)
	}
	if _, err := check.ReadTree(t.TempDir()); err == nil {
		t.Fatal("a directory with no protected file was accepted")
	}
	if _, err := check.ReadTree(dir + "/missing"); err == nil {
		t.Fatal("a missing directory was accepted")
	}
}

// compareTwo compares one file whose base and head are both given.
func compareTwo(path, base, head string) string {
	return strings.Join(check.Compare(check.Tree{path: base}, check.Tree{path: head}), "\n")
}

func TestOnlyNewFailureWaysCount(t *testing.T) {
	const old = "#!/bin/sh\nset -eu\nfalse || true\n"
	if got := compareTwo("scripts/a.sh", old, old); got != "" {
		t.Fatalf("an old finding was reported again: %s", got)
	}
	if got := compareTwo("scripts/a.sh", old, old+"false || true\n"); !strings.Contains(got, "`|| true`") {
		t.Fatalf("a second one was not reported: %q", got)
	}
}

func TestTheJudgeIsNotReadForFailureWays(t *testing.T) {
	if got := compareTwo("tools/protect/check/x.go", "package check\n", "package check\n// || true\nvar a = \"set +e\"\n"); got != "" {
		t.Fatalf("the judge's own source was read for failure ways: %s", got)
	}
}

func TestScopeMayWidenButNotNarrow(t *testing.T) {
	code := `{"coverage_floor":80,"bans":[{"id":"a","kind":"ref","targets":["x.Y"],"scope":"code","home":[]}]}`
	all := strings.Replace(code, `"scope":"code"`, `"scope":"all"`, 1)
	if got := compareTwo("quality/rules.json", code, all); got != "" {
		t.Fatalf("a wider scope was refused: %s", got)
	}
	if got := compareTwo("quality/rules.json", all, code); !strings.Contains(got, "scope narrowed") {
		t.Fatalf("a narrower scope was accepted: %q", got)
	}
}

func TestAnUnparsableBaseIsRefused(t *testing.T) {
	for path, good := range map[string]string{"quality/rules.json": baseRules, ".golangci.yml": baseLint, ".launchway/pipeline.yaml": basePipeline} {
		bad := "{"
		if strings.HasSuffix(path, ".yml") || strings.HasSuffix(path, ".yaml") {
			bad = "a: [\n"
		}
		if got := compareTwo(path, bad, good); !strings.Contains(got, "the base file") {
			t.Errorf("%s: an unparsable base was accepted: %q", path, got)
		}
	}
}

func TestProtectedSetLoosening(t *testing.T) {
	run(t, []change{
		rl("a path removed", `"protected":["Makefile","scripts/"]`, `"protected":["Makefile"]`, "paths removed from the protected set: scripts/"),
		rl("a path added", `"protected":["Makefile","scripts/"]`, `"protected":["Makefile","scripts/","tools/"]`, ""),
	})
}

func TestPipelineInputTakesOnlyAVariableOfTheProject(t *testing.T) {
	with := func(input string) string {
		return strings.Replace(basePipeline, "steps:\n", "inputs:\n  judge_origin: { "+input+" }\nsteps:\n", 1)
	}
	if got := check.PipelineFindings(with("type: string, from: judge_origin")); len(got) != 0 {
		t.Fatalf("a variable of the project was refused: %v", got)
	}
	for name, input := range map[string]string{
		"a default":   "type: string, from: judge_origin, default: x",
		"a condition": "type: string, from: judge_origin, when: 'true'",
		"a required":  "type: string, required: true",
	} {
		if got := strings.Join(check.PipelineFindings(with(input)), "\n"); !strings.Contains(got, "is not in the permitted list") {
			t.Errorf("%s: accepted: %q", name, got)
		}
	}
}
