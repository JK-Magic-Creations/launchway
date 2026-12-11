package data_test

import (
	"context"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
)

// BenchmarkSmallTransaction measures what one small transaction costs on a warm pool: the begin, the limits, one
// statement and the commit, plus whatever the pool does when the connection comes back.
func BenchmarkSmallTransaction(b *testing.B) {
	pool := openPool(b, data.Config{MaxConns: 1})
	b.ResetTimer()
	for range b.N {
		err := pool.InTx(b.Context(), data.TxOptions{Unbound: true, ReadOnly: true}, func(ctx context.Context, tx data.DBTX) error {
			var n int
			return tx.QueryRow(ctx, "SELECT 1").Scan(&n)
		})
		if err != nil {
			b.Fatal(err)
		}
	}
}
