---
title: "Audit trail operations"
level: reference
status: in-development
branch: trail1
question: "Which operations read the audit trail and the installation's trail, and what do they answer?"
---

# Audit trail operations

**Question.** Which operations read the audit trail and the installation's trail, and what do they answer?

**Up:** [Audit trail](../concepts/audit-trail.md)

The operations are in `kernel/records/trail/contract.yaml`, merged into `api/openapi.yaml`. Every answer carries `Cache-Control: no-store` and `X-Request-Id`, and every operation is rate limited by the server's limiter like any other.

## Operations

| Operation | Method and path | Permission | Recorded | Error codes |
|---|---|---|---|---|
| `listAuditTrail` | `GET /v1/organizations/{organization}/audit-trail` | `audit.read` in the Organization | windowed: `api.read`, target the Organization, with what was searched | `invalid_request`, `invalid_cursor`, `not_found`, `unprocessable`, `trail_archived`, `trail_search_not_ready`, `trail_index_unavailable`, `gone` |
| `getAuditTrailEntry` | `GET /v1/organizations/{organization}/audit-trail/{entry}` | `audit.read` in the Organization | windowed: `api.read`, target `records.entry` and the entry's id | `not_found`, `gone` |
| `openAuditTrailEntryPrivate` | `GET /v1/organizations/{organization}/audit-trail/{entry}/private` | `audit.export` in the Organization | each: `api.read`, target `records.entry` and the entry's id | `not_found`, `no_private_fields`, `private_fields_erased`, `private_fields_unreadable`, `gone` |
| `listAuditKinds` | `GET /v1/organizations/{organization}/audit-kinds` | `audit.read` in the Organization | No | `not_found`, `gone` |
| `listInstallationTrail` | `GET /v1/installation/trail` | `cell.read`, and the caller is an operator | `trail.read` in the installation's trail | `invalid_request`, `invalid_cursor`, `forbidden`, `trail_archived`, `trail_search_not_ready`, `trail_index_unavailable` |
| `getInstallationTrailEntry` | `GET /v1/installation/trail/{entry}` | `cell.read`, and the caller is an operator | `trail.read` in the installation's trail | `forbidden`, `not_found` |
| `listInstallationTrailKinds` | `GET /v1/installation/trail-kinds` | `cell.read`, and the caller is an operator | No | `forbidden` |

A recorded read is written in the read's own transaction. **Windowed**: the first 20 reads of a caller and operation in a minute are entries `api.read`; the rest of the minute is one entry `api.read_count` with `count`, `from` and `until`, written when the caller's next minute begins, once a minute, or when the server stops. **Each**: every read is an entry. The facts of `api.read` are what was searched, in ids and declared values only: `filter_kind` (a declared kind), `filter_actor`, `filter_target` or `filter_request` (ids), `from`, `until` and `limit`. Nothing a caller wrote is kept.

A caller who lacks the permission in an Organization gets `not_found`, the answer for an Organization that does not exist. A caller who is not an operator gets `forbidden` from the installation's operations, whatever the `Authorizer` says: the tenancy part refuses the read too (`tenancy.ErrNotOperator`). A read that cannot be recorded is not answered.

## Search parameters

| Parameter | Operations | Value | Default |
|---|---|---|---|
| `from` | both lists | RFC 3339 time, included; on the time the database recorded the writing transaction | The first moment that can be searched |
| `until` | both lists | RFC 3339 time, left out | A day after the server's time |
| `kind` | both lists | A declared kind (`listAuditKinds`, `listInstallationTrailKinds`); another is `invalid_request` | None |
| `actor` | `listAuditTrail` | The id of a principal | None |
| `target` | `listAuditTrail` | The id of the thing an entry is about | None |
| `request` | `listAuditTrail` | A request id (the `X-Request-Id` of an answer) or a job's id, a UUID in lower case as the server writes it; another case is `unprocessable` (422), anything else `invalid_request` | None |
| `organization`, `operator` | `listInstallationTrail` | The id of an Organization the work was about; the id of the operator who did it | None |
| `limit` | both lists | 1 to 200 | 50 |
| `cursor` | both lists | The `next_cursor` of the page before | None |
| `sort` | both lists | `newest` | `newest` |

`listAuditTrail` takes at most one of `kind`, `actor`, `target` and `request`, and `listInstallationTrail` at most one of `kind`, `organization` and `operator`: each filter has its own index, and two are `invalid_request`. A search by `kind` or `request` reads an index that the step after an upgrade builds (see [Bounds of a page](#bounds-of-a-page)); until the server finds it built (it reads the catalog when it starts and every 30 seconds after), such a search is `trail_search_not_ready` (422), and the other filters and the time range are served. Any other read whose index was dropped or left invalid while the server runs is `trail_index_unavailable` (503) from the next reading until the index is valid again; the probe port names the index (`trail_indexes`). A cursor is bound to its operation, its Organization and every other parameter, and expires after 24 hours: anything else is `invalid_cursor`. A search that runs past its route's time is `timeout` (504), declared on both lists: it changed nothing, and a shorter window or a filter makes it cheaper.

## The window

Thirteen months can be searched: the month of the server's time and the twelve before it, from the first day at 00:00 UTC (`records.SearchableFrom`). A `from` before that is `trail_archived`, never an empty page; the problem's detail names the first moment that can be searched, and every page carries it as `searchable_from`. An `until` more than a day after the server's time is cut to that.

The window, the order and the paging are on `recorded_at`, the time the database gave the transaction that wrote the entry, then on the id; `time`, the writer's clock, is shown and never used to order, window or page. An entry whose writer's clock was days off is found where it was recorded.

An entry is read by its id in the thirteen months: nothing about its month is worked out from the id, and one older than them is `not_found`, like an id that names no entry.

## Answers

`AuditEntryPage` and `InstallationEntryPage` have `items`, `next_cursor` (left out on the last page), `searchable_from` and `settled_before`. `settled_before` is the database's time at the start of the read less 65 seconds: the longest a write may last (60 s, stored on the logins the server connects as) and a margin. Entries recorded before it are final: no other entry will appear among them and their order will not change. An entry recorded at or after it may still be joined by an earlier one, written by work still under way. A copy or a follower of the trail keeps only what is before `settled_before`, and reads the rest again later; the export, when it is built, stops there too. The guarantee is against the server's own transactions: product code cannot send a setting, and only raw SQL run on a login the server connects as could make a write last longer.

A follower reads in windows, oldest window first: `from` its mark, `until` the `settled_before` of a page it has just read, every page of that window to the last, then the window's `until` becomes its mark. Nothing can join a window that ends at `settled_before`, so its pages, newest first within it, are the whole of it. A list over a window that is still open (no `until`, or one after `settled_before`) is a view, not a feed: an entry of a transaction still under way can appear behind a page already read, and a reader that pages it newest first and stops at the first entry it has seen misses that entry.

| `AuditEntry` field | Content |
|---|---|
| `id` | The entry's id; among entries recorded at the same moment (one transaction writes many), the order is by it |
| `time`, `recorded_at` | The writer's clock; the time the writing transaction began, by the database: the trail is ordered newest first by this one, and the window is on it |
| `kind`, `outcome` | The declared kind; `succeeded`, `denied` or `failed` |
| `actor` | `kind`, `ref` (left out for the system), `on_behalf_of`, `via`, `token` (the id of the credential, never its value): opaque ids, never names |
| `target` | `kind` and `id` of what the entry is about |
| `operation`, `request` | The call that wrote the entry, when there was one |
| `facts` | A list of `name` and `value`, in the order of their names; the value is text, of the type the kind declares (an integer or a boolean as its JSON text) |
| `has_private` | Whether the entry has private fields; they are never in a list or an entry |
| `sum` | The SHA-256 of the entry in its canonical form, in hexadecimal |

An `InstallationEntry` has `id`, `time`, `recorded_at`, `cell`, `kind`, `actor` (`kind` `system` or `operator`, and the operator's `ref`), `organization` (when the work was about one), `facts` and `sum`.

`AuditPrivate` has `entry`, `subject` (the id of the person the fields are about, left out when the writer did not say) and `fields`, a list of `name` and `value` as text. The fields are returned only after they match the commitment the entry keeps; fields that do not are an `internal_error`, logged without their content.

`AuditKinds` has `items`, each a `kind`, its `explain` sentence and its `facts` (`name` and `type`: `string`, `int`, `bool`, `uuid` or `time`), in the order of their names.

## Bounds of a page

A search walks the months of its window newest first, one statement for each month (so each statement reads one partition), and stops when the page is full: at most 14 statements, since a window that does not start on the first of a month touches 14 months. Each statement walks the index that holds its filter and the order, from the cursor down, for the rows the page still needs and one more. Every predicate and the order are inside that one index, so the rows it reads are the rows it returns. Two things hold the planner to that walk, whatever its statistics say:

- The read's transaction first turns off, for itself only, reading a table whole, bitmaps of rows, sorting and compiling (`data.HoldToIndexes`: `enable_seqscan`, `enable_bitmapscan`, `enable_sort`, `enable_incremental_sort` and `jit` off) and bounds each of its statements to 2 seconds (`statement_timeout`, `data.HeldStatementTimeout`): the largest page measured reads 51 rows and 7 buffers, so a statement that runs that long has a plan gone wrong, and is ended rather than let run. The planner takes a disabled way only when no other exists, and the statement's own index always gives one.
- Each statement is written so that its own index is the only index that gives the order: a filter is `= ANY` of one value and the order names the filter's column, so the time index with the other values thrown away does not give it either; a read by id is ordered by the key. Without this, a walk of another index would still be allowed.

The server checks at start-up, from the catalog, that every index these reads walk exists and is valid, and does not start without one (`records.ErrNoIndex`).

| Read | Most rows read by one request | Index | Source |
|---|---|---|---|
| The trail | (limit + 1) for each month walked: at most 14 × 201 | `record_entries_org_id_txn_at_id_idx (org_id, txn_at, id)` | `kernel/records/read.go` |
| One kind, actor, thing or request | The same | `(org_id, topic, txn_at, id)`, `(org_id, actor_ref, txn_at, id)`, `(org_id, target_id, txn_at, id)`, `(org_id, request, txn_at, id)` | `kernel/records/queries/entries.sql` |
| The installation's trail, and one kind, operator or Organization | The same | `(txn_at, id)`, `(topic, txn_at, id)`, `(operator_ref, txn_at, id)`, `(subject_org_id, txn_at, id)` | `kernel/tenancy/internal/core/trail.go` |
| One entry, its private fields | One row: a probe of the key of each month of the window, in one statement | The key | `kernel/records/read.go`, `kernel/records/private.go` |

The plan tests check every statement of every filter, with rare, absent and common values, windows of thirteen months and of one hour, a large Organization among sixty small ones and a tiny one, an empty month, no statistics and fresh ones, and plans made for any value and for the values given: each is a walk of the index it is written for, in its own month's partition only, reads no more than the rows it returns and at most (page + 1), and uses at most 4 + 2 × (page + 1) shared buffers; no archived month is touched (`kernel/records/plan_test.go`, `kernel/tenancy/readtrail_test.go`). Without the hold, a plan made for any value priced a month's rows at a small fixed share and read a whole month of 3,000 entries, then sorted it, for a page of 51.

A page is full unless the search has no more entries, and the next page starts below its last entry.

The indexes of a search by kind and by request have text keys, which an upgrade's expanding step may not index on a table that already holds rows, so the step after rollout builds them, a month at a time. Between rollout and the end of that step, a search by kind or by request would read each month whole; the server reads from the catalog when it starts, and every 30 seconds while it runs (`records.SearchWatch`, `records.SearchCheckEvery`), whether those indexes are built and valid, refuses those two searches with `trail_search_not_ready` until a reading finds them, and logs a warning saying so. No restart is needed once the step has built them. The other searches have their indexes from the expanding step.

## Cost of the indexes

Each index is upkeep on every write of an entry. Measured on PostgreSQL 17 in a container on one laptop:

| Write | Indexes | Time per 100,000 entries | Entries per second |
|---|---|---|---|
| Bulk: `INSERT ... SELECT` of 100,000 rows into a fresh copy of the partitioned table, four runs, twice | The three indexes before this design | about 997 ms | about 100,000 |
| The same | The four by time, actor, thing and kind | about 1,094 ms | about 91,000 |
| The same | Those four and the one by request | about 1,318 ms | about 76,000 |
| Through `Record`, one entry per statement inside one transaction (`BenchmarkRecordInOneTransaction`, `-benchtime=20000x -count=5`: five runs of 20,000 entries) | Every index | 13 to 16 s (133 to 162 µs an entry) | about 6,200 to 7,500 |

In a bulk insert the index by request adds about 2.2 µs an entry, 20 percent of that insert. Through `Record` the difference between the index sets was smaller than the spread between runs; 2.2 µs is 1.4 to 1.7 percent of the time of one entry. The time of one entry through `Record` grows with the load of the machine: the same benchmark on the same laptop with other work running measured 270 to 340 µs an entry. The ledger is only written through `Record`. `BenchmarkLedgerBulkInsert` (`kernel/records/edge_test.go`) repeats the bulk measurement, with every index and without the one by request. Each of its runs adds 10,000 entries to a table that keeps growing, so its figures are higher than those of a fresh copy: on the same laptop, about 20 µs an entry with every index and 18.5 µs without the one by request, a difference of about 1.9 µs (10 percent).

## Boundaries

- An entry is recorded at the time its transaction began. An entry of a transaction still open while a reader pages can appear below a page already read, by at most as long as that transaction ran: `data.TxOptions.MaxDuration` where the writer sets it; otherwise each statement is held by the statement timeout and each pause between statements by the idle timeout (30 seconds by default), and the transaction as a whole is not bounded. A new first page shows such an entry.
- Each server counts its own first 20 reads of a caller in a minute; a count not yet written is lost if the server stops without writing it.
- The server signs cursors with one key; changing the key ends every open cursor.
- `sum` is shown and is not yet a proof: nothing seals the ledger. Every statement also runs under the data layer's statement timeout and the route class's time.
