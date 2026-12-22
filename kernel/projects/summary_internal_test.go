package projects

import "testing"

func TestOnlyTheNewestRunOfTheDefaultBranchSaysWhetherAResourceIsFailing(t *testing.T) {
	end := func(number int64, status string, onDefault bool) runReport {
		return runReport{Number: number, Status: status, OnDefaultBranch: onDefault}
	}
	for name, c := range map[string]struct {
		reports      []runReport
		failing      bool
		last         int64
		runs, failed int
	}{
		"a failure on the default branch":            {[]runReport{end(1, runFailed, true)}, true, 1, 1, 1},
		"a success clears it":                        {[]runReport{end(1, runFailed, true), end(2, runSucceeded, true)}, false, 2, 2, 1},
		"another branch neither marks nor clears":    {[]runReport{end(1, runFailed, true), end(2, runSucceeded, false), end(3, runFailed, false)}, true, 3, 3, 2},
		"a canceled run neither marks nor clears":    {[]runReport{end(1, runFailed, true), end(2, runCanceled, true)}, true, 2, 2, 1},
		"a late report of an older run says nothing": {[]runReport{end(3, runSucceeded, true), end(2, runFailed, true)}, false, 3, 2, 1},
		"a run that goes on is the last one":         {[]runReport{end(1, runFailed, true), {Number: 2, OnDefaultBranch: true}}, true, 2, 1, 1},
	} {
		var s workState
		var total dayCount
		for _, r := range c.reports {
			next, day := s.after(r)
			s, total.Runs, total.Failed = next, total.Runs+day.Runs, total.Failed+day.Failed
		}
		if s.IsFailing != c.failing || s.LastRunNumber != c.last || total.Runs != c.runs || total.Failed != c.failed {
			t.Errorf("%s: failing %v, last run %d, %d runs, %d failed", name, s.IsFailing, s.LastRunNumber, total.Runs, total.Failed)
		}
	}
}
