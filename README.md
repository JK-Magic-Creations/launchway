# Launchway

Launchway is meant to be one platform for Git hosting, pipelines, shared libraries and templates, modules and extensions, and artifact and container storage. The aim is that you can self-host it on Kubernetes or use it as a service. Every feature will be free to everyone, and the paid part is support.

> **This is an early rebuild. Nothing here is usable yet.**
> There is no Git hosting, no pipeline, no web interface and nothing to install. What exists is the foundation and the checks that protect it. The [status page](docs/start/status.md) says what is built, what is in review and what is only designed. The earlier version's features are being rebuilt on this foundation, and the [roadmap](docs/roadmap.md) grows as each part lands.

## What is in the repository today

- **Quality gates and a judge.** One command runs every check, every check blocks, and the judge runs the checks of the main branch over a change so that a change cannot weaken the checks that judge it. See [docs/gates.md](docs/gates.md).
- **A data layer on PostgreSQL.** Connections, transactions, three database logins with different rights, a migration runner, queries written as SQL and generated into typed Go, and a migration and query checker. See [docs/data.md](docs/data.md).
- **A placeholder server** (`cmd/server`) that prints one line. It does nothing else.
- **Named, empty places** for the rest of the kernel (`kernel/`), for modules (`modules/`), for the web shell (`web/`) and for the chart (`deploy/chart/`).

Some work is not on the main branch yet and is in review on branches: tenancy (the wall between Organizations, enforced in the database), the expression language (CEL), a background job queue, and the first piece of the web shell. Until it is merged, it is not counted as built.

## Build and check

You need Go (the version in `go.mod`), `make`, `git`, `curl`, `tar`, `xz` and a C compiler, and network access for the first run. The tests that need a database use a throwaway PostgreSQL server that the make targets start with Podman.

```text
make check      # every gate, in the order the pipeline runs them, with the time each took
make help       # the gates one by one
```

## Links

- Documentation: [docs/index.md](docs/index.md), published as a site under the path `/launchway/` (see [docs/development/this-site.md](docs/development/this-site.md) to build it).
- [Status](docs/start/status.md) and [roadmap](docs/roadmap.md)
- [Contributing](CONTRIBUTING.md), [code of conduct](CODE_OF_CONDUCT.md), [governance](GOVERNANCE.md) and [support](SUPPORT.md)
- [Security policy](SECURITY.md)
- License: [AGPL-3.0](LICENSE); see [LICENSING.md](LICENSING.md) and [COPYRIGHT](COPYRIGHT)
