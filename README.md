<p align="center"><img src="docs/public/logo.svg" alt="Launchway" width="72" height="72"></p>

# Launchway

**Git hosting, pipelines and delivery in one platform, with every Organization walled off and every action on the record.**

Launchway is being built as one platform for Git hosting, pipelines and delivery. What works today is the foundation and the first parts of the platform: Organizations walled off from each other in the database, an entry ledger and audit trail, people and operators who sign in with passkeys, Projects, sealed blob storage, a Station program that joins and claims work, the first part of Git hosting and of pipelines, a command line, and a tools endpoint for agents. [Where it stands](#where-it-stands) says exactly which parts are built, and [What you can run today](#what-you-can-run-today) says what to try.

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
Of 34 parts of the platform, 16 are built, 15 are being built and 3 are planned. Updated 2026-12-21.
<!-- /status:counts -->

<!-- status:areas -->
| Area | Status | In one sentence |
|---|---|---|
| [Organizations and isolation](docs/concepts/tenancy.md) | Built | A row-level policy in the database isolates Organizations from each other. |
| [Data layer](docs/concepts/data-layer.md) | Built | All database access goes through one layer with bounded time, four logins, each with one holder, and checked migrations. |
| [Expression language](docs/concepts/expressions.md) | Built | One language for conditions and values, checked when saved and metered when run. |
| [Job queue](docs/concepts/job-queue.md) | Built | Background work is kept in the database and shared fairly between Organizations. |
| [Encryption at rest](docs/concepts/encryption-at-rest.md) | Building | Stored secrets and customer content are sealed under a key of each Organization. |
| [Data classification](docs/concepts/data-classification.md) | Built | Every table and column declares what it holds, and the build refuses a protected value in the clear. |
| [API](docs/concepts/api.md) | Built | One contract describes every operation, and every Organization route runs in one bound transaction. |
| [Web application](docs/concepts/web-app.md) | Built | The frame, the generated client, a home page for each signed-in person, the lists of repositories and pipelines, a repository's page with its files, branches, tags and commits, a pipeline's page with its runway and recent runs, a run's page with its steps, logs and artifacts, the pages for Stations, SSH keys and deploy keys, in-product lessons, and the pages that show the server's state and contract; the pages of one Project show sample data in development builds only. |
| [Entry ledger](docs/concepts/ledger.md) | Built | One entry for each change, written with it and insert only. |
| [Audit trail](docs/concepts/audit-trail.md) | Built | An Organization reads its own entries, and the operator the installation's, and every read is itself recorded. |
| [Trail pages](docs/concepts/trail-pages.md) | Built | The browser pages that search a trail by one filter and a window, newest first, and say why a search was not answered. |
| [Blob storage](docs/concepts/blob.md) | Built | The bytes of each Organization, sealed, under its own prefix, kept for the time its policy says and gone with it. |
| [Operator access](docs/concepts/operator-access.md) | Built | The installation's operators sign in with passkeys, starting from a one-time code the host prints. |
| [Organizations and their people](docs/concepts/organization-people.md) | Built | An operator creates an Organization and invites its first Owner; people sign in to it with passkeys as members with roles. |
| [Modules](docs/concepts/modules.md) | Built | A feature declares what it adds in one manifest, and changes an Organization's data only through a unit of work that refuses a change with no entry. |
| [Projects](docs/concepts/projects.md) | Built | The folders of an Organization, nested, moved with their old paths still leading to them, frozen when archived, and the one place each resource of a module lives. |
| [API explorer](docs/concepts/api-explorer.md) | Built | Every operation of the served contract, each at its own address, and a form that sends it with the browser's session. |
| [Inventory](docs/concepts/next/inventory.md) | Building | Products that group Projects, the facts each Project carries, identifiers and custom fields an Organization defines, and one searchable list of Projects; health, components and security results are not in it yet. |
| [Stations](docs/concepts/next/stations.md) | Building | The program on the customer's side, which connects outbound only: it joins with a code, claims work, runs a Flight's steps in a container or a Kubernetes pod, pushes mirrors, and ships as an image with a Helm chart; a page in the web application connects and revokes Stations. |
| [Storage placement](docs/concepts/next/storage-placement.md) | Building | The bytes of each Organization are stored through one interface; choosing where each kind of content is held, per Organization, is not built. |
| [Records](docs/concepts/next/records.md) | Building | A change ledger written with every change, and the software graph's write path; reading what depends on what, and the inventory of what runs, are not built. |
| [Identity and access](docs/concepts/next/identity-and-access.md) | Building | People with passkeys, SSH keys and deploy keys, API tokens, service accounts and Stations are principals under one permission check; members can sign in through an outside identity provider (OpenID Connect); groups are planned. |
| [Pipelines](docs/concepts/next/pipelines.md) | Building | A pipeline is a record of a Project; a push or a person starts a Flight, a Station plans it from the pipeline file and runs its steps, grants decide which pipelines may use a secret, and a step's log is read while it runs and its artifacts are kept and downloaded; Clearances and Launches are not built. |
| [Git hosting](docs/concepts/next/git-hosting.md) | Building | Built-in repositories with clone, fetch and push over HTTPS and SSH, deploy keys, push mirrors to outside hosts, rules that protect branches and tags at every push, reading branches, commits and files through the API, and pull requests that can be opened, read, listed, edited, closed and reopened, with their revisions, files and diffs; reviews and merging are not built. |
| [Shared library and extensions](docs/concepts/next/library.md) | Planned | Steps and templates published by Git tag and pinned exactly; three ways to extend the platform. |
| [Machines and images](docs/concepts/next/machines.md) | Planned | Delivery to virtual machines and servers in fleets, and images of every kind built once and rolled out by digest. |
| [Device management](docs/concepts/next/devices.md) | Building | Phones, tablets, laptops and desktops will be enrolled as assets, configured by profiles and checked for compliance; the device records and the role-server records are built, the rest is planned. |
| [Vault and secrets](docs/concepts/next/vault.md) | Building | A Station resolves a secret reference at the moment of use from its own files, a secret manager or Kubernetes Secrets and hides the value, in several encodings, from everything it writes; the vault module keeps entries; naming an entry in a pipeline, bindings and the platform store are planned. |
| [Registry and packages](docs/concepts/next/registry.md) | Building | A first slice of the container registry is built: push and pull of images and Helm charts with standard clients, inside one Organization, signed in with an access token, with rights held in the whole Organization. Not built: the other package formats, the bearer token flow, referrers, anonymous pull, retention, scanning and taking in outside images. |
| [Delivery](docs/concepts/next/delivery.md) | Building | Tiers, environments in promotion order with their protection, windows and freezes, and the check of whether a launch may go are built; Launches, Clearances, promotion and rollback are not. |
| [Feature toggles](docs/architecture/toggles/index.md) | Building | The evaluator is built; the toggles module keeps boolean toggles of a Project and their state in each environment by its id, and answers an evaluation through it; the state of a toggle is kept in the clear, not sealed (an exception, noted on the page); segments, other value types, SDKs and a web page are not built. |
| [Work tracking and dashboards](docs/concepts/next/work-tracking.md) | Planned | Work items, boards and milestones will be records linked to commits, Flights and Launches, shown on cards of the home page. |
| [Install and operations](docs/concepts/next/operations.md) | Building | A Helm chart installs the server, the Git role and a Station that runs steps on the Kubernetes executor, from images built in the repository, and checks the server's public Git address; a nightly backup of the database, the blob store and the Git repositories is proven by a weekly restore drill; upgrades and support bundles are planned. |
| [Command line, MCP server and skills](docs/concepts/next/interfaces.md) | Building | One command for each operation of the contract, a tools endpoint for agents, and a safety mark that keeps decisions with people; skills and streams are planned. |
<!-- /status:areas -->

The [feature ledger](docs/reference/feature-ledger.md) lists every capability row by row with its status. This table is generated from `docs/status.json`; do not edit it by hand.

## What you can run today

- **The server** (`cmd/server`) serves the programming interface under `/v1`, the web application, and an API explorer. It needs PostgreSQL 17 with four logins, a blob store and a few secrets. It runs on Kubernetes from the Helm chart in `deploy/chart`, which also installs the Git role and a Station; see [Install on Kubernetes](docs/guide/install-on-kubernetes.md) and [Run the server](docs/reference/run-the-server.md).
- **People and Organizations.** An operator signs in with a passkey after a one-time code printed on the host, creates Organizations and invites their first Owner. Projects, an entry ledger and an audit trail record what happens.
- **Git hosting, first part.** Create, read, rename, archive, delete and restore repositories, and set their visibility. With the Git listener on (`-git-listen`), clone and fetch of public repositories work over HTTPS at `/{organization}/{name}.git`, with limits. With the SSH listener on (`-git-ssh-listen`, with `-git-ssh-host-key-file`), a person who has registered a public key clones, fetches and pushes over SSH.
- **Headless access.** The `launchway` command (`cmd/launchway`) makes one command of each operation a token can reach, from the contract the server serves, with table, JSON and YAML output, paging, idempotency keys, ETags and confirmation of destructive commands. A tools endpoint serves the same operations to an agent that holds a token over the Model Context Protocol, and never offers a decision as a tool.
- **Pipelines, first part.** A pipeline is a record of a Project with a checked pipeline file, and a person can start a Flight by hand, read it and list its steps.
- **The Station** (`cmd/station`) joins a pool with a join code, signs its own requests, claims work, renews its lease and finishes it. It has a container executor and a masker that hides secrets from its output, which `station run` does not yet start, so it hands each pipeline item back. See [Run a Station](docs/guide/run-a-station.md).

### Try it from a terminal

```text
go build -o launchway ./cmd/launchway
launchway auth login --server "$SERVER" --org acme --token-stdin < token-file
launchway help
launchway git list-repositories --output table
launchway git create-repository --name payments --visibility private
```

A server needs a token for this, and no operation makes one yet: a token is made by the server's tests and tools today. The [command-line guide](docs/guide/command-line.md) explains each step and its limits.

### Not yet

- **Push.** Git push over HTTPS and fetch of a private repository over HTTPS wait for sign-in to be wired to a token. SSH for Git is built.
- **Pipelines from a push.** A Station does not yet run a Flight's steps from end to end, and a push starts no Flight.
- **Pull requests, push rules, the shared library, the registry, delivery, the software graph, device agents, AI features, compliance evidence and multi-cloud delivery** are planned, not built.
- **A released binary.** You build the programs from source.

The [roadmap](docs/roadmap.md) gives the order, and the [feature ledger](docs/reference/feature-ledger.md) says row by row what is built.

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
