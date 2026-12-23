// Package tenancy is what a module sees of the tenancy part: the one door, InOrg, through which code reaches the rows of
// an Organization, and the few values that go with it. A module is handed a Scope by the kernel's request path and passes it
// to InOrg; it cannot make an Organization, open another one, change one or delete one, because everything that can name an
// arbitrary Organization lives in the package kernel/tenancy/admin, which an architecture rule (tenancy-admin) keeps out
// of every module.
//
// # The door
//
// InOrg(ctx, scope, opts, fn) runs fn in a transaction that was asserted unbound, bound to the Organization of the scope by
// one generated query, checked again just before the commit, and, for a write, protected against a suspension or deletion
// that starts while it runs. The wall itself (a row-level policy on every table with the org_id column) shows fn only that
// Organization's rows.
//
//	state       InOrg read-only      InOrg read-write
//	active      served               served
//	suspended   served               refused (ErrSuspended)
//	deleting    refused (ErrGone)    refused (ErrGone)
//	deleted     refused (ErrGone)    refused (ErrGone)
//
// InOrg does not nest: a call made inside fn, for the same Organization or another, fails with ErrNested, because the
// inner call would need a second connection while the first is held (a pool of four with four callers would wait on itself
// for ever) and two bindings in one piece of work have no meaning. Work that spans steps is done in one fn, or as sequential
// InOrg calls that each finish before the next begins.
//
// ErrNested is found through the context fn is given, so a call that uses another context (the caller's, captured by the
// closure, or a fresh one) is not seen: Go has no per-goroutine state to find it by. Two things hold the rest. The
// architecture rule door-context refuses a function given to InOrg that names a context declared outside it or makes a
// root one, and a transaction waits only the pool's AcquireTimeout for a connection and then fails with
// data.ErrPoolExhausted, so such a call cannot wait for ever.
//
// # Scope is a parameter, never read from the context
//
// A function that works for an Organization takes a Scope as a parameter, explicitly. The context carries the
// Organization's id (WithScope, OrganizationIDFromContext) so a log line or an audit record can say whom the work was for,
// and for nothing else: whoever called wrote it, nothing checked it, and nothing turns the id back into a Scope. An
// architecture rule (scope-from-context in quality/rules.json) allows OrganizationIDFromContext only in the tenancy part,
// the observability part, the events part and the test helpers.
//
// # Narrower scopes
//
// A Scope is what a piece of work acts on; today it is an Organization. It is a struct with unexported fields, so a narrower
// scope, a project, is added without breaking a caller: a field beside the Organization and a constructor in the admin
// package that checks the project belongs to the Organization. Callers only pass a Scope along and call
// Scope.Organization. Nothing builds the narrower scope yet.
package tenancy

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/internal/core"
)

// Organization is a verified Organization of one cell, as a module sees it: a name, a slug, a state and an id. A module
// cannot make one; it receives the Scope of the Organization it works for.
type Organization = core.Organization

// TrailEntry is one entry of the installation's trail as it is read back.
type TrailEntry = core.TrailEntry

// TrailQuery asks for one page of the installation's trail, newest first; TrailPage is the page.
type TrailQuery = core.TrailQuery

// TrailPage is one page of the installation's trail.
type TrailPage = core.TrailPage

// TrailKind is a kind of entry of the installation's trail and the sentence that explains it.
type TrailKind = core.TrailKind

// TrailKinds are the kinds of entry the tenancy part writes to the installation's trail.
func TrailKinds() []TrailKind { return core.TrailKinds() }

// MaxTrailMonths is the most months one read of the installation's trail walks.
const MaxTrailMonths = core.MaxTrailMonths

// TrailMonth is one month of a read of the installation's trail.
type TrailMonth = core.TrailMonth

// TrailPosition is where an entry of the installation's trail stands in its order.
type TrailPosition = core.TrailPosition

// InstallationTrail reads the installation's trail for an operator. A Cell is one (kernel/tenancy/admin); the server's wiring
// hands it to the part that serves the reads, which cannot name a Cell. Every read is recorded in the trail itself, in the
// operator's name, and refused to any other actor (ErrNotOperator).
type InstallationTrail interface {
	ReadTrail(ctx context.Context, q TrailQuery) (TrailPage, error)
	TrailEntryByID(ctx context.Context, id uuid.UUID, months []TrailMonth) (TrailEntry, error)
}

// CellEntry is one record of the installation's own work, kept in its own trail and not in any Organization's ledger.
type CellEntry = core.CellEntry

// CellRecorder writes the installation's trail in the transaction of the work it records.
type CellRecorder = core.CellRecorder

// CellCaller is who asked for a piece of the installation's work, as its trail names them; see core.Caller.
type CellCaller = core.Caller

// WithCellCaller returns a context that names who asks for the installation's work. Only the records part calls it, from
// entry.WithActor and entry.WithCall (rule cell-caller), so the trail names the caller the ledger names.
func WithCellCaller(ctx context.Context, c CellCaller) context.Context {
	return core.WithCaller(ctx, c)
}

// Scope is what a piece of work acts on, and the one thing InOrg asks for.
type Scope = core.Scope

// Tx is the handle a function run by InOrg is given: the methods the queries generated by sqlc need.
type Tx = core.Tx

// HoldToIndexes holds the planner of the transaction to walks of indexes for the reads that follow; see core.HoldToIndexes.
// It returns the time before which the entries are settled: entries stamped before it are final in order and membership.
func HoldToIndexes(ctx context.Context, tx Tx) (time.Time, error) { return core.HoldToIndexes(ctx, tx) }

// SettleAfter is how long after its time an entry is settled: the longest transaction of the logins that write the ledger, and a
// margin (data.SettleAfter).
const SettleAfter = core.SettleAfter

// Options says how InOrg runs a function.
type Options = core.Options

// Isolation is how much a transaction sees of the others running beside it.
type Isolation = core.Isolation

// The isolation levels.
const (
	ReadCommitted  = core.ReadCommitted
	RepeatableRead = core.RepeatableRead
	Serializable   = core.Serializable
)

// State is where an Organization is on the line of its life.
type State = core.State

// The states.
const (
	Active    = core.Active
	Suspended = core.Suspended
	Deleting  = core.Deleting
	Deleted   = core.Deleted
)

// Participant is a part that keeps something of an Organization outside its rows; see core.Participant. A cell is made with
// its participants, asks each before the deletion of an Organization begins, and has each erase what it keeps before the
// sweep deletes a row.
type Participant = core.Participant

// Participants is what a part that takes part in deletions is given of its cell, to ask whether the cell lists its participant: the
// cell (admin.Cell) has it. A part that keeps something outside the rows refuses to start when the cell does not list it.
type Participants interface {
	Participates(name string) bool
}

// First is what a participant also implements when it must erase before every other (an Organization's keys); a cell refuses a
// list where it is not the first. See core.First.
type First = core.First

// FirstName is the name of the participant that destroys an Organization's keys: one so named is held to the first place, however
// it is wrapped.
const FirstName = core.FirstName

// Erasure is what a participant is handed to erase what it keeps of one Organization being deleted; see core.Erasure.
type Erasure = core.Erasure

// Finisher is what a participant also implements to be told, after the sweep, that an Organization is deleted; see
// core.Finisher.
type Finisher = core.Finisher

// Refused is how a participant refuses the deletion of an Organization: its Refuse returns Refused(reason). Any other
// error is a failure to answer, not a refusal.
func Refused(reason error) error { return core.Refused(reason) }

// NotHereError is ErrNotHere with the name of the cell the Organization lives in.
type NotHereError = core.NotHereError

// LimitKey names a limit of an Organization.
type LimitKey = core.LimitKey

// The limits.
const (
	LimitRunningJobs       = core.LimitRunningJobs
	LimitStorageBytes      = core.LimitStorageBytes
	LimitRequestsPerMinute = core.LimitRequestsPerMinute
)

// LimitKeys lists the limits.
func LimitKeys() []LimitKey { return core.LimitKeys() }

// InOrg is the door; see the package documentation.
func InOrg(ctx context.Context, scope Scope, opts Options, fn func(ctx context.Context, tx Tx) error) error {
	return core.InOrg(ctx, scope, opts, fn)
}

// ReadOrg is InOrg for a command of the host that reports on Organizations one after another: always a READ ONLY transaction, so PostgreSQL
// refuses every change made through it, with the wall as it is in InOrg (one Organization, its rows alone). It has no unit of work around it,
// so only the report commands of the server program may call it (rule org-read); a handler and a module read in their unit.
func ReadOrg(ctx context.Context, scope Scope, fn func(ctx context.Context, tx Tx) error) error {
	return core.InOrg(ctx, scope, Options{ReadOnly: true}, fn)
}

// Limit reads the amount of a limit for the Organization of the scope, in the transaction the caller is already in: the
// Organization's own amount if the operator set one, else the default. Nothing enforces a limit here; the parts that use a
// resource ask, and decide. Errors: ErrInvalidLimit, ErrNoScope.
func Limit(ctx context.Context, tx Tx, scope Scope, key LimitKey) (int64, error) {
	return core.Limit(ctx, tx, scope, key)
}

// ModuleSetting reads the Organization's own value for a setting of a module, in the transaction the caller is already in: the
// value and true if the operator gave one, else false. The kernel's settings of modules read it (module.Settings, through the
// unit of work); a module does not name it. Errors: ErrNoScope.
func ModuleSetting(ctx context.Context, tx Tx, scope Scope, module, name string) (string, bool, error) {
	return core.ModuleSetting(ctx, tx, scope, module, name)
}

// WithScope returns a context that carries the id of the scope's Organization, for logs and audit only.
func WithScope(ctx context.Context, scope Scope) context.Context { return core.WithScope(ctx, scope) }

// OrganizationIDFromContext returns the id a context was marked with. For logging and audit only: never for authorisation.
func OrganizationIDFromContext(ctx context.Context) (uuid.UUID, bool) {
	return core.OrganizationIDFromContext(ctx)
}

// ReadsCommitted says the context is one InOrg gave to a function that runs at ReadCommitted, where each statement sees everything
// committed before it began; see core.ReadsCommitted.
func ReadsCommitted(ctx context.Context) bool { return core.ReadsCommitted(ctx) }

// IsNoRows reports whether a query that must return one row returned none.
func IsNoRows(err error) bool { return core.IsNoRows(err) }

// IsIdleInTransaction reports whether the database ended a transaction because it sat idle longer than the pool allows.
func IsIdleInTransaction(err error) bool { return core.IsIdleInTransaction(err) }

// IsDuplicate reports whether the database refused a row because a unique index or constraint already holds it.
func IsDuplicate(err error) bool { return core.IsDuplicate(err) }

// IsRefusedValue reports whether the database refused a row because a CHECK or a NOT NULL says its values are not allowed.
func IsRefusedValue(err error) bool { return core.IsRefusedValue(err) }

// IsWallViolation reports whether the database refused a write by a row-level security policy.
func IsWallViolation(err error) bool { return core.IsWallViolation(err) }

// Inside says whether a transaction of the door is open in this context: another cannot be opened (ErrNested).
func Inside(ctx context.Context) bool { return core.Inside(ctx) }

// IsNoPartition reports whether the database refused a row because no partition of its table takes it (the months ahead ran
// out): the server's fault, never a refused value.
func IsNoPartition(err error) bool { return core.IsNoPartition(err) }

// IsViolation reports whether the database refused a statement because it broke one of its rules, as against a lost connection,
// a time-out or a cancelled context.
func IsViolation(err error) bool { return core.IsViolation(err) }

// Err is the type of the errors of this part a module can meet.
type Err = core.Err

// The errors a module can meet. Match them with errors.Is; the text is for people and never read.
const (
	ErrNotFound          = core.ErrNotFound
	ErrConflict          = core.ErrConflict
	ErrInvalidState      = core.ErrInvalidState
	ErrNoScope           = core.ErrNoScope
	ErrSuspended         = core.ErrSuspended
	ErrGone              = core.ErrGone
	ErrNotHere           = core.ErrNotHere
	ErrWrongOrganization = core.ErrWrongOrganization
	ErrInvalidLimit      = core.ErrInvalidLimit
	// ErrInvalidSetting is a value for a setting of a module that its declaration refuses.
	ErrInvalidSetting  = core.ErrInvalidSetting
	ErrNested          = core.ErrNested
	ErrDeletionRefused = core.ErrDeletionRefused
	// ErrNotOperator is a read of the installation's trail, or other work on the installation, asked for by an actor that is not
	// an operator (or, for work, the system).
	ErrNotOperator = core.ErrNotOperator
	// ErrInvalidTrailQuery is a read of the installation's trail with no window or a page size out of bounds.
	ErrInvalidTrailQuery = core.ErrInvalidTrailQuery
)

// IsBusy reports whether the work was refused for want of a connection or a lock, or because the caller's context ended:
// nothing was done, and trying again later may work.
func IsBusy(err error) bool { return core.IsBusy(err) }

// Unrecorded says whether err is the database's refusal of the commit of a unit of work that wrote a row behind the wall that
// needs an entry and recorded none, and the tables it wrote.
func Unrecorded(err error) (tables []string, ok bool) { return core.Unrecorded(err) }

// CheckedUnit says whether tx is the transaction of the function ctx was given to, bound with the check at commit on
// (Options.Unit): a unit of work begins only on one.
func CheckedUnit(ctx context.Context, tx Tx) bool { return core.CheckedUnit(ctx, tx) }

// IsTimeout reports whether a statement or the caller's deadline ran out.
func IsTimeout(err error) bool { return core.IsTimeout(err) }

// RunAgain is what a kernel part returns when a concurrent unit of work passed this one and it has to run again;
// IsConflicting matches it.
func RunAgain(why string) error { return core.RunAgain(why) }

// IsConflicting reports whether the transaction kept failing against concurrent ones until its retries were used up.
func IsConflicting(err error) bool { return core.IsConflicting(err) }

// IsOutcomeUnknown reports whether the commit did not answer: the work may or may not have been done.
func IsOutcomeUnknown(err error) bool { return core.IsOutcomeUnknown(err) }

// WallTrigger is one trigger kernel.wall gives a table behind the wall, as the database prints it.
type WallTrigger = core.WallTrigger

// WallTriggers are the triggers kernel.wall gives a table behind the wall (data.WallTriggers), RecordMark the ledger's trigger of the
// record and KernelSchema.UnitFunctions the bodies of the functions of the check at commit: what the kernel's start-up check (kernel/work)
// compares the database with. The kernel's own; no module names them.
func WallTriggers(table, root string, leaf bool) []WallTrigger {
	return core.WallTriggers(table, root, leaf)
}

// TriggerDigest is the digest the check at commit of a table behind the wall is held to (data.TriggerDigest).
func TriggerDigest(printed, table, root string) string {
	return core.TriggerDigest(printed, table, root)
}

// RecordMark is the ledger's trigger of the record (data.RecordMark).
const RecordMark = core.RecordMark

// WallPolicy is the one policy of a table behind the wall (data.WallPolicy), and KernelTriggers the kernel's own triggers besides
// those of the wall (data.KernelTriggers), for the start-up check.
func WallPolicy(table string) string { return core.WallPolicy(table) }

// KernelTriggers is data.KernelTriggers.
func KernelTriggers() []string { return core.KernelTriggers() }

// KernelSchema is the kernel's own migrations the database has applied and those it has not (data.KernelSchema): the triggers and
// the functions of the check at commit the start-up check expects are the ones the applied migrations made.
type KernelSchema = core.KernelSchema

// KernelSchemaOf is data.KernelSchemaOf.
func KernelSchemaOf(recorded []int32) (KernelSchema, error) { return core.KernelSchemaOf(recorded) }

// HoldToIndexesBriefly is HoldToIndexes for a transaction whose later statements are not the reader's: the hold lasts until the
// function it returns is called, which puts the planner's settings back and keeps the transaction alive past a statement that
// failed (data.HoldToIndexesBriefly).
func HoldToIndexesBriefly(ctx context.Context, tx Tx, timeout time.Duration) (time.Time, func(context.Context) error, error) {
	return core.HoldToIndexesBriefly(ctx, tx, timeout)
}

// Cleanup is the context of a clean-up that must run when the caller's context has ended (the release of a savepoint a read took):
// the caller's values, none of its cancellation, and a short deadline of its own. The caller stops it when the clean-up is done.
func Cleanup(ctx context.Context) (context.Context, context.CancelFunc) { return core.Cleanup(ctx) }

// Lend runs a call with the transaction lent to it for that call alone, each statement and the call bounded by the timeout: see
// data.Lend.
func Lend(ctx context.Context, tx Tx, timeout time.Duration, call func(context.Context, Tx) error) error {
	return core.Lend(ctx, tx, timeout, call)
}

// ErrLentClosed means a transaction lent for one call was used after the call.
const ErrLentClosed = core.ErrLentClosed

// StatementTimedOut says whether a statement was ended by the statement timeout, as the driver reported it mid-transaction.
func StatementTimedOut(err error) bool { return core.StatementTimedOut(err) }
