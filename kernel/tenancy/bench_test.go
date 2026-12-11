package tenancy

import (
	"context"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/fixture"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/fixture/fixturedb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
)

// The cost of the door: one small read in a transaction through InOrg (bind, check, state lock) against the same read in a
// bare unbound transaction of the data layer. Run with: go test -bench Door -benchtime 2000x ./kernel/tenancy
func benchPool(b *testing.B) (*data.Pool, *Cell, Organization) {
	b.Helper()
	url := testlib.DatabaseURL(b, fixture.Source())
	pool, err := data.Open(b.Context(), data.Config{URL: url, LockTimeout: time.Second})
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(pool.Close)
	cell, _ := cellOn(b, pool, "bench")
	return pool, cell, mustCreate(b, cell, "benchorg")
}

func BenchmarkDoorBareTransaction(b *testing.B) {
	pool, _, _ := benchPool(b)
	b.ResetTimer()
	for range b.N {
		err := pool.InTx(b.Context(), data.TxOptions{Unbound: true, ReadOnly: true}, func(ctx context.Context, tx data.DBTX) error {
			_, err := fixturedb.New(tx).CountVisibleWidgets(ctx)
			return err
		})
		if err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkDoorInOrg(b *testing.B) {
	_, _, org := benchPool(b)
	b.ResetTimer()
	for range b.N {
		err := InOrg(b.Context(), OrgScope(org), Options{ReadOnly: true}, func(ctx context.Context, tx Tx) error {
			_, err := fixturedb.New(tx).CountVisibleWidgets(ctx)
			return err
		})
		if err != nil {
			b.Fatal(err)
		}
	}
}
