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
		{"tests that print no coverage", "ok  \tx/a\t0.1s\nok  \tx/b\t0.1s\tcoverage: 100.0% of statements\n", 1, "x/a: its tests passed but printed no coverage"},
		{"a cached package prints coverage", "ok  \tx/a\t(cached)\tcoverage: 100.0% of statements\n", 1, ""},
		{"nothing measured", "?   \tx/a\t[no test files]\n", 0, "holds no coverage"},
		{"an empty report", "", 0, "holds no coverage"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			res, err := Check(strings.NewReader(c.report), 80)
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
	if _, err := Check(brokenReader{}, 80); err == nil {
		t.Fatal("a report that cannot be read must be an error")
	}
}

func TestFloorFromRules(t *testing.T) {
	if got, err := FloorFromRules(strings.NewReader(`{"coverage_floor": 85, "bans": []}`)); err != nil || got != 85 {
		t.Fatalf("got %v, %v", got, err)
	}
	for _, bad := range []string{`{`, `{}`, `{"coverage_floor": 0}`, `{"coverage_floor": 101}`} {
		if _, err := FloorFromRules(strings.NewReader(bad)); err == nil {
			t.Errorf("%q was accepted", bad)
		}
	}
}

func TestCheckDoesNotJudgeGeneratedDirectories(t *testing.T) {
	report := "\tx/gen/out\t\tcoverage: 0.0% of statements\nok  \tx/b\t0.1s\tcoverage: 100.0% of statements\n"
	res, err := Check(strings.NewReader(report), Floor, "gen/out")
	if err != nil || len(res.Problems) != 0 || res.Measured != 1 {
		t.Fatalf("%+v, %v", res, err)
	}
	if res, err = Check(strings.NewReader(report), Floor); err != nil || len(res.Problems) != 1 {
		t.Fatalf("without the list the package is judged: %+v", res)
	}
}
