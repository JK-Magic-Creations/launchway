package testresults

import (
	"strings"
	"testing"
)

// What a person needs from a go test stream: every package's failures by
// name, with the output that says why, and nothing the framework adds.

// reason is everything a case says about why it ended as it did.
func reason(c Case) string { return c.Message + "\n" + c.Details + "\n" + c.Output }

func failureIn(t *testing.T, r *Report, suite, name string) Case {
	t.Helper()
	for _, c := range r.Cases {
		if c.Suite == suite && c.Name == name && (c.Status == Failed || c.Status == Errored) {
			return c
		}
	}
	t.Fatalf("no failure %s %s among %d cases", suite, name, len(r.Cases))
	return Case{}
}

func TestEveryFailureOfAGoStreamIsNamedWithItsOutput(t *testing.T) {
	r := parseSample(t, "go-test.json")
	for _, want := range []struct{ suite, name, says string }{
		{"example.com/app/calc", "TestDiv", "calc_test.go:22: Div(1, 0) = 0, want an error"},
		{"example.com/app/calc", "TestTable/three", ""},
		{"example.com/app/crash", "TestWorkerStop", "panic: close of closed channel"},
	} {
		if got := reason(failureIn(t, r, want.suite, want.name)); !strings.Contains(got, want.says) {
			t.Errorf("%s %s does not say %q:\n%s", want.suite, want.name, want.says, got)
		}
	}
	for _, c := range r.Cases {
		if all := reason(c); strings.Contains(all, "=== RUN") || strings.Contains(all, "--- FAIL") {
			t.Errorf("%s %s holds framework lines:\n%s", c.Suite, c.Name, all)
		}
	}
}

// A build error fails a package with no failing test; its reason is still there.
func TestAGoPackageThatDidNotBuildSaysWhy(t *testing.T) {
	r := parseSample(t, "go-test.json")
	for _, c := range r.Cases {
		if strings.Contains(c.Suite+" "+c.Name, "example.com/app/broken") && strings.Contains(reason(c), "undefined: strings.Cutt") {
			return
		}
	}
	t.Errorf("the build error of example.com/app/broken is not reported: %+v", r.Cases)
}

func TestAPassingGoStreamHasNoFailure(t *testing.T) {
	r := parseSample(t, "go-test-pass.json")
	if r.Counts.Failed != 0 || r.Counts.Errored != 0 || r.Counts.Total == 0 {
		t.Errorf("counts %+v", r.Counts)
	}
}

// Go 1.27 adds an OutputType field after Output in each line; real streams are
// read as well.
func TestARealGoStreamSaysWhyEachTestFailed(t *testing.T) {
	r := parseSample(t, "go-test-real-1.27-failures.json")
	for _, want := range []struct{ suite, name, says string }{
		{"example.com/demo/subproc", "TestChildSaysWhy", "child: fatal: the reason is here"},
		{"example.com/demo/subproc", "TestParent/three", ""},
	} {
		if got := reason(failureIn(t, r, want.suite, want.name)); !strings.Contains(got, want.says) {
			t.Errorf("%s does not say %q:\n%s", want.name, want.says, got)
		}
	}
	var all strings.Builder
	for _, c := range r.Cases {
		all.WriteString(c.Suite + "\n" + reason(c))
	}
	for _, want := range []string{"panic: assignment to entry in nil map", "example.com/demo/mainfail", "setup: cannot reach the database", "undefined: undefinedName"} {
		if !strings.Contains(all.String(), want) {
			t.Errorf("the report does not contain %q", want)
		}
	}
	r = parseSample(t, "go-test-real-failing-test.json")
	got := reason(failureIn(t, r, "example.com/demo/storage", "TestQuotas"))
	if !strings.Contains(got, "multiple updates for 'refs/heads/main'") {
		t.Errorf("the reason of the failure is not in the report:\n%s", got)
	}
}
