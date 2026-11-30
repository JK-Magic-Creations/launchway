# Installing Launchway

<p class="rm-crumbs"><a href="../roadmap.html">Roadmap</a> › Areas › Installing Launchway · <a href="../roadmap-list.html">as a list</a></p>

Installing should be simple, and the same for everyone: open the address, sign in and be guided. <!-- roadmap-status --> **Status.** As of 29 November 2026. Of the 24 milestone items on this page: 9 available, 3 in progress, 12 planned. <!-- /roadmap-status --> **In short:** in progress, in [Milestone 1](milestone-1.md). A cluster is assumed; no secrets manager, identity provider or other tool is.

## The chart is the install

```mermaid
flowchart TD
  Q["Plain questions<br/>and pre-flight checks"] --> C["A Helm chart<br/>on a Kubernetes cluster"]
  C --> D["PostgreSQL and an<br/>S3-compatible object store"]
  C --> B["Open the address in a browser"]
  B --> W["Sign in with the one-time setup code,<br/>then the first-run wizard"]
```

Launchway’s server is installed by a Helm chart on a Kubernetes cluster, which can be a small cluster on one machine. A Runner never needs Kubernetes: it runs on a laptop or any machine and connects out to the server, as today. The questions, the checks and the sensible defaults for a small cluster and for a highly available one sit on top of the chart; they never replace it. Launchway has no cluster installer of its own. Once it is running it can install the products it needs itself. **Today:** `launchway install` can still set up a single machine with no cluster and an embedded database; that mode is being removed, and the chart is becoming the only install.

## What the chart does for you

A handful of values starts a secure, working installation. The chart creates the root key, the database password and the first administrator’s setup once and keeps them across upgrades, even when a GitOps controller renders it. It ships default-deny network policies and restricted pods, and nothing is exposed publicly by default.

## Upgrades and rolls back (rollbacks) {#upgrades-and-rollbacks}

The aim is that an upgrade is "change the version, nothing else", by `helm upgrade`, a GitOps controller, the image first or the chart first, and that a roll back works. `make test-upgrade` is the release gate: it upgrades the previous release to this one by each method on a throwaway cluster and rolls back, and a release is not cut unless it is green (see [Releasing](../development/releasing.md)). **What is true today:** the matrix runs against a simulated GitOps controller, not a real Argo CD, and against one network plugin (kind's default); the previous release's chart has a closed values schema, so a roll back to it needs unknown values removed first; installations upgraded onto a cluster that enforces policy must list what the servers reach in `extraEgress`. The first install-time check of a cluster's network policy exists (`launchway doctor network`); the server itself cannot see the cluster's policy objects, so its start-up warning names the check rather than running it.

## The first-run wizard

After the first sign-in, the browser walks through naming your organization, sign-in (keep the built-in accounts or connect a provider, tested before you switch), encryption status and a backup of the root key, a runner, Git hosting, importing repositories and a first pipeline.

## What comes next

Pointing a server with no cluster at a supported small Kubernetes and checking it is ready, a check of every cluster feature Launchway needs with a fix or a labeled trial option for each one missing, and an offline bundle for networks with no internet. Anything not built yet is shown as coming, never as a choice that fails.

Go back to the [Roadmap](../public/roadmap.html).
