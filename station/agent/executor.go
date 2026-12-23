package agent

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"time"
)

// Step is one run of a container image: the image, its commands, its environment and the directory the Station made for it. The
// image is a full reference with a digest or a tag. Timeout is how long the step may run; the executor caps it at its own limit.
//
// Secrets are the values the step's output must not show. The agent masks them as *** in the step's log, whichever executor ran the
// step. No executor logs, reports in an error or serializes a secret, and a value in Env that is a secret is listed here as well.
type Step struct {
	Image     string
	Commands  []string
	Env       []string
	Workspace string
	Timeout   time.Duration
	// LogMax is the most bytes of the step's log that are written on the Station; zero is no bound.
	LogMax  int64
	Secrets []string
	// Files are directories of files the step finds under FilesAt, read-only, such as a registry sign-in. An executor that cannot
	// give them refuses the step.
	Files []StepFiles
	// Notes are lines the handler writes at the head of the step's log, for what the reader must know about how the step was made (a
	// secret that was withheld, and what to grant). They hold names and instructions, never a value.
	Notes []string
	// RoomLeft is how much longer the step may wait for room: an executor that waits for a node inside Run gives up, with ErrNoRoom,
	// once it is over. Zero leaves it to the executor's own wait for a step's start.
	RoomLeft time.Duration
	// Stop is closed when this step must stop: the executor does for it what Cancel does for every step. Nil is never closed.
	Stop <-chan struct{}
	// Strict, when not empty, is why the step must run with nothing of root and where that is changed: it then cannot install packages,
	// and a failed step says both.
	Strict string
	// Size is what the step asks for of CPU and memory; its zero parts are the executor's own.
	Size Size
	// Services run beside the step while it runs, and the step reaches them on localhost.
	Services []Service
	// List, when it is set, runs before Commands and says what they have to do. The executor never sees it: the step handler runs it as a run of its
	// own, in the same image and workspace.
	List *List
}

// List is what a part of a divided step runs first. Its commands print items, one a line, and Take is given what they printed and says whether
// the step's own commands run: nothing says there is nothing for them to do, and a code that the step has failed with it. What Take has to say to
// the person goes to the step's log through said.
type List struct {
	Commands []string
	Take     func(ctx context.Context, printed []byte, said *slog.Logger) (nothing bool, code string, err error)
}

// Size is the CPU and memory of a container: what it is promised and the most it may use. A zero part was not asked for. The executor holds
// a size to the most its operator allows, and refuses a step that asks for more: it never runs one with less than it asked for.
type Size struct {
	CPUMillis        int
	CPULimitMillis   int
	MemoryBytes      int64
	MemoryLimitBytes int64
}

// FilesAt is the directory of a step's container that the directories of Step.Files are in.
const FilesAt = "/run/launchway/files"

// StepFiles is one directory of files: its name, one path element, and each file's content by its name.
type StepFiles struct {
	Name  string
	Files map[string]string
}

// NoExit is the Exit of an outcome whose step had no exit status: it was stopped before it ran, or how it ended could not be seen.
const NoExit = -1

// Outcome is how a step's container ended. Exit is its exit status, or NoExit; OOM is true when the runtime killed it for memory, and TimedOut
// when the executor killed it at the step's timeout or at its own cap. Canceled is true when the executor was told to stop the step
// with Cancel or by its Stop: the step did not succeed, whatever its exit status. A step that ended before it was asked to is neither: it has
// its own result, though a stop was asked for meanwhile.
type Outcome struct {
	Exit     int
	OOM      bool
	TimedOut bool
	Canceled bool
}

// Executor runs steps. The agent calls it and does not know what runs the work. Pull pulls an image from its registry and returns its
// digest, so a step runs the digest and the Station reports what it ran. Run writes the step's output to stdout and stderr as it is
// produced. Cancel stops the running steps, with a reason. Run removes its own container before it returns; Cleanup removes what Run
// could not, such as a container left when a run's context had ended.
type Executor interface {
	Pull(ctx context.Context, image string) (digest string, err error)
	Run(ctx context.Context, stdout io.Writer, stderr io.Writer, s Step) (Outcome, error)
	Cancel(reason string)
	Cleanup(ctx context.Context, s Step) error
	ForceCleanup(ctx context.Context, s Step) error
	// EndLeft ends and removes what earlier runs of this Station's program left: every container or pod of its steps, whose workspaces are
	// under the directory given, that no step of this process runs in. The Station calls it before it takes any work.
	EndLeft(ctx context.Context, workspaces string) error
}

// ErrBegun is matched by an error of Run that came once the step's commands had begun: how they ended is not known, or what they made could not
// be fetched. They may have changed something, so such a step is not one that could not run. A failure to remove the container of a step
// that ended is no error of Run: Cleanup tries again and says so.
var ErrBegun = errors.New("agent: the step had begun, and how it ended is not known")

// ErrOutput is matched by an error of Run whose Outcome holds how the commands ended: only the copy of their output did not end well, so
// some of it may be missing.
var ErrOutput = errors.New("agent: some of the step's output was lost")
