# Database engines: the `launchway-db` contract

`launchway-db` is a small program that a pipeline step runs to read or change a database through the database's own
migration engine, and that writes one result file saying what it did. This page is its contract: the verbs, the flags,
the result format `launchway-db/1` field by field, the error kinds and exit codes, the size limits, and what the first
engine, Alembic, supports and does not. For a walk-through, see [Change a database from a step](../howto/database-changes-from-a-step.md).

> **Verified** on 2026-11-29 against Alembic 1.14.1 and 1.20.1 (the oldest the contract names, and the newest at the
> time) with the `psycopg2` driver and PostgreSQL 17, by the contract test in `cmd/launchway-db`, which the product's
> own pipeline runs on every change. That test covers `describe`, `current`, `pending` and `preview` on an empty
> database, `apply` of a two-revision project and a second `apply` that does nothing, an unknown revision, two heads,
> a lock timeout (retried, and not retried), two applies at once, a superuser address, and the address and password
> appearing nowhere in any output. **Not verified:** other databases than PostgreSQL, other drivers than `psycopg2`
> (the address handling for `asyncpg` is covered by unit tests only), and a real Runner placing the program in a
> Kubernetes pod.

## What it is

The program does not talk to your database to change it: Alembic does. `launchway-db` starts Alembic as a child
process, reads what Alembic prints, checks what it can before Alembic is asked to change anything, and turns the
outcome into one JSON document with a fixed shape that does not depend on the engine. A second engine would write the
same document, so whatever reads it (a person, a later step, a record of the Flight (run)) does not change with the engine.

It reaches a step through a Runner that lists it under [`tools`](runner-config.md#tools), at
`/launchway/bin/launchway-db`. It is built from its own program, so it does not carry the web interface, and it ships in
the Launchway image at `/usr/libexec/launchway/launchway-db`.

## Running it

```text
launchway-db <verb> --dir DIR [flags]
```

Every verb needs `--dir` and the database address in the variable named by `--url-from`, even `describe`, which does
not connect. The address is read from the variable, which is then removed from the program's own environment; it is
never taken from the command line.

| Flag | Default | Meaning |
|---|---|---|
| `--engine` | `alembic` | The migration engine. Only `alembic` exists; any other value answers `not_supported` |
| `--dir` | required | The project directory: where the engine runs and where the change files are. Absolute or relative |
| `--config` | the engine's own | The engine's configuration file, passed to Alembic as `-c` |
| `--command` | `alembic` | The engine's program. Refused on a step that reads a [limited secret store](runner-config.md#limit-a-store-by-branch-and-event) |
| `--url-from` | `DB_URL` | The variable that holds the database address (the step's [secret reference](pipeline.md#secret-references) puts it there) |
| `--url-to` | `DATABASE_URL` | The variable the engine reads the address from. Your `env.py` must read this one. An upper-case name (`A-Z`, `0-9`, `_`) |
| `--target` | `heads` | `heads`, `head`, or a full revision id |
| `--lock-wait` | `10m` | How long `apply` waits for the database lock before it answers `busy` |
| `--retries` | `10` | Retries after a lock timeout; `0` for none. See [the retry rule](#retry) |
| `--retry-budget` | `15m` | The longest all retrying may take |
| `--timeout` | `45m` | The longest the whole run may take. One Alembic command may take 15 minutes at most |
| `--result` | none | Where to write the result JSON. Inside the working directory, and not a symbolic link |
| `--sql` | none | Where to write the preview SQL, with the same rules |
| `--outputs` | off | Also append the [outputs](#outputs) to `$LAUNCHWAY_OUTPUTS` |
| `--pass-env NAME` | none | A variable the engine may inherit; repeat the flag for more. See [what the engine gets](#environment) |

Two more words are not verbs: `launchway-db version` prints the version, and `launchway-db self-check` proves, without a
database, that this build can do the work. A Runner runs `self-check` when it starts and does not start if a tool fails it.

## Verbs

| Verb | What it does | Changes the database |
|---|---|---|
| `describe` | Says which engine and version, the database family (from the address's scheme), the verbs supported, and whether the family's DDL is transactional | no |
| `current` | The revisions the database is at | no |
| `pending` | The changes between the database and the target, oldest first, each with its file and checksum | no |
| `preview` | `pending`, and the SQL they would run, written to `--sql` with its `sha256`. Needs `--sql`: without it the answer is `invalid_input`, exit 2, before anything is asked. Fails if the engine cannot produce the SQL (see [preview](#preview)) | no |
| `apply` | Brings the database to the target. Does the [checks and takes the lock](#what-apply-does) first | **yes** |
| `verify` | In this release the same as `pending`: it reads the database and the change files, refuses an unknown revision or two heads, and lists what is pending. It does **not** compare checksums yet | no |
| `revert`, `mark` | Not supported: exit 3 and `not_supported`. There is no downgrade | no |

Only `apply` opens a session of its own to the database. The read verbs run Alembic with the address and nothing else,
so they do not check the role, the timeouts or the lock. The [rules for the address](#the-database-address) hold for
every verb.

### What `apply` does

In this order. Steps 1 to 5 change nothing. A refusal in them exits 2; a read of the engine that fails exits 1.

1. **Checks the address**: it is a URL, its password is at least 8 bytes (shorter ones cannot be hidden reliably in
   output), and [the rules below](#the-database-address) hold.
2. **Opens a session and checks the role.** Refused with `unsafe_role` when the role is a superuser, can `SET ROLE` to
   one, is a member of `pg_execute_server_program`, `pg_write_server_files` or `pg_read_server_files`, or has
   `CREATEROLE` on a server older than PostgreSQL 16 (where it can grant itself any role). Also refused when the
   session acts as a different role than it logged in as, and when `lock_timeout` or `statement_timeout` is `0`
   (the message gives the `ALTER ROLE` that fixes it). Reported as warnings, not refusals: `CREATEROLE` (16 and later),
   `CREATEDB`, and `CONNECT` on the database granted to `PUBLIC`.
3. **Takes a session-level advisory lock** named after the database, trying with jitter until `--lock-wait`, then
   `busy`. The lock is released when the session ends, however it ends.
4. **Reads the state**: the revisions the database is at, the heads of the change files and the whole history. Two heads
   are refused (`multiple_heads`). A database revision the files do not know is refused (`unknown_revision`): this is the
   case of a database that a newer release has already moved past the image you are running. Nothing pending is a
   success, "no change", and Alembic's `upgrade` is not run.
5. **Previews**: writes the SQL for the pending changes when `--sql` is given. If the engine cannot, the reason goes in
   `preview_error` and the apply goes on.
6. **Applies**: `alembic upgrade`, after checking again that the lock is still held. On a lock timeout it may [retry](#retry).
7. **Checks**: reads the revisions again and requires them to be the target. The result is written, and only then
   is the lock released, so that a helper that is killed between the two leaves a result and not a changed database with
   none, and a second helper cannot start on a database whose result is not yet there.

## The database address

The address is a URL, in the form SQLAlchemy and the migration project's own `env.py` read. The helper accepts a
`+driver` part in the scheme (`postgresql+psycopg2://`, `postgresql+asyncpg://`) and hands the engine the address
exactly as given. For its own session it uses the same address with the `+driver` part removed.

- `apply` supports **PostgreSQL** (`postgresql://` and `postgres://`) only; another family answers `not_supported`.
- These rules are applied for every verb, to PostgreSQL addresses. (The helper's own `PG*` variables are refused by `apply`,
  the verb that opens a session; the engine never receives any `PG*` variable but three, whichever verb it is asked for.)
- Only these query parameters are accepted: `sslmode`, `ssl`, `sslrootcert`, `sslcert`, `sslkey`, `sslpassword`,
  `application_name`, `connect_timeout`, `target_session_attrs`, `channel_binding` and `gssencmode`. Any other is
  refused. `asyncpg`'s `ssl=true` is read as `sslmode=verify-full`.
- **`options` is refused**, and so is any other way of setting a timeout in the address. Different drivers handle these
  differently (`asyncpg` ignores `PGOPTIONS`), so a timeout set there could pass the helper's check and not protect the
  engine. Set the timeouts on the role instead.
- An address with **no TLS setting** whose host is not this machine (not `localhost`, a loopback address or a socket) is
  refused: the driver would silently fall back to plaintext. Write `sslmode=verify-full`, or `sslmode=disable` to accept
  plaintext on purpose.
- The helper's own environment may set only `PGSSLMODE`, `PGSSLROOTCERT` and `PGAPPNAME`. Any other `PG*` variable
  (`PGOPTIONS`, `PGSERVICE`, `PGHOST` and the rest) fails the program, because the driver would read it.

## The result: `launchway-db/1` {#result}

One JSON document, at most 1 MiB. It is written whatever happens once the flags are read: on success, on a refusal, on a failure, and when the
program itself fails. A flag the program cannot parse (an unknown flag, a missing value) is answered on the error output
with exit 2 and no result, because there is no `--result` to trust yet; so is a call with no verb. It is written atomically, so a reader never sees half of it. The reader the program ships
(`internal/dbadapter`) is strict: an unknown `format`, an unknown error kind, a missing required field or any value over
the limits below is refused.

```json
{
  "format": "launchway-db/1",
  "verb": "apply",
  "ok": true,
  "revision_before": ["a1b2c3d4e5f6"],
  "revision_after": ["b2c3d4e5f6a7"],
  "target": "heads",
  "changes": [
    {
      "id": "b2c3d4e5f6a7",
      "parents": ["a1b2c3d4e5f6"],
      "checksum": "70450b06db376a7a14e00a014e02ac67d76dc767b91c15ffcade265b3d2e1afd",
      "file": "migrations/versions/b2c3d4e5f6a7_add_a_note_column.py",
      "duration_ms": 44,
      "transactional": true
    }
  ],
  "sql_file": "db-preview.sql",
  "sql_sha256": "5e8388eb3a3cdec21ca28d7172a9ced96a037e7e253f06b7e96de60cfd07d49a",
  "engine_messages": ["INFO  [alembic.runtime.migration] Running upgrade a1b2c3d4e5f6 -> b2c3d4e5f6a7, add a note column"]
}
```

| Field | Type | Always present | Meaning |
|---|---|---|---|
| `format` | text | yes | `launchway-db/1`. The number changes only when a field changes meaning |
| `verb` | text | yes | The verb that ran |
| `ok` | boolean | yes | `true` when the verb did what was asked. When `false`, `error` says why |
| `describe` | object | `describe` only | `engine`, `engine_version`, `family` (for example `postgresql`), `verbs` (the verbs the engine supports) and `transactional_ddl` |
| `revision_before` | list of text | yes | The revisions the database was at when the verb began. Empty for an empty database |
| `revision_after` | list of text | yes | The revisions it is at now. For a read verb, the same as `revision_before`. After a failed `apply` it is read again, so it says how far the database got |
| `revision_after_unknown` | boolean | when `true` | The revision could not be read after a failure; `revision_after` is then empty and says nothing |
| `target` | text | when set | `heads` or the revision asked for |
| `changes` | list of objects | yes | The changes that were pending, oldest first. For `apply`, the changes the apply applied or tried |
| `changes[].id` | text | yes | The revision id |
| `changes[].parents` | list of text | yes | The ids this change follows |
| `changes[].checksum` | text | yes | The `sha256` of the change file, lower-case hex, with line endings read as `\n` so that the same file on another machine gives the same value |
| `changes[].file` | text | yes | The change file, relative to `--dir`, with `/` separators. No machine path |
| `changes[].duration_ms` | number | yes | **Approximate**: the time between the arrival of Alembic's "Running upgrade" lines on its error output. `0` for a change that was not applied |
| `changes[].transactional` | boolean | yes | Set by `apply` only: whether the database family's DDL is transactional (true for PostgreSQL). The read verbs always give `false`, because they do not apply anything. It says what the family can do, not that Alembic put this change in a transaction of its own: by default Alembic runs all pending changes in one |
| `sql_file` | text | when written | The preview file, as named by `--sql` |
| `sql_sha256` | text | when written | The `sha256` of that file |
| `engine_messages` | list of text | yes | What the engine said, at most the last 200 lines, each at most 4096 bytes. The address, the password in every form, the host name and the user name are replaced by `[redacted]` |
| `error` | object | when `ok` is false | `kind` (see below) and `message` (at most 4096 bytes) |
| `preview_error` | object | when no preview was made | Why the SQL could not be produced, with the same shape as `error`. The apply went on |

A change file's `checksum` is recorded and not yet compared with anything. The kind `checksum_mismatch` is in the
contract for the release that compares them; this release never answers it.

## Error kinds and exit codes {#errors}

The exit code is always the one the result's error kind maps to. A kind the program does not know would map to exit 1, the one code that never claims the
database was untouched.

| Exit | Meaning | Kinds |
|---|---|---|
| `0` | Done | none |
| `1` | The engine failed. The database may have changed: read `revision_after` | `failed`, `lock_timeout` |
| `2` | Refused before the helper changed anything: safe to run again once the cause is fixed | `multiple_heads`, `unknown_revision`, `busy`, `unsafe_role`, `invalid_input`, `unavailable`, `checksum_mismatch` |
| `3` | The verb or feature is not supported. Nothing was touched | `not_supported` |

| Kind | When |
|---|---|
| `lock_timeout` | The engine waited for a lock and the role's `lock_timeout` ended the wait. Retried only under [the retry rule](#retry); when it is not, or the retries are used up, this is the answer |
| `checksum_mismatch` | Reserved: an applied change no longer matches its file. Not produced in this release |
| `multiple_heads` | The change files have more than one head. The message lists them |
| `unknown_revision` | The database is at a revision the change files do not have (a newer release has migrated it, or the files are from another project), or `--target` is not a revision of the files |
| `failed` | The engine failed for another reason, or a check that should hold did not (the database is not at the target after `upgrade` returned, the lock was lost, a file could not be read). The message is the last line of the error, cut to 1000 bytes |
| `not_supported` | The verb (`revert`, `mark`), the engine or the database family is not supported |
| `busy` | Another `launchway-db` holds the database lock and did not let go within `--lock-wait` |
| `unsafe_role` | The role has more power than a migration may use, or no timeouts |
| `invalid_input` | A flag, a path or the address is wrong: an output path outside the working directory or a symbolic link, a missing `--dir`, an unreadable address, a refused address parameter |
| `unavailable` | The database could not be reached or read before anything was changed |

## Outputs {#outputs}

With `--outputs` the program appends these to the step's [outputs](pipeline.md#outputs), so a later step can read them. It
needs the variable `LAUNCHWAY_OUTPUTS`, which the runner sets for every step: with the flag and no variable the program
refuses (`invalid_input`, exit 2) and starts nothing, because a step that asked for outputs and has nowhere to put them
is a mistake.


| Output | Value |
|---|---|
| `outcome` | `applied`, `no_change`, the error kind (`lock_timeout`, `busy`, ...) or `failed` |
| `revision_before` | the revisions before, joined with `,` |
| `revision_after` | the revisions after, joined with `,` |
| `changes` | how many changes the result lists |
| `sql_sha256` | the hash of the preview file, or empty |

## Limits

| What | Limit |
|---|---|
| The result file | 1 MiB |
| The preview SQL file | 8 MiB |
| Changes in one result | 10,000 |
| Engine messages in one result | 200 lines, each at most 4096 bytes |
| Revisions in one list of a result; the length of a file name or a target | 1000; 4096 bytes |
| Revisions Alembic may list (`history`) | 10,000: a project with more migrations cannot be used |
| One revision id; the parents, dependencies and labels of one revision | 256 bytes; 1000 |
| What Alembic may print | 8 MiB on its standard output (the history and the preview SQL), 1 MiB on its error output. A read that prints more fails with `failed` |
| One Alembic command | 15 minutes |
| The whole program | `--timeout`, 45 minutes |
| Waiting for the database lock | `--lock-wait`, 10 minutes |
| Retrying | `--retries` tries and `--retry-budget`, 15 minutes |
| A revision file the helper hashes | 4 MiB |

## What the engine gets {#environment}

Alembic is started in its own process group, with a bounded run time and SIGTERM passed on (then SIGKILL after 10 seconds).
When the helper itself is killed, the kernel kills Alembic too. A program that starts a session of its own (`setsid`)
leaves the process group and is out of the helper's reach.

Its environment is built from nothing. It gets `PATH`, `HOME`, `LANG`, `LC_*`, `TZ`, `TMPDIR`, `VIRTUAL_ENV`,
`PYTHONPATH`, `SSL_CERT_FILE`, `SSL_CERT_DIR`, `PGSSLMODE`, `PGSSLROOTCERT` and `PGAPPNAME`, the variables named with
`--pass-env`, and the address in the `--url-to` variable. It never gets a `LAUNCHWAY_*` variable, the `--url-from`
variable, or any other `PG*` variable, even when `--pass-env` names it. So nothing else the secret store handed the
step reaches your migration code through the environment.

## What Alembic support covers, and where it stops {#alembic}

### Versions

Alembic 1.14 and later. The parser is tested against the recorded output of 1.14.1 and 1.20.1, and the
contract test runs both against a real server. It reads the output of `alembic heads -v`, `current -v` and
`history -v` and does not use `--check-heads`, which only exists from 1.17.1. A project whose application prints text
to standard output while Alembic runs (before Alembic's first `Rev:` line) fails the read.

### Your `env.py`

It must read the address from the variable `--url-to` names (`DATABASE_URL` by default), must call
`context.begin_transaction()` (the stock `env.py` does), and its `alembic.ini` must let Alembic's own log through to the
error output at `INFO` (the stock one does): the helper reads "Will assume transactional DDL." and the "Running upgrade"
lines from there.

### Checksums

Alembic has none. The helper hashes each change file itself, so the checksum says which bytes of Python
ran, not what they did.

### Preview {#preview}

The SQL comes from `alembic upgrade --sql`, Alembic's offline mode. A migration that has to look at
the database to decide what to do (for example `sa.inspect(op.get_bind())`) cannot run offline: the preview is then
unavailable, `preview_error` says so with kind `not_supported`, `sql_file` and `sql_sha256` are absent, and `apply`
goes on. A `preview` verb fails in that case. The SQL is what the migration would emit offline; it is evidence for a
reviewer, not a guarantee of what the live run does. It is not a check that the SQL is safe.

### Duration

`duration_ms` is the time between log lines on the error output, so it includes everything the engine did
between them, and the last change's time runs to the end of the command. Use it to compare, not to measure.

### Transactions

On PostgreSQL, Alembic runs all pending changes in one transaction when `env.py` is the stock one: a
failure rolls all of them back, and `revision_after` equals `revision_before`. A project whose `env.py` uses
`transaction_per_migration`, or a change that uses `autocommit_block`, `COMMIT` or `CREATE INDEX CONCURRENTLY`, can leave
some changes committed. The helper reads the revisions again after a failure and reports them in `revision_after`, and it
never retries such a project.

### The retry rule {#retry}

A lock timeout is retried only when all of these hold, because running a change twice is
worse than failing once:

- the final line of the engine's error is the lock timeout (not something the migration printed earlier);
- the database family has transactional DDL (PostgreSQL), and Alembic said it assumed transactional DDL;
- no change ran to its end: the log shows at most one "Running upgrade" line, the change that was in progress;
- the revisions are the ones the apply began at;
- no change file and not `env.py` contains `autocommit_block`, `commit`, `concurrently` or `transaction_per_migration` (a
  comment that contains the word stops retries too, on purpose), and `env.py` is found next to the folder of the change
  files and calls `begin_transaction`;
- the count of `--retries` and the `--retry-budget` are not used up.

The wait before retry *n* starts at 5 seconds, doubles up to 2 minutes, and adds up to a quarter of jitter. Ten retries
wait about 12 minutes without the jitter, about 14 on average with it and up to about 15; the `--retry-budget` of 15
minutes is checked before each retry, so the tenth is often cut off and the last wait can end after the budget. It is strict on purpose: a lock timeout on the third of three changes cannot be told from one
that committed along the way, so it is not retried, and a person decides.

### No downgrade

`revert` is not offered. After a successful `apply` the schema is never reverted by Launchway. A
rollback of the application (a [Rollback](../guide/words.md) step) puts back the previous image only, so a migration must
leave the previous release able to run on the new schema.

### Other engines and families

Only Alembic exists, and `apply` only on PostgreSQL. The contract is the same for any
engine added later; the checks of the role and the lock are PostgreSQL's.

## See also

- [Change a database from a step](../howto/database-changes-from-a-step.md): the whole set-up, step by step.
- [Runner configuration: Tools](runner-config.md#tools) and [limit a store by branch and event](runner-config.md#limit-a-store-by-branch-and-event).
- [Pipeline file](pipeline.md): `secrets`, `runner`, `artifacts` and `outputs`.
