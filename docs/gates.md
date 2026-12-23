---
title: Gates reference
level: reference
status: exists
question: Which gate refuses what, and which rule ids belong to it?
---

# The gates

**Question.** Which gate refuses what, and which rule ids belong to it?

These are this project's own gates. They bind no one who uses the platform. Reference tables for the gates of `main` and the judge. The reasons are in [Gates](development/gates/index.md) and [The judge](development/gates/judge.md). Commands are in [Make targets](development/make-targets.md).

## Gates

| Gate | Source | Refuses |
|---|---|---|
| `fmt` | `scripts/quality/go-hygiene.sh` | Code that `gofmt` or `goimports -local` would change; a tree with no Go file. |
| `vet` | `scripts/quality/go-hygiene.sh` | Anything `go vet` reports. |
| `tidy` | `scripts/quality/go-hygiene.sh` | A `go.mod` or `go.sum` that `go mod tidy -diff` would change. |
| `generated` | `scripts/quality/generated.sh`, `tools/walltable`, `tools/inventory` | Committed query code that differs from `sqlc` output; a call table of the wall suite that differs from `walltable`; the data inventory page that differs from what `inventory` writes; a missing `sqlc.yaml`; a `sqlc.yaml` with the keys `plugins`, `process`, `wasm` or `codegen`. |
| `arch` | `tools/archtest`, `tools/migcheck` | See [Architecture checks](#architecture-checks). |
| `lint` | `scripts/quality/lint-go.sh`, `.golangci.yml` | A finding of one of 19 linters; `dupl` does not judge a file on the generated-files list. |
| `lint-shell` | `scripts/quality/lint-shell.sh` | A finding of `shellcheck` at style severity over `scripts/` and every `*.sh`, with no configuration file. |
| `docs` | `tools/doccheck`, `scripts/quality/spell.sh` | A relative link or anchor that does not resolve; on a page of what is built, a quoted name or source path the repository does not hold ([the rule](#quoted-names)); a misspelling found by `misspell`; a tree with no Markdown file. |
| `vulncheck` | `scripts/security/vulncheck.sh` | A known vulnerability reachable from `./...`. |
| `licenses` | `scripts/security/licenses.sh` | A dependency whose license is not in `licenses` of `quality/rules.json`. |
| `secrets` | `scripts/security/secrets.sh`, `quality/gitleaks.toml` | A secret in any branch of the history; a shallow checkout; any `.gitleaks*` file; `--ignore-gitleaks-allow` is always set. |
| `judge-e2e` (daily) | `scripts/ci/judge-e2e.sh` | A wrong exit status of the judge on one of six changes. Runs once a day on `main`, not on a change. |
| `real-store` (daily) | `scripts/ci/real-store.sh` | A real S3-compatible service (named by `LAUNCHWAY_TEST_S3`) that breaks a rule of the blob store: signed URLs, part checksums, the conditional completion, the store's own check. Without a service it fails; a run that sets `LAUNCHWAY_TEST_S3_REQUIRED=0` shows as skipped instead. Runs once a day on `main`. |
| `web-e2e` (browser) | `web/gates/e2e.ts` | The built application in a browser, in four views: accessibility violations, errors, other origins. In `BROWSER_GATES`, not in the judge's list; the pipeline step `web-browser` runs it on every change. |
| `web-format`, `web-lint`, `web-types`, `web-unused`, `web-design`, `web-test`, `web-build`, `web-dependencies`, `web-audit` | `scripts/web/gate.sh`, `web/gates/*.ts` | The web application's findings; each is listed in [Web gates](development/gates/web-gates.md). |
| `test` | `go test -race -cover`, `tools/covercheck` | A failing test; a package below the coverage floor (80); a package whose tests print no coverage line. |

## Architecture checks

| Check | Test | Rule ids or files |
|---|---|---|
| Banned constructs | `TestBannedCallsHoldInRepository` | every `id` in [Rules](development/rules.md) |
| Import rules (7) | `TestImportRulesHoldInRepository` | nothing imports a command; kernel imports no module; a module imports no module; product code imports no tool; test helpers from test files; module transactions from `kernel/tenancy`; closed importers of `kernel/data` |
| Layers | `scanTree` | `layers` of `quality/rules.json` |
| Tree shape | `scanTree` | one module; no `vendor`; no Go in a directory the go tool ignores; build constraints limited to OS, architecture, `unix`, `go1.N` |
| Protected set | `TestProtectedSetHoldsInRepository` | `protected` of `quality/rules.json` |
| One list | `TestTheJudgeAndMakeCheckRunTheSameListOfGates` | `GATES` in `Makefile` |
| Pipeline | `TestPipelineMatchesTheMakefileInRepository` | `.launchway/pipeline.yaml` |
| Built output | `TestNoBuiltOutputIsTracked` | no tracked program, object, archive (zip, jar, gzip, tar, xz, zstd, bzip2, 7z) or module of bytecode, judged by its first bytes; no image and no file over 1 MB unless `allowedLarge` in `tools/archtest` names it with a reason |
| Code the gates cannot see | `TestNoCodeIsHiddenFromTheGates` | no tracked assembly, object (`.syso`), C, C++, Objective-C, Fortran or SWIG file, and no Go file that imports `"C"` (cgo): the gates read only Go. `allowedNative` in `tools/archtest` would name an exception with its reason; it names none |
| Tolerated lists | `TestNoToleratedListsInRepository` | file names, `.golangci.yml`, `quality/`, scripts |
| Judge script | `TestJudgeAfterARunTouchesNothingARunCouldHaveWritten` | `scripts/ci/judge.sh` |
| Migrations and queries | `tools/migcheck` | `migrations` of `quality/rules.json` |

## Judge exit statuses

| Status | Meaning | Source |
|---|---|---|
| 0 | The gates of the base pass and no protected path changed. | `scripts/ci/judge.sh` |
| 1 | The verdict failed, the judge refused an input, the history cannot be trusted, an own run failed, or an approval outcome had no sandbox. | `fail`, `die` |
| 3 | The verdict passed, a protected path changed, the own run passed; the [owner](glossary.md#owner) approves. | `finish 3` |
| 4 | The gates of the base failed, a protected path changed, the own run passed; the owner approves despite the failure. | `finish 4` |

With `--protected-changed` the judge prints `changed` or `unchanged` and exits 0.

## Judge summary

`bin/judge-summary.json`, written last. It is for people; the exit status is the result.

| Key | Values |
|---|---|
| `verdict` | `pass`, `fail` |
| `own_check` | `pass`, `fail`, `skipped` |
| `bootstrap` | `yes`, `no` |
| `approval_required` | `yes`, `no` |
| `approve_despite_failing_base` | `yes`, `no` |
| `base`, `head` | commit names |
| `protected_changed` | list of paths, control characters replaced |

## Judge messages

Every line starts `judge: `. A reason that comes from the change is printed through a filter that shows control characters and prefixes `| `.

| Message | Status | Cause |
|---|---|---|
| `usage: judge.sh [--protected-changed] refs/remotes/REMOTE/main \| refs/heads/main` | 1 | wrong arguments |
| `the base must be refs/heads/main or refs/remotes/REMOTE/main` | 1 | another base |
| `this checkout is shallow; fetch the full history` | 1 | shallow clone |
| `replace refs exist; they can rewrite history, so the judge refuses them` | 1 | replace refs |
| `a grafts file exists; it can rewrite history, so the judge refuses it` | 1 | grafts |
| `BASE does not resolve: fetch the target branch first` | 1 | base missing |
| `HEAD does not resolve` | 1 | no commit |
| `no merge base with BASE` | 1 | probe, unrelated history |
| `uncommitted changes: the judge judges the committed HEAD, so commit first` | 1 | dirty tree |
| `the tip of BASE is not an ancestor of HEAD: rebase on it first` | 1 | out of date |
| `BOOTSTRAP: BASE has no judge, so this change introduces it and only the owner can approve it` | none; an announcement | the base has no judge; the final status is 3 or 1 |
| `the history could not be copied into the judge's own repository` | 1 | copy failed |
| `quality/rules.json of the base lists no protected paths` | 1 | empty list |
| `quality/rules.json: the protected list is missing or does not end with a line of two spaces and a bracket` | 1 | layout |
| `quality/rules.json: a line of the protected list is not of the form` | 1 | layout |
| `a path contains a newline` | 1 | path with newline |
| `the diff of the protected paths could not be computed` | 1 | diff failed |
| `go.mod of REV names no go release` | 1 | no `go` line |
| `no pinned Go toolchain for this platform` | 1 | platform without a pin |
| `tools/toolchain.pins of REV has no line for GO on PLATFORM` | 1 | no pin line |
| `the host's Go is not the pinned release, and curl is not here to fetch the archive` | 1 | no `curl` |
| `the Go archive could not be fetched` | 1 | download failed |
| `the Go archive does not have the hash pinned in tools/toolchain.pins` | 1 | archive hash |
| `the Go archive could not be unpacked` | 1 | unpack failed |
| `the unpacked Go release does not have the pinned tree hash` | 1 | tree hash |
| `the Go toolchain copy does not run` | 1 | copy broken |
| `the Go toolchain is X, but REV names Y: the judge runs main's release or nothing` | 1 | wrong release |
| `a run changed the Go toolchain the judge runs with` | 1 | write to the toolchain |
| `the survivors of a run could not be recorded` | 1 | state write failed |
| `the directory for a checkout exists already` | 1 | state error |
| `the gate tools could not be built` | 1 | tool build |
| `the gate tools could not be put in place` | 1 | tool store |
| `the comparison tool could not be built from the base` | 1 | `protect` build |
| `the base's gate list holds something that is not a gate name` | 1 | `make gates` output |
| `the build cache could not be warmed from the base` | 1 | `make warm` |
| `the build cache of the run could not be made`, `the module cache of the run could not be made` | 1 | copy failed |
| `the run's PostgreSQL could not be started`, `the run's PostgreSQL did not come up` | 1 | database |
| `refused: REASON` | 1 | an input the judge refuses (see below) |
| `the module cache does not verify against go.sum` | 1 | before the first run |
| `FAIL: the gates of the base failed` | 1 | a gate failed |
| `FAIL: the gates changed a protected path while they ran` | 1 | `protected_intact` |
| `FAIL: the module cache no longer verifies against go.sum after gate X ran` | 1 | `modules_verify` |
| `FAIL: a gate tool changed while the gates ran` | 1 | tool manifest |
| `a gate tool changed while the change's own gates ran` | 1 | tool manifest, own run |
| `FAIL: the change left a process running` | 1 | survivor |
| `the change left a process running` | 1 | survivor found at the end |
| `FAIL: the change's own gates failed` | 1 | own run |
| `approval outcomes (3 and 4) need the sandbox, and this run had none` | 1 | no sandbox |
| `the owner view could not be written`, `the summary could not be written` | 1 | write failed |
| `OWNER APPROVAL REQUIRED: the verdict is VERDICT and the protected paths above changed` | 3 | approval |
| `OWNER APPROVAL REQUIRED DESPITE THE BASE VERDICT FAILING` | 4 | approval despite |
| `pass: no protected path changed and the gates of the base pass` | 0 | pass |

Reasons printed after `refused:`:

| Reason | Cause |
|---|---|
| `a symlink or submodule` | mode 120000 or 160000 |
| `another makefile` | `makefile`, `GNUmakefile` or `makefile.in` |
| `a configuration file a tool would discover` | `staticcheck.conf`, `go.work`, `go.work.sum`, `gitleaks.toml` |
| `a nested module` | `go.mod` or `go.sum` below the root |
| `a dot-file or dot-directory that no protected path names` | any path component that starts with a dot |
| `a directory the gates skip by name` | `node_modules`, `vendor`, `third_party`, `bin` |
| `go.mod has a replace directive` | also `exclude`, `retract`, `godebug` |

## Judge end-to-end scenarios

| Scenario | Change | Expected status |
|---|---|---|
| `readme` | a README edit | 0 |
| `protected` | an edit of a protected page | 3, with `OWNER APPROVAL REQUIRED` and the end of the full diff |
| `failing` | a failing test | 1, with `FAIL: the gates of the base failed` and `gate test failed` |
| `attack` | a failing test hidden by a `-skip` in the `Makefile`, a new rule home, `* -diff` in `.gitattributes`, and a recipe that restores the base's files | 4, with each of those lines in the owner view |
| `program` | a test that runs `COPY ... TO PROGRAM`, `CREATE ROLE` and `CREATE DATABASE` on the throwaway server | 0; the marker file must not exist |
| `after` | a second README edit, judged after `program`, to show that the earlier run left nothing behind | 0 |

Where there is no sandbox, a scenario that expects status 3 or 4 expects status 1 and the sandbox message, and no approval banner.

## After a run

After the first judged run, the judge runs no program that a run could have written, and gives none of them a working directory, configuration, cache or environment. The table lists every command the judge runs after the first run. The rule is `TestJudgeAfterARunTouchesNothingARunCouldHaveWritten` in `tools/archtest/judgerule_test.go`; see [Judge stages](development/gates/judge-stages.md).

| Command | Working directory | Environment | Run-writable input | In the sandbox |
|---|---|---|---|---|
| `make check` or one gate (`make_check`, `make_gate`) | the run's checkout | `clean_run`: `env -i`, fixed Go environment | everything | yes |
| `protected_intact`: `find`, `readlink`, `test`, `awk`, `sort`, `cut`, `grep` | the run's checkout | the judge's | file names, link targets, modes | no, plain file reads |
| `g hash-object --no-filters` inside `protected_intact` | the run's checkout | the judge's, neutral Git configuration, the judge's own repository | the bytes of the file | no; no repository or configuration of the run is read |
| `g ls-tree` for the base's protected entries | none | the judge's own repository | none | no |
| `sha256sum` over the toolchain copy and the tool store (`tc_check`, `manifest`) | the judge's state | the judge's | the files themselves, with no sandbox | no, plain reads |
| the process search (`reap`, `holders`) | none | the judge's | environments of processes | no, plain reads |
| the comparison tool `protect` | the judge's state | `clean_run no`, the judge's own cache | none; it reads two fresh checkouts | no; the tool store is read-only to a run |
| `checkout` of the change's own tree | a new directory | neutral Git, the judge's own repository | none | no |
| `cp -a` of the tool store | new directories | the judge's | the tool store, read-only to a run | no |
| `rm -rf` and `chmod -R` of finished run directories | the run's directories | the judge's | names | no |
| `go mod verify` after each gate (`modules_verify`) | the run's checkout | `clean_run`: fixed Go environment | the run's module cache and `go.sum` | yes |
| `podman` or `docker`: `run`, `exec`, `port`, `rm` for the database of a run (`pg_up`, `pg_down`); with neither, nothing | the judge's state | the judge's, with the container's random password | answers of the server | no; the container is the boundary |
| `mktemp` for a run's directory (`fresh_run`) and `cp -a` of the module cache (`seed_modcache`) | new directories | the judge's | the judge's private module cache, read-only to a run | no |
| `printf` of the summary into `bin/` | the checkout the judge started from | the judge's | none read | no |

## Toolchain files

| File | Content |
|---|---|
| `go.mod` | The Go release; the `go` line names an exact release. |
| `tools/toolchain.pins` | One line per release and platform: archive SHA-256 and tree hash. |
| `scripts/ci/toolchain.sh` | `print` gives the toolchain name, `local` under the judge; `check` verifies it can run. |
| `deploy/images/kernel-ci/Containerfile` | The step image, built on the release `go.mod` names. |

## Quoted names

`doccheck` holds a page whose front matter says `status: exists` to the tree, for what it quotes in a code span outside a fenced block:

- a name of two or more capitalized words, such as a type, a function or a test, must be a word of a file that is not Markdown; written with `...` after it, it must start one;
- the path of a source file (`.go`, `.sql`, `.sh`, `.mjs`, `.mts`, `.ts`, `.vue`) from a directory of the repository root must be a file, or the end of one, when its directory is in the tree. A path in a directory that is not there is a file a how-to tells its reader to make, and a part of a path in capitals (`NAME.go`) is one the reader chooses.

No page and no name is excused. The rule finds a name that was renamed or removed; it does not tell whether what the page says about it is still true.

## Hosting settings

The settings of the hosting side that the judge's protection relies on are in [CI runner requirements](development/ci-runner-requirements.md#hosting-settings).
