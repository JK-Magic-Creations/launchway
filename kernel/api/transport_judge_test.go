package api_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

// judgeDoor is a transport door of a module that judges pushes, and a backend that asks the judge as the role does, and then records.
type judgeDoor struct {
	t         *testing.T
	judge     api.TransportJudge
	asked     []api.RefChange
	unit      *work.Unit
	plan      api.RefPlan
	judgeErr  error
	recorded  map[string]api.RefUpdate
	hadJudge  bool
	whoJudged entry.Actor
	readOnly  bool
	// none leaves the door with no judge, as a module that gave none does.
	none bool
}

// asking is the judge the module gave: it notes how it was asked and answers as the test says.
func (d *judgeDoor) asking(repository uuid.UUID) api.TransportJudge {
	return func(ctx context.Context, u *work.Unit, repo uuid.UUID, changes []api.RefChange) (api.RefPlan, error) {
		d.unit, d.asked, d.whoJudged, d.readOnly = u, changes, u.Actor(), u.ReadOnly()
		if repo != repository {
			d.t.Errorf("the judge was asked about repository %s, want %s", repo, repository)
		}
		return d.judge(ctx, u, repo, changes)
	}
}

func (d *judgeDoor) serve(w *transportWorld, operation, route string) {
	d.t.Helper()
	principal := api.Principal{ID: uuid.New(), Kind: entry.ActorPerson, Via: entry.ViaToken}
	repository := uuid.New()
	backend := transportBackendFunc(func(out http.ResponseWriter, _ *http.Request, call api.TransportCall) {
		call = call.Resolve(d.t.Context())
		d.hadJudge = call.Judge != nil
		if call.Judge != nil {
			d.plan, d.judgeErr = call.Judge(d.t.Context(), []api.RefChange{{Ref: "refs/heads/main", Old: "old", New: "new"}, {Ref: "refs/heads/dev", Old: "old", New: "new"}})
		}
		if call.Record != nil {
			updates := map[string]api.RefUpdate{"refs/heads/main": {Old: "old", New: "new"}, "refs/heads/dev": {Old: "old", New: "new"}}
			if err := call.Record(d.t.Context(), updates); err != nil {
				d.t.Errorf("the record: %v", err)
			}
		}
		out.WriteHeader(http.StatusOK)
	})
	cfg := w.config(backend)
	cfg.PushEnabled = true
	cfg.Authenticator = transportAuthnFunc(func(context.Context, string) (api.Principal, error) { return principal, nil })
	cfg.Authorizer = transportAuthzFunc(func(context.Context, api.AuthzRequest) error { return nil })
	cfg.Decide = func(ctx context.Context, _ *work.Unit, _, _ string, authorize func(context.Context, string) error) (uuid.UUID, int64, bool, error) {
		perm := "git.read"
		if operation == api.TransportReceive {
			perm = "git.push"
		}
		return repository, 7, true, authorize(ctx, perm)
	}
	cfg.Record = func(_ context.Context, _ *work.Unit, _ uuid.UUID, updates map[string]api.RefUpdate) error {
		d.recorded = updates
		return nil
	}
	cfg.Judge = d.asking(repository)
	if d.none {
		cfg.Judge = nil
	}
	handler, err := api.NewTransport(cfg)
	if err != nil {
		d.t.Fatal(err)
	}
	req := httptest.NewRequestWithContext(d.t.Context(), http.MethodPost, "/git/acme/open.git/"+route, nil)
	req.Header.Set("Authorization", "test-only-not-a-secret")
	handler.ServeHTTP(httptest.NewRecorder(), req)
	if d.hadJudge && (d.whoJudged.Ref != principal.ID || d.whoJudged.Kind != entry.ActorPerson) {
		d.t.Errorf("the judge acted as %+v, not the pusher", d.whoJudged)
	}
}

// The judge of a module is asked, for a receive, in a short read-only unit in the name of the pusher that ends before it answers, with the
// refs the push asks to move; its plan is what the backend is given; and what it said was bypassed is carried by the record of the push for
// the refs it names and no other.
func TestTheDoorAsksTheModulesJudgeInAReadOnlyUnitAndCarriesItsBypassesToTheRecord(t *testing.T) {
	w := newTransportWorld(t)
	rule := uuid.New()
	d := &judgeDoor{t: t, judge: func(context.Context, *work.Unit, uuid.UUID, []api.RefChange) (api.RefPlan, error) {
		return api.RefPlan{DenyNonFastForward: true, Bypassed: map[string][]api.RefBypass{"refs/heads/main": {{Rule: rule, Kind: "force", Pattern: "refs/heads/main", Reason: "the release manager"}}}}, nil
	}}
	d.serve(w, api.TransportReceive, "git-receive-pack")
	if !d.hadJudge || len(d.asked) != 2 || d.asked[0].Ref != "refs/heads/main" || !d.readOnly {
		t.Fatalf("the judge was not asked as the door says: had=%v asked=%+v readOnly=%v", d.hadJudge, d.asked, d.readOnly)
	}
	if !errors.Is(d.unit.Err(), work.ErrUnitEnded) {
		t.Error("the judge's unit was still open after it answered")
	}
	if d.judgeErr != nil || !d.plan.DenyNonFastForward {
		t.Errorf("the plan the backend got: %+v %v", d.plan, d.judgeErr)
	}
	main, dev := d.recorded["refs/heads/main"], d.recorded["refs/heads/dev"]
	if len(main.Bypassed) != 1 || main.Bypassed[0].Rule != rule || main.Bypassed[0].Reason != "the release manager" || len(dev.Bypassed) != 0 {
		t.Errorf("the bypasses the record carries: main %+v, dev %+v", main.Bypassed, dev.Bypassed)
	}
}

// A refusal of the judge reaches the backend as the same refusal in the same words; a failure of any other kind reaches it as it is, for the
// backend to refuse the push without a reason; and neither leaves a plan or a bypass behind.
func TestTheDoorGivesTheJudgesRefusalAndFailureToTheBackendAsTheyAre(t *testing.T) {
	for name, c := range map[string]struct {
		err     error
		refused bool
	}{
		"a refusal": {&api.RefusedPush{Message: "the rule forbids it"}, true},
		"a failure": {errors.New("the rules are unreadable"), false},
	} {
		t.Run(name, func(t *testing.T) {
			d := &judgeDoor{t: t, judge: func(context.Context, *work.Unit, uuid.UUID, []api.RefChange) (api.RefPlan, error) {
				return api.RefPlan{DenyNonFastForward: true, Bypassed: map[string][]api.RefBypass{"refs/heads/main": {{Reason: "x"}}}}, c.err
			}}
			d.serve(newTransportWorld(t), api.TransportReceive, "git-receive-pack")
			var refused *api.RefusedPush
			if d.judgeErr == nil || errors.As(d.judgeErr, &refused) != c.refused || (c.refused && refused.Message != "the rule forbids it") {
				t.Errorf("the backend was given %v", d.judgeErr)
			}
			if d.plan.DenyNonFastForward || len(d.recorded["refs/heads/main"].Bypassed) != 0 {
				t.Errorf("a plan or a bypass was kept: %+v %+v", d.plan, d.recorded)
			}
		})
	}
}

// A fetch is never judged, and a door whose module gave no judge gives none.
func TestTheDoorGivesNoJudgeForAFetchOrForAModuleWithNone(t *testing.T) {
	w := newTransportWorld(t)
	d := &judgeDoor{t: t, judge: func(context.Context, *work.Unit, uuid.UUID, []api.RefChange) (api.RefPlan, error) {
		t.Error("the judge was asked for a fetch")
		return api.RefPlan{}, nil
	}}
	d.serve(w, api.TransportFetch, "git-upload-pack")
	if d.hadJudge {
		t.Error("a fetch was given a judge")
	}
	none := &judgeDoor{t: t, none: true}
	none.serve(newTransportWorld(t), api.TransportReceive, "git-receive-pack")
	if none.hadJudge {
		t.Error("a door whose module gave no judge gave one")
	}
}
