---
title: "Errors"
level: reference
status: exists
question: "Which error value or problem code means what?"
---

# Errors

**Question.** Which error value or problem code means what?

**Up:** [Reference](index.md) · [Request pipeline](../internals/api/pipeline.md) · [Transactions](../architecture/data/transactions.md)

This page has two parts. [Go error values](#go-error-values) lists the values a Go caller matches, package by package. [HTTP problem catalog](#http-problem-catalog) lists the codes a client of the interface receives, and [Go errors mapped to codes](#go-errors-mapped-to-codes) joins the two.

## Go error values

Go error values of each part. Match an error with `errors.Is` or `errors.As`: the text is for people and no code reads it (rule `error-text`). A value that is not on `main` says "Where:" and names its branch; a heading with a branch in parentheses means the same for the whole package. The mapping from these values to the problem codes of the HTTP interface is in [Go errors mapped to codes](#go-errors-mapped-to-codes).

### `kernel/data`

| Value | Raised when | Caller action |
|---|---|---|
| `ErrCanceled` | The caller's context was canceled. | The transaction rolled back. Stop. |
| `ErrDeadline` | The caller's context ran out of time. | The transaction rolled back. |
| `ErrStatementTimeout` | A statement ran longer than the pool's statement timeout. | The transaction rolled back. |
| `ErrLockTimeout` | A statement waited longer than the lock timeout for a lock. | The transaction rolled back. |
| `ErrIdleInTransaction` | The transaction sat idle longer than the idle-in-transaction timeout. | The transaction rolled back. |
| `ErrStatementRunning` | A statement was still running when the function returned. Nothing is committed and the connection is abandoned. Where: `main`. | Fix the function: end every statement before it returns. |
| `ErrCheckFailed` | `TxOptions.Check` refused the transaction before the commit. | The transaction rolled back; the wrapped error says why. |
| `ErrNoCheck` | A transaction has no `Check` and no `Unbound`, or both. | Fix the call. |
| `ErrPastLongestTransaction` | A transaction was asked for with a `MaxDuration` above `LongestTransaction` (60 s). | Fix the call; slow work runs outside a transaction. |
| `ErrNoLongestTransaction` | The login of a pool has no `transaction_timeout` stored on it, a longer one than `LongestTransaction`, or one its address overrides. The pool does not open. | The administrator runs the setup's `access.sql` again on the database. |
| `ErrStaleBinding` | A connection carried an Organization binding at the start of a transaction. The connection is closed. | The transaction did not run. |
| `ErrPoolExhausted` | No connection became free within `AcquireTimeout`. | The transaction did not run. |
| `ErrConflict` | A serialization failure or deadlock repeated until the reruns were used up. | Run the operation again or report the conflict. |
| `ErrOutcomeUnknown` | The commit did not answer; the database may or may not have applied it. | Read the data before deciding to do the work again. |
| `ErrReadOnly` | A write in a read-only transaction. | Fix the call. |
| `ErrLoginTooPowerful` | `CheckApplicationLogin` found a right the application login must not have. | Connect as the application login. |
| `ErrNoURL` | A `Config` has no address. | Set `URL`. |
| `ErrNoClock` | `Migrate` was given no `Clock`. | Set `Clock`. |
| `ErrNotOwner` | Migrations were started under a login that is not the owner. | Use the owner login. |
| `ErrNotErase` | `data.OpenErase` was given a login that is not the erase login. | Use the erase login. |
| `ErrMissingLogin` | `Migrate` is configured with a login the server does not have, such as the erase login on an installation made with three. Nothing was changed. | Create the login, run `access.sql` again, then migrate; see [Setup and login check](../internals/data/setup-and-login-check.md). |
| `ErrOwnerTooPowerful` | The owner login is a superuser, bypasses row-level security or can replicate, or reaches such a role or a predefined role that reaches the server, through any chain of memberships. | Use an owner login without those rights; `pg_read_all_data`, `pg_write_all_data` and `pg_maintain` are allowed. |
| `ErrInvalidMigration` | A source breaks the rules of the files: a bad name, a gap or repeat in the numbers, an empty file. | Fix the files. |
| `ErrChanged` | An applied migration has a different checksum. | Write a new migration; never edit one that has run. |
| `ErrMissing` | The ledger holds a migration the files no longer have. | Restore the file. |
| `ErrOutOfOrder` | A migration that is not applied has a lower number than one that is. | Renumber it above the applied ones. |
| `ErrBehind` | The schema lacks migrations this build expects. | Run the migrations. |
| `ErrInvalidIndex` | A concurrent index build left an invalid index. | Drop the index and run the migrations again. |

`data.IsNoRows` answers whether a query that must return one row returned none. `data.Violation` classifies a database refusal (a unique violation, a policy violation) from the error's code, never from its text.

### `kernel/tenancy`

`tenancy.Err` is a string type, so each value is a constant and `errors.Is` finds it by value. `NotHereError` carries the home cell and satisfies `errors.Is(err, ErrNotHere)`.

| Value | Raised when | Caller action |
|---|---|---|
| `ErrNotFound` | No Organization has that id or slug. | Report that it does not exist. |
| `ErrConflict` | The slug is taken, or an idempotency key was used before for another Organization. | Choose another slug or key. |
| `ErrInvalidState` | A lifecycle step is not on the line of states, or a rename of an Organization being deleted. | Report the state; do not repeat the call unchanged. |
| `ErrInvalidSlug`, `ErrReservedSlug`, `ErrInvalidKey` | A slug, a reserved word or a key does not follow its grammar or length. | Correct the input. |
| `ErrInvalidLimit` | A limit is not one of `LimitKeys`, or an amount is below zero. | Correct the input. |
| `ErrNoScope` | A transaction was asked for with a zero `Scope`. | Pass the `Scope` the kernel gave you. |
| `ErrSuspended` | A write was asked for a suspended Organization. Reads are allowed. | Read only; write after it resumes. |
| `ErrGone` | Any access was asked for an Organization being deleted or deleted. | Stop: the Organization is not served. |
| `ErrDeletionRefused` | A participant of the cell refused the deletion of the Organization by returning an error made by `Refused`; the error wraps its reason. The Organization is as it was. Any other error from a participant is not this one: it names the participant that could not answer, or that took too long (then it wraps `context.DeadlineExceeded`). | Remove what refuses (a hold, for one), then begin the deletion again. |
| `ErrNotHere`, `NotHereError` | The Organization lives in another cell; `HomeCell` names it. | Send the caller to the home cell. |
| `ErrWrongOrganization` | The transaction was bound to another Organization than its `Scope` before it committed, and it rolled back. | Fix the code that changed the binding. |
| `ErrNested` | `InOrg` or global work was called inside a function `InOrg` is running. | Do the work in one function. |
| `ErrNoPool`, `ErrNoCell`, `ErrNoClock` | A cell was configured without a pool, a valid name or a clock. | Complete the `Config`. |
| `ErrNoReason` | Global work was asked for without a reason. | Give a reason. |
| `ErrNoIDColumn` | A table of Organizations has no `id` column, so the sweep cannot delete it in batches. | Add the column. |
| `ErrParticipantMissing` | The deletion of the Organization was begun by a server with a participant this server does not have; the error names the missing ones. The sweep deleted nothing. | Wire the server with the participant, or sweep from a server that has it. |
| `ErrCannotSweep` | A table of Organizations is one the application login may not delete from and is not on the pinned list of the tables that only grow. The sweep deleted nothing. | Give the application the right to delete, or add the table to the list. |
| `ErrNoErasePool` | The Organization still has rows in its ledger and the cell has no pool on the erase login, the only login that may delete them; or the pool given for it is not on the erase login. The deletion is not finished. | Configure `Config.ErasePool` with `data.OpenErase`. |
| `ErrTrailHasNoMonth` | No partition of the installation's trail takes an entry of this month; the global work was not done. | Add the next months. |

The answers a module may ask, from the error's code and never its text: `IsNoRows`, `IsDuplicate`, `IsRefusedValue`, `IsWallViolation`, `IsNoPartition` and `IsViolation`. On `api`, `IsBusy`, `IsTimeout`, `IsConflicting` and `IsOutcomeUnknown` are added.

### `kernel/jobs`

`operate.Err` is a string type. `kernel/jobs` offers nine of the values under its own names.

| Value | Raised when | Caller action |
|---|---|---|
| `ErrWrongOrganization` | A scope was given in a transaction bound to another Organization. | Pass the scope of the transaction's Organization. |
| `ErrInvalid` | An argument is refused: an empty or long name, a payload that is not JSON, a period too short. | Correct the input. |
| `ErrPayloadTooLarge` | A payload is over `MaxPayloadBytes` (64 KiB). | Send a smaller payload. |
| `ErrLeaseLost` | The lease of a job, schedule or singleton is no longer the caller's. What the caller wrote in the same transaction rolls back. | Stop work on it. |
| `ErrUnknownKind` | A kind is not registered. | Register the kind. |
| `ErrSealed` | A registration came after the registry was handed to a queue. | Register before `NewQueue`. |
| `ErrDuplicateName` | A name was registered twice. | Choose another name. |
| `ErrNoCell`, `ErrNoRegistry`, `ErrNoClock` | A queue was made without a cell, a registry or a clock. | Complete the `Config`. |
| `ErrNotPeriodic` | `Subscribe` for a kind with no per-Organization schedule. | Subscribe only for a kind that has one. |
| `ErrStopSchedule` | Returned by a handler of a per-Organization schedule to end it for its Organization. The job counts as done. | Return it to end the schedule. |
| `ErrStarted` | `Start` was called twice for one queue. | Start a queue once. |
| `ErrHung` | Told to the `Observer` when a singleton's run showed no progress for `Config.Hang`. | None: the run is canceled, and another server takes over. |
| `ErrIgnoredStop` | Told to the `Observer` when cell work did not end when told to. | None: the work is left behind, and the stop does not wait for it. |

### `kernel/expression`

| Value | Raised when | Caller action |
|---|---|---|
| `ErrLimit` | Wrapped by every error that says a limit was reached: cost, size of the answer, time. | Report the limit to the author. |
| `ErrMemory` | An evaluation made more data than the memory limit; it also wraps `ErrLimit`. | Report the limit to the author. |
| `EvalError` | An expression failed while it ran. `Message` says what happened and `Hint` what the author can do. | Show both to the author. |
| `ProblemsError` | The problems found when an expression is checked, as one error. | Show the problems to the author. |
| `DeclarationError` | A surface is declared wrongly; found by `NewSurface`. | Fix the declaration. |
| `ValueError` | A value handed to `Eval` does not match its declaration. A fault of the calling program, never of the author. | Fix the caller. |

### `kernel/api` (`api`)

| Value | Raised when | Caller action |
|---|---|---|
| `ErrUnauthenticated` | An `Authenticator` returns it for no credential or one not accepted. | The request is refused. |
| `ErrDenied` | An `Authorizer` returns it when the caller may not do what it asked. | The request is refused. |
| `ErrConfig` | A `Config` cannot make a `Server`. | Complete the `Config`. |
| `ErrRegistry`, `MismatchError` | A handler cannot be bound, or handlers and contract disagree; the server does not start. | Fix the handlers or the contract. |
| `ErrNoPlatform` | `Platform` on a route that cannot change anything outside an Organization. | Set `Config.Platform`, or use a route that can change something. |
| `ErrNoOrganization` | `Work` on a stream outside an Organization. | Do not call `Work` on such a stream. |
| `ErrCursor` | A cursor was changed, belongs to another list (or another path of one), sort, filter or Organization, or expired. | Start the list again. |
| `ErrSlowReader` | `Send` found the client not reading: the buffer was full and the stream is closing. | Return from the handler. |
| `ErrStreamEnded` | `Send` after the stream ended. | Return from the handler. |
| `ErrEventTooLarge`, `ErrUndeclaredEvent` | `Send` of an event larger than `max-event-bytes`, or one the contract does not list. Nothing was sent. | Fix the event. |
| `api.Error` | A problem a handler or the framework answers with: a code of the catalog, a detail and the violations. | Return it from a handler to answer with its code. |
| `contract.ErrMerge`, `contract.ErrDocument`, `contract.ErrShape` | The fragments cannot be merged, the document is malformed, or it is not a tree of objects with text keys. | Fix the contract. |

### Home packages

| Value | Raised when |
|---|---|
| `httpclient.ErrNoTimeout`, `ErrTimeoutTooLong`, `ErrBadOption` | A client was made without a positive timeout, with one over `MaxTimeout`, or with a bad option. |
| `httpclient.ErrBlockedAddress`, `ErrRedirect` | A connection to an address the guard refuses, or a redirect that is not allowed. |
| `proc.ErrNoProgram`, `ErrNoEnv`, `ErrNoTimeout` | A command lacks a program, an explicit environment or a timeout. |
| `proc.ErrShell`, `ErrShellInput`, `ErrShellFile` | A shell was run as the program of `Run`, a shell command lacks exactly one of a script and a file, or a script file is not a relative path inside the directory. |
| `spawn.ErrNoName` | A task has no name. |
| `wait.ErrNoReason` | A wait has no reason. |

## HTTP problem catalog

Every error answer of the API framework is a problem document (RFC 9457, `application/problem+json`) whose `code` is a key of `x-launchway-errors` in `kernel/api/core.yaml`. The tables below mirror that file and the mapping in `kernel/api/errors.go`.

### Codes

A universal code may be answered by any operation without declaring it. Any other code is answered only by an operation that lists it in `x-launchway-error-codes`. An error with a code outside the catalog, or one the operation does not declare, is answered as `internal_error`, and the original code is logged.

| Code | Status | Universal | Occurs when |
|---|---|---|---|
| `invalid_cursor` | 400 | no | `Call.Page` finds a cursor whose signature does not verify, that was made for another operation, Organization, path, sort or filter, or that is older than 24 hours. |
| `invalid_request` | 400 | yes | The path has an encoded slash, backslash or control character, or is longer than 2048 bytes; a query parameter is undeclared, repeated or outside its schema; a required parameter is missing; the body is not UTF-8 JSON, repeats a name, nests deeper than 64 levels, has a field the contract lacks or breaks its schema; a body is sent to an operation that takes none; a required body is absent; a stream request has a body. |
| `unauthenticated` | 401 | yes | The `Authenticator` returns `ErrUnauthenticated` or the zero principal, or none is configured. |
| `forbidden` | 403 | no | The `Authorizer` returns `ErrDenied` on a global route. A route inside an Organization never answers it. |
| `organization_suspended` | 403 | yes | A change reaches a suspended Organization (`tenancy.ErrSuspended`), or a stream is requested for an Organization whose state is not active. |
| `not_found` | 404 | yes | No route matches; the Organization does not exist, is in another cell, is denied to the caller, or is not the one the credential is bound to; the data layer returns no row (`tenancy.ErrNotFound`, `tenancy.ErrNotHere`, no rows). |
| `method_not_allowed` | 405 | yes | The path matches a route that does not take the method; `Allow` lists the methods it takes. |
| `request_timeout` | 408 | yes | The body does not arrive before the read deadline, or the connection ends before the request completes. |
| `already_exists` | 409 | no | A unique constraint refuses the row (`tenancy.IsDuplicate`). |
| `conflict` | 409 | no | The data layer reports a conflicting concurrent change, or `tenancy.ErrConflict` or `tenancy.ErrInvalidState`. |
| `gone` | 410 | yes | The Organization is deleting or deleted (`tenancy.ErrGone`). |
| `precondition_failed` | 412 | no | `Call.CheckIfMatch` finds that `If-Match` does not name the current ETag. |
| `payload_too_large` | 413 | yes | `Content-Length` exceeds the route class limit, or the body read exceeds it. |
| `range_not_satisfiable` | 416 | no | The `Range` header of a request for a file starts at or after its end (`api.NotSatisfiable`); `Content-Range: bytes */length` says how long the file is. |
| `unsupported_media_type` | 415 | yes | The `Content-Type` of a body is not `application/json`, with at most `charset=utf-8`. |
| `idempotency_key_reuse` | 422 | yes | The key is held for another operation, path, query or body. |
| `storage_full` | 422 | no | The storage limit of the Organization leaves no room for what a Station writes (`blob.ErrQuotaExceeded`). |
| `object_too_large` | 422 | no | What a Station writes would be larger than the module's setting for it, or than any object may be (`stations.ErrTooBig`, `blob.ErrTooLarge`). |
| `object_too_many_parts` | 422 | no | A growing object has as many parts as it may have (`blob.ErrTooManyParts`). |
| `digest_mismatch` | 400 | yes | The body of an operation of bytes is not what its `X-Content-SHA256` was made of. |
| `unprocessable` | 422 | no | A rule of the object refuses the values (`tenancy.IsRefusedValue`). |
| `precondition_required` | 428 | no | An operation declared `x-launchway-concurrency: etag` receives no `If-Match` header. |
| `rate_limited` | 429 | yes | The limiter refuses the address, the refused-credential counts, the caller or the Organization; a stream cap is reached. |
| `internal_error` | 500 | yes | An error maps to no code; a handler panics; a response does not fit the contract; a handler sets a status or header the contract does not allow; an error carries a code the operation does not declare. |
| `trail_archived` | 422 | no | A search of a trail whose `from` is before the first of the thirteen months that can be searched, or an entry whose id was made before them (`records.ErrArchived`). Declared by the trail module. |
| `trail_search_not_ready` | 422 | no | A search by kind or by request whose index the step after an upgrade has not built yet, as the server last read the catalog (at start-up, then every 30 seconds). Declared by the trail module. |
| `trail_index_unavailable` | 503 | yes | A read of a trail whose index was dropped or left invalid while the server runs, from the next reading of the catalog until the index is valid again (`records.SearchWatch`). Declared by the trail module. |
| `no_private_fields` | 404 | no | The entry whose private fields are asked for has none (`records.ErrNoPrivate`). Declared by the trail module. |
| `private_fields_erased` | 410 | no | The private fields of the entry were erased; the entry keeps its commitment (`records.ErrPrivateErased`). Declared by the trail module. |
| `private_fields_unreadable` | 410 | no | The key the private fields were sealed with was destroyed or revoked (`records.ErrPrivateUnreadable`). Declared by the trail module. |
| `outcome_unknown` | 503 | yes | A commit does not answer (`tenancy.IsOutcomeUnknown`). |
| `unavailable` | 503 | yes | A cap on requests in flight is reached; the `Authenticator` or `Authorizer` fails; the database is busy; readiness fails; a stream is requested during shutdown. |
| `timeout` | 504 | yes | The route class time passes, or the data layer reports a statement or deadline timeout. |

### Problem document fields

| Field | Source | Content |
|---|---|---|
| `type` | `kernel/api/respond.go` | `urn:launchway:problem:` followed by the code |
| `title` | `core.yaml`, `title` of the code | A fixed summary that does not change between occurrences |
| `status` | `core.yaml`, `status` of the code | The HTTP status of the answer |
| `detail` | The `Error` value | A sentence that holds no internal detail; omitted when empty |
| `code` | `core.yaml` | The key of the catalog |
| `request_id` | `X-Request-Id` | The id of the request, as returned in the header |
| `violations` | `contract.Violation` | A JSON pointer or parameter name and a message that never repeats the value; at most 20 |

### Headers of an error answer

| Header | Set when | Source |
|---|---|---|
| `X-Request-Id` | Always | `kernel/api/respond.go` |
| `Cache-Control: no-store` | Always; `no-store, no-transform` when the answer has an `ETag` | `kernel/api/respond.go` |
| `X-Content-Type-Options: nosniff` | Always | `kernel/api/respond.go` |
| `Retry-After` | The error carries `WithRetryAfter`: limiter refusals, in-flight caps, refused credentials, an unavailable authenticator or authorizer, a busy database, readiness failure | `kernel/api/errors.go` |
| `Allow` | `method_not_allowed` | `kernel/api/serve.go` |

### Go errors mapped to codes

`asProblem` in `kernel/api/errors.go` returns an `*api.Error` unchanged and maps the errors of the tenancy part and the data layer as follows. Any other error is `internal_error`, and its text goes to the log only.

| Go error | Code |
|---|---|
| `tenancy.ErrNotFound`, `tenancy.ErrNotHere`, a missing row | `not_found` |
| `tenancy.ErrSuspended` | `organization_suspended` |
| `tenancy.ErrGone` | `gone` |
| `tenancy.ErrConflict`, `tenancy.ErrInvalidState`, `tenancy.IsConflicting` | `conflict` |
| `tenancy.IsDuplicate` | `already_exists` |
| `tenancy.IsRefusedValue` | `unprocessable` |
| `tenancy.IsBusy` | `unavailable`, with `Retry-After: 1` |
| `tenancy.IsTimeout`, `context.DeadlineExceeded` | `timeout` |
| `tenancy.IsOutcomeUnknown` | `outcome_unknown` |

### Mapped by the pipeline, not by `asProblem`

The pipeline maps these three errors before `asProblem` is reached. A handler that returns one of them is answered `internal_error`.

| Go error | Where | Code |
|---|---|---|
| `api.ErrUnauthenticated` from the `Authenticator` | `pipe.authenticate` in `kernel/api/run.go` | `unauthenticated` |
| `api.ErrDenied` from the `Authorizer` | `pipe.authorize` in `kernel/api/run.go` | `not_found` inside an Organization, `forbidden` on a global route |
| A cursor that fails `CursorCodec.Decode` | `Call.Page` in `kernel/api/cursor.go` | `invalid_cursor` |
