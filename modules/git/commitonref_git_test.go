package git_test

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/role"
)

// gitProcess runs the Git commands of the storage and of the server that reads it.
type gitProcess struct{}

func (gitProcess) Run(ctx context.Context, p role.Process) error {
	cmd := exec.CommandContext(ctx, "/bin/true")
	cmd.Path, cmd.Args, cmd.Env, cmd.Dir = p.Path, append([]string{p.Path}, p.Args...), append([]string{}, p.Env...), p.Dir
	cmd.Stdin, cmd.Stdout, cmd.Stderr = p.Stdin, p.Stdout, p.Stderr
	return cmd.Run()
}

// closedDoor lets nobody clone or push: these tests write to the repository on disk.
type closedDoor struct{}

func (closedDoor) Authorize(context.Context, role.Access) (role.Decision, error) {
	return role.Decision{}, nil
}

// realRepository is a repository, that of a judgeWorld when w is set, on the disk of a real Git server, which the module reads through.
type realRepository struct {
	w        *judgeWorld
	git, dir string
}

func newRealRepository(t *testing.T) *realRepository {
	t.Helper()
	w := newJudgeWorld(t)
	srv, r := realGit(t, w.scope.Organization().ID(), w.repo, gitProcess{})
	w.h.SetBrowserForTest(srv)
	r.w = w
	return r
}

// realGit makes the repository of an Organization on the disk of a real Git server, whose Git runner runs.
func realGit(t *testing.T, org, repo uuid.UUID, runner role.Runner) (*role.Server, *realRepository) {
	t.Helper()
	binary, root := testlib.NeedTool(t, "git"), filepath.Join(t.TempDir(), "storage")
	if err := os.Mkdir(root, 0o700); err != nil {
		t.Fatal(err)
	}
	storage, err := role.NewStorage(t.Context(), root, binary, runner)
	if err != nil {
		t.Fatal(err)
	}
	if err = storage.Create(t.Context(), org, repo, "trunk"); err != nil {
		t.Fatal(err)
	}
	srv, err := role.NewServer(role.Config{Storage: storage, Authorizer: closedDoor{}, Clock: clock.NewFake(time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)), Context: t.Context()})
	if err != nil {
		t.Fatal(err)
	}
	dirs, err := filepath.Glob(filepath.Join(root, "repositories", org.String(), "*", repo.String()+".git"))
	if err != nil || len(dirs) != 1 {
		t.Fatalf("the repository on disk: %v %v", dirs, err)
	}
	return srv, &realRepository{git: binary, dir: dirs[0]}
}

// run runs Git on the repository as its administrator would, and gives what it said.
func (r *realRepository) run(t *testing.T, args ...string) string {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "/bin/true")
	cmd.Path, cmd.Args, cmd.Dir = r.git, append([]string{r.git, "--git-dir=" + r.dir, "-c", "user.name=Ann", "-c", "user.email=ann@example.invalid"}, args...), t.TempDir()
	cmd.Env = append(testlib.Env(r.dir), "GIT_AUTHOR_DATE=2026-03-01T10:00:00Z", "GIT_COMMITTER_DATE=2026-03-01T10:00:00Z")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// commit makes a commit of nothing, after the parents.
func (r *realRepository) commit(t *testing.T, message string, parents ...string) string {
	t.Helper()
	args := []string{"commit-tree", "-m", message}
	for _, p := range parents {
		args = append(args, "-p", p)
	}
	return r.run(t, append(args, r.run(t, "hash-object", "-w", "-t", "tree", "--stdin"))...)
}

// annotate points a tag at a new tag object, and gives the id of that.
func (r *realRepository) annotate(t *testing.T, tag, message, target string) string {
	t.Helper()
	r.run(t, "tag", "--force", "-a", "-m", message, tag, target)
	return r.run(t, "rev-parse", "refs/tags/"+tag)
}

func (r *realRepository) holds(t *testing.T, ref, id string) (held bool) {
	t.Helper()
	r.w.do(t, uuid.New(), true, func(ctx context.Context, u *work.Unit) (err error) {
		held, err = r.w.h.LookupCommit(ctx, u, r.w.repo.String()+" "+id+" "+ref)
		return err
	})
	return held
}

// want asks whether each ref holds each id: the question is written "ref id".
func (r *realRepository) want(t *testing.T, when string, want map[[2]string]bool) {
	t.Helper()
	for q, held := range want {
		if got := r.holds(t, q[0], q[1]); got != held {
			t.Errorf("%s: %s holds %s: %v, want %v", when, q[0], r.named(t, q[1]), got, held)
		}
	}
}

// named says what an id is, for a message.
func (r *realRepository) named(t *testing.T, id string) string {
	t.Helper()
	return fmt.Sprintf("the %s %.10s", r.run(t, "cat-file", "-t", id), id)
}

// A tag holds the object it points at and the commit that ends at, and nothing else: not the commits before it, and not what it pointed at before
// it was made again.
func TestATagHoldsWhatItPointsAtAndTheCommitItEndsAt(t *testing.T) {
	r := newRealRepository(t)
	first := r.commit(t, "first")
	second := r.commit(t, "second", first)
	r.run(t, "update-ref", "refs/heads/trunk", second)
	const annotated, light, nested, other = "refs/tags/v1", "refs/tags/light", "refs/tags/nested", "refs/tags/other"
	object := r.annotate(t, "v1", "one", first)
	r.run(t, "tag", "light", first)
	outer := r.annotate(t, "nested", "a tag of a tag", object)
	another := r.annotate(t, "other", "the same commit", first)
	r.want(t, "as pushed", map[[2]string]bool{
		{annotated, object}: true, {annotated, first}: true, {annotated, second}: false, {annotated, outer}: false, {annotated, another}: false,
		{light, first}: true, {light, second}: false, {light, object}: false,
		{nested, outer}: true, {nested, first}: true, {nested, object}: false,
		{other, another}: true, {other, object}: false, {"refs/tags/none", object}: false, {"refs/tags/none", first}: false,
	})

	r.run(t, "tag", "-d", "v1")
	r.want(t, "the tag is deleted, and another points at its object still", map[[2]string]bool{{annotated, object}: false, {annotated, first}: false, {nested, outer}: true})
	again := r.annotate(t, "v1", "one, again", first)
	r.want(t, "a new object of the same commit", map[[2]string]bool{{annotated, object}: false, {annotated, again}: true, {annotated, first}: true})
	moved := r.annotate(t, "v1", "two", second)
	r.run(t, "tag", "--force", "light", second)
	r.want(t, "moved to the commit after", map[[2]string]bool{
		{annotated, object}: false, {annotated, again}: false, {annotated, first}: false, {annotated, moved}: true, {annotated, second}: true,
		{light, first}: false, {light, second}: true,
	})
	r.run(t, "update-ref", light, r.run(t, "rev-parse", second+"^{tree}"))
	r.want(t, "moved to what is no commit", map[[2]string]bool{{light, first}: false, {light, second}: false})
	if r.holds(t, "refs/tags/none", strings.Repeat("0", 40)) {
		t.Error("a tag that is gone holds the id of nothing")
	}
}

// A branch holds the commits of its history, and no tag object: whatever tag points at a commit of it is another ref.
func TestABranchHoldsTheCommitsOfItsHistoryAlone(t *testing.T) {
	r := newRealRepository(t)
	first := r.commit(t, "first")
	second := r.commit(t, "second", first)
	aside := r.commit(t, "aside", first)
	const trunk = "refs/heads/trunk"
	r.run(t, "update-ref", trunk, second)
	r.run(t, "update-ref", "refs/heads/aside", aside)
	object := r.annotate(t, "v1", "one", second)
	r.want(t, "as pushed", map[[2]string]bool{{trunk, second}: true, {trunk, first}: true, {trunk, aside}: false, {trunk, object}: false})
	r.run(t, "update-ref", trunk, aside)
	r.want(t, "pushed over", map[[2]string]bool{{trunk, second}: false, {trunk, first}: true, {trunk, aside}: true})
	r.run(t, "update-ref", "-d", trunk)
	r.want(t, "deleted", map[[2]string]bool{{trunk, aside}: false})
}

// A branch and a tag of one name are two refs, and a branch may be named as a tag is in full: once a ref is gone, neither stands for it.
func TestARefIsNeverTakenForAnotherOfALikeName(t *testing.T) {
	r := newRealRepository(t)
	tagged, branched := r.commit(t, "tagged"), r.commit(t, "branched")
	object := r.annotate(t, "v1", "one", tagged)
	r.run(t, "update-ref", "refs/heads/v1", branched)
	r.want(t, "both", map[[2]string]bool{
		{"refs/tags/v1", object}: true, {"refs/tags/v1", branched}: false, {"refs/heads/v1", branched}: true, {"refs/heads/v1", tagged}: false, {"refs/heads/v1", object}: false,
	})
	for _, name := range []string{"refs/tags/v1", "refs/heads/v1", "tags/v1", "heads/v1", "refs/launchway/v1"} {
		r.run(t, "update-ref", "refs/heads/"+name, tagged)
		r.run(t, "update-ref", "refs/tags/"+name, tagged)
	}
	r.run(t, "update-ref", "-d", "refs/tags/v1")
	r.run(t, "update-ref", "-d", "refs/heads/v1")
	r.want(t, "the two are gone and others are named like them", map[[2]string]bool{
		{"refs/tags/v1", object}: false, {"refs/tags/v1", tagged}: false, {"refs/heads/v1", tagged}: false, {"refs/launchway/v1", tagged}: false,
	})
}
