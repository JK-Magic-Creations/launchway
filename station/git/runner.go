package git

import (
	"context"
	"io"
	"time"
)

// Command is one program to run: an absolute path, its arguments, the whole environment as KEY=value entries, a working directory,
// the writers for its standard output and error, and how long it may run. Its arguments and environment are never split or expanded.
type Command struct {
	Program string
	Args    []string
	Env     []string
	Dir     string
	Stdout  io.Writer
	Stderr  io.Writer
	Timeout time.Duration
}

// Runner runs a command to its end under ctx. The command's output is written to its writers as it is produced. A command that exits
// with a non-zero status returns an error. The Station's Runner runs commands through kernel/proc.Stream; a test runs them another way.
type Runner interface {
	Run(ctx context.Context, c Command) error
}
