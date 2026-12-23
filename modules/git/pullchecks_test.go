package git_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/git"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitview"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/pulls"
)

// run is a run of the pipeline build for the pull request 1, at its first commit, that passed.
func (s mergeServer) run(change func(*git.PullCheckReport)) git.PullCheckReport {
	at := s.w.clk.Now()
	r := git.PullCheckReport{Repository: s.repo, Pull: 1, Head: tipSource, Base: tipTarget, Test: 1, Source: uuid.NewSHA1(uuid.Nil, []byte("build")), Name: "build",
		Flight: uuid.NewSHA1(uuid.Nil, []byte("flight")), Run: 5, State: "passed", StartedAt: at, EndedAt: &at}
	if change != nil {
		change(&r)
	}
	if r.State == "pending" {
		r.EndedAt = nil
	}
	return r
}

func (s mergeServer) reports(t *testing.T, r git.PullCheckReport) {
	t.Helper()
	raw, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	s.reportsRaw(t, raw)
}

func (s mergeServer) reportsRaw(t *testing.T, raw []byte) {
	t.Helper()
	s.in(t, ann, func(ctx context.Context, u *work.Unit) error { return s.h.TakePullCheck(ctx, u, raw) })
}

// requires makes the rule of trunk ask for checks.
func (s mergeServer) requires(t *testing.T, names ...string) {
	t.Helper()
	s.in(t, ann, func(ctx context.Context, u *work.Unit) error {
		_, err := s.h.CreateRefRule(ctx, u, s.repo, git.RefRuleSettings{Pattern: "refs/heads/tr*", AllowDirect: true, AllowCreate: true, Checks: names})
		return err
	})
}

// checks is what the server lists: "name state" for each check, with what is said of it, then the missing ones.
func (s mergeServer) checks(t *testing.T) string {
	t.Helper()
	a := s.w.as(t, "bob", "GET", pullOne+"/checks", "")
	expect(t, "checks", a, 200)
	var out []string
	for _, raw := range itemsOf(t, a.body["items"]) {
		c := object(t, raw)
		words := fmt.Sprint(c["name"], " ", c["state"])
		for _, mark := range []string{"required", "proposed", "old"} {
			if flag(c[mark]) {
				words += " " + mark
			}
		}
		out = append(out, words)
	}
	for _, name := range itemsOf(t, a.body["missing"]) {
		out = append(out, fmt.Sprint("no ", name))
	}
	return strings.Join(out, ", ")
}

func (s mergeServer) lists(t *testing.T, label, want string) {
	t.Helper()
	if got := s.checks(t); got != want {
		t.Errorf("%s: %q, want %q", label, got, want)
	}
}

// A check that a rule asks for holds the merge back until it passed for the very commit: while nothing reported, while the run goes on, when it
// failed and when it was stopped. What the change's own pipeline file came to never counts.
func TestARequiredCheckHoldsTheMergeBack(t *testing.T) {
	s := newMergeServer(t)
	s.requires(t, "build")
	expect(t, "a name nobody has seen", s.merge(t, "cy", ofHead(tipSource, "")), 409, "detail~", "No run has reported a check named build in the last 30 days")
	s.says(t, "nothing reported", "cy", "checking check_missing")
	s.lists(t, "nothing reported", "no build")
	s.reports(t, s.run(func(r *git.PullCheckReport) { r.Proposed = true }))
	s.says(t, "the file of the change passed", "cy", "checking check_missing")
	s.lists(t, "the file of the change passed", "build passed proposed, no build")
	for run, c := range []struct{ state, can, says string }{
		{"pending", "checking check_pending", "has not ended yet"},
		{"failed", "blocked check_failed", "the check build failed"},
		{"canceled", "blocked check_failed", "was stopped or skipped before it had a result"},
	} {
		s.reports(t, s.run(func(r *git.PullCheckReport) { r.Run, r.State = int64(run+1), c.state }))
		s.says(t, c.state, "cy", c.can)
		expect(t, "merge while "+c.state, s.merge(t, "cy", ofHead(tipSource, "")), 409, "detail~", c.says)
	}
	s.published(t, 0)
	s.reports(t, s.run(nil))
	s.says(t, "passed", "cy", "ready yes")
	s.lists(t, "passed", "build passed required, build passed proposed")
	expect(t, "mergeability", s.w.as(t, "cy", "GET", pullOne+"/mergeability", ""), 200, "checks_judged", "true", "checks_text", "1 of 1 required checks passed on this commit.")
	expect(t, "merge", s.merge(t, "cy", ofHead(tipSource, "")), 200, "checks_judged", "true")
	s.published(t, 1)
}

// A check that passed is of one commit: a push takes it away, and the target moving on only marks it as old.
func TestAPushTakesTheChecksAway(t *testing.T) {
	s := newMergeServer(t)
	s.requires(t, "build")
	s.reports(t, s.run(nil))
	s.pushAs(t, ann, "trunk", tipTarget, hex("7"))
	s.lists(t, "the target moved on", "build passed required old")
	s.says(t, "the target moved on", "cy", "ready yes")
	s.pushAs(t, ann, "topic", tipSource, hex("a"))
	s.lists(t, "the change moved on", "no build")
	s.says(t, "the change moved on", "cy", "checking check_missing")
	if a := s.w.as(t, "cy", "GET", pullOne+"/checks", ""); fmt.Sprint(a.body["missing"], a.body["never_seen"]) != "[build] []" {
		t.Errorf("a check that was seen on the commit before: %v", a.body)
	}
}

// A run that starts after the merge was decided and before Git is asked holds it back: the last look reads the checks again.
func TestARunThatStartsDuringAMergeHoldsItBack(t *testing.T) {
	s := newMergeServer(t)
	s.requires(t, "build")
	s.reports(t, s.run(nil))
	reports, again := s.reports, s.run(func(r *git.PullCheckReport) { r.Run, r.State = 6, "pending" })
	s.h.SetHoldsForTest(s.who.holds)
	s.fb.preparing = func(context.Context) { reports(t, again) }
	expect(t, "merge", s.merge(t, "cy", ofHead(tipSource, "")), 409, "detail~", "has not ended yet")
	s.published(t, 0)
}

// The last word on a check is that of the newest run: an earlier one, of an earlier merge or of the same, that ends late changes nothing, and
// neither does a result that comes after the end.
func TestALateResultOfAnEarlierRunIsNotTaken(t *testing.T) {
	s := newMergeServer(t)
	set := func(test, run int64, state string) {
		s.reports(t, s.run(func(r *git.PullCheckReport) { r.Test, r.Run, r.State = test, run, state }))
	}
	for i, c := range []struct {
		test, run int64
		state     string
		want      string
	}{
		{2, 7, "pending", "pending"}, {2, 6, "passed", "pending"}, {1, 9, "passed", "pending"}, {2, 7, "failed", "failed"}, {2, 7, "passed", "failed"}, {2, 7, "pending", "failed"},
		{2, 8, "pending", "pending"}, {2, 8, "passed", "passed"}, {3, 1, "pending", "pending"},
	} {
		set(c.test, c.run, c.state)
		s.lists(t, fmt.Sprint("after report ", i), "build "+c.want)
	}
}

// Steps are checks of their own, and those a newer change no longer has are gone with it.
func TestTheStepsOfARunAreChecks(t *testing.T) {
	s := newMergeServer(t)
	s.requires(t, "build/test")
	step := func(name, state string, more func(*git.PullCheckReport)) {
		s.reports(t, s.run(func(r *git.PullCheckReport) {
			r.Step, r.State = name, state
			if more != nil {
				more(r)
			}
		}))
	}
	step("", "failed", nil)
	step("lint", "failed", nil)
	step("test [linux]", "passed", nil)
	step("test [mac]", "failed", nil)
	s.says(t, "a member failed", "cy", "blocked check_failed")
	s.lists(t, "a member failed", "build failed, build/lint failed, build/test [linux] passed required, build/test [mac] failed required")
	next := func(r *git.PullCheckReport) { r.Run = 6 }
	step("", "pending", next)
	s.says(t, "run again", "cy", "checking check_pending")
	step("test [linux]", "passed", next)
	step("test [mac]", "passed", next)
	step("", "failed", next)
	s.says(t, "the step passed", "cy", "ready yes")
}

// A report that is wrong, or of what is not there, stops no run: it is answered as taken, and nothing is kept.
func TestAReportThatIsWrongIsNotKept(t *testing.T) {
	s := newMergeServer(t)
	for name, change := range map[string]func(*git.PullCheckReport){
		"no such pull request":     func(r *git.PullCheckReport) { r.Pull = 99 },
		"no such repository":       func(r *git.PullCheckReport) { r.Repository = uuid.New() },
		"no pull request":          func(r *git.PullCheckReport) { r.Pull = 0 },
		"a number beyond all":      func(r *git.PullCheckReport) { r.Pull = 1 << 33 },
		"no pipeline":              func(r *git.PullCheckReport) { r.Source = uuid.Nil },
		"no commit":                func(r *git.PullCheckReport) { r.Head = "main" },
		"no base":                  func(r *git.PullCheckReport) { r.Base = "" },
		"no name":                  func(r *git.PullCheckReport) { r.Name = "" },
		"a name that is two":       func(r *git.PullCheckReport) { r.Name = "build/test" },
		"a step of two lines":      func(r *git.PullCheckReport) { r.Step = "a\nb" },
		"no state":                 func(r *git.PullCheckReport) { r.State = "missing" },
		"an end that has no time":  func(r *git.PullCheckReport) { r.EndedAt = nil },
		"a reason that is a novel": func(r *git.PullCheckReport) { r.Reason = strings.Repeat("a", 201) },
	} {
		s.reports(t, s.run(change))
		if got := s.checks(t); got != "" {
			t.Fatalf("%s: kept %q", name, got)
		}
	}
	s.reportsRaw(t, []byte(`{"more":1}`))
	s.reportsRaw(t, []byte(`not json`))
	s.lists(t, "all of them", "")
}

// A rule asks for checks by name through the API; a change of a rule that asks for some says them again, and names that are none are refused.
func TestARuleAsksForChecksByName(t *testing.T) {
	w := newServerWorldTuned(t, func(c *api.Config) { c.Authenticator = freshWhenAsked{} })
	expect(t, "create", w.call(t, "POST", "/repositories", `{"name":"payments"}`, "Idempotency-Key", key()), 201)
	const rules = "/repositories/payments/ref-rules"
	send := func(method, path, body string) answer {
		return w.call(t, method, path, body, "Idempotency-Key", key(), "X-Test-Fresh", "yes")
	}
	body := func(more string) string {
		return `{"pattern":"refs/heads/x","allow_delete":false,"allow_force":false,"allow_direct":true,"allow_create":true,"creators":[],"bypass":[],"bypass_reason":""` + more + `}`
	}
	made := send("POST", rules, body(`,"required_checks":["build","build/test","build"]`))
	expect(t, "make", made, 201, "required_checks", "[build build/test]", "warnings~", "No run has reported a check named build or build/test in the last 30 days")
	at := rules + "/" + fmt.Sprint(made.body["id"])
	const direct = "whoever may push to these refs goes round the checks"
	expect(t, "with a direct push", made, 201, "warnings~", direct)
	closed := send("PUT", at, strings.Replace(body(`,"required_checks":["build"]`), `"allow_direct":true`, `"allow_direct":false`, 1))
	expect(t, "without a direct push", closed, 200, "allow_direct", "false", "warnings~", "No run has reported")
	if strings.Contains(fmt.Sprint(closed.body["warnings"]), direct) {
		t.Errorf("a rule without a direct push warns of one: %v", closed.body["warnings"])
	}
	expect(t, "a change that leaves them out", send("PUT", at, body(`,"approvals":{"required":0,"fresh_only":false,"not_by_author":false,"not_by_pusher":false}`)), 422, "detail~", "required_checks")
	off := send("PUT", at, body(`,"required_checks":[]`))
	expect(t, "a change that takes them off", off, 200, "required_checks", "[]")
	if off.body["warnings"] != nil {
		t.Errorf("a rule that asks for no check warns: %v", off.body["warnings"])
	}
	for _, bad := range []string{`[" a"]`, `["a/"]`, `["a\nb"]`} {
		expect(t, "the name "+bad, send("PUT", at, body(`,"required_checks":`+bad)), 422)
	}
}

// Whoever may change a pull request has it tested again: that is one more merge to test, a later one, and for one that is over there is none.
func TestAPullRequestIsTestedAgain(t *testing.T) {
	s := newMergeServer(t)
	expect(t, "bob asks", s.w.as(t, "bob", "POST", pullOne+"/test", ""), 403)
	expect(t, "ann asks", s.w.as(t, "ann", "POST", pullOne+"/test", ""), 202, "head", tipSource)
	expect(t, "cy asks", s.w.as(t, "cy", "POST", pullOne+"/test", ""), 202)
	raw := s.q.payloads(t, git.KindPullTest)
	if len(raw) != 2 {
		t.Fatalf("%d merges to test, want 2", len(raw))
	}
	var tests []int64
	for _, r := range raw {
		var task struct {
			Test int64 `json:"test"`
		}
		if err := json.Unmarshal(r, &task); err != nil {
			t.Fatal(err)
		}
		tests = append(tests, task.Test)
	}
	if tests[0] >= tests[1] {
		t.Errorf("the merges are numbered %v, want the later one higher", tests)
	}
	expect(t, "close", s.w.as(t, "ann", "POST", pullOne+"/close", ""), 200)
	expect(t, "ann asks when it is over", s.w.as(t, "ann", "POST", pullOne+"/test", ""), 409)
}

// A check is told apart from the reasons Git gives.
func TestChecksAndConflictsAreBothSaid(t *testing.T) {
	s := newMergeServer(t)
	s.requires(t, "build")
	s.fb.mergeErr = &gitview.NoMerge{Why: gitview.Conflicts, Files: []string{"a.txt"}, Detail: "it has conflicts in a.txt"}
	s.says(t, "both", "cy", "blocked "+string(pulls.BlockCheckMissing)+" conflicts")
}
