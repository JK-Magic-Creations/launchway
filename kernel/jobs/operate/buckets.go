package operate

import (
	"context"
	"slices"

	"github.com/google/uuid"
)

// bucketRead reads the rows of one bucket (the Organizations they name, in the order of the ids) after an Organization.
type bucketRead func(ctx context.Context, bucket int32, after uuid.UUID) ([]uuid.UUID, error)

// bucketCursors is the place a server stopped at in each of its buckets, and the bucket (the index of it among the server's own) the
// next read begins with, so that a bucket that always has more does not keep the buckets after it from being read.
type bucketCursors struct {
	at   [bucketCount]uuid.UUID
	from int
}

// take reads the next Organizations of the buckets, at most limit in all, each bucket from its own place; rowCap is how many rows a
// read returns at most. It moves the cursors and says whether any bucket has more to read: a bucket is read from its start again once
// it has been read to its end, and the cursors are those of a copy the caller keeps when the read succeeded.
func (c *bucketCursors) take(ctx context.Context, buckets []int32, rowCap, limit int, read bucketRead) (orgs []uuid.UUID, more bool, err error) {
	n := len(buckets)
	for k := range n {
		i := (c.from + k) % n
		b := buckets[i]
		rows, rerr := read(ctx, b, c.at[b])
		if rerr != nil {
			return nil, false, rerr
		}
		got := slices.Compact(rows)
		room := limit - len(orgs)
		cut := len(got) > room
		got = got[:min(len(got), room)]
		left := len(got) > 0 && (cut || len(rows) >= rowCap)
		if left {
			c.at[b], more = got[len(got)-1], true
		} else {
			c.at[b] = uuid.Nil
		}
		orgs = append(orgs, got...)
		if len(orgs) >= limit {
			c.from = i
			if !left {
				c.from = (i + 1) % n
			}
			return orgs, more || k < n-1, nil
		}
	}
	return orgs, more, nil
}

// atStart says every bucket is to be read from its start.
func (c *bucketCursors) atStart() bool { return c.at == [bucketCount]uuid.UUID{} }
