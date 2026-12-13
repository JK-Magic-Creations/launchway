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
| `listAuditTrail` | `GET /v1/organizations/{organization}/audit-trail` | `audit.read` in the Organization | windowed: `api.read`, target the Organization, with what was searched | `invalid_request`, `invalid_cursor`, `not_found`, `trail_archived`, `gone` |
| `getAuditTrailEntry` | `GET /v1/organizations/{organization}/audit-trail/{entry}` | `audit.read` in the Organization | windowed: `api.read`, target `records.entry` and the entry's id | `not_found`, `trail_archived`, `gone` |
| `openAuditTrailEntryPrivate` | `GET /v1/organizations/{organization}/audit-trail/{entry}/private` | `audit.export` in the Organization | each: `api.read`, target `records.entry` and the entry's id | `not_found`, `no_private_fields`, `private_fields_erased`, `private_fields_unreadable`, `trail_archived`, `gone` |
| `listAuditKinds` | `GET /v1/organizations/{organization}/audit-kinds` | `audit.read` in the Organization | No | `not_found`, `gone` |
| `listInstallationTrail` | `GET /v1/installation/trail` | `cell.read`, and the caller is an operator | `trail.read` in the installation's trail | `invalid_request`, `invalid_cursor`, `forbidden`, `trail_archived` |
| `getInstallationTrailEntry` | `GET /v1/installation/trail/{entry}` | `cell.read`, and the caller is an operator | `trail.read` in the installation's trail | `forbidden`, `not_found`, `trail_archived` |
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
| `request` | `listAuditTrail` | A request id (the `X-Request-Id` of an answer) or a job's id, a UUID; anything else is `invalid_request` | None |
| `organization`, `operator` | `listInstallationTrail` | The id of an Organization the work was about; the id of the operator who did it | None |
| `limit` | both lists | 1 to 200 | 50 |
| `cursor` | both lists | The `next_cursor` of the page before | None |
| `sort` | both lists | `newest` | `newest` |

`listAuditTrail` takes at most one of `kind`, `actor`, `target` and `request`; two are `invalid_request`. `listInstallationTrail` takes any of its filters together. A cursor is bound to its operation, its Organization and every other parameter, and expires after 24 hours: anything else is `invalid_cursor`.

## The window

Thirteen months can be searched: the month of the server's time and the twelve before it, from the first day at 00:00 UTC (`records.SearchableFrom`). A `from` before that is `trail_archived`, never an empty page; the problem's detail names the first moment that can be searched, and every page carries it as `searchable_from`. An entry by its id whose id was made before that is `trail_archived` too. An id that is not a UUIDv7 names no entry (`not_found`).

## Answers

`AuditEntryPage` and `InstallationEntryPage` have `items`, `next_cursor` (left out on the last page) and `searchable_from`.

| `AuditEntry` field | Content |
|---|---|
| `id` | The entry's id, a UUIDv7; the trail is ordered by it, newest first |
| `time`, `recorded_at` | The writer's clock; the time the writing transaction began, by the database (the windows are on this one) |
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

| Read | Most rows read by one request | Index | Source |
|---|---|---|---|
| The trail | 4,030: 2000 entries of the stretch, the page of them, and one more for each month looked in | The key `(org_id, id, txn_at)` | `kernel/records/read.go` |
| One kind, actor or target | 4,030, whatever the value, the window and the statistics | `record_entries_topic_idx`, `record_entries_actor_ref_idx`, `record_entries_target_id_idx`, each `(org_id, filter, id)` | `kernel/records/queries/entries.sql` |
| One request | 4,030 | The key | `kernel/records/read.go` |
| The installation's trail | 2000 entries of the key (`tenancy.TrailScanSize`) | The key `(id, txn_at)` | `kernel/tenancy/internal/core/trail.go` |
| One entry, its private fields | One row, in the months the id allows | The key | `kernel/records/read.go`, `kernel/records/private.go` |

Each page of a search reads a stretch of at most 2000 entries (`records.ScanSize`) of one index, between the cursor's position and the lowest id the window allows, then the page of that stretch in the window. The planner is held to the indexes for those two statements, so the bound does not depend on statistics or on the plan. A page may hold fewer entries than `limit`, or none, and still carry a `next_cursor`; the next page always starts below the last, so paging always ends: at most one request per 2000 entries of the filter between the window's start less a day and its end plus a day, one per page of what it finds, and one more.

## Boundaries

- An entry of a transaction that commits after a page was read, with an id older than that page's position, is not in the paging that read it; a new first page shows it.
- An entry is read by its id in the months its id allows; an entry written by a clock more than a day behind can be listed but not read by its id.
- A window finds an entry whose id was made from a day before its start to a day after its end: an entry of a transaction that ran longer than a day, or of a writer whose clock was more than a day off, may be missed by a window that does not reach its id's time.
- Each server counts its own first 20 reads of a caller in a minute; a count not yet written is lost if the server stops without writing it.
- The server signs cursors with one key; changing the key ends every open cursor.
- `sum` is shown and is not yet a proof: nothing seals the ledger. Every statement also runs under the data layer's statement timeout and the route class's time.
