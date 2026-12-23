---
title: "Make targets"
level: reference
status: exists
question: "Which make target does what?"
---

# Make targets

**Question.** Which make target does what?

**Up:** [Build and check](build-and-check.md)

Source: `Makefile`. `make` with no target prints the same help (`.DEFAULT_GOAL := help`). Every command runs under the Go release that `go.mod` names (`scripts/ci/toolchain.sh print`); the `Makefile` stops with the reason when that release cannot run.

## Targets

| Target | What it does | Source |
|---|---|---|
| `help` | Prints the main targets. | `Makefile` |
| `check` | Installs the tools, then runs every gate in order and prints a table of results and times. A failed gate does not stop the others. It does not run `judge-e2e`, which is a daily gate, nor the browser gate `web-e2e`. | `scripts/check.sh` |
| `daily` | Runs the daily gates (`DAILY_GATES` in the `Makefile`: `judge-e2e`, `real-store`, `judge-go-e2e`) and prints the same table. The daily job calls it once a day on `main`. | `scripts/check.sh` |
| `check-browser` | Runs the gates that need a browser (`BROWSER_GATES`: `web-e2e`). | `scripts/check.sh` |
| `prepush` | The same as `check`. | `Makefile` |
| `gates` | Prints the gate names on one line, in run order. The judge reads this list. | `Makefile` |
| `judge` | Runs `scripts/ci/judge.sh refs/heads/main` and prints the script's exit status last, because `make` reports a failed recipe as status 2. | `scripts/ci/judge.sh` |
| `judge-go` | Builds the judge in Go from an export of `main`'s commit (never from the checkout) and runs it against `refs/heads/main` in a delegated scope of the user's systemd, then prints its exit status last. Every program it runs comes from the system's directories, never the caller's `PATH`. The build takes nothing from the user's Go set-up: the toolchain is `main`'s pinned release, checked by its hashes before it builds (the host's Go when its tree matches, otherwise the official archive in the judge's archive directory); the environment is empty but for a fixed `PATH`, with no `GOFLAGS`, `go.env` or `go.work`, new caches of its own, and modules read from the download cache (`LAUNCHWAY_JUDGE_PROXY`) and checked against `main`'s `go.sum`. `LAUNCHWAY_JUDGE_POSTGRES` names the PostgreSQL image's files. | `scripts/ci/judge-go.sh` |
| `tools` | Checks the toolchain, installs the eight pinned tools into `bin/tools`, and builds the five gate tools. It also installs the web tools (`web-tools`). | `Makefile` |
| `toolchain` | Fails with the reason when the Go release of `go.mod` cannot run. | `scripts/ci/toolchain.sh` |
| `warm` | Builds and vets every package and builds every test binary without running it, so the judge can seed the build cache of a run. | `Makefile` |
| `generate` | Regenerates the committed query code with `sqlc`, the call tables with `walltable` and the data inventory with `inventory`. | `Makefile` |
| `server-image` | Builds the server's image from `deploy/images/server/Containerfile` with `podman`; the build context is the committed tree of `HEAD`, exported with `git archive`, so nothing uncommitted enters it. | `Makefile` |
| `station-image` | Builds the Station's image from `deploy/images/station/Containerfile` with `podman`, from the committed tree of `HEAD` as `server-image` does: the `station` program, git and a user that is not root. | `Makefile` |
| `edge-image` | Builds the image of the edge proxy (the chart's `edgeProxy`) from `deploy/images/edge/Containerfile` with `podman`: Envoy's release program on a current base, both named by digest. Build, scan and push it again whenever either digest moves, as the other images. | `Makefile` |
| `kernel-ci-image` | Builds an image that meets the CI-runner prerequisites from `deploy/images/kernel-ci/Containerfile` with `podman`; the pipeline file does not name it. | `Makefile` |
| `backup-test` | Builds the backup image (`deploy/images/backup/Containerfile`), starts a PostgreSQL server in it and runs `scripts/backup/test.sh`: a backup, a restore and the restore drill, and each way they must refuse. It needs Podman or Docker, so it is not part of `check`. | `scripts/backup/test.sh` |
| `test-runtime` | Builds the Station and runs the tests with the build tag `runtime` of `station/container` and `cmd/server` against a real container runtime, rootless Podman or Docker. It is not part of `check`. | `Makefile` |
| `test-kubernetes` | Runs the pod tests of `station/kubernetes` against the cluster of `LAUNCHWAY_TEST_KUBECONFIG`, never the machine's own context. It is not part of `check`. | `Makefile` |
| `timing` | The periodic check of time of the expression package: every wall-clock bound in its tests, and the time of every function (`LAUNCHWAY_TIMING=1`). Not a gate; run it on a quiet machine. | `Makefile` |
| `chart-check` | `helm lint` of the Helm chart's values files, a render of each against the committed renders the tests read (`cmd/server/testdata/chart`), and the refusal of each file of `deploy/chart-tests/refused` by the schema and by the templates. Needs Helm, so it is not a gate. | `Makefile` |
| `data-inventory` | Writes [the data inventory](../reference/data-inventory.md) from the classes declared in the migrations and the kinds of store in `quality/stores.json`. `generate` writes it too; the `generated` gate fails when the committed page differs. | `Makefile` |
| `fuzz-crypt` | Fuzzes `FuzzParse`, the parser of the sealed envelope, for longer than `test` does (`FUZZ_LONG`, for example `10m`). Not a gate; `test` runs the seeds and a fixed set of mutations. | `Makefile` |
| `fuzz` | Fuzzes `FuzzCheck` and `FuzzEval` of the expression package for longer than `check` does (`FUZZTIME`, 30 seconds each). Not a gate. | `Makefile` |

## Gates

Each gate is a target of the same name, in this order.

| Gate | Command | Refuses |
|---|---|---|
| `fmt` | `scripts/quality/go-hygiene.sh fmt` | Code that `gofmt` or `goimports` would change. |
| `vet` | `scripts/quality/go-hygiene.sh vet` | Anything `go vet` reports. |
| `tidy` | `scripts/quality/go-hygiene.sh tidy` | A `go.mod` or `go.sum` that `go mod tidy` would change. |
| `generated` | `scripts/quality/generated.sh`, `web/gates/generated.ts`, then `walltable -check` | Committed code that differs from what `sqlc`, the web client generator or `walltable` generates. |
| `arch` | `go test -count=1 -race -cover -exec 'env GOMAXPROCS=1' ./tools/archtest ./tools/migcheck`, then `covercheck` | A broken rule of [Rules](rules.md), a migration or query that breaks the data conventions, drift between the pipeline and the `Makefile`. |
| `lint` | `scripts/quality/lint-go.sh` | A finding of `golangci-lint` under `.golangci.yml`. |
| `lint-shell` | `scripts/quality/lint-shell.sh` | A finding of `shellcheck` at style severity in any script. |
| `docs` | `doccheck .`, then `scripts/quality/spell.sh` | A broken relative link or anchor in Markdown; a [quoted name](../gates.md#quoted-names) that is not there; a misspelling. |
| `vulncheck` | `scripts/security/vulncheck.sh` | A reachable known vulnerability. |
| `licenses` | `scripts/security/licenses.sh` | A dependency with a license that `quality/rules.json` does not list. |
| `secrets` | `scripts/security/secrets.sh` | A secret in any branch of the history. |
| `judge-e2e` (daily) | `scripts/ci/judge-e2e.sh` | A judge that gives another exit status than expected on one of six changes. Run by `make daily`. |
| `real-store` (daily) | `scripts/ci/real-store.sh` | A real S3-compatible service, named by `LAUNCHWAY_TEST_S3`, that breaks a rule of the blob store. Without one it fails; a run that sets `LAUNCHWAY_TEST_S3_REQUIRED=0` shows as skipped instead. Run by `make daily`. |
| `judge-go-e2e` (daily) | `tools/judge/e2e` | A test of the judge in Go with the real `bwrap` and the pinned PostgreSQL server (`LAUNCHWAY_JUDGE_POSTGRES` names the image's files) that fails: the sandbox, the server, a killed judge, a scenario that ends with another status than expected, a status that differs from `judge.sh` on a fixture where the two must agree, or a full gate list that does not pass. Run by `make daily`. |
| `test` | `go test -count=1 -race -cover` over every package except `tools/archtest` and `tools/migcheck` (the packages whose tests load Go types run on one processor, `-exec 'env GOMAXPROCS=1'`, because of a race in `go/types`), then `covercheck` | A failing test; a package below the coverage floor. |

## Pinned tools

| Tool | Version | Installed by |
|---|---|---|
| `golangci-lint` | v2.15.0 | `go install`, or copied from `/opt/kernel-ci/tools` after its checksum matches |
| `govulncheck` | v1.10.0 | the same |
| `go-licenses` | v2.0.1 | the same |
| `gitleaks` | v8.30.1 | the same |
| `goimports` | v0.54.0 | the same |
| `misspell` | v0.8.0 | the same |
| `sqlc` | v1.31.1 | the same |
| `shellcheck` | v0.11.0 | `scripts/security/install-shellcheck.sh`, a download with a pinned checksum, or copied from `/opt/kernel-ci/tools` |

The gate tools `doccheck`, `covercheck`, `lintfilter`, `protect` and `walltable` are built from `tools/` into `bin/tools/bin`. The stamp that marks them built is keyed by the content of `tools/` and by the toolchain.

## Variables

| Variable | Effect | Source |
|---|---|---|
| `GO_TEST_TIMEOUT` | The one limit every `go test` of a gate runs with (`30m`). A hang still fails; go test's own ten-minute default is not used. A test refuses a `go test` line without it. | `Makefile` |
| `SERVER_IMAGE` | Name of the image that `server-image` builds; default `localhost/launchway-server:dev`. | `Makefile` |
| `STATION_IMAGE` | Name of the image that `station-image` builds; default `localhost/launchway-station:dev`. | `Makefile` |
| `EDGE_IMAGE` | Name of the image that `edge-image` builds; default `localhost/launchway-edge:dev`. | `Makefile` |
| `IMAGE` | Name of the image that `kernel-ci-image` builds; default `localhost/kernel-ci:` and the toolchain. | `Makefile` |
| `LAUNCHWAY_TEST_S3` | An S3-compatible service and bucket for `real-store`, as `https://KEY:SECRET@host[:port]/bucket[?region=REGION&style=virtual]`. Unset, `real-store` fails, unless `LAUNCHWAY_TEST_S3_REQUIRED=0` says to skip it. | `internal/testlib/s3.go`, `scripts/ci/real-store.sh` |
| `JUDGE_E2E_WHEN` | `changed` makes `judge-e2e` run only when a protected path changed. Nothing sets it by default. | `scripts/ci/judge-e2e.sh` |
| `JUDGE_E2E_SCENARIOS` | `basic` runs only the first two scenarios. | `scripts/ci/judge-e2e.sh` |
| `JUDGE_ENGINE` | `none` makes the judge use no container engine. | `scripts/ci/judge.sh` |
| `JUDGE_SANDBOX` | `none` makes the judge run without the sandbox. | `scripts/ci/judge.sh` |
| `LAUNCHWAY_TEST_POSTGRES` | The address of the test PostgreSQL; by default `scripts/ci/test-postgres.sh ensure` starts one with Podman. `scripts/ci/go-env.sh` sets a default line, and `scripts/ci/test-postgres.sh up` prints the address of a new server. | `Makefile`, `internal/testlib/postgres.go`, `scripts/ci/go-env.sh`, `scripts/ci/test-postgres.sh` |
| `JUDGE_SANDBOX` | `auto` (default) uses `bwrap` when it works; `none` runs without a sandbox. | `scripts/ci/judge.sh` |
| `JUDGE_ENGINE` | `none` uses no container engine, whatever the host has; the database address is then read as data. This is the pipeline step's case and the case of a judge run inside a judge's sandbox. | `scripts/ci/judge.sh` |
| `JUDGE_POSTGRES_IMAGE` | The PostgreSQL image for the judge's run. | `scripts/ci/judge.sh` |
| `LAUNCHWAY_JUDGE` | Set by the judge to 1 in its run. Setting it elsewhere can only make a run local. | `scripts/ci/toolchain.sh`, `scripts/ci/judge-e2e.sh` |
| `LAUNCHWAY_INPUT_JUDGE_ORIGIN`, `LAUNCHWAY_COMMIT`, `LAUNCHWAY_EVENT`, `LAUNCHWAY_PULL_REQUEST_INTO` | Set by the pipeline for the judge step: the canonical repository address, the commit, the event and the target branch. | `.launchway/pipeline.yaml` |
| `GATE_RESULT_FILE` | The file a gate writes `skipped` to when it did not need to run. | `scripts/check.sh` |
| `NAME`, `PORT`, `POSTGRES_IMAGE`, `CONTAINER_ENGINE` | The container name, listening socket, image and engine (`podman` or `docker`) of the test server. | `scripts/ci/test-postgres.sh` |
| `DOCS_CHROME` | The path of a Chromium used to draw the diagrams of this site. | `docs/tools/render-diagrams.mjs` |
| `WEB_CHROME` | The path of a Chromium for the browser gate `web-e2e`; without it, the one `playwright-core` finds in its browser directory. | `web/gates/e2e.ts` |

## Web gates

The first nine are in `GATES` before `test`; `web-e2e` is in `BROWSER_GATES`, which `make check-browser` runs and the judge does not. Each runs `sh scripts/web/gate.sh NAME` and nothing else. `make tools` installs what they run with (target `web-tools`: the pinned Node.js and the locked packages, into `bin/tools/web`). See [Web gates](gates/web-gates.md).

| Target | What it does |
|---|---|
| `web-format` | The formatter's check of `web/`. |
| `web-lint` | The linter, with its accessibility rules, and the refusal of any comment that switches a check off. |
| `web-types` | The strict type check. |
| `web-unused` | Files and exports nothing uses. |
| `web-design` | The design rules a program can check: no color outside the tokens, no raw spacing, radius or shadow length, the grid spans, no other vendor's product name, U.S. spelling. |
| `web-test` | The unit tests, with the coverage floor for every file. |
| `web-build` | The production build, what it holds, the security policy, and a report of the size of each file. |
| `web-dependencies` | Exact versions, the registry, hashes and licenses of the packages. Offline. |
| `web-audit` | The advisories of the locked packages, from the registry (`npm audit`). Needs the network. |
| `web-e2e` | The built application in a browser: accessibility, errors, other origins, the keyboard path. Uses `WEB_CHROME` when set. |
