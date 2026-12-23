package role

import (
	"context"
	"fmt"
	"slices"
)

// The size a repository may reach (Limits.MaxRepositoryBytes) is held where a push comes in: a repository that is at it takes no
// more objects, and one that is below it takes a pack no larger than what is left. A push that only deletes refs is always taken, so
// that a full repository can be made smaller; what it lets go is dropped by maintenance after the time unreachable objects are kept.

// roomFor holds the push to the room the repository has left. why is what to refuse the push with, empty when it may go on; c.room
// is then the most its pack may hold, 0 for no limit of its own. A size that cannot be read is an error, never room.
func (s *Server) roomFor(ctx context.Context, c *call, l *lease, updates []RefUpdate) (why string, err error) {
	most := s.limits.MaxRepositoryBytes
	if most == 0 || !slices.ContainsFunc(updates, func(u RefUpdate) bool { return !u.Deleted() }) {
		return "", nil
	}
	out, err := s.storage.readCommand(ctx, l, "count-objects", "-v")
	if err != nil {
		return "", err
	}
	held := (counted(out, "size") + counted(out, "size-pack")) * 1024
	if held >= most {
		return fmt.Sprintf("This repository has reached its size limit of %d MiB, so nothing was changed. Delete branches or tags that are no longer needed, or ask an administrator to raise the limit.", most>>20), nil
	}
	c.room = most - held
	return "", nil
}
