package pipeline

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

// fakeLookup answers from a table keyed by "base..head" and counts its calls.
type fakeLookup struct {
	sets  map[string]*ChangeSet
	err   error
	calls int
}

func (f *fakeLookup) ChangedBetween(base, head string) (*ChangeSet, error) {
	f.calls++
	if f.err != nil {
		return nil, f.err
	}
	return f.sets[base+".."+head], nil
}

func files(fs ...string) *ChangeSet { return &ChangeSet{Known: true, Files: fs} }

const (
	baseSHA = "9f8e7d6c5b4a39281706f5e4d3c2b1a098765432"
	headSHA = "8ddf9b9a000000000000000000000000000000aa"
)

// chain is U (src) <- D (src, deploy): a build and the deploy that needs it, each with its own path rule.
func chain() *Pipeline {
	return &Pipeline{Name: "p", Steps: []*Step{
		{ID: "U", Image: "i", Run: "test", When: &Condition{Changed: []string{"src/**"}}},
		{ID: "D", Image: "i", Run: "deploy", Needs: []string{"U"}, When: &Condition{Changed: []string{"src/**", "deploy/**"}}},
	}}
}

// recordsFor records every rule step as passed at the base, with its current fingerprint.
func recordsFor(p *Pipeline, inputs map[string]string) map[string]StepRecord {
	out := map[string]StepRecord{}
	for _, s := range p.Steps {
		if s.When != nil && len(s.When.Changed) > 0 {
			out[s.ID] = StepRecord{Fingerprint: StepFingerprint(p, s, inputs), PassedCommit: baseSHA, PassedRun: "r815", PassedNumber: 815}
		}
	}
	return out
}

func buildPlan(p *Pipeline, base *PathBase, recs map[string]StepRecord, lk ChangeLookup) *PathPlan {
	return BuildPathPlan(PlanInput{Pipeline: p, Head: headSHA, Base: base, Records: recs, Ctx: Context{Event: EventPush, Branch: "main"}, Lookup: lk})
}

func TestPathPlanScenarios(t *testing.T) {
	base := &PathBase{Commit: baseSHA, Run: "r815", Number: 815}
	good := func(p *Pipeline) map[string]StepRecord { return recordsFor(p, nil) }
	between := func(cs *ChangeSet) *fakeLookup {
		return &fakeLookup{sets: map[string]*ChangeSet{baseSHA + ".." + headSHA: cs}}
	}

	for _, tc := range []struct {
		name string
		pipe func() *Pipeline
		base *PathBase
		recs func(*Pipeline) map[string]StepRecord
		lk   *fakeLookup
		want map[string]bool // step -> runs
		why  map[string]string
	}{
		// A docs-only push after a failed, cancelled or rejected Flight. The base is the last commit
		// that passed, so the code since then is still there to see.
		{name: "docs push after code that never passed", pipe: chain, base: base, recs: good, lk: between(files("src/a.go", "docs/x.md")),
			want: map[string]bool{"U": true, "D": true}, why: map[string]string{"U": "src/a.go changed since 9f8e7d6c"}},
		// A docs-only push after a green Flight really is skipped, and says where it last passed.
		{name: "docs only since a pass", pipe: chain, base: base, recs: good, lk: between(files("docs/x.md")),
			want: map[string]bool{"U": false, "D": false},
			why:  map[string]string{"U": "skipped by path rule: nothing it watches has changed since 9f8e7d6c (Flight 815), where it last passed"}},
		// Different globs in one chain: D watches deploy/**, U does not; U runs because D needs it.
		{name: "different globs in a chain", pipe: chain, base: base, recs: good, lk: between(files("deploy/k.yaml")),
			want: map[string]bool{"U": true, "D": true}, why: map[string]string{"U": "needed by D"}},
		// A revert or an empty commit leaves the trees identical: nothing to run.
		{name: "identical trees", pipe: chain, base: base, recs: good, lk: between(files()),
			want: map[string]bool{"U": false, "D": false}},
		// No base yet (first Flight after the feature ships, a branch's first push, a Flight by hand).
		{name: "no base", pipe: chain, base: nil, recs: good, lk: between(files("docs/x.md")),
			want: map[string]bool{"U": true, "D": true}, why: map[string]string{"U": "no earlier commit is known where it passed"}},
		// No record for the step (added or renamed step, or a Flight left alone): it runs.
		{name: "no record", pipe: chain, base: base, recs: func(p *Pipeline) map[string]StepRecord {
			r := good(p)
			delete(r, "U")
			return r
		}, lk: between(files("docs/x.md")),
			want: map[string]bool{"U": true, "D": false}, why: map[string]string{"U": "no pass of this step is recorded"}},
		// An allowed failure is not a pass, so the caller records nothing for it and it runs every time.
		{name: "allowed failure has no record", pipe: func() *Pipeline {
			p := chain()
			p.Steps = append(p.Steps, &Step{ID: "lint", Image: "i", Run: "lint", OnFailure: "continue", When: &Condition{Changed: []string{"lint/**"}}})
			return p
		}, base: base, recs: func(p *Pipeline) map[string]StepRecord {
			r := good(p)
			delete(r, "lint")
			return r
		}, lk: between(files("docs/x.md")),
			want: map[string]bool{"U": false, "D": false, "lint": true}},
		// The base commit is gone from the mirror: the lookup fails.
		{name: "lookup error", pipe: chain, base: base, recs: good, lk: &fakeLookup{err: errors.New("bad object")},
			want: map[string]bool{"U": true, "D": true}, why: map[string]string{"U": "the files changed since 9f8e7d6c could not be listed"}},
		// More files changed than the limit.
		{name: "too many files", pipe: chain, base: base, recs: good, lk: between(&ChangeSet{Known: true, Files: make([]string, MaxChangedFiles+1)}),
			want: map[string]bool{"U": true, "D": true}},
		// The lookup says the change is not known.
		{name: "change not known", pipe: chain, base: base, recs: good, lk: between(&ChangeSet{Known: false, Why: "force-push"}),
			want: map[string]bool{"U": true, "D": true}, why: map[string]string{"U": "the files changed since 9f8e7d6c are not known: force-push"}},
		// A lookup that has no answer for the pair at all.
		{name: "nil change set", pipe: chain, base: base, recs: good, lk: between(nil),
			want: map[string]bool{"U": true, "D": true}},
		// A step changed through a template, a default, a variable or the pipeline file: its fingerprint no longer matches, so only that step runs; the others are not forced.
		{name: "fingerprint mismatch runs only that step", pipe: chain, base: base, recs: func(p *Pipeline) map[string]StepRecord {
			r := good(p)
			x := r["D"]
			x.Fingerprint = "0000000000000000"
			r["D"] = x
			return r
		}, lk: between(files("docs/x.md")),
			want: map[string]bool{"U": true, "D": true}, why: map[string]string{"D": "its definition has changed since it last passed"}},
		// A step that needs a skipped step: the skipped one is brought in.
		{name: "step needing a skipped step", pipe: func() *Pipeline {
			return &Pipeline{Steps: []*Step{
				{ID: "build", Image: "i", Run: "b", When: &Condition{Changed: []string{"src/**"}}},
				{ID: "img", Image: "i", Run: "i", Needs: []string{"build"}, When: &Condition{Changed: []string{"Dockerfile"}}},
			}}
		}, base: base, recs: good, lk: between(files("Dockerfile")),
			want: map[string]bool{"build": true, "img": true}, why: map[string]string{"build": "needed by img"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := tc.pipe()
			pl := buildPlan(p, tc.base, tc.recs(p), tc.lk)
			for id, want := range tc.want {
				got, ok := pl.Steps[id]
				if !ok {
					t.Fatalf("%s: no plan", id)
				}
				if got.Runs != want {
					t.Errorf("%s: runs = %v, want %v (%+v)", id, got.Runs, want, got)
				}
			}
			for id, why := range tc.why {
				got := pl.SkipReason(id) + pl.RunReason(id)
				if got != why {
					t.Errorf("%s: reason %q, want %q", id, got, why)
				}
			}
			if tc.lk.calls > 1 {
				t.Errorf("%d lookups for one base", tc.lk.calls)
			}
		})
	}
}

// Only one lookup is made for the one base, however many steps there are, and none without a base.
func TestPathPlanOneLookup(t *testing.T) {
	p := chain()
	lk := &fakeLookup{sets: map[string]*ChangeSet{baseSHA + ".." + headSHA: files("docs/x.md")}}
	buildPlan(p, &PathBase{Commit: baseSHA}, recordsFor(p, nil), lk)
	if lk.calls != 1 {
		t.Fatalf("lookups = %d, want 1", lk.calls)
	}
	lk = &fakeLookup{}
	buildPlan(p, nil, nil, lk)
	if lk.calls != 0 {
		t.Fatalf("no base must not look anything up, got %d", lk.calls)
	}
}

// More steps than a plan judges: every rule step runs.
func TestPathPlanTooManySteps(t *testing.T) {
	p := &Pipeline{}
	for i := 0; i <= MaxExpandedSteps; i++ {
		p.Steps = append(p.Steps, &Step{ID: fmt.Sprintf("s%d", i), When: &Condition{Changed: []string{"src/**"}}})
	}
	lk := &fakeLookup{sets: map[string]*ChangeSet{baseSHA + ".." + headSHA: files("docs/x.md")}}
	pl := buildPlan(p, &PathBase{Commit: baseSHA}, recordsFor(p, nil), lk)
	if len(pl.Steps) != len(p.Steps) {
		t.Fatalf("planned %d of %d steps", len(pl.Steps), len(p.Steps))
	}
	for id, sp := range pl.Steps {
		if !sp.Runs {
			t.Fatalf("%s skipped in a pipeline too big to plan", id)
		}
	}
}

func TestPathPlanNilPipeline(t *testing.T) {
	if pl := BuildPathPlan(PlanInput{Head: "h"}); pl == nil || len(pl.Steps) != 0 {
		t.Fatalf("plan = %+v", pl)
	}
}

// A step whose last pass is older than its base says both.
func TestSkipReasonWhenCoveredBeyondPass(t *testing.T) {
	pl := &PathPlan{Bases: []PathBase{{Commit: baseSHA, Number: 820}}, Steps: map[string]StepPlan{"s": {Base: 0, PassedCommit: "1234567890abcdef", PassedNumber: 815}}}
	want := "skipped by path rule: nothing it watches has changed since 9f8e7d6c (Flight 820), which it covers; it last passed at 12345678 (Flight 815)"
	if got := pl.SkipReason("s"); got != want {
		t.Fatalf("got %q", got)
	}
}

func TestClose(t *testing.T) {
	mk := func(id string, needs ...string) *Step { return &Step{ID: id, Needs: needs} }
	for _, tc := range []struct {
		name  string
		steps []*Step
		may   []string
		want  map[string]string
	}{
		{"diamond", []*Step{mk("a"), mk("b", "a"), mk("c", "a"), mk("d", "b", "c")}, []string{"d"},
			map[string]string{"b": "d", "c": "d", "a": "b"}},
		{"transitive", []*Step{mk("a"), mk("b", "a"), mk("c", "b")}, []string{"c"}, map[string]string{"b": "c", "a": "b"}},
		{"already running", []*Step{mk("a"), mk("b", "a")}, []string{"a", "b"}, map[string]string{}},
		{"nothing runs", []*Step{mk("a"), mk("b", "a")}, nil, map[string]string{}},
		{"unknown need ignored", []*Step{mk("b", "ghost")}, []string{"b"}, map[string]string{}},
		// Not valid for a pipeline (Bind refuses it) but the walk must still end.
		{"cycle ends", []*Step{mk("a", "b"), mk("b", "a")}, []string{"a"}, map[string]string{"b": "a"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			may := map[string]bool{}
			for _, id := range tc.may {
				may[id] = true
			}
			got := Close(tc.steps, may)
			if len(got) != len(tc.want) {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
			for k, v := range tc.want {
				if got[k] != v {
					t.Fatalf("got %v, want %v", got, tc.want)
				}
			}
		})
	}
}

func TestMayRun(t *testing.T) {
	push := Context{Event: EventPush, Branch: "main"}
	for _, tc := range []struct {
		name     string
		step     *Step
		ctx      Context
		pathRuns bool
		want     bool
	}{
		{"plain step", &Step{ID: "a"}, push, true, true},
		{"path rule says skip", &Step{ID: "a"}, push, false, false},
		{"rollback never forces", &Step{ID: "a", Kind: KindRollback}, push, true, false},
		{"upstream failed", &Step{ID: "a", When: &Condition{Upstream: UpstreamFailed}}, push, true, false},
		{"upstream always", &Step{ID: "a", When: &Condition{Upstream: UpstreamAlways}}, push, true, false},
		{"upstream succeeded explicit", &Step{ID: "a", When: &Condition{Upstream: UpstreamSucceeded}}, push, true, true},
		{"branch matches", &Step{ID: "a", When: &Condition{Branch: []string{"main"}}}, push, true, true},
		{"branch differs", &Step{ID: "a", When: &Condition{Branch: []string{"release"}}}, push, true, false},
		{"event differs", &Step{ID: "a", When: &Condition{Event: []string{EventPullRequest}}}, push, true, false},
		{"input differs", &Step{ID: "a", When: &Condition{Input: "env", Equals: []string{"prod"}}}, Context{Event: EventPush, Inputs: map[string]string{"env": "dev"}}, true, false},
		// An output is not known when the plan is made: take it as holding.
		{"output is taken as holding", &Step{ID: "a", When: &Condition{Output: "x.y", Equals: []string{"1"}}}, push, true, true},
		// The path rule is judged by the plan, not here.
		{"changed rule alone does not stop it", &Step{ID: "a", When: &Condition{Changed: []string{"src/**"}}}, Context{Event: EventPush, Changed: files("docs/x")}, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := MayRun(tc.step, tc.ctx, tc.pathRuns); got != tc.want {
				t.Fatalf("MayRun = %v, want %v", got, tc.want)
			}
		})
	}
}

// Closure ignores steps that only run after a failure: a rollback that needs a skipped step does not bring it in.
func TestPathPlanClosureIgnoresRollbackAndUpstream(t *testing.T) {
	p := &Pipeline{Steps: []*Step{
		{ID: "deploy", When: &Condition{Changed: []string{"src/**"}}},
		{ID: "rollback", Kind: KindRollback, Needs: []string{"deploy"}},
		{ID: "notify", Needs: []string{"deploy"}, When: &Condition{Upstream: UpstreamFailed}},
	}}
	lk := &fakeLookup{sets: map[string]*ChangeSet{baseSHA + ".." + headSHA: files("docs/x.md")}}
	pl := buildPlan(p, &PathBase{Commit: baseSHA}, recordsFor(p, nil), lk)
	if pl.Steps["deploy"].Runs {
		t.Fatalf("deploy was forced by a step that runs only on failure: %+v", pl.Steps["deploy"])
	}
}

// ---- fingerprints ----

func fpStep() (*Pipeline, *Step) {
	s := &Step{ID: "t", Image: "go", Run: "go test", Env: map[string]string{"REGISTRY": "r1"},
		Secrets: map[string]SecretRef{"TOKEN": {Store: "vault", Key: "ci/token"}},
		When:    &Condition{Changed: []string{"src/**"}}, Description: "tests"}
	return &Pipeline{Libraries: []*Library{{Name: "std", Repo: "r", Version: "v1", Commit: "c1"}}, Workspace: &Workspace{Exclude: []string{"node_modules"}}, Steps: []*Step{s}}, s
}

func TestStepFingerprintShape(t *testing.T) {
	p, s := fpStep()
	fp := StepFingerprint(p, s, nil)
	if len(fp) != 16 || strings.Trim(fp, "0123456789abcdef") != "" {
		t.Fatalf("fingerprint %q is not 16 hex characters", fp)
	}
	if fp != StepFingerprint(p, s, nil) {
		t.Fatal("not stable")
	}
	// Pinned: a field added to Step without omitempty changes every fingerprint and fails here on purpose.
	if want := "7d710a1e0282c86e"; fp != want {
		t.Fatalf("the canonical form of a step changed: fingerprint %s, pinned %s", fp, want)
	}
}

func TestStepFingerprintChanges(t *testing.T) {
	p0, s0 := fpStep()
	base := StepFingerprint(p0, s0, nil)
	for _, tc := range []struct {
		name    string
		change  func(*Pipeline, *Step)
		inputs  map[string]string
		differs bool
	}{
		{"a variable's substituted value", func(_ *Pipeline, s *Step) { s.Env["REGISTRY"] = "r2" }, nil, true},
		{"the script", func(_ *Pipeline, s *Step) { s.Run = "go test ./..." }, nil, true},
		{"the when globs", func(_ *Pipeline, s *Step) { s.When.Changed = []string{"src/**", "go.mod"} }, nil, true},
		{"the needs", func(_ *Pipeline, s *Step) { s.Needs = []string{"x"} }, nil, true},
		{"a library commit", func(p *Pipeline, _ *Step) { p.Libraries[0].Commit = "c2" }, nil, true},
		{"the workspace", func(p *Pipeline, _ *Step) { p.Workspace.Exclude = nil }, nil, true},
		{"an input", func(*Pipeline, *Step) {}, map[string]string{"env": "prod"}, true},
		{"the description", func(_ *Pipeline, s *Step) { s.Description = "something else" }, nil, false},
		{"nothing", func(*Pipeline, *Step) {}, nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, s := fpStep()
			tc.change(p, s)
			got := StepFingerprint(p, s, tc.inputs)
			if (got != base) != tc.differs {
				t.Fatalf("differs = %v, want %v", got != base, tc.differs)
			}
		})
	}
}

// Fingerprints are per step: changing one step's definition does not change another's.
func TestStepFingerprintIsPerStep(t *testing.T) {
	p := chain()
	before := StepFingerprint(p, p.Steps[1], nil)
	p.Steps[0].Run = "something new"
	if StepFingerprint(p, p.Steps[1], nil) != before {
		t.Fatal("editing U changed D's fingerprint")
	}
}

// A pipeline never holds a secret's value, only where it is kept: store, key and field. Those, and nothing else about
// a secret, are what reaches the fingerprint.
func TestStepFingerprintSeesWhereASecretIsKeptNotItsValue(t *testing.T) {
	p, s := fpStep()
	base := StepFingerprint(p, s, nil)
	canon, err := canonicalStep(p, s, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"TOKEN", "vault", "ci/token"} {
		if !strings.Contains(string(canon), want) {
			t.Errorf("%q is not in the canonical form: %s", want, canon)
		}
	}
	for name, ref := range map[string]SecretRef{
		"store": {Store: "env", Key: "ci/token"},
		"key":   {Store: "vault", Key: "ci/other"},
		"field": {Store: "vault", Key: "ci/token", Field: "password"},
	} {
		s.Secrets["TOKEN"] = ref
		if StepFingerprint(p, s, nil) == base {
			t.Errorf("a different %s did not change the fingerprint", name)
		}
	}
}

const containersPipeline = `pipeline: c
containers:
  tools: { image: busybox:1 }
  db: { image: postgres:16, service: true }
  cache: { image: redis:7, service: true }
steps:
  a: { container: tools, services: [db], run: echo a }
  b: { container: tools, services: [cache], run: echo b }
  c: { image: golang:1.27, services: [], run: echo c }
  d: { container: tools, run: echo d }
`

func parsed(t *testing.T, text string) *Pipeline {
	t.Helper()
	p, err := Parse([]byte(text))
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// Bumping a service's image changes the steps that start that service and no others.
func TestStepFingerprintSeesTheContainersAStepUses(t *testing.T) {
	fps := func(p *Pipeline) map[string]string {
		out := map[string]string{}
		for _, s := range p.Steps {
			out[s.ID] = StepFingerprint(p, s, nil)
		}
		return out
	}
	before := fps(parsed(t, containersPipeline))
	for _, tc := range []struct {
		name, from, to string
		changes        []string
	}{
		{"a service image", "postgres:16", "postgres:17", []string{"a", "d"}},
		{"another service's image", "redis:7", "redis:8", []string{"b", "d"}},
		{"the named container's image", "busybox:1", "busybox:2", []string{"a", "b", "d"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			after := fps(parsed(t, strings.Replace(containersPipeline, tc.from, tc.to, 1)))
			for id := range before {
				if want := slices.Contains(tc.changes, id); (before[id] != after[id]) != want {
					t.Errorf("step %s: changed = %v, want %v", id, before[id] != after[id], want)
				}
			}
		})
	}
	// A service's environment and command are part of what it does.
	p := parsed(t, containersPipeline)
	a := StepFingerprint(p, p.Step("a"), nil)
	p.Container("db").Env = map[string]string{"POSTGRES_DB": "x"}
	if StepFingerprint(p, p.Step("a"), nil) == a {
		t.Error("a service's environment did not change the fingerprint")
	}
}

func TestStepFingerprintSeesPipelineRunnerTimeoutAndDefaults(t *testing.T) {
	p, s := fpStep()
	base := StepFingerprint(p, s, nil)
	p.Runner = &RunnerSelector{Pool: "big"}
	withRunner := StepFingerprint(p, s, nil)
	if withRunner == base {
		t.Error("the pipeline's runner did not change the fingerprint")
	}
	p.Runner.Pool = "small"
	if StepFingerprint(p, s, nil) == withRunner {
		t.Error("another pool did not change the fingerprint")
	}
	p, s = fpStep()
	p.Timeout = Duration(time.Hour)
	if StepFingerprint(p, s, nil) == base {
		t.Error("the pipeline's timeout did not change the fingerprint")
	}

	// defaults: are applied to the steps when the file is read, so a change there reaches the step.
	const text = "pipeline: d\ndefaults: { image: alpine:3.22, env: { MODE: a } }\nsteps:\n  s: { run: echo s }\n"
	d := parsed(t, text)
	same := parsed(t, text)
	if StepFingerprint(d, d.Step("s"), nil) != StepFingerprint(same, same.Step("s"), nil) {
		t.Fatal("the same file gave two fingerprints")
	}
	for _, repl := range [][2]string{{"alpine:3.22", "alpine:3.23"}, {"MODE: a", "MODE: b"}} {
		o := parsed(t, strings.Replace(text, repl[0], repl[1], 1))
		if StepFingerprint(d, d.Step("s"), nil) == StepFingerprint(o, o.Step("s"), nil) {
			t.Errorf("changing %q in defaults did not change the step's fingerprint", repl[0])
		}
	}
}

// A library another one requires is pinned too: its commit is covered.
func TestStepFingerprintSeesRequiredLibraryCommits(t *testing.T) {
	mk := func(commit string) (*Pipeline, *Step) {
		p, s := fpStep()
		dep := &Library{Name: "dep", Repo: "d", Version: "v2", Commit: commit, RequiredBy: "std"}
		p.Libraries[0].Requires = []*Library{dep}
		return p, s
	}
	p1, s1 := mk("c1")
	p2, s2 := mk("c2")
	if StepFingerprint(p1, s1, nil) == StepFingerprint(p2, s2, nil) {
		t.Fatal("the commit of a required library is not in the fingerprint")
	}
	// Listed both ways it is counted once, and a loop of requires ends.
	p1.Libraries = append(p1.Libraries, p1.Libraries[0].Requires[0])
	p1.Libraries[0].Requires[0].Requires = []*Library{p1.Libraries[0]}
	if StepFingerprint(p1, s1, nil) == "" {
		t.Fatal("no fingerprint")
	}
}

// ---- plans with steps that have no path rule, drafts, bases ----

func xPipeline() *Pipeline {
	return &Pipeline{Steps: []*Step{
		{ID: "R1", When: &Condition{Changed: []string{"src/**"}}},
		{ID: "R2", When: &Condition{Changed: []string{"conf/**"}}},
		{ID: "X", Needs: []string{"R1", "R2"}},
	}}
}

// X has no path rule and needs R1 (which runs) and R2 (which the rule skips): X runs, so R2 must too, and no step is
// "not run because R2 skipped".
func TestPathPlanStepWithoutRuleBringsEveryNeed(t *testing.T) {
	p := xPipeline()
	lk := &fakeLookup{sets: map[string]*ChangeSet{baseSHA + ".." + headSHA: files("src/a.go")}}
	pl := buildPlan(p, &PathBase{Commit: baseSHA}, recordsFor(p, nil), lk)
	if !pl.Steps["R1"].Runs || !pl.Steps["R2"].Runs {
		t.Fatalf("plan: %+v", pl.Steps)
	}
	if got := pl.RunReason("R2"); got != "needed by X" {
		t.Fatalf("R2: %q", got)
	}
}

// Even when everything X needs is skipped, X has no record that it passed, so it runs and brings them all.
func TestPathPlanStepWithoutRuleRunsEvenWhenAllNeedsAreSkipped(t *testing.T) {
	p := xPipeline()
	lk := &fakeLookup{sets: map[string]*ChangeSet{baseSHA + ".." + headSHA: files("docs/a.md")}}
	pl := buildPlan(p, &PathBase{Commit: baseSHA}, recordsFor(p, nil), lk)
	if !pl.Steps["R1"].Runs || !pl.Steps["R2"].Runs {
		t.Fatalf("plan: %+v", pl.Steps)
	}
}

// A step that runs whatever happened upstream passes through: it neither runs because of a need that runs nor
// brings in a need that was skipped.
func TestPathPlanUpstreamAlwaysDoesNotForceNeeds(t *testing.T) {
	p := &Pipeline{Steps: []*Step{
		{ID: "R1", When: &Condition{Changed: []string{"src/**"}}},
		{ID: "K", When: &Condition{Changed: []string{"conf/**"}}},
		{ID: "N", Needs: []string{"R1", "K"}, When: &Condition{Upstream: UpstreamAlways}},
	}}
	lk := &fakeLookup{sets: map[string]*ChangeSet{baseSHA + ".." + headSHA: files("src/a.go")}}
	pl := buildPlan(p, &PathBase{Commit: baseSHA}, recordsFor(p, nil), lk)
	if !pl.Steps["R1"].Runs || pl.Steps["K"].Runs {
		t.Fatalf("plan: %+v", pl.Steps)
	}
}

// A plan is not made for a draft: everything runs, and no lookup is made.
func TestPathPlanRefusesADraft(t *testing.T) {
	p := chain()
	lk := &fakeLookup{sets: map[string]*ChangeSet{baseSHA + ".." + headSHA: files("docs/x.md")}}
	pl := BuildPathPlan(PlanInput{Pipeline: p, Head: headSHA, Base: &PathBase{Commit: baseSHA}, Records: recordsFor(p, nil), Ctx: Context{Event: EventDraft}, Lookup: lk})
	if !pl.Steps["U"].Runs || !pl.Steps["D"].Runs || lk.calls != 0 || len(pl.Bases) != 0 {
		t.Fatalf("plan: %+v, lookups %d", pl, lk.calls)
	}
	if got := pl.RunReason("U"); got != "a draft is not planned by path" {
		t.Fatalf("reason %q", got)
	}
	// A step whose only rule is a path rule is free of the draft guard when the path rule is judged elsewhere: still,
	// with the draft event MayRun says no.
	if MayRun(&Step{ID: "a", When: &Condition{Changed: []string{"src/**"}}}, Context{Event: EventDraft}, true) {
		t.Fatal("MayRun let a draft through")
	}
}

// The plan keeps the base and what changed since it, for the engine to judge each step with; a base whose change is
// not known is not kept.
func TestPathPlanKeepsTheBaseChangeSet(t *testing.T) {
	p := chain()
	lk := &fakeLookup{sets: map[string]*ChangeSet{baseSHA + ".." + headSHA: files("src/a.go", "docs/x.md")}}
	pl := buildPlan(p, &PathBase{Commit: baseSHA, Number: 815}, recordsFor(p, nil), lk)
	if len(pl.Bases) != 1 || pl.Bases[0].Number != 815 || pl.Bases[0].Changes == nil || len(pl.Bases[0].Changes.Files) != 2 {
		t.Fatalf("bases: %+v", pl.Bases)
	}
	if pl.Steps["U"].Base != 0 {
		t.Fatalf("U compared with base %d", pl.Steps["U"].Base)
	}
	pl = buildPlan(p, &PathBase{Commit: baseSHA}, recordsFor(p, nil), &fakeLookup{err: errors.New("gone")})
	if len(pl.Bases) != 0 || pl.Steps["U"].Base != -1 {
		t.Fatalf("plan: %+v", pl)
	}
}

// The inputs of the Flight are in the fingerprint: a record made with other inputs is not trusted.
func TestPathPlanInputsReachTheFingerprint(t *testing.T) {
	p := chain()
	recs := recordsFor(p, map[string]string{"env": "a"})
	lk := &fakeLookup{sets: map[string]*ChangeSet{baseSHA + ".." + headSHA: files("docs/x.md")}}
	in := PlanInput{Pipeline: p, Head: headSHA, Base: &PathBase{Commit: baseSHA}, Records: recs, Lookup: lk, Ctx: Context{Event: EventPush, Inputs: map[string]string{"env": "a"}}}
	if BuildPathPlan(in).Steps["U"].Runs {
		t.Fatal("same inputs: U should be skipped")
	}
	in.Ctx.Inputs = map[string]string{"env": "b"}
	if !BuildPathPlan(in).Steps["U"].Runs {
		t.Fatal("other inputs: U should run")
	}
}

// A rule-less deploy needs a build with a path rule. Flight 1: the build passed and the deploy failed. Flight 2 is a
// docs-only push: the build has nothing new to run, but the deploy has no record that it ever passed, so it runs and
// brings the build, and the built code is deployed.
func TestPathPlanRuleLessDeployAfterFailedDeployRunsAndBringsBuild(t *testing.T) {
	p := &Pipeline{Steps: []*Step{
		{ID: "build", Image: "i", Run: "build", When: &Condition{Changed: []string{"src/**"}}},
		{ID: "deploy", Image: "i", Run: "deploy", Needs: []string{"build"}},
	}}
	lk := &fakeLookup{sets: map[string]*ChangeSet{baseSHA + ".." + headSHA: files("docs/a.md")}}
	pl := buildPlan(p, &PathBase{Commit: baseSHA}, recordsFor(p, nil), lk)
	if !pl.Steps["build"].Runs {
		t.Fatalf("the build was skipped, so the deploy would be blocked: %+v", pl.Steps)
	}
	if got := pl.RunReason("build"); got != "needed by deploy" {
		t.Fatalf("reason %q", got)
	}
}

// A path rule on the leaf is what lets a docs-only push skip it all.
func TestPathPlanDocsOnlyPushSkipsRuledSteps(t *testing.T) {
	p := chain()
	lk := &fakeLookup{sets: map[string]*ChangeSet{baseSHA + ".." + headSHA: files("docs/a.md")}}
	pl := buildPlan(p, &PathBase{Commit: baseSHA}, recordsFor(p, nil), lk)
	if pl.Steps["U"].Runs || pl.Steps["D"].Runs {
		t.Fatalf("plan: %+v", pl.Steps)
	}
}
