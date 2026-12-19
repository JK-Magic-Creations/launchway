---
title: "Setup and login check: internals"
level: internals
status: exists
question: "How are the four logins made, and how are the application and erase logins checked?"
---

# Setup and login check: internals

**Question.** How are the four logins made, and how are the application and erase logins checked?

**Up:** [Data layer](../../architecture/data/index.md)  
**Down:** [Configuration](../../reference/configuration.md)

## Code map

| Symbol | File | Role |
|---|---|---|
| `setup.Files`, `setup.Render`, `setup.Logins`, `setup.Vars` | `kernel/data/setup/doc.go` | Embedded SQL templates, rendered with the login and schema names |
| `access.sql`, `database.sql` | `kernel/data/setup/` | Run once per database by the administrator |
| `schema.sql`, `grants.sql`, `ledger.sql`, `drop_index.sql` | `kernel/data/setup/` | Run by `Migrate` |
| `CheckApplicationLogin`, `ErrLoginTooPowerful` | `kernel/data/logins.go` | The 17 conditions |
| `LoginFacts` | `kernel/data/queries/logins.sql` | One catalog query for the session login |
| `pinnedFunctions`, `pinnedSettings` | `logins.go` | What the login may hold beyond the default |
| `Open` | `kernel/data/pool.go` | Pings, then runs the check |
| `OpenErase`, `requireErase`, `ErrNotErase`, `Pool.Erase` | `kernel/data/pool.go`, `logins.go` | Opens the pool of the erase login: the session login must be the erase login's name, then the check |

## Algorithm

### Setup

`Render` replaces the six placeholders Owner, App, Read, Erase, Schema and Index, written in double braces with a leading dot, with the names in `setup.Logins` and `setup.Vars`, two more with the pinned list of the tables that only grow (`setup.AppendOnly`), and LongestTransaction with `setup.LongestTransaction` in milliseconds. A login name must match `^[a-z][a-z0-9_]{0,39}$`, and the four names must differ; `TestBadNamesAreRefused` covers both. The administrator creates the four logins, then runs `access.sql` and then `database.sql` on each database. The migration runner runs `grants.sql` and `ledger.sql` after every migration, so the rights of the erase login on a partition made later are set the day it is made.

| Script | Run by | Effect |
|---|---|---|
| `access.sql` | Administrator, every database | Revokes all database rights from `PUBLIC`; grants `CONNECT` to the four logins and `CREATE` to the owner; sets `statement_timeout` 30 s, `lock_timeout` 5 s and `idle_in_transaction_session_timeout` 30 s on the application, read and erase logins; sets `transaction_timeout` to `setup.LongestTransaction` (60 s) on the application, read and erase logins, the three the server connects as; sets `default_transaction_read_only = on` on the read login; revokes the large-object functions (`lo_*`, `loread`, `lowrite`) from `PUBLIC` |
| `database.sql` | Administrator, once per database | Gives the owner the `public` schema and removes `PUBLIC` from it; revokes default `EXECUTE` on the owner's future functions from `PUBLIC`; creates schema `lw_guard`, function `lw_guard.refuse_ddl()` and the event trigger `lw_refuse_ddl` on `ddl_command_start` |
| `schema.sql` | `Migrate`, before each file | `CREATE SCHEMA IF NOT EXISTS` for the source's schema, authorized to the owner login |
| `grants.sql` | `Migrate`, after each file | `USAGE` on the schema to the application and read logins; `SELECT`, `INSERT`, `UPDATE`, `DELETE` on tables and `USAGE`, `SELECT`, `UPDATE` on sequences to the application login; `SELECT` to the read login |
| `ledger.sql` | `Migrate`, after each kernel file | Revokes `INSERT`, `UPDATE`, `DELETE` on `kernel.schema_migrations` from the application login; grants `EXECUTE` on `kernel.bind_for_write(text, uuid)` to the application login and on `kernel.sweep_batch(text, text, integer)` to the application and erase logins; grants the erase login `USAGE` on the kernel's schema and `SELECT` on the columns `id`, `state` and `home_cell` of `kernel.organizations`; on every table of `setup.AppendOnly` and each of its partitions, takes `UPDATE`, `DELETE` and `TRUNCATE` from every login, grants the application `INSERT` on every column but `txn_at`, and grants the erase login `DELETE`, and `SELECT` on `org_id`, `id` and `txn_at` only, on the erased ones and nothing on the others |
| `drop_index.sql` | `Migrate` | Drops one invalid index concurrently |

`lw_refuse_ddl` raises `insufficient_privilege` when `session_user` is the application, read or erase login. The administrator owns the trigger, so the owner login cannot drop it (`TestTheOwnerLoginCannotRemoveTheGuard`).

### Login check

`CheckApplicationLogin(ctx, db)` runs `LoginFacts` once, with the pinned functions and settings as arguments, and joins the names of the failed conditions into one `ErrLoginTooPowerful`.

| Condition | Catalog source |
|---|---|
| Is a superuser | `pg_roles.rolsuper` |
| Bypasses row-level security | `rolbypassrls` |
| Can create roles | `rolcreaterole` |
| Can create databases | `rolcreatedb` |
| Can replicate | `rolreplication` |
| Owns tables, views, sequences or foreign tables | `pg_class.relowner`, kinds `r p v m S f` |
| Owns schemas | `pg_namespace.nspowner` |
| Owns functions | `pg_proc.proowner` |
| Can create in a schema other than `pg_*` and `information_schema` | `has_schema_privilege(..., 'CREATE')` |
| Can create schemas | `has_database_privilege(..., 'CREATE')` |
| Is a member of another role, however granted | `pg_auth_members` |
| Owns any object | `pg_shdepend` with `deptype = 'o'` |
| Holds `EXECUTE` on a function whose ACL is not the default and that is not pinned | `pg_proc.proacl`, `has_function_privilege` |
| Holds a right on a server setting | `pg_parameter_acl` |
| Is named in default privileges | `pg_default_acl` |
| Has a stored setting other than the four pinned | `pg_db_role_setting` for this login, the database or everyone |
| Holds `TRUNCATE`, `TRIGGER` or `REFERENCES` on a table | `has_table_privilege` |

`Open` calls the check after the ping. The checks (the ping, the login check and `checkLongestTransaction`) run on one connection of their own, opened with `statement_timeout` set to the start-up budget as a start-up parameter: the larger of 30 s and the configured `StatementTimeout`. They are catalog queries whose time grows with the load of the server, so a pool configured with a short `StatementTimeout` still starts, and no statement of the start runs under that timeout. The connection is closed afterwards; the pool's own connections never carry the budget, and every transaction of the pool still sets the configured timeout for itself. A pool opened under a failing login is closed and `Open` returns the error. `OpenErase` first reads the session login and refuses any name but the erase login's with `ErrNotErase` (the owner, application and read logins and a superuser alike), then runs the same check: the erase login holds no right the check refuses, since its one pinned function is `kernel.sweep_batch` and its settings are the three timeouts. No server calls `Open` on `main`: `cmd/server` is a placeholder. The check reads `session_user`; a role switched to with `SET ROLE` is not checked.

### Upgrading an installation made with three logins

An installation made before the erase login existed has three logins. `Migrate` checks, after it has checked the owner and before it takes its lock or changes anything, that every login of `setup.Logins` exists (`requireLogins`, query `MissingLogins`), and refuses with `ErrMissingLogin`, naming each missing login. To upgrade, the administrator:

1. creates the erase login, `CREATE ROLE <name> LOGIN PASSWORD ...`, with none of `SUPERUSER`, `BYPASSRLS`, `CREATEDB`, `CREATEROLE` or `REPLICATION` (`NOINHERIT` is recommended), and gives the name in the configuration;
2. runs `access.sql` again on every database (it grants `CONNECT` and sets the timeouts, and is safe to run again) and replaces the function `lw_guard.refuse_ddl` with the one `database.sql` now makes, which also refuses DDL from the erase login (`database.sql` itself is not safe to run again: run its function as `CREATE OR REPLACE FUNCTION`). Without this step the erase login is still held by its missing rights, but not by the second lock;
3. migrates: `ledger.sql` runs after the kernel's migrations and grants the erase login its rights on the ledger, and takes the right to delete from the ledger away from the owner.

`TestMigrateRefusesALoginThatDoesNotExistBeforeChangingAnything` shows the refusal and that a later run with the four logins applies every migration.

### The longest transaction

A pool, `Open` and `OpenErase` alike, opens only on a login held to the longest transaction: after the login's own check, `checkLongestTransaction` reads the session's `transaction_timeout` and where it came from (query `TransactionLimit`), and refuses with `ErrNoLongestTransaction` a value of zero, one above `LongestTransaction`, or one that is not stored on the login (an address that sets it, or the server's default). The value it read is the pool's limit: every transaction sets it for itself, or its `MaxDuration` when shorter (`limits.apply`), so a session value left on a pooled connection does not carry. `InTx` refuses a `MaxDuration` above `LongestTransaction` with `ErrPastLongestTransaction` before it begins. The database keeps a running `transaction_timeout` when a shorter one is set inside the transaction, so `limits.apply` turns the running one off and sets the shorter one in the same statement. The reads of the trails rely on the bound (see [Reading the trail](../../concepts/audit-trail.md)). The owner login is not held to it: it writes no entry, because a migration file cannot hold a statement that writes a row or changes a login (`unlisted-statement`, `wall-form` and their fixtures `insert`, `update`, `delete`, `merge`, `copy`, `call`, `do-block`, `write-in-a-with`, `alter-role-set` and `alter-role-in-database-set`), and only the migration runner holds the owner login.

An installation set up before this limit existed upgrades in one step: the administrator runs `access.sql` again on every database (`server database-script` prints it; it is safe to run again). Until then the server refuses to start with `ErrNoLongestTransaction`, whose message says exactly that. `TestAPoolOpensOnlyOnALoginHeldToTheLongestTransaction`, `TestAMaxDurationPastTheLongestTransactionIsRefused`, and `TestTheLoginsLimitEndsATransactionThatHoldsOnPastIt`: a transaction that holds on past the login's limit is ended by the database and reported as `ErrTransactionTimeout`.

## State machine

None. Setup scripts are idempotent where they say so (`access.sql` begins "Safe to run again"); `database.sql` creates a schema and a trigger and fails on a second run.

## Transactions and locks

The check is one `SELECT` and takes no lock. `Migrate` runs each setup script through the simple protocol inside the migration transaction, as the owner login, so the grants of a file's schema commit with the file.

## Concurrent cases

None. A role changed after `Open` is not seen until the next start.

## Complexity and scale

`LoginFacts` scans `pg_class` and `pg_proc` for the login: the cost grows with the number of tables and functions in the cluster, once per pool opening. No test measures it.

## Constants

| Name | Value | File |
|---|---|---|
| Statement timeout on the logins | 30 s | `access.sql` |
| Lock timeout on the logins | 5 s | `access.sql` |
| Idle-in-transaction timeout on the logins | 30 s | `access.sql` |
| `setup.LongestTransaction` (`data.LongestTransaction`): `transaction_timeout` on the application, read and erase logins | 60 s | `setup/doc.go`, filled into `access.sql` |
| `pinnedFunctions` | `kernel.bind_for_write`, `kernel.sweep_batch` | `logins.go` |
| `pinnedSettings` | `statement_timeout`, `lock_timeout`, `idle_in_transaction_session_timeout`, `transaction_timeout`, `default_transaction_read_only` | `logins.go` |
| Login name | `^[a-z][a-z0-9_]{0,39}$` | `setup/doc.go` |

## Errors

| Error | Cause |
|---|---|
| `ErrLoginTooPowerful` | One or more of the 17 conditions; the message lists them |
| `data: check the login: ...` | The catalog could not be read |
| `ErrNotOwner` | `Migrate` was given a login that is not the owner |
| `ErrNotErase` | `OpenErase` was given a login that is not the erase login |
| `ErrMissingLogin` | `Migrate` is configured with a login the server does not have; nothing was changed |
| `ErrOwnerTooPowerful` | `Migrate` was given an owner that can switch row-level security off; see [Migration runner](migration-runner.md) |

## Tests

`kernel/data/logins_test.go`: `TestTheApplicationReadAndEraseLoginsPassTheCheck`, `TestOpenEraseOpensOnlyTheEraseLogin`, `TestOpenEraseHoldsTheEraseLoginToTheCheck`, `TestTheOwnerAndTheSuperuserFailTheCheck`, `TestOpenRefusesToStartUnderTheOwnerLogin`, `TestCheckReportsADatabaseThatCannotBeAsked`, `TestTheCheckRefusesEveryWayToHoldMorePower` and `TestTheReadLoginGainsNothingByTurningOffReadOnly`. The last shows that the read login may turn off `default_transaction_read_only` for its session and still has `SELECT` only. `kernel/data/setup/setup_test.go`: `TestEveryScriptRendersWithTheNamesFilledIn`, `TestBadNamesAreRefused`. `internal/testlib/db_test.go`: `TestApplicationLoginRunsNoDDL` (the application and the erase login), `TestReadLoginReadsAndCannotWrite`, `TestTheOwnerLoginCannotRemoveTheGuard`, `TestReadURLAndEraseURLNameTheirLoginOnTheSameDatabase`. `kernel/data/erase_test.go`: `TestTheEraseLoginHoldsOnlyTheRightsOnTheLedger` reads the erase login's rights on every relation of the database; `TestTheEraseLoginCannotEraseTheLedgerOfAnOrganizationThatIsNotBeingDeleted`, `TestTheEraseLoginErasesOnlyTheBoundOrganizationBeingDeleted`, `TestTheEraseLoginTouchesNothingButTheLedger` and `TestTheEraseLoginReadsNothingOfTheLedgerButItsKey` run its statements for real.
