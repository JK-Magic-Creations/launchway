package pipelines_test

import (
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines"
)

const plainStep = "on: {push: {tags: ['v*'], branches: ['**']}}\ndefaults: {image: 'registry.example/tool:1', env: {CI: 'no'}}\nsteps:\n  build: {run: make, retry: 1}\n"

// Every step reads what it runs for: the names are those of the file's reference page, a name with no value in this run is there and empty, and
// what the file writes stays where it may write it.
func TestAStepReadsTheVariablesOfItsRun(t *testing.T) {
	w := newFlightWorld(t)
	repo := w.repository("repo")
	w.linked(t, "p", repo)
	for _, c := range []struct {
		ref  string
		want map[string]string
	}{
		{"refs/heads/feature/x", map[string]string{"LAUNCHWAY_BRANCH": "feature/x", "LAUNCHWAY_TAG": "", "LAUNCHWAY_RUN_NUMBER": "1"}},
		{"refs/tags/v1", map[string]string{"LAUNCHWAY_BRANCH": "", "LAUNCHWAY_TAG": "v1", "LAUNCHWAY_RUN_NUMBER": "2"}},
	} {
		f, h := w.pushRunning(t, repo, c.ref, plainStep, 1)
		maps.Copy(c.want, map[string]string{"CI": "no", "LAUNCHWAY": "true", "LAUNCHWAY_RUN_ID": f.ID.String(), "LAUNCHWAY_PIPELINE": "p", "LAUNCHWAY_STEP": "build",
			"LAUNCHWAY_ATTEMPT": "1", "LAUNCHWAY_EVENT": pipelines.EventPush, "LAUNCHWAY_REF": c.ref, "LAUNCHWAY_COMMIT": h.work.Commit,
			"LAUNCHWAY_PULL_REQUEST": "", "LAUNCHWAY_PULL_REQUEST_INTO": "", "LAUNCHWAY_PULL_REQUEST_HEAD": ""})
		if !maps.Equal(h.work.Env, c.want) || h.work.Commit == "" {
			t.Errorf("for %s the step reads %v, want %v", c.ref, h.work.Env, c.want)
		}
		w.mustEnd(t, h, failResult(h, pipelines.CodeScriptExit))
		again := w.take(t)
		if again.work.Env["LAUNCHWAY_ATTEMPT"] != "2" {
			t.Errorf("the second attempt reads %v", again.work.Env)
		}
		w.mustEnd(t, again, okResult(again))
	}
}

// A Flight a person started says so, and one that repeats a push says what the push said.
func TestAStepReadsWhatStartedItsRun(t *testing.T) {
	w := newFlightWorld(t)
	w.planFlight(t, "payments", plainStep)
	if h := w.take(t); h.work.Env["LAUNCHWAY_EVENT"] != pipelines.EventManual {
		t.Errorf("a Flight a person started: %v", h.work.Env)
	}
	repo := w.repository("repo")
	w.linked(t, "p", repo)
	first, h := w.pushRunning(t, repo, "refs/heads/main", plainStep, 1)
	w.mustEnd(t, h, okResult(h))
	made := w.mustRerun(t, first.ID, pipelines.RerunSelection{})
	if h = w.take(t); h.work.Env["LAUNCHWAY_EVENT"] != pipelines.EventPush || h.work.Env["LAUNCHWAY_RUN_ID"] != made.ID.String() {
		t.Errorf("a repeat of a push: %v", h.work.Env)
	}
}

// The reference page lists the variables a step is given, all of them and no other. The two of the commit's time are the
// Station's, and the last three are only in a step that is divided.
func TestTheVariablesOfARunAreOnTheirPage(t *testing.T) {
	w := newFlightWorld(t)
	w.planFlight(t, "payments", "defaults: {image: 'registry.example/tool:1'}\nsteps:\n  build: {run: make}\n  clean: {run: make, when: always}\n")
	build := w.takeNamed(t, "build")
	w.mustEnd(t, build, okResult(build))
	given := append(slices.Collect(maps.Keys(w.takeNamed(t, "clean").work.Env)), "LAUNCHWAY_COMMIT_TIME", "SOURCE_DATE_EPOCH",
		"LAUNCHWAY_PART", "LAUNCHWAY_PARTS", "LAUNCHWAY_PART_FILE")
	raw, err := os.ReadFile(filepath.Join(testlib.Root(t), "docs/reference/pipeline-file.md"))
	if err != nil {
		t.Fatal(err)
	}
	_, page, _ := strings.Cut(string(raw), "\n## What a step can read\n")
	page, _, _ = strings.Cut(page, "\n## ")
	var written []string
	for _, m := range regexp.MustCompile("(?m)^\\| `([A-Z_]+)` \\|").FindAllStringSubmatch(page, -1) {
		written = append(written, m[1])
	}
	slices.Sort(given)
	slices.Sort(written)
	if !slices.Equal(given, written) {
		t.Errorf("the page lists %v\na step is given %v", written, given)
	}
}
