package engine

import (
	"fmt"
	"strings"
	"time"
)

// turnWait is how long a server starting on a SQLite file waits for its turn to change the schema while others, starting at
// the same moment, take it.
var turnWait = 2 * time.Minute // a variable so that a test can shorten it

// waitForTurn runs step, and runs it again while SQLite says the database is locked by another server that is migrating it.
// On SQLite the servers starting together have no lock to queue on (PostgreSQL has an advisory lock): each takes the write lock
// for one migration at a time and, when it is done, asks for the next, and a server that waits for the lock polls, so on a
// slow machine it can be passed over for longer than the busy timeout while the others make progress. That is waiting for a
// turn, not a failure: it ends when the others have applied every migration. It gives up only after turnWait without the
// step getting through.
func waitForTurn[T any](d *dbx, step func() (T, error)) (T, error) {
	giveUp := time.Now().Add(turnWait)
	for {
		v, err := step()
		if err == nil || d.pg || !strings.Contains(err.Error(), "database is locked") {
			return v, err
		}
		if time.Now().After(giveUp) {
			return v, fmt.Errorf("waited %s for its turn to migrate the database, which another server kept locked: %w", turnWait, err)
		}
		time.Sleep(20 * time.Millisecond)
	}
}
