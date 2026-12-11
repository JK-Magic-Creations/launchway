// Package tenancy is the kernel part that knows which Organization a piece of work belongs to and which cell it runs in. It
// owns the one door through which code reaches the rows of an Organization, so no statement can run without one.
//
// # The pieces
//
// A Cell is one cell of the installation: its name, its database pools and the place its global work is recorded. An
// Organization lives in exactly one cell, and a Cell serves only its own (the others answer ErrNotHere), so nothing here
// assumes it is the only cell. An Organization is a value that cannot be made outside this package: it comes from a lookup
// (Cell.GetByID, Cell.GetBySlug, Cell.Create) or from the identity seam (Cell.ForPrincipal, which takes the Organization a
// verified principal belongs to). An id is not an Organization.
//
// A Scope is what a piece of work acts on; today it is an Organization (OrgScope). It is built so that a narrower scope, a
// project, can be added without breaking a caller: Scope is a struct with unexported fields, callers only pass it along and
// call Scope.Organization, so a project field and a ProjectScope(Organization, project) constructor that checks the project
// belongs to the Organization can be added beside the Organization. Only Organization is built.
//
// # The door
//
// InOrg(ctx, scope, opts, fn) is the one way code outside this package runs statements on an Organization's tables. fn is
// given a Tx, the handle generated queries take, in a transaction that was asserted unbound, bound to the Organization
// of the scope by one generated query, checked again just before the commit, and, for a write, protected against a
// suspension or deletion that starts while it runs. The rule for each state is in the table below; the wall itself (a
// row-level policy on every table with the org_id column) is what shows the function only that Organization's rows.
//
//	state       InOrg read-only      InOrg read-write
//	active      served               served
//	suspended   served               refused (ErrSuspended)
//	deleting    refused (ErrGone)    refused (ErrGone)
//	deleted     refused (ErrGone)    refused (ErrGone)
//
// Read-only work runs on the cell's read login when the cell was given a pool for it, and in a read-only transaction
// either way.
//
// # Scope is a parameter, never read from the context
//
// A function that works for an Organization takes a Scope as a parameter, explicitly. The context carries the
// Organization's id (WithScope, OrganizationIDFromContext) so a log line or an audit record can say whom the work was for,
// and for nothing else: whoever called wrote it, nothing checked it, and nothing turns the id back into a Scope. An
// architecture rule (scope-from-context in quality/rules.json) allows OrganizationIDFromContext only in this package, the
// observability part, the events part and the test helpers.
//
// # Global work
//
// Global(ctx, cell, reason, fn) runs a transaction bound to no Organization, for the few operations that belong to the
// installation as a whole: making an Organization, listing them for an operator, sweeping the rows of a deleted one. It
// sees no row of any walled table and cannot write one; what it reaches is the table of Organizations and the catalogue.
// Every use records two events (began, ended) through the Recorder the cell was given, and refuses to run if the first
// cannot be recorded. An architecture rule (global-work) allows the call only from a short pinned list of kernel packages.
//
// # Deletion
//
// Deleting an Organization is a state change followed by a batched sweep, never a cascade: BeginDeletion moves it to
// deleting (it stops being served at once, after the writes already running have finished), the sweep removes its rows
// table after table, in batches by (org_id, id), the tables found from the catalogue, and the Organization's own row goes to
// deleted last. See Sweep.
package tenancy
