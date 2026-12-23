package main

import (
	"context"
	"errors"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api/faces/cli/gitimport"
	"github.com/jk-magic-creations/launchway-kernel/kernel/proc"
)

// gitRunner runs the person's Git for "git import" through kernel/proc, which finds it on the search path. A clone of a large
// repository outlives the limits of a request, so it is run as a long command, here in the command line's own program.
type gitRunner struct{}

func (gitRunner) Run(ctx context.Context, c gitimport.Command) error {
	res, err := proc.RunLong(ctx, proc.Command{Program: "git", Args: c.Args, Env: c.Env, Timeout: c.Timeout})
	_, oerr := c.Stdout.Write(res.Stdout)
	_, serr := c.Stderr.Write(res.Stderr)
	return errors.Join(err, oerr, serr)
}
