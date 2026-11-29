# Change a database from a step

This guide shows how a pipeline step changes a PostgreSQL database with the migrations your application already has
(Alembic), through `launchway-db`, and how to set it up so that the step has no more power than a migration needs. It is
for operators who run Launchway on Kubernetes and the people who write pipelines for them. The contract of the program
is in [Database engines](../reference/database-engines.md).

> **Verified** on 2026-11-29: `launchway-db` against real Alembic 1.14.1 and 1.20.1 and PostgreSQL 17, with a
> least-privilege role and its timeouts set on the role (the contract test, run by Launchway's own pipeline); the step
> below passes `launchway validate`; the runner settings load. **Not verified:** a Flight (run) that migrates a real
> application database through a Runner in a Kubernetes cluster, the network policy, and a store in a real Vault. Treat
> the cluster parts as a plan until you have run them once against a copy of your database.

## What you get, and what you do not {#what-you-get}

You get one step that applies the pending migrations of one database, refuses to do it when something is wrong, and
leaves a result file saying what it did. You do not get a record of the change in Launchway's change history (a plain
step makes none), a backup before it, a rehearsal on a copy, a check that a migration is safe to run on a busy table, or
a way back: there is no downgrade. [What the checks do and do not protect against](#checks) lists each.

## What you need

- PostgreSQL, and a project whose migrations are Alembic 1.14 or later. Its `env.py` reads the database address from the
  variable `DATABASE_URL` and calls `context.begin_transaction()`, as the one Alembic generates does.
- Launchway on Kubernetes, and a Runner you can configure. The Runner must run from the Launchway image: the program
  is at `/usr/libexec/launchway/launchway-db` there.
- A Git host where `main` is protected: the credential this step uses is as safe as the branch it is limited to.

## 1. Make the migration role {#role}

A migration needs a role that owns the objects it changes and nothing more. The program checks this before it lets Alembic
change anything, and refuses a role that is a superuser, can become one, can read or write server files or run programs
through the `pg_*` roles, or has no timeouts.

```sql
-- as an administrator
CREATE ROLE shop_migrate LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE PASSWORD '...';  -- a long random password
ALTER ROLE shop_migrate SET lock_timeout = '5s';
ALTER ROLE shop_migrate SET statement_timeout = '15min';
ALTER DATABASE shop OWNER TO shop_migrate;
REASSIGN OWNED BY shop_owner_today TO shop_migrate;  -- the role that owns the tables now, if it is another one
REVOKE CONNECT ON DATABASE shop FROM PUBLIC;
GRANT CONNECT ON DATABASE shop TO shop_migrate;
```

Two things to know:

- **Set the timeouts on the role**, not in the address. The program refuses an `options` parameter in the address, and
  `apply` refuses any `PG*` variable (`PGOPTIONS` and the like) in its environment. Drivers differ in what they read
  (`asyncpg` ignores `PGOPTIONS`), so a timeout set there could pass the check the program makes and still not apply to
  Alembic's own connection. A setting on the role applies to every connection that logs in as it. Without a
  `lock_timeout`, a migration that needs a lock held by a busy table waits for it without limit, and every query that
  needs that table queues behind the migration.
- **The application should not log in as this role.** Give the application its own role with only the data access it
  needs, and let `ALTER DEFAULT PRIVILEGES FOR ROLE shop_migrate ...` grant it access to what migrations create.
  Connect to the database directly or through a connection-pooling proxy in session mode: the program holds a session-level advisory lock,
  which a proxy in transaction mode would not keep.

The address, as the secret will hold it (the `+psycopg2` part names the driver your `env.py` uses):

```text
postgresql+psycopg2://shop_migrate:PASSWORD@db.shop.svc:5432/shop?sslmode=verify-full
```

Use `sslmode=verify-full`. An address with no TLS setting to a host that is not on the same machine is refused, because
the driver would fall back to plaintext without a word; `sslmode=disable` says you mean it. The password must be at least
8 bytes, so that it can be found and hidden in output.

## 2. Keep the address in a store limited to one branch {#store}

A secret store reaches a step as a variable of the whole step. A store with no limits can be read by any Flight of the
Repository, including one started by a push to a feature branch, which can change the pipeline text. So the store that
holds this address says which Repository, which key, which branch and which event may read it. The Runner enforces it,
from two values the server writes into the lease, which a pipeline cannot set.

<!-- validate-config runner -->
```yaml
server: https://launchway.example.com
name: shop-db
executor: kubernetes
kubernetes:
  namespace: shop-db-steps
  pod: per-step
tools: [launchway-db]
accept:
  projects: [shop]
  executors: [kubernetes]
  pull_requests: false
  drafts: false
secrets:
  shop-db:
    type: vault
    address: https://vault.example.com:8200
    token_env: VAULT_TOKEN
    projects: [shop]
    keys: [shop/migrate]
    branches: [main]
    events: [push]
```

- `tools: [launchway-db]` makes this Runner place the program in every step container it runs, at
  `/launchway/bin/launchway-db`, and set `LAUNCHWAY_TOOLS` for the step. It needs `kubernetes.pod: per-step`, the default.
  See [Tools](../reference/runner-config.md#tools).
- A limited store must list `projects`, `branches` and `events`, and the only event allowed is `push`. A `manual` Flight (run)
  (started by a person, a token, a result trigger or a replay) can run library templates nobody reviewed with
  the branch still reading `main`, so it is refused until the server can mark such runs. A Runner whose store lists
  another event, or leaves one of the three out, does not start. Read [why](../reference/runner-config.md#limit-a-store-by-branch-and-event).
- The limits mean nothing where a step can reach what backs the store another way: a Runner with the `host` executor, a
  Vault token in the environment or a file the step can read, or the same value in another store with no limits.
- A pull-request Flight is refused twice, by `accept.pull_requests: false` and by the store.
- Protect `main` on your Git host (reviews required, no force pushes, only people you trust may push): a push to
  `main` is what may read the credential.

The Runner serves one database. Give it its own [pool](add-runner.md) (`shop-db` here) and no other work, because a Runner
with `tools` and this store trusts everything it runs with the credential.

## 3. Write the step {#step}

**The step must run in an image that already holds your migrations and Alembic.** In this release a step's `image` is
fixed text: it cannot name the image that an earlier step of the same Flight just built. So the step cannot yet migrate
"with the image this Flight built". What works today:

1. Build and push the application image as you do now. Its digest is the one that holds the migrations.
2. Write that digest into the pipeline file, in a commit, as the migration step's `image`. The step then runs the
   migrations of that image.
3. Make the Launch (deployment) wait for the step, so the application starts only on the schema it needs.

This means the migration for a release runs from a Flight that follows the one that built the image, with the digest
in between written by a commit (by hand, or by a step of your own). If your `env.py` does not import the application, a
simpler form is to run an image that holds only Alembic and the driver, and point `--dir` at the checkout in the workspace,
so the migrations are the commit being built. Whichever you choose, the files that run are code with the credential,
so use an image you built, by digest.

<!-- validate -->
```yaml
pipeline: shop
on:
  push: { branches: [main] }
steps:
  migrate:
    description: Apply the database changes of the image
    image: registry.example.com/shop/api@sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef
    services: []
    runner: { pool: shop-db }
    when: { branch: main }
    secrets: { DB_URL: { store: shop-db, key: shop/migrate, field: url } }
    run: /launchway/bin/launchway-db apply --engine alembic --dir /app --url-from DB_URL --url-to DATABASE_URL --result db-result.json --sql db-preview.sql --outputs
    artifacts:
      - { name: database, paths: [db-result.json, db-preview.sql], when: always }
    timeout: 50m
  deploy:
    description: Roll the application out, on the schema the migration made
    image: registry.example.com/shop/deployer@sha256:fedcba9876543210fedcba9876543210fedcba9876543210fedcba9876543210
    needs: [migrate]
    when: { branch: main }
    run: ./deploy.sh
```

Points about the step:

- **The whole `run` is the program.** A step that reads a limited store is refused by a Runner with `tools` unless its `run`
  is exactly one call of `/launchway/bin/launchway-db` (or `$LAUNCHWAY_TOOLS/launchway-db`) with plain words as
  arguments: no second command, pipe, redirect, quote, variable or substitution. Every command in a step sees every
  variable of the step, so the secret must not be handed to a shell script that does other things. It also refuses
  `env` that sets `PATH`, `PYTHONPATH` or `VIRTUAL_ENV`, `--command`, a `..` in `--dir` or `--config`, and a `cache` with
  `key.versions`. This is a check of the step's text, not a sandbox: see [below](#checks).
- `--result` and `--sql` are written in the step's working directory (the workspace) and kept as the artifacts
  `database`, whether the step passed or failed (`when: always`). The address is not in them.
- `--outputs` adds `outcome`, `revision_before`, `revision_after`, `changes` and `sql_sha256` to the step's
  [outputs](../reference/pipeline.md#outputs). A later step reads them through `needs`.
- `services: []` matters when your pipeline declares service containers: they all start beside every step that does not
  say otherwise, and a service shares the workspace and the pod's network. Keep services away from this step.
- `timeout` is longer than the program's own `--timeout` (45 minutes), so the program ends first and writes its result.
- Only the Flights that a push to `main` starts reach the store. Put the step under `when: { branch: main }` anyway, so
  the other branches skip it instead of failing.
- The exit code is part of the [contract](../reference/database-engines.md): `0` is done, `1` is a failure of the
  engine (read `revision_after`), `2` is a refusal before anything was changed, `3` is not supported.

Run `launchway validate` on the file as you do for any pipeline.

## 4. Put the Runner's pods where they cannot reach much {#network}

The step pod holds the database credential and runs your migration code, which is Python that anyone who can merge to
`main` wrote. Treat its pod as that code. In the cluster:

- **A namespace of its own** (`shop-db-steps` above) with nothing else in it: the Runner's step pods only. Set a
  `ResourceQuota`, Pod Security `restricted` (the Runner's default pod settings meet it), and no secret in it but what
  the Runner creates. Do not share it with the application.
- **No service account token** for the step pods (a `ServiceAccount` with `automountServiceAccountToken: false`, named by
  `kubernetes.service_account`): the migration has no business with the Kubernetes API.
- **Egress only to what the step needs**: DNS, and the database host and port. Add the Launchway server only if a step in
  that namespace needs it. Nothing else, so that migration code that is not what you reviewed has nowhere to send the
  address. A plain Kubernetes policy:

  ```yaml
  apiVersion: networking.k8s.io/v1
  kind: NetworkPolicy
  metadata: { name: shop-db-steps-egress, namespace: shop-db-steps }
  spec:
    podSelector: {}
    policyTypes: [Egress]
    egress:
      - to:
          - namespaceSelector: { matchLabels: { kubernetes.io/metadata.name: kube-system } }
        ports: [{ port: 53, protocol: UDP }, { port: 53, protocol: TCP }]
      - to:
          - namespaceSelector: { matchLabels: { kubernetes.io/metadata.name: shop } }
            podSelector: { matchLabels: { app: shop-postgres } }
        ports: [{ port: 5432, protocol: TCP }]
  ```

  A `NetworkPolicy` does nothing unless the cluster's network plugin enforces it, and some are set to only log what they
  would have dropped. Try it: from a step pod, a connection to anything else must fail.
- **The database accepts the migration role from that namespace only** (`pg_hba.conf`, or the database's own network
  policy), and the application's role from the application's namespace only.
- **The Runner's own pod** needs the server, the Kubernetes API and the secret store. The step pods need none of those.
- Do not use `localhost` as the database host. Anything in the pod that listens on it would be the database as far as the step is
  concerned. Use the database's real name.

## 5. What the checks do, and what they do not {#checks}

Before Alembic is asked to change anything, `apply` checks the role, the timeouts, the lock and the state of the revisions, and
a refusal exits `2` with the database untouched. Those checks protect against:

| Protects against | How |
|---|---|
| A migration run as a superuser, or a role that can become one | The role is refused, with the reason |
| A migration waiting for a lock without limit, queueing the application's queries behind it | A `lock_timeout` and a `statement_timeout` of `0` on the role are refused; Alembic's own connection gets them from the role |
| Two `launchway-db` runs on one database at once | A session-level advisory lock; the second answers `busy` after `--lock-wait` |
| Running an older image against a database a newer release has migrated | A database revision the image's files do not know is refused (`unknown_revision`), and `upgrade` is never run |
| Two heads (two branches of migrations that were never merged) | Refused (`multiple_heads`) |
| The address, the password or the host name in a log, a result, an artifact or an output | Replaced by `[redacted]` everywhere the program writes; the address is passed to Alembic in one variable and is not on any command line |
| A plaintext connection to a remote database by accident | Refused when the address has no TLS setting |
| Another variable of the store reaching the migration code | Alembic's environment is built from a short list; `LAUNCHWAY_*` and other `PG*` variables never get through |

And they do **not** protect against:

- **The migration's own code.** Alembic runs Python from your files with the credential. The program does not review it,
  sandbox it or limit what SQL it runs: a migration can drop a table, rewrite a large one under a lock, or send the
  address somewhere if the network lets it. The review of the commit is the control, with the branch protection and
  the network above. Run the step in an image you built; a hostile image can do anything with the credential, because the
  image provides the shell and the program that run.
- **A migration that is unsafe on a busy database.** The preview is the SQL Alembic would print offline: evidence for a reviewer, not
  a lint, and not available for a migration that inspects the database (`sa.inspect(op.get_bind())`), which then runs
  with no SQL preview (the result says `preview_error`).
- **Other things that migrate that database.** The advisory lock guards only against other `launchway-db` runs. See
  [the rule](#only-this) below.
- **A partial change.** On PostgreSQL the stock `env.py` runs all pending changes in one transaction, so a failure rolls
  them all back. A change that commits by itself (`autocommit_block`, `COMMIT`, `CREATE INDEX CONCURRENTLY`) or an
  `env.py` that commits per migration can leave some applied: `revision_after` says how far it got.
- **A change made outside Alembic**, or a change file edited after it ran. The checksum of each file is recorded in
  the result, and nothing compares it with anything yet (`verify` does not either).
- **The "helper alone" check, on a Runner without `tools`.** The project, branch and event limits of the store are still
  enforced there. What such a Runner skips is the check that the step's `run` is the helper and nothing else, so any
  command in the step can read the value. The limits also mean nothing where a step can reach what backs the store another
  way (the `host` executor, a token the step can read, the same value in an unlimited store).
- **A copy of your data.** There is no backup before the change and no rehearsal on a copy. Take your own backup (or a
  checked dump) before a change you cannot afford to lose, and try risky migrations on a copy.
- **`push` without a protected branch.** The store is limited to `main`, so whoever can push to `main` can read the
  credential through a step.

## Failure and rollback {#rollback}

| What happened | The database | What the step does | What to do |
|---|---|---|---|
| Exit `2` or `3` | Untouched | Fails; the Launch that needs it does not run | Fix the cause in the message; run the step again |
| Exit `1`, `failed`, on PostgreSQL | The single transaction rolled back; `revision_after` is read again and reported | Fails; the Launch does not run; the application is unchanged | Read `db-result.json`; fix; run again |
| Exit `1`, `lock_timeout` | Unchanged when the migration is transactional | Fails after the retries the [rule](../reference/database-engines.md#retry) allows | Find who holds the lock (a long transaction, a migration run by hand); run again at a quiet time |
| The step is cancelled or times out | The connection drops; PostgreSQL ends the transaction | SIGTERM goes to Alembic first; the program writes its result | `revision_after` says where it is |
| After a successful `apply` | Changed | Done | The schema is **never reverted** by Launchway |

Because there is no downgrade, a Launch's rollback puts back only the previous image. So write migrations that the previous
release can still run on: add before you use, use before you remove (add the column, ship code that writes it, ship
code that reads it, and drop the old one in a later change). The program's refusal of an unknown revision protects the
opposite direction: it keeps an old image from migrating a database that has moved past it.

## The rule: nothing else runs migrations for that database {#only-this}

Once the step is in place, **remove every other way the database is migrated**: an init container that runs
`alembic upgrade head`, a migration run by the application when it starts, a `create_all` call, a command someone runs by
hand from a laptop, and a second pipeline. The advisory lock cannot stop them, because they do not take it; two migrations
at once is exactly what it exists for. The application's own role should have no right to change the schema, so a
mistaken start-up migration fails.

## Check that it works

1. In a copy of the database: run the step and read `db-result.json`. A second run must say `no_change`, with exit `0`.
2. Try a refusal: give the step the address of a role with `lock_timeout` unset, and see exit `2` with `unsafe_role`
   and the `ALTER ROLE` that fixes it.
3. From a step pod, try to reach a host that is not the database. It must fail.
4. Push to a feature branch and look at the step that reads the store: it must fail with a message naming the store and
   what did not match.

## See also

- [Database engines](../reference/database-engines.md): the verbs, flags, the result and the error kinds.
- [Runner configuration](../reference/runner-config.md#tools): `tools`, and the stores limited by branch and event.
- [Secret stores](secrets.md) and [Add a Runner](add-runner.md).
- [Running a database image under the restricted profile](../reference/pipeline.md#service-restricted): the settings for a PostgreSQL service in a test step of your own.
