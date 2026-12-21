package delivery_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/delivery"
	"github.com/jk-magic-creations/launchway-kernel/modules/delivery/deliverydb"
)

// facts are the facts of every entry of a kind recorded so far, in order.
func (w *world) facts(t *testing.T, kind entry.Kind) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, r := range w.rec.Entries() {
		if r.Kind != kind {
			continue
		}
		var f map[string]any
		if err := json.Unmarshal(r.Facts, &f); err != nil {
			t.Fatal(err)
		}
		out = append(out, f)
	}
	return out
}

func (w *world) ensure(t *testing.T, scope tenancy.Scope, name, tier string) (delivery.Environment, bool, error) {
	t.Helper()
	var e delivery.Environment
	var created bool
	err := w.do(t, scope, false, func(ctx context.Context, u *work.Unit) (err error) {
		e, created, err = w.r.Ensure(ctx, u, name, tier)
		return err
	})
	return e, created, err
}

func (w *world) update(t *testing.T, scope tenancy.Scope, e delivery.Environment, c delivery.Change) error {
	t.Helper()
	return w.do(t, scope, false, func(ctx context.Context, u *work.Unit) error {
		_, err := w.r.Update(ctx, u, e.ID, e.Version, c)
		return err
	})
}

func (w *world) setStage(t *testing.T, scope tenancy.Scope, e delivery.Environment, key string) (delivery.Environment, error) {
	t.Helper()
	var out delivery.Environment
	err := w.do(t, scope, false, func(ctx context.Context, u *work.Unit) (err error) {
		out, err = w.r.SetStage(ctx, u, e.ID, e.Version, key)
		return err
	})
	return out, err
}

func (w *world) updateStage(t *testing.T, scope tenancy.Scope, key string, c delivery.StageChange) error {
	t.Helper()
	return w.do(t, scope, false, func(ctx context.Context, u *work.Unit) error {
		cur, err := w.r.FindStage(ctx, u, key)
		if err != nil {
			return err
		}
		_, err = w.r.UpdateStage(ctx, u, key, cur.Version, c)
		return err
	})
}

// remove archives an environment (as an owner) and removes it for good.
func (w *world) remove(t *testing.T, e delivery.Environment) {
	t.Helper()
	was := w.holds.get(delivery.PermissionProtect)
	w.holds.set(delivery.PermissionProtect, true)
	defer w.holds.set(delivery.PermissionProtect, was)
	if !e.Archived {
		if err := w.update(t, w.a, e, delivery.Change{Archived: ptr(true)}); err != nil {
			t.Fatal(err)
		}
		e = w.mustFind(t, w.a, e.Name)
	}
	if err := w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) error { return w.r.Delete(ctx, u, e.ID, e.Version, e.Name) }); err != nil {
		t.Fatal(err)
	}
}

func (w *world) setDefaults(t *testing.T, mode string) error {
	t.Helper()
	return w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) error {
		_, err := w.r.SetDefaults(ctx, u, delivery.Defaults{ChangeMode: mode})
		return err
	})
}

func (w *world) order(t *testing.T, names ...string) error {
	t.Helper()
	return w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) error { return w.r.Order(ctx, u, names) })
}

// yes and no read a fact of an entry: true, and false, when it is a bool at all.
func yes(v any) bool { b, ok := v.(bool); return ok && b }
func no(v any) bool  { b, ok := v.(bool); return ok && !b }

func (w *world) mustFind(t *testing.T, scope tenancy.Scope, name string) delivery.Environment {
	t.Helper()
	e, err := w.find(t, scope, name)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func (w *world) mustCreateIn(t *testing.T, scope tenancy.Scope, name, tier string) delivery.Environment {
	t.Helper()
	e, err := w.create(t, scope, delivery.NewEnvironment{Name: name, Stage: tier})
	if err != nil {
		t.Fatal(err)
	}
	return e
}

// Ruling 1: a tier is not a side door. Making a tier not production-like loosens every environment in it: a maintainer is refused, and
// nothing changes or is recorded.
func TestAMaintainerCannotUnprotectEnvironmentsByChangingTheirTier(t *testing.T) {
	w := newWorld(t)
	w.mustStage(t, w.a, "eu", true)
	w.mustCreateIn(t, w.a, "one", "eu")
	w.mustCreateIn(t, w.a, "two", "eu")
	if err := w.updateStage(t, w.a, "eu", delivery.StageChange{ProductionLike: ptr(false)}); !errors.Is(err, delivery.ErrForbidden) {
		t.Fatalf("a maintainer made a tier of two environments not production-like: %v", err)
	}
	if len(w.facts(t, delivery.KindStageChanged)) != 0 {
		t.Error("a refused change was recorded")
	}
	// A label is not a protection: a maintainer may change it.
	if err := w.updateStage(t, w.a, "eu", delivery.StageChange{Label: ptr("Europe")}); err != nil {
		t.Errorf("a label: %v", err)
	}
	// A tier nobody is in loosens nothing.
	w.mustStage(t, w.a, "spare", true)
	if err := w.updateStage(t, w.a, "spare", delivery.StageChange{ProductionLike: ptr(false)}); err != nil {
		t.Errorf("a tier with no environment in it: %v", err)
	}
}

// An owner may, the entry says weaker with how many environments and which, and each of them is signaled.
func TestAnOwnerMakingATierNotProductionLikeIsRecordedAndSignaled(t *testing.T) {
	w := newWorld(t)
	w.mustStage(t, w.a, "eu", true)
	one := w.mustCreateIn(t, w.a, "one", "eu")
	w.mustCreateIn(t, w.a, "two", "eu")
	before := len(w.sent.all())
	w.holds.set(delivery.PermissionProtect, true)
	if err := w.updateStage(t, w.a, "eu", delivery.StageChange{ProductionLike: ptr(false)}); err != nil {
		t.Fatalf("an owner: %v", err)
	}
	last := w.facts(t, delivery.KindStageChanged)[0]
	if !yes(last["weaker"]) || last["affected"] != float64(2) || last["names"] != "one,two" || last["field"] != "production_like" {
		t.Errorf("the entry of the change: %v", last)
	}
	signaled := w.sent.all()[before:]
	if len(signaled) != 2 || signaled[0]["name"] != "one" || signaled[0]["id"] != one.ID.String() || signaled[1]["name"] != "two" || signaled[0]["change"] != "tier_changed" {
		t.Errorf("each environment of the tier is signaled: %v", signaled)
	}
}

// Production is production-like in every Organization: nobody makes it otherwise, by defining it or by changing it.
func TestProductionCannotBeMadeNotProductionLikeByAnyone(t *testing.T) {
	w := newWorld(t)
	w.holds.set(delivery.PermissionProtect, true)
	err := w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) error {
		_, cerr := w.r.CreateStage(ctx, u, "production", "Production", false)
		return cerr
	})
	if !errors.Is(err, delivery.ErrInvalid) {
		t.Errorf("a tier of the key production that is not production-like, by an owner: %v", err)
	}
	w.mustStage(t, w.a, "production", true) // defining it as production-like is harmless
	if err = w.updateStage(t, w.a, "production", delivery.StageChange{ProductionLike: ptr(false)}); !errors.Is(err, delivery.ErrInvalid) {
		t.Errorf("changing production to not production-like, by an owner: %v", err)
	}
}

// Ruling 2: create never gives a maintainer a weaker environment than the tier and the name say.
func TestCreateRefusesAMaintainerAWeakerEnvironmentThanTheTierSays(t *testing.T) {
	w := newWorld(t)
	open := false
	cases := map[string]delivery.NewEnvironment{
		"a name that reads as production in the dev tier": {Name: "production", Stage: "dev"},
		"open protection in production":                   {Name: "prod-eu", Protected: &open},
		"no change record in production":                  {Name: "prod-us", ChangeMode: delivery.ModeNone},
		"self-approval allowed in production":             {Name: "prod-ca", SelfApproval: delivery.Allow},
	}
	for what, in := range cases {
		if _, err := w.create(t, w.a, in); !errors.Is(err, delivery.ErrForbidden) {
			t.Errorf("%s: %v", what, err)
		}
	}
	if got := w.names(t, w.a); len(got) != 0 {
		t.Fatalf("a refused create left %v", got)
	}
	// With the Organization's default at required, record is looser than the default.
	if err := w.setDefaults(t, delivery.ModeRequired); err != nil {
		t.Fatal(err)
	}
	if _, err := w.create(t, w.a, delivery.NewEnvironment{Name: "prod-loose", Stage: "production", ChangeMode: delivery.ModeRecord}); !errors.Is(err, delivery.ErrForbidden) {
		t.Errorf("record below the Organization's required: %v", err)
	}
}

// Settings that are not looser than the default, and looser ones below production, need nothing, and the entry records what was given.
func TestCreateAcceptsWhatIsNotLooserAndRecordsEverySettingGiven(t *testing.T) {
	w := newWorld(t)
	open := false
	for _, in := range []delivery.NewEnvironment{
		{Name: "prod-ok", Stage: "production", ChangeMode: delivery.ModeRequired, SelfApproval: delivery.Deny, EmergencyRollback: delivery.RequireApproval},
		{Name: "dev-open", Stage: "dev", Protected: &open, ChangeMode: delivery.ModeNone, SelfApproval: delivery.Allow},
		{Name: "prod-record", Stage: "production", ChangeMode: delivery.ModeRecord},
	} {
		if _, err := w.create(t, w.a, in); err != nil {
			t.Errorf("%+v: %v", in, err)
		}
	}
	created := w.facts(t, delivery.KindEnvironmentCreated)
	if !no(created[0]["weaker"]) || created[0]["change"] != "required" || created[0]["self_approval"] != "deny" || created[1]["protection"] != "open" {
		t.Errorf("the entries record every setting that was given: %v", created)
	}
}

// An owner may make it weaker, and the entry says weaker and which settings. An actor that cannot be asked holds nothing.
func TestAnOwnerMayCreateAWeakerEnvironmentAndTheEntrySaysSo(t *testing.T) {
	w := newWorld(t)
	open := false
	w.holds.set(delivery.PermissionProtect, true)
	if _, err := w.create(t, w.a, delivery.NewEnvironment{Name: "production", Stage: "dev", Protected: &open}); err != nil {
		t.Fatal(err)
	}
	last := w.facts(t, delivery.KindEnvironmentCreated)[0]
	if !yes(last["weaker"]) || !strings.Contains(fmt.Sprint(last["weakened"]), "production") || last["protection"] != "open" || last["tier"] != "dev" {
		t.Errorf("the entry of the weaker environment: %v", last)
	}
	w.holds.err = fmt.Errorf("%w: the actor is the system", module.ErrAuthorize)
	if _, err := w.create(t, w.a, delivery.NewEnvironment{Name: "prod-job", Stage: "dev"}); !errors.Is(err, delivery.ErrForbidden) {
		t.Errorf("an actor that cannot be asked: %v", err)
	}
	w.holds.err = errors.New("the identity service is down")
	if _, err := w.create(t, w.a, delivery.NewEnvironment{Name: "prod-down", Stage: "dev"}); !errors.Is(err, w.holds.err) || errors.Is(err, delivery.ErrForbidden) {
		t.Errorf("a failure of the question is not an answer: %v", err)
	}
}

// Ensure always takes the stricter of the tier given and the name's, and marks what was guessed.
func TestEnsureTakesTheStricterTierAndMarksTheGuess(t *testing.T) {
	w := newWorld(t)
	for _, c := range []struct{ name, given, tier string }{
		{"production", "dev", "production"}, {"prod_eu", "", "production"}, {"eu.live", "test", "production"}, {"alice", "dev", "production"},
		{"qa-1", "", "test"}, {"dev-box", "", "dev"},
	} {
		e, created, err := w.ensure(t, w.a, c.name, c.given)
		if err != nil || !created || e.Stage != c.tier || !e.StageGuessed {
			t.Errorf("ensure %+v: %+v created %v %v", c, e, created, err)
		}
	}
	// A tier given that is as strict as the name's is taken as given, and is not a guess.
	if e, _, err := w.ensure(t, w.a, "dev-given", "staging"); err != nil || e.Stage != "staging" || e.StageGuessed {
		t.Errorf("a tier given: %+v %v", e, err)
	}
	if _, _, err := w.ensure(t, w.a, "x-given", "nowhere"); !errors.Is(err, delivery.ErrInvalid) {
		t.Errorf("a tier that is not defined: %v", err)
	}
	// An environment that is there is returned as it is, whatever tier is asked.
	if e, created, err := w.ensure(t, w.a, "production", "dev"); err != nil || created || e.Stage != "production" {
		t.Errorf("a second ensure: %+v %v %v", e, created, err)
	}
	created := w.facts(t, delivery.KindEnvironmentCreated)
	if !yes(created[0]["tier_guessed"]) || !no(created[0]["weaker"]) {
		t.Errorf("the entry says the tier was guessed: %v", created[0])
	}
}

// Ruling 3: a guessed tier is confirmed by a person; a stricter tier is made by whoever administers, a looser one by an owner.
func TestAGuessedTierIsConfirmedByWhoeverAdministers(t *testing.T) {
	w := newWorld(t)
	e, _, err := w.ensure(t, w.a, "payments", "")
	if err != nil || e.Stage != "production" || !e.StageGuessed {
		t.Fatalf("%+v %v", e, err)
	}
	if _, err = w.setStage(t, w.a, e, "dev"); !errors.Is(err, delivery.ErrForbidden) {
		t.Errorf("a maintainer made a production-like environment dev: %v", err)
	}
	confirmed, err := w.setStage(t, w.a, e, "production")
	if err != nil || confirmed.StageGuessed || confirmed.Stage != "production" {
		t.Fatalf("confirm: %+v %v", confirmed, err)
	}
	if protections := w.protections(t); len(protections) != 1 || protections[0] != [4]any{"tier_guessed", "true", "false", false} {
		t.Errorf("the confirmation is in the trail: %v", protections)
	}
}

// A guessed dev environment is moved by whoever administers to another tier that is not production-like.
func TestAGuessedDevEnvironmentMovesToAnotherTierThatIsNotProductionLike(t *testing.T) {
	w := newWorld(t)
	d, _, err := w.ensure(t, w.a, "dev-1", "")
	if err != nil || d.Stage != "dev" || !d.StageGuessed {
		t.Fatalf("%+v %v", d, err)
	}
	if moved, serr := w.setStage(t, w.a, d, "staging"); serr != nil || moved.Stage != "staging" || moved.StageGuessed {
		t.Errorf("a change to another tier that is not production-like: %+v %v", moved, serr)
	}
}

func TestAnOwnerMayLoosenAGuessedTierAndTheTrailSaysSo(t *testing.T) {
	w := newWorld(t)
	e, _, err := w.ensure(t, w.a, "payments", "")
	if err != nil {
		t.Fatal(err)
	}
	w.holds.set(delivery.PermissionProtect, true)
	loosened, err := w.setStage(t, w.a, e, "dev")
	if err != nil || loosened.Stage != "dev" || loosened.StageGuessed {
		t.Fatalf("an owner: %+v %v", loosened, err)
	}
	if protections := w.protections(t); protections[len(protections)-1] != [4]any{"tier", "production", "dev", true} {
		t.Errorf("the trail: %v", protections)
	}
}

// Ruling 4: the Organization's default change setting; inherit follows it, ensure-created environments too.
func TestTheOrganizationsDefaultChangeSettingIsInherited(t *testing.T) {
	w := newWorld(t)
	w.mustCreateIn(t, w.a, "prod", "production")
	effective := func() delivery.Effective {
		var eff delivery.Effective
		if err := w.do(t, w.a, true, func(ctx context.Context, u *work.Unit) (err error) {
			_, eff, _, err = w.r.Check(ctx, u, "prod", time.Time{}, delivery.LaunchPurpose())
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return eff
	}
	if got := effective().ChangeMode; got != delivery.ModeRecord {
		t.Fatalf("the default of a production-like tier is record, not required: %s", got)
	}
	if err := w.setDefaults(t, delivery.ModeRequired); err != nil {
		t.Fatal(err)
	}
	ensured, _, err := w.ensure(t, w.a, "prod-ensured", "")
	if err != nil || ensured.ChangeMode != "" {
		t.Fatalf("%+v %v", ensured, err)
	}
	if got := effective().ChangeMode; got != delivery.ModeRequired {
		t.Errorf("every environment follows the default, ensure-created ones too: %s", got)
	}
	defaults := w.facts(t, delivery.KindDefaultsChanged)
	if len(defaults) != 1 || !no(defaults[0]["weaker"]) || defaults[0]["to"] != "required" {
		t.Errorf("raising it is a plain change: %v", defaults)
	}
}

func TestADefaultThatIsNotOneOrIsAlreadySetChangesNothing(t *testing.T) {
	w := newWorld(t)
	if err := w.setDefaults(t, "sometimes"); !errors.Is(err, delivery.ErrInvalid) {
		t.Errorf("a default that is not one: %v", err)
	}
	if err := w.setDefaults(t, delivery.ModeRecord); err != nil {
		t.Error(err)
	}
	if err := w.setDefaults(t, delivery.ModeRequired); err != nil {
		t.Fatal(err)
	}
	if err := w.setDefaults(t, delivery.ModeRequired); err != nil || len(w.facts(t, delivery.KindDefaultsChanged)) != 1 {
		t.Errorf("setting what is already set is no entry: %v", err)
	}
	var err error
	var read delivery.Defaults
	if err = w.do(t, w.b, true, func(ctx context.Context, u *work.Unit) (rerr error) {
		read, rerr = w.r.Defaults(ctx, u)
		return rerr
	}); err != nil || read.ChangeMode != delivery.ModeRecord || read.Version != 0 {
		t.Errorf("another Organization has what nobody set: %+v %v", read, err)
	}
}

// Leaving a setting of its own for the tier's is weaker when the tier's is lower, and is not when it is as strict.
func TestLeavingRequiredForTheDefaultIsWeakerOnlyWhenTheDefaultIsLower(t *testing.T) {
	w := newWorld(t)
	e := w.mustCreateIn(t, w.a, "prod", "production")
	if err := w.setDefaults(t, delivery.ModeRequired); err != nil {
		t.Fatal(err)
	}
	own := delivery.ProtectionChange{ChangeMode: ptr(delivery.ModeRequired)}
	follow := delivery.ProtectionChange{ChangeMode: ptr(delivery.FollowStage)}
	step := func(version int64, c delivery.ProtectionChange) delivery.Environment {
		next, err := w.protect(t, w.a, e.ID, version, c)
		if err != nil {
			t.Fatal(err)
		}
		return next
	}
	back := step(step(e.Version, own).Version, follow)
	if got := w.protections(t); got[len(got)-1] != [4]any{"change", "required", "tier", false} {
		t.Errorf("required to the tier's default, which is required: %v", got)
	}
	if err := w.setDefaults(t, delivery.ModeRecord); err != nil {
		t.Fatal(err)
	}
	if defaults := w.facts(t, delivery.KindDefaultsChanged); !yes(defaults[1]["weaker"]) || defaults[1]["from"] != "required" {
		t.Errorf("lowering it is weaker: %v", defaults)
	}
	step(step(back.Version, own).Version, follow)
	if got := w.protections(t); got[len(got)-1] != [4]any{"change", "required", "tier", true} {
		t.Errorf("required to the tier's default, which is record now: %v", got)
	}
}

// Ruling 5: a window that cannot be read is not "no window"; a window of one time is refused.
func TestAWindowThatCannotBeReadRefusesLaunches(t *testing.T) {
	w := newWorld(t)
	e := w.mustCreate(t, w.a, "prod")
	w.breakWindow(t, e)
	var adm delivery.Admission
	var got delivery.Environment
	if err := w.do(t, w.a, true, func(ctx context.Context, u *work.Unit) (err error) {
		got, _, adm, err = w.r.Check(ctx, u, "prod", time.Time{}, delivery.LaunchPurpose())
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if !got.WindowUnreadable || got.Window != nil || adm.State != delivery.StateRefused {
		t.Errorf("an unreadable window is not an open one: %+v %+v", got, adm)
	}
	if rollback := delivery.Admit(got, nil, time.Now(), delivery.PurposeOfRun(delivery.RunFacts{EarlierRelease: true})); rollback.State != delivery.StateOpen {
		t.Errorf("a rollback is still not held: %+v", rollback)
	}
}

// An edit that does not set the window writes the unreadable one back untouched; replacing it is a weaker decision.
func TestEditingAnEnvironmentDoesNotOpenAnUnreadableWindow(t *testing.T) {
	w := newWorld(t)
	e := w.mustCreate(t, w.a, "prod")
	w.breakWindow(t, e)
	e, err := w.find(t, w.a, "prod")
	if err != nil {
		t.Fatal(err)
	}
	words := "a new description"
	if err := w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) (err error) {
		e, err = w.r.Update(ctx, u, e.ID, e.Version, delivery.Change{Description: &words})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if !e.WindowUnreadable {
		t.Fatalf("the edit opened the window: %+v", e)
	}
	var adm delivery.Admission
	if err := w.do(t, w.a, true, func(ctx context.Context, u *work.Unit) (err error) {
		_, _, adm, err = w.r.Check(ctx, u, "prod", time.Time{}, delivery.LaunchPurpose())
		return err
	}); err != nil || adm.State != delivery.StateRefused {
		t.Fatalf("a launch after the edit: %v %+v", err, adm)
	}
	fresh := &delivery.Window{Days: []string{"mon"}}
	if err := w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) (err error) {
		e, err = w.r.Protect(ctx, u, e.ID, e.Version, delivery.ProtectionChange{Window: &fresh})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	got := w.protections(t)
	if last := got[len(got)-1]; last[0] != "window" || !yes(last[3]) || e.WindowUnreadable {
		t.Errorf("replacing an unreadable window is a weaker change: %v %+v", got, e)
	}
}

func (w *world) breakWindow(t *testing.T, e delivery.Environment) {
	t.Helper()
	if err := w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) error {
		_, err := deliverydb.New(u.Tx()).UpdateEnvironment(ctx, deliverydb.UpdateEnvironmentParams{
			OrgID: u.Organization(), ID: e.ID, Version: e.Version, Description: "", Stage: "production", IsStageGuessed: true, Protection: "tier", MinApprovals: 1,
			SelfApproval: "inherit", EmergencyRollback: "inherit", WindowSpec: []byte(`{"days":"mon"}`),
		})
		if err != nil {
			return err
		}
		return u.Record(ctx, entry.Entry{Kind: delivery.KindEnvironmentChanged, Target: entry.Ref{Kind: delivery.TargetEnvironment, ID: e.ID}, Facts: map[string]any{"field": "window"}})
	}); err != nil {
		t.Fatal(err)
	}
}

// A window whose from and to are the same time would never open: it is refused when it is set, at create and at protect.
func TestAWindowOfOneTimeIsRefusedWhenSet(t *testing.T) {
	w := newWorld(t)
	e := w.mustCreate(t, w.a, "prod")
	for name, win := range map[string]*delivery.Window{"from equal to": {From: "09:00", To: "09:00"}, "midnight both": {From: "00:00", To: "00:00"}} {
		if _, err := w.protect(t, w.a, e.ID, e.Version, delivery.ProtectionChange{Window: ptr(win)}); !errors.Is(err, delivery.ErrInvalid) {
			t.Errorf("%s at protect: %v", name, err)
		}
		if _, err := w.create(t, w.a, delivery.NewEnvironment{Name: "w-" + strings.ReplaceAll(name, " ", "-"), Stage: "dev", Window: win}); !errors.Is(err, delivery.ErrInvalid) {
			t.Errorf("%s at create: %v", name, err)
		}
	}
}

// What loosens is marked weaker: the promotion order, a wider window, less self-approval, an emergency rollback that waits for less.
func TestWhatLoosensIsMarkedWeakerAndNeedsAnOwner(t *testing.T) {
	w := newWorld(t)
	for _, n := range []string{"dev", "stg", "prod"} {
		w.mustCreate(t, w.a, n)
	}
	// dev is not production-like; stg and prod are not guessed as dev: "stg" is staging, which is not production-like either.
	if err := w.order(t, "dev", "prod", "stg"); !errors.Is(err, delivery.ErrForbidden) {
		t.Fatalf("moving production ahead of staging by a maintainer: %v", err)
	}
	if got := w.names(t, w.a); strings.Join(got, ",") != "dev,stg,prod" {
		t.Errorf("a refused order changed the order: %v", got)
	}
	if err := w.order(t, "stg", "dev", "prod"); err != nil {
		t.Errorf("an order among the environments that are not production-like: %v", err)
	}
	if err := w.order(t, "prod", "stg", "dev"); !errors.Is(err, delivery.ErrForbidden) {
		t.Errorf("production to the front: %v", err)
	}
	w.holds.set(delivery.PermissionProtect, true)
	if err := w.order(t, "dev", "prod", "stg"); err != nil {
		t.Fatalf("an owner: %v", err)
	}
	ordered := w.facts(t, delivery.KindEnvironmentsOrdered)
	last := ordered[len(ordered)-1]
	if !yes(last["weaker"]) || last["before"] != "stg,dev,prod" || last["after"] != "dev,prod,stg" {
		t.Errorf("the entry holds the order before and after: %v", last)
	}
	w.holds.set(delivery.PermissionProtect, false)
	if err := w.order(t, "dev", "stg", "prod"); err != nil {
		t.Errorf("production moving later is not weaker: %v", err)
	}
	if ordered = w.facts(t, delivery.KindEnvironmentsOrdered); !no(ordered[len(ordered)-1]["weaker"]) {
		t.Errorf("%v", ordered[len(ordered)-1])
	}
}

// A production-like environment is not archived by a maintainer; one that is not, is.
func TestArchivingAProductionLikeEnvironmentNeedsAnOwner(t *testing.T) {
	w := newWorld(t)
	prod, dev := w.mustCreate(t, w.a, "prod"), w.mustCreate(t, w.a, "dev")
	if err := w.update(t, w.a, prod, delivery.Change{Archived: ptr(true)}); !errors.Is(err, delivery.ErrForbidden) {
		t.Errorf("archiving production by a maintainer: %v", err)
	}
	if err := w.update(t, w.a, dev, delivery.Change{Archived: ptr(true)}); err != nil {
		t.Errorf("archiving dev: %v", err)
	}
	w.holds.set(delivery.PermissionProtect, true)
	if err := w.update(t, w.a, prod, delivery.Change{Archived: ptr(true)}); err != nil {
		t.Errorf("archiving production by an owner: %v", err)
	}
}

// Requests for one name at the same moment all get the environment: one makes it and the others are told it is there. The rounds make
// the moment likely: every request of a round starts together.
func TestTwoEnsuresOfOneNameBothGetTheEnvironment(t *testing.T) {
	w := newWorld(t)
	const rounds, n = 12, 6
	for round := range rounds {
		name := fmt.Sprintf("prod-race-%d", round)
		start := make(chan struct{})
		var wg sync.WaitGroup
		results := make([]struct {
			e       delivery.Environment
			created bool
			err     error
		}, n)
		for i := range n {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				results[i].e, results[i].created, results[i].err = w.ensure(t, w.a, name, "")
			}()
		}
		close(start)
		wg.Wait()
		made := 0
		for i, r := range results {
			if r.err != nil || r.e.Name != name || r.e.ID != results[0].e.ID {
				t.Errorf("round %d, ensure %d: %+v %v", round, i, r.e, r.err)
			}
			if r.created {
				made++
			}
		}
		if made != 1 {
			t.Errorf("round %d: made by %d requests", round, made)
		}
	}
	if got := len(w.names(t, w.a)); got != rounds || len(w.facts(t, delivery.KindEnvironmentCreated)) != rounds {
		t.Errorf("%d environments, %d entries, want %d each", got, len(w.facts(t, delivery.KindEnvironmentCreated)), rounds)
	}
}

// The signal carries the id as well as the name, the tier and whether it was guessed; removing an environment says which one went.
func TestTheSignalNamesTheEnvironmentById(t *testing.T) {
	w := newWorld(t)
	e, _, err := w.ensure(t, w.a, "prod-eu", "")
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"id": e.ID.String(), "name": "prod-eu", "tier": "production", "tier_guessed": "true", "change": "created"}
	if got := w.sent.all(); len(got) != 1 || fmt.Sprint(got[0]) != fmt.Sprint(want) {
		t.Errorf("the signal of a creation: %v, want %v", got, want)
	}
	if err = w.update(t, w.a, e, delivery.Change{Archived: ptr(true)}); !errors.Is(err, delivery.ErrForbidden) {
		t.Fatal(err)
	}
	w.holds.set(delivery.PermissionProtect, true)
	if err = w.update(t, w.a, e, delivery.Change{Archived: ptr(true)}); err != nil {
		t.Fatal(err)
	}
	w.remove(t, w.mustFind(t, w.a, "prod-eu"))
	got := w.sent.all()
	if last := got[len(got)-1]; last["change"] != "deleted" || last["id"] != e.ID.String() || last["name"] != "prod-eu" {
		t.Errorf("the signal of a removal: %v", last)
	}
}

// What is not one environment's change is signaled with no environment: the order, the defaults; a tier defined for environments that
// already name it signals each of them.
func TestTheOrderTheDefaultsAndATierAreSignaled(t *testing.T) {
	w := newWorld(t)
	w.mustCreateIn(t, w.a, "stg-1", "staging")
	before := len(w.sent.all())
	if err := w.order(t, "stg-1"); err != nil {
		t.Fatal(err)
	}
	w.mustStage(t, w.a, "staging", true) // a tier of a built-in key that an environment already names
	if err := w.setDefaults(t, delivery.ModeRequired); err != nil {
		t.Fatal(err)
	}
	got := w.sent.all()[before:]
	if len(got) != 3 || got[0]["change"] != "ordered" || got[0]["id"] != "" || got[1]["change"] != "tier_defined" || got[1]["name"] != "stg-1" ||
		got[2]["change"] != "defaults" || got[2]["id"] != "" {
		t.Errorf("the order, a tier and the defaults: %v", got)
	}
}

// A freeze outlives the environment it was on: it keeps the environment's name and holds nothing once the environment is gone.
func TestFreezesOfARemovedEnvironmentStayAsHistory(t *testing.T) {
	w := newWorld(t)
	w.holds.set(delivery.PermissionProtect, true)
	e := w.mustCreate(t, w.a, "prod-eu")
	var freeze delivery.Freeze
	if err := w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) (err error) {
		freeze, _, err = w.r.CreateFreeze(ctx, u, delivery.NewFreeze{Environment: "prod-eu", Reason: "audit", StartsAt: u.Now(), EndsAt: u.Now().Add(48 * time.Hour)})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	w.remove(t, e)
	var all, current []delivery.Freeze
	var lifted error
	if err := w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) (err error) {
		if all, err = w.r.ListFreezes(ctx, u, "", false, delivery.FirstFreezePage(), 10); err != nil {
			return err
		}
		if current, err = w.r.ListFreezes(ctx, u, "", true, delivery.FirstFreezePage(), 10); err != nil {
			return err
		}
		_, lifted = w.r.LiftFreeze(ctx, u, freeze.ID)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if len(all) != 1 || all[0].Environment != "prod-eu" || all[0].EnvironmentDeletedAt == nil || all[0].Reason != "audit" {
		t.Errorf("the history of what was frozen: %+v", all)
	}
	if len(current) != 0 || !errors.Is(lifted, delivery.ErrOver) {
		t.Errorf("a freeze of a removed environment holds nothing: %v, %v", current, lifted)
	}
	// Its name can be used again, and the old freeze does not touch the new environment.
	again := w.mustCreate(t, w.a, "prod-eu")
	if err := w.do(t, w.a, true, func(ctx context.Context, u *work.Unit) error {
		_, _, adm, err := w.r.Check(ctx, u, again.Name, time.Time{}, delivery.LaunchPurpose())
		if adm.State != delivery.StateOpen {
			t.Errorf("a freeze of an environment that is gone froze the new one: %+v", adm)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

// The list of all the freezes of an Organization, newest first, is served by an index of its own.
func TestTheListOfAllFreezesHasAnIndex(t *testing.T) {
	text, err := os.ReadFile("migrations/0001_delivery.sql")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(text), "ON delivery.freezes (org_id, ends_at DESC, id DESC)") {
		t.Error("the migration has no index of the freezes by end, newest first")
	}
}

// The lookup the toggles module reads an environment through.
func TestTheEnvironmentLookupSaysTheTier(t *testing.T) {
	w := newWorld(t)
	e, _, err := w.ensure(t, w.a, "prod-eu", "")
	if err != nil {
		t.Fatal(err)
	}
	var found, foreign bool
	var name string
	var attrs map[string]string
	if err = w.do(t, w.a, true, func(ctx context.Context, u *work.Unit) error {
		f, ok, lerr := w.r.LookupEnvironment(ctx, u, e.ID)
		name, attrs, found = f.Name, f.Attributes, ok
		return lerr
	}); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"id": e.ID.String(), "tier": "production", "production_like": "true", "tier_guessed": "true", "archived": "false"}
	if !found || name != "prod-eu" || fmt.Sprint(attrs) != fmt.Sprint(want) {
		t.Errorf("%v %s %v", found, name, attrs)
	}
	w.holds.set(delivery.PermissionProtect, true)
	if err = w.update(t, w.a, e, delivery.Change{Archived: ptr(true)}); err != nil {
		t.Fatal(err)
	}
	if err = w.do(t, w.a, true, func(ctx context.Context, u *work.Unit) error {
		f, _, lerr := w.r.LookupEnvironment(ctx, u, e.ID)
		attrs = f.Attributes
		return lerr
	}); err != nil || attrs["archived"] != "true" {
		t.Errorf("an archived environment is found, and says so: %v %v", attrs, err)
	}
	if err = w.do(t, w.b, true, func(ctx context.Context, u *work.Unit) error {
		_, ok, lerr := w.r.LookupEnvironment(ctx, u, e.ID)
		foreign = ok
		return lerr
	}); err != nil || foreign {
		t.Errorf("another Organization's environment was found: %v %v", foreign, err)
	}
	if err = w.do(t, w.a, true, func(ctx context.Context, u *work.Unit) error {
		_, ok, lerr := w.r.LookupEnvironment(ctx, u, uuid.New())
		foreign = ok
		return lerr
	}); err != nil || foreign {
		t.Errorf("an id nobody has: %v %v", foreign, err)
	}
}

// A window inside the hour that a spring-forward day skips does not open that day; the window of the day before and after does.
func TestAWindowInTheSkippedHourDoesNotOpen(t *testing.T) {
	win := &delivery.Window{From: "02:30", To: "02:45", Zone: "America/New_York"}
	env := delivery.Environment{Window: win}
	for _, c := range []struct {
		when time.Time
		open bool
	}{
		{time.Date(2026, 3, 7, 7, 35, 0, 0, time.UTC), true},  // 02:35 EST the day before
		{time.Date(2026, 3, 8, 6, 35, 0, 0, time.UTC), false}, // 01:35 EST on the day
		{time.Date(2026, 3, 8, 7, 35, 0, 0, time.UTC), false}, // 03:35 EDT: the hour is gone
		{time.Date(2026, 3, 9, 6, 35, 0, 0, time.UTC), true},  // 02:35 EDT the day after
	} {
		if got := delivery.Admit(env, nil, c.when, delivery.LaunchPurpose()); (got.State == delivery.StateOpen) != c.open {
			t.Errorf("%v: %+v", c.when, got)
		}
	}
}

func TestWindowWideningIsReadAcrossZonesAndOutsideSettings(t *testing.T) {
	office := &delivery.Window{Days: []string{"mon", "tue", "wed", "thu", "fri"}, From: "09:00", To: "16:00", Zone: "America/New_York"}
	for name, c := range map[string]struct {
		next, was *delivery.Window
		wider     bool
	}{
		"the same":                       {office, office, false},
		"shorter":                        {&delivery.Window{Days: office.Days, From: "10:00", To: "15:00", Zone: office.Zone}, office, false},
		"longer":                         {&delivery.Window{Days: office.Days, From: "08:00", To: "16:00", Zone: office.Zone}, office, true},
		"one more day":                   {&delivery.Window{Days: append([]string{"sat"}, office.Days...), From: "09:00", To: "16:00", Zone: office.Zone}, office, true},
		"another zone, the hours move":   {&delivery.Window{Days: office.Days, From: "09:00", To: "16:00", Zone: "America/Los_Angeles"}, office, true},
		"refuse becomes wait":            {&delivery.Window{Days: office.Days, From: "09:00", To: "16:00", Zone: office.Zone}, &delivery.Window{Days: office.Days, From: "09:00", To: "16:00", Zone: office.Zone, Outside: "refuse"}, true},
		"wait becomes refuse":            {&delivery.Window{Days: office.Days, From: "09:00", To: "16:00", Zone: office.Zone, Outside: "refuse"}, office, false},
		"no window at all is the widest": {nil, office, true},
		"a window where there was none":  {office, nil, false},
		"a window nobody can read":       {&delivery.Window{From: "9am"}, office, true},
	} {
		if got := c.next.WiderThan(c.was); got != c.wider {
			t.Errorf("%s: %v, want %v", name, got, c.wider)
		}
	}
}
