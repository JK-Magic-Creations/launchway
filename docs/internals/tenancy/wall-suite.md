---
title: "Wall suite: internals"
level: internals
status: exists
question: "How does the wall suite prove that no query crosses Organizations?"
---

# Wall suite: internals

**Question.** How does the wall suite prove that no query crosses Organizations?

**Up:** [The wall](../../architecture/tenancy/wall.md)  
**Down:** [Add a walled table](../../development/add-a-walled-table.md) · [Tenancy API](../../reference/tenancy-api.md)

## Code map

| Symbol | File | Role |
|---|---|---|
| `Module[Q]`, `Run`, `Check`, `Result`, `Finding`, `Kind` | `internal/testlib/wall/wall.go` | What a module gives the suite and what comes back |
| `run`, `moduleTables`, `newSide` | `wall.go` | The sequence of the suite |
| `attackReads`, `attackWrites`, `runControl`, `invoke`, `matchSecret` | `internal/testlib/wall/attack.go` | The attacks |
| `NewCell` | `internal/testlib/wall/cell.go` | A cell on the application login with the read login's pool |
| `call.Table[Q]` | `internal/testlib/wall/call` | The call table of a module's generated queries |
| `walldb.DumpTable` | `internal/testlib/wall/walldb` | Reads a table, bound to an Organization, as one text |
| `tools/walltable` | `tools/walltable` | Writes each module's call table from the sqlc output: a module's under `internal/testlib/modulecalls/<module>/`, a test helper's beside its queries |
| `example`, `leaky` | `internal/testlib/wall/example`, `leaky` | A correct module and a module with every class of leak |

## Algorithm

`Run(t, module)` calls `Check`, then fails the test for every finding. It also fails when the suite saw no table or no query.

`Check` requires a name, `New`, `Seed` and a complete call table (`Calls.Problems`), and a migrations directory. Then `run`:

1. `NewCell` migrates the kernel and the module into a fresh database and opens a cell.
2. `moduleTables` lists the tables of the module's schema from the catalog. A table without `org_id` is `no-scope-column`; one without enabled and forced row-level security is `not-walled`.
3. Create two Organizations, A (slug `wall-a`, tag `alpha`) and B (slug `wall-b`, tag `bravo`).
4. For each, run `Seed` through the door, dump every table bound to that Organization, and collect its values as tokens: ids and text. A table with no row for an Organization is `empty-table`.
5. `unboundFindings`: run global work and count the rows of each table. Any row is `unbound-sees-rows`.
5a. `ownerFindings`: for every table the suite lists, read and write as the owner login, which owns the tables, in transactions that are rolled back. Unbound, a read returns no row, a delete and an update change none (or are refused) and an insert is refused. Bound to Organization A, a read returns exactly A's rows, and an insert of a row of Organization B, or an update that moves a row of A to B, is refused. A table where the owner gets more is `owner-reaches-wall`. A table added later is covered with no line of test code.
6. `attackReads`, in both directions, for every query.
7. `attackWrites`, in both directions.
8. `uniqueFindings`, in both directions.
9. Sort the findings.

### Reads

For each query the suite first runs a control with the Organization's own and fresh values, rolled back. It checks the control for a read leak, for a returned number larger than the most rows in the Organization's fullest table (`aggregate-leak`), and for failure with plain values (`cannot-call`).

It then runs the query in a transaction bound to A with arguments taken from B: B's Organization id, B's ids and B's text. The tokens of B that A's own arguments echo are excluded, so a query that returns its own argument is not a leak. It tries up to `maxVariants` (8) different values of B per argument position. Any returned value that equals a token of B, or contains one of at least 6 characters, is `read-leak`. Every attack read is rolled back.

### Writes

The suite runs each query in a committed transaction bound to A with B's values, then dumps B's tables again. A difference from the dump taken after `Seed` is `write-leak`.

### Unique constraints

The suite seeds A again with B's tag, so A writes the same text values as B. A duplicate-key error (`tenancy.IsDuplicate`) means a unique constraint spans Organizations: `unique-oracle`.

### Finding kinds

| Kind | Meaning |
|---|---|
| `no-scope-column` | A table has no `org_id` |
| `not-walled` | A table lacks enabled and forced row-level security |
| `empty-table` | `Seed` left a table empty for an Organization |
| `unbound-sees-rows` | A transaction bound to no Organization read rows |
| `read-leak` | A query returned a value of the other Organization |
| `write-leak` | A query changed the other Organization's rows |
| `cannot-call` | The suite could not call a query; `Tune` fills in the values |
| `aggregate-leak` | A query that returns one number returned more than the Organization's most rows |
| `unique-oracle` | A unique constraint spans Organizations |
| `owner-reaches-wall` | The owner login read or wrote rows its binding does not allow; the detail names which of the seven checks failed |

## State machine

None. The suite builds a database, runs its steps in order and discards it.

## Transactions and locks

Reads run in a transaction rolled back by a sentinel error. Writes commit. Every call goes through `tenancy.InOrg`, so the suite meets the same door as production code and the same locks.

## Concurrent cases

None. The suite runs the steps one after another.

## Complexity and scale

The suite runs every query of the module in both directions, with at most `maxVariants` (8) values of the other Organization per argument position, each call in a transaction. The database is cloned from a template of the migrated schema, so a repeated run does not migrate again. No test measures the duration.

## Constants

| Name | Value | File |
|---|---|---|
| `maxVariants` | 8 | `attack.go` |
| Minimum length for a contained match | 6 characters | `matchSecret` |
| Organization slugs | `wall-a`, `wall-b` | `wall.go` |
| Tags | `alpha`, `bravo` | `wall.go` |

## Errors

The suite reports findings as test failures, in the form `kind: table T, query Q: detail`. It stops with `t.Fatalf` for a module that lacks a name, `New`, `Seed` or a complete call table, for a missing migrations directory, and for a `Seed` that fails.

## Tests

`internal/testlib/wall/wall_test.go` proves that the suite works.

- `TestTheSuitePassesTheExampleModuleAndSawEverythingInIt`: the correct module passes, and the suite saw its tables and queries.
- `TestTheSuiteFailsOnALeakyModule` and `TestTheSuiteCatchesEachClassOfLeak`: the `leaky` module has one defect per class, and each class produces its finding.
- `TestAQueryWithAnArgumentOfATypeTheTableCannotMakeIsAFinding` and `TestTheSuiteSaysWhenItCannotCallAQueryAndTuneFixesIt`: the `cannot-call` path and `Tune`.
- `TestTheOwnerChecksEachFindTheirOwnLooseness`: each owner check finds its own looseness in the `leaky` module, and the walled table gets no finding.
- `TestAModuleNeedsACallTable`, `TestTheSuiteRefusesATableSeedLeftEmpty` and `TestAFindingReadsAsASentence`.

`internal/testlib/wall/example/example_test.go` runs the suite on the example module `example.notes` (`TestTheWallSuitePassesTheExampleModule`) and checks the wall directly (`TestTwoOrganizationsCannotSeeOrChangeEachOthersNotes`, `TestAnInsertWithTheWrongOrganizationIsRefusedByTheDatabase`, `TestLeavingTheScopeOutDoesNotCompile`).

Limit: a number computed from the other Organization's rows that equals no stored value, and is not larger than the most rows in a table, is not found.
