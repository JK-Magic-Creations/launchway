# The gates

`make check` runs every gate in turn and prints how long each took. Each gate is one make target, and the pipeline calls the same targets. Every gate blocks: there is no baseline, no allow-list, no suppression comment and no switch that turns a gate off. A gate that is wrong is fixed for everyone, in `quality/rules.json` or in its tool.

| Gate | What it refuses |
|---|---|
| `fmt` | code that `gofmt` or `goimports` would change |
| `vet` | anything `go vet` reports |
| `tidy` | a `go.mod` or `go.sum` that `go mod tidy` would change |
| `protect` | any loosening of the gate files compared with `main` (see below) |
| `arch` | the import rules, the banned things, the shape of the tree, tolerated-list files, a pipeline that differs from the make targets |
| `lint` | anything the strict `golangci-lint` configuration reports |
| `lint-shell` | anything `shellcheck` reports in any script |
| `docs` | a broken relative link or a misspelling in the Markdown |
| `vulncheck` | a reachable known vulnerability in the code or its dependencies |
| `licenses` | a dependency whose licence is not on the list in `quality/rules.json` |
| `secrets` | a secret anywhere in the Git history, on any branch |
| `test` | a failing test under the race detector, or a package below the coverage floor of `quality/rules.json` (80%) |

`tools/archtest` runs once, in `arch`; `test` runs everything else.

## What `arch` refuses, and what to do instead

The rules are in `quality/rules.json`, each with a reason and the thing to use instead. The message of a refusal says both.

**One place for each dangerous thing.** A *home* is one exact package, not a tree. The homes are importable from `modules/`.

| Refused everywhere except the home | Home | Use |
|---|---|---|
| `time.Sleep`, `time.After`, `time.NewTimer`, `time.Tick`, `time.NewTicker`, `time.AfterFunc`, `context.AfterFunc` | `kernel/wait` | `wait.For(ctx, reason, d)`: ends with the context and must say why it waits |
| `time.Now`, `time.Since`, `time.Until` (in product code) | `kernel/clock` | a `clock.Clock` passed in; `clock.Real()` in `main`, `clock.NewFake` in tests |
| `os/exec`, `os.StartProcess`, `syscall.ForkExec`, `syscall.Exec` | `kernel/proc` | `proc.Run`: arguments as a list, a stated environment, a timeout |
| `net/http` `Client`, `Transport`, `DefaultClient`, `DefaultTransport`, `Get`, `Post`, `Head`, `PostForm` | `kernel/httpclient` | `httpclient.New(timeout)`: every request takes a context |
| a `go` statement, `sync.WaitGroup.Go`, `errgroup` (in product code) | `kernel/spawn` | `spawn.Go(ctx, name, fn)`: a name, a context and a captured panic |
| `panic` (in product code) | `kernel/invariant` | return an error; `invariant.Broken` for a state the code made impossible |
| `os.Getenv`, `LookupEnv`, `Environ`, `ExpandEnv`, `Setenv`, `Unsetenv`, `syscall.Getenv`, `syscall.Environ` (in product code) | `kernel/config` | the config package |
| `github.com/google/cel-go`, `cel.dev/expr` | `kernel/expression` | the one expression language, CEL, checked when a rule is saved |

Each helper home pins its exported surface in a test, so nobody adds an escape hatch without changing that test.

The rules match the object a name stands for, found by the type checker, not the text. A function value (`f := time.Sleep`), a method value (`s := t.SkipNow`), a type alias, an embedded struct, `new(T)`, `var c T` and a literal are all refused like a call.

**Never, anywhere.**

- `math/rand`, `unsafe`, `plugin`, `import "C"`, `//go:linkname`, dot imports.
- Any other expression, template or scripting engine: `text/template`, `html/template`, `expr`, `govaluate`, `sprig`, Lua, JavaScript and Starlark interpreters, `gojq`, Open Policy Agent. The repository has one expression language, CEL, in `kernel/expression`. One language, checked when saved.
- `context.WithoutCancel`. Root contexts (`context.Background`, `context.TODO`) outside `package main`.
- Matching on the text of an error: `err.Error()` stored or passed to `strings`, `regexp` or `bytes` functions or compared, and `fmt.Sprint`/`Sprintf("%v" or "%s")` of an error used the same way. Use `errors.Is`, `errors.As` or a typed error.
- Suppression directives: `//nolint`, `#nosec`, `//lint:`, `//revive:disable`, `//golangci-lint`, `//go:build ignore`. Only the directive form is refused: a comment that talks about the word is fine.
- `init` functions.
- Package-level variables in product code. The exact rule: a package-level `var` is refused unless it is a compile-time assertion (`var _ T = x`), an error made by one `errors.New` call, or marked `//go:embed`. Use a constant, a function that returns the value, or a field of a struct passed in. Tests may have package-level variables.
- A `Code generated ... DO NOT EDIT.` header on a file that is not listed as a generator output in `quality/rules.json`.
- Names that carry plan-gating words as whole words (`edition`, `tier`, `entitlement`, `paywall`, `premium`): every feature is available to everyone. The words licence and license are fine; licence scanning is a feature.

**Tests that cannot fail.**

- `t.Skip`, `t.Skipf`, `t.SkipNow` on any `testing` type, and `testing.Short()`. A test that needs a tool fails when the tool is missing (`testlib.NeedTool`). Other methods called `Skip` are fine.
- A `TestMain` that calls `os.Exit` with anything but `m.Run()`.
- A `Test` function with no assertion. The rule: its body (including subtest closures) must call `Error`, `Errorf`, `Fatal`, `Fatalf`, `Fail` or `FailNow` on a testing value, call a function that takes a `testing.TB` or a `*testing.T` (a helper), or call anything from `internal/testlib`. It does not check that the helper really asserts.

**The shape of the tree.**

- Layers: the kernel never reaches a module, a module never reaches another module, nothing reaches a command, product code never reaches `tools/`, and only test files reach `internal/testlib`. "Reaches" follows the whole chain of imports inside the repository, and the message names the chain.
- Every package sits in a layer named in `quality/rules.json`.
- No Go code in a directory that starts with `_` or `.`, or in `testdata`, and no import of `testdata`.
- One module: no other `go.mod`, no `go.work`, no `replace` or `exclude` in `go.mod`.
- Build constraints may name only operating systems, architectures, `unix` and `go1.N`. Files are analysed under every platform they build for, so none is invisible, and a file no platform builds is refused.
- Tolerated-list files and settings: baselines, allow-lists, exemptions, ignore files, failures made to pass (`|| true`, `set +e`, `--exit-zero`, `allow_failure`), shell checks switched off.
- The pipeline matches the Makefile: it runs exactly the gates, tests wait for everything, images are pinned by digest, tool versions are exact.

## `protect`: the gate files only get stricter

`protect` compares `quality/rules.json`, `.golangci.yml`, the `Makefile`, `scripts/`, `.launchway/pipeline.yaml` and the judge itself with the merge base of your change and `main` (`origin/main` when it exists). Nothing can change which; there is no environment variable. The judge is built from the base revision in a directory of its own, so a change cannot weaken the code that judges it.

Allowed: adding rules, targets, linters, gates and steps; narrowing a home; making a limit stricter (a lower complexity limit, a higher coverage floor).

Refused, with a message that names it: a rule or target removed; a home, a licence or a layer added; a scope narrowed; a linter, formatter, analyzer or `revive` rule turned off; a limit raised; a flag such as `-race` or a tool dropped from a recipe or script; a recipe made to ignore failure (a `-` prefix, `@echo` in place of the command, `|| true`, `set +e`, `--exit-zero`, `.IGNORE`, `MAKEFLAGS`); an environment override such as `${NAME:-default}`; a gate removed; a pipeline step removed or running fewer targets; a key outside the permitted lists (`when`, `if`, `branches` and the like on a step).

`.golangci.yml` has a closed schema: every linter and setting is listed, unknown keys are refused, generated files and tests are linted.

The pipeline compares with `main`, which it reads as `origin/main`, so its checkout needs the full history and that branch. The one change that introduces the judge is not compared, because there is nothing to hold it to.

## Later

- The test step will be split into shards when the suite is large enough to need it. Each shard runs a fixed set of packages and a test checks that every package is in exactly one shard.

Every gate has a test that proves it refuses a violating fixture (`tools/archtest`, `tools/protect`, `tools/covercheck`, `tools/doccheck`, `tools/gates`). The tools are pinned to exact versions in the `Makefile` and installed into `bin/tools` from checksum-verified sources.
