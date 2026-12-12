# The tenancy API

<Status s="review" />

This describes the tenancy part as written on its branch. It is not on the main branch yet, and names can change before it is. How the wall works is explained in [the wall](../learn/organizations-and-the-wall.md).

## For a module

| Name | What it does |
|---|---|
| `InOrg(ctx, scope, options, function)` | Runs the function in a transaction bound to the Organization of the scope. It checks that the session is not already bound, locks the Organization's state row, refuses writes when the Organization is suspended or deleting, runs the function, and checks before commit that the binding is unchanged. A read-only transaction uses the read login's pool when there is one. |
| `Scope` | A value only the kernel can make. A module receives it and must take it as a parameter. |
| `Limit` | The number set for this Organization under a named limit, or the default. |
| `ErrNested` | Returned by `InOrg` inside `InOrg`, instead of waiting for a second connection. Pass the inner function the transaction you already have. |

The Organization id is also put in the context, for log lines only. No check reads it from there.

## For the kernel

A second package holds creating, listing, stepping, sweeping, and the one call that runs outside any Organization. Only a short pinned list of kernel packages may import it, and an architecture rule refuses any module that does.

## Add a walled table

1. Write a migration that makes the table with an `org_id uuid NOT NULL` column and an `id uuid NOT NULL` column, a primary key of `(org_id, id)` and no foreign key to the Organizations table. End it by calling the wall function on the table.
2. Write the queries in `queries/*.sql`. Every one filters on `org_id`, and every insert sets it.
3. Run `make generate`.
4. Write the functions so each takes a scope as its second parameter and runs its queries inside `InOrg`.
5. Run the wall suite on the module. It finds the table in the catalog, runs every generated query as one Organization with another's ids, and fails on any leak.
6. Run `make check`.

## Limits

A table holds a number per Organization per named limit (running jobs, storage, requests per minute). A name with no row has its default. The limits are settings with visible values, and nothing enforces most of them yet.

## Rules the database holds

- The line of Organization states is a trigger, so a step the line does not allow fails for every login.
- Writers take a shared lock per Organization, and a state change or a sweep takes the exclusive one, so nothing writes after deletion began.
- Creation keys expire after 24 hours, and a deleted Organization's slug stays taken.
- Every walled table has an `id uuid` key column, checked by the migration check.
