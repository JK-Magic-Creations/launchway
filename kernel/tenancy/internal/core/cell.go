package core

import (
	"context"
	"fmt"
	"slices"
	"sync"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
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
	// nil, read-only work runs on Pool, in a read-only transaction. The start of a deletion does not use it: what a
	// participant reads there runs on Pool, read-only, so it sees everything committed before the lock was taken even
	// when the read login connects to a copy that lags behind.
	ReadPool *data.Pool
	// Clock tells the time of the entries recorded for global work and of the expiry of idempotency keys. It is required:
	// the real clock is chosen where the program is wired.
	Clock clock.Clock
	// Participants are the parts that keep something of an Organization outside its rows, in the order they erase it (see
	// Participant). A server whose parts keep such things and that leaves one out deletes Organizations and leaves those
	// things behind, so the list is made where the program is wired, beside the parts themselves.
	Participants []Participant
	// ErasePool, when set, connects as the erase login (data.OpenErase), for one piece of work only: the sweep of an
	// Organization that is being deleted removes its rows from the ledger, the tables that only grow and that no other login
	// may delete from (data.AppendOnly, the ones marked erased). Without it a sweep that finds such rows stops with
	// ErrNoErasePool before the deletion is finished, so a deleted Organization never keeps a row.
	ErasePool *data.Pool
	// CellRecorder writes the installation's trail of global work. When it is nil the cell writes its own entries to
	// kernel.cell_entries, in the transaction of the work.
	CellRecorder CellRecorder
	// Settings checks a value for a setting of a module before the cell writes one (SetModuleSetting): the program's set of
	// modules. A cell with none writes no such value (ErrNoSettingRule).
	Settings SettingRule
}

// Cell is one cell of the installation as the tenancy part sees it: its name and its database. Its global work is recorded in
// the installation's trail (kernel.cell_entries) by the transactions that do it (see CellRecorder). An Organization lives in exactly one cell, and a Cell holds no other cell's data, so nothing here assumes it is
// the only one. The Organizations and Scopes made by a Cell are tied to it: they run their work on its database.
type Cell struct {
	name     string
	pool     *data.Pool
	readPool *data.Pool
	// ledger erases the ledger of an Organization being deleted (ledgererase.go): the one place that knows which login does it.
	ledger ledgerEraser
	clock  clock.Clock
	// participants are asked before a deletion begins and before its sweep deletes a row. The list never changes.
	participants []Participant
	// starting holds the one start of a deletion of this process that is asking its participants: the start holds a
	// connection while a participant takes a second, so starts side by side could each hold one and wait for ever for the
	// next.
	starting chan struct{}
	recorder CellRecorder
	settings SettingRule
	// scanPage, when set, replaces defaultScanPage: how many rows one statement of the search for left-over settings reads (a test's).
	scanPage int32

	reserved sync.Mutex // guards reservedDone
	// reservedDone is true once the kernel's reserved words are in the table.
	reservedDone bool
}

// New makes a Cell and refuses a configuration that lacks a part it cannot work without.
func New(cfg Config) (*Cell, error) {
	switch {
	case cfg.Pool == nil:
		return nil, ErrNoPool
	case cfg.Name == "":
		return nil, ErrNoCell
	case len(cfg.Name) > maxSlug || !wordsPattern.MatchString(cfg.Name):
		return nil, fmt.Errorf("%w: %q is not in the grammar of a name (lower-case words joined by hyphens, at most %d characters)", ErrNoCell, cfg.Name, maxSlug)
	case cfg.Clock == nil:
		return nil, ErrNoClock
	}
	ledger, err := newLedgerEraser(cfg)
	if err != nil {
		return nil, err
	}
	if err := checkParticipants(cfg.Participants); err != nil {
		return nil, err
	}
	recorder := cfg.CellRecorder
	if recorder == nil {
		recorder = cellWriter{newID: uuid.NewV7}
	}
	return &Cell{name: cfg.Name, pool: cfg.Pool, readPool: cfg.ReadPool, ledger: ledger, clock: cfg.Clock, participants: slices.Clone(cfg.Participants),
		starting: make(chan struct{}, 1), recorder: recorder, settings: cfg.Settings}, nil
}

// Name is the name of the cell.
func (c *Cell) Name() string { return c.name }

// poolFor is the pool a piece of work runs on: the read login's for read-only work when there is one, except for what a
// participant reads while a deletion starts (see refusing).
func (c *Cell) poolFor(ctx context.Context, readOnly bool) *data.Pool {
	if readOnly && c.readPool != nil && !refusing(ctx) {
		return c.readPool
	}
	return c.pool
}

// organizationFrom turns a row of the table into an Organization of this cell, or says it lives elsewhere.
func (c *Cell) organizationFrom(row tenancydb.KernelOrganization) (Organization, error) {
	if row.HomeCell != c.name {
		return Organization{}, &NotHereError{HomeCell: row.HomeCell}
	}
	return Organization{cell: c, id: row.ID, slug: row.Slug, state: State(row.State), createdAt: row.CreatedAt}, nil
}

// unbound runs fn in a transaction bound to no Organization, for the one table that is not behind the wall. It is for
// lookups and lifecycle steps; it leaves no entry (the lookup is on the path of every request), so work that changes
// something goes through global instead.
func (c *Cell) unbound(ctx context.Context, readOnly bool, fn func(ctx context.Context, q *tenancydb.Queries) error) error {
	return c.poolFor(ctx, readOnly).InTx(ctx, data.TxOptions{Unbound: true, ReadOnly: readOnly}, func(ctx context.Context, tx data.DBTX) error {
		return fn(ctx, tenancydb.New(tx))
	})
}

// newOrganizationID makes the id of a new Organization: a UUIDv7.
func newOrganizationID() (uuid.UUID, error) { return uuid.NewV7() }
