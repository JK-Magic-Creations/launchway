package judging

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/tools/judge/database"
	"github.com/jk-magic-creations/launchway-kernel/tools/judge/gate"
	"github.com/jk-magic-creations/launchway-kernel/tools/judge/sandbox"
)

// recorder is the host sandbox, keeping every Spec it ran.
type recorder struct {
	hostSandbox
	mu    *sync.Mutex
	specs *[]sandbox.Spec
}

func (r recorder) Run(ctx context.Context, spec sandbox.Spec) (sandbox.Result, error) {
	r.mu.Lock()
	*r.specs = append(*r.specs, spec)
	r.mu.Unlock()
	return r.hostSandbox.Run(ctx, spec)
}

// judgeWith runs the judge over repo with the cache, and returns the status, the output and the Specs it ran.
func judgeWith(t *testing.T, repo, cache string) (int, string, []sandbox.Spec) {
	t.Helper()
	return judgeIn(t, repo, cache, "")
}

// judgeIn is judgeWith with a scratch directory.
func judgeIn(t *testing.T, repo, cache, scratch string) (int, string, []sandbox.Spec) {
	t.Helper()
	return judgeAs(t, repo, cache, scratch, "")
}

// judgeAs is judgeIn in a trust domain.
func judgeAs(t *testing.T, repo, cache, scratch, domain string) (int, string, []sandbox.Spec) {
	t.Helper()
	caches, err := os.UserCacheDir()
	if err != nil {
		t.Fatal(err)
	}
	var specs []sandbox.Spec
	c := Config{BaseRef: "refs/heads/main", Dir: repo, Cache: cache, GoRoot: goRoot(t), Scratch: scratch, TrustDomain: domain,
		Archives: filepath.Join(caches, "launchway-judge", "toolchain-dl"), Bwrap: "bwrap"}
	d := deps{stopCtx: t.Context(), sandbox: func(_ context.Context, scratch string) (sandbox.Sandbox, error) {
		return recorder{hostSandbox: hostSandbox{scratch: scratch}, mu: &sync.Mutex{}, specs: &specs}, nil
	}, database: func(sandbox.Sandbox, database.Pin) database.Starter { return nil }}
	var out bytes.Buffer
	status := judge(t.Context(), c, d, newOutput(&out, &out))
	return status, out.String(), specs
}

func newCache(t *testing.T) string {
	t.Helper()
	cache := filepath.Join(t.TempDir(), "cache")
	t.Cleanup(func() {
		if err := sandbox.RemoveAll(cache); err != nil {
			t.Error(err)
		}
	})
	return cache
}

// In the bootstrap the change's own Makefile builds the tools and warms the build cache: nothing it writes may be kept
// where a later run would trust it. Only the toolchain copy, checked by hash before every use, stays in the cache.
func TestABootstrapLeavesNothingALaterRunTrusts(t *testing.T) {
	testlib.NeedTool(t, "make")
	cache := newCache(t)
	repo := fixture(t, map[string]string{"scripts/ci/judge.sh": ""})
	commit(t, repo, map[string]string{"scripts/ci/judge.sh": "exit 0\n"})
	if status, out, _ := judgeWith(t, repo, cache); status != 3 {
		t.Fatalf("status %d, want 3:\n%s", status, out)
	}
	entries, err := os.ReadDir(cache)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Name() != "goroot" {
			t.Errorf("the bootstrap left %s in the cache", e.Name())
		}
	}
}

// A tool store that changed after it was made is refused, not used.
func TestAToolStoreChangedSinceItWasMadeIsRefused(t *testing.T) {
	testlib.NeedTool(t, "make")
	cache := newCache(t)
	repo := fixture(t, nil)
	commit(t, repo, map[string]string{"app.txt": "two\n"})
	if status, out, _ := judgeWith(t, repo, cache); status != 0 {
		t.Fatalf("status %d, want 0:\n%s", status, out)
	}
	var tool string
	err := filepath.WalkDir(cache, func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.Name() == "x" && strings.Contains(p, string(filepath.Separator)+"tools"+string(filepath.Separator)) {
			tool = p
		}
		return err
	})
	if err != nil || tool == "" {
		t.Fatalf("no tool in the cache: %v", err)
	}
	if err := os.WriteFile(tool, []byte("tampered\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	status, out, _ := judgeWith(t, repo, cache)
	if status != 1 || !strings.Contains(out, "changed since it was made") {
		t.Fatalf("status %d, want 1 and the changed store named:\n%s", status, out)
	}
}

// The module cache the gate tools and the warm build cache are built with is the run's own, never one kept from an
// earlier run: Go does not check a module it has extracted again, so a kept one could hold changed sources.
func TestTheToolModulesAreTheRunsOwn(t *testing.T) {
	testlib.NeedTool(t, "make")
	cache := newCache(t)
	repo := fixture(t, nil)
	commit(t, repo, map[string]string{"app.txt": "two\n"})
	status, out, specs := judgeWith(t, repo, cache)
	if status != 0 {
		t.Fatalf("status %d, want 0:\n%s", status, out)
	}
	builds := 0
	for _, s := range specs {
		if s.Program != "make" || !slices.Contains(s.Args, "tools") && !slices.Contains(s.Args, "warm") || slices.Contains(s.Args, "-n") {
			continue
		}
		builds++
		for _, m := range s.Mounts {
			rel, err := filepath.Rel(cache, m.Source)
			if m.Target == gate.ModCache && (err != nil || !strings.HasPrefix(rel, "state.")) {
				t.Errorf("make %v ran with the module cache %s, which is not the run's own", s.Args, m.Source)
			}
		}
	}
	if builds != 2 {
		t.Errorf("%d builds, want make tools and make warm", builds)
	}
}

// Two repositories judged with one cache share no tool store, module cache or build cache: one repository's trusted
// steps run its own base's code, which the other has no reason to trust.
func TestTwoRepositoriesShareNoCache(t *testing.T) {
	testlib.NeedTool(t, "make")
	cache := newCache(t)
	for i := range 2 {
		repo := fixture(t, map[string]string{"app.txt": strconv.Itoa(i) + "\n"})
		commit(t, repo, map[string]string{"app.txt": "two\n"})
		if status, out, _ := judgeWith(t, repo, cache); status != 0 {
			t.Fatalf("status %d, want 0:\n%s", status, out)
		}
	}
	repos, err := os.ReadDir(filepath.Join(cache, "repos"))
	if err != nil || len(repos) != 2 {
		t.Fatalf("got %d directories of repositories, want 2: %v", len(repos), err)
	}
}

// The tool store is keyed by everything `make tools` builds from, the web packages' lock included: a base that locks
// other web packages gets a new store, never one made from the old lock.
func TestAToolStoreIsKeyedByTheWebLock(t *testing.T) {
	testlib.NeedTool(t, "make")
	cache := newCache(t)
	repo := fixture(t, map[string]string{"web/package.json": "{}\n", "web/package-lock.json": "{\"one\": 1}\n"})
	for i, lock := range []string{"", "{\"two\": 2}\n"} {
		if lock != "" { // main itself locks other packages
			commit(t, repo, map[string]string{"web/package-lock.json": lock})
			git(t, repo, "branch", "-f", "main", "HEAD")
		}
		if status, out, _ := judgeWith(t, repo, cache); status != 0 {
			t.Fatalf("run %d: status %d, want 0:\n%s", i, status, out)
		}
	}
	stores, err := filepath.Glob(filepath.Join(cache, "repos", "*", "tools", "*"))
	if err != nil || len(stores) != 2 {
		t.Fatalf("got the tool stores %q, want one for each lock: %v", stores, err)
	}
}

// Every place a sandbox of the run writes (a writable mount, an overlay's upper and work directories) is under the
// scratch directory, the tmpfs whose pages count against the sandbox's memory limit, for the trusted steps, the gates
// and the run's database alike; the scratch directory is empty again when the judge ends.
func TestEverySandboxWritesOnlyInTheScratchDirectory(t *testing.T) {
	testlib.NeedTool(t, "make")
	scratch := t.TempDir()
	repo := fixture(t, nil)
	commit(t, repo, map[string]string{"app.txt": "two\n"})
	status, out, specs := judgeIn(t, repo, newCache(t), scratch)
	if status != 0 {
		t.Fatalf("status %d, want 0:\n%s", status, out)
	}
	under := func(p string) bool {
		rel, err := filepath.Rel(scratch, p)
		return err == nil && rel != ".." && !strings.HasPrefix(rel, "../")
	}
	for _, s := range specs {
		for _, m := range s.Mounts {
			if m.Access == sandbox.Writable && !under(m.Source) {
				t.Errorf("%s %v writes %s, outside the scratch directory", s.Program, s.Args, m.Source)
			}
		}
		for _, o := range s.Overlays {
			if !under(o.Upper) || !under(o.Work) {
				t.Errorf("%s %v writes %s and %s, outside the scratch directory", s.Program, s.Args, o.Upper, o.Work)
			}
		}
	}
	if left, err := os.ReadDir(scratch); err != nil || len(left) != 0 {
		t.Errorf("the scratch directory holds %d entries after the judge: %v", len(left), err)
	}
}

// steps are the trusted steps that built a store (make tools or make warm) among specs.
func storeBuilds(specs []sandbox.Spec) int {
	n := 0
	for _, s := range specs {
		if s.Program == "make" && (slices.Contains(s.Args, "tools") || slices.Contains(s.Args, "warm")) && !slices.Contains(s.Args, "-n") {
			n++
		}
	}
	return n
}

// What the judge keeps for later runs belongs to a repository within a trust domain, and is never shared across
// domains: the checkouts of one repository given the same domain share the stores (a clone elsewhere, the same one
// moved), the same repository in another domain (a fork's runner, for one) gets its own, and with no domain given
// the domain is the checkout's own directory.
func TestTheKeptStoresBelongToTheRepositoryInItsTrustDomain(t *testing.T) {
	testlib.NeedTool(t, "make")
	cache := newCache(t)
	repo := fixture(t, nil)
	commit(t, repo, map[string]string{"app.txt": "two\n"})
	judgeRun := func(dir, domain string, builds int) {
		t.Helper()
		status, out, specs := judgeAs(t, dir, cache, "", domain)
		if status != 0 || storeBuilds(specs) != builds {
			t.Fatalf("%s in %q: status %d with %d store builds, want 0 with %d:\n%s", dir, domain, status, storeBuilds(specs), builds, out)
		}
	}
	judgeRun(repo, "pipeline-a", 2)
	moved := filepath.Join(t.TempDir(), "elsewhere")
	if err := os.Rename(repo, moved); err != nil {
		t.Fatal(err)
	}
	judgeRun(moved, "pipeline-a", 0) // the same repository and domain: the stores already made
	judgeRun(moved, "pipeline-b", 2) // another domain: never another's stores
	judgeRun(moved, "", 2)           // no domain: the checkout's directory is the domain
	judgeRun(moved, "", 0)
	if repos, err := os.ReadDir(filepath.Join(cache, "repos")); err != nil || len(repos) != 3 {
		t.Fatalf("got %d directories of repositories, want 3: %v", len(repos), err)
	}
}

// The tool store is keyed by exactly what the gate tools are built from: a base whose kernel changed where a gate
// tool imports gets a new store, and one whose kernel changed elsewhere keeps the store it had.
func TestAToolStoreIsKeyedByTheKernelPackagesTheToolsImport(t *testing.T) {
	testlib.NeedTool(t, "make")
	cache := newCache(t)
	repo := fixture(t, map[string]string{"kernel/wait/k.go": "package wait\n", "kernel/other/k.go": "package other\n"})
	for i, edit := range []map[string]string{nil, {"kernel/other/k.go": "package other\n\nconst K = 2\n"}, {"kernel/wait/k.go": "package wait\n\nconst K = 2\n"}} {
		if edit != nil { // main itself changed
			commit(t, repo, edit)
			git(t, repo, "branch", "-f", "main", "HEAD")
		}
		if status, out, _ := judgeWith(t, repo, cache); status != 0 {
			t.Fatalf("run %d: status %d, want 0:\n%s", i, status, out)
		}
	}
	stores, err := filepath.Glob(filepath.Join(cache, "repos", "*", "tools", "*"))
	if err != nil || len(stores) != 2 {
		t.Fatalf("got the tool stores %q, want one before and one after the change of kernel/wait: %v", stores, err)
	}
}

// The programs the judge starts on the host (git, the sandbox program) come from the system's directories, never from
// the caller's PATH, which `make` puts the checkout's own bin/tools/bin in front of.
func TestHostProgramsComeFromTheSystemDirectories(t *testing.T) {
	testlib.NeedTool(t, "make")
	hostile := t.TempDir()
	marker := filepath.Join(hostile, "ran")
	script := filepath.Join(hostile, "git")
	if err := os.WriteFile(script, []byte("#!/bin/sh\ntouch "+marker+"\nexit 1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(script)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Chmod(script, info.Mode().Perm()|0o100); err != nil {
		t.Fatal(err)
	}
	repo := fixture(t, nil)
	commit(t, repo, map[string]string{"app.txt": "two\n"})
	t.Setenv("PATH", hostile+string(os.PathListSeparator)+os.Getenv("PATH"))
	if status, out, _ := judgeWith(t, repo, newCache(t)); status != 0 {
		t.Fatalf("status %d, want 0:\n%s", status, out)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("the judge ran the git of the caller's PATH")
	}
	if _, err := systemProgram("no-such-program-of-the-judge"); !errors.Is(err, ErrNoProgram) {
		t.Fatalf("a program that is not in the system's directories: %v", err)
	}
	if p, err := systemProgram("sh"); err != nil || !filepath.IsAbs(p) {
		t.Fatalf("sh: %q %v", p, err)
	}
}
