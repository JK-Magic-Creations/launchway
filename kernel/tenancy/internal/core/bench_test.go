package core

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
// bare unbound transaction of the data layer. Run with: go test -run xxx -bench Door -benchtime 2000x ./kernel/tenancy/internal/core
func benchPool(b *testing.B) (*data.Pool, *Cell, Organization) {
	b.Helper()
	url := testlib.DatabaseURL(b, fixture.Source())
	pool, err := data.Open(b.Context(), data.Config{URL: url, LockTimeout: time.Second})
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(pool.Close)
	cell := cellOn(b, pool, "bench")
	return pool, cell, mustCreate(b, cell, "benchorg")
}

func bare(b *testing.B, readOnly bool) {
	pool, _, _ := benchPool(b)
	b.ResetTimer()
	for range b.N {
		err := pool.InTx(b.Context(), data.TxOptions{Unbound: true, ReadOnly: readOnly}, func(ctx context.Context, tx data.DBTX) error {
			_, err := fixturedb.New(tx).CountVisibleWidgets(ctx)
			return err
		})
		if err != nil {
			b.Fatal(err)
		}
	}
}

func door(b *testing.B, readOnly bool) {
	_, _, org := benchPool(b)
	b.ResetTimer()
	for range b.N {
		err := InOrg(b.Context(), OrgScope(org), Options{ReadOnly: readOnly}, func(ctx context.Context, tx Tx) error {
			_, err := fixturedb.New(tx).CountVisibleWidgets(ctx)
			return err
		})
		if err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkDoorBareReadOnly(b *testing.B)   { bare(b, true) }
func BenchmarkDoorInOrgReadOnly(b *testing.B)  { door(b, true) }
func BenchmarkDoorBareReadWrite(b *testing.B)  { bare(b, false) }
func BenchmarkDoorInOrgReadWrite(b *testing.B) { door(b, false) }
