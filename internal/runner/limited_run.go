package runner

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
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

// LimitedMarker is the variable the runner sets, to 1, in the environment of a step that reads a limited store
// on a Station with tools. The helper reads it and then refuses flags that name a program to run and
// paths with a .. part. A pipeline cannot name LAUNCHWAY_* variables, so only the runner sets it.
const LimitedMarker = "LAUNCHWAY_STORE_LIMITED"

// limitedStore is the first limited store the job reads, or "" when it reads none or the Station has no tools.
func (r *Runner) limitedStore(job *engine.Job) string {
	if len(r.Tools) == 0 || r.Secrets == nil {
		return ""
	}
	for _, name := range slices.Sorted(maps.Keys(job.Secrets)) {
		if ref := job.Secrets[name]; r.Secrets.Limited(ref.Store) {
			return ref.Store
		}
	}
	return ""
}

// helperArgsAreSafe refuses the helper's flags that name a program (--command), and --dir and --config
// with a .. part. Absolute paths are allowed: the migration files are code that the engine runs wherever they
// are (the workspace, or the application's own image), and the helper keeps the revision files it reads inside
// the project directory. The arguments are plain words, so they are split at spaces. The helper checks the
// same when LimitedMarker is set.
func helperArgsAreSafe(script string) bool {
	words := strings.Fields(script)[1:]
	for i := 0; i < len(words); i++ {
		w := words[i]
		if !strings.HasPrefix(w, "-") {
			continue
		}
		name, val, hasVal := strings.Cut(strings.TrimLeft(w, "-"), "=")
		switch name {
		case "command":
			return false
		case "dir", "config":
			if !hasVal {
				if i+1 >= len(words) {
					return false
				}
				val, i = words[i+1], i+1
			}
			if slices.Contains(strings.Split(val, "/"), "..") {
				return false
			}
		}
	}
	return true
}

// checkLimitedRun returns why the job may not read the limited store it asks for, or "" when it may.
func (r *Runner) checkLimitedRun(job *engine.Job) string {
	store := r.limitedStore(job)
	if store == "" {
		return ""
	}
	why := fmt.Sprintf("Store %s is limited by branch and event, so the step that reads it must run the helper alone: its run must be one invocation of $LAUNCHWAY_TOOLS/launchway-db (or /launchway/bin/launchway-db) with plain arguments, and nothing else", store)
	if job.ImageBuild != nil || job.AI != nil || job.Custom != nil {
		return why + " (an image, ai or custom step is not that)"
	}
	script := strings.TrimRight(job.Script, " \t\r\n")
	if !helperOnly.MatchString(script) {
		return why + " (no second command, pipe, redirect, quote, expansion or substitution)"
	}
	if !helperArgsAreSafe(script) {
		return why + " (no --command, and no .. part in --dir or --config)"
	}
	if name := programChoice(job); name != "" {
		return why + " (the step or its container sets " + name + ", which chooses the program and the modules the engine runs)"
	}
	if job.Cache != nil {
		for _, c := range job.Cache.Caches {
			if len(c.KeyVersions) > 0 {
				return why + " (a cache with key.versions commands runs them in the step's image with the step's whole environment, so the step may not have one)"
			}
		}
	}
	return ""
}

// programChoosingVariables decide which program and which modules the helper's engine runs.
var programChoosingVariables = []string{"PATH", "PYTHONPATH", "VIRTUAL_ENV"}

// programChoice returns the first of them that the step's env or its container's env sets, or "". The
// lease's environment already holds the container's and the step's values, and the containers are checked too.
func programChoice(job *engine.Job) string {
	for _, name := range programChoosingVariables {
		if _, ok := job.Env[name]; ok {
			return name
		}
		cs := job.Containers
		if job.StepContainer != nil {
			cs = append(slices.Clone(cs), *job.StepContainer)
		}
		for _, c := range cs {
			if c.Name == job.Container || (job.StepContainer != nil && c.Name == job.StepContainer.Name) {
				if _, ok := c.Env[name]; ok {
					return name
				}
			}
		}
	}
	return ""
}

// markLimited sets LimitedMarker in the environment a step is given, when it reads a limited store.
func (r *Runner) markLimited(env map[string]string, job *engine.Job) {
	if r.limitedStore(job) != "" {
		env[LimitedMarker] = "1"
	}
}
