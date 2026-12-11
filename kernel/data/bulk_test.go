package data_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/fixture/fixturedb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
)

func TestInChunksSplitsInOrderAndStopsAtTheFirstError(t *testing.T) {
	items := make([]int, 2500)
	for i := range items {
		items[i] = i
	}
	var sizes []int
	next := 0
	err := data.InChunks(t.Context(), items, 0, func(_ context.Context, chunk []int) error {
		sizes = append(sizes, len(chunk))
		for _, v := range chunk {
			if v != next {
				t.Fatalf("out of order: %d, want %d", v, next)
			}
			next++
		}
		return nil
	})
	if err != nil || len(sizes) != 3 || sizes[0] != data.BulkChunk || sizes[2] != 500 {
		t.Fatalf("chunks %v, error %v", sizes, err)
	}
	boom := errors.New("boom")
	calls := 0
	err = data.InChunks(t.Context(), items, 100, func(context.Context, []int) error { calls++; return boom })
	if !errors.Is(err, boom) || calls != 1 {
		t.Fatalf("got %v after %d calls", err, calls)
	}
	if err = data.InChunks(t.Context(), []int(nil), 10, func(context.Context, []int) error { return boom }); err != nil {
		t.Fatalf("no items called fn: %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err = data.InChunks(ctx, items, 10, func(context.Context, []int) error { return nil }); !errors.Is(err, context.Canceled) {
		t.Fatalf("a cancelled context: %v", err)
	}
}

// Thousands of rows go in through the generated bulk query in chunks, in one transaction.
func TestBulkInsertInChunksThroughAGeneratedQuery(t *testing.T) {
	pool := openPool(t, data.Config{})
	org := newID(t)
	ids := make([]uuid.UUID, 2500)
	for i := range ids {
		ids[i] = newID(t)
	}
	var count int64
	err := pool.InTx(t.Context(), data.TxOptions{Unbound: true}, func(ctx context.Context, tx data.DBTX) error {
		q := fixturedb.New(tx)
		if e := q.SetOrg(ctx, org.String()); e != nil {
			return e
		}
		e := data.InChunks(ctx, ids, 0, func(ctx context.Context, chunk []uuid.UUID) error {
			_, ce := q.CreateWidgets(ctx, fixturedb.CreateWidgetsParams{OrgID: org, Ids: chunk, Names: idNames(chunk)})
			return ce
		})
		if e != nil {
			return e
		}
		count, e = q.CountVisibleWidgets(ctx)
		return e
	})
	if err != nil || count != 2500 {
		t.Fatalf("%d rows, %v", count, err)
	}
}

// idNames gives each row a name of its own (names are unique per Organization).
func idNames(ids []uuid.UUID) []string {
	out := make([]string, len(ids))
	for i, id := range ids {
		out[i] = "w-" + id.String()
	}
	return out
}
