package pipelines_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/actortest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines"
)

// twoSecretSteps is a pipeline whose two steps, one after the other, name the same secret.
const twoSecretSteps = "defaults: {image: 'registry.example/tool:1'}\non: {push: {branches: ['*']}}\nsteps:\n  build: {run: make, secrets: {TOKEN: {store: vault, key: k}}}\n  deploy: {run: make, needs: build, secrets: {TOKEN: {store: vault, key: k}}}\n"

// startedByPush is the Flight a push to main starts of the pipeline p, its definition read.
func (w *flightWorld) startedByPush(t *testing.T, raw []byte, source string) pipelines.Flight {
	t.Helper()
	if err := w.onPush(t, raw); err != nil {
		t.Fatal(err)
	}
	item, fence := w.fix.ClaimQueued(t, w.station)
	w.reportPushed(t, item, fence, source)
	return w.flightsOf(t, "p")[0]
}

// isGiven takes the next step and says that it is given the secret, or why not; the step ends well.
func (w *flightWorld) isGiven(t *testing.T, what string, given bool) {
	t.Helper()
	h := w.take(t)
	switch {
	case given && (len(h.work.Secrets) != 1 || h.work.SecretsWithheld != ""):
		t.Errorf("%s: withheld for %q", what, h.work.SecretsWithheld)
	case !given && (len(h.work.Secrets) != 0 || h.work.SecretsWithheld != pipelines.WithheldLateGrant || len(h.work.Withheld) != 1 || !strings.Contains(h.work.GrantHint, "signed in")):
		t.Errorf("%s: secrets %v, withheld %v for %q, %q", what, h.work.Secrets, h.work.Withheld, h.work.SecretsWithheld, h.work.GrantHint)
	}
	w.mustEnd(t, h, okResult(h))
}

// rerunAs repeats a Flight as someone who came in some way.
func (w *flightWorld) rerunAs(t *testing.T, id uuid.UUID, kind entry.ActorKind, via string) (f pipelines.Flight) {
	t.Helper()
	who := entry.Actor{Kind: kind, Ref: uuid.New(), Via: via}
	if via != entry.ViaSession {
		who.TokenRef = uuid.New()
	}
	if err := w.units.Do(actortest.As(t.Context(), who, uuid.New()), w.a, false, func(ctx context.Context, u *work.Unit) (err error) {
		f, err = w.flights.Rerun(ctx, u, id, pipelines.RerunSelection{})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return f
}

// What was asked for before a person granted a secret is not given it: not a step of an open Flight that starts later, and not a repeat, however
// many repeats are between, unless a person who is signed in starts that repeat. A new Flight is given it.
func TestAGrantReachesOnlyWhatIsAskedForAfterIt(t *testing.T) {
	w := newFlightWorld(t)
	repo := w.repository("repo")
	w.linked(t, "p", repo)
	first := w.startedByPush(t, push(t, uuid.New(), repo, "refs/heads/main", pushA, pushB, nil, false), twoSecretSteps)
	h := w.take(t)
	if h.work.SecretsWithheld != pipelines.WithheldNoGrant {
		t.Fatalf("before the grant: %q", h.work.SecretsWithheld)
	}
	w.mustEnd(t, h, okResult(h))
	w.mustGrant(t, "vault", "k", pipelines.GrantToRepository, repo)
	w.isGiven(t, "a step of an open Flight that starts after the grant", false)

	both := func(what string, given bool) {
		t.Helper()
		w.isGiven(t, what, given)
		w.isGiven(t, what+", its second step", given)
	}
	for _, by := range []struct {
		kind entry.ActorKind
		via  string
	}{{entry.ActorPerson, entry.ViaMCP}, {entry.ActorPerson, entry.ViaToken}, {entry.ActorService, entry.ViaToken}, {entry.ActorAgent, entry.ViaToken}} {
		again := w.rerunAs(t, first.ID, by.kind, by.via)
		both("a repeat by "+string(by.kind)+" with "+by.via, false)
		w.rerunAs(t, again.ID, by.kind, by.via)
		both("a repeat of that repeat", false)
	}
	inPerson := w.rerunAs(t, first.ID, entry.ActorPerson, entry.ViaSession)
	both("a repeat by a person who is signed in", true)
	w.rerunAs(t, inPerson.ID, entry.ActorPerson, entry.ViaMCP)
	both("a repeat of that one by an agent", false)
	w.startedByPush(t, push(t, uuid.New(), repo, "refs/heads/main", pushA, pushB, nil, false), twoSecretSteps)
	both("a new Flight", true)
}

// A push that waited for its start counts from when it was recorded, not from when its Flight was made.
func TestAPushFromBeforeAGrantIsNotGivenItHoweverLateItStarts(t *testing.T) {
	w := newFlightWorld(t)
	repo := w.repository("repo")
	w.linked(t, "p", repo)
	g := w.mustGrant(t, "vault", "k", pipelines.GrantToRepository, repo)
	for at, given := range map[time.Time]bool{g.CreatedAt.Add(-time.Second): false, g.CreatedAt: false, g.CreatedAt.Add(time.Microsecond): true} {
		w.startedByPush(t, recordedAt(t, push(t, uuid.New(), repo, "refs/heads/main", pushA, pushB, nil, false), at), twoSecretSteps)
		w.isGiven(t, "a push recorded "+at.Sub(g.CreatedAt).String()+" after the grant", given)
		w.isGiven(t, "its second step", given)
	}
}

// recordedAt is the payload of a push with the time it was recorded.
func recordedAt(t *testing.T, raw []byte, at time.Time) []byte {
	t.Helper()
	var body module.SignalBody
	inner := map[string]any{}
	if err := json.Unmarshal(raw, &body); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(body.Payload, &inner); err != nil {
		t.Fatal(err)
	}
	inner["recorded_at"] = at
	var err error
	if body.Payload, err = json.Marshal(inner); err != nil {
		t.Fatal(err)
	}
	if raw, err = json.Marshal(body); err != nil {
		t.Fatal(err)
	}
	return raw
}
