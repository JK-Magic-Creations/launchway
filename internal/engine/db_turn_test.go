package engine

import (
	"errors"
	"strings"
	"testing"
	"time"
)

// A start that is kept waiting for its turn to migrate gives up after turnWait, and says that it waited and for how long.
func TestWaitingForATurnToMigrateGivesUpAndSaysSo(t *testing.T) {
	old := turnWait
	turnWait = 150 * time.Millisecond
	defer func() { turnWait = old }()
	locked := errors.New("database is locked (5) (SQLITE_BUSY)")
	tries := 0
	_, err := waitForTurn(&dbx{}, func() (int, error) { tries++; return 0, locked })
	if err == nil || !errors.Is(err, locked) || !strings.Contains(err.Error(), "waited 150ms for its turn to migrate") {
		t.Fatalf("the give-up: %v", err)
	}
	if tries < 3 {
		t.Fatalf("it tried only %d times", tries)
	}
	// Any other error, and PostgreSQL (which has its own lock), end at once; a lock that clears is waited out.
	other := errors.New("disk full")
	if _, err := waitForTurn(&dbx{}, func() (int, error) { return 0, other }); err != other {
		t.Fatalf("another error: %v", err)
	}
	n := 0
	if v, err := waitForTurn(&dbx{}, func() (int, error) {
		if n++; n < 3 {
			return 0, locked
		}
		return 7, nil
	}); err != nil || v != 7 {
		t.Fatalf("a lock that clears: %d %v", v, err)
	}
}
