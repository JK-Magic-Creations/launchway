package data_test

import (
	"context"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
)

// A brief hold holds the reads to indexes and then gives the transaction back its planner settings: the statements of a module's
// unit that follow are not held, and do not meet the hold's statement timeout.
func TestABriefHoldIsUndoneForTheStatementsThatFollow(t *testing.T) {
	pool := openPool(t, data.Config{})
	const read = "SELECT current_setting('enable_seqscan'), current_setting('statement_timeout')"
	err := pool.InTx(t.Context(), data.TxOptions{Unbound: true, ReadOnly: true}, func(ctx context.Context, tx data.DBTX) error {
		var seqBefore, timeoutBefore string
		if err := tx.QueryRow(ctx, read).Scan(&seqBefore, &timeoutBefore); err != nil {
			return err
		}
		_, release, err := data.HoldToIndexesBriefly(ctx, tx)
		if err != nil {
			return err
		}
		var seq, timeout string
		if err = tx.QueryRow(ctx, read).Scan(&seq, &timeout); err != nil {
			return err
		}
		if seq != "off" || timeout != "2s" {
			t.Errorf("held: enable_seqscan %s, statement_timeout %s, want off and 2s", seq, timeout)
		}
		if err = release(ctx); err != nil {
			return err
		}
		var seqAfter, timeoutAfter string
		if err = tx.QueryRow(ctx, read).Scan(&seqAfter, &timeoutAfter); err != nil {
			return err
		}
		if seqAfter != seqBefore || timeoutAfter != timeoutBefore {
			t.Errorf("after the release: enable_seqscan %s and statement_timeout %s, want %s and %s", seqAfter, timeoutAfter, seqBefore, timeoutBefore)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
