package delivery_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/delivery"
)

func (w *world) setDefaultsOf(t *testing.T, d delivery.Defaults) (delivery.Defaults, error) {
	t.Helper()
	var out delivery.Defaults
	err := w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) (err error) {
		out, err = w.r.SetDefaults(ctx, u, d)
		return err
	})
	return out, err
}

// What inherit comes to: the Organization's default in a production-like tier, and allow below it.
func TestInheritResolvesToTheOrganizationsDefaults(t *testing.T) {
	inherit := delivery.Environment{SelfApproval: delivery.Inherit, EmergencyRollback: delivery.Inherit}
	for name, c := range map[string]struct {
		e        delivery.Environment
		pl       bool
		org      delivery.Defaults
		self, em string
	}{
		"built in, production-like":        {inherit, true, delivery.Defaults{}, delivery.Deny, delivery.Allow},
		"built in, below production":       {inherit, false, delivery.Defaults{}, delivery.Allow, delivery.Allow},
		"set, production-like":             {inherit, true, delivery.Defaults{SelfApproval: delivery.Allow, EmergencyRollback: delivery.RequireApproval}, delivery.Allow, delivery.RequireApproval},
		"set, below production":            {inherit, false, delivery.Defaults{SelfApproval: delivery.Deny, EmergencyRollback: delivery.RequireApproval}, delivery.Allow, delivery.Allow},
		"the environment's own value wins": {delivery.Environment{SelfApproval: delivery.Allow, EmergencyRollback: delivery.RequireApproval}, true, delivery.Defaults{}, delivery.Allow, delivery.RequireApproval},
	} {
		got := delivery.EffectiveOf(c.e, c.pl, c.org)
		if got.SelfApproval != c.self || got.EmergencyRollback != c.em {
			t.Errorf("%s: %s and %s, want %s and %s", name, got.SelfApproval, got.EmergencyRollback, c.self, c.em)
		}
	}
}

// Ruling d: the Organization sets what inherit comes to; lowering it is a weaker decision.
func TestTheDefaultsOfSelfApprovalAndOfAnEmergencyRollbackAreSetAndLoweringIsWeaker(t *testing.T) {
	w := newWorld(t)
	steps := []struct {
		d      delivery.Defaults
		field  string
		from   string
		to     string
		weaker bool
	}{
		{delivery.Defaults{EmergencyRollback: delivery.RequireApproval}, "emergency_rollback", "allow", "require_approval", false},
		{delivery.Defaults{SelfApproval: delivery.Allow}, "self_approval", "deny", "allow", true},
		{delivery.Defaults{SelfApproval: delivery.Deny}, "self_approval", "allow", "deny", false},
		{delivery.Defaults{EmergencyRollback: delivery.Allow}, "emergency_rollback", "require_approval", "allow", true},
	}
	for i, s := range steps {
		before := len(w.facts(t, delivery.KindDefaultsChanged))
		if _, err := w.setDefaultsOf(t, s.d); err != nil {
			t.Fatal(err)
		}
		got := w.facts(t, delivery.KindDefaultsChanged)
		if len(got) != before+1 || got[before]["field"] != s.field || got[before]["from"] != s.from || got[before]["to"] != s.to || yes(got[before]["weaker"]) != s.weaker {
			t.Errorf("step %d: %v", i, got)
		}
	}
	if d, err := w.setDefaultsOf(t, delivery.Defaults{}); err != nil || d.ChangeMode != delivery.ModeRecord || d.SelfApproval != delivery.Deny || d.EmergencyRollback != delivery.Allow {
		t.Errorf("a request that names nothing keeps what is set: %+v %v", d, err)
	}
	if _, err := w.setDefaultsOf(t, delivery.Defaults{SelfApproval: "maybe"}); !errors.Is(err, delivery.ErrInvalid) {
		t.Errorf("a self-approval default that is not one: %v", err)
	}
	if _, err := w.setDefaultsOf(t, delivery.Defaults{EmergencyRollback: "inherit"}); !errors.Is(err, delivery.ErrInvalid) {
		t.Errorf("an emergency rollback default that is not one: %v", err)
	}
}

// Ruling d: an emergency rollback of allow is the built-in default, so it is plain; once the Organization asks for approval it is looser.
func TestAnEmergencyRollbackThatIsLooserThanTheOrganizationsDefaultNeedsProtect(t *testing.T) {
	w := newWorld(t)
	if _, err := w.create(t, w.a, delivery.NewEnvironment{Name: "prod-uk", EmergencyRollback: delivery.Allow}); err != nil {
		t.Fatalf("allow is what the built-in default says: %v", err)
	}
	if _, err := w.setDefaultsOf(t, delivery.Defaults{EmergencyRollback: delivery.RequireApproval}); err != nil {
		t.Fatal(err)
	}
	if _, err := w.create(t, w.a, delivery.NewEnvironment{Name: "prod-de", EmergencyRollback: delivery.Allow}); !errors.Is(err, delivery.ErrForbidden) {
		t.Errorf("looser than the Organization's default, by a maintainer: %v", err)
	}
	if _, err := w.create(t, w.a, delivery.NewEnvironment{Name: "prod-fr", EmergencyRollback: delivery.RequireApproval}); err != nil {
		t.Errorf("as strict as the default: %v", err)
	}
}

// Ruling a: a person who chose the tier of a name that reads as nothing keeps it, and the entry and the answer say what was chosen.
func TestACreateWithAnExplicitTierForAnUnknownNameIsPlain(t *testing.T) {
	w := newWorld(t)
	e, err := w.create(t, w.a, delivery.NewEnvironment{Name: "payments", Stage: "dev"})
	if err != nil || e.Stage != "dev" || e.StageGuessed {
		t.Fatalf("create payments in dev: %+v %v", e, err)
	}
	got := w.facts(t, delivery.KindEnvironmentCreated)
	if len(got) != 1 || got[0]["tier"] != "dev" || yes(got[0]["weaker"]) || yes(got[0]["tier_guessed"]) {
		t.Errorf("the entry: %v", got)
	}
}

// Ruling b: ensure says what was asked when it applied something stricter.
func TestEnsureRecordsTheTierThatWasAskedWhenItAppliedAStricterOne(t *testing.T) {
	w := newWorld(t)
	e, created, err := w.ensure(t, w.a, "alice", "dev")
	if err != nil || !created || e.Stage != "production" || e.StageAsked != "dev" {
		t.Fatalf("ensure alice in dev: %+v %v %v", e, created, err)
	}
	if got := w.facts(t, delivery.KindEnvironmentCreated); len(got) != 1 || got[0]["tier_asked"] != "dev" || got[0]["tier"] != "production" {
		t.Errorf("the entry: %v", got)
	}
	if again, created, err := w.ensure(t, w.a, "alice", "dev"); err != nil || created || again.StageAsked != "dev" {
		t.Errorf("an ensure of one that is there says what it asked: %+v %v %v", again, created, err)
	}
	w.ensureAsAsked(t)
}

func (w *world) ensureAsAsked(t *testing.T) {
	t.Helper()
	plain, _, err := w.ensure(t, w.a, "build-dev", "dev")
	got := w.facts(t, delivery.KindEnvironmentCreated)
	if err != nil || plain.StageAsked != "" || plain.Stage != "dev" || len(got) != 2 || got[1]["tier_asked"] != nil {
		t.Errorf("what was asked is what was applied, and nothing says otherwise: %+v %v %v", plain, err, got)
	}
}

// Ruling h: the order entry's target is the Organization, and the migration has the index of the environments of a tier.
func TestTheOrderEntryTargetsTheOrganization(t *testing.T) {
	w := newWorld(t)
	w.mustCreate(t, w.a, "dev")
	w.mustCreate(t, w.a, "prod")
	if err := w.order(t, "dev", "prod"); err != nil {
		t.Fatal(err)
	}
	var kind string
	for _, r := range w.rec.Entries() {
		if r.Kind == delivery.KindEnvironmentsOrdered {
			kind = r.Target.Kind
		}
	}
	if kind != "organization" {
		t.Errorf("the target of the order entry is %q", kind)
	}
}

func TestTheMigrationHasTheIndexesTheReadsUse(t *testing.T) {
	text, err := os.ReadFile("migrations/0001_delivery.sql")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"ON delivery.environments (org_id, stage, name_key)", "ON delivery.freezes (org_id, ends_at DESC, id DESC)"} {
		if !strings.Contains(string(text), want) {
			t.Errorf("the migration has no index %s", want)
		}
	}
}

// A purpose is not made from a word: the zero value is a launch, and a run that takes the environment back to a release it had is a
// rollback.
func TestAPurposeComesFromTheFactsOfTheRun(t *testing.T) {
	if delivery.LaunchPurpose().String() != "launch" || delivery.PurposeOfRun(delivery.RunFacts{}).String() != "launch" {
		t.Error("a launch is the default")
	}
	if delivery.PurposeOfRun(delivery.RunFacts{EarlierRelease: true}).String() != "rollback" {
		t.Error("a release earlier deployed there is a rollback")
	}
}

// Ruling g: the toggles find an environment by its name, in the Organization of the unit, as they find it by id.
func TestTheEnvironmentLookupByNameFindsWhatTheIdFinds(t *testing.T) {
	w := newWorld(t)
	e := w.mustCreateIn(t, w.a, "Prod-EU", "production")
	var byName, byID map[string]string
	var name string
	if err := w.do(t, w.a, true, func(ctx context.Context, u *work.Unit) error {
		f, ok, err := w.r.LookupEnvironmentByName(ctx, u, "prod-eu")
		if err != nil || !ok {
			t.Errorf("by name, case folded: %v %v", ok, err)
		}
		name, byName = f.Name, f.Attributes
		g, _, err := w.r.LookupEnvironment(ctx, u, e.ID)
		byID = g.Attributes
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if name != "Prod-EU" || fmt.Sprint(byName) != fmt.Sprint(byID) || byName["tier"] != "production" {
		t.Errorf("%s %v %v", name, byName, byID)
	}
	for what, key := range map[string]string{"a name nobody has": "nowhere", "a name too long": strings.Repeat("x", 300)} {
		if err := w.do(t, w.a, true, func(ctx context.Context, u *work.Unit) error {
			_, ok, err := w.r.LookupEnvironmentByName(ctx, u, key)
			if ok {
				t.Errorf("%s was found", what)
			}
			return err
		}); err != nil {
			t.Errorf("%s: %v", what, err)
		}
	}
	if err := w.do(t, w.b, true, func(ctx context.Context, u *work.Unit) error {
		_, ok, err := w.r.LookupEnvironmentByName(ctx, u, "prod-eu")
		if ok {
			t.Error("another Organization's environment was found by name")
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

// A window that cannot be read is narrower than anything: replacing it by any window is wider.
func TestAnyWindowIsWiderThanOneThatCannotBeRead(t *testing.T) {
	broken := &delivery.Window{Days: []string{"someday"}}
	if !(&delivery.Window{From: "09:00", To: "10:00"}).WiderThan(broken) || !(*delivery.Window)(nil).WiderThan(broken) {
		t.Error("a window that opens at some time is wider than one that cannot be read")
	}
}

// The lookup by name is bound through the manifest, so a module that needs delivery finds an environment by its name.
func TestAModuleThatNeedsDeliveryFindsAnEnvironmentByName(t *testing.T) {
	w := newWorld(t)
	w.mustCreateIn(t, w.a, "prod-eu", "production")
	if err := w.do(t, w.a, true, func(ctx context.Context, u *work.Unit) error {
		f, ok, err := w.finder.FindByKey(ctx, u, delivery.LookupEnvironment, "PROD-EU")
		if err != nil || !ok || f.Name != "prod-eu" || f.Attributes["production_like"] != "true" {
			t.Errorf("by name: %+v %v %v", f, ok, err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
