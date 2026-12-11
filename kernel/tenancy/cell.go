package tenancy

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
	"github.com/jk-magic-creations/launchway-kernel/kernel/internal/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/internal/tenancydb"
)

// Config is what a Cell is made from.
type Config struct {
	// Name is the name of this cell, in the grammar of a slug. Every Organization made here has it as its home; an
	// Organization whose home is another name is not served here (ErrNotHere).
	Name string
	// Pool is the connections for work that writes. It connects as the application login.
	Pool *data.Pool
	// ReadPool, when set, is the connections for work that is read-only: it connects as the read login, which has no
	// right to write, so a read-only transaction is held by the database twice (its mode and its login). When it is
	// nil, read-only work runs on Pool, in a read-only transaction.
	ReadPool *data.Pool
	// Clock tells the time of the events recorded for global work. Nil means the machine's clock.
	Clock clock.Clock
	// Recorder receives an event for every use of global work. Required: global work that leaves no trace is refused at
	// the start, not discovered later.
	Recorder Recorder
}

// Cell is one cell of the installation as the tenancy part sees it: its name, its database and where its global work is
// recorded. An Organization lives in exactly one cell, and a Cell holds no other cell's data, so nothing here assumes it is
// the only one. The Organizations and Scopes made by a Cell are tied to it: they run their work on its database.
type Cell struct {
	name     string
	pool     *data.Pool
	readPool *data.Pool
	clock    clock.Clock
	recorder Recorder
}

// New makes a Cell and refuses a configuration that lacks a part it cannot work without.
func New(cfg Config) (*Cell, error) {
	switch {
	case cfg.Pool == nil:
		return nil, ErrNoPool
	case cfg.Recorder == nil:
		return nil, ErrNoRecorder
	case cfg.Name == "":
		return nil, ErrNoCell
	case len(cfg.Name) > maxSlug || !wordsPattern.MatchString(cfg.Name):
		return nil, fmt.Errorf("%w: %q is not in the grammar of a name (lower-case words joined by hyphens, at most %d characters)", ErrNoCell, cfg.Name, maxSlug)
	}
	c := &Cell{name: cfg.Name, pool: cfg.Pool, readPool: cfg.ReadPool, clock: cfg.Clock, recorder: cfg.Recorder}
	if c.clock == nil {
		c.clock = clock.System()
	}
	return c, nil
}

// Name is the name of the cell.
func (c *Cell) Name() string { return c.name }

// poolFor is the pool a piece of work runs on: the read login's for read-only work when there is one.
func (c *Cell) poolFor(readOnly bool) *data.Pool {
	if readOnly && c.readPool != nil {
		return c.readPool
	}
	return c.pool
}

// organizationFrom turns a row of the table into an Organization of this cell, or says it lives elsewhere.
func (c *Cell) organizationFrom(row tenancydb.KernelOrganization) (Organization, error) {
	if row.HomeCell != c.name {
		return Organization{}, &NotHereError{HomeCell: row.HomeCell}
	}
	return Organization{cell: c, id: row.ID, slug: row.Slug, name: row.Name, state: State(row.State), createdAt: row.CreatedAt}, nil
}

// unbound runs fn in a transaction bound to no Organization, for the one table that is not behind the wall. It is for
// lookups and lifecycle steps; it leaves no event (the lookup is on the path of every request), so work that changes
// something goes through global instead.
func (c *Cell) unbound(ctx context.Context, readOnly bool, fn func(ctx context.Context, q *tenancydb.Queries) error) error {
	return c.poolFor(readOnly).InTx(ctx, data.TxOptions{Unbound: true, ReadOnly: readOnly}, func(ctx context.Context, tx data.DBTX) error {
		return fn(ctx, tenancydb.New(tx))
	})
}

// newOrganizationID makes the id of a new Organization: a UUIDv7.
func newOrganizationID() (uuid.UUID, error) { return uuid.NewV7() }
