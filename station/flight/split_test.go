package flight

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/station/agent"
	"github.com/jk-magic-creations/launchway-kernel/station/client"
	"github.com/jk-magic-creations/launchway-kernel/station/reports/testresults"
)

const listCommand = "go list ./..."

// aPart makes the step the server gives the second of three parts of a divided one.
func aPart(w *stepWork) {
	w.Run = "xargs go test -json > tests.json"
	w.Split = &splitWork{List: listCommand, Part: 2, Parts: 3}
	w.Reports.Tests = []string{"tests.json"}
}

// partRig runs a part whose list prints what is given; the commands are run by run, which may be nil.
func partRig(t *testing.T, list string, given shareBody, run func(s agent.Step) (agent.Outcome, error)) *rig {
	t.Helper()
	return partRigWith(t, nil, list, given, run)
}

// partRigWith is partRig for a part that change alters.
func partRigWith(t *testing.T, change func(*stepWork), list string, given shareBody, run func(s agent.Step) (agent.Outcome, error)) *rig {
	t.Helper()
	r := newRig(t, func(w *stepWork) {
		if aPart(w); change != nil {
			change(w)
		}
	}, func(stdout io.Writer, s agent.Step) (agent.Outcome, error) {
		if s.Commands[0] == listCommand {
			_, err := io.WriteString(stdout, list)
			return agent.Outcome{}, errors.Join(err, os.MkdirAll(filepath.Join(s.Workspace, ".git"), 0o750)) // what a checkout leaves
		}
		if run == nil {
			return agent.Outcome{}, nil
		}
		return run(s)
	})
	raw, err := json.Marshal(given)
	if err != nil {
		t.Fatal(err)
	}
	r.m.share = string(raw)
	return r
}

// logText is the log of the only step of a rig.
func logText(t *testing.T, r *rig) string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(r.dirs.logs, "*.log"))
	if err != nil || len(files) != 1 {
		t.Fatalf("logs: %v, %v", files, err)
	}
	raw, err := os.ReadFile(files[0])
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// A part sends what its list printed, and its commands get the items the server answered: in a file, and on standard input by a line of the platform's
// own. An item is never in the script. How long each took is reported in their order.
func TestAPartRunsWithTheItemsTheServerGaveIt(t *testing.T) {
	odd := "example/b;touch $(x)"
	var read string
	r := partRig(t, "example/a\n\n  example/c \nexample/b;touch $(x)\n", shareBody{Items: []string{odd, "example/c"}, DealtBy: "time", ExpectedMs: 61000}, func(s agent.Step) (agent.Outcome, error) {
		raw, err := os.ReadFile(filepath.Join(s.Workspace, partFileInGit))
		read = string(raw)
		if info, serr := os.Stat(filepath.Join(s.Workspace, partFileInGit)); serr != nil || info.Mode().Perm() != readable {
			t.Errorf("the file of the items: %v, %v: want one that any user of the image can read", info, serr)
		}
		results := `{"Action":"pass","Package":"example/c","Test":"TestX","Elapsed":1.5}` + "\n" + `{"Action":"pass","Package":"example/c","Elapsed":2.25}` + "\n"
		return agent.Outcome{}, errors.Join(err, os.WriteFile(filepath.Join(s.Workspace, "tests.json"), []byte(results), 0o600))
	})
	_, sent, err := r.handle(work(t, 7))
	if err != nil || sent.Outcome != outcomeSucceeded || sent.Idle || !slices.Equal(sent.ItemTimes, []int64{-1, 2250}) {
		t.Fatalf("%+v, %v", sent, err)
	}
	if want := odd + "\nexample/c\n"; read != want {
		t.Errorf("the file of the items holds %q, want %q", read, want)
	}
	if len(r.e.steps) != 2 {
		t.Fatalf("%d runs, want the list and the commands", len(r.e.steps))
	}
	s := r.e.steps[1]
	if !slices.Equal(s.Commands, []string{`exec <"$LAUNCHWAY_PART_FILE"`, "xargs go test -json > tests.json"}) {
		t.Errorf("the commands are %q", s.Commands)
	}
	if !slices.Contains(s.Env, "LAUNCHWAY_PART_FILE=/workspace/"+partFileInGit) {
		t.Errorf("the commands are not told of the file: %q", s.Env)
	}
	if body := r.m.allBodies(); !strings.Contains(body, `/split {"fence":7,"items":["example/a","example/c","example/b;touch $(x)"]}`) {
		t.Errorf("the list was not sent as it was printed:\n%s", body)
	}
	if text := logText(t, r); !strings.Contains(text, "part=2 parts=3 items=2 of=3 dealt_by=time expected=1m1s") {
		t.Errorf("the log does not say what the part has to do:\n%s", text)
	}
}

// A part with nothing to do succeeds and runs nothing.
func TestAPartWithNothingToDoRunsNothing(t *testing.T) {
	r := partRig(t, "a\n", shareBody{Items: []string{}, DealtBy: "name"}, nil)
	_, sent, err := r.handle(work(t, 1))
	if err != nil || sent.Outcome != outcomeSucceeded || sent.Code != stepOK || !sent.Idle || sent.ImageDigest != goodDigest || sent.Tests != nil {
		t.Fatalf("%+v, %v", sent, err)
	}
	if len(r.e.steps) != 1 || !strings.Contains(logText(t, r), "this part has nothing to do") {
		t.Errorf("%d runs, log:\n%s", len(r.e.steps), logText(t, r))
	}
}

// A list that names other items than the one the step was divided by would leave one out: the part does not run, and its log names them.
func TestAPartWhoseListDiffersDoesNotRunAndNamesWhatDiffers(t *testing.T) {
	r := partRig(t, "a\nc\n", shareBody{Differs: true, Missing: []string{"b"}, New: []string{"c"}, MissingCount: 1, NewCount: 1}, nil)
	_, sent, err := r.handle(work(t, 1))
	if err != nil || sent.Outcome != outcomeFailed || sent.Code != stepListDiffers || len(r.e.steps) != 1 {
		t.Fatalf("%+v, %v, %d runs", sent, err, len(r.e.steps))
	}
	if text := logText(t, r); !strings.Contains(text, `"missing from this list" item=b`) || !strings.Contains(text, `"only in this list" item=c`) {
		t.Errorf("the log does not name them:\n%s", text)
	}
}

// A list that is no list fails the step with a code of its own, before the server is asked and before the commands run.
func TestAListThatCannotBeUsedFailsThePart(t *testing.T) {
	for name, c := range map[string]struct{ list, code, said string }{
		"a control character": {"a\x1b[31m\n", stepListFailed, "control character"},
		"not text":            {"\xff\xfe\n", stepListFailed, "not text"},
		"nothing":             {"", stepListEmpty, "named nothing"},
		"empty lines":         {"\n  \n", stepListEmpty, "named nothing"},
		"a long line":         {strings.Repeat("a", 1001) + "\n", stepListTooLong, "a line of its list is too long"},
		"many items":          {strings.Repeat("a\n", 10_001), stepListTooLong, "too many items"},
		"much text":           {strings.Repeat(strings.Repeat("a", 999)+"\n", 600), stepListTooLong, "printed too much"},
	} {
		r := partRig(t, c.list, shareBody{Items: []string{"a"}}, nil)
		_, sent, err := r.handle(work(t, 1))
		if err != nil || sent.Outcome != outcomeFailed || sent.Code != c.code || len(r.e.steps) != 1 || slices.Contains(r.m.parts(), "split") {
			t.Errorf("%s: %+v, %v, %d runs, calls %v", name, sent, err, len(r.e.steps), r.m.parts())
		}
		if text := logText(t, r); !strings.Contains(text, c.said) {
			t.Errorf("%s: the log does not say why:\n%s", name, text)
		}
	}
}

// A list that ends with an error is not used, whatever it printed.
func TestAListThatFailsIsNotUsed(t *testing.T) {
	r := newRig(t, aPart, func(stdout io.Writer, _ agent.Step) (agent.Outcome, error) {
		_, err := io.WriteString(stdout, "a\n")
		return agent.Outcome{Exit: 3}, err
	})
	if _, sent, err := r.handle(work(t, 1)); err != nil || sent.Code != stepListFailed || len(r.e.steps) != 1 {
		t.Fatalf("%+v, %v, %d runs", sent, err, len(r.e.steps))
	}
}

// The server's refusal of a list is a failure of the list; a server that cannot be reached is none, and the step may be tried again.
func TestAListTheServerDoesNotTake(t *testing.T) {
	for want, answer := range map[string]error{
		stepListFailed:  &client.Error{Status: 422, Code: "unprocessable"},
		stepListTooLong: &client.Error{Status: 413, Code: "payload_too_large"},
		stepCouldNotRun: errors.New("no route"),
	} {
		r := partRig(t, "a\n", shareBody{}, nil)
		r.m.failure = map[string]error{"split": answer}
		if _, sent, err := r.handle(work(t, 1)); err != nil || sent.Code != want || len(r.e.steps) != 1 {
			t.Errorf("%v: %+v, %v, %d runs", answer, sent, err, len(r.e.steps))
		}
	}
}

// The list ran in the workspace and may have left anything there. The items are never written through a link it made.
func TestTheItemsAreNotWrittenThroughALink(t *testing.T) {
	outside := filepath.Join(t.TempDir(), "theirs")
	if err := os.WriteFile(outside, []byte("kept"), 0o600); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(dir, partFile)); err != nil {
		t.Fatal(err)
	}
	if err := writeItems(dir, partFile, []string{"a"}); err != nil {
		t.Fatal(err)
	}
	theirs, err := fs.ReadFile(os.DirFS(filepath.Dir(outside)), "theirs")
	ours, oerr := fs.ReadFile(os.DirFS(dir), partFile)
	if err != nil || oerr != nil || string(theirs) != "kept" || string(ours) != "a\n" {
		t.Errorf("outside %q (%v), in the workspace %q (%v)", theirs, err, ours, oerr)
	}
	if err = os.Symlink(filepath.Dir(outside), filepath.Join(dir, ".git")); err != nil {
		t.Fatal(err)
	}
	if err = writeItems(dir, partFileInGit, []string{"a"}); err == nil {
		t.Error("the items were written through a link in place of .git")
	}
}

// An item is matched with what the results call it: a package, a file wherever its path begins, a module, a class.
func TestAnItemIsMatchedWithWhatTheResultsCallIt(t *testing.T) {
	for _, c := range []struct {
		items []string
		cases []testresults.Case
		want  string
	}{
		{[]string{"example/m/a", "example/m/b"}, []testresults.Case{{Suite: "example/m/a", DurationMs: 5}, {Suite: "example/m/a", DurationMs: 6}}, "[11 -1]"},
		{[]string{"./web/a.test.ts", "web/b.test.ts"}, []testresults.Case{{File: "/workspace/web/a.test.ts", DurationMs: 5}, {File: "web/b.test.ts", DurationMs: 7}}, "[5 7]"},
		{[]string{"tests/test_a.py", "tests/test_b.py"}, []testresults.Case{{Suite: "tests.test_b.TestB", DurationMs: 9}}, "[-1 9]"},
		{[]string{"com.acme.FooTest", "com.acme.BarTest"}, []testresults.Case{{Suite: "com.acme.BarTest", DurationMs: 3}}, "[-1 3]"},
		{[]string{"a/x.js", "b/x.js"}, []testresults.Case{{File: "x.js", DurationMs: 3}}, "[]"},
		{[]string{"a"}, []testresults.Case{{Suite: "nobody", DurationMs: 3}}, "[]"},
	} {
		timer := timerOf(&share{items: c.items})
		timer.next()
		for _, one := range c.cases {
			timer.test(one)
		}
		timer.keep()
		timer.next() // a file that ends before it was read whole counts for nothing
		for _, one := range c.cases {
			timer.test(one)
		}
		timer.next()
		timer.keep()
		if got := fmt.Sprint(timer.taken()); got != c.want {
			t.Errorf("%v with %+v: %s, want %s", c.items, c.cases, got, c.want)
		}
	}
}
