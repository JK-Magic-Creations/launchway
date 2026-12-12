// Command judge decides whether a change may merge: the gates of the branch it targets, run over the base's
// protected files and the change's other files, never the change's own gates.
//
//	judge [flags] BASE_REF                       BASE_REF is refs/heads/main or refs/remotes/<remote>/main
//	judge [flags] --protected-changed BASE_REF   prints changed or unchanged, and exits 0
//
// It has the contract of scripts/ci/judge.sh (exit statuses 0, 1, 3 and 4, the same verdict rules, the same
// protected set), and three trusted operations only: export trees from Git (package export), run one gate in a
// fresh sandbox (packages sandbox and gate), and compare the protected files (package verdict, through
// tools/protect/check). Nothing of a judged tree is read outside a sandbox except by plain file reads of the files
// the judge expects there.
//
// It writes, as its last action, bin/judge-summary.json and, when a protected path changed, bin/judge-owner-view.diff:
// the diff of the protected files only, computed from Git objects before any code of the change ran.
package main

import (
	"context"
	"errors"
	"flag"
	"io"
	"os"
	"path/filepath"

	"github.com/jk-magic-creations/launchway-kernel/tools/judge/database"
	"github.com/jk-magic-creations/launchway-kernel/tools/judge/sandbox"
)

func main() {
	os.Exit(run(context.Background(), os.Args[1:], os.Stdout, os.Stderr))
}

// config is what the judge is told, and what it finds on the machine.
type config struct {
	probe   bool
	baseRef string
	// dir is the checkout; cache the judge's own directory, which keeps the tools and the warm build cache between runs.
	dir, cache string
	// goroot is the host's Go, copied when it is the pinned release; archives the directory of official Go archives.
	goroot, archives string
	// proxy is the user's module download cache, which the gates read as a module proxy; "" for none.
	proxy string
	// bwrap and podman are the programs of the sandbox and of the database servers.
	bwrap, podman string
}

func parse(args []string, errOut io.Writer) (config, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return config{}, err
	}
	caches, err := os.UserCacheDir()
	if err != nil {
		return config{}, err
	}
	dir, err := os.Getwd()
	if err != nil {
		return config{}, err
	}
	c := config{dir: dir}
	fs := flag.NewFlagSet("judge", flag.ContinueOnError)
	fs.SetOutput(errOut)
	fs.BoolVar(&c.probe, "protected-changed", false, "only say whether a protected path differs from the merge base")
	fs.StringVar(&c.cache, "cache", filepath.Join(caches, "launchway-judge", "go"), "the judge's cache directory")
	fs.StringVar(&c.goroot, "goroot", "/usr/local/go", "the host's Go, used when it is the pinned release")
	fs.StringVar(&c.archives, "archives", filepath.Join(caches, "launchway-judge", "toolchain-dl"), "the directory of official Go archives")
	fs.StringVar(&c.proxy, "proxy", filepath.Join(home, "go", "pkg", "mod", "cache", "download"), "the module download cache the gates read")
	fs.StringVar(&c.bwrap, "bwrap", "bwrap", "the bubblewrap program")
	fs.StringVar(&c.podman, "podman", "podman", "the podman program")
	if err := fs.Parse(args); err != nil {
		return config{}, err
	}
	if fs.NArg() != 1 {
		return config{}, errUsage
	}
	c.baseRef = fs.Arg(0)
	if info, err := os.Stat(c.proxy); err != nil || !info.IsDir() {
		c.proxy = ""
	}
	return c, nil
}

var errUsage = errors.New("usage: judge [flags] [--protected-changed] refs/remotes/<remote>/main | refs/heads/main")

// run returns the exit status of the contract.
func run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	o := newOutput(stdout, stderr)
	c, err := parse(args, stderr)
	if err != nil {
		return o.die("", err)
	}
	env, err := database.HostEnv()
	if err != nil {
		return o.die("", err)
	}
	d := deps{
		sandbox: func(ctx context.Context, scratch string) (sandbox.Sandbox, error) {
			return sandbox.Probe(ctx, c.bwrap, scratch)
		},
		database: database.Podman{Program: c.podman, Env: env},
		stopCtx:  context.Background(),
	}
	return judge(ctx, c, d, o)
}
