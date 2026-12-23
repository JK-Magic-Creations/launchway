---
title: "Feature ledger: Registry, Helm and packages"
level: reference
status: next
question: "Which capabilities does the platform specify in registry, Helm and packages, and where is each specified?"
---

# Feature ledger: Registry, Helm and packages

**In short.** 39 capabilities in this area. A first slice of the container registry is built: push and pull of images and charts with standard clients, inside one Organization. [Using the registry](../../guide/registry.md) says what works; packages other than OCI are planned. The container registry is designed on [Container registry](../../architecture/registry/index.md), which also names the kernel seams it still needs; every capability of the previous product's registry is a row here, and what the design refuses is listed at the end. Encryption of registry blobs per Organization and deduplication only inside one Organization are rows of [Kernel parts](kernel-parts.md) and [Pipeline execution](pipeline-execution.md), not repeated here. The design notes and statuses are explained on the [feature ledger](../feature-ledger.md).

**Up:** [Feature ledger](../feature-ledger.md)

### Container registry

| Capability | Design note | Specified in | Status |
|---|---|---|---|
| The platform serves its own container registry: pull and push of images by tag and by digest | OCI Distribution at `/v2/`; tried with podman, crane and helm, and with docker first against a server with a public certificate | [Container registry: The protocol surface](../../architecture/registry/index.md#the-protocol-surface) | Built |
| An upload in chunks can be continued on any server, from the offset it holds, and a whole upload in one request is taken too | Growing objects; the running hash kept sealed | [Container registry: Storage](../../architecture/registry/index.md#storage-on-blob-storage) | Built |
| A blob or manifest is stored only under the digest of its bytes; a wrong digest stores nothing | REG-3 | [Container registry: Storage](../../architecture/registry/index.md#storage-on-blob-storage) | Built |
| A blob of one repository is mounted into another without a second upload, only from a repository the caller may read | REG-5 | [Container registry: Storage](../../architecture/registry/index.md#storage-on-blob-storage) | Built |
| A blob is read in part, by a byte range | - | [Container registry: The protocol surface](../../architecture/registry/index.md#the-protocol-surface) | Built |
| Tags are listed in pages, and the catalog lists the repositories a credential may read inside its Organization | - | [Container registry: The protocol surface](../../architecture/registry/index.md#the-protocol-surface) | Building |
| Image indexes for several platforms, with the platforms of each image shown | - | [Container registry: The protocol surface](../../architecture/registry/index.md#the-protocol-surface) | Building |
| Referrers list the signatures and bills of materials attached to an image | OCI referrers and the signing tool's tag form | [Container registry: Scan on push, signatures and admission](../../architecture/registry/index.md#scan-on-push-signatures-and-admission) | Planned |
| Helm charts are stored and pulled as registry artifacts | Any OCI artifact type | [Container registry: The protocol surface](../../architecture/registry/index.md#the-protocol-surface) | Built |
| A repository lives in a Project, and its address names the Organization and the Project | One-segment names under a Project path | [Container registry: Addresses](../../architecture/registry/index.md#addresses) | Building |
| The rights to read, push and delete are given for one Project, so a repository is private to those who hold them there; until then they are Organization-wide and a repository is visible to the Organization | The previous product had rights per Project | [Container registry: Authorization and the wall](../../architecture/registry/index.md#authorization-and-the-wall) | Planned |
| A first push makes the repository, unless the Organization turns that off | - | [Container registry: Authorization and the wall](../../architecture/registry/index.md#authorization-and-the-wall) | Building |
| A missing repository and one the caller may not read give the same answer | REG-2 | [Container registry: Authorization and the wall](../../architecture/registry/index.md#authorization-and-the-wall) | Building |
| Clients sign in with an API token, by the bearer flow container clients use or by Basic on each request | Short-lived bearer checked live (REG-12) | [Container registry: Authentication](../../architecture/registry/index.md#authentication) | Building |
| A pipeline step pushes and pulls with a credential of its Flight, with no setup; pull requests and drafts never push | REG-13 | [Container registry: Authentication](../../architecture/registry/index.md#authentication) | Planned |
| Public repositories are pulled with no credential | REG-14 | [Container registry: Authorization and the wall](../../architecture/registry/index.md#authorization-and-the-wall) | Planned |
| A Project's repositories may be pulled by the Flights of other Projects it names | Pull scopes | [Container registry: Rules](../../architecture/registry/index.md#rules-immutability-retention-quota) | Planned |
| A repository can make its tags immutable | Patterns that accumulate from the Organization down (REG-10) | [Container registry: Rules](../../architecture/registry/index.md#rules-immutability-retention-quota) | Planned |
| Retention rules and quotas per repository, with garbage collection that does not pause pushes and never deletes an image that is deployed | REG-8, REG-9 | [Container registry: Rules](../../architecture/registry/index.md#rules-immutability-retention-quota) | Planned |
| Retention shows what it would delete before it deletes anything | A preview that changes nothing | [Container registry: Rules](../../architecture/registry/index.md#rules-immutability-retention-quota) | Planned |
| Images are listed and inspected: tags, digest, platforms, size, who pushed, signatures, scan counts, whether kept | Management API | [Container registry: Contract operations](../../architecture/registry/index.md#contract-operations) | Building |
| Images and tags are deleted, and repositories go to a trash and come back | - | [Container registry: Contract operations](../../architecture/registry/index.md#contract-operations) | Building |
| Every push, deletion, tag move, rule change and refused write is on the ledger | REG-15 | [Container registry: Ledger and graph](../../architecture/registry/index.md#ledger-and-graph) | Building |
| Pulls are counted, not logged one by one | An Organization may turn on an entry per private pull | [Container registry: Ledger and graph](../../architecture/registry/index.md#ledger-and-graph) | Planned |
| Every image pushed is scanned on a Station, and the report and its counts are kept beside the image | Never in the control plane (REG-20) | [Container registry: Scan on push, signatures and admission](../../architecture/registry/index.md#scan-on-push-signatures-and-admission) | Planned |
| A repository can refuse a pull of an unsigned image or one above a severity | Off by default | [Container registry: Scan on push, signatures and admission](../../architecture/registry/index.md#scan-on-push-signatures-and-admission) | Planned |
| Requests are limited per credential, network and Organization, with limits on manifest size, blob size, tags and open uploads | Settings of the module (REG-17) | [Container registry: Limits and abuse](../../architecture/registry/index.md#limits-and-abuse) | Building |
| A cache that serves only images and packages already taken in, scanned and approved, so no Flight reaches an outside registry; approved artifacts can be replicated between registries of the Organization | REG-16 | [Container registry: Intake of outside images](../../architecture/registry/index.md#intake-of-outside-images) | Planned |
| An image from outside is pulled in, scanned, approved and stored before a Flight may use it | Station items | [Container registry: Intake of outside images](../../architecture/registry/index.md#intake-of-outside-images) | Planned |
| Images are replicated by digest, with their referrers, to and from registries the Organization runs or uses | Station items | [Container registry: Replication](../../architecture/registry/index.md#replication) | Planned |
| SHA-512 digests are accepted | After SHA-256 | [Container registry: The protocol surface](../../architecture/registry/index.md#the-protocol-surface) | Planned |
| The registry passes the OCI Distribution conformance suite | REG-22 | [Container registry: The protocol surface](../../architecture/registry/index.md#the-protocol-surface) | Planned |

### Packages

| Capability | Design note | Specified in | Status |
|---|---|---|---|
| A package registry for npm, PyPI, Maven, Go modules and generic files | - | [Registry and packages](../../concepts/next/registry.md) | Planned |
| A Terraform module registry and a Terraform state backend with locking | - | [Registry and packages](../../concepts/next/registry.md) | Planned |
| Ansible content stored and fetched through the platform | - | [Registry and packages](../../concepts/next/registry.md) | Planned |
| A published package version is immutable and can be yanked but not replaced | - | [Registry and packages](../../concepts/next/registry.md) | Planned |

### Connectors to outside registries

| Capability | Design note | Specified in | Status |
|---|---|---|---|
| A Station pushes a built image to an outside registry with a credential that is a vault entry bound to that registry host and opened only on that Station | - | [Container registry: Replication](../../architecture/registry/index.md#replication) | Planned |
| A push to an outside registry is recorded in the same schema as a push to ours | - | [Container registry: Replication](../../architecture/registry/index.md#replication) | Planned |
| A connector resolves a tag in an outside registry to a digest | - | [Container registry: Replication](../../architecture/registry/index.md#replication) | Planned |

### Refused by design

Not rows of the ledger, because the design refuses them; each is explained on [Container registry](../../architecture/registry/index.md):

- Deleting a single blob through the protocol: blobs go by collection, as in the previous product.
- Docker schema 1 manifests and the Helm classic repository index.
- A cache that fetches from an outside registry on a miss, and any connection from the platform's servers to one.
- Deduplication across repositories without a mount, and across Organizations.
- Redirecting a pull to a signed store address: bytes the platform sealed are never given by address.
