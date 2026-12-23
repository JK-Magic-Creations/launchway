package gates

import (
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
)

const fakeMakefile = "good:\n\t@true\nbad:\n\t@false\n.PHONY: good bad\n"

func TestCheckRunsEveryGateAndFailsIfOneFails(t *testing.T) {
	t.Parallel()
	dir := testlib.WriteTree(t, map[string]string{"Makefile": fakeMakefile})
	good := runScript(t, dir, nil, "scripts/check.sh", "good", "good")
	accepts(t, good)
	if !strings.Contains(good.output, "every gate passed") || !strings.Contains(good.output, "total") {
		t.Fatalf("the summary lacks the verdict or the total time:\n%s", good.output)
	}
	// A failing gate in the middle does not hide the gates after it, and the run still fails.
	bad := runScript(t, dir, nil, "scripts/check.sh", "good", "bad", "good")
	refuses(t, bad, "FAILED: bad")
	if strings.Count(bad.output, "== good") != 2 {
		t.Fatalf("the gate after the failure did not run:\n%s", bad.output)
	}
}

// A gate that says it was skipped shows as skipped in the table, and a gate that fails never does.
func TestCheckShowsASkippedGate(t *testing.T) {
	t.Parallel()
	dir := testlib.WriteTree(t, map[string]string{"Makefile": "skip:\n\t@echo skipped > $$GATE_RESULT_FILE\nfail:\n\t@echo skipped > $$GATE_RESULT_FILE; false\nplain:\n\t@true\n.PHONY: skip fail plain\n"})
	r := runScript(t, dir, nil, "scripts/check.sh", "skip", "plain")
	accepts(t, r)
	if !strings.Contains(r.output, "skip         skipped") || !strings.Contains(r.output, "plain        ok") {
		t.Fatalf("the table does not show the skip, and only the skip:\n%s", r.output)
	}
	refuses(t, runScript(t, dir, nil, "scripts/check.sh", "fail"), "FAILED: fail")
	if f := runScript(t, dir, nil, "scripts/check.sh", "fail"); strings.Contains(f.output, "fail         skipped") {
		t.Fatalf("a failing gate showed as skipped:\n%s", f.output)
	}
}
