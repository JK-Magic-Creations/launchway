package pulls

import (
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// CheckState is what is known of a check. The states a pipeline reports are the first five; the last is that of a check nobody reported.
type CheckState string

// The states of a check.
const (
	CheckPending CheckState = "pending"
	CheckPassed  CheckState = "passed"
	CheckFailed  CheckState = "failed"
	// CheckCanceled is a run that was stopped or skipped before it had a result.
	CheckCanceled CheckState = "canceled"
	// CheckSkipped is a check that had nothing to do for this change, by the filter of the paths or a condition of the pipeline file.
	CheckSkipped CheckState = "not_applicable"
	// CheckMissing is a check that did not report on this commit.
	CheckMissing CheckState = "missing"
)

// Satisfies says whether a merge may rest on the state.
func (s CheckState) Satisfies() bool { return s == CheckPassed || s == CheckSkipped }

// rank orders the states from the best to the worst: of several results under one name the worst is what holds.
func (s CheckState) rank() int {
	order := []CheckState{CheckPassed, CheckSkipped, CheckPending, CheckCanceled, CheckFailed}
	if at := slices.Index(order, s); at >= 0 {
		return at
	}
	return len(order) // a state this server does not know is the worst
}

// Check is one result for a change: of a pipeline when Step is empty, or of one of its steps. Source is the id of the pipeline, whatever it is
// called, and Run the number of its run.
type Check struct {
	Source string
	Name   string
	Step   string
	// Head is the commit of the change the result is of.
	Head string
	Run  int64
	// Proposed says the pipeline file of the change itself was run, and not the one of the target. It is shown, and never what a merge rests on:
	// a change does not write its own judge.
	Proposed bool
	State    CheckState
}

// The bounds of the checks a rule asks for.
const (
	MaxRequiredChecks = 20
	MaxCheckName      = 200
)

// ValidCheckName says whether a rule may ask for a check by this name: a pipeline, or a pipeline and one of its steps with a slash between.
func ValidCheckName(name string) bool {
	return name != "" && len(name) <= MaxCheckName && utf8.ValidString(name) && strings.TrimSpace(name) == name && !strings.HasPrefix(name, "/") && !strings.HasSuffix(name, "/") &&
		!strings.ContainsFunc(name, func(r rune) bool { return !unicode.IsPrint(r) })
}

// CheckVerdict is what a required check comes to.
type CheckVerdict struct {
	Name  string
	State CheckState
	// Unseen says of a missing check that no run reported one of this name for a long time: the rule may have the name wrong.
	Unseen bool
}

// JudgeChecks says what each required check comes to for the commit head. A result counts when it is of that very commit and of the target's own
// pipeline file, and the result of a step only from the newest run of its pipeline: while that one goes on, what an earlier run said of the step
// is no answer. The members of a step that runs once for each value (test [linux], test [windows]) are one check under the name of the step, and
// so are pipelines that share a name: the worst of them holds. A check without a result is missing, which satisfies nothing.
func JudgeChecks(required []string, head string, results []Check) []CheckVerdict {
	newest := map[string]Check{}
	for _, c := range results {
		if c.Step == "" && c.Head == head && !c.Proposed {
			newest[c.Source] = c
		}
	}
	out := make([]CheckVerdict, 0, len(required))
	for _, name := range required {
		v := CheckVerdict{Name: name, State: CheckMissing}
		for _, c := range results {
			if c.Head != head || c.Proposed || !c.Named(name) {
				continue
			}
			state := c.State
			if of, ok := newest[c.Source]; c.Step != "" && (!ok || of.Run != c.Run) {
				state = CheckPending
			}
			if v.State == CheckMissing || state.rank() > v.State.rank() {
				v.State = state
			}
		}
		out = append(out, v)
	}
	return out
}

// Title is the name a check is shown and asked for by.
func (c Check) Title() string {
	if c.Step == "" {
		return c.Name
	}
	return c.Name + "/" + c.Step
}

// Named says whether a rule that asks for name asks for this check: by its own name, or by that of the step it is a member of.
func (c Check) Named(name string) bool {
	if c.Step == "" {
		return c.Name == name
	}
	of, step := c.Name+"/", c.Step
	return name == of+step || strings.HasSuffix(step, "]") && strings.HasPrefix(step, strings.TrimPrefix(name, of)+" [") && strings.HasPrefix(name, of)
}

// CheckBlockers are the reasons the required checks give, one for each state that holds the merge back, with the names it holds for.
func CheckBlockers(verdicts []CheckVerdict) []Blocker {
	var out []Blocker
	for i, v := range verdicts {
		if !v.State.Satisfies() && v.State.rank() == CheckState("").rank() && v.State != CheckMissing {
			verdicts[i].State = CheckPending // what is not understood is waited for
		}
	}
	for _, why := range []struct {
		state CheckState
		code  Code
		one   string
		more  string
	}{
		{CheckFailed, BlockCheckFailed, "the check %s failed", "the checks %s failed"},
		{CheckCanceled, BlockCheckFailed, "the check %s was stopped or skipped before it had a result; run it again", "the checks %s were stopped or skipped before they had a result; run them again"},
		{CheckPending, BlockCheckPending, "the check %s has not ended yet", "the checks %s have not ended yet"},
		{CheckMissing, BlockCheckMissing, "the check %s has not reported on this commit; the pipeline of that name does, when its file in the target branch starts it for pull requests",
			"the checks %s have not reported on this commit; the pipelines of those names do, when their files in the target branch start them for pull requests"},
	} {
		var names []string
		for _, v := range verdicts {
			if v.State == why.state {
				names = append(names, v.Name)
			}
		}
		if len(names) == 0 {
			continue
		}
		words := why.one
		if len(names) > 1 {
			words = why.more
		}
		text := strings.Replace(words, "%s", strings.Join(names, ", "), 1)
		if unseen := unseenOf(verdicts); why.state == CheckMissing && len(unseen) > 0 {
			text += ". " + UnseenChecks(unseen)
		}
		out = append(out, Blocker{Code: why.code, Text: text})
	}
	return out
}

func unseenOf(verdicts []CheckVerdict) []string {
	var out []string
	for _, v := range verdicts {
		if v.Unseen {
			out = append(out, v.Name)
		}
	}
	return out
}

// CheckSeenDays is for how many days a check that was reported counts as seen.
const CheckSeenDays = 30

// UnseenChecks says that no run reported checks of these names, which holds every merge back until one does.
func UnseenChecks(names []string) string {
	return "No run has reported a check named " + strings.Join(names, " or ") + " in the last " + strconv.Itoa(CheckSeenDays) +
		" days: a rule asks for a pipeline by its exact name, or for one of its steps as pipeline/step, and a name that is wrong holds every merge back"
}
