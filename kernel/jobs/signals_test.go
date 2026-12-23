package jobs_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/actortest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/crypttest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/moduletest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/recordtest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/worktest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs"
	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs/operate"
	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

// signalWorld is two modules: "sender" declares a signal and "recv" subscribes to it with a job.
type signalWorld struct {
	kit   *module.Kit
	got   chan module.SignalBody
	orgs  chan string
	a, b  tenancy.Scope
	units worktest.Units
	queue *jobs.Queue
	op    *operate.Queue
}

func signalModules(w *signalWorld) []module.Module {
	sender := plain{man: module.Manifest{Name: "sender", Explain: "Sends.", Signals: []module.SignalKind{{Kind: "sender.happened", Explain: "Something happened."}}}}
	sender.start = func(_ context.Context, kit *module.Kit) error { w.kit = kit; return nil }
	recv := plain{man: module.Manifest{Name: "recv", Explain: "Receives.", Needs: []string{"sender"},
		Jobs:          []module.JobKind{{Kind: "recv.on-happened", Explain: "Handles it."}},
		Subscriptions: []module.Subscription{{Signal: "sender.happened", Job: "recv.on-happened"}}}}
	recv.start = func(_ context.Context, kit *module.Kit) error {
		return kit.Job("recv.on-happened", func(_ context.Context, u *work.Unit, raw []byte) error {
			var body module.SignalBody
			if err := json.Unmarshal(raw, &body); err != nil {
				return err
			}
			w.got <- body
			w.orgs <- u.Organization().String()
			return nil
		}, jobs.KindOptions{})
	}
	return []module.Module{sender, recv}
}

func newSignalWorld(t *testing.T) *signalWorld {
	t.Helper()
	keys := crypttest.New(t)
	cell, _ := wall.NewCellWith(t, wall.Pool{Participants: []tenancy.Participant{keys.Participant()}})
	w := &signalWorld{got: make(chan module.SignalBody, 8), orgs: make(chan string, 8)}
	w.a, w.b = wall.NewOrganization(t, cell, "sig-a"), wall.NewOrganization(t, cell, "sig-b")
	crypttest.Provision(t, keys, w.a)
	crypttest.Provision(t, keys, w.b)
	set, err := module.Load(signalModules(w)...)
	if err != nil {
		t.Fatal(err)
	}
	late := &jobs.Late{}
	reg := operate.NewRegistry()
	d := moduletest.Deps()
	d.Jobs, d.Queue = jobs.RegistryOf(reg), late.Units()
	if _, err = set.Start(t.Context(), d); err != nil {
		t.Fatal(err)
	}
	op, err := operate.NewQueue(operate.Config{Cell: cell, Registry: reg, Crypt: keys, Recorder: recordtest.Memory(), Units: wall.Checker(t, cell),
		Clock: clock.NewFake(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)), Poll: 5 * time.Millisecond, Tick: 5 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	w.op, w.queue = op, jobs.QueueOf(op)
	if err = late.Set(w.queue); err != nil {
		t.Fatal(err)
	}
	w.units = worktest.Units{Module: "sender", Recorder: recordtest.Memory(), Checker: wall.Checker(t, cell)}
	return w
}

func (w *signalWorld) pending(t *testing.T, scope tenancy.Scope) int {
	return pendingJobs(t, w.queue, scope)
}

func (w *signalWorld) send(t *testing.T, scope tenancy.Scope, id uuid.UUID, payload any) error {
	t.Helper()
	return w.units.Do(t.Context(), scope, false, func(ctx context.Context, u *work.Unit) error {
		return w.kit.Signals().Send(ctx, u, "sender.happened", id, payload)
	})
}

// A signal queues the subscriber's job in the sender's unit, for the unit's Organization only, and the handler runs with the id
// and the payload.
func TestASignalRunsTheSubscribersJobInTheSendersOrganization(t *testing.T) {
	w := newSignalWorld(t)
	id := uuid.New()
	if err := w.send(t, w.a, id, map[string]string{"ref": "main"}); err != nil {
		t.Fatal(err)
	}
	if a, b := w.pending(t, w.a), w.pending(t, w.b); a != 1 || b != 0 {
		t.Fatalf("pending in the sender's Organization %d (want 1), in the other %d (want 0)", a, b)
	}
	runner, err := w.op.Start(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	body := <-w.got
	if org := <-w.orgs; org != w.a.Organization().ID().String() {
		t.Errorf("the handler ran for %s", org)
	}
	if err = runner.Stop(t.Context()); err != nil {
		t.Fatal(err)
	}
	if body.ID != id || body.Signal != "sender.happened" || body.Version != 1 || !strings.Contains(string(body.Payload), `"ref":"main"`) {
		t.Errorf("the body: %+v %s", body, body.Payload)
	}
}

// The job goes with the unit: a unit that fails after it sent leaves nothing queued.
func TestASignalIsRolledBackWithItsUnit(t *testing.T) {
	w := newSignalWorld(t)
	err := w.units.Do(t.Context(), w.a, false, func(ctx context.Context, u *work.Unit) error {
		if err := w.kit.Signals().Send(ctx, u, "sender.happened", uuid.New(), "x"); err != nil {
			return err
		}
		return errRollBack
	})
	if !errors.Is(err, errRollBack) || w.pending(t, w.a) != 0 {
		t.Errorf("the unit %v, pending %d", err, w.pending(t, w.a))
	}
}

// The one signal sent twice while its job waits is queued once: delivery is at least once, and a retry of the sender adds none.
func TestTheSameSignalSentTwiceIsQueuedOnce(t *testing.T) {
	w := newSignalWorld(t)
	id := uuid.New()
	for range 2 {
		if err := w.send(t, w.a, id, "x"); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.send(t, w.a, uuid.New(), "x"); err != nil {
		t.Fatal(err)
	}
	if n := w.pending(t, w.a); n != 2 {
		t.Errorf("%d jobs for two signals", n)
	}
}

// A module sends only the signals it declared, from its own unit, with an id and a payload under the limit.
func TestASignalIsSentOnlyAsDeclared(t *testing.T) {
	w := newSignalWorld(t)
	other := worktest.Units{Module: "recv", Recorder: recordtest.Memory(), Checker: w.units.Checker}
	err := w.units.Do(t.Context(), w.a, false, func(ctx context.Context, u *work.Unit) error {
		s := w.kit.Signals()
		for name, got := range map[string]error{
			"undeclared": s.Send(ctx, u, "sender.ghost", uuid.New(), "x"),
			"no id":      s.Send(ctx, u, "sender.happened", uuid.Nil, "x"),
			"too large":  s.Send(ctx, u, "sender.happened", uuid.New(), strings.Repeat("x", module.MaxSignalPayload)),
		} {
			if !errors.Is(got, module.ErrSignal) {
				t.Errorf("%s: %v", name, got)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	err = other.Do(t.Context(), w.a, false, func(ctx context.Context, u *work.Unit) error {
		if sendErr := w.kit.Signals().Send(ctx, u, "sender.happened", uuid.New(), "x"); !errors.Is(sendErr, module.ErrSignal) {
			t.Errorf("another module's unit: %v", sendErr)
		}
		return nil
	})
	if err != nil || w.pending(t, w.a) != 0 {
		t.Errorf("err %v, pending %d", err, w.pending(t, w.a))
	}
}

// The set is refused when a subscription names no signal, or the subscriber does not need the sender.
func TestASubscriptionMustNameADeclaredSignalOfAModuleItNeeds(t *testing.T) {
	w := &signalWorld{}
	mods := signalModules(w)
	bad := func(edit func(m *module.Manifest)) error {
		list := []module.Module{mods[0], mods[1]}
		man := mods[1].Manifest()
		man.Subscriptions = slices.Clone(man.Subscriptions)
		edit(&man)
		original, ok := mods[1].(plain)
		if !ok {
			t.Fatal("the subscriber is not the plain module")
		}
		list[1] = plain{man: man, start: original.start}
		_, err := module.Load(list...)
		return err
	}
	if err := bad(func(m *module.Manifest) { m.Subscriptions[0].Signal = "sender.ghost" }); !errors.Is(err, module.ErrManifest) {
		t.Errorf("an undeclared signal: %v", err)
	}
	if err := bad(func(m *module.Manifest) { m.Needs = nil }); !errors.Is(err, module.ErrManifest) {
		t.Errorf("a sender that is not needed: %v", err)
	}
	if err := bad(func(m *module.Manifest) { m.Subscriptions[0].Job = "recv.nothing" }); !errors.Is(err, module.ErrManifest) {
		t.Errorf("a job that is not declared: %v", err)
	}
}

// A module asks whether the actor of its unit holds a permission in the unit's Organization: yes when the authorizer allows it, no when it
// refuses, and an error when the authorizer fails; the question carries the principal and the Organization of the unit.
func TestAModuleAsksWhetherTheActorOfItsUnitHoldsAPermission(t *testing.T) {
	w := newSignalWorld(t)
	var asked []api.AuthzRequest
	answer := error(nil)
	late := &module.LateAuthorizer{}
	if err := late.Set(authzAnswering{answer: &answer, asked: &asked}); err != nil {
		t.Fatal(err)
	}
	kit := askingKit(t, late, w.a)
	person := uuid.New()
	ask := func(permission string) (bool, error) {
		var held bool
		err := w.units.Do(actortest.User(t.Context(), person, uuid.New()), w.a, true, func(ctx context.Context, u *work.Unit) (e error) {
			held, e = kit.Authorize(ctx, u, permission)
			return e
		})
		return held, err
	}
	if held, err := ask("things.read"); err != nil || !held {
		t.Errorf("a permission that is held: %v %v", held, err)
	}
	answer = api.ErrDenied
	if held, err := ask("things.write"); err != nil || held {
		t.Errorf("a permission that is refused: %v %v", held, err)
	}
	answer = errors.New("the authorizer is down")
	if _, err := ask("things.read"); err == nil {
		t.Error("an authorizer that fails answered")
	}
	if len(asked) != 3 || asked[0].Principal.ID != person || asked[0].Organization.ID() != w.a.Organization().ID() || asked[0].Permission != "things.read" {
		t.Errorf("what was asked: %+v", asked)
	}
	// The principal is bound to the Organization of the unit, as the door binds the caller of a request: an authorizer that decides for a
	// member of one Organization refuses one that is not bound to it.
	if asked[0].Principal.Organization != w.a.Organization().ID().String() {
		t.Errorf("the principal is bound to %q, want the Organization of the unit", asked[0].Principal.Organization)
	}
}

// A caller of the tools endpoint is asked about as the holder of the token, and marked, so that the rule for agents still sees it.
func TestAModulesQuestionForACallerOfTheToolsEndpointIsTheTokensAndMarked(t *testing.T) {
	w := newSignalWorld(t)
	var asked []api.AuthzRequest
	answer := error(nil)
	kit := askingKit(t, authzAnswering{answer: &answer, asked: &asked}, w.a)
	who := entry.Actor{Kind: entry.ActorPerson, Ref: uuid.New(), Via: entry.ViaMCP, TokenRef: uuid.New()}
	if held, err := kit.AuthorizeFor(t.Context(), who, w.a.Organization().Slug(), "things.write"); err != nil || !held || len(asked) != 1 {
		t.Fatalf("%v %v, asked %d times", held, err, len(asked))
	}
	if got := asked[0]; !got.MCP || got.Principal.Via != entry.ViaToken || got.Principal.TokenRef != who.TokenRef || got.Principal.ID != who.Ref {
		t.Errorf("asked %+v", got)
	}
	asked[0].Safety = "decision"
	if err := api.RefuseAgentDecisions(authzAnswering{answer: &answer, asked: &asked}).AuthorizeIn(t.Context(), nil, asked[0]); !errors.Is(err, api.ErrDenied) {
		t.Errorf("the rule for agents on a decision: %v", err)
	}
}

// The same question is asked for the actor and the Organization a unit had, once it is over: the authorizer is asked the same, and what cannot be
// asked of a unit cannot be asked so.
func TestAModuleAsksForTheActorOfAUnitThatIsOver(t *testing.T) {
	w := newSignalWorld(t)
	var asked []api.AuthzRequest
	var inside []uuid.UUID
	answer := error(nil)
	kit := askingKit(t, authzAnswering{answer: &answer, asked: &asked, inside: &inside}, w.a)
	var who entry.Actor
	var org string
	if err := w.units.Do(actortest.User(t.Context(), uuid.New(), uuid.New()), w.a, true, func(ctx context.Context, u *work.Unit) error {
		who, org = u.Actor(), u.Slug()
		if _, err := kit.Authorize(ctx, u, "things.write"); err != nil {
			return err
		}
		// Inside the unit it is refused whatever the authorizer would say, so that a module that asks so fails at its first call.
		if held, err := kit.AuthorizeFor(ctx, who, org, "things.write"); held || !errors.Is(err, module.ErrAuthorize) {
			t.Errorf("asked for values inside a unit: %v %v", held, err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if held, err := kit.AuthorizeFor(t.Context(), who, org, "things.write"); err != nil || !held {
		t.Errorf("a permission that is held: %v %v", held, err)
	}
	if len(asked) != 2 {
		t.Fatalf("%d questions, want 2", len(asked))
	}
	if len(inside) != 1 || inside[0] != w.a.Organization().ID() {
		t.Errorf("asked inside a unit of %v, want once, for the first question", inside)
	}
	wantTheSameQuestion(t, asked[0], asked[1])
	answer = api.ErrDenied
	if held, err := kit.AuthorizeFor(t.Context(), who, org, "things.write"); err != nil || held {
		t.Errorf("a permission that is refused: %v %v", held, err)
	}
	if held, err := kit.AuthorizeFor(t.Context(), entry.Actor{Kind: entry.ActorSystem}, org, "things.write"); held || !errors.Is(err, module.ErrAuthorize) {
		t.Errorf("the system: %v %v", held, err)
	}
}

// wantTheSameQuestion fails the test unless the values a unit had were asked about as the unit was.
func wantTheSameQuestion(t *testing.T, of, by api.AuthzRequest) {
	t.Helper()
	if by.Principal.ID != of.Principal.ID || by.Principal.Kind != of.Principal.Kind || by.Principal.Organization != of.Principal.Organization || by.Organization.ID() != of.Organization.ID() || by.Permission != of.Permission {
		t.Errorf("the unit asked %+v and the values %+v", of, by)
	}
}

// Through the authorizer the modules are given and the rule for agents, a question inside a unit stays one: it reaches the Authorizer as
// AuthorizeIn, never as Authorize, which would take a second connection.
func TestAQuestionInsideAUnitIsNeverAskedOutsideOne(t *testing.T) {
	w := newSignalWorld(t)
	late := &module.LateAuthorizer{}
	if err := late.Set(api.RefuseAgentDecisions(onlyInside{t})); err != nil {
		t.Fatal(err)
	}
	kit := askingKit(t, late, w.a)
	if err := w.units.Do(actortest.User(t.Context(), uuid.New(), uuid.New()), w.a, true, func(ctx context.Context, u *work.Unit) error {
		if held, err := kit.Authorize(ctx, u, "things.read"); err != nil || !held {
			t.Errorf("a permission that is held: %v %v", held, err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

// onlyInside is an Authorizer that says yes inside a unit and fails the test when it is asked outside one.
type onlyInside struct{ t *testing.T }

func (o onlyInside) Authorize(context.Context, api.AuthzRequest) error {
	o.t.Error("asked outside the unit")
	return nil
}

func (onlyInside) AuthorizeIn(_ context.Context, u *work.Unit, _ api.AuthzRequest) error {
	return u.Err()
}

type authzAnswering struct {
	answer *error
	asked  *[]api.AuthzRequest
	// inside, when set, is told the Organization of the unit of each question asked inside one.
	inside *[]uuid.UUID
}

func (a authzAnswering) Authorize(_ context.Context, req api.AuthzRequest) error {
	*a.asked = append(*a.asked, req)
	return *a.answer
}

func (a authzAnswering) AuthorizeIn(ctx context.Context, u *work.Unit, req api.AuthzRequest) error {
	if a.inside != nil {
		*a.inside = append(*a.inside, u.Organization())
	}
	return a.Authorize(ctx, req)
}

// askerContract declares the permission of the module asker whose use is a decision.
const askerContract = `x-launchway-permissions:
  asker.decide:
    description: Decides what a test decides.
    held: organization
    roles: [owner]
  asker.read:
    description: Reads what a test reads.
    held: organization
    roles: [owner]
paths: {}
`

// A permission that is a decision is asked for as one, inside a unit and after it: a caller driven by an agent is told no though the role holds
// it, and is told yes of any other permission. A person with the same token is told yes of both.
func TestAModulesQuestionOfADecisionIsNoForAnAgent(t *testing.T) {
	w := newSignalWorld(t)
	answer, asked := error(nil), []api.AuthzRequest{}
	kit := askingKit(t, api.RefuseAgentDecisions(authzAnswering{answer: &answer, asked: &asked}), w.a)
	for name, c := range map[string]struct {
		kind    entry.ActorKind
		via     string
		decides bool
	}{"a person's token": {entry.ActorPerson, entry.ViaToken, true}, "a person's token through the tools": {entry.ActorPerson, entry.ViaMCP, false}, "an agent's token": {entry.ActorAgent, entry.ViaToken, false}} {
		who := entry.Actor{Kind: c.kind, Ref: uuid.New(), Via: c.via, TokenRef: uuid.New()}
		for permission, want := range map[string]bool{"asker.decide": c.decides, "asker.read": true} {
			after, err := kit.AuthorizeFor(t.Context(), who, w.a.Organization().Slug(), permission)
			if err != nil || after != want {
				t.Errorf("%s, %s after a unit: %v %v, want %v", name, permission, after, err, want)
			}
			if err = w.units.Do(actortest.As(t.Context(), who, uuid.New()), w.a, true, func(ctx context.Context, u *work.Unit) error {
				inside, ierr := kit.Authorize(ctx, u, permission)
				if inside != want {
					t.Errorf("%s, %s inside a unit: %v, want %v", name, permission, inside, want)
				}
				return ierr
			}); err != nil {
				t.Fatal(err)
			}
		}
	}
}

// askingKit starts a module of its own that has the authorizer given and returns its kit.
func askingKit(t *testing.T, authz api.UnitAuthorizer, scope tenancy.Scope) *module.Kit {
	t.Helper()
	var kit *module.Kit
	asker := plain{man: module.Manifest{Name: "asker", Explain: "Asks.", Contract: []byte(askerContract), Decisions: []string{"asker.decide"}, Asks: []string{"asker.decide", "asker.read", "things.read", "things.write"}}, start: func(_ context.Context, k *module.Kit) error { kit = k; return nil }}
	set, err := module.Load(asker)
	if err != nil {
		t.Fatal(err)
	}
	d := moduletest.Deps()
	d.Authorizer, d.Organizations = authz, onlyOrganization{scope}
	if _, err = set.Start(t.Context(), d); err != nil {
		t.Fatal(err)
	}
	return kit
}

// onlyOrganization is the finder of Organizations of a test with one: it knows the one, whatever slug it is asked for.
type onlyOrganization struct{ scope tenancy.Scope }

func (o onlyOrganization) Organization(context.Context, string) (tenancy.Organization, error) {
	return o.scope.Organization(), nil
}

func (o onlyOrganization) Scope(tenancy.Organization) tenancy.Scope { return o.scope }
