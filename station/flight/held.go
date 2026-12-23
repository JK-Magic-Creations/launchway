package flight

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/station/agent"
	"github.com/jk-magic-creations/launchway-kernel/station/client"
)

// The server refuses every write of an item's objects once the item's lease has passed, with the same conflict it answers when another
// Station has the item. After a time without the server, such a write may reach it before the next renewal does: the item is still this
// Station's, and one renewal mends it. So a conflict on an object is final only when the lease cannot be renewed either, or when the write
// is refused again after the renewal: without that, a step that succeeded would be recorded as failed for an output the server would have
// taken a moment later.

// held is the Objects of an item whose lease can be renewed: a write that is answered with a conflict is made once more after one renewal
// that worked.
type held struct {
	to    Objects
	renew func(ctx context.Context, item uuid.UUID, fence int64) error
}

// heldBy is the Objects a handler writes an item's objects to: obj itself when there is none, or no way to renew.
func heldBy(obj Objects, w agent.Work) Objects {
	if obj == nil || w.Renew == nil {
		return obj
	}
	return held{to: obj, renew: w.Renew}
}

// mend says what a write that failed with err comes to: nil when the lease was renewed and the write is to be made once more, err when it
// was no conflict or the server refuses the renewal too, and the renewal's own error when the server did not answer it, which is trouble
// and not a refusal.
func (h held) mend(ctx context.Context, item uuid.UUID, fence int64, err error) error {
	if !errors.Is(err, client.ErrConflict) {
		return err
	}
	renewed := h.renew(ctx, item, fence)
	switch {
	case renewed == nil:
		return nil
	case errors.Is(renewed, client.ErrConflict), errors.Is(renewed, client.ErrNotFound), errors.Is(renewed, client.ErrRefused):
		return err
	default:
		return fmt.Errorf("the lease could not be renewed after a conflict: %w", renewed)
	}
}

func (h held) AppendObject(ctx context.Context, item uuid.UUID, name string, fence, offset int64, data []byte) (int64, error) {
	n, err := h.to.AppendObject(ctx, item, name, fence, offset, data)
	if err == nil {
		return n, nil
	}
	if err = h.mend(ctx, item, fence, err); err != nil {
		return n, err
	}
	return h.to.AppendObject(ctx, item, name, fence, offset, data)
}

func (h held) StartObject(ctx context.Context, item uuid.UUID, name string, fence, size int64) (partSize int64, parts int, err error) {
	partSize, parts, err = h.to.StartObject(ctx, item, name, fence, size)
	if err == nil {
		return partSize, parts, nil
	}
	if err = h.mend(ctx, item, fence, err); err != nil {
		return partSize, parts, err
	}
	return h.to.StartObject(ctx, item, name, fence, size)
}

func (h held) UploadObjectPart(ctx context.Context, item uuid.UUID, name string, fence int64, n int, data []byte) error {
	err := h.to.UploadObjectPart(ctx, item, name, fence, n, data)
	if err == nil {
		return nil
	}
	if err = h.mend(ctx, item, fence, err); err != nil {
		return err
	}
	return h.to.UploadObjectPart(ctx, item, name, fence, n, data)
}

func (h held) CommitObject(ctx context.Context, item uuid.UUID, name string, fence, size int64, sha256hex string) (int64, error) {
	n, err := h.to.CommitObject(ctx, item, name, fence, size, sha256hex)
	if err == nil {
		return n, nil
	}
	if err = h.mend(ctx, item, fence, err); err != nil {
		return n, err
	}
	return h.to.CommitObject(ctx, item, name, fence, size, sha256hex)
}
