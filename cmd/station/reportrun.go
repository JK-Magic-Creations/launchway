package main

import (
	"context"
	"io"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/proc"
)

// reportRunner runs this program again to read one test report (ReportProcess of station/flight). As with Git, the streamed process is started here, in the
// main package. It is given no environment.
type reportRunner struct{ program string }

func (r reportRunner) run(ctx context.Context, args []string, in io.Reader, out io.Writer, within time.Duration) (int, error) {
	res, err := proc.Stream(ctx, proc.StreamCommand{Program: r.program, Args: args, Env: []string{}, Stdin: in, Stdout: out,
		Timeout: within, MaxTimeout: within, Grace: time.Second})
	return res.ExitCode, err
}
