package judging

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/kernel/proc"
	"github.com/jk-magic-creations/launchway-kernel/tools/judge/database"
	"github.com/jk-magic-creations/launchway-kernel/tools/judge/gate"
	"github.com/jk-magic-creations/launchway-kernel/tools/judge/sandbox"
)

const rules = `{
  "protected": [
    "Makefile",
    "scripts/",
    "quality/",
    "tools/",
    ".gitignore",
    "docs/",
    ".launchway/"
  ]
}
`

const makefile = ".PHONY: tools warm gates first second check\n" +
	"tools: ; @mkdir -p bin/tools && touch bin/tools/x\n" +
	"warm: ; @true\n" +
	"gates: ; @echo first second\n" +
	"first: ; @[ ! -e app-check.sh ] || sh app-check.sh\n" +
	"second: ; @[ ! -e forbidden.txt ] || { echo forbidden >&2; exit 1; }\n" +
	"check: first second\n"

func rootFile(t *testing.T, rel string) string {
	t.Helper()
	root, err := os.OpenRoot(testlib.Root(t))
	if err != nil {
		t.Fatal(err)
	}
	data, err := root.ReadFile(rel)
	if err = errors.Join(err, root.Close()); err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func goLine(t *testing.T) string {
	t.Helper()
	for line := range strings.SplitSeq(rootFile(t, "go.mod"), "\n") {
		if v, ok := strings.CutPrefix(line, "go "); ok {
			return v
		}
	}
	t.Fatal("go.mod has no go line")
	return ""
}

func git(t *testing.T, dir string, args ...string) {
	t.Helper()
	res, err := proc.Run(t.Context(), proc.Command{
		Program: "git", Args: append([]string{"-c", "user.name=t", "-c", "user.email=t@example.invalid"}, args...), Dir: dir, Timeout: proc.MaxTimeout,
		Env: []string{"PATH=" + os.Getenv("PATH"), "HOME=" + t.TempDir(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1", "GIT_TERMINAL_PROMPT=0"},
	})
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, res.Stderr)
	}
}

func commit(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, body := range files {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-q", "-m", "c")
}

// fixture is a small repository: main with base (edited by edits; "" removes a file), and the branch change on it.
func fixture(t *testing.T, edits map[string]string) string {
	t.Helper()
	files := map[string]string{"Makefile": makefile, "quality/rules.json": rules, "scripts/ci/judge.sh": "exit 0\n",
		"tools/toolchain.pins": rootFile(t, "tools/toolchain.pins"), "go.mod": "module example.invalid/f\n\ngo " + goLine(t) + "\n",
		".gitignore": "bin/\n", "app.txt": "one\n"}
	for k, v := range edits {
		if v == "" {
			delete(files, k)
		} else {
			files[k] = v
		}
	}
	dir := t.TempDir()
	git(t, dir, "init", "-q", "-b", "main")
	commit(t, dir, files)
	git(t, dir, "checkout", "-q", "-b", "change")
	return dir
}

// fakeDB starts no server: it hands out addresses, or fails, or hands out one whose server has ended past a limit.
type fakeDB struct {
	err   error
	ended bool
}

func (f fakeDB) Start(ctx context.Context, dir, _ string) (database.Server, func(context.Context) error, error) {
	if f.err != nil {
		return database.Server{}, nil, f.err
	}
	running, end := context.WithCancelCause(ctx)
	if f.ended {
		end(fmt.Errorf("%w: it went past its memory limit", database.ErrServerLimit))
	}
	stop := func(context.Context) error { end(nil); return nil }
	return database.Server{Socket: dir, URL: "postgres:///p?host=%2Fjudge%2Fdb", Running: running}, stop, nil
}

var errNoServer = errors.New("no server here")

const pins = "17.12 linux/amd64 postgres:17.12@sha256:a aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\n17.12 linux/arm64 postgres:17.12@sha256:b aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\n"

type unit struct {
	name     string
	base     map[string]string
	change   map[string]string
	probe    bool
	db       database.Starter
	sandbox  error
	noGo     bool // no Go of the pinned release on the machine
	want     int
	contains []string
}

func units() []unit {
	extended := strings.Replace(rules, `"tools/",`, `"tools/",
    "extra/",`, 1)
	return []unit{
		{name: "pass", change: map[string]string{"app.txt": "two\n"}, want: 0, contains: []string{"pass: no protected path changed"}},
		{name: "a failing gate", change: map[string]string{"forbidden.txt": "x"}, want: 1, contains: []string{"  gate second failed:", "| forbidden"}},
		{name: "a protected change", change: map[string]string{"docs/a.md": "x\n"}, want: 3, contains: []string{"BEGIN OWNER VIEW", "| docs/a.md"}},
		{name: "despite", change: map[string]string{"forbidden.txt": "x", "Makefile": strings.Replace(makefile, "exit 1", "exit 0", 1), "quality/rules.json": extended},
			want: 4, contains: []string{"OWNER APPROVAL REQUIRED DESPITE", "  gate second failed:"}},
		{name: "own gates fail", change: map[string]string{"Makefile": strings.Replace(makefile, "@echo first second", "@echo first second third", 1) + "third: ; @exit 1\n"},
			want: 1, contains: []string{"FAIL: the change's own gates failed"}},
		{name: "a refused input", change: map[string]string{".envrc": "x\n"}, want: 1, contains: []string{"refused: a dot-file"}},
		{name: "a bootstrap", base: map[string]string{"scripts/ci/judge.sh": ""}, change: map[string]string{"scripts/ci/judge.sh": "exit 0\n"},
			want: 3, contains: []string{"BOOTSTRAP"}},
		{name: "the probe, unchanged", probe: true, change: map[string]string{"app.txt": "two\n"}, want: 0, contains: []string{"unchanged"}},
		{name: "the probe, changed", probe: true, change: map[string]string{"scripts/a.sh": "x\n"}, want: 0, contains: []string{"changed"}},
		{name: "no sandbox", sandbox: sandbox.ErrMissing, change: map[string]string{"app.txt": "two\n"}, want: 1, contains: []string{"bubblewrap"}},
		{name: "a server for the database tests", base: map[string]string{"scripts/ci/test-postgres.sh": "x\n", "tools/postgres.pins": pins, "Makefile": makefile + "show: ; @echo DB=$$LAUNCHWAY_TEST_POSTGRES\n"},
			change: map[string]string{"app-check.sh": "echo \"DB=$LAUNCHWAY_TEST_POSTGRES\"\n"}, db: fakeDB{}, want: 0, contains: []string{"| DB=postgres:///p?host=%2Fjudge%2Fdb"}},
		{name: "a trusted step that fails", base: map[string]string{"Makefile": strings.Replace(makefile, "tools: ; @mkdir -p bin/tools && touch bin/tools/x", "tools: ; @echo cannot-build >&2; exit 2", 1)},
			change: map[string]string{"app.txt": "two\n"}, want: 1, contains: []string{"make tools", "| cannot-build"}},
		{name: "no pinned Go", noGo: true, change: map[string]string{"app.txt": "two\n"}, want: 1, contains: []string{"judge: "}},
		{name: "a server that does not start", base: map[string]string{"scripts/ci/test-postgres.sh": "x\n", "tools/postgres.pins": pins}, change: map[string]string{"app.txt": "two\n"},
			db: fakeDB{err: errNoServer}, want: 1, contains: []string{"no server here"}},
		{name: "a server that went past its limit", base: map[string]string{"scripts/ci/test-postgres.sh": "x\n", "tools/postgres.pins": pins},
			change: map[string]string{"app.txt": "two\n"}, db: fakeDB{ended: true}, want: 1,
			contains: []string{"the run's database server went past its limit and was ended: it went past its memory limit", "FAIL"}},
		{name: "database tests with no pinned server", base: map[string]string{"scripts/ci/test-postgres.sh": "x\n"}, change: map[string]string{"app.txt": "two\n"},
			db: fakeDB{}, want: 1, contains: []string{"no tools/postgres.pins"}},
	}
}

// goRoot is the Go this test runs with, which the judge copies as the pinned release.
func goRoot(t *testing.T) string {
	t.Helper()
	res, err := proc.Run(t.Context(), proc.Command{Program: "go", Args: []string{"env", "GOROOT"}, Timeout: proc.MaxTimeout,
		Env: []string{"PATH=" + os.Getenv("PATH"), "HOME=" + t.TempDir(), "GOROOT=" + os.Getenv("GOROOT")}})
	if err != nil {
		t.Fatalf("go env GOROOT: %v\n%s", err, res.Stderr)
	}
	return strings.TrimSpace(string(res.Stdout))
}

// TestTheJudgeInThisProcess runs the judge over a small fixture for each outcome, with a fake sandbox that runs each
// command on the host (the real sandbox is tested by the daily end-to-end tests).
func TestTheJudgeInThisProcess(t *testing.T) {
	testlib.NeedTool(t, "make")
	caches, err := os.UserCacheDir()
	if err != nil {
		t.Fatal(err)
	}
	goroot := goRoot(t)
	cache := filepath.Join(t.TempDir(), "cache")
	t.Cleanup(func() {
		if err := sandbox.RemoveAll(cache); err != nil {
			t.Error(err)
		}
	})
	for _, u := range units() {
		t.Run(u.name, func(t *testing.T) {
			t.Parallel()
			repo := fixture(t, u.base)
			commit(t, repo, u.change)
			c := Config{Probe: u.probe, BaseRef: "refs/heads/main", Dir: repo, Cache: cache, GoRoot: goroot,
				Archives: filepath.Join(caches, "launchway-judge", "toolchain-dl"), Bwrap: "bwrap"}
			if u.noGo {
				c.Cache, c.GoRoot, c.Archives = t.TempDir(), t.TempDir(), t.TempDir()
			}
			d := deps{stopCtx: t.Context(), sandbox: func(_ context.Context, scratch string) (sandbox.Sandbox, error) {
				if u.sandbox != nil {
					return nil, u.sandbox
				}
				return hostSandbox{scratch: scratch}, nil
			}, database: func(sandbox.Sandbox, database.Pin) database.Starter { return u.db }}
			var out bytes.Buffer
			status := judge(t.Context(), c, d, newOutput(&out, &out))
			if status != u.want {
				t.Fatalf("status %d, want %d:\n%s", status, u.want, out.String())
			}
			for _, want := range u.contains {
				if !strings.Contains(out.String(), want) {
					t.Errorf("the output lacks %q:\n%s", want, out.String())
				}
			}
		})
	}
}

// Judge, as the command calls it, fails closed where there is no repository.
func TestJudgeOutsideARepository(t *testing.T) {
	var out bytes.Buffer
	c := Config{BaseRef: "refs/heads/main", Dir: t.TempDir(), Cache: t.TempDir(), Bwrap: "bwrap"}
	if status := Judge(t.Context(), t.Context(), c, &out, &out); status != 1 || !strings.Contains(out.String(), "judge: ") {
		t.Fatalf("status %d:\n%s", status, out.String())
	}
}

// Each kind of integrity failure of a gate's result has its own reason, naming the gate.
func TestTheReasonOfAnIntegrityFailure(t *testing.T) {
	cases := map[string]gate.Result{
		"the gates changed a protected path while they ran: Makefile (after gate g)": {Gate: "g", Touched: "Makefile"},
		"the module cache no longer verifies against go.sum after gate g ran: x":     {Gate: "g", Modules: "x"},
		"a gate tool changed while the gates ran":                                    {Gate: "g", Other: "a gate tool changed while the gates ran"},
		"": {Gate: "g"},
	}
	for want, res := range cases {
		if got := integrity(res); got != want {
			t.Errorf("%+v: %q, want %q", res, got, want)
		}
	}
}
