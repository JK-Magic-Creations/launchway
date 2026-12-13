// Package judging is the judge: it decides whether a change may merge: the gates of the branch it targets, run over the base's
// protected files and the change's other files, never the change's own gates.
//
// The command tools/judge/cmd runs it:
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
// It differs from judge.sh in two ways, each on purpose. A gate's source is read-only, so a run that writes into it
// fails on the write (by the command's own exit status) instead of being caught afterwards as an integrity failure.
// The comparison of the protected files always runs, so a change that fails the base's gates only because it
// extends the protected set reaches the owner (status 4) where judge.sh, unable to build tools/protect, says 1; a
// failed base is never status 0 or 3 (verdict TestAFailedBaseIsNeverAPassOrAPlainApproval).
//
// It writes, as its last action, bin/judge-summary.json and, when a protected path changed, bin/judge-owner-view.diff:
// the diff of the protected files only, computed from Git objects before any code of the change ran.
package judging

import (
	"context"
	"errors"
	"io"

	"github.com/jk-magic-creations/launchway-kernel/tools/judge/database"
	"github.com/jk-magic-creations/launchway-kernel/tools/judge/sandbox"
)

// Config is what the judge is told, and what it finds on the machine.
type Config struct {
	// Probe asks only whether a protected path differs from the merge base.
	Probe bool
	// BaseRef is the branch the change targets: refs/heads/main or refs/remotes/<remote>/main.
	BaseRef string
	// Dir is the checkout; Cache the judge's own directory, which keeps the toolchain, the tools and the warm build
	// cache between runs.
	Dir, Cache string
	// GoRoot is the host's Go, copied when it is the pinned release; Archives the directory of official Go archives.
	GoRoot, Archives string
	// Proxy is the user's module download cache, which the gates read as a module proxy; "" for none.
	Proxy string
	// NetworkEnv is the proxy and certificate variables (gate.NetworkVars) of the steps that have the network.
	NetworkEnv []string
	// Bwrap is the sandbox program.
	Bwrap string
	// TrustDomain names who trusts what the judge keeps for later runs: kept stores are shared only by the runs of one
	// repository in one domain, never across domains. A runner gives one per pipeline of a repository (never the same
	// for a fork's runs and the repository's); "" makes the checkout's own directory the domain.
	TrustDomain string
	// Scratch is a directory on a tmpfs where the judge puts every directory a sandbox writes, so that what a sandbox
	// writes counts against its memory limit; "" puts them in the judge's state directory (only for a sandbox that
	// does not hold the judge to that, as the tests' own).
	Scratch string
	// Cgroup is the cgroup v2 directory under which each sandbox gets a cgroup with its limits, or "self" for the
	// judge's own (sandbox.Delegated).
	Cgroup string
	// GateLimits replace the limits of the gates and trusted steps when set (gate.Limits otherwise).
	GateLimits sandbox.Limits
	// Postgres is the root file system of the pinned PostgreSQL image, whose programs run each run's database
	// server; "" for none. The programs must report the release that the judged tree pins.
	Postgres string
}

// Judge runs the judge and returns the exit status of the contract. A database server it started is stopped with
// stop, a context that the end of ctx does not end, so that a judge being stopped still stops its servers.
func Judge(ctx, stop context.Context, c Config, stdout, stderr io.Writer) int {
	o := newOutput(stdout, stderr)
	d := deps{
		sandbox: func(ctx context.Context, scratch string) (sandbox.Sandbox, error) {
			cgroups, err := sandbox.Delegated(c.Cgroup)
			if err != nil {
				return nil, err
			}
			program, err := systemProgram(c.Bwrap)
			if err != nil {
				return nil, errors.Join(sandbox.ErrMissing, err)
			}
			return sandbox.Probe(ctx, program, scratch, cgroups)
		},
		database: func(sb sandbox.Sandbox, pin database.Pin) database.Starter {
			return database.Postgres{Sandbox: sb, Root: c.Postgres, Pin: pin}
		},
		stopCtx: stop,
	}
	return judge(ctx, c, d, o)
}
