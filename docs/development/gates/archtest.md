---
title: "Architecture tests: internals"
level: internals
status: exists
question: "How does the arch gate read rules.json and refuse a violation?"
---

# Architecture tests: internals

**Question.** How does the arch gate read rules.json and refuse a violation?

**Up:** [Gates](./index.md)  
**Down:** [Rules](../rules.md)

The gate `arch` runs `go test -count=1 -race -cover -exec 'env GOMAXPROCS=1' ./tools/archtest ./tools/migcheck` against a throwaway PostgreSQL (see `arch` in the `Makefile`). This page covers `tools/archtest`. The rules themselves are in [Rules](../rules.md).

## Code map

| File | Responsibility |
|---|---|
| `tools/archtest/rules_test.go` | Reads `quality/rules.json` with `DisallowUnknownFields`; `knownKinds`; validity tests. |
| `tools/archtest/scan_test.go` | `scanTree`: walks the tree, loads packages for each platform a file needs, parses the files no platform builds, checks the shape of the tree. |
| `tools/archtest/bans_test.go` | `checkers` (one function per kind), `applies`, `banFindings`, `objKey`. |
| `tools/archtest/checks_more_test.go`, `testcheck_test.go`, `errtext_test.go` | The checkers of the kinds that need more than a call match. |
| `tools/archtest/bans_bite_test.go`, `bans_more_bite_test.go`, `bans_data_test.go`, `bans_data_bite_test.go` | Fixtures: source that each rule refuses, and compliant source that it passes. |
| `tools/archtest/imports_test.go` | Import rules, layer check, build-constraint check. |
| `tools/archtest/protected_test.go` | The protected set. |
| `tools/archtest/gatelist_test.go` | One list of gates. |
| `tools/archtest/pipeline_test.go` | The pipeline against the `Makefile`. |
| `tools/archtest/nolists_test.go` | Tolerated lists. |
| `tools/archtest/judgerule_test.go`, `shellportable_test.go` | Rules over `scripts/ci/judge.sh` and the shell scripts. |
| `tools/archtest/toolchain_test.go` | The Go release in `go.mod`, the images and the pins agree. |
| `tools/archtest/fixture_test.go` | Writes fixture trees to a temporary directory. |

## Algorithm

The tests have one shape: read the repository (or a fixture tree), produce a list of findings as strings, and fail with each finding. A fixture test runs the same function over a tree of a few files that must produce a named finding.

### Ban scan (`scanTree`, `banFindings`)

1. `walkTree` lists every `.go` file and every `go.mod` or `go.work`, skipping `.git`, `.worktrees`, `.cache` and `bin`.
2. `moduleFindings` refuses a second `go.mod`, a `go.work` and a `replace` or `exclude` directive. A `vendor` directory is refused. A `.go` file in a directory the go tool ignores (a name that starts with `_` or `.`, or `testdata`) is refused, because nothing would build it.
3. `platformsNeeded` starts with `linux/amd64` and adds the first of 47 platforms under which a file's name and constraint match. A file that fits no platform is refused (`constraintFindings`).
4. `loadPlatform` runs `go/packages` with syntax, types, and test variants for each needed platform, with `CGO_ENABLED=0`. A package error that is not a type error or a list error aborts the scan, because a scan must not pass by failing to read.
5. `parseRest` parses the files no platform loaded, so a ban still applies to them.
6. `constraintFindings` allows only an operating system, an architecture, `unix` or a `go1.N` release in a build constraint. Another tag (`cgo`, `ignore`, a custom tag) would hide a file from some builds.
7. `layerFindings` requires each package to lie within a layer of `layers` in `quality/rules.json`: `kernel`, `modules`, `cmd`, `tools`, `internal/testlib`.
8. `banFindings` takes each rule in file order. For each source file where `applies` is true it runs `checkers[rule.Kind]` and reports `file:line: [id] what: reason; use ...`.
9. `applies` is false in four cases. The scope is `code` and the file is a test, or the scope is `tests` and the file is not. `main_ok` is set and the file is a non-test `main` package. `generated_ok` is set and the file is one of the paths that `sqlc.yaml` writes. The file's directory is exactly one of the rule's `home` directories. A home is one package, never a tree. The kind `importonly` inverts the test: it applies in the home and in generated files.

A check identifies an object, not a name. `objKey` names a package-level object, a method or a builtin as `time.Sleep`, `net/http.DefaultClient`, `sync.WaitGroup.Go`, `builtin.panic`, from type information. A call through an alias, a method value or a function stored in a variable resolves to the same key.

### Import rules

`importRules` in `imports_test.go` holds seven rules, each a function over the list of packages and their imports:

| Rule | Refuses |
|---|---|
| nothing imports a command | any import of a package under `cmd` |
| the kernel imports no module | `kernel` importing `modules` |
| a module imports no module | `modules/a` importing `modules/b` |
| product code imports no tool | non-test code importing `tools` |
| test helpers from test files | `internal/testlib` imported from a non-test file |
| a module gets transactions from `kernel/tenancy` | a module importing the data pool package |
| the data layer has a closed list of importers | any importer of `kernel/data` other than `kernel/data`, `kernel/tenancy`, `cmd/server`, `tools/migcheck`, `internal/testlib` |

### The other checks

| Check | Reads | Refuses |
|---|---|---|
| Protected set | `protected` list, the tree, Git | a pin test that is not protected, a dot-path no entry names, a required path missing |
| One list of gates | `Makefile`, `scripts/check.sh`, `scripts/ci/judge.sh` | a second list of gate names |
| Pipeline | `Makefile`, `.launchway/pipeline.yaml` | drift; rules below |
| Tolerated lists | the tree, `quality/`, `.golangci.yml`, scripts | a file, key or pattern that tolerates a finding |
| Judge after a run | `scripts/ci/judge.sh` | a command that reads what a run wrote |
| Shell portability | scripts | a construct that dash refuses |
| Toolchain | `go.mod`, `tools/toolchain.pins`, `deploy/images/kernel-ci/Containerfile`, pipeline | a release that differs between them |

The pipeline rules in `pipelineFindings` are these. The first step is `judge`. It runs only `sh /tmp/judge-of-main.sh refs/remotes/origin/main` plus eight whitelisted setup lines. `judge_origin` is an input with no default. Every image is pinned by digest. No step has `on_failure`, `allow_failure` or `continue_on_error`. A step runs only `. scripts/ci/go-env.sh` and `make` targets. The `test` step needs every step except `judge`. The targets of the steps cover `GATES`. Tool versions are exact.

## State machine

None. Each test is a function of the tree.

## Transactions and locks

None. The migration check in `tools/migcheck` takes a PostgreSQL database; see [Migration check](../migration-check.md).

## Concurrent cases

Fixture cases run with `t.Parallel()`; each writes its own tree with `writeTree`, so no two share a directory. The scan of the repository loads packages once per platform in one test process.

## Complexity and scale

The ban scan is linear in the number of source files times the number of rules. The cost is the load: `go/packages` with types for each needed platform. A tree whose files fit `linux/amd64` costs one load; each additional platform costs one more full load. The gate has a step timeout of 10 minutes in the pipeline (`architecture`).

## Constants

| Constant | Value | Where |
|---|---|---|
| Platforms known | 47 | `platforms` in `tools/archtest/scan_test.go` |
| Minimum files seen by the ban scan | 20 | `TestBannedCallsHoldInRepository` in `tools/archtest/bans_test.go`: fewer fails as a scan that saw nothing |
| Rule kinds | 34 (33 checkers and `walltested`) | `checkers` in `tools/archtest/bans_test.go`, `knownKinds` in `tools/archtest/rules_test.go` |

## Errors

| Error | Cause |
|---|---|
| `file:line: [id] ...; use ...` | a ban is broken |
| `the repository is one module: no other go.mod and no go.work` | a second module |
| `a vendor directory holds copies of dependencies that no one reviewed or scanned` | a vendor directory |
| `not in a known layer` | a package outside the layers |
| `rule X has no fixture that proves it refuses a violation` | a rule without a fixture |
| `the name suggests a list of tolerated findings` | a file such as an ignore list or a baseline |
| `quality/ may hold quality/rules.json and gitleaks.toml and nothing else` | another file in `quality/` |

## Tests

| Property | Test |
|---|---|
| `rules.json` has only known keys and kinds | `TestRulesFileIsValid`, `TestRulesFileRefusesTolerance` |
| Each helper home pins its exported surface, and each pin test is protected | `TestSurfaceIsPinned` in each of `kernel/clock`, `kernel/httpclient`, `kernel/invariant`, `kernel/proc`, `kernel/spawn`, `kernel/wait`; `TestProtectedSetHoldsInRepository` |
| No directory is a home of the reflection rules, and the homes of the four doors out of the wall are exact | `TestTheReflectionHomesArePinned`, `TestTheHomesOfTheDoorsOutOfTheWallArePinned` |
| The repository holds every ban | `TestBannedCallsHoldInRepository` |
| Every type a module can name, through type parameters, embedded types and instances, exposes no exported method or field off the module's surface | `TestEveryTypeAModuleCanNameExposesOnlyItsSurface` |
| Every ban has a refused fixture | `TestEveryRuleHasAFixtureThatIsRefused`, `TestBansRefuseViolationsAndPassCompliantCode` |
| Import rules hold, and refuse | `TestImportRulesHoldInRepository`, `TestImportRulesRefuseViolations`, `TestTheDataLayerHasExactlyTheseImporters` |
| The protected set | `TestProtectedSetHoldsInRepository`, `TestProtectedSetRefusesWeakeningForms`, `TestProtectedSetSeesTheCommitTheJudgeNames` |
| One list, one pipeline | `TestTheJudgeAndMakeCheckRunTheSameListOfGates`, `TestGateListCheckRefusesASecondList`, `TestPipelineMatchesTheMakefileInRepository`, `TestPipelineCheckRefusesDrift`, `TestPipelineCheckPassesAMatchingPair`, `TestPipelineCheckFailsOnMissingOrBrokenFiles`, `TestPipelineJudgeStepReceivesTheServiceAddress` |
| No tolerated lists | `TestNoToleratedListsInRepository`, `TestListCheckRefusesTolerance`, `TestListCheckPassesACleanTree` |
| The judge script | `TestJudgeAfterARunTouchesNothingARunCouldHaveWritten`, `TestJudgeAfterARunRuleRefusesEachWayToBreakIt`, `TestJudgeFixesTheGoEnvironmentBeforeAnyGoCommand`, `TestJudgeGoEnvironmentRuleRefusesViolations`, `TestScriptsRunUnderDash` |
| No script or test names a fixed temporary directory (the gates run where only the directory the environment names is writable) | `TestNoScriptOrTestNamesAFixedTemporaryDirectory`, `TestFixedTemporaryDirectoryRuleRefusesEachForm` |
| A setting of a session, a transaction or a login (`set_config`, `SET`, `RESET`, `ALTER ROLE`, `USER`, `DATABASE` or `SYSTEM` with a setting) appears in a Go string or a `.sql` file that is not a migration or a check's fixture only in the files the rule names. A string built in Go counts too: a concatenation or the format of a print function of `fmt`, read with each part not known standing for a name, that holds `set_config(` or begins with `SET` or `RESET` and a name (cases in `testdata/settings-go.txt`). The named files are listed each with its reason: the hold of the trails' reads, the limits of every transaction, the lock timeout around a concurrent build, the tenancy part's binding, and the test helpers and tests of these settings. A named file that no longer sets one fails the rule too | `TestSettingsAreChangedOnlyByTheNamedHelpers`, `TestTheSettingRuleRefusesEachFormAndPassesTheRest` |
| One Go release | `TestToolchainIsTheOneGoModNames`, `TestStepImageIsBuiltOnTheToolchainGoModNames` |

The rule `TestJudgeAfterARunTouchesNothingARunCouldHaveWritten` reads the text of `scripts/ci/judge.sh` after the first run. The after-run commands that it allows are described in [Gates reference](../../gates.md#after-a-run).
