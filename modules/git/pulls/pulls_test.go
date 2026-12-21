package pulls

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/modules/git/owners"
)

func TestOpeningNeedsWhatAPersonMustSay(t *testing.T) {
	ok := New{Title: "  Add b ", SourceBranch: "feature", TargetBranch: "main", Labels: []string{"bug", "bug", " "}, Reviewers: []string{"grace"}}
	if err := ok.Validate(); err != nil || ok.Title != "Add b" || !slices.Equal(ok.Labels, []string{"bug"}) || ok.Assignees == nil {
		t.Fatalf("%+v %v", ok, err)
	}
	for name, n := range map[string]New{
		"no title":    {Title: " ", SourceBranch: "a", TargetBranch: "b"},
		"long title":  {Title: strings.Repeat("t", MaxTitle+1), SourceBranch: "a", TargetBranch: "b"},
		"long body":   {Title: "x", Body: strings.Repeat("b", MaxBody+1), SourceBranch: "a", TargetBranch: "b"},
		"no source":   {Title: "x", TargetBranch: "b"},
		"no target":   {Title: "x", SourceBranch: "a"},
		"same":        {Title: "x", SourceBranch: "main", TargetBranch: "main"},
		"bad label":   {Title: "x", SourceBranch: "a", TargetBranch: "b", Labels: []string{"a\nb"}},
		"bad assign":  {Title: "x", SourceBranch: "a", TargetBranch: "b", Assignees: []string{strings.Repeat("a", 65)}},
		"bad request": {Title: "x", SourceBranch: "a", TargetBranch: "b", Reviewers: []string{"\x00"}},
		"bad group":   {Title: "x", SourceBranch: "a", TargetBranch: "b", ReviewerGroups: []string{"a\nb"}},
		"nul title":   {Title: "a\x00b", SourceBranch: "a", TargetBranch: "b"},
		"line break":  {Title: "a\nb", SourceBranch: "a", TargetBranch: "b"},
		"bad utf8":    {Title: "a\xffb", SourceBranch: "a", TargetBranch: "b"},
	} {
		if err := n.Validate(); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	fork := New{Title: "x", SourceBranch: "main", TargetBranch: "main", SourceRepo: "acme/fork"}
	if err := fork.Validate(); err != nil {
		t.Errorf("the same branch name from a fork is fine: %v", err)
	}
	many := make([]string, 51)
	for i := range many {
		many[i] = strings.Repeat("l", i+1)
	}
	if _, err := CleanNames(many, "label"); !errors.Is(err, ErrInvalid) {
		t.Errorf("too many: %v", err)
	}
}

func TestWIPTitles(t *testing.T) {
	for title, wip := range map[string]bool{"WIP: x": true, "[WIP] x": true, "draft: x": true, " Draft: x": true, "Add WIP support": false, "Wipe it": false} {
		if IsWIP(title) != wip {
			t.Errorf("%q: %v", title, !wip)
		}
	}
}

func TestStates(t *testing.T) {
	for _, s := range States() {
		if !s.Valid() {
			t.Errorf("%s", s)
		}
	}
	if State("draft").Valid() {
		t.Error("a draft is a mark, not a state")
	}
	if !errors.Is(Refuse("x"), ErrConflict) {
		t.Error("Refuse")
	}
}

func TestEveryPathToMergedPassesTheSameShape(t *testing.T) {
	type step struct {
		ev    Event
		state State
		draft bool
	}
	walk := func(state State, draft bool, steps ...step) string {
		for _, s := range steps {
			var err error
			state, draft, err = Next(state, draft, s.ev)
			if err != nil || state != s.state || draft != s.draft {
				return fmt.Sprintf("%s: %s draft=%v, want %s draft=%v (refused: %t)", s.ev, state, draft, s.state, s.draft, err != nil)
			}
		}
		return ""
	}
	for i, got := range []string{
		walk(Open, true, step{EventReady, Open, false}, step{EventDraft, Open, true}, step{EventReady, Open, false}, step{EventMerge, Merged, false}),
		walk(Open, false, step{EventQueue, Queued, false}, step{EventDequeue, Open, false}, step{EventQueue, Queued, false}, step{EventMerge, Merged, false}),
		walk(Open, true, step{EventClose, Closed, true}, step{EventReopen, Open, true}),
		walk(Open, false, step{EventClose, Closed, false}, step{EventReopen, Open, false}, step{EventMerge, Merged, false}),
	} {
		if got != "" {
			t.Errorf("path %d: %s", i, got)
		}
	}
}

func TestTheStateMachineRefusesWhatTheDiagramHasNoEdgeFor(t *testing.T) {
	cases := []struct {
		state State
		draft bool
		ev    Event
		say   string
	}{
		{Open, false, EventReady, "draft"}, {Queued, false, EventReady, "draft"}, {Open, true, EventDraft, "ready"}, {Closed, false, EventDraft, "ready"},
		{Open, true, EventQueue, "draft"}, {Queued, false, EventQueue, "already"}, {Closed, false, EventQueue, "closed"},
		{Open, false, EventDequeue, "not in"}, {Open, true, EventMerge, "draft"}, {Closed, false, EventMerge, "reopen"},
		{Closed, false, EventClose, "already closed"}, {Queued, false, EventClose, "queue"},
		{Open, false, EventReopen, "closed"}, {Merged, false, EventReopen, "merged"}, {Merged, false, EventClose, "merged"},
		{Merged, false, EventMerge, "merged"},
	}
	for _, c := range cases {
		s, d, err := Next(c.state, c.draft, c.ev)
		if !errors.Is(err, ErrConflict) || !strings.Contains(Words(err), c.say) || s != c.state || d != c.draft {
			t.Errorf("%s %v %s: %s %v %v", c.state, c.draft, c.ev, s, d, err)
		}
	}
	if _, _, err := Next("weird", false, EventMerge); !errors.Is(err, ErrInvalid) {
		t.Errorf("a state that is none: %v", err)
	}
	if _, _, err := Next(Open, false, "explode"); !errors.Is(err, ErrInvalid) {
		t.Errorf("an event that is none: %v", err)
	}
}

func TestOnlyReadyOpenPullRequestsAreGivenReviewers(t *testing.T) {
	ok := PullRequest{State: Open, Title: "Add x"}
	if !Eligible(ok, AssignOwners) || Eligible(ok, "") {
		t.Error("an open, ready pull request with a way set")
	}
	for _, p := range []PullRequest{{State: Open, Draft: true, Title: "x"}, {State: Open, Title: "WIP: x"}, {State: Closed, Title: "x"}, {State: Queued, Title: "x"}} {
		if Eligible(p, AssignOwners) {
			t.Errorf("%+v", p)
		}
	}
	for _, m := range []string{"", AssignOwners, AssignRoundRobin, AssignLeastLoaded} {
		if !ValidAssignMode(m) {
			t.Errorf("%q", m)
		}
	}
	if ValidAssignMode("random") {
		t.Error("random")
	}
}

func files(spec ...string) []owners.FileOwners {
	var out []owners.FileOwners
	for i := 0; i+1 < len(spec); i += 2 {
		out = append(out, owners.FileOwners{Path: spec[i], Owners: strings.Fields(spec[i+1])})
	}
	return out
}

func TestOwnersModeAsksEveryOwnerButNeverTheAuthorOrAPersonDone(t *testing.T) {
	people, groups := Reviewers(Pick{Mode: AssignOwners, Number: 1, Author: "ada", Done: map[string]bool{"ada": true, "dee": true},
		Groups: []string{"writers"}, Files: files("a.go", "ada bob cy", "b.go", "bob group:writers group:ops", "c.go", "dee")})
	if !slices.Equal(people, []string{"bob", "cy"}) || !slices.Equal(groups, []string{"ops"}) {
		t.Fatalf("%v %v", people, groups)
	}
}

func TestRoundRobinAndLeastLoadedAskOnePerFile(t *testing.T) {
	spec := files("a.txt", "bob cy")
	for _, n := range []int{1, 2} {
		people, _ := Reviewers(Pick{Mode: AssignRoundRobin, Number: n, Author: "ada", Done: map[string]bool{"ada": true}, Files: spec})
		if len(people) != 1 || people[0] != []string{"bob", "cy"}[n%2] {
			t.Errorf("round robin %d: %v", n, people)
		}
	}
	load := map[string]int{"bob": 3, "cy": 1}
	calls := 0
	people, _ := Reviewers(Pick{Mode: AssignLeastLoaded, Number: 1, Author: "ada", Done: map[string]bool{"ada": true},
		Files: files("a.txt", "bob cy", "b.txt", "bob cy"), Load: func(p string) int { calls++; return load[p] }})
	// The second file's owners include cy, already picked, so it is covered and asks no one more.
	if !slices.Equal(people, []string{"cy"}) || calls != 2 {
		t.Errorf("least loaded: %v after %d reads", people, calls)
	}
	// Without a way to read the load the pick falls back to turns.
	people, _ = Reviewers(Pick{Mode: AssignLeastLoaded, Number: 2, Author: "ada", Files: spec})
	if !slices.Equal(people, []string{"bob"}) {
		t.Errorf("no load: %v", people)
	}
	// An owner already involved covers the file in the one-per-file modes.
	people, _ = Reviewers(Pick{Mode: AssignRoundRobin, Number: 1, Author: "ada", Done: map[string]bool{"bob": true}, Files: spec})
	if len(people) != 0 {
		t.Errorf("covered: %v", people)
	}
	// A file only the author owns asks no one.
	if people, groups := Reviewers(Pick{Mode: AssignOwners, Author: "ada", Files: files("a", "ada")}); len(people)+len(groups) != 0 {
		t.Errorf("author only: %v %v", people, groups)
	}
}

func TestViewedMarksResetWhenTheFileChanges(t *testing.T) {
	marks := []Mark{{"a.go", "b1"}, {"b.go", "b2"}, {"gone.go", Gone}, {"back.go", Gone}}
	now := map[string]string{"a.go": "b1", "b.go": "b9", "back.go": "b5"}
	if got := StillViewed(marks, now); !slices.Equal(got, []string{"a.go", "gone.go"}) {
		t.Errorf("%v", got)
	}
	if got := StillViewed(nil, nil); got == nil || len(got) != 0 {
		t.Errorf("none is an empty list: %v", got)
	}
	if got := BlobsFor([]string{"a", "b", "c"}, map[string]string{"a": "x1", "c": ""}); got["a"] != "x1" || got["b"] != Gone || got["c"] != Gone {
		t.Errorf("%v", got)
	}
}

func TestViewedRequestsAreChecked(t *testing.T) {
	if err := CheckViewedPaths([]string{"a.go", "dir/b.go"}); err != nil {
		t.Error(err)
	}
	for _, bad := range [][]string{nil, {}, {"/abs"}, {"../x"}, {".."}, {"a/../b"}, {"a\nb"}, {""}, {"a//b"}, {strings.Repeat("a", 4097)}, make([]string, MaxViewedPaths+1)} {
		if err := CheckViewedPaths(bad); !errors.Is(err, ErrInvalid) {
			t.Errorf("%.20q: %v", bad, err)
		}
	}
}

func TestRegionsRoundTripThroughChoices(t *testing.T) {
	merged := "l1\n<<<<<<< ours\nTOPIC2\n||||||| base\nl2\n=======\nMAIN2\n>>>>>>> theirs\nl3\n<<<<<<< ours\nA\n||||||| base\nB\n=======\nC\n>>>>>>> theirs\nl4\n"
	regions, ok := ParseRegions(merged)
	if !ok || len(regions) != 5 {
		t.Fatalf("%v %+v", ok, regions)
	}
	if r := regions[1]; r.Kind != "conflict" || r.Ours != "TOPIC2\n" || r.Base != "l2\n" || r.Theirs != "MAIN2\n" || regions[0].Text != "l1\n" {
		t.Fatalf("%+v", regions)
	}
	got, err := ApplyRegions(regions, []RegionChoice{{Index: 1, Take: "ours"}, {Index: 3, Take: "theirs"}})
	if err != nil || got != "l1\nTOPIC2\nl3\nC\nl4\n" {
		t.Errorf("%q %v", got, err)
	}
	got, err = ApplyRegions(regions, []RegionChoice{{Index: 1, Take: "both"}, {Index: 3, Take: "custom", Text: "mixed\n"}})
	if err != nil || got != "l1\nTOPIC2\nMAIN2\nl3\nmixed\nl4\n" {
		t.Errorf("%q %v", got, err)
	}
	for name, choices := range map[string][]RegionChoice{
		"unanswered": {{Index: 1, Take: "ours"}},
		"twice":      {{Index: 1, Take: "ours"}, {Index: 1, Take: "theirs"}, {Index: 3, Take: "ours"}},
		"common":     {{Index: 0, Take: "ours"}, {Index: 1, Take: "ours"}, {Index: 3, Take: "ours"}},
		"unknown":    {{Index: 1, Take: "mine"}, {Index: 3, Take: "ours"}},
		"no region":  {{Index: 1, Take: "ours"}, {Index: 3, Take: "ours"}, {Index: 9, Take: "ours"}},
	} {
		if _, err := ApplyRegions(regions, choices); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestRegionsRefuseTextThatIsNotMergeFileOutput(t *testing.T) {
	for name, text := range map[string]string{
		"stray separator":  "a\n=======\nb\n",
		"stray base":       "a\n||||||| x\n",
		"stray close":      "a\n>>>>>>> x\n",
		"unclosed":         "<<<<<<< a\nx\n=======\ny\n",
		"nested open":      "<<<<<<< a\n<<<<<<< b\n",
		"no separator":     "<<<<<<< a\nx\n",
		"close before sep": "<<<<<<< a\n||||||| b\n>>>>>>> c\n",
	} {
		if _, ok := ParseRegions(text); ok {
			t.Errorf("%s was taken", name)
		}
	}
	regions, ok := ParseRegions("plain\ntext\n")
	if !ok || len(regions) != 1 || regions[0].Kind != "common" {
		t.Errorf("%v %+v", ok, regions)
	}
	if regions, ok := ParseRegions(""); !ok || len(regions) != 0 {
		t.Errorf("empty: %v %+v", ok, regions)
	}
}

func TestMarkerDetectionIgnoresUnderlines(t *testing.T) {
	for text, want := range map[string]bool{
		"Title\n=======\nBody\n":                        false,
		"<<<<<<< ours\nx\n=======\ny\n>>>>>>> theirs\n": true,
		"<<<<<<<\nx\n>>>>>>>\n":                         true,
		"a << b\n":                                      false,
		"<<<<<<< only an opening\n":                     false,
	} {
		if got := HasMarkers(text); got != want {
			t.Errorf("%q: %v", text, got)
		}
	}
}

func TestReplaceLines(t *testing.T) {
	for _, tc := range []struct {
		in         string
		s, e       int
		with, want string
	}{
		{"a\nb\nc\n", 2, 2, "B", "a\nB\nc\n"},
		{"a\nb\nc\n", 2, 3, "X\nY", "a\nX\nY\n"},
		{"a\nb\nc\n", 1, 1, "", "b\nc\n"},
		{"a\nb\nc", 3, 3, "C", "a\nb\nC\n"},
		{"a\nb\n", 1, 1, "X\n", "X\nb\n"},
	} {
		got, err := ReplaceLines(tc.in, tc.s, tc.e, tc.with)
		if err != nil || got != tc.want {
			t.Errorf("%q [%d,%d] %q: got %q %v", tc.in, tc.s, tc.e, tc.with, got, err)
		}
	}
	for _, c := range [][2]int{{2, 3}, {0, 1}, {2, 1}} {
		if _, err := ReplaceLines("a\n", c[0], c[1], "x"); !errors.Is(err, ErrConflict) {
			t.Errorf("lines %v: %v", c, err)
		}
	}
	if _, err := ReplaceLines("", 1, 1, "x"); err == nil {
		t.Error("an empty file has no lines")
	}
}

// A step repeated by for_each is a group of checks: requiring the step requires every member, and a member can be required alone.
func TestARequiredCheckTreatsAMatrixAsOne(t *testing.T) {
	checks := []Check{
		{Name: "ci", State: CheckFailed},
		{Name: "ci/test[go=1.26]", State: CheckPassed},
		{Name: "ci/test[go=1.27]", State: CheckFailed},
		{Name: "ci/lint", State: CheckPassed},
	}
	for _, tc := range []struct{ required, want string }{
		{"ci/test", CheckFailed},          // the group: its worst member
		{"test", CheckFailed},             // a bare name matches the step of that name
		{"ci/test[go=1.26]", CheckPassed}, // a member named on its own
		{"ci/test[go=1.27]", CheckFailed},
		{"lint", CheckPassed},
	} {
		if got := Required(checks, tc.required); got.State != tc.want {
			t.Errorf("%s: %+v, want %s", tc.required, got, tc.want)
		}
		if !IsRequired([]string{tc.required}, "ci/test[go=1.26]") && tc.required != "ci/test[go=1.27]" && tc.required != "ci/lint" && tc.required != "lint" {
			t.Errorf("%s should require ci/test[go=1.26]", tc.required)
		}
	}
	if IsRequired([]string{"ci/test[go=1.26]"}, "ci/test[go=1.27]") {
		t.Error("a member named on its own must not require its siblings")
	}
	if IsRequired(nil, "ci") || Matches("a", "b/c") || Matches("x/y", "z") {
		t.Error("nothing required, nothing matched")
	}
	if _, ok := memberBase("[x]"); ok {
		t.Error("a name that is only a bracket has no base")
	}
}

func TestAMissingCheckIsPendingAndOnlyAPassOrNotApplicableSatisfies(t *testing.T) {
	if got := Required(nil, "ci/test"); got.State != CheckPending || got.Name != "ci/test" || Satisfied(got.State) {
		t.Errorf("a pipeline that never ran: %+v", got)
	}
	for state, want := range map[string]bool{CheckPassed: true, CheckNotApplicable: true, CheckPending: false, CheckFailed: false, "skipped": false, "": false} {
		if Satisfied(state) != want {
			t.Errorf("%q: %v", state, !want)
		}
	}
	mixed := []Check{{Name: "ci/a[1]", State: CheckNotApplicable}, {Name: "ci/a[2]", State: CheckPassed}}
	if got := Required(mixed, "ci/a"); got.State != CheckNotApplicable || !Satisfied(got.State) {
		t.Errorf("%+v", got)
	}
	mixed = append(mixed, Check{Name: "ci/a[3]", State: CheckPending}, Check{Name: "ci/a[4]", State: "odd"})
	if got := Required(mixed, "ci/a"); got.State != "odd" || Satisfied(got.State) {
		t.Errorf("an unknown word is as bad as a failure: %+v", got)
	}
}
