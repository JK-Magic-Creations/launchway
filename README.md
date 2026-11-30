# Launchway

**CI/CD and Git hosting in one product you run yourself.** The server needs a database and Git; Runners need only a machine that can reach the server.

[![CI](https://github.com/JK-Magic-Creations/launchway/actions/workflows/ci.yml/badge.svg)](https://github.com/JK-Magic-Creations/launchway/actions/workflows/ci.yml)
[![Docs](https://github.com/JK-Magic-Creations/launchway/actions/workflows/docs-pages.yml/badge.svg)](https://jk-magic-creations.github.io/launchway/)
[![License: AGPL-3.0](https://img.shields.io/badge/license-AGPL--3.0-blue.svg)](LICENSE)

![A Flight in Launchway: the steps listed by stage, install first, then unit-tests and audit together, then e2e and bundle, with the log of the selected step beside them.](docs/public/images/landing/run.png)

## What works today

**Build and test**

- **Pipelines as a graph.** Steps that can run together are drawn side by side. A failed Flight (run) says
  which step failed and why, in plain words, and you can re-run from any step. ([Pipelines](docs/guide/pipelines.md))
- **Shared pipelines.** Keep templates in a library in Git, pin a version, and give each one typed
  inputs; start a new repository from a ready-made starter. ([Libraries](docs/guide/libraries.md), [starters](docs/guide/starters.md))
- **Fast repeat runs.** Build caches shared by every runner, scoped so a pull request cannot poison the
  main branch. ([Build caches](docs/guide/build-caches.md))
- **Test reports.** Every Flight gets a test report: test results, coverage and flaky tests, for
  that Flight and over time. ([test report](docs/guide/the-test-report.md), [test results](docs/guide/test-reports.md))
- **Security on by default.** Scans for vulnerabilities and leaked secrets, policies that
  can block a merge or a Launch, and dependency updates that open the update pull requests for you.
  ([Security findings](docs/guide/security-findings.md), [policies](docs/guide/repository-policies.md),
  [dependency updates](docs/guide/dependency-updates.md))
- **Bring your pipelines.** The importer turns an existing pipeline file into a Launchway one.
  ([Move your pipelines](docs/guide/move-your-pipelines.md))

**Deliver**

- **Delivery you can check.** Launches are verified against your metrics and logs, wait for Clearances
  when you ask them to, and can roll back on their own when something is wrong.
  ([Deployments](docs/guide/deployments.md), [verification](docs/guide/verification.md))
- **Switches.** A Switch (feature toggle) turns a feature on or off without a new Launch: rules, segments,
  percentage rollouts, schedules, approvals and history, with Go and JavaScript SDKs and OpenFeature providers. ([Switches](docs/guide/feature-toggles.md))
- **Releases.** Cut, publish and promote releases, with checklists and downloads, and see whether commits and tags are signed.
  ([Releases](docs/guide/releases.md), [verified commits](docs/guide/verified-commits.md))
- **Insights.** Deployment frequency, lead time, change failure rate and time to restore, from what
  Launchway already records. ([Measuring delivery](docs/guide/measuring-delivery.md))

**Code and work**

- **Git hosting.** Repositories with pull requests, reviews and merge rules, over HTTPS and SSH; browse,
  search and edit code in the browser. ([Pull requests](docs/guide/pull-requests.md), [Git over SSH](docs/guide/git-over-ssh.md))
- **Your Git host, or ours.** Connect repositories that live on another Git host and keep the same
  features. ([Outside hosts](docs/guide/outside-host.md))
- **Work tracking.** Items, boards, sprints and their links to code. ([Tracking work](docs/guide/tracking-work.md))

**Everywhere**

- **One capability, every way in.** The web interface, the HTTP API, the command line and the MCP
  server do the same things, so an AI assistant can work with Launchway too. ([Agents](docs/guide/agents.md))
- **Runs where you run.** The server installs on Kubernetes with a Helm chart, and Runners can be any
  machine, with no Kubernetes needed, because they only ever connect out. Today it also runs as one
  program on a laptop or a single server with an embedded database; that mode is being replaced (see
  [Where it is going](#where-it-is-going)). ([Install](docs/howto/install-in-ten-minutes.md))
- **Accessible.** The web interface is built and tested for WCAG 2.2 level AA.

| Home | A pull request | A failed Flight |
|---|---|---|
| [![Home: what needs you, the queue, security findings and delivery measures](docs/images/tour/home-light.png)](docs/demo.md) | [![A pull request that cannot merge yet, with its checks](docs/images/tour/pull-request-light.png)](docs/demo.md) | [![A failed Flight: what went wrong and how to continue](docs/images/tour/run-failed-light.png)](docs/demo.md) |

The pictures come from a demo server with made-up data; [see them all](docs/demo.md).

## Quick start

You need Go 1.27.4 or newer, Node 24 or newer, Git, and Podman or Docker for steps that run in
containers.

```sh
git clone https://github.com/JK-Magic-Creations/launchway.git
cd launchway
make run          # then open http://127.0.0.1:8080
```

This builds Launchway, makes four small demo repositories next to your clone and starts a server on
your machine, with an embedded database and no sign-in because it listens only on a loopback address.
Turn on sign-in before anyone else can reach a server. Launchway is early software. This one-program
mode is for trying it out: to run it for a team, use the Helm chart on a Kubernetes cluster
([Install on Kubernetes](docs/howto/install-kubernetes.md)), which is the install going forward.
[Try the demo](docs/demo.md) walks through what to click.

## Where it is going

Planned, and not built yet: PostgreSQL as the only supported database (the embedded database mode goes
away), the Helm chart on Kubernetes as the only install of the server, artifacts and reports kept in
object storage, everything sensitive encrypted at rest, and a hosted service made of cells, with
self-hosting the same product. A Runner never needs Kubernetes. The [roadmap](docs/roadmap-list.md)
says what is built, in progress and planned.

## Learn more

- [Documentation](https://jk-magic-creations.github.io/launchway/): the [overview](docs/start/overview.md),
  [tutorials](docs/tutorials/index.md), the [user guide](docs/guide/index.md),
  [how-to guides](docs/howto/index.md) and [reference](docs/reference/index.md).
- Learn: the same documentation is inside the product, under **Learn** in the sidebar.
- [Roadmap](https://jk-magic-creations.github.io/launchway/roadmap.html) ([as a list](docs/roadmap-list.md)):
  what is built and what is next.
- [Contributing](CONTRIBUTING.md), [security policy](SECURITY.md) and [versions and support](SUPPORT.md).

## License

Launchway is free software under the [GNU Affero General Public License, version 3](LICENSE).
[LICENSING.md](LICENSING.md) explains what that means for you.

## Words

Launchway's own words (Organization, Group, Project, Repository, Flight, Launch, Clearance, audit log and the rest) are listed in the [vocabulary](docs/reference/vocabulary.md); every one can be renamed. These are ordinary words used descriptively. Launchway is not affiliated with or endorsed by any military service.
