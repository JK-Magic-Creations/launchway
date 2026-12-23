package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/role"
)

func TestTheBundleFlagsAreRefusedWhenTheyCannotWork(t *testing.T) {
	every := func(dir string, d time.Duration) bundleArgs { return bundleArgs{dir: dir, every: d} }
	for name, g := range map[string]gitArgs{
		"no transport":     {bundles: every("/b", time.Hour)},
		"a relative path":  {listen: "127.0.0.1:0", root: "/x", bundles: every("b", time.Hour)},
		"a short interval": {listen: "127.0.0.1:0", root: "/x", bundles: every("/b", time.Second)},
		"a short limit":    {listen: "127.0.0.1:0", root: "/x", bundles: bundleArgs{dir: "/b", every: time.Hour, timeout: time.Second}},
		"too long a limit": {listen: "127.0.0.1:0", root: "/x", bundles: bundleArgs{dir: "/b", every: time.Hour, timeout: 25 * time.Hour}},
	} {
		if err := g.validate(); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	for name, g := range map[string]gitArgs{
		"off":                        {listen: "127.0.0.1:0", root: "/x"},
		"on":                         {listen: "127.0.0.1:0", root: "/x", bundles: every("/b", role.MinBundleEvery)},
		"no directory":               {},
		"no directory, any interval": {listen: "127.0.0.1:0", root: "/x", bundles: every("", time.Second)},
	} {
		if err := g.validate(); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	if every("", time.Hour).newLink("127.0.0.1:0") != nil || every("/b", time.Hour).newLink("") != nil || every("/b", time.Hour).newLink("127.0.0.1:0") == nil {
		t.Error("the link to the schedule exists only when there is one")
	}
	var none *bundleLink
	if _, ok := none.status(); ok {
		t.Error("a missing link has a status")
	}
	if empty := bundlesOf(role.BundleStatus{}); empty.Started != nil || empty.Finished != nil || empty.LastSuccess != nil {
		t.Errorf("a schedule that has not run claims times: %+v", empty)
	}
}

// said is a log that tells a test when a line holding its words has been written, so the test waits for the line and not for a time.
type said struct {
	words string
	once  sync.Once
	seen  chan struct{}
}

func saying(words string) *said { return &said{words: words, seen: make(chan struct{})} }

func (s *said) Write(p []byte) (int, error) {
	if strings.Contains(string(p), s.words) {
		s.once.Do(func() { close(s.seen) })
	}
	return len(p), nil
}

func (s *said) wait(t *testing.T) {
	t.Helper()
	select {
	case <-s.seen:
	case <-t.Context().Done():
		t.Fatalf("the log never said %q", s.words)
	}
}

const bundlesWritten = "the Git bundles are written"

// The schedule runs inside the transport: it writes its manifest, tells the probe port what it did, and stops with the transport.
func TestTheTransportRunsTheScheduleOfBundlesAndStopsIt(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "bundles")
	args := gitArgs{listen: "127.0.0.1:0", root: privateRoot(t), binary: "/usr/bin/git", bundles: bundleArgs{dir: dir, every: time.Hour}}
	args.bundles.link = args.bundles.newLink(args.listen)
	log := saying(bundlesWritten)
	stop, err := startGit(t.Context(), slog.New(slog.NewJSONHandler(log, nil)), gitDoorClock{}, args, versionRunner{}, wrapNotFound)
	if err != nil {
		t.Fatal(err)
	}
	log.wait(t)
	grace, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err = stop(grace); err != nil {
		t.Fatal(err)
	}
	st, ok := args.bundles.link.status()
	if !ok || st.LastSuccess.IsZero() || st.Failed != 0 || st.Err != nil {
		t.Fatalf("the schedule did not finish a run: %+v", st)
	}
	if p := bundlesOf(st); p.Finished == nil || p.LastSuccess == nil || p.Failed != 0 {
		t.Errorf("the probe says %+v", p)
	}
	if _, err = os.Stat(filepath.Join(dir, role.ManifestName)); err != nil {
		t.Errorf("no manifest: %v", err)
	}
}

// A storage that failed its check is not the disk the database knows: nothing of it is written out, so the bundles of the real one
// are neither replaced nor, later, removed.
func TestAStorageThatFailedItsCheckIsNeverBundled(t *testing.T) {
	storage, err := role.NewStorage(t.Context(), privateRoot(t), testlib.NeedTool(t, "git"), gitRunner{clk: gitDoorClock{}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if cerr := storage.Close(); cerr != nil {
			t.Error(cerr)
		}
	})
	dir := filepath.Join(t.TempDir(), "bundles")
	gate := newVerifyGate(false)
	gate.fail()
	args := bundleArgs{dir: dir, every: time.Hour}
	var logged bytes.Buffer
	task, err := args.start(t.Context(), slog.New(slog.NewTextHandler(&logged, nil)), gitDoorClock{}, storage, gate)
	if err != nil {
		t.Fatal(err)
	}
	if err = task.Wait(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(filepath.Join(dir, role.ManifestName)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a manifest was written of a storage that failed its check: %v", err)
	}
	if !strings.Contains(logged.String(), "no Git bundles are written") {
		t.Errorf("the schedule did not say it writes nothing: %q", logged.String())
	}
}

// A schedule that cannot start (a relative directory slipped past the flags) stops the transport from starting, and frees the root.
func TestATransportWhoseScheduleCannotStartDoesNotStart(t *testing.T) {
	args := gitArgs{listen: "127.0.0.1:0", root: privateRoot(t), binary: "/usr/bin/git", bundles: bundleArgs{dir: "relative", every: time.Hour}}
	if _, err := startGit(t.Context(), slog.New(slog.DiscardHandler), gitDoorClock{}, args, versionRunner{}, wrapNotFound); !errors.Is(err, role.ErrBundleDir) {
		t.Fatalf("a schedule with a relative directory: %v", err)
	}
	args.bundles.dir = ""
	stop, err := startGit(t.Context(), slog.New(slog.DiscardHandler), gitDoorClock{}, args, versionRunner{}, wrapNotFound)
	if err != nil {
		t.Fatalf("the root was left locked: %v", err)
	}
	if err = stop(t.Context()); err != nil {
		t.Fatal(err)
	}
}

// adoptRestored says a restored disk, which carries no mark of the installation, is refused until the operator says it is the one.
func adoptRestored(t *testing.T, url, root string) {
	t.Helper()
	pool, err := data.Open(t.Context(), data.Config{URL: url, Name: "launchway-bundle-test"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if err = startRoot(t, pool, root, ""); !errors.Is(err, data.ErrForeignRoot) {
		t.Fatalf("a restored disk before it is adopted: %v", err)
	}
	if code, text := adopt(t, url, root, "-trust-database", "-i-have-verified", "restored from the bundles"); code != 0 {
		t.Fatalf("adopt: %d %s", code, text)
	}
}

// deadlineOfBundles notes how long Git was given to make a bundle.
type deadlineOfBundles struct {
	gitRunner
	given time.Duration
}

func (r *deadlineOfBundles) Run(ctx context.Context, p role.Process) error {
	if deadline, ok := ctx.Deadline(); ok && slices.Contains(p.Args, "create") && slices.Contains(p.Args, "bundle") {
		r.given = r.clk.Until(deadline)
	}
	return r.gitRunner.Run(ctx, p)
}

// -git-bundle-timeout is the time the storage gives a bundle.
func TestTheBundleLimitIsTheOneTheFlagGives(t *testing.T) {
	var g gitArgs
	flags := flag.NewFlagSet("server", flag.ContinueOnError)
	g.register(flags)
	if err := flags.Parse([]string{"-git-bundle-timeout", "7h"}); err != nil {
		t.Fatal(err)
	}
	clk := gitDoorClock{}
	runner := &deadlineOfBundles{gitRunner: gitRunner{clk: clk}}
	root := privateRoot(t)
	s, err := role.NewStorage(t.Context(), root, testlib.NeedTool(t, "git"), runner, g.storageOptions(clk)...)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if cerr := s.Close(); cerr != nil {
			t.Error(cerr)
		}
	}()
	org, repo := uuid.New(), uuid.New()
	if err = s.Create(t.Context(), org, repo, "main"); err != nil {
		t.Fatal(err)
	}
	commitAndPush(t, repoPath(root, org, repo), "main")
	b, err := role.NewBundler(s, filepath.Join(t.TempDir(), "bundles"), time.Hour, clk, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = b.RunOnce(t.Context()); err != nil {
		t.Fatal(err)
	}
	if runner.given <= 7*time.Hour-time.Minute || runner.given > 7*time.Hour {
		t.Errorf("a bundle was given %s, want 7h", runner.given)
	}
}

// The whole way back: a server with a repository writes its bundles, the Git disk is lost, git-restore makes one from the bundles,
// the operator tells the database it is the one, and the server starts on it with every ref where it was.
func TestAGitDiskRestoredFromItsBundlesIsAdoptedAndServed(t *testing.T) {
	git := testlib.NeedTool(t, "git")
	lost, restored := privateRoot(t), privateRoot(t)
	s := prepared(t, "-git-listen", freeAddress(t), "-git-root", lost, "-git-binary", git)
	w := wiring{gitRunner: gitRunner{clk: gitDoorClock{}}, clock: gitDoorClock{}, authenticator: bearer{}, authorizer: allowAll{}}
	on := func(logs io.Writer, more ...string) *running {
		with := s
		with.args = append(slices.Clone(s.args), more...)
		ctx, stop := context.WithCancel(t.Context())
		return launchLogging(ctx, t, with, w, stop, logs)
	}
	end := func(r *running) {
		r.stop()
		<-r.done
	}

	verified := saying("the Git storage is verified")
	r := on(verified)
	verified.wait(t)
	if status, body, _ := r.call("POST", repos, developer, `{"name":"payments"}`, "Idempotency-Key", "key-payments"); status != 201 {
		t.Fatalf("make a repository: %d %s", status, body)
	}
	// A job of the server makes the directory, and moves it into place whole.
	var made []string
	eventually(t, "the repository on the disk", func() bool {
		var gerr error
		made, gerr = filepath.Glob(filepath.Join(lost, "repositories", "*", "*", "*.git"))
		return gerr != nil || len(made) == 1
	})
	commitAndPush(t, made[0], "main", "side")
	end(r)

	dir := filepath.Join(t.TempDir(), "bundles")
	written := saying(bundlesWritten)
	r = on(written, "-git-bundle-dir", dir)
	written.wait(t)
	end(r)

	var out, errOut bytes.Buffer
	if code := run(t.Context(), t.Context(), []string{"git-restore", "-git-root", restored, "-git-bundle-dir", dir, "-git-binary", git}, &out, &errOut, w); code != 0 {
		t.Fatalf("git-restore: %d %s", code, errOut.String())
	}
	adoptRestored(t, s.url, restored)
	again := saying("the Git storage is verified")
	r = on(again, "-git-root", restored)
	again.wait(t)
	end(r)
	for _, ref := range []string{"refs/heads/main", "refs/heads/side", "refs/tags/v1"} {
		plainGit(t, t.TempDir(), "--git-dir="+filepath.Join(restored, strings.TrimPrefix(made[0], lost)), "show-ref", "--verify", "--quiet", ref)
	}
}

func TestGitRestoreTakesItsTwoDirectoriesAndNothingElse(t *testing.T) {
	for _, args := range [][]string{nil, {"-git-root", "/a"}, {"-git-root", "a", "-git-bundle-dir", "/b"}, {"-git-root", "/a", "-git-bundle-dir", "/b", "x"}} {
		if _, err := parseGitRestore(args); !errors.Is(err, errGitRestoreUsage) {
			t.Errorf("%v: %v", args, err)
		}
	}
	if a, err := parseGitRestore([]string{"-git-root", "/a", "-git-bundle-dir", "/b"}); err != nil || a.binary != "/usr/bin/git" {
		t.Errorf("a good line: %+v, %v", a, err)
	}
}

// repoPath is where the storage keeps a repository, by its documented layout.
func repoPath(root string, org, repo uuid.UUID) string {
	id := repo.String()
	return filepath.Join(root, "repositories", org.String(), id[len(id)-2:], id+".git")
}

func plainGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	git := testlib.NeedTool(t, "git")
	cmd := &exec.Cmd{Path: git, Dir: dir, Env: []string{"HOME=" + t.TempDir(), "PATH=" + os.Getenv("PATH"), "GIT_CONFIG_NOSYSTEM=1"},
		Args: append([]string{git, "-c", "protocol.file.allow=always", "-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "init.defaultBranch=trunk"}, args...)}
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

// commitAndPush makes a commit with a tag and pushes it to the repository at path, on each of the branches and the tag.
func commitAndPush(t *testing.T, path string, branches ...string) {
	t.Helper()
	work := t.TempDir()
	plainGit(t, work, "init", "--quiet", "w")
	tree, err := os.OpenRoot(filepath.Join(work, "w"))
	if err != nil {
		t.Fatal(err)
	}
	if err = errors.Join(tree.WriteFile("f", []byte("one"), 0o600), tree.Close()); err != nil {
		t.Fatal(err)
	}
	plainGit(t, filepath.Join(work, "w"), "add", "f")
	plainGit(t, filepath.Join(work, "w"), "commit", "--quiet", "-m", "one")
	plainGit(t, filepath.Join(work, "w"), "tag", "v1")
	push := []string{"push", "--quiet", path}
	for _, b := range branches {
		push = append(push, "HEAD:refs/heads/"+b)
	}
	plainGit(t, filepath.Join(work, "w"), append(push, "v1")...)
}

// bundledDisk makes a disk of two repositories, one with refs and one empty, writes its bundles and closes it.
func bundledDisk(t *testing.T) (dir string, org uuid.UUID, repos []uuid.UUID) {
	t.Helper()
	clk := gitDoorClock{}
	root := privateRoot(t)
	src, err := role.NewStorage(t.Context(), root, testlib.NeedTool(t, "git"), gitRunner{clk: clk})
	if err != nil {
		t.Fatal(err)
	}
	org, repos = uuid.New(), []uuid.UUID{uuid.New(), uuid.New()}
	for _, r := range repos {
		if err = src.Create(t.Context(), org, r, "trunk"); err != nil {
			t.Fatal(err)
		}
	}
	commitAndPush(t, repoPath(root, org, repos[0]), "trunk", "side")
	dir = filepath.Join(t.TempDir(), "bundles")
	b, err := role.NewBundler(src, dir, time.Hour, clk, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	_, err = b.RunOnce(t.Context())
	if err = errors.Join(err, src.Close()); err != nil {
		t.Fatal(err)
	}
	return dir, org, repos
}

// restoreInto runs git-restore into root and returns its exit code, what it said and what it complained of.
func restoreInto(t *testing.T, root, dir string) (code int, said, complained string) {
	t.Helper()
	var out, errOut bytes.Buffer
	code = gitRestore(t.Context(), []string{"-git-root", root, "-git-bundle-dir", dir, "-git-binary", testlib.NeedTool(t, "git")}, &out, &errOut)
	return code, out.String(), errOut.String()
}

// The command makes a Git disk from the bundles of another one: the repositories are the ones the manifest names, with every ref, and a
// disk that holds a repository is refused.
func TestGitRestoreMakesTheDiskOfTheBundlesAndRefusesADiskThatHoldsRepositories(t *testing.T) {
	dir, org, repos := bundledDisk(t)
	root := privateRoot(t)
	code, out, complained := restoreInto(t, root, dir)
	if code != 0 {
		t.Fatalf("exit %d: %s", code, complained)
	}
	if want := "restored 2 repositories (3 refs; 0 from an earlier run's entry)\n"; out != want {
		t.Errorf("said %q, want %q", out, want)
	}
	for _, r := range repos {
		if _, err := os.Stat(filepath.Join(repoPath(root, org, r), "HEAD")); err != nil {
			t.Errorf("a repository is missing from the restored disk: %v", err)
		}
	}
	if code, _, complained = restoreInto(t, root, dir); code == 0 || !strings.Contains(complained, "holds repositories already") {
		t.Errorf("a disk that holds repositories: exit %d, %q", code, complained)
	}
}

// A bundle that is not the one the manifest recorded stops the restore.
func TestGitRestoreRefusesAChangedBundle(t *testing.T) {
	dir, _, _ := bundledDisk(t)
	bundles, err := os.OpenRoot(filepath.Join(dir, role.BundlesDir))
	if err != nil {
		t.Fatal(err)
	}
	files, err := filepath.Glob(filepath.Join(bundles.Name(), "*.bundle"))
	if err != nil || len(files) != 1 {
		t.Fatalf("%d bundle files (%v)", len(files), err)
	}
	if err = errors.Join(bundles.WriteFile(filepath.Base(files[0]), []byte("not a bundle"), 0o600), bundles.Close()); err != nil {
		t.Fatal(err)
	}
	if code, _, complained := restoreInto(t, privateRoot(t), dir); code == 0 || !strings.Contains(complained, "manifest recorded") {
		t.Errorf("a changed bundle: exit %d, %q", code, complained)
	}
}

func wrapNotFound(*role.Server) (http.Handler, error) { return http.NotFoundHandler(), nil }

// The backup scripts read the manifest with no program of Launchway, so the lines the server writes and the lines the scripts read are
// held to each other here: a change of the format breaks this test and not a night's backup.
func TestTheBackupScriptsReadTheManifestTheServerWrites(t *testing.T) {
	org, repo, other := uuid.New(), uuid.New(), uuid.New()
	sum := strings.Repeat("b", 64)
	m := role.Manifest{
		Written: time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC),
		Entries: []role.BundleEntry{{Organization: org, Repository: repo, Object: "sha1", RefStorage: "files", Head: "refs/heads/main",
			Refs: []role.BundleRef{{Name: "refs/heads/main", Hash: strings.Repeat("a", 40)}}, File: sum + ".bundle", Sha256: sum, Bytes: 12, Failed: true}},
		Missed: []role.RepositoryID{{Organization: org, Repository: other}},
	}
	var buf bytes.Buffer
	if err := m.Encode(&buf); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "manifest.tsv")
	if err := os.WriteFile(file, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	sh := testlib.NeedTool(t, "sh")
	cmd := &exec.Cmd{Path: sh, Args: []string{sh, "-c", `. "$1"; git_manifest_ok "$2" || exit 1
git_manifest_epoch "$2"; git_manifest_repos "$2"; git_manifest_files "$2"; git_count "$2" repo; git_count "$2" carried; git_count "$2" missed`,
		"sh", filepath.Join(testlib.Root(t), "scripts", "backup", "lib.sh"), file}}
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("the scripts refuse the server's manifest: %v\n%s", err, out)
	}
	want := fmt.Sprintf("%d\n%s %s\n%s 12\n1\n1\n1\n", m.Written.Unix(), org, repo, sum)
	if string(out) != want {
		t.Errorf("the scripts read %q, want %q", out, want)
	}
}
