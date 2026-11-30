package standards

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/jk-magic-creations/launchway/internal/findings"
)

// ExitCouldNotRun is the exit status a check's script ends with when its tool
// could not do its work (it is missing, it crashed, its data source could not
// be reached, or what it wrote cannot be read). It is not a result: the step
// is shown as "could not run", never as a pass and never as "found nothing".
const ExitCouldNotRun = 69

// exitCouldNotRunText is ExitCouldNotRun as the scripts write it (a test holds the two equal).
const exitCouldNotRunText = "69"

// CouldNotRunMarker starts the last line a script prints when it ends with
// ExitCouldNotRun; the rest of the line is the reason, in plain words.
const CouldNotRunMarker = "launchway: could not run: "

// The kinds of "could not run": why a scan did no work, in a form a program can read. A local cause will not clear by
// waiting (the tool is not installed, cannot be started, wrote no report or failed); an outside cause may (a data
// source that cannot be reached, a time limit).
const (
	NotRunToolMissing   = "tool_missing"
	NotRunNotExecutable = "not_executable"
	NotRunNoReport      = "no_report"
	NotRunToolFailed    = "tool_failed"
	NotRunUnreachable   = "source_unreachable"
	NotRunTimedOut      = "timed_out"
	NotRunSkipped       = "skipped"
)

// LocalNotRun says a could-not-run kind has a local cause, which waiting will not clear.
func LocalNotRun(kind string) bool {
	switch kind {
	case NotRunToolMissing, NotRunNotExecutable, NotRunNoReport, NotRunToolFailed, NotRunSkipped, NotRunTimedOut:
		return true
	}
	return false
}

// Policy is the effective profile as the gate needs it. It is made when the
// run is created and kept in the run's gate step, so the verdict can always
// be explained by what was in force then.
type Policy struct {
	ProfileVersion string            `json:"profile_version"`
	Checks         []PolicyCheck     `json:"checks"`
	FailOn         findings.Severity `json:"fail_on"`
	RequireFix     bool              `json:"require_fix"`
	// DefaultBranchBlocks: findings on the default branch fail the run.
	DefaultBranchBlocks bool `json:"default_branch_blocks"`
	// DefaultBranchRun: the run is for the default branch, so what it finds
	// is the backlog the other changes are measured against.
	DefaultBranchRun bool `json:"default_branch_run"`
	IncompleteFails  bool `json:"incomplete_fails"`
	// IncompleteSetting is gate.incomplete when somebody set it ("pass" or "fail"); empty when it is the default,
	// which fails a check set to block that could not run for a local cause and passes one that could not reach a
	// data source.
	IncompleteSetting string   `json:"incomplete_setting,omitempty"`
	Exemptions        []Ignore `json:"exemptions,omitempty"`
	// Notices repeat what the effective profile said, so the run page can
	// show them without looking the settings up again.
	Notices []string `json:"notices,omitempty"`
}

// PolicyCheck is a check that was added to the run.
type PolicyCheck struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	State State  `json:"state"`
	Kind  Kind   `json:"kind"`
}

// PolicyOf makes the policy of a run from an effective profile.
func PolicyOf(e Effective, now time.Time) Policy {
	p := Policy{ProfileVersion: e.ProfileVersion, FailOn: e.FailOn.V, RequireFix: e.RequireFix.V,
		DefaultBranchBlocks: e.DefaultBranch.V == Block, IncompleteFails: e.Incomplete.V == IncompleteFail, Notices: e.Notices}
	if e.Incomplete.From.Kind != "default" {
		p.IncompleteSetting = e.Incomplete.V // somebody set it: it overrides what the default does with the kind of cause
	}
	for _, c := range e.Checks {
		if c.Active {
			p.Checks = append(p.Checks, PolicyCheck{ID: c.ID, Title: c.Title, State: c.State.V, Kind: c.Kind})
		}
	}
	for _, x := range e.Exemptions {
		if !x.Expired {
			p.Exemptions = append(p.Exemptions, x.Ignore)
		}
	}
	return p
}

func (p Policy) state(check string) (State, bool) {
	for _, c := range p.Checks {
		if c.ID == check {
			return c.State, true
		}
	}
	return Off, false
}

// Decision is a person's decision about one finding, kept by the server.
type Decision struct {
	Fingerprint string    `json:"fingerprint"`
	Status      string    `json:"status"` // accepted-risk or false-positive
	Reason      string    `json:"reason"`
	By          string    `json:"by"`
	At          time.Time `json:"at"`
	Expires     time.Time `json:"expires"`
}

// Active reports whether the decision still counts.
func (d Decision) Active(now time.Time) bool { return now.Before(d.Expires) }

// Standing of a finding in a run.
const (
	StandingNew      = "new"      // introduced by this change
	StandingExisting = "existing" // already on the default branch
	StandingAccepted = "accepted" // a decision or exemption covers it
	StandingFalse    = "false-positive"
	StandingUnscored = "unscored" // no baseline exists yet
)

// Judged is a finding with what the gate made of it.
type Judged struct {
	Finding
	Standing string `json:"standing"`
	// Gating: it counts toward blocking.
	Gating bool `json:"gating,omitempty"`
	// Why says, for an accepted finding, who accepted it or which entry
	// covers it.
	Why string `json:"why,omitempty"`
}

// JudgeInput is what a verdict is made from.
type JudgeInput struct {
	Policy        Policy
	DefaultBranch bool
	Findings      []Finding
	// Ran are the checks whose step produced a report in this run.
	Ran map[string]bool
	// Baseline are the fingerprints open on the default branch, and
	// HasBaseline says the default branch has been inspected at all.
	Baseline    map[string]bool
	HasBaseline bool
	Decisions   map[string]Decision
	Now         time.Time
	// Why says, for a check that did not run, why, in plain words; Kinds says which kind of cause it was.
	Why   map[string]string
	Kinds map[string]string
}

// Verdict is the gate's answer.
type Verdict struct {
	Blocked bool `json:"blocked"`
	// Summary is the verdict in one or two sentences.
	Summary string `json:"summary"`
	// Counts by standing.
	New, Existing, Accepted int            `json:"-"`
	Counts                  map[string]int `json:"counts"`
	// Gating are the findings that cause a block.
	Gating     []Judged `json:"gating,omitempty"`
	Incomplete []string `json:"incomplete,omitempty"`
	// Why says, for each check in Incomplete, why it did not run.
	Why map[string]string `json:"why,omitempty"`
	// Kinds says, for each, the kind of cause (tool_missing, source_unreachable, ...).
	Kinds      map[string]string `json:"kinds,omitempty"`
	NoBaseline bool              `json:"no_baseline,omitempty"`
	// Ran and Total count the checks that ran and the checks the policies ask for.
	Ran   int `json:"ran"`
	Total int `json:"total"`
}

// Eligible reports whether a finding is of a kind and severity that may
// block under the policy, whatever its standing.
func (p Policy) Eligible(f Finding) bool {
	st, ok := p.state(f.Check)
	if !ok || st != Block {
		return false
	}
	if sevRank(f.Severity) < sevRank(p.FailOn) || f.Severity == findings.Unknown {
		return false
	}
	if p.RequireFix && f.Kind == KindVulnerability && f.FixedIn == "" && f.Reachable != "yes" {
		return false // nothing can be done yet: it is advice, not a block
	}
	if f.Kind == KindVulnerability && f.Reachable == "no" && f.Tool == "govulncheck" {
		return false // the module is listed but its vulnerable code is not called
	}
	return true
}

// Judge decides what a run's findings mean. The rule is the one in the
// guide: a change is blocked only by what it introduces, measured against
// the default branch; the default branch's own backlog is shown and does
// not fail the run unless the Standing orders say so; a decision about a
// finding (accepted risk, false positive) counts until it ends; a check
// that did not run is never taken for a clean result.
func Judge(in JudgeInput) Verdict {
	v := Verdict{Counts: map[string]int{}, NoBaseline: !in.HasBaseline && !in.DefaultBranch}
	ignored := func(f Finding) (string, string, bool) {
		if d, ok := in.Decisions[f.Fingerprint]; ok && d.Active(in.Now) {
			return d.Status, fmt.Sprintf("%s: %s", d.By, d.Reason), true
		}
		for _, ig := range in.Policy.Exemptions {
			if !ig.Expired(in.Now) && ig.Matches(f) {
				st := ig.Status
				if st == "" {
					st = StatusAccepted
				}
				return st, "the repository's own list: " + ig.Reason, true
			}
		}
		return "", "", false
	}
	for _, f := range in.Findings {
		j := Judged{Finding: f}
		switch status, why, ok := ignored(f); {
		case ok:
			j.Standing, j.Why = StandingAccepted, why
			if status == StatusFalsePositive {
				j.Standing = StandingFalse
			}
			v.Accepted++
		case in.DefaultBranch:
			j.Standing = StandingExisting
			v.Existing++
			if in.Policy.DefaultBranchBlocks && in.Policy.Eligible(f) {
				j.Gating = true
			}
		case !in.HasBaseline:
			j.Standing = StandingUnscored
			v.Existing++
		case in.Baseline[f.Fingerprint]:
			j.Standing = StandingExisting
			v.Existing++
		default:
			j.Standing = StandingNew
			v.New++
			if in.Policy.Eligible(f) {
				j.Gating = true
			}
		}
		v.Counts[j.Standing]++
		if j.Gating {
			v.Gating = append(v.Gating, j)
		}
	}
	sort.SliceStable(v.Gating, func(i, k int) bool { return sevRank(v.Gating[i].Severity) > sevRank(v.Gating[k].Severity) })
	for _, c := range in.Policy.Checks {
		if c.State == Off {
			continue
		}
		v.Total++
		if in.Ran[c.ID] {
			v.Ran++
			continue
		}
		v.Incomplete = append(v.Incomplete, c.ID)
		if why := in.Why[c.ID]; why != "" {
			if v.Why == nil {
				v.Why = map[string]string{}
			}
			v.Why[c.ID] = why
		}
		if c.State == Block && in.Policy.incompleteBlocks(in.Kinds[c.ID]) {
			v.Blocked = true
		}
		if k := in.Kinds[c.ID]; k != "" {
			if v.Kinds == nil {
				v.Kinds = map[string]string{}
			}
			v.Kinds[c.ID] = k
		}
	}
	if len(v.Gating) > 0 {
		v.Blocked = true
	}
	v.Summary = v.words(in)
	return v
}

func (v Verdict) words(in JudgeInput) string {
	var parts []string
	switch {
	case len(v.Gating) > 0 && in.DefaultBranch:
		parts = append(parts, fmt.Sprintf("Blocked: %d finding(s) on the default branch at %s or above, and the policies say the default branch must be clean.", len(v.Gating), in.Policy.FailOn))
	case len(v.Gating) > 0:
		parts = append(parts, fmt.Sprintf("Blocked: this change introduces %d finding(s) at %s or above.", len(v.Gating), in.Policy.FailOn))
	case v.Blocked:
		parts = append(parts, "Blocked: "+v.unfinished()+" did not run, and a required security scan that did not finish fails the Flight (gate.incomplete says otherwise).")
	case len(v.Incomplete) > 0:
		// Nothing blocks, but a verdict that reads as a clean pass would be untrue: say how many scans did not do their work.
		what := fmt.Sprintf("this change introduces nothing at %s or above in what was scanned.", in.Policy.FailOn)
		if in.DefaultBranch {
			what = "the default branch's backlog, as far as it was scanned, is recorded and does not fail the run."
		}
		parts = append(parts, fmt.Sprintf("Passed, but %d of %d scans could not run: %s", len(v.Incomplete), v.Total, what))
	default:
		parts = append(parts, fmt.Sprintf("Passed: this change introduces nothing at %s or above.", in.Policy.FailOn))
		if in.DefaultBranch {
			parts[0] = "Passed: the default branch's backlog is recorded and does not fail the run."
		}
	}
	if v.NoBaseline {
		parts = append(parts, "The default branch has not been inspected yet, so nothing can be compared and nothing blocks; the next run on the default branch sets the baseline.")
	} else if v.Existing > 0 && !in.DefaultBranch {
		parts = append(parts, fmt.Sprintf("%d existing finding(s) were already on the default branch and are not counted.", v.Existing))
	}
	if v.Accepted > 0 {
		parts = append(parts, fmt.Sprintf("%d finding(s) are accepted or marked as false positives.", v.Accepted))
	}
	if len(v.Incomplete) > 0 && (!v.Blocked || len(v.Gating) > 0) {
		if len(v.Gating) > 0 {
			parts = append(parts, fmt.Sprintf("%d of %d scans could not run.", len(v.Incomplete), v.Total))
		}
		parts = append(parts, "Did not finish: "+v.unfinished()+".")
	}
	return strings.Join(parts, " ")
}

// unfinished lists the checks that did not run, each with its reason when it is known.
func (v Verdict) unfinished() string {
	list := make([]string, len(v.Incomplete))
	for i, id := range v.Incomplete {
		list[i] = id
		if why := v.Why[id]; why != "" {
			list[i] += " (" + why + ")"
		}
	}
	return strings.Join(list, ", ")
}

// incompleteBlocks says whether a check set to block that did not run fails the verdict. A setting somebody made
// (gate.incomplete) decides, in both directions. Without one, a cause that is local and will not clear by waiting
// (the tool is missing, cannot be started, wrote no report or failed; the check was left out) fails; an outside
// data source that could not be reached, or a time limit, passes with the verdict marked. A policy kept by an older
// server has only IncompleteFails, which counts as a setting. A cause that is not known does not block by default.
func (p Policy) incompleteBlocks(kind string) bool {
	switch {
	case p.IncompleteSetting == IncompleteFail:
		return true
	case p.IncompleteSetting == IncompletePass:
		return false
	case p.IncompleteFails:
		return true
	}
	return LocalNotRun(kind)
}

// ParseNotRun reads the reason a script wrote after CouldNotRunMarker: an optional kind in square brackets, then the
// reason. A kind that is not one of the known ones is not taken; the kind is then tool_failed.
func ParseNotRun(rest string) (kind, reason string) {
	rest = strings.TrimSpace(rest)
	kind = NotRunToolFailed
	if strings.HasPrefix(rest, "[") {
		if i := strings.Index(rest, "]"); i > 0 {
			switch k := rest[1:i]; k {
			case NotRunToolMissing, NotRunNotExecutable, NotRunNoReport, NotRunToolFailed, NotRunUnreachable, NotRunTimedOut:
				kind, rest = k, strings.TrimSpace(rest[i+1:])
			}
		}
	}
	return kind, rest
}
