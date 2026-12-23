---
title: "Feature ledger: Install, operations and migration"
level: reference
status: next
question: "Which capabilities does the platform specify in install, operations and migration, and where is each specified?"
---

# Feature ledger: Install, operations and migration

**In short.** 12 capabilities in this area. The chart, its network policies and and readiness with draining are built, and backup covers a blob store on a file system, not yet a bucket; the upgrade path, support and offline bundles, metrics, and the migration tooling are planned. The design notes and statuses are explained on the [feature ledger](../feature-ledger.md).

**Up:** [Feature ledger](../feature-ledger.md)

### Install and upgrade

| Capability | Design note | Specified in | Status |
|---|---|---|---|
| A Helm chart installs the server, the Git listener and a Station, with one login for each database role and a migrate job | Chart at deploy/chart with a chart of its own for the Station, which runs on the Kubernetes executor from an image built in the repository; no secret as a value, every image by digest | [Server roles: Single-process mode](../../architecture/server-roles.md#single-process-mode) | Built |
| Network policies are installed with the chart, with each part allowed only what it needs | - | [Server roles: Single-process mode](../../architecture/server-roles.md#single-process-mode) | Built |
| Upgrade from the previous version without downtime, with the order of steps checked | - | [Server roles: Versions and compatibility](../../architecture/server-roles.md#versions-and-compatibility) | Planned |
| A support bundle gathers logs and settings with secrets removed | - | [Server roles: Single-process mode](../../architecture/server-roles.md#single-process-mode) | Planned |
| An offline bundle installs and upgrades a site with no outside access | - | [Server roles: Single-process mode](../../architecture/server-roles.md#single-process-mode) | Planned |

### Backup and metrics

| Capability | Design note | Specified in | Status |
|---|---|---|---|
| Backup and restore of the database, the blob store and the Git repositories, proven by a restore drill | [Back up and restore](../../guide/backup-and-restore.md) | [Server roles: Single-process mode](../../architecture/server-roles.md#single-process-mode) | Building |
| Metrics in a standard scrape format and alert rules for the parts of the platform | - | [Server roles: Single-process mode](../../architecture/server-roles.md#single-process-mode) | Planned |
| Readiness and draining, so a server leaves a rotation before it stops | A readiness check that looks at the database, and a drain period before the server stops | [Server roles: Single-process mode](../../architecture/server-roles.md#single-process-mode) | Built |

### Migration tooling

| Capability | Design note | Specified in | Status |
|---|---|---|---|
| Export the records of an older installation, and import them with a report of what came over | - | [Git access and integration: Import and export](../../architecture/git/access.md#import-and-export) | Planned |
| Import repositories with every ref, users, keys, mirrors, Projects, pipelines and the audit chain | - | [Git access and integration: Import and export](../../architecture/git/access.md#import-and-export) | Planned |
| Convert pipeline files and libraries from other systems, with a report of every line that could not be converted | - | [Pipeline definition: Import from other systems](../../architecture/pipelines/definition.md#import-from-other-systems) | Planned |
| A rehearsal run of the whole migration against a copy, before the real one | - | [Git access and integration: Import and export](../../architecture/git/access.md#import-and-export) | Planned |
