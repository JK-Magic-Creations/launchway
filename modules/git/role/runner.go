package role

import (
	"context"
	"io"
)

// Process is one program to run: the git binary, its arguments, its whole environment and its three standard streams. It is
// built only by this package, from fixed parts.
type Process struct {
	// Path is the absolute path of the program. It is never looked up on a search path.
	Path string
	// Args are the arguments after the program's name, one per element. They are never split or expanded.
	Args []string
	// Env is the whole environment as KEY=value entries. Nothing is inherited.
	Env []string
	// Dir is the working directory.
	Dir string
	// Stdin is fed to the process; nil means no input. Stdout and Stderr receive what it writes as it writes it, so a clone
	// streams and does not wait in memory; nil discards it.
	Stdin          io.Reader
	Stdout, Stderr io.Writer
}

// A Runner starts a Process and waits for it. An implementation must:
//
//   - run the program as given, never through a shell, with exactly Env as its environment;
//   - start the process in a process group of its own, and when ctx ends kill the whole group (Git starts helpers of its own);
//   - not return before the process and everything it started has exited and its streams are closed, so that a request that has
//     ended leaves nothing running;
//   - return an error when the process fails to start or exits with a status other than zero.
//
// The time limits of a request are set by this package: it cancels the context when a limit passes.
type Runner interface {
	Run(ctx context.Context, p Process) error
}
