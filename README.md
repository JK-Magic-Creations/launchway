# Launchway

Launchway is a build and delivery platform.

## Areas

| Area | Maturity | Summary |
|---|---|---|
| Data layer | Exists | PostgreSQL access with bounded statements and transactions, three database logins, a migration runner and generated queries. See [docs/architecture/data/index.md](docs/architecture/data/index.md). |
| Multi-tenancy | Exists | Organizations isolated by the database. |
| Expression language | Exists | CEL, validated when saved and metered when evaluated. |
| Job queue | Exists | Durable background work, fair between Organizations. |
| API | In development | One contract for every operation; every Organization route runs in one bound transaction. |
| Web application | In development | A dashboard of cards, Projects, repository pages and pull requests, on preview data. |

"Exists" means on the main branch. "In development" means on a branch or being written. The server in `cmd/server` is a placeholder that prints one line. The [roadmap](docs/roadmap.md) lists what is current and what comes next.

## Developing Launchway

The gates, the judge, the rules and the make targets are this project's own development practice. They bind no one who uses the platform; see [Developing Launchway](docs/development/index.md).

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
