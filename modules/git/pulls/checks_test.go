package pulls_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/modules/git/pulls"
)

// A required check is satisfied by the result of the target's own pipeline file, for the very commit, from the newest run.
func TestARequiredCheckIsJudgedByTheNewestResultForTheCommit(t *testing.T) {
	const head, before = "h2", "h1"
	of := func(step string, run int64, state pulls.CheckState) pulls.Check {
		return pulls.Check{Source: "s", Name: "build", Step: step, Head: head, Run: run, State: state}
	}
	other := func(c pulls.Check, change func(*pulls.Check)) pulls.Check { change(&c); return c }
	for name, c := range map[string]struct {
		required string
		got      []pulls.Check
		want     pulls.CheckState
	}{
		"nothing reported":                  {"build", nil, pulls.CheckMissing},
		"passed":                            {"build", []pulls.Check{of("", 2, pulls.CheckPassed)}, pulls.CheckPassed},
		"not for this change":               {"build", []pulls.Check{of("", 2, pulls.CheckSkipped)}, pulls.CheckSkipped},
		"failed":                            {"build", []pulls.Check{of("", 2, pulls.CheckFailed)}, pulls.CheckFailed},
		"another commit":                    {"build", []pulls.Check{other(of("", 2, pulls.CheckPassed), func(c *pulls.Check) { c.Head = before })}, pulls.CheckMissing},
		"the change's own file":             {"build", []pulls.Check{other(of("", 2, pulls.CheckPassed), func(c *pulls.Check) { c.Proposed = true })}, pulls.CheckMissing},
		"its own file failed, ours did not": {"build", []pulls.Check{of("", 2, pulls.CheckPassed), other(of("", 3, pulls.CheckFailed), func(c *pulls.Check) { c.Proposed = true })}, pulls.CheckPassed},
		"two pipelines of the name":         {"build", []pulls.Check{of("", 2, pulls.CheckPassed), other(of("", 2, pulls.CheckFailed), func(c *pulls.Check) { c.Source = "s2" })}, pulls.CheckFailed},
		"a step":                            {"build/test", []pulls.Check{of("", 2, pulls.CheckFailed), of("test", 2, pulls.CheckPassed)}, pulls.CheckPassed},
		"a step of the run before":          {"build/test", []pulls.Check{of("", 3, pulls.CheckPending), of("test", 2, pulls.CheckPassed)}, pulls.CheckPending},
		"a step whose pipeline is unknown":  {"build/test", []pulls.Check{of("test", 2, pulls.CheckPassed)}, pulls.CheckPending},
		"a step of the proposed file":       {"build/test", []pulls.Check{of("", 2, pulls.CheckPassed), other(of("test", 2, pulls.CheckPassed), func(c *pulls.Check) { c.Proposed = true })}, pulls.CheckMissing},
		"a step is not found by its name":   {"test", []pulls.Check{of("", 2, pulls.CheckPassed), of("test", 2, pulls.CheckPassed)}, pulls.CheckMissing},
		"the worst member":                  {"build/test", []pulls.Check{of("", 2, pulls.CheckFailed), of("test [linux]", 2, pulls.CheckPassed), of("test [mac]", 2, pulls.CheckFailed)}, pulls.CheckFailed},
		"one member":                        {"build/test [linux]", []pulls.Check{of("", 2, pulls.CheckFailed), of("test [linux]", 2, pulls.CheckPassed), of("test [mac]", 2, pulls.CheckFailed)}, pulls.CheckPassed},
		"another step that starts so":       {"build/test", []pulls.Check{of("", 2, pulls.CheckPassed), of("test-all [mac]", 2, pulls.CheckPassed)}, pulls.CheckMissing},
	} {
		if got := pulls.JudgeChecks([]string{c.required}, head, c.got); len(got) != 1 || got[0].Name != c.required || got[0].State != c.want {
			t.Errorf("%s: %v, want %s", name, got, c.want)
		}
	}
}

// Every state but passed and not_applicable holds a merge back, and says which checks it is about.
func TestChecksThatHoldAMergeBackAreNamed(t *testing.T) {
	got := pulls.CheckBlockers([]pulls.CheckVerdict{{Name: "a", State: pulls.CheckPassed}, {Name: "b", State: pulls.CheckSkipped}, {Name: "c", State: pulls.CheckFailed}, {Name: "d", State: pulls.CheckFailed},
		{Name: "e", State: pulls.CheckPending}, {Name: "f", State: pulls.CheckMissing}, {Name: "g", State: pulls.CheckCanceled}})
	want := []struct {
		code  pulls.Code
		words string
		whose string
	}{{pulls.BlockCheckFailed, "the checks c, d failed", "author"}, {pulls.BlockCheckFailed, "the check g was stopped", "author"}, {pulls.BlockCheckPending, "the check e has not ended", "machine"},
		{pulls.BlockCheckMissing, "the check f has not reported", "machine"}}
	if len(got) != len(want) {
		t.Fatalf("%v", got)
	}
	for i, w := range want {
		if got[i].Code != w.code || !strings.HasPrefix(got[i].Text, w.words) || got[i].Whose() != w.whose {
			t.Errorf("%d: %v (%s), want %v", i, got[i], got[i].Whose(), w)
		}
	}
	if got := pulls.CheckBlockers([]pulls.CheckVerdict{{Name: "a", State: pulls.CheckPassed}}); len(got) != 0 {
		t.Errorf("checks that passed hold it back: %v", got)
	}
}

func TestANameOfACheck(t *testing.T) {
	for _, good := range []string{"build", "build/test", "build/test [linux]", "a b"} {
		if !pulls.ValidCheckName(good) {
			t.Errorf("%q was refused", good)
		}
	}
	if bad := slices.DeleteFunc([]string{"", " a", "a ", "/a", "a/", "a\nb", "a\x1bb", "\xff", strings.Repeat("a", pulls.MaxCheckName+1)}, func(s string) bool { return !pulls.ValidCheckName(s) }); len(bad) != 0 {
		t.Errorf("%q were taken", bad)
	}
}
