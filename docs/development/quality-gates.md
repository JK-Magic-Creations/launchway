# Quality gates

Launchway's engineering standard says that code follows best practice, is well tested, and is
easy to add to, change and modify. These gates make that a rule the build enforces. Each one
fails the build; none of them is advice.

Most gates use a **baseline**: what was already wrong when the gate was introduced is recorded and
tolerated, so the gate can be strict from day one. Only something *new* fails. A baseline may only
shrink. It never grows to make a change pass.

Run all the fast gates with one command:

```sh
make check        # formatting, vet, lint, architecture, originality, size ratchet, web lint, type check, web tests
make check-all    # the above, plus the bundle budget and the Go tests with the coverage floors
```

## The gates

| Gate | Command | Fails when | Baseline file |
|---|---|---|---|
| Format | `make fmt-check` | `gofmt` would change a file | none |
| Vet | `make vet` | `go vet` reports anything | none |
| Go lint | `make lint` | a finding appears that is not in the baseline | `quality/lint-baseline.json` |
| Architecture | `make arch` | a package imports one it may not | table in `internal/archtest/arch_test.go` |
| Originality | `make originality` | a comparison or an unlisted product name appears in code or docs | deny-list and allow-list in `internal/archtest/originality_test.go` |
| Vocabulary | `make vocabulary` | a forbidden word (British spelling, `org`, `tenant`, `audit log`, a hard-coded product word) returns in what people read | rules in `docs/vocabulary.json`, allow-list `quality/vocabulary-allow.json`, baseline `quality/vocabulary-baseline.json` |
| Size | `make ratchet` | a file over 1,000 lines or a function over 150 lines is new or grew | `quality/size-baseline.json` |
| Coverage | `make coverage-check` | a package's coverage is below its floor | `quality/coverage-floor.json` |
| Web lint | `make web-lint` | `eslint` or `tsc` reports something new | `web/eslint-suppressions.json` |
| Web tests | `make web-test` | a `vitest` test fails | none |
| Bundle size | `make web-size` | the JavaScript or CSS of the first load, or of the whole build, is larger than the budget | `web/bundle-budget.json` |

### Go lint

`.golangci.yml` turns on `errcheck`, `govet`, `staticcheck`, `ineffassign`, `unused`, `gosec`,
`bodyclose`, `contextcheck`, `noctx`, `sqlclosecheck`, `rowserrcheck`, `revive`, `gocyclo`
(over 30), `funlen` (over 150 lines or 100 statements), `dupl` and `misspell`. Tests have a relaxed
set: length, duplication and cleanup errors are allowed there.

`golangci-lint` is pinned (see `GOLANGCI_LINT_VERSION` in the Makefile) and installed into the
repository's own `.tools/bin` directory by `make tools`, never into your `GOPATH`.

The baseline holds 507 findings today, counted by file, linter and message, not by line number, so
editing a file does not disturb it. When you fix findings, run `make lint-baseline-update`: it
rewrites the file and refuses if anything would be added. The findings the baseline allows are the
work list for the refactoring steps: `contextcheck` and `noctx` (database calls without a context),
`sqlclosecheck` and `rowserrcheck`, and `gocyclo` and `funlen` (long functions).

Never silence a finding with `//nolint` unless the reason is written after it, for example
`//nolint:gosec // the path comes from the server's own configuration`.

### Architecture test

`internal/archtest` reads the imports of every non-test file under `internal/` and `cmd/` and
compares them with a table of allowed imports. Today's graph is the table. It fails when:

- a package or an import edge is not in the table (a new dependency has to be a visible, reviewed
  change to the table, with the reason in the pull request);
- an edge in the table no longer exists (so the table only shrinks);
- an edge breaks one of the rules below, even if it is in the table, unless it is a known exception.

The rules are the ones the code health audit calls harmful:

- leaf packages (`redact`, `ids`, `resources`, `hub`, `policy`, `auth`, `verify`, `testreport`,
  `blobstore`, `coverage`, `runnerauth`, `accept`) import nothing internal;
- runner-side packages (`runner`, `executor`, `imagebuild`, `verify`, `deploy`, `secrets`,
  `redact`, `resources`) must not import `internal/engine`;
- `engine` must not import `api`, `runner`, `source`, `config` or `cmd`;
- `api` must not import `config`, `runner` or `cmd`;
- only `cmd` imports `config`, and nothing imports `cmd`;
- production code must not import the test support packages.

Known exceptions, each with a TODO, are `runner` to `engine` and `deploy/argocd` to `engine`. Both
go away when the wire types move to a new `internal/wire` package. When the edge is gone, the test
fails until the exception is deleted, so it cannot come back unnoticed.

To add an edge on purpose, add it to `allowedImports` in the same pull request and explain why. A
pull request that adds an edge a rule forbids needs a design decision first.

### Tests never prompt

A test must never ask a person for a username, a password or a passphrase. Git falls back to
`SSH_ASKPASS` when a server answers 401, and ssh does the same for passwords and key passphrases;
on a desktop session that is a graphical dialog in the middle of someone's work. Every package whose
tests can start a Git or ssh client, directly or through code that does, therefore starts with
`func TestMain(m *testing.M) { cleanup := testlib.NoPrompt(); code := m.Run(); cleanup(); os.Exit(code) }`. `NoPrompt` removes
`SSH_ASKPASS`, `DISPLAY`, `WAYLAND_DISPLAY` and `SSH_AUTH_SOCK`, sets `SSH_ASKPASS_REQUIRE=never`,
`GIT_ASKPASS=/bin/false`, `GIT_TERMINAL_PROMPT=0` and `GIT_SSH_COMMAND="ssh -oBatchMode=yes"`, and
hides the user's and the system's Git configuration, and gives `safe.directory=*` back through the environment
(`GIT_CONFIG_COUNT`): a Runner step's workspace belongs to another user and is safe only through the
step home's own `.gitconfig`, which would otherwise be hidden too. The scripts that hide it do the same.
The replacement configuration lives in a private (mode 0700) directory made per test process, removed by `cleanup`
(a killed process leaves a few bytes, swept by the next run once that process is gone). `internal/testlib` proves it with a checkout Git thinks is owned by someone else. A test that needs an agent or its own ssh
command sets it on the command it starts, and uses `testlib.GitEnv(t)` for a command's own
environment. `internal/archtest` fails for any package that can start such a client and does not
call it first in `TestMain` (it reads the source, so a new package is caught without a list), and for
a script that runs Git or ssh against a server without setting `GIT_ASKPASS` and unsetting
`SSH_ASKPASS`; `internal/testlib` proves with a real `git` and `ssh` that nothing is asked.

### Size ratchet

Files over 1,000 lines and functions over 150 lines make code hard to review and to test. The
test (`TestSizeRatchet`) lists today's offenders in `quality/size-baseline.json`: 15 files (13 Go,
2 in the web UI) and 17 functions. It fails when a listed item grows, or a new one appears. It
looks at Go outside tests, and at `.ts` and `.tsx` files in `web/src`.

When you split or shorten one, run `make ratchet-update`. It lowers the baseline and refuses to
record growth. Prefer a new file or package to growing a large one.

### Coverage floors

`make coverage` runs every Go test (without the race detector) and writes the per-package result to
`bin/coverage.txt`. `quality/coverage-floor.json` holds each package's coverage rounded down to
0.1. `make coverage-check` fails when a package is below its floor, or when a new package, which
has no floor yet, starts below 70%.

Floors only move up. After adding tests, run `make coverage-update`: it raises floors, adds new
packages, and never lowers one. Commit the file with your change. The security-relevant packages
`auth`, `runner`, `executor` and `imagebuild` have low floors today; raising them is planned work.

### Web gates

In `web/`:

- `npm run lint` runs `eslint` with `typescript-eslint`, `react-hooks` and `jsx-a11y`. Findings
  that existed are recorded by ESLint's own bulk suppressions in `eslint-suppressions.json`. After
  fixing some, run `npm run lint:prune` to drop them from the file. Do not run `npm run
  lint:baseline` to make a new finding pass.
- `npm test` runs `vitest` with Testing Library in `jsdom`. `src/format.test.ts`,
  `src/router.test.tsx` and `src/components/ui.test.tsx` are the pattern: test what a person sees
  and does (roles, names, text), not how the component is built. A test file sits next to its
  source file and is called `<name>.test.ts` or `<name>.test.tsx`.
- `npm run size` builds the UI and fails when the JavaScript or CSS of the first load
  (`initial_*`: what index.html names and the chunks it imports statically) or of the whole build
  (`total_*`, a generous cap) is larger than `bundle-budget.json`. Shrink the first load with
  `React.lazy` per route; when it gets smaller, run `npm run size:update` (it never raises the
  budget).

## The oldest supported git

Git hosting runs the real `git` binary, and git changes between releases in ways a test on one
version never sees: git 2.47 reports an extra `HEAD` line to the `reference-transaction` hook for a
push to the checked-out branch, and a hosting server built on git 2.56 passed every test while
Launchway's own pipeline, in an image with git 2.47, failed 72. So the hosting tests also run
against the oldest git Launchway supports (the minimum in `internal/forge/hosting/gitcheck.go`,
stated in [Hosted repository storage](forge-storage.md#git-version)):

```sh
make test-git-compat   # internal/forge/storage and internal/forge/storagespike on the minimum git
```

The target compiles the two packages in the Go image the pipeline uses, then runs them in an image
that has only the minimum git, built from the release tarball by `scripts/git-compat/Dockerfile`
(its checksum is pinned; the first Flight (run) builds the image, a few minutes). It uses Podman or Docker
(`CONTAINER=docker` to choose), and when neither is installed it says so and skips. It is not part
of `make check` because of the time and the container; run it when you change anything in
`internal/forge/storage`, and add it to a pipeline step on a runner that has a container tool.
When you raise the minimum, change `MinGit`, `GIT_VERSION` and `GIT_SHA256` together.

## Before you push

`make check` is fast, but it is not what the pipeline runs. Three pushes in a row once failed only in
the pipeline, each for an environment reason: an older git in the build image, a generated file that
was stale because only part of the suite had been run, and a step user with no account entry.
`make test-like-ci` closes that gap:

```sh
make test-like-ci   # the pipeline's own test step, in its image, as the pipeline runs it
make prepush        # make check, the secret scan of this commit's history, make docs, make test-like-ci
```

The secret scan (`make secrets-head`, the hosted Security workflow's scan limited to the commits you
are about to publish) is part of `prepush` because it looks at history: a test canary or a long table
line that trips a scanner rule is in every later scan once it is committed. It needs Podman or Docker
and the scanner image; without them it prints `SKIPPED` and the hosted workflow is the only check. A
fake value in a test should start with `CANARY-` (the scanner config allows that shape); a finding
that is a false positive in an already-published commit is added to the baseline only by a reviewer
(`BASELINE_INIT=1 scripts/security/gitleaks.sh --update`), or covered by a path or pattern in
`quality/gitleaks.toml` with its reason in a comment.

`test-like-ci` reads the image and the `run:` block of the `test` step from `.launchway/pipeline.yaml`,
so the two cannot drift, and runs them in a container (Podman or Docker; `CONTAINER=docker` to choose)
that differs from a normal local run in exactly the ways that bit us:

- the user is `1000:1000` with no entry in `/etc/passwd` (`podman --passwd=false`), and `HOME` is a
  temporary directory; then the user is given an account entry exactly as the runner's step pods give
  one (`internal/executor/user_entry.sh`, the same script, in the same image), so the ssh tests run as
  they do in the pipeline once the runner has that fix (`TEST_LIKE_CI_USER_ENTRY=0` leaves it out, to see
  what a step without it sees);
- the tree is `git archive HEAD`, a copy of what is committed, so a file that is uncommitted, or
  generated and never committed, is missing exactly as it is in the pipeline (the copy is a throwaway
  and writable, because the step writes `reports/`; your working tree is never touched);
- the module cache is mounted read-only, the root filesystem is read-only, all capabilities are
  dropped, and memory is capped at 8 GB (`TEST_LIKE_CI_MEMORY` to change it);
- the failure summary the pipeline prints (`scripts/ci/go-test-summary.sh`) is part of the step, so a
  failure reads the same here as there.

The exit status is the step's. When neither Podman nor Docker is installed it says so and skips. It
takes several minutes and several gigabytes of memory, so run it once, after `make check` passes and
your work is committed, and not in a loop.

## Timing tests and the race detector

Some tests assert a wall-clock limit: a scale test that must answer within 300 ms with 200,000
Flights in the database, a speed test of a list of 50,000 work items, a "stops within ten seconds"
test. The race detector makes code 5 to 20 times slower (more for work that touches a lot of
memory), and the hosted CI machines are slower again, so a limit written for a normal build cannot
hold there. The rules:

- A limit is asserted exactly as written in a normal build (no `-race`). Nothing is relaxed there.
- Under `-race`, a "must finish within" limit is multiplied by `testlib.RaceFactor` (10) through
  `testlib.Slow(limit)` (package `internal/testlib`). A limit on the *least* a thing must take, such
  as a wait that has to happen, is never scaled.
- A scale or speed test whose slowdown differs a lot from query to query (the hosted measurements were
  2 to 3 times for the work-item queries and 24 to 36 times for the Flight queries) does not assert its
  limits under `-race` at all: it still seeds its data, runs every call, checks every result and logs
  the times, and tests `testlib.SkipTimingUnderRace()` before it fails on time. In a normal build
  `TestAttentionAndSearchAtScale` stretches its 300 ms limits, by at most 8 times, on a machine that is
  measurably slower than the reference one (`testlib.Scaled` and `testlib.MachineFactor`, which time a
  fixed piece of CPU work on two goroutines); on a machine as fast as the reference the limit is exactly
  300 ms, and the test logs the factor it used. These are
  `TestAttentionAndSearchAtScale` (`internal/engine`) and `TestFiftyThousandItems` (`internal/work`).
- A test that is a long end-to-end run skips itself with `testing.Short()`, and the hosted race jobs
  run with `-short`. Those tests run in the full non-race run.

Skipped under `-short` (so not in the race jobs, but in the full run): `TestServicePlanDeliversEndToEnd`,
`TestStarterGoLibraryRunsGreen`, `TestStarterNodeLibraryRunsGreen`, `TestStarterPythonLibraryRunsGreen`,
`TestStarterGoServiceRunsGreenWithoutImage`, `TestStarterNodeAppRunsGreenWithoutImage`,
`TestStarterPythonServiceRunsGreenWithoutImage`, `TestStepRidesThroughAnOutage`,
`TestOutageLongerThanTheOldRetryWindow` (all `internal/api`), `TestKillTheServerAtEveryStepOfAPush` and
`TestPushToAServerThatNeverAnswersFailsWithinABound` (`internal/forge/storage`), plus the ones that
already did: `TestAttentionAndSearchAtScale`, `TestFiftyThousandItems`, the three end-to-end tests in
`cmd/launchway`, the live-latency test and the work-script test in `internal/api`.

### Databases in tests

A new SQLite database takes about 15 seconds to migrate under the race detector, where SQLite runs as Go
code, and the engine, API and several other suites open one per test. A test binary that opens them calls
`enginetest.Use()` (`internal/testdb/enginetest`) from its `TestMain`, or `testdb.UseTemplate` with
`engine.Migrate` where it is the engine's own: one database is migrated per binary and copied for every
`testdb.New`. A test of the migrations themselves, which needs a database with nothing in it, takes
`testdb.Empty`. On PostgreSQL (`LAUNCHWAY_TEST_POSTGRES` set) each test still gets a new schema, migrated by the test, unless the
tests run in template mode.

**Template mode** (`LAUNCHWAY_TEST_DB=template`, `internal/testdb/template.go`) is the way to run the tests on PostgreSQL that
will become the only way. It is not the default of any package yet; the packages move to it one by one, and the [SQLite quarantine list](sqlite-quarantine.md) names the ones that have not (it only shrinks).

- *One server of its own.* `make test-postgres-up` starts a throwaway PostgreSQL in a container (Podman by default, Docker where
  there is no Podman or `CONTAINER_ENGINE=docker` says so; the hosted jobs set Docker) on `127.0.0.1:55433`, in memory, with 500
  connections and nothing flushed, and prints its address; `make test-postgres-down` stops it. The pipeline's step
  `test-postgres-template` has a server of its own as a service of its pod (a step's pod cannot run a container engine), declared
  like the one of the database contract test; the hosted `postgres` job starts the same server with the script
  (`scripts/ci/test-postgres.sh`). A server per test shard comes when the shards themselves run in template mode. A failure
  on a laptop is the failure in CI. `LAUNCHWAY_TEST_POSTGRES` names the server and its superuser, which the helper uses only to
  make two roles and to create and drop databases; no test connects as it, and the superuser, not `lw_owner`, owns the
  templates, so nothing that holds an owner address can open a sealed one.
- *A template, cloned.* The migrations are run once per server, by the real migration code of the tree being tested, into a
  template database named by a hash of the sources of every package of this module that the engine depends on (the encryption
  migration's SQL is in `internal/keyring`, so a list of directories written by hand would miss it) and of the grants, so an edit of a
  schema source makes a new template and a stale one is never cloned. (The engine has no accessor for its rendered migrations,
  and adding one would be product code.) Files embedded with `go:embed` from subdirectories are not part of the name today (none of them affects the schema); one that did
  would have to be added. A test package whose fixture is its own (`testdb.UseTemplateAs`) adds its own source to
  the name. Every `testdb.New` is then `CREATE DATABASE ... TEMPLATE`, a copy of files, not a migration. Nothing is checked in:
  no dump of the schema. Several test binaries that start together make the template once, under a cluster-wide advisory lock.
  Cleaning up never drops the template of the digest in use, the blank one, a template a session is on, or one a process has
  used within a day (each process records its use when it starts); an idle template of another digest goes after a day.
- *Two roles, as in production.* `lw_owner` owns the schema and everything the migrations create; `lw_app` is the role the
  tests run as: not a superuser, no `BYPASSRLS`, no `CREATEROLE`, no `CREATEDB`, with read and write rights on the tables and
  sequences the owner creates, and nothing else beyond the one right below. So the tests do not pass merely because they are
  superusers or own their tables. Both roles' `search_path` is the schema alone (that is no protection: see the defects below).
- *The walled template.* The migrated template has no wall: the migrations open the database for one Organization, and the keys and
  row-level security of the wall are built by the owner (`engine.BuildWall`, which `launchway bases build-wall` runs). A test that
  opens the engine for several Organizations as `lw_app` takes its database from `testdb.NewWalled(t)`: a clone of a second template,
  built once per server by `lw_owner`, whose name includes a digest of the sources that build it. It has the composite keys and,
  unless the test's package is on `quality/rls-packages.json`, no policies, because some of that package's statements are not yet
  bound to an Organization and would find nothing under them; such a test opens the engine with `WallWithoutPolicies` set to
  `!testdb.WallPolicies()`, which says so in the test. The list only grows (`make quarantine` refuses a removal), and
  `LAUNCHWAY_TEST_WALL_POLICIES=on` turns the policies on for one test command, to list what a package still forgets to bind. `NewWalled` fails the test on a plain PostgreSQL server (superuser: the policies bind nobody, so an
  isolation test would pass without proving anything), and is `testdb.New` on SQLite. `testdb.NewWalledFull(t)` always has the
  policies, for a test whose subject they are.
- *Empty databases.* `testdb.Empty` is a database with nothing in it on PostgreSQL too, whose address connects as `lw_owner`:
  the test (or the engine it opens) runs the migrations, and `lw_app` can use what they create. `testdb.Pristine`, the guard that
  stops an upgrade test starting from a migrated database, notices any row inserted or updated since the clone on PostgreSQL as
  it does on SQLite; a deleted row or a schema change leaves no mark. If the database cannot be read it panics, so that the guard is
  never switched off in silence.
- *Work only the owner does.* A test whose subject is a change of tables (the rebuild of the keys that `engine.Open` does
  for several Organizations on a database whose wall is not built, a table dropped to see what the code does) opens its database `testdb.AsOwner(addr)`. A test that
  changes roles or server settings calls `testdb.SerialiseRoles(t)` (roles belong to the server, not to a test's database; one
  cluster-wide lock keeps such tests from overlapping) and takes `testdb.Superuser(t)`.
- *Known defects of the product that this mode shows* (kept until the work that removes them lands):
  - The engine's first statement at every open is `CREATE TABLE IF NOT EXISTS meta` (`internal/engine/schema_repair.go`), which needs
    the right to create in the schema even when the table exists. So `lw_app` has `CREATE` on the schema
    (`appCreatesInSchema` in `internal/testdb/template.go`), which the product's application role should not have: it would let
    that role plant a function that beats a system one for the owner's call (`public.lower(varchar)` wins for a `varchar`
    argument whatever the search path) or any object the owner later uses, and the owner runs it with its own rights. The test
    server blocks that with an event trigger in every template that refuses any DDL by `lw_app` but creating `meta`.
    **Production has no such guard today.** The defect is that the product needs `CREATE` at every open; the fix is for a
    migration to create `meta`, not every open, so that the grant, and the exception in the trigger, can go.
  - (Fixed.) An engine opened for several Organizations used to run the rebuild of the keys and `EnsureRLS` at every open, which
    change tables, so that as `lw_app` it failed with "must be owner of table ...". Now the open only checks the wall and refuses,
    naming the command, when it is unfinished (see [the wall](the-wall.md)); the tests get a walled database from `testdb.NewWalled`.
  - The product's own `ANALYZE` calls do nothing when the application role does not own the table: PostgreSQL only warns that it
    skipped the table, and `AnalyzeItems` (`internal/store/work_items.go`, after a bulk import) reports no error. A bulk-loaded table
    then has no planner statistics until autovacuum reaches it, and a filtered list or a graph query takes tens of seconds
    instead of a tenth. The template grants `lw_app` the `MAINTAIN` right (PostgreSQL 17), and only on the tables the product
    analyzes and the two the graph's performance test analyzes (`maintainTables` in `internal/testdb/template.go`), not the
    `pg_maintain` role; the tests that run `ANALYZE` check that it happened. **Production's role design must grant `MAINTAIN` on
    exactly the tables the product analyzes.** Remaining: the product should surface a skipped analyze (read `last_analyze`
    afterwards, or log the warning) instead of staying silent.

Run what has moved with `make test-template` (`TEMPLATE_PACKAGES`, which is every package with database tests except the ones on the [SQLite quarantine list](sqlite-quarantine.md); `TEMPLATE_ARGS=-run Name`); any other package the same way:

    export LAUNCHWAY_TEST_POSTGRES="$(sh scripts/ci/test-postgres.sh up)"
    LAUNCHWAY_TEST_DB=template go test -count=1 ./internal/work/

### How the hosted jobs are split

`.github/workflows/ci.yml` runs, side by side:

| Job | What it runs | Race detector |
|---|---|---|
| `test` | `go vet ./...` and `go test -count=1 -timeout 28m ./...`: the pipeline's own `test` step, every test, every limit | no |
| `race` (37 matrix entries) | `scripts/ci/race-group.sh GROUP`: `api` in 8 shards, `engine` in 12, `cmd` (`cmd/launchway`, only in this job) in 2 and `storage` in 6 (all by test name, dealt out by the measured times of `scripts/ci/race-weights.txt`), `forge` (the rest of `internal/forge`) in 3 shards and `rest` in 6 (by package); `-short`, 25 minute package timeout, 35 minute job timeout | yes |
| `postgres` (12 matrix entries) | `internal/source`, `internal/engine` in 6 shards and `internal/api` in 5 (by test name, dealt out by `scripts/ci/test-weights.txt`, `MODE=plain`: no race detector, no `-short`) against a PostgreSQL server the job starts with `scripts/ci/test-postgres.sh` (500 connections: a job service takes no server settings and the default 100 is too few); 25 minute package timeout, 35 minute job timeout | no |
| `postgres-template` | every package with database tests that is not on the [SQLite quarantine list](sqlite-quarantine.md) as failing (`make test-template`, see "Databases in tests"), on the same server | no |
| `containers` | `internal/executor` with real containers | no |
| `supply-chain` | vulnerabilities, licenses, script and workflow lint, charts, reproducible release build | n/a |

`internal/forge/storagespike` is not raced (it starts the test binary as each Git hook); the `test` job
runs it. To run one group the way the hosted job does, `scripts/ci/race-group.sh api:1/3` (it needs 8 GB
of free memory and several minutes; `DRY_RUN=1` prints what it would run). A result of the `test` job
is comparable with the in-cluster pipeline and with `make test-like-ci`; a result of a `race` job is a
different question (data races) and is not.

`release.yml` is gated on `checks` (vulnerabilities, licenses, scripts and workflows, charts, vet) and
`tests` (the same full non-race run as the `test` job). It does not wait for the race jobs, which run
on every push to `main`.

## Security gates

`make check` stays fast. The security scans need the network (vulnerability databases, images) or
take longer, so they have targets of their own: `make security` (govulncheck, osv-scanner and npm
audit, the secret scan of the Git history, charts and Dockerfile, short fuzzing), `make image-scan`,
`make web-csp`, `make dast` and `make sbom`. The product's pipeline and
`.github/workflows/security.yml` run the same targets. Each gate, its policy, its exception file
and the licenses of the tools are on [How Launchway is scanned](../security/how-launchway-is-scanned.md).
Baselines follow the same rule as above: `quality/gitleaks-baseline.json` may only shrink, and
exceptions in `quality/trivy-ignore.yaml` and `osv-scanner.toml` carry a reason and an expiry date.

## Updating a baseline legitimately

A baseline moves in one direction.

- **Down**: you fixed something. Run the update command for that gate (`make lint-baseline-update`,
  `make ratchet-update`, `make coverage-update`, `npm run lint:prune`, `npm run size:update`) and
  commit the changed file with the fix. A reviewer sees the number fall.
- **Up**: not allowed for lint and size. If a finding or a long function is truly necessary,
  restructure it, or explain it in the pull request and ask for a decision. For coverage, a floor
  may be lowered by hand only when code is deleted, and the pull request says so.
- **New package**: add it to the architecture table, and give it at least 70% coverage.

## The engineering standard

A change is done when all of the following are true.

**Behavior is tested.** Every new behavior has a test that would fail without it: a unit test for
logic, an integration test where it crosses a boundary (database, runner, HTTP, container). A bug
fix starts with a test that reproduces the bug. Tests assert what a user or caller can observe, not
how the code is built. Anything that touches the engine also shows what happens on failure,
restart and retry.

**Gates pass.** `make check` passes locally, and the pipeline runs the same gates and the full
tests; nobody merges a red build.

**Boundaries hold.** Packages depend downward only (the table is in `internal/archtest`). Wire
types will live in `internal/wire`. Do not import `engine` from `runner`, nor `api` from `engine`.
If you need a new edge, change the table in the same pull request and say why.

**Small units.** Files stay under 1,000 lines and functions under 150; the baseline only shrinks.

**Context everywhere.** Every function that does input or output takes a `context.Context` first
and passes it on. No `context.Background()` below `main` except in documented background loops.

**Errors.** Return errors with context (`fmt.Errorf("...: %w", err)`). Do not discard errors except
`Close` on read paths and `Rollback` after commit. No `panic` in request or run paths.

**Input is validated at the edge.** Bodies are size-limited, JSON is decoded strictly, IDs and
names are validated before use, SQL uses placeholders only. Parsers that take outside input get a
fuzz target.

**Authorization is in the table.** A new route is added to the route table with a permission class
and a row in the permission test; hidden resources answer like missing ones.

**Parity.** A new capability is in the HTTP API, the MCP server, the CLI, Terraform and the web UI,
or has a recorded exemption with a reason.

**Docs.** Public behavior is documented and the docs tests pass, in plain words.

**Migrations are additive.** Follow [Writing a migration](./migrations.md); servers of two
versions share a database.

**No duplication.** Search for an existing package or helper before writing one; reuse `testdb`,
`testlib`, `redact` and `secrets`.

**Outages.** Code that talks to the database or the server must survive a brief outage of either.
`testdb.ThroughProxy` puts a TCP proxy in front of PostgreSQL that drops every connection or delays
what passes; the engine tests have a wrapper that refuses or breaks SQLite connections, fails one
statement or loses the answer to a commit; the API tests have a switch that makes the server answer
503 or drop connections, a transport that sends every runner write twice, and a server that is
restarted behind a fixed address. Writes a runner makes must be safe to repeat.

**Dependencies.** A new module needs an approved license, a reason in the pull request, and passes
`govulncheck`.

**Web.** Components use the shared tokens in `styles.css`, call the API only through the typed
client, are keyboard-operable, have labels, and have a test for any logic.

**Review.** Someone other than the author reads the diff. The reviewer checks tests first, then
boundaries, then names.

**Speed.** Tests that take over 20 seconds go in the slow tier. Do not add `time.Sleep` to wait for
a result: use the fake clock or a polling helper with a deadline.

## The product's own pipeline

`.launchway/pipeline.yaml` runs everything `make check` covers, the whole test suite, the security scans and a
browser test, and only then builds the image. Every step below runs in its own pod, in the image the file names, and
steps with no `needs` between them run side by side. The image step waits for every required step, so a red step
stops the image, both approvals and both Launches (deploys) after it (`TestOwnPipelineEveryRequiredStepGatesTheImage` in
`internal/pipeline` fails if a check is added and not wired into that wait; the same file fails on any
`on_failure: continue` or `continue_for` other than the one listed, and if the image, the approvals or the Launches
stop being limited to `main`).

| Step | What it runs | Local command |
|---|---|---|
| `docs` | what `make docs` runs: the site, its links, the roadmap, the Learn pages and diagrams, spelling | `make docs` |
| `check-code` | formatting, `go vet`, no build output tracked in Git | `make fmt-check vet tracked-files` |
| `check-architecture` | allowed imports, no other product named, size ratchet, SQL only in the store | `make arch originality ratchet` |
| `check-lint` | golangci-lint against the baseline. **Reporting only for now**: it fails on main (see below) | `make lint` |
| `check-web` | eslint and the type check | `make web-lint` |
| `test-web` | the web unit tests (vitest, the accessibility checks in jsdom) | `make web-test` |
| `check-repo` | vocabulary, the web UI's image inputs, no unpinned image or tool in the pipeline | `make vocabulary image-inputs check-pins` |
| `check-shards` | every Go package and test is in exactly one test shard | `make check-shards` |
| `check-charts` | both Helm charts render, schema and lint checks, Pod Security "restricted", upgrade from the previous release | `make iac chart-pss test-upgrade-fast` |
| `scan-charts`, `scan-dockerfile` | Trivy on the rendered charts and the Dockerfile, hadolint | `make iac` |
| `test` | every Go test, in 14 shards (below) | `make test-like-ci` |
| `test-race` | every Go test under the race detector with `-short`, in the 37 groups of the hosted workflow's `race` job (named `api-1-8` for its `api:1/8`), beside `test`; required | `scripts/ci/race-group.sh GROUP` |
| `test-postgres-template` | every package with database tests that is not listed as failing in `quality/sqlite-quarantine.json` ([how the list works](sqlite-quarantine.md)), in template mode on a PostgreSQL service of the step's pod; required | `make test-template` |
| `build-db-contract`, `test-db-contract` | the database helper against real Alembic (1.14.1 and the newest) and a real PostgreSQL server: the program and the test are built in the Go image and run in a Python image beside the server; with `LAUNCHWAY_TEST_ALEMBIC=1` a missing piece fails instead of skipping | the header of `cmd/launchway-db/contract_alembic_test.go` |
| `security-go` | reachable Go vulnerabilities, locked dependencies (OSV), module licenses, a short fuzz run | `make vulncheck license-check`, `scripts/security/osv.sh lockfiles`, `make fuzz` |
| `security-web` | `npm audit` of the web UI and the documentation tools | `scripts/security/osv.sh npm` |
| `scan-secrets` | gitleaks over this commit's history against `quality/gitleaks-baseline.json`; runs on every push, documentation included | `make secrets-head` |
| `build-ui`, `build-binary` | the UI (inside its bundle budget, `make web-size`) and the binary | `make all` |
| `gate-pipeline` | the new binary reads every pipeline file of the repository | `launchway validate` |
| `web-e2e` | the sidebar, Home and other pages in a real browser | `make web-e2e` |
| `image` | builds, scans (Trivy, high and above fail), signs and pushes the image | `make image-scan` |

`make coverage-check` (the per-package coverage floors) is the one gate of `make check-all` the pipeline does not
run: it would run the whole suite a second time, and the test shards write no coverage profile.

### Where `make check` fails today

Wiring the gates showed what main does not pass. Each is listed so it is fixed, not hidden:

- **`make lint`** reports 305 findings beyond `quality/lint-baseline.json`, last lowered on 2026-11-22 (185 are
  `contextcheck` on the audit calls). A baseline only shrinks, so the step is allowed to fail
  (`on_failure: continue`) and the finding count is in its log. When `make lint` passes on main, delete that line;
  `TestOwnPipelineAllowedFailuresAreListed` lists the steps allowed to fail and must change with it.

### The Go tests in shards

The `test` step is one step repeated over `for_each: shard` (`max_parallel: 6`). `scripts/ci/test-shards.txt` names each shard and what it
runs (`scripts/ci/race-group.sh` takes the group: `api` split into five by test name, `engine` and `storage` into
two, the rest of `internal/forge`, `internal/forge/storagespike` (which the race jobs leave out), and every other
package in three). The run is the one the single step made: no race detector, no `-short`, 28 minutes per package.

The tests of a package split by name are dealt out by their measured times, heaviest first, each to the shard with the least
load so far (`scripts/ci/test-weights.txt`, in tenths of a second; the race jobs use `scripts/ci/race-weights.txt` the same way).
That keeps the shards the same length and leaves the one slow test, `TestServicePlanDeliversEndToEnd`
(about 200 seconds, most of it waiting for a verification window), alone in a shard of its own, where it cannot make the
others late. Measured plain, on SQLite, each shard on three cores, four at a time (seconds, the whole shard): before, the
shards took 31 to 320, median 85, two of them over one and a half times the median; after, 39 to 122 with that one shard at
206, median 95. Re-measure when a shard is much slower than the others: take `go test -json` of each shard, put the
tests of 0.3 seconds or more in the file.

`check-shards` proves nothing is dropped: it compares `go list ./...` with the union of the shards, and for the three
packages split by test name, `go test -list` with the union of the shards' tests, and fails on a package or a test in
no shard or in two, and when a `shard:` list in the pipeline differs from the file. Add a package and it lands in `rest` by
itself; split a package further by editing the file and the `shard:` line together.

### Images and tools are pinned

Every `image:` in the pipeline files, and every scanner image in `scripts/security/lib.sh`, names a digest
(`name:tag@sha256:...`), and the pipeline installs its tools at an exact version (`go run ...@v1.2.3`). `make
check-pins` fails when one is not, and when a scanner image in the pipeline differs from the one `lib.sh` pins. To
move to a new release, change the tag and digest in one commit and let the pipeline run on it: `skopeo inspect
docker://IMAGE:TAG` shows the digest.

### Scheduled scans

`.launchway/pipelines/security-scan.yaml` runs the vulnerability scans (Go, locked dependencies, licenses, `npm
audit`, the secret scan) every day at 05:17 UTC on the default branch, with no push. New advisories appear without a
code change; a red scheduled run is the notice. It builds nothing and launches nothing.

### A step skipped because nothing relevant changed

`when: { changed: [...] }` compares a push with the branch's *previous head*. Suppose a push of code fails in
`deploy-dev` or is never approved, and the next push changes only documentation: every step with a path rule is
skipped for that push, no image is built, and the last good code change is not Launched until a later push touches
code (or someone starts the pipeline by hand, which has no change to compare and so runs everything). The pipeline
language has no way to compare with the last *successful* Flight, so this is a known gap, not a setting to change. In
practice: after a failed or declined Launch (deploy), start the pipeline by hand on `main` (Pipelines page, "Run") rather than
pushing a documentation change and expecting it to catch up.

### Caches and the workspace

Every Go step restores the `go` cache; only `check-code` and `build-binary` save it (`save: never` on the others), so the
multi-gigabyte entry is written once per key and not by a dozen pods. `node_modules` is left out of the workspace that
travels between pods (`workspace.exclude`); the steps that need it run `npm ci`.

### Known gaps

- `check-pins` is shell. It should be Go over the parsed pipeline: it misses flow-style steps, list-item images, `{ each }`
  images, `npm exec --yes`, `pip install`, `curl | sh`, pre-release versions, the Dockerfile's ARGs and the Makefile's
  `SHELLCHECK_IMAGE`.
- A push that changes only documentation skips the Go tests, including those that read `docs/`. A light step that runs
  them on such pushes is missing.
- kubeconform fetches its schemas at run time.
- The pinned images are not mirrored by digest into the internal registry; a Flight depends on the public ones.
- `check-lint` only reports until its 305 findings beyond the baseline are fixed. They are never accepted into the baseline
  without the owner.
- The coverage floors (`make coverage-check`) are not wired.
- The `allowed_failures` policy rule would refuse a Launch from a Flight that carries `check-lint`'s allowed failure if an
  installation sets it (`max: 0`); the repository's own files set no such rule.

### Time

A Flight to the first approval takes about as long as the slowest chain: `check-code`, the slowest test shard, the UI
and binary builds, the browser test, then the image build. The checks, the scans and the other shards run beside that
chain and add nothing to it as long as the cluster has room for them (`max_parallel: 6` keeps the test shards from
taking it all).

## Tooling summary

| What | Where |
|---|---|
| Linter configuration | `.golangci.yml` |
| Pinned tools | `Makefile` (`GOLANGCI_LINT_VERSION`), installed in `.tools/bin` |
| Baselines and floors | `quality/` and `web/` (listed above) |
| Architecture and size tests | `internal/archtest/` |
| Lint and coverage comparers | `scripts/quality/` |
| Web gates | `web/eslint.config.js`, `web/vitest.config.ts`, `web/scripts/check-bundle.mjs` |

## The image can always be built

The image's web stage (`Dockerfile`) copies `web/`, then the files of the documentation that the interface's type check
reads from outside `web/`, then runs `npm run build`. A file under `web/src` that reads something outside `web/` fails
that build unless the stage copies it first; once nothing ran the stage and the image could not be built at all.
`make image-inputs` (part of `make check`, no container needed) reads every relative import of `web/src` that leaves
`web/`, and fails unless the Dockerfile's web stage copies that top-level directory before the build.
`make image-build-check` runs the stage itself (`CONTAINER=podman` or `docker`, and the network for the base image).
