package configstore

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway/internal/appconfig"
	"github.com/jk-magic-creations/launchway/internal/engine"
	"github.com/jk-magic-creations/launchway/internal/store"
	"github.com/jk-magic-creations/launchway/internal/testdb"
	"github.com/jk-magic-creations/launchway/internal/toggles"
)

var (
	ada = Actor{User: "ada", Via: "api"}
	bob = Actor{User: "bob", Via: "api"}
	app = Place{Project: "shop", Service: "cart"}
)

type rig struct {
	svc      *Service
	eng      *engine.Engine
	records  []ChangeInfo
	recorder error
	now      time.Time
}

func newRig(t *testing.T) *rig {
	t.Helper()
	eng, err := engine.Open(engine.Options{Database: testdb.AsOwner(testdb.New(t)) /* the wall rebuild changes tables: the owner's work */, MultiBase: true, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { eng.Close() })
	r := &rig{eng: eng, now: time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)}
	sc := eng.ConfigScope()
	r.svc = r.serviceIn(sc)
	return r
}

func (r *rig) serviceIn(sc store.Scope) *Service {
	return New(Deps{Store: r.eng.AppConfigStore(), Scope: func() store.Scope { return sc }, Now: func() time.Time { return r.now },
		Environments: func() []string { return []string{"dev", "staging", "production"} },
		Environment: func(n string) Env {
			switch n {
			case "production":
				return Env{Known: true, Protected: true, Target: "prod-cluster"}
			case "dev", "staging":
				return Env{Known: true, Target: "dev-cluster"}
			}
			return Env{}
		},
		Recorder: func(ctx context.Context, c ChangeInfo) (string, error) {
			r.records = append(r.records, c)
			return "CHG-1", r.recorder
		},
		Toggles: fakeToggles{}})
}

type fakeToggles struct{}

func (fakeToggles) Build(ctx context.Context, project, env string) (*toggles.Ruleset, error) {
	return &toggles.Ruleset{Schema: 1, Environment: env, Toggles: map[string]toggles.Flag{
		"new-checkout": {Key: "new-checkout", Type: toggles.Boolean, Salt: "s", State: toggles.State{On: true, OffValue: false, Fallthrough: toggles.Serve{Value: true}}}}}, nil
}

func place(env string) Place { p := app; p.Environment = env; return p }

func define(t *testing.T, s *Service, d appconfig.Def) {
	t.Helper()
	if _, err := s.Define(context.Background(), ada, app, d, "new"); err != nil {
		t.Fatal(err)
	}
}

func set(s *Service, env, name string, v any, who Actor) (*Outcome, error) {
	return s.Set(context.Background(), who, SetInput{Place: place(env), Name: name, Value: v, Reason: "because"})
}

func TestAnAdvanceInAProtectedEnvironmentWaitsAndARetreatDoesNot(t *testing.T) {
	ctx := context.Background()
	r := newRig(t)
	s := r.svc
	safe := 10.0
	define(t, s, appconfig.Def{Name: "pool", Type: appconfig.Number, Rules: appconfig.Rules{Max: &[]float64{100}[0]}, Safe: safe})
	// Not protected: made at once.
	if o, err := set(s, "dev", "pool", 20.0, ada); err != nil || o.Waiting {
		t.Fatalf("dev: %+v %v", o, err)
	}
	// Protected: waits, and nothing changes yet.
	o, err := set(s, "production", "pool", 40.0, ada)
	if err != nil || !o.Waiting || o.Change.Status != StatusPending {
		t.Fatalf("production advance: %+v %v", o, err)
	}
	vs, _ := s.Effective(ctx, place("production"))
	if vs[0].Set {
		t.Fatalf("a waiting change was applied: %+v", vs[0])
	}
	// The one who asked may not approve; someone else may.
	if _, err := s.Approve(ctx, ada, "shop", o.Change.ID, ""); !errors.Is(err, engine.ErrForbidden) {
		t.Fatalf("self approval: %v", err)
	}
	done, err := s.Approve(ctx, bob, "shop", o.Change.ID, "ok")
	if err != nil || done.Waiting || done.Change.Status != StatusApplied || done.Change.ChangeRef != "CHG-1" {
		t.Fatalf("approve: %+v %v", done, err)
	}
	if len(r.records) != 1 || r.records[0].Environment != "production" || r.records[0].Retreat {
		t.Fatalf("change records: %+v", r.records)
	}
	// An advance again, applied; now the retreat: back to the safe value,
	// never gated, recorded with the hook.
	o2, _ := set(s, "production", "pool", 60.0, ada)
	if _, err := s.Approve(ctx, bob, "shop", o2.Change.ID, ""); err != nil {
		t.Fatal(err)
	}
	back, err := s.Retreat(ctx, ada, RetreatInput{Place: place("production"), Name: "pool"})
	if err != nil || back.Waiting || !back.Change.Retreat || back.Change.Status != StatusApplied {
		t.Fatalf("retreat to the safe value was gated or not recorded: %+v %v", back, err)
	}
	if v, _ := s.Explain(ctx, place("production"), "pool"); v.Value != 10.0 {
		t.Fatalf("after the retreat: %+v", v)
	}
	if len(r.records) != 3 || !r.records[2].Retreat {
		t.Fatalf("a retreat is recorded as such: %+v", r.records)
	}
	// A change that is not a retreat cannot pass for one.
	if _, err := s.Set(ctx, ada, SetInput{Place: place("production"), Name: "pool", Value: 99.0, Retreat: true}); err == nil {
		t.Fatal("an advance was made as a retreat")
	}
	// A retreat goes through even when the change records are down.
	o3, _ := set(s, "production", "pool", 70.0, ada)
	if _, err := s.Approve(ctx, bob, "shop", o3.Change.ID, ""); err != nil {
		t.Fatal(err)
	}
	r.recorder = errors.New("down")
	o4, _ := set(s, "production", "pool", 80.0, ada)
	if _, err := s.Approve(ctx, bob, "shop", o4.Change.ID, ""); err == nil {
		t.Fatal("an advance was made without its change record")
	}
	if b, err := s.Retreat(ctx, ada, RetreatInput{Place: place("production"), Name: "pool"}); err != nil || b.Waiting {
		t.Fatalf("a retreat must not need the change records: %v", err)
	}
}

func TestRetreatWithoutASafeValueGoesBackToThePreviousOne(t *testing.T) {
	ctx := context.Background()
	s := newRig(t).svc
	define(t, s, appconfig.Def{Name: "level", Type: appconfig.String})
	set(s, "dev", "level", "info", ada)
	set(s, "dev", "level", "debug", ada)
	o, err := s.Retreat(ctx, ada, RetreatInput{Place: place("dev"), Name: "level"})
	if err != nil || o.Change.New != "info" {
		t.Fatalf("%+v %v", o, err)
	}
	// A value with no history and no safe value has nothing to go back to.
	define(t, s, appconfig.Def{Name: "other", Type: appconfig.String})
	if _, err := s.Retreat(ctx, ada, RetreatInput{Place: place("dev"), Name: "other"}); err == nil {
		t.Fatal("a retreat with nowhere to go")
	}
	// Revert undoes the last change, and a first value reverts to no value.
	set(s, "dev", "other", "x", ada)
	hist, _ := s.History(ctx, place("dev"), "other", 5)
	if _, err := s.Revert(ctx, ada, "shop", hist[0].ID, "mistake"); err != nil {
		t.Fatal(err)
	}
	if v, _ := s.Explain(ctx, place("dev"), "other"); v.Set {
		t.Fatalf("revert of a first value: %+v", v)
	}
}

func TestValidationAndPrecedenceAreEnforcedOnWrite(t *testing.T) {
	ctx := context.Background()
	s := newRig(t).svc
	define(t, s, appconfig.Def{Name: "region", Type: appconfig.String, Rules: appconfig.Rules{Enum: []string{"eu", "us"}}})
	if _, err := set(s, "dev", "region", "asia", ada); !errors.Is(err, engine.ErrInvalid) {
		t.Fatalf("a value outside the enum: %v", err)
	}
	if _, err := set(s, "dev", "nope", "x", ada); !errors.Is(err, engine.ErrNotFound) {
		t.Fatalf("an undefined setting: %v", err)
	}
	if _, err := s.Set(ctx, ada, SetInput{Place: place("dev"), Name: "region", Value: "eu"}); !errors.Is(err, engine.ErrInvalid) {
		t.Fatalf("a change with no reason: %v", err)
	}
	// An any-environment value, an environment layer, then a zone layer that
	// would fight it: refused.
	if _, err := s.Set(ctx, ada, SetInput{Place: app, Name: "region", Value: "us", Reason: "default"}); err != nil {
		t.Fatalf("a value for every environment is gated by the strictest environment: %v", err)
	}
}

func TestAnyEnvironmentValueIsHeldToTheStrictestEnvironment(t *testing.T) {
	ctx := context.Background()
	s := newRig(t).svc
	define(t, s, appconfig.Def{Name: "region", Type: appconfig.String})
	o, err := s.Set(ctx, ada, SetInput{Place: app, Name: "region", Value: "us", Reason: "default"})
	if err != nil || !o.Waiting {
		t.Fatalf("a value for every environment reaches production, so it waits: %+v %v", o, err)
	}
}

func TestZoneConflictIsRefusedUntilALayerSettlesIt(t *testing.T) {
	ctx := context.Background()
	s := newRig(t).svc
	define(t, s, appconfig.Def{Name: "pool", Type: appconfig.Number})
	if _, err := set(s, "dev", "pool", 40.0, ada); err != nil {
		t.Fatal(err)
	}
	zone := Place{Project: "shop", Service: "cart", Zone: "eu-west"}
	_, err := s.Set(ctx, ada, SetInput{Place: zone, Name: "pool", Value: 30.0, Reason: "eu"})
	if !errors.Is(err, engine.ErrConflict) || !strings.Contains(err.Error(), "dev") {
		t.Fatalf("an environment layer and a zone layer that disagree must be refused: %v", err)
	}
	both := Place{Project: "shop", Service: "cart", Environment: "dev", Zone: "eu-west"}
	if _, err := s.Set(ctx, ada, SetInput{Place: both, Name: "pool", Value: 35.0, Reason: "settle"}); err != nil {
		t.Fatal(err)
	}
	// With the settling layer in place the zone layer is accepted (it waits:
	// a value for every environment reaches production).
	if o, err := s.Set(ctx, ada, SetInput{Place: zone, Name: "pool", Value: 30.0, Reason: "eu"}); err != nil || !o.Waiting {
		t.Fatalf("after settling: %+v %v", o, err)
	}
	v, _ := s.Explain(ctx, both, "pool")
	if v.Value != 35.0 {
		t.Fatalf("dev/eu-west = %v", v.Value)
	}
}

func TestSecretsAreOnlyReferences(t *testing.T) {
	ctx := context.Background()
	s := newRig(t).svc
	define(t, s, appconfig.Def{Name: "db.password", Type: appconfig.Secret})
	if _, err := set(s, "dev", "db.password", "hunter2", ada); !errors.Is(err, engine.ErrInvalid) {
		t.Fatalf("a secret value was accepted: %v", err)
	}
	if _, err := set(s, "dev", "db.password", "vault://shop/db#password", ada); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Define(ctx, ada, app, appconfig.Def{Name: "live.secret", Type: appconfig.Secret, Mode: appconfig.Live}, "x"); err == nil {
		t.Fatal("a secret reference may not be live")
	}
}

func TestCompareAndImport(t *testing.T) {
	ctx := context.Background()
	s := newRig(t).svc
	items, err := s.Import(ctx, ada, ImportInput{Place: place("dev"), Format: "env", Apply: true, Reason: "move",
		Text: "LOG_LEVEL=debug\nPOOL=10\nAPI_TOKEN=abc\nTIMEOUT=5s\n"})
	if err != nil {
		t.Fatal(err)
	}
	res := map[string]string{}
	for _, i := range items {
		res[i.Name] = i.Result
	}
	if res["LOG_LEVEL"] != "set" || res["POOL"] != "set" || res["TIMEOUT"] != "set" || res["API_TOKEN"] != "skipped" {
		t.Fatalf("import: %v", res)
	}
	if _, err := set(s, "staging", "POOL", 20.0, ada); err != nil {
		t.Fatal(err)
	}
	cmp, err := s.Compare(ctx, app, "dev", "staging")
	if err != nil {
		t.Fatal(err)
	}
	kinds := map[string]string{}
	for _, c := range cmp.Changes {
		kinds[c.Name] = c.Kind
	}
	if kinds["POOL"] != "changed" || kinds["LOG_LEVEL"] != "removed" || cmp.Same != 0 {
		t.Fatalf("compare: %+v", cmp)
	}
	// A planned import changes nothing.
	plan, _ := s.Import(ctx, ada, ImportInput{Place: place("dev"), Format: "configmap", Text: "kind: ConfigMap\ndata:\n  NEW_ONE: \"1\"\n"})
	if len(plan) != 1 || plan[0].Result != "planned" {
		t.Fatalf("plan: %+v", plan)
	}
	if ds, _ := s.Settings(ctx, app); len(ds) != 3 {
		t.Fatalf("a plan defined settings: %d", len(ds))
	}
}

func TestKeysAuthenticateRotateAndStayInTheirBase(t *testing.T) {
	ctx := context.Background()
	r := newRig(t)
	s := r.svc
	full, info, err := s.NewKey(ctx, ada, place("dev"), "cart pods", "")
	if err != nil || !strings.HasPrefix(full, "lwc_") {
		t.Fatal(err)
	}
	got, err := s.Authenticate(ctx, full)
	if err != nil || got.Service != "cart" || got.Environment != "dev" {
		t.Fatalf("authenticate: %+v %v", got, err)
	}
	if _, err := s.Authenticate(ctx, full+"x"); !errors.Is(err, ErrBadKey) {
		t.Fatal("a wrong secret was accepted")
	}
	// The secret is not stored: the key listing has only a prefix.
	ks, _ := s.Keys(ctx, place("dev"))
	if len(ks) != 1 || strings.Contains(ks[0].Prefix, full[len(full)-10:]) {
		t.Fatalf("keys: %+v", ks)
	}
	// Another Base does not know the key.
	b, err := r.eng.Bases().CreateBase(ctx, store.NewBase{Handle: "bravo", Host: "bravo.example.test", Now: 1})
	if err != nil {
		t.Fatal(err)
	}
	other, _ := r.eng.Bases().ServiceScope(ctx, b.ID)
	if _, err := r.serviceIn(other).Authenticate(ctx, full); !errors.Is(err, ErrBadKey) {
		t.Fatalf("a key worked in another Base: %v", err)
	}
	// Rotation: the new key works at once and the old one for the overlap.
	nf, ninfo, err := s.RotateKey(ctx, ada, app, info.ID, time.Hour)
	if err != nil || ninfo.ID == info.ID {
		t.Fatal(err)
	}
	if _, err := s.Authenticate(ctx, full); err != nil {
		t.Fatalf("the old key must work during the overlap: %v", err)
	}
	r.now = r.now.Add(2 * time.Hour)
	if _, err := s.Authenticate(ctx, full); !errors.Is(err, ErrBadKey) {
		t.Fatal("the old key outlived its overlap")
	}
	if _, err := s.Authenticate(ctx, nf); err != nil {
		t.Fatal(err)
	}
	if err := s.RevokeKey(ctx, ada, app, ninfo.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Authenticate(ctx, nf); !errors.Is(err, ErrBadKey) {
		t.Fatal("a revoked key worked")
	}
}

func TestBasesDoNotSeeEachOthersSettings(t *testing.T) {
	ctx := context.Background()
	r := newRig(t)
	define(t, r.svc, appconfig.Def{Name: "pool", Type: appconfig.Number})
	set(r.svc, "dev", "pool", 5.0, ada)
	b, err := r.eng.Bases().CreateBase(ctx, store.NewBase{Handle: "bravo", Host: "bravo.example.test", Now: 1})
	if err != nil {
		t.Fatal(err)
	}
	sc, _ := r.eng.Bases().ServiceScope(ctx, b.ID)
	o := r.serviceIn(sc)
	if ds, _ := o.Settings(ctx, app); len(ds) != 0 {
		t.Fatalf("another Base saw settings: %+v", ds)
	}
	if h, _ := o.History(ctx, app, "", 10); len(h) != 0 {
		t.Fatalf("another Base saw history: %+v", h)
	}
	if _, err := o.Set(ctx, ada, SetInput{Place: place("dev"), Name: "pool", Value: 1.0, Reason: "x"}); !errors.Is(err, engine.ErrNotFound) {
		t.Fatalf("another Base wrote: %v", err)
	}
}

func TestLiveSettingsAreServedWithTheToggles(t *testing.T) {
	ctx := context.Background()
	s := newRig(t).svc
	define(t, s, appconfig.Def{Name: "rate", Type: appconfig.Number, Mode: appconfig.Live})
	define(t, s, appconfig.Def{Name: "static_one", Type: appconfig.String})
	set(s, "dev", "rate", 7.0, ada)
	set(s, "dev", "static_one", "x", ada)
	rs, err := s.Ruleset(ctx, "shop", "cart", "dev", "")
	if err != nil {
		t.Fatal(err)
	}
	if r := toggles.Evaluate(rs, "config.rate", nil); r.Value != 7.0 {
		t.Fatalf("live value: %+v", r)
	}
	if _, ok := rs.Toggles["config.static_one"]; ok {
		t.Fatal("a static setting was served live")
	}
	if _, ok := rs.Toggles["new-checkout"]; !ok {
		t.Fatal("the toggles are not in the ruleset")
	}
	vals, _ := s.Static(ctx, place("dev"))
	if len(vals) != 1 || vals["static_one"] != "x" {
		t.Fatalf("static values: %v", vals)
	}
}

func TestDeliveryToARunnerAndDriftDetection(t *testing.T) {
	ctx := context.Background()
	r := newRig(t)
	s := r.svc
	define(t, s, appconfig.Def{Name: "LEVEL", Type: appconfig.String})
	define(t, s, appconfig.Def{Name: "POOL", Type: appconfig.Number})
	set(s, "dev", "LEVEL", "info", ada)
	set(s, "dev", "POOL", 5.0, ada)
	spec := DeliverySpec{Runtime: RuntimeKubernetes, Kubernetes: &KubeSpec{Namespace: "cart", Reload: ReloadRestart, WorkloadName: "cart"}}
	d, err := s.Configure(ctx, ada, place("dev"), spec)
	if err != nil || d.Channel != "runner" || !d.Behind || d.Spec.Kubernetes.ConfigMap != "cart-config" {
		t.Fatalf("configure: %+v %v", d, err)
	}
	// A runner for another target is given nothing; the right one is given
	// the settings as the texts a ConfigMap holds.
	if j, _ := s.Take(ctx, []string{"prod-cluster"}); j != nil {
		t.Fatalf("a runner of another target was given %+v", j)
	}
	job, err := s.Take(ctx, []string{"dev-cluster"})
	if err != nil || job == nil || job.Texts["LEVEL"] != "info" || job.Texts["POOL"] != "5" || job.Spec.Kubernetes.Reload != ReloadRestart {
		t.Fatalf("take: %+v %v", job, err)
	}
	if again, _ := s.Take(ctx, []string{"dev-cluster"}); again != nil {
		t.Fatal("a delivery that is taken was given twice")
	}
	// A change while the runner works leaves the newer settings pending, and
	// the old report does not mark them delivered.
	set(s, "dev", "LEVEL", "debug", ada)
	rep := Report{Project: "shop", Service: "cart", Environment: "dev", Hash: job.Hash, OK: true, Observed: job.Texts, ObservedHash: appconfig.Hash(job.Texts)}
	if err := s.Finish(ctx, rep, []string{"dev-cluster"}); !errors.Is(err, engine.ErrConflict) {
		t.Fatalf("a report for settings that moved on: %v", err)
	}
	job2, _ := s.Take(ctx, []string{"dev-cluster"})
	if job2 == nil || job2.Texts["LEVEL"] != "debug" || job2.Hash == job.Hash {
		t.Fatalf("the newer settings were not offered: %+v", job2)
	}
	// Delivered, and the cluster agrees: in sync.
	if err := s.Finish(ctx, Report{Project: "shop", Service: "cart", Environment: "dev", Hash: job2.Hash, OK: true, Result: "written", Observed: job2.Texts, ObservedHash: appconfig.Hash(job2.Texts)}, []string{"dev-cluster"}); err != nil {
		t.Fatal(err)
	}
	d, _ = s.DeliveryOf(ctx, place("dev"))
	if d.State != "done" || d.Behind || d.Drifted {
		t.Fatalf("after delivery: %+v", d)
	}
	// Nothing is waiting, so a runner is asked to look, but not before the
	// place has gone unlooked-at for a while.
	if j, _ := s.Take(ctx, []string{"dev-cluster"}); j != nil && j.Observe {
		// delivered just now: observed_at is the delivery time
		t.Fatalf("looked at again at once: %+v", j)
	}
	r.now = r.now.Add(ObserveEvery + time.Minute)
	look, _ := s.Take(ctx, []string{"dev-cluster"})
	if look == nil || !look.Observe {
		t.Fatalf("no look was asked for: %+v", look)
	}
	// Someone edits the ConfigMap by hand: the runner's look shows drift,
	// and a secret-looking name is not shown.
	seen := map[string]string{"LEVEL": "trace", "POOL": "5", "API_TOKEN": "leak"}
	if err := s.Finish(ctx, Report{Project: "shop", Service: "cart", Environment: "dev", Hash: look.Hash, OK: true, Observe: true, Observed: seen, ObservedHash: appconfig.Hash(seen)}, []string{"dev-cluster"}); err != nil {
		t.Fatal(err)
	}
	d, _ = s.DeliveryOf(ctx, place("dev"))
	kinds := map[string]string{}
	for _, x := range d.Drift {
		kinds[x.Name] = x.Kind
		if x.Name == "API_TOKEN" && x.Observed != "(hidden)" {
			t.Fatalf("a secret-looking value was shown: %+v", x)
		}
	}
	if !d.Drifted || kinds["LEVEL"] != "changed" || kinds["API_TOKEN"] != "extra" || len(kinds) != 2 {
		t.Fatalf("drift: %+v", d.Drift)
	}
	// A failed delivery is shown as failed and is not "delivered".
	set(s, "dev", "POOL", 6.0, ada)
	job3, _ := s.Take(ctx, []string{"dev-cluster"})
	s.Finish(ctx, Report{Project: "shop", Service: "cart", Environment: "dev", Hash: job3.Hash, OK: false, Result: "forbidden"}, []string{"dev-cluster"})
	if d, _ := s.DeliveryOf(ctx, place("dev")); d.State != "failed" || !d.Behind || d.Result != "forbidden" {
		t.Fatalf("failed delivery: %+v", d)
	}
}

func TestMachinesAndFunctionsGetAFileAndAStepTemplate(t *testing.T) {
	ctx := context.Background()
	s := newRig(t).svc
	define(t, s, appconfig.Def{Name: "level", Type: appconfig.String})
	set(s, "dev", "level", "info", ada)
	for _, spec := range []DeliverySpec{
		{Runtime: RuntimeVM, Host: &HostSpec{Path: "/etc/cart/app.env"}},
		{Runtime: RuntimeBootc, Host: &HostSpec{Path: "/etc/cart/app.json", Format: "json"}},
		{Runtime: RuntimeServerless, Serverless: &ServerlessSpec{Provider: "aws-lambda", Function: "cart"}},
	} {
		p := place("dev")
		p.Zone = spec.Runtime
		d, err := s.Configure(ctx, ada, p, spec)
		if err != nil || d.Channel != "manual" || d.Behind {
			t.Fatalf("%s: %+v %v", spec.Runtime, d, err)
		}
		out, err := s.Render(ctx, p, "")
		if err != nil || !strings.Contains(out.Body, "info") || !strings.Contains(out.Step, "launchway config app render") {
			t.Fatalf("%s: %+v %v", spec.Runtime, out, err)
		}
		if spec.Runtime != RuntimeServerless && !strings.Contains(out.Step, "systemctl") {
			t.Fatalf("%s: a machine step reloads the service: %s", spec.Runtime, out.Step)
		}
	}
	for _, bad := range []DeliverySpec{{Runtime: "mainframe"}, {Runtime: RuntimeVM, Host: &HostSpec{Path: "relative"}}, {Runtime: RuntimeKubernetes, Kubernetes: &KubeSpec{Namespace: "x", Reload: "restart"}}} {
		if _, err := s.Configure(ctx, ada, place("dev"), bad); !errors.Is(err, engine.ErrInvalid) {
			t.Errorf("%+v: %v", bad, err)
		}
	}
	if _, err := s.Configure(ctx, ada, place("unknown"), DeliverySpec{Runtime: RuntimeVM, Host: &HostSpec{Path: "/x"}}); !errors.Is(err, engine.ErrInvalid) {
		t.Fatalf("an unknown environment: %v", err)
	}
}

func TestAReportMustComeFromTheRunnerOfTheTargetAndMatchItsHash(t *testing.T) {
	ctx := context.Background()
	s := newRig(t).svc
	define(t, s, appconfig.Def{Name: "LEVEL", Type: appconfig.String})
	set(s, "dev", "LEVEL", "info", ada)
	if _, err := s.Configure(ctx, ada, place("dev"), DeliverySpec{Runtime: RuntimeKubernetes, Kubernetes: &KubeSpec{Namespace: "cart"}}); err != nil {
		t.Fatal(err)
	}
	job, _ := s.Take(ctx, []string{"dev-cluster"})
	rep := Report{Project: "shop", Service: "cart", Environment: "dev", Hash: job.Hash, OK: true, Observed: job.Texts, ObservedHash: appconfig.Hash(job.Texts)}
	if err := s.Finish(ctx, rep, []string{"prod-cluster"}); !errors.Is(err, engine.ErrForbidden) {
		t.Fatalf("a runner of another target reported: %v", err)
	}
	bad := rep
	bad.Observed = map[string]string{"LEVEL": "forged"}
	if err := s.Finish(ctx, bad, []string{"dev-cluster"}); !errors.Is(err, engine.ErrInvalid) {
		t.Fatalf("a report whose hash does not match: %v", err)
	}
	if err := s.Finish(ctx, rep, []string{"dev-cluster"}); err != nil {
		t.Fatal(err)
	}
}

func TestChangingASafeValueIsHeldLikeAnAdvanceAndANewSafeValueIsNoRetreat(t *testing.T) {
	ctx := context.Background()
	r := newRig(t)
	s := r.svc
	define(t, s, appconfig.Def{Name: "pool", Type: appconfig.Number, Safe: 10.0})
	set(s, "production", "pool", 40.0, ada)
	o, _ := set(s, "production", "pool", 40.0, ada) // already pending? no: first was waiting
	_ = o
	hist, _ := s.History(ctx, place("production"), "pool", 5)
	if _, err := s.Approve(ctx, bob, "shop", hist[len(hist)-1].ID, ""); err != nil {
		t.Fatal(err)
	}
	// Moving the safe value, with a value in production, waits for an approval and changes nothing yet.
	w, err := s.Define(ctx, ada, app, appconfig.Def{Name: "pool", Type: appconfig.Number, Safe: 99.0}, "new safe value")
	if err != nil || !w.Waiting || w.Change == nil {
		t.Fatalf("a changed safe value was not held: %+v %v", w, err)
	}
	if d, _ := s.def(app, "pool"); d.Safe != 10.0 {
		t.Fatalf("the safe value moved before approval: %v", d.Safe)
	}
	if _, err := s.Approve(ctx, ada, "shop", w.Change.ID, ""); !errors.Is(err, engine.ErrForbidden) {
		t.Fatalf("the person who asked approved: %v", err)
	}
	r.now = r.now.Add(time.Minute)
	if _, err := s.Approve(ctx, bob, "shop", w.Change.ID, ""); err != nil {
		t.Fatal(err)
	}
	if d, _ := s.def(app, "pool"); d.Safe != 99.0 {
		t.Fatalf("the approved safe value was not kept: %v", d.Safe)
	}
	// The new safe value was set after the current value: it is not a retreat to go there.
	if _, err := s.Retreat(ctx, ada, RetreatInput{Place: place("production"), Name: "pool"}); err == nil {
		t.Fatal("a safe value declared after the current value passed for a retreat")
	}
	// A definition of a setting with no value in a protected environment, or a new one, is not held.
	define(t, s, appconfig.Def{Name: "other", Type: appconfig.String})
	if w, err := s.Define(ctx, ada, app, appconfig.Def{Name: "other", Type: appconfig.String, Description: "x"}, "ok"); err != nil || w.Waiting {
		t.Fatalf("%+v %v", w, err)
	}
}

func TestOnlyTheLatestChangeCanBeRevertedAndARetreatNeverAdvancesAgain(t *testing.T) {
	ctx := context.Background()
	s := newRig(t).svc
	define(t, s, appconfig.Def{Name: "pool", Type: appconfig.Number})
	set(s, "dev", "pool", 1.0, ada)
	set(s, "dev", "pool", 2.0, ada)
	set(s, "dev", "pool", 3.0, ada)
	h, _ := s.History(ctx, place("dev"), "pool", 10)
	if _, err := s.Revert(ctx, ada, "shop", h[1].ID, "old"); !errors.Is(err, engine.ErrConflict) {
		t.Fatalf("an older change was reverted: %v", err)
	}
	// Retreat to 2; going "back" from the retreat to 3 is an advance and is no retreat.
	if _, err := s.Retreat(ctx, ada, RetreatInput{Place: place("dev"), Name: "pool"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Set(ctx, ada, SetInput{Place: place("dev"), Name: "pool", Value: 3.0, Retreat: true, Reason: "again"}); err == nil {
		t.Fatal("going back from a retreat passed for a retreat")
	}
	h, _ = s.History(ctx, place("dev"), "pool", 10)
	if _, err := s.Revert(ctx, ada, "shop", h[0].ID, "undo"); !errors.Is(err, engine.ErrConflict) {
		t.Fatalf("a retreat was reverted: %v", err)
	}
	if _, err := s.Retreat(ctx, ada, RetreatInput{Place: place("dev"), Name: "pool"}); err == nil {
		t.Fatal("a second retreat found somewhere to go")
	}
	// A latest advance reverts; a change after it makes it no longer the latest.
	set(s, "dev", "pool", 9.0, ada)
	h, _ = s.History(ctx, place("dev"), "pool", 10)
	if _, err := s.Revert(ctx, ada, "shop", h[0].ID, "undo"); err != nil {
		t.Fatal(err)
	}
}

func TestAChangeForEveryEnvironmentNeedsEveryProtectedEnvironmentsReviewers(t *testing.T) {
	ctx := context.Background()
	r := newRig(t)
	s := New(Deps{Store: r.eng.AppConfigStore(), Scope: r.eng.ConfigScope, Now: func() time.Time { return r.now },
		Environments: func() []string { return []string{"dev", "production", "payments"} },
		Environment: func(n string) Env {
			e := Env{Known: true, Protected: n != "dev", MinApprovals: 1}
			if n == "payments" {
				e.MinApprovals = 2
				e.MayApprove = func(u string, _ []string) bool { return u == "pat" }
			}
			return e
		}})
	define(t, s, appconfig.Def{Name: "region", Type: appconfig.String})
	o, err := s.Set(ctx, ada, SetInput{Place: app, Name: "region", Value: "eu", Reason: "default"})
	if err != nil || !o.Waiting {
		t.Fatalf("%+v %v", o, err)
	}
	if _, err := s.Approve(ctx, bob, "shop", o.Change.ID, ""); !errors.Is(err, engine.ErrForbidden) {
		t.Fatalf("someone who may not approve in payments approved a change that reaches it: %v", err)
	}
	if out, err := s.Approve(ctx, Actor{User: "pat"}, "shop", o.Change.ID, ""); err != nil || !out.Waiting {
		t.Fatalf("the strictest count (2) was not asked: %+v %v", out, err)
	}
}

func TestAClientKeySeesNoSetting(t *testing.T) {
	ctx := context.Background()
	s := newRig(t).svc
	define(t, s, appconfig.Def{Name: "rate", Type: appconfig.Number, Mode: appconfig.Live})
	set(s, "dev", "rate", 5.0, ada)
	full, info, err := s.NewKey(ctx, ada, place("dev"), "web", KindClient)
	if err != nil || !strings.HasPrefix(full, "lwp_") || info.Kind != KindClient {
		t.Fatalf("%q %+v %v", full, info, err)
	}
	got, err := s.Authenticate(ctx, full)
	if err != nil || got.Kind != KindClient {
		t.Fatalf("%+v %v", got, err)
	}
	// A client key's text with the server prefix does not work, nor the other way.
	if _, err := s.Authenticate(ctx, "lwc_"+strings.TrimPrefix(full, "lwp_")); !errors.Is(err, ErrBadKey) {
		t.Fatalf("a client key passed for a server key: %v", err)
	}
	rs, _ := s.ClientRuleset(ctx, "shop", "dev")
	if _, ok := rs.Toggles["config.rate"]; ok {
		t.Fatal("a client ruleset holds a setting")
	}
	if _, _, err := s.NewKey(ctx, ada, place("dev"), "x", "mystery"); !errors.Is(err, engine.ErrInvalid) {
		t.Fatalf("%v", err)
	}
}
