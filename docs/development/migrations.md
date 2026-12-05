# Database schema and upgrades that can be rolled back {#database-schema-and-upgrades-that-can-be-rolled-back}

Launchway servers share one database and keep nothing in memory, so during an upgrade old and new
servers run side by side against the same data: in a rolling upgrade, in a canary, and again if
the new version is rolled back after it has migrated the database. This page is the rule that
keeps that safe, and what to do when you change the schema or the event log.

## How it works

Every migration has a number (its schema version) and declares a **compatibility class**. Which
migration has which number is written in one place, `internal/engine/migrations_list.go`: migrations 1 to 23 are
the block at the top of `db.go`, and every later one is one line of the list naming its number and its variable.
To add a migration, write its constant and its variable in a file of its own and add one line at the end of the
list. A number listed twice or left out stops the engine from starting and fails
`TestMigrationListRefusesADuplicateAGapAndADisorder`; a variable of type `migration` that is not in the list fails
`TestNoMigrationIsRegisteredOutsideTheList`; and `TestMigrationListEqualsWhatTheOldRegistrationProduced` pins what
numbers 1 to 93 are (their class and their SQL), so a line cannot be moved or edited once it has shipped. Two
branches that each add a migration meet on the same line of the list, and the later one renumbers.

A migration also has a **kind**: `startup` (all of them so far), `online` or `contract`, for work on tables too big to change in the
migration's transaction (*Online migrations*, below). Each migration declares a **compatibility class**:

- **additive**: code that knows only the migrations before it keeps working. New tables, new
  columns that are nullable or have a default, new indexes. Nothing that older code would
  misread: no new meaning for an existing column, no new `NOT NULL` column without a default, no
  constraint that writes from older code would break, no data rewritten in place.
- **breaking**: anything else. Code older than this migration must not run against the database.

The database's `meta` table keeps `schema_version` (the newest migration applied) and
`schema_min`, the **minimum code schema**: the number of the newest breaking migration applied.
When a server starts:

- If the database is older than the server, the server applies the missing migrations, each in a
  transaction of its own that checks the version again. On PostgreSQL, servers starting together
  take turns under an advisory lock: exactly one applies each migration, and the others wait and
  then find nothing to do. Each migration applied is logged.
- If the database is newer but the server knows at least `schema_min`, the server starts and logs
  once that it is running against a newer schema.
- If the server knows less than `schema_min`, it refuses to start, and says which schema it needs.

`/readyz` and `/api/v1/info` report `schema.code` (what this build knows), `schema.database` and
`schema.minimum`. `/readyz` reads them on every call, so a server that is still running when a
newer one applies a breaking migration stops reporting ready.

### The ledger: a shipped migration is never edited

Migration 94 adds two tables that describe the installation (not an Organization): `schema_migrations`, one row per
migration, and `schema_state`, one row. A row of `schema_migrations` holds the migration's number, its class, a checksum,
the build that applied it, when, how long it took, its origin (`applied`, or `backfilled` for a migration that ran before
the ledger existed, which migration 94 writes itself from the build's text), and when the start-up repair rebuilt it, if it
did. The rows of 1 to 93 are written by migration 94 in all cases, for a new database too, because the tables do not exist
before it. From 94 on, `migrateOne` writes a migration's row in the migration's own transaction, with the version in
`meta` (which an older build still reads; `schema_state` mirrors it). **`meta` is the source for the version and the minimum**: a
contraction run by a build older than this one raises the minimum in `meta` and not in `schema_state`, and nothing compares the
two. A later release moves the readers and drops the copy in `meta`.

The **checksum** is the SHA-256 of the migration's statements as the database in use runs them: its SQL after `render` has
filled in the dialect placeholders. It holds no time, no build and no map order, so the same text gives the same checksum
on every start. The two databases render differently, so their checksums are not comparable; a ledger is only read by a
build on its own database. A migration is SQL only today. A migration with Go logic added later must hash that logic's
statements and a version string too, or a change to its behavior would not change its checksum.

At start, before the server migrates, it compares every stored checksum for a migration it also knows with its own
(`verifyLedger`, ledger.go), and refuses to start when one differs, naming the migration and both checksums. It also refuses
a class that changed, a missing row, and a ledger whose newest row is not the version `meta` records. **So never edit a
migration after it has shipped: add a new one.** Two things enforce it, and they check different histories:
`TestMigrationListEqualsWhatTheOldRegistrationProduced` and the migration lint fail the build before it ships, and the
ledger refuses a database that ran the old text. A build older than the database ignores rows for migrations it does not
know and follows the compatibility rules (`SchemaInfo`) unchanged.

A **backfilled** row is verified like any other, but it asserts this build's text of a migration this build did not run, so a
mismatch on one says "was recorded by backfill", not "was applied". The rendered checksums of every shipped migration, for both
databases, are pinned in `testdata/migration_checksums.txt` by `TestRenderedChecksumsArePinned`, and the raw text of 1 to 94 in
`testdata/migrations.golden`: a change to `store.Render` or a placeholder that alters what an existing migration renders to fails
there, in the repository, and not at an operator's start. Add the new line of each file (`-update-checksums`) only for a new
migration.

If a refusal is wrong (the stored and the running text of a migration are known to be equivalent: a comment, or a change that
renders to the same statements), an operator can stop the servers and run `launchway doctor migrations --accept N --reason "..."`.
It writes this build's checksum into the row, sets its origin to `accepted` with who, when, the checksum it had and the reason,
and prints a prominent log line (the audit log belongs to an Organization and is not reachable offline). It never touches the schema,
and it refuses for a migration whose checksum already matches. `--by` is free text, unverified. Every later start warns about each accepted
row (`verifyLedger`) and the first server to start after the acceptance writes one `migration.accept` audit entry for it, claiming
the row first (`audited_at`) so that servers starting together write it once. Stop the servers before accepting: the command does not
check. It is wrong when the migration really changed: the database holds
what the old text made, and only a new migration can change that.

A stand-in (a migration an earlier build recorded as empty) is the one history that is allowed to change: the start-up
repair rebuilds what it left out, and then (`adoptRepaired`) sets that row's checksum to this build's and records the
time in `repaired_at`. A migration recorded as empty that was not repaired is refused like any other edit.

Every new table needs a line in `internal/store/tables.go`; the two ledger tables are `Global`, `GrowthSmall`, bounded by
the number of migrations in the source.

### The catalog fingerprint

A server whose database is at its build's newest schema lists what the database holds in the schema it uses (`catalogListing`,
catalog.go): one line each for tables, columns (type, nullability, default), constraints and indexes, sorted, in the form of
its own database, and compares it with the expected listing checked in as `catalog_expected_postgres.txt` and
`catalog_expected_sqlite.txt`. `schema_state.catalog_sha256` stores the SHA-256 of the live listing. A listing, not a hash,
is compared, because a hash cannot say whether an object is missing or extra. Any migration that changes a table, a column, a
constraint or an index changes the listing, so `TestCatalogExpectedIsCurrent` fails until you write the files again:

```text
go test ./internal/engine/ -run TestCatalogExpectedIsCurrent -update-catalog
LAUNCHWAY_TEST_POSTGRES=... go test ./internal/engine/ -run TestCatalogExpectedIsCurrent -update-catalog
```

and review the diff. A difference found at start is logged as an error and shown by `launchway doctor migrations`; `/readyz` and `/api/v1/info` are public
and carry only the word `schema.catalog`: `ok`, `drift`, `skipped` or `unknown`, never an object name, a count or the fingerprint. It does
not stop the server. The listing is written on one PostgreSQL major version (the first line of the file says which); a server of another
major version is `skipped`, with the reason, until its listing is checked in. The expected listing is that of a database migrated from nothing,
and an installation that has turned several Organizations on has had its keys rebuilt by the wall contractions, so the
comparison is not made for it. Policies, grants and functions are not listed: the wall and the role setup put them on.

### Who creates `meta`

A new database has no `meta` table. The first migration creates it, in its own transaction, as the role that migrates
(`store.CreateMeta`, called by `migrateOne`). A server that finds the database whole creates nothing, so opening a migrated database needs no right to
create a table; migrating still does, until migrations run as a job of their own as the owner role.

### The recorded version must match the actual schema

A schema number is only a claim that its migration ran. In particular, a feature-branch build may
have advanced the number with an empty placeholder for another branch's migration. After applying
any migrations and checking compatibility, but before recovering runs or opening the HTTP listener,
the server checks every marker in `schemaMarkers` (`internal/engine/schema_markers.go`) up to and
including the recorded database version. The markers currently cover the tables and columns of
schemas 17 to 27. The migration-order tests use the same marker list and the same SQLite and
PostgreSQL metadata helpers, so the startup check and those tests cannot drift apart.

These are metadata lookups (`sqlite_master` and `pragma_table_info` on SQLite, `information_schema`
on PostgreSQL), not scans of application tables. A correctly migrated database at any supported
version starts normally, including a database below schema 17, for which no marker is due yet.

If anything due is missing, startup refuses with an error naming the recorded schema and every
missing table and column, grouped by the migration that should have created it. Restore a
known-good backup, or recreate only the listed objects using the corresponding migration SQL in
`internal/engine/db.go`; do not change `meta.schema_version` to conceal the mismatch, and do not
blindly rerun a whole migration whose other objects already exist.

The markers are checked for every database at or past their schema, whatever build opens it, so
a migration that drops or renames a marked table or column would make every upgraded database
refuse to start. Such a migration must set `retired` on that marker to its own schema number
(0, the default, means never): a database recorded at or past `retired` is not asked for the
object. `checkMarkers` in the migration-order tests honours it too.

An operator who knowingly needs to start anyway, for example to repair the database, can set
`LAUNCHWAY_SKIP_SCHEMA_CHECK=1` in the server process's environment. The refusal message names this
escape hatch. Using it logs a warning with the missing objects; it does not bypass errors reading
the database's metadata, and runs may still fail on the missing objects. Remove the variable after
repair so a later mismatch cannot start unnoticed.

The classes of migrations 1 to 7 were declared after they shipped, and are honest about the
release before each: 1, 2, 3, 4 and 7 are breaking, 5 and 6 additive (see the comments in
`db.go`). Releases before schema 8 also refuse any newer database whatever its class, so the
first roll back (rollback) this makes possible is from a release after schema 8 to one at schema 8 or later.

## The event log is part of the schema

A Flight's state is folded from its events, and every server folds every run it touches. So a new
event type, or a new field whose meaning older servers must not ignore, is a schema change too:

- Each event type records the schema that brought it (`eventSince` in `events.go`). A new event
  type comes with a new migration, which may have no SQL at all.
- A server that meets an event type it does not know, an event marked `requires` a newer schema,
  a pipeline key it does not know, or a step kind, step outcome, run status or skip kind it does
  not know, does not guess. The Flight (run) is marked as needing a newer server (`not_understood` and
  `needs_newer_server` in the API, a notice in the UI) and the server leaves it alone: it does
  not lease its steps, expire its leases or approvals, cancel, resume or re-run it. Every other
  run carries on as usual. A server of the newer version finishes it.
- Unknown fields in an event are ignored. Add a field only if older servers may safely ignore it
  (it only records more, as `inputs` on `step.leased` does). If they must not ignore it, set
  `Payload.Requires` on that event to the schema that understands it.
- `runs.min_schema` holds the newest schema among a Flight's events, so older servers skip such runs
  in SQL instead of reading them first.

New pipeline keys need care beyond the database. A server that does not know a key cannot parse
a pipeline file that uses it: when it polls a repository whose pipeline uses the key, it records
an error for the push and starts nothing, and since one server acts on each push, a push may be
lost that way during a rolling upgrade. Start using new keys in pipeline files only once every
server runs the release that knows them, and stop before rolling back. Schema 9's
`on.pull_request` and `supersede` are such keys; their Flights are left to servers of schema 9 as
described above (a pull-request run's pipeline always has `on.pull_request`, which keeps older
servers from running it without the secrets rule they do not know). Schema 10's
`reports` is another: a Flight whose pipeline declares test reports has `runs.min_schema` 10, so a
schema-9 server leaves it alone rather than run its steps without collecting their reports. The
test summary schema 10 adds to `step.finished` and `step.canceled` events is a field older servers
may safely ignore, so it needs no `requires`.

Schema 11 brings deploy and roll back steps (`kind: deploy`, `kind: rollback`) and the `deploy.*`
events. It is additive: new tables and new columns with defaults. A run with such steps has
`runs.min_schema` 11 from creation, so a schema-10 server leaves it alone entirely: it does not
lease its steps (deploy steps are only ever leased to deploy runners anyway), expire its waits,
cancel, resume or re-run it, and it ignores the new tables, the environment locks among them. An
older server does list a waiting deploy step among its approvals, because it cannot tell the two
waits apart, but refuses to decide it. On a roll back to schema 10, open deployments keep their
locks and stay as they are; when a schema-11 server runs again they resume, and a deployment
whose deadline passed meanwhile is failed at once, saying what was last observed, which runs its
Roll back step if it has one. The pipeline keys of deploy steps, and the `environments:` and
`runner_pools:` settings, carry the same caveat as schema 9's keys: use them only once every server
knows them.

Schema 12's `artifacts`, `fetch`, `reports.findings` and `reports.sbom` are handled the same way
as schema 10's `reports`: runs whose pipeline uses them have `runs.min_schema` 12, so a schema-11
server leaves them alone (`TestOlderBuildLeavesArtifactRunsAlone`), and the summaries schema 12
adds to finishing events (`findings`, `sbom`, `artifacts`) only record. Its tables are new and
ignored by older servers. Runners are part of this too: a runner that does not report the feature
`artifacts` is never given a step that keeps or fetches artifacts, which it would silently skip.

Schema 13's `inputs`, `for_each` (with `each` on the steps a loop makes, and `loops` in the
graph), `when: { input: … }`, `on.schedule` and `on.webhook` are such keys too. A Flight whose
pipeline uses any of them, whose trigger carries input values, or whose event is `schedule` or
`webhook` has `runs.min_schema` 13, so a server of schema 12 leaves it alone
(`TestOlderBuildLeavesTriggerRunsAlone`). Schema 13 adds no event type. Its API tokens limited to
a role or Repositories are stored under a `v2:` hash that older servers never look up, so a roll back
refuses such tokens instead of granting their owner's full rights.

Schema 14 brings commands on a deployment's rollout and rollout steps. It is additive: new columns
on `deploy_commands`, `deployments` and `environment_state`, and four events, `deploy.command`,
`deploy.command_withdrawn`, `deploy.command_taken` and `deploy.command_done`. A pipeline with a
rollout step, `rollout.until: paused`, `rollout.pauses`, an approval's `deployment`, `abort_first`
or `on_cancel: abort` has `runs.min_schema` 14 from creation; some of these a schema-11 server would
misread rather than refuse (it knows `until`, `on_cancel` and `deployment` as fields), so such a
pipeline also carries `"requires": 14`, a field older servers do not know, which makes them read it
as not understood. A command given to a deployment of an older run raises that Flight's `min_schema` to
14 the same way. On a roll back to an older release, open deployments with such runs keep their locks
and are left alone; commands nobody took stay pending (and can be withdrawn by a schema-14 server).
Older servers ignore the new columns, so what was last seen of idle services stops being refreshed
but is not lost. A deploy runner of schema 14 talking to an older server finds no commands endpoint
and asks again only every five minutes; an older deploy runner never takes commands and is not given
idle services (it does not say it can observe them slowly), but observes open deployments as before.
`protected:` on environments and `environments:` on access bindings are settings older servers
refuse: set them only once every server knows them.

Schema 15 brings image steps (`kind: image`) and deploy changes that pin an image by `digest`. It is
additive: two new tables (`images`, `image_refs`, derived from a summary in the event that ends an
image step's attempt) and no new event type. A pipeline with an image step or a digest change has
`runs.min_schema` 15 from creation and carries `"requires": 15`, so older servers leave such runs
alone (`TestOlderBuildLeavesImageRunsAlone`) and refuse to start one; servers before schema 14 cannot
read the pipeline at all. Runners must say they can build images (`images`), so an older runner is
never given an image step, nor any step of a Flight that has one. A deploy change with a digest has no
tag, so a deploy runner older than this refuses the empty tag instead of writing a tag. The SBOM, the
findings and the provenance of an image step are ordinary reports and artifacts (schema 12). On a
Roll back, image runs still open are left to a schema-15 server; the runners' `images:` setting and
the Helm chart's `runner.images` must be taken out first, as older runners refuse a setting they do
not know.

Schema 16 brings delivery policies. It is additive: four new tables (`policy_sources`, what servers
loaded from Git sources of policies; `policy_evaluations`, derived from events; `policy_waiver_events`,
the log of waivers, and `policy_waivers`, derived from it) and one event type, `policy.evaluated`.
A run a policy governs gets a `policy.evaluated` event in the transaction that creates it (or, if it
was created before a policy governed it, at the first gate it meets), which gives it
`runs.min_schema` 16, so a schema-15 server leaves it alone rather than run its steps past gates it
does not know (`TestOlderBuildLeavesPolicyRunsAlone`). Runs no policy governs are unchanged and stay
readable by schema 15. Findings summaries gain `by_tool`, which older servers ignore, as it only
records. A build limited to schema 15 refuses to start with policies configured. The `policy:`
setting is one older servers refuse, so the Helm chart writes it only when `config.policy` is set.

Rolling back from schema 16 to 15:

1. Take `policy:` out of every server's configuration (`config.policy` with the chart), and let the
   servers of schema 16 restart without it: new Flights are then not governed, and older servers can
   handle them. Runs that already have decisions stay at `min_schema` 16.
2. Roll the servers back. Runs at `min_schema` 16 still open are left alone by the older servers
   (shown as needing a newer server); cancel them before rolling back, or let a schema-16 server
   finish them after a roll forward. Their decisions and the waivers stay in the database, unused.
3. Nothing needs restoring: the new tables are ignored by schema 15, and a roll forward picks up
   where it stopped (waivers that expired meanwhile are expired).

During a rolling upgrade, configure policies only once every server runs schema 16: until then an
older server could start a deploy that a newer one would have judged.

Schema 17 brings the built-in blob store: Artifacts kept in the database (`blob_uploads`, `blob_parts`, `blob_chunks`, `blob_objects`, which are
`blobstore.DatabaseSchema` word for word; `TestBlobSchemaIsFrozen` fails if that text changes), and
`artifact_blobs.store`, the kind of store each blob was written to (`''` before 17). It is
additive and adds no event type. With no store configured, a server of 17 on PostgreSQL uses the
database store; an older server, with the same configuration, uses its own directory, finds the
store marker missing there (it is in the database store) and keeps no artifacts, saying why. So
that it does not run steps whose artifacts it cannot keep or fetch, a Flight that keeps or fetches
Artifacts, created by a server using the database store, carries `"requires": 17` in its pipeline
(`runs.min_schema` 17): servers of 14 to 16 read it as not understood (in their words, "rollout
steps or keys that control a rollout", the only words they have for a pipeline's `requires`), list
and show it, and leave it alone (`TestOlderBuildLeavesDatabaseStoreRunsAlone`). `artifacts.store:
database` and `artifacts.database` are settings older servers refuse: the Helm chart writes them
only when set.

Rolling back from schema 17 to 16 is described in full in
[docs/artifacts.md](../artifacts.md#upgrading-to-schema-17-and-rolling-back). In short: take
`artifacts.store: database` and `artifacts.database` out of the configuration; to keep artifacts,
copy them into a store schema 16 knows first (`launchway blobs copy --from database --to s3`, or a
shared directory) and switch to it; then roll the servers back. Runs at `min_schema` 17 still open
wait for a schema-17 server. The new tables and column are ignored by schema 16.

Schema 18 brings richer test results, test attachments, coverage and HTML reports. It is additive:
three columns with defaults on `test_cases` (`tags`, `variant`, `extra`), two new tables
(`coverage_reports`, derived from the coverage summary in the event that ends an attempt, and
`coverage_files`, kept beside the events like `test_cases`), and no new event type. Attachments
and HTML reports are artifacts of kinds `test-attachments`, `test-embedded` and `html-report`
(schema 12's tables). Older servers write `test_cases` without the new columns (they take their
defaults), ignore the new tables, and ignore the new summary fields (`tests.attachments`,
`coverage`), which only record. A pipeline that uses `reports.tests.attachments`,
`reports.coverage` or `reports.html` has `runs.min_schema` 18 from creation, and older servers
cannot read it anyway: their strict reading of the pipeline fails on the new keys, so they leave
the Flight alone (`TestOlderBuildLeavesReportRunsAlone`). Runners are part of this: a step that
declares coverage is given only to a runner that reports the feature `coverage`; attachments and
HTML reports are kept by any runner that knows artifacts (the server adds them to the step's
Artifacts, with their limits, and enforces the limits itself). A test's key now includes its
variant (browser or Repository) when a report gives one; results without one keep the keys they had,
so histories carry on.

Rolling back from schema 18 to 17:

1. Take `reports.tests.attachments`, `reports.coverage` and `reports.html` out of pipeline files
   first; runs already started with them stay with schema-18 servers, and an older server leaves
   them alone (they show as needing a newer server).
2. Take the `reports:` section out of the server configuration (with the Helm chart, unset every
   `config.reports.*` value): older servers refuse a setting they do not know.
3. Roll the servers back. Nothing in the database needs undoing: older servers ignore the new
   columns and tables. Attachments and HTML reports already kept stay listed as artifacts and
   expire as usual; the older UI shows them on the artifacts tab only.
4. Runners may be rolled back in any order; an older runner simply never says `coverage`, so a
   step that declares coverage waits for a newer one.

Attachments and HTML reports are ordinary artifacts, so they are kept wherever the server keeps
Artifacts, the database store included (`TestReportsInTheDatabaseStore`). Rolling back to 17 leaves
them readable there; going further back, to 16, they are copied with the other artifacts as above.

A Flight records the highest schema any of its features needs: a policy governing it 16, artifacts
kept in the database store 17, attachments, coverage or HTML reports 18
(`TestRunMinSchemaAcrossFeatures`). A database of schema 16 is migrated to 18 in one start, and a
build of 16 started against it again runs, says once that the database is newer, and leaves the
runs of 17 and 18 alone (`TestUpgradeFromSchema16AndBack`).

Schema 19 brings verify steps (`kind: verify`) and ai steps (`kind: ai`). It is additive: four new
tables (`verifications` and `verify_baselines`, projections of the verification events;
`ai_usage`, each Repository's model use per day; `ai_explanations`), a `kind` column on `steps` with a
default, and four event types of schema 19 (`verify.started`, `verify.interval`, `verify.verdict`,
`verify.override`). A pipeline with a verify or ai step has `runs.min_schema` 19 from creation and
carries `"requires": 19`, so older servers leave such runs alone, refuse to start one, and do not
expire, cancel or re-run them (`TestOlderBuildLeavesVerifyRunsAlone`). A paused verification
(`on_inconclusive: pause`) waits with `wait_kind = 'verify'`, which older servers do not list among
their approvals. Runners must say they can do the work: a deploy runner reports the feature `verify`
only when it has health sources, and a runner reports `ai` only when its operator turned `ai: true`
on; an older runner reports neither, so it is never given these steps. (Verification was built as
schema 20 on a branch where 16 to 19 were empty stand-ins; it was renumbered 19 when the branches
were merged, before any release. A development database started by such a branch image may still
have recorded the stand-ins; the startup schema check refuses it and names what is missing.)

To roll back from schema 19:

1. Take `kind: verify` and `kind: ai` steps out of the pipeline files, and let the Flights that have
   them finish (or cancel them on a schema-19 server). Runs still open are left alone by older
   servers and resume when a schema-19 server runs again: a deploy runner takes a verification up
   where it stopped, reading the intervals not reported yet, and one that waited (queued or paused)
   past its step's timeout fails, saying why. Intervals that ended meanwhile are read afterwards
   from the health sources (which keep the data); one whose data are gone has no data, which can
   make the verdict inconclusive, never a pass.
2. Remove the settings older releases refuse: the servers' `verification:` and `ai:` sections, the
   deploy runners' `health_sources:`, and the runners' `ai:`; with the Helm chart,
   `delivery.verification`, `ai.models`, `ai.serverSecretStores`, `runner.ai` and
   `delivery.deployRunner.ai`. The default render writes none of them.
3. Roll the servers and runners back. The new tables stay and are ignored; recorded baselines are
   used again after a later upgrade. Model use counted on the day of the roll back is not counted by
   older servers (they call no models).

Schema 20 brings runner identities. It is additive: four new tables (`runner_join_tokens`,
`runner_identities`, `runner_access_tokens`, `runner_assertions`) and new columns with defaults on
`runners` (`kind`, `auth`, `labels`, `accept`, `os`, `arch`); no new event type. A step a runner
refuses (its `accept:` section) ends with outcome `refused`, which servers of schema 19 and older
read as failed, with the runner's reason. Older servers never read the new tables. So:

- **Runner of this release, server of the previous one.** `launchway runner --join` gets 404 from
  `/api/runner/v2/join` and stops, saying the server does not enrol runners and to use the shared
  token. A runner that enrolled with a newer server and then meets an older one (a rolling upgrade,
  a roll back) is refused (its access token is not the shared token), asks for a new token, gets
  404, and keeps retrying with that message in its log until a server of schema 20 answers. With
  the shared token, a new runner works with an old server as before: the fields it adds to what it
  says about itself (labels, OS, architecture, accept) are ignored, and it still checks `accept:`
  itself.
- **Runner of the previous release, server of this one.** Nothing changes for it: the shared token
  and deploy pool tokens work, it is listed as using a shared token, and it takes the default pool's
  work (or its deploy pool's), unless the pool sets `require_identity`, which refuses it with a
  message saying to enrol.

Schema 21 brings build runner pools and the pipeline key `runner:`. It is additive: `runs` gains
`runner_pool` and `runner_labels` (defaults `''`). A pipeline with `runner:` carries `"requires":
21` and has `runs.min_schema` 21, so older servers leave its Flights alone; and while any build pool is
configured, every new Flight's `run.created` carries `requires: 21`, because an older server would
hand its steps to any runner. A build limited to schema 20 refuses to start with build pools
configured. The `runner_pools:` entries with `kind: build`, `require_identity`, `runner_admin`, and
the runner's `labels:`, `accept:`, `proxy:`, `no_proxy:` and `ca_file:` are settings older servers
and runners refuse: the chart writes them only when set.

Rolling back from schema 21 (and 20) to 19:

1. Take out of every server's configuration `runner_pools` entries with `kind: build` and
   `require_identity`, and `runner_admin`; take `labels:`, `accept:`, `proxy:`, `no_proxy:` and
   `ca_file:` out of runners' files (with the chart: `config.runnerPools`, `config.runnerAdmin`,
   `runner.labels`, `runner.accept`, `runner.join`). Give runners that enrolled the shared token
   (or their deploy pool's) instead: older servers do not know their identities.
2. Let the servers of schema 21 restart without build pools, so new Flights no longer need 21; cancel
   runs that do (pipelines with `runner:`, or runs created while build pools were configured), or
   let a schema-21 server finish them after a roll forward.
3. Roll the servers back. The new tables and columns are ignored; on a roll forward, identities
   that were not revoked work again (their access tokens will have expired; runners get new ones).

Runner identities and pools were built as schemas 21 and 22 on a branch where 17 to 20 were empty
stand-ins; they were renumbered 20 and 21 when the branches were merged, before any release. A
development database started by such a branch image may still have recorded the stand-ins; the
startup schema check refuses it and names what is missing.

Schema 22 brings step resources: the pipeline key `resources:` on a step, and two tables,
`step_resource_defaults` and `step_resource_limits`, that hold the installation's default CPU and
memory per step kind and its limits. It is additive. A pipeline whose steps write `resources:`
carries `"requires": 22`, so older servers leave its Flights alone. The tables are filled once, when a
server of schema 22 finds them empty, and the seed depends on the installation: a fresh one (no row
in `runs`) gets the recommended values compiled into the program (`pipeline.SeedStepResources`, with
`updated_by` `seed`); an installation that is upgraded, which has runs, gets every kind with empty
values (`updated_by` `upgrade`), so that no step is sized and its pipelines run as they did. An
administrator opts in with `launchway step-resources set-default step --recommended`, the same
operation on the API (`PUT /api/v1/step-resources/defaults/step` with `{"recommended": true}`) or
the MCP tool `set_step_resource_default`, or with values of their own. A server never changes a row
that exists. A Flight's own record holds no sizes, so an older server reads the Flights of a newer one as
before and rolling back needs nothing but rolling the servers back.

Schema 23 brings configuration in the database (see `internal/engine/configstore.go` and
`internal/settings`): four tables, `config_objects` (the current state of each object: kind, name,
unit, spec, version, who manages it, soft-delete marks), `config_changes` (the history, appended in
the transaction of every change and never rewritten, with the object before and after), `config_imports`
(one row per import, the first start's among them) and `config_revisions` (one counter that every change
raises, which is what servers watch). Every table has an `org` column, `''` for the one Group
there is, and `org` is the first column of the keys and indexes: adding Groups later is a new
value in that column, with no table rewritten. It is additive: nothing older code reads is added, no
event type is added, and no Flight carries `requires: 23`.

What a server of schema 22 does with a schema-23 database: it starts, logs that the database is newer,
and keeps using its own configuration file until it is replaced. It never reads the new tables, so the
import changes nothing it does, and the runs it picks up behave as before. The rule for a rollout is
therefore: make configuration changes through the API only after every server is replaced, because a
server that is not replaced does not see them (an environment added in the database is unknown to it,
and a deploy to it is refused, not guessed). **Access is the sharpest case.** A server older than schema 23 keeps the role bindings of its own
file, and never reads the database's. A binding that is removed or narrowed in the database (a
revoked administrator, a group taken out) therefore **still applies on every server that has not
been upgraded**, and a binding added in the database does not apply there. Upgrade every server
before changing who may do what; until then make access changes in each server's file as before.
The same holds after a roll back: servers rolled back to schema 22 use the file's bindings, so
revocations made in the database since the upgrade do not apply to them until the exported
bindings are merged into their files (step 2 below).

Servers of schema 23 notice a change within seconds
(PostgreSQL `NOTIFY`, and a poll every two seconds), apply it without a restart and, if a change cannot be
used on one server, keep what they had and log why.

The recorded hash of a server's own policies no longer includes where each policy was written (file
and line), so the same policies hash the same from the file and from the database. A server of schema
22 beside a server of schema 23 may log once that the other has different policies, because the older
server's hash still includes line numbers; the policies are the same.

The artifacts store is the one setting chosen before the database can be asked: the engine reads the
stored Organization settings as it opens, and uses the store they name instead of the file's. A change
to it applies when each server next restarts.

Rolling back from schema 23 to 22:

1. Export: `launchway config export -o config.yaml` (or `GET /api/v1/config/export`). Take the
   `objects:` list out of the text: it holds what the file has no place for (units, secret-store
   definitions, step resources, names of role bindings, objects defined at a Project), which the release
   before cannot read; the release before does not have those.
2. Merge the rest into each server's configuration file (with the Helm chart, into `config.*`;
   `config.projects`, `config.extraConfig` and the other values hold the same sections), together with
   the bootstrap settings the file already has.
3. Roll the servers back. They start with the file, as before. The new tables stay and are ignored;
   when you roll forward again, the database still holds the configuration as it was at the last
   change, and the file's copies are ignored again, so roll forward only after exporting anything
   changed in the file meanwhile and importing it (`launchway config import --apply`).

`TestConfigurationInTheDatabaseTwoServersAndRollback` runs this on PostgreSQL with real processes:
the first start's import, a change through one server seen by the other, a restart that keeps the
database's settings over the file's, and the release before running with an exported file.

Schema 24 brings flow control, built one key at a time. It is additive. `steps` gains `allowed`
(default 0), which says that a failed step was allowed to fail. Pipeline keys: `when.output` and
`on_failure` (a step that fails for good with `on_failure: continue` records `allowed` on its
`step.finished` event, and a re-run's `step.reused` of such a step has outcome `failed` and
`allowed`). A pipeline that uses any key of schema 24, including one that arrives through a template,
carries `"requires": 24` and has `runs.min_schema` 24, so older servers leave its Flights alone
(`TestOlderServerLeavesFlowControlRunsAlone`). Servers of schema 22 read the new `Step` fields as keys
they do not know, which makes the Flight not understood, so the rule holds even for a Flight created by a
build that forgot `requires`. A Flight that finished with an allowed failure reads as succeeded to an
older server, which is why the pipeline, not the event, carries the guard. Nothing needs undoing to
roll back: the column is ignored, and runs of pipelines that use the keys wait for a server of schema
24.

Retry waits and causes, and the Flight timeout, are schema 24's too. `steps` gains `not_before` (when a
queued retry may be handed to a runner; leasing skips queued steps whose time has not come) and
`fail_cause`; `runs` gains `deadline_at` (when the Flight's timeout ends it, from its events: 0 for none,
and while an approval waits), with a partial index so every server's reaper finds the Flights that are
due in SQL; and `installation_limits` holds the installation's `max_run_timeout`. The events carry
new fields older servers ignore harmlessly because the pipeline's `requires` already keeps them away:
`cause` on `step.finished`, `not_before` on `step.queued`. A server of schema 22 or older never
cancels such a Flight for its timeout, since it leaves the Flight alone. The cancel is an event, so of two
servers that find a Flight overdue exactly one appends it.

Lanes are schema 24's too. Four event types, `run.lane_waiting`, `run.lane_started`,
`run.lane_replaced` and `run.lane_skipped` (all in `eventSince`), say where a Flight stands in its lane;
`lane_holders` and `lane_waiting` are derived from them as `deploy_locks` and `deploy_queue` are from
the deploy events, and `runs` gains `lane_name`, `lane_key`, `lane_label`, `lane_state`, `lane_other` and
`lane_other_number` for lists and filters. A pipeline with `lane` carries `"requires": 24`, so older
servers leave its Flights alone and never see a waiting run as one with steps to lease. A Flight joins its lane
in the transaction that creates it, after taking the Repository's `run_counters` row, which is why servers
creating runs at once take turns; a holder that ends releases its lane in its own transaction, which
takes the same row, and starts the first waiting run. A promotion that was lost leaves a lane with
waiting runs and no live holder: every server's reaper (`recoverLanes`) starts the first of them, and a
run that arrives meanwhile does not jump the queue. On a roll back, waiting runs stay waiting until a
server of schema 24 Flights again.

Re-running from several steps is schema 24's too, and needs no pipeline key: `runs` gains `rerun_froms`
(the steps as JSON; `rerun_from` keeps the first, as before), and the `rerun` of a `run.created`
event gains `froms`. A re-run from one step is exactly as it was. A re-run from several carries
`requires` 24 on its `run.created`, which an older server does not know, so it leaves the Flight alone
instead of reading it as a re-run from the first step.

`on.pull_request.into` is schema 24's last pipeline key. A pipeline with it carries `"requires": 24`,
so older servers refuse to read it as a pipeline file (they do not know the key) and leave its Flights
alone. `runs` gains `pull_request_into`, and a Flight's trigger gains `pull_request_into`: the branch the
Repository's forge said the pull request targets when the Flight was created. Pull requests wait for the
forge, never run unfiltered: a decision with outcome `waiting` is recorded without claiming the
head, so the next poll tries again. The forge itself is not database state here: a Repository's connection
is given to the server's source manager, and a Repository without one runs no pull request of a
pipeline that filters.

Schema 25 brings build caches: the pipeline key `cache:` on a step (see the pipeline reference), and
three tables. `caches` holds the entries (Repository, scope, name, key, platform, the blob key under
`caches/`, size, who wrote it, when it was last used, how often, and a status of `uploading`, `kept`
or `ended`, with the state of a chunked upload while it is under way); a unique index over Repository,
scope, name, key and platform covers the entries that are not ended, so that an ended entry's name
can be saved again while its bytes wait to be removed. `cache_usage` counts each Repository's kept
bytes, like `artifact_usage`. `cache_policy` holds the limits, one row for the installation (Repository
`''`) and one per Repository that overrides it; with no row the values compiled in apply (10 GiB a
Repository, 2 GiB an entry, 7 idle days). It is additive: three new tables and nothing else, no new
event type, and nothing older code reads. `step.finished` may carry a `caches` field (what each cache
did: hit, fallback, miss, saved or not saved), which older servers ignore like every field they do
not know. A pipeline with a `cache:` carries `"requires": 25`, so older servers leave its Flights
alone, and runners say they can do it with the feature `cache`, so that no older runner is given
such a step. On a roll back nothing is lost: the tables are ignored, and entries wait. The objects
of ended entries are removed by the pruner of any server of schema 25; a server of an older schema
does not remove them, and they stay until a newer one runs. The startup check covers the three
tables (`schemaMarkersCache`).

Schema 35 brings build cache correctness, after 33 (pull requests) and 34 (the key tables of
encryption at rest). A database at 34 with sealed secrets and cache entries upgrades by this
migration alone (`TestSchema35UpgradesFrom34WithSealedSecretsAndCacheEntries`), and 31 reaches 35 in
one start (`TestSchema35UpgradesFrom31`). It is additive: `caches` gains `pipeline`
(whose entry it is: `pipeline:<name>`, or `shared:<name>` for a group of caches pipelines share),
`sensitive` (never read outside the scope that wrote it), `generation` (a key saved again is the next
generation; the newest is restored and the older ends), `content` (a digest of what the entry holds)
and `born_at` (when the contents were started from scratch, carried over to what a save started
from, so a chain of refreshes ends at the maximum age); `cache_policy` gains `max_age_days`. The
unique index over a key now covers the generation and the pipeline. Entries written before have
`pipeline ''` and no Flight (run) reads them: their keys changed in the same release (the key now includes
the step's image digest), so none could have been restored anyway, and they end under the idle rule.
A server of an older schema ignores the columns and, writing entries without them, writes entries a
server of schema 35 never reads. The startup check covers the columns (`schemaMarkersCacheTrust`).

Schema 37 brings queues and limits, after 36 (built-in accounts), and is additive: two tables.
`run_queue` has one row for each Flight that counts against a limit, from its creation until it ends
(held, or active); `step_waits` has one row for a queued step that waits for room, with the stable
code, the sentence and how often it tried again. A Flight held in the queue carries the schema in its
minimum, so a server of an older schema leaves it alone. The startup check covers the tables
(`schemaMarkersQueues`).

Schema 38 brings delivery, additive: `branch_writers` (a pipeline identity that may write to a protected
branch of a hosted repository, the GitOps write-back), `notifications` (the log of what was sent where,
never the address or key of a channel) and `notify_state` (how far the events were read). An older
server ignores the tables and then admits no pipeline identity, which is the safe way to fail. The
startup check covers them (`schemaMarkersDelivery`).

The numbers 34 to 38 were assigned in the order the branches were put together, before any of them
shipped: 34 encryption at rest, 35 build cache correctness, 36 built-in accounts, 37 queues, 38 delivery.
`TestUpgradeFromSchema33ToTheFinalSchemaKeepsEverything` upgrades a database of schema 33 (what was
launched (deployed) before) to 38 in one start, with a pull request and its review, a webhook secret, an SSH host key,
cache entries and a roll back (rollback), on SQLite and PostgreSQL, and checks that a build of schema 33 still starts
against the result. Schema 28 is the one remaining empty number: it was recorded by databases that already
exist, so it stays.

Schema 26 brings forges (`internal/forge`), additive: four new tables and nothing else.
`forge_connections` and `forge_repositories` hold a connection (a link to a Git host; the kind `plain`
is today's watcher of a Git address) and its repositories, and every watched Repository becomes a
repository on the connection `plain-git` when the server starts. `forge_events` keeps what each
connection heard and decided, with a retention limit, and `forge_deliveries` remembers webhook
deliveries per connection so a replay is ignored. A credential is stored as a reference (an environment
variable name or a file path), never as a value. Older servers ignore the tables, and nothing about how
a Repository is watched depends on them: if the rows cannot be written the watcher says so once and goes
on. The migration lives in its own file because `db.go` is over the size limit.

Schema 46 brings the built-in artifacts (`internal/registry`), additive: ten new tables and nothing else.
`registry_repositories` (a repository and its Repository and Group), `registry_blobs` (one row per
Group and digest: content is shared inside a Group and never across two) with
`registry_repo_blobs` (which repository may see which blob), `registry_manifests`,
`registry_manifest_refs` and `registry_tags`, `registry_uploads` and `registry_upload_chunks` (uploads
in progress, so any server of a group may take the next chunk), `registry_policies` (quota, retention and
immutable tags per level) and `registry_gc_state` (the lease of the one server that collects). The bytes
are objects in the blob store under `registry/`. Numbers 37 to 45 are empty stand-ins held for branches
that have not merged (`schema37.go`); each is replaced by its real migration when it merges, and the
range in `schemaStandInFirst` and `schemaStandInLast` shrinks. A server of an older schema ignores the
tables; the blobs they name stay in the blob store until a newer server collects them. The startup
check covers the tables (`schemaMarkersRegistry`).

Schema 50 brings work tracking (`internal/work`, `internal/engine/schema50.go`), additive: only new tables, all
beginning `work_`: scopes and their settings and counters, items, labels, assignees, watchers, criteria, links, code links,
comments and their edits, attachments, events (the history), milestones, sprints and what each committed to, saved
views, the inbox, agents, claims, the agent log and usage, agent changes and reviews, review samples and the autonomy
pause state. Money and time are whole numbers (estimates in thousandths, times in milliseconds). An older
server ignores the tables. The startup check covers them (`schema_markers_work.go`).

## Writing a migration

1. Append a new entry to `migrations`; never edit one that has shipped. Write in the comment what
   it is for and why its class is what it is.
2. Prefer additive. Give new columns a default. Add tables rather than changing old ones.
3. If the code that uses the new tables or columns may be built limited to an older schema (see
   *Testing* below), check `e.knows(N)` before using them, as the code for schema 8 does
   (`schemaReruns`).
4. If it adds a table or column, add its schema number and those names to `schemaMarkers` in
   `internal/engine/schema_markers.go`. The migration-order tests and the startup check both use
   this list; never leave an empty placeholder for a schema number the database can record. A
   migration that removes or renames a marked object sets `retired` on its marker to that
   migration's number.
5. New event types: add them to `eventSince` with the new schema's number.
6. Run the migration lint (`go test ./internal/engine/ -run 'Lint|Registry'`). It refuses an additive migration that
   drops or renames, an index or a rewrite on a table that can be large (use an online step), a constraint added in one step to one,
   raw SQL that differs between the databases and a table with no growth class. See
   [Growth classes and the migration lint](/development/growth-classes) for each rule and what to do instead.
7. Run the compatibility tests (`go test ./internal/engine/ -run 'Older|Minimum|Concurrent|LeftAlone'`),
   on SQLite and on PostgreSQL.

### Changing something in a way older code cannot follow: expand, then contract

Renaming a column, changing what a value means, making a column required or dropping one cannot
be additive in one step. Spread it over two releases:

1. **Expand (release N, additive).** Add the new column or table next to the old one. Write both;
   read the new one, falling back to the old. Old servers keep reading and writing the old one,
   so for rows they write the new one may be stale: the new code must cope with that (backfill
   on read, or recompute from the event log).
2. Ship N and let it run. A roll back from N to N-1 is safe.
3. **Contract (release N+1, breaking).** Backfill what is left, then drop the old column or add the
   constraint. Declare the migration `breaking`: `schema_min` becomes N+1, and servers older than
   N+1 refuse to start, saying which version they need. Rolling back from N+1 is then only
   possible together with a database backup taken before it. Say so in the release notes.

A breaking migration also means an upgrade cannot run old and new servers side by side: stop the
old servers first (with the Helm chart, scale the server Deployment to zero, then upgrade), or the
old ones stop being ready as soon as the new one migrates.

### Online migrations: changing a big table without a lock

A migration runs in one transaction, before the server serves. That is right for a new table or a small change, and wrong for an
index, a key or a column fill on a table with millions of rows: the transaction would hold a lock for as long as the work takes.
Such a change is an **online** migration. There are three kinds, and the ledger records which (`schema_migrations.kind`):

| Kind | What runs | Where |
|---|---|---|
| `startup` | The migration's statements, in its one transaction. Every migration so far. | Before servers serve. |
| `online` | The migration's own statements (often none), as a startup migration, and then **steps**, one after another, outside the transaction. | The steps run while servers serve. |
| `contract` | An online migration that removes what older builds need (the old key, a column they read). | Its steps wait until the migrations it `needs` are complete, an operator has released it, and no server older than it is running. It raises the minimum code schema when it begins (before its first step, once released, its needs are met and no older server is seen), so a build older than it cannot start in the middle of it; it is recorded as breaking. |

A step is idempotent and resumable: it looks at the catalog first and does only what is left, so running it again after a crash
is how it finishes. The steps are made by constructors, not written as SQL by hand (`internal/engine/online_steps.go`), each over a
helper in `internal/store/online`:

- `indexStep` builds an index with `CREATE INDEX CONCURRENTLY`. A build that was interrupted leaves an INVALID index; the step finds it, drops it and builds again.
- `swapKeyStep` builds a unique index on the new columns, then in one short transaction drops the old primary key and attaches the new one `USING INDEX`. It asks for the lock with a timeout of 150 ms and tries again after a growing, jittered pause for up to two minutes (see *The lock queue* below). It handles a key whose columns change order and a table with other unique indexes, makes the key's columns `NOT NULL` the safe way first, and refuses, changing nothing, while a foreign key depends on the key.
- `addConstraintStep` adds a check or foreign key `NOT VALID`; `validateStep` validates it with writes going on.
- `notNullStep` adds `CHECK (c IS NOT NULL) NOT VALID`, validates it, sets `NOT NULL` (which then does not scan) and drops the check.
- `backfillStep` walks the table by its key, and then again from the start until a whole pass finds nothing left to change (servers that do not write the column keep inserting rows behind the cursor), in batches of at most 10,000 rows (default 1,000, made smaller when a batch takes longer than 200 ms), each its own short transaction with a lock timeout of 200 ms and a pause between batches. It runs as the server's own role; every other step runs as the role that owns the tables.

**To add an index to a large table**, make the migration an online one: write an `onlineMigration` in a file of its own with an
empty transaction part and one `indexStep`, and add one line to `onlineList` in `internal/engine/online_list.go` (the list that
`migrations_list.go` merges with the startup one; numbers must stay in a row). Give the step's `SQLite` text, the simple form the
migration takes on SQLite (usually the same statement without `CONCURRENTLY`; empty for what SQLite does not need). The lint
accepts the concurrent build in a step and refuses it anywhere else.

```go
{97, onlineMigration{kind: kindOnline, compat: additive, steps: []onlineStep{
    indexStep("events-at", online.IndexSpec{Table: "events", Name: "events_at", Columns: []string{"at"}},
        `CREATE INDEX events_at ON events(at)`),
}}},
```

**Progress is a row of `migration_jobs`** for each step, written when the migration's transaction commits: which migration and
step, who runs it, its state (`waiting`, `running`, `done`, `failed`), a cursor and a row count for a backfill, the server that
holds it, and the last error. A server that has open jobs runs them in the background after it starts; the rest of the server does not wait. Exactly one
server runs a step at a time: it takes the row's lease (30 seconds, extended by a heartbeat) and a **fence** number that grows each time the step changes hands, and every
write it makes to the row names the fence. A server that was too slow cannot overwrite the one that took over: its heartbeat, its batch
checkpoint (written inside the batch's own transaction, so the cursor and the rows commit together or not at all) and its finish
are refused, and its step stops. Another server takes a step over when the holder's lease runs out, from the cursor of the last
committed batch. A failed step is tried again after a minute and says why in `last_error`. Finished rows are kept; the table has
one row per online step of the build's migrations, which the source fixes.

**The clock and the lock.** Every time in the jobs table (the lease, the heartbeat, when a step failed) is the database's clock, computed
in the statement, so servers whose own clocks differ agree on whose lease has run out. The lease says who should run a step; a session advisory lock
(`store.LockClassOnline`, keyed by migration and step) held for as long as the step runs says who is running it, so a server that took the lease
while another still ran the step does not start the same DDL beside it. An index that is invalid is never dropped while another session is building it
(`pg_stat_progress_create_index`): it is waited for.

**The lock queue.** `ALTER TABLE` needs ACCESS EXCLUSIVE, and every new reader and writer of the table queues behind a request for it until it is
granted or gives up. A transaction that holds even a read lock (a dump does) therefore stalls the table for the whole lock timeout of each try: measured
at 2.0 s per try with a timeout of 2 s, and up to 40 s over 20 tries. So a try asks for 150 ms, no session waits behind a try for longer than that, and the
step tries again after a pause of 50 ms growing to a second, with jitter, for a budget of two minutes. When the budget is spent the step fails with
a message that says a long transaction held the lock; it is then retried with a back-off and parked (below). Even so, while the lock is held the table
sees one 150 ms stall every pause: a dump over a large table should not overlap a key swap, and the runner cannot know it is there.

**Failures.** A step that fails waits 30 s, then 60 s, doubling to an hour, and is **parked** after six failures in a row (`attempts` in its row):
the state is `attention` and it is not tried again until a person says so with `launchway doctor migrations --retry N/step --reason "..."`, which
is recorded in `migration_actions` and written to the audit log by a running server within about ten seconds (and at the first tick of a server that starts later). The runner supervises itself: a failed read or a panic in
a pass is logged and the pass begins again after a pause that grows to a minute; it says in the roster (`cell_servers`, a row of its own) that it
is alive, and readiness says `attention` when steps have been open for three minutes with no runner heard from, or for a day whatever else is true.

**Releasing a contract.** A contract migration never runs its destructive step until an operator releases it:
`launchway doctor migrations --release N --reason "..."` (audited; it prints that there is no rollback past this point and which builds can no
longer run). Until then its first step says `waiting for release` and readiness says `attention`. After the release it still waits for the
migrations it needs and for servers that do not know its schema to stop. Those are found in the roster (`cell_servers`: every server writes its
build and the schema it knows every ten seconds, whatever role it connects as) and, for builds before the roster, in the connections of the
database role that do not name themselves or name an older schema. **The servers are looked at, the minimum code schema is raised, and they are looked at again, all before the first step**: while an older server runs the minimum is not raised (that would make it unready before the contract can proceed); once none is seen it is raised, and the second look closes the gap in which one could start. From then on a build older
than the contract cannot start in the middle of it. The roster has the shape of the cell's server roster, so that it can be adopted.

**Steps run in order of migration.** A newer migration's steps wait for an older migration's to be done; a contract that has not started waits for its
conditions and does not hold the later ones back. A step that checks what servers write (`validateStep`) waits, as a contract does, until no server
older than the migration is running.

**Before a key swap: the `ON CONFLICT` guard.** After a primary key changes to `(base_id, id)`, a statement that says `ON CONFLICT (id)` fails at run
time. `TestEveryOnConflictTargetIsAUniqueKeyOfTheExpectedCatalog` (`internal/archtest/on_conflict_test.go`) reads every `ON CONFLICT (columns)` of the
product SQL and checks that its table has a unique key on exactly those columns in the expected catalog of each database. The migration that swaps a key
changes `catalog_expected_*.txt` and the statements in the same commit; the test fails if only one is changed.
It has no allow-list: it passes with no finding today, and a table that has no unique key in the listing at all, or a listing the parser reads nothing from, fails it too. Run it before any swap.

**Connections.** A step's session advisory lock and a concurrent index build need a session: a direct connection to PostgreSQL, or a connection pool in
session mode. A connection pool in transaction mode (PgBouncer's default) sends each statement to any backend, so the lock means nothing and a build can be
cut: the step checks on every heartbeat that its lock is held by the very connection that took it, and when it is not (the connection dropped, or a
connection pool sits in between) it stops and fails with that reason. Point the server at the database directly, or at a session-mode connection pool, before it
runs an online migration. Runners are named in the jobs table and the roster by the server's own id (the id its log prints when the runner
starts), not by a host name, so a job row can be traced to a server through its log and no host name is stored in the database.

**What the server says while a step is to run.** `schema.database` is the number of the newest migration whose transaction has
committed. `schema.online` (in `/readyz` and `/api/v1/info`) is `running` while steps are to run, `attention` when one failed or waits for a
server that can run it, `complete` when every step is done, and absent when no online migration has been applied. It is a state and nothing more;
which step and why are for `launchway doctor migrations`, which lists each open job with its rows, its holder and its error, and
exits 1 on `attention`. The catalog comparison at start is skipped while steps are to run (the index or key is not there yet on
purpose) and made once they are done. Code that needs what a step does asks `Engine.OnlineDone(ctx, migration)` and takes the old path while it is false.

**Compatibility.** A build older than an online migration keeps running against a half-done one: nothing in an online step raises
the minimum, and the jobs table is ignored by it. A newer build does not skip an unfinished step: it runs the steps that are left,
older migration first, before its own. Only a contract migration raises `schema_min`, and it does so when it begins (once released, its needs are met and no older server is seen), before its first step, and looks for older servers again afterwards; it is
recorded `breaking`, so a build older than it is then refused as for any breaking migration, and the way back is the backup taken
before it. It must name the online migrations it `needs`.

**SQLite.** SQLite has no concurrent builds and its tables are small. A migration declares each step's SQLite form; on SQLite the
migration's transaction runs those statements, the jobs are recorded `done`, and a contract migration raises the minimum at once. The
catalog expectation of each database is checked in as before, and `TestCatalogOfASteppedDatabaseWithOnlineStepsEqualsAFreshOne` steps a migration with online steps through each database.

**Roles.** The steps that change tables need the role that owns them; the batches need only the server's own. A server that is not
the owner refuses an online migration at start, before it applies anything, naming the tables and the role (the transaction part is
not applied and nothing is left half done). Once the migration is applied, a server that is not the owner serves, runs the batches, and leaves an owner
step waiting with its reason in the job row (readiness says `attention`) until a server that connects as the owner runs it. A
separate migrate command is planned; until it exists, start one server with the owner's database address, or call `engine.MigrateAll`
as the owner, which brings the schema up and runs every step to the end.

**The checksum** of an online or contract migration is the hash of its transaction part, its kind, what it needs, and each step in order with its
name, who runs it, its version and its statements on the database in use, so a shipped step cannot be edited, as a shipped statement cannot. A step whose work is Go
(a backfill) declares its statement text and a version string, and both are hashed. A startup migration is hashed as it always was.

**Testing** an online migration: `withOnline` in `internal/engine/online_test.go` registers throwaway migrations for a test; the
tests there kill a runner at every point (after the lease, in the middle of a backfill, after a step ran and before it was
recorded), take a step over when the lease runs out, and refuse a write by a server that lost the lease.

## Testing

`compat_test.go` builds a database at the current schema N with the current code, then opens it
with the same code limited to schema N-1 (`Options.schema` in tests; `-ldflags "-X
github.com/jk-magic-creations/launchway/internal/engine.schemaLimit=N-1"` for a real binary). The
limited build knows only migrations 1..N-1 and their event types. The test checks that it starts,
logs once that the database is newer, runs a Flight end to end, and leaves alone a run with events
of schema N while a server of schema N finishes it. If the newest migration is breaking, the
test is skipped and `TestBuildBelowTheMinimumRefuses` checks the refusal instead.

`deploy/test/README.md` has the same check on a real cluster: install a build limited to N-1,
upgrade to N, roll the Deployment back half-way, and watch the old pods start and serve.

## New settings and the Helm chart

The same rule that holds for the database holds for the configuration file. During an upgrade,
and after an aborted one, pods of the old and the new version read the same ConfigMap, and a
server or runner refuses a setting it does not know. So:

- A new setting is optional in the program, with its default built in.
- The chart leaves it unset in `values.yaml` (a comment says what the built-in default is) and
  writes it into the configuration only when the operator sets it. With the chart's default
  values, the configuration must be readable by the release before.
- An operator who sets a new setting should do so only once every server and runner is upgraded,
  and take it out again before rolling back, as with new pipeline keys.

The MCP endpoint (`mcp:`) follows this rule: it adds no table, column or event, and the chart
writes `config.mcp.*` only when set, so a release before it reads the default configuration and
simply has no `/mcp`.

From schema 23 the rule is stricter: the chart writes only the bootstrap keys by default (`listen`,
`data` and the runner switch; `TestChartDefaultWritesBootstrapKeysOnly`), and what the values set for
settings that live in the database is imported once and then ignored.

This was learned the hard way: a chart that wrote `tests:` by default left the previous version
unable to start when a rollout was aborted.

Schema 27 brings the second set of pipeline parity features. It is additive: `steps` gains
`own_workspace`, `runner_pool` and `runner_labels` (a step that chooses its own runner). A
pipeline that fetches from a loop (`fetch: [{ from: <loop>, ... }]`, with or without `member`), or
uses any other key of schema 27, carries `"requires": 27` and `runs.min_schema` 27, so a server of
schema 26 or older leaves the Flight alone (`TestOlderServerLeavesFetchFromLoopRunsAlone`): it would
look for a step named after the loop. It follows the real schemas 25 (caches) and 26 (forges), and
its file, `schema27.go`, is named so that its migration is appended after theirs. The startup check
covers the new columns (`schemaMarkersParity2`).

## Numbers held for other branches, and walling a table

Migrations 40 to 52 are all real: the artifacts (40), Switches (41), the event log (42), review depth (43), the
Test report (44), policies (45), releases (46), the software graph (47), configuration as code (48), fleets (49),
work tracking (50), organizing (51) and the wall between Organizations (52). The numbers were held by empty stand-ins while
the branches waited to merge; none remains in the source (but see the next section: databases that recorded them are repaired). Migration 53 brought inspect requests and 54 what each step attempt used. The next branch takes 55. Schema 91 is how a credential was made (`schema_x_credential_source.go`; the file lists what to renumber, and its line in `migrations_list.go`, if another migration lands first). Schema 92 is the commit each step is known good at, kept per Organization (`schema_x_path_bases.go`, same renumbering rule). Schema 93 puts work items, comments and links behind the wall between Organizations (`schema_x_work_wall.go`, same renumbering rule). Schema 94 is the migration ledger and the schema state (`schema_x_ledger.go`, same renumbering rule). A database that has recorded a number can never
receive a held number later, because a migration is never slipped in behind a recorded version.

A new table also needs a line in the artifacts (registry) of tables and an owner: see
[every table has an owner](the-wall.md). Changing a key from "the name alone" to "base_id first"
is the one change that cannot be additive; the wall does it as a separate, deliberate step when
several Organizations are turned on, not in a migration.

## Never land a stand-in; reserve numbers in this document

An empty migration that holds a number for a branch that has not merged is a trap. A database
started by any image that contains it records the number as applied. When the real migration later
takes the number, a database that recorded the empty one never runs it, because a migration is never
slipped in behind a recorded version. That is what happened with 28 and 57: the build launched as
candidate 5 (commit 8de9d372, schema 62) recorded both empty, in sandbox, dev and production, and the
newer build refused to start with "schema 57 (connection to an outside Git host): missing tables
outside_flights, outside_comments ...".

The rules:

- Never put an empty migration, or one that only has comments, on a branch that builds images, and
  never on main. `TestEachSchemaFrom17HoldsItsRealMigration` fails for any empty number except those
  in `reservedEmptyMigrations` (`schema28.go`), which is only 28, because every release recorded it.
- Reserve a number by writing it in this document (a line naming the branch and the number), not in
  code. Take the next free number only when the branch merges, and renumber if another branch
  merged first. A branch that needs the numbers after a reserved one waits for the merge or is
  renumbered; it does not hold the gap with an empty migration.
- Every migration that creates a table or column lists it in a schema marker (`schemaMarkers`), so
  the startup check can tell when it was skipped.

How a database that already recorded a stand-in is repaired (`schema_repair.go`, `internal/store/repair.go`):
inside the migration step, under the same lock the migrations take (the advisory lock on PostgreSQL), the
server first looks at each schema from 28 up whose marked tables or columns are missing from a database
that records it, and repairs it **before** applying the migrations still to come (so a later migration that
alters a table the stand-in left out does not fail first). It looks again after the migrations, and then the
schema check runs. To repair a schema it applies that migration's own statements again, safely: CREATE
TABLE and CREATE INDEX get IF NOT EXISTS, ADD COLUMN runs only when the column is missing (checked in the
catalog, since SQLite has no ADD COLUMN IF NOT EXISTS), DROP INDEX becomes DROP INDEX IF EXISTS (an index
holds no data, and a leftover one can block the new index), DROP of a table or column is skipped, and
statements that write rows (backfills) run only when none of the migration's marked tables and columns
existed, so rows already there are never written twice. Objects that a later migration retired are not
made again. Nothing is dropped or rewritten. It is one transaction; on PostgreSQL it waits at most ten
seconds for a table lock and then says so (stop the other servers and start again). Each repair is logged
("repaired a migration that an earlier build recorded without running it", with what it created), and the
schemas repaired are merged into `meta` under `standin_repaired`; nothing is logged or written when there
was nothing to create. If it cannot repair a schema, the log says "could not repair", and the schema check
names what is missing and says how the repair works. Every migration from 29 up has a marker
(`TestEveryMigrationFrom29HasAMarker`), because the marker is how a skipped migration is found. The tests
are in `schema_repair_test.go`.

What the repair does not do: it works from the markers, so a partly present migration is only completed
where a marker lists the missing object. It does not repair a missing column of a table that exists unless
the column is in a marker (every column a migration adds is), a column of the wrong type, a changed
default or constraint, a missing index (an index is made again only while its migration is repaired, that
is, when a marked table or column is missing), or rows that a backfill should have written to a migration
that was only partly present. To repair such a thing by hand, take a backup, read the migration's SQL in
`internal/engine/schemaNN.go`, and run only the statements for the missing objects against the database
(`ALTER TABLE ... ADD COLUMN ...`, `CREATE INDEX IF NOT EXISTS ...`); never change `meta.schema_version` to hide
a mismatch.
