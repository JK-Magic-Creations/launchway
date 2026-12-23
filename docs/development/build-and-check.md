---
title: "Build and check"
level: how-to
status: exists
question: "How do I build the code and run the checks?"
---

# Build and check

**Question.** How do I build the code and run the checks?

**Up:** [How to read these docs](../how-to-read.md)  
**Down:** [Add a walled table](add-a-walled-table.md)

This page takes a clean checkout to a passing `make check`. The gates are defined once, in the `Makefile`; the pipeline in `.launchway/pipeline.yaml` runs the same targets, and a test in `tools/archtest` fails when the two lists differ.

## Prerequisites

| Need | Why |
|---|---|
| `git`, `make`, `curl`, `tar`, `xz` | The checkout, the gates and the download of the pinned Go toolchain. |
| A C compiler | The migration check uses `pg_query_go`, which builds the PostgreSQL parser with cgo. |
| Podman or Docker, or a PostgreSQL 17 server | The tests that need a database. |
| Go | Not required. `scripts/ci/toolchain.sh` finds or downloads the exact toolchain that `go.mod` names (1.27.5), and the `Makefile` exports it as `GOTOOLCHAIN`. |

`make tools` installs the pinned gate tools into `bin/tools`. Each version is exact and its module download is checked against the Go checksum database. `shellcheck` is a pinned download with a pinned SHA-256 (`scripts/security/install-shellcheck.sh`). No target asks for a username or a passphrase: the `Makefile` unsets `SSH_ASKPASS` and sets `GIT_TERMINAL_PROMPT=0`.

## Test database

A test that needs PostgreSQL calls `testlib.NeedPostgres`, which fails with a message when no server is configured. A test that needs an outside tool calls `testlib.NeedTool`, which fails when the tool is missing. Neither skips.

`scripts/ci/test-postgres.sh` starts a throwaway server:

| Command | Does |
|---|---|
| `up` | Starts the container, waits until a login over TCP works and prints the address. |
| `ensure` | Prints `LAUNCHWAY_TEST_POSTGRES` when it is set (the pipeline's service container) and starts a server when it is not. |
| `url` | Prints the address; the server need not run. |
| `down` | Stops and removes the container. |

The container listens on `127.0.0.1:55443`, holds its data in a 4 GiB memory file system, allows 500 connections and runs with `fsync`, `synchronous_commit` and `full_page_writes` off. It uses the same image as the pipeline's `test-postgres` service. The server's login is a superuser that `internal/testlib` uses to make the three database logins and one database for each test; the tests connect as the application login. `NAME`, `PORT`, `POSTGRES_IMAGE` and `CONTAINER_ENGINE` change the container name, the listening socket, the image and the engine.

## Run the checks

```sh
make check
```

`make check` runs `scripts/check.sh` over the gates in order. The script runs every gate even after one fails, then prints a table with the time each took and exits non-zero when any failed. `make GATE` runs one gate. [Make targets](make-targets.md) lists every target.

| Command | Does |
|---|---|
| `make check`, `make prepush` | Every gate. The two are the same. |
| `make judge` | The judge against local `main`: the gates of `main` over `main`'s protected files and this change's other files. It prints the script's exit status last (0, 1, 3 or 4). |
| `make generate` | Rewrites the generated query code, the web client of the contract and the call tables. |
| `make help` | Lists the targets. |

Two sets of tests need something a gate's machine may not have, so they have targets of their own and are not part of `make check`. Both fail, never skip, when what they need is missing.

| Command | Runs | Needs |
|---|---|---|
| `make test-runtime` | The tests of steps in containers, against a real runtime, among them that a step reaches neither the cloud metadata service nor another step. | Rootless Podman or Docker, and PostgreSQL. |
| `make test-kubernetes` | The tests of steps in pods. | A cluster made for them, named in `LAUNCHWAY_TEST_KUBECONFIG`. |

`vet` reads the files of these tests (build tag `runtime`) under `station/` and `cmd/`, and `lint` those under `station/`.

## The gates in order

The list is `GATES` in the `Makefile`. The quick gates come first and the tests last.

| Gate | Fails when | Reference |
|---|---|---|
| `fmt` | `gofmt` or `goimports` would change a file. | |
| `vet` | `go vet` reports a finding. | |
| `tidy` | `go mod tidy` would change `go.mod` or `go.sum`. | |
| `generated` | The committed query code, web client or call tables differ from what `sqlc`, the client generator and `walltable` generate. | [Add a query](add-a-query.md) |
| `arch` | `tools/archtest` or `tools/migcheck` fails: import rules, bans, forbidden comments, tolerated lists, the pipeline against the `Makefile`, the migrations. Runs against PostgreSQL. | [Rules](rules.md) |
| `lint` | `golangci-lint` reports a finding the filter does not remove. | [Gates](../gates.md) |
| `lint-shell` | `shellcheck` reports a finding in a script. | |
| `docs` | `tools/doccheck` finds a broken relative link or anchor, or the spelling check finds a misspelling. | [This documentation site](this-site.md) |
| `vulncheck` | `govulncheck` finds a reachable known vulnerability. | |
| `licenses` | A module compiled into the code has a license that `quality/rules.json` does not list. | |
| `secrets` | `gitleaks` finds a secret anywhere in the Git history. No ignore file or baseline is read. | |
| `test` | A test fails, or a package is below the coverage floor of 80 percent. | |

`judge-e2e` takes minutes and is not in this list: it is a daily gate. It runs once a day on `main`, through `make daily`, and fails when the judge does not behave as specified on a fresh clone (a README change exits 0, a protected change exits 3). The judge itself runs on every change. `real-store` is the other daily gate: it runs the blob store's test against the real S3-compatible service that `LAUNCHWAY_TEST_S3` names, and when none is named it prints that it did not run and fails, unless the run sets `LAUNCHWAY_TEST_S3_REQUIRED=0`, which shows it as `skipped`. A gate may write `skipped` to the file named in `GATE_RESULT_FILE`, and the table then shows `skipped`; a failing gate is never shown as skipped.

Before `test` the list holds the nine [web gates](gates/web-gates.md): `web-format`, `web-lint`, `web-types`, `web-unused`, `web-design`, `web-test`, `web-build`, `web-dependencies` and `web-audit`. The browser gate `web-e2e` is in `BROWSER_GATES`: `make check-browser` runs it where a browser is present, and the pipeline runs it on every change in its own step.

## Testing rules

| Rule | Enforced by |
|---|---|
| No test skips: `t.Skip` and `testing.Short()` are banned. | Rule `skip` in `quality/rules.json`. |
| Every test calls something that can fail. | Rule `test-assertion`, run by the `arch` gate. |
| Every package has at least 80 percent statement coverage. | `tools/covercheck` reads the report of `go test -cover` against `coverage_floor`. |
| The `test` gate runs every package under the race detector, except `tools/archtest` and `tools/migcheck`, which the `arch` gate runs under the same floor. | The `Makefile` variables `TEST_PACKAGES` and `ARCH_PACKAGES`. |
| A new gate has a test that gives it a violating fixture and expects refusal. | Review; the self-tests of each gate. |
| A new helper home is an exact package with an exported surface of a few names that a test pins with `testlib.PinSurface`. | The pin test of that package. |

[Add a rule or gate](add-a-rule-or-gate.md), [Add a walled table](add-a-walled-table.md) and the other pages in this section list the files a change touches.
