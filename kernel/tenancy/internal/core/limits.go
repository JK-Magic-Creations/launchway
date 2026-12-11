package core

import (
	"context"
	"fmt"
	"slices"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/internal/tenancydb"
)

// LimitKey names a limit of an Organization. The limits exist so that one Organization cannot starve another or fill what is
// shared: they are settings with visible values, never anything a plan switches. The set is closed; the table holds the same
// list as a CHECK, and a test compares the two. A new limit is a new constant here and a new migration that widens the CHECK.
type LimitKey string

// The limits.
const (
	// LimitRunningJobs is how many jobs of the Organization may run at once.
	LimitRunningJobs LimitKey = "running_jobs"
	// LimitStorageBytes is how many bytes the Organization may keep in the object store.
	LimitStorageBytes LimitKey = "storage_bytes"
	// LimitRequestsPerMinute is how many requests of the Organization the API serves in a minute.
	LimitRequestsPerMinute LimitKey = "requests_per_minute"
)

// LimitKeys lists the limits.
func LimitKeys() []LimitKey {
	return []LimitKey{LimitRunningJobs, LimitStorageBytes, LimitRequestsPerMinute}
}

// Default is the amount an Organization has for the limit until the operator sets another. Zero for a key that is not a limit.
func (k LimitKey) Default() int64 {
	switch k {
	case LimitRunningJobs:
		return 20
	case LimitStorageBytes:
		return 10 << 30
	case LimitRequestsPerMinute:
		return 600
	}
	return 0
}

// Valid says whether k is one of the limits.
func (k LimitKey) Valid() bool { return slices.Contains(LimitKeys(), k) }

// ErrInvalidLimit means a limit that is not one of LimitKeys, or an amount below zero.
const ErrInvalidLimit Err = "tenancy: invalid limit"

// Limit reads the amount of a limit for the Organization of the scope, in the transaction the caller is already in (the one
// InOrg gave it): the Organization's own amount if the operator set one, else the default. Nothing here enforces a limit; the
// parts that use a resource ask, and decide.
func Limit(ctx context.Context, tx Tx, scope Scope, key LimitKey) (int64, error) {
	if !key.Valid() {
		return 0, fmt.Errorf("%w: %q", ErrInvalidLimit, key)
	}
	if scope.IsZero() {
		return 0, ErrNoScope
	}
	rows, err := tenancydb.New(tx).FindLimit(ctx, tenancydb.FindLimitParams{OrgID: scope.org.id, LimitKey: string(key)})
	if err != nil {
		return 0, err
	}
	if len(rows) == 0 {
		return key.Default(), nil
	}
	return rows[0], nil
}

// SetLimit sets the amount of a limit for an Organization of this cell: the operator's act, so it is a method of the cell and
// no module can reach it. It works on a suspended Organization too (an operator may need to lower or raise a limit while it
// is held) and not on one that is being deleted. Errors: ErrInvalidLimit, ErrNotFound, ErrGone.
func (c *Cell) SetLimit(ctx context.Context, org Organization, key LimitKey, amount int64) error {
	if !key.Valid() || amount < 0 {
		return fmt.Errorf("%w: %q = %d", ErrInvalidLimit, key, amount)
	}
	id, err := newOrganizationID()
	if err != nil {
		return err
	}
	return c.inOrg(ctx, org.id, Options{}, modeOperate, func(ctx context.Context, tx Tx) error {
		q := tenancydb.New(tx)
		if _, err := q.SetLimit(ctx, tenancydb.SetLimitParams{OrgID: org.id, ID: id, LimitKey: string(key), Amount: amount}); err != nil {
			return err
		}
		// The audit event is written by this transaction, so it exists if and only if the limit changed.
		eventID, err := uuid.NewV7()
		if err != nil {
			return err
		}
		return q.InsertOutboxEvent(ctx, tenancydb.InsertOutboxEventParams{ID: eventID, RecordedAt: c.clock.Now(), Cell: c.name, Reason: reasonSetLimit, SubjectID: &org.id})
	})
}
