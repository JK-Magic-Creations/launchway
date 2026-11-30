package api

import (
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway/internal/engine"
)

func passedWithScansThatCouldNotRun() *engine.RunSummary {
	return &engine.RunSummary{ID: "run_1", Number: 7, Pipeline: "ship", Status: engine.RunSucceeded, CouldNotRun: 2, CouldNotRunSteps: []string{"inspect-vuln-deps", "audit-pip"}}
}

// Every place that says a Flight passed says, too, when some of its scans could not run.
func TestEveryPlaceThatSaysPassedSaysWhenScansCouldNotRun(t *testing.T) {
	ran, noRun := &engine.RunSummary{ID: "run_1", Number: 7, Pipeline: "ship", Status: engine.RunSucceeded}, passedWithScansThatCouldNotRun()

	// The launch line (and so the pull request's checks, Activity and the repository's lines).
	d := &engine.RunDetail{RunSummary: *ran}
	if tone, now := whereItIs(d, nil); tone != "ok" || now != "Everything passed." {
		t.Errorf("a clean Flight: %s %q", tone, now)
	}
	d = &engine.RunDetail{RunSummary: *noRun}
	if tone, now := whereItIs(d, nil); tone == "ok" || strings.Contains(now, "Everything passed") || !strings.Contains(now, "2 steps could not run") || !strings.Contains(now, "audit-pip") {
		t.Errorf("a Flight with scans that could not run reads as clean: %s %q", tone, now)
	}

	// The badge.
	if v, _ := badgeOf(ran); v != "passing" {
		t.Errorf("badge of a clean Flight: %q", v)
	}
	if v, c := badgeOf(noRun); v == "passing" || !strings.Contains(v, "could not run") || c == "#15803d" {
		t.Errorf("badge: %q %s", v, c)
	}

	// The commit status and the check sent to the forge.
	if r := runResult(ran, ""); r.Summary != "Flight #7 passed" {
		t.Errorf("status of a clean Flight: %q", r.Summary)
	}
	if r := runResult(noRun, ""); !strings.Contains(r.Summary, "passed") || !strings.Contains(r.Summary, "2 steps could not run") {
		t.Errorf("status: %q", r.Summary)
	}

	// The activity list.
	if got := changedSince("running", "succeeded", 7, 0); got != "Flight #7 has finished: it passed." {
		t.Errorf("%q", got)
	}
	if got := changedSince("running", "succeeded", 7, 2); !strings.Contains(got, "could not run") || strings.HasSuffix(got, "it passed.") {
		t.Errorf("%q", got)
	}

	// The MCP summary line.
	if got := mcpPassedWords(ran); got != "Run #7 succeeded." {
		t.Errorf("%q", got)
	}
	if got := mcpPassedWords(noRun); !strings.Contains(got, "succeeded") || !strings.Contains(got, "2 steps could not run") {
		t.Errorf("%q", got)
	}
}
