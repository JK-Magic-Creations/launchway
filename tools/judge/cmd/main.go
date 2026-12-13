// Command judge decides whether a change may merge: the gates of the branch it targets, run over the base's
// protected files and the change's other files, never the change's own gates. The judge is package judging; its
// exit statuses are those of scripts/ci/judge.sh (0, 1, 3 and 4).
//
//	judge [flags] BASE_REF                       BASE_REF is refs/heads/main or refs/remotes/<remote>/main
//	judge [flags] --protected-changed BASE_REF   prints changed or unchanged, and exits 0
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/jk-magic-creations/launchway-kernel/tools/judge/gate"
	"github.com/jk-magic-creations/launchway-kernel/tools/judge/judging"
)

func main() {
	os.Exit(run(context.Background(), context.Background(), os.Args[1:], os.Stdout, os.Stderr))
}

var errUsage = errors.New("usage: judge [flags] [--protected-changed] refs/remotes/<remote>/main | refs/heads/main")

// run parses the arguments and runs the judge in the working directory; an error in the arguments is status 1. A
// database server is stopped with stop, which the end of ctx does not end.
func run(ctx, stop context.Context, args []string, stdout, stderr io.Writer) int {
	c, err := parse(args, stderr)
	if err != nil {
		log.New(stderr, "judge: ", 0).Print(err)
		return 1
	}
	return judging.Judge(ctx, stop, c, stdout, stderr)
}

// parse reads the flags, with the defaults of a developer's machine and of the pipeline image.
func parse(args []string, errOut io.Writer) (judging.Config, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return judging.Config{}, err
	}
	caches, err := os.UserCacheDir()
	if err != nil {
		return judging.Config{}, err
	}
	dir, err := os.Getwd()
	if err != nil {
		return judging.Config{}, err
	}
	c := judging.Config{Dir: dir}
	fs := flag.NewFlagSet("judge", flag.ContinueOnError)
	fs.SetOutput(errOut)
	fs.BoolVar(&c.Probe, "protected-changed", false, "only say whether a protected path differs from the merge base")
	fs.StringVar(&c.Cache, "cache", filepath.Join(caches, "launchway-judge", "go"), "the judge's cache directory")
	fs.StringVar(&c.GoRoot, "goroot", "/usr/local/go", "the host's Go, used when it is the pinned release")
	fs.StringVar(&c.Archives, "archives", filepath.Join(caches, "launchway-judge", "toolchain-dl"), "the directory of official Go archives")
	fs.StringVar(&c.Proxy, "proxy", filepath.Join(home, "go", "pkg", "mod", "cache", "download"), "the module download cache the gates read")
	fs.StringVar(&c.Bwrap, "bwrap", "bwrap", "the bubblewrap program")
	fs.StringVar(&c.TrustDomain, "trust-domain", os.Getenv("LAUNCHWAY_JUDGE_TRUST_DOMAIN"), "who trusts the stores the judge keeps: one per pipeline of a repository, never shared with a fork's (LAUNCHWAY_JUDGE_TRUST_DOMAIN); empty: the checkout's directory")
	fs.StringVar(&c.Scratch, "scratch", "/dev/shm", "a directory on a tmpfs for everything a sandbox writes, which then counts against its memory limit")
	fs.StringVar(&c.Cgroup, "cgroup", "", "the cgroup v2 directory under which each sandbox gets its limits; self for the judge's own, when it is its only process")
	fs.Func("network-env", "NAME=VALUE for the steps with the network, one per flag, for "+strings.Join(gate.NetworkVars(), ", "),
		func(v string) error {
			name, _, ok := strings.Cut(v, "=")
			if !ok || !slices.Contains(gate.NetworkVars(), name) {
				return fmt.Errorf("%q: give NAME=VALUE, with NAME one of %s", v, strings.Join(gate.NetworkVars(), ", "))
			}
			c.NetworkEnv = append(c.NetworkEnv, v)
			return nil
		})
	fs.StringVar(&c.Postgres, "postgres", "", "the root file system of the pinned PostgreSQL image, whose programs run each run's database server")
	if err := fs.Parse(args); err != nil {
		return judging.Config{}, err
	}
	if fs.NArg() != 1 {
		return judging.Config{}, errUsage
	}
	c.BaseRef = fs.Arg(0)
	if info, err := os.Stat(c.Proxy); err != nil || !info.IsDir() {
		c.Proxy = ""
	}
	return c, nil
}
