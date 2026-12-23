package git_test

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/modules/git"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitview"
)

// A mark is its person's, counts for the change they saw, and stays through a push that leaves the file as it was.
func TestViewedMarksAreAPersonsAndResetWhenTheFileChanges(t *testing.T) {
	s := newThreadServer(t)
	first, second := strings.Repeat("1", 64), strings.Repeat("2", 64)
	files := func(change string) {
		s.fb.compare.Files = []gitview.FileChange{{Path: "a.go", Status: "M", ChangeID: change}, {Path: "b.go", Status: "A", ChangeID: second}}
	}
	files(first)
	s.code.whole = true
	seen := func(who string) string {
		t.Helper()
		a := s.w.as(t, who, "GET", pullOne+"/files", "")
		expect(t, "the files", a, 200)
		var out []string
		for _, f := range itemsOf(t, a.body["files"]) {
			out = append(out, fmt.Sprint(object(t, f)["viewed"]))
		}
		return strings.Join(out, " ")
	}
	mark := func(who, path, change string, viewed bool) answer {
		return s.w.as(t, who, "PUT", pullOne+"/viewed", fmt.Sprintf(`{"path":%q,"change":%q,"viewed":%v}`, path, change, viewed))
	}
	entries := len(s.w.rec.Entries())
	expect(t, "mark", mark("bob", "a.go", first, true), 200, "path", "a.go", "viewed", "yes")
	expect(t, "again", mark("bob", "a.go", first, true), 200, "viewed", "yes")
	expect(t, "an agent", mark("robot", "a.go", first, true), 403)
	expect(t, "a path not as it is listed", mark("bob", "/a.go", first, true), 422)
	expect(t, "a change that is none", mark("bob", "a.go", "x", true), 400)
	// The kernel's own entry of a call is no record of what someone has read.
	if got := slices.DeleteFunc(s.w.kinds()[entries:], func(kind entry.Kind) bool { return kind == "api.call" }); len(got) != 0 {
		t.Errorf("reading is on the trail: %v", got)
	}
	if bob, ann, robot := seen("bob"), seen("ann"), seen("robot"); bob != "yes no" || ann != "no no" || robot != "no no" {
		t.Errorf("bob %s, ann %s, robot %s", bob, ann, robot)
	}
	files(second)
	if got := seen("bob"); got != "changed no" {
		t.Errorf("after the file changed: %s", got)
	}
	files(first)
	if got := seen("bob"); got != "yes no" {
		t.Errorf("the change they saw is back: %s", got)
	}
	expect(t, "unmark", mark("bob", "a.go", first, false), 200, "viewed", "no")
	if got := seen("bob"); got != "no no" {
		t.Errorf("unmarked: %s", got)
	}
}

func suggest(body string) string { return "Better:\n```suggestion\n" + body + "\n```\n" }

// suggests writes a comment on lines and returns its id.
func (s threadServer) suggests(t *testing.T, start, line int, body string) string {
	t.Helper()
	about := map[string]any{"head": tipSource, "path": "a.go", "body": body}
	if line != 0 {
		about["start_line"], about["line"] = start, line
	}
	raw, err := json.Marshal(about)
	if err != nil {
		t.Fatal(err)
	}
	made := s.comment(t, "bob", string(raw))
	expect(t, "a suggestion", made, 201)
	return fmt.Sprint(object(t, itemsOf(t, made.body["comments"])[0])["id"])
}

func (s threadServer) apply(t *testing.T, who, head string, ids ...string) answer {
	t.Helper()
	raw, err := json.Marshal(map[string]any{"head": head, "comments": ids})
	if err != nil {
		t.Fatal(err)
	}
	return s.w.as(t, who, "PUT", pullOne+"/suggestions", string(raw))
}

// Suggestions become one commit on the source branch, made and recorded as any push of the one who applies them.
func TestSuggestionsAreAppliedAsACommitByTheLedger(t *testing.T) {
	s := newThreadServer(t)
	s.fb.prepared = gitview.Prepared{Ref: "refs/heads/topic", Old: tipSource, Commit: hex("a"), Parent: tipSource}
	one, two := s.suggests(t, 2, 3, suggest("TWO")), s.suggests(t, 5, 5, suggest("FIVE\nSIX"))
	made := s.apply(t, "ann", tipSource, one, two)
	expect(t, "apply", made, 201, "commit", hex("a"), "branch", "topic")
	w := s.fb.lastWrite
	if w.Branch != "topic" || w.NewBranch != "" || w.Base != tipSource || len(w.Changes) != 1 || w.Changes[0].Path != "a.go" || w.Changes[0].Text == nil || *w.Changes[0].Text != "one\nTWO\nfour\nFIVE\nSIX\n" {
		t.Errorf("the commit asked for: %+v", w)
	}
	if !strings.HasPrefix(w.Message, "Apply 2 suggestions from the review of #1") {
		t.Errorf("its message: %q", w.Message)
	}
	if n := kindCount(s.w.kinds(), git.KindPushRefUpdated); n != 1 {
		t.Errorf("%d pushes on the trail, want 1", n)
	}
}

func TestSeveralSuggestionsAreOneCommitAndOverlapsAreExplained(t *testing.T) {
	s := newThreadServer(t)
	one, two := s.suggests(t, 2, 3, suggest("x")), s.suggests(t, 3, 3, suggest("y"))
	plain, whole := s.suggests(t, 1, 1, "Just words"), s.suggests(t, 0, 0, suggest("z"))
	for name, c := range map[string]struct {
		answer answer
		status int
		words  string
	}{
		"overlap":             {s.apply(t, "ann", tipSource, one, two), 422, "uggestions 1 and 2 are about the same lines"},
		"one twice":           {s.apply(t, "ann", tipSource, one, one), 422, "Name each comment once"},
		"none":                {s.apply(t, "ann", tipSource), 400, ""},
		"no suggestion":       {s.apply(t, "ann", tipSource, one, plain), 422, "suggests nothing"},
		"a comment on a file": {s.apply(t, "ann", tipSource, whole), 422, "about none"},
		"of no pull request":  {s.apply(t, "ann", tipSource, "0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a92"), 422, "Suggestion 1 of 1 is no comment"},
		"another head":        {s.apply(t, "ann", hex("b"), one), 409, "the code changed"},
	} {
		if c.answer.status != c.status || !strings.Contains(fmt.Sprint(c.answer.body["detail"]), c.words) {
			t.Errorf("%s: %+v", name, c.answer)
		}
	}
	s.pushAs(t, ann, "topic", tipSource, hex("a"))
	if a := s.apply(t, "ann", hex("a"), one); a.status != 409 || !strings.Contains(fmt.Sprint(a.body["detail"]), "still being looked at") {
		t.Errorf("before the lines were looked for: %+v", a)
	}
	s.code.patches[tipSource+" "+hex("a")+" a.go"] = "@@ -2,1 +2,1 @@\n-two\n+2\n"
	if err := s.settles(t); err != nil {
		t.Fatal(err)
	}
	if a := s.apply(t, "ann", hex("a"), one); a.status != 422 || !strings.Contains(fmt.Sprint(a.body["detail"]), "were changed since") {
		t.Errorf("an outdated suggestion: %+v", a)
	}
	if n := s.fb.times("prepare"); n != 0 {
		t.Errorf("a refused request made %d commits", n)
	}
}
