<p align="center"><img src="docs/public/logo.svg" alt="Launchway" width="72" height="72"></p>

# Launchway

**Git hosting, pipelines and delivery in one platform, with every Organization walled off and every action on the record.**

Launchway is being built as one platform for Git hosting, pipelines and delivery. What works today is the foundation: Organizations walled off from each other in the database, an entry ledger and audit trail, people and operators who sign in with passkeys, Projects, sealed blob storage, a Station program that joins and claims work, and the first part of Git hosting. [Where it stands](#where-it-stands) says exactly which parts are built, and [What you can run today](#what-you-can-run-today) says what to try.

The platform is designed to keep your code, build, test and scan it, and deliver it to on-premises servers or to one cloud or several, and to hold your images, packages and secret references, manage the phones and laptops your people use, and record how everything depends on everything else in one software graph. Those parts are planned or partly built. It is designed to run as a hosted service, as the parts you choose to run yourself, or all of it yourself, with the same product and every feature free. One developer is meant to start with no setup, and an enterprise to add rules, approvals and audits on top of the same pipeline file, never a different format.

```text
  people, AI agents, Git pushes          your side
            |                               |
            v                               |
   +--------------------+   connects out   +------------+
   |  Launchway server  | <--------------- |  Station   | --> your secrets, registries,
   |  Git, pipelines,   |   claims steps,  +------------+     machines and clouds
   |  library, records  |   returns results
   +--------------------+
   every Organization walled off
```

Only a Station touches your systems, and it opens every connection itself.

## Who it is for

| You are | Start here |
|---|---|
| Deciding whether it fits | [Overview](docs/overview/index.md), the [roadmap](docs/roadmap.md) and the [open decisions](docs/open-decisions.md) |
| Using it | The [guides](docs/guide/index.md), the [reference](docs/reference/index.md) and the [glossary](docs/glossary.md) |
| Contributing | The [design](docs/design/index.md), [how this repository is built and checked](docs/development/index.md) and [CONTRIBUTING.md](CONTRIBUTING.md) |

## Where it stands

Launchway is built in the open, foundation first. A part is **Built** when it is on the main branch and covered by the checks, **Building** when it is partly built, and **Planned** when it is specified and not built. A page never describes a planned part as working.

<!-- status:counts -->
Of 32 parts of the platform, 17 are built, 9 are being built and 6 are planned. Updated 2026-12-19.
<!-- /status:counts -->

<!-- status:areas -->
| Area | Status | In one sentence |
|---|---|---|
| [Organizations and isolation](docs/concepts/tenancy.md) | Built | A row-level policy in the database isolates Organizations from each other. |
| [Data layer](docs/concepts/data-layer.md) | Built | All database access goes through one layer with bounded time, four logins, each with one holder, and checked migrations. |
| [Expression language](docs/concepts/expressions.md) | Built | One language for conditions and values, checked when saved and metered when run. |
| [Job queue](docs/concepts/job-queue.md) | Built | Background work is kept in the database and shared fairly between Organizations. |
| [Encryption at rest](docs/concepts/encryption-at-rest.md) | Built | Stored secrets and customer content are sealed under a key of each Organization. |
| [Data classification](docs/concepts/data-classification.md) | Built | Every table and column declares what it holds, and the build refuses a protected value in the clear. |
| [API](docs/concepts/api.md) | Built | One contract describes every operation, and every Organization route runs in one bound transaction. |
| [Web application](docs/concepts/web-app.md) | Built | The frame, the generated client and the pages that show the server's state and contract. |
| [Entry ledger](docs/concepts/ledger.md) | Built | One entry for each change, written with it and insert only. |
| [Audit trail](docs/concepts/audit-trail.md) | Built | An Organization reads its own entries, and the operator the installation's, and every read is itself recorded. |
| [Trail pages](docs/concepts/trail-pages.md) | Built | The browser pages that search a trail by one filter and a window, newest first, and say why a search was not answered. |
| [Blob storage](docs/concepts/blob.md) | Built | The bytes of each Organization, sealed, under its own prefix, kept for the time its policy says and gone with it. |
| [Operator access](docs/concepts/operator-access.md) | Built | The installation's operators sign in with passkeys, starting from a one-time code the host prints. |
| [Organizations and their people](docs/concepts/organization-people.md) | Built | An operator creates an Organization and invites its first Owner; people sign in to it with passkeys as members with roles. |
| [Modules](docs/concepts/modules.md) | Built | A feature declares what it adds in one manifest, and changes an Organization's data only through a unit of work that refuses a change with no entry. |
| [Projects](docs/concepts/projects.md) | Built | The folders of an Organization, nested, moved with their old paths still leading to them, frozen when archived, and the one place each resource of a module lives. |
| [API explorer](docs/concepts/api-explorer.md) | Built | Every operation of the served contract, each at its own address, and a form that sends it with the browser's session. |
| [Stations](docs/concepts/next/stations.md) | Building | The program on the customer's side, which connects outbound only. |
| [Storage placement](docs/concepts/next/storage-placement.md) | Building | One interface for stored bytes, with a placement chosen per Organization. |
| [Records](docs/concepts/next/records.md) | Building | One record store seen as a dependency graph, an inventory and a change ledger. |
| [Identity and access](docs/concepts/next/identity-and-access.md) | Building | People, Stations and automated agents under one permission system. |
| [Pipelines](docs/concepts/next/pipelines.md) | Building | Steps that are an image plus commands, run as Flights on Stations, with Clearances and Launches. |
| [Git hosting](docs/concepts/next/git-hosting.md) | Building | Built-in repositories and pull requests, or a connection to an outside Git host. |
| [Shared library and extensions](docs/concepts/next/library.md) | Planned | Steps and templates published by Git tag and pinned exactly; three ways to extend the platform. |
| [Machines and images](docs/concepts/next/machines.md) | Planned | Delivery to virtual machines and servers in fleets, and images of every kind built once and rolled out by digest. |
| [Device management](docs/concepts/next/devices.md) | Building | Phones, tablets, laptops and desktops enrolled as assets, configured by profiles, checked for compliance, with setup profiles that teach. |
| [Vault and secrets](docs/concepts/next/vault.md) | Building | A secret resolver exists on the main branch; wiring it into steps and the fuller masker are being built, and entries, bindings and connectors are planned. |
| [Registry and packages](docs/concepts/next/registry.md) | Planned | The platform will serve its own container registry, Helm charts and packages, and take in outside images only after a scan and an approval. |
| [Delivery](docs/concepts/next/delivery.md) | Planned | A Flight will end in a recorded Launch of an environment, verified, with Clearances, and undone by the same record when it fails. |
| [Work tracking and dashboards](docs/concepts/next/work-tracking.md) | Planned | Work items, boards and milestones will be records linked to commits, Flights and Launches, shown on cards of the home page. |
| [Install and operations](docs/concepts/next/operations.md) | Planned | One program for a small installation, role servers for a large one, with backups proven by a restore drill and upgrades from the previous version. |
| [Command line, MCP server and skills](docs/concepts/next/interfaces.md) | Building | Every operation will be reachable by the command line and the MCP server with the same permission check; the command line is on a branch. |
<!-- /status:areas -->

The [feature ledger](docs/reference/feature-ledger.md) lists every capability row by row with its status. This table is generated from `docs/status.json`; do not edit it by hand.

## What you can run today

- **The server** (`cmd/server`) serves the programming interface under `/v1`, the web application, and an API explorer. It needs PostgreSQL 17 with four logins, a blob store and a few secrets, and runs on Kubernetes from the manifests in `deploy/kubernetes`. The steps are in [Run the server](docs/reference/run-the-server.md).
- **People and Organizations.** An operator signs in with a passkey after a one-time code printed on the host, creates Organizations and invites their first Owner. Projects, an entry ledger and an audit trail record what happens.
- **The Station** (`cmd/station`) joins a pool with a join code, signs its own requests, claims work, renews its lease and reports the result. See [Run a Station](docs/guide/run-a-station.md).
- **Git hosting** holds repository records. With the Git listener on (`-git-listen`), it serves clone and fetch of public repositories over HTTPS with its limits. Push and private fetch wait for a credential.

Pipelines do not yet run from end to end. Push waits for a credential, and SSH, pull requests and most ref rules are not built. The [roadmap](docs/roadmap.md) says what is scheduled next.

## Developing Launchway

The gates, the judge, the rules and the make targets are this project's own development practice. They bind no one who uses the platform; see [Developing Launchway](docs/development/index.md).

You need Go (the version in `go.mod`), `make`, `git`, `curl`, `tar`, `xz` and a C compiler, and network access for the first run. The tests that need a database use a throwaway PostgreSQL server that the make targets start with Podman.

```text
make check      # every gate, in the order the pipeline runs them, with the time each took
make help       # the gates one by one
```

The documentation site is built from `docs/` ([how](docs/development/this-site.md)) and published under the path `/launchway/`.

## Links

- [Documentation](docs/index.md) and the [roadmap](docs/roadmap.md)
- [Contributing](CONTRIBUTING.md), [code of conduct](CODE_OF_CONDUCT.md), [governance](GOVERNANCE.md) and [support](SUPPORT.md)
- [Security policy](SECURITY.md)
- License: AGPL-3.0-only, see [LICENSE](LICENSE); see [LICENSING.md](LICENSING.md) and [COPYRIGHT](COPYRIGHT)
