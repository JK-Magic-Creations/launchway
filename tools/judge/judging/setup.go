package judging

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/jk-magic-creations/launchway-kernel/tools/judge/export"
	"github.com/jk-magic-creations/launchway-kernel/tools/judge/gate"
	"github.com/jk-magic-creations/launchway-kernel/tools/judge/sandbox"
	"github.com/jk-magic-creations/launchway-kernel/tools/judge/toolchain"
	"github.com/jk-magic-creations/launchway-kernel/tools/judge/verdict"
)

// setup is what the trusted steps made, before any code of the change runs.
type setup struct {
	pin       toolchain.Pin
	goroot    string
	store     string // the gate tools, built by the rules revision's `make tools`
	storeHash string
	warm      string // the warm build cache, filled by its `make warm`; "" when it has no such target
	modules   string // the module cache of the runs, filled from go.mod and go.sum of the change
	gates     []string
}

// complete marks a directory of the cache that was made whole; one without it is made again.
const complete = ".complete"

func randomHex() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// tree exports entries of the judge's repository, with the history of the change, into a new directory.
func (j *judgement) tree(entries []export.Entry) gate.Tree {
	return func(ctx context.Context, dir string) error {
		return j.repo.Export(ctx, dir, entries, &export.History{Base: j.base, Head: j.head, Objects: gate.ObjectsDir})
	}
}

func (j *judgement) trusted(tree gate.Tree) gate.Trusted {
	return gate.Trusted{Sandbox: j.sb, Tree: tree, Work: j.work, GoRoot: j.setup.goroot, Proxy: j.c.Proxy, Objects: j.repo.Objects(),
		NetworkEnv: j.c.NetworkEnv, Limits: j.c.GateLimits}
}

// prepare makes the toolchain, the gate tools, the gate list, the warm build cache and the module cache: everything
// the runs need, from the rules revision, before any code of the change runs. A change whose inputs are refused gets
// none of it: its verdict is already a failure.
func (j *judgement) prepare(ctx context.Context) error {
	if !j.bootstrap {
		_, other := verdict.Split(j.headAll, j.prot)
		gomod, _, err := j.repo.Show(ctx, j.head, "go.mod")
		if err != nil {
			return err
		}
		if why := verdict.Refused(other, gomod); why != "" {
			j.outcome.Verdict, j.outcome.FailKind, j.outcome.Reason = false, verdict.Integrity, why
			j.o.err.Println("judge: refused: " + verdict.Safe(why))
			return nil
		}
	}
	if err := j.toolchain(ctx); err != nil {
		return err
	}
	return j.trustedSteps(ctx)
}

// toolchain copies the pinned Go release into the state directory.
func (j *judgement) toolchain(ctx context.Context) error {
	gomod, _, err := j.repo.Show(ctx, j.rulesrev, "go.mod")
	if err != nil {
		return err
	}
	release, err := toolchain.Release(gomod)
	if err != nil {
		return err
	}
	platform, err := toolchain.Platform()
	if err != nil {
		return err
	}
	pins, _, err := j.repo.Show(ctx, j.rulesrev, "tools/toolchain.pins")
	if err != nil {
		return err
	}
	if j.setup.pin, err = toolchain.FindPin(pins, release, platform); err != nil {
		return err
	}
	// The copy is kept in the cache, read-only, under its pinned tree hash, and hashed again before every judge uses it.
	j.setup.goroot = filepath.Join(j.c.Cache, "goroot", j.setup.pin.Tree)
	err = cached(j.setup.goroot, func(tmp string) error {
		return toolchain.Prepare(j.setup.pin, filepath.Join(tmp, "go"), j.c.GoRoot, filepath.Join(j.c.Archives, j.setup.pin.ArchiveName()))
	})
	if err != nil {
		return err
	}
	j.setup.goroot = filepath.Join(j.setup.goroot, "go")
	return toolchain.Check(j.setup.goroot, j.setup.pin)
}

// ToolInputs are exactly what `make tools` builds the tool store from, as paths of the tree: the Makefile (with its
// pins) and its scripts, tools/ (the pins and the sources of the gate tools), the kernel packages the gate tools
// import (an architecture test holds the list to their imports), the module files and the web packages' lock. A
// change elsewhere, in the rest of kernel/ for one, builds no new store.
func ToolInputs() []string {
	return []string{"Makefile", "scripts", "tools", "go.mod", "go.sum", "web/package.json", "web/package-lock.json",
		"kernel/clock", "kernel/crypt", "kernel/data", "kernel/records/canon", "kernel/spawn", "kernel/tenancy", "kernel/wait"}
}

// cacheKey names a directory of the cache by the release and the objects the revision has at the paths.
func (j *judgement) cacheKey(ctx context.Context, rev string, paths ...string) (string, error) {
	parts := []string{j.setup.pin.Release, j.setup.pin.Tree}
	for _, p := range paths {
		id, ok, err := j.repo.Object(ctx, rev, p)
		if err != nil {
			return "", err
		}
		if !ok {
			id = "none"
		}
		parts = append(parts, p+"="+id)
	}
	sum := sha256.Sum256([]byte(strings.Join(parts, "\n")))
	return hex.EncodeToString(sum[:16]), nil
}

// cached makes dir with build, in a new directory moved into place whole, unless it was made before. A directory in
// place is always whole (it is marked before the move) and is never removed: another judge may be using it. Two judges
// that build it at once both build, and the one that moves second throws its copy away.
func cached(dir string, build func(tmp string) error) error {
	if _, err := os.Stat(filepath.Join(dir, complete)); err == nil {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(dir), 0o700); err != nil {
		return err
	}
	tmp, err := os.MkdirTemp(filepath.Dir(dir), filepath.Base(dir)+".build.")
	if err != nil {
		return err
	}
	if err := build(tmp); err != nil {
		return errors.Join(err, sandbox.RemoveAll(tmp))
	}
	if err := os.WriteFile(filepath.Join(tmp, complete), nil, 0o600); err != nil {
		return errors.Join(err, sandbox.RemoveAll(tmp))
	}
	if err := os.Rename(tmp, dir); err != nil {
		_, statErr := os.Stat(filepath.Join(dir, complete))
		if statErr != nil {
			return errors.Join(err, sandbox.RemoveAll(tmp))
		}
		return sandbox.RemoveAll(tmp)
	}
	return nil
}

// ErrCacheChanged is a directory of the cache whose files are not what they were when it was made.
var ErrCacheChanged = errors.New("a directory of the judge's cache changed since it was made")

// kept is where the judge keeps what its trusted steps make, for later runs: a directory per repository and trust
// domain, so that no repository's steps make what another's runs trust, and no domain's (a fork's) what another's
// trust. A repository is known by the root commits of the base's history; the domain is Config.TrustDomain, or the
// checkout's own directory. In the bootstrap the change's own Makefile runs those steps, so what they make is the
// run's alone and goes with its state.
func (j *judgement) kept(ctx context.Context) (string, error) {
	if j.bootstrap {
		return filepath.Join(j.state, "kept"), nil
	}
	domain := "domain:" + j.c.TrustDomain
	if j.c.TrustDomain == "" {
		dir, err := filepath.Abs(j.c.Dir)
		if err != nil {
			return "", err
		}
		if dir, err = filepath.EvalSymlinks(dir); err != nil {
			return "", err
		}
		domain = "checkout:" + dir
	}
	roots, err := j.repo.Roots(ctx, j.rulesrev)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256([]byte(domain + "\n" + strings.Join(roots, "\n")))
	return filepath.Join(j.c.Cache, "repos", hex.EncodeToString(sum[:16])), nil
}

// cachedTree is cached for a directory whose tree hash is recorded when it is made and checked before every use: the
// tree is dir/tree, and a tree that differs from its record is never used. build writes the tree in a new directory
// under scratch, where a sandbox may write; the judge then copies it into the cache.
func cachedTree(dir, scratch string, build func(tree string) error) (string, error) {
	tree := filepath.Join(dir, "tree")
	err := cached(dir, func(tmp string) (err error) {
		work, err := os.MkdirTemp(scratch, "build.")
		if err != nil {
			return err
		}
		defer func() { err = errors.Join(err, sandbox.RemoveAll(work)) }()
		built := filepath.Join(work, "tree")
		if err = os.Mkdir(built, 0o700); err != nil {
			return err
		}
		if err = build(built); err != nil {
			return err
		}
		if err = toolchain.CopyTree(built, filepath.Join(tmp, "tree")); err != nil {
			return err
		}
		sum, err := toolchain.TreeHash(filepath.Join(tmp, "tree"))
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(tmp, "tree.hash"), []byte(sum), 0o600)
	})
	if err != nil {
		return "", err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return "", err
	}
	want, err := root.ReadFile("tree.hash")
	if err = errors.Join(err, root.Close()); err != nil {
		return "", err
	}
	got, err := toolchain.TreeHash(tree)
	if err != nil {
		return "", err
	}
	if got != string(want) {
		return "", fmt.Errorf("%w: %s", ErrCacheChanged, dir)
	}
	return tree, markUsed(dir, tree)
}

// trustedSteps builds the gate tools and the warm build cache from the rules revision (kept, keyed by what they are
// built from, and checked against the hash recorded when they were made), reads its gate list, and fills the module
// cache of the runs. The module cache the tools and the warm cache are built with is the run's own: modules come from
// the proxy and are checked against go.sum, or the checksum database, as they are extracted.
func (j *judgement) trustedSteps(ctx context.Context) error {
	t := j.trusted(j.tree(j.revAll(j.rulesrev)))
	kept, err := j.kept(ctx)
	if err != nil {
		return err
	}
	toolsMods := filepath.Join(j.scratch, "tools-gomod")
	if err = os.Mkdir(toolsMods, 0o700); err != nil {
		return err
	}
	key, err := j.cacheKey(ctx, j.rulesrev, ToolInputs()...)
	if err != nil {
		return err
	}
	j.o.say("the gate tools (a trusted step, before any code of the change runs)")
	j.setup.store, err = cachedTree(filepath.Join(kept, "tools", key), j.scratch, func(tree string) error { return t.Tools(ctx, tree, toolsMods) })
	if err != nil {
		return err
	}
	if j.setup.storeHash, err = toolchain.TreeHash(j.setup.store); err != nil {
		return err
	}
	if j.setup.gates, err = t.Gates(ctx, j.setup.store, false); err != nil {
		return err
	}
	warmKey, err := j.cacheKey(ctx, j.rulesrev, "Makefile", "go.mod", "go.sum")
	if err != nil {
		return err
	}
	j.o.say("warming the build cache (a trusted step)")
	j.setup.warm, err = cachedTree(filepath.Join(kept, "gocache-warm", warmKey), j.scratch, func(tree string) error {
		return t.Warm(ctx, j.setup.store, tree, toolsMods)
	})
	if err != nil {
		return err
	}
	j.setup.modules = filepath.Join(j.scratch, "modcache")
	if err := os.Mkdir(j.setup.modules, 0o700); err != nil {
		return err
	}
	return t.Modules(ctx, j.tree(j.modFiles()), j.setup.modules)
}

// ownTools is the tool store of the change's own run. A change that builds its tools from the same files as main
// uses main's store. One that pins other tools or locks other packages gets a store of its own, built as main's is: by
// the change's `make tools`, in a sandbox with the network, which fetches what the change's pins and lock name and
// checks it by content against them (go.sum and the checksum database, the lock's hashes). That store is the run's
// alone, under its scratch directory with a module cache of its own; it is never kept, and never mixed with main's.
func (j *judgement) ownTools(ctx context.Context) (string, error) {
	mainKey, err := j.cacheKey(ctx, j.rulesrev, ToolInputs()...)
	if err != nil {
		return "", err
	}
	ownKey, err := j.cacheKey(ctx, j.head, ToolInputs()...)
	if err != nil || ownKey == mainKey {
		return j.setup.store, err
	}
	j.o.say("the change's own tools, from its own pins and lock (a sandboxed step with the network, for this run alone); they differ from main's in:")
	changes, err := j.toolChanges(ctx)
	if err != nil {
		return "", err
	}
	j.o.lines([]byte(joinLines(changes)))
	store, mods := filepath.Join(j.scratch, "own-tools"), filepath.Join(j.scratch, "own-tools-gomod")
	for _, d := range []string{store, mods} {
		if err = os.Mkdir(d, 0o700); err != nil {
			return "", err
		}
	}
	return store, j.trusted(j.tree(j.headAll)).Tools(ctx, store, mods)
}

// toolChanges names, pin by pin (pinChanges), what differs between main and the change in the files the tools are made
// from.
func (j *judgement) toolChanges(ctx context.Context) ([]string, error) {
	in := func(p string) bool {
		return slices.ContainsFunc(ToolInputs(), func(k string) bool { return p == k || strings.HasPrefix(p, k+"/") })
	}
	objects := func(entries []export.Entry) map[string]string {
		out := map[string]string{}
		for _, e := range entries {
			if in(e.Path) {
				out[e.Path] = e.Object
			}
		}
		return out
	}
	base, head := objects(j.revAll(j.rulesrev)), objects(j.headAll)
	paths := slices.Sorted(maps.Keys(base))
	for p := range head {
		if _, ok := base[p]; !ok {
			paths = append(paths, p)
		}
	}
	slices.Sort(paths)
	var out []string
	for _, p := range paths {
		if base[p] == head[p] {
			continue
		}
		var text [2][]byte
		for i, object := range []string{base[p], head[p]} {
			if object == "" {
				continue
			}
			blob, err := j.repo.Blob(ctx, object)
			if err != nil {
				return nil, err
			}
			text[i] = blob
		}
		out = append(out, pinChanges(p, text[0], text[1])...)
	}
	return out, nil
}

// revAll is every file of a revision.
func (j *judgement) revAll(rev string) []export.Entry {
	if rev == j.head {
		return j.headAll
	}
	return j.baseAll
}

// modFiles are go.mod and go.sum of the change, the files the module cache of the runs is verified against.
func (j *judgement) modFiles() []export.Entry {
	var out []export.Entry
	for _, e := range j.headAll {
		if e.Path == "go.mod" || e.Path == "go.sum" {
			out = append(out, e)
		}
	}
	return out
}
