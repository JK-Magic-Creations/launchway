# Repository layout

<Status s="built" />

| Path | What it holds |
|---|---|
| `kernel/` | The kernel parts. Each has a `doc.go` that says in plain words what it is for. |
| `kernel/data` | The data layer: pool, transactions, migrations, logins, generated queries. |
| `kernel/wait`, `clock`, `proc`, `httpclient`, `spawn`, `invariant` | The home packages for waiting, time, processes, HTTP clients, background work and impossible states. |
| `modules/` | One folder per feature. Empty, with a README. |
| `cmd/server` | The placeholder server. |
| `web/` | The web shell. Empty on the main branch. |
| `deploy/chart/` | A placeholder for the chart. |
| `docs/` | This site, and the pages on the gates and the data layer. |
| `internal/testlib/` | Test helpers: throwaway databases, fixtures, probes. Protected. |
| `quality/` | The rules file the gates read. Protected. |
| `scripts/` | The gate scripts and the judge. Protected. |
| `tools/` | The gate programs and their tests. Protected. |
| `.launchway/pipeline.yaml` | The pipeline. It calls the same make targets. Protected. |
| `sqlc.yaml`, `sqlc/` | The query generator's configuration. |

Protected paths cannot be changed without the owner's approval. See [the judge](../learn/gates-and-the-judge.md).
