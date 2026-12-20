package pulls

import "strings"

// The three results a required check can be in, and the explicit "not applicable" (GIT-24, review.md): a required check is satisfied
// only by a pass or by "not applicable" that a pipeline's path rules reported. A missing result is pending, never a pass.
const (
	CheckPending       = "pending"
	CheckPassed        = "passed"
	CheckFailed        = "failed"
	CheckNotApplicable = "not_applicable"
)

// Check is the result of one pipeline or one step on the head of a pull request.
type Check struct {
	// Name is the pipeline (build) or the step (build/test); a matrix member is build/test[go=1.26].
	Name   string
	State  string
	Source string
}

// Satisfied says a result satisfies a required check.
func Satisfied(state string) bool { return state == CheckPassed || state == CheckNotApplicable }

// Matches says whether a required name asks for a check: the exact name, a bare step name, or the base of a matrix.
// A step repeated by for_each is several checks, ci/test[go=1.26] and so on. Naming ci/test (or test) asks for all of them, so the
// group is one check; naming a member, ci/test[go=1.26], asks for that one alone.
func Matches(required, check string) bool {
	if required == check {
		return true
	}
	if !strings.Contains(required, "[") {
		if base, ok := memberBase(check); ok && Matches(required, base) {
			return true
		}
	}
	if !strings.Contains(required, "/") {
		_, step, ok := strings.Cut(check, "/")
		return ok && step == required
	}
	return false
}

// IsRequired says whether any of the rule's required names asks for the check.
func IsRequired(required []string, check string) bool {
	for _, r := range required {
		if Matches(r, check) {
			return true
		}
	}
	return false
}

func memberBase(check string) (string, bool) {
	if !strings.HasSuffix(check, "]") {
		return check, false
	}
	i := strings.LastIndex(check, "[")
	if i <= 0 {
		return check, false
	}
	return check[:i], true
}

func rank(state string) int {
	switch state {
	case CheckPassed:
		return 0
	case CheckNotApplicable:
		return 1
	case CheckPending:
		return 2
	}
	return 3 // failed, and any word nobody knows: never better than a failure
}

// Required finds the result a required name stands for: the worst of the checks it matches, where the worst member of a matrix wins.
// When no check matches, the result is pending (GIT-24): a pipeline that never ran blocks the merge and is not a pass.
func Required(checks []Check, required string) Check {
	worst := Check{Name: required, State: CheckPending}
	found := false
	for _, c := range checks {
		if !Matches(required, c.Name) {
			continue
		}
		if !found || rank(c.State) > rank(worst.State) {
			worst, found = c, true
		}
	}
	return worst
}
