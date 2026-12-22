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
// database whose marks and check at commit are not those kernel.wall and the kernel's migration made (ErrNotMarked, see marked).
// A trigger, policy or function changed after start-up is not seen until the next start.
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
// kernel.wall makes, firing (compared with data.WallTriggers: the root they name, the events, the transition table, the deferral,
// the condition that queues the check); any other trigger, on any table, that is not one of the kernel's own (data.KernelTriggers)
// and any trigger turned off; a trigger of the kernel's own that is missing or changed; any policy but the one kernel.wall gives
// each table behind the wall (data.WallPolicy); and a function of the mark or of the check whose body, language, arguments, result,
// settings (its search path), rights or owner are not the ones the kernel's migration made. What the definitions of the database's
// own functions do is outside it.
//
// The kernel's own are those of the migrations the database has applied: a removing migration is applied after the rollout of the
// build that made it, and the build is started before (data.KernelSchema). What such a migration, not applied yet, would add may
// be missing, and when it is there it must be exactly the kernel's. Until the removing migration is applied, the database lacks
// what that migration adds: the check does not ask for it, and does not make up for it.
func marked(ctx context.Context, q *workdb.Queries) error {
	// The ledger is read before the catalogue: a removing migration applied in between only adds what the check then finds, which it
	// accepts, where one read after it could ask for what the catalogue read before did not have.
	recorded, err := q.KernelMigrations(ctx)
	if err != nil {
		return fmt.Errorf("work: read the ledger of migrations: %w", err)
	}
	schema, err := tenancy.KernelSchemaOf(recorded)
	if err != nil {
		return err
	}
	bad, err := wallState(ctx, q)
	if err != nil {
		return err
	}
	more, err := unitFunctions(ctx, q, schema)
	if err != nil {
		return err
	}
	bad = append(bad, more...)
	more, err = foreignState(ctx, q, schema)
	if err != nil {
		return err
	}
	bad = append(bad, more...)
	if len(bad) != 0 {
		return &NotMarkedError{Differs: bad}
	}
	return nil
}

// wallState lists the tables behind the wall whose triggers of the mark and of the check, or whose own wall, are not kernel.wall's,
// and the policies that are not the one of each table behind the wall.
func wallState(ctx context.Context, q *workdb.Queries) ([]string, error) {
	tables, err := q.WallState(ctx)
	if err != nil {
		return nil, fmt.Errorf("work: read the triggers of the tables behind the wall: %w", err)
	}
	var bad, policies []string
	for _, t := range tables {
		if held, differs := wallTriggersHeld(t.Name, t.Root, t.Leaf, t.Triggers); !t.Walled || !held {
			bad = append(bad, t.Name)
			bad = append(bad, differs...)
		}
		if t.Walled {
			policies = append(policies, tenancy.WallPolicy(t.Name))
		}
	}
	held, err := q.Policies(ctx)
	if err != nil {
		return nil, fmt.Errorf("work: read the policies: %w", err)
	}
	if !sameStatements(held, policies) {
		bad = append(bad, "the policies")
	}
	return bad, nil
}

// sameStatements says whether two lists hold the same statements. The database orders text by its own collation, which need not
// be the order of the bytes, so both are sorted here before they are compared.
func sameStatements(have, want []string) bool {
	return slices.Equal(slices.Sorted(slices.Values(have)), slices.Sorted(slices.Values(want)))
}

// wallTriggersHeld says whether the triggers a table has ("<enabled> <definition>", sorted by name) are exactly those kernel.wall
// gives it, firing. A check at commit that differs from its digest is named with the text the database prints and both digests,
// so that an operator sees what differs.
func wallTriggersHeld(table, root string, leaf bool, have []string) (bool, []string) {
	want := tenancy.WallTriggers(table, root, leaf)
	held := len(have) == len(want)
	var differs []string
	for i := 0; held && i < len(want); i++ {
		printed, firing := strings.CutPrefix(have[i], "O ")
		if firing && want[i].Holds(printed, table, root) {
			continue
		}
		held = false
		if want[i].Digest != "" {
			differs = append(differs, fmt.Sprintf("%s %s: the database has %q (sha256 %s), the kernel's has sha256 %s",
				table, want[i].Name, have[i], tenancy.TriggerDigest(printed, table, root), want[i].Digest))
		}
	}
	return held, differs
}

// unitFunctions lists the functions of the mark and of the check that are not, in every part the start-up check reads, the ones
// the kernel's migrations made: three trigger functions in plpgsql that take no argument, run as the caller by the owner of the kernel's schema, with the search path fixed to
// the server's own schema, with the body the last migration the database has applied wrote (a removing migration, held until after a
// rollout, writes none of them: the migration check refuses it).
func unitFunctions(ctx context.Context, q *workdb.Queries, schema tenancy.KernelSchema) ([]string, error) {
	bodies, err := schema.UnitFunctions()
	if err != nil {
		return nil, err
	}
	functions, err := q.UnitFunctions(ctx)
	if err != nil {
		return nil, fmt.Errorf("work: read the functions of the check at commit: %w", err)
	}
	var bad []string
	odd, seen := false, map[string]bool{}
	for _, f := range functions {
		want, known := bodies[f.Name]
		odd = odd || !known || seen[f.Name]
		seen[f.Name] = true
		if !isTheKernels(f, want) {
			bad = append(bad, "kernel."+f.Name)
		}
	}
	for name := range bodies {
		odd = odd || !seen[name]
	}
	if odd {
		bad = append(bad, "the functions of the check at commit")
	}
	return bad, nil
}

// isTheKernels says whether a function of the database is the one the kernel's migration made: the form, the owner and the body.
func isTheKernels(f workdb.UnitFunctionsRow, body string) bool {
	return f.Body == body && f.Language == "plpgsql" && f.Arguments == 0 && f.Result == "trigger" &&
		f.Config == "{search_path=pg_catalog}" && !f.Definer && f.Owned
}

// foreignState lists the triggers that are not the kernel's own and those it lacks, and says whether any trigger is turned off. The
// kernel's own are those of the migrations the database has applied (tenancy.KernelSchema.Triggers): a trigger that only a
// migration not applied yet adds (a removing one, held until after a rollout) may be missing, and when it is there it is held to its
// definition, as every other.
func foreignState(ctx context.Context, q *workdb.Queries, schema tenancy.KernelSchema) ([]string, error) {
	others, err := q.OtherTriggers(ctx)
	if err != nil {
		return nil, fmt.Errorf("work: read the triggers: %w", err)
	}
	var bad []string
	if !sameStatements(others, schema.Triggers(others)) {
		bad = append(bad, "the triggers outside the wall")
	}
	off, err := q.OffTriggers(ctx)
	if err != nil {
		return nil, fmt.Errorf("work: read the triggers turned off: %w", err)
	}
	if off != 0 {
		bad = append(bad, "a trigger turned off")
	}
	return bad, nil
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
