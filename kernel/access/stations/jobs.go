package stations

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

// LostPayloadVersion is the version of the payload a module's lost job is given (LostPayload).
const LostPayloadVersion = 1

// LostBatch is how many lost items one run of the hand-off takes for one Organization; the queue takes at most its MaxClaim of them.
const LostBatch = 100

// LostPayload is the payload of a module's job for an item a claim failed as lost: the kind of the item, the subject the module keeps
// its row under, how many claims the item had and the fence the loss took. It is versioned, so a module reads the version it knows and
// refuses another.
type LostPayload struct {
	Version int       `json:"v"`
	Kind    string    `json:"kind"`
	Subject uuid.UUID `json:"subject"`
	Attempt int       `json:"attempt"`
	Fence   int64     `json:"fence"`
	// Code is station_revoked when the item's Station was revoked after it began the work; empty when no claim finished it.
	Code string `json:"code,omitempty"`
	// Item is the id of the item, the one the module's row names as its own.
	Item uuid.UUID `json:"item"`
	// Until is when the last lease of the Station ends: one that cannot be reached may work on the item until then.
	Until time.Time `json:"until,omitzero"`
}

// Enqueuer is the part of the job queue the hand-off uses: the job queue of the server implements it.
type Enqueuer interface {
	Enqueue(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, kind string, payload any, opts ...jobs.Option) (jobs.JobID, error)
}

// HandOnLost is the handler of the hand-off: it takes one batch of the Organization's lost items of the kinds lost names, and queues a
// job of each one's kind for its module, in the same transaction that marks it handed on. A run that finds none does nothing.
func HandOnLost(q *Queue, enqueue Enqueuer, lost map[string]string) jobs.Handler {
	kinds := slices.Sorted(maps.Keys(lost))
	return func(ctx context.Context, u *work.Unit, _ []byte) error {
		ctx, k, err := work.KernelOf(ctx, u)
		if err != nil {
			return err
		}
		items, err := q.NotifyLost(ctx, k.Tx, k.Scope, kinds, LostBatch)
		if err != nil {
			return fmt.Errorf("take the lost station items: %w", err)
		}
		for _, it := range items {
			p := LostPayload{Version: LostPayloadVersion, Kind: it.Kind, Subject: it.Subject, Attempt: it.Attempt, Fence: it.Fence, Code: it.Code, Item: it.Item, Until: it.Until.UTC()}
			if _, err = enqueue.Enqueue(ctx, k.Tx, k.Scope, lost[it.Kind], p); err != nil {
				return fmt.Errorf("queue the job of a lost station item: %w", err)
			}
		}
		return nil
	}
}

// SweepItems is the handler of the sweep: it removes one batch of the Organization's finished items past their retention, as Sweep
// does, and the runs after it remove the rest.
func SweepItems(q *Queue) jobs.Handler {
	return func(ctx context.Context, u *work.Unit, _ []byte) error {
		ctx, k, err := work.KernelOf(ctx, u)
		if err != nil {
			return err
		}
		if _, err = q.Sweep(ctx, k.Tx, k.Scope); err != nil {
			return fmt.Errorf("remove the finished station items: %w", err)
		}
		return nil
	}
}
