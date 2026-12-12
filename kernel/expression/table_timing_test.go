package expression

import (
	"context"
	"slices"
	"testing"
	"time"
)

// What a call may take for real, per what it is charged. The run-time limit RunCost is at most 20 million steps and the
// timeout at most 5 seconds, so a step stands for at most 250 nanoseconds; a call that takes longer than its steps allow
// can be used to keep a server busy for longer than the limit says.
//
// This is not a gate: time on a loaded machine is not a number a gate can be built on (the check of allocation, which is
// the same at every run, is the gate: see table_ratio_test.go). It is the periodic check, `make timing`, run on a quiet
// machine, one test at a time, by the variable LAUNCHWAY_TIMING. Each call is run nine times and the median is taken; the
// handing in of the values (their check and their conversion) is outside the time measured, and a call is held to three
// times its steps at 250 nanoseconds each, plus three times what a call that does nothing takes (the same expression "1" on the
// same values, measured the same way, median of nine).
const (
	nanosecondsPerStep = 250.0
	timingMargin       = 3
	timingRuns         = 9
	// A call that fails has the failure explained once, which works out the part of the expression it came from.
	failureAllowance = 100 * time.Microsecond
)

// medianRun runs the checked expression on values timingRuns times and says the median of the time of the run itself.
func medianRun(c Checked, values map[string]any) (took time.Duration, steps uint64, failed, ok bool) {
	s := c.c.surface
	if err := s.beforeRun(context.Background(), values); err != nil {
		return 0, 0, false, false // the values are refused before anything runs
	}
	times := make([]time.Duration, 0, timingRuns)
	for i := 0; i < timingRuns; i++ {
		in := withMeter(s.forEval(values), newMeter(s.limits)) // outside the time measured
		start := time.Now()
		_, spent, err := c.c.run(context.Background(), in, s.limits.RunCost)
		times = append(times, time.Since(start))
		steps, failed = spent, err != nil
	}
	slices.Sort(times)
	return times[len(times)/2], steps, failed, true
}

// TestNoCallTakesLongerThanItIsCharged is the periodic check of time: every overload that a call can be written for, at
// each size and with each big number the allocation check uses, is held to timingMargin times its charge in time.
func TestNoCallTakesLongerThanItIsCharged(t *testing.T) {
	if underRace() || !timingRequested() {
		return // the periodic check of time: `make timing` asks for it
	}
	cases, total := ratioCases(t)
	ran := 0
	for s, list := range cases {
		one := mustCheck(t, s, "1")
		for _, rc := range list {
			c, ps := Check(s, rc.text)
			if len(ps) > 0 {
				continue
			}
			// A call over its allowance is measured again, twice, and fails only if it is over each time: a pause of the
			// collector or the scheduler makes one measure long, and an under-charged call is long at every one.
			var took, allowed, floor time.Duration
			var steps uint64
			ok, over := true, true
			for try := 0; try < 3 && over && ok; try++ {
				var failed bool
				took, steps, failed, ok = medianRun(c, rc.values)
				if !ok {
					break
				}
				floor, _, _, _ = medianRun(one, rc.values)
				allowed = timingMargin * (floor + time.Duration(nanosecondsPerStep*float64(steps+1)))
				if failed {
					allowed += failureAllowance
				}
				over = took > allowed
			}
			if !ok {
				continue
			}
			ran++
			if over {
				t.Errorf("%s: %s (%s): %v for %d steps (allowed %v, an empty call takes %v)", rc.name, rc.id, rc.text, took, steps, allowed, floor)
			}
		}
	}
	t.Logf("%d of %d calls run", ran, total)
	if ran < 500 {
		t.Errorf("only %d calls could be run", ran)
	}
}
