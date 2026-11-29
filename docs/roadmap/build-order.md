# How the build is ordered

<p class="rm-crumbs"><a href="../roadmap.html">Roadmap</a> › Areas › Build order · <a href="../roadmap-list.html">as a list</a></p>

The order follows what has to be true before what, and then what is most valuable. It is not a schedule: there are no dates, and plans change. An item moves to Available only when it is merged, tested and documented. <!-- roadmap-status --> **Status.** As of 28 November 2026. This page describes an order, not a schedule. <!-- /roadmap-status -->

## The phases at a glance

```mermaid
flowchart TD
  Now["Built now<br/>hosting, pull requests and review,<br/>interface, failures say why, scans,<br/>rollback after success"]
  Building["Built, in final integration<br/>installer and built-in accounts,<br/>encryption at rest, cache correctness,<br/>waiting for room, dependency updates"]
  First["First<br/>zero-downtime on Kubernetes,<br/>Argo CD views, network path,<br/>database failover"]
  Second["Second<br/>toggles and settings as rollouts,<br/>DNS and Istio, database changes,<br/>clusters and workloads"]
  Third["Third<br/>hosts, serverless, chaos and<br/>performance, autoscaling, built-in vault"]
  Later["Later<br/>virtual machines, sites and failover,<br/>more meshes, certification"]
  Now --> Building --> First --> Second --> Third --> Later
```

Each phase uses the one before it. Delivery comes before the network and cluster views because their proofs and findings are what a deployment checks.

## The order we are building in

After what is already in progress (the release with encryption at rest, built-in sign-in and the cache fixes, the guided installer, queueing and limits, the delivery gaps and dependency updates), the order is:

1. One combined, tested build, and moving the repositories onto Launchway itself.
2. Standards for every repository, on by default.
3. Polished test reports as web pages and PDF.
4. Adapters for the tools teams already use.
5. The model gateway.
6. Runner placement: load-aware runners on personal machines first, then a build’s parallel steps spread across machines, size hints and fairness.
7. The track towards the first outside user: the files-on-your-machines mode and the wall between Organizations, then the opening stages.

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
