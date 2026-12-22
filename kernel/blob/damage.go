package blob

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/blob/internal/blobdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/blob/store"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// Calling content damaged sets it apart for good, so only what shows it is damaged may: a read the store failed to serve says
// nothing about the bytes, and is tried again.

// errContentMissing marks a read of bytes the store says it does not hold. A store that lost them says so, and so does one whose
// disk is not mounted: missingIsLost tells them apart.
var errContentMissing = errors.New("blob: the store does not hold the bytes")

// missingAt is errContentMissing with the key that was asked for.
type missingAt struct {
	key   string
	cause error
}

func (m *missingAt) Error() string   { return fmt.Sprintf("%v: %v", errContentMissing, m.cause) }
func (m *missingAt) Unwrap() []error { return []error{errContentMissing, m.cause} }

// damaged says whether a failure to read content shows the content is wrong: bytes that do not authenticate or match, or that
// end early. A temporary failure of the store never does.
func damaged(err error) bool {
	if errors.Is(err, store.ErrTemporary) {
		return false
	}
	for _, shows := range []error{ErrIntegrity, io.EOF, io.ErrUnexpectedEOF, store.ErrDigestMismatch, store.ErrSizeMismatch} {
		if errors.Is(err, shows) {
			return true
		}
	}
	return false
}

// readFailed is the error of a read of content: ErrIntegrity when it shows damage, otherwise as it came.
func readFailed(err error, doing string) error {
	if damaged(err) {
		return fmt.Errorf("%w: %s: %w", ErrIntegrity, doing, err)
	}
	return fmt.Errorf("%s: %w", doing, err)
}

// storeReader is a read at a store: one that was cut off is the store's failure, not the end of what it holds.
type storeReader struct{ io.ReadCloser }

func (r storeReader) Read(p []byte) (int, error) {
	n, err := r.ReadCloser.Read(p)
	if errors.Is(err, io.ErrUnexpectedEOF) {
		// Not wrapped: nothing further up may take it for content that ends early.
		err = fmt.Errorf("%w: the connection to the store ended early", store.ErrTemporary)
	}
	return n, err
}

// neighbours is how many other keys are asked for when a store says bytes are not there.
const neighbours = 3

// missingIsLost says whether bytes the store did not hold, as cause tells, are lost: the store still does not show them, and it
// shows other bytes of the Organization that it should hold, the other parts of the same object or other objects of its kind, so
// it is there and serving. With nothing to compare, or nothing found, the answer is no, and the read is tried again.
func (s *Service) missingIsLost(ctx context.Context, scope tenancy.Scope, storeID, kind string, id uuid.UUID, cause error) (bool, error) {
	spec, ok := s.cfg.Stores.get(storeID)
	var missing *missingAt
	if !ok || !errors.As(cause, &missing) {
		return false, nil
	}
	stat := func(key string) error {
		_, err := storeCall(ctx, s.cfg.StoreTimeout, func(ctx context.Context) (int64, error) { return spec.Store.Stat(ctx, key) })
		return err
	}
	// What was missed is asked for first: one that is there again, or a store that does not answer, shows no loss.
	if err := stat(missing.key); !errors.Is(err, store.ErrNotFound) {
		return false, nil
	}
	var keys []string
	err := s.tx(ctx, scope, true, func(ctx context.Context, q *blobdb.Queries, _ tenancy.Tx) error {
		org := scope.Organization().ID()
		parts, err := q.SegmentsFrom(ctx, blobdb.SegmentsFromParams{OrgID: org, ObjectID: id, FromOffset: 0, UntilOffset: s.cfg.MaxObjectSize, Batch: neighbours + 1})
		if err != nil {
			return err
		}
		for _, p := range parts {
			keys = append(keys, storeKey(org, kind, p.ID))
		}
		others, err := q.NeighbourKeys(ctx, blobdb.NeighbourKeysParams{OrgID: org, KindName: kind, Store: storeID, ID: id, Batch: neighbours})
		keys = append(keys, others...)
		return err
	})
	if err != nil {
		return false, err
	}
	for _, key := range keys {
		if key != missing.key && stat(key) == nil {
			return true, nil
		}
	}
	return false, nil
}
