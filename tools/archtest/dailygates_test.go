package archtest

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
)

// perChangeGates are the gates every change runs, in the list the pipeline and `make check` share: all of them stay there. A gate
// that is added to the list needs no edit here; a gate that leaves it is refused.
var perChangeGates = []string{"fmt", "vet", "tidy", "generated", "arch", "lint", "lint-shell", "docs", "vulncheck", "licenses", "secrets", "test"}

// dailyGates are the gates that run once a day on main, and never on a change.
var dailyGates = []string{"judge-e2e", "real-store", "judge-go-e2e"}

var dailyLine = regexp.MustCompile(`(?m)^DAILY_GATES\s*:=(.*)$`)

// dailyFindings checks the two lists of a Makefile: the per-change list holds every gate of perChangeGates and none of dailyGates,
// and the daily list is exactly dailyGates. A target that runs them is `daily`.
func dailyFindings(makefile string) []string {
	var out []string
	gates := gatesLine.FindStringSubmatch(makefile)
	daily := dailyLine.FindStringSubmatch(makefile)
	if gates == nil {
		return []string{"Makefile: no GATES list found"}
	}
	if daily == nil {
		return []string{"Makefile: no DAILY_GATES list found"}
	}
	per, day := strings.Fields(gates[1]), strings.Fields(daily[1])
	for _, g := range perChangeGates {
		if !slices.Contains(per, g) {
			out = append(out, "the per-change list GATES lacks the gate "+g)
		}
	}
	for _, g := range dailyGates {
		if slices.Contains(per, g) {
			out = append(out, "the per-change list GATES holds the daily gate "+g+": it runs once a day, not on every change")
		}
	}
	if !slices.Equal(day, dailyGates) {
		out = append(out, "DAILY_GATES is "+strings.Join(day, " ")+", and must be "+strings.Join(dailyGates, " "))
	}
	if !strings.Contains(makefile, "\ndaily:") {
		out = append(out, "Makefile: no daily target that runs DAILY_GATES")
	}
	return out
}

func TestTheDailyGateIsNotInThePerChangeList(t *testing.T) {
	data, err := os.ReadFile(filepath.Clean(filepath.Join(testlib.Root(t), "Makefile")))
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range dailyFindings(string(data)) {
		t.Error(f)
	}
}

func TestADailyListThatIsWrongIsRefused(t *testing.T) {
	good := "GATES := fmt vet tidy generated arch lint lint-shell docs vulncheck licenses secrets test\nDAILY_GATES := judge-e2e real-store judge-go-e2e\n\ndaily:\n\ttrue\n"
	if f := dailyFindings(good); len(f) != 0 {
		t.Fatalf("a good Makefile was refused: %v", f)
	}
	cases := map[string]struct{ makefile, want string }{
		"the daily gate back in the list": {strings.Replace(good, "secrets test", "secrets judge-e2e test", 1), "holds the daily gate"},
		"a per-change gate dropped":       {strings.Replace(good, " vulncheck", "", 1), "lacks the gate vulncheck"},
		"the test gate dropped":           {strings.Replace(good, " test\n", "\n", 1), "lacks the gate test"},
		"the daily list emptied":          {strings.Replace(good, "DAILY_GATES := judge-e2e real-store judge-go-e2e", "DAILY_GATES :=", 1), "DAILY_GATES is"},
		"another gate made daily":         {strings.Replace(good, "DAILY_GATES := judge-e2e real-store judge-go-e2e", "DAILY_GATES := judge-e2e real-store judge-go-e2e lint", 1), "DAILY_GATES is"},
		"no daily list":                   {strings.Replace(good, "DAILY_GATES := judge-e2e real-store judge-go-e2e\n", "", 1), "no DAILY_GATES"},
		"no daily target":                 {strings.Replace(good, "daily:", "weekly:", 1), "no daily target"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			found := strings.Join(dailyFindings(c.makefile), "\n")
			if !strings.Contains(found, c.want) {
				t.Errorf("want a finding with %q, got %q", c.want, found)
			}
		})
	}
}
