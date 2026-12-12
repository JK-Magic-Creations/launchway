package gate

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/tools/judge/sandbox"
)

// Deadline is how long one gate, or one trusted step, may run: explicit and generous, far above what a gate takes on a
// loaded machine (the test gate of this repository takes minutes), so only a gate that hangs reaches it.
const Deadline = 2 * time.Hour

// networkGates is the one table of the gates that have the network. Every other gate has none. The vulnerability
// check reads the Go vulnerability database online (scripts/security/vulncheck.sh), and the tests of the gates run that
// check, and fetch the modules it needs, on a fixture (tools/gates).
func networkGates() map[string]bool { return map[string]bool{"vulncheck": true, "test": true} }

// NetworkGates lists the gates that have the network, sorted.
func NetworkGates() []string {
	var out []string
	for g := range networkGates() {
		out = append(out, g)
	}
	slices.Sort(out)
	return out
}

// NeedsNetwork says whether a gate has the network.
func NeedsNetwork(gate string) bool { return networkGates()[gate] }

// Env is the fixed environment of a gate: nothing of the judge's own environment, and the shell and make's flags never
// from the environment (they are on the command line).
func Env(network bool) []string {
	proxy := "file://" + ProxyDir + ",off"
	if network {
		proxy = "file://" + ProxyDir + ",https://proxy.golang.org"
	}
	return []string{
		"PATH=" + GoRoot + "/bin:/usr/local/bin:/usr/bin:/bin", "HOME=" + HomeDir, "TMPDIR=" + TempDir, "GOTMPDIR=" + TempDir,
		"GOCACHE=" + BuildCache, "GOMODCACHE=" + ModCache, "GOROOT=" + GoRoot, "GOTOOLCHAIN=local", "GOENV=off", "GOWORK=off",
		"GOVCS=*:off", "GOPROXY=" + proxy, "GIT_ALLOW_PROTOCOL=file:https", "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null",
		"GIT_TERMINAL_PROMPT=0", "LC_ALL=C.UTF-8", "LAUNCHWAY_JUDGE=1",
	}
}

// makeArgs is `make GATE` with the shell and make's flags fixed on the command line.
func makeArgs(target ...string) []string {
	return append([]string{"SHELL=/bin/sh", "MAKEFLAGS=", "--no-print-directory"}, target...)
}

// Run runs the gates in order, each in a fresh sandbox, and stops after the first gate that changed something the
// judge trusts. A failing gate does not stop the run. An error means a gate could not be run at all.
func (r *Runner) Run(ctx context.Context, gates []string) ([]Result, error) {
	var out []Result
	for _, g := range gates {
		res, err := r.Gate(ctx, g)
		if err != nil {
			return out, err
		}
		out = append(out, res)
		if res.Integrity() {
			break
		}
	}
	return out, nil
}

// dirs are the new directories of one gate.
type dirs struct{ root, src, bin, home, tmp string }

func (r *Runner) newDirs(name string) (dirs, error) {
	root, err := os.MkdirTemp(r.Work, name+".")
	if err != nil {
		return dirs{}, err
	}
	d := dirs{root: root, src: filepath.Join(root, "src"), bin: filepath.Join(root, "bin"), home: filepath.Join(root, "home"), tmp: filepath.Join(root, "tmp")}
	for _, p := range []string{d.bin, d.home, d.tmp} {
		if err := os.Mkdir(p, 0o700); err != nil {
			return d, err
		}
	}
	return d, nil
}

// overlay makes a new upper and work directory for a copy of lower at target.
func overlay(root, name, lower, target string) (sandbox.Overlay, error) {
	o := sandbox.Overlay{Lower: lower, Upper: filepath.Join(root, name+"-upper"), Work: filepath.Join(root, name+"-work"), Target: target}
	for _, p := range []string{o.Upper, o.Work} {
		if err := os.Mkdir(p, 0o700); err != nil {
			return o, err
		}
	}
	return o, nil
}

// Gate runs one gate and the checks after it.
func (r *Runner) Gate(ctx context.Context, name string) (res Result, err error) {
	d, err := r.newDirs(name)
	defer func() { err = errors.Join(err, removeAll(d.root)) }()
	if err != nil {
		return Result{}, err
	}
	if err = r.Tree(ctx, d.src); err != nil {
		return Result{}, err
	}
	spec, mods, err := r.gateSpec(d, name)
	if err != nil {
		return Result{}, err
	}
	out, err := r.Sandbox.Run(ctx, spec)
	if err != nil {
		return Result{}, err
	}
	res = Result{Gate: name, Status: out.ExitCode, Output: append(out.Stdout, out.Stderr...)}
	if res.Touched = Intact(d.src, r.Reference, r.Expected, r.Protected); res.Touched != "" {
		return res, nil
	}
	if res.Modules, err = r.verifyModules(ctx, d, mods); err != nil || res.Modules != "" {
		return res, err
	}
	if r.After != nil {
		res.Other = r.After(ctx)
	}
	return res, nil
}

func (r *Runner) gateSpec(d dirs, name string) (sandbox.Spec, sandbox.Overlay, error) {
	spec := sandbox.Spec{
		Program: "make", Args: makeArgs(name), Dir: SourceDir, Env: append(Env(NeedsNetwork(name)), r.Env...),
		Network: NeedsNetwork(name), Timeout: Deadline,
		Mounts: append([]sandbox.Mount{
			{Source: d.src, Target: SourceDir, Access: sandbox.ReadOnly},
			{Source: d.bin, Target: SourceDir + "/bin", Access: sandbox.Writable},
		}, r.commonMounts(d)...),
	}
	build, err := overlay(d.root, "gocache", r.Layout.BuildWarm, BuildCache)
	if err != nil {
		return spec, sandbox.Overlay{}, err
	}
	mods, err := overlay(d.root, "gomod", r.Layout.Modules, ModCache)
	if err != nil {
		return spec, mods, err
	}
	spec.Overlays = []sandbox.Overlay{build, mods}
	if !r.OwnTools {
		spec.Mounts = append(spec.Mounts, sandbox.Mount{Source: r.Layout.Tools, Target: SourceDir + "/bin/tools", Access: sandbox.ReadOnly})
		return spec, mods, nil
	}
	tools, err := overlay(d.root, "tools", r.Layout.Tools, SourceDir+"/bin/tools")
	spec.Overlays = append(spec.Overlays, tools)
	return spec, mods, err
}

// commonMounts are the home, the temporary directory and the trusted inputs every gate and every check sees.
func (r *Runner) commonMounts(d dirs) []sandbox.Mount {
	m := []sandbox.Mount{
		{Source: d.home, Target: HomeDir, Access: sandbox.Writable},
		{Source: d.tmp, Target: TempDir, Access: sandbox.Writable},
		{Source: r.Layout.GoRoot, Target: GoRoot, Access: sandbox.ReadOnly},
	}
	for _, opt := range []struct {
		src, target string
		access      sandbox.Access
	}{{r.Layout.Objects, ObjectsDir, sandbox.ReadOnly}, {r.Layout.Proxy, ProxyDir, sandbox.ReadOnly}, {r.Layout.Database, DatabaseIn, sandbox.Writable}} {
		if opt.src != "" {
			m = append(m, sandbox.Mount{Source: opt.src, Target: opt.target, Access: opt.access})
		}
	}
	return m
}

// verifyModules runs `go mod verify` in a fresh sandbox, over go.mod and go.sum exported again from Git (never the
// gate's tree, which the gate could rewrite) and the module cache as the gate left it. It returns what the check
// printed when it failed.
func (r *Runner) verifyModules(ctx context.Context, d dirs, mods sandbox.Overlay) (string, error) {
	if r.ModFiles == nil {
		return "", nil
	}
	src := filepath.Join(d.root, "mod")
	for _, p := range []string{src, d.home + "-verify", d.tmp + "-verify"} {
		if err := os.Mkdir(p, 0o700); err != nil {
			return "", err
		}
	}
	if err := r.ModFiles(ctx, src); err != nil {
		return "", err
	}
	if _, err := os.Stat(filepath.Join(src, "go.mod")); errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	check := dirs{root: d.root, home: d.home + "-verify", tmp: d.tmp + "-verify"}
	work := filepath.Join(d.root, "gomod-verify-work")
	if err := os.Mkdir(work, 0o700); err != nil {
		return "", err
	}
	mods.Work = work
	spec := sandbox.Spec{
		Program: "go", Args: []string{"mod", "verify"}, Dir: SourceDir, Env: Env(false), Timeout: Deadline,
		Mounts:   append([]sandbox.Mount{{Source: src, Target: SourceDir, Access: sandbox.ReadOnly}}, r.commonMounts(check)...),
		Overlays: []sandbox.Overlay{mods},
	}
	out, err := r.Sandbox.Run(ctx, spec)
	if err != nil {
		return "", err
	}
	if out.ExitCode != 0 {
		return strings.TrimSpace(string(append(out.Stdout, out.Stderr...))), nil
	}
	return "", nil
}

// ownerAll is the owner's read, write and search bits, which removing a directory needs.
const ownerAll fs.FileMode = 0o700

// removeAll removes a directory a gate used, whatever modes the gate left on what it wrote.
func removeAll(dir string) error {
	if dir == "" {
		return nil
	}
	root, err := os.OpenRoot(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	walkErr := fs.WalkDir(root.FS(), ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || !d.IsDir() {
			return err
		}
		info, infoErr := d.Info()
		if infoErr != nil {
			return infoErr
		}
		return root.Chmod(p, info.Mode().Perm()|ownerAll)
	})
	return errors.Join(walkErr, root.Close(), os.RemoveAll(dir))
}
