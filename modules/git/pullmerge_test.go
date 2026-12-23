package git_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/git"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitdb"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitview"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/pulls"
)

// mergeServer is a review server whose Git merges topic into trunk: ann and bob are developers, cy may move the default branch.
type mergeServer struct {
	reviewServer
	q *fakeQueue
}

func newMergeServer(t *testing.T) mergeServer {
	t.Helper()
	s := mergeServer{newReviewServer(t), &fakeQueue{}}
	s.h.SetQueueForTest(s.q)
	s.fb.merged = gitview.Prepared{Ref: "refs/heads/trunk", Old: tipTarget, Commit: hex("d"), Parent: tipTarget}
	s.fb.published = gitview.Published{Changed: []string{"a.txt"}, ChangedKnown: true}
	s.h.SetHoldsForTest(func(ctx context.Context, who entry.Actor, org, permission string) (bool, error) {
		switch permission {
		case "git.push_default":
			permission = "git.push"
			if who.Ref != cy {
				return false, nil
			}
		case git.PermissionMerge:
			permission = "git.push"
		}
		return s.who.holds(ctx, who, org, permission)
	})
	return s
}

func (s mergeServer) merge(t *testing.T, who, body string) answer {
	t.Helper()
	return s.w.as(t, who, "PUT", pullOne+"/merge", body)
}

func ofHead(head, more string) string { return fmt.Sprintf(`{"head":%q%s}`, head, more) }

// can is what the server says of the merge: its state and the codes of the reasons.
func (s mergeServer) can(t *testing.T, who string) string {
	t.Helper()
	a := s.w.as(t, who, "GET", pullOne+"/mergeability", "")
	expect(t, "mergeability", a, 200)
	out := []string{fmt.Sprint(a.body["state"])}
	for _, raw := range itemsOf(t, a.body["blockers"]) {
		out = append(out, fmt.Sprint(object(t, raw)["code"]))
	}
	if flag(a.body["can_merge"]) {
		out = append(out, "yes")
	}
	return strings.Join(out, " ")
}

func (s mergeServer) says(t *testing.T, label, who, want string) {
	t.Helper()
	if got := s.can(t, who); got != want {
		t.Errorf("%s: %q, want %q", label, got, want)
	}
}

func (s mergeServer) published(t *testing.T, want int) {
	t.Helper()
	if n := s.fb.times("publish"); n != want {
		t.Errorf("Git was given %d merges, want %d", n, want)
	}
}

// A merge lands the pull request, is recorded as the push it is, and answers with both; a second one changes nothing.
func TestAMergeLandsThePullRequestAndIsRecordedAsAPush(t *testing.T) {
	for _, method := range []string{"merge", "squash", "rebase"} {
		t.Run(method, func(t *testing.T) {
			s := newMergeServer(t)
			s.says(t, "before", "cy", "ready yes")
			a := s.merge(t, "cy", ofHead(tipSource, `,"method":"`+method+`"`))
			expect(t, "merge", a, 200, "commit", hex("d"), "branch_deleted", "false", "checks_judged", "false")
			isMergedBy(t, object(t, a.body["pull_request"]), cy, method, hex("d"))
			if got := string(s.fb.lastMerge.Method); got != method || s.fb.lastMerge.Head != tipSource || s.fb.lastMerge.DeleteSource || s.fb.lastMerge.CreditAuthors != (method == "squash") {
				t.Errorf("Git was asked for %+v", s.fb.lastMerge)
			}
			ev := s.lastMove(t, "refs/heads/trunk")
			if ev.Old != tipTarget || ev.New != hex("d") || ev.Pusher != cy || !ev.ChangedKnown {
				t.Errorf("the signal of the move: %+v", ev)
			}
			expect(t, "again", s.merge(t, "cy", ofHead(tipSource, "")), 409, "detail~", "already merged")
			s.says(t, "after", "cy", "merged")
			s.published(t, 1)
			if n := s.mergesRecorded(); n != 1 {
				t.Errorf("%d entries of the merge, want 1", n)
			}
		})
	}
}

// isMergedBy says that the pull request of an answer is merged: by whom, how and in which commit.
func isMergedBy(t *testing.T, pr map[string]any, who uuid.UUID, method, commit string) {
	t.Helper()
	if pr["state"] != "merged" || pr["merge_commit"] != commit || pr["merge_method"] != method || pr["merged_by"] != who.String() || pr["merged_at"] == nil {
		t.Errorf("the pull request: %v", pr)
	}
}

// mergesRecorded is how many entries of a merge there are.
func (s mergeServer) mergesRecorded() int {
	n := 0
	for _, k := range s.w.kinds() {
		if k == git.KindPullMerged {
			n++
		}
	}
	return n
}

// lastMove is the last signal of a ref that moved.
func (s mergeServer) lastMove(t *testing.T, ref string) git.RefUpdatedSignal {
	t.Helper()
	var out git.RefUpdatedSignal
	for _, raw := range s.events.take() {
		var body struct {
			Payload git.RefUpdatedSignal `json:"payload"`
		}
		if err := json.Unmarshal(raw, &body); err != nil {
			t.Fatal(err)
		}
		if body.Payload.Ref == ref {
			out = body.Payload
		}
	}
	return out
}

// Each thing that holds a merge back is said by the question and by the merge, and Git is not given it.
func TestWhatHoldsAMergeBackIsSaid(t *testing.T) {
	for name, c := range map[string]struct {
		do          func(t *testing.T, s mergeServer)
		state, says string
	}{
		"a draft": {func(t *testing.T, s mergeServer) {
			expect(t, "draft", s.w.as(t, "ann", "PATCH", pullOne, `{"draft":true}`), 200)
		}, "blocked draft", "it is a draft"},
		"work in progress": {func(t *testing.T, s mergeServer) {
			expect(t, "title", s.w.as(t, "ann", "PATCH", pullOne, `{"title":"WIP: a"}`), 200)
		}, "blocked wip", "work in progress"},
		"a request for changes": {func(t *testing.T, s mergeServer) {
			expect(t, "review", s.review(t, "bob", "request_changes", tipSource, "No"), 201)
		}, "waiting changes_requested", "a reviewer asks for changes"},
		"too few approvals": {func(t *testing.T, s mergeServer) {
			s.asks(t, s.repo, pulls.ReviewRule{Required: 2})
			expect(t, "review", s.review(t, "bob", "approve", tipSource, ""), 201)
		}, "waiting approvals", "it needs 2 approvals that count, and has 1"},
		"an approval of an older commit": {func(t *testing.T, s mergeServer) {
			s.asks(t, s.repo, pulls.ReviewRule{Required: 1, FreshOnly: true})
			expect(t, "review", s.review(t, "bob", "approve", tipSource, ""), 201)
			s.pushAs(t, ann, "topic", tipSource, hex("a"))
		}, "waiting approvals", "it needs 1 approval that counts, and has 0"},
		"an archived repository": {func(t *testing.T, s mergeServer) { s.archive(t) }, "blocked archived", "is archived"},
		"conflicts": {func(_ *testing.T, s mergeServer) {
			s.fb.mergeErr = &gitview.NoMerge{Why: gitview.Conflicts, Files: []string{"a.txt"}, Detail: "it has conflicts in a.txt"}
		}, "blocked conflicts", "conflicts in a.txt"},
		"nothing to merge": {func(_ *testing.T, s mergeServer) {
			s.fb.mergeErr = gitview.Unmergeable(gitview.NothingToMerge, "there is nothing to merge")
		}, "blocked nothing_to_merge", "nothing to merge"},
		"a busy server": {func(_ *testing.T, s mergeServer) { s.fb.mergeErr = gitview.ErrBusy }, "checking checking", ""},
	} {
		t.Run(name, func(t *testing.T) {
			s := newMergeServer(t)
			c.do(t, s)
			s.says(t, "the question", "cy", c.state)
			a := s.merge(t, "cy", ofHead(s.head(t), ""))
			if c.says == "" {
				expect(t, "the merge", a, 503)
			} else {
				expect(t, "the merge", a, 409, "detail~", c.says)
			}
			s.published(t, 0)
		})
	}
}

// A closed pull request is not merged, nor is a commit that is not the one it is at.
func TestAHeadThatMovedSinceItWasReadRefusesTheMerge(t *testing.T) {
	s := newMergeServer(t)
	s.pushAs(t, ann, "topic", tipSource, hex("a"))
	expect(t, "the old head", s.merge(t, "cy", ofHead(tipSource, "")), 409, "detail~", "the code changed since you read it")
	expect(t, "close", s.w.as(t, "ann", "POST", pullOne+"/close", ""), 200)
	expect(t, "closed", s.merge(t, "cy", ofHead(hex("a"), "")), 409, "detail~", "closed")
	s.published(t, 0)
}

// The default branch is the maintainers': a developer merges into it only once one of them approved the very commit, who neither wrote nor
// pushed it. Any other approval is not enough, whoever gave it and whatever the rules ask.
func TestADeveloperMergesIntoTheDefaultBranchOnlyWithAMaintainersApprovalOfTheCommit(t *testing.T) {
	s := newMergeServer(t)
	s.says(t, "nobody approved", "ann", "waiting permission")
	expect(t, "ann alone", s.merge(t, "ann", ofHead(tipSource, "")), 409, "detail~", "only maintainers and Owners move trunk")
	expect(t, "bob approves", s.review(t, "bob", "approve", tipSource, ""), 201)
	s.says(t, "a developer approved", "ann", "waiting permission")
	expect(t, "cy approves", s.review(t, "cy", "approve", tipSource, ""), 201)
	s.says(t, "a maintainer approved", "ann", "ready yes")
	s.pushAs(t, ann, "topic", tipSource, hex("a"))
	s.says(t, "the commit is another", "ann", "waiting permission")
	expect(t, "cy approves again", s.review(t, "cy", "approve", hex("a"), ""), 201)
	s.pushAs(t, cy, "topic", hex("a"), hex("b"))
	expect(t, "cy approves their own push", s.review(t, "cy", "approve", hex("b"), ""), 201)
	s.says(t, "the maintainer pushed it", "ann", "waiting permission")
	expect(t, "by ann", s.merge(t, "ann", ofHead(hex("b"), "")), 409)
	s.pushAs(t, ann, "topic", hex("b"), hex("e"))
	s.pushAs(t, ann, "topic", hex("e"), hex("b"))
	s.says(t, "ann pushed the maintainer's commit again", "ann", "waiting permission")
	s.published(t, 0)
	s.pushAs(t, ann, "topic", hex("b"), hex("c"))
	expect(t, "cy approves ann's", s.review(t, "cy", "approve", hex("c"), ""), 201)
	expect(t, "ann merges", s.merge(t, "ann", ofHead(hex("c"), "")), 200)
	s.published(t, 1)
}

// Who pushed the branch is known when somebody else opens or reopens the pull request, and when the push is recorded only after that: their
// approval is not one of somebody who only read, also once the commit went away and came back by another.
func TestWhoPushedTheBranchBeforeThePullRequestIsNotIndependentOfIt(t *testing.T) {
	early := hex("5")
	for name, before := range map[string]func(t *testing.T, s mergeServer){
		"opened by another": func(t *testing.T, s mergeServer) {
			t.Helper()
			expect(t, "close the one that is there", s.w.as(t, "ann", "POST", pullOne+"/close", ""), 200)
			s.pushAs(t, cy, "topic", early, tipSource)
			expect(t, "ann opens", s.w.as(t, "ann", "POST", "/repositories/payments/pulls", opening), 201, "number", "2")
		},
		"reopened by another": func(t *testing.T, s mergeServer) {
			t.Helper()
			s.pushAs(t, ann, "topic", tipSource, early)
			expect(t, "close", s.w.as(t, "ann", "POST", pullOne+"/close", ""), 200)
			s.pushAs(t, cy, "topic", early, tipSource)
			expect(t, "reopen", s.w.as(t, "ann", "POST", pullOne+"/reopen", ""), 200)
		},
		"recorded late": func(t *testing.T, s mergeServer) { t.Helper(); s.pushAs(t, cy, "topic", early, tipSource) },
	} {
		t.Run(name, func(t *testing.T) {
			s := newMergeServer(t)
			s.asks(t, s.repo, pulls.ReviewRule{NotByPusher: true})
			before(t, s)
			at := pullOne
			if name == "opened by another" {
				at = "/repositories/payments/pulls/2"
			}
			body := ofHead(tipSource, "")
			expect(t, "cy approves", s.w.as(t, "cy", "POST", at+"/reviews", fmt.Sprintf(`{"verdict":"approve","head":%q}`, tipSource)), 201)
			expect(t, "their own push", s.w.as(t, "ann", "GET", at+"/review-standing", ""), 200, "approvals", "0")
			expect(t, "ann merges", s.w.as(t, "ann", "PUT", at+"/merge", body), 409, "detail~", "only maintainers and Owners move trunk")
			s.published(t, 0)
			if name == "recorded late" {
				return // what a push says that is recorded late is read, and not kept with the revision
			}
			s.pushAs(t, ann, "topic", tipSource, hex("a"))
			s.pushAs(t, bob, "topic", hex("a"), tipSource)
			expect(t, "bob pushed it last", s.w.as(t, "ann", "GET", at+"/review-standing", ""), 200, "approvals", "1")
			expect(t, "ann merges what cy pushed first", s.w.as(t, "ann", "PUT", at+"/merge", body), 409, "detail~", "only maintainers and Owners move trunk")
			s.published(t, 0)
		})
	}
}

// The approval of a maintainer who is one no longer lifts nothing, and a right that cannot be read is no yes.
func TestAnApprovalLiftsNothingOnceItsGiverMayNotMoveTheBranch(t *testing.T) {
	s := newMergeServer(t)
	expect(t, "cy approves", s.review(t, "cy", "approve", tipSource, ""), 201)
	s.who.leaves(cy)
	s.says(t, "cy left", "ann", "waiting permission")
	s.who.fails(errors.New("no answer"))
	if a := s.merge(t, "ann", ofHead(tipSource, "")); a.status < 500 {
		t.Errorf("a right that could not be read: %+v", a)
	}
	s.published(t, 0)
}

// What the refusal says is the same whoever approved and whatever became of them: it tells roles, and nobody's rights.
func TestTheRefusalOfAMergeTellsNobodysRights(t *testing.T) {
	s := newMergeServer(t)
	said := func() string {
		t.Helper()
		a := s.w.as(t, "ann", "GET", pullOne+"/mergeability", "")
		expect(t, "mergeability", a, 200)
		return fmt.Sprint(a.body["blockers"])
	}
	want := said()
	if !strings.Contains(want, "only maintainers and Owners move trunk") {
		t.Fatalf("the reason: %s", want)
	}
	for _, who := range []string{"bob", "cy"} {
		expect(t, who+" approves", s.review(t, who, "approve", tipSource, ""), 201)
		s.who.leaves(cy)
		if got := said(); got != want {
			t.Errorf("after %s approved: %s, want %s", who, got, want)
		}
	}
}

// A rule that takes no direct push takes a merge, and one that lets nobody delete the source keeps it without holding the merge back.
func TestABranchThatTakesNoDirectPushTakesAMerge(t *testing.T) {
	s := newMergeServer(t)
	s.rule(t, git.RefRuleSettings{Pattern: "refs/heads/tru*", AllowCreate: true})
	s.rule(t, git.RefRuleSettings{Pattern: "refs/heads/topic", AllowCreate: true, AllowDirect: true, AllowForce: true})
	a := s.merge(t, "cy", ofHead(tipSource, `,"delete_branch":true`))
	expect(t, "merge", a, 200, "branch_deleted", "false", "branch_kept~", "do not let it be deleted")
	if s.fb.lastMerge.DeleteSource {
		t.Error("Git was asked to delete a branch a rule keeps")
	}
}

func (s mergeServer) rule(t *testing.T, in git.RefRuleSettings) {
	t.Helper()
	s.in(t, ann, func(ctx context.Context, u *work.Unit) error {
		_, err := s.h.CreateRefRule(ctx, u, s.repo, in)
		return err
	})
}

// The source goes in the same move when that is asked for, and stays when another live pull request needs it.
func TestTheSourceBranchGoesWithTheMergeUnlessAnotherPullRequestNeedsIt(t *testing.T) {
	s := newMergeServer(t)
	expect(t, "merge", s.merge(t, "cy", ofHead(tipSource, `,"delete_branch":true`)), 200, "branch_deleted", "true")
	if ev := s.lastMove(t, "refs/heads/topic"); !s.fb.lastMerge.DeleteSource || ev.Old != tipSource || strings.Trim(ev.New, "0") != "" {
		t.Errorf("Git was asked for %+v, the signal of the source: %+v", s.fb.lastMerge, ev)
	}
	s = newMergeServer(t)
	expect(t, "another one", s.w.as(t, "bob", "POST", "/repositories/payments/pulls", `{"title":"Back","source_branch":"a","target_branch":"topic"}`), 201)
	expect(t, "merge", s.merge(t, "cy", ofHead(tipSource, `,"delete_branch":true`)), 200, "branch_deleted", "false", "branch_kept~", "Pull request #2")
}

// Two merges at once that come to one commit are one: the second finds it on the target. The source branch is said to be deleted only when it is gone.
func TestAMergeAnotherRequestMadeSaysWhatBecameOfTheBranch(t *testing.T) {
	for name, c := range map[string]struct {
		more, topic, deleted, kept string
		recorded                   bool
	}{
		"the other kept it":                    {`,"delete_branch":true`, tipSource, "false", "was not deleted with it", false},
		"the other deleted it":                 {`,"delete_branch":true`, "", "true", "", true},
		"it is gone and nobody asked for that": {"", "", "false", "", false},
	} {
		t.Run(name, func(t *testing.T) {
			s := newMergeServer(t)
			s.fb.publishErr, s.fb.holdsIt = &gitview.Conflict{Branch: "trunk", Tip: hex("d"), Detail: "trunk moved"}, true
			s.fb.publishing = func(context.Context) {
				s.fb.tips = map[string]string{"refs/heads/trunk": hex("d")}
				if c.topic != "" {
					s.fb.tips["refs/heads/topic"] = c.topic
				}
			}
			a := s.merge(t, "cy", ofHead(tipSource, c.more))
			expect(t, "merge", a, 200, "branch_deleted", c.deleted)
			if got := fmt.Sprint(a.body["branch_kept"]); c.kept != "" && !strings.Contains(got, c.kept) {
				t.Errorf("why it was kept: %q", got)
			}
			got := commitWorld{&heldServer{pullServer: s.pullServer, q: s.q}, nil}.entries(t, git.KindPullMerged)
			if len(got) != 1 || flag(got[0]["branch_deleted"]) != c.recorded {
				t.Errorf("the entries of the merge: %v", got)
			}
			if ev := s.lastMove(t, "refs/heads/topic"); (ev.Ref != "") != c.recorded {
				t.Errorf("the signal of the source: %+v", ev)
			}
		})
	}
}

// What changes between the decision and Git is judged again: an approval taken back, and a right that is lost.
func TestAMergeIsJudgedAgainRightBeforeGitIsAsked(t *testing.T) {
	s := newMergeServer(t)
	expect(t, "cy approves", s.review(t, "cy", "approve", tipSource, ""), 201)
	asked := 0
	base := s.who.holds
	s.h.SetHoldsForTest(func(ctx context.Context, who entry.Actor, org, permission string) (bool, error) {
		if permission == "git.push_default" {
			if who.Ref != cy {
				return false, nil
			}
			asked++
			return asked == 1, nil // cy is a maintainer when the merge is decided, and none right before Git is asked
		}
		if permission == git.PermissionMerge {
			permission = "git.push"
		}
		return base(ctx, who, org, permission)
	})
	expect(t, "merge", s.merge(t, "ann", ofHead(tipSource, "")), 409, "detail~", "only maintainers and Owners")
	s.published(t, 0)
	if n := len(s.intents(t)); n != 0 {
		t.Errorf("%d merges are left to record", n)
	}
}

// A repository that is archived while the merge is put together takes no merge.
func TestARepositoryArchivedDuringAMergeTakesNone(t *testing.T) {
	s := newMergeServer(t)
	archive := s.archive
	s.fb.preparing = func(context.Context) { archive(t) }
	expect(t, "merge", s.merge(t, "cy", ofHead(tipSource, "")), 409, "detail~", "archived")
	s.published(t, 0)
	if n := len(s.intents(t)); n != 0 {
		t.Errorf("%d merges are left to record", n)
	}
}

func (s mergeServer) archive(t *testing.T) {
	t.Helper()
	repo := s.w.as(t, "cy", "GET", "/repositories/payments", "")
	expect(t, "archive", s.w.call(t, "PATCH", "/repositories/payments", `{"archived":true}`, "Authorization", "Bearer cy", "If-Match", repo.etag, "Idempotency-Key", key()), 200, "archived", "true")
}

func (s mergeServer) intents(t *testing.T) (out []gitdb.GitCommitIntent) {
	t.Helper()
	return commitWorld{&heldServer{pullServer: s.pullServer, q: s.q}, nil}.rows(t)
}

// A push that reaches the target first is not lost: nothing is merged, and the merge can be sent again.
func TestAPushDuringAMergeIsNeverLost(t *testing.T) {
	s := newMergeServer(t)
	s.fb.publishErr = &gitview.Conflict{Branch: "trunk", Tip: hex("e"), Detail: "trunk moved"}
	expect(t, "merge", s.merge(t, "cy", ofHead(tipSource, "")), 409, "detail~", "Nothing was merged and nothing was lost")
	s.says(t, "it is still open", "cy", "ready yes")
	s.fb.publishErr = nil
	expect(t, "again", s.merge(t, "cy", ofHead(tipSource, "")), 200)
}

// A merge whose request ended before Git said what became of it is recorded by the job, for the one who merged, once.
func TestAMergeWhoseRequestEndedIsRecordedByTheJob(t *testing.T) {
	for name, c := range map[string]struct{ held, stays bool }{"Git made it": {true, false}, "another made it and kept the branch": {true, true}, "Git did not": {false, true}} {
		t.Run(name, func(t *testing.T) {
			held := c.held
			s := newMergeServer(t)
			s.fb.publishErr, s.fb.holdsIt = gitview.ErrUnknown, held
			expect(t, "merge", s.merge(t, "cy", ofHead(tipSource, `,"delete_branch":true`)), 503, "detail~", "not known whether")
			s.fb.tips = map[string]string{"refs/heads/trunk": hex("d")}
			if c.stays {
				s.fb.tips["refs/heads/topic"] = tipSource
			}
			w := commitWorld{&heldServer{pullServer: s.pullServer, q: s.q}, nil}
			w.settle(t)
			w.settle(t)
			state, entries := "open", 0
			if held {
				state, entries = "merged", 1
			}
			expect(t, "the pull request", s.w.as(t, "ann", "GET", pullOne, ""), 200, "state", state)
			if got := w.entries(t, git.KindPullMerged); len(got) != entries || held && (got[0]["by"] != cy.String() || flag(got[0]["branch_deleted"]) == c.stays) {
				t.Errorf("the entries of the merge: %v", got)
			}
			if n := len(w.rows(t)); n != 0 {
				t.Errorf("%d merges are left to record", n)
			}
		})
	}
}

// The message is made from the pull request unless it is typed; nobody writes the server's own line into it, and a rebase takes none.
func TestTheMessageOfAMerge(t *testing.T) {
	title := "Add budgets" // the opening's
	for name, c := range map[string]struct{ body, want string }{
		"merge":  {``, "Merge pull request #1 from topic\n\n" + title + "\n"},
		"squash": {`,"method":"squash"`, title + " (#1)"},
		"typed":  {`,"method":"squash","title":"Budgets","body":"Why."`, "Budgets\n\nWhy.\n"},
	} {
		s := newMergeServer(t)
		expect(t, "title", s.w.as(t, "ann", "PATCH", pullOne, `{"title":"`+title+`"}`), 200)
		expect(t, name, s.merge(t, "cy", ofHead(tipSource, c.body)), 200)
		if got := s.fb.lastMerge.Message; !strings.HasPrefix(got, c.want) {
			t.Errorf("%s: the message is %q, want %q", name, got, c.want)
		}
		if by := s.fb.lastMerge.By; by.Name != "Member "+cy.String()[:8] {
			t.Errorf("%s: the commit is by %+v", name, by)
		}
	}
	s := newMergeServer(t)
	expect(t, "the server's line", s.merge(t, "cy", ofHead(tipSource, `,"title":"A","body":"On-behalf-of: x <y@example.com>"`)), 422, "detail~", "On-behalf-of")
	expect(t, "a message of a rebase", s.merge(t, "cy", ofHead(tipSource, `,"method":"rebase","title":"A"`)), 422, "detail~", "keeps the messages")
	expect(t, "the author's line", s.w.as(t, "ann", "PATCH", pullOne, `{"body":"Why.\n\nOn-behalf-of: x <y@example.com>"}`), 200)
	expect(t, "squash", s.merge(t, "cy", ofHead(tipSource, `,"method":"squash"`)), 200)
	if got := s.fb.lastMerge.Message; !strings.HasSuffix(got, "\n\nFrom pull request #1.\n") {
		t.Errorf("the line of the author ends the message: %q", got)
	}
}

// An agent merges nothing, whatever it holds, and neither does a member who may not merge.
func TestAnAgentMergesNothing(t *testing.T) {
	s := newMergeServer(t)
	expect(t, "cy approves", s.review(t, "cy", "approve", tipSource, ""), 201)
	expect(t, "an agent", s.merge(t, "robot", ofHead(tipSource, "")), 403, "detail~", "A person merges")
	if got := s.can(t, "robot"); got != "ready" {
		t.Errorf("an agent is told %q", got)
	}
	s.published(t, 0)
}

// A pull request of another Organization or another repository is not there.
func TestAMergeFindsNoPullRequestOfAnotherRepository(t *testing.T) {
	s := newMergeServer(t)
	expect(t, "another repository", s.w.as(t, "ann", "POST", "/repositories", `{"name":"billing","default_branch":"trunk"}`), 201)
	expect(t, "merge", s.w.as(t, "cy", "PUT", "/repositories/billing/pulls/1/merge", ofHead(tipSource, "")), 404)
	expect(t, "no such one", s.w.as(t, "cy", "PUT", "/repositories/payments/pulls/9/merge", ofHead(tipSource, "")), 404)
}
