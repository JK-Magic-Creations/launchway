package shard

import (
	"io"
	"slices"
	"strings"
	"testing"
)

func TestNamesKeepsTestsFuzzTargetsAndExamples(t *testing.T) {
	got, err := Names(strings.NewReader("TestA\nBenchmarkB\nFuzzC\nExampleD\ncoverage: 0.0%\n"))
	if err != nil || !slices.Equal(got, []string{"TestA", "FuzzC", "ExampleD"}) {
		t.Fatal(got, err)
	}
	if _, err = Names(strings.NewReader("PASS\n")); err == nil {
		t.Fatal("an empty list was accepted")
	}
}

func TestTimes(t *testing.T) {
	got, err := Times(strings.NewReader("# seconds\n\nTestA 2.5\n"))
	if err != nil || got["TestA"] != 2.5 || len(got) != 1 {
		t.Fatal(got, err)
	}
	for _, bad := range []string{"TestA\n", "TestA x\n", "TestA -1\n"} {
		if _, err = Times(strings.NewReader(bad)); err == nil {
			t.Errorf("%q was accepted", bad)
		}
	}
}

func TestSplitPutsEveryTestInOneShardByTime(t *testing.T) {
	names := []string{"TestA", "TestB", "TestC", "TestD", "TestE"}
	got := Split(names, map[string]float64{"TestC": 10, "TestA": 5, "TestB": 4}, 2)
	if len(got) != 2 || !slices.Equal(got[0], []string{"TestC", "TestE"}) || !slices.Equal(got[1], []string{"TestA", "TestB", "TestD"}) {
		t.Fatal(got)
	}
	if got = Split(names[:2], nil, 8); len(got) != 2 {
		t.Fatal("an empty shard:", got)
	}
}

func TestPatternRunsExactlyItsTests(t *testing.T) {
	if got := Pattern([]string{"TestA", "TestAB"}); got != "^(TestA|TestAB)$" {
		t.Fatal(got)
	}
}

func TestResultsReadsTheTopLevelLinesWherever(t *testing.T) {
	got := Results("=== RUN   TestA\n    --- PASS: TestA/sub (0.00s)\n--- PASS: TestA (1.50s)\nlevel=info msg=x--- SKIP: TestB (0.00s)\n--- FAIL: FuzzC (0.10s)\n")
	want := []Ran{{"TestA", "PASS", 1.5}, {"TestB", "SKIP", 0}, {"FuzzC", "FAIL", 0.1}}
	if !slices.Equal(got, want) {
		t.Fatal(got)
	}
}

func TestMissedNamesWhatDidNotRunOnce(t *testing.T) {
	ran := []Ran{{Name: "TestA", Outcome: "PASS"}, {Name: "TestB", Outcome: "FAIL"}, {Name: "TestC", Outcome: "PASS"}, {Name: "TestC", Outcome: "PASS"}, {Name: "TestX", Outcome: "PASS"}}
	want := []string{"TestB failed", "TestC ran 2 times", "TestD is listed and no shard ran it to its end", "TestX ran and the binary does not list it"}
	if got := Missed([]string{"TestA", "TestB", "TestC", "TestD"}, ran); !slices.Equal(got, want) {
		t.Fatal(got)
	}
}

func TestCoverageCountsABlockThatAnyShardRan(t *testing.T) {
	a, b := "mode: atomic\nf.go:1.1,2.2 3 1\nf.go:3.1,4.2 1 0\nf.go:5.1,6.2 4 0\n", "mode: atomic\nf.go:1.1,2.2 3 0\nf.go:3.1,4.2 1 7\nf.go:5.1,6.2 4 0\n"
	got, err := Coverage([]io.Reader{strings.NewReader(a), strings.NewReader(b)})
	if err != nil || got != 50 {
		t.Fatal(got, err)
	}
	for _, bad := range []string{"mode: atomic\n", "x\n", "f.go:1.1,2.2 a 1\n"} {
		if _, err = Coverage([]io.Reader{strings.NewReader(bad)}); err == nil {
			t.Errorf("%q was accepted", bad)
		}
	}
}
