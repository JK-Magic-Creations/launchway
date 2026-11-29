package pipeline

// The plan of which steps a path rule lets run: pure code, no git, no database.
//
// A step with a `when: { changed }` rule is compared with the newest commit at which it is known good (its base),
// not with the push before it. Whoever builds the plan supplies the base, the record of what each step's definition
// was at that base, and a way to ask which files changed between two commits. Anything not known (no base, no record,
// a changed definition, a lookup that failed or listed too many files) makes the step run: a plan can only ever run
// more than the rule alone would, never less.
//
// A step that runs brings every step it needs, however far back, so that a step that runs is never "not run because a
// step it needs was skipped". A step with no path rule counts as running when any step it needs runs.

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"sort"
)

// ChangeLookup answers which files changed between two commits. An error, or a ChangeSet that is not Known, or one with
// more than MaxChangedFiles files, means "not known".
type ChangeLookup interface {
	ChangedBetween(base, head string) (*ChangeSet, error)
}

// PathBase is the commit steps are compared with, and the Flight that established it. In a plan, Changes is what
// changed between the commit and the head (the plan keeps only bases whose change is known).
type PathBase struct {
	Commit  string     `json:"commit"`
	Run     string     `json:"run,omitempty"`
	Number  int        `json:"number,omitempty"`
	Changes *ChangeSet `json:"changes,omitempty"`
}

// StepRecord is what is known of one step at the base: the fingerprint of its definition then, and where it last
// actually passed (which may be older than the base, when later commits were found not to need it).
type StepRecord struct {
	Fingerprint  string `json:"fingerprint"`
	PassedCommit string `json:"passed_commit,omitempty"`
	PassedRun    string `json:"passed_run,omitempty"`
	PassedNumber int    `json:"passed_number,omitempty"`
}

// StepPlan is the plan for one step with a path rule.
type StepPlan struct {
	// Runs is false only when the step's path rule found nothing it watches changed since its base.
	Runs bool `json:"runs"`
	// Base is the index into PathPlan.Bases of the base the step was compared with, or -1 when not known; Why then
	// says why not.
	Base int    `json:"base"`
	Why  string `json:"why,omitempty"`
	// Changed is the first changed file the step watches, when that is why it runs.
	Changed string `json:"changed,omitempty"`
	// NeededBy names a step that runs and needs this one, when that is why this one runs.
	NeededBy    string `json:"needed_by,omitempty"`
	Fingerprint string `json:"fingerprint,omitempty"`
	// Where the step last passed, from its record.
	PassedCommit string `json:"passed_commit,omitempty"`
	PassedRun    string `json:"passed_run,omitempty"`
	PassedNumber int    `json:"passed_number,omitempty"`
}

// PathPlan is the plan for one pipeline at one head. Steps has the steps with a path rule; any other step is not
// listed and runs or not by its own conditions. Bases are the bases steps were compared with, whose change is known.
type PathPlan struct {
	Head  string              `json:"head"`
	Bases []PathBase          `json:"bases,omitempty"`
	Steps map[string]StepPlan `json:"steps,omitempty"`
}

// SkipReason is the words for a step the plan skips, or "" when it runs or is not in the plan. For example: "skipped
// by path rule: nothing it watches has changed since 9f8e7d6c (Flight 815), where it last passed".
func (pl *PathPlan) SkipReason(id string) string {
	sp, ok := pl.Steps[id]
	if !ok || sp.Runs || sp.Base < 0 || sp.Base >= len(pl.Bases) {
		return ""
	}
	b := pl.Bases[sp.Base]
	s := PathSkipPrefix + "nothing it watches has changed since " + shortSHA(b.Commit)
	if b.Number > 0 {
		s += fmt.Sprintf(" (Flight %d)", b.Number)
	}
	switch {
	case sp.PassedCommit == "" || sp.PassedCommit == b.Commit:
		s += ", where it last passed"
	default:
		s += ", which it covers; it last passed at " + shortSHA(sp.PassedCommit)
		if sp.PassedNumber > 0 {
			s += fmt.Sprintf(" (Flight %d)", sp.PassedNumber)
		}
	}
	return s
}

// RunReason is the words for why a step with a path rule runs, or "" when it is skipped or not in the plan.
func (pl *PathPlan) RunReason(id string) string {
	sp, ok := pl.Steps[id]
	switch {
	case !ok || !sp.Runs:
		return ""
	case sp.NeededBy != "":
		return "needed by " + sp.NeededBy
	case sp.Base < 0 || sp.Base >= len(pl.Bases):
		return sp.Why
	case sp.Changed != "":
		return fmt.Sprintf("%s changed since %s", sp.Changed, shortSHA(pl.Bases[sp.Base].Commit))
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
	// Ctx is the run's static context: event, branch, tag and the input values (which are fingerprinted too). A plan is
	// not made for a draft: with the draft event nothing is known and every step runs.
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
	tooMany := len(steps) > MaxExpandedSteps

	// One lookup for the one base.
	var cs *ChangeSet
	baseWhy := ""
	switch {
	case in.Ctx.Event == EventDraft:
		baseWhy = "a draft is not planned by path"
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
			if c != nil && c.Why != "" {
				baseWhy += ": " + c.Why
			}
		case len(c.Files) > MaxChangedFiles:
			baseWhy = fmt.Sprintf("more than %d files changed since %s", MaxChangedFiles, shortSHA(in.Base.Commit))
		default:
			cs = c
			b := *in.Base
			b.Changes = c
			plan.Bases = []PathBase{b}
		}
	}

	for _, s := range steps {
		if s.When == nil || len(s.When.Changed) == 0 {
			continue
		}
		sp := StepPlan{Runs: true, Base: -1, Fingerprint: StepFingerprint(in.Pipeline, s, in.Ctx.Inputs)}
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
			sp.Base = 0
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

// mayRunSet is the steps that may run. A step with a path rule runs by the plan's decision. A step with no rule runs
// whenever its own conditions allow it and it has no needs or at least one need may run: it then brings every need
// (Close), so it is never "not run because a need was skipped" while another need runs. A step all of whose needs are
// skipped is blocked, as before: nothing it depends on has changed. A cycle (which Bind refuses) counts as not running.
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
		} else if len(s.Needs) > 0 {
			ok = false
			for _, n := range s.Needs {
				if d := byID[n]; d != nil && walk(d) {
					ok = true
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
// never force the steps they need: they run only on failure, or tolerate a skipped need. A draft is never planned.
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
	if ctx.Event == EventDraft {
		// With Changed cleared, Match would no longer treat a rule that only watches paths as free of the draft guard.
		return false
	}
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
// substituted), the containers it uses (its named container and its services), the pipeline's runner selector,
// timeout and workspace, the commits of the libraries it uses (and those they require), and the Flight's inputs. A
// secret is named by where it is kept (store, key, field), never by its value, so rotating one changes nothing.
// Defaults are already part of the step when it is parsed. A field added to Step must be omitempty, or every
// fingerprint changes. "" means it could not be made (not known).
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
		Step       *Step             `json:"step"`
		Containers []Container       `json:"containers,omitempty"`
		Runner     *RunnerSelector   `json:"runner,omitempty"`
		Timeout    Duration          `json:"timeout,omitempty"`
		Workspace  *Workspace        `json:"workspace,omitempty"`
		Libraries  []fpLibrary       `json:"libraries,omitempty"`
		Inputs     map[string]string `json:"inputs,omitempty"`
	}{Step: &cp, Inputs: inputs}
	if p != nil {
		doc.Containers = containersOf(p, s)
		doc.Runner, doc.Timeout, doc.Workspace = p.Runner, p.Timeout, p.Workspace
		doc.Libraries = librariesOf(p)
	}
	return json.Marshal(doc) // maps are written in key order: the bytes are canonical
}

// containersOf is the containers the step uses, by name: its own named container, the one its image runs in, and the
// services it starts (the ones it lists, or every service when it lists none).
func containersOf(p *Pipeline, s *Step) []Container {
	names := map[string]bool{}
	if s.Container != "" {
		names[s.Container] = true
	}
	if n := p.ContainerFor(s); n != "" {
		names[n] = true
		for _, c := range p.Containers {
			if c.Service && (!s.ServicesSet || slices.Contains(s.Services, c.Name)) {
				names[c.Name] = true
			}
		}
	}
	var out []Container
	for _, c := range p.Containers {
		if names[c.Name] {
			out = append(out, *c)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// librariesOf is the libraries of the pipeline and, through their requires, those they need, once each by name.
func librariesOf(p *Pipeline) []fpLibrary {
	seen := map[*Library]bool{}
	byName := map[string]fpLibrary{}
	var walk func(l *Library)
	walk = func(l *Library) {
		if l == nil || seen[l] {
			return
		}
		seen[l] = true
		byName[l.Name+"\x00"+l.Repo] = fpLibrary{l.Name, l.Repo, l.Wanted(), l.Commit}
		for _, r := range l.Requires {
			walk(r)
		}
	}
	for _, l := range p.Libraries {
		walk(l)
	}
	out := make([]fpLibrary, 0, len(byName))
	for _, l := range byName {
		out = append(out, l)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Name != out[j].Name {
			return out[i].Name < out[j].Name
		}
		return out[i].Repo < out[j].Repo
	})
	return out
}
