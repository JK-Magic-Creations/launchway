package git_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/actortest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/crypttest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/moduletest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/recordtest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/stationsfix"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/worktest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/stations"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs"
	"github.com/jk-magic-creations/launchway-kernel/kernel/keys"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/git"
)

// mirrorWorld is a cell with the module's tables, one Organization with a Station pool, and the module's queue of Station items.
type mirrorWorld struct {
	h     *git.Hosting
	jobs  *fakeQueue
	scope tenancy.Scope
	rec   *recordtest.MemoryRecorder
	units worktest.Units
	clk   *clock.Fake
	fx    *stationsfix.Fixture
	pool  uuid.UUID
	st    stationsfix.Station
	repo  git.Repository
	// queue makes the kernel's queue over the world's cell, for a test whose jobs must run, and says how to start it.
	queue func(t *testing.T, handlers map[string]jobs.Handler) (*jobs.Queue, func())
	// poolGone makes the pool check say that no pool exists.
	poolGone atomic.Bool
	// events are the signals the module sent.
	events *eventLog
	// appURL is the address of the database, to watch the other sessions of it; keyClk and keyHold are as in serverWorld.
	appURL  string
	keyClk  *clock.Fake
	keyHold *holds
}

// newMirrorServerWorld is a server whose Git has an address of its own, as one that enables mirrors has.
func newMirrorServerWorld(t *testing.T, tune ...func(*api.Config)) *serverWorld {
	t.Helper()
	tune = append([]func(*api.Config){func(c *api.Config) { c.Authenticator = freshWhenAsked{} }}, tune...)
	return newServerWorldWith(t, git.RecordsOnly(git.Module{Config: git.Config{MirrorSourceURL: "https://git.example.com"}}), tune...)
}

// newMirrorWorld is a world whose server has an address of its own Git, as a server that enables mirrors has.
func newMirrorWorld(t *testing.T) *mirrorWorld {
	return newMirrorWorldWith(t, git.Config{MirrorSourceURL: "https://git.example.com"})
}

func newMirrorWorldWith(t *testing.T, cfg git.Config) *mirrorWorld {
	t.Helper()
	man := git.Module{}.Manifest()
	keyHold := newHolds()
	k, keyClk := crypttest.NewHeld(t, keyHold.holdFirst)
	cell, appURL := wall.NewCellWith(t, wall.Pool{Participants: []tenancy.Participant{k.Participant()}},
		wall.SourceOf(man.Name, wall.Migrations{FS: man.Migrations.FS, Dir: man.Migrations.Dir}))
	scope := wall.NewOrganization(t, cell, "git-mirrors")
	crypttest.Provision(t, k, scope)
	h, q := onDisk(t, cfg)
	events := &eventLog{}
	h.SetSignalsForTest(events)
	rec := recordtest.Memory()
	if err := rec.Registry().Declare(man.Name, man.Records...); err != nil {
		t.Fatal(err)
	}
	clk := clock.NewFake(time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC))
	fx := stationsfix.New(t, cell, k, scope, map[string]string{git.KindMirrorPush: man.Name})
	pool, st := fx.Provision(t)
	w := &mirrorWorld{h: h, jobs: q, events: events, appURL: appURL, keyClk: keyClk, keyHold: keyHold, scope: scope, rec: rec, clk: clk, fx: fx, pool: pool, st: st,
		units: worktest.Units{Module: man.Name, Recorder: rec, Checker: wall.Checker(t, cell, man.Bookkeeping...), Clock: clk}}
	w.queue = func(t *testing.T, handlers map[string]jobs.Handler) (*jobs.Queue, func()) {
		t.Helper()
		reg := moduletest.NewRegistry()
		r := jobs.RegistryOf(reg)
		for kind, run := range handlers {
			if err := r.Register("git", kind, run, jobs.KindOptions{}); err != nil {
				t.Fatal(err)
			}
		}
		return moduletest.Queue(t, moduletest.QueueParts{Cell: cell, Registry: reg, Clock: clk, Crypt: k, Recorder: rec, Units: w.units.Checker})
	}
	// A test can make the pool go away: a pool is never deleted through the API, so the test says it is gone.
	// (The kernel's check is proved in kernel/access/stations; a module does not import it, so the pool the world made is the one that exists.)
	h.SetStations(fx.Units().WithPools(func(_ context.Context, _ *work.Unit, p uuid.UUID) (bool, error) {
		return p == w.pool && !w.poolGone.Load(), nil
	}))
	w.repo = w.mustRepo(t, "payments")
	return w
}

func (w *mirrorWorld) mustRepo(t *testing.T, name string) git.Repository {
	t.Helper()
	var r git.Repository
	w.do(t, func(ctx context.Context, u *work.Unit) (err error) {
		r, err = w.h.Create(ctx, u, git.NewRepository{Name: name})
		return err
	})
	return r
}

func (w *mirrorWorld) do(t *testing.T, fn func(ctx context.Context, u *work.Unit) error) {
	t.Helper()
	if err := w.try(t, fn); err != nil {
		t.Fatal(err)
	}
}

func (w *mirrorWorld) try(t *testing.T, fn func(ctx context.Context, u *work.Unit) error) error {
	t.Helper()
	return w.tryIn(t.Context(), fn)
}

// tryIn is try for a context given, for a unit that runs beside another from a goroutine.
func (w *mirrorWorld) tryIn(parent context.Context, fn func(ctx context.Context, u *work.Unit) error) error {
	ctx := actortest.User(parent, uuid.MustParse("0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a60"), uuid.New())
	return w.units.Do(ctx, w.scope, false, fn)
}

func (w *mirrorWorld) asStation(t *testing.T, fn func(ctx context.Context, u *work.Unit) error) error {
	t.Helper()
	ctx := actortest.Station(t.Context(), w.st.ID, w.st.TokenRef, uuid.New())
	return w.units.Do(ctx, w.scope, false, fn)
}

func (w *mirrorWorld) settings() git.MirrorSettings {
	return git.MirrorSettings{URL: "https://github.com/example/payments.git", Credential: keys.SecretRef{Store: "vault", Key: "mirrors/github"}, Pool: w.pool, Enabled: true}
}

func (w *mirrorWorld) create(t *testing.T, s git.MirrorSettings) git.Mirror {
	t.Helper()
	var m git.Mirror
	w.do(t, func(ctx context.Context, u *work.Unit) (err error) {
		m, err = w.h.CreateMirror(ctx, u, w.repo.ID, s)
		return err
	})
	return m
}

func (w *mirrorWorld) read(t *testing.T, id uuid.UUID) git.Mirror {
	t.Helper()
	var m git.Mirror
	w.do(t, func(ctx context.Context, u *work.Unit) (err error) {
		m, err = w.h.Mirror(ctx, u, w.repo.ID, id)
		return err
	})
	return m
}

// push is a recorded push to the repository, as the Git transport records it.
func (w *mirrorWorld) push(t *testing.T) {
	t.Helper()
	w.do(t, func(ctx context.Context, u *work.Unit) error {
		return w.h.RecordTransport(ctx, u, w.repo.ID, map[string][2]string{"refs/heads/main": {strings.Repeat("0", 40), strings.Repeat("a", 40)}})
	})
}

// claim is the Station of the pool claiming the oldest item.
func (w *mirrorWorld) claim(t *testing.T) (uuid.UUID, int64) { return w.fx.ClaimQueued(t, w.st) }

func (w *mirrorWorld) finish(t *testing.T, item uuid.UUID, fence int64, outcome, code string) git.MirrorPushFinished {
	t.Helper()
	var done git.MirrorPushFinished
	if err := w.asStation(t, func(ctx context.Context, u *work.Unit) (err error) {
		done, err = w.h.Finished(ctx, u, item, git.MirrorPushResult{Fence: fence, Outcome: outcome, Code: code})
		return err
	}); err != nil {
		t.Fatalf("finish: %v", err)
	}
	return done
}

func (w *mirrorWorld) kindsOf(prefix string) []string {
	var out []string
	for _, e := range w.rec.Entries() {
		if strings.HasPrefix(string(e.Kind), prefix) {
			out = append(out, string(e.Kind))
		}
	}
	return out
}

func (w *mirrorWorld) retryJob(t *testing.T, id uuid.UUID) {
	t.Helper()
	raw, err := json.Marshal(map[string]string{"mirror": id.String()})
	if err != nil {
		t.Fatal(err)
	}
	w.do(t, func(ctx context.Context, u *work.Unit) error { return w.h.RetryMirror(ctx, u, raw) })
}

// A mirror made is due at once and its push is queued for the pool; the Station reads what to push (the repository, the address and
// a reference to the credential, never a value), finishes, and the mirror is at rest with the result kept.
func TestAMirrorIsPushedByAStationAndComesToRest(t *testing.T) {
	w := newMirrorWorld(t)
	m := w.create(t, w.settings())
	if m.State != git.MirrorQueued || !m.Enabled || len(m.Refs) != 3 {
		t.Fatalf("the mirror made: %+v", m)
	}
	item, fence := w.claim(t)
	w.checkHeld(t, item, fence, m)
	if done := w.finish(t, item, fence, stations.OutcomeSucceeded, "ok"); done.Replayed {
		t.Error("the first finish is a replay")
	}
	got := w.read(t, m.ID)
	if got.State != git.MirrorIdle || got.LastResult != "ok" || got.LastSuccessAt == nil || got.Attempts != 0 || got.NextDueAt != nil {
		t.Errorf("the mirror after a push: %+v", got)
	}
	if done := w.finish(t, item, fence, stations.OutcomeSucceeded, "ok"); !done.Replayed {
		t.Error("the same finish again is not a replay")
	}
	w.checkPushedEntries(t)
}

// checkHeld checks what a Station is told of the push it holds: the repository, the address, a reference to the credential and the attempt.
func (w *mirrorWorld) checkHeld(t *testing.T, item uuid.UUID, fence int64, m git.Mirror) {
	t.Helper()
	var held git.MirrorPushHeld
	if err := w.asStation(t, func(ctx context.Context, u *work.Unit) (err error) {
		held, err = w.h.Held(ctx, u, item, fence)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if held.Repository != "payments" || held.URL != m.URL || held.Credential.Store != "vault" || held.Credential.Key != "mirrors/github" || held.Attempt != 1 {
		t.Errorf("what the Station is told: %+v", held)
	}
}

// checkPushedEntries checks the entries of a mirror made and pushed once, and that none holds the credential reference.
func (w *mirrorWorld) checkPushedEntries(t *testing.T) {
	t.Helper()
	want := []string{"git.push_mirror_created", "git.push_mirror_queued", "git.push_mirror_pushed"}
	if k := w.kindsOf("git.push_mirror"); strings.Join(k, ",") != strings.Join(want, ",") {
		t.Errorf("the entries: %v, want %v", k, want)
	}
	for _, e := range w.rec.Entries() {
		// The entry of the choice names the credential that was chosen; the entries of the pushes have no business with it.
		if e.Kind != git.KindMirrorCreated && strings.Contains(string(e.Facts), "mirrors/github") || strings.Contains(string(e.Facts), "token") {
			t.Errorf("an entry of a push names the credential: %s", e.Facts)
		}
	}
}

// A push recorded while the mirror's item is out is not lost: the mirror is due again the moment the item ends.
func TestAPushWhileAnItemIsOutIsPushedAfterIt(t *testing.T) {
	w := newMirrorWorld(t)
	m := w.create(t, w.settings())
	item, fence := w.claim(t)
	w.push(t)
	if got := w.read(t, m.ID); got.State != git.MirrorQueued {
		t.Fatalf("a push while an item is out: %+v", got)
	}
	w.finish(t, item, fence, stations.OutcomeSucceeded, "ok")
	got := w.read(t, m.ID)
	if got.State != git.MirrorQueued {
		t.Fatalf("the mirror after the item: %+v, want its next push queued", got)
	}
	next, nextFence := w.claim(t)
	if next == item {
		t.Error("the next push is the same item")
	}
	w.finish(t, next, nextFence, stations.OutcomeSucceeded, "ok")
	if got = w.read(t, m.ID); got.State != git.MirrorIdle {
		t.Errorf("the mirror after both: %+v", got)
	}
}

// A recorded push to a repository queues the push of each of its enabled mirrors, in the push's own unit.
func TestARecordedPushQueuesTheMirrorsOfTheRepository(t *testing.T) {
	w := newMirrorWorld(t)
	m := w.create(t, w.settings())
	item, fence := w.claim(t)
	w.finish(t, item, fence, stations.OutcomeSucceeded, "ok")
	if got := w.read(t, m.ID); got.State != git.MirrorIdle {
		t.Fatalf("at rest: %+v", got)
	}
	off := w.settings()
	off.Enabled = false
	off.URL = "https://example.org/off.git"
	disabled := w.create(t, off)
	w.push(t)
	if got := w.read(t, m.ID); got.State != git.MirrorQueued {
		t.Errorf("a mirror after a push: %+v", got)
	}
	if got := w.read(t, disabled.ID); got.State != git.MirrorIdle {
		t.Errorf("a disabled mirror after a push: %+v", got)
	}
	other := w.mustRepo(t, "other")
	w.do(t, func(ctx context.Context, u *work.Unit) error {
		return w.h.RecordTransport(ctx, u, other.ID, map[string][2]string{"refs/heads/main": {strings.Repeat("0", 40), strings.Repeat("a", 40)}})
	})
	if k := len(w.kindsOf("git.push_mirror_queued")); k != 2 {
		t.Errorf("%d pushes queued, want 2 (the first and the one after the push to payments)", k)
	}
}

// A failed push keeps its code and waits out a backoff that doubles with each failure in a row, up to a bound; a push recorded in the
// meantime does not skip the wait; the retry job queues it once the time has come; a success starts the count again.
func TestAFailedPushIsRetriedAfterABackoffThatDoubles(t *testing.T) {
	w := newMirrorWorld(t)
	m := w.create(t, w.settings())
	item, fence := w.claim(t)
	w.finish(t, item, fence, stations.OutcomeFailed, "auth")
	got := w.read(t, m.ID)
	if got.State != git.MirrorDue || got.Attempts != 1 || got.LastResult != "auth" || got.NextDueAt == nil || !jittered(got.NextDueAt.Sub(w.clk.Now()), 30*time.Second) {
		t.Fatalf("after the first failure: %+v", got)
	}
	if !w.jobs.has(git.KindMirrorRetry) {
		t.Errorf("no retry job queued: %v", w.jobs.kinds())
	}
	w.push(t)
	w.retryJob(t, m.ID)
	if got = w.read(t, m.ID); got.State != git.MirrorDue {
		t.Fatalf("a push and a retry before the time: %+v", got)
	}
	w.clk.Advance(31 * time.Second)
	w.retryJob(t, m.ID)
	if got = w.read(t, m.ID); got.State != git.MirrorQueued {
		t.Fatalf("the retry after the time: %+v", got)
	}
	item, fence = w.claim(t)
	w.finish(t, item, fence, stations.OutcomeFailed, "network")
	got = w.read(t, m.ID)
	if got.Attempts != 2 || !jittered(got.NextDueAt.Sub(w.clk.Now()), time.Minute) || got.LastResult != "network" {
		t.Fatalf("after the second failure: %+v", got)
	}
	w.failUntilBounded(t, m.ID)
}

// failUntilBounded fails the push a dozen more times, checks the wait stops at an hour, and that a success starts the count again.
func (w *mirrorWorld) failUntilBounded(t *testing.T, id uuid.UUID) {
	t.Helper()
	for range 12 {
		w.clk.Advance(2 * time.Hour)
		w.retryJob(t, id)
		item, fence := w.claim(t)
		w.finish(t, item, fence, stations.OutcomeFailed, "network")
	}
	if got := w.read(t, id); !jittered(got.NextDueAt.Sub(w.clk.Now()), time.Hour) {
		t.Errorf("the backoff is not bounded at an hour: %+v", got)
	}
	w.clk.Advance(2 * time.Hour)
	w.retryJob(t, id)
	item, fence := w.claim(t)
	w.finish(t, item, fence, stations.OutcomeSucceeded, "ok")
	if got := w.read(t, id); got.State != git.MirrorIdle || got.Attempts != 0 {
		t.Errorf("after a success: %+v", got)
	}
}

// An item the queue lost (no Station finished it within its attempts) fails the push with the code lost, and it is tried again.
func TestALostItemFailsThePushAndItIsTriedAgain(t *testing.T) {
	w := newMirrorWorld(t)
	m := w.create(t, w.settings())
	item, fence := w.claim(t)
	stale, err := json.Marshal(map[string]any{"v": 1, "item": uuid.New(), "kind": git.KindMirrorPush, "subject": m.ID, "attempt": 1, "fence": fence})
	if err != nil {
		t.Fatal(err)
	}
	w.do(t, func(ctx context.Context, u *work.Unit) error { return w.h.LostMirror(ctx, u, stale) })
	if got := w.read(t, m.ID); got.State != git.MirrorQueued {
		t.Fatalf("the loss of another item changed the mirror: %+v", got)
	}
	raw, err := json.Marshal(map[string]any{"v": 1, "item": item, "kind": git.KindMirrorPush, "subject": m.ID, "attempt": 1, "fence": fence})
	if err != nil {
		t.Fatal(err)
	}
	w.do(t, func(ctx context.Context, u *work.Unit) error { return w.h.LostMirror(ctx, u, raw) })
	got := w.read(t, m.ID)
	if got.State != git.MirrorDue || got.LastResult != git.CodeMirrorLost || got.Attempts != 1 || !w.jobs.has(git.KindMirrorRetry) {
		t.Errorf("after the loss: %+v", got)
	}
	bad, err := json.Marshal(map[string]any{"v": 2, "kind": git.KindMirrorPush, "subject": m.ID})
	if err != nil {
		t.Fatal(err)
	}
	if err = w.try(t, func(ctx context.Context, u *work.Unit) error { return w.h.LostMirror(ctx, u, bad) }); err == nil {
		t.Error("a payload of a version the module does not read was accepted")
	}
}

// Disabling a mirror takes back the item that is out, and a Station that held it is refused; removing a mirror does the same, and a
// late result of the old item changes nothing.
func TestDisablingOrRemovingAMirrorTakesBackItsItem(t *testing.T) {
	w := newMirrorWorld(t)
	m := w.create(t, w.settings())
	item, fence := w.claim(t)
	off := w.settings()
	off.Enabled = false
	w.do(t, func(ctx context.Context, u *work.Unit) (err error) {
		_, err = w.h.UpdateMirror(ctx, u, w.repo.ID, m.ID, off)
		return err
	})
	if got := w.read(t, m.ID); got.State != git.MirrorIdle || got.Enabled {
		t.Fatalf("a disabled mirror: %+v", got)
	}
	if err := w.asStation(t, func(ctx context.Context, u *work.Unit) error {
		_, err := w.h.Held(ctx, u, item, fence)
		return err
	}); err == nil {
		t.Error("a Station still held the item of a disabled mirror")
	}
	if err := w.asStation(t, func(ctx context.Context, u *work.Unit) error {
		_, err := w.h.Finished(ctx, u, item, git.MirrorPushResult{Fence: fence, Outcome: stations.OutcomeSucceeded, Code: "ok"})
		return err
	}); err == nil {
		t.Error("a Station finished the item of a disabled mirror")
	}
	if err := w.try(t, func(ctx context.Context, u *work.Unit) error {
		_, err := w.h.SyncMirror(ctx, u, w.repo.ID, m.ID)
		return err
	}); !errors.Is(err, git.ErrNotAvailable) {
		t.Errorf("a push now of a disabled mirror: %v, want ErrNotAvailable", err)
	}
	on := w.settings()
	w.do(t, func(ctx context.Context, u *work.Unit) (err error) {
		_, err = w.h.UpdateMirror(ctx, u, w.repo.ID, m.ID, on)
		return err
	})
	if got := w.read(t, m.ID); got.State != git.MirrorQueued {
		t.Fatalf("an enabled mirror: %+v", got)
	}
	w.do(t, func(ctx context.Context, u *work.Unit) error { return w.h.DeleteMirror(ctx, u, w.repo.ID, m.ID) })
	if err := w.try(t, func(ctx context.Context, u *work.Unit) error {
		_, err := w.h.Mirror(ctx, u, w.repo.ID, m.ID)
		return err
	}); !errors.Is(err, git.ErrMirrorNotFound) {
		t.Errorf("a removed mirror: %v, want ErrMirrorNotFound", err)
	}
}

// A push asked for now ignores the backoff.
func TestAPushNowIgnoresTheBackoff(t *testing.T) {
	w := newMirrorWorld(t)
	m := w.create(t, w.settings())
	item, fence := w.claim(t)
	w.finish(t, item, fence, stations.OutcomeFailed, "auth")
	w.do(t, func(ctx context.Context, u *work.Unit) error {
		_, err := w.h.SyncMirror(ctx, u, w.repo.ID, m.ID)
		return err
	})
	if got := w.read(t, m.ID); got.State != git.MirrorQueued {
		t.Errorf("after a push now: %+v", got)
	}
}

// What a mirror may be made with: an address that holds a password, is not https or ssh, or holds a space; a store, key, pool or ref
// that is not allowed; and more mirrors than the repository may have.
func TestAMirrorIsRefusedWhatItCannotPush(t *testing.T) {
	w := newMirrorWorld(t)
	for name, mutate := range map[string]func(*git.MirrorSettings){
		"a token as the user of https":   func(s *git.MirrorSettings) { s.URL = "https://ghp_abc123@github.com/o/r.git" },
		"an ssh address":                 func(s *git.MirrorSettings) { s.URL = "ssh://git@github.com/o/r.git" },
		"git's short ssh form":           func(s *git.MirrorSettings) { s.URL = "git@github.com:o/r.git" },
		"a field of a credential":        func(s *git.MirrorSettings) { s.Credential.Field = "token" },
		"a hex address":                  func(s *git.MirrorSettings) { s.URL = "https://0x7f.0.0.1/o/r.git" },
		"an octal address":               func(s *git.MirrorSettings) { s.URL = "https://0177.0.0.1/o/r.git" },
		"a whole number address":         func(s *git.MirrorSettings) { s.URL = "https://2130706433/o/r.git" },
		"a shared address (CGNAT)":       func(s *git.MirrorSettings) { s.URL = "https://100.64.0.1/o/r.git" },
		"this network":                   func(s *git.MirrorSettings) { s.URL = "https://0.0.0.0/o/r.git" },
		"a multicast address":            func(s *git.MirrorSettings) { s.URL = "https://224.0.0.1/o/r.git" },
		"a nat64 address":                func(s *git.MirrorSettings) { s.URL = "https://[64:ff9b::7f00:1]/o/r.git" },
		"an ipv4-mapped address":         func(s *git.MirrorSettings) { s.URL = "https://[::ffff:127.0.0.1]/o/r.git" },
		"an ipv4-compatible address":     func(s *git.MirrorSettings) { s.URL = "https://[::7f00:1]/o/r.git" },
		"a loopback address":             func(s *git.MirrorSettings) { s.URL = "https://127.0.0.1/o/r.git" },
		"a loopback address in ipv6":     func(s *git.MirrorSettings) { s.URL = "https://[::1]/o/r.git" },
		"a private address":              func(s *git.MirrorSettings) { s.URL = "https://10.0.0.5/o/r.git" },
		"a link-local address":           func(s *git.MirrorSettings) { s.URL = "https://169.254.169.254/o/r.git" },
		"a cluster service name":         func(s *git.MirrorSettings) { s.URL = "https://gitea.git.svc/o/r.git" },
		"a cluster domain name":          func(s *git.MirrorSettings) { s.URL = "https://gitea.git.svc.cluster.local/o/r.git" },
		"a name with no dot":             func(s *git.MirrorSettings) { s.URL = "https://gitea/o/r.git" },
		"a short number":                 func(s *git.MirrorSettings) { s.URL = "https://127.1/o/r.git" },
		"a host that starts with a dash": func(s *git.MirrorSettings) { s.URL = "git@-oProxyCommand.example.org:o/r.git" },
		"an interval of ten seconds":     func(s *git.MirrorSettings) { s.IntervalSecs = 10 },
		"a password in the address":      func(s *git.MirrorSettings) { s.URL = "https://user:secret@github.com/a/b.git" },
		"http":                           func(s *git.MirrorSettings) { s.URL = "http://github.com/a/b.git" },
		"a file address":                 func(s *git.MirrorSettings) { s.URL = "file:///etc" },
		"a leading dash":                 func(s *git.MirrorSettings) { s.URL = "--upload-pack=x" },
		"a space":                        func(s *git.MirrorSettings) { s.URL = "https://github.com/a b.git" },
		"a query":                        func(s *git.MirrorSettings) { s.URL = "https://github.com/a/b.git?x=1" },
		"a store with capitals":          func(s *git.MirrorSettings) { s.Credential.Store = "Vault" },
		"no key":                         func(s *git.MirrorSettings) { s.Credential.Key = "" },
		"no pool":                        func(s *git.MirrorSettings) { s.Pool = uuid.Nil },
		"a ref prefix with no slash":     func(s *git.MirrorSettings) { s.Refs = []string{"refs/heads"} },
		"refs/ alone":                    func(s *git.MirrorSettings) { s.Refs = []string{"refs/"} },
		"the pull request namespace":     func(s *git.MirrorSettings) { s.Refs = []string{"refs/pull/"} },
		"a prune mode that is not one":   func(s *git.MirrorSettings) { s.Prune = "always" },
		"a ref prefix outside refs/":     func(s *git.MirrorSettings) { s.Refs = []string{"heads/"} },
		"the same ref prefix twice":      func(s *git.MirrorSettings) { s.Refs = []string{"refs/heads/", "refs/heads/"} },
		"more than sixteen prefixes":     func(s *git.MirrorSettings) { s.Refs = manyRefs(17) },
	} {
		s := w.settings()
		mutate(&s)
		if err := w.try(t, func(ctx context.Context, u *work.Unit) error {
			_, err := w.h.CreateMirror(ctx, u, w.repo.ID, s)
			return err
		}); !errors.Is(err, git.ErrInvalid) {
			t.Errorf("%s: %v, want ErrInvalid", name, err)
		}
	}
	for _, ok := range []string{"https://github.com/example/payments.git", "https://gitlab.example.org:8443/group/sub/payments.git", "https://[2606:4700::1]/o/r.git"} {
		s := w.settings()
		s.URL = ok
		w.create(t, s)
	}
	for range 13 {
		w.create(t, w.settings())
	}
	if err := w.try(t, func(ctx context.Context, u *work.Unit) error {
		_, err := w.h.CreateMirror(ctx, u, w.repo.ID, w.settings())
		return err
	}); !errors.Is(err, git.ErrMirrorBound) {
		t.Errorf("the seventeenth mirror: %v, want ErrMirrorBound", err)
	}
}

func manyRefs(n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = "refs/x" + strings.Repeat("a", i+1) + "/"
	}
	return out
}

// Mirrors are listed in the order of their ids, and a repository that is purged takes its mirrors with it.
func TestMirrorsAreListedAndGoWithTheirRepository(t *testing.T) {
	w := newMirrorWorld(t)
	a, b := w.create(t, w.settings()), w.create(t, w.settings())
	var page []git.Mirror
	w.do(t, func(ctx context.Context, u *work.Unit) (err error) {
		page, err = w.h.Mirrors(ctx, u, w.repo.ID, uuid.Nil, 10)
		return err
	})
	if len(page) != 2 || page[0].ID != a.ID || page[1].ID != b.ID {
		t.Fatalf("the list: %+v", page)
	}
	w.do(t, func(ctx context.Context, u *work.Unit) (err error) {
		page, err = w.h.Mirrors(ctx, u, w.repo.ID, a.ID, 10)
		return err
	})
	if len(page) != 1 || page[0].ID != b.ID {
		t.Fatalf("the list after a cursor: %+v", page)
	}
	trashed := w.repo
	w.do(t, func(ctx context.Context, u *work.Unit) (err error) {
		trashed, err = w.h.Trash(ctx, u, trashed.ID, trashed.Version)
		return err
	})
	w.do(t, func(ctx context.Context, u *work.Unit) error {
		_, err := w.h.Purge(ctx, u, trashed.ID, trashed.Version, trashed.Name)
		return err
	})
	if err := w.try(t, func(ctx context.Context, u *work.Unit) error {
		_, err := w.h.Mirror(ctx, u, w.repo.ID, a.ID)
		return err
	}); !errors.Is(err, git.ErrMirrorNotFound) {
		t.Errorf("a mirror of a purged repository: %v, want ErrMirrorNotFound", err)
	}
}

// The operations of the contract: make, list, read, change, push now and remove a push mirror, with the answers the contract names.
// The server of this test has no queue of Station items, so a mirror stays due.
func TestTheMirrorOperationsAnswerAsTheContractSays(t *testing.T) {
	w := newMirrorServerWorld(t)
	expect(t, "create a repository", w.call(t, "POST", "/repositories", `{"name":"payments"}`, "Idempotency-Key", key()), 201)
	pool := uuid.NewString()
	body := `{"url":"https://github.com/example/payments.git","credential_ref":{"store":"vault","key":"mirrors/github"},"pool":"` + pool + `"}`
	made := w.call(t, "POST", "/repositories/payments/mirrors", body, "Idempotency-Key", key(), "X-Test-Fresh", "yes")
	expect(t, "make a mirror", made, 201, "state", "due", "enabled", "true", "pool", pool, "url", "https://github.com/example/payments.git")
	id := fmt.Sprint(made.body["id"])
	if cred := object(t, made.body["credential_ref"]); cred["key"] != "mirrors/github" || cred["store"] != "vault" {
		t.Errorf("the credential reference: %v", cred)
	}
	expect(t, "a password in the address", w.call(t, "POST", "/repositories/payments/mirrors",
		`{"url":"https://u:p@github.com/a/b.git","credential_ref":{"store":"vault","key":"k"},"pool":"`+pool+`"}`, "Idempotency-Key", key(), "X-Test-Fresh", "yes"), 422)
	expect(t, "a mirror of a repository that is not there", w.call(t, "POST", "/repositories/nothing/mirrors", body, "Idempotency-Key", key(), "X-Test-Fresh", "yes"), 404)
	list := w.call(t, "GET", "/repositories/payments/mirrors", "")
	expect(t, "list", list, 200)
	if n := len(items(t, list)); n != 1 {
		t.Errorf("mirrors listed: %d", n)
	}
	expect(t, "read", w.call(t, "GET", "/repositories/payments/mirrors/"+id, ""), 200, "id", id)
	expect(t, "read one that is not there", w.call(t, "GET", "/repositories/payments/mirrors/"+uuid.NewString(), ""), 404)
	off := `{"url":"https://github.com/example/payments.git","credential_ref":{"store":"vault","key":"mirrors/github"},"pool":"` + pool + `","enabled":false}`
	expect(t, "disable", w.call(t, "PATCH", "/repositories/payments/mirrors/"+id, off, "Idempotency-Key", key()), 200, "enabled", "false", "state", "idle")
	expect(t, "push now of a disabled mirror", w.call(t, "POST", "/repositories/payments/mirrors/"+id+"/sync", "", "Idempotency-Key", key()), 422)
	expect(t, "remove", w.call(t, "DELETE", "/repositories/payments/mirrors/"+id, ""), 200, "removed", "true")
	expect(t, "read a removed mirror", w.call(t, "GET", "/repositories/payments/mirrors/"+id, ""), 404)
}

// The result of an item the mirror does not hold (an old one, or one made up) changes nothing.
func TestTheResultOfAnItemTheMirrorDoesNotHoldChangesNothing(t *testing.T) {
	w := newMirrorWorld(t)
	m := w.create(t, w.settings())
	w.do(t, func(ctx context.Context, u *work.Unit) error {
		return w.h.FinishMirror(ctx, u, m.ID, uuid.New(), stations.OutcomeSucceeded, "ok")
	})
	if got := w.read(t, m.ID); got.State != git.MirrorQueued || got.LastSuccessAt != nil {
		t.Errorf("a result for an item that is not the mirror's: %+v", got)
	}
	if k := w.kindsOf("git.push_mirror_pushed"); len(k) != 0 {
		t.Errorf("entries: %v", k)
	}
}

func (w *mirrorWorld) retryJobs() int { return w.jobs.count(git.KindMirrorRetry) }

// A retry job that runs before its mirror's time, because a later failure moved the time and had no job of its own (a queued job of the
// same key stands in for it), queues itself again for the time: a failed push never stops being retried.
func TestARetryThatRunsTooEarlyWaitsAgain(t *testing.T) {
	w := newMirrorWorld(t)
	m := w.create(t, w.settings())
	item, fence := w.claim(t)
	w.finish(t, item, fence, stations.OutcomeFailed, "network")
	w.clk.Advance(10 * time.Second)
	w.do(t, func(ctx context.Context, u *work.Unit) error {
		_, err := w.h.SyncMirror(ctx, u, w.repo.ID, m.ID)
		return err
	})
	item, fence = w.claim(t)
	w.finish(t, item, fence, stations.OutcomeFailed, "network")
	got := w.read(t, m.ID)
	if got.State != git.MirrorDue || got.Attempts != 2 {
		t.Fatalf("after the second failure: %+v", got)
	}
	before := w.retryJobs()
	w.clk.Advance(25 * time.Second) // the first retry's time, before the second failure's
	w.retryJob(t, m.ID)
	if after := w.retryJobs(); after != before+1 {
		t.Errorf("the retry that ran early queued %d jobs, want 1", after-before)
	}
	if got = w.read(t, m.ID); got.State != git.MirrorDue {
		t.Errorf("the mirror was queued before its time: %+v", got)
	}
}

// A push recorded while another unit changes the same mirror waits for it and is not lost: the two take their locks in the same order, so
// neither is ended by the database as the victim of a deadlock.
func TestAPushAndAChangeOfTheSameMirrorDoNotDeadlock(t *testing.T) {
	w := newMirrorWorld(t)
	m := w.create(t, w.settings())
	item, fence := w.claim(t)
	w.finish(t, item, fence, stations.OutcomeSucceeded, "ok")
	held := make(chan struct{})
	changeAndSync := func(ctx context.Context, u *work.Unit) error {
		if err := w.h.LockMirror(ctx, u, w.repo.ID, m.ID); err != nil {
			return err
		}
		close(held)
		// The push is given time to reach the lock; a unit that held its own lock and waited for the push's would be ended by the database.
		waiting, stop := context.WithTimeout(ctx, 500*time.Millisecond)
		defer stop()
		<-waiting.Done()
		_, err := w.h.SyncMirror(ctx, u, w.repo.ID, m.ID)
		return err
	}
	recordPush := func(ctx context.Context, u *work.Unit) error {
		return w.h.RecordTransport(ctx, u, w.repo.ID, map[string][2]string{"refs/heads/main": {strings.Repeat("0", 40), strings.Repeat("a", 40)}})
	}
	errs := make(chan error, 2)
	w.async(t, errs, changeAndSync)
	<-held
	w.async(t, errs, recordPush)
	for range 2 {
		if err := <-errs; err != nil {
			t.Errorf("a unit ended: %v", err)
		}
	}
	if got := w.read(t, m.ID); got.State != git.MirrorQueued {
		t.Errorf("the mirror after both: %+v", got)
	}
}

// A mirror with an interval is pushed again when the interval is over, and has one job waiting for that: a success queues no other,
// a run that finds the mirror busy queues the next, and a job that names a moment the schedule has left does nothing.
func TestAMirrorWithAnIntervalIsPushedAgainWhenItIsOver(t *testing.T) {
	w := newMirrorWorld(t)
	s := w.settings()
	s.IntervalSecs = 3600
	m := w.create(t, s)
	scheduled := func(want int, when string) {
		t.Helper()
		if n := w.jobs.count(git.KindMirrorInterval); n != want {
			t.Fatalf("jobs of the interval %s: %d, want %d", when, n, want)
		}
	}
	scheduled(1, "after the mirror was made")
	first := w.jobs.payloads(t, git.KindMirrorInterval)[0]
	w.clk.Advance(time.Hour)
	w.interval(t, first) // the mirror still has its first push out: the next run is queued
	scheduled(2, "after a run that found the push out")
	w.interval(t, first)
	scheduled(2, "after the same job again")
	item, fence := w.claim(t)
	w.finish(t, item, fence, stations.OutcomeSucceeded, "ok")
	scheduled(2, "after a success")
	w.clk.Advance(time.Hour)
	w.interval(t, w.jobs.payloads(t, git.KindMirrorInterval)[1])
	if got := w.read(t, m.ID); got.State != git.MirrorQueued {
		t.Errorf("the mirror after its interval: %+v", got)
	}
	scheduled(3, "after the push of the interval was queued")
	w.create(t, w.settings())
	scheduled(3, "after a mirror with no interval was made")
}

func (w *mirrorWorld) interval(t *testing.T, raw []byte) {
	t.Helper()
	w.do(t, func(ctx context.Context, u *work.Unit) error { return w.h.IntervalMirror(ctx, u, raw) })
}

// A Station is told where to read the repository and given the read credential made for this push (a server with no source address does not
// enable a mirror at all: TestAMirrorIsNotEnabledWhereTheServerHasNoSourceAddress): the same text each time it reads under the same fence, never in an entry, and the Station that does not hold the item
// cannot read it (the credential's checks at the Git door are proved in kernel/access).
func TestAStationIsToldWhereToReadTheRepository(t *testing.T) {
	withSource := newMirrorWorldWith(t, git.Config{MirrorSourceURL: "https://git.example.com/"})
	withSource.create(t, withSource.settings())
	item, fence := withSource.claim(t)
	read := func() git.MirrorPushHeld {
		var h git.MirrorPushHeld
		if err := withSource.asStation(t, func(ctx context.Context, u *work.Unit) (err error) {
			h, err = withSource.h.Held(ctx, u, item, fence)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return h
	}
	first := read()
	const textLen = 4 + 3*32 + 16 + 66
	if first.SourceURL != "https://git.example.com/git-mirrors/payments.git" || !strings.HasPrefix(first.SourceToken, "lwj_") || len(first.SourceToken) != textLen {
		t.Fatalf("the source: %+v", first)
	}
	if again := read(); again.SourceToken != first.SourceToken {
		t.Error("a second read under the same fence gave another credential")
	}
	for _, e := range withSource.rec.Entries() {
		if strings.Contains(string(e.Facts), first.SourceToken) {
			t.Errorf("an entry of %s holds the credential", e.Kind)
		}
	}
}

// One rule holds an installation's Git address: https, a host, and at most a clean path prefix.
func TestTheGitAddressRuleAcceptsAHostWithACleanPrefixOnly(t *testing.T) {
	for _, ok := range []string{"https://git.example.com", "https://git.example.com/", "https://example.com/git", "https://example.com/a/b-c_d.e", "https://example.com:8443/git", "https://[::1]/git", "https://[::1]:8443/git", "https://127.0.0.1:8443"} {
		if err := git.CheckGitAddress(ok); err != nil {
			t.Errorf("%q refused: %v", ok, err)
		}
		if _, err := git.New(git.Config{MirrorSourceURL: ok}); err != nil {
			t.Errorf("a source of %q refused: %v", ok, err)
		}
	}
	for _, bad := range []string{"http://git.example.com", "http://example.com/git", "https://user@git.example.com", "https://user:pw@example.com/git", "https://example.com/git/",
		"https://example.com/git?x=1", "https://example.com/git?", "https://example.com/git#f", "https://example.com/#f", "https://example.com/./git", "https://example.com/git/..",
		"https://example.com/../git", "https://example.com//git", "https://example.com/git//x", "https://example.com/g%2fit", "https://example.com/a%20b", "https://example.com/a\\b",
		"https://example.com/a b", "https:///git", "https://", "example.com/git", "ssh://example.com/git", "https://example.com/git/.", "HTTPS://example.com/git", "Https://example.com", "https://:443/git", "https://:443", "https://example.com/%2e%2e", "https://example.com/%2E",
		"https://[::1/git", "https://[::1]:/x/", "https://example.com:", "https://example.com:/git", "https://[::1]:", "https://[fe80::1%25eth0]/git", "https://[fe80::1%25eth0]:8443", "https://exämple.com/git", "https://例え.example/git", "https://" + strings.Repeat("a", 250) + ".example.com/git"} {
		if err := git.CheckGitAddress(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
		if _, err := git.New(git.Config{MirrorSourceURL: bad}); err == nil {
			t.Errorf("a source of %q accepted", bad)
		}
	}
}

// A source with a prefix is carried whole: the Station is given the prefix, then the Organization and the repository.
func TestAMirrorSourceWithAPrefixIsCarriedToTheStation(t *testing.T) {
	w := newMirrorWorldWith(t, git.Config{MirrorSourceURL: "https://example.com/git"})
	w.create(t, w.settings())
	item, fence := w.claim(t)
	var held git.MirrorPushHeld
	if err := w.asStation(t, func(ctx context.Context, u *work.Unit) (err error) {
		held, err = w.h.Held(ctx, u, item, fence)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if held.SourceURL != "https://example.com/git/git-mirrors/payments.git" || held.SourceToken == "" {
		t.Fatalf("the source: %+v", held)
	}
}

// async runs fn as a unit of its own, in the background, and sends its error to errs.
func (w *mirrorWorld) async(t *testing.T, errs chan<- error, fn func(ctx context.Context, u *work.Unit) error) {
	t.Helper()
	go func() { errs <- w.try(t, fn) }()
}

// A repository that goes to the trash turns its mirrors off: the item out is taken back, the mirror is at rest and disabled, the entry
// says why, and a restore does not turn it on again.
func TestAMirrorOfARepositoryInTheTrashIsTurnedOffWithTheReason(t *testing.T) {
	w := newMirrorWorld(t)
	m := w.create(t, w.settings())
	item, fence := w.claim(t)
	trashed := w.repo
	w.do(t, func(ctx context.Context, u *work.Unit) (err error) {
		trashed, err = w.h.Trash(ctx, u, trashed.ID, trashed.Version)
		return err
	})
	got := w.read(t, m.ID)
	if got.Enabled || got.State != git.MirrorIdle {
		t.Fatalf("the mirror of a repository in the trash: %+v", got)
	}
	if k := w.kindsOf("git.push_mirror_disabled"); len(k) != 1 || !strings.Contains(w.lastFacts(t, "git.push_mirror_disabled"), git.ReasonTrashed) {
		t.Errorf("the entries: %v", k)
	}
	if err := w.asStation(t, func(ctx context.Context, u *work.Unit) error { _, err := w.h.Held(ctx, u, item, fence); return err }); err == nil {
		t.Error("a Station still held the item of a mirror whose repository is in the trash")
	}
	w.do(t, func(ctx context.Context, u *work.Unit) (err error) {
		_, err = w.h.Restore(ctx, u, trashed.ID, trashed.Version, "")
		return err
	})
	if got = w.read(t, m.ID); got.Enabled {
		t.Errorf("a restore turned the mirror on: %+v", got)
	}
}

func (w *mirrorWorld) lastFacts(t *testing.T, kind string) string {
	t.Helper()
	out := ""
	for _, e := range w.rec.Entries() {
		if string(e.Kind) == kind {
			out = string(e.Facts)
		}
	}
	return out
}

// A change of the address, the credential, the pool or the refs while an item is out takes that item back and queues another, so the
// push that runs is the push of the new settings.
func TestAChangeOfTheTargetWhileAnItemIsOutRequeuesIt(t *testing.T) {
	w := newMirrorWorld(t)
	m := w.create(t, w.settings())
	item, fence := w.claim(t)
	next := w.settings()
	next.URL = "https://gitlab.example.org/example/payments.git"
	w.do(t, func(ctx context.Context, u *work.Unit) (err error) {
		_, err = w.h.UpdateMirror(ctx, u, w.repo.ID, m.ID, next)
		return err
	})
	got := w.read(t, m.ID)
	if got.State != git.MirrorQueued || got.URL != next.URL {
		t.Fatalf("the mirror after the change: %+v", got)
	}
	if err := w.asStation(t, func(ctx context.Context, u *work.Unit) error { _, err := w.h.Held(ctx, u, item, fence); return err }); err == nil {
		t.Error("a Station still held the item made for the old address")
	}
	again, againFence := w.claim(t)
	if again == item {
		t.Error("the new push is the old item")
	}
	var held git.MirrorPushHeld
	if err := w.asStation(t, func(ctx context.Context, u *work.Unit) (err error) {
		held, err = w.h.Held(ctx, u, again, againFence)
		return err
	}); err != nil || held.URL != next.URL {
		t.Errorf("what the new item says: %+v %v", held, err)
	}
}

// The finish of a Station and a change of the same mirror take the mirror's row before the item's, so neither is ended as the victim of a
// deadlock: the finish waits for the change, and finds its item taken back.
func TestAFinishAndAChangeOfTheSameMirrorDoNotDeadlock(t *testing.T) {
	w := newMirrorWorld(t)
	m := w.create(t, w.settings())
	item, fence := w.claim(t)
	held := make(chan struct{})
	off := w.settings()
	off.Enabled = false
	change := func(ctx context.Context, u *work.Unit) error {
		if err := w.h.LockMirror(ctx, u, w.repo.ID, m.ID); err != nil {
			return err
		}
		close(held)
		waiting, stop := context.WithTimeout(ctx, 500*time.Millisecond)
		defer stop()
		<-waiting.Done()
		_, err := w.h.UpdateMirror(ctx, u, w.repo.ID, m.ID, off)
		return err
	}
	finish := func(ctx context.Context, u *work.Unit) error {
		_, err := w.h.Finished(ctx, u, item, git.MirrorPushResult{Fence: fence, Outcome: stations.OutcomeSucceeded, Code: "ok"})
		return err
	}
	errs := make(chan error, 2)
	w.async(t, errs, change)
	<-held
	stationCtx := actortest.Station(t.Context(), w.st.ID, w.st.TokenRef, uuid.New())
	go func() { errs <- w.units.Do(stationCtx, w.scope, false, finish) }()
	for range 2 {
		if err := <-errs; err != nil && tenancy.IsConflicting(err) {
			t.Errorf("a unit was ended by the database: %v", err)
		}
	}
}

// The key of a retry or a resync job names the moment, so a later schedule does not keep a shorter one from being queued.
func TestTheKeyOfAMirrorJobNamesTheMoment(t *testing.T) {
	id, at := uuid.New(), time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
	if git.MirrorJobKey("retry", id, at) != git.MirrorJobKey("retry", id, at.Add(500*time.Millisecond)) {
		t.Error("two moments in one second have two keys")
	}
	if git.MirrorJobKey("retry", id, at) == git.MirrorJobKey("retry", id, at.Add(time.Minute)) {
		t.Error("a minute later has the same key")
	}
	if git.MirrorJobKey("retry", id, at) == git.MirrorJobKey("resync", id, at) {
		t.Error("a retry and a resync have one key")
	}
}

// What a Station is told about pruning: never on the first push of a mirror, and only when the mirror says so; and that it may take away
// every ref under a prefix only on the mirror's explicit setting.
func TestAStationIsToldToPruneOnlyAfterTheFirstPushAndOnlyWhenAsked(t *testing.T) {
	for _, mode := range []string{git.PruneOff, git.PruneOn, git.PruneOnEvenIfAll} {
		w := newMirrorWorld(t)
		s := w.settings()
		s.Prune = mode
		m := w.create(t, s)
		for push := 1; push <= 2; push++ {
			item, fence := w.claim(t)
			var held git.MirrorPushHeld
			if err := w.asStation(t, func(ctx context.Context, u *work.Unit) (err error) {
				held, err = w.h.Held(ctx, u, item, fence)
				return err
			}); err != nil {
				t.Fatal(err)
			}
			wantPrune := mode != git.PruneOff && push == 2
			if held.Prune != wantPrune || held.AllowDeleteAll != (mode == git.PruneOnEvenIfAll) {
				t.Errorf("mode %s, push %d: told prune %v and allow %v", mode, push, held.Prune, held.AllowDeleteAll)
			}
			w.finish(t, item, fence, stations.OutcomeSucceeded, "ok")
			w.do(t, func(ctx context.Context, u *work.Unit) error {
				_, err := w.h.SyncMirror(ctx, u, w.repo.ID, m.ID)
				return err
			})
		}
	}
}

// A mirror that would push is refused on a server that has no address of its own Git for a Station to read from, in making and in
// enabling, with a plain sentence (422); a mirror made disabled is not refused, and is enabled where there is a source.
func TestAMirrorIsNotEnabledWhereTheServerHasNoSourceAddress(t *testing.T) {
	none := newMirrorWorldWith(t, git.Config{})
	var refusal error
	none.do(t, func(ctx context.Context, u *work.Unit) error {
		_, refusal = none.h.CreateMirror(ctx, u, none.repo.ID, none.settings())
		return nil
	})
	if !errors.Is(refusal, git.ErrMirrorNoSource) {
		t.Fatalf("an enabled mirror with no source: %v", refusal)
	}
	off := none.settings()
	off.Enabled = false
	m := none.create(t, off)
	on := none.settings()
	none.do(t, func(ctx context.Context, u *work.Unit) error {
		_, refusal = none.h.UpdateMirror(ctx, u, none.repo.ID, m.ID, on)
		return nil
	})
	if !errors.Is(refusal, git.ErrMirrorNoSource) {
		t.Fatalf("enabling a mirror with no source: %v", refusal)
	}
}

// Over the API the refusal is a plain 422 with a sentence that says what to set, in making and in enabling, and a mirror made disabled is made.
func TestTheApiRefusesToEnableAMirrorWhereTheServerHasNoSourceAddress(t *testing.T) {
	w := newServerWorldTuned(t, func(c *api.Config) { c.Authenticator = freshWhenAsked{} })
	expect(t, "create a repository", w.call(t, "POST", "/repositories", `{"name":"payments"}`, "Idempotency-Key", key(), "X-Test-Fresh", "yes"), 201)
	pool := uuid.NewString()
	body := func(enabled bool) string {
		return fmt.Sprintf(`{"url":"https://github.com/example/payments.git","credential_ref":{"store":"vault","key":"k"},"pool":%q,"enabled":%v}`, pool, enabled)
	}
	expect(t, "an enabled mirror", w.call(t, "POST", "/repositories/payments/mirrors", body(true), "Idempotency-Key", key(), "X-Test-Fresh", "yes"), 422, "detail~", "-git-public-url")
	made := w.call(t, "POST", "/repositories/payments/mirrors", body(false), "Idempotency-Key", key(), "X-Test-Fresh", "yes")
	expect(t, "a disabled mirror", made, 201, "enabled", "false")
	expect(t, "enabling it", w.call(t, "PATCH", "/repositories/payments/mirrors/"+fmt.Sprint(made.body["id"]), body(true), "Idempotency-Key", key(), "X-Test-Fresh", "yes"), 422, "detail~", "-git-public-url")
}

// The door's decision for a name and an operation: a public repository may be fetched by anyone, a private one by who holds the permission,
// a push needs its own permission, a person who may read but not push is told so, and anyone else is told there is no such repository.
func TestTheTransportDecisionFollowsVisibilityAndThePermissionsOfTheCaller(t *testing.T) {
	w := newMirrorWorld(t)
	var public git.Repository
	w.do(t, func(ctx context.Context, u *work.Unit) (err error) {
		public, err = w.h.Create(ctx, u, git.NewRepository{Name: "open"})
		if err != nil {
			return err
		}
		public, err = w.h.SetVisibility(ctx, u, public.ID, public.Version, git.Public)
		return err
	})
	allow := func(held ...string) func(context.Context, string) error {
		return func(_ context.Context, permission string) error {
			for _, h := range held {
				if h == permission {
					return nil
				}
			}
			return api.ErrDenied
		}
	}
	for _, c := range []struct {
		name, repo, op string
		authorize      func(context.Context, string) error
		found, allowed bool
		fails          bool
	}{
		{"a stranger fetching a public repository", "open", "fetch", allow(), true, true, false},
		{"a stranger fetching a private one", "payments", "fetch", allow(), true, false, false},
		{"a reader fetching a private one", "payments", "fetch", allow("git.read"), true, true, false},
		{"a reader pushing to a private one", "payments", "receive", allow("git.read"), true, false, false},
		{"a reader pushing to a public one", "open", "receive", allow("git.read"), true, false, false},
		{"a stranger pushing to a public one", "open", "receive", allow(), true, false, false},
		{"a stranger pushing to a private one", "payments", "receive", allow(), false, false, false},
		{"a pusher", "payments", "receive", allow("git.push"), true, true, false},
		{"a name nobody made", "nothing", "fetch", allow("git.read"), false, false, false},
		{"an operation that is none", "payments", "delete", allow("git.read"), false, false, true},
		{"an authorizer that fails", "payments", "fetch", func(context.Context, string) error { return errors.New("the service is down") }, false, false, true},
	} {
		w.do(t, func(ctx context.Context, u *work.Unit) error {
			id, _, allowed, err := w.h.DecideTransport(ctx, u, c.repo, c.op, c.authorize)
			if (err != nil) != c.fails || allowed != c.allowed || (id != uuid.Nil) != c.found {
				t.Errorf("%s: id %v, allowed %v, error %v; want found %v, allowed %v, failing %v", c.name, id, allowed, err, c.found, c.allowed, c.fails)
			}
			return nil
		})
	}
}

// jittered says whether a wait is one the doubled wait was spread over: between half of it and all of it.
func jittered(wait, doubled time.Duration) bool { return wait >= doubled/2 && wait <= doubled }
