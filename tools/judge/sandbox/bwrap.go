package sandbox

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/proc"
	"github.com/jk-magic-creations/launchway-kernel/kernel/spawn"
	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"
)

// ErrMissing is a machine where the sandbox cannot run. The judge stops; it never runs a gate without the sandbox.
var ErrMissing = errors.New("the judge needs bubblewrap (bwrap) 0.8 or newer, able to make unprivileged user " +
	"namespaces and overlay mounts: the pipeline image must contain the bubblewrap package, and the runner must allow " +
	"unprivileged user namespaces")

// ErrSandbox is a command that bubblewrap could not set up or start.
var ErrSandbox = errors.New("the sandbox could not start the command")

// ErrEscaped is a command that left a process the sandbox could not end: it still held the output after the
// sandbox was torn down.
var ErrEscaped = errors.New("a process of the sandbox outlived it")

// ErrMount is a Spec whose mounts the sandbox cannot make.
var ErrMount = errors.New("a mount of the sandbox is not valid")

// probeTimeout is the deadline of the probe's commands, which return at once; the probe's sandbox has small limits.
const (
	probeTimeout   = time.Minute
	probeMemory    = 256 << 20
	probeProcesses = 64
)

func versionLine() *regexp.Regexp { return regexp.MustCompile(`^bubblewrap (\d+)\.(\d+)`) }

// SystemDirs are the host directories every sandbox sees, read-only (or a Spec's System sees in their place): the
// programs and libraries, and the system's configuration (name resolution, certificates, users).
func SystemDirs() []string {
	return []string{"/usr", "/etc", "/bin", "/sbin", "/lib", "/lib64", "/lib32", "/libx32", "/opt"}
}

// Bwrap runs a Spec with bubblewrap.
type Bwrap struct {
	// Program is the bwrap program: a path, or a name looked up on the judge's search path.
	Program string
	// Limiter holds each sandbox to its Spec's Limits; a Bwrap without one runs nothing.
	Limiter Limiter
}

// Probe checks that bubblewrap is there, new enough, and can make the namespaces and an overlay, by running a command
// in a sandbox held to limits by l. Any failure of bubblewrap is ErrMissing; of the limits, the Limiter's error.
func Probe(ctx context.Context, program, scratch string, l Limiter) (Bwrap, error) {
	res, err := proc.Run(ctx, proc.Command{Program: program, Args: []string{"--version"}, Env: []string{}, Timeout: probeTimeout})
	if err != nil {
		return Bwrap{}, errors.Join(ErrMissing, err)
	}
	m := versionLine().FindStringSubmatch(strings.TrimSpace(string(res.Stdout)))
	if m == nil {
		return Bwrap{}, fmt.Errorf("%w: it printed no version", ErrMissing)
	}
	major, majorErr := strconv.Atoi(m[1])
	minor, minorErr := strconv.Atoi(m[2])
	if majorErr != nil || minorErr != nil || major == 0 && minor < 8 {
		return Bwrap{}, fmt.Errorf("%w: version %s.%s is too old for overlay mounts", ErrMissing, m[1], m[2])
	}
	b := Bwrap{Program: program, Limiter: l}
	if err = b.trial(ctx, scratch); err != nil {
		if errors.Is(err, ErrNoCgroup) || errors.Is(err, ErrCgroupBusy) || errors.Is(err, ErrNotMemory) {
			return Bwrap{}, err
		}
		return Bwrap{}, errors.Join(ErrMissing, err)
	}
	return b, nil
}

// trial runs `true` in a sandbox with an overlay and no network.
func (b Bwrap) trial(ctx context.Context, scratch string) error {
	dir, err := os.MkdirTemp(scratch, "probe.")
	if err != nil {
		return err
	}
	o := Overlay{Lower: filepath.Join(dir, "lower"), Upper: filepath.Join(dir, "upper"), Work: filepath.Join(dir, "work"), Target: "/probe"}
	for _, p := range []string{o.Lower, o.Upper, o.Work} {
		if err = os.Mkdir(p, 0o700); err != nil {
			return errors.Join(err, RemoveAll(dir))
		}
	}
	res, err := b.Run(ctx, Spec{Program: "true", Env: []string{"PATH=/usr/bin:/bin"}, Dir: "/", Overlays: []Overlay{o}, Timeout: probeTimeout,
		Limits: Limits{Memory: probeMemory, Processes: probeProcesses}})
	if err == nil && res.ExitCode != 0 {
		err = fmt.Errorf("%w: %s", ErrSandbox, bytes.TrimSpace(res.Stderr))
	}
	return errors.Join(err, RemoveAll(dir))
}

// Run runs the Spec in a new sandbox, held to its Limits, and returns when every process of it has ended.
func (b Bwrap) Run(ctx context.Context, spec Spec) (res Result, err error) {
	l := spec.Limits
	if l.Memory <= 0 || l.Processes <= 0 {
		return Result{}, ErrNoLimits
	}
	if err = InMemory(writable(spec)...); err != nil {
		return Result{}, err
	}
	if b.Limiter == nil {
		return Result{}, ErrNoCgroup
	}
	args, err := Args(spec)
	if err != nil {
		return Result{}, err
	}
	if err = MakeMountPoints(spec); err != nil {
		return Result{}, err
	}
	held, err := b.Limiter.Hold(l)
	if err != nil {
		return Result{}, err
	}
	defer func() { err = errors.Join(err, held.Release(ctx)) }()
	filter, err := filterFile()
	if err != nil {
		return Result{}, err
	}
	var inodes *inodeWatch
	if l.Inodes > 0 && len(writable(spec)) > 0 {
		if inodes, err = newInodeWatch(writable(spec), l.Inodes, freeInodes); err != nil {
			return Result{}, errors.Join(err, filter.Close())
		}
	}
	watching, stopWatching := context.WithCancel(ctx)
	watch := spawn.Go(watching, "watch the inodes of a sandbox", func(ctx context.Context) error {
		if inodes == nil {
			return nil
		}
		return inodes.run(ctx, wait.Real(), held.Kill)
	})
	got, runErr := proc.RunLong(ctx, proc.Command{Program: b.Program, Args: args, Env: spec.Env, Timeout: spec.Timeout,
		Cgroup: held.Cgroup(), Files: []*os.File{filter}})
	stopWatching()
	runErr = errors.Join(runErr, filter.Close())
	if watchErr := watch.Wait(ctx); watchErr != nil && ctx.Err() == nil {
		return Result{}, watchErr
	}
	out := Result{Stdout: got.Stdout, Stderr: got.Stderr, ExitCode: got.ExitCode}
	breach, err := held.Breach()
	if err != nil {
		return out, err
	}
	if inodes != nil && inodes.broke() {
		breach = BreachInodes
	}
	if breach != "" {
		// Ended at its limit: the breach is the result, whatever the command's status or the error of its end.
		out.Breach = breach
		return out, nil
	}
	return outcome(out, runErr)
}

// outcome sorts how a command that broke no limit ended into a result or an error.
func outcome(out Result, err error) (Result, error) {
	switch {
	case err == nil:
		return out, nil
	case errors.Is(err, proc.ErrOutputHeld):
		return out, errors.Join(ErrEscaped, err)
	case errors.Is(err, proc.ErrOutputLimit):
		return out, err
	case out.ExitCode > 0 && bytes.HasPrefix(out.Stderr, []byte("bwrap: ")):
		return out, fmt.Errorf("%w: %s", ErrSandbox, bytes.TrimSpace(out.Stderr))
	case out.ExitCode > 0 && !errors.Is(err, context.DeadlineExceeded) && !errors.Is(err, context.Canceled):
		// The command ran and exited with a non-zero status: a result, not an error.
		return out, nil
	}
	return out, err
}

// writable are the host directories a command can write: its writable mounts and the upper and work directories of
// its overlays.
func writable(spec Spec) []string {
	var out []string
	for _, m := range spec.Mounts {
		if m.Access == Writable {
			out = append(out, m.Source)
		}
	}
	for _, o := range spec.Overlays {
		out = append(out, o.Upper, o.Work)
	}
	return out
}

// point is one mount of a Spec, a bind or an overlay, in the order the sandbox makes them.
type point struct {
	target  string
	host    string // the host directory that holds what is seen at target: Source, or an overlay's Upper
	args    []string
	overlay bool
}

func (s Spec) points() ([]point, error) {
	var out []point
	for _, m := range s.Mounts {
		if !filepath.IsAbs(m.Target) || !filepath.IsAbs(m.Source) {
			return nil, fmt.Errorf("%w: %s at %s", ErrMount, m.Source, m.Target)
		}
		op := "--ro-bind"
		if m.Access == Writable {
			op = "--bind"
		}
		out = append(out, point{target: filepath.Clean(m.Target), host: m.Source, args: []string{op, m.Source, m.Target}})
	}
	for _, o := range s.Overlays {
		if !filepath.IsAbs(o.Target) || !filepath.IsAbs(o.Lower) || !filepath.IsAbs(o.Upper) || !filepath.IsAbs(o.Work) {
			return nil, fmt.Errorf("%w: overlay at %s", ErrMount, o.Target)
		}
		out = append(out, point{target: filepath.Clean(o.Target), host: o.Upper, overlay: true,
			args: []string{"--overlay-src", o.Lower, "--overlay", o.Upper, o.Work, o.Target}})
	}
	// A parent before what is mounted inside it; the order of the Spec otherwise.
	slices.SortStableFunc(out, func(a, b point) int { return strings.Count(a.target, "/") - strings.Count(b.target, "/") })
	return out, nil
}

// Args are the arguments of bubblewrap for a Spec.
func Args(spec Spec) ([]string, error) {
	if spec.Program == "" || !filepath.IsAbs(spec.Dir) {
		return nil, fmt.Errorf("%w: a program and an absolute directory are needed", ErrMount)
	}
	points, err := spec.points()
	if err != nil {
		return nil, err
	}
	// --disable-userns: no command in the sandbox can make a user namespace of its own, which would give it the
	// capabilities to mount over what the sandbox holds read-only or hides.
	args := []string{"--die-with-parent", "--new-session", "--unshare-user", "--disable-userns", "--unshare-pid",
		"--unshare-ipc", "--unshare-uts", "--unshare-cgroup-try", "--hostname", "judge"}
	if spec.User > 0 {
		id := strconv.Itoa(spec.User)
		args = append(args, "--uid", id, "--gid", id)
	}
	if !spec.Network {
		args = append(args, "--unshare-net")
	}
	args = append(args, systemArgs(spec.System)...)
	// The filter of system calls (Filter) is the command's descriptor 3, which Run opens.
	args = append(args, "--seccomp", "3", "--proc", "/proc", "--dev", "/dev", "--tmpfs", "/run")
	if spec.Network {
		args = append(args, resolverArgs()...)
	}
	for _, p := range points {
		args = append(args, p.args...)
	}
	return append(append(args, "--chdir", spec.Dir, "--"), append([]string{spec.Program}, spec.Args...)...), nil
}

// systemArgs bind the host's system directories read-only, and make the ones that are links on the host (/bin to
// usr/bin) the same links.
func systemArgs(root string) []string {
	var args []string
	for _, d := range SystemDirs() {
		host := filepath.Join(root, d)
		if root == "" {
			host = d
		}
		info, err := os.Lstat(host)
		switch {
		case err != nil:
			continue
		case info.Mode()&os.ModeSymlink != 0:
			if target, err := os.Readlink(host); err == nil {
				args = append(args, "--symlink", target, d)
			}
		case info.IsDir():
			args = append(args, "--ro-bind", host, d)
		}
	}
	return args
}

// resolverArgs bind the host's resolver configuration where /etc/resolv.conf leads, when that is outside the system
// directories (a link into /run, as a local resolver makes it): without it a sandbox with the network cannot resolve
// a name.
func resolverArgs() []string {
	target, err := filepath.EvalSymlinks("/etc/resolv.conf")
	if err != nil || !strings.HasPrefix(target, "/run/") {
		return nil
	}
	return []string{"--ro-bind", target, target}
}

// MakeMountPoints makes, on the host, the directory each mount needs inside the mount that holds it: bubblewrap
// cannot make it once the parent is read-only. A mount whose parent is a system directory or the sandbox's own
// root needs none.
func MakeMountPoints(spec Spec) error {
	points, err := spec.points()
	if err != nil {
		return err
	}
	for i, p := range points {
		for j := i - 1; j >= 0; j-- {
			parent := points[j]
			rel, err := filepath.Rel(parent.target, p.target)
			if err != nil || rel == "." || strings.HasPrefix(rel, "..") {
				continue
			}
			if err := os.MkdirAll(filepath.Join(parent.host, rel), 0o700); err != nil {
				return fmt.Errorf("%w: the mount point %s: %w", ErrMount, p.target, err)
			}
			break
		}
	}
	return nil
}

// ownerAll is the owner's read, write and search bits, which removing a directory needs.
const ownerAll os.FileMode = 0o700

// RemoveAll removes a directory a sandbox used, whatever modes were left on what is in it: a command may leave a
// directory it cannot list (the Go module cache is read-only), and overlayfs leaves its work directory with no
// permissions at all.
func RemoveAll(dir string) error {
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
