# Build and check

<Status s="built" />

**This is an early rebuild. Nothing here is usable yet.** This page is for people who want to read, build or change the code.

## What you need

Go (the version named in `go.mod`), `make`, `git`, `curl`, `tar` and `xz`, a C compiler for the migration checker, and either Podman or a PostgreSQL server for the tests that need a database. The first run needs network access to install the pinned tools into `bin/tools`.

## Build and check

```text
make check      # every gate, in the order the pipeline runs them, with the time each took
make help       # the gates one by one
make fmt        # one gate, for any gate named in make help
```

`make check` must pass with no findings before you commit. It runs exactly what the pipeline runs. There is one definition of each gate, in the make file, and the pipeline calls the same targets. See [make targets](../reference/make-targets.md).

```mermaid
%% alt: make check runs the quick gates first: fmt, vet, tidy, generated, arch, lint, lint-shell, docs, vulncheck, licenses and secrets. Then the judge's end-to-end test when a protected file changed, then the tests with the race detector and the coverage floor.
flowchart LR
  Q["fmt, vet,<br/>tidy,<br/>generated"] --> A["arch"] --> L["lint"] --> D["docs"] --> S["vulncheck,<br/>licenses,<br/>secrets"] --> J["judge-e2e"] --> T["test"]
```

## The gates

Every gate blocks. There is no baseline, no allow-list, no suppression comment and no switch to turn a gate off. [The gates](../gates.md) lists each gate, what it refuses and what to do instead. For example, code cannot call `time.Now` or `time.Sleep` directly, start a process or make an HTTP client, because one package for each does those things safely.

## The judge

A change cannot weaken the checks that judge it. See [the judge](../learn/gates-and-the-judge.md). `make judge` runs it locally.

## More

- [Add a migration, a query or a rule](adding-things.md)
- [The review standard](review-standard.md)
- [Commit conventions](commits.md)
- [This documentation site](this-site.md)
