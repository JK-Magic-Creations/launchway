# Development

**This is an early rebuild. Nothing here is usable yet.** This page is for people who want to read, build or change the code.

## What you need

Go (the version named in `go.mod`), `make`, `git`, `curl`, `tar` and `xz`, a C compiler for the migration checker, and either Podman or a PostgreSQL server for the tests that need a database. The first run needs network access to install the pinned tools into `bin/tools`.

## Build and check

```text
make check      # every gate, in the order the pipeline runs them, with the time each took
make help       # the gates one by one
make fmt        # one gate, for any gate named in make help
```

`make check` must pass with no findings before you commit. It runs exactly what the pipeline runs. There is one definition of each gate, in the `Makefile`, and the pipeline calls the same targets.

## The gates

Every gate blocks. There is no baseline, no allow-list, no suppression comment and no switch to turn a gate off. [The gates](gates.md) lists each gate, what it refuses, and what to do instead. For example, code cannot call `time.Now` or `time.Sleep` directly, start a process, or make an HTTP client, because one package for each does those things safely.

## The judge

A change cannot weaken the checks that judge it. The judge runs the gates of the main branch over the protected files of the main branch and the rest of your change. Protected files are the gate scripts, the tools, the rules, the lint configuration, the pipeline and the make file. A change to a protected file needs the owner's approval. `make judge` runs it locally.

## Add a migration

A migration is a plain `.sql` file named `NNNN_what_it_does.sql`, with numbers that start at 1 and have no gaps, in the `migrations` folder of the part that owns the table. The data layer applies them as the owner login and records each one in a ledger with a checksum. Never edit a migration that has been merged: fix a mistake with a new one. The migration checker parses the SQL with PostgreSQL's own parser, runs it in a throwaway database, and refuses a migration that breaks the data conventions. [The data layer](data.md) lists the conventions and what each check refuses.

## Add a query

A query is written as SQL in a `.sql` file in the `queries` folder beside the package, with a name. Run `make generate` and `sqlc` writes typed Go code from it, which is committed. The `generated` gate fails when the committed code differs from what the queries produce. SQL text written in Go code is refused.

## Add a gate

A new gate is a script or a program, a make target, a step in the pipeline file, and a test that gives it a violating example and expects it to refuse. A gate that cannot fail is not merged.

## This documentation site

The site you are reading is built from the `docs` folder with VitePress and published under the path `/launchway/`.

```text
cd docs
npm ci
npm run check
```

`npm run check` builds the site, then checks every internal link and anchor, checks that the built site loads nothing from another site, and checks the spelling. The build needs no network access once the dependencies are installed.

Pages in this folder are also read by the repository's own `docs` gate, which refuses a broken relative link or a misspelling in any Markdown file.
