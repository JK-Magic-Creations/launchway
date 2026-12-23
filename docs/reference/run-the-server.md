---
title: "Run the server"
level: reference
status: exists
question: "What does the server need, in which order are the steps, and what does it not do yet?"
---

# Run the server

**Question.** What does the server need, in which order are the steps, and what does it not do yet?

**Up:** [Reference](index.md)

The server is one program, `cmd/server`. It serves the programming interface under `/v1` and the built web application on every other path. Its flags are on [Configuration](configuration.md#server-flags). The files to run it on Kubernetes are `deploy/images/server/Containerfile` and the Helm chart `deploy/chart`, described on [Install on Kubernetes](../guide/install-on-kubernetes.md). `make server-image` builds the image from the committed tree alone.

## What it needs

| Need | Where it comes from | What the server does without it |
|---|---|---|
| PostgreSQL 17 with four logins: owner, application, read, erase | The database's administrator makes them; none may be a superuser or bypass row-level security | Refuses to start; `migrate` refuses an owner that is too powerful |
| `access.sql` and `database.sql` run once, before the first migration; `access.sql` again after an upgrade that changes the limits of the logins | `server database-script` prints them for the four login names | `migrate` refuses a login that is missing; the server refuses to start on an application, read or erase login without the longest transaction (`transaction_timeout`, 60 s) stored on it, saying to run `access.sql` again |
| The migrations of this build | `server migrate`, as the owner login, before the server starts | Refuses to start, naming the versions of the build and of the database |
| A file holding the database address as the application login, and one as the erase login, each a plain file readable by its owner only | A secret, copied owner-only (the Helm chart does this) | Refuses to start; refuses the owner login; refuses a file others can read |
| A file holding the cursor key, at least 32 bytes of random data, readable by its owner only | A secret, copied owner-only | Refuses to start |
| A keyring file, readable by its owner only: `{"keys": {"<ref>": "<64 hex digits>"}}` | A secret, copied owner-only (the Helm chart does this) | Refuses to start; refuses a file others can read; refuses a keyring without `-key-ref` |
| A blob store: a directory every server sees, or an S3-compatible bucket | A volume, or a bucket and a file with its access key | Refuses to start; refuses a store that fails its self-check |
| The built web application and `web/security-headers.json` | The image carries both | Refuses to start |

## Steps

1. Make the four logins, then run the scripts as the administrator, on the database:
   `server database-script -owner-login lw_owner -app-login lw_app -read-login lw_read -erase-login lw_erase > setup.sql`, then run `setup.sql` with `psql`.
2. Write the secrets: the owner's address (for `migrate` only), the application's and the erase login's addresses, the cursor key and the keyring.
3. Before each rollout, migrate: `server migrate -owner-database-url-file owner-url -owner-login lw_owner -app-login lw_app -read-login lw_read -erase-login lw_erase`. It prints each file it applied and each it held. On Kubernetes the chart runs this as a hook Job before each install and upgrade.
4. Check: the server's command line with `-check` added checks everything below, prints the schema, whether the first operator is set up and each readiness check, and exits 0 when all pass.
5. Start the server. On Kubernetes: install the chart (set `publicOrigin` to the address browsers use, and name the image by its digest).
6. The first run only: print a one-time code on the host with `server setup-code` and the server's `-database-url-file`, `-keyring-file`, `-key-ref`, `-public-origin` and `-cell`. On Kubernetes, run it in a server pod: `kubectl exec deploy/launchway-server -- /server setup-code -database-url-file=/run/keys/database-url -keyring-file=/run/keys/keyring -key-ref=primary -public-origin=https://...`. The code goes to standard output only. Like the server, it refuses a schema behind the build or holding a removing migration the build does not know.
7. Open the installation at its public origin, enter the code, and register the first operator's passkey. A second setup code is refused once an operator exists; an operator who lost every passkey gets a `server recovery-code` ([Operator access reference](operator-access.md#host-commands)).
8. After each later rollout, when no server of the older build is left, run the removing migrations: `server migrate ... -removing -older-builds-stopped`. The second flag is your word that the older build is gone; the command cannot check it, and a removing migration applied while an older server runs breaks its reads and writes. On Kubernetes the chart runs this as a post-upgrade hook Job, only when you set `migrate.removing` for that one upgrade. Until this run, the database lacks what the removing migrations add, and the new build runs without it: for the migration `0036_contract_module_settings_recorded.sql`, the database does not refuse a change of an Organization's settings by housekeeping without an entry (the code and its tests still hold that rule); and for `0024_contract_reruns.sql` and `0025_contract_validate_reruns.sql` of the pipelines, a Flight cannot be run again in the build that brought them: asking for it answers 409 and names this step; the build after it, which has `0026_retry.sql`, does not start before they have run, and its refusal names them; and for `0039_contract_pull_secrets.sql` and `0040_contract_validate_pull_secrets.sql` of the pipelines, no pull request is tested: each waits and starts by itself soon after the run. Run this step as soon as the older builds are gone; the new build does not need it to start, and does not wait for it. A release whose migrations put an expanding one after a held removing one needs that removing run (`-removing -older-builds-stopped`) done before it starts: a database at the migrations before the removing one cannot start a build that carries the expanding one; for example a database at 0035 must complete 0036's removing run before running a build containing 0037. The start-up check trusts the migration ledger to say which removing migrations are held, during and after a rollout. Someone with the owner login who deleted both the ledger row of a removing migration and its trigger would not be detected by that check; the owner login can already change the schema, so this is within the owner's trust. An independent record of the rollout is a possible later hardening.

The chart takes each secret as a reference to a Secret you made (its name and key), and mounts it only into the step of each pod that copies it owner-only into memory, which the server or the migrate Job then mounts; the owner's address reaches the migrate Jobs alone. The blob store is a ReadWriteMany volume claim, or the `-blob-s3` flags in place of `-blob-dir`. The chart has an optional Ingress or Gateway route, and requires TLS on the public address unless you set the explicit development switch.

## What it checks at start

In this order, and it refuses to start at the first that fails, naming it:

1. The command line: every required flag, exactly one blob store.
2. The web directory and the headers file.
3. The application and erase logins: each pool refuses any other login.
4. The schema against the build. Behind: refused. A removing migration it does not know: refused. Expanding migrations ahead of it, or removing ones of the build waiting for the run after the rollout: accepted, and named in a warning and in `-check`. The end check of units of work (a later step of the start) expects the triggers and functions of the migrations the database has applied, so a build starts while a removing migration waits; what that migration adds is absent until the run after the rollout (see step 8 above).
5. The key service: a key wrapped and unwrapped under `-key-ref`, and the public origin, which the identity part refuses unless it is `https://host[:port]`.
6. The participants in the deletion of an Organization: the key service first.
7. The ledger: at least three months of partitions ahead.
8. The blob store: its self-check writes, reads, lists and removes probe objects.
9. The identity part: the directory's key, made if there is none.

## While it runs

| Path or event | What the server does |
|---|---|
| `/v1/health` | 200 while the process serves; asks nothing. |
| `/v1/ready` | 200 when the server is not stopping, both logins answer, the schema still fits, the key service wraps and unwraps, and the blob store passed its self-check; else 503. The answer is kept for 2 seconds, and says only the status. |
| `/v1/...` | The API, with its own headers (`x-launchway-headers` of the contract). |
| `/`, `/index.html` | The page, `Cache-Control: no-store`. |
| `/assets/<name>-<hash>.<ext>` | Kept for good (`immutable`). A missing asset is a 404, never the page. |
| Any other path | The page when the browser is opening one (`Sec-Fetch-Mode: navigate`, or `Accept: text/html` without it) and the path has no extension; else a 404. |
| Every web answer | Exactly the headers of `web/security-headers.json`, a fixed content type, compressed with gzip when asked and smaller, an `ETag`, and an `X-Request-Id` that the log line of the request carries. |
| `/v1/access/...` | The operators' sign-in: the passkey ceremonies, sessions and passkeys ([Operator access reference](operator-access.md)). Before the first operator, everything but the ceremonies answers 401. |
| Each second | Every server reads the feed of ended sessions; once a minute it counts refused ceremonies and sweeps expired ceremonies, codes and sessions. |
| Each minute | One server sweeps the Organizations being deleted. |
| Each day | One server checks the ledger's months ahead, and warns when few are left. |
| `SIGTERM` | In order: the readiness check fails and the server goes on serving, new connections too, for the drain (`-drain`, 10 seconds by default, longer than the readiness probe of the chart takes to see it); it stops taking connections and lets the requests in flight finish (20 seconds at most); it stops claiming jobs and lets the running ones finish (25 seconds at most), then cancels those still running, writes that they ended, hands their leases back and takes its own row away (5 seconds at most), and exits non-zero; it stops reading the feed of ended sessions (5 seconds at most) and closes the database pools last. The chart's pods wait 5 seconds before the signal (`preStop`), so the endpoints stop naming the pod, and give the pod 75 seconds in all. |

The probe port (`-probe-listen`, port 8081 in the chart) is for the installation's monitoring, never the public: the public readiness check leaves out what would tell a stranger about the installation. `GET /ready` there answers with the same status code as `/v1/ready`, and a body:

| Field | Meaning |
|---|---|
| `status` | `ready` or `unavailable` |
| `checks` | Each readiness check: `name`, `ok` |
| `schema.versions` | By source: the newest migration of the build and of the database |
| `schema.ahead` | Expanding migrations a newer build applied |
| `schema.waiting` | This build's removing migrations waiting for the run after the rollout |
| `horizon` | Where the ledger's months end (`end`, `table`); `warn` under six months, `short` under three. Absent when the catalog cannot be read |
| `trail_indexes` | The indexes of the trails that were not valid at the last reading of the catalog (every 30 seconds); their reads are refused. Empty when all are valid. While one of the six indexes every read walks is lost, the server also logs an error naming them at every reading, so an alert on error logs fires for as long as it lasts; a search index not yet built by the step after rollout is a warning, logged when it changes |
| `git_bundles` | With `-git-bundle-dir`: whether a run of the Git bundles is going on, when the last one started, finished and last left nothing out, how many repositories it found, bundled, reused and failed, and whether the last run failed (the log says why). It reports and does not make the server unready. |

The ledger's months and the indexes of the trails do not decide the status: every server of the cell would go unready at once. A short horizon is for the operator to act on, as the daily warning is.

The log is JSON on standard error. It holds no address, key or secret.

## Known limits

- Only operators sign in, with a passkey, and only through the installation's own pages: a request is an operator's only with the session cookie, and one that can change something must also carry the installation's origin and the CSRF header. There are no tokens for programs yet.
- A signed-in operator may call the routes that are not inside an Organization. The routes inside an Organization are refused to every caller: Organizations have no members or roles yet.
- The keyring file is the one key provider. Anyone who can read it can unwrap every key of every Organization.
- The browser gate does not start this server: it runs where there is no database, and uses a test server that keeps to the same rules.
- The image is not built by any gate, and the chart is not applied by one; tests read committed renders of the chart and check its security settings, that its command lines are ones the server reads, and that every image is named by its digest.
