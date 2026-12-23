---
title: "Registry and packages"
level: concepts
status: in-development
question: "What will the platform store and serve as images, charts and packages, and what will it never fetch from outside while a Flight runs?"
---

# Registry and packages

**In short.** The platform will serve its own container registry, with Helm charts as registry artifacts, and package registries for common languages. Images and packages from outside are taken in, scanned and approved before use. A connector pushes to an outside registry when the customer keeps one. The container registry is designed on [Container registry](../../architecture/registry/index.md); the package formats come after it.

::: warning Planned
Only a first slice works: images and Helm charts are pushed and pulled with standard clients ([Using the registry](../../guide/registry.md)). The rest of this page is planned. The container registry's design, its invariants and the kernel seams it still needs are on [Container registry](../../architecture/registry/index.md); this page states what it will mean for a person.
:::

**Up:** [Product model](../product-model.md)  
**Down:** [Container registry](../../architecture/registry/index.md) · [Server roles: Catalog of roles](../../architecture/server-roles.md#catalog-of-roles) · [Feature ledger: Registry, Helm and packages](../../reference/features/registry-and-packages.md)

The **registry** is a module that holds image and package bytes in blob storage and speaks the standard protocols to clients; a large installation, or an Organization that wants the bytes on its own side, runs it as a role server. A **connector** pushes built images to, and resolves tags in, a registry the customer already runs.

## The problem it solves

Pipelines build things that must be stored somewhere and pulled by the next step, by a cluster and by other teams. A registry that fetches from the internet while a Flight runs puts someone else's bytes in a release. The design stores what was taken in, scanned and approved, and nothing else.

## What a person does

| Step | One developer | An enterprise |
|---|---|---|
| Sign in | `docker login` with an API token; a pipeline step needs nothing, it is given a credential for its Flight. | Service accounts for clusters; Station credentials that push only into the Flight's Project. |
| Build | Push an image to `launchway.example.com/acme/api`; the first push makes the repository. | Push to the platform registry and copy by digest to an outside registry through a Station, with a credential held as a vault entry there. |
| Take in | Use the images the platform has approved. | Intake of outside images, scanned and approved before any Flight may use them. |
| Check | See the scan counts and signatures beside each image. | Scan on push, signatures and attestations kept beside the image, a Launch that refuses an unsigned image. |
| Keep | Default retention: everything is kept. | Retention rules with a preview, quotas per Project and immutable tags; a deployed image is never deleted. |

## Guarantees

| Guarantee | Meaning | Held by |
|---|---|---|
| Per Organization | No address reaches another Organization's images, and a missing image and a forbidden one look the same. Registry blobs are sealed with keys held per Organization and shared only inside one repository or by an explicit mount. | [REG-1, REG-2, REG-5](../../architecture/registry/index.md#invariants) |
| What you pull is what was pushed | A blob or manifest is stored only under the digest of its bytes, and changed bytes are never served. | [REG-3, REG-4](../../architecture/registry/index.md#invariants) |
| Nothing needed is collected | Garbage collection never removes what an image needs; retention never deletes a deployed image or an immutable tag. | [REG-8, REG-9, REG-10](../../architecture/registry/index.md#invariants) |
| No outside fetch | A cache serves only what was taken in, scanned and approved; the platform's servers never connect to an outside registry. | [REG-16](../../architecture/registry/index.md#invariants) |

## How it fits

```mermaid
%% alt: Built images are stored in the platform registry; outside images are taken in, scanned and approved first; Flights and clusters pull only stored artifacts.
flowchart LR
  B["Flight builds an image"]
  O["outside image"]
  I["intake: scan and approve"]
  R["platform registry"]
  U["Flights and clusters pull"]
  B -- "push" --> R
  O --> I
  I -- "approved" --> R
  R --> U
```

*Figure: nothing reaches a puller that was not built here or taken in, scanned and approved.*

## What it is not

It is not a mirror of the internet. Nothing is pulled from an outside registry while a Flight runs.

## Go deeper

- [Container registry](../../architecture/registry/index.md), the design and its invariants.
- [Server roles](../../architecture/server-roles.md) and the [Registry ledger](../../reference/features/registry-and-packages.md).
- [Blob storage](../blob.md).
