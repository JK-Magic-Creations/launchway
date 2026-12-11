package archtest

import (
	"regexp"
	"strings"
	"testing"
)

var (
	checkRecipe = regexp.MustCompile(`^\t@?(?:[A-Z0-9_]+=[a-z]+ )?sh scripts/check\.sh \$\(GATES\)$`)
	gatesRecipe = regexp.MustCompile(`^\t@echo \$\(GATES\)$`)
	gatesCall   = "--no-print-directory -s gates"
)

// recipeOf returns the tab-indented lines under a target header, or false when the target is not defined once.
func recipeOf(makefile, target string) ([]string, bool) {
	lines := strings.Split(makefile, "\n")
	var found []string
	count := 0
	for i, line := range lines {
		if line != target+":" && !strings.HasPrefix(line, target+": ") {
			continue
		}
		count++
		for _, next := range lines[i+1:] {
			if !strings.HasPrefix(next, "\t") {
				break
			}
			found = append(found, next)
		}
	}
	return found, count == 1
}

// gateListFindings checks that there is one list of gates: `make check` runs exactly $(GATES) through
// scripts/check.sh and nothing else, `make gates` prints exactly $(GATES), and the judge takes its list from
// `make gates`, so the gates it runs one at a time are the gates `make check` runs.
func gateListFindings(makefile, judge string) []string {
	var out []string
	if n := len(gatesLine.FindAllString(makefile, -1)); n != 1 {
		out = append(out, "the Makefile must define GATES exactly once")
	}
	if recipe, ok := recipeOf(makefile, "check"); !ok || len(recipe) != 1 || !checkRecipe.MatchString(recipe[0]) {
		out = append(out, "the check target must be defined once and run only `sh scripts/check.sh $(GATES)`")
	}
	if recipe, ok := recipeOf(makefile, "gates"); !ok || len(recipe) != 1 || !gatesRecipe.MatchString(recipe[0]) {
		out = append(out, "the gates target must be defined once and only print $(GATES)")
	}
	if strings.Count(judge, gatesCall) != 1 {
		out = append(out, "the judge must take its list of gates from `make gates`, once")
	}
	return out
}

func TestTheJudgeAndMakeCheckRunTheSameListOfGates(t *testing.T) {
	if findings := gateListFindings(repoFile(t, "Makefile"), repoFile(t, "scripts/ci/judge.sh")); len(findings) != 0 {
		t.Fatalf("%v", findings)
	}
}

func TestGateListCheckRefusesASecondList(t *testing.T) {
	good := "GATES := a b\ncheck: tools\n\t@JUDGE_E2E_WHEN=changed sh scripts/check.sh $(GATES)\n\ngates:\n\t@echo $(GATES)\n"
	judge := "make SHELL=/bin/sh --no-print-directory -s gates\n"
	if findings := gateListFindings(good, judge); len(findings) != 0 {
		t.Fatalf("a compliant fixture was refused: %v", findings)
	}
	cases := map[string][2]string{
		"another command in check":     {strings.Replace(good, "$(GATES)\n\ngates", "$(GATES)\n\t@echo done\n\ngates", 1), judge},
		"check runs its own list":      {strings.Replace(good, "check.sh $(GATES)", "check.sh a", 1), judge},
		"gates prints its own list":    {strings.Replace(good, "echo $(GATES)", "echo a", 1), judge},
		"no gates target":              {strings.Replace(good, "gates:\n\t@echo $(GATES)\n", "", 1), judge},
		"a second definition of GATES": {good + "GATES := c\n", judge},
		"the judge has its own list":   {good, "for gate in a b; do\n"},
	}
	for name, c := range cases {
		if findings := gateListFindings(c[0], c[1]); len(findings) == 0 {
			t.Errorf("%s: no finding", name)
		}
	}
}
