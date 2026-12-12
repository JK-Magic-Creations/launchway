# Data layer architecture

<Status s="built" />

This page describes the components of the data layer in `kernel/data`, how a request travels through them, how a migration run behaves, which invariants hold and where each is enforced, and why the design is the way it is. For the short version see the [concept page](../concepts/data-layer.md); for the mechanisms see the [internals](../internals/data-layer.md).

## Components

| Component | Source | Responsibility |
|---|---|---|
| `Pool` | `kernel/data/pool.go` | Owns the connections. Applies the three timeouts to every session. Checks the login when it opens. |
| `Pool.InTx` | `kernel/data/tx.go` | Runs a function in one transaction on a connection of its own. Classifies failures. Optionally reruns the function. |
| `handle` (the `DBTX` seen by callers) | `kernel/data/tx.go` | The transaction handle: `Exec`, `Query`, `QueryRow` and nothing else. |
| `CheckApplicationLogin` | `kernel/data/logins.go`, `queries/logins.sql` | Reads the catalog and refuses a login with more power than the application may have. |
| `Migrate` | `kernel/data/migrate.go` | Applies pending migrations as the owner login under a cross-process lock and records each in the ledger. |
| `Load`, `Source`, `Fingerprint` | `kernel/data/source.go` | Reads and validates migration files of the kernel and of each registered source. |
| `plan` | `kernel/data/plan.go` | Compares files with the ledger and decides what is pending or what must stop the run. |
| `setup` | `kernel/data/setup/*.sql` | Templates that prepare a database for the three logins and set the rights of each schema. |
| `InChunks`, `BulkChunk` | `kernel/data/bulk.go` | Splits a large write into chunks of at most 1000 rows. |
| Migration check | `tools/migcheck` | Build-time check of migration files, the migrated catalog and the query files. |
| Generated queries | `sqlc.yaml`, `kernel/data/internal/dbq` | Typed Go generated from `.sql` files. |

The tenancy part wraps `Pool.InTx` and is the intended importer of the data layer. It is described in [multi-tenancy](../architecture/tenancy.md); the data layer itself knows nothing about Organizations except for the name of one session setting, `data.OrgSetting`.

## Request flow

A caller asks for a transaction with either a `Check` function or the `Unbound` option; with neither, or both, `InTx` returns `ErrNoCheck` before touching the database.

```mermaid
%% alt: Sequence of a transaction through Pool.InTx: acquire a connection with a bounded wait, begin, set limits and read the Organization setting in one statement, run the function, run the check, commit, release or close the connection.
sequenceDiagram
  participant C as Caller
  participant I as Pool.InTx
  participant P as pgx pool
  participant D as PostgreSQL
  C->>I: InTx(ctx, opts, fn)
  I->>I: need Check xor Unbound
  I->>P: Acquire (bounded by AcquireTimeout)
  P-->>I: connection or ErrPoolExhausted
  I->>D: BEGIN (isolation, access mode)
  I->>D: set_config timeouts, read launchway.org
  D-->>I: setting empty, or ErrStaleBinding
  I->>C: fn(ctx, handle)
  C->>D: generated queries through the handle
  C-->>I: nil or error
  I->>D: Check(ctx, handle) when set
  I->>D: COMMIT
  D-->>I: ok, conflict, or no answer
  I->>P: release, or close the connection
```

*Figure: One attempt of a transaction. The serialization-failure and deadlock path loops back to Acquire only when the caller set `RerunUpTo`.*

Points that follow from the code:

- The timeouts are set again with `set_config(..., true)` inside the transaction, so a connection that arrives through a pooling proxy or was changed by an earlier user still runs under them.
- The same statement reads `launchway.org`. A non-empty value means the connection carries a binding made outside a transaction; the transaction is not run (`ErrStaleBinding`) and the connection is closed instead of reused.
- Nothing is wiped when a connection returns to the pool. A connection is closed instead of reused after a commit with an unknown outcome, a stale binding or a failed rollback.
- The default is one run. When the database reports a serialization failure (`40001`) or a deadlock (`40P01`) the caller receives `ErrConflict`, unless `TxOptions.RerunUpTo` says the function is safe to run again. Reruns wait with exponential back-off and jitter and stop at once if the context ends.

## Migration run

```mermaid
%% alt: State diagram of a migration run: lock, read ledger, plan, apply each pending file, unlock; with the refusal states for a changed, missing, out-of-order file or a wrong login.
stateDiagram-v2
  [*] --> Connected
  Connected --> Refused: login is not the owner (ErrNotOwner)
  Connected --> Waiting: advisory lock held by another runner
  Waiting --> Locked: lock acquired
  Connected --> Locked: lock acquired
  Locked --> Planned: ledger read, files compared
  Planned --> Refused: changed, missing or out of order
  Planned --> Applying: pending files
  Planned --> Done: nothing pending
  Applying --> Applying: next file
  Applying --> Failed: file or lock timeout exhausted
  Applying --> Done: all recorded
  Failed --> [*]
  Refused --> [*]
  Done --> [*]
```

*Figure: States of `Migrate`. The ledger row of a file is written in the same transaction as the file, so a failed file leaves nothing behind.*

Each source (the kernel, then each module by name) owns one schema named after it. Files run in numeric order. A transactional file runs in a transaction together with the schema creation, the fixed grants for the schema and the ledger row. A `.notx.sql` file runs outside a transaction, and its ledger row follows.

## Invariants and where they are enforced

| Invariant | Enforced in code | Enforced in the database | Enforced by gates |
|---|---|---|---|
| Queries go through the handle only | The handle has three methods and returns rows that do not expose the connection. Extra query modes and rewriters are refused. | A call carries one statement; the server refuses a text with several. | `database-driver`, `driver-paths`, `statement-call` and `reflection` rules in `quality/rules.json`. |
| No SQL text in Go | | | `sql-text` and `embedded-sql` rules. |
| Generated code matches its source | | | The `generated` gate, and the layout rules of `migcheck` for `sqlc.yaml`. |
| The server does not run as a powerful login | `CheckApplicationLogin` in `Open` | The grants in `grants.sql`; the `lw_refuse_ddl` event trigger refuses DDL from the application and read logins. | Tests try each way of holding more power. |
| Every transaction is bounded | Three timeouts set per transaction, bounded wait for a connection | Timeouts also stored on the application and read logins by `access.sql` | |
| A transaction states its binding | `ErrNoCheck` | | `unbound-transaction` rule allows `Unbound` only in the server wiring, the migration runner, the migration check and test helpers. |
| Applied migrations are immutable | `plan` compares checksums | `UNIQUE (source, version)` and checksum checks on the ledger | |
| Tables follow the conventions | | Catalog read of a throwaway migrated database | `migcheck` statement, catalog and query rules, run by the `arch` gate. |

## Failure modes

| Situation | Result |
|---|---|
| Caller's context canceled or past its deadline | `ErrCanceled` or `ErrDeadline`, wrapping the driver error. |
| Statement longer than the statement timeout | `ErrStatementTimeout`. |
| Wait for a lock longer than the lock timeout | `ErrLockTimeout`. |
| Transaction idle past the limit | `ErrIdleInTransaction`. |
| Serialization failure or deadlock, no rerun allowed | `ErrConflict` after one run. |
| Write in a read-only transaction | `ErrReadOnly`. |
| Every connection held for longer than `AcquireTimeout` | `ErrPoolExhausted`; the function is not run. |
| Commit does not answer | `ErrOutcomeUnknown`; the connection is closed. The caller must read before repeating the work. |
| Check before commit refuses | Rollback, `ErrCheckFailed`. |
| A migration waits for a lock | It gives up after `LockTimeout` and is retried with back-off, up to `LockRetries` times. |
| A concurrent index build fails and leaves an invalid index | The next run drops it and builds again; a file that leaves one behind fails with `ErrInvalidIndex`. |

Tests of the data layer run against a real PostgreSQL. Examples: `TestNoRerunWithoutTheCallersWord` and `TestInTxRetriesAreBounded` (rerun behavior), `TestACommitThatDidNotAnswerIsReportedAsUnknown`, `TestTwoRunnersMigrateOnceBetweenThem`, `TestAFailedMigrationLeavesNothingOfItselfBehind`, and `TestTheCheckRefusesEveryWayToHoldMorePower`.

## Scale characteristics

One measurement exists. `BenchmarkSmallTransaction` in `kernel/data/cost_test.go` measures a begin, the limits, one statement and a commit on a warm pool of one connection. It is a benchmark that reports a number; no test asserts a limit on it. No other throughput figure is asserted by a test, so none is published here.

## Security considerations

- The application login cannot run DDL, own objects, bypass row-level security, belong to another role or hold `TRUNCATE`, `TRIGGER` or `REFERENCES`. The check reads the facts from the database, so it holds whatever the setup did.
- The event trigger lives in the `lw_guard` schema owned by the administrator, not the owner login, so the login that migrates cannot drop or disable it. A test attempts each of those as the owner.
- A database address that sets a setting in the `launchway.` namespace is refused, so no binding can be set at connection time for every transaction.
- Large-object functions sit outside row-level security. `access.sql` revokes them from everyone but the administrator.

## Design decisions

**D1. One handle with three methods instead of the driver's transaction type.** The driver type gives access to batches, bulk copy and the connection. A narrow handle makes "all statements are generated, single, bounded" checkable. Alternative considered: pass the driver transaction and rely on review; rejected because a gate cannot tell a safe use from an unsafe one.

**D2. Run once by default; rerun only on the caller's word.** A function may hold state outside the transaction, so an automatic rerun can repeat a side effect. `RerunUpTo` makes the safe case explicit and the default visible as `ErrConflict`.

**D3. Check xor Unbound.** A transaction with no pre-commit check is a visible choice rather than an omission. The cost is one extra field on every call.

**D4. No connection reset on release.** Resetting each connection costs a round trip; the handle cannot change session state, and every transaction asserts the Organization setting is empty at its start. The data conventions page records that resetting every connection cost measurably more per transaction.

**D5. A polling advisory lock for migrations.** `pg_try_advisory_lock` is asked repeatedly rather than waited on in one statement, because a waiting statement holds a snapshot that a concurrent index build in the runner holding the lock would wait for.

**D6. Source-per-schema with fixed grants.** No migration writes `GRANT`, `CREATE POLICY` or `CREATE SCHEMA`; the runner and one function do. This makes the rights uniform and reviewable.

See also the [quality gates](../architecture/quality-gates.md) that enforce these rules and the [job queue](../architecture/job-queue.md), which is In review and uses this layer.
