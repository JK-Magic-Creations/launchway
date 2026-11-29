package pipeline

// The plan of which steps a path rule lets run: pure code, no git, no database.
//
// A step with a `when: { changed }` rule is compared with the newest commit at which it is known good (its base),
// not with the push before it. Whoever builds the plan supplies the base, the record of what each step's definition
// was at that base, and a way to ask which files changed between two commits. Anything not known (no base, no record,
// a changed definition, a lookup that failed or listed too many files) makes the step run: a plan can only ever run
// more than the rule alone would, never less.
//
// A step that runs brings every step it needs, however far back, so that a step is never "not run because a step it
// needs was skipped".

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
)

// MaxPlanSteps is the most steps a plan judges: the most a pipeline may have once its loops are expanded. A pipeline
// with more is not planned at all and every step runs.
const MaxPlanSteps = 500

// ChangeLookup answers which files changed between two commits. An error, or a ChangeSet that is not Known, or one with
// more than MaxChangedFiles files, means "not known".
type ChangeLookup interface {
	ChangedBetween(base, head string) (*ChangeSet, error)
}

// PathBase is the commit steps are compared with, and the Flight that established it.
type PathBase struct {
	Commit string `json:"commit"`
	Run    string `json:"run,omitempty"`
	Number int    `json:"number,omitempty"`
}

// StepRecord is what is known of one step at the base: the fingerprint of its definition then, and where it last
// actually passed (which may be older than the base, when later commits were found not to need it).
type StepRecord struct {
	Fingerprint  string `json:"fingerprint"`
	PassedCommit string `json:"passed_commit,omitempty"`
	PassedRun    string `json:"passed_run,omitempty"`
	PassedNumber int    `json:"passed_number,omitempty"`
}

// StepPlan is the plan for one step.
type StepPlan struct {
	// Runs is false only when the step's path rule found nothing it watches changed since the base.
	Runs bool `json:"runs"`
	// Known says the step was compared with a base. When false, Why says why not.
	Known bool   `json:"known"`
	Why   string `json:"why,omitempty"`
	// Changed is the first changed file the step watches, when that is why it runs.
	Changed string `json:"changed,omitempty"`
	// NeededBy names a step that runs and needs this one, when that is why this one runs.
	NeededBy    string `json:"needed_by,omitempty"`
	Fingerprint string `json:"fingerprint,omitempty"`
	// The base the step was compared with, when Known; and where it last passed.
	Base         PathBase `json:"base,omitempty"`
	PassedCommit string   `json:"passed_commit,omitempty"`
	PassedRun    string   `json:"passed_run,omitempty"`
	PassedNumber int      `json:"passed_number,omitempty"`
}

// PathPlan is the plan for one pipeline at one head. Steps has the steps with a path rule, and any other step it was
// asked about is not listed: it runs or not by its own conditions.
type PathPlan struct {
	Head  string              `json:"head"`
	Steps map[string]StepPlan `json:"steps,omitempty"`
}

// SkipReason is the words for a step the plan skips, or "" when it runs. For example: "skipped by path rule: nothing
// it watches has changed since 9f8e7d6c (Flight 815), where it last passed".
func (sp StepPlan) SkipReason() string {
	if sp.Runs {
		return ""
	}
	s := PathSkipPrefix + "nothing it watches has changed since " + shortSHA(sp.Base.Commit)
	if sp.Base.Number > 0 {
		s += fmt.Sprintf(" (Flight %d)", sp.Base.Number)
	}
	switch {
	case sp.PassedCommit == "" || sp.PassedCommit == sp.Base.Commit:
		s += ", where it last passed"
	default:
		s += ", which it covers; it last passed at " + shortSHA(sp.PassedCommit)
		if sp.PassedNumber > 0 {
			s += fmt.Sprintf(" (Flight %d)", sp.PassedNumber)
		}
	}
	return s
}

// RunReason is the words for why a step with a path rule runs, or "" when it is skipped.
func (sp StepPlan) RunReason() string {
	switch {
	case !sp.Runs:
		return ""
	case sp.NeededBy != "":
		return "needed by " + sp.NeededBy
	case !sp.Known:
		return sp.Why
	case sp.Changed != "":
		return fmt.Sprintf("%s changed since %s", sp.Changed, shortSHA(sp.Base.Commit))
	}
	return ""
}

func shortSHA(s string) string {
	if len(s) > 8 {
		return s[:8]
	}
	return s
}

// PlanInput is what BuildPathPlan judges.
type PlanInput struct {
	Pipeline *Pipeline // expanded and bound: variables are already in its steps
	Head     string
	// Base is the one commit every step is compared with; nil means not known, and every step runs.
	Base *PathBase
	// Records is what is known of each step (by expanded id) at Base. A step with no record, or with a record whose
	// fingerprint differs from its current one, is not known and runs.
	Records map[string]StepRecord
	// Inputs are the Flight's input values; Ctx is the run's static context (event, branch, tag, inputs).
	Inputs map[string]string
	Ctx    Context
	Lookup ChangeLookup
}

// BuildPathPlan judges every step with a path rule against the base, then closes the result over needs (Close).
// It makes at most one lookup. A nil pipeline gives an empty plan.
func BuildPathPlan(in PlanInput) *PathPlan {
	plan := &PathPlan{Head: in.Head, Steps: map[string]StepPlan{}}
	if in.Pipeline == nil {
		return plan
	}
	steps := in.Pipeline.Steps
	tooMany := len(steps) > MaxPlanSteps

	// One lookup for the one base.
	var cs *ChangeSet
	baseWhy := ""
	switch {
	case in.Base == nil || in.Base.Commit == "":
		baseWhy = "no earlier commit is known where it passed"
	case in.Lookup == nil:
		baseWhy = "the files changed since " + shortSHA(in.Base.Commit) + " cannot be told"
	default:
		c, err := in.Lookup.ChangedBetween(in.Base.Commit, in.Head)
		switch {
		case err != nil:
			baseWhy = "the files changed since " + shortSHA(in.Base.Commit) + " could not be listed"
		case c == nil || !c.Known:
			baseWhy = "the files changed since " + shortSHA(in.Base.Commit) + " are not known"
		case len(c.Files) > MaxChangedFiles:
			baseWhy = fmt.Sprintf("more than %d files changed since %s", MaxChangedFiles, shortSHA(in.Base.Commit))
		default:
			cs = c
		}
	}

	for _, s := range steps {
		if s.When == nil || len(s.When.Changed) == 0 {
			continue
		}
		sp := StepPlan{Runs: true, Fingerprint: StepFingerprint(in.Pipeline, s, in.Inputs)}
		if sp.Fingerprint == "" {
			sp.Why = "its definition cannot be fingerprinted"
			plan.Steps[s.ID] = sp
			continue
		}
		rec, haveRec := in.Records[s.ID]
		switch {
		case tooMany:
			sp.Why = "the pipeline has too many steps to plan"
		case baseWhy != "":
			sp.Why = baseWhy
		case !haveRec:
			sp.Why = "no pass of this step is recorded"
		case rec.Fingerprint != sp.Fingerprint:
			sp.Why = "its definition has changed since it last passed"
		default:
			sp.Known = true
			sp.Base = *in.Base
			sp.PassedCommit, sp.PassedRun, sp.PassedNumber = rec.PassedCommit, rec.PassedRun, rec.PassedNumber
			sp.Runs = false
			for _, f := range cs.Files {
				if Selects(s.When.Changed, f) {
					sp.Runs, sp.Changed = true, f
					break
				}
			}
		}
		plan.Steps[s.ID] = sp
	}

	// Which steps would run if the plan allowed it, then closure over their needs.
	may := mayRunSet(steps, in.Ctx, plan)
	for id, by := range Close(steps, may) {
		sp, ok := plan.Steps[id]
		if !ok || sp.Runs {
			continue
		}
		sp.Runs, sp.NeededBy = true, by
		plan.Steps[id] = sp
	}
	return plan
}

// mayRunSet is the steps that may run. A step with a path rule runs by the plan's decision. A step with none runs only
// if every step it needs may run, because a skipped need blocks it (it is "not run because X skipped"); it does not
// bring that need in. A cycle (which Bind refuses) counts as not running.
func mayRunSet(steps []*Step, ctx Context, plan *PathPlan) map[string]bool {
	byID := make(map[string]*Step, len(steps))
	for _, s := range steps {
		byID[s.ID] = s
	}
	const inProgress, yes, no = 1, 2, 3
	state := map[string]int{}
	var walk func(s *Step) bool
	walk = func(s *Step) bool {
		switch state[s.ID] {
		case inProgress, no:
			return false
		case yes:
			return true
		}
		state[s.ID] = inProgress
		ok := true
		if sp, ruled := plan.Steps[s.ID]; ruled {
			ok = sp.Runs
		} else {
			for _, n := range s.Needs {
				if d := byID[n]; d != nil && !walk(d) {
					ok = false
				}
			}
		}
		ok = ok && MayRun(s, ctx, true)
		state[s.ID] = no
		if ok {
			state[s.ID] = yes
		}
		return ok
	}
	may := map[string]bool{}
	for _, s := range steps {
		if walk(s) {
			may[s.ID] = true
		}
	}
	return may
}

// MayRun says whether a step may run in a Flight, given whether its path rule lets it (pathRuns). It is the question
// closure asks, so it errs towards yes: a condition that depends on another step's output is taken as holding. A
// rollback step, and a step that runs only after a failure or whatever happened upstream (upstream: failed or always),
// never force the steps they need: they run only on failure, or tolerate a skipped need.
func MayRun(s *Step, ctx Context, pathRuns bool) bool {
	if s == nil || !pathRuns || s.IsRollback() {
		return false
	}
	if s.When == nil {
		return true
	}
	if s.When.UpstreamRule() != UpstreamSucceeded {
		return false
	}
	// Judge the conditions that are known now: not the path rule (that is pathRuns) and not an output.
	c := *s.When
	c.Changed = nil
	if c.Output != "" {
		c.Output, c.Equals = "", nil
	}
	ctx.Changed = nil
	return c.Match(ctx)
}

// Close returns the steps that must also run because a step in may needs them, directly or through other steps, with
// the step that needs them (the first in pipeline order to reach them). Steps already in may are not returned. The
// walk visits each step once, so it ends on any graph, and costs steps plus needs.
func Close(steps []*Step, may map[string]bool) map[string]string {
	byID := make(map[string]*Step, len(steps))
	for _, s := range steps {
		byID[s.ID] = s
	}
	forced := map[string]string{}
	var queue []string
	for _, s := range steps {
		if may[s.ID] {
			queue = append(queue, s.ID)
		}
	}
	for len(queue) > 0 {
		id := queue[0]
		queue = queue[1:]
		for _, n := range byID[id].Needs {
			if _, known := byID[n]; !known || may[n] {
				continue
			}
			if _, done := forced[n]; done {
				continue
			}
			forced[n] = id
			queue = append(queue, n)
		}
	}
	return forced
}

// StepFingerprint is the first 16 hex characters of the SHA-256 of the step's canonical expanded definition: the step
// itself (without its description, with its `when`, its needs and its environment, in which variables are already
// substituted), the pipeline's workspace, the commits of the libraries it uses, and the Flight's inputs. A secret is
// named by where it is kept (store, key, field), never by its value, so rotating one changes nothing. Defaults are
// already part of the step when it is parsed. A field added to Step must be omitempty, or every fingerprint changes. "" means it could not be made (not known).
func StepFingerprint(p *Pipeline, s *Step, inputs map[string]string) string {
	b, err := canonicalStep(p, s, inputs)
	if err != nil {
		return "" // not known: a plan runs the step
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])[:16]
}

type fpLibrary struct {
	Name, Repo, Version, Commit string
}

func canonicalStep(p *Pipeline, s *Step, inputs map[string]string) ([]byte, error) {
	cp := *s
	cp.Description = ""
	doc := struct {
		Step      *Step             `json:"step"`
		Workspace *Workspace        `json:"workspace,omitempty"`
		Libraries []fpLibrary       `json:"libraries,omitempty"`
		Inputs    map[string]string `json:"inputs,omitempty"`
	}{Step: &cp, Inputs: inputs}
	if p != nil {
		doc.Workspace = p.Workspace
		for _, l := range p.Libraries {
			v := l.Wanted()
			doc.Libraries = append(doc.Libraries, fpLibrary{l.Name, l.Repo, v, l.Commit})
		}
		sort.Slice(doc.Libraries, func(i, j int) bool { return doc.Libraries[i].Name < doc.Libraries[j].Name })
	}
	return json.Marshal(doc) // maps are written in key order: the bytes are canonical
}
