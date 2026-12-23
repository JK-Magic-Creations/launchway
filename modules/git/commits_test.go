package git_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/actortest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/crypttest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/git"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitdb"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitview"
)

// fakeWriter is the part of the fake Git that makes a commit of files: it answers what a test set and keeps what it was asked.
type fakeWriter struct {
	prepared   gitview.Prepared
	prepareErr error
	// preparing, when set, is run while the commit is put together, and publishing when Git was given it.
	preparing, publishing func(ctx context.Context)
	published             gitview.Published
	publishErr            error
	holdsIt               bool
	holdsErr              error
	lastWrite             gitview.Write
	// merged is what a merge is put together to, mergeErr why it cannot be, and lastMerge what was asked for.
	merged    gitview.Prepared
	mergeErr  error
	lastMerge gitview.Merge
}

func (f *fakeBrowser) PrepareWrite(ctx context.Context, c gitview.Caller, w gitview.Write) (gitview.Prepared, error) {
	var wait func(context.Context)
	f.note("prepare", c, func() { f.lastWrite, wait = w, f.preparing })
	if wait != nil {
		wait(ctx)
	}
	return f.prepared, f.prepareErr
}

func (f *fakeBrowser) PrepareMerge(ctx context.Context, c gitview.Caller, m gitview.Merge) (gitview.Prepared, error) {
	f.note("merge", c, func() { f.lastMerge = m })
	if f.preparing != nil {
		f.preparing(ctx)
	}
	return f.merged, f.mergeErr
}

func (f *fakeBrowser) PublishWrite(ctx context.Context, c gitview.Caller, _ gitview.Prepared) (gitview.Published, error) {
	f.note("publish", c)
	if f.publishing != nil {
		f.publishing(ctx)
	}
	return f.published, f.publishErr
}

func (f *fakeBrowser) Holds(_ context.Context, c gitview.Caller, _, _ string) (bool, error) {
	f.note("holds", c)
	return f.holdsIt, f.holdsErr
}

func (f *fakeBrowser) times(name string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return countStrings(f.calls, name)
}

func countStrings(all []string, want string) int {
	n := 0
	for _, s := range all {
		if s == want {
			n++
		}
	}
	return n
}

// commitWorld is a server whose Git makes the commit made of the branch topic.
type commitWorld struct {
	*heldServer
	rights *rights
}

// rights answers what the caller holds: everything, but for what a test set. It is asked once the unit of the request is over, when no
// connection to the database is held.
type rights struct {
	t    *testing.T
	org  string
	mu   sync.Mutex
	says map[string]func() (bool, error)
}

func (r *rights) answer(permission string, holds bool, err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.says[permission] = func() (bool, error) { return holds, err }
}

func (r *rights) ask(_ context.Context, who entry.Actor, organization, permission string) (bool, error) {
	if who.Ref != ann || organization != r.org {
		r.t.Errorf("%s was asked for %+v in %q", permission, who, organization)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if say := r.says[permission]; say != nil {
		return say()
	}
	return true, nil
}

const (
	saving     = `{"branch":"topic","base":"` + tipSource + `","title":"Change a","body":"Why it is so.","changes":[{"action":"update","path":"a.txt","text":"SECRET-TEXT"}]}`
	savingPull = `{"branch":"topic","base":"` + tipSource + `","title":"Change a","changes":[{"action":"update","path":"a.txt","text":"two"}],"pull_request":{"target_branch":"trunk"}}`
)

func newCommitWorld(t *testing.T) commitWorld {
	t.Helper()
	s := newHeldServer(t)
	s.fb.prepared = gitview.Prepared{Ref: "refs/heads/topic", Old: tipSource, Commit: hex("c"), Parent: tipSource}
	s.fb.published = gitview.Published{Changed: []string{"a.txt"}, ChangedKnown: true}
	r := &rights{t: t, org: s.w.scope.Organization().Slug(), says: map[string]func() (bool, error){}}
	s.h.SetHoldsForTest(r.ask)
	return commitWorld{s, r}
}

func (w commitWorld) save(t *testing.T, body string) answer {
	t.Helper()
	return w.w.call(t, "PUT", "/repositories/payments/commits", body)
}

// entries are the facts of the entries of a kind, of the API's units and of the jobs'.
func (w commitWorld) entries(t *testing.T, kind entry.Kind) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, r := range append(w.w.rec.Entries(), w.rec.Entries()...) {
		if r.Kind != kind {
			continue
		}
		facts := map[string]any{}
		if err := json.Unmarshal(r.Facts, &facts); err != nil {
			t.Fatal(err)
		}
		out = append(out, facts)
	}
	return out
}

// intents are the commits that are not recorded, of those whose job was queued.
func (w commitWorld) intents(t *testing.T) []gitdb.GitCommitIntent {
	t.Helper()
	return slices.DeleteFunc(w.rows(t), func(in gitdb.GitCommitIntent) bool { return in.RecordedAt != nil })
}

// rows are the intents that are there, recorded or not.
func (w commitWorld) rows(t *testing.T) []gitdb.GitCommitIntent {
	t.Helper()
	var out []gitdb.GitCommitIntent
	seen := map[string]bool{}
	for _, raw := range w.q.payloads(t, git.KindCommitSettle) {
		var p struct {
			Intent uuid.UUID `json:"intent"`
		}
		if err := json.Unmarshal(raw, &p); err != nil {
			t.Fatal(err)
		}
		if seen[p.Intent.String()] {
			continue
		}
		seen[p.Intent.String()] = true
		if err := w.units.Do(actortest.User(t.Context(), ann, uuid.New()), w.w.scope, true, func(ctx context.Context, u *work.Unit) error {
			row, err := gitdb.New(u.Tx()).GetCommitIntent(ctx, gitdb.GetCommitIntentParams{OrgID: u.Organization(), ID: p.Intent})
			if err == nil {
				out = append(out, row)
			}
			if tenancy.IsNoRows(err) {
				return nil
			}
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	return out
}

// settle runs the last job that settles a commit, in a unit of the system.
func (w commitWorld) settle(t *testing.T) {
	t.Helper()
	raws := w.q.payloads(t, git.KindCommitSettle)
	if len(raws) == 0 {
		t.Fatal("no job settles the commit")
	}
	w.settleWith(t, raws[len(raws)-1])
}

func (w commitWorld) settleWith(t *testing.T, raw []byte) {
	t.Helper()
	write, err := w.h.SettleCommit(t.Context(), w.w.scope.Organization().ID(), raw)
	if err != nil {
		t.Fatal(err)
	}
	if err = w.units.Do(actortest.Job(t.Context(), git.KindCommitSettle, uuid.New()), w.w.scope, false, write); err != nil {
		t.Fatal(err)
	}
}

// signalOf is the one signal of a moved ref that was sent since the last look.
func (w commitWorld) signalOf(t *testing.T) git.RefUpdatedSignal {
	t.Helper()
	sent := w.events.take()
	if len(sent) != 1 {
		t.Fatalf("%d signals of a moved ref, want 1", len(sent))
	}
	var body struct {
		Payload git.RefUpdatedSignal `json:"payload"`
	}
	if err := json.Unmarshal(sent[0], &body); err != nil {
		t.Fatal(err)
	}
	return body.Payload
}

// A commit of files is recorded as the push it is: one entry of the moved ref, one signal in the name of the one who made it with what they
// hold, and nothing left to settle.
func TestACommitOfFilesIsRecordedAsThePushItIs(t *testing.T) {
	w := newCommitWorld(t)
	w.rights.says["git.push"] = func() (bool, error) {
		if n := len(w.intents(t)); n != 1 { // another connection sees the intent once the first unit is over
			t.Errorf("the right to push is asked for with %d intents written, want 1", n)
		}
		return true, nil
	}
	made := w.save(t, saving)
	expect(t, "the commit", made, 201, "commit", hex("c"), "parent", tipSource, "branch", "topic", "base_moved", "false", "repeated", "false")
	if made.body["pull_request"] != nil {
		t.Errorf("a pull request nobody asked for: %v", made.body)
	}
	got := w.entries(t, git.KindPushRefUpdated)
	if len(got) != 1 || got[0]["old"] != tipSource || got[0]["new"] != hex("c") || got[0]["way"] != entry.ViaToken || got[0]["by"] != nil {
		t.Errorf("the entries of the push: %v", got)
	}
	ev := w.signalOf(t)
	if ev.Ref != "refs/heads/topic" || ev.New != hex("c") || ev.Pusher != ann || !slices.Equal(ev.Changed, []string{"a.txt"}) || !slices.Equal(ev.Holds, []string{"pipelines.run"}) || ev.Order < 1 {
		t.Errorf("the signal: %+v", ev)
	}
	if n := len(w.intents(t)); n != 0 {
		t.Errorf("%d commits are left to record", n)
	}
	w.settlesToOneRecord(t)
}

// settlesToOneRecord runs the job of a commit Git holds, and wants one entry of the push and no intent afterwards.
func (w commitWorld) settlesToOneRecord(t *testing.T) {
	t.Helper()
	w.fb.holdsIt = true
	w.settle(t)
	if got := w.entries(t, git.KindPushRefUpdated); len(got) != 1 || len(w.rows(t)) != 0 {
		t.Errorf("after the job: %d intents, entries %v", len(w.rows(t)), got)
	}
}

// Git is given the caller's message, what they read and who they are.
func TestGitIsGivenTheMessageTheBaseAndThePersonOfACommit(t *testing.T) {
	w := newCommitWorld(t)
	expect(t, "the commit", w.save(t, saving), 201)
	gave := w.fb.lastWrite
	if gave.Message != "Change a\n\nWhy it is so.\n" || gave.Base != tipSource || !strings.HasPrefix(gave.By.Address, ann.String()+"@users.noreply.") || gave.By.Name != "Member "+ann.String()[:8] {
		t.Errorf("Git was given %+v", gave)
	}
}

// The row of a commit that is not recorded and the payload of its job hold no text, no path and no message.
func TestWhatIsKeptOfACommitUntilItIsRecordedHoldsNoFileText(t *testing.T) {
	w := newCommitWorld(t)
	w.fb.publishErr = gitview.ErrUnknown
	expect(t, "the commit", w.save(t, saving), 503)
	row := fmt.Sprintf("%+v", w.intents(t))
	for _, kept := range []string{row, string(w.q.payloads(t, git.KindCommitSettle)[0])} {
		if !strings.Contains(kept, hex("c")) || strings.Contains(kept, "SECRET-TEXT") || strings.Contains(kept, "a.txt") || strings.Contains(kept, "Change a") {
			t.Errorf("what is kept: %s", kept)
		}
	}
}

// With a pull request asked for, one is opened at the commit in the same answer; a branch that has one open is answered with its number.
func TestACommitOfFilesOpensThePullRequestAskedForOrNamesTheOneThatIsOpen(t *testing.T) {
	w := newCommitWorld(t)
	w.fb.publishing = func(context.Context) { w.fb.setTip("topic", hex("c")) }
	made := w.save(t, savingPull)
	expect(t, "the commit", made, 201)
	if pr := object(t, made.body["pull_request"]); pr["number"] != float64(1) || pr["problem"] != nil {
		t.Fatalf("the pull request: %v", pr)
	}
	expect(t, "the pull request", w.w.call(t, "GET", "/repositories/payments/pulls/1", ""), 200, "title", "Change a", "head", hex("c"), "base", tipTarget, "source_branch", "topic")
	if made.etag != "" {
		t.Errorf("the answer carries the version of the pull request: %s", made.etag)
	}
	w.fb.prepared = gitview.Prepared{Ref: "refs/heads/topic", Old: hex("c"), Commit: hex("d"), Parent: hex("c")}
	again := w.save(t, savingPull)
	expect(t, "the next commit", again, 201, "commit", hex("d"))
	if pr := object(t, again.body["pull_request"]); pr["number"] != float64(1) {
		t.Errorf("the pull request that is open: %v", pr)
	}
}

// A pull request that cannot be opened once the commit is made costs the commit nothing: it is recorded, and the answer says why there is none.
func TestAPullRequestThatCannotBeOpenedCostsTheCommitNothing(t *testing.T) {
	w := newCommitWorld(t)
	w.fb.compareErr = gitview.ErrBusy
	made := w.save(t, savingPull)
	expect(t, "the commit", made, 201)
	if pr := object(t, made.body["pull_request"]); pr["number"] != nil || !strings.Contains(fmt.Sprint(pr["problem"]), "not opened") {
		t.Errorf("the pull request: %v", pr)
	}
	if got := w.entries(t, git.KindPushRefUpdated); len(got) != 1 {
		t.Errorf("the entries of the push: %v", got)
	}
}

// What can be seen to fail is refused before Git is asked for anything.
func TestACommitThatCannotEndWellIsRefusedBeforeGitIsAsked(t *testing.T) {
	w := newCommitWorld(t)
	edit := `"changes":[{"action":"update","path":"a.txt","text":"x"}]`
	for name, c := range map[string]struct{ body, says string }{
		"a title of two lines":           {`{"branch":"topic","title":"a\nb",` + edit + `}`, "one line"},
		"a title of spaces":              {`{"branch":"topic","title":"  ",` + edit + `}`, "one line"},
		"a branch git refuses":           {`{"branch":"topic","new_branch":"a..b","title":"a",` + edit + `}`, "contains"},
		"a pull request onto itself":     {`{"branch":"topic","title":"a",` + edit + `,"pull_request":{"target_branch":"topic"}}`, "two different branches"},
		"a pull request to no branch":    {`{"branch":"topic","title":"a",` + edit + `,"pull_request":{"target_branch":"nowhere"}}`, "nowhere"},
		"a pull request to a wrong name": {`{"branch":"topic","title":"a",` + edit + `,"pull_request":{"target_branch":"a..b"}}`, "contains"},
	} {
		a := w.save(t, c.body)
		if a.status != 422 || !strings.Contains(fmt.Sprint(a.body["detail"]), c.says) {
			t.Errorf("%s: %d %v", name, a.status, a.body)
		}
	}
	repo := w.w.call(t, "GET", "/repositories/payments", "")
	expect(t, "archive", w.w.call(t, "PATCH", "/repositories/payments", `{"archived":true}`, "If-Match", repo.etag, "Idempotency-Key", key()), 200)
	expect(t, "an archived repository", w.save(t, saving), 409, "detail~", "archived")
	expect(t, "no such repository", w.w.call(t, "PUT", "/repositories/nothing/commits", saving), 404)
	if n := w.fb.times("prepare"); n != 0 {
		t.Errorf("Git was asked for %d commits", n)
	}
}

// A rule of the refs that refuses a push refuses the commit in the same words, before Git is given it, and the refusal is on the trail.
func TestARuleOfTheRefsRefusesACommitAsItRefusesAPush(t *testing.T) {
	w := newCommitWorld(t)
	w.fb.prepared.Ref, w.fb.prepared.Old, w.fb.prepared.Commit = "refs/heads/topic", tipSource, hex("c")
	if err := w.units.Do(actortest.User(t.Context(), ann, uuid.New()), w.w.scope, false, func(ctx context.Context, u *work.Unit) error {
		if err := seedRefRule(ctx, gitdb.New(u.Tx()), u.Organization(), &w.repo, "refs/heads/topic"); err != nil {
			return err
		}
		return u.Record(ctx, entry.Entry{Kind: git.KindRefRuleCreated, Target: entry.Ref{Kind: git.TargetRefRule, ID: uuid.New()}, Facts: map[string]any{}})
	}); err != nil {
		t.Fatal(err)
	}
	a := w.save(t, saving)
	expect(t, "the commit", a, 422, "detail~", "topic")
	if n := w.fb.times("publish"); n != 0 {
		t.Error("Git was given the commit")
	}
	if got := w.entries(t, git.KindPushRefused); len(got) != 1 {
		t.Errorf("the entries of the refusal: %v", got)
	}
	if n := len(w.intents(t)); n != 0 || w.q.has(git.KindCommitSettle) {
		t.Errorf("%d commits are left to record", n)
	}
}

// A conflict says where the branch is and which of the files changed, each at its place in the request, and writes nothing.
func TestAConflictNamesTheTipAndTheFilesThatChanged(t *testing.T) {
	w := newCommitWorld(t)
	w.fb.prepareErr = &gitview.Conflict{Branch: "topic", Tip: hex("e"), Detail: "a.txt changed since it was read. Nothing was written",
		Files: []gitview.MovedFile{{Path: "a.txt", Blob: hex("b")}, {Path: "old.txt"}}}
	a := w.save(t, `{"branch":"topic","base":"`+tipSource+`","title":"a","changes":[{"action":"add","path":"n.txt","text":"n"},{"action":"update","path":"a.txt","text":"x"},{"action":"rename","from":"old.txt","path":"new.txt"}]}`)
	expect(t, "the conflict", a, 409, "detail~", "A.txt changed")
	want := map[string]string{"/base": hex("e"), "/changes/1": hex("b"), "/changes/2": "not there"}
	got, ok := a.body["violations"].([]any)
	if !ok || len(got) != len(want) {
		t.Fatalf("the violations: %v", a.body)
	}
	for _, v := range got {
		o := object(t, v)
		if says := want[fmt.Sprint(o["pointer"])]; says == "" || !strings.Contains(fmt.Sprint(o["message"]), says) {
			t.Errorf("a violation: %v", o)
		}
	}
	if len(w.entries(t, git.KindPushRefUpdated)) != 0 || len(w.intents(t)) != 0 {
		t.Error("something was written")
	}
	w.fb.prepareErr = gitview.ErrBusy
	expect(t, "a busy server", w.save(t, saving), 503, "detail~", "Try again")
}

// A commit Git took and whose request ended there (the server stopped, or Git said nothing) is recorded by the job, once, for the one who made
// it, and the entry says that the pull request that was asked for was not opened. What the one who made it held then is not known to the job,
// and the signal says so.
func TestACommitWhoseRequestEndedIsRecordedByTheJobForTheOneWhoMadeIt(t *testing.T) {
	w := newCommitWorld(t)
	w.fb.publishErr = gitview.ErrUnknown
	expect(t, "the commit", w.save(t, savingPull), 503, "detail~", "Send the same request again")
	if n := len(w.intents(t)); n != 1 {
		t.Fatalf("%d commits are left to record, want 1", n)
	}
	w.fb.holdsIt = true
	w.settle(t)
	w.settle(t)
	got := w.entries(t, git.KindPushRefUpdated)
	if len(got) != 1 || got[0]["by"] != ann.String() || got[0]["by_kind"] != "person" || !flag(got[0]["pull_not_opened"]) || got[0]["way"] != entry.ViaToken || got[0]["new"] != hex("c") {
		t.Errorf("the entries of the push: %v", got)
	}
	if ev := w.signalOf(t); ev.Pusher != ann || ev.PusherKind != "person" || ev.ChangedKnown || !ev.HoldsUnknown || len(ev.Holds) != 0 {
		t.Errorf("the signal: %+v", ev)
	}
	if n := len(w.intents(t)); n != 0 {
		t.Errorf("%d commits are left to record", n)
	}
}

// realHolds is the fake Git of a commitWorld whose branches are those of a real one.
type realHolds struct {
	*fakeBrowser
	real git.Writer
}

func (r realHolds) Holds(ctx context.Context, c gitview.Caller, ref, commit string) (bool, error) {
	return r.real.Holds(ctx, c, ref, commit)
}

// A commit whose record failed is recorded by the job also when somebody pushed after it, whatever space the name of the branch holds.
func TestACommitThatWasPushedAfterIsRecordedOnABranchWithASpaceThatIsNotASCII(t *testing.T) {
	for _, branch := range []string{"topic", "topic\u00a0x", "topic\u3000x"} {
		w := newCommitWorld(t)
		srv, r := realGit(t, w.w.scope.Organization().ID(), w.repo, gitProcess{})
		w.h.SetBrowserForTest(realHolds{w.fb, srv})
		made := r.commit(t, "made here")
		r.run(t, "update-ref", "refs/heads/"+branch, r.commit(t, "pushed after", made))
		w.fb.prepared.Ref, w.fb.prepared.Commit, w.fb.publishErr = "refs/heads/"+branch, made, gitview.ErrUnknown
		expect(t, "the commit", w.save(t, strings.Replace(saving, `"topic"`, strconv.Quote(branch), 1)), 503)
		w.settle(t)
		if got := w.entries(t, git.KindPushRefUpdated); len(got) != 1 || got[0]["new"] != made || got[0]["ref_1"] != base64.RawURLEncoding.EncodeToString([]byte("refs/heads/"+branch)) {
			t.Errorf("the entries of the commit on %q: %v", branch, got)
		}
	}
}

// A commit Git never made leaves no entry: the job lets the intent go.
func TestACommitGitNeverMadeIsLetGoByTheJob(t *testing.T) {
	w := newCommitWorld(t)
	w.fb.publishErr = &gitview.Conflict{Branch: "topic", Tip: hex("e"), Detail: "topic moved meanwhile. Nothing was written"}
	expect(t, "the commit", w.save(t, saving), 409)
	w.settle(t)
	if n := len(w.intents(t)); n != 0 || len(w.entries(t, git.KindPushRefUpdated)) != 0 || len(w.events.take()) != 0 {
		t.Errorf("%d commits are left to record, entries %v", n, w.entries(t, git.KindPushRefUpdated))
	}
}

// While Git cannot be asked the job is queued again, counted, and after a day an entry says that it is not known whether the commit was made.
func TestACommitGitCannotBeAskedAboutIsAskedAgainForADay(t *testing.T) {
	w := newCommitWorld(t)
	w.fb.publishErr, w.fb.holdsErr = gitview.ErrUnknown, gitview.ErrBusy
	expect(t, "the commit", w.save(t, saving), 503)
	for try := 1; try <= 3; try++ {
		w.settle(t)
		raws := w.q.payloads(t, git.KindCommitSettle)
		if _, retries := orderOf(t, raws[len(raws)-1]); len(raws) != try+1 || retries != try {
			t.Fatalf("after %d tries: %d jobs, the last with %d retries", try, len(raws), retries)
		}
	}
	w.w.clk.Advance(25 * time.Hour)
	w.settle(t)
	got := w.entries(t, git.KindCommitUnsettled)
	if len(got) != 1 || got[0]["new"] != hex("c") || got[0]["by"] != ann.String() || len(w.intents(t)) != 0 || w.q.count(git.KindCommitSettle) != 4 {
		t.Errorf("after a day: %v, %d left, %d jobs", got, len(w.intents(t)), w.q.count(git.KindCommitSettle))
	}
}

// The same request sent again after an answer was lost is answered with the commit it made: it is recorded then if it was not, the pull request
// is opened, and the job finds nothing.
func TestTheSameSaveSentAgainRecordsTheCommitAndOpensThePullRequest(t *testing.T) {
	w := newCommitWorld(t)
	w.fb.publishErr = gitview.ErrUnknown
	expect(t, "the commit", w.save(t, savingPull), 503)
	w.fb.setTip("topic", hex("c"))
	w.fb.prepared.Repeated, w.fb.prepared.Old = true, hex("c")
	again := w.save(t, savingPull)
	expect(t, "the same again", again, 200, "commit", hex("c"), "repeated", "true")
	if pr := object(t, again.body["pull_request"]); pr["number"] != float64(1) {
		t.Errorf("the pull request: %v", pr)
	}
	w.fb.holdsIt = true
	w.settle(t)
	expect(t, "and again", w.save(t, savingPull), 200, "repeated", "true")
	got := w.entries(t, git.KindPushRefUpdated)
	if len(got) != 1 || got[0]["old"] != tipSource || got[0]["by"] != nil {
		t.Errorf("the entries of the push: %v", got)
	}
	if n := w.fb.times("publish"); n != 1 {
		t.Errorf("Git was given the commit %d times", n)
	}
}

// A push is recorded within its budget while Git builds the commit, while it is given the commit, and while the branches are compared: no lock
// that a push needs is held across any of them. The branch pushed to has a live pull request, so the follow of the push takes the pull lock.
func TestAPushIsRecordedWithinItsBudgetWhileEveryGitCallOfACommitIsHeld(t *testing.T) {
	w := newCommitWorld(t)
	w.withEarlierPull(t)
	a, held := w.recordedWhileHeld(t, w.git, "topic", func() answer { return w.save(t, savingPull) })
	expect(t, "the commit", a, 201)
	if held < 4 {
		t.Errorf("%d calls of Git were held, want the target's tip, the build, the push and the comparison", held)
	}
}

// While Git hangs as it builds one commit, another commit to the same repository, a push and a pull request are made and end.
func TestAnotherSaveAndAPullRequestEndWhileGitBuildsACommit(t *testing.T) {
	w := newCommitWorld(t)
	entered, held := make(chan struct{}), make(chan struct{})
	release := sync.OnceFunc(func() { close(held) })
	defer release()
	first := true
	w.fb.preparing = func(context.Context) {
		w.fb.mu.Lock()
		mine := first
		first = false
		w.fb.mu.Unlock()
		if mine {
			close(entered)
			<-held
		}
	}
	slow := make(chan answer, 1)
	go func() { slow <- w.save(t, saving) }()
	<-entered
	ended := make(chan answer, 2)
	go func() {
		ended <- w.save(t, saving)
		ended <- openPull(t, w.w, openFresh)
	}()
	limit, stop := context.WithTimeout(t.Context(), 10*time.Second)
	defer stop()
	for _, want := range []int{201, 201} {
		select {
		case a := <-ended:
			expect(t, "beside the build", a, want)
		case <-limit.Done():
			t.Fatal("a commit or a pull request waited for the build of another commit")
		}
	}
	if err := w.pushTo("other", tipSource, hex("7")); err != nil {
		t.Errorf("a push beside the build: %v", err)
	}
	release()
	expect(t, "the slow one", <-slow, 201)
}

// The one function that names a principal in a commit gives no address of a person, says what kind of principal it is, and names the member an
// agent acts for.
func TestAPrincipalIsNamedInACommitWithoutItsAddress(t *testing.T) {
	w := newCommitWorld(t)
	for kind, name := range map[entry.ActorKind]string{entry.ActorPerson: "Member", entry.ActorService: "Service account", entry.ActorAgent: "Agent"} {
		by, behalf := w.h.SignatureOf(entry.Actor{Kind: kind, Ref: robot})
		if by.Name != name+" "+robot.String()[:8] || !strings.HasPrefix(by.Address, robot.String()+"@users.noreply.") || behalf != nil {
			t.Errorf("%s: %+v, for %v", kind, by, behalf)
		}
	}
	if _, behalf := w.h.SignatureOf(entry.Actor{Kind: entry.ActorAgent, Ref: robot, OnBehalfOf: ann}); behalf == nil || behalf.Name != "Member "+ann.String()[:8] {
		t.Errorf("the member an agent acts for: %v", behalf)
	}
}

// What the pusher holds that cannot be read stops no commit, and the record says it is not known.
func TestAPermissionThatCannotBeReadStopsNoCommit(t *testing.T) {
	w := newCommitWorld(t)
	w.rights.answer("pipelines.run", false, errors.New("no answer"))
	expect(t, "the commit", w.save(t, saving), 201)
	if ev := w.signalOf(t); !ev.HoldsUnknown || len(ev.Holds) != 0 {
		t.Errorf("the signal: %+v", ev)
	}
}

// What the caller may do is asked again once the commit is put together and just before Git is given it: one who lost the right to push
// meanwhile, or the right to open the pull request that was asked for, moves no branch, and nothing of the request is left.
func TestTheRightsAreAskedForAgainJustBeforeGitIsGivenTheCommit(t *testing.T) {
	for name, c := range map[string]struct {
		permission string
		err        error
		body       string
		status     int
		says       string
	}{
		"the right to push is gone":                {"git.push", nil, saving, 404, "no such repository"},
		"the right to open a pull request is gone": {"git.pull_write", nil, savingPull, 422, "may not open"},
		"nobody can say":                           {"git.push", errors.New("no answer"), saving, 503, "Try again"},
	} {
		t.Run(name, func(t *testing.T) {
			w := newCommitWorld(t)
			w.fb.preparing = func(context.Context) { w.rights.answer(c.permission, false, c.err) }
			expect(t, "the commit", w.save(t, c.body), c.status, "detail~", c.says)
			if n := w.fb.times("publish"); n != 0 || len(w.rows(t)) != 0 || len(w.entries(t, git.KindPushRefUpdated)) != 0 {
				t.Errorf("Git was given the commit %d times, %d intents are left, entries %v", n, len(w.rows(t)), w.entries(t, git.KindPushRefUpdated))
			}
		})
	}
	w := newCommitWorld(t)
	w.fb.prepared.Repeated = true
	w.rights.answer("git.push", false, nil)
	expect(t, "a commit that is there already", w.save(t, saving), 404)
}

// The judge is asked once more right before Git is given the commit: a right to the default branch that was lost since the first time refuses
// it, with the entry of a refused push, once, and nothing left to record. A judge that cannot answer then refuses it too, and says so.
func TestTheJudgeIsAskedAgainJustBeforeGitIsGivenTheCommit(t *testing.T) {
	body := strings.Replace(saving, `"branch":"topic"`, `"branch":"trunk"`, 1)
	for name, c := range map[string]struct {
		err    error
		status int
		words  string
		kept   int
	}{
		"the right is gone":     {nil, http.StatusUnprocessableEntity, "it is the default branch", 1},
		"nobody can say so now": {errors.New("no answer"), http.StatusServiceUnavailable, "Nothing was written", 0},
	} {
		t.Run(name, func(t *testing.T) {
			w := newCommitWorld(t)
			asked := 0
			w.rights.says["git.push_default"] = func() (bool, error) {
				if asked++; asked == 1 {
					return true, nil
				}
				return false, c.err
			}
			expect(t, "the commit", w.save(t, body), c.status, "detail~", c.words)
			if asked != 2 || w.fb.times("publish") != 0 {
				t.Errorf("asked %d times, and Git was given the commit %d times", asked, w.fb.times("publish"))
			}
			if n := len(w.entries(t, git.KindPushRefused)); n != c.kept || len(w.intents(t)) != 0 {
				t.Errorf("%d refusals on the trail, want %d; %d commits are left to record", n, c.kept, len(w.intents(t)))
			}
		})
	}
}

// A repository that was archived or moved to the trash while the commit was put together takes it no more, also when it turns out that the
// commit is there already.
func TestARepositoryThatIsClosedWhileTheCommitIsPutTogetherTakesNone(t *testing.T) {
	for name, c := range map[string]struct {
		close  func(t *testing.T, w commitWorld, etag string)
		status int
	}{
		"archived": {func(t *testing.T, w commitWorld, etag string) {
			expect(t, "archive", w.w.call(t, "PATCH", "/repositories/payments", `{"archived":true}`, "If-Match", etag, "Idempotency-Key", key()), 200)
		}, 409},
		"trashed": {func(t *testing.T, w commitWorld, etag string) {
			expect(t, "trash", w.w.call(t, "DELETE", "/repositories/payments", "", "If-Match", etag, "Idempotency-Key", key()), 200)
		}, 404},
	} {
		for _, repeated := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, repeated %v", name, repeated), func(t *testing.T) {
				w := newCommitWorld(t)
				w.fb.prepared.Repeated = repeated
				etag := w.w.call(t, "GET", "/repositories/payments", "").etag
				w.fb.preparing = func(context.Context) { c.close(t, w, etag) }
				expect(t, "the commit", w.save(t, saving), c.status)
				if n := w.fb.times("publish"); n != 0 || w.q.has(git.KindCommitSettle) {
					t.Errorf("Git was given the commit %d times", n)
				}
			})
		}
	}
}

// When the server of the first of two equal requests stops after Git took its commit, the second answers with the commit and the first one's
// job records it: once, and with nothing left.
func TestTheFirstOfTwoEqualRequestsIsRecordedWhenItsServerStopped(t *testing.T) {
	w := newCommitWorld(t)
	w.fb.publishErr = gitview.ErrUnknown
	expect(t, "the first", w.save(t, saving), 503)
	w.fb.publishErr, w.fb.holdsIt = &gitview.Conflict{Branch: "topic", Tip: hex("c"), Detail: "topic moved meanwhile. Nothing was written"}, true
	expect(t, "the second", w.save(t, saving), 200, "repeated", "true")
	if n := len(w.intents(t)); n != 1 {
		t.Fatalf("%d intents are left, want the first one's", n)
	}
	for _, raw := range w.q.payloads(t, git.KindCommitSettle) {
		w.settleWith(t, raw)
	}
	if got := w.entries(t, git.KindPushRefUpdated); len(got) != 1 || len(w.rows(t)) != 0 {
		t.Errorf("entries %v, %d intents", got, len(w.rows(t)))
	}
}

// Two requests that made one commit leave one record of it, whichever way the second ended: it found no place at Git and let its own intent go,
// or it ended without a word, and its job finds that the move is recorded.
func TestTheSecondOfTwoEqualRequestsIsNeverRecorded(t *testing.T) {
	for name, publishErr := range map[string]error{"it was busy": gitview.ErrBusy, "it ended without a word": gitview.ErrUnknown} {
		t.Run(name, func(t *testing.T) {
			w := newCommitWorld(t)
			expect(t, "the first", w.save(t, saving), 201)
			w.fb.publishErr = publishErr
			expect(t, "the second", w.save(t, saving), 503)
			if left := len(w.intents(t)); (left == 1) != errors.Is(publishErr, gitview.ErrUnknown) {
				t.Errorf("%d intents of the second are left", left)
			}
			w.fb.holdsIt = true
			for _, raw := range w.q.payloads(t, git.KindCommitSettle) { // the first one's job, and the second's
				w.settleWith(t, raw)
			}
			w.settle(t) // the first one's again, which waited for the second
			if got := w.entries(t, git.KindPushRefUpdated); len(got) != 1 || len(w.events.take()) != 1 || len(w.rows(t)) != 0 {
				t.Errorf("entries %v, %d intents", got, len(w.rows(t)))
			}
		})
	}
}

// When the request that moved the branch ended before its record, the other records the move, once, and leaves nothing for the first one's job.
func TestARecordTakesTheIntentsOfEveryRequestForTheMove(t *testing.T) {
	w := newCommitWorld(t)
	w.fb.publishErr = gitview.ErrUnknown
	expect(t, "the first", w.save(t, saving), 503)
	expect(t, "the second", w.save(t, saving), 503)
	if n := len(w.intents(t)); n != 2 {
		t.Fatalf("%d intents, want 2", n)
	}
	w.fb.holdsIt = true
	for _, raw := range w.q.payloads(t, git.KindCommitSettle) {
		w.settleWith(t, raw)
	}
	if got := w.entries(t, git.KindPushRefUpdated); len(got) != 1 || len(w.rows(t)) != 0 {
		t.Errorf("entries %v, %d intents", got, len(w.rows(t)))
	}
}

// A branch that was put back takes the same commit once more. Git moved it twice, so there are two pushes, however soon the one follows the
// other, and the jobs find both recorded and leave nothing.
func TestTheSameMoveMadeTwiceIsRecordedTwice(t *testing.T) {
	w := newCommitWorld(t)
	expect(t, "the first", w.save(t, saving), 201, "repeated", "false")
	expect(t, "the second, once the branch was put back", w.save(t, saving), 201, "repeated", "false")
	w.wantRecords(t, 2)
	w.fb.holdsIt = true
	for _, raw := range w.q.payloads(t, git.KindCommitSettle) {
		w.settleWith(t, raw)
	}
	if n := w.q.count(git.KindCommitSettle); n != 2 || len(w.rows(t)) != 0 {
		t.Errorf("after the two jobs: %d jobs, %d intents", n, len(w.rows(t)))
	}
	if got := w.entries(t, git.KindPushRefUpdated); len(got) != 2 {
		t.Errorf("after the two jobs: entries %v", got)
	}
}

// wantRecords checks that the commit was recorded so many times since the last look at the signals, each time with an entry and a signal.
func (w commitWorld) wantRecords(t *testing.T, n int) {
	t.Helper()
	if got, sent := w.entries(t, git.KindPushRefUpdated), len(w.events.take()); len(got) != n || sent != n {
		t.Errorf("%d signals, entries %v, want %d of each", sent, got, n)
	}
}

// Who only finds the commit on the branch records it once for every request that may have moved it: none of them is left to be recorded by
// its own job, and none is removed before that job has looked.
func TestACommitFoundOnTheBranchIsRecordedOnceForEveryRequest(t *testing.T) {
	for name, find := range map[string]func(t *testing.T, w commitWorld){
		"the job": func(t *testing.T, w commitWorld) { w.settle(t) },
		"a request sent again": func(t *testing.T, w commitWorld) {
			w.fb.prepared.Repeated = true
			expect(t, "again", w.save(t, saving), 200, "repeated", "true")
		},
	} {
		t.Run(name, func(t *testing.T) {
			w := newCommitWorld(t)
			w.fb.publishErr, w.fb.holdsIt = gitview.ErrUnknown, true
			for range 3 {
				expect(t, "a request", w.save(t, saving), 503)
			}
			raws := w.q.payloads(t, git.KindCommitSettle)
			find(t, w)
			if left := len(w.rows(t)); len(w.intents(t)) != 0 || left < 2 {
				t.Errorf("%d intents are left, %d of them to record, want the others' and none", left, len(w.intents(t)))
			}
			w.wantRecords(t, 1)
			for _, raw := range raws {
				w.settleWith(t, raw)
			}
			if got := w.entries(t, git.KindPushRefUpdated); len(got) != 1 || len(w.rows(t)) != 0 || w.q.count(git.KindCommitSettle) != 3 {
				t.Errorf("after the jobs: entries %v, %d intents, %d jobs", got, len(w.rows(t)), w.q.count(git.KindCommitSettle))
			}
		})
	}
}

// A request whose intent the job of another request marked meanwhile, since Git took long to answer, records its commit no more.
func TestARequestWhoseIntentIsMarkedRecordsNothing(t *testing.T) {
	w := newCommitWorld(t)
	w.fb.publishErr, w.fb.holdsIt = gitview.ErrUnknown, true
	expect(t, "the first", w.save(t, saving), 503)
	first := w.q.payloads(t, git.KindCommitSettle)[0]
	job := func() { w.settleWith(t, first) }
	w.fb.publishErr, w.fb.publishing = nil, func(context.Context) { job() }
	expect(t, "the second", w.save(t, saving), 201)
	w.wantRecords(t, 1)
	w.settle(t)
	if n := len(w.rows(t)); n != 0 {
		t.Errorf("%d intents are left", n)
	}
}

// One commit can go to two branches. The intent of the one is not the other's: a request answered with the commit on another branch leaves it.
func TestTheIntentOfACommitIsTheOneOfItsBranch(t *testing.T) {
	w := newCommitWorld(t)
	w.fb.publishErr = gitview.ErrUnknown
	expect(t, "to topic", w.save(t, saving), 503)
	w.fb.prepared.Ref, w.fb.prepared.Repeated = "refs/heads/other", true
	expect(t, "to other", w.save(t, `{"branch":"other","title":"Change a","changes":[{"action":"update","path":"a.txt","text":"x"}]}`), 200)
	if n := len(w.intents(t)); n != 1 || len(w.entries(t, git.KindPushRefUpdated)) != 0 {
		t.Errorf("%d intents of topic, entries %v", n, w.entries(t, git.KindPushRefUpdated))
	}
}

// A pull request that is refused as it is written (another between the two branches was opened by a unit that had not ended) costs the commit
// nothing: its record stands, and the answer says why there is none.
func TestAPullRequestThatIsRefusedDoesNotUndoTheRecordOfTheCommit(t *testing.T) {
	w := newCommitWorld(t)
	watch := testlib.Watch(t, w.w.appURL)
	written, end := make(chan struct{}), make(chan struct{})
	beside := make(chan error, 1)
	open := func(ctx context.Context, u *work.Unit) error {
		id := uuid.New()
		_, err := gitdb.New(u.Tx()).InsertPullRequest(ctx, gitdb.InsertPullRequestParams{OrgID: u.Organization(), ID: id, RepositoryID: w.repo, Number: 99, Title: "t", BodySealed: crypttest.Envelope(),
			SourceBranch: "topic", TargetBranch: "trunk", Head: hex("1"), Base: hex("2"), MergeBase: hex("2"), AuthorActorKind: "person", AuthorPrincipal: ann, Now: u.Now()})
		close(written)
		<-end
		if err != nil {
			return err
		}
		return u.Record(ctx, entry.Entry{Kind: git.KindPullOpened, Target: entry.Ref{Kind: git.TargetPull, ID: id}, Facts: map[string]any{}})
	}
	go func() { beside <- w.units.Do(actortest.User(t.Context(), ann, uuid.New()), w.w.scope, false, open) }()
	<-written
	made := make(chan answer, 1)
	go func() { made <- w.save(t, savingPull) }()
	for !watch.LockWaiting(t.Context()) {
		select {
		case a := <-made:
			t.Fatalf("the commit ended before the other pull request: %v", a)
		default:
		}
	}
	close(end)
	if err := <-beside; err != nil {
		t.Fatal(err)
	}
	a := <-made
	expect(t, "the commit", a, 201)
	if pr := object(t, a.body["pull_request"]); pr["number"] != nil || !strings.Contains(fmt.Sprint(pr["problem"]), "already open") {
		t.Errorf("the pull request: %v", pr)
	}
	if n := len(w.entries(t, git.KindPushRefUpdated)); n != 1 {
		t.Errorf("%d entries of the push, want 1", n)
	}
}

// The line that names the member an agent acts for is the server's to write. A message that ends with one of its own is refused; a text that
// speaks of one earlier is not.
func TestAMessageThatNamesSomeoneItActsForIsRefused(t *testing.T) {
	w := newCommitWorld(t)
	body := func(text string) string {
		return fmt.Sprintf(`{"branch":"topic","title":"a","body":%q,"changes":[{"action":"update","path":"a.txt","text":"x"}]}`, text)
	}
	for _, text := range []string{"On-behalf-of: Ann <a@example.com>", "Why.\n\nSigned-off-by: A\non-behalf-of : Ann", "Why.\r\n\r\nOn-Behalf-Of: Ann\r\nX: y\r\n", "Why.\n \t\n  On-behalf-of: Ann"} {
		expect(t, text, w.save(t, body(text)), 422, "detail~", "On-behalf-of")
	}
	if n := w.fb.times("prepare"); n != 0 {
		t.Errorf("Git was asked for %d commits", n)
	}
	for _, text := range []string{"On-behalf-of: is written by the server.\n\nWhy.", "Done on behalf of: Ann"} {
		expect(t, text, w.save(t, body(text)), 201)
	}
}

// The same request sent twice at once makes one commit, which the branch takes once: the one it was refused to answers with it, records nothing
// and leaves nothing to record, as the other does that.
func TestTheSameSaveSentTwiceAtOnceIsOneCommitAndOneRecord(t *testing.T) {
	w := newCommitWorld(t)
	w.fb.publishErr, w.fb.holdsIt = &gitview.Conflict{Branch: "topic", Tip: hex("c"), Detail: "topic moved meanwhile. Nothing was written"}, true
	expect(t, "the second of the two", w.save(t, saving), 200, "commit", hex("c"), "repeated", "true")
	w.settle(t)
	if n := len(w.intents(t)); n != 0 || len(w.entries(t, git.KindPushRefUpdated)) != 0 {
		t.Errorf("%d commits are left to record, entries %v", n, w.entries(t, git.KindPushRefUpdated))
	}
}
