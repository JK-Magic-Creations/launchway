---
title: "Repository layout"
level: reference
status: exists
question: "What is in each directory of the repository?"
---

# Repository layout

**Question.** What is in each directory of the repository?

**Up:** [Developing Launchway](index.md) · [Layers and import rules](layers.md)

The tables list the tree of `main`. A path that exists only on a branch carries the branch name in the last column. A path under `quality/`, `scripts/`, `tools/`, `internal/testlib/` and `docs/gates.md` is protected: a change to it needs approval through the judge (`protected` in `quality/rules.json`).

## Top level

| Path | What it holds | Branch |
|---|---|---|
| `kernel/` | The kernel parts. Each has a `doc.go` that states its purpose. | |
| `modules/` | One directory for each product feature. It holds a README on `main`. | `api`: `modules/ping` |
| `cmd/` | The programs. `cmd/server` is the server. | |
| `web/` | The web application and its gate programs. | |
| `api/` | The committed contract: `openapi.yaml`, `released.yaml`, `approved-breaks.json`. | `main` |
| `docs/` | This site and its checks. | |
| `deploy/` | `chart/` (a README) and `images/kernel-ci` (the image the pipeline's steps run in). | |
| `internal/testlib/` | Test helpers: throwaway databases, fixtures, probes, the wall suite. Only test files import it. Protected. | |
| `quality/` | `rules.json`, which the gates read, and `gitleaks.toml`. Protected. | |
| `scripts/` | The gate scripts and the judge. Protected. | |
| `tools/` | The gate programs and their tests. Protected. | |
| `sqlc/`, `sqlc.yaml` | The query generator's configuration and schema. | |
| `.launchway/pipeline.yaml` | The pipeline. It calls the same `make` targets as `make check`. Protected. | |
| `.github/workflows/` | The workflow that publishes this site. Protected. | |
| `Makefile`, `go.mod`, `go.sum`, `.golangci.yml` | The gate definitions and the module. Protected as far as the `protected` list names them. | |

## Second level

### `kernel/`

| Path | What it holds | Branch |
|---|---|---|
| `kernel/data` | Pool, transactions, migrations, logins, generated queries. | |
| `kernel/tenancy` | The Organization wall, the lifecycle, limits. `admin/` holds the operator side; `internal/core` the implementation. | |
| `kernel/clock`, `kernel/wait`, `kernel/proc`, `kernel/httpclient`, `kernel/spawn`, `kernel/invariant` | The home packages of time, waiting, processes, HTTP clients, goroutines and impossible states. | |
| `kernel/module` | `Migrations`, the files a module registers. | |
| `kernel/expression` | The expression language. | |
| `kernel/jobs` | The job queue. `operate/` holds the operator side and the implementation. | `main` |
| `kernel/api` | The API framework. `contract/` holds the contract tools; `internal/door` the one caller of `InOrg` for requests. | `main` |
| `kernel/access` | People, sessions, API tokens, roles and Station identity: the one check every request passes. | `main` |
| `kernel/keys`, `kernel/observe` | The reference to a secret; the scrubbing of what is logged. | `main` |

### `tools/`, `scripts/`, `quality/`

| Path | What it holds | Branch |
|---|---|---|
| `tools/archtest` | The import rules, the bans and their fixtures. | |
| `tools/gates` | The self-tests of the gates and the judge. | |
| `tools/migcheck` | The migration check. | |
| `tools/protect` | The comparison of a change's gate files with the base's. | |
| `tools/covercheck` | The coverage floor. | |
| `tools/doccheck` | The `docs` gate: relative links, anchors. | |
| `tools/lintfilter` | The filter over the linter's report. | |
| `tools/walltable` | The call table of each module's generated queries, for the wall suite. | |
| `tools/toolchain.pins` | The Go releases the judge may use. | |
| `scripts/ci` | `judge.sh`, `judge-e2e.sh`, `real-store.sh`, `toolchain.sh`, `go-env.sh`, `test-postgres.sh`. | |
| `scripts/quality`, `scripts/security` | The scripts of the lint, `generated`, `vulncheck`, `licenses` and `secrets` gates. | |
| `scripts/web` | The runner of the web gates and the pinned Node download. The gate programs are in `web/gates`. | |

### `internal/testlib/` and `docs/`

| Path | What it holds |
|---|---|
| `internal/testlib` | `testlib.go` (`NeedTool`), `postgres.go` (`NeedPostgres`), `db.go` (databases made for a test), `explain.go` (query plans). |
| `internal/testlib/wall` | The wall suite, with `example/` (a module that passes) and `leaky/` (one that fails). |
| `internal/testlib/fixture`, `organizationsfix`, `cleanup` | Fixture schemas, fixtures for the table of Organizations, and the context a cleanup runs in. |
| `internal/testlib/ddl`, `probe`, `explainsql` | SQL files that tests run: statements that manage test databases and roles, probes of the database logins and plan queries. |
| `docs/` | The pages by level, `docs/.vitepress` (the sidebar and theme), `docs/tools` (the checks), `docs/learn/nav.json` (the in-product help list), `docs/vocabulary.json`. |
