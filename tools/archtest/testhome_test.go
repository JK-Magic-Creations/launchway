package archtest

import (
	"strings"
	"testing"
)

// probeRules is the repository's rules and two of a test home's own: an import rule and a ref rule whose test_home is kernel/probe.
func probeRules(t *testing.T, home []string) ruleFile {
	t.Helper()
	rules := repoRuleFile(t)
	rules.Bans = append(rules.Bans,
		rule{ID: "probe-import", Kind: "kernelimport", Targets: []string{"kernel/probetarget"}, Scope: "all", Home: home, TestHome: []string{"kernel/probe"}, Reason: "r", Use: "u"},
		rule{ID: "probe-ref", Kind: "ref", Targets: []string{"os.Getenv"}, Scope: "all", Home: home, TestHome: []string{"kernel/probe"}, Reason: "r", Use: "u"},
	)
	return rules
}

func probeFindings(t *testing.T, rules ruleFile, files map[string]string) string {
	t.Helper()
	files["internal/testlib/testlib.go"] = testlibStub
	got, err := scanBans(writeTree(t, files), rules)
	if err != nil {
		t.Fatal(err)
	}
	var probes []string
	for _, g := range got {
		if strings.Contains(g, "[probe-") {
			probes = append(probes, g)
		}
	}
	return strings.Join(probes, "\n")
}

func TestATestHomeAllowsTheTargetOnlyInTestFiles(t *testing.T) {
	const importOf = "package p\n\nimport _ \"github.com/jk-magic-creations/launchway-kernel/kernel/probetarget\"\n"
	const refOf = "package p\n\nimport \"os\"\n\nfunc f() { _ = os.Getenv(\"X\") }\n"
	for _, c := range []struct {
		name, path, src, want string
	}{
		{"an import in a test file of the test home", "kernel/probe/p_test.go", importOf, ""},
		{"an import in a production file of the test home", "kernel/probe/p.go", importOf, "[probe-import]"},
		{"an import in a test file under the test home", "kernel/probe/sub/p_test.go", importOf, "[probe-import]"},
		{"an import in a test file elsewhere", "kernel/other/p_test.go", importOf, "[probe-import]"},
		{"a ref in a test file of the test home", "kernel/probe/p_test.go", refOf, ""},
		{"a ref in a production file of the test home", "kernel/probe/p.go", refOf, "[probe-ref]"},
		{"a ref in a test file under the test home", "kernel/probe/sub/p_test.go", refOf, "[probe-ref]"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			got := probeFindings(t, probeRules(t, nil), map[string]string{c.path: c.src})
			if c.want == "" && got != "" {
				t.Fatalf("a test file of the test home was refused:\n%s", got)
			}
			if c.want != "" && !strings.Contains(got, c.want) {
				t.Fatalf("expected a refusal by %s, got:\n%s", c.want, got)
			}
		})
	}
}

func TestATestHomeIsRefusedWhereItMeansNothingOrContradictsAHome(t *testing.T) {
	for name, r := range map[string]rule{
		"a kind that takes none": {ID: "a", Kind: "literal", Scope: "all", Reason: "r", Use: "u", TestHome: []string{"kernel/x"}},
		"a rule of code only":    {ID: "a", Kind: "ref", Scope: "code", Reason: "r", Use: "u", TestHome: []string{"kernel/x"}},
		"a directory in both":    {ID: "a", Kind: "ref", Scope: "all", Reason: "r", Use: "u", Home: []string{"kernel/x"}, TestHome: []string{"kernel/x"}},
	} {
		if err := validateRules([]rule{r}); err == nil {
			t.Errorf("%s: the rule was accepted", name)
		}
	}
	if err := validateRules([]rule{{ID: "a", Kind: "kernelimport", Scope: "all", Reason: "r", Use: "u", TestHome: []string{"kernel/x"}}}); err != nil {
		t.Errorf("a plain test_home was refused: %v", err)
	}
}
