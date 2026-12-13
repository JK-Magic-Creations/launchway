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
// database whose marks and check at commit are not, to the letter, those kernel.wall and the kernel's migration made (ErrNotMarked):
// on each table and partition behind the wall, row-level security forced and each trigger's full definition (table, events,
// condition, function and its argument) and state; the bodies of the three functions, run as the caller; and the one trigger
// of the ledger's record. A trigger turned off or replaced after start-up is not seen until the next start.
func NewChecker(ctx context.Context, tx tenancy.Tx, kept []Bookkeeping) (*Checker, error) {
	q := workdb.New(tx)
	if err := marked(ctx, q); err != nil {
		return nil, err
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

// marked refuses a database in which a write could commit without the check at commit seeing it (ErrNotMarked): a table behind
// the wall, or a partition of one, that is not walled itself or whose triggers of the mark and of the check are not exactly the ones
// kernel.wall makes, firing (compared with data.WallTriggers to the letter: the root they name, the events, the transition table,
// the deferral, the condition that queues the check); a function of the mark or of the check whose body is not the one the kernel's
// migration wrote, or that runs with its owner's rights; and a ledger whose trigger of the record is not the one (data.RecordMark).
func marked(ctx context.Context, q *workdb.Queries) error {
	tables, err := q.WallState(ctx)
	if err != nil {
		return fmt.Errorf("work: read the triggers of the tables behind the wall: %w", err)
	}
	var bad []string
	for _, t := range tables {
		want := []string{}
		for _, w := range tenancy.WallTriggers(t.Name, t.Root, t.Leaf) {
			want = append(want, "O "+w.Definition)
		}
		if !t.Walled || !slices.Equal(t.Triggers, want) {
			bad = append(bad, t.Name)
		}
	}
	bodies, err := tenancy.UnitFunctions()
	if err != nil {
		return err
	}
	functions, err := q.UnitFunctions(ctx)
	if err != nil {
		return fmt.Errorf("work: read the functions of the check at commit: %w", err)
	}
	if len(functions) != len(bodies) {
		bad = append(bad, "the functions of the check at commit")
	}
	for _, f := range functions {
		if f.Definer || f.Body != bodies[f.Name] {
			bad = append(bad, "kernel."+f.Name)
		}
	}
	records, err := q.RecordMarks(ctx)
	if err != nil {
		return fmt.Errorf("work: read the trigger of the ledger's record: %w", err)
	}
	if !slices.Equal(records, []string{"O " + tenancy.RecordMark}) {
		bad = append(bad, "the trigger of the ledger's record")
	}
	if len(bad) != 0 {
		return fmt.Errorf("%w: %s", ErrNotMarked, strings.Join(bad, ", "))
	}
	return nil
}

// made says whether the checker was made by NewChecker: the zero Checker would pass every unit.
func (c *Checker) made() bool { return c != nil && c.kept != nil }

// Unit gives the options of a transaction of units of work: the database's check at commit on (kernel.unit_commit), and the
// checker's bookkeeping, which it does not hold to an entry. Every kernel path that begins units opens their transactions with
// it, and Begin refuses a transaction opened without.
func (c *Checker) Unit(o tenancy.Options) tenancy.Options {
	o.Unit = true
	if c != nil {
		o.Kept = make([]string, 0, len(c.kept))
		for t := range c.kept {
			o.Kept = append(o.Kept, t)
		}
		slices.Sort(o.Kept)
	}
	return o
}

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
