package data

import "context"

// BulkChunk is the most rows one bulk statement carries. A bulk write is a generated query that takes its columns as
// parallel arrays (INSERT ... SELECT unnest($1::uuid[]), unnest($2::text[])): one statement and one round trip however
// many rows. A statement has a limit on the size of what it carries and holds its locks until the transaction ends, so
// the rows go in chunks of this size, in one transaction or in one each.
const BulkChunk = 1000

// InChunks calls fn with consecutive slices of items, none longer than size (BulkChunk when size is not above zero), in
// order, and stops at the first error. The slices share the memory of items.
func InChunks[T any](ctx context.Context, items []T, size int, fn func(ctx context.Context, chunk []T) error) error {
	if size <= 0 {
		size = BulkChunk
	}
	for start := 0; start < len(items); start += size {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := fn(ctx, items[start:min(start+size, len(items))]); err != nil {
			return err
		}
	}
	return nil
}
