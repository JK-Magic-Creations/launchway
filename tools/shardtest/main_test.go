package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
)

func shardtest(args ...string) (int, string) {
	var out bytes.Buffer
	code := run(args, &out, &out)
	return code, out.String()
}

const profile = "mode: atomic\nf.go:1.1,2.2 1 1\n"

// ran is the directory of a run of two shards, with the files given in place of the good ones.
func ran(t *testing.T, changed map[string]string) string {
	t.Helper()
	files := map[string]string{
		"list": "TestA\nTestB\n", "shard-1.run": "^(TestA)$", "shard-2.run": "^(TestB)$", "status-1": "0\n", "status-2": "0\n",
		"log-1": "--- PASS: TestA (0.10s)\nPASS\n", "log-2": "--- SKIP: TestB (0.00s)\nPASS\n", "cover-1": profile, "cover-2": profile,
	}
	for name, text := range changed {
		files[name] = text
	}
	return testlib.WriteTree(t, files)
}

func TestPlanWritesAPatternForEachShard(t *testing.T) {
	dir := testlib.WriteTree(t, map[string]string{"list": "TestA\nTestB\nTestC\n", "times": "TestB 9\n"})
	code, out := shardtest("plan", dir, "2", filepath.Join(dir, "times"))
	first, err := os.ReadFile(filepath.Clean(filepath.Join(dir, "shard-1.run")))
	if code != 0 || err != nil || string(first) != "^(TestB)$" {
		t.Fatal(code, out, string(first), err)
	}
	if code, out = shardtest("plan", dir, "2", filepath.Join(dir, "none")); code != 0 {
		t.Fatal("a package with no measured time:", code, out)
	}
}

func TestJudgePassesARunOfEveryTestOnce(t *testing.T) {
	dir := ran(t, nil)
	code, out := shardtest("judge", dir, "example.test/p", "12")
	if code != 0 || !strings.Contains(out, "ok  \texample.test/p\t12s\tcoverage: 100.0% of statements (2 tests in 2 shards)") || !strings.Contains(out, "skipped: TestB") {
		t.Fatal(code, out)
	}
}

func TestJudgeRefuses(t *testing.T) {
	for name, c := range map[string]struct{ file, text, want string }{
		"a failed test":      {"log-1", "--- FAIL: TestA (0.1s)\n", "TestA failed"},
		"a shard that died":  {"status-1", "66\n", "shard 1 ended with status 66"},
		"a test left out":    {"log-2", "PASS\n", "TestB is listed and no shard ran it"},
		"a test run twice":   {"log-2", "--- PASS: TestA (0.1s)\n--- PASS: TestB (0.1s)\n", "TestA ran 2 times"},
		"a listed test more": {"list", "TestA\nTestB\nTestC\n", "TestC is listed"},
	} {
		t.Run(name, func(t *testing.T) {
			code, out := shardtest("judge", ran(t, map[string]string{c.file: c.text}), "p", "1")
			if code != 1 || !strings.Contains(out, c.want) || !strings.Contains(out, "FAIL\tp") || strings.Contains(out, "coverage:") {
				t.Fatal(code, out)
			}
		})
	}
}

func TestBadInputIsAUsageError(t *testing.T) {
	empty := t.TempDir()
	broken := ran(t, map[string]string{"cover-1": "x\n"})
	for name, args := range map[string][]string{
		"no argument":         {},
		"no shard number":     {"plan", empty, "0", "t"},
		"no directory":        {"plan", filepath.Join(empty, "no"), "1", "t"},
		"no list":             {"plan", empty, "1", "t"},
		"bad times":           {"plan", ran(t, map[string]string{"t": "x\n"}), "1", "t"},
		"no run":              {"judge", empty, "p", "1"},
		"no plan":             {"judge", testlib.WriteTree(t, map[string]string{"list": "TestA\n"}), "p", "1"},
		"a broken profile":    {"judge", broken, "p", "1"},
		"a shard with no log": {"judge", testlib.WriteTree(t, map[string]string{"list": "TestA\n", "shard-1.run": "x"}), "p", "1"},
	} {
		if name == "bad times" {
			args[3] = filepath.Join(args[1], "t")
		}
		if code, out := shardtest(args...); code != 2 {
			t.Errorf("%s: exit %d: %s", name, code, out)
		}
	}
}
