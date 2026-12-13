package operate

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/crypt"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// ErrNoPayload means a job that holds no sealed payload (one written before payloads were sealed): it cannot be run.
const ErrNoPayload Err = "jobs: the job has no sealed payload"

// warm reads the Organization's keys and unwraps them outside any transaction when they are not in memory, so that the claim's
// transaction does not wait for the key service while it holds the Organization's locks. A fault of the key service is returned,
// for the claim to hold its jobs back without asking the key service again; any other failure is left for the claim to meet.
func (q *Queue) warm(ctx context.Context, scope tenancy.Scope) error {
	if q.crypt.IsWarm(scope.Organization().ID()) {
		return nil
	}
	err := q.crypt.Warm(ctx, scope)
	if err == nil || errors.Is(err, crypt.ErrDestroyed) {
		return nil
	}
	q.obs.Error("read the keys of an Organization", err)
	if _, held := holdOf(err); held {
		return err
	}
	return nil
}

// openPayload returns the plaintext of a claimed job's payload.
func (q *Queue) openPayload(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, id uuid.UUID, sealed crypt.Sealed) ([]byte, error) {
	if sealed.IsZero() {
		return nil, ErrNoPayload
	}
	return q.crypt.Open(ctx, tx, scope, q.payloadCol, id, sealed)
}

// sealPayload seals a payload for a job. A transaction bound to another Organization than the scope's cannot see the scope's keys,
// and is told so rather than that the keys are missing.
func (q *Queue) sealPayload(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, id uuid.UUID, body []byte) (crypt.Sealed, error) {
	sealed, err := q.crypt.Seal(ctx, tx, scope, q.payloadCol, id, body)
	if err != nil {
		if berr := boundTo(ctx, tx, scope); berr != nil {
			return crypt.Sealed{}, berr
		}
		return crypt.Sealed{}, fmt.Errorf("jobs: seal the payload: %w", err)
	}
	return sealed, nil
}

// sealError seals the text of an error for the job's last-error column. A key that cannot be had leaves the column empty: the
// bookkeeping of a failure must not fail for it.
func (q *Queue) sealError(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, id uuid.UUID, text string) crypt.Sealed {
	sealed, err := q.crypt.Seal(ctx, tx, scope, q.errorCol, id, []byte(cutText(text, 2000)))
	if err != nil {
		q.obs.Error("seal the error of a job", err)
		return crypt.Sealed{}
	}
	return sealed
}
