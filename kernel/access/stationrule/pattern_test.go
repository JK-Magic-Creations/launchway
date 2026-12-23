package stationrule_test

import (
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access/stationrule"
)

// What a pipeline file may ask for, a Station can be given: the contract and the page that writes the command take the same
// labels as the rule the file and the queue use.
func TestEveryCopyOfTheLabelPatternIsTheRule(t *testing.T) {
	repository, err := os.OpenRoot("../../..")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if cerr := repository.Close(); cerr != nil {
			t.Error(cerr)
		}
	})
	for file, find := range map[string]*regexp.Regexp{
		"kernel/access/contract.yaml":        regexp.MustCompile(`"A label:[^"]*", pattern: "([^"]+)"`),
		"api/openapi.yaml":                   regexp.MustCompile(`A label:[^\n]*\n(?:\s+\w+:[^\n]*\n)*?\s+pattern: (\S+)`),
		"web/src/pages/stations/commands.ts": regexp.MustCompile(`const labelPattern = /(.+)/;`),
	} {
		text, err := repository.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		found := find.FindAllStringSubmatch(string(text), -1)
		if len(found) == 0 {
			t.Errorf("%s: no label pattern found", file)
		}
		for _, m := range found {
			if got := strings.Trim(m[1], `'"`); got != stationrule.LabelPattern {
				t.Errorf("%s: %s, the rule is %s", file, got, stationrule.LabelPattern)
			}
		}
	}
}
