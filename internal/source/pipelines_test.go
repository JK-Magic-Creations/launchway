package source

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/jk-magic-creations/launchway/internal/pipeline"
	"github.com/jk-magic-creations/launchway/internal/testdb"
)

const onePipeline = "pipeline: app\nsteps:\n  test: {image: alpine, run: echo ok}\n"

// pipelineRepo makes a repository holding files and returns its manager, its
// project (fetched, with the mirror held as the readers expect), the tip, and
// the directory of its working copy.
func pipelineRepo(t *testing.T, files map[string]string) (*Manager, *project, string, string) {
	t.Helper()
	dir := t.TempDir()
	origin := remoteFiles(t, dir, files)
	m := manager(t, newTestEngine(t, testdb.New(t)), filepath.Join(dir, "data"), origin, nil)
	p := m.c().projects["app"]
	return m, p, tipOf(t, p), filepath.Join(dir, "work")
}

// tipOf fetches the project and returns the commit its default branch is at.
func tipOf(t *testing.T, p *project) string {
	t.Helper()
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.fetch(context.Background(), 0); err != nil {
		t.Fatal(err)
	}
	r, err := p.resolve(context.Background(), "", false)
	if err != nil {
		t.Fatal(err)
	}
	return r.SHA
}

func filesAt(t *testing.T, p *project, sha string) ([]pipelineFile, error) {
	t.Helper()
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.pipelineFilesAt(context.Background(), sha)
}

func TestPipelineFilesDefaultOnly(t *testing.T) {
	_, p, sha, _ := pipelineRepo(t, map[string]string{".launchway/pipeline.yaml": onePipeline})
	files, err := filesAt(t, p, sha)
	if err != nil || len(files) != 1 || files[0].Key != "" || files[0].Path != ".launchway/pipeline.yaml" {
		t.Fatalf("files %+v, %v", files, err)
	}
}

func TestPipelineFilesOrderAndBlobs(t *testing.T) {
	_, p, sha, _ := pipelineRepo(t, map[string]string{
		".launchway/pipeline.yaml":          onePipeline,
		".launchway/pipelines/release.yaml": onePipeline + "# release\n",
		".launchway/pipelines/nightly.yml":  onePipeline + "# nightly\n",
		".launchway/pipelines/README.md":    "notes",
	})
	files, err := filesAt(t, p, sha)
	if err != nil {
		t.Fatal(err)
	}
	var keys []string
	for _, f := range files {
		keys = append(keys, f.Key)
		if want := gitIn(t, p.dir, "rev-parse", sha+":"+f.Path); f.Blob != want {
			t.Errorf("%s: blob %s, want %s", f.Path, f.Blob, want)
		}
	}
	if strings.Join(keys, ",") != ",nightly,release" {
		t.Fatalf("keys %q", keys)
	}
}

func TestPipelineFilesNoneAndOnlyExtras(t *testing.T) {
	_, p, sha, _ := pipelineRepo(t, map[string]string{"README.md": "x"})
	if files, err := filesAt(t, p, sha); err != nil || len(files) != 0 {
		t.Fatalf("files %+v, %v", files, err)
	}
	_, p, sha, _ = pipelineRepo(t, map[string]string{".launchway/pipelines/release.yaml": onePipeline})
	files, err := filesAt(t, p, sha)
	if err != nil || len(files) != 1 || files[0].Key != "release" {
		t.Fatalf("files %+v, %v", files, err)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if path, text, err := p.fileAt(context.Background(), sha); !errors.Is(err, ErrNoPipeline) || path != PipelinePaths[0] || text != "" {
		t.Fatalf("fileAt gave %q, %q, %v", path, text, err)
	}
}

func TestPipelineFilesYamlWinsOverYml(t *testing.T) {
	_, p, sha, _ := pipelineRepo(t, map[string]string{
		".launchway/pipeline.yaml": onePipeline,
		".launchway/pipeline.yml":  onePipeline + "# other\n",
	})
	files, err := filesAt(t, p, sha)
	if err != nil || len(files) != 1 || files[0].Path != ".launchway/pipeline.yaml" {
		t.Fatalf("files %+v, %v", files, err)
	}
}

// problemsOf lists the files with a problem, by path.
func problemsOf(files []pipelineFile) map[string]string {
	out := map[string]string{}
	for _, f := range files {
		if f.Problem != "" {
			out[f.Path] = f.Problem
		}
	}
	return out
}

func TestPipelineFilesProblemsStayWithTheirFile(t *testing.T) {
	many := map[string]string{".launchway/pipeline.yaml": onePipeline}
	for i := 0; i < maxPipelines+1; i++ {
		many[fmt.Sprintf(".launchway/pipelines/p%02d.yaml", i)] = onePipeline
	}
	big := map[string]string{".launchway/pipelines/big.yaml": onePipeline + "#" + strings.Repeat("x", pipeline.MaxFileBytes)}
	cases := []struct {
		name  string
		files map[string]string
		bad   []string // paths with a problem
		good  int      // files without one
	}{
		{"bad key", map[string]string{".launchway/pipelines/Release.yaml": onePipeline, ".launchway/pipelines/ok.yaml": onePipeline}, []string{".launchway/pipelines/Release.yaml"}, 1},
		{"no key", map[string]string{".launchway/pipelines/.yaml": onePipeline}, []string{".launchway/pipelines/.yaml"}, 0},
		{"both extensions", map[string]string{".launchway/pipelines/x.yaml": onePipeline, ".launchway/pipelines/x.yml": onePipeline, ".launchway/pipelines/y.yml": onePipeline}, []string{".launchway/pipelines/x.yaml", ".launchway/pipelines/x.yml"}, 1},
		{"nested", map[string]string{".launchway/pipelines/a/b.yaml": onePipeline, ".launchway/pipelines/ok.yaml": onePipeline}, []string{".launchway/pipelines/a/b.yaml"}, 1},
		{"too large", big, []string{".launchway/pipelines/big.yaml"}, 0},
		{"too many", many, []string{".launchway/pipelines/p49.yaml", ".launchway/pipelines/p50.yaml"}, maxPipelines},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, p, sha, _ := pipelineRepo(t, c.files)
			files, err := filesAt(t, p, sha)
			if err != nil {
				t.Fatal(err)
			}
			bad := problemsOf(files)
			if len(bad) != len(c.bad) {
				t.Fatalf("problems %v, want on %v", bad, c.bad)
			}
			for _, path := range c.bad {
				if !strings.Contains(bad[path], path) {
					t.Errorf("problem %q does not name %s", bad[path], path)
				}
			}
			if good := len(files) - len(bad); good != c.good {
				t.Errorf("%d good files, want %d", good, c.good)
			}
		})
	}
}

// commitMore adds a commit to the repository's working copy and returns the
// new tip.
func commitMore(t *testing.T, p *project, work string, change func()) string {
	t.Helper()
	change()
	run(t, work, "git", "add", "-A")
	run(t, work, "git", "commit", "-q", "-m", "more")
	run(t, work, "git", "push", "-q", p.URL, "main")
	return tipOf(t, p)
}

func TestPipelineFilesSymlinkedExtra(t *testing.T) {
	_, p, _, work := pipelineRepo(t, map[string]string{".launchway/pipelines/real.yaml": onePipeline})
	sha := commitMore(t, p, work, func() {
		if err := os.Symlink("real.yaml", filepath.Join(work, ".launchway/pipelines/link.yaml")); err != nil {
			t.Fatal(err)
		}
	})
	files, err := filesAt(t, p, sha)
	if err != nil {
		t.Fatal(err)
	}
	if bad := problemsOf(files); !strings.Contains(bad[".launchway/pipelines/link.yaml"], "a symbolic link") || len(bad) != 1 {
		t.Fatalf("problems %v", bad)
	}
}

func TestDefaultSymlinks(t *testing.T) {
	link := func(t *testing.T, work, name string) {
		t.Helper()
		if err := os.Symlink("elsewhere", filepath.Join(work, ".launchway", name)); err != nil {
			t.Fatal(err)
		}
	}
	read := func(p *project, sha string) (string, string, error) {
		p.mu.Lock()
		defer p.mu.Unlock()
		return p.fileAt(context.Background(), sha)
	}
	t.Run("a linked .yaml is an error", func(t *testing.T) {
		_, p, _, work := pipelineRepo(t, map[string]string{"README.md": "x"})
		sha := commitMore(t, p, work, func() { os.MkdirAll(filepath.Join(work, ".launchway"), 0o755); link(t, work, "pipeline.yaml") })
		if _, _, err := read(p, sha); err == nil || errors.Is(err, ErrNoPipeline) || !strings.Contains(err.Error(), "a symbolic link") {
			t.Fatalf("error %v", err)
		}
	})
	t.Run("a linked .yml is an error when alone", func(t *testing.T) {
		_, p, _, work := pipelineRepo(t, map[string]string{"README.md": "x"})
		sha := commitMore(t, p, work, func() { os.MkdirAll(filepath.Join(work, ".launchway"), 0o755); link(t, work, "pipeline.yml") })
		if _, _, err := read(p, sha); err == nil || errors.Is(err, ErrNoPipeline) {
			t.Fatalf("error %v", err)
		}
	})
	t.Run("a linked .yml next to a .yaml is ignored", func(t *testing.T) {
		_, p, _, work := pipelineRepo(t, map[string]string{".launchway/pipeline.yaml": onePipeline})
		sha := commitMore(t, p, work, func() { link(t, work, "pipeline.yml") })
		path, text, err := read(p, sha)
		if err != nil || path != ".launchway/pipeline.yaml" || text != onePipeline {
			t.Fatalf("%q, %q, %v", path, text, err)
		}
	})
}

func TestBadExtraFilesDoNotTouchTheDefault(t *testing.T) {
	_, p, sha, _ := pipelineRepo(t, map[string]string{
		".launchway/pipeline.yaml":         onePipeline,
		".launchway/pipelines/Bad Key.yml": onePipeline,
		".launchway/pipelines/a/b.yaml":    onePipeline,
	})
	p.mu.Lock()
	defer p.mu.Unlock()
	ctx := context.Background()
	if path, text, err := p.fileAt(ctx, sha); err != nil || path != PipelinePaths[0] || text != onePipeline {
		t.Fatalf("fileAt: %q, %q, %v", path, text, err)
	}
	if pl, from, err := p.parsedAt(ctx, sha); err != nil || from != fromFile || pl == nil {
		t.Fatalf("parsedAt: %v, %v", from, err)
	}
}

func TestBadExtraFileWithoutDefaultFallsBackToTheServer(t *testing.T) {
	_, p, sha, _ := pipelineRepo(t, map[string]string{".launchway/pipelines/Bad.yaml": onePipeline})
	p.Pipeline = &ProjectPipeline{Library: "shared", Version: "v1", Template: "ci"}
	p.mu.Lock()
	defer p.mu.Unlock()
	_, _, from, err := p.pipelineText(context.Background(), sha)
	// The configured pipeline needs a library that this project does not have,
	// so it fails; what matters is that it was asked, and the bad file was not.
	if from != fromServer || (err != nil && strings.Contains(err.Error(), "Bad.yaml")) {
		t.Fatalf("from %v, error %v", from, err)
	}
}

func TestDiscoveryIsOneGitCall(t *testing.T) {
	_, p, sha, _ := pipelineRepo(t, map[string]string{
		".launchway/pipeline.yaml":          onePipeline,
		".launchway/pipelines/release.yaml": onePipeline,
		".launchway/pipelines/nightly.yaml": onePipeline,
	})
	var calls int
	was := listGit
	listGit = func(ctx context.Context, dir string, args ...string) (string, error) {
		calls++
		return was(ctx, dir, args...)
	}
	defer func() { listGit = was }()
	if _, err := filesAt(t, p, sha); err != nil || calls != 1 {
		t.Fatalf("%d git calls, error %v", calls, err)
	}
}

func TestParseCacheByBlob(t *testing.T) {
	_, p, sha, work := pipelineRepo(t, map[string]string{".launchway/pipeline.yaml": onePipeline})
	ctx := context.Background()
	parse := func(sha string) *pipeline.Pipeline {
		t.Helper()
		p.mu.Lock()
		defer p.mu.Unlock()
		pl, from, err := p.parsedAt(ctx, sha)
		if err != nil || from != fromFile {
			t.Fatalf("parsedAt: %v, %v", from, err)
		}
		return pl
	}
	cache := p.parses
	parse(sha)
	if cache.misses.Load() != 1 || cache.hits.Load() != 0 {
		t.Fatalf("after the first parse: %d misses, %d hits", cache.misses.Load(), cache.hits.Load())
	}
	parse(sha)
	if cache.misses.Load() != 1 || cache.hits.Load() != 1 {
		t.Fatalf("after the second parse: %d misses, %d hits", cache.misses.Load(), cache.hits.Load())
	}

	// A commit that leaves the file alone has the same blob.
	run(t, work, "git", "commit", "-q", "--allow-empty", "-m", "other")
	run(t, work, "git", "push", "-q", p.URL, "main")
	next := tipOf(t, p)
	if next == sha {
		t.Fatal("no new commit")
	}
	first := parse(next)
	if cache.misses.Load() != 1 || cache.hits.Load() != 2 {
		t.Fatalf("after a commit that kept the file: %d misses, %d hits", cache.misses.Load(), cache.hits.Load())
	}

	// What a caller changes does not reach the next caller.
	first.Origin = &pipeline.Origin{Kind: pipeline.OriginServer, Text: "x"}
	first.Steps[0].Run = "changed"
	again := parse(next)
	if again.Origin != nil || again.Steps[0].Run == "changed" {
		t.Fatalf("the cache gave back a changed pipeline: %+v", again)
	}
}

func TestParseCacheKeepsErrors(t *testing.T) {
	_, p, sha, _ := pipelineRepo(t, map[string]string{".launchway/pipeline.yaml": "steps: [oops"})
	p.mu.Lock()
	defer p.mu.Unlock()
	_, _, err1 := p.parsedAt(context.Background(), sha)
	_, _, err2 := p.parsedAt(context.Background(), sha)
	if err1 == nil || err2 == nil || err1.Error() != err2.Error() || p.parses.hits.Load() != 1 {
		t.Fatalf("errors %v, %v; hits %d", err1, err2, p.parses.hits.Load())
	}
}

func TestParseCacheEvictsLeastRecentlyUsed(t *testing.T) {
	c := newParseCache(2, 1<<30)
	for _, b := range []string{"a", "b"} {
		if _, err := c.parse(b, onePipeline); err != nil {
			t.Fatal(err)
		}
	}
	c.parse("a", onePipeline) // a is now more recent than b
	c.parse("c", onePipeline) // evicts b
	if _, _, ok := c.get("b"); ok {
		t.Fatal("b should have been evicted")
	}
	for _, b := range []string{"a", "c"} {
		if _, _, ok := c.get(b); !ok {
			t.Fatalf("%s should be kept", b)
		}
	}
	if c.order.Len() != 2 || len(c.byBlob) != 2 {
		t.Fatalf("holds %d, %d", c.order.Len(), len(c.byBlob))
	}
}

func TestParseCacheEvictsByBytes(t *testing.T) {
	n := int64(len(onePipeline))
	c := newParseCache(100, 2*n+n/2) // room for two texts
	for _, b := range []string{"a", "b", "c"} {
		if _, err := c.parse(b, onePipeline); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, ok := c.get("a"); ok {
		t.Fatal("a should have been evicted")
	}
	if c.size != 2*n || c.order.Len() != 2 {
		t.Fatalf("holds %d bytes in %d entries", c.size, c.order.Len())
	}
}

func TestParseCacheCloneIsolatesMaps(t *testing.T) {
	c := newParseCache(10, 1<<20)
	text := "pipeline: app\nsteps:\n  test: {image: alpine, run: echo ok, env: {A: one}}\n"
	first, err := c.parse("x", text)
	if err != nil {
		t.Fatal(err)
	}
	first.Steps[0].Env["A"] = "changed"
	first.Steps[0].Env["B"] = "added"
	again, err := c.parse("x", text)
	if err != nil {
		t.Fatal(err)
	}
	if again.Steps[0].Env["A"] != "one" || len(again.Steps[0].Env) != 1 {
		t.Fatalf("the cache gave back a changed map: %v", again.Steps[0].Env)
	}
}

// A cached pipeline is read by many runs at once; each gets its own copy and
// binds it. Run with -race.
func TestParseCacheConcurrentBinds(t *testing.T) {
	text := `pipeline: shop
inputs:
  channel: { type: choice, options: [stable, edge], default: stable }
steps:
  test:
    image: golang:1.27
    run: echo tag=1.4.2 >> "$LAUNCHWAY_OUTPUTS"
    env: { A: one }
  each:
    needs: test
    image: alpine:3.22
    run: echo ok
    for_each: { region: [eu, us] }
  image:
    kind: image
    needs: test
    context: .
    build_args: { CHANNEL: { input: channel } }
    tags:
      - { registry: harbor, repository: team/shop, tag: latest }
  deploy:
    kind: deploy
    needs: image
    environment: prod
    argocd:
      application: shop
      write_back:
        repo: gitops
        branch: main
        changes:
          - { file: apps/shop.yaml, image: team/shop, digest: { output: image.digest } }
`
	c := newParseCache(10, 1<<20)
	var wg sync.WaitGroup
	errs := make(chan error, 16)
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			pl, err := c.parse("shop", text)
			if err != nil {
				errs <- err
				return
			}
			pl.Origin = &pipeline.Origin{Kind: pipeline.OriginServer}
			pl.Steps[0].Env["A"] = "mine"
			values, err := pipeline.ResolveInputs(pl, nil)
			if err != nil {
				errs <- err
				return
			}
			bound, err := pipeline.Bind(pl, values, pipeline.BindOptions{})
			if err != nil {
				errs <- err
				return
			}
			if len(bound.Steps) != 5 {
				errs <- fmt.Errorf("%d steps after binding", len(bound.Steps))
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
}
