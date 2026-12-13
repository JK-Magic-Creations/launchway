---
title: "Rules"
level: reference
status: exists
question: "Which constructs does the arch gate ban, and where may each be used?"
---

# Rules

**Question.** Which constructs does the arch gate ban, and where may each be used?

**Up:** [Layers and import rules](layers.md)

Source: `quality/rules.json`, read by `tools/archtest` (`rules_test.go`). The file is a protected path. The reader refuses an unknown key (`DisallowUnknownFields`), an unknown kind, and any key that tolerates a finding.

## Top-level keys

| Key | Value | Read by |
|---|---|---|
| `coverage_floor` | 80 | `tools/covercheck` (gate `test`) |
| `licenses` | `Apache-2.0`, `BSD-2-Clause`, `BSD-3-Clause`, `MIT`, `ISC`, `MPL-2.0`, `Unlicense`, `0BSD` | `scripts/security/licenses.sh` |
| `layers` | `kernel`, `modules`, `cmd`, `tools`, `internal/testlib` | `layerFindings` in `tools/archtest/imports_test.go` |
| `protected` | the paths of [the protected set](gates/judge-threat-model.md#the-protected-set) | `scripts/ci/judge.sh`, `tools/protect` |
| `bans` | the table below | `tools/archtest/bans_test.go` |
| `migrations` | `scope_column`, `unscoped_indexes`, `kernel_statements`, `query_dirs`, `global_tables` | `tools/migcheck` |

## Bans

Each row of `bans` in `quality/rules.json`. The arch gate reads the file and refuses a use of a target in any file the rule covers; see [Architecture tests](gates/archtest.md#ban-scan-scantree-banfindings).

| Column | Meaning |
|---|---|
| Id | The rule's name, shown in each finding as `[id]`. |
| Kind | The checker that applies the rule. |
| Scope | `all` covers every Go file, `code` covers files that are not tests, `tests` covers test files. |
| Targets | What the checker looks for: an object key such as `time.Sleep`, an import path, a word, or a package. |
| Home | The packages where the rule does not apply. One entry is one package, never a tree. |
| Reason | Why it is refused. |
| Use | What to write instead. |

| Id | Kind | Scope | Targets | Home | Reason | Use |
|---|---|---|---|---|---|---|
| `sleep` | `ref` | all | `time.Sleep`, `syscall.Nanosleep` | `kernel/wait` | a bare sleep cannot be canceled and hides a missing event | wait.For in kernel/wait, which takes a context and a reason |
| `timers` | `ref` | all | `time.After`, `time.NewTimer`, `time.Tick`, `time.NewTicker`, `time.AfterFunc`, `context.AfterFunc` | `kernel/wait` | a timer made by hand leaks, cannot be named and is a second way to wait | wait.For in kernel/wait |
| `clock` | `ref` | code | `time.Now`, `time.Since`, `time.Until`, `syscall.Gettimeofday`, `syscall.Time` | `kernel/clock` | code that reads the machine clock directly cannot be tested without waiting | a clock.Clock passed in; clock.Real() in main, clock.NewFake in tests |
| `random` | `import` | all | `math/rand` | none | predictable numbers are a security fault waiting for a use | crypto/rand, or the identifier package once it exists |
| `process` | `import` | code | `os/exec` | `kernel/proc`, `internal/testlib` | starting a process needs one reviewed place for arguments, environment, limits and cancellation | proc.Run in kernel/proc |
| `process-start` | `ref` | all | `os.StartProcess`, `syscall.ForkExec`, `syscall.Exec`, `syscall.StartProcess` | none | a process started below os/exec skips every limit the runner sets | proc.Run in kernel/proc |
| `http-default` | `ref` | all | `net/http.DefaultClient`, `net/http.DefaultTransport`, `net/http.Get`, `net/http.Head`, `net/http.Post`, `net/http.PostForm` | `kernel/httpclient` | the default client has no timeout and no egress rules | the client from kernel/`httpclient` |
| `http-client` | `httpclient` | all | `net/http.Client` | `kernel/httpclient` | a hand-made client forgets timeouts, redirect limits and egress rules; its Timeout, Transport, CheckRedirect and Jar are the home's to set | the *http.Client that kernel/`httpclient` hands out (Client.HTTPClient); a *http.Client may appear in a signature |
| `environment` | `ref` | code | `os.Getenv`, `os.LookupEnv`, `os.Environ`, `os.ExpandEnv`, `os.Setenv`, `os.Unsetenv`, `syscall.Getenv`, `syscall.Environ`, `os.Clearenv`, `syscall.Setenv`, `syscall.Unsetenv`, `syscall.Clearenv` | `internal/testlib` | configuration read from or written to the environment cannot be listed, typed or audited | a typed configuration value handed in by the server's wiring; there is no configuration package yet |
| `root-context` | `ref` | code | `context.Background`, `context.TODO` | `internal/testlib/cleanup` | a fresh root context drops cancellation, deadlines and the Organization | the context passed in; only package main makes a root, and the test helpers make the bounded one a cleanup needs (internal/testlib/cleanup) |
| `context-detach` | `ref` | all | `context.WithoutCancel` | none | a detached context outlives the request that owns it and drops its deadline | spawn.Go in kernel/spawn with a context of its own |
| `error-text` | `errtext` | all | none | `tools/internal/report`, `internal/testlib` | the text of an error is not a contract and changes with a library upgrade; an error flattened into text loses its type and its chain | errors.Is, errors.As or a typed error; wrap with %w; log with the structured logger; error text only as a logger argument, in an Error method of an error type, or in a field of one |
| `goroutine` | `gostmt` | code | none | `kernel/spawn` | background work must have a context, a name and a panic handler | spawn.Go in kernel/spawn |
| `waitgroup-go` | `ref` | code | `sync.WaitGroup.Go` | `kernel/spawn` | a goroutine started this way has no name and no panic handler | spawn.Go in kernel/spawn |
| `errgroup` | `import` | code | `golang.org/x/sync/errgroup` | `kernel/spawn` | a second way to start goroutines, with no name and no panic handler | spawn.Go in kernel/spawn |
| `sql-text` | `sqltext` | all | none | `kernel/data` | SQL written in Go is checked by nothing until it runs, and cannot be reviewed as SQL (second layer: the driver cannot be imported outside the data layer) | a query in a .sql file beside the package, generated into typed Go by sqlc (make generate); a schema change goes in a migration |
| `database-driver` | `import` | all | `github.com/jackc`, `database/sql`, `github.com/lib/pq`, `github.com/jmoiron/sqlx`, `github.com/go-sql-driver`, `github.com/mattn/go-sqlite3`, `modernc.org/sqlite`, `gorm.io`, `entgo.io`, `github.com/uptrace/bun`, `github.com/doug-martin/goqu`, `github.com/Masterminds/squirrel` | `kernel/data`, `internal/testlib` | code that holds a driver handle can open a connection, a transaction or a bulk copy outside the data layer's one door, and skip its limits, its login check and the Organization binding | the handle Pool.InTx gives (data.`DBTX`) and queries generated by sqlc; only files sqlc writes may import the driver, and the test helpers |
| `driver-paths` | `importonly` | all | `github.com/jackc`, `database/sql`, `github.com/lib/pq` | `kernel/data`, `internal/testlib` | even where the driver may be used, only the paths listed here may be: a lower-level package (the wire protocol, an old major version, a wrapper) bypasses the checked handle | pgx v5 and its pgconn, pgxpool and pgtype packages; ask for a reviewed helper in the data layer for anything else |
| `statement-call` | `stmtcall` | all | none | `kernel/data`, `internal/testlib` | a call that runs a statement (Exec, Query, QueryRow, a batch, a copy, a prepare), on the handle or on anything it satisfies (an interface, a type parameter, an embedding, a method value), is how a hand-written text reaches the database | a query in a .sql file, generated into typed Go by sqlc (make generate); only generated code runs statements |
| `reflection` | `reflectcall` | all | none | none | reflection reaches a method or a field by a name worked out at run time, so a statement-running method can be called without its name appearing in the code; the wall suite runs a generated call table (tools/`walltable`) instead | call the method directly; if a kernel package truly needs reflection, add its directory to this rule's home with the reason in review |
| `unbound-transaction` | `unboundopt` | all | none | `kernel/data`, `kernel/tenancy/internal/core`, `internal/testlib`, `tools/migcheck` | a transaction with no Organization binding runs with no check before its commit; only the data layer (its migration runner), the migration check (a build tool that reads the system catalog) and the test helpers may ask for one; the tenancy part asks for one only to read the table of Organizations, which is installation-wide, in the few operations it names Global | go through the tenancy part, which binds the transaction to an Organization and sets the check |
| `door-context` | `closurectx` | all | `//kernel/tenancy.InOrg`, `//kernel/tenancy/admin.Global`, `//kernel/tenancy/admin.ReadGlobal`, `//kernel/tenancy/admin.Housekeep` | none | a function given to a door runs while its transaction holds a connection; a call inside it that uses the caller's context or a fresh one is not seen as nested and takes a second connection, and callers that all do it can hold every connection of the pool and wait for each other | use the context the door gives the function, and nothing else, for every call inside it; take a value out of the function instead of a context in |
| `wall-tested` | `walltested` | code | `kernel/module.Migrations`, `internal/testlib/wall.Run`, `internal/testlib/wall.Module` | `internal/testlib/wall/leaky` | a module that registers tables without a test of the wall has tables nobody proved can neither be seen nor changed from another Organization; the suite finds the tables by itself and runs the module's generated call table, which must be given as exactly `PACKAGEcalls.Calls()` for the package, so the test is a few lines | add a Test function to the package whose top-level statement is `wall.Run` with the module's migrations, its New, a Seed and Calls: `PACKAGEcalls.Calls()` |
| `tenancy-admin` | `kernelimport` | all | `kernel/tenancy/admin` | `kernel/tenancy`, `kernel/tenancy/admin`, `internal/testlib`, `internal/testlib/wall`, `internal/testlib/wall/example` | the admin part of tenancy can name any Organization: look one up, open it, change its state, list them all, set its limits, sweep its rows, do work bound to none. A module that could import it could act on an Organization it never received. Only the request path (api, access), the jobs part, the server's wiring and the test helpers may; a Scope reaches a module only from them | take the tenancy.Scope the kernel gave you as a parameter and pass it to tenancy.InOrg |
| `global-work` | `ref` | all | `//kernel/tenancy/admin.Global`, `//kernel/tenancy/admin.ReadGlobal`, `//kernel/tenancy/admin.Housekeep` | `kernel/tenancy`, `kernel/tenancy/admin`, `kernel/jobs/operate`, `internal/testlib`, `internal/testlib/wall` | global work runs bound to no Organization and can reach the table of Organizations and the system catalog, so only the few kernel operations that belong to the installation as a whole may use it: the tenancy part itself, the jobs part (which schedules the deletion sweep) and the server's wiring | tenancy.InOrg with the Scope of the Organization the work is for |
| `actor-context` | `ref` | all | `//kernel/records/entry.WithActor`, `//kernel/records/entry.WithCall` | `kernel/jobs/operate`, `internal/testlib/actortest`; tests only: `kernel/records`, `kernel/records/entry`, `kernel/tenancy` | who is acting and which request is served are put in the context by the part that authenticated them, and every entry of the ledger is written in that name; the test helper can be imported by test files only | take the context the authenticating part made; a test takes one from `internal/testlib/actortest` |
| `records-kinds` | `conversion` | code | `//kernel/records/entry.Kind` | `kernel/records` | a kind of entry made from text at run time is one nobody declared or explained | a constant of type entry.Kind declared in the part's own registry |
| `scope-from-context` | `ref` | all | `//kernel/tenancy.OrganizationIDFromContext` | `kernel/tenancy`, `internal/testlib` | the context carries the Organization's id for logs and audit, set by whoever called; authorization that read it from there would act for whatever Organization a caller wrote into the context | take the tenancy.Scope the work is for as a parameter; only logging and the audit trail read the id from the context |
| `embedded-sql` | `embedsql` | code | none | `kernel/data`, `kernel/data/setup`, `internal/testlib` | SQL the program runs is a generated query or a migration; a script embedded anywhere else is a statement nothing checks | a query in the queries directory of the package (sqlc), or a migration in migrations/ |
| `nolint` | `comment` | all | `//nolint` | none | a suppression hides a finding instead of fixing it | fix the code, or fix the rule for everyone |
| `nosec` | `comment` | all | `#nosec` | none | a suppression hides a finding instead of fixing it | fix the code, or fix the rule for everyone |
| `lint-directive` | `comment` | all | `//revive:disable`, `//lint:`, `//golangci-lint` | none | a suppression hides a finding instead of fixing it | fix the code, or fix the rule for everyone |
| `build-ignore` | `comment` | all | `//go:build ignore`, `// +build ignore` | none | a file excluded from every build is code no gate ever sees | delete the file |
| `linkname` | `comment` | all | `//go:linkname` | none | linkname reaches into another package's private names and breaks without warning | use the package's exported API |
| `unsafe` | `import` | all | `unsafe`, `plugin`, `C` | none | unsafe memory access, plugins and cgo escape the checks the compiler and the scanners make | a safe standard library API |
| `generated-header` | `generated` | all | `internal/testlib/fixture/fixturedb/admin.sql.go`, `internal/testlib/fixture/fixturedb/db.go`, `internal/testlib/fixture/fixturedb/models.go`, `internal/testlib/fixture/fixturedb/patterns.sql.go`, `internal/testlib/fixture/fixturedb/widgets.sql.go`, `internal/testlib/organizationsfix/db.go`, `internal/testlib/organizationsfix/guard.sql.go`, `internal/testlib/organizationsfix/models.go`, `internal/testlib/wall/example/notesdb/db.go`, `internal/testlib/wall/example/notesdb/models.go`, `internal/testlib/wall/example/notesdb/notes.sql.go`, `internal/testlib/wall/example/notesdbcalls/calls.go`, `internal/testlib/wall/leaky/leakydb/db.go`, `internal/testlib/wall/leaky/leakydb/models.go`, `internal/testlib/wall/leaky/leakydb/scraps.sql.go`, `internal/testlib/wall/leaky/leakydbcalls/calls.go`, `internal/testlib/wall/walldb/db.go`, `internal/testlib/wall/walldb/dump.sql.go`, `internal/testlib/wall/walldb/models.go`, `kernel/data/internal/dbq/db.go`, `kernel/data/internal/dbq/ledger.sql.go`, `kernel/data/internal/dbq/logins.sql.go`, `kernel/data/internal/dbq/models.go`, `kernel/tenancy/internal/tenancydb/db.go`, `kernel/tenancy/internal/tenancydb/limits.sql.go`, `kernel/tenancy/internal/tenancydb/models.go`, `kernel/tenancy/internal/tenancydb/organizations.sql.go`, `kernel/tenancy/internal/tenancydb/sweep.sql.go`, `kernel/tenancy/internal/tenancydb/tables.sql.go`, `tools/migcheck/internal/catq/catalog.sql.go`, `tools/migcheck/internal/catq/db.go`, `tools/migcheck/internal/catq/models.go` | none | a file that claims to be generated is skipped by tools; it must be an output of make generate | write the file by hand without the header, or list the generator output in quality/rules.json |
| `skip` | `ref` | all | `testing.TB.Skip`, `testing.TB.Skipf`, `testing.TB.SkipNow`, `testing.common.Skip`, `testing.common.Skipf`, `testing.common.SkipNow`, `testing.Short` | none | a skipped test is a gate that passed by not running | testlib.NeedTool, which fails when the tool is missing |
| `testmain-exit` | `testmain` | tests | none | none | a TestMain that is anything but os.Exit(m.Run()) can skip the tests or hide their failure | os.Exit(m.Run()) as the whole body, or no TestMain |
| `test-assertion` | `noassert` | tests | none | none | a test that can never fail proves nothing; a failure call under a constant-false condition, after a return, or in a helper that never fails does not count | call t.Error or t.Fatal where it can be reached, or a helper in this repository whose body does |
| `dot-import` | `dotimport` | all | none | none | a dot import hides where a name comes from | a normal import |
| `feature-words` | `identwords` | code | `edition`, `tier`, `entitlement`, `paywall`, `premium` | none | every feature is available to everyone: nothing in the code may be gated by plan, and these words, as whole words in a name, stand for a plan | a setting the operator chooses, with a visible value |
| `init` | `init` | all | none | none | an init function runs before main, in an order nobody chose, and hides setup | an explicit constructor called from main |
| `package-var` | `pkgvar` | code | none | none | a package-level variable is global mutable state: it breaks tests that run side by side and hides data flow; a value made by a call at start-up is code that runs before main | a constant, a function that returns the value, or a field of a struct passed in; only var _ T = x assertions without a call, go:embed values, errors.New or regexp.MustCompile of a constant, and sync.OnceValue or OnceValues of a function literal may be package variables, and none of them may be assigned or have its address taken |
| `panic` | `ref` | code | `builtin.panic` | `kernel/invariant` | a panic is for a state the code has made impossible, never for an error | return an error; for an impossible state, invariant.Broken in kernel/invariant |
| `expression-engines` | `import` | all | `github.com/expr-lang/expr`, `github.com/antonmedv/expr`, `github.com/Knetic/govaluate`, `text/template`, `html/template`, `github.com/Masterminds/sprig`, `github.com/yuin/gopher-lua`, `github.com/dop251/goja`, `github.com/robertkrimen/otto`, `go.starlark.net`, `github.com/itchyny/gojq`, `github.com/open-policy-agent/opa` | none | one language, checked when saved: a second expression, template or scripting language is a second thing to learn, protect and audit | CEL, through kernel/expression |
| `expression-library` | `import` | all | `github.com/google/cel-go`, `cel.dev/cel-go`, `cel.dev/expr` | `kernel/expression` | one language, checked when saved: the expression library is used in one place so every expression is checked the same way | the kernel/expression package |
| `clock-real` | `ref` | all | `//kernel/clock.Real` | `kernel/clock` | the real clock is chosen once, where the program is wired; anywhere else it cannot be replaced in a test | a clock.Clock passed in; clock.Real() in a command's main only |
| `environ-file` | `literal` | code | `/environ$` | none | the environment of a process read as a file skips the configuration package | a typed configuration value handed in by the server's wiring |
| `log-exit` | `ref` | all | `log.Fatal`, `log.Fatalf`, `log.Fatalln`, `log.Panic`, `log.Panicf`, `log.Panicln`, `log.Logger.Fatal`, `log.Logger.Fatalf`, `log.Logger.Fatalln`, `log.Logger.Panic`, `log.Logger.Panicf`, `log.Logger.Panicln` | none | a logger that ends the process skips every deferred cleanup and every handler | return an error; the command decides the exit |
| `process-exit` | `ref` | code | `os.Exit`, `syscall.Exit` | none | a process that exits in the middle skips every deferred cleanup | return an error to main, which is the only place that exits |
| `goexit` | `ref` | all | `runtime.Goexit` | none | ending a goroutine from inside runs the deferred calls and then vanishes: a test that calls it passes without finishing | return |
| `recover` | `ref` | all | `builtin.recover` | `kernel/spawn`, `kernel/invariant`, `internal/testlib` | a recover that swallows a panic hides the failure that raised it | spawn.Go reports a panic as an error; invariant.Require for an impossible state |
| `http-proxy` | `import` | all | `net/http/httputil` | `kernel/httpclient` | a reverse proxy forwards requests to anywhere with none of the client's limits | the client from kernel/`httpclient` |
| `http-transport` | `ref` | all | `net/http.Transport`, `net/http.RoundTripper`, `net/http.NewFileTransport`, `net/http.NewFileTransportFS` | `kernel/httpclient` | a hand-made transport forgets timeouts and egress rules | the client from kernel/`httpclient` |
| `http-roundtripper` | `roundtrip` | all | none | `kernel/httpclient` | a type with a RoundTrip method sees every request and can send it anywhere | the client from kernel/`httpclient` |
| `interface-escape` | `ifacemethod` | all | `Skip`, `SkipNow`, `Skipf`, `Go` | none | a method called through an interface is not seen by the rules that ban it on its concrete type | call testlib.NeedTool or spawn.Go directly; declare no interface with these methods |
| `test-flags` | `ref` | all | `flag.Lookup`, `flag.Visit`, `flag.VisitAll`, `flag.FlagSet.Lookup`, `flag.FlagSet.Visit`, `flag.FlagSet.VisitAll`, `os.Args` | none | reading the test flags (test.short, test.run) is a way to skip work that the gates need done | nothing: tests run the same everywhere; a command reads its arguments in main |
| `test-flag-names` | `literal` | code | `test.short`, `test.run`, `test.skip`, `test.list` | none | naming a test flag is reading it | nothing: tests run the same everywhere |
| `reflect-methods` | `ref` | all | `reflect.Value.MethodByName`, `reflect.Value.Method`, `reflect.Type.MethodByName`, `reflect.Type.Method` | none | a method found by name at run time is a banned method called by another name; the wall suite runs a generated call table (tools/`walltable`) instead | call the method directly |
| `spawn-result` | `discard` | all | `//kernel/spawn.Go` | `kernel/spawn` | a task whose result is dropped hides its panic and its error | keep the *spawn.Task and Wait for it |
| `script-conversion` | `conversion` | all | `//kernel/proc.Script` | `kernel/proc` | a shell script built at run time is an injection waiting for an input | a constant script, or a script file in the repository |
| `empty-table` | `emptytable` | tests | none | none | a loop over a table with no cases runs nothing and passes | put the cases in the table |

The reason text of `tenancy-admin` names importers that its home list does not allow. The home list is what the gate enforces.

## Exemptions

| Flag | Meaning | Rules that carry it |
|---|---|---|
| `main_ok` | The rule does not apply to a non-test file in a package named `main`. | `root-context`, `clock-real`, `process-exit`, `test-flags` |
| `generated_ok` | The rule does not apply to the exact output paths that `sqlc.yaml` lists. | `sql-text`, `database-driver`, `driver-paths`, `statement-call` |
| `paths` | The import paths that an `importonly` rule permits in its home and in generated files. | `driver-paths` |
| `home` | The packages where a rule does not apply. A home is one package. | every rule that lists one |
| `test_home` | The packages whose `_test.go` files alone may use what an `import`, `ref` or `kernelimport` rule bans; their production files stay refused. Exact like a home. It must name an existing package, may not also be a `home`, and is not allowed on a rule of scope `code`. | rules that list one |

The six packages `kernel/clock`, `kernel/httpclient`, `kernel/invariant`, `kernel/proc`, `kernel/spawn` and `kernel/wait` are homes whose exported surface a test pins; each pinning test is a protected path. A test refuses a home that is not a package of the repository.
