---
title: "Registry and packages"
level: concepts
status: next
question: "What will the platform store and serve as images, charts and packages, and what will it never fetch from outside while a Flight runs?"
---

# Registry and packages

**In short.** The platform will serve its own container registry, with Helm charts as registry artifacts, and package registries for common languages. Images and packages from outside are taken in, scanned and approved before use. A connector pushes to an outside registry when the customer keeps one.

::: warning Planned
Blob storage has object kinds for image layers and packages, and nothing serves them yet. This page states the design that the code is written against.
:::

**Up:** [Product model](../product-model.md)  
**Down:** [Server roles: Catalog of roles](../../architecture/server-roles.md#catalog-of-roles) · [Feature ledger: Registry, Helm and packages](../../reference/features/registry-and-packages.md)

The **registry** is a role server that holds image and package bytes in blob storage and speaks the standard protocols to clients. A **connector** pushes built images to, and resolves tags in, a registry the customer already runs.

## The problem it solves

Pipelines build things that must be stored somewhere and pulled by the next step, by a cluster and by other teams. A registry that fetches from the internet while a Flight runs puts someone else's bytes in a release. The design stores what was taken in, scanned and approved, and nothing else.

## What a person does

| Step | One developer | An enterprise |
|---|---|---|
| Build | Push an image to the platform registry. | Push to an outside registry through a connector with a credential held as a vault entry on the Station. |
| Take in | Use the images the platform has approved. | Intake of outside images, scanned and approved before any Flight may use them. |
| Keep | Default retention. | Retention rules, quotas and immutable tags; a deployed image is never deleted. |

## Guarantees

| Guarantee | Meaning | Held by |
|---|---|---|
| Per Organization | Registry blobs are encrypted with keys held per Organization and deduplicated only inside one Organization. | [Kernel parts ledger](../../reference/features/kernel-parts.md) |
| No outside fetch | A cache serves only what was taken in, scanned and approved. | [Registry ledger](../../reference/features/registry-and-packages.md) |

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

- [Server roles](../../architecture/server-roles.md) and the [Registry ledger](../../reference/features/registry-and-packages.md).
- [Blob storage](../blob.md).
