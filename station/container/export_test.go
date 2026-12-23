package container

import (
	"context"
	"io"

	"github.com/jk-magic-creations/launchway-kernel/kernel/spawn"
	"github.com/jk-magic-creations/launchway-kernel/station/agent"
)

// Ended is what Run does with the copy of the output once the container ended with out.
func Ended(ctx context.Context, e *Executor, output *spawn.Task, out agent.Outcome, stderr io.Writer) (agent.Outcome, error) {
	return e.ended(ctx, output, out, stderr, 0)
}

// CountOf is how many containers of the step the runtime has.
func CountOf(ctx context.Context, e *Executor, s agent.Step) (int, error) {
	ids, err := e.containersOf(ctx, s)
	return len(ids), err
}

// SetRoom has the executor read the free room of its disks from room.
func SetRoom(e *Executor, room func(dir string) (Room, error)) { e.room = room }
