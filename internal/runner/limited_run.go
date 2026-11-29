package runner

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/jk-magic-creations/launchway/internal/engine"
)

// A secret store's value reaches the step as a variable of the whole step: every command of its run can read
// it. A store limited by branch and event is a credential for one job, so on a Station that places the
// helper (tools) a step that reads such a store must run the helper and nothing else.
//
// The check is on the text of the step's run, and is deliberately narrow: one invocation of the helper, by
// its path under LAUNCHWAY_TOOLS or /launchway/bin, followed by arguments made only of letters, digits and
// _ . / : = , @ % + - separated by single spaces. That leaves the shell nothing to interpret: no second
// command, pipe, redirect, quote, expansion, substitution, glob or comment. A step that is not a plain
// script (an image, ai or custom step) brings commands of its own and is refused.
var helperOnly = regexp.MustCompile(`^(\$LAUNCHWAY_TOOLS|/launchway/bin)/launchway-db( [A-Za-z0-9_./:=,@%+-]+)*$`)

// checkLimitedRun returns why the job may not read the limited store it asks for, or "" when it may.
func (r *Runner) checkLimitedRun(job *engine.Job) string {
	if len(r.Tools) == 0 || r.Secrets == nil {
		return ""
	}
	store := ""
	for _, ref := range job.Secrets {
		if r.Secrets.Limited(ref.Store) {
			store = ref.Store
			break
		}
	}
	if store == "" {
		return ""
	}
	why := fmt.Sprintf("Store %s is limited by branch and event, so the step that reads it must run the helper alone: its run must be one invocation of $LAUNCHWAY_TOOLS/launchway-db (or /launchway/bin/launchway-db) with plain arguments, and nothing else", store)
	if job.ImageBuild != nil || job.AI != nil || job.Custom != nil {
		return why + " (an image, ai or custom step is not that)"
	}
	if !helperOnly.MatchString(strings.TrimRight(job.Script, " \t\r\n")) {
		return why + " (no second command, pipe, redirect, quote, expansion or substitution)"
	}
	return ""
}
