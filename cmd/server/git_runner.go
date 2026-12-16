package main

import (
	"context"
	"errors"

	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/proc"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/role"
)

// gitStderrKeep is how much of Git's standard error a failed command keeps for its error.
const gitStderrKeep = 64 << 10

// gitRunner is the role's Runner, the one place the server starts Git. It hands the process to kernel/proc's stream, which starts it
// in its own process group and kills the group when its context ends. The role's context carries the request's total time, so
// that is the time the process may run; a context without a deadline is refused.
//
// The stream's stdin and stdout are not given unblock functions: the role ends a blocked read of a request's body or a blocked write
// of its answer itself, when the context ends (its guard moves the connection's deadlines), so the stream returns once the role has
// given up.
type gitRunner struct{ clk clock.Clock }

func (g gitRunner) Run(ctx context.Context, p role.Process) error {
	deadline, ok := ctx.Deadline()
	if !ok {
		return errors.New("the Git transport starts a process only under a deadline")
	}
	timeout := g.clk.Until(deadline)
	if timeout <= 0 {
		return context.Cause(ctx)
	}
	res, err := proc.Stream(ctx, proc.StreamCommand{Program: p.Path, Args: p.Args, Env: p.Env, Dir: p.Dir, Stdin: p.Stdin, Stdout: p.Stdout,
		Timeout: timeout, MaxTimeout: proc.StreamCeiling, StderrKeep: gitStderrKeep})
	if p.Stderr != nil && len(res.Stderr) > 0 {
		if _, werr := p.Stderr.Write(res.Stderr); werr != nil && err == nil {
			err = werr
		}
	}
	return err
}
