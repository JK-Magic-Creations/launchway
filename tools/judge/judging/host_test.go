package judging

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/proc"
	"github.com/jk-magic-creations/launchway-kernel/tools/judge/sandbox"
)

// hostSandbox is a fake sandbox: it runs a Spec's command on the host, with no isolation at all, in a directory
// where each mount of the Spec is a link to its host directory (an overlay's lower tree is copied into its upper one)
// and every path under /judge in the command, its directory and its environment is rewritten into that directory.
// It lets the judge's own logic be tested where there is no sandbox program; what the sandbox keeps out is tested
// with the real one, in the daily end-to-end tests. The network is only marked: a command whose Spec has it finds
// networkMark set. The go command is answered, not run: the fixtures require no
// module, and go leaves a process behind (its telemetry) that only a real sandbox ends.
type hostSandbox struct{ scratch string }

// networkMark is set in the environment of a command whose Spec has the network.
const networkMark = "JUDGE_TEST_NETWORK"

func (h hostSandbox) Run(ctx context.Context, spec sandbox.Spec) (res sandbox.Result, err error) {
	if spec.Program == "go" {
		return res, nil
	}
	if err = sandbox.MakeMountPoints(spec); err != nil {
		return res, err
	}
	view, err := os.MkdirTemp(h.scratch, "view.")
	if err != nil {
		return res, err
	}
	defer func() {
		if rmErr := sandbox.RemoveAll(view); err == nil {
			err = rmErr
		}
	}()
	if err = link(view, spec); err != nil {
		return res, err
	}
	in := func(s string) string { return strings.ReplaceAll(s, "/judge/", view+"/judge/") }
	env := make([]string, len(spec.Env))
	for i, e := range spec.Env {
		env[i] = in(e)
	}
	if spec.Network {
		env = append(env, networkMark+"=1") // a fixture's step that needs the network looks for it
	}
	args := make([]string, len(spec.Args))
	for i, a := range spec.Args {
		args[i] = in(a)
	}
	program := spec.Program
	if strings.HasPrefix(program, "/judge/") {
		program = in(program)
	}
	timeout := min(spec.Timeout, proc.MaxTimeout)
	if timeout <= 0 {
		timeout = time.Minute
	}
	out, runErr := proc.Run(ctx, proc.Command{Program: program, Args: args, Env: env, Dir: in(spec.Dir + "/"), Timeout: timeout})
	res = sandbox.Result{Stdout: out.Stdout, Stderr: out.Stderr, ExitCode: out.ExitCode}
	if runErr != nil && out.ExitCode <= 0 {
		return res, runErr
	}
	for _, o := range spec.Overlays {
		if err = pruneOverlay(o.Upper, o.Lower); err != nil {
			return res, err
		}
	}
	return res, nil
}

// pruneOverlay takes out of an overlay's upper directory what is the same there as in its lower one, so that, as in a real
// overlay's, what is left is what the command wrote, made or removed (a file it removed from the lower, which this
// sandbox lets it write, is left in the upper: a whiteout in a real one).
func pruneOverlay(upper, lower string) (err error) {
	up, err := os.OpenRoot(upper)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, up.Close()) }()
	low, err := os.OpenRoot(lower)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, low.Close()) }()
	var paths []string
	if err = fs.WalkDir(up.FS(), ".", func(p string, _ fs.DirEntry, err error) error {
		paths = append(paths, p)
		return err
	}); err != nil {
		return err
	}
	for _, p := range slices.Backward(paths[1:]) {
		if same(up, low, p) {
			if err = up.Remove(p); err != nil {
				return err
			}
		}
	}
	return nil
}

// same says whether a path holds the same in two roots: two files with the same mode and bytes, or two directories,
// the first one empty.
func same(a, b *os.Root, p string) bool {
	ia, errA := a.Lstat(p)
	ib, errB := b.Lstat(p)
	if errA != nil || errB != nil || ia.Mode() != ib.Mode() {
		return false
	}
	if ia.IsDir() {
		entries, err := fs.ReadDir(a.FS(), p)
		return err == nil && len(entries) == 0
	}
	if !ia.Mode().IsRegular() {
		return false
	}
	da, errA := a.ReadFile(p)
	db, errB := b.ReadFile(p)
	return errA == nil && errB == nil && bytes.Equal(da, db)
}

// link makes, under view, each mount point of the Spec a link to its host directory, a parent before what is
// mounted inside it. An overlay inside a mount whose host directory is its own lower (a copy of a directory of the
// source, inside the source) is left as it is: the command writes the lower, which this sandbox does not keep apart.
func link(view string, spec sandbox.Spec) error {
	type point struct{ target, host, lower string }
	var points []point
	for _, m := range spec.Mounts {
		points = append(points, point{target: m.Target, host: m.Source})
	}
	for _, o := range spec.Overlays {
		if err := os.CopyFS(o.Upper, os.DirFS(o.Lower)); err != nil {
			return err
		}
		points = append(points, point{target: o.Target, host: o.Upper, lower: o.Lower})
	}
	slices.SortStableFunc(points, func(a, b point) int {
		return strings.Count(filepath.Clean(a.target), "/") - strings.Count(filepath.Clean(b.target), "/")
	})
	for _, p := range points {
		at := filepath.Join(view, p.target)
		if err := os.MkdirAll(filepath.Dir(at), 0o700); err != nil {
			return err
		}
		if p.lower != "" {
			resolved, resolvedErr := filepath.EvalSymlinks(at)
			lower, lowerErr := filepath.EvalSymlinks(p.lower)
			if resolvedErr == nil && lowerErr == nil && resolved == lower {
				continue
			}
		}
		if err := os.Remove(at); err != nil && !os.IsNotExist(err) {
			return err
		}
		if err := os.Symlink(p.host, at); err != nil {
			return err
		}
	}
	return nil
}
