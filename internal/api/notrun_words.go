package api

import (
	"fmt"
	"strings"

	"github.com/jk-magic-creations/launchway/internal/engine"
)

// notRunWords says, in plain words, that some steps of a Flight did no work (a tool was missing, crashed or could not
// reach its data): "2 steps could not run: inspect-vuln-deps, audit-pip". Empty when every step did.
func notRunWords(n int, steps []string) string {
	if n <= 0 {
		return ""
	}
	noun := "steps"
	if n == 1 {
		noun = "step"
	}
	w := fmt.Sprintf("%d %s could not run", n, noun)
	if len(steps) > 0 {
		w += ": " + strings.Join(steps, ", ")
	}
	return w
}

// badgeOf is the words and the color of a Flight's status badge.
func badgeOf(run *engine.RunSummary) (value, color string) {
	switch run.Status {
	case engine.RunSucceeded:
		if run.CouldNotRun > 0 {
			return "passing, scans could not run", "#a16207" // amber, not the green of a clean pass
		}
		return "passing", "#15803d"
	case engine.RunFailed:
		return "failing", "#b91c1c"
	case engine.RunRunning:
		return "running", "#1d4ed8"
	case engine.RunQueued:
		return "waiting", "#6b7280"
	case engine.RunCanceled:
		return "canceled", "#a16207"
	}
	return "no Flights", "#6b7280"
}

// mcpPassedWords is the line the run tools give for a Flight that succeeded.
func mcpPassedWords(d *engine.RunSummary) string {
	w := fmt.Sprintf("Run #%d succeeded", d.Number)
	if n := notRunWords(d.CouldNotRun, d.CouldNotRunSteps); n != "" {
		return w + ", but " + n + " (nothing was checked there)."
	}
	return w + "."
}
