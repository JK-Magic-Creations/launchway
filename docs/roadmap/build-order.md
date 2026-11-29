# How the build is ordered

<p class="rm-crumbs"><a href="../roadmap.html">Roadmap</a> › Areas › Build order · <a href="../roadmap-list.html">as a list</a></p>

The order follows what has to be true before what, and then what is most valuable. It is not a schedule: there are no dates, and plans change. An item moves to Available only when it is merged, tested and documented. <!-- roadmap-status --> **Status.** As of 28 November 2026. This page describes an order, not a schedule. <!-- /roadmap-status -->

## The phases at a glance

```mermaid
flowchart TD
  Now["Built now<br/>hosting, pull requests and review,<br/>interface, failures say why, scans,<br/>installer, built-in accounts, change records,<br/>audit chain, rollback after success"]
  Building["In progress<br/>isolation between Organizations,<br/>encryption of stored files,<br/>the interface walk, hardening"]
  First["First<br/>zero-downtime on Kubernetes,<br/>Argo CD views, network path,<br/>database failover"]
  Second["Second<br/>toggles and settings as rollouts,<br/>DNS and Istio, database changes,<br/>clusters and workloads"]
  Third["Third<br/>hosts, serverless, chaos and<br/>performance, autoscaling, built-in vault"]
  Later["Later<br/>virtual machines, sites and failover,<br/>more meshes, certification"]
  Now --> Building --> First --> Second --> Third --> Later
```

Each phase uses the one before it. Delivery comes before the network and cluster views because their proofs and findings are what a deployment checks.

## The order we are building in

The order is the same one the [roadmap](../public/roadmap.html) lists:

1. Finishing isolation between Organizations, so several can share one installation without seeing each other.
2. Walking every page of the interface, so each is consistent, plain and complete.
3. Hardening what is built: checks in the pipeline, availability, backups and access control.
4. Then the planned themes: connections, secrets and identity; sites and the ways to run; publishing, promotion and Artifacts; Launches, Projects and dashboards; and a cleaner pipeline syntax.

Some work is parked for later and marked Later where it appears: preview environments for pull requests, progressive rollouts without a GitOps controller, a built-in Helm step and release groups beyond what is built.

## Why this order

```mermaid
flowchart LR
  A["See"] --> B["Explain"] --> C["Control"] --> D["Create"]
```

In nearly every area the order is the same: first see what is there, then explain what is wrong in a sentence, then control it safely, and last create and change it through Git. Seeing and explaining come first because that is what people ask for first, and control needs the access that seeing proves out.

## Where each part sits

| Part | Milestone | When |
|---|---|---|
| Host your code, run your pipelines | [1](milestone-1.md) | Now |
| Share and reuse across Repositories | [2](milestone-2.md) | Next |
| Zero-downtime delivery and Argo CD | [8](milestone-8.md) | Next |
| Installing Launchway | [1](milestone-1.md) | Now |
| Build tools and caches, the developer experience | [2](milestone-2.md) | Next |
| Configuration as code, platform services, the golden path | [3](milestone-3.md) | Next |
| Dependency order and releases | [5](milestone-5.md) | Later |
| Network and traffic | [9](milestone-9.md) | Next |
| Databases | [10](milestone-10.md) | Next |
| Kubernetes and virtual machines | [11](milestone-11.md) | Next |
| Security and trust | [12](milestone-12.md) | Next |
| Hosted service and protected demonstration | [7](milestone-7.md) | Later |

Go back to the [Roadmap](../public/roadmap.html).
