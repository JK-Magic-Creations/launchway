// Package admin is the part of the tenancy part that can name any Organization: make one, look one up, change its state,
// list them, set its limits, sweep its rows, and do work bound to none. A module must not import it. An Organization or a
// Scope that a module holds was handed to it by the kernel's request path, which is the only caller of this package
// besides the wiring and the tests; an architecture rule (tenancy-admin in quality/rules.json) keeps the list of importers
// pinned, and a fixture refuses a module that calls each of these.
//
// A Cell is one cell of the installation: its name, its database pools and the trail of its global work. An
// Organization lives in exactly one cell and a Cell serves only its own (the others answer ErrNotHere).
package admin

import (
	"context"

	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/internal/core"
)

// Cell is one cell of the installation as the tenancy part sees it.
type Cell = core.Cell

// A Cell is what a part that takes part in deletions is given to ask whether it is listed.
var _ tenancy.Participants = (*Cell)(nil)

// Config is what a Cell is made from.
type Config = core.Config

// Principal is what the identity part gives the tenancy part once it has verified a caller.
type Principal = core.Principal

// CreateParams says what Create makes.
type CreateParams = core.CreateParams

// Also is work in the transaction of a step of an Organization's life; see core.Also.
type Also = core.Also

// ListParams says which page of Organizations List returns.
type ListParams = core.ListParams

// Page is one page of Organizations.
type Page = core.Page

// Page sizes of List.
const (
	DefaultPageSize = core.DefaultPageSize
	MaxPageSize     = core.MaxPageSize
)

// Table is a table of the database as the sweep and the wall suite see it.
type Table = core.Table

// SweepOptions says how much one call of Sweep does.
type SweepOptions = core.SweepOptions

// SweepResult is what one call of Sweep did.
type SweepResult = core.SweepResult

// TrailEntry is one record of the installation's trail as it is read back.
type TrailEntry = core.TrailEntry

// New makes a Cell and refuses a configuration that lacks a part it cannot work without.
func New(cfg Config) (*Cell, error) { return core.New(cfg) }

// OrgScope is the Scope of a whole Organization. Only code that may name an Organization can make one.
func OrgScope(o tenancy.Organization) tenancy.Scope { return core.OrgScope(o) }

// Global runs fn in a transaction that is bound to no Organization and records why; see core.Global.
func Global(ctx context.Context, cell *Cell, reason string, fn func(ctx context.Context, tx data.DBTX) error) error {
	return core.Global(ctx, cell, reason, fn)
}

// Operate runs fn in a transaction bound to the Organization of the scope that may write while it is suspended, for the kernel's
// own record of what was refused there; see core.Operate. Only the API part's door calls it (rule global-work).
func Operate(ctx context.Context, scope tenancy.Scope, opts tenancy.Options, fn func(ctx context.Context, tx tenancy.Tx) error) error {
	return core.Operate(ctx, scope, opts, fn)
}

// Housekeep runs fn in a transaction that is bound to no Organization and records nothing, for the installation's own repeated
// bookkeeping; see core.Housekeep.
func Housekeep(ctx context.Context, cell *Cell, fn func(ctx context.Context, tx data.DBTX) error) error {
	return core.Housekeep(ctx, cell, fn)
}

// ReadGlobal runs fn in a read-only transaction that is bound to no Organization and records no entry; see core.ReadGlobal.
func ReadGlobal(ctx context.Context, cell *Cell, fn func(ctx context.Context, tx data.DBTX) error) error {
	return core.ReadGlobal(ctx, cell, fn)
}

// ValidateSlug says why a slug is refused.
func ValidateSlug(slug string) error { return core.ValidateSlug(slug) }

// CannotBeSlug says that no Organization can hold the word, because it breaks the slug grammar or the kernel reserves it. A part
// that keeps a word for its own addresses asks this at start.
func CannotBeSlug(word string) bool { return core.CannotBeSlug(word) }

// CanStep says whether the line of states allows going from one to the other.
func CanStep(from, to tenancy.State) bool { return core.CanStep(from, to) }

// States lists the states.
func States() []tenancy.State { return core.States() }

// CreateKeyTTL is how long an idempotency key is remembered.
const CreateKeyTTL = core.CreateKeyTTL

// The errors only an operator meets.
const (
	ErrNoPool         = core.ErrNoPool
	ErrNoCell         = core.ErrNoCell
	ErrNoClock        = core.ErrNoClock
	ErrNoIDColumn     = core.ErrNoIDColumn
	ErrInvalidSlug    = core.ErrInvalidSlug
	ErrReservedSlug   = core.ErrReservedSlug
	ErrInvalidKey     = core.ErrInvalidKey
	ErrNoReason       = core.ErrNoReason
	ErrBadParticipant = core.ErrBadParticipant
	// ErrNotOperator is global work asked for by an actor that is neither the system nor an operator.
	ErrNotOperator = core.ErrNotOperator
	// ErrParticipantMissing is the sweep of an Organization whose deletion recorded a participant this server lacks.
	ErrParticipantMissing = core.ErrParticipantMissing
	// ErrTrailHasNoMonth is global work that records, refused because the installation's trail has no partition for this month.
	ErrTrailHasNoMonth = core.ErrTrailHasNoMonth
	// ErrNoErasePool is a sweep that found ledger rows of the Organization on a cell with no pool on the erase login, or a cell
	// given a pool for it that does not connect as the erase login.
	ErrNoErasePool = core.ErrNoErasePool
	// ErrCannotSweep is a sweep refused because a table of Organizations is one the application login may not delete from
	// and is not a table that only grows.
	ErrCannotSweep = core.ErrCannotSweep
	// ErrNoSettingRule is a cell made with no rule for the settings of modules, asked to write one.
	ErrNoSettingRule = core.ErrNoSettingRule
)

// LeftoverSetting is a value an Organization holds for a setting that the cell's rule does not declare.
type LeftoverSetting = core.LeftoverSetting

// LeftoverScan is what the search for such values found, and whether it looked at everything.
type LeftoverScan = core.LeftoverScan

// SettingRule says whether a value is one an Organization may be given for a setting of a module (module.Set is one).
type SettingRule = core.SettingRule
