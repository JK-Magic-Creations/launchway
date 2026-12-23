---
title: "Limits"
level: reference
status: exists
question: "What is the value of each numeric limit, and where is it defined?"
---

# Limits

**Question.** What is the value of each numeric limit, and where is it defined?

**Up:** [Scale](../architecture/scale.md)

Every row names the file and the identifier that define the value. The column "Where" is `main` unless it names a branch. A value in a column is the one in the source, not a measurement.

## By part

### Data layer

| Limit | Value | Source | Where |
|---|---|---|---|
| Statement timeout | 30 s | `kernel/data/pool.go`, `DefaultStatementTimeout` | `main` |
| Lock timeout | 5 s | `kernel/data/pool.go`, `DefaultLockTimeout` | `main` |
| Idle-in-transaction timeout | 30 s | `kernel/data/pool.go`, `DefaultIdleInTxTimeout` | `main` |
| Connections in a pool | 10 | `kernel/data/pool.go`, `DefaultMaxConns` | `main` |
| Wait for a free connection | 5 s | `kernel/data/pool.go`, `DefaultAcquireTimeout` | `main` |
| Reruns named by a caller that chooses to rerun | 5 | `kernel/data/tx.go`, `DefaultRerun` | `main` |
| Wait before the first rerun, and its ceiling | 10 ms and 500 ms | `kernel/data/tx.go`, `retryBase`, `retryLimit` | `main` |
| Time allowed for a rollback | 5 s | `kernel/data/tx.go`, `rollbackLimit` | `main` |
| Grace of an abandoned transaction's connection | 30 s | `kernel/data/pool.go`, `Config.AbandonGrace`; default `abandonGrace` in `kernel/data/tx.go` | `main` |
| Rows of one bulk statement | 1,000 | `kernel/data/bulk.go`, `BulkChunk` | `main` |
| Wait for a lock in a migration | 2 s | `kernel/data/migrate.go`, `DefaultMigrateLockTimeout` | `main` |
| Retries of a migration that gave up on a lock | 10 | `kernel/data/migrate.go`, `DefaultMigrateLockRetries` | `main` |
| Poll for the migration lock | 200 ms | `kernel/data/migrate.go`, `lockPoll` | `main` |

### Tenancy

| Limit | Value | Source | Where |
|---|---|---|---|
| Length of a slug | 3 to 40 characters | `kernel/tenancy/internal/core/state.go`, `minSlug`, `maxSlug`; constraint `organizations_slug_check` | `main` |
| Length of a display name | 1 to 100 bytes | `kernel/profile/profile.go`, `maxName` | `main` |
| Length of an idempotency key of Create | 8 to 128 characters | `state.go`, `minKey`, `maxKey` | `main` |
| Lifetime of a Create key | 24 h | `kernel/tenancy/internal/core/lifecycle.go`, `CreateKeyTTL` | `main` |
| Running jobs of an Organization | 20 | `kernel/tenancy/internal/core/limits.go`, `LimitRunningJobs` default | `main`; enforced |
| Stored bytes of an Organization | 10 GiB | `limits.go`, `LimitStorageBytes` default | `main`; enforced by the object store |
| Requests a minute of an Organization | 600 | `limits.go`, `LimitRequestsPerMinute` default | `main`; not enforced |
| Rows a sweep transaction deletes | 1,000 | `kernel/tenancy/internal/core/sweep.go`, `SweepOptions.BatchSize` (`data.BulkChunk`) | `main` |

### Bytes of a step: logs and artifacts

| Limit | Value | Source | Where |
|---|---|---|---|
| Body of one part sent by a Station, or of any request of the class `bytes` | 16 MiB, within 120 s | `kernel/api/core.yaml`, `x-launchway-classes` | `main` |
| Part of a log a Station sends | 1 MiB, at every beat of 2 s and at the step's end | `station/flight/logs.go`, `LogChunk`, `logBeat` | `main` |
| Log of one step | 100 MiB by default, 1 MiB to 1 GiB, an Organization's own value where it is set | `modules/pipelines/bytes.go`, setting `log_max_bytes` | `main`; refused by the server past it, and the Station says so in the log's last line |
| One named artifact, or one output | 1 GiB by default, 1 MiB to 4 GiB | `modules/pipelines/bytes.go`, setting `artifact_max_bytes` | `main`; refused at the start of the upload. A step whose output is refused has failed. A Station packs at most 1 GiB, whatever the setting |
| List of the tests of one step | 64 MiB by default, 1 MiB to 256 MiB | `modules/pipelines/bytes.go`, setting `tests_max_bytes` | `main`; refused at the start of the upload, and the counts are kept |
| Test result files of one step | 5,000 files, 20 MiB each, 100 MiB together, 50,000 tests in the list, 2 minutes to read them | `station/flight/tests.go`; the first three are flags of the Station | `main`; what is left out is a problem of the report |
| Tests of one step listed as failed | 500, with 600 bytes of message each | `station/flight/tests.go` | `main`; the counts have all of them |
| Artifacts and outputs of one Flight, the latest attempt of each step | 4 GiB by default, 1 MiB to 64 GiB | `modules/pipelines/bytes.go`, setting `artifact_max_flight_bytes` | `main`; the first artifacts are kept, and a step whose output would pass it has failed. What earlier attempts of a step sent is stored too and not counted, so a step with `retry: 10` can store up to eleven times its share |
| Files one artifact, or one output, holds | 10,000 by default, 1 to 100,000; a manifest of at most 1 MiB; a path of at most 1,024 bytes | `modules/pipelines/bytes.go`, setting `artifact_max_files`, `manifestPathBound`, `maxManifestBytes` | `main` |
| Sets of files one step keeps | 10 | `modules/pipelines/definition/limits.go`, `Artifacts`; `bytes.go`, `artifactSlots` | `main` |
| Outputs one step hands on | 10 | `modules/pipelines/definition/outputs.go`, `maxOutputs` | `main` |
| Parts of one divided step | 2 to 100; each counts as a step of the Flight | `modules/pipelines/definition/limits.go`, `Parts` | `main` |
| The list of a divided step | 10,000 items, 512 KiB, 1,000 bytes for one item | `modules/pipelines/splits.go`, `MaxSplitItems`, `MaxSplitBytes`, `MaxItemBytes`; the Station holds the same before it sends | `main`; the part fails with `list_too_long`; one that names nothing fails with `list_empty` |
| The lists of all divided steps of one Flight together | 8 MiB | `modules/pipelines/splits.go`, `MaxFlightSplitBytes` | `main`; the part whose list would pass it fails with `list_too_long` |
| Items of one divided step that have a time | 20,000, the ones timed last | `modules/pipelines/splits.go`, `MaxItemTimes` | `main`; an older time is removed, and the item then counts as the average of the others |
| How long the time of an item is kept that no list names any more | 90 days | `modules/pipelines/splits.go`, `itemTimesKept` | `main` |
| Reads of a pipeline file, asked for without a run, that wait | 20 of an Organization, 10 of them asked for by one person | `modules/pipelines/readnow.go`, `MaxWaitingFileReads`, `MaxOwnFileReads` | `main`; one more is refused until one has ended |
| How long a read of a pipeline file waits, and how old one may be that is given again | 2 minutes; 10 seconds, also when it failed | `modules/pipelines/readnow.go`, `FileReadLimit`, `FileReadFresh` | `main` |
| One request for the files of a step before | 8 MiB, sent again while the server does not answer | `station/flight/outputs.go`, `inputPart` | `main` |
| How long an output is kept | 7 days; a deleted one cannot be taken back | `modules/pipelines/outputs.go`, `outputDays` | `main` |
| One read of a log | 16 MiB; 64 KiB as text; a wait of at most 20 s | `modules/pipelines/bytes.go`, `MaxLogRead`, `MaxLogText`, `MaxLogWait` | `main` |
| Objects an item lists under one fence | 100 | `kernel/access/stations/objects.go`, `ObjectsConfig.ListLimit` | `main` |
| How long a log or an artifact is kept | 90 days; a deleted log can be taken back for 1 hour, an artifact for 7 days | `modules/pipelines/bytes.go`, `blobKinds`; an Organization's placement of the kind says otherwise | `main` |
| Stored bytes of an Organization | the blob part's quota refuses a part past it (`blob.ErrQuotaExceeded`, answered 422 to the Station) | `kernel/blob/quota.go` | `main` |

### Job queue

| Limit | Value | Source | Where |
|---|---|---|---|
| Payload of a job, before sealing | 64 KiB | `kernel/jobs/operate/registry.go`, `MaxPayloadBytes` | `main` |
| Attempts of a job | 5 | `kernel/jobs/operate/queue.go`, `DefaultMaxAttempts` | `main` |
| Lease | 30 s | `queue.go`, `DefaultLease` | `main` |
| Poll of an idle worker | 1 s | `queue.go`, `DefaultPoll` | `main` |
| Workers of a server | 4 | `queue.go`, `DefaultConcurrency` | `main` |
| Time without progress of a singleton | 5 min | `queue.go`, `DefaultHang` | `main` |
| Report of counts to the observer | every 10 s | `queue.go`, `DefaultViewEvery` | `main` |
| Heartbeat of a server | every 5 s | `queue.go`, `DefaultPeerEvery` | `main` |
| Wait of a fold with nothing to fold | 1 s | `queue.go`, `DefaultFoldEvery` | `main` |
| Back-off between attempts | 2 s base, 10 min ceiling | `queue.go`, `Config.withDefaults` | `main` |
| Pool size and idle-transaction limit assumed | 10 and 30 s | `queue.go`, `DefaultPool`, `DefaultTxLimit` | `main` |
| Jobs of one `EnqueueMany` statement | 1,000 | `queue.go`, `bulkChunk` | `main` |
| Timeout of a job in a transaction | 15 s, at most 20 s | `registry.go`, `DefaultTxTimeout`, `MaxTxTimeout` | `main` |
| Timeout of a long job | 5 min, at most 1 h | `registry.go`, `DefaultLongTimeout`, `MaxLongTimeout` | `main` |
| Transaction that records a long job's result | 10 s | `registry.go`, `RecordTimeout` | `main` |
| Shortest period of a schedule | 1 s | `registry.go`, `MinPeriod` | `main` |
| Hand-backs of a job to another server | 20 | `kernel/jobs/operate/run.go`, `MaxHandBacks` | `main` |
| Runs that ignored cancellation before a kind is parked | 3 | `kernel/jobs/operate/leak.go`, `DefaultMaxLeaked` | `main` |
| Weight of an Organization in the Round | 1 to 1,000,000, default 20 | `kernel/data/migrations/0005_jobs.sql`, constraint `job_orgs_weight_check` | `main` |
| Organizations in one read of the Round | 8 | `kernel/jobs/operate/claim.go`, `batchSize` | `main` |
| Batches between reads of the whole Round | 4 | `claim.go`, `stealEvery` | `main` |
| Organizations with wakes applied in one sweep, rows of one read | 64 and 256 | `claim.go`, `wakeBatch`, `wakeRows` | `main` |
| Buckets of the Round | 16 | `claim.go`, `bucketCount` | `main` |
| Tasks of one server that apply wakes | 4 | `kernel/jobs/operate/wakes.go`, `wakeWorkers` | `main` |
| Organizations in one walk of old wakes, sweeps between restarts | 256 and 4 | `wakes.go`, `staleRows`, `staleRestart` | `main` |
| Periods of silence before a server's row is removed | 10 | `kernel/jobs/operate/peers.go`, `forgetServersAfter` | `main` |
| Tasks of one server that fold counts, of which always running | 8, 2 | `kernel/jobs/operate/server.go`, `foldWorkers`, `baseFoldWorkers` | `main` |
| Largest spread of a periodic schedule, spread of a daily one | 5 min, 1 min | `kernel/jobs/operate/schedule.go`, `maxJitter`, `dailyJitter` | `main` |

### API framework

| Limit | Value | Source | Where |
|---|---|---|---|
| Class `quick` | no body, 5 s | `kernel/api/core.yaml`, `x-launchway-classes` | `api` |
| Class `default` | 1 MiB, 15 s | `core.yaml` | `api` |
| Class `bulk` | 8 MiB, 60 s | `core.yaml` | `api` |
| Class `stream` | no body, 5 s to accept | `core.yaml` | `api` |
| Idempotency key | 8 to 128 characters of `A-Za-z0-9._~-` | `core.yaml`, parameter `IdempotencyKey` | `api` |
| Lifetime of an idempotency key | 24 h | `kernel/api/exec.go`, `IdempotencyTTL` | `api` |
| Lifetime of a cursor | 24 h | `kernel/api/cursor.go`, `CursorTTL` | `api` |
| Length of a cursor key | at least 32 bytes | `cursor.go`, `minCursorKey` | `api` |
| Nesting of a JSON body | 64 | `kernel/api/body.go`, `maxJSONDepth` | `api` |
| Length of a request path | 2,048 | `kernel/api/serve.go`, `maxPath` | `api` |
| Time to send the headers | 10 s | `kernel/api/server.go`, `readHeaderTimeout` | `api` |
| Time to send a whole request | 30 s | `server.go`, `readTimeout` | `api` |
| Idle time between requests | 60 s | `server.go`, `idleTimeout` | `api` |
| Time to write an answer of an unmatched route, margin for a matched one | 30 s, 5 s | `server.go`, `writeTimeout`, `writeMargin` | `api` |
| Bytes of request headers | 16 KiB | `server.go`, `MaxHeaderBytes` of the `http.Server` | `api` |
| Requests in flight, and for one Organization | 4,096 and 256 | `server.go`, `Config.MaxInFlight`, `Config.MaxInFlightPerOrganization` | `api` |
| Time a readiness answer is reused | 2 s | `server.go`, `Config.ReadyCacheFor` | `api` |
| Shutdown grace | 20 s | `cmd/server/serve.go`, `shutdownGrace` | `api` |
| Rate of a caller, an Organization, an address | 50, 200 and 100 a second; bursts 100, 400 and 200 | `kernel/api/limiter.go`, `DefaultBuckets` | `api` |
| Rate of ending sessions, of one caller | 1 a second, burst 30, apart from the caller's other requests: a sign-out and the end of a session from another device | `kernel/api/limiter.go`, `DefaultBuckets` | `api` |
| Rate of one API token | 2 a second, burst 120, asked before its holder's; what it allows counts against its holder's too | `kernel/api/limiter.go`, `DefaultBuckets` | `api` |
| Rate of one API token at a protocol door that moves content (the registry) | 100 a second, burst 3,000, apart from the token's other requests, which it does not spend | `kernel/api/limiter.go`, `DefaultBuckets` | `api` |
| Rate of refused credentials | 0.5 a second for one address and credential, burst 10; 20 a second for one address, burst 500 | `limiter.go`, `DefaultBuckets` | `api` |
| Keys in each table of the limiter | 100,000 | `limiter.go`, `DefaultBuckets().MaxKeys` | `api` |
| Shards of each table, keys looked at to forget one | 64 and 8 | `limiter.go`, `shardCount`, `evictLooks` | `api` |
| Streams open for a caller, for an Organization | 8 and 64 | `limiter.go`, `DefaultBuckets` | `api` |
| Failed re-checks before a stream closes, longest time unverified | 3 and 5 min | `server.go`, `Config.StreamRecheckFailures`, `Config.StreamUnverifiedMax` | `api` |
| Time a stream's handler has to return, rest between key purges | 5 s and 5 min | `server.go`, `Config.StreamGrace`; `purge.go`, `DefaultPurgeEvery` | `api` |

### Expression language

Each limit has a default (`DefaultLimits`) and a highest value (`MaxLimits`) in `kernel/expression/limits.go`. A surface may set a limit up to its highest value and no higher. All on `main`.

| Limit | Default | Highest | Identifier |
|---|---|---|---|
| Length of an expression | 4,096 bytes | 65,536 | `SourceBytes` |
| Nesting depth | 40 | 100 | `ParseDepth` |
| Static cost estimate at save time | 5,000,000 steps | 20,000,000 | `CheckCost` |
| Cost at run time | 5,000,000 steps | 20,000,000 | `RunCost` |
| Length of a regular expression, glob or version range | 256 bytes | 1,024 | `PatternBytes` |
| Memory of one run | 16,777,216 bytes | 67,108,864 | `MemoryBytes` |
| One text handed in | 65,536 bytes | 1,048,576 | `StringBytes` |
| A text, bytes or list one function builds | 262,144 bytes | 1,048,576 | `TextBytes` |
| Size of the answer | 262,144 bytes | 4,194,304 | `ResultBytes` |
| Size of a value handed in | 1,048,576 bytes | 8,388,608 | `ValueBytes` |
| Time of one evaluation | 1 s | 5 s | `Timeout` |
| Entries of a list or map in a value | 1,000 | 5,000 | `VarSize` |
| Memory ceiling of one evaluation at the defaults | 18,612,224 bytes | | `Surface.MemoryCeiling` |

### Home packages

| Limit | Value | Source | Where |
|---|---|---|---|
| Longest timeout of an HTTP client | 5 min | `kernel/httpclient/httpclient.go`, `MaxTimeout` | `main` |
| Redirects an HTTP client may follow, and the default | at most 10, default 5 | `httpclient.go`, `MaxRedirects`, `defaultRedirects` | `main` |
| Longest time a process may run | 10 min | `kernel/proc/proc.go`, `MaxTimeout` | `main` |
| Longest maximum a caller may allow a streamed process; default and longest TERM/output-drain grace; default kept standard error | 24 hours; 5 seconds and 1 minute; 64 KiB | `kernel/proc/stream.go`, `StreamCeiling`, `defaultGrace`, `maxStreamGrace`, `defaultStderrKeep` | `main` |

### Gates and the test database

| Limit | Value | Source | Where |
|---|---|---|---|
| Coverage floor of every package | 80 percent | `quality/rules.json`, `coverage_floor` | `main` |
| Data of the test PostgreSQL server | a memory file system of 4 GiB, 500 connections | `scripts/ci/test-postgres.sh` | `main` |

### Encryption at rest

| Limit | Value | Source | Where |
|---|---|---|---|
| Plaintext of one sealed value | 4 MiB | `kernel/crypt/envelope.go`, `MaxPlaintext` | `main` |
| Shortest envelope | 62 bytes | `envelope.go`, `MinSealedBytes` | `main` |
| Keys of one Organization | 200 | `kernel/crypt/keys.go`, `MaxKeys` | `main` |
| Organizations whose keys a process caches | 10,000 | `kernel/crypt/service.go`, `DefaultCacheOrgs` | `main` |
| Lifetime of a cached key | 5 min | `service.go`, `DefaultCacheTTL` | `main` |
| One call to the key service | 10 s | `service.go`, `DefaultProviderTimeout` | `main` |
| Length of a declaration value in a migration comment | 300 bytes | `tools/migcheck/class.go` | `main` |

### Members

| Limit | Value | Source | Where |
|---|---|---|---|
| Life of an invitation | 72 hours | `kernel/access/people.go`, `InvitationLife` | `main` |
| Invitations of an Organization at once | 100 | `kernel/access/invitations.go`, `MaxInvitations` | `main` |
| Length of a member's name | 80 characters | `kernel/access/contract.yaml`, `MemberInvite` | `main` |
| Keeping the name of a member who left | 365 days | `kernel/access/members_sweep.go`, `FormerNameKept` | `main` |
| Keeping the passkeys and SSH keys of a person in no Organization | 24 hours | `kernel/access/feed.go`, `UnattachedFor` | `main` |
| Time between two checks of a running Git transfer | 500 ms | `modules/git/role/stream.go`, `accessEvery` | `main` |
| Time a running Git transfer goes on after the last good answer when none comes | 25 to 30 seconds, drawn for each | `modules/git/role/stream.go`, `accessKept`, `accessSpread` | `main` |

### Software graph

A scope is what one source says about one thing (the manifests of one repository). A run that would pass a limit of its scope is refused and leaves the scope as far as it had come; a new scope past the most an Organization may have is refused. While a run goes on, a scope may hold twice its limit: what the run has said beside what it has not yet replaced.

| Limit | Value | Source | Where |
|---|---|---|---|
| Pieces of evidence in one scope | 200,000 | `kernel/records/graph/graph.go`, `Settings.MaxScopeRows` | `graph2` |
| Bytes of text in the evidence of one scope | 100 MiB | `kernel/records/graph/graph.go`, `Settings.MaxScopeBytes` | `graph2` |
| Open scopes of one Organization (one dropped, or that only failed, does not count) | 100,000 | `kernel/records/graph/graph.go`, `Settings.MaxScopes` | `graph2` |
| Spans one edge keeps | 1,000 | `kernel/records/graph/graph.go`, `Settings.MaxEdgeSpans` | `main` |

### Projects

Each is a server flag as well; see [Projects reference](projects.md#limits).

| Limit | Value | Source | Where |
|---|---|---|---|
| Deepest an Organization may set | 16 | `kernel/projects/projects.go`, `DefaultDepthCeiling` | `perm1` |
| Depth no setting can pass | 64 | `kernel/projects/projects.go`, `HardDepth` | `perm1` |
| Depth of an Organization that set none | 8 | `kernel/projects/projects.go`, `DefaultDepth` | `perm1` |
| Projects of one Organization | 10,000 | `kernel/projects/projects.go`, `DefaultProjectLimit` | `perm1` |
| Old paths kept by one Organization | 10,000 | `kernel/projects/projects.go`, `DefaultAliasLimit` | `perm1` |
| Projects one move or recursive deletion touches | 1,000 | `kernel/projects/projects.go`, `DefaultSubtreeLimit` | `perm1` |
| Length of a path | 4,096 bytes | `kernel/projects/paths.go`, `maxPathBytes` | `perm1` |
