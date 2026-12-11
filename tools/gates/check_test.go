package gates

import (
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
)

const fakeMakefile = "good:\n\t@true\nbad:\n\t@false\n.PHONY: good bad\n"

func TestCheckRunsEveryGateAndFailsIfOneFails(t *testing.T) {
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
