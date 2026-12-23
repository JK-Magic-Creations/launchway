package pipelines_test

import (
	"context"
	"encoding/json"
	"maps"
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

// isGiven takes the next step and says that it is given the secret, or withheld because the grant came later; the step ends well.
func (w *flightWorld) isGiven(t *testing.T, what string, given bool) {
	t.Helper()
	w.isGivenOr(t, what, given, pipelines.WithheldLateGrant)
}

// isGivenOr is isGiven with the reason it is withheld for.
func (w *flightWorld) isGivenOr(t *testing.T, what string, given bool, why string) {
	t.Helper()
	h := w.take(t)
	switch {
	case given && (len(h.work.Secrets) != 1 || h.work.SecretsWithheld != ""):
		t.Errorf("%s: withheld for %q", what, h.work.SecretsWithheld)
	case !given && (len(h.work.Secrets) != 0 || h.work.SecretsWithheld != why || len(h.work.Withheld) != 1 || !strings.Contains(h.work.GrantHint, "signed in")):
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

const oneSecretStep = "defaults: {image: 'registry.example/tool:1'}\non: {push: {branches: ['*']}}\nsteps:\n  build: {run: make, secrets: {TOKEN: {store: vault, key: k}}}\n"

// lateRefs is a pipeline whose secret was granted before anything ran, and a Flight of the branch release-1, which may not use it.
func lateRefs(t *testing.T) (w *flightWorld, p pipelines.Pipeline, repo uuid.UUID, first pipelines.Flight) {
	t.Helper()
	w = newFlightWorld(t)
	repo = w.repository("repo")
	p = w.linked(t, "p", repo)
	w.mustGrant(t, "vault", "k", pipelines.GrantToPipeline, p.ID)
	first = w.startedByPush(t, push(t, uuid.New(), repo, "refs/heads/release-1", pushA, pushB, nil, false), oneSecretStep)
	if h := w.take(t); h.work.SecretsWithheld != pipelines.WithheldRef {
		t.Fatalf("before the ref is allowed: %q", h.work.SecretsWithheld)
	} else {
		w.mustEnd(t, h, okResult(h))
	}
	return w, p, repo, first
}

// onlyInPerson says that a repeat of a Flight by an agent and by a token is withheld, that one of a person who is signed in is given the
// secret, and so is a new Flight, which it returns.
func (w *flightWorld) onlyInPerson(t *testing.T, repo uuid.UUID, first pipelines.Flight) pipelines.Flight {
	t.Helper()
	for _, via := range []string{entry.ViaMCP, entry.ViaToken} {
		w.rerunAs(t, first.ID, entry.ActorPerson, via)
		w.isGivenOr(t, "a repeat by "+via, false, pipelines.WithheldLateRef)
	}
	w.rerunAs(t, first.ID, entry.ActorPerson, entry.ViaSession)
	w.isGiven(t, "a repeat by a person who is signed in", true)
	next := w.startedByPush(t, push(t, uuid.New(), repo, "refs/heads/release-1", pushA, pushB, nil, false), oneSecretStep)
	w.isGiven(t, "a new Flight", true)
	return next
}

// A ref that a person allows for the secrets is allowed for what is asked for after that. A pattern that stays keeps its time when others come,
// and one that is taken off and named again does not.
func TestARefIsAllowedForWhatIsAskedForAfterIt(t *testing.T) {
	w, p, repo, first := lateRefs(t)
	p = w.change(t, p, pipelines.Change{SecretRefs: &[]string{"refs/heads/release-*"}, Proof: proved})
	next := w.onlyInPerson(t, repo, first)
	p = w.change(t, p, pipelines.Change{SecretRefs: &[]string{"refs/tags/v*", "refs/heads/release-*"}, Proof: proved})
	w.rerunAs(t, next.ID, entry.ActorPerson, entry.ViaMCP)
	w.isGiven(t, "a repeat after another pattern was named beside it", true)
	p = w.change(t, p, pipelines.Change{SecretRefs: &[]string{}, Proof: proved})
	w.change(t, p, pipelines.Change{SecretRefs: &[]string{"refs/heads/release-*"}, Proof: proved})
	w.rerunAs(t, next.ID, entry.ActorPerson, entry.ViaMCP)
	w.isGivenOr(t, "a repeat after the pattern was taken off and named again", false, pipelines.WithheldLateRef)
}

// An old pattern that does not cover a ref makes no newer one older for it: whether a permission was there when the run was asked for is judged
// by the same star as whether there is a permission at all, which never crosses a slash.
func TestAnOldPatternThatDoesNotCoverARefDoesNotDateANewOneThatDoes(t *testing.T) {
	w := newFlightWorld(t)
	repo := w.repository("repo")
	p := w.linked(t, "p", repo)
	w.mustGrant(t, "vault", "k", pipelines.GrantToPipeline, p.ID)
	p = w.change(t, p, pipelines.Change{SecretRefs: &[]string{"refs/heads/**"}, Proof: proved})
	source := strings.Replace(oneSecretStep, "branches: ['*']", "branches: ['**']", 1) // on.push has its own patterns
	first := w.startedByPush(t, push(t, uuid.New(), repo, "refs/heads/release/1", pushA, pushB, nil, false), source)
	h := w.take(t)
	if h.work.SecretsWithheld != pipelines.WithheldRef {
		t.Fatalf("before a pattern covers the ref: %q", h.work.SecretsWithheld)
	}
	w.mustEnd(t, h, okResult(h))
	w.change(t, p, pipelines.Change{SecretRefs: &[]string{"refs/heads/**", "refs/heads/release/*"}, Proof: proved})
	w.rerunAs(t, first.ID, entry.ActorPerson, entry.ViaMCP)
	w.isGivenOr(t, "a repeat asked for after the covering pattern", false, pipelines.WithheldLateRef)
}

// A server of the build before takes a pattern off and leaves its time behind. Named again, the pattern is allowed from then on and not from
// before; one that stays keeps its time, or none.
func TestATimeLeftBehindForARefIsNotBelieved(t *testing.T) {
	old, now := time.Date(2027, 1, 2, 3, 4, 5, 6000, time.UTC), time.Date(2027, 2, 2, 3, 4, 5, 7000, time.UTC)
	stored, err := json.Marshal(map[string]time.Time{"refs/tags/left": old, "refs/tags/stays": old})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := pipelines.TimesOfRefs([]string{"refs/tags/stays", "refs/tags/untimed"}, stored,
		[]string{"refs/tags/left", "refs/tags/stays", "refs/tags/untimed", "refs/tags/new"}, now)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]time.Time{}
	if err = json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if want := map[string]time.Time{"refs/tags/left": now, "refs/tags/stays": old, "refs/tags/new": now}; !maps.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

// The same for a branch that is made the default one.
func TestAnotherDefaultBranchIsAllowedForWhatIsAskedForAfterIt(t *testing.T) {
	w, _, repo, first := lateRefs(t)
	w.repos.branch, w.repos.set = map[uuid.UUID]string{repo: "release-1"}, w.now(t)
	w.onlyInPerson(t, repo, first)
}

// The same for a pipeline that reads from elsewhere: what it ran before was another file.
func TestAnotherFileOfAPipelineIsAllowedForWhatIsAskedForAfterIt(t *testing.T) {
	w := newFlightWorld(t)
	repo := w.repository("repo")
	p := w.linked(t, "p", repo)
	w.mustGrant(t, "vault", "k", pipelines.GrantToPipeline, p.ID)
	first := w.startedByPush(t, push(t, uuid.New(), repo, "refs/heads/main", pushA, pushB, nil, false), oneSecretStep)
	w.isGiven(t, "before the change", true)
	path := ".launchway/other.yaml"
	w.change(t, p, pipelines.Change{DefinitionPath: &path, Proof: proved})
	w.rerunAs(t, first.ID, entry.ActorPerson, entry.ViaMCP)
	w.isGivenOr(t, "a repeat of the other file", false, pipelines.WithheldLateRef)
	w.rerunAs(t, first.ID, entry.ActorPerson, entry.ViaSession)
	w.isGiven(t, "a repeat by a person who is signed in", true)
}

// now is the time of the database.
func (w *flightWorld) now(t *testing.T) time.Time {
	t.Helper()
	return w.mustGrant(t, "vault", "clock", pipelines.GrantToRepository, w.repository("clock")).CreatedAt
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
