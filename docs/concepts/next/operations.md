---
title: "Install and operations"
level: concepts
status: in-development
question: "How will an installation be installed, backed up, upgraded and watched?"
---

# Install and operations

**In short.** A small installation will run every role in one process with nothing to configure, and a large one will place roles on their own servers. A chart installs it, backups will cover the database and the blob store together and be proven by a restore drill, and upgrades will run from the previous version without downtime.

::: warning Building
The Helm chart is built: it installs the server, the Git role, a Station that runs steps on the Kubernetes executor and the migrations, with network policies, and takes no secret as a value; the Station has an image built in the repository, and the server refuses to start on a public Git address that is not a lower-case https address ([Install on Kubernetes](../../guide/install-on-kubernetes.md)). A nightly backup of the database and the blob store with a weekly restore drill is built ([Back up and restore](../../guide/backup-and-restore.md)); the Git server's repositories are not in it yet. Metrics, upgrades from the previous version, support bundles and offline bundles are planned.
:::

**Up:** [Product model](../product-model.md)  
**Down:** [Server roles: Single-process mode](../../architecture/server-roles.md#single-process-mode) · [Feature ledger: Install, operations and migration](../../reference/features/operations-and-migration.md)

The **control plane** holds records and rules. **Role servers** do the work that must sit near customers: the Git listener, the registry, devices. In **single-process mode** one program runs them all.

## The problem it solves

A platform that is hard to install, back up or upgrade is not trusted with a company's code. The design makes the small case one command and the large case the same parts placed apart, with a restore drill as part of the release check.

## What a person does

| Step | One developer | An enterprise |
|---|---|---|
| Install | One program. | A chart with a login for each database role and a migrate job. |
| Protect | A backup of database and blobs. | A restore drill; metrics and alert rules. |
| Upgrade | From the previous version. | Ordered steps, readiness and draining, an offline bundle for sealed sites. |

## Guarantees

| Guarantee | Meaning | Held by |
|---|---|---|
| One control plane protocol | Roles and the control plane use an agreed pair of versions. | [Server roles: Versions and compatibility](../../architecture/server-roles.md#versions-and-compatibility) |
| Roles share no credentials | Each role has its own key, enrollment and store login. | [Server roles](../../architecture/server-roles.md) |

## How it fits

```mermaid
%% alt: A small installation runs every role in one process; a large one places role servers beside the control plane, and backups cover the database and the blob store together.
flowchart LR
  CP["control plane"]
  RS["role servers"]
  DB["database"]
  BS["blob store"]
  BK["backup and restore drill"]
  CP --- RS
  CP --> DB
  CP --> BS
  DB --> BK
  BS --> BK
```

*Figure: a backup is complete only when it holds the database and the blob store together.*

## What it is not

It is not a managed service. A customer who runs it owns the backups and the keys.

## Go deeper

- [Server roles](../../architecture/server-roles.md) and the [operations ledger](../../reference/features/operations-and-migration.md).
