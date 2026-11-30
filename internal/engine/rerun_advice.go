package engine

// Every piece of advice the engine gives after a refusal ("resume the run", "re-run from X") comes from this file, and is
// checked against what would be accepted: resume is recommended only where resume works (no deployment was opened, the run is
// not a rollback), a re-run from one step only where planRerun accepts it, else the re-run of the failed steps where that is
// accepted too, and otherwise a new run. The re-run of the failed steps starts a failed member of a deployment from its deploy
// step, which
// covers every failed and canceled one. Advice written anywhere else can contradict the planner and send a person round in
// a circle.

// rerunAdvice is the re-run to recommend instead of resuming. Each candidate is planned, and the first the planner accepts is
// returned: from one step (from), else the failed steps together (failedOnly, from ""), else neither (none: nothing the
// planner accepts, so the advice is to start a new run). failing, when not empty, is a step being refused right now: it counts
// as failed for the check, since the run has not recorded that yet.
func (st *RunState) rerunAdvice(failing string) (from string, failedOnly, none bool) {
	view := st.withFailed(failing)
	if t := view.rerunTarget(failing); t != "" {
		if _, err := planRerun(view, []string{t}, false); err == nil {
			return t, false, false
		}
	}
	if _, err := planRerun(view, nil, true); err == nil {
		return "", true, false
	}
	return "", false, true
}

// withFailed is st as it will be once step id is recorded as failed (st itself when id is empty or already failed).
func (st *RunState) withFailed(id string) *RunState {
	s := st.Steps[id]
	if id == "" || s == nil || s.Status == StepFailed || s.Status == StepCanceledS {
		return st
	}
	c := *st
	c.Steps = make(map[string]*StepState, len(st.Steps))
	for k, v := range st.Steps {
		c.Steps[k] = v
	}
	f := *s
	f.Status, f.Allowed = StepFailed, false
	c.Steps[id] = &f
	return &c
}

// canResume says whether the run may be resumed once it has ended.
func (st *RunState) canResume() bool { return !st.isRollbackRun() && st.openedDeployment() == "" }

// afterRefusal is the advice that ends a message about a step or run being refused: what to do once the cause is dealt with.
// failing is the step being refused now ("" for the run as a whole).
func (st *RunState) afterRefusal(failing string) string {
	if st.canResume() {
		return "resume the run"
	}
	if st.isRollbackRun() {
		return "start a new run"
	}
	from, failedOnly, none := st.rerunAdvice(failing)
	switch {
	case none:
		return "start a new run"
	case failedOnly:
		return "re-run its failed steps (Re-run failed steps, launchway runs rerun " + st.ID + " --failed, or retry_run with failed_only)"
	}
	return "re-run it from " + from
}

// planAlternative ends a refusal of planRerun: what else to do. Resume only where resume works; else the failed-only re-run
// when the request was not already that and the planner accepts it.
func planAlternative(orig *RunState, failed, advise bool) string {
	if !advise {
		return ""
	}
	switch {
	case orig.canResume() && (orig.Status == RunFailed || orig.Status == RunCanceled):
		return ", or resume the run"
	case !failed:
		if _, err := planRerunAdvised(orig, nil, true, false); err == nil {
			return ", or re-run the failed steps together"
		}
	}
	return ""
}

// rerunInstead is the advice in a refusal that points at a deploy step: re-run from it where the planner accepts that, else the
// failed steps together where it accepts that, else a step the refused one needs. With advise off it is empty.
func rerunInstead(orig *RunState, deployStep string, advise bool) string {
	if !advise {
		return "re-run from another step"
	}
	if _, err := planRerunAdvised(orig, []string{deployStep}, false, false); err == nil {
		return "re-run from " + deployStep + " (a new deployment attempt of the same version)"
	}
	if _, err := planRerunAdvised(orig, nil, true, false); err == nil {
		return "re-run the failed steps together (a new deployment attempt of the same version)"
	}
	return "re-run from a step it needs"
}
