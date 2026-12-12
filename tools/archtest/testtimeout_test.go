package archtest

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
)

// A gate's `go test` has one explicit limit, the Makefile's GO_TEST_TIMEOUT: go test's own default of ten minutes is a limit a loaded
// machine can reach with nothing wrong, and a limit that differs from line to line is one nobody can reason about.
var goTestCommand = regexp.MustCompile("(^|[^\\w`])go test\\b")

const wantTimeout = "-timeout $(GO_TEST_TIMEOUT)"

func timeoutFindings(makefile string) []string {
	var out []string
	if !strings.Contains(makefile, "GO_TEST_TIMEOUT :=") {
		out = append(out, "the Makefile does not define GO_TEST_TIMEOUT")
	}
	for i, line := range strings.Split(makefile, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "#") || !goTestCommand.MatchString(line) {
			continue
		}
		if !strings.Contains(line, "go test "+wantTimeout+" ") {
			out = append(out, fmt.Sprintf("Makefile:%d: a go test without %q right after it: %s", i+1, wantTimeout, strings.TrimSpace(line)))
		}
	}
	return out
}

func TestEveryGoTestLineOfTheMakefileHasTheTimeout(t *testing.T) {
	data, err := os.ReadFile(filepath.Join(testlib.Root(t), "Makefile"))
	if err != nil {
		t.Fatal(err)
	}
	if got := timeoutFindings(string(data)); len(got) > 0 {
		t.Fatal(strings.Join(got, "\n"))
	}
}

func TestATimeoutRuleRefusesEachWayToLeaveItOut(t *testing.T) {
	const define = "GO_TEST_TIMEOUT := 30m\n"
	for name, mk := range map[string]string{
		"no definition":        "t:\n\tgo test -timeout $(GO_TEST_TIMEOUT) ./...\n",
		"no timeout":           define + "t:\n\tgo test -count=1 ./...\n",
		"another timeout":      define + "t:\n\tgo test -timeout 5m ./...\n",
		"behind a variable":    define + "t:\n\t$(PG) go test -count=1 ./...\n",
		"timeout after a flag": define + "t:\n\tgo test -count=1 -timeout $(GO_TEST_TIMEOUT) ./...\n",
	} {
		if len(timeoutFindings(mk)) == 0 {
			t.Errorf("%s: accepted", name)
		}
	}
	ok := define + "# `go test` is described here\nt:\n\t$(PG) go test -timeout $(GO_TEST_TIMEOUT) -count=1 ./...\n"
	if got := timeoutFindings(ok); len(got) != 0 {
		t.Errorf("refused: %v", got)
	}
}
