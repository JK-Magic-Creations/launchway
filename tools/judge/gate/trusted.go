package gate

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/jk-magic-creations/launchway-kernel/tools/judge/sandbox"
)

// ErrTrusted is a trusted step that failed; ErrGateName a gate list that holds something that is not a gate name.
var (
	ErrTrusted  = errors.New("a trusted step failed")
	ErrGateName = errors.New("the gate list holds something that is not a gate name")
)

func gateNames() *regexp.Regexp { return regexp.MustCompile(`^[A-Za-z0-9_ -]*$`) }

// StepError is a trusted step that ran and failed, with what it printed.
type StepError struct {
	Step   string
	Output []byte
}

// Error names the step.
func (e *StepError) Error() string { return e.Step + ": " + ErrTrusted.Error() }

// Unwrap is ErrTrusted.
func (*StepError) Unwrap() error { return ErrTrusted }

// Trusted runs the steps that must be done before any code of the change runs, from the base's tree (the change's own
// only in the bootstrap), each in a fresh sandbox with the network, writing only the outputs it names.
type Trusted struct {
	Sandbox sandbox.Sandbox
	// Tree exports the tree the steps run in.
	Tree Tree
	// Work is a directory of the judge where each step gets new directories.
	Work string
	// GoRoot is the judge's copy of the toolchain; Proxy the user's module downloads, or "".
	GoRoot string
	Proxy  string
	// Objects is the judge's object directory, which an export with history reads.
	Objects string
	// Env is added to the environment of every step; NetworkEnv to that of the steps with the network.
	Env        []string
	NetworkEnv []string
	// Limits replace the steps' Limits when set.
	Limits sandbox.Limits
}

// step runs one command over a fresh export of the tree.
func (t Trusted) step(ctx context.Context, program string, args []string, network bool, mounts []sandbox.Mount, overlays []sandbox.Overlay) (res sandbox.Result, err error) {
	r := &Runner{Work: t.Work, Layout: Layout{GoRoot: t.GoRoot, Proxy: t.Proxy, Objects: t.Objects}}
	d, err := r.newDirs("trusted")
	defer func() { err = errors.Join(err, sandbox.RemoveAll(d.root)) }()
	if err != nil {
		return sandbox.Result{}, err
	}
	if err := t.Tree(ctx, d.src); err != nil {
		return sandbox.Result{}, err
	}
	copies, err := sourceCopies(d)
	if err != nil {
		return sandbox.Result{}, err
	}
	spec := sandbox.Spec{
		Program: program, Args: args, Dir: SourceDir, Env: append(append(Env(network, t.Proxy != ""), t.Env...), networkEnv(network, t.NetworkEnv)...), Network: network, Timeout: Deadline,
		Limits: Layout{Limits: t.Limits}.limits(),
		Mounts: append(append([]sandbox.Mount{
			{Source: d.src, Target: SourceDir, Access: sandbox.ReadOnly},
			{Source: d.bin, Target: SourceDir + "/bin", Access: sandbox.Writable},
		}, r.commonMounts(d)...), mounts...),
		Overlays: append(overlays, copies...),
	}
	return t.Sandbox.Run(ctx, spec)
}

func cacheMounts(gocache, modules string) []sandbox.Mount {
	return []sandbox.Mount{{Source: gocache, Target: BuildCache, Access: sandbox.Writable}, {Source: modules, Target: ModCache, Access: sandbox.Writable}}
}

func failed(step string, res sandbox.Result, err error) error {
	if err != nil {
		return err
	}
	if res.ExitCode != 0 || res.Breach != "" {
		return &StepError{Step: step, Output: append(append(res.Stdout, res.Stderr...), res.Breach...)}
	}
	return nil
}

// Tools builds the gate tools with the base's `make tools` into store, with the module cache modules.
func (t Trusted) Tools(ctx context.Context, store, modules string) (err error) {
	gocache, err := os.MkdirTemp(t.Work, "tools-gocache.")
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, sandbox.RemoveAll(gocache)) }()
	mounts := append(cacheMounts(gocache, modules), sandbox.Mount{Source: store, Target: SourceDir + "/bin/tools", Access: sandbox.Writable})
	res, runErr := t.step(ctx, "make", makeArgs("tools"), true, mounts, nil)
	return failed("make tools", res, runErr)
}

// Gates reads the gate list with `make -s gates`, with the tools of store read-only. A Makefile with no such target
// gives no list (nil), and the run is then one `make check`. Only the trusted step has the network; the change's own
// list is read without it.
func (t Trusted) Gates(ctx context.Context, store string, network bool) ([]string, error) {
	mounts := []sandbox.Mount{{Source: store, Target: SourceDir + "/bin/tools", Access: sandbox.ReadOnly}}
	res, err := t.step(ctx, "make", makeArgs("-s", "gates"), network, mounts, nil)
	if err != nil {
		return nil, err
	}
	if res.Breach != "" {
		return nil, failed("make gates", res, nil)
	}
	if res.ExitCode != 0 {
		return nil, nil
	}
	text := strings.TrimSpace(string(res.Stdout))
	if !gateNames().MatchString(text) {
		return nil, ErrGateName
	}
	return strings.Fields(text), nil
}

// Warm fills the build cache warm with the base's `make warm`, when its Makefile has that target.
func (t Trusted) Warm(ctx context.Context, store, warm, modules string) error {
	mounts := append(cacheMounts(warm, modules), sandbox.Mount{Source: store, Target: SourceDir + "/bin/tools", Access: sandbox.ReadOnly})
	probe, err := t.step(ctx, "make", makeArgs("-n", "warm"), false, mounts, nil)
	if err != nil || probe.Breach != "" {
		return errors.Join(err, failed("make -n warm", probe, nil))
	}
	if probe.ExitCode != 0 {
		return nil
	}
	res, err := t.step(ctx, "make", makeArgs("warm"), true, mounts, nil)
	return failed("make warm", res, err)
}

// Modules downloads every module of the module graph of a tree's go.mod and go.sum (exported by tree, from Git) into
// the judge's module cache, and verifies the cache against go.sum. The whole graph (go mod download all), not only what
// the build needs: a gate with no network (tidy) also reads the modules of the tests of the dependencies. The download
// adds checksums to a copy of go.sum (-modfile), never to the tree's own, which stays read-only and is what the
// verification reads.
func (t Trusted) Modules(ctx context.Context, tree Tree, modules string) (err error) {
	gocache, err := os.MkdirTemp(t.Work, "modules-gocache.")
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, sandbox.RemoveAll(gocache)) }()
	copyParent, err := os.MkdirTemp(t.Work, "modules-modfile.")
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, sandbox.RemoveAll(copyParent)) }()
	copyDir := filepath.Join(copyParent, "mod") // an export makes its own directory
	if err = tree(ctx, copyDir); err != nil {
		return err
	}
	mods := t
	mods.Tree = tree
	mounts := append(cacheMounts(gocache, modules), sandbox.Mount{Source: copyDir, Target: ModFileDir, Access: sandbox.Writable})
	for _, args := range [][]string{{"mod", "download", "-modfile=" + ModFileDir + "/go.mod", "all"}, {"mod", "verify"}} {
		res, runErr := mods.step(ctx, "go", args, true, mounts, nil)
		if stepErr := failed("go "+strings.Join(args, " "), res, runErr); stepErr != nil {
			return stepErr
		}
	}
	return nil
}
