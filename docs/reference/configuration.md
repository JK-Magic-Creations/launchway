---
title: "Configuration"
level: reference
status: exists
question: "Which configuration value exists, and what is its default?"
---

# Configuration

**Question.** Which configuration value exists, and what is its default?

**Up:** [Reference](index.md)

This page lists every Go configuration field, environment variable and server flag. The column "Where" is `main` unless it names a branch. A default of "none" means the field must be set. The page reads the structs in the source; the source wins.

## Go configuration

### `data.Config` (`kernel/data/pool.go`)

| Field | Default | Meaning | Where |
|---|---|---|---|
| `URL` | none | The database address with the login and its password. The application connects as the application login. | `main` |
| `MaxConns` | `DefaultMaxConns` (10) | The most connections the pool opens. | `main` |
| `StatementTimeout` | `DefaultStatementTimeout` (30 s) | Ends a statement that runs longer. Set in every transaction. | `main` |
| `LockTimeout` | `DefaultLockTimeout` (5 s) | Ends a statement that waits longer for a lock. | `main` |
| `IdleInTxTimeout` | `DefaultIdleInTxTimeout` (30 s) | Ends a transaction that sits idle longer. | `main` |
| `Name` | empty | The application name shown in the database's session list. | `main` |
| `AcquireTimeout` | `DefaultAcquireTimeout` (5 s) | The longest a transaction waits for a free connection before `ErrPoolExhausted`. | `main` |
| `AbandonGrace` | 30 s (`abandonGrace` in `kernel/data/tx.go`) | How long the connection of an abandoned transaction waits for its statement before it is closed. | `main` |

### `data.MigrateConfig` (`kernel/data/migrate.go`)

| Field | Default | Meaning |
|---|---|---|
| `URL` | none | The database address with the owner login. |
| `Logins` | none | `setup.Logins`: `Owner`, `App` and `Read`, three different lower-case identifiers of at most 40 characters. |
| `LockTimeout` | `DefaultMigrateLockTimeout` (2 s) | How long a statement of a migration waits for a lock before it is tried again. |
| `LockRetries` | `DefaultMigrateLockRetries` (10) | How many times a migration that gave up on a lock is tried again. |
| `Clock` | none | Where the runner reads the time; required (`ErrNoClock`). |

### `data.TxOptions` (`kernel/data/tx.go`)

| Field | Default | Meaning |
|---|---|---|
| `Isolation` | `ReadCommitted` | The isolation level. |
| `ReadOnly` | false | The database refuses a write (`ErrReadOnly`). |
| `RerunUpTo` | 0 | How many more times the function may run after a serialization failure or a deadlock. `DefaultRerun` (5) is a constant for callers that choose to rerun. |
| `Check` | nil | Runs after the function and before the commit; a refusal rolls back with `ErrCheckFailed`. |
| `Unbound` | false | Says the transaction is bound to no Organization. A transaction needs exactly one of `Check` and `Unbound` (`ErrNoCheck`). |

### `tenancy.Options` (`kernel/tenancy/internal/core/door.go`)

| Field | Default | Meaning |
|---|---|---|
| `ReadOnly` | false | A read-only transaction; a suspended Organization is served. |
| `Isolation` | `ReadCommitted` | The isolation level. |
| `RerunUpTo` | 0 | How many more times the function may run after a conflict. |

### `admin.Config` (`kernel/tenancy/internal/core/cell.go`)

| Field | Default | Meaning |
|---|---|---|
| `Name` | none | The cell's name, lower-case words joined by hyphens, at most 40 characters (`ErrNoCell`). |
| `Pool` | none | The write pool, on the application login (`ErrNoPool`). |
| `ReadPool` | nil | The pool on the read login. When nil, read-only work runs on `Pool` in a read-only transaction. |
| `Clock` | none | The clock for global-work events and idempotency expiry (`ErrNoClock`). |

### `admin.SweepOptions` (`kernel/tenancy/internal/core/sweep.go`)

| Field | Default | Meaning |
|---|---|---|
| `BatchSize` | `data.BulkChunk` (1,000) | The most rows one transaction deletes. |
| `MaxBatches` | 0 (no limit) | Ends a call after this many batches that deleted rows. |

### `operate.Config` (`kernel/jobs/operate/queue.go`)

All fields are on `main`. A zero value means the default.

| Field | Default | Meaning |
|---|---|---|
| `Cell` | none | The cell whose database the queue works in. |
| `Registry` | none | What the server can run; sealed by `NewQueue`. |
| `Crypt` | none | The key service that seals job payloads and error text; required (`ErrNoCrypt`). |
| `Clock` | none | Measures how long handlers ran and how long an idle server waited. |
| `StateClock` | nil | When nil, the database's clock decides every time comparison. For tests. |
| `Observer` | silent | Told what happens. |
| `Server` | unique name | This server's name in leases and schedule records. |
| `Concurrency` | `DefaultConcurrency` (4) | Jobs run at once. |
| `Lease` | `DefaultLease` (30 s) | How long a claim lasts. Renewed every third of it. |
| `Poll` | `DefaultPoll` (1 s) | How long an idle worker waits before it looks again. |
| `Tick` | 1 s | How often the server looks at schedules and singletons. |
| `Retry` | base 2 s, limit 10 min | Back-off between attempts. |
| `Hold` | 30 s | How long a suspended Organization is left alone. |
| `MaxLeaked` | `DefaultMaxLeaked` (3) | Runs that ignored cancellation before the kind is parked. |
| `Hang` | `DefaultHang` (5 min) | The longest a singleton may go without progress. |
| `Pool` | `DefaultPool` (10) | The write pool's size; handlers and heartbeat may hold at most half. |
| `TxLimit` | `DefaultTxLimit` (30 s) | The pool's limit on an idle transaction. |
| `FullRecheck` | 5 s | The longest an Organization at its limit waits when no job ends. |
| `ViewEvery` | `DefaultViewEvery` (10 s) | How often a server reads the cell's counts for the Observer. |
| `PeerEvery` | `DefaultPeerEvery` (5 s) | How often a server says it is alive. |
| `FoldEvery` | `DefaultFoldEvery` (1 s) | How long a fold waits when nothing is left to fold. |

### `api.Config` (`kernel/api/server.go`)

Only `Logger`, `Clock`, `CursorKeys` and `Recorder` are always required.

| Field | Default | Meaning |
|---|---|---|
| `Core` | the embedded `core.yaml` | Overrides the core contract; for tests. |
| `Modules` | none | The modules whose operations the server serves. |
| `Organizations` | none | Finds the Organization of a route; required with an Organization route. |
| `Platform` | none | Opens the transaction of a global route that changes something. |
| `Identity` | none | The identity part; its fragment is the only one that may declare a passkey ceremony or a cookie. The server gives `kernel/access`. |
| `Authenticator` | `RefuseAll()` | Refuses every request that needs a credential. The server gives the identity part's. |
| `Authorizer` | `DenyAll()` | Allows nothing. The server gives the identity part's. |
| `Limiter` | `NewTokenBucket(Clock, DefaultBuckets())` | The rate limiter. |
| `Auditor` | `LogAuditor(Logger)` | Receives one record for each changing request. |
| `Metrics` | none | Counts. |
| `Ready` | none | The checks of the readiness route. |
| `Logger`, `Clock` | none | Required. |
| `CursorKeys` | none | At least one key of at least 32 bytes; the first signs, all verify. |
| `Pause` | `wait.For` | Waits for a stream's heartbeat. |
| `StreamGrace` | 5 s | How long a stream's handler has to return after the stream ended. |
| `StreamRecheckFailures` | 3 | Failed re-checks in a row before a stream is closed as unverified. |
| `StreamUnverifiedMax` | 5 min | The longest a stream goes without a successful re-check. |
| `TrustedProxies` | none | Peers whose `X-Forwarded-For` is believed. |
| `MaxInFlight` | 4096 | Requests served at once. |
| `MaxInFlightPerOrganization` | 256 | Requests of one Organization served at once. |
| `ReadyCacheFor` | 2 s | How long a readiness answer is reused. |
| `Recorder` | none, required | The ledger the entry of each change and each denial is written to: `records.New` in the server, the in-memory recorder `Memory()` of `internal/testlib/recordtest` in a test. |
| `Crypt` | none | The key service that seals the stored answers of idempotency keys; required when an Organization operation takes a key. |
| `DenialPacer` | `wait.Real()` | The rhythm of the minute after which the counts of denials are written; a test gives a `wait.FakePacer`. |
| `UncheckedResponses` | false | Switches off the check of each response against the contract. |

### `api.BucketConfig` and `api.Bucket` (`kernel/api/limiter.go`)

`DefaultBuckets()` sets the values. A `Bucket` has `PerSecond` and `Burst`. All on `api`.

| Field | Default | Meaning |
|---|---|---|
| `Caller` | 50 a second, burst 100 | Limit of one caller. |
| `Organization` | 200 a second, burst 400 | Limit of all callers of one Organization together. |
| `Address` | 100 a second, burst 200 | Requests of one address from no known caller. |
| `AuthFailure` | 0.5 a second, burst 10 | Refused credentials of one address and one credential. |
| `AuthFailureAddress` | 20 a second, burst 500 | All refused credentials of one address; its refused signed requests and its failed passkey ceremonies are each counted apart, at the same rate. |
| `StreamsPerCaller` | 8 | Streams open at once for a caller. |
| `StreamsPerOrganization` | 64 | Streams open at once for an Organization. |
| `MaxKeys` | 100,000 | Keys held in each table of the limiter. |

### `expression.Limits` (`kernel/expression/limits.go`)

All fields are on `main`. [Limits](limits.md#expression-language) lists the defaults and the highest values.

## Environment variables

Neither program takes configuration from the environment, with two exceptions, each in one place: the Station reads the names its ceiling file allows for secret stores (`cmd/station/env.go`), and the server, for `-blob-s3-role`, reads once at its start the variables AWS sets to hand a pod its identity (`kernel/awsauth/awsenv`): `AWS_REGION`, `AWS_DEFAULT_REGION`, `AWS_WEB_IDENTITY_TOKEN_FILE`, `AWS_ROLE_ARN`, `AWS_ROLE_SESSION_NAME`, `AWS_CONTAINER_CREDENTIALS_FULL_URI`, `AWS_CONTAINER_CREDENTIALS_RELATIVE_URI`, `AWS_CONTAINER_AUTHORIZATION_TOKEN_FILE` and `AWS_CONTAINER_AUTHORIZATION_TOKEN`. The variables that this project's own checks read are in [Make targets](../development/make-targets.md#variables).

## Server flags

The flags belong to `cmd/server` (`cmd/server/serve.go`, `config.go`). The server does not start without the ones marked required, and says which is missing; nothing is put in the place of a missing one. Every secret is read from a file (a mounted secret), never from a flag or the environment, and none is logged. How to run it is on [Run the server](run-the-server.md).

| Flag | Default | Meaning |
|---|---|---|
| `-listen` | `127.0.0.1:8080` | The address to listen on. |
| `-cell` | `main` | The name of this cell. |
| `-database-url-file` | none, required | A file holding the database address (the application login). The server refuses the owner login. |
| `-erase-database-url-file` | none, required | A file holding the database address as the erase login, which removes the ledger of a deleted Organization. |
| `-erase-login` | none, required | The name of the erase login; the pool refuses to open as any other. |
| `-cursor-key-file` | none, required | A file holding the key that signs cursors, at least 32 bytes. |
| `-keyring-file` | none, required | A keyring file, readable by its owner only, of the key-encryption keys that wrap the keys of the Organizations and of the directory (the operators' secrets). It is the one key provider built in. |
| `-key-ref` | none, required | The reference, in the keyring, of the key that wraps new keys. The server wraps and unwraps a key under it at start and in its readiness check. To change the root key, follow [Changing the root key](../guide/backup-and-restore.md#changing-the-root-key): a key leaves the keyring only when `server rewrap-keys` says it may. |
| `-public-origin` | none, required | The installation's public origin, `https://host[:port]`, as browsers reach it: every passkey is bound to its host, and a request that changes something must come from it. |
| `-web-dir` | none, required | The directory of the built web application: `index.html`, an icon and `assets/`. It is read whole at start (at most 10,000 files and 64 MiB); a link, a hidden file or a missing `index.html` refuses the start. |
| `-web-headers-file` | none, required | `web/security-headers.json`: the headers and caching rules the application is served with. A file that differs from what the server is built to send (a directive dropped or added, a source changed, a header or caching rule changed) refuses the start. |
| `-blob-dir` | none | A directory that is the blob store. Exactly one of `-blob-dir` and the `-blob-s3` flags is required. |
| `-blob-s3-endpoint` | none | The address of an S3-compatible object store. With `-blob-s3-bucket` and one of `-blob-s3-credentials-file` or `-blob-s3-role`. |
| `-blob-s3-bucket` | none | The bucket. |
| `-blob-s3-region` | empty | The signing region. |
| `-blob-s3-prefix` | empty | A prefix put before every key in the bucket. |
| `-blob-s3-credentials-file` | none | A file holding `{"access_key_id": ..., "secret_access_key": ..., "session_token": ...}` (the token is optional). |
| `-blob-s3-instance-profile` | off | With `-blob-s3-role`, take the instance profile of the machine when no pod identity is set. |
| `-blob-s3-role` | off | Sign with the AWS role the server runs as, and store no access key: in place of `-blob-s3-credentials-file` (chart: `blobs.s3.useRole`). See "AWS roles" below. |
| `-blob-s3-allow-networks` | empty | Private networks, in CIDR form separated by commas, the object store may be reached in; others are refused. |
| `-blob-region` | empty | The region of the blob store, for placement policies. |
| `-proxy-client-header`, `-proxy-relayed-header` | none | Headers the public proxy writes: the address of who connected to it, and a mark on requests made by programs on its own platform (see [Behind a public proxy](#behind-a-public-proxy)). |
| `-trusted-proxies` | none | The networks (CIDR, separated by commas) of one proxy whose `X-Forwarded-For` is believed. Give the flag once for each proxy a request passes, the one that connects to the server first (see [Behind a public proxy](#behind-a-public-proxy)). |
| `-database-max-connections` | `0` (10) | The most connections the server opens to the database as the application login, 10 to 1000. Requests that need no credential are held to six tenths of it at once. |
| `-upload-memory-mib` | `128` | The memory the parts of uploads that arrive may take at once, the sealed copy of each part counted, at least 64. One Organization holds at most a quarter of it, and never less than one 16 MiB part with its sealed copy: at 64 that is half. The container's memory limit must have room for it. The chart sets it from `server.uploadMemoryMiB` for the server and the Git role, and sets `GOMEMLIMIT` for both at 85% of the memory limit. |
| `-identity-provider-networks` | empty | Hosts inside your network that an Organization's OpenID Connect provider may be on, each with its port and the network its address is in, `host:port=cidr`, separated by commas. To let only some Organizations connect it, add `@` and their ids joined by `+`. A network holds at most 65536 addresses and is neither loopback nor link-local. Empty allows providers on public addresses only. |
| `-check` | false | Check the configuration and every connection, print the schema, whether the first operator is set up, the ledger's months ahead and each readiness check (including that the listen addresses are free), and exit: 0 when all pass, non-zero on any failure. |
| `-project-depth-ceiling` | `0` (16) | The deepest an Organization may let its Projects nest, at most 64. |
| `-project-depth` | `0` (8, or the ceiling when lower) | How deep Projects nest in an Organization that set nothing; at most the ceiling. |
| `-project-limit` | `0` (10,000) | How many Projects one Organization may have. |
| `-project-alias-limit` | `0` (10,000) | How many old paths of Projects one Organization keeps; the oldest go past it. |
| `-project-subtree-limit` | `0` (1,000) | The most Projects one move rewrites or one recursive deletion removes. |
| `-mcp-closed` | false | Do not serve the [tools endpoint](mcp.md): it is answered 404 to everybody. The chart sets it with `server.toolsEndpoint: false`. |
| `-mcp-calls-per-token` | `0` (4) | How many tool calls of the [tools endpoint](mcp.md) one token may have in progress on this server instance. |
| `-mcp-calls` | `0` (32) | How many tool calls this server instance serves at once, all tokens together. |
| `-mcp-max-answer` | `0` (1 MiB) | The most bytes of an operation's answer a tool call returns; a larger answer is refused and the caller is told to page it. |
| `-drain` | `10s` | How long the server goes on serving after it is told to stop, its readiness check failing, before it stops taking connections: the time the load balancer needs to stop sending it requests. `0s` is none. |
| `-probe-listen` | none | The address of the probe port, for the installation's monitoring only (see [Run the server](run-the-server.md)). |
| `-git-bundle-dir` | empty | With `-git-listen`: the absolute directory every Git repository is written into as a verified bundle, with a manifest, for [backups](../guide/backup-and-restore.md). Empty leaves it off. Nothing is written until the check of the storage has passed. |
| `-git-bundle-every` | `6h` | The time between two runs of the bundles, at least a minute. A run makes only the bundles of repositories that changed. |
| `-git-bundle-timeout` | `2h` | The longest one repository may take to be bundled and checked, from a minute to `24h`; used with `-git-bundle-dir`. One that takes longer keeps the bundle of an earlier run, is counted as failed in `git_bundles` and makes the next backup incomplete. `server git-restore` always gives a repository 24 hours. |
| `-git-max-archive-mib` | `0` | With `-git-listen`: the most the files of a zip or tar.gz of a ref may come to, in MiB before compression; a larger one is refused. `0` is 512. The archive is made in the server's temporary directory before it is sent. Chart `git.maxArchiveMiB`. |
| `-git-max-repository-mib` | `0` | With `-git-listen`: the size in MiB a repository may reach on disk. A push to one that has reached it, or that would pass it, is refused; a push that only deletes refs is taken. `0` is no limit. Chart `git.maxRepositoryMiB`. |
| `-git-peer-listen` | empty | With `-git-listen`: the address the server that keeps the repositories answers the cell's other servers on. TLS 1.3 both ways, each side proving the cell's peer key ([cell peers](../architecture/server-roles.md#cell-peers-are-not-role-servers)). Nothing else may reach it: route no traffic to it. |
| `-git-role-address` | empty | For a server that keeps no repositories: the host and port of that other server's `-git-peer-listen`, through which it reads repositories and commits to them. Empty, those reads answer 503. |
| `-setting` | none | The cell's value of a setting of a module, `module.name=value`, given once for each setting. A module or a setting the server does not have, a value the declaration does not take, or a setting given twice refuses the start. A change takes a restart; an Organization's own value is the operator's at run time (see [Modules](../architecture/modules/index.md#settings)). |
| `-station-renew-every` | `10s` | How often a Station renews the lease of a step it runs, from `1s` to `30s`. It is also how soon a running step hears that it was canceled. Each running step costs one request in that time: 1,000 a second for 10,000 running steps at `10s`. |

The server checks the schema first: a schema behind the build, or one holding a removing migration the build does not know, refuses the start and names the versions; expanding migrations ahead of the build, and removing ones waiting for the run after the rollout, are accepted, named in a warning and in `-check`. It then builds the key service (checked by wrapping and unwrapping a key), the cell with the key service first and the blob store second among the parts that take part in the deletion of an Organization, the ledger, which refuses to start with fewer than three months of partitions left ahead, the blob part, and the job queue, which runs the API part's and the blob part's jobs, the sweep of deleted Organizations each minute and the check of the ledger's months each day. Every blob store must pass its self-check. Last comes the identity part, which makes the directory's key if there is none (a key service that cannot be reached stops the start); every server then reads the feed of ended sessions each second and, once a minute, counts refused ceremonies and sweeps what has expired. Then the server listens.

Readiness (`/v1/ready`) passes when the application login and the erase login answer, the schema still fits the build, the key service wraps and unwraps, and every blob store passed its self-check at start. Health (`/v1/health`) asks nothing.

### Commands

| Command | Meaning |
|---|---|
| `server migrate -owner-database-url-file F -owner-login O -app-login A -read-login R -erase-login E` | Applies the migrations as the owner login, the only command that holds it, and prints each file it applied and held. Without `-removing` it holds back the removing migrations (`NNNN_contract_name.sql`) and what follows them, for the run after a rollout; a new database gets every file. Running it again applies nothing. |
| `server migrate ... -removing -older-builds-stopped` | The run after a rollout: applies the removing migrations too. `-removing` is refused without `-older-builds-stopped`, the operator's word that no server of an older build is running: the command cannot check it, and a removing migration applied while one serves breaks its reads and writes. |
| `server database-script -owner-login O -app-login A -read-login R -erase-login E [-backup-login B]` | Prints `access.sql` and `database.sql` for the database's administrator to run once, before the first migration. With `-backup-login`, prints `backup.sql` too, for the login of [the backup job](../guide/backup-and-restore.md). |
| `server backup-mac -key-file F -file G` | Prints the HMAC of file G, keyed from the passphrase in file F (readable by its owner only). The backup scripts use it to authenticate the checksums of a set. |
| `server git-restore -git-root DIR (-git-bundle-dir DIR \| -give-up) [-git-binary P]` | Makes a Git disk from the bundles and manifest of another one, into a directory that holds no repository (or one that an earlier run did not finish), and compares every ref with the manifest. It goes past a repository that fails, names every failure at the end, and finishes them when run again. Until it has finished, the server and `storage-adopt` refuse the disk; `-give-up` ends it as it stands instead. The server must not be running on it. |
| `server branch-rights-report -database-url-file F [-cell C]` | Prints whom and what [the upgrade to roles that push](../guide/manage-members.md#upgrade-to-roles-that-push) changes, one line each, by id. It reads only, needs the application login's address and nothing else, and runs on the schema of the version before. |
| `server contract` | Prints the merged contract and exits. |
| `server setup-code` and `server recovery-code` | Print a one-time code for an operator's passkey and exit; their flags are in [Operator access reference](operator-access.md#host-commands). |
| `server rewrap-keys` | Wrap every key of the installation, and of every Organization of the cell `-cell`, under the key `-key-ref`; then look at every key the database holds, in every cell, and exit. Takes the flags of `server rotate-peer-key`. It exits 1, and names what is left and where, when a key is not under `-key-ref` or does not open: a wrong `-cell`, an Organization whose key does not open (the others are still moved), or other bytes under the same name. Only a run that moved nothing and ends well says that an old key may leave the keyring. Each run is one entry of the installation's trail, with the reference and both counts. The order to follow: [Changing the root key](../guide/backup-and-restore.md#changing-the-root-key). |
| `server rotate-peer-key` | Make a new version of the key the servers of a cell prove themselves to one another with, and exit. Takes `-cell`, `-database-url-file`, `-keyring-file`, `-key-ref` and `-public-origin` as the server does. A key that was rotated before is rotated again only with `-servers-restarted`. See [Cell peers](../architecture/server-roles.md#cell-peers-are-not-role-servers). |

### AWS roles

With `-blob-s3-role` the server asks AWS for short-lived credentials of a role and asks again before they end. It takes a web identity token (`AWS_WEB_IDENTITY_TOKEN_FILE` with `AWS_ROLE_ARN`, which EKS sets for a service account with a role: chart `serviceAccount.annotations`; the token file may be a link only to a file in or below its own directory, as Kubernetes makes them) or else a pod credentials endpoint (`AWS_CONTAINER_CREDENTIALS_FULL_URI`, EKS Pod Identity or ECS; plain HTTP to the pod's own addresses only). With neither it does not start, unless `-blob-s3-instance-profile` says it may take the machine's instance profile, through instance metadata version 2 only. Half a set of variables is refused, so a mistake never ends up with the machine's role. The start log says which identity is used.

A pod reaches instance metadata through its node only when the node allows a response hop limit of 2, and then every other pod on that node that no network policy stops can take the node's role as well. Prefer a role for the pod. A signed URL lives no longer than the credentials that signed it. The role needs the S3 permissions on the bucket that an access key would.

## Behind a public proxy

A server that the public reaches through a proxy of another company, such as Cloudflare, in front of its own gateway:

- **Name each proxy that adds to `X-Forwarded-For`, in order.** Give `-trusted-proxies` once for each, the one that connects to the server first (chart: `server.trustedProxies`, a list of lists). A connection from the first is read through the header from the right: **one** entry is read past for each further proxy named, when it is in that proxy's networks, and the next entry is the visitor, whatever it is. What is listed in one entry are alternatives (any of them may connect); separate entries are proxies one behind the other.
  - *The public proxy in front of a gateway that ends TLS* adds the visitor's address, and the gateway adds the public proxy's. Name two: `-trusted-proxies <the gateway's networks> -trusted-proxies <the public proxy's networks>`; chart `[[gateway], [public proxy]]`.
  - *The public proxy in front of a gateway that passes TLS through to the edge proxy* (below) adds the visitor's address and nothing else adds one. Name one, holding the edge proxy's networks and, for names still served by the gateway itself, the gateway's: `-trusted-proxies <edge proxy>,<gateway>`; chart `[[edge proxy, gateway]]`. **Never name the public proxy here.** A program a stranger runs on its platform (a Worker, say) has an address in its networks: the server would read past that address and believe whatever address the program wrote before it.
- **A program on the public proxy's platform can try to choose its address.** Where the public proxy is named as a further proxy, also name the headers it writes (`-proxy-client-header`, `-proxy-relayed-header`; chart `server.proxyHeaders`; for Cloudflare `CF-Connecting-IP` and `CF-Worker`). A request that came through it, whose client header is missing or differs from the address read from `X-Forwarded-For`, or that carries the relayed header, is counted under one shared address (`100::/64`), so those programs share one limit and nobody else is charged for them. A missing client header is logged: with the public proxy told to remove the visitor's headers, everybody would share that one limit. The chart refuses these headers unless two `trustedProxies` are named.
- **See that it took.** The server logs `how forwarded requests are read` when it starts, and warns (at most once a minute) when a request carries `X-Forwarded-For` and no proxy is named, or did not come through a further proxy that is named. Before telling anybody the address, sign in as the operator through the public address, from outside your network, open *Your account* and then *Account details*, and press **Check the forwarded addresses**: the browser sends an address it made up, and the page says whether it was believed and whether as many proxies are named as added an address. That count is what finds a public proxy named where it should not be, which no request from an ordinary browser would show otherwise. Do it from a phone's network and from home too: two different addresses, each your own.
- **Before telling anybody the address**, from outside your network:
  1. Sign in as the operator and press **Check the forwarded addresses** (above). It must say *Right*.
  2. Send a made-up header, as a visitor who runs a program on the public proxy's platform would, with an address of its networks: `curl -sS -o /dev/null -H 'X-Forwarded-For: 203.0.113.251, <an address in the public proxy's networks>' https://<your address>/v1/health`, then find that request's line in the server's log. Its `client` must be your own address: never `203.0.113.251`, never the public proxy's.
  3. Look for the warning `a request did not come through a further proxy that is named` in the log. Requests from the public address must not cause it (requests from inside your network that pass the gateway alone may, where two proxies are named).
- **Limit the sign-in routes at the public proxy too.** The server keeps no count of everybody's sign-ins that a stranger could fill, only limits by address: a rate-limit rule at the public proxy for `/v1/access/` (Cloudflare: a rate limiting rule) keeps a flood from reaching the server at all.
- **Let only your own account through.** Anybody may have an account with the outer proxy and send requests from its networks. Whatever takes the connection must refuse one that does not carry a client certificate of your own authority (authenticated origin pulls with your own certificate, per hostname: the proxy's shared certificate is shown for every customer of it, so never trust its authority), and the firewall must take the public port from the proxy's networks only. A gateway that accepts such a setting may not enforce it: check by calling the origin with no certificate. Where it does not, use the edge proxy.
- **The edge proxy** (chart `edgeProxy`, off by default) is an Envoy of your own that asks for the certificate. It runs two replicas as a user that is not root, with a disruption budget, no admin port and a network policy that lets in only what `edgeProxy.from` names. It takes only a certificate of your authority that carries your public name (`edgeProxy.clientName`), holds no request body but passes each on as it arrives, speaks HTTP/1.1 only, and gives a pod that is to stop `edgeProxy.drainSeconds` to finish. With `edgeProxy.publicService.enabled` it is the public port itself, open to the networks of `deploy/chart/files/cloudflare-networks.txt` only. Put a gateway listener in TLS passthrough mode, for the public name alone, in front of it (`edgeProxy.tlsRoute`), and give no `HTTPRoute` or Ingress for that name, or the requests go round it. Build its image from `deploy/images/edge`, scan it, and name it by digest. The server's certificate and the authority are Secrets (`serverCertificate`, `clientAuthority`), read again when they change with no restart: to change the client certificate, name both authorities in the one `ca.crt`, change the certificate at the public proxy, then drop the old authority.
- **The settings, step by step** are in [Open an installation through Cloudflare](../guide/cloudflare.md).
- **What passes.** HTTPS only: Git over SSH does not pass such a proxy, so people outside clone and push over HTTPS. The proxy limits the size of one request (Cloudflare: 100 MB on its Free and Pro plans, 200 MB on Business) and a Git push is one request, so a larger push is made by an inside address. The proxy answers that refusal itself, so say so wherever people are told how to import a repository. An answer must begin within the proxy's time limit (Cloudflare: 125 seconds).
- **Turn off** features that change pages or ask visitors to prove they are people (script rewriting, email hiding, injected analytics, challenge pages): the page policy, Git, the command line and Stations cannot work with them.
- **Logs.** Each request's line holds the visitor's address (`client`) and, through a proxy, the proxy's (`peer`), which is personal data. The server writes to standard output and keeps none of it: how long it is kept is set where the logs are collected. The trail of refused sign-ins keeps the network only (`/24`, or `/48` of IPv6).

