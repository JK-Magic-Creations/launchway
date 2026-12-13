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

// Checker is the end check of units: the tables behind the wall, read from the catalogue once when the server starts, split
// into those a unit must record a change of and the bookkeeping ones, by schema. Each leaf partition is judged as the table it
// belongs to.
//
// A unit is checked against the tables of its module's own schema and of the kernel's, the only tables it can write: a module's
// queries name only its own schema and a foreign key stays in its schema (the migration check refuses both otherwise), only the
// kernel's migrations hold triggers, and a module reaches the kernel's tables only through the kernel's functions that take its
// unit. The cost of the check is so the count of those tables, whatever the number of modules.
type Checker struct {
	schemas map[string]*leaves
	names   map[int64]string
}

// leaves are the leaf tables of one schema: those a unit must record a change of, and the bookkeeping ones.
type leaves struct {
	checked, kept []int64
}

// kernelSchema is the schema of the kernel's own tables, which every unit can reach through the kernel's functions.
const kernelSchema = "kernel"

// NewChecker reads the catalogue in tx (a transaction that may read it: admin.Housekeep) and makes the checker. It refuses a
// declaration of bookkeeping that names no table behind the wall, names one twice or gives no reason (ErrBookkeeping), and a
// database that does not count the rows a transaction writes (ErrNotCounted).
func NewChecker(ctx context.Context, tx tenancy.Tx, kept []Bookkeeping) (*Checker, error) {
	q := workdb.New(tx)
	counted, err := q.CountsKept(ctx)
	if err != nil {
		return nil, fmt.Errorf("work: read whether the database counts writes: %w", err)
	}
	if !counted {
		return nil, ErrNotCounted
	}
	want := map[string]bool{}
	for _, b := range kept {
		switch {
		case !tableName.MatchString(b.Table) || strings.TrimSpace(b.Reason) == "":
			return nil, fmt.Errorf("%w: %q needs a schema, a name and a reason", ErrBookkeeping, b.Table)
		case want[b.Table]:
			return nil, fmt.Errorf("%w: %s is declared twice", ErrBookkeeping, b.Table)
		}
		want[b.Table] = true
	}
	rows, err := q.WalledLeaves(ctx)
	if err != nil {
		return nil, fmt.Errorf("work: read the tables behind the wall: %w", err)
	}
	c := &Checker{schemas: map[string]*leaves{}, names: map[int64]string{}}
	found := map[string]bool{}
	for _, l := range rows {
		name := l.RootSchema + "." + l.RootTable
		c.names[l.Leaf] = name
		set := c.schemas[l.RootSchema]
		if set == nil {
			set = &leaves{}
			c.schemas[l.RootSchema] = set
		}
		if want[name] {
			found[name] = true
			set.kept = append(set.kept, l.Leaf)
			continue
		}
		set.checked = append(set.checked, l.Leaf)
	}
	for name := range want {
		if !found[name] {
			return nil, fmt.Errorf("%w: %s is not a table behind the wall", ErrBookkeeping, name)
		}
	}
	return c, nil
}

// made says whether the checker was made by NewChecker: the zero Checker knows no table and would pass every unit.
func (c *Checker) made() bool { return c != nil && c.names != nil }

// Tables lists the tables (each once, roots of partitions) the checker requires a unit to record a change of, sorted.
func (c *Checker) Tables() []string {
	seen := map[string]bool{}
	var out []string
	for _, set := range c.schemas {
		for _, oid := range set.checked {
			if n := c.names[oid]; !seen[n] {
				seen[n] = true
				out = append(out, n)
			}
		}
	}
	slices.Sort(out)
	return out
}

// reach is the leaves a unit of the module can write: those of its own schema and the kernel's.
func (c *Checker) reach(module string) (checked, kept []int64) {
	for _, schema := range []string{module, kernelSchema} {
		if set := c.schemas[schema]; set != nil {
			checked = append(checked, set.checked...)
			kept = append(kept, set.kept...)
		}
		if module == kernelSchema {
			break
		}
	}
	return checked, kept
}

// check is the end check of a unit of the module that wrote no entry. It returns whether the transaction changed a bookkeeping
// table the unit can reach, and refuses one that changed any other table behind the wall the unit can reach.
func (c *Checker) check(ctx context.Context, tx tenancy.Tx, module string) (bool, error) {
	q := workdb.New(tx)
	assigned, err := q.Assigned(ctx)
	if err != nil || !assigned {
		return false, err
	}
	checked, kept := c.reach(module)
	row, err := q.Written(ctx, workdb.WrittenParams{Checked: checked, Kept: kept})
	if err != nil {
		return false, err
	}
	if len(row.Unrecorded) != 0 {
		seen := map[string]bool{}
		var tables []string
		for _, oid := range row.Unrecorded {
			if n := c.names[oid]; !seen[n] {
				seen[n] = true
				tables = append(tables, n)
			}
		}
		slices.Sort(tables)
		return false, &UnrecordedError{Tables: tables}
	}
	return row.KeptWritten, nil
}
