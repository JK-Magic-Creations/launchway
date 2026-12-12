# The gates

`make check` runs every gate in turn and prints how long each took. Each gate is one make target, and the pipeline calls the same targets. Every gate blocks: there is no baseline, no allow-list, no suppression comment and no switch that turns a gate off. A gate that is wrong is fixed for everyone, in `quality/rules.json` or in its tool.

| Gate | What it refuses |
|---|---|
| `fmt` | code that `gofmt` or `goimports` would change |
| `vet` | anything `go vet` reports |
| `tidy` | a `go.mod` or `go.sum` that `go mod tidy` would change |
| `generated` | committed query code that differs from what `sqlc` generates from the `.sql` files, or a call table of the wall suite (`tools/walltable`) that differs from what it writes from that code (`make generate` rewrites both) |
| `arch` | the import rules (including who may import the data layer), the banned things (the database driver outside the data layer, SQL text written in Go, embedded SQL), the shape of the tree, tolerated-list files, a pipeline that differs from the make targets, a migration or a query file that breaks the data conventions (`tools/migcheck`, read in `docs/data.md`) |
| `lint` | anything the strict `golangci-lint` configuration reports. The one exception: `dupl` does not judge a file on the generated-files list (matched by exact path); every other linter still does |
| `lint-shell` | anything `shellcheck` reports in any script |
| `docs` | a broken relative link or a misspelling in the Markdown |
| `vulncheck` | a reachable known vulnerability in the code or its dependencies |
| `licenses` | a dependency whose licence is not on the list in `quality/rules.json` |
| `secrets` | a secret anywhere in the Git history, on any branch |
| `test` | a failing test under the race detector, or a package below the coverage floor of `quality/rules.json` (80%). The one package exempt from the floor is a package whose every `.go` file is on the generated-files list of `quality/rules.json` (the list `make generated` verifies): one hand-written file, a test file too, and the floor applies again |

`tools/archtest` and `tools/migcheck` run once, in `arch`; `test` runs everything else. The migration check parses with PostgreSQL's own parser through cgo, so building it needs a C compiler (the pinned pipeline image, `golang:1.27.5`, has one) and a throwaway PostgreSQL (`scripts/ci/test-postgres.sh`, a service of the pipeline step).

## What `arch` refuses, and what to do instead

The rules are in `quality/rules.json`, each with a reason and the thing to use instead. The message of a refusal says both.

**One place for each dangerous thing.** A *home* is one exact package, not a tree. The homes are importable from `modules/`.

| Refused everywhere except the home | Home | Use |
|---|---|---|
| `time.Sleep`, `time.After`, `time.NewTimer`, `time.Tick`, `time.NewTicker`, `time.AfterFunc`, `context.AfterFunc` | `kernel/wait` | `wait.For(ctx, reason, d)`: ends with the context and must say why it waits |
| `time.Now`, `time.Since`, `time.Until`, `syscall.Gettimeofday`, `syscall.Time` (in product code) | `kernel/clock` | a `clock.Clock` passed in; `clock.NewFake` in tests |
| `clock.Real()` anywhere but a command's `main` | `kernel/clock` | the real clock is chosen once, where the program is wired |
| `os/exec`, `os.StartProcess`, `syscall.StartProcess`, `syscall.ForkExec`, `syscall.Exec` | `kernel/proc` | `proc.Run`: arguments as a list, a stated environment, a timeout. It refuses a shell or an interpreter asked to run text; `proc.Shell` runs a constant script (the type `proc.Script` cannot be made from a variable) or a file of the repository, with a timeout of at most ten minutes |
| `net/http` `Transport`, `RoundTripper`, `DefaultClient`, `DefaultTransport`, `Get`, `Post`, `Head`, `PostForm`, a `Client` by value or literal, its `Timeout`, `Transport`, `CheckRedirect` and `Jar`, any type with a `RoundTrip` method, `net/http/httputil` | `kernel/httpclient` | `httpclient.New(timeout)`: at most five minutes, same-host redirects only (bounded), no loopback, link-local, metadata, private or carrier-grade address unless a named range is allowed, and `Client.HTTPClient()` for a library that needs a `*http.Client`. A `*http.Client` may appear in a signature |
| a `go` statement, `sync.WaitGroup.Go`, `errgroup` (in product code) | `kernel/spawn` | `spawn.Go(ctx, name, fn)`: a name, a context and a captured panic. The `*Task` it returns must be kept: dropping it (a bare call, `defer`, `go`, `_ =`) is refused, and so is blanking the variable that holds it (`t := spawn.Go(...); _ = t`, or a conversion or literal that carries it); `t.Wait()` is a use |
| `panic` (in product code), `recover` | `kernel/invariant` (and `recover` in `kernel/spawn`) | return an error; `invariant.Broken` for a state the code made impossible |
| `os.Getenv`, `LookupEnv`, `Environ`, `ExpandEnv`, `Setenv`, `Unsetenv`, `Clearenv`, the `syscall` forms, and the text `/proc/self/environ` (in product code) | `kernel/config` | the config package |
| `cel.dev/cel-go`, `github.com/google/cel-go`, `cel.dev/expr` | `kernel/expression` | the one expression language, CEL, checked when a rule is saved |

Each helper home pins its exported surface in a test, so nobody adds an escape hatch without changing that test.

The rules match the object a name stands for, found by the type checker, not the text. A function value (`f := time.Sleep`), a method value (`s := t.SkipNow`), a type alias, an embedded struct, `new(T)`, `var c T` and a literal are all refused like a call.

**Never, anywhere.**

- `math/rand`, `unsafe`, `plugin`, `import "C"`, `//go:linkname`, dot imports.
- Any other expression, template or scripting engine: `text/template`, `html/template`, `expr`, `govaluate`, `sprig`, Lua, JavaScript and Starlark interpreters, `gojq`, Open Policy Agent. The repository has one expression language, CEL, in `kernel/expression`. One language, checked when saved.
- `context.WithoutCancel`. Root contexts (`context.Background`, `context.TODO`) outside `package main`, and outside `internal/testlib/cleanup`, which makes the one bounded context a test's cleanup needs (`cleanup.Context`, because the context of a test is cancelled before its cleanups run).
- The text of an error used as data. `err.Error()` (on any error) is allowed only as an argument to the logger (`log/slog`, `log`) or to a testing value's `Error`, `Fatal` or `Log`, returned from the `Error` method of an error type, or stored in a field of an error type. A function that returns it is refused at its own return. An error is never handed to `fmt.Sprint`, `Sprintf`, `Sprintln`, `Fprint`, `Fprintf`, `Fprintln`, `Append`, `Appendf` or `Appendln`: wrap it with `%w` or log it. The tools turn an error into report text through `tools/internal/report`, and tests through `testlib.ErrorText`; nothing else may. Use `errors.Is`, `errors.As` or a typed error.
- `log.Fatal*` and `log.Panic*`, `os.Exit` and `syscall.Exit` outside a `package main`, `runtime.Goexit`, and `recover` outside `kernel/spawn` and `kernel/invariant`.
- Reading the test flags: `flag.Lookup`, `flag.Visit*`, `os.Args` outside `main`, and the text `test.short`, `test.run`, `test.skip`, `test.list`. Methods found by name with `reflect`, and reflection anywhere: the wall suite runs a call table generated from the sqlc output instead.
- An interface that declares `Skip`, `SkipNow`, `Skipf` or `Go`, and a testing value or a `sync.WaitGroup` handed to one: a call through an interface is not seen by the rules that ban the method on its concrete type.
- Suppression directives: `//nolint`, `#nosec`, `//lint:`, `//revive:disable`, `//golangci-lint`, `//go:build ignore`. Only the directive form is refused: a comment that talks about the word is fine.
- `init` functions.
- Package-level variables in product code, and with them any call that runs at start-up. The exact rule: a package-level `var` is refused unless it is a compile-time assertion with no call in it (`var _ T = x`), `errors.New` or `regexp.MustCompile` of a constant, `sync.OnceValue` or `sync.OnceValues` of a function literal, or marked `//go:embed`. `var _ = f()` is refused. An allowed variable may never be assigned, ranged into or have its address taken, in any package or test. Use a constant, a function that returns the value, or a field of a struct passed in. Tests may have package-level variables.
- A `Code generated ... DO NOT EDIT.` header on a file that is not listed as a generator output in `quality/rules.json`.
- Names that carry plan-gating words as whole words (`edition`, `tier`, `entitlement`, `paywall`, `premium`): every feature is available to everyone. The words licence and license are fine; licence scanning is a feature.

**Tests that cannot fail.**

- `t.Skip`, `t.Skipf`, `t.SkipNow` on any `testing` type, and `testing.Short()`. A test that needs a tool fails when the tool is missing (`testlib.NeedTool`). Other methods called `Skip` are fine.
- A `TestMain` that is anything but `os.Exit(m.Run())` as its whole body. A package whose tests print no coverage line fails the coverage gate.
- A `Test` function with no reachable assertion. Its body (including subtest closures that are called, deferred or handed to `t.Run`) must reach `Error`, `Errorf`, `Fatal`, `Fatalf`, `Fail` or `FailNow` on a testing value, directly or through a function of this repository that takes a testing value and whose own body reaches one. A call under a constant-false condition, after a `return` or a `panic`, in a closure that is never called, or in a helper that never fails does not count, and naming a helper (`_ = testlib.X`) is not calling it.
- An assertion guarded by a constant condition does not count, and a local variable that is written once, by its declaration, from a constant condition and never has its address taken is as constant as the condition (`ok := 1 > 2; if ok { t.Fatal() }`). Anything cleverer is beyond the check: a condition computed by a function, a loop or a channel is taken as possibly true.
- A loop over a table with no cases: an empty literal, or a variable that holds one and is never changed. Tables in tests are written one table, one runner; the self-tests of the gates are laid out that way, and `dupl` stays on.

**The shape of the tree.**

- Layers: the kernel never reaches a module, a module never reaches another module, nothing reaches a command, product code never reaches `tools/`, and only test files reach `internal/testlib` (the packages inside `internal/testlib` import one another and their own generated queries). "Reaches" follows the whole chain of imports inside the repository, and the message names the chain.
- Every package sits in a layer named in `quality/rules.json`.
- No Go code in a directory that starts with `_` or `.`, or in `testdata`, and no import of `testdata`.
- One module: no other `go.mod`, no `go.work`, no `replace` or `exclude` in `go.mod`, and no `vendor` directory.
- Build constraints may name only operating systems, architectures, `unix` and `go1.N`. Files are analysed under every platform they build for, so none is invisible, and a file no platform builds is refused.
- Tolerated-list files and settings: baselines, allow-lists, exemptions, ignore files, failures made to pass (`|| true`, `set +e`, `--exit-zero`, `allow_failure`), shell checks switched off.
- The pipeline matches the Makefile: it runs exactly the gates, tests wait for everything, images are pinned by digest, tool versions are exact.

## The judge: a change is judged by the gates of `main`

A change cannot be trusted to judge itself: it could edit the gates, the scripts that run them, or the file that says what a gate is. So the verdict is never the change's own. `scripts/ci/judge.sh` (run as `make judge` against local `main`, and by the pipeline's first step against `origin/main`) does this:

1. It refuses a history it cannot trust: a shallow clone, replace refs, a grafts file, uncommitted changes, a base that is not `main`, or a `main` whose tip is not an ancestor of your change (rebase first).
2. It builds a scratch tree with `git read-tree` and `git checkout-index` (never `git archive`; attributes, filters and line-ending conversion are off). The tree holds the **protected files exactly as `main` has them**, and every other file as your change has it. Refused outright: symlinks and submodules in your files, a second makefile, any dot-file or dot-directory at any depth (the protected ones are the base's own, and no other is permitted), configuration files that tools discover without a dot (`staticcheck.conf`, `go.work`, `gitleaks.toml`), a `go.mod` or `go.sum` anywhere but the root, a directory named `node_modules`, `vendor`, `third_party` or `bin`, and `replace`, `exclude`, `retract` or `godebug` in `go.mod`. No tool walks the tree skipping a directory by its name below the root.
3. It builds the gate tools first, with the `make tools` of `main`, in a tree that holds nothing of your change, with build and module caches of their own: the pinned tools and this repository's own gate tools (`doccheck`, `covercheck`, `protect`) as binaries, which the gates run, so no gate tool is compiled from a cache that tests could have written. It then warms a build cache with `make warm` (everything the gates compile, built from `main` only). Nothing of yours runs yet.
4. It runs the `make check` of `main` in the scratch tree, in a clean environment: `env -i` with a short list of variables, `SHELL` and `MAKEFLAGS` fixed on the command line, and nothing sourced from your change. The run gets a PostgreSQL of its own: the judge starts a throwaway server in a container for the verdict run and another for the change's own run (the last thing that runs the change's code), with a random password and a random loopback port, and removes it when the run ends, on failure and on a signal; a program a test starts through it (`COPY ... TO PROGRAM`) runs inside that container, never on the host, and never meets the developer's own test server. Where there is no container engine (the pipeline) the step's `test-postgres` service is used, which dies with the step's pod. The run gets a build cache of its own, copied from the warm one and thrown away with the run: nothing a run writes to a cache is read by another run. The run is **isolated**: with bubblewrap installed, everything is read-only except the run's own directories and the Go caches, `/tmp` is private, there is no home directory, the tools and the judge's own state are read-only, and every process dies with the run; without it, the run gets a session of its own and its whole process group is killed afterwards, and the tools are built afresh every time, so nothing persistent can be poisoned. In both modes every run's environment carries a token of this judge's own, and after each run (and once more at the end) the judge finds every process that carries it, in whatever session, kills it, and fails with `the change left a process running` (status 1, never 3 or 4). A process that rebuilds its own environment cannot be found that way, so **without a sandbox the judge refuses every outcome that asks for approval** (status 1, `approval outcomes (3 and 4) need the sandbox`): the pipeline image must have bubblewrap, whose process namespace ends every process of the run with the run. A run's output goes to files and is printed by the judge after the run, never streamed from the run's own descriptors, so nothing a run starts holds the judge's output. **The exit status of that run is the verdict, together with the judge's own re-check.** The gates run code of your change (its tests, its generators), so afterwards the judge recomputes from `git ls-tree` of the base what it expected, and checks that every protected file has the base's content and mode, that nothing was added under a protected directory, that no tool changed (by hash), and that the module cache still verifies against `go.sum`; if not, the verdict is a failure. The protected list is read by layout (one `"path",` per line, in the block that starts with `  "protected": [` and ends with `  ]`), and a line that does not have that layout, or a block that does not end, fails the judge, so a list can only be read whole or not at all; a test in `tools/archtest` pins the same layout. The judge keeps what it trusts in its own variables and in a directory the run does not share, never in a file under the run's tree.
5. A change to an existing line of `go.mod` or `go.sum` counts as a protected change, because the gate tools are built from the base's module graph and a swapped dependency could alter one; adding lines does not.
6. If your change touches a protected path (content, mode, a file added or removed, a rename into or out of the set), it also runs your own `make check`, prints what the owner decides on (below), writes `bin/judge-summary.json` and exits with status 3: the owner's approval is required. **What the owner is shown** is computed by the judge from the two Git trees (the base's and the change's), before any code of the change runs, in a scratch bare repository whose own attributes file resets every attribute, so the change's `.gitattributes`, filters and diff drivers are never honoured, and held in the judge's variables, so nothing a run writes can alter it. It is the full content diff of every protected path (mode changes, additions, removals and renames included, `.gitattributes` among them, `go.mod` and `go.sum` when a line of the base was edited), never truncated, with its line count, also written to `bin/judge-owner-view.diff`; every line of `quality/rules.json` the change removed or added; every protected path by name, whatever characters it holds; and the comparison of the gate files, run by the base's comparison tool over fresh checkouts of the two trees made by the judge (not over the directories the runs used), after the change's own run, with the tools verified again after that run. Any change to a gate recipe (the Makefile, the scripts, the pipeline file) is shown verbatim as `gate recipe changed` and is not judged; the sentence `no gate was loosened` is printed only when no protected file differs in anything but this page.

Exit status: 0 pass and nothing protected changed; 1 the verdict failed or the history cannot be trusted; 3 the verdict passed and the owner must approve; 4 the owner must approve **despite** a failing base verdict.

**Status 4** is for a change that extends the protected files and depends on the extension, so the gates of `main` fail on it only because `main` lacks it (two merges would be circular). It is reached only when all of these hold: a protected path changed; the gates of the base ran and failed (a refused input, a changed tool, a rewritten protected file or an unverifiable module cache is a plain failure, status 1); the change's own gates pass (otherwise status 1); and the comparison of the gate files ran. The judge then prints, under a loud banner, every failing gate of the base with the end of its output (which gates failed is taken from the exit statuses the judge itself observed, running the gates the base lists with `make gates` one at a time (the same `GATES` list `make check` runs; a test in `tools/archtest` pins that there is one list), never from anything a run printed), and then the whole owner view above. `bin/judge-summary.json` carries `"approve_despite_failing_base": "yes"` and `"verdict": "fail"`.

**The protected set** is the `protected` list in `quality/rules.json`, read from `main`: the `Makefile`, `scripts/`, `tools/`, `quality/`, `.golangci.yml`, `.launchway/`, `.github/` (a workflow can run anything), `docs/.gitignore`, `docs/.vitepress/`, `docs/package.json`, `docs/package-lock.json` (they feed the publishing workflow), `.gitattributes`, `.gitignore`, `internal/testlib/`, the test files that pin the exported surface of each home, and this page. The `go`, `toolchain` and `tool` lines of `go.mod` and the pinned tool versions in the `Makefile` count too. A test refuses a list the judge could not read, a missing required path, and a test file that pins a surface but is not listed.

`make judge-e2e` (a gate, and a pipeline step of its own) runs the real judge on a fresh clone, with the working tree as `main`: a README change must exit 0, a change to a protected page must exit 3, a change with a failing test must exit 1, and a change that fails a test and hides it (a `-skip` in the Makefile, a new rule home, `* -diff` in `.gitattributes`, a recipe that restores the base's gate files) must exit 4 with every one of those shown in the owner view. It costs four judge runs, a few minutes with a warm cache; the judge's own run of the gates skips it, so the judge never tests itself in a loop. A Makefile that fails to build the gate tools, which would fail every change, fails here first.

`make check` stays the quick feedback while you work; it runs your own gates. It is not the verdict.

### The first merge is the bootstrap

`main` had no judge before this design. The change that introduces it has nothing to be judged by, so the judge says `BOOTSTRAP`, runs the change's own gates and asks for the owner's approval. After that merge, every branch forked before it fails the ancestor check until it is rebased on the new `main`.

### What the build platform must provide

The judge cannot protect the file that runs it, so the trust root sits outside the change. The platform that builds a pull request must:

- take the pipeline file and `scripts/ci/judge.sh` from the **target branch**, not from the change, and run the judge step first;
- check out the full history and fetch the target branch as `origin/main`;
- read the exit status of `scripts/ci/judge.sh` itself: the pipeline calls the script directly. `make judge` is for people; make reports a failing recipe as its own status 2, so it prints the script's real status (0, 1, 3 or 4) as its last line;
- treat exit status 3 (and any change to a protected path) as needing the **owner's approval** before merge, and refuse to merge on any other non-zero status;
- not let the change edit its own approval rules;
- treat status 4 as **never merge automatically**: it needs an explicit approve-despite action by the owner, who is shown the items above (the failing gates, the protected diff, the comparison and the new rules). Status 3 is an approval of a change that passes; status 4 is an approval of a change that the base cannot judge;
- treat nothing but the exit status and your own recomputed diff as evidence: the judge prints what comes from the change only through a sanitiser (control characters made visible, every such line prefixed with `| `, the owner view delimited by a random per-run token), and writes `bin/judge-summary.json` and `bin/judge-owner-view.diff` as its very last action, but a log, a summary or a diff file is for people and can be forged by anything that outlives the judge;
- recompute the protected-path diff itself, mode included, from the two commits, and act on the judge's exit status only: `bin/judge-summary.json` is a convenience for people, not evidence;
- never restore a cache written by a change's run into a judge run or into a run on `main`. The judge itself reads no cache of the pipeline (its step has no `cache` entry) and keeps its own, which only its trusted step writes. What the platform's code does (read in its engine, `cache_scopes.go`, not verified against the installed binary, which is older): a pull-request run reads its own scope and then the default branch's and writes only its own scope (a fork reads only its own); a run on the default branch reads and writes the default scope, and only when the server has told the engine which branch is the default (`SetDefaultBranch`: with no answer no run writes the default scope); a run of another branch or a tag reads its own scope and the default one and writes its own. So a pull request cannot put anything where a run on `main` reads it, provided that default-branch setting is made. The pipeline's keys are exact (`fallback: none`), the `format` step is the one that saves the `go` cache, and the `test` and `judge-test` steps only restore the `tools` cache;
- restrict the network of the run: the judge does **not** close the network, in the sandbox or out of it. The sandbox shares the host's network (the module download and the pinned tool downloads need it), so code of the change can reach anything the host can reach and send anything it can read. This is a known open point: the platform's egress rules are the only limit, and a sandbox with no network (a module cache filled beforehand) is the fix;
- run the judge, and so the change's check, in a sandbox: a separate user or read-only mounts of everything but the run's own directories, a private `/tmp`, read-only caches (a cache the tests can write is a cache they can poison), a control group that is killed afterwards (a process that leaves its session survives the judge's own cleanup), no credentials, and egress limited to the module proxy. The tests of a change are code that runs there; the judge can check what they left behind but not what they read or sent. `scripts/ci/judge.sh` uses bubblewrap when it finds it and says so on its first line.

Every dot-file and dot-directory of the repository is named by a protected path, because the judge refuses any other one (a tool or a workflow could discover it) and the judge of `main` would then refuse every change. A test in `arch` (`unprotectedDotPaths`, with refusing fixtures) fails in the check of the change that adds a dot-path no protected path names, so the problem is found in that change and not afterwards on `main`.

Everything that remains possible from inside a change is a change to a protected path, and each of those needs the owner.

### The Go toolchain

Every gate runs with the exact Go release `go.mod` names, never the Go the host happens to have: `scripts/ci/toolchain.sh` reads the `go` line (which must be an exact release, `go X.Y.Z`) and the Makefile, `scripts/ci/go-env.sh` and the judge export it as `GOTOOLCHAIN` for every go command, tool builds, `go-licenses` and the judge's runs included. `make tools` fails first, with the reason, when that toolchain cannot be run.

The judge does not take the toolchain from the change. The release is the one the rules revision (`main`, never the change) names; if the host's Go is another release, the judge fetches that release in a trusted step into a private module cache (Go checks it against its checksum database), copies the toolchain tree into its own state directory, mounts it read-only in the sandbox and runs every command with `GOTOOLCHAIN=local` (`toolchain.sh print` answers `local` under the judge), so no run starts a toolchain from the module cache, which a run can write. It requires `go env GOVERSION` to equal the release `main` names and fails otherwise. Before any run it records a hash of every executable and tool binary of the copy and a manifest (name, size, mode) of the rest, and after each run it checks them: a difference fails the judge. Without a sandbox the copy is writable by the change's own code (same user), so the check is what protects: `TestJudgeToolchainCannotBeOverwrittenByTheChange`. A change that edits the `go` or `toolchain` lines is judged with `main`'s toolchain and needs the owner (a lower line passes the gates; a higher one cannot build and fails).

The pinned tools are installed under a name that includes the toolchain, so a tool built by another Go is never reused (go-licenses finds the standard library through the Go it was built with). `TestToolchainIsTheOneGoModNames` (in `tools/archtest`, gate `arch`) fails when the running toolchain is not the one `go.mod` names, and `TestStepImageIsBuiltOnTheToolchainGoModNames` when the step image's base is another release or not pinned by digest. Raising the release is a protected change: a release that `govulncheck` reports as vulnerable in its standard library fails the `dependencies` step until `go.mod` names the fixed one.

### What the judge runs after code of the change has run

Everything the judge executes after a run, and where it lives. Nothing is trusted because of where it is: each one is read-only to the run or checked after it.

| Executable | Where it is | How it is protected |
|---|---|---|
| `go` and its tool binaries | the judge's own copy of main's release, in its state directory | read-only in the sandbox; hashed before the runs and checked after each one; `GOTOOLCHAIN=local` everywhere |
| the gate tools (`bin/tools`) | the judge's tool store, built from main before any run | read-only in the sandbox; a manifest of every file is compared before and after the runs |
| module sources | the module cache, writable to the run | `go mod verify` against `go.sum` before and after; no binary is run from it |
| build outputs | the run's own `GOCACHE` | the judge never runs anything from it; only the run's own commands do |
| `PATH` entries | the toolchain copy, `/usr/local/bin`, `/usr/bin`, `/bin` | the first read-only as above; the others are the host's and read-only in the sandbox |
| the repository's scripts | the verdict tree, protected files taken from main | run by the run's own commands inside the sandbox; the judge runs none of them afterwards |
| `$TMPDIR`, `$HOME` | per-run, private | not on `PATH`; nothing from them is executed by the judge |

Without a sandbox none of this is read-only (the run is the same user), so only the checks remain, the judge refuses the approval outcomes, and a protected change is judged by the maintainer on a machine with a sandbox: running `sh scripts/ci/judge.sh refs/heads/main` there is a required step before the administrator bypass merges a protected change.

### Running on the platform

`.launchway/pipeline.yaml` is written in the syntax the platform accepts today (`launchway validate` reports nothing). What the platform cannot say yet, and what the pipeline uses instead, is listed in [what the pipeline needs that the platform does not express yet](platform-gaps.md). The two that matter for the judge: the judge step runs the target branch's copy of `scripts/ci/judge.sh`, and without a sandbox in the step's pod the judge refuses the outcomes that ask for approval (status 3 and 4 become status 1), so a protected change shows a red `kernel/judge` check and is merged by the owner's administrator bypass, with a recorded reason, after reading the diff of the protected paths.

#### Hosting-side settings

Set these on the repository that hosts the kernel (the names of the checks are `kernel/<step>`, `kernel` being the pipeline's name):

1. Make `main` a protected branch.
2. Merge rules for `main`: required checks `kernel/judge`, `kernel/format`, `kernel/generated`, `kernel/architecture`, `kernel/lint`, `kernel/shell`, `kernel/docs`, `kernel/dependencies`, `kernel/secrets`, `kernel/judge-test`, `kernel/test`; one required approval, from the operator role at least; no self-approval; the head must be up to date; resolved threads; dismiss stale approvals on a new push; no merge queue needed.
3. Leave the pipeline's `on.pull_request` in place and make sure the pipeline of the default branch has it: a pull request runs the default branch's pipeline, so a change cannot rewrite its own checks.
4. Administrator bypass allowed for the owner only, and for no one else: it is the approval path for protected changes (status 3 and 4).
5. Cache policy: the platform's default scoping (a pull request writes only its own scope) is what the judge relies on; do not widen it.
6. Give the runner's checkout an `origin` remote it can read, and the network egress of the steps only to the module proxy and the tool sources.

## Later

- The test step will be split into shards when the suite is large enough to need it. Each shard runs a fixed set of packages and a test checks that every package is in exactly one shard.

Every gate has a test that proves it refuses a violating fixture (`tools/archtest`, `tools/protect`, `tools/covercheck`, `tools/doccheck`, `tools/gates`). The tools are pinned to exact versions in the `Makefile` and installed into `bin/tools` from checksum-verified sources.
