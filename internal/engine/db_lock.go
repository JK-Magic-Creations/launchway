package engine

import (
	"fmt"
	"strings"
)

// beginMigration starts the transaction a migration is applied in. On PostgreSQL a migration that must wait for another
// connection's lock on its table fails after ten seconds, saying so, instead of hanging the start for as long as that
// connection keeps the lock (the repair of stand-in migrations does the same).
func beginMigration(d *dbx) (*txx, error) {
	tx, err := d.Begin()
	if err != nil {
		return nil, err
	}
	if d.pg {
		if _, err := tx.Exec(`SET LOCAL lock_timeout = '10s'`); err != nil {
			tx.Rollback()
			return nil, err
		}
	}
	return tx, nil
}

// lockTimeoutHint says what a lock timeout means to the person starting the server.
func lockTimeoutHint(err error) error {
	if strings.Contains(err.Error(), "lock timeout") || strings.Contains(err.Error(), "55P03") {
		return fmt.Errorf("another connection holds a lock on a table this migration changes (waited 10 seconds); stop the other servers and start this one again: %w", err)
	}
	return err
}
