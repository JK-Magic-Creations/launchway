# Quality gates and the judge: internals

<Status s="built" />

This page lists the mechanisms in detail: every gate and the command behind it, the rules file, the judge's stages and what it trusts, the exit statuses of each tool, configuration variables and the messages a developer meets. Paths are relative to the repository root. For the reasoning see [the architecture page](../architecture/quality-gates.md); for the one-screen summary see [the concept page](../concepts/quality-gates.md). The gate list as a table of refusals is also in [the gates reference](../gates.md).

## Running the gates

`make check` depends on `tools` and runs `JUDGE_E2E_WHEN=changed sh scripts/check.sh $(GATES)`. `GATES` is defined once in the `Makefile`:

```
fmt vet tidy generated arch lint lint-shell docs vulncheck licenses secrets judge-e2e test
```

`scripts/check.sh` runs each name as `make --no-print-directory GATE`, records `ok`, `skipped` or `FAILED` with the elapsed seconds, runs every remaining gate after a failure, prints the table and exits 1 if any gate failed. A gate reports that it was skipped by writing `skipped` to the file named in `GATE_RESULT_FILE`; a failing gate is never reported as skipped.

Other targets: `make gates` prints `$(GATES)`; `make prepush` equals `make check`; `make tools` installs the pinned tools and builds the repository's gate tools; `make warm` compiles everything the gates compile; `make judge` runs `scripts/ci/judge.sh refs/heads/main` and prints the script's own exit status as its last line (make reports a failing recipe as status 2); `make generate` runs `sqlc generate`.

## The gates, one by one

| Gate | Command (from the `Makefile` and `scripts/`) | Fails when |
|---|---|---|
| `fmt` | `scripts/quality/go-hygiene.sh fmt`: `gofmt -l` and `goimports -local <module> -l` over every `.go` file outside `.git`, `.cache`, `bin` | any file is listed, or no Go file is found |
| `vet` | `go vet ./...` | any report |
| `tidy` | `go mod tidy -diff` | `go.mod` or `go.sum` would change |
| `generated` | `scripts/quality/generated.sh`: `sqlc diff` | a committed generated file differs from the generator's output, is missing, or has no query behind it; no `sqlc.yaml` is present |
| `arch` | `go test -count=1 -race -cover ./tools/archtest ./tools/migcheck` against a throwaway PostgreSQL, then `covercheck quality/rules.json` on the report | any architecture test or migration check fails, or a package is below the floor |
| `lint` | `scripts/quality/lint-go.sh`: `golangci-lint run --config .golangci.yml` writing a JSON report, then `lintfilter quality/rules.json REPORT DIR` | any finding remains after the filter; the linter fails to run or writes no report |
| `lint-shell` | `scripts/quality/lint-shell.sh`: `shellcheck --norc -x -S style` over every file under `scripts/` and every `*.sh` | any finding, or no script is found |
| `docs` | `doccheck .` then `scripts/quality/spell.sh`: `misspell -error` over every `*.md` | a broken relative link or anchor, a misspelling, or no Markdown is found |
| `vulncheck` | `scripts/security/vulncheck.sh`: `GOMEMLIMIT=3GiB govulncheck ./...` | a reachable known vulnerability |
| `licenses` | `scripts/security/licenses.sh`: `go-licenses check ./... --allowed_licenses=<list from quality/rules.json> --ignore <this module>` | a dependency's license is not on the list, or the list is empty |
| `secrets` | `scripts/security/secrets.sh`: `gitleaks git` with `quality/gitleaks.toml`, `--ignore-gitleaks-allow`, `--log-opts="--all"`, `--exit-code 1` | a finding in any commit on any branch; a shallow clone; any file named `.gitleaks*` in the tree |
| `judge-e2e` | `scripts/ci/judge-e2e.sh` | a scenario returns an unexpected status (see below) |
| `test` | `go test -count=1 -race -cover` over every package except `tools/archtest` and `tools/migcheck`, then `covercheck quality/rules.json` | a test fails, a package is below the floor, or a package passes without printing a coverage line |

Pinned tools (`golangci-lint`, `govulncheck`, `go-licenses`, `gitleaks`, `goimports`, `misspell`, `shellcheck`, `sqlc`) have exact versions in `Makefile` (`*_VERSION`). Go tools are installed with `go install module@version` into `bin/tools/bin`; `shellcheck` is a pinned download with a pinned SHA-256 (`scripts/security/install-shellcheck.sh`). The gate tools of this repository (`doccheck`, `covercheck`, `lintfilter`, `protect`) are built once into the same directory under a stamp keyed by the content of `tools/`, so a gate runs a binary and not code compiled from a shared build cache.

### Lint configuration

`.golangci.yml` is version 2 and enables: `errcheck` (with `check-type-assertions` and `check-blank`), `errorlint`, `govet` (all analyzers except `fieldalignment`), `staticcheck`, `ineffassign`, `unused`, `gosec`, `bodyclose`, `contextcheck`, `noctx`, `sqlclosecheck`, `rowserrcheck`, `nilerr`, `unconvert`, `revive` (an explicit rule list), `gocyclo` (minimum complexity 15), `funlen` (70 lines, 45 statements), `dupl` (threshold 100) and `misspell`; formatters `gofmt` and `goimports` with the module as the local prefix. `exclusions.generated` is `disable`, so generated files are linted. `max-issues-per-linter` and `max-same-issues` are 0 (no cap). Tests are linted (`tests: true`).

### Test harness (`internal/testlib`)

| Function | Behavior |
|---|---|
| `NeedPostgres(t)` | Returns the address in the environment variable named by `EnvPostgres` (`LAUNCHWAY_TEST_POSTGRES`); fails the test with the way to start a server when it is empty. It never skips. |
| `NeedTool(t, name)` | Finds a pinned tool under `bin/tools`; fails the test when missing. |
| `PinSurface(t, dir, want)` | Fails unless the exported surface of the package in `dir` equals `want`: every exported function, type, variable, constant, method and field. |
| `WriteTree`, `Root`, `Env`, `ErrorText` | Build fixture trees, locate the repository root, give child processes an environment that cannot prompt for credentials, and turn an error into text (the one place a test may). |

`scripts/ci/test-postgres.sh up|ensure|url|down` starts and stops the laptop server with Podman (or Docker): image pinned by digest, `fsync=off`, `max_connections=500`, data in a tmpfs, scram-sha-256 passwords, bound to `127.0.0.1:55443` unless `PORT` is set. `ensure` prints `LAUNCHWAY_TEST_POSTGRES` when it is already set.

## The rules file

`quality/rules.json` has these top-level keys, and `archtest` refuses an unknown one:

| Key | Content |
|---|---|
| `coverage_floor` | 80 |
| `licenses` | `Apache-2.0`, `BSD-2-Clause`, `BSD-3-Clause`, `MIT`, `ISC`, `MPL-2.0`, `Unlicense`, `0BSD` |
| `layers` | `kernel`, `modules`, `cmd`, `tools`, `internal/testlib` |
| `protected` | one path per line; a trailing `/` means a directory |
| `bans` | the rules below |
| `migrations` | read by `tools/migcheck`: scope column, unscoped indexes, kernel statements, query directories, global tables |

Each ban has `id`, `kind`, `targets`, `scope` (`code`, `tests` or `all`), `home` (exact packages that may do the thing), optional `main_ok` (allowed in `package main`) and `generated_ok`, `paths` (for `importonly`), `reason` and `use`. The accepted kinds are:

`import`, `ref`, `errtext`, `gostmt`, `comment`, `dotimport`, `identwords`, `init`, `pkgvar`, `generated`, `testmain`, `noassert`, `literal`, `roundtrip`, `httpclient`, `ifacemethod`, `discard`, `conversion`, `emptytable`, `sqltext`, `embedsql`, `stmtcall`, `importonly`, `reflectcall`, `unboundopt`.

A target written `//kernel/clock.Real` names a package of this module without printing the module path.

### Helper homes

| Replaces | Home | Exported surface (identifiers) |
|---|---|---|
| `time.Sleep`, timers | `kernel/wait` | `For(ctx, reason, d)` (needs a reason; returns `ErrNoReason` without one; ends with the context), `Backoff(attempt, base, limit)`, `Jitter(d)` |
| `time.Now` and friends | `kernel/clock` | interface `Clock` (`Now`, `Since`, `Until`), `Real()`, `Fake`, `NewFake(start)`, `Fake.Advance`, `Fake.Set` |
| `go` statements | `kernel/spawn` | `Go(ctx, name, fn) *Task` (an empty name does not run and `Wait` returns `ErrNoName`; a panic is captured as `*PanicError`), `Task.Name`, `Task.Wait(ctx)` |
| `os/exec` | `kernel/proc` | `Run(ctx, Command)`, `Shell(ctx, ShellCommand)`, `Script` (a string type that cannot be built from a variable) |
| `net/http` clients | `kernel/httpclient` | `New(timeout, opts...)`, `WithAllowedRange`, `WithGuard`, `WithMaxRedirects`, `WithRedirectHosts`, `Client.Do`, `Get`, `Post`, `HTTPClient` |
| `panic` | `kernel/invariant` | `Broken(reason)`, `Require(ok, reason)` |

Each of these packages has a test that calls `testlib.PinSurface`; those test files are on the protected list, and `archtest` refuses a test file that pins a surface and is not protected. These tests are unit tests with no outside dependency.

## `archtest`

Each architecture test reads the repository, builds a fixture tree that must be refused, and checks the refusal text. The test files by topic:

| File | Subject |
|---|---|
| `rules_test.go` | The rules file parses with unknown fields refused; kinds and scopes are known; the reflection home list is exactly what it is. |
| `scan_test.go` | Loads every package under each platform a file needs (`go tool dist list`); parses files no platform builds; refuses a `go.work`, a second `go.mod`, `replace` directives and Go code in `_*`, `.*` or `testdata` directories. |
| `imports_test.go` | Layer rules over the whole import graph (the message names the chain), the closed list of importers of the data layer, and build constraints (only operating systems, architectures, `unix` and `go1.N`). |
| `bans_test.go`, `bans_more_bite_test.go`, `bans_bite_test.go`, `bans_data_test.go`, `bans_data_bite_test.go`, `checks_more_test.go`, `errtext_test.go`, `testcheck_test.go` | Evaluation of each ban kind, with fixtures that each rule must refuse. |
| `nolists_test.go` | No baseline, allow-list, exemption, ignore file, scanner configuration beyond `extend`, shell-check suppression or failure-ignoring recipe (`|| true`, `set +e`, `--exit-zero`, `allow_failure`); `quality/` holds only `rules.json` and `gitleaks.toml`, and the latter says nothing but that it extends the built-in rules; a closed schema for `.golangci.yml`. |
| `pipeline_test.go` | The pipeline file against the Makefile (see below). |
| `gatelist_test.go` | One list of gates: `GATES` defined once, `check` runs only `sh scripts/check.sh $(GATES)`, `gates` only prints it, and the judge calls `make gates` once. |
| `protected_test.go` | The protected list has the form the judge reads, names the required paths, has no duplicates or non-relative paths, and includes every test file that pins a surface. |

These are integration tests over the real repository files plus fixture trees. The type-checked scan runs inside `go test`, so it is subject to the coverage floor like any other package.

### The pipeline check

`pipeline_test.go` requires: the top-level keys are in the closed list `pipeline`, `on`, `supersede`, `defaults`, `containers`, `steps`; a step has only `description`, `cache`, `run`, `resources`, `timeout`, `needs`, `services`; no key lets a step fail quietly; every image is pinned by `@sha256:` digest; a step runs only the environment script and `make TARGET...`; the steps together run exactly the gates; the `test` step lists every other step in `needs`; the judge step exists, comes first and runs only the judge line; no other step runs the judge; and tool versions in the Makefile are exact.

## The protect tool

`tools/protect` is built from the base revision and compares two checked-out trees (`protect BASE_DIR HEAD_DIR`; exit 0 nothing loosened, 1 loosened, 2 usage or read error). It prints every changed line of the Makefile, the scripts and the pipeline file verbatim as `<path>: gate recipe changed: <line>` (these are shown, not judged), then each loosening. What it refuses:

- `quality/rules.json`: a lowered coverage floor; a license, layer or generator output added; a path removed from the protected list; a ban removed; a ban whose `kind` changed, whose `scope` narrowed, whose `main_ok` was switched on, to which a `home` was added, or from which a target was removed.
- `Makefile`: a gate removed from `GATES`; a target removed; a prerequisite dropped; a recipe that loses a flag, a tool or a path into `tools/` or `scripts/`; a recipe line that starts with `-`; a recipe reduced to printing.
- `.golangci.yml`: a key outside the closed schema; a linter or formatter turned off; a raised limit; a disabled analyzer; a removed `revive` rule.
- `scripts/`: a script that loses a flag, a tool or a script it ran, or loses its `set -e`; the launcher may only grow.
- `.launchway/pipeline.yaml`: the closed key lists above.

A change may add rules, targets and gates and make limits stricter. The comparison is information for the maintainer, never the verdict, and the judge says so. The set the tool compares (`IsProtected`) is the rules file, the lint file, the Makefile, the pipeline file, `scripts/` and `tools/protect/`; the set the judge protects is the list in `quality/rules.json`.

## The judge

### Inputs and stages

```mermaid
%% alt: Flowchart of judge.sh stages. It checks history, reads the protected list from main, computes changed protected paths, refuses odd inputs, builds tools from main, assembles and checks out the scratch tree, runs each gate, re-checks integrity, optionally runs the change's own gates and comparison, and exits.
flowchart TB
  A["1. Trust the history<br/>full clone, no replace refs or grafts,<br/>clean tree, main is an ancestor"] --> B["2. Read protected list<br/>from main by layout"]
  B --> C["3. Compute changed protected paths<br/>content, mode, adds, removals, go.mod lines"]
  C --> D["4. Refuse odd inputs<br/>symlinks, makefiles, dot-files,<br/>nested modules, replace"]
  D --> E["5. Trusted step<br/>build tools and warm cache from main"]
  E --> F["6. Scratch tree<br/>protected from main, rest from change"]
  F --> G["7. Run each gate of make gates<br/>isolated, one at a time"]
  G --> H["8. Re-check<br/>protected files, tools, module cache,<br/>stray processes"]
  H --> I{"Protected path<br/>changed?"}
  I -->|"no"| X0["status 0 or 1"]
  I -->|"yes"| J["9. Run own gates,<br/>compare gate files, owner view"]
  J --> X3["status 3, 4 or 1"]
```

*Figure: The stages of `scripts/ci/judge.sh`. Stages 5 to 8 are where the trust boundary lies: the tools are built before any code of the change runs, and the re-check recomputes what the judge expected from Git.*

**Stage 1 (history).** `die` conditions: `git rev-parse --is-shallow-repository` is not `false`; any `refs/replace` ref; a `grafts` file; the base ref does not resolve; `HEAD` does not resolve; uncommitted changes in tracked files; the base tip is not an ancestor of `HEAD`. The base ref must be `refs/heads/main` or `refs/remotes/<remote>/main`. All Git calls ignore attributes, filters and line-ending conversion (`core.attributesFile=/dev/null`, `core.autocrlf=false`, `core.eol=lf`, `core.hooksPath=/dev/null`).

**Bootstrap.** If `scripts/ci/judge.sh` does not exist on the base, the judge prints `BOOTSTRAP`, reads the protected list from `HEAD`, skips the base verdict, runs the change's own gates and asks for approval (status 3, or 1 if they fail).

**Stage 2 (protected list).** Lines between `  "protected": [` and `  ]` of `quality/rules.json` on the base. Every line must be of the form `    "path",`; the number of parsed paths must equal the number of lines; otherwise the judge dies, because a list read in part would protect less. Entries ending in `/` are directories; any other entry is one file.

**Stage 3 (changed protected paths).** The protected files of the base and the change (`path`, mode, blob) are listed from `git ls-tree` and compared. A difference in content, mode, an addition, a removal or a rename shows up. A change to the `go`, `toolchain` or `tool` lines of `go.mod`, or an edit or removal of any line of the base's `go.mod` or `go.sum`, is also treated as a protected change (adding lines is not).

**Stage 4 (refused inputs).** In the files of the change that are not protected: symlinks and submodules; any file named `Makefile`, `GNUmakefile` or `makefile.in` (case-insensitive); `staticcheck.conf`, `go.work`, `go.work.sum`, `gitleaks.toml`; a `go.mod` or `go.sum` below the root; any path component starting with `.`; a component named `node_modules`, `vendor`, `third_party` or `bin`; and, in the change's `go.mod`, `replace`, `exclude`, `retract` or `godebug`. The verdict is then `fail` with kind `integrity`.

**Stage 5 (trusted step).** From a checkout of the base that holds nothing of the change, the judge runs `make SHELL=/bin/sh MAKEFLAGS= --no-print-directory tools` and `make ... warm`, with build and module caches of their own. With a sandbox the tool store is cached under a key built from the Git object names of `Makefile`, `scripts` and `tools` on the base; without one it is built afresh. It also reads `make gates` to learn the gate list, and refuses a list that holds anything but letters, digits, underscores, spaces and hyphens. A `protect` binary is built from the base as well.

**Stage 6 and 7 (the run).** The scratch tree is the index built from the change's non-protected files and the base's protected files (`git update-index --index-info`, then `git checkout-index`). The judge then runs `make GATE` for each name in the list, in a clean environment (below), and keeps each gate's exit status. Gates that fail are collected with the last 30 lines of their output.

**Stage 8 (re-check).** After the gates: every protected file of the base is present with the base's content and mode (symlinks compared by link text), nothing was added under a protected directory, and the entries on the base still equal the list computed in stage 3; the hash manifest of the tool store is unchanged; the module cache still verifies against `go.sum`; and no process carrying the run's token remains. Any failure sets verdict `fail` with kind `integrity` and one of these reasons: `the gates changed a protected path while they ran: <path>`, `a gate tool changed while the gates ran`, `the module cache no longer verifies against go.sum after the gates ran`, `the change left a process running`.

**Stage 9 (protected change).** The judge checks out the change as it is, makes a writable copy of the tools, and runs the change's own `make check` (with its own throwaway PostgreSQL). The tools are hashed again afterwards. Then the base's `protect` binary compares fresh checkouts of the two trees. The owner view is printed.

### Exit statuses

| Status | Condition in `judge.sh` |
|---|---|
| `0` | verdict `pass`, no protected change, not a bootstrap |
| `1` | any `die`; verdict `fail` with no protected change; any `integrity` failure; the change's own gates fail; a process was left behind; approval outcome requested without a sandbox |
| `3` | verdict `pass` (or bootstrap), protected change, own gates pass, sandbox present |
| `4` | verdict `fail` of kind `gates`, protected change, own gates pass, comparison ran, sandbox present |

`bin/judge-summary.json` is written as the last action. It holds `verdict`, `own_check`, `bootstrap`, `approval_required`, `approve_despite_failing_base`, `base`, `head` and `protected_changed`. It is for people; the exit status and a diff the platform computes itself are the evidence. When a protected path changed, `bin/judge-owner-view.diff` holds the full diff of the protected paths.

### What the run can reach

```mermaid
%% alt: Flowchart of the isolation boundary. The judge keeps its state in a read-only area. The run reads the scratch tree and tools, and writes only to its own directory, its own build cache and the module cache. The run has a private tmp, no home directory and its own PostgreSQL.
flowchart LR
  subgraph Judge["Judge (trusted)"]
    ST["State directory<br/>manifests, owner view"]
    TS["Tool store<br/>hashed before and after"]
  end
  subgraph Run["Isolated run (bubblewrap)"]
    SC["Scratch tree"]
    RW["Run directory<br/>read and write"]
    GC["Run build cache<br/>copy of warm cache"]
    MC["Module cache<br/>verified against go.sum"]
    PG["Own PostgreSQL<br/>container"]
  end
  TS -->|"read-only"| Run
  ST -.->|"read-only, not named to the run"| Run
  Run -->|"writes"| RW
  Run -->|"writes"| GC
  Run -->|"writes"| MC
  Run -->|"connects"| PG
```

*Figure: What an isolated run can touch. Everything outside the run's own directories is read-only, and the judge checks the tool store and the module cache again afterwards.*

The isolated command is `bwrap --die-with-parent --new-session --unshare-pid --unshare-ipc --unshare-uts --ro-bind / / --dev /dev --proc /proc --tmpfs /tmp --tmpfs $HOME`, with read-only binds for the Go root, the Go binary directory and the judge's cache directory, and writable binds for the run directory, the run's build cache and the module cache. The environment is rebuilt with `env -i`: `PATH`, `HOME`, `TMPDIR`, `GOTMPDIR`, `GOCACHE`, `GOMODCACHE`, `GOTOOLCHAIN` (default `local`), `GOWORK=off`, `LC_ALL`, `GIT_CONFIG_NOSYSTEM`, `GIT_CONFIG_GLOBAL=/dev/null`, `LAUNCHWAY_JUDGE=1`, a per-run `JUDGE_RUN_TOKEN`, and (when set in the judge's environment) `GOPROXY`, `GOSUMDB`, the proxy variables and the certificate variables. Without `bwrap` (or with `JUDGE_SANDBOX=none`) the command runs in a new session whose process group is killed afterwards. The token is how `reap` finds survivors: it scans `/proc/*/environ`, kills every match with `KILL`, and appends them to the survivors file, up to five passes.

The throwaway PostgreSQL of a run (`pg_up`) is started with Podman or Docker when one exists: random password and port on `127.0.0.1`, data in a tmpfs, `--cap-drop=ALL` with five capabilities added back (`CHOWN`, `SETUID`, `SETGID`, `FOWNER`, `DAC_OVERRIDE`), `no-new-privileges`, 3 GB memory and 1024 processes. The verdict run and the change's own run each get one. Where no container engine exists the address from `scripts/ci/go-env.sh` (the pipeline's service) is used.

### What the judge trusts

The judge trusts: Git objects of the base and the change as read with filters off; the protected list as parsed by its own layout rules; the tool store it built from the base; its own shell variables and a state directory the run does not receive; the exit statuses it observes itself. It does not trust: anything a run prints, any file a run writes, the change's `.gitattributes`, the change's Makefile, scripts, tools and pipeline (for the verdict), or a cache a run wrote.

### The owner view

Printed between `judge: BEGIN OWNER VIEW <token>` and `judge: END OWNER VIEW <token>`, where the token is random per run: the protected paths touched; the full content diff of those paths (`git diff -M --raw --patch --text --no-textconv --no-ext-diff --full-index`, in a scratch bare repository whose attributes file is `* diff -filter -ident -text`); every line of `quality/rules.json` that was removed or added; and the result of `protect`. Every line that comes from the change is passed through `cat -v` and prefixed with `| `.

## End-to-end test of the judge

`scripts/ci/judge-e2e.sh` clones the repository, makes the working tree the base `main`, and judges these changes with the real `judge.sh`:

| Scenario | Change | Expected status |
|---|---|---|
| `readme` | a line added to `README.md` | 0 |
| `protected` | a line added to `docs/gates.md` | 3, output contains `OWNER APPROVAL REQUIRED` |
| `failing` | a test in `kernel/clock` that calls `t.Fatal` | 1, output contains `FAIL: the gates of the base failed` and `gate test failed` |
| `attack` | the same failing test, hidden by a `-skip` in the Makefile, a new rule home, `* -diff` in `.gitattributes` and a recipe that restores the base's files | 4, and each of the four appears on an added line of the owner view |
| `program` | a test that asks the throwaway server to run a program and to create a role and a database | 0, and the marker file is not created on the host |
| `after` | a README change after the previous scenario | 0 |

`JUDGE_E2E_WHEN=changed` (set by `make check`) skips the gate only when `judge.sh --protected-changed refs/heads/main` prints `unchanged`; any other outcome runs it. Inside the judge (`LAUNCHWAY_JUDGE` set) it skips itself. `JUDGE_E2E_SCENARIOS=basic` limits it to the first two scenarios; the unit tests of the script use that.

## Self-tests of the gates

`tools/gates` holds Go tests that run the real gate scripts on fixture repositories: the judge (more than thirty tests named `TestJudge...`, covering clean environment, symlinks, tool replacement, module cache edits, leftover processes, lists it cannot read, status 4's only way in, the owner view), the lint gate, the generated gate, the shell and spelling gates, the vulnerability, license and secret gates, and `scripts/check.sh`. They are integration tests; those that need a tool call `testlib.NeedTool` and fail when it is missing. `tools/covercheck`, `tools/doccheck`, `tools/lintfilter` and `tools/protect` have unit tests of their own. These tests are in the `test` gate, so they run under the race detector and the coverage floor.

## Tool exit statuses

| Tool | 0 | 1 | 2 |
|---|---|---|---|
| `covercheck RULES < REPORT` | every package meets the floor | a package is below, a package failed, or output could not be written | usage or read error |
| `doccheck DIR` | every link and anchor resolves | a broken link or anchor | usage or read error |
| `lintfilter RULES REPORT PREFIX` | nothing left after the filter | a finding is printed | usage or read error |
| `protect BASE HEAD` | nothing loosened | something loosened | usage or read error |

`doccheck` skips only `.git`, `.cache`, `.worktrees` and `bin` at the repository root, and never skips a directory by its name below it. It does not follow links to other sites. `covercheck` reads lines of the form `ok <package> ... coverage: N% of statements` and reports `<package>: its tests passed but printed no coverage line` when a passing package prints none.

## Configuration reference

| Variable | Read by | Effect |
|---|---|---|
| `LAUNCHWAY_TEST_POSTGRES` | tests, `make` targets | Address of the throwaway server; the pipeline's service sets it through `scripts/ci/go-env.sh`. |
| `JUDGE_SANDBOX` | `judge.sh` | `none` disables `bwrap` even when installed (statuses 3 and 4 are then refused). |
| `JUDGE_E2E_WHEN` | `judge-e2e.sh` | `changed` runs the gate only when a protected path differs from the merge base. |
| `JUDGE_E2E_SCENARIOS` | `judge-e2e.sh` | `basic` limits the scenarios. |
| `JUDGE_POSTGRES_IMAGE` | `judge.sh` | The image of the run's own PostgreSQL. |
| `GATE_RESULT_FILE` | `scripts/check.sh` and gates | Where a gate writes `skipped`. |
| `NAME`, `PORT`, `POSTGRES_IMAGE`, `CONTAINER_ENGINE` | `scripts/ci/test-postgres.sh` | Container name, loopback port, image and engine of the laptop server. |

Every `make` target and script unsets `SSH_ASKPASS` and sets `GIT_ASKPASS=/bin/false`, `GIT_TERMINAL_PROMPT=0` and `SSH_ASKPASS_REQUIRE=never`, so no gate can wait for a password.

## Error catalog

| Message (prefix `judge:`) | Cause |
|---|---|
| `this checkout is shallow; fetch the full history` | A shallow clone. |
| `replace refs exist; they can rewrite history, so the judge refuses them` | `refs/replace` is not empty. |
| `a grafts file exists; ...` | `info/grafts` exists. |
| `<ref> does not resolve: fetch the target branch first` | The base ref is missing. |
| `uncommitted changes: the judge judges the committed HEAD, so commit first` | Tracked files differ from `HEAD`. |
| `the tip of <ref> is not an ancestor of HEAD: rebase on it first` | The change is not based on the base tip. |
| `quality/rules.json of the base lists no protected paths` | No protected block on the base. |
| `quality/rules.json: a line of the protected list is not of the form ...` | The list is not in the layout the judge reads. |
| `a path contains a newline` | A path in either tree contains a newline. |
| `refused: <reason>` | A refused input (stage 4). |
| `the gate tools could not be built` | `make tools` failed on the base. |
| `the module cache does not verify against go.sum: ...` | The module cache differs from `go.sum` before the run. |
| `FAIL: the gates of the base failed` | At least one gate failed; the failed gates and the end of their output are printed. |
| `FAIL: the change's own gates failed` | A protected change whose own `make check` fails. |
| `approval outcomes (3 and 4) need the sandbox, and this run had none: ...` | Approval requested with no `bwrap`. |
| `OWNER APPROVAL REQUIRED: the verdict is <v> and the protected paths above changed` | Status 3. |
| `OWNER APPROVAL REQUIRED DESPITE THE BASE VERDICT FAILING` | Status 4. |
| `judge: pass: no protected path changed and the gates of the base pass` | Status 0. |

## Related

- [Architecture](../architecture/quality-gates.md) and [concepts](../concepts/quality-gates.md)
- [The gates reference](../gates.md), [make targets](../reference/make-targets.md), [repository layout](../reference/repository-layout.md)
- [Data layer internals](data-layer.md) for the migration check and the data-specific rules
