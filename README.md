# Launchway

Launchway is a build and delivery platform built from a small kernel and modules on top of it.

## Areas

| Area | Maturity | Summary |
|---|---|---|
| Quality gates and the judge | Available | One command runs every check, every check blocks, and the judge runs the main branch's checks over a change. See [docs/gates.md](docs/gates.md). |
| Data layer | Available | PostgreSQL access with bounded statements and transactions, three database logins, a migration runner, generated queries and a migration checker. See [docs/data.md](docs/data.md). |
| Multi-tenancy | Available | Organizations isolated by the database. |
| Expression language | In review | CEL, validated when saved and metered when evaluated. |
| Job queue | In review | Durable background work, fair between Organizations. |
| Web application | In development | A dashboard of cards, Projects, repository pages and pull requests, on preview data. |

"In review" means written and on a branch, not yet on the main branch. The server in `cmd/server` is a placeholder that prints one line. The [roadmap](docs/roadmap.md) lists what is current and what comes next.

## Build and check

You need Go (the version in `go.mod`), `make`, `git`, `curl`, `tar`, `xz` and a C compiler, and network access for the first run. The tests that need a database use a throwaway PostgreSQL server that the make targets start with Podman.

```text
make check      # every gate, in the order the pipeline runs them, with the time each took
make help       # the gates one by one
```

## Links

- Documentation: [docs/index.md](docs/index.md), published as a site under the path `/launchway/` (see [docs/development/this-site.md](docs/development/this-site.md) to build it).
- [Roadmap](docs/roadmap.md)
- [Contributing](CONTRIBUTING.md), [code of conduct](CODE_OF_CONDUCT.md), [governance](GOVERNANCE.md) and [support](SUPPORT.md)
- [Security policy](SECURITY.md)
- License: AGPL-3.0-only, see [LICENSE](LICENSE); see [LICENSING.md](LICENSING.md) and [COPYRIGHT](COPYRIGHT)
