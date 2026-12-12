---
title: "Entries: internals"
level: internals
status: in-development
branch: records
question: "How is an entry built, summed, stored and held insert only?"
---

# Entries: internals

**Question.** How is an entry built, summed, stored and held insert only?

**Up:** [Entry ledger](../../architecture/ledger/index.md)  
**Down:** [Ledger API](../../reference/ledger-api.md)

## Code map

| Code | Holds |
|---|---|
| `kernel/records/records.go` | `Recorder`, `New`, `Record`, `EndCall` |
| `kernel/records/read.go` | `Query`, `List`, `ErrBadQuery` |
| `kernel/records/entry/row.go` | `Row`, `Row.ComputeSum`, `Maker.Row` |
| `kernel/records/entry/registry.go` | `Registry`, `Spec`, `Field`, the reserved fact names |
| `kernel/records/entry/memory.go` | `MemoryRecorder`, `InTransaction` |
| `kernel/records/canon/canon.go` | `Marshal`, `FromJSON`, `Frame` |
| `kernel/tenancy/internal/core/cellentry.go` | `CellEntry`, `CellRecorder`, `CellSum` |
| `kernel/data/setup/ledger.sql` | The revokes of the insert-only tables |
| `kernel/data/migrations/0006_records.sql`, `0007_cell_entries.sql` | The tables and the 24 partitions of each |

## Algorithm

### The sum

`ComputeSum` is the SHA-256 of `canon.Frame("LWR1", fields...)`, where each field is a four-byte big-endian length and the bytes. The fields, in order, are: `org_id`, `id`, `at` (the microseconds since the epoch as eight bytes), `kind`, `outcome`, `actor_kind`, `actor_ref`, `on_behalf_ref`, `via`, `token_ref`, `operation`, `request`, `target_kind`, `target_id`, then three empty fields reserved for the item, the change and the decision, then the facts in canonical JSON, then an empty field reserved for the private commitment. An absent id or text is an empty field. `txn_at` is not covered, because the database sets it after the sum exists.

### Canonical JSON

`canon.Marshal` writes RFC 8785: keys sorted by UTF-16 code units, strings with the shortest escapes, numbers as the shortest form that reads back to the same double. A number outside 2^53 is refused (`ErrNumber`), and so is a string that is not UTF-8 (`ErrString`). `FromJSON` reads the text a `jsonb` column returns and writes it again in this form.

### Declaring a kind

`Registry.Declare(part, specs...)` checks each spec: a kind of two to five lower-case words joined by dots, one sentence of explanation, fields with unique names that are not one of the names every entry has (`id`, `kind`, `org_id`, `at`, and the rest of the reserved list), and a type from `string`, `int`, `bool`, `uuid` and `time`. The first `Record` freezes the registry (`ErrFrozen` for a later declaration). The built-in `api.call` kind has no facts.

### Writing

1. `Recorder.Record` runs `entry.InTransaction`, then `Maker.Row`, then `InsertEntry` with the row.
2. Facts are checked against the declaration, then written in canonical form; a time is written with `TimeLayout` (microseconds, UTC), an integer as a JSON integer, a uuid as its text.
3. The insert leaves `txn_at` to the column default, so the transaction's start in the database files the entry.

### Reading

`List` takes a `Query` with at most one of `Target`, `Actor` and `Kind` (`ErrBadQuery` otherwise), a time window on `txn_at`, a keyset `Before` id and a page size. It picks `ListEntries`, `ListEntriesOfTarget`, `ListEntriesOfActor` or `ListEntriesOfKind`, newest first, and returns rows whose facts are canonicalized again.

### Insert only

`ledger.sql` runs after every kernel migration. For each of the three tables it walks `pg_partition_tree` and revokes UPDATE, DELETE and TRUNCATE from the application and the owner login on the table and each partition, and every right but SELECT from the read login. A partition made by a later migration is therefore covered as soon as that migration is applied. The sweep of tenancy reads `has_table_privilege(current_user, oid, 'DELETE')` for each table (`Table.CanDelete`) and skips a table the application cannot delete from.

## Transactions and locks

| Step | Transaction | Isolation | Lock | Who else can hold it | Behavior when held |
|---|---|---|---|---|---|
| `Record` | The caller's | The caller's | Row lock on the new row only | Nobody | An insert waits for nothing |
| `List` | The caller's, read only | The caller's | None | Any | Not applicable |
| Setup revokes | The migration's | Read committed | Catalog locks | The runner holds the migration lock | Runs once per migration |

## Complexity and scale

An insert writes one row and updates the indexes of one partition. A read with a window of a month reads one partition and one index; `TestTheFourReadsUseAnIndexLedByTheOrganizationAndPrunePartitions` writes 3,000 entries, analyzes the table and asserts for each read no sequential scan, an index of the partition of the month that starts with `org_id` or is the key, and rows returned.

## Constants

| Constant | Value | Where |
|---|---|---|
| `SumMagic` | `LWR1` | `entry/row.go` |
| `CellSumMagic` | `LWC1` | `tenancy/internal/core/cellentry.go` |
| `MaxTextBytes` | 200 | `entry/row.go` |
| `MaxKindLength` | 80 | `entry/registry.go` |
| `canon.MaxSafeInteger` | 2^53 | `canon/canon.go` |
| `DefaultPageSize`, `MaxPageSize` | 50, 200 | `records/read.go` |

## Errors

| Value | Raised when | What the caller does |
|---|---|---|
| `entry.ErrUndeclared` | The kind is not in the registry | Declare it at start |
| `entry.ErrNotAllowedField` | A fact is not declared or has another type | Fix the call |
| `entry.ErrNotInTx`, `entry.ErrWrongOrganization` | No transaction, or one of another Organization | Record inside the Organization's own transaction |
| `entry.ErrNoActor`, `entry.ErrNoCall` | The context lacks them | Set them at the door |
| `entry.ErrPrivateNotAvailable`, `entry.ErrControlledNotAvailable` | A field or kind that is not built | Do not use it yet |
| `entry.ErrBadEntry`, `entry.ErrTooLarge` | A malformed target, or facts over the limit | Fix the call |
| `records.ErrBadQuery`, `records.ErrNoRegistry`, `records.ErrNoClock` | A query with two filters; `New` with no registry or no clock | Fix the call |
| `canon.ErrNumber`, `ErrString`, `ErrType`, `ErrTooLong` | A value with no canonical form | Fix the value |

## Tests

| File | What it proves | Kind |
|---|---|---|
| `kernel/records/canon/canon_test.go` | The RFC 8785 vectors, refusals, key order, framing | Unit |
| `kernel/records/entry/entry_test.go` | Golden sums, each field changes the sum, refusals, registry rules | Unit |
| `kernel/records/entry/memory_test.go` | The memory recorder keeps committed entries only and fails on request | Integration (needs a database for scopes) |
| `kernel/records/records_test.go` | Wall suite, rollback, scope, refusals, reads in pages | Integration |
| `kernel/records/shared_test.go` | Memory against real, round trip property, plans | Integration |
| `kernel/data/appendonly_test.go` | Rights on every partition, a partition added later | Integration |
