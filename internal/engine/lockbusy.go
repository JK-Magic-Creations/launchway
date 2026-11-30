package engine

import (
	"errors"
	"fmt"

	"github.com/jk-magic-creations/launchway/internal/store"
)

// lockBusy turns "another request holds the lock for this" (store.LockKeys) into the conflict a client may try again.
func lockBusy(err error) error {
	if errors.Is(err, store.ErrLockBusy) {
		return fmt.Errorf("%w: another request is changing the same limit at this moment; try again", ErrConflict)
	}
	return err
}
