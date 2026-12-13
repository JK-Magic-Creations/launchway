package work

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work/internal/workdb"
)

// Bookkeeping declares a table behind the wall whose rows change as a side effect of work and record nothing: the jobs of an
// Organization (a job deletes its own row when it ends), the stored answers of idempotency keys. A module declares its own in its
// manifest (module.Manifest.Bookkeeping), the kernel its own in the kernel's manifests, and nowhere else declares one. Rows of
// such a table may change in a unit that records nothing.
type Bookkeeping struct {
	// Table is "schema.table": a table of the declarer's own schema.
	Table string
	// Reason says why its changes need no entry of the ledger.
	Reason string
}

var tableName = regexp.MustCompile(`^[a-z][a-z0-9_]*\.[a-z][a-z0-9_]*$`)

// Checker is the end check of units: the tables behind the wall declared as bookkeeping, checked against the catalogue once
// when the server starts. The end of a unit reads the mark of the tables the transaction wrote, which the database leaves itself
// (the triggers kernel.wall gives every table behind the wall, partitions too): it covers every schema, the tables the module's
// code named and those the database wrote for it (a cascade, a trigger), and a table made after the server started.
type Checker struct {
	kept   map[string]bool
	walled []string
}

// NewChecker reads the catalogue in tx (a transaction that may read it: admin.Housekeep) and makes the checker. It refuses a
// declaration of bookkeeping that names no table behind the wall, names one twice or gives no reason (ErrBookkeeping), and a
// database with a table behind the wall that a write would leave no mark on (ErrNotMarked).
func NewChecker(ctx context.Context, tx tenancy.Tx, kept []Bookkeeping) (*Checker, error) {
	q := workdb.New(tx)
	unmarked, err := q.Unmarked(ctx)
	if err != nil {
		return nil, fmt.Errorf("work: read whether every table behind the wall is marked: %w", err)
	}
	if len(unmarked) != 0 {
		return nil, fmt.Errorf("%w: %s", ErrNotMarked, strings.Join(unmarked, ", "))
	}
	walled, err := q.WalledRoots(ctx)
	if err != nil {
		return nil, fmt.Errorf("work: read the tables behind the wall: %w", err)
	}
	c := &Checker{kept: map[string]bool{}}
	for _, b := range kept {
		switch {
		case !tableName.MatchString(b.Table) || strings.TrimSpace(b.Reason) == "":
			return nil, fmt.Errorf("%w: %q needs a schema, a name and a reason", ErrBookkeeping, b.Table)
		case c.kept[b.Table]:
			return nil, fmt.Errorf("%w: %s is declared twice", ErrBookkeeping, b.Table)
		case !slices.Contains(walled, b.Table):
			return nil, fmt.Errorf("%w: %s is not a table behind the wall", ErrBookkeeping, b.Table)
		}
		c.kept[b.Table] = true
	}
	for _, t := range walled {
		if !c.kept[t] {
			c.walled = append(c.walled, t)
		}
	}
	return c, nil
}

// made says whether the checker was made by NewChecker: the zero Checker would pass every unit.
func (c *Checker) made() bool { return c != nil && c.kept != nil }

// Tables lists the tables behind the wall (roots of partitions) the checker requires a unit to record a change of, as the server
// started, sorted; a table made later is checked too.
func (c *Checker) Tables() []string { return slices.Clone(c.walled) }

// check is the end check of a unit that wrote no entry. It returns whether the transaction wrote a table behind the wall, and
// refuses one that wrote any that is not bookkeeping.
func (c *Checker) check(ctx context.Context, tx tenancy.Tx) (bool, error) {
	written, err := workdb.New(tx).Written(ctx)
	if err != nil || written == "" {
		return false, err
	}
	var tables []string
	for _, t := range strings.Split(written, ",") {
		if !c.kept[t] {
			tables = append(tables, t)
		}
	}
	if len(tables) != 0 {
		slices.Sort(tables)
		return false, &UnrecordedError{Tables: tables}
	}
	return true, nil
}
