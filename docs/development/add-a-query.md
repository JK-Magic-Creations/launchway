---
title: "Add a query"
level: how-to
status: exists
question: "How do I add a database query?"
---

# Add a query

**Question.** How do I add a database query?

**Up:** [Data layer](../architecture/data/index.md)

## Steps

1. Write the query in the `.sql` file of the module's `queries` directory, one statement under its own `-- name: Name :one|:many|:exec` line. A comment above the line says what the query is for.
2. Use `SELECT`, `INSERT`, `UPDATE` or `DELETE` only. Name tables of the module's own schema. Filter by `org_id`, and take it from the caller:

   ```sql
   -- name: GetNote :one
   SELECT * FROM example.notes WHERE org_id = @org_id AND id = @id;
   ```

3. Call only functions of the application list: the row and text functions, the aggregates and the window functions in `tools/migcheck/expressions.go`. An application query cannot read schema `kernel`, the catalog, `information_schema` or a `pg_*` relation, and cannot call `current_setting` or `set_config`.
4. Add an index when the query filters or orders by columns that no index leads with. The index starts with `org_id` and is built in a migration ([Add a migration](add-a-migration.md)).
5. Run `make generate`. It writes the typed Go for the query and the module's call table.
6. Call the generated method from a function that takes a `tenancy.Scope` and runs inside `tenancy.InOrg`. Pass `ReadOnly: true` for a function that only reads, so the cell can use the read login and a suspended Organization is still served.
7. Add a test that runs the function against a real PostgreSQL. For a module, run the wall suite; it calls the new query without being told its name.
8. Page a list by keyset (`WHERE id > @after_id ORDER BY id LIMIT @page_size`), as `ListNotes` does. An offset scan grows with the page number.

## What the gates check

| Gate | Rule or test | What it refuses |
|---|---|---|
| `arch` | `query-shape` | A file that does not parse, or a statement count that differs from the `-- name:` count |
| `arch` | `query-kind` | Anything but `SELECT`, `INSERT`, `UPDATE`, `DELETE`; `SELECT INTO` |
| `arch` | `query-call`, `query-operator` | A function or operator outside the application list |
| `arch` | `query-relation` | A read of schema `kernel`, the catalog or `information_schema` |
| `arch` | `query-layout` | A second `sqlc.yaml`, files other than `db.go`, `models.go` and `NAME.sql.go` in an output directory, a shared query or output directory |
| `arch` | `sql-text`, `database-driver`, `statement-call` | SQL text or a driver call outside generated code and the data layer |
| `generated` | `sqlc` and `walltable -check` | Committed generated code that differs from its sources |
| `test` | The wall suite | A query that returns or changes another Organization's rows |

## Done when

- `make generated` and `make arch` pass.
- The function that uses the query runs inside `InOrg` with a `Scope` parameter.
- A test calls it, and for a module the wall suite lists the query among those it ran.
