package change

import (
	"context"
	"strings"
	"testing"
)

func quiet() Context {
	return Context{Change: ChangeFacts{Tests: "passed", Paths: []string{"src/app.go"}, Kinds: []string{}, Authors: []string{"ann"}, Starter: "ann", KnownRange: true},
		Service: ServiceFacts{Repository: "shop"}, Environment: EnvFacts{Name: "prod", Tier: "production"}}
}

func TestTheDefaultPolicyIsValid(t *testing.T) {
	if err := DefaultPolicy().Check(); err != nil {
		t.Fatal(err)
	}
	if err := (Policy{}).Check(); err != nil {
		t.Fatalf("an empty stored policy takes the defaults: %v", err)
	}
}

func TestScoreAddsTheRulesThatFire(t *testing.T) {
	p := DefaultPolicy()
	got := p.Score(context.Background(), Vars(quiet()))
	if got.Total != 0 || got.Level != LevelLow || len(got.Reasons) != 0 {
		t.Fatalf("a quiet change: %+v", got)
	}
	c := quiet()
	c.Change.Tests = "failed"
	c.Change.Findings.High = 2
	got = p.Score(context.Background(), Vars(c))
	if got.Total != 70 || got.Level != LevelHigh || len(got.Reasons) != 2 {
		t.Fatalf("tests failed and findings: %+v", got)
	}
	c = quiet()
	c.Change.FilesChanged = 300
	c.Change.Paths = []string{"migrations/001.sql"}
	c.Change.OutsideBusinessHours = true
	c.Service.ChangeFailRate90d = 0.3
	got = p.Score(context.Background(), Vars(c))
	if got.Total != 20+25+10+20 || got.Level != LevelHigh {
		t.Fatalf("a large change in migrations at night: %+v", got)
	}
	c = quiet()
	c.Change.Plan.Destroy = 3
	c.Change.Kinds = []string{"database"}
	if got = p.Score(context.Background(), Vars(c)); got.Total != 60 || got.Level != LevelHigh {
		t.Fatalf("destroys resources in a database change: %+v", got)
	}
}

func TestThresholdsAre30And60(t *testing.T) {
	p := DefaultPolicy()
	for total, want := range map[int]string{0: LevelLow, 29: LevelLow, 30: LevelMedium, 59: LevelMedium, 60: LevelHigh, 100: LevelHigh} {
		if got := p.Level(total); got != want {
			t.Errorf("%d is %s, want %s", total, got, want)
		}
	}
}

func TestARuleThatCannotBeJudgedCountsAsFired(t *testing.T) {
	p := Policy{Rules: []Rule{{Name: "Needs a field", Weight: 35, When: `change.no_such.field > 1`}}}
	got := p.Score(context.Background(), Vars(quiet()))
	if got.Total != 35 || len(got.Reasons) != 1 || !strings.Contains(got.Reasons[0].Why, "could not be judged") {
		t.Fatalf("%+v", got)
	}
}

func TestCheckRefusesBadPolicies(t *testing.T) {
	for want, p := range map[string]Policy{
		"CEL":        {Rules: []Rule{{Name: "x", Weight: 5, When: `change.files_changed ? 1 : 2`}}},
		"decides":    {Rules: []Rule{{Name: "x", Weight: 5, When: `change.files_changed + 1`}}},
		"weight":     {Rules: []Rule{{Name: "x", Weight: 500, When: `true`}}},
		"name":       {Rules: []Rule{{Name: "", Weight: 5, When: `true`}}},
		"twice":      {Rules: []Rule{{Name: "x", Weight: 5, When: `true`}, {Name: "x", Weight: 5, When: `false`}}},
		"thresholds": {MediumAt: 70, HighAt: 60},
		"count":      {CAB: &Group{Groups: []string{"cab"}, Count: 20}},
	} {
		err := p.Check()
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", want, err)
		}
	}
	// A rule that is expr, not CEL, is refused and says which language the field takes.
	err := Policy{Rules: []Rule{{Name: "x", Weight: 5, When: `change.files_changed > 1 and change.tests == "passed"`}}}.Check()
	if err == nil || !strings.Contains(err.Error(), "CEL") {
		t.Errorf("a condition in the wrong language: %v", err)
	}
}

func TestStandardChangeTemplates(t *testing.T) {
	ts := []Template{
		{Name: "image-only", When: `change.tests == "passed" && change.findings.high == 0 && service.clean_launches >= 5`, Repositories: []string{"shop*"}},
		{Name: "docs-only", When: `change.paths.all(p, begins(p, "docs/"))`},
	}
	for _, tt := range ts {
		if err := tt.Check(); err != nil {
			t.Fatal(err)
		}
	}
	c := quiet()
	c.Service.CleanLaunches = 5
	if name, ok := Match(context.Background(), ts, "shop", Vars(c)); !ok || name != "image-only" {
		t.Fatalf("a clean image change: %q %v", name, ok)
	}
	c.Service.CleanLaunches = 4
	if _, ok := Match(context.Background(), ts, "shop", Vars(c)); ok {
		t.Fatal("matched with too few clean Launches")
	}
	c = quiet()
	c.Service.CleanLaunches = 9
	if _, ok := Match(context.Background(), ts, "billing", Vars(c)); ok {
		t.Fatal("matched a Repository the template does not name")
	}
	c.Change.Paths = []string{"docs/a.md", "docs/b.md"}
	if name, ok := Match(context.Background(), ts, "billing", Vars(c)); !ok || name != "docs-only" {
		t.Fatalf("docs only: %q %v", name, ok)
	}
	// A template that cannot be judged does not match.
	bad := []Template{{Name: "broken", When: `change.nope.deeper == 1`}}
	if _, ok := Match(context.Background(), bad, "shop", Vars(quiet())); ok {
		t.Fatal("a template that fails matched")
	}
}

func TestGroupAllowsAndNeeds(t *testing.T) {
	var none *Group
	if !none.Allows("x", nil) || none.Needed() != 1 {
		t.Fatal("an unnamed group lets anyone")
	}
	g := &Group{Users: []string{"Ada"}, Groups: []string{"cab"}, Count: 2}
	if !g.Allows("ada", nil) || !g.Allows("zed", []string{"cab"}) || g.Allows("zed", []string{"web"}) || g.Needed() != 2 {
		t.Fatal("group rules")
	}
}

func TestUnreadCommitsAreARiskOnTheirOwn(t *testing.T) {
	c := quiet()
	c.Change.KnownRange = false
	got := DefaultPolicy().Score(context.Background(), Vars(c))
	if got.Total != 30 || got.Level != LevelMedium || len(got.Reasons) != 1 || got.Reasons[0].Rule != "Commits not read" {
		t.Fatalf("%+v", got)
	}
}

// A scan that did no work is not a clean scan: the default rules weigh it, and a quiet change with one is no longer low.
func TestScansThatCouldNotRunAreWeighedByTheDefaultRules(t *testing.T) {
	p := DefaultPolicy()
	c := quiet()
	c.Change.ScansCouldNotRun = []string{"inspect-vuln-deps"}
	got := p.Score(context.Background(), Vars(c))
	if got.Total != 30 || got.Level != LevelMedium || len(got.Reasons) != 1 || got.Reasons[0].Rule != "Security scans could not run" {
		t.Fatalf("%+v", got)
	}
	// Where they all ran, and where the fact was never recorded (an older change), the rule does not fire.
	if got := p.Score(context.Background(), Vars(quiet())); got.Total != 0 {
		t.Fatalf("a quiet change: %+v", got)
	}
}
