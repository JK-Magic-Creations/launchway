---
title: "Feature ledger: Registry, Helm and packages"
level: reference
status: next
question: "Which capabilities does the platform specify in registry, Helm and packages, and where is each specified?"
---

# Feature ledger: Registry, Helm and packages

**In short.** 16 capabilities in this area. Every row is planned: blob storage has object kinds for image layers and packages, and nothing serves them yet. The design notes and statuses are explained on the [feature ledger](../feature-ledger.md).

**Up:** [Feature ledger](../feature-ledger.md)

### Container registry

| Capability | Design note | Specified in | Status |
|---|---|---|---|
| The platform serves its own container registry: pull and push of images by tag and by digest | - | [Server roles: Catalog of roles](../../architecture/server-roles.md#catalog-of-roles) | Planned |
| Referrers list the signatures and bills of materials attached to an image | - | [Server roles: Catalog of roles](../../architecture/server-roles.md#catalog-of-roles) | Planned |
| Helm charts are stored and pulled as registry artifacts | - | [Server roles: Catalog of roles](../../architecture/server-roles.md#catalog-of-roles) | Planned |
| Layers are encrypted for the Organization and never shared between Organizations | - | [Blob storage: Upload and commit](../../architecture/blob/index.md) | Planned |
| A repository can make its tags immutable | - | [Server roles: Catalog of roles](../../architecture/server-roles.md#catalog-of-roles) | Planned |
| Retention rules and quotas per repository, with garbage collection that does not pause pushes and never deletes an image that is deployed | - | [Server roles: Catalog of roles](../../architecture/server-roles.md#catalog-of-roles) | Planned |
| Pulls are counted, not logged one by one | - | [Server roles: Catalog of roles](../../architecture/server-roles.md#catalog-of-roles) | Planned |
| A pull-through cache and replication between registries | - | [Server roles: Catalog of roles](../../architecture/server-roles.md#catalog-of-roles) | Planned |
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
| A connector pushes a built image to an outside registry, and its credential is a vault entry bound to that registry host | - | [Server roles: Catalog of roles](../../architecture/server-roles.md#catalog-of-roles) | Planned |
| A push to an outside registry is recorded in the same schema as a push to ours | - | [Server roles: Catalog of roles](../../architecture/server-roles.md#catalog-of-roles) | Planned |
| A connector resolves a tag in an outside registry to a digest | - | [Server roles: Catalog of roles](../../architecture/server-roles.md#catalog-of-roles) | Planned |
