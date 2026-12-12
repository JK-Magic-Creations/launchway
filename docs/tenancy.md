# Tenancy

An Organization is the unit that owns data. Everything a customer makes belongs to one Organization, and no Organization
can see or change another's rows. This page says how that is kept, what a module does to take part, and what it can
never do.

## What an Organization is

A row in `kernel.organizations`, with an id, a slug (the short name in addresses), a display name, a state and the cell
that holds it. The table is global: it is the one place that is not behind the wall, so the kernel can find an
Organization before it knows whose data to open.

The state moves along one line and never back, except between active and suspended:

- active: normal. Reads and writes work.
- suspended: reads work, writes are refused. Resuming makes it active again.
- deleting: nothing works for modules. Only the sweep touches it.
- deleted: the data is gone; the row stays as a record.

The line is enforced twice, in the database (a CHECK on the pair of old and new state) and in the code, so a stray
statement cannot jump a step.

## How a module gets a transaction

A module never opens a transaction itself. It is handed one, bound to one Organization:

    err := tenancy.InOrg(ctx, scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
        _, err := notesdb.New(tx).AddNote(ctx, notesdb.AddNoteParams{...})
        return err
    })

InOrg checks that the session is not already bound, binds it to the Organization of the scope, locks the
Organization's state row so it cannot change under the work, refuses writes when the state is suspended or deleting,
runs the function, and always runs the check that the binding is still the same before it commits. A read-only
transaction uses the read login's pool when there is one.

The scope is a value only the kernel can make. A module receives it from the caller and must take it as a parameter,
so a function that forgets it does not compile. The Organization id is also put in the context, but only for log lines:
no check ever reads it from there.

## What a module can never do, and what stops it

- See another Organization's rows: every walled table has row-level security keyed to the bound Organization, and the
  application login cannot turn it off.
- Insert a row with another Organization's id: the wall's WITH CHECK refuses it.
- Move a row to another Organization: the same check refuses the update.
- Forget the scope: it does not compile.
- Write while the Organization is suspended or deleting: InOrg refuses before the function runs.
- Read the Organizations table or any kernel table in its own queries: the query check refuses it.
- Run outside any Organization: only a short pinned list of kernel packages may call `tenancy.Global`, an architecture
  rule enforces the list, and Global sees zero rows of walled tables whatever it asks.

## How deletion works

Deleting is a state change, then a sweep. `BeginDeletion` moves the Organization to deleting at once, which stops all
module work. `Sweep` then removes its rows a batch at a time, table by table, found from the catalogue, so a new
walled table is swept the day its migration runs. It can stop and be called again. Only when a whole pass removes
nothing does the Organization's own row move to deleted. A job will call Sweep on a schedule.

## Limits

`kernel.organization_limits` holds a number per Organization per named limit (running jobs, storage, requests per
minute). A name with no row has its default. The limits are settings with visible values and nothing enforces them yet.

## Add a walled table, step by step

The example module under `internal/testlib/wall/example` is the model.

1. Write a migration that makes the table with an `org_id uuid NOT NULL` column and an `id uuid NOT NULL` column, a
   primary key of `(org_id, id)`, and no foreign key to the Organizations table. Finish with
   `SELECT kernel.wall('schema.table');`.
2. Write the queries in `queries/*.sql`. Every one filters on `org_id`, and every insert sets it.
3. Run `make generate`.
4. Write the module's functions so each takes a `tenancy.Scope` as its second parameter and runs its queries inside
   `tenancy.InOrg`.
5. Run the wall suite on the module (see `wall_test.go` in the example). It finds the table in the catalogue, runs every
   generated query as Organization A with B's ids, and fails on any leak. A module that fails it is not finished.
6. Run `make check`.

## Packages

`kernel/tenancy` is what a module sees: `InOrg`, the scope it was handed, `Limit`, and the answer helpers. It has no way
to name an arbitrary Organization. `kernel/tenancy/admin` holds creating, listing, stepping, sweeping, `OrgScope` and
`Global`; only the pinned importers (api, access, jobs, cmd wiring, testlib) may import it, and the `tenancy-admin` rule
refuses any module that does.

## Nesting

`InOrg` inside `InOrg` returns `ErrNested` instead of waiting for a second connection (a pool of N with N callers would
hang). Pass the inner function the transaction you already have; do narrower work through `WithScope`.

## Rules the database holds

- The line of states is a trigger on the organizations table: a step the line does not allow fails for the owner and the
  application login alike.
- `sweep_batch` checks the state is `deleting` and holds the exclusive lock.
- Writers take a shared advisory lock per Organization inside `bind_for_write`; a state change or a sweep takes the
  exclusive one. At repeatable read and serializable the writer takes FOR SHARE so a stale snapshot fails with a
  serialization failure rather than writing after deletion began.
- Create keys are per principal, expire after 24 hours (`ClearExpiredCreateKeys`), and are cleared when deletion begins.
  A `deleted` row stays: its slug stays taken. Reserved words live in a table.
- Audit events are written to `audit_outbox` in the same transaction as the change; a reader drains it in id order.
- Every walled table has an `id uuid` key column (migration check), and listings use per-state queries over a partial
  index, shown by a generic-plan EXPLAIN test at 200,000 rows.

## The wall suite

A package that registers module migrations must have a test calling `wall.Run` (rule `wall-tested`). The suite checks
tables, unbound visibility, reads and writes with the other Organization's values, aggregates, and unique constraints. A
query it cannot call is a finding unless the module supplies values through `Tune`.

It also reads and writes every table as the owner login, which owns the tables (every attempt is rolled back). Row-level
security is forced, so the policy applies to the owner as to everyone. The suite checks that, per table found in the
catalogue, so a table added later is covered without a line of test code: with the owner bound to no Organization, a
SELECT returns no row, a DELETE and an UPDATE change none (or are refused) and an INSERT is refused; bound to Organization
A, a SELECT returns exactly A's rows, an INSERT of a row of Organization B is refused, and so is an UPDATE that moves a
row of A to B. A table where the owner gets more is a finding of kind `owner-reaches-wall`, and its detail says which of
those checks it failed.

What this does and does not limit: the migration runner refuses an owner login that can switch row-level security off
(superuser, BYPASSRLS, replication, or membership of such a role or of a predefined role that reaches the server; see
[the data layer](data.md)), and it does so at the start of a run, before anything is changed. That stops a migration from
reading or writing across Organizations by accident. It is not a limit on what the owner can do with DDL: the owner owns
the tables and could write `ALTER TABLE ... NO FORCE ROW LEVEL SECURITY` or `DROP POLICY`. What refuses that is the
migration check, which allows no policy statement and no change to row-level security in a migration (the wall function
is the only way a table gets its policy) and compares every table's policy with the wall's, to the letter. Setting
`row_security = off` does not help the owner either: the database raises an error for a table with a policy instead of
returning rows, and a test shows it.

The migrations 0002 to 0004 were edited in place because the branch was never merged.
