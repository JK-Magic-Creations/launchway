package main

import (
	"context"
	"errors"

	"github.com/jk-magic-creations/launchway-kernel/kernel/proc"
	"github.com/jk-magic-creations/launchway-kernel/station/git"
)

// gitRunner runs git through kernel/proc. A git command outlives the limits of a request, so the runner is made here, in the program's
// main package, which may start a streamed process, and it is passed to station/git. It adds no logic: the command's arguments, its
// environment and its writers are handed on as they are.
type gitRunner struct{}

// var _ keeps the compile-time check that the runner is a git.Runner.
var _ git.Runner = gitRunner{}

// Run runs the command under ctx for its timeout. Stream returns the first bytes of standard error when the process ends, and they are
// written to the command's standard error writer, which masks them, so a failure still says why.
func (gitRunner) Run(ctx context.Context, c git.Command) error {
	res, err := proc.Stream(ctx, proc.StreamCommand{
		Program:    c.Program,
		Args:       c.Args,
		Env:        c.Env,
		Dir:        c.Dir,
		Stdout:     c.Stdout,
		Timeout:    c.Timeout,
		MaxTimeout: c.Timeout,
	})
	if _, werr := c.Stderr.Write(res.Stderr); werr != nil {
		err = errors.Join(err, werr)
	}
	return err
}
