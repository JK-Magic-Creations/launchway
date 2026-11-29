package pipeline

import (
	"errors"
	"fmt"
	"strings"
	"testing"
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

// chain is U (src) <- D (src, deploy) <- A (no rule), as in a build, a deploy and an approval.
func chain() *Pipeline {
	return &Pipeline{Name: "p", Steps: []*Step{
		{ID: "U", Image: "i", Run: "test", When: &Condition{Changed: []string{"src/**"}}},
		{ID: "D", Image: "i", Run: "deploy", Needs: []string{"U"}, When: &Condition{Changed: []string{"src/**", "deploy/**"}}},
		{ID: "A", Image: "i", Run: "approve", Needs: []string{"D"}},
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
		// Section 2, 1 to 5: a docs-only push after a failed, cancelled or rejected Flight. The base is the last commit
		// that passed, so the code since then is still there to see.
		{name: "1-5 docs push, code changed since the base", pipe: chain, base: base, recs: good, lk: between(files("src/a.go", "docs/x.md")),
			want: map[string]bool{"U": true, "D": true}, why: map[string]string{"U": "src/a.go changed since 9f8e7d6c"}},
		// A docs-only push after a green Flight really is skipped, and says where it last passed.
		{name: "docs only since a pass", pipe: chain, base: base, recs: good, lk: between(files("docs/x.md")),
			want: map[string]bool{"U": false, "D": false},
			why:  map[string]string{"U": "skipped by path rule: nothing it watches has changed since 9f8e7d6c (Flight 815), where it last passed"}},
		// 10: D watches deploy/**, U does not; U runs because D needs it.
		{name: "10 different globs in a chain", pipe: chain, base: base, recs: good, lk: between(files("deploy/k.yaml")),
			want: map[string]bool{"U": true, "D": true}, why: map[string]string{"U": "needed by D"}},
		// 16, 22: a revert or an empty commit leaves the trees identical: nothing to run.
		{name: "16/22 identical trees", pipe: chain, base: base, recs: good, lk: between(files()),
			want: map[string]bool{"U": false, "D": false}},
		// 19: no base yet (first Flight after the feature ships, a branch's first push, a Flight by hand).
		{name: "19 no base", pipe: chain, base: nil, recs: good, lk: between(files("docs/x.md")),
			want: map[string]bool{"U": true, "D": true}, why: map[string]string{"U": "no earlier commit is known where it passed"}},
		// 6, 24: no record for the step (added or renamed step, or a Flight left alone): it runs.
		{name: "6/24 no record", pipe: chain, base: base, recs: func(p *Pipeline) map[string]StepRecord {
			r := good(p)
			delete(r, "U")
			return r
		}, lk: between(files("docs/x.md")),
			want: map[string]bool{"U": true, "D": false}, why: map[string]string{"U": "no pass of this step is recorded"}},
		// 20: an allowed failure is not a pass, so the caller records nothing for it and it runs every time.
		{name: "20 allowed failure has no record", pipe: func() *Pipeline {
			p := chain()
			p.Steps = append(p.Steps, &Step{ID: "lint", Image: "i", Run: "lint", OnFailure: "continue", When: &Condition{Changed: []string{"lint/**"}}})
			return p
		}, base: base, recs: func(p *Pipeline) map[string]StepRecord {
			r := good(p)
			delete(r, "lint")
			return r
		}, lk: between(files("docs/x.md")),
			want: map[string]bool{"U": false, "D": false, "lint": true}},
		// 23: the base commit is gone from the mirror: the lookup fails.
		{name: "23 lookup error", pipe: chain, base: base, recs: good, lk: &fakeLookup{err: errors.New("bad object")},
			want: map[string]bool{"U": true, "D": true}, why: map[string]string{"U": "the files changed since 9f8e7d6c could not be listed"}},
		// 18: more than the file limit.
		{name: "18 too many files", pipe: chain, base: base, recs: good, lk: between(&ChangeSet{Known: true, Files: make([]string, MaxChangedFiles+1)}),
			want: map[string]bool{"U": true, "D": true}},
		// 17: the lookup says the change is not known.
		{name: "17 change not known", pipe: chain, base: base, recs: good, lk: between(&ChangeSet{Known: false, Why: "force-push"}),
			want: map[string]bool{"U": true, "D": true}},
		// A lookup that has no answer for the pair at all.
		{name: "nil change set", pipe: chain, base: base, recs: good, lk: between(nil),
			want: map[string]bool{"U": true, "D": true}},
		// 6/7/8/9/14: a fingerprint mismatch makes only that step run; the others are not forced.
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
				got := pl.Steps[id].SkipReason() + pl.Steps[id].RunReason()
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
	for i := 0; i <= MaxPlanSteps; i++ {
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
	sp := StepPlan{Base: PathBase{Commit: baseSHA, Number: 820}, PassedCommit: "1234567890abcdef", PassedNumber: 815}
	want := "skipped by path rule: nothing it watches has changed since 9f8e7d6c (Flight 820), which it covers; it last passed at 12345678 (Flight 815)"
	if got := sp.SkipReason(); got != want {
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

// secretStore stands for a secret store: the values live there and nowhere a fingerprint can reach.
type secretStore map[string]string

func TestStepFingerprintIgnoresSecretValuesButNotNames(t *testing.T) {
	p, s := fpStep()
	store := secretStore{"vault:ci/token": "value-one"}
	a := StepFingerprint(p, s, nil)
	store["vault:ci/token"] = "value-two-rotated"
	b := StepFingerprint(p, s, nil)
	if a != b {
		t.Fatalf("rotating a secret changed the fingerprint: %s -> %s", a, b)
	}
	canon, err := canonicalStep(p, s, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range store {
		if strings.Contains(string(canon), v) {
			t.Fatalf("a secret value is in the canonical form: %s", canon)
		}
	}
	if !strings.Contains(string(canon), "ci/token") {
		t.Fatal("the secret's name is not in the canonical form")
	}
	// Pointing at another secret is a change.
	s.Secrets["TOKEN"] = SecretRef{Store: "vault", Key: "ci/other"}
	if StepFingerprint(p, s, nil) == a {
		t.Fatal("naming another secret did not change the fingerprint")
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
