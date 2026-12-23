package git_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access/stations"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/git"
)

func TestAMirrorIsNotMadeOrChangedToAPoolThatIsNotThere(t *testing.T) {
	w := newMirrorWorld(t)
	bad := w.settings()
	bad.Pool = uuid.New()
	err := w.try(t, func(ctx context.Context, u *work.Unit) error {
		_, cerr := w.h.CreateMirror(ctx, u, w.repo.ID, bad)
		return cerr
	})
	if !errors.Is(err, git.ErrInvalid) {
		t.Errorf("a mirror made for a pool that is not there: %v, want ErrInvalid", err)
	}
	m := w.create(t, w.settings())
	err = w.try(t, func(ctx context.Context, u *work.Unit) error {
		_, uerr := w.h.UpdateMirror(ctx, u, w.repo.ID, m.ID, bad)
		return uerr
	})
	if !errors.Is(err, git.ErrInvalid) {
		t.Errorf("a mirror changed to a pool that is not there: %v, want ErrInvalid", err)
	}
}

// A pool that is gone is not a reason to queue for ever: the mirror rests as no_pool with the reason recorded, no push changes that, and
// a person who changes the mirror gets it pushed again.
func TestAMirrorWhosePoolIsGoneRestsAsNoPoolAndIsPushedAgainWhenChanged(t *testing.T) {
	w := newMirrorWorld(t)
	m := w.create(t, w.settings())
	item, fence := w.claim(t)
	w.finish(t, item, fence, stations.OutcomeSucceeded, "ok")
	w.poolGone.Store(true)
	w.push(t)
	got := w.read(t, m.ID)
	if got.State != git.MirrorNoPool || got.LastResult != "no_pool" || got.NextDueAt != nil {
		t.Fatalf("the mirror whose pool is gone: %+v", got)
	}
	w.push(t)
	if again := w.read(t, m.ID); again.State != git.MirrorNoPool {
		t.Errorf("a push moved a mirror with no pool: %+v", again)
	}
	if n := countKind(w.kindsOf("git.push_mirror_no_pool"), "git.push_mirror_no_pool"); n != 1 {
		t.Errorf("the reason was recorded %d times, want once", n)
	}
	w.poolGone.Store(false)
	changed := w.settings()
	changed.Refs = []string{"refs/heads/"}
	w.do(t, func(ctx context.Context, u *work.Unit) error {
		_, err := w.h.UpdateMirror(ctx, u, w.repo.ID, m.ID, changed)
		return err
	})
	if back := w.read(t, m.ID); back.State != git.MirrorQueued {
		t.Errorf("a mirror given a pool again: %+v", back)
	}
}

func countKind(kinds []string, kind string) int {
	n := 0
	for _, k := range kinds {
		if k == kind {
			n++
		}
	}
	return n
}

// held is what the Station is told of the push it holds next.
func (w *mirrorWorld) held(t *testing.T) (git.MirrorPushHeld, uuid.UUID, int64) {
	t.Helper()
	item, fence := w.claim(t)
	var held git.MirrorPushHeld
	if err := w.asStation(t, func(ctx context.Context, u *work.Unit) (err error) {
		held, err = w.h.Held(ctx, u, item, fence)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return held, item, fence
}

// A mirror that prunes has pruned only a target it pushed to before: a change of its address or its refs makes the next push the first to
// the new target, which never prunes.
func TestAChangedTargetOrRefsIsNotPrunedOnItsFirstPush(t *testing.T) {
	for name, change := range map[string]func(*git.MirrorSettings){
		"address": func(s *git.MirrorSettings) { s.URL = "https://github.com/example/other.git" },
		"refs":    func(s *git.MirrorSettings) { s.Refs = []string{"refs/heads/"} },
	} {
		w := newMirrorWorld(t)
		s := w.settings()
		s.Prune = git.PruneOn
		m := w.create(t, s)
		_, item, fence := w.held(t)
		w.finish(t, item, fence, stations.OutcomeSucceeded, "ok")
		w.do(t, func(ctx context.Context, u *work.Unit) error {
			_, err := w.h.SyncMirror(ctx, u, w.repo.ID, m.ID)
			return err
		})
		again, item, fence := w.held(t)
		if !again.Prune {
			t.Fatalf("%s: the second push of an unchanged mirror does not prune", name)
		}
		w.finish(t, item, fence, stations.OutcomeSucceeded, "ok")
		changed := s
		change(&changed)
		w.do(t, func(ctx context.Context, u *work.Unit) error {
			_, err := w.h.UpdateMirror(ctx, u, w.repo.ID, m.ID, changed)
			return err
		})
		var held git.MirrorPushHeld
		held, item, fence = w.held(t)
		if held.Prune {
			t.Errorf("%s: the first push to the new target prunes", name)
		}
		w.finish(t, item, fence, stations.OutcomeSucceeded, "ok")
		w.do(t, func(ctx context.Context, u *work.Unit) error {
			_, err := w.h.SyncMirror(ctx, u, w.repo.ID, m.ID)
			return err
		})
		if held, _, _ := w.held(t); !held.Prune {
			t.Errorf("%s: the second push to the new target does not prune", name)
		}
	}
}

// A push that can never be made, because the installation has no address to read the repository from, is not retried every hour for ever:
// the mirror rests, the reason is recorded once, and a person's push on purpose is what makes it due again.
func TestAMirrorThatHasNoSourceRestsAndRecordsItOnce(t *testing.T) {
	w := newMirrorWorld(t)
	m := w.create(t, w.settings())
	item, fence := w.claim(t)
	w.finish(t, item, fence, stations.OutcomeFailed, "no_source")
	got := w.read(t, m.ID)
	if got.State != git.MirrorNoSource || got.LastResult != "no_source" || got.NextDueAt != nil || got.Attempts != 0 {
		t.Fatalf("after the result no_source: %+v", got)
	}
	if w.jobs.has(git.KindMirrorRetry) {
		t.Error("a retry was queued for a push that no retry can make")
	}
	w.push(t) // a push to the repository does not queue it again: the Station would only say the same
	if again := w.read(t, m.ID); again.State != git.MirrorNoSource {
		t.Errorf("after a push to the repository: %+v", again)
	}
	if n := countKind(w.kindsOf("git.push_mirror_no_source"), "git.push_mirror_no_source"); n != 1 {
		t.Errorf("the reason was recorded %d times, want once", n)
	}
}

// A Station that has read what to push has begun the item: it is never handed back to another Station, so a Station that lost its lease
// cannot be followed by one that pushes older refs over newer ones.
func TestTheItemOfAMirrorIsBegunWhenTheStationReadsIt(t *testing.T) {
	w := newMirrorWorld(t)
	w.create(t, w.settings())
	_, item, fence := w.held(t)
	if err := w.fx.TryRelease(t, w.st, item, fence); !errors.Is(err, stations.ErrBegun) {
		t.Errorf("handing back an item that was read: %v, want ErrBegun", err)
	}
	var again git.MirrorPushHeld
	if err := w.asStation(t, func(ctx context.Context, u *work.Unit) (err error) {
		again, err = w.h.Held(ctx, u, item, fence)
		return err
	}); err != nil || again.Mirror == "" {
		t.Errorf("a second read of the same item under the same fence: %+v %v", again, err)
	}
}

// freshWhenAsked is an authenticator whose caller has asserted a passkey just now when the request says so.
type freshWhenAsked struct{}

func (freshWhenAsked) Authenticate(ctx context.Context, r *http.Request) (api.Principal, error) {
	p, err := anyone{}.Authenticate(ctx, r)
	if err == nil && r.Header.Get("X-Test-Fresh") == "yes" {
		p.AuthTime = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC).Add(-time.Minute) // a minute before the clock of the test server
	}
	if err == nil && r.Header.Get("X-Test-Provider") == "yes" { // the proof was an identity provider's word
		p.Provider = uuid.New()
	}
	return p, err
}

// A name or a private address inside a network is refused as a target unless a person chose it on purpose, with a passkey asserted in the
// last five minutes; loopback and link-local addresses are refused whatever was chosen.
func TestAMirrorMayPushInsideANetworkOnlyOnPurposeAndWithAFreshPasskey(t *testing.T) {
	w := newMirrorServerWorld(t, func(c *api.Config) { c.Authenticator = freshWhenAsked{} })
	expect(t, "create a repository", w.call(t, "POST", "/repositories", `{"name":"payments"}`, "Idempotency-Key", key()), 201)
	pool := uuid.NewString()
	body := func(url string, internal bool) string {
		return fmt.Sprintf(`{"url":%q,"credential_ref":{"store":"vault","key":"k"},"pool":%q,"allow_internal":%v}`, url, pool, internal)
	}
	const inside = "https://git.corp.internal/o/r.git"
	post := func(b string, h ...string) answer {
		return w.call(t, "POST", "/repositories/payments/mirrors", b, append([]string{"Idempotency-Key", key()}, h...)...)
	}
	expect(t, "an internal name, not chosen", post(body(inside, false), "X-Test-Fresh", "yes"), 422)
	if a := post(body(inside, true)); a.status != 401 || fmt.Sprint(a.body["code"]) != "step_up_required" {
		t.Errorf("chosen with no fresh passkey: %d %v, want 401 step_up_required", a.status, a.body)
	}
	expect(t, "chosen with a fresh passkey", post(body(inside, true), "X-Test-Fresh", "yes"), 201, "allow_internal", "true", "url", inside)
	expect(t, "a private address, chosen", post(body("https://10.1.2.3/o/r.git", true), "X-Test-Fresh", "yes"), 201)
	expect(t, "loopback, chosen", post(body("https://127.0.0.1/o/r.git", true), "X-Test-Fresh", "yes"), 422)
	expect(t, "link-local, chosen", post(body("https://169.254.169.254/o/r.git", true), "X-Test-Fresh", "yes"), 422)
	expect(t, "a public name needs no choice", post(body("https://github.com/o/r.git", false), "X-Test-Fresh", "yes"), 201)
}

// Making a mirror, sending it or its credential elsewhere, giving it more refs and enabling it again need a fresh passkey; stopping one,
// giving it fewer refs and changing how it copies never do.
func TestAMirrorIsSentElsewhereWithAFreshPasskeyAndStoppedWithout(t *testing.T) {
	w := newMirrorServerWorld(t)
	expect(t, "create a repository", w.call(t, "POST", "/repositories", `{"name":"payments"}`, "Idempotency-Key", key()), 201)
	pool := uuid.NewString()
	body := func(url, credential, more string) string {
		return fmt.Sprintf(`{"url":%q,"credential_ref":{"store":"vault","key":%q},"pool":%q%s}`, url, credential, pool, more)
	}
	const here, there, inside = "https://github.com/o/r.git", "https://git.example.net/o/r.git", "https://git.corp.internal/o/r.git"
	refused := func(what string, a answer) {
		t.Helper()
		if a.status != 401 || fmt.Sprint(a.body["code"]) != "step_up_required" {
			t.Errorf("%s with no fresh passkey: %d %v, want 401 step_up_required", what, a.status, a.body)
		}
	}
	refused("making a mirror", w.call(t, "POST", "/repositories/payments/mirrors", body(here, "k", ""), "Idempotency-Key", key()))
	provider := []string{"X-Test-Fresh", "yes", "X-Test-Provider", "yes"}
	refused("making a mirror, by the word of a provider,", w.call(t, "POST", "/repositories/payments/mirrors", body(here, "k", ""), append([]string{"Idempotency-Key", key()}, provider...)...))
	made := w.call(t, "POST", "/repositories/payments/mirrors", body(here, "k", ""), "Idempotency-Key", key(), "X-Test-Fresh", "yes")
	expect(t, "making a mirror", made, 201)
	change := func(b string, h ...string) answer {
		return w.call(t, "PATCH", "/repositories/payments/mirrors/"+fmt.Sprint(made.body["id"]), b, append([]string{"Idempotency-Key", key()}, h...)...)
	}
	refused("another address", change(body(there, "k", "")))
	refused("another address, by the word of a provider,", change(body(there, "k", ""), provider...))
	expect(t, "an address no mirror takes is refused before a passkey is asked for", change(body("https://127.0.0.1/o/r.git", "k", "")), 422)
	refused("another credential", change(body(here, "other", "")))
	refused("another pool", change(strings.Replace(body(here, "k", ""), pool, uuid.NewString(), 1)))
	refused("another address, stopped at once", change(body(there, "k", `,"enabled":false`)))
	refused("the choice of the inside", change(body(here, "k", `,"allow_internal":true`)))
	kept := w.call(t, "GET", "/repositories/payments/mirrors/"+fmt.Sprint(made.body["id"]), "")
	expect(t, "nothing changed", kept, 200, "url", here, "pool", pool)
	if kept.body["allow_internal"] != nil {
		t.Errorf("a refused change took the choice of the inside: %v", kept.body)
	}
	expect(t, "stopping it", change(body(here, "k", `,"enabled":false`)), 200, "enabled", "false")
	refused("starting it again", change(body(here, "k", `,"enabled":true`)))
	expect(t, "starting it again with a passkey", change(body(here, "k", `,"enabled":true`), "X-Test-Fresh", "yes"), 200, "enabled", "true")
	expect(t, "fewer refs", change(body(here, "k", `,"refs":["refs/heads/release/"]`)), 200, "url", here)
	refused("other refs", change(body(here, "k", `,"refs":["refs/tags/"]`)))
	refused("wider refs", change(body(here, "k", `,"refs":["refs/heads/"]`)))
	refused("no refs named, which is all of them", change(body(here, "k", "")))
	expect(t, "wider refs with a passkey", change(body(here, "k", `,"refs":["refs/heads/","refs/tags/","refs/notes/"]`), "X-Test-Fresh", "yes"), 200, "url", here)
	expect(t, "an address inside", change(body(inside, "k", `,"allow_internal":true`), "X-Test-Fresh", "yes"), 200, "url", inside)
	expect(t, "stopping a mirror to the inside", change(body(inside, "k", `,"allow_internal":true,"enabled":false`)), 200, "enabled", "false")
	refused("starting a mirror to the inside", change(body(inside, "k", `,"allow_internal":true`)))
}

// Whatever is chosen, a mirror never pushes to this machine or to a cloud's metadata service, by name or by address; and a private address
// is allowed only when chosen.
func TestNoChoiceAllowsLoopbackOrAMetadataServiceAndAPrivateAddressNeedsTheChoice(t *testing.T) {
	w := newMirrorServerWorld(t, func(c *api.Config) { c.Authenticator = freshWhenAsked{} })
	expect(t, "create a repository", w.call(t, "POST", "/repositories", `{"name":"payments"}`, "Idempotency-Key", key()), 201)
	pool := uuid.NewString()
	post := func(url string, internal bool) answer {
		body := fmt.Sprintf(`{"url":%q,"credential_ref":{"store":"vault","key":"k"},"pool":%q,"allow_internal":%v}`, url, pool, internal)
		return w.call(t, "POST", "/repositories/payments/mirrors", body, "Idempotency-Key", key(), "X-Test-Fresh", "yes")
	}
	for _, refused := range []string{"https://localhost/o/r.git", "https://git.localhost/o/r.git", "https://metadata.google.internal/o/r.git", "https://metadata/o/r.git",
		"https://instance-data/o/r.git", "https://127.0.0.1/o/r.git", "https://[::1]/o/r.git", "https://169.254.169.254/o/r.git", "https://[fd00:ec2::254]/o/r.git",
		"https://100.100.100.200/o/r.git", "https://0.0.0.0/o/r.git", "https://224.0.0.1/o/r.git"} {
		expect(t, refused+" even when chosen", post(refused, true), 422)
	}
	for _, allowed := range []string{"https://10.1.2.3/o/r.git", "https://[fd12::7]/o/r.git", "https://100.64.1.1/o/r.git", "https://git.corp.internal/o/r.git"} {
		expect(t, allowed+" not chosen", post(allowed, false), 422)
		expect(t, allowed+" chosen", post(allowed, true), 201)
	}
}

// The Station is told the mirror's own choice about inside addresses, so it can require both that and its own list.
func TestAStationIsToldWhetherTheMirrorChoseAnInsideTarget(t *testing.T) {
	for _, chosen := range []bool{false, true} {
		w := newMirrorWorld(t)
		s := w.settings()
		if chosen {
			s.URL, s.AllowInternal = "https://git.corp.internal/o/r.git", true
		}
		w.create(t, s)
		held, _, _ := w.held(t)
		if held.AllowInternal != chosen {
			t.Errorf("chosen %v: the Station is told %v", chosen, held.AllowInternal)
		}
	}
}

// The ledger says where a mirror sent the repository before a change, and that another credential was named; the credential is in none.
func TestTheEntryOfAChangedMirrorSaysWhereItWentBefore(t *testing.T) {
	w := newMirrorWorld(t)
	was := w.settings()
	was.Refs = git.DefaultMirrorRefs()[:1]
	m := w.create(t, was)
	if got := w.lastFacts(t, "git.push_mirror_created"); !strings.Contains(got, was.Credential.Key) {
		t.Errorf("the entry of the making names no credential: %s", got)
	}
	is := was
	is.URL, is.Credential.Key = "https://git.example.net/o/r.git", "another/key"
	is.Refs = git.DefaultMirrorRefs()
	w.do(t, func(ctx context.Context, u *work.Unit) error {
		_, err := w.h.UpdateMirror(ctx, u, m.Repository, m.ID, is)
		return err
	})
	got := w.lastFacts(t, "git.push_mirror_changed")
	for _, want := range []string{
		was.URL, is.URL, was.Pool.String(), "another/key", "credential_changed",
		`"old_refs":"refs/heads/"`, `"refs":"refs/heads/ refs/tags/ refs/notes/"`, `"refs_widened":true`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("the entry of the change does not say %q: %s", want, got)
		}
	}
}
