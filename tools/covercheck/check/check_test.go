package check

import (
	"errors"
	"strings"
	"testing"
)

func TestCheck(t *testing.T) {
	cases := []struct {
		name     string
		report   string
		measured int
		problem  string // text expected in a problem; empty means none
	}{
		{"above the floor", "ok  \tx/a\t0.1s\tcoverage: 80.0% of statements\n", 1, ""},
		{"below the floor", "ok  \tx/a\t0.1s\tcoverage: 79.9% of statements\n", 1, "x/a: coverage 79.9%"},
		{"no tests at all", "\tx/a\t\tcoverage: 0.0% of statements\n", 1, "x/a: coverage 0.0%"},
		{"no statements", "ok  \tx/a\t0.1s\tcoverage: [no statements]\nok  \tx/b\t0.1s\tcoverage: 90.0% of statements\n", 1, ""},
		{"no test files", "?   \tx/a\t[no test files]\nok  \tx/b\t0.1s\tcoverage: 100.0% of statements\n", 1, ""},
		{"a failed package", "FAIL\tx/a\t0.1s\nok  \tx/b\t0.1s\tcoverage: 100.0% of statements\n", 1, "failed: FAIL\tx/a"},
		{"a failed test", "--- FAIL: TestA (0.00s)\nok  \tx/b\t0.1s\tcoverage: 100.0% of statements\n", 1, "failed: --- FAIL: TestA"},
		{"a failed package with coverage", "FAIL\tx/a\t0.1s\tcoverage: 95.0% of statements\n", 1, "failed: FAIL\tx/a"},
		{"nothing measured", "?   \tx/a\t[no test files]\n", 0, "holds no coverage"},
		{"an empty report", "", 0, "holds no coverage"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			res, err := Check(strings.NewReader(c.report), Floor)
			if err != nil {
				t.Fatal(err)
			}
			if res.Measured != c.measured {
				t.Errorf("measured %d packages, want %d", res.Measured, c.measured)
			}
			joined := strings.Join(res.Problems, "\n")
			if c.problem == "" && joined != "" {
				t.Errorf("unexpected problems: %s", joined)
			}
			if !strings.Contains(joined, c.problem) {
				t.Errorf("problems %q lack %q", joined, c.problem)
			}
		})
	}
}

type brokenReader struct{}

func (brokenReader) Read([]byte) (int, error) { return 0, errors.New("unreadable") }

func TestCheckReportsReadErrors(t *testing.T) {
	if _, err := Check(brokenReader{}, Floor); err == nil {
		t.Fatal("a report that cannot be read must be an error")
	}
}

func TestFloorIsEighty(t *testing.T) {
	if Floor != 80 {
		t.Fatalf("the floor is %v; the rule is 80 for every package", Floor)
	}
}
