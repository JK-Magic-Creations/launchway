package gates

import (
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
)

const shardGate = "scripts/ci/shard-test.sh"

const shardFixture = `package fx

import (
	"os"
	"testing"
)

var shared int

func TestOne(t *testing.T) { One() }

func TestTwo(t *testing.T) { Two() }

func TestThree(t *testing.T) {
	if _, err := os.Stat("broken"); err == nil {
		t.Fatal("the planted failure")
	}
	if _, err := os.Stat("exits"); err == nil {
		os.Exit(0)
	}
	if _, err := os.Stat("races"); err == nil {
		done := make(chan struct{})
		go func() { shared++; close(done) }()
		shared++
		<-done
	}
}
`

// The split run of a package's tests refuses what go test refuses, in whichever shard it happens, and prints the coverage of the
// shards joined: neither half alone reaches it.
func TestShardedTestsRefuseWhatGoTestRefuses(t *testing.T) {
	t.Parallel()
	needTools(t, "go", "shardtest")
	for name, c := range map[string]struct{ planted, mention string }{
		"nothing":       {"", ""},
		"a failure":     {"broken", "the planted failure"},
		"a silent exit": {"exits", "TestThree"},
		"a data race":   {"races", "DATA RACE"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			files := map[string]string{
				"go.mod":     "module example.invalid/f\n\ngo " + repoGoVersion(t) + "\n",
				"fx.go":      "// Package fx is a fixture.\npackage fx\n\n// One is one.\nfunc One() int { return 1 }\n\n// Two is two.\nfunc Two() int { return 2 }\n",
				"fx_test.go": shardFixture,
			}
			if c.planted != "" {
				files[c.planted] = "x"
			}
			dir := testlib.WriteTree(t, files)
			r := command(t, dir, []string{"TMPDIR=" + t.TempDir(), "GOFLAGS="}, "sh", testlib.Root(t)+"/"+shardGate, ".", "3", "5m", "no-times")
			if c.planted != "" {
				refuses(t, r, c.mention)
				return
			}
			accepts(t, r)
			if !strings.Contains(r.output, "coverage: 100.0% of statements (3 tests in 3 shards)") {
				t.Fatalf("the coverage of the shards was not joined:\n%s", r.output)
			}
		})
	}
}
