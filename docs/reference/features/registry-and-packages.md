---
title: "Feature ledger: Registry, Helm and packages"
level: reference
status: next
question: "Which capabilities does the platform specify in registry, Helm and packages, and where is each specified?"
---

# Feature ledger: Registry, Helm and packages

**In short.** 15 capabilities in this area. Every row is planned: blob storage has object kinds for image layers and packages, and nothing serves them yet. Encryption of registry blobs per Organization and deduplication only inside one Organization are rows of [Kernel parts](kernel-parts.md) and [Pipeline execution](pipeline-execution.md), not repeated here. The design notes and statuses are explained on the [feature ledger](../feature-ledger.md).

**Up:** [Feature ledger](../feature-ledger.md)

### Container registry

| Capability | Design note | Specified in | Status |
|---|---|---|---|
| The platform serves its own container registry: pull and push of images by tag and by digest | - | [Server roles: Catalog of roles](../../architecture/server-roles.md#catalog-of-roles) | Planned |
| Referrers list the signatures and bills of materials attached to an image | - | [Server roles: Catalog of roles](../../architecture/server-roles.md#catalog-of-roles) | Planned |
| Helm charts are stored and pulled as registry artifacts | - | [Server roles: Catalog of roles](../../architecture/server-roles.md#catalog-of-roles) | Planned |
| A repository can make its tags immutable | - | [Server roles: Catalog of roles](../../architecture/server-roles.md#catalog-of-roles) | Planned |
| Retention rules and quotas per repository, with garbage collection that does not pause pushes and never deletes an image that is deployed | - | [Server roles: Catalog of roles](../../architecture/server-roles.md#catalog-of-roles) | Planned |
| Pulls are counted, not logged one by one | - | [Server roles: Catalog of roles](../../architecture/server-roles.md#catalog-of-roles) | Planned |
| A cache that serves only images and packages already taken in, scanned and approved, so no Flight reaches an outside registry; approved artifacts can be replicated between registries of the Organization | - | [Server roles: Catalog of roles](../../architecture/server-roles.md#catalog-of-roles) | Planned |
| An image from outside is pulled in, scanned, approved and stored before a Flight may use it | - | [Server roles: Catalog of roles](../../architecture/server-roles.md#catalog-of-roles) | Planned |

### Packages

| Capability | Design note | Specified in | Status |
|---|---|---|---|
| A package registry for npm, PyPI, Maven, Go modules and generic files | - | [Server roles: Catalog of roles](../../architecture/server-roles.md#catalog-of-roles) | Planned |
| A Terraform module registry and a Terraform state backend with locking | - | [Server roles: Catalog of roles](../../architecture/server-roles.md#catalog-of-roles) | Planned |
| Ansible content stored and fetched through the platform | - | [Server roles: Catalog of roles](../../architecture/server-roles.md#catalog-of-roles) | Planned |
| A published package version is immutable and can be yanked but not replaced | - | [Server roles: Catalog of roles](../../architecture/server-roles.md#catalog-of-roles) | Planned |

### Connectors to outside registries

| Capability | Design note | Specified in | Status |
|---|---|---|---|
| A Station pushes a built image to an outside registry with a credential that is a vault entry bound to that registry host and opened only on that Station | - | [Server roles: Catalog of roles](../../architecture/server-roles.md#catalog-of-roles) | Planned |
| A push to an outside registry is recorded in the same schema as a push to ours | - | [Server roles: Catalog of roles](../../architecture/server-roles.md#catalog-of-roles) | Planned |
| A connector resolves a tag in an outside registry to a digest | - | [Server roles: Catalog of roles](../../architecture/server-roles.md#catalog-of-roles) | Planned |
