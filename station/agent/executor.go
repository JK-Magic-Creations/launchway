package agent

import (
	"context"
	"io"
	"time"
)

// Step is one run of a container image: the image, its commands, its environment and the directory the Station made for it. The
// image is a full reference with a digest or a tag. Timeout is how long the step may run; the executor caps it at its own limit.
// Lifetime is the agent's context, which outlives the step's own context: a container whose step ends early is stopped and removed
// with it, so a stop, a lost lease or a cancel never leaves a container running.
type Step struct {
	Image     string
	Commands  []string
	Env       []string
	Workspace string
	Timeout   time.Duration
	Lifetime  context.Context
}

// Outcome is how a step's container ended. Exit is its exit status; OOM is true when the runtime killed it for memory, and TimedOut
// when the executor killed it at the step's timeout or at its own cap.
type Outcome struct {
	Exit     int
	OOM      bool
	TimedOut bool
}

// Executor runs steps. The agent calls it and does not know what runs the work. Pull pulls an image from its registry and returns its
// digest, so a step runs the digest and the Station reports what it ran. Run writes the step's output to stdout and stderr as it is
// produced. Cancel stops the running steps, with a reason. Cleanup removes what Run left behind, even when Run failed.
type Executor interface {
	Pull(ctx context.Context, image string) (digest string, err error)
	Run(ctx context.Context, stdout io.Writer, stderr io.Writer, s Step) (Outcome, error)
	Cancel(reason string)
	Cleanup(ctx context.Context, s Step) error
}
