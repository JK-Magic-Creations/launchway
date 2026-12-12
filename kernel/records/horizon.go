package records

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/internal/recordsdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// How far ahead the months of the tables that only grow must run. Each table is partitioned by month on the time its writing
// transaction began, and a transaction that begins after the last month ends can record nothing: every change that records an
// entry fails, and so does every piece of global work. Months are added by a migration until the partition maintainer exists.
const (
	// WarnMonths: with fewer months than this ahead, Horizon.Warn is set, the loud signal an operator must act on while there is
	// still time.
	WarnMonths = 6
	// ReadyMonths: with fewer months than this ahead, CheckHorizon returns ErrHorizon and the server is not ready to start.
	ReadyMonths = 3
)

// ErrHorizon means fewer than ReadyMonths months of partitions are left ahead in one of the tables that only grow, or a table has
// none at all: the server must not start, because before long every write that records something would fail.
var ErrHorizon = errors.New("records: fewer than three months of the ledger's partitions are left")

// Horizon says how far ahead the months of the tables that only grow run.
type Horizon struct {
	// End is the earliest of the tables' ends: the first moment some table has no partition for a row.
	End time.Time
	// Table is the table whose months end first.
	Table string
	// Warn is true when End is less than WarnMonths months ahead: months must be added now.
	Warn bool
}

// CheckHorizon reads from the catalogue where the months of every table that only grows end (data.AppendOnly), in tx, and holds the
// earliest end to now: fewer than ReadyMonths months ahead is ErrHorizon (with the Horizon, so the caller can say which table),
// fewer than WarnMonths is a Horizon with Warn set. It reads no row of any Organization, so any transaction will do; the server's
// start-up runs it before it says it is ready, and again on its periodic check, with the time of its clock.
func CheckHorizon(ctx context.Context, tx tenancy.Tx, now time.Time) (Horizon, error) {
	var names []string
	for _, t := range data.AppendOnly() {
		names = append(names, strings.TrimPrefix(t.Name, "kernel."))
	}
	rows, err := recordsdb.New(tx).MonthsEnd(ctx, names)
	if err != nil {
		return Horizon{}, err
	}
	var h Horizon
	for _, r := range rows {
		names = slices.DeleteFunc(names, func(n string) bool { return n == r.TableName })
		if h.Table == "" || r.MonthsEnd.Before(h.End) {
			h = Horizon{End: r.MonthsEnd.UTC(), Table: "kernel." + r.TableName}
		}
	}
	if len(names) > 0 {
		return Horizon{}, fmt.Errorf("%w: kernel.%s is not there", ErrHorizon, strings.Join(names, ", kernel."))
	}
	h.Warn = h.End.Before(now.AddDate(0, WarnMonths, 0))
	if h.End.Before(now.AddDate(0, ReadyMonths, 0)) {
		return h, fmt.Errorf("%w: the months of %s end at %s", ErrHorizon, h.Table, h.End.Format(time.RFC3339))
	}
	return h, nil
}
