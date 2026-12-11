# The gates

`make check` runs every gate in turn and prints how long each took. Each gate is one make target, and the pipeline calls the same targets. Every gate blocks: there is no baseline, no allow-list, no suppression comment and no switch that turns a gate off. A gate that is wrong is fixed for everyone, in `quality/rules.json` or in its tool.

| Gate | What it refuses |
|---|---|
| `fmt` | code that `gofmt` or `goimports` would change |
| `vet` | anything `go vet` reports |
| `tidy` | a `go.mod` or `go.sum` that `go mod tidy` would change |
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
| `time.Now`, `time.Since`, `time.Until`, `syscall.Gettimeofday`, `syscall.Time` (in product code) | `kernel/clock` | a `clock.Clock` passed in; `clock.NewFake` in tests |
| `clock.Real()` anywhere but a command's `main` | `kernel/clock` | the real clock is chosen once, where the program is wired |
| `os/exec`, `os.StartProcess`, `syscall.StartProcess`, `syscall.ForkExec`, `syscall.Exec` | `kernel/proc` | `proc.Run`: arguments as a list, a stated environment, a timeout. It refuses a shell or an interpreter asked to run text; `proc.Shell` runs a constant script (the type `proc.Script` cannot be made from a variable) or a file of the repository, with a timeout of at most ten minutes |
| `net/http` `Transport`, `RoundTripper`, `DefaultClient`, `DefaultTransport`, `Get`, `Post`, `Head`, `PostForm`, a `Client` by value or literal, its `Timeout`, `Transport`, `CheckRedirect` and `Jar`, any type with a `RoundTrip` method, `net/http/httputil` | `kernel/httpclient` | `httpclient.New(timeout)`: at most five minutes, same-host redirects only (bounded), no loopback, link-local, metadata, private or carrier-grade address unless a named range is allowed, and `Client.HTTPClient()` for a library that needs a `*http.Client`. A `*http.Client` may appear in a signature |
| a `go` statement, `sync.WaitGroup.Go`, `errgroup` (in product code) | `kernel/spawn` | `spawn.Go(ctx, name, fn)`: a name, a context and a captured panic. The `*Task` it returns must be kept: dropping it (a bare call, `defer`, `go`, `_ =`) is refused |
| `panic` (in product code), `recover` | `kernel/invariant` (and `recover` in `kernel/spawn`) | return an error; `invariant.Broken` for a state the code made impossible |
| `os.Getenv`, `LookupEnv`, `Environ`, `ExpandEnv`, `Setenv`, `Unsetenv`, `Clearenv`, the `syscall` forms, and the text `/proc/self/environ` (in product code) | `kernel/config` | the config package |
| `cel.dev/cel-go`, `github.com/google/cel-go`, `cel.dev/expr` | `kernel/expression` | the one expression language, CEL, checked when a rule is saved |

Each helper home pins its exported surface in a test, so nobody adds an escape hatch without changing that test.

The rules match the object a name stands for, found by the type checker, not the text. A function value (`f := time.Sleep`), a method value (`s := t.SkipNow`), a type alias, an embedded struct, `new(T)`, `var c T` and a literal are all refused like a call.

**Never, anywhere.**

- `math/rand`, `unsafe`, `plugin`, `import "C"`, `//go:linkname`, dot imports.
- Any other expression, template or scripting engine: `text/template`, `html/template`, `expr`, `govaluate`, `sprig`, Lua, JavaScript and Starlark interpreters, `gojq`, Open Policy Agent. The repository has one expression language, CEL, in `kernel/expression`. One language, checked when saved.
- `context.WithoutCancel`. Root contexts (`context.Background`, `context.TODO`) outside `package main`.
- The text of an error used as data. `err.Error()` (on any error) is allowed only as an argument to the logger (`log/slog`, `log`) or to a testing value's `Error`, `Fatal` or `Log`, returned from the `Error` method of an error type, or stored in a field of an error type. A function that returns it is refused at its own return. An error is never handed to `fmt.Sprint`, `Sprintf`, `Sprintln`, `Fprint`, `Fprintf`, `Fprintln`, `Append`, `Appendf` or `Appendln`: wrap it with `%w` or log it. The tools turn an error into report text through `tools/internal/report`, and tests through `testlib.ErrorText`; nothing else may. Use `errors.Is`, `errors.As` or a typed error.
- `log.Fatal*` and `log.Panic*`, `os.Exit` and `syscall.Exit` outside a `package main`, `runtime.Goexit`, and `recover` outside `kernel/spawn` and `kernel/invariant`.
- Reading the test flags: `flag.Lookup`, `flag.Visit*`, `os.Args` outside `main`, and the text `test.short`, `test.run`, `test.skip`, `test.list`. Methods found by name with `reflect`.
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
- A loop over a table with no cases: an empty literal, or a variable that holds one and is never changed. Tables in tests are written one table, one runner; the self-tests of the gates are laid out that way, and `dupl` stays on.

**The shape of the tree.**

- Layers: the kernel never reaches a module, a module never reaches another module, nothing reaches a command, product code never reaches `tools/`, and only test files reach `internal/testlib`. "Reaches" follows the whole chain of imports inside the repository, and the message names the chain.
- Every package sits in a layer named in `quality/rules.json`.
- No Go code in a directory that starts with `_` or `.`, or in `testdata`, and no import of `testdata`.
- One module: no other `go.mod`, no `go.work`, no `replace` or `exclude` in `go.mod`, and no `vendor` directory.
- Build constraints may name only operating systems, architectures, `unix` and `go1.N`. Files are analysed under every platform they build for, so none is invisible, and a file no platform builds is refused.
- Tolerated-list files and settings: baselines, allow-lists, exemptions, ignore files, failures made to pass (`|| true`, `set +e`, `--exit-zero`, `allow_failure`), shell checks switched off.
- The pipeline matches the Makefile: it runs exactly the gates, tests wait for everything, images are pinned by digest, tool versions are exact.

## The judge: a change is judged by the gates of `main`

A change cannot be trusted to judge itself: it could edit the gates, the scripts that run them, or the file that says what a gate is. So the verdict is never the change's own. `scripts/ci/judge.sh` (run as `make judge` against local `main`, and by the pipeline's first step against `origin/main`) does this:

1. It refuses a history it cannot trust: a shallow clone, replace refs, a grafts file, uncommitted changes, a base that is not `main`, or a `main` whose tip is not an ancestor of your change (rebase first).
2. It builds a scratch tree with `git read-tree` and `git checkout-index` (never `git archive`; attributes, filters and line-ending conversion are off). The tree holds the **protected files exactly as `main` has them**, and every other file as your change has it. Symlinks and submodules in your files, a second makefile, and a dot-file at the root that no protected path names are refused.
3. It runs the `make check` of `main` in that tree, in a clean environment: `env -i` with a short list of variables, `SHELL` and `MAKEFLAGS` fixed on the command line, and nothing sourced from your change. **That result is the verdict.** The gates run code of your change (its tests, its generators), so afterwards the judge checks that every protected file is still the base's and that nothing was added under a protected directory; if not, the verdict is a failure.
4. If your change touches a protected path, it also runs your own `make check`, prints a comparison of what was loosened (information only, never the verdict), lists the protected paths you changed, writes `bin/judge-summary.json` and exits with status 3: the owner's approval is required.

Exit status: 0 pass and nothing protected changed; 1 the verdict failed or the history cannot be trusted; 3 the verdict passed and the owner must approve.

**The protected set** is the `protected` list in `quality/rules.json`, read from `main`: the `Makefile`, `scripts/`, `tools/`, `quality/`, `.golangci.yml`, `.launchway/`, `.gitattributes`, `.gitignore`, `internal/testlib/`, the test files that pin the exported surface of each home, and this page. The `go`, `toolchain` and `tool` lines of `go.mod` and the pinned tool versions in the `Makefile` count too. A test refuses a list the judge could not read, a missing required path, and a test file that pins a surface but is not listed.

`make check` stays the quick feedback while you work; it runs your own gates. It is not the verdict.

### The first merge is the bootstrap

`main` had no judge before this design. The change that introduces it has nothing to be judged by, so the judge says `BOOTSTRAP`, runs the change's own gates and asks for the owner's approval. After that merge, every branch forked before it fails the ancestor check until it is rebased on the new `main`.

### What the build platform must provide

The judge cannot protect the file that runs it, so the trust root sits outside the change. The platform that builds a pull request must:

- take the pipeline file and `scripts/ci/judge.sh` from the **target branch**, not from the change, and run the judge step first;
- check out the full history and fetch the target branch as `origin/main`;
- treat exit status 3 (and any change to a protected path) as needing the **owner's approval** before merge, and refuse to merge on any other non-zero status;
- not let the change edit its own approval rules;
- run the judge in a pod that holds no credentials and reaches only the module proxy: the tests of a change are code that runs there, and the judge can check what they left behind but not what they read or sent.

Everything that remains possible from inside a change is a change to a protected path, and each of those needs the owner.

## Later

- The test step will be split into shards when the suite is large enough to need it. Each shard runs a fixed set of packages and a test checks that every package is in exactly one shard.

Every gate has a test that proves it refuses a violating fixture (`tools/archtest`, `tools/protect`, `tools/covercheck`, `tools/doccheck`, `tools/gates`). The tools are pinned to exact versions in the `Makefile` and installed into `bin/tools` from checksum-verified sources.
