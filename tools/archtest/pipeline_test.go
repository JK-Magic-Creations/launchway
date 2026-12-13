package archtest

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/tools/protect/check"
)

const pipelinePath = ".launchway/pipeline.yaml"

var (
	gatesLine     = regexp.MustCompile(`(?m)^GATES\s*:=\s*(.+)$`)
	browserLine   = regexp.MustCompile(`(?m)^BROWSER_GATES\s*:=\s*(.+)$`)
	targetLine    = regexp.MustCompile(`(?m)^([a-z][a-z0-9-]*):`)
	versionLine   = regexp.MustCompile(`(?m)^([A-Z_]+_VERSION)\s*:=\s*(\S*)$`)
	exactVersion  = regexp.MustCompile(`^v\d+\.\d+\.\d+$`)
	imageDigest   = regexp.MustCompile(`@sha256:[0-9a-f]{64}$`)
	goToolLine    = regexp.MustCompile(`go (?:install|run) +([^\s]+)`)
	movingVersion = regexp.MustCompile(`@(latest|master|main|HEAD)\b`)
	forbiddenKeys = map[string]bool{"on_failure": true, "allow_failure": true, "continue_on_error": true}
)

// pipelineStep is the part of a step this check reads.
type pipelineStep struct {
	Run       string   `yaml:"run"`
	Needs     []string `yaml:"needs"`
	Container string   `yaml:"container"`
	Image     string   `yaml:"image"`
}

type pipelineDoc struct {
	Containers map[string]any          `yaml:"containers"`
	Steps      map[string]pipelineStep `yaml:"steps"`
}

// pipelineFindings compares the pipeline file with the Makefile and checks that nothing in the pipeline can
// pass by not running, fail without stopping the run, or change without a commit.
func pipelineFindings(root string) ([]string, error) {
	makefile, err := os.ReadFile(filepath.Clean(filepath.Join(root, "Makefile")))
	if err != nil {
		return nil, fmt.Errorf("read Makefile: %w", err)
	}
	raw, err := os.ReadFile(filepath.Clean(filepath.Join(root, filepath.FromSlash(pipelinePath))))
	if err != nil {
		return nil, fmt.Errorf("read pipeline: %w", err)
	}
	var doc pipelineDoc
	var generic any
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("parse pipeline: %w", err)
	}
	if err := yaml.Unmarshal(raw, &generic); err != nil {
		return nil, fmt.Errorf("parse pipeline: %w", err)
	}
	var out []string
	out = append(out, check.PipelineFindings(string(raw))...)
	out = append(out, keyAndImageFindings(generic, "")...)
	out = append(out, stepFindings(doc, string(makefile))...)
	out = append(out, judgeStepFindings(raw)...)
	out = append(out, judgeServiceFindings(doc, root)...)
	return append(out, pinFindings(string(makefile))...), nil
}

// hasService says whether the pipeline declares a service container (the throwaway database of the tests).
func isService(container map[string]any) bool {
	service, ok := container["service"].(bool)
	return ok && service
}

func hasService(doc pipelineDoc) bool {
	for _, c := range doc.Containers {
		if m, ok := c.(map[string]any); ok && isService(m) {
			return true
		}
	}
	return false
}

// judgeServiceFindings checks the wiring that gives the judge the service's address: the platform starts every
// service in every step's pod, and the judge step runs only the judge line, so the judge itself must read the address
// from the file the other steps source, and that file must export it.
func judgeServiceFindings(doc pipelineDoc, root string) []string {
	if !hasService(doc) {
		return nil
	}
	if _, ok := doc.Steps[judgeStep]; !ok {
		return nil
	}
	var out []string
	judge, err := os.ReadFile(filepath.Clean(filepath.Join(root, "scripts", "ci", "judge.sh")))
	if err != nil {
		return []string{"scripts/ci/judge.sh is needed to check the judge step's wiring, and cannot be read"}
	}
	if !strings.Contains(string(judge), "scripts/ci/go-env.sh") {
		out = append(out, "the pipeline has a service, but scripts/ci/judge.sh does not read its address from scripts/ci/go-env.sh")
	}
	env, err := os.ReadFile(filepath.Clean(filepath.Join(root, "scripts", "ci", "go-env.sh")))
	if err != nil {
		return append(out, "scripts/ci/go-env.sh is needed to check the judge step's wiring, and cannot be read")
	}
	if !strings.Contains(string(env), "export LAUNCHWAY_TEST_POSTGRES=") && !strings.Contains(string(env), "LAUNCHWAY_TEST_POSTGRES=\"${LAUNCHWAY_TEST_POSTGRES") {
		out = append(out, "scripts/ci/go-env.sh does not export LAUNCHWAY_TEST_POSTGRES, the service's address")
	}
	return out
}

// keyAndImageFindings walks the whole document for keys that let a step fail quietly and for images that are not pinned.
func keyAndImageFindings(node any, where string) []string {
	var out []string
	switch v := node.(type) {
	case map[string]any:
		for k, child := range v {
			if forbiddenKeys[k] {
				out = append(out, fmt.Sprintf("%s%s: a step that may fail without stopping the run", where, k))
			}
			if s, ok := child.(string); ok && k == "image" && !imageDigest.MatchString(s) {
				out = append(out, fmt.Sprintf("%simage %s is not pinned by digest", where, s))
			}
			out = append(out, keyAndImageFindings(child, where+k+".")...)
		}
	case []any:
		for _, child := range v {
			out = append(out, keyAndImageFindings(child, where)...)
		}
	}
	return out
}

// makeTargets returns the gates the Makefile runs in `make check`, and every target it defines.
func makeTargets(makefile string) (gates []string, defined map[string]bool) {
	if m := gatesLine.FindStringSubmatch(makefile); m != nil {
		gates = strings.Fields(m[1])
	}
	defined = map[string]bool{}
	for _, m := range targetLine.FindAllStringSubmatch(makefile, -1) {
		defined[m[1]] = true
	}
	return gates, defined
}

// imageFindings requires every step to say what it runs in: an image (pinned by digest, checked elsewhere) or a
// container of the pipeline that is not a service.
func imageFindings(name string, step pipelineStep, containers map[string]any) []string {
	switch {
	case step.Container == "" && step.Image == "":
		return []string{fmt.Sprintf("step %s runs in no image: name a container of the pipeline or an image", name)}
	case step.Container == "":
		return nil
	}
	c, ok := containers[step.Container].(map[string]any)
	if !ok {
		return []string{fmt.Sprintf("step %s runs in the container %q, which the pipeline does not define", name, step.Container)}
	}
	if isService(c) {
		return []string{fmt.Sprintf("step %s runs in the container %q, which is a service", name, step.Container)}
	}
	return nil
}

// browserGates returns the gates that need a browser (BROWSER_GATES). They are not in GATES, which the judge runs in an image
// without one, and they are blocking per change all the same: the pipeline must run each in a step of its own image, and the
// test step waits for that step like any other. A finding names a browser gate that is also in GATES.
func browserGates(makefile string, gates []string) (browser, out []string) {
	if m := browserLine.FindStringSubmatch(makefile); m != nil {
		browser = strings.Fields(m[1])
	}
	inGates := map[string]bool{}
	for _, g := range gates {
		inGates[g] = true
	}
	for _, b := range browser {
		if inGates[b] {
			out = append(out, "Makefile: "+b+" is in GATES and BROWSER_GATES; the judge runs GATES in an image without a browser")
		}
	}
	return browser, out
}

// stepFindings compares what the steps run with the gates, and checks the order.
func stepFindings(doc pipelineDoc, makefile string) []string {
	gates, defined := makeTargets(makefile)
	browser, out := browserGates(makefile, gates)
	if len(gates) == 0 {
		return []string{"Makefile: no GATES list found"}
	}
	if len(doc.Steps) == 0 {
		return []string{pipelinePath + ": no steps"}
	}
	run := map[string]bool{}
	names := make([]string, 0, len(doc.Steps))
	for name := range doc.Steps {
		if name != judgeStep {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	for _, name := range names {
		step := doc.Steps[name]
		out = append(out, imageFindings(name, step, doc.Containers)...)
		targets, bad := stepTargets(step.Run, defined)
		for _, b := range bad {
			out = append(out, fmt.Sprintf("step %s runs %q, which is not a make target of the Makefile", name, b))
		}
		for _, target := range targets {
			run[target] = true
			if target == "test" {
				out = append(out, testNeedsEverything(name, step, names)...)
			}
		}
	}
	return append(out, gateSetFindings(append(append([]string{}, gates...), browser...), run)...)
}

// judgeStep is the step that runs the judge. It runs the script directly, never a make target: the Makefile
// belongs to the change, and the pipeline file and the script are the target branch's.
const (
	judgeStep = "judge"
	judgeLine = "sh /tmp/judge-of-main.sh refs/remotes/origin/main"
)

// judgeSetupLines are the only other lines the judge step may run: the platform checks out one commit, the judge needs the
// whole history and the target branch as origin/main, and the judge that runs is the target branch's own copy of the script,
// never the change's. They are in the pipeline file, which the platform takes from the target branch, and not in a script
// of the change.
var judgeSetupLines = map[string]bool{
	`[ -n "${LAUNCHWAY_INPUT_JUDGE_ORIGIN:-}" ] || { echo 'judge: the judge_origin variable is empty or unset: the project must set the repository address (the judge never guesses which repository supplies the rules)' >&2; exit 1; }`:                                                                                                             true,
	`git rev-parse --git-dir >/dev/null 2>&1 || { echo 'judge: the step has no git checkout (no .git in the workspace); the platform must give the step a checkout with an origin remote that can read main' >&2; exit 1; }`:                                                                                                                          true,
	`[ "$(git remote get-url origin 2>/dev/null)" = "$LAUNCHWAY_INPUT_JUDGE_ORIGIN" ] || { echo 'judge: the remote named origin is not the repository address the project sets (the judge_origin variable): a fork or another repository could supply the rules' >&2; exit 1; }`:                                                                      true,
	`[ -n "${LAUNCHWAY_COMMIT:-}" ] && [ "$(git rev-parse HEAD)" = "$LAUNCHWAY_COMMIT" ] || { echo 'judge: the checkout is not the commit the platform started this run for (LAUNCHWAY_COMMIT is missing or differs from HEAD)' >&2; exit 1; }`:                                                                                                       true,
	`if [ "${LAUNCHWAY_EVENT:-}" = pull_request ] && [ "${LAUNCHWAY_PULL_REQUEST_INTO:-}" != main ]; then echo 'judge: this pull request does not target main (or the platform did not say where it goes); the judge compares with main only' >&2; exit 1; fi`:                                                                                        true,
	`if [ "$(git rev-parse --is-shallow-repository)" = true ]; then git fetch --quiet --unshallow "$LAUNCHWAY_INPUT_JUDGE_ORIGIN" || { echo 'judge: cannot fetch the full history from the recorded repository address' >&2; exit 1; }; fi`:                                                                                                           true,
	`git fetch --quiet --no-tags "$LAUNCHWAY_INPUT_JUDGE_ORIGIN" '+refs/heads/main:refs/remotes/origin/main' || { echo 'judge: cannot fetch main from the recorded repository address (no credentials in the step, or no such repository); the judge needs the current main and never falls back to a ref the checkout already holds' >&2; exit 1; }`: true,
	`git show refs/remotes/origin/main:scripts/ci/judge.sh > /tmp/judge-of-main.sh || { echo 'judge: main has no scripts/ci/judge.sh' >&2; exit 1; }`:                                                                                                                                                                                                 true,
}

// judgeStepFindings requires the judge step to exist, to be the first step of the file and to run only the judge
// line; no other step may run the judge.
func judgeStepFindings(raw []byte) []string {
	var doc struct {
		Steps      yaml.Node      `yaml:"steps"`
		Containers map[string]any `yaml:"containers"`
		Inputs     map[string]any `yaml:"inputs"`
	}
	if err := yaml.Unmarshal(raw, &doc); err != nil || len(doc.Steps.Content) == 0 {
		return nil
	}
	var out []string
	if doc.Steps.Content[0].Value != judgeStep {
		out = append(out, "the first step must be "+judgeStep+", which runs the judge")
	}
	for i := 0; i+1 < len(doc.Steps.Content); i += 2 {
		var step pipelineStep
		if err := doc.Steps.Content[i+1].Decode(&step); err != nil {
			continue
		}
		name := doc.Steps.Content[i].Value
		for _, line := range strings.Split(step.Run, "\n") {
			if f := judgeLineFinding(name, strings.TrimSpace(line)); f != "" {
				out = append(out, f)
			}
		}
		if name == judgeStep && !strings.Contains(step.Run, judgeLine) {
			out = append(out, "step judge does not run "+judgeLine)
		}
		if name == judgeStep {
			out = append(out, judgeOriginFindings(step, doc.Containers, doc.Inputs)...)
		}
	}
	return out
}

// mapOf is v as a mapping, or nil when it is something else.
func mapOf(v any) map[string]any {
	if m, ok := v.(map[string]any); ok {
		return m
	}
	return nil
}

// judgeOriginFindings: the repository address the judge fetches main from is a variable of the project, taken in through a
// pipeline input that names it and gives it no default (no address is written in the file, which is public), and nothing in the
// judge step's container or environment steers git.
func judgeOriginFindings(step pipelineStep, containers map[string]any, inputs map[string]any) []string {
	var out []string
	in := mapOf(inputs["judge_origin"])
	switch {
	case in == nil:
		out = append(out, "the pipeline has no input judge_origin: which repository supplies the rules would not be pinned")
	case in["from"] != "judge_origin":
		out = append(out, "input judge_origin does not take the project's variable judge_origin (from: judge_origin)")
	case in["default"] != nil:
		out = append(out, "input judge_origin has a default: the address must come from the project, never from this file")
	}
	for name := range mapOf(mapOf(containers[step.Container])["env"]) {
		out = append(out, "step judge's container sets the environment variable "+name+"; the judge's environment is not set by the pipeline file")
	}
	return out
}

// judgeLineFinding judges one line of a step: the judge step runs the judge line and nothing else, no other step
// runs the judge (`make judge-e2e` is the gate that tests it, and is not the judge).
func judgeLineFinding(step, line string) string {
	switch {
	case line == "" || strings.HasPrefix(line, "#"):
		return ""
	case step == judgeStep && line != judgeLine && !judgeSetupLines[line]:
		return "step judge runs " + line + ", and only " + judgeLine + " (after the setup lines) is allowed"
	case step != judgeStep && (strings.Contains(line, "scripts/ci/judge.sh") || strings.Contains(line, "judge-of-main.sh") || line == "make judge"):
		return "step " + step + " runs the judge, which only step judge may"
	}
	return ""
}

// gateSetFindings reports gates the pipeline never runs and targets it runs that are not gates.
func gateSetFindings(gates []string, run map[string]bool) []string {
	var out []string
	isGate := map[string]bool{}
	for _, g := range gates {
		isGate[g] = true
		if !run[g] {
			out = append(out, "the pipeline never runs the gate "+g)
		}
	}
	for target := range run {
		if !isGate[target] {
			out = append(out, "the pipeline runs make "+target+", which is not one of the gates")
		}
	}
	sort.Strings(out)
	return out
}

// testNeedsEverything requires the test step to wait for every other step.
func testNeedsEverything(name string, step pipelineStep, all []string) []string {
	needs := map[string]bool{}
	for _, n := range step.Needs {
		needs[n] = true
	}
	var out []string
	for _, other := range all {
		if other != name && !needs[other] {
			out = append(out, fmt.Sprintf("step %s runs the tests but does not wait for step %s", name, other))
		}
	}
	return out
}

// webGateLine is the one other line a step may run: the script of a web gate, which its make target web-NAME only calls, so that
// a step can run it in an image without make (the browser image).
var webGateLine = regexp.MustCompile(`^sh scripts/web/gate\.sh ([a-z0-9-]+)$`)

// stepTargets splits a step's script into make targets and anything else. Only the environment script,
// `make TARGET...` lines and `sh scripts/web/gate.sh NAME` (the gate web-NAME) are allowed.
func stepTargets(script string, defined map[string]bool) (targets, bad []string) {
	for _, line := range strings.Split(script, "\n") {
		line = strings.TrimSpace(line)
		switch m := webGateLine.FindStringSubmatch(line); {
		case m != nil && defined["web-"+m[1]]:
			targets = append(targets, "web-"+m[1])
		case line == "" || strings.HasPrefix(line, "#") || line == ". scripts/ci/go-env.sh":
		case strings.HasPrefix(line, "make "):
			for _, target := range strings.Fields(line)[1:] {
				if defined[target] {
					targets = append(targets, target)
				} else {
					bad = append(bad, line)
				}
			}
		default:
			bad = append(bad, line)
		}
	}
	return targets, bad
}

// pinFindings requires exact tool versions in the Makefile and no moving version anywhere.
func pinFindings(makefileText string) []string {
	var out []string
	makefile := withoutComments(makefileText)
	versions := versionLine.FindAllStringSubmatch(makefile, -1)
	if len(versions) == 0 {
		out = append(out, "Makefile: no pinned tool versions found")
	}
	for _, m := range versions {
		if !exactVersion.MatchString(m[2]) {
			out = append(out, fmt.Sprintf("Makefile: %s is %q, not an exact version", m[1], m[2]))
		}
	}
	for _, m := range goToolLine.FindAllStringSubmatch(makefile, -1) {
		if !strings.HasPrefix(m[1], ".") && !strings.Contains(m[1], "@") {
			out = append(out, "Makefile: go tool "+m[1]+" has no version")
		}
	}
	if movingVersion.MatchString(makefile) {
		out = append(out, "Makefile: a tool follows a moving version")
	}
	return out
}

func TestPipelineMatchesTheMakefileInRepository(t *testing.T) {
	findings, err := pipelineFindings(testlib.Root(t))
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range findings {
		t.Error(f)
	}
}

const goodMakefile = `GATES := fmt test
GO_VERSION := v1.2.3
fmt:
	gofmt -l .
test:
	go test ./...
tools:
	GOBIN=x go install example.com/tool@$(GO_VERSION)
`

const goodPipeline = `pipeline: x
inputs:
  judge_origin: { type: string, from: judge_origin }
containers:
  go:
    image: docker.io/library/golang:1.27.4@sha256:5f1b98fa02fe396ebce2a0227a0e08309e11792915b9dd2e1f71053d7e7e6666
steps:
  judge:
    container: go
    run: sh /tmp/judge-of-main.sh refs/remotes/origin/main
  format:
    container: go
    run: |
      . scripts/ci/go-env.sh
      make fmt
  test:
    container: go
    needs: [format]
    run: make test
`

func pipelineTree(t *testing.T, edit func(makefile, pipeline string) (string, string)) string {
	t.Helper()
	makefile, pipeline := goodMakefile, goodPipeline
	if edit != nil {
		makefile, pipeline = edit(makefile, pipeline)
	}
	return writeTree(t, map[string]string{"Makefile": makefile, pipelinePath: pipeline})
}

func replace(old, with string) func(string, string) (string, string) {
	return func(m, p string) (string, string) {
		if strings.Contains(m, old) {
			return strings.Replace(m, old, with, 1), p
		}
		return m, strings.Replace(p, old, with, 1)
	}
}

var pipelineFixtures = []struct {
	name string
	edit func(string, string) (string, string)
	want string
}{
	{"a judge with no repository input", replace("inputs:\n  judge_origin: { type: string, from: judge_origin }\n", ""), "has no input judge_origin"},
	{"a judge whose address is not the project's", replace("from: judge_origin }", "from: other }"), "does not take the project's variable"},
	{"a judge with the address written in the file", replace("from: judge_origin }", "from: judge_origin, default: \"ssh://example.invalid/x.git\" }"), "has a default"},
	{"a judge steered by its environment", replace("  go:\n    image: docker.io/library/golang:1.27.4@sha256:5f1b98fa02fe396ebce2a0227a0e08309e11792915b9dd2e1f71053d7e7e6666\n", "  go:\n    image: docker.io/library/golang:1.27.4@sha256:5f1b98fa02fe396ebce2a0227a0e08309e11792915b9dd2e1f71053d7e7e6666\n    env:\n      GIT_CONFIG_GLOBAL: /tmp/x\n"), "environment is not set by the pipeline file"},
	{"a first step that is not the judge", replace("  judge:\n    container: go\n    run: sh /tmp/judge-of-main.sh refs/remotes/origin/main\n  format:", "  format:"), "the first step must be judge"},
	{"a judge that runs a make target", replace("run: sh /tmp/judge-of-main.sh refs/remotes/origin/main", "run: make fmt"), "only sh /tmp/judge-of-main.sh"},
	{"a judge that only fetches", replace("run: sh /tmp/judge-of-main.sh refs/remotes/origin/main", "run: git fetch --quiet --no-tags origin '+refs/heads/main:refs/remotes/origin/main'"), "does not run sh /tmp/judge-of-main.sh"},
	{"a judge with another fetch", replace("run: sh /tmp/judge-of-main.sh refs/remotes/origin/main", "run: |\n      git fetch origin evil\n      sh /tmp/judge-of-main.sh refs/remotes/origin/main"), "only sh /tmp/judge-of-main.sh"},
	{"a judge against another base", replace("origin/main", "origin/dev"), "only sh /tmp/judge-of-main.sh"},
	{"a judge that sources the change", replace("run: sh /tmp/judge-of-main.sh refs/remotes/origin/main", "run: |\n      . scripts/ci/go-env.sh\n      sh /tmp/judge-of-main.sh refs/remotes/origin/main"), "only sh /tmp/judge-of-main.sh"},
	{"another step that runs make judge", replace("make fmt", "make judge"), "only step judge may"},
	{"another step that runs the judge", replace("make fmt", "sh scripts/ci/judge.sh refs/heads/main"), "only step judge may"},
	{"another step that runs main's copy of the judge", replace("make fmt", "sh /tmp/judge-of-main.sh refs/remotes/origin/main"), "only step judge may"},
	{"a judge that runs the change's own script", replace("run: sh /tmp/judge-of-main.sh refs/remotes/origin/main", "run: sh scripts/ci/judge.sh refs/remotes/origin/main"), "only sh /tmp/judge-of-main.sh"},
	{"a step that may fail", replace("    needs: [format]", "    needs: [format]\n    on_failure: continue"), "may fail without stopping"},
	{"an unpinned image", replace("golang:1.27.4@sha256:5f1b98fa02fe396ebce2a0227a0e08309e11792915b9dd2e1f71053d7e7e6666", "golang:1.27.4"), "not pinned by digest"},
	{"a step that runs something else", replace("make test", "go test ./..."), "not a make target"},
	{"a target that does not exist", replace("make fmt", "make nothing"), "not a make target"},
	{"a web gate script of no target", replace("make fmt", "sh scripts/web/gate.sh nothing"), "not a make target"},
	{"a browser gate the pipeline never runs", replace("GATES := fmt test\n", "GATES := fmt test\nBROWSER_GATES := web-e2e\nweb-e2e:\n\tsh scripts/web/gate.sh e2e\n"), "never runs the gate web-e2e"},
	{"a browser gate in the judge's list", replace("GATES := fmt test\n", "GATES := fmt web-e2e test\nBROWSER_GATES := web-e2e\nweb-e2e:\n\tsh scripts/web/gate.sh e2e\n"), "in GATES and BROWSER_GATES"},
	{"a gate the pipeline never runs", replace("make fmt", "echo"), "never runs the gate fmt"},
	{"a target that is not a gate", replace("make fmt", "make fmt tools"), "which is not one of the gates"},
	{"tests that do not wait", replace("    needs: [format]\n", ""), "does not wait for step format"},
	{"a moving tool version", replace("@$(GO_VERSION)", "@latest"), "moving version"},
	{"a tool without a version", replace("example.com/tool@$(GO_VERSION)", "example.com/tool"), "has no version"},
	{"an inexact version", replace("v1.2.3", "v1.2"), "not an exact version"},
	{"a step that runs in no image", replace("  test:\n    container: go\n", "  test:\n"), "runs in no image"},
	{"a step in a container the pipeline lacks", replace("  test:\n    container: go\n", "  test:\n    container: other\n"), "which the pipeline does not define"},
	{"a step that runs in a service", func(m, p string) (string, string) {
		p = strings.Replace(p, "steps:\n", "  db:\n    image: docker.io/library/postgres:17@sha256:57a828ad76b719bbed499fc30f71754bbe37d78c8c4c990a1a2096380b8d7ca5\n    service: true\nsteps:\n", 1)
		return m, strings.Replace(p, "  test:\n    container: go\n", "  test:\n    container: db\n", 1)
	}, "which is a service"},
	{"no gates list", replace("GATES := fmt test", "# none"), "no GATES list"},
	{"a when filter on a step", replace("    needs: [format]", "    needs: [format]\n    when: branch == main"), `the key "when"`},
	{"an if filter on a step", replace("    needs: [format]", "    needs: [format]\n    if: always"), `the key "if"`},
	{"a branch filter on a step", replace("    needs: [format]", "    needs: [format]\n    branches: [main]"), `the key "branches"`},
	{"an allow_failure key", replace("    needs: [format]", "    needs: [format]\n    allow_failure: true"), "may fail without stopping"},
}

func TestPipelineCheckRefusesDrift(t *testing.T) {
	for _, c := range pipelineFixtures {
		t.Run(c.name, func(t *testing.T) {
			findings, err := pipelineFindings(pipelineTree(t, c.edit))
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(strings.Join(findings, "\n"), c.want) {
				t.Fatalf("expected a finding containing %q, got %v", c.want, findings)
			}
		})
	}
}

func TestPipelineCheckPassesAMatchingPair(t *testing.T) {
	findings, err := pipelineFindings(pipelineTree(t, nil))
	if err != nil || len(findings) != 0 {
		t.Fatalf("a matching pair was refused: %v, %v", findings, err)
	}
}

func TestPipelineCheckFailsOnMissingOrBrokenFiles(t *testing.T) {
	if _, err := pipelineFindings(writeTree(t, map[string]string{"a.txt": "x"})); err == nil {
		t.Error("a tree with no Makefile was accepted")
	}
	if _, err := pipelineFindings(writeTree(t, map[string]string{"Makefile": goodMakefile})); err == nil {
		t.Error("a tree with no pipeline was accepted")
	}
	if _, err := pipelineFindings(writeTree(t, map[string]string{"Makefile": goodMakefile, pipelinePath: "steps: [\n"})); err == nil {
		t.Error("a pipeline that does not parse was accepted")
	}
	findings, err := pipelineFindings(writeTree(t, map[string]string{"Makefile": goodMakefile, pipelinePath: "pipeline: x\n"}))
	if err != nil || !strings.Contains(strings.Join(findings, "\n"), "no steps") {
		t.Errorf("a pipeline with no steps was accepted: %v, %v", findings, err)
	}
}

// withoutComments drops the lines that are only a comment.
func withoutComments(text string) string {
	var kept []string
	for _, line := range strings.Split(text, "\n") {
		if !strings.HasPrefix(strings.TrimSpace(line), "#") {
			kept = append(kept, line)
		}
	}
	return strings.Join(kept, "\n")
}

// The judge step runs only the judge line, so the service's address reaches the judge through the judge's own reading of
// the file the other steps source. A step that names the service while the judge or that file does not carry the address
// would fail every verdict once merged.
func TestPipelineJudgeStepReceivesTheServiceAddress(t *testing.T) {
	const container = "  db:\n    image: docker.io/library/postgres:17@sha256:57a828ad76b719bbed499fc30f71754bbe37d78c8c4c990a1a2096380b8d7ca5\n    service: true\nsteps:\n"
	pipeline := strings.Replace(goodPipeline, "steps:\n", container, 1)
	files := func(judge, env string) map[string]string {
		return map[string]string{
			"Makefile":             goodMakefile,
			pipelinePath:           pipeline,
			"scripts/ci/judge.sh":  judge,
			"scripts/ci/go-env.sh": env,
		}
	}
	const reads = ". \"$root/scripts/ci/go-env.sh\"\n"
	const exports = "export LAUNCHWAY_TEST_POSTGRES=\"${LAUNCHWAY_TEST_POSTGRES:-x}\"\n"
	for name, c := range map[string]struct {
		judge, env, want string
	}{
		"a judge that never reads the address":    {"echo\n", exports, "does not read its address"},
		"a file that does not export the address": {reads, "echo\n", "does not export LAUNCHWAY_TEST_POSTGRES"},
		"the wiring in place":                     {reads, exports, ""},
	} {
		t.Run(name, func(t *testing.T) {
			findings, err := pipelineFindings(writeTree(t, files(c.judge, c.env)))
			if err != nil {
				t.Fatal(err)
			}
			got := strings.Join(findings, "\n")
			if c.want == "" && got != "" || c.want != "" && !strings.Contains(got, c.want) {
				t.Fatalf("want %q, got %q", c.want, got)
			}
		})
	}
}
