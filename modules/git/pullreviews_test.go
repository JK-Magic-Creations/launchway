package git_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/actortest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/recordtest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/worktest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/git"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitview"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/pulls"
)

const pullOne = "/repositories/payments/pulls/1"

// reviewers says who may review and push: everyone of the tests but those who left.
type reviewers struct {
	mu   sync.Mutex
	left map[uuid.UUID]bool
	err  error
}

func (r *reviewers) leaves(who uuid.UUID) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.left[who] = true
}

func (r *reviewers) fails(err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.err = err
}

func (r *reviewers) holds(_ context.Context, who entry.Actor, _, permission string) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	known := who.Kind == entry.ActorPerson && (who.Ref == ann || who.Ref == bob || who.Ref == cy)
	return known && (permission == git.PermissionReview || permission == "git.push") && !r.left[who.Ref], r.err
}

// reviewServer is a server with a pull request of ann (topic into trunk) where cy is the maintainer.
type reviewServer struct {
	pullServer
	who *reviewers
}

func newReviewServer(t *testing.T) reviewServer {
	t.Helper()
	var h *git.Hosting
	fb := &fakeBrowser{compare: gitview.Compare{Base: tipTarget, Head: tipSource, MergeBase: tipTarget, Ahead: 2}, tips: tipsOf("topic", "a")}
	w := newServerWorldWith(t, git.WithHostingTaken(git.Module{}, fb, &h), func(c *api.Config) { c.Authenticator = people{} })
	who := &reviewers{left: map[uuid.UUID]bool{}}
	h.SetHoldsForTest(who.holds)
	h.SetMaintainerForTest(func(_ context.Context, u *work.Unit) (bool, error) { return u.Actor().Ref == cy, nil })
	h.SetSecretsReachForTest(func(context.Context, *work.Unit, uuid.UUID, string, []string) (map[string]string, map[string]bool, error) {
		return nil, nil, nil // no run is given a secret
	})
	made := w.as(t, "ann", "POST", "/repositories", `{"name":"payments","default_branch":"trunk"}`)
	expect(t, "create", made, 201)
	repo, err := uuid.Parse(fmt.Sprint(made.body["id"]))
	if err != nil {
		t.Fatal(err)
	}
	rec := recordtest.Memory()
	if err = rec.Registry().Declare(git.Name, git.Module{}.Manifest().Records...); err != nil {
		t.Fatal(err)
	}
	events := &eventLog{}
	h.SetSignalsForTest(events)
	s := reviewServer{pullServer{w: w, fb: fb, h: h, repo: repo, units: worktest.Units{Module: git.Name, Recorder: rec, Checker: w.units, Clock: w.clk}, rec: rec, events: events}, who}
	expect(t, "ann opens", w.as(t, "ann", "POST", "/repositories/payments/pulls", opening), 201, "number", "1")
	return s
}

// asks makes the rule of trunk ask this of an approval.
func (s reviewServer) asks(t *testing.T, scope uuid.UUID, r pulls.ReviewRule) {
	t.Helper()
	s.in(t, ann, func(ctx context.Context, u *work.Unit) error {
		_, err := s.h.CreateRefRule(ctx, u, scope, git.RefRuleSettings{Pattern: "refs/heads/tr*", AllowDirect: true, AllowCreate: true, Approvals: r})
		return err
	})
}

func (s reviewServer) in(t *testing.T, who uuid.UUID, fn func(ctx context.Context, u *work.Unit) error) {
	t.Helper()
	if err := s.units.Do(actortest.User(t.Context(), who, uuid.New()), s.w.scope, false, fn); err != nil {
		t.Fatal(err)
	}
}

func (s reviewServer) pushAs(t *testing.T, who uuid.UUID, branch, from, to string) {
	t.Helper()
	s.in(t, who, func(ctx context.Context, u *work.Unit) error {
		return s.h.RecordTransport(ctx, u, s.repo, map[string][2]string{"refs/heads/" + branch: {from, to}})
	})
	s.follow(t)
}

func (s reviewServer) review(t *testing.T, who, verdict, head, body string) answer {
	t.Helper()
	return s.w.as(t, who, "POST", pullOne+"/reviews", fmt.Sprintf(`{"verdict":%q,"head":%q,"body":%q}`, verdict, head, body))
}

// stand is what the reviewers say: "name verdict why-not" for each, as bob asks for it, and the counts.
func (s reviewServer) stand(t *testing.T) string {
	t.Helper()
	a := s.w.as(t, "bob", "GET", pullOne+"/review-standing", "")
	expect(t, "the standing", a, 200)
	names := map[string]string{ann.String(): "ann", bob.String(): "bob", cy.String(): "cy"}
	var out []string
	for _, raw := range itemsOf(t, a.body["standing"]) {
		d := object(t, raw)
		line := names[fmt.Sprint(d["reviewer"])] + " " + fmt.Sprint(d["verdict"])
		if why, ok := d["not_counted"]; ok {
			line += " " + fmt.Sprint(why)
		}
		if flag(d["counts"]) == (d["not_counted"] != nil) {
			t.Errorf("a decision that counts and says why not: %v", d)
		}
		if !flag(d["for_head"]) {
			line += " old"
		}
		out = append(out, line)
	}
	for _, raw := range itemsOf(t, a.body["asked"]) {
		out = append(out, "asked "+names[fmt.Sprint(object(t, raw)["reviewer"])])
	}
	return fmt.Sprintf("%v/%v %s", a.body["approvals"], a.body["changes_requested"], strings.Join(out, ", "))
}

func (s reviewServer) stands(t *testing.T, label, want string) {
	t.Helper()
	if got := s.stand(t); got != want {
		t.Errorf("%s: %q, want %q", label, got, want)
	}
}

// Reviews are given, listed and counted; a later decision of a reviewer replaces theirs, a comment does not; a review taken away with a
// reason counts for nothing and is still listed; whoever was asked is asked until they review.
func TestReviewsVerdictsDismissalAndRequests(t *testing.T) {
	s := newReviewServer(t)
	expect(t, "ask bob", s.w.as(t, "ann", "PUT", pullOne+"/reviewers/"+bob.String(), ""), 200)
	expect(t, "ask bob again", s.w.as(t, "ann", "PUT", pullOne+"/reviewers/"+bob.String(), ""), 200)
	s.stands(t, "asked", "0/0 asked bob")
	expect(t, "changes with no words", s.review(t, "bob", "request_changes", tipSource, " "), 422)
	expect(t, "a verdict that is none", s.review(t, "bob", "maybe", tipSource, "x"), 400)
	asks := s.review(t, "bob", "request_changes", tipSource, "Secret plans: name the unit")
	expect(t, "bob asks for changes", asks, 201, "verdict", "request_changes", "body", "Secret plans: name the unit", "revision", "1", "head", tipSource, "for_head", "true", "reviewer_kind", "person")
	s.stands(t, "changes asked", "0/1 bob request_changes")
	expect(t, "bob comments", s.review(t, "bob", "comment", tipSource, "One more thing"), 201)
	s.stands(t, "a comment leaves it", "0/1 bob request_changes")
	dismiss := pullOne + "/reviews/" + fmt.Sprint(asks.body["id"]) + "/dismiss"
	expect(t, "no reason", s.w.as(t, "cy", "POST", dismiss, `{"reason":"  "}`), 422)
	expect(t, "the author dismisses", s.w.as(t, "ann", "POST", dismiss, `{"reason":"In my way"}`), 403, "detail~", "maintainer")
	s.stands(t, "still there", "0/1 bob request_changes")
	gone := s.w.as(t, "cy", "POST", dismiss, `{"reason":"Answered in the note"}`)
	expect(t, "a maintainer dismisses", gone, 200)
	if d := object(t, gone.body["dismissed"]); d["reason"] != "Answered in the note" || d["by"] != cy.String() {
		t.Errorf("the dismissal: %v", d)
	}
	expect(t, "twice", s.w.as(t, "cy", "POST", dismiss, `{"reason":"Again"}`), 409)
	s.stands(t, "dismissed", "0/0 ")
	expect(t, "bob approves", s.review(t, "bob", "approve", tipSource, ""), 201)
	expect(t, "ann approves their own", s.review(t, "ann", "approve", tipSource, ""), 201)
	s.stands(t, "no rule: every approval counts", "2/0 bob approve, ann approve")
	list := s.w.as(t, "ann", "GET", pullOne+"/reviews", "")
	expect(t, "list", list, 200)
	if got := items(t, list); len(got) != 4 || object(t, got[0])["dismissed"] == nil || object(t, got[0])["body"] != "Secret plans: name the unit" {
		t.Errorf("the reviews: %v", got)
	}
	page := s.w.as(t, "ann", "GET", pullOne+"/reviews?limit=3", "")
	rest := s.w.as(t, "ann", "GET", pullOne+"/reviews?limit=3&cursor="+fmt.Sprint(page.body["next_cursor"]), "")
	if a, b := items(t, page), items(t, rest); len(a) != 3 || len(b) != 1 || object(t, b[0])["seq"] != float64(4) {
		t.Errorf("the pages: %v and %v", a, b)
	}
	for _, e := range s.w.rec.Entries() {
		if strings.Contains(string(e.Facts), "Secret plans") || strings.Contains(string(e.Facts), "Answered") {
			t.Errorf("an entry holds what a reviewer wrote: %+v", e)
		}
	}
	expect(t, "no such review", s.w.as(t, "cy", "POST", pullOne+"/reviews/"+uuid.NewString()+"/dismiss", `{"reason":"x"}`), 404)
}

// An approval falls with the next push when the rule says so, and stands when it does not; a request for changes stands either way. The
// strictest of the rules that cover the target branch holds, the Organization's too.
func TestAnApprovalFallsWhenTheCodeChangesWhereTheRuleSaysSo(t *testing.T) {
	s := newReviewServer(t)
	expect(t, "bob approves", s.review(t, "bob", "approve", tipSource, ""), 201)
	expect(t, "cy asks for changes", s.review(t, "cy", "request_changes", tipSource, "No"), 201)
	s.pushAs(t, ann, "topic", tipSource, hex("a"))
	s.stands(t, "no rule", "1/1 bob approve old, cy request_changes old")
	s.asks(t, uuid.Nil, pulls.ReviewRule{FreshOnly: true})
	s.stands(t, "a rule of the Organization", "0/1 bob approve stale old, cy request_changes old")
	expect(t, "of the old commit", s.review(t, "bob", "approve", tipSource, ""), 409, "detail~", "the code changed since you read it")
	expect(t, "of the new one", s.review(t, "bob", "approve", hex("a"), ""), 201)
	s.stands(t, "again", "1/1 cy request_changes old, bob approve")
	s.pushAs(t, ann, "trunk", tipTarget, hex("b"))
	s.stands(t, "a push to the target leaves it", "1/1 cy request_changes old, bob approve")
}

func TestLatestPushMustBeApprovedBySomeoneElse(t *testing.T) {
	s := newReviewServer(t)
	s.asks(t, s.repo, pulls.ReviewRule{NotByAuthor: true, NotByPusher: true})
	expect(t, "ann approves", s.review(t, "ann", "approve", tipSource, ""), 201)
	expect(t, "bob approves", s.review(t, "bob", "approve", tipSource, ""), 201)
	s.stands(t, "the author does not count", "1/0 ann approve author, bob approve")
	s.pushAs(t, bob, "topic", tipSource, hex("a"))
	expect(t, "bob approves their own push", s.review(t, "bob", "approve", hex("a"), ""), 201)
	s.stands(t, "nor the one who pushed", "0/0 ann approve author old, bob approve pusher")
	expect(t, "cy approves", s.review(t, "cy", "approve", hex("a"), ""), 201)
	s.stands(t, "someone else", "1/0 ann approve author old, bob approve pusher, cy approve")
}

// An agent comments and is marked; it neither approves nor asks for changes, and the person it works for does not approve what it opened
// where the author may not.
func TestAnAgentsReviewIsMarkedAsAnAgents(t *testing.T) {
	s := newReviewServer(t)
	expect(t, "it approves", s.review(t, "robot", "approve", tipSource, "Good"), 409, "detail~", "only a person")
	expect(t, "it asks for changes", s.review(t, "robot", "request_changes", tipSource, "Bad"), 409)
	expect(t, "it comments", s.review(t, "robot", "comment", tipSource, "Line 3 may be nil"), 201, "reviewer_kind", "agent", "on_behalf_of", ann.String())
	s.stands(t, "nothing decided", "0/0 ")
	s.asks(t, s.repo, pulls.ReviewRule{NotByAuthor: true})
	expect(t, "it opens", s.w.as(t, "robot", "POST", "/repositories/payments/pulls", `{"title":"By agent","source_branch":"a","target_branch":"trunk"}`), 201, "number", "2")
	two := "/repositories/payments/pulls/2"
	expect(t, "ann approves it", s.w.as(t, "ann", "POST", two+"/reviews", fmt.Sprintf(`{"verdict":"approve","head":%q}`, tipSource)), 201)
	expect(t, "which does not count", s.w.as(t, "ann", "GET", two+"/review-standing", ""), 200, "approvals", "0")
	expect(t, "nor is ann asked", s.w.as(t, "bob", "PUT", two+"/reviewers/"+ann.String(), ""), 409, "detail~", "their own work")
}

func TestRemoveReviewRequest(t *testing.T) {
	s := newReviewServer(t)
	expect(t, "ask bob", s.w.as(t, "ann", "PUT", pullOne+"/reviewers/"+bob.String(), ""), 200)
	expect(t, "take it back", s.w.as(t, "ann", "DELETE", pullOne+"/reviewers/"+bob.String(), ""), 200)
	expect(t, "again", s.w.as(t, "ann", "DELETE", pullOne+"/reviewers/"+bob.String(), ""), 200)
	s.stands(t, "nobody", "0/0 ")
	expect(t, "a stranger", s.w.as(t, "ann", "PUT", pullOne+"/reviewers/"+uuid.NewString(), ""), 422, "detail~", "not a member")
	expect(t, "the author", s.w.as(t, "ann", "PUT", pullOne+"/reviewers/"+ann.String(), ""), 409)
	n := 0
	for _, k := range s.w.kinds() {
		if k == git.KindPullReviewUnasked || k == git.KindPullReviewAsked {
			n++
		}
	}
	if n != 2 {
		t.Errorf("%d entries, want one of the asking and one of its end", n)
	}
}

// The approval of someone who may no longer review counts for nothing, and when that cannot be asked nothing is said to count.
func TestAnApprovalOfSomeoneWhoLeftDoesNotCount(t *testing.T) {
	s := newReviewServer(t)
	expect(t, "bob approves", s.review(t, "bob", "approve", tipSource, ""), 201)
	expect(t, "cy asks for changes", s.review(t, "cy", "request_changes", tipSource, "No"), 201)
	s.who.leaves(bob)
	s.who.leaves(cy)
	s.stands(t, "both left", "0/1 bob approve no_longer_a_reviewer, cy request_changes")
	s.who.fails(errors.New("no answer"))
	if a := s.w.as(t, "ann", "GET", pullOne+"/review-standing", ""); a.status < 500 {
		// bob's right is asked for again, so the failure must reach the answer.
		t.Errorf("the right could not be asked: %+v", a)
	}
}

// One that is closed is not decided on, and can still be commented on.
func TestAClosedPullRequestIsNotApproved(t *testing.T) {
	s := newReviewServer(t)
	expect(t, "close", s.w.as(t, "ann", "POST", pullOne+"/close", ""), 200)
	expect(t, "approve", s.review(t, "bob", "approve", tipSource, ""), 409, "detail~", "closed")
	expect(t, "ask", s.w.as(t, "ann", "PUT", pullOne+"/reviewers/"+bob.String(), ""), 409)
	expect(t, "comment", s.review(t, "bob", "comment", tipSource, "Pity"), 201)
}

// A push that is followed while a review waits for the row refuses it: the review is of a commit the pull request has left.
func TestAReviewBesideAPushIsOfTheCommitThatWasRead(t *testing.T) {
	s := newReviewServer(t)
	for i := range 6 {
		from, to := s.head(t), hex(string(rune('a'+i)))
		var given answer
		var wg sync.WaitGroup
		wg.Go(func() { given = s.review(t, "bob", "approve", from, "") })
		s.pushAs(t, ann, "topic", from, to)
		wg.Wait()
		if given.status != 201 && given.status != 409 {
			t.Fatalf("round %d: %+v", i, given)
		}
		a := s.w.as(t, "bob", "GET", pullOne+"/review-standing", "")
		for _, raw := range itemsOf(t, a.body["standing"]) {
			if d := object(t, raw); d["head"] == to || flag(d["for_head"]) {
				t.Fatalf("round %d: an approval of %s stands for %s: %v", i, from, to, d)
			}
		}
	}
}

func (s reviewServer) head(t *testing.T) string {
	t.Helper()
	return fmt.Sprint(s.w.as(t, "ann", "GET", pullOne, "").body["head"])
}

// What a rule asks of an approval is part of the rule: it is made with it, shown with it and on the trail, and a change that does not say it
// is refused, so a client that knows nothing of it does not loosen the rule.
func TestARuleSaysWhatAnApprovalMustBeAndAChangeDoesNotDropItInSilence(t *testing.T) {
	w := newServerWorldTuned(t, func(c *api.Config) { c.Authenticator = freshWhenAsked{} })
	expect(t, "create", w.call(t, "POST", "/repositories", `{"name":"payments"}`, "Idempotency-Key", key()), 201)
	rules := "/repositories/payments/ref-rules"
	fresh := []string{"Idempotency-Key", key(), "X-Test-Fresh", "yes"}
	made := w.call(t, "POST", rules, whole(`{"pattern":"refs/heads/x","approvals":{"required":2,"fresh_only":true,"not_by_author":true,"not_by_pusher":false}}`), fresh...)
	expect(t, "make", made, 201)
	if a := object(t, made.body["approvals"]); !flag(a["fresh_only"]) || !flag(a["not_by_author"]) || flag(a["not_by_pusher"]) || fmt.Sprint(a["required"]) != "2" {
		t.Errorf("the approvals: %v", a)
	}
	path := rules + "/" + fmt.Sprint(made.body["id"])
	fresh[1] = key()
	expect(t, "a change that does not say it", w.call(t, "PUT", path, whole(`{"pattern":"refs/heads/x"}`), fresh...), 422, "detail~", "give approvals too")
	fresh[1] = key()
	expect(t, "a change that takes it away in words", w.call(t, "PUT", path, whole(`{"pattern":"refs/heads/x","approvals":{"required":0,"fresh_only":false,"not_by_author":false,"not_by_pusher":false}}`), fresh...), 200)
	fresh[1] = key()
	expect(t, "a rule that asks nothing", w.call(t, "PUT", path, whole(`{"pattern":"refs/heads/x"}`), fresh...), 200)
	for _, e := range w.rec.Entries() {
		if e.Kind == git.KindRefRuleCreated && strings.Contains(string(e.Facts), "refs/heads/x") && (!strings.Contains(string(e.Facts), `"approvals_fresh_only":true`) || !strings.Contains(string(e.Facts), `"approvals_required":2`)) {
			t.Errorf("the entry of the rule: %s", e.Facts)
		}
	}
}
