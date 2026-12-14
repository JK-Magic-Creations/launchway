---
title: "Shared library and extensions"
level: concepts
status: next
question: "How will an Organization share steps and templates, and how can developers extend the platform?"
---

# Shared library and extensions

**In short.** A shared library will be a Git repository of steps and templates, published as an immutable version when a tag is pushed and its tests pass. Pipelines will pin an exact version, every Flight will record its digest, and upgrades will arrive as one-line pull requests showing the plan difference. Developers will extend the platform through compiled modules or out-of-process extensions, never by code downloaded at run time.

::: warning Planned
Nothing on this page is built except the module interface (manifest and unit of work). It states the design that the code is written against; the guarantees are planned.
:::

**Up:** [Product model](../product-model.md) · [Modules](../modules.md)  
**Down:** [Shared library architecture](../../architecture/library/index.md) · [Extensions](../../architecture/library/extensions.md) · [Using the shared library](../../guide/library.md)

A **library** is a Git repository that holds steps, shared libraries and templates as one unit. A Git tag publishes an immutable, checked and tested copy that the platform stores. A **template** is a contract with typed inputs and outputs and tests beside it. The platform's own native library uses the same format. Beyond the library, developers extend the platform three ways, none downloaded at run time: compiled modules, out-of-process extensions, and extension points.

## The problem it solves

A shared step that changes under a pipeline breaks builds no one touched. A lock file that pins it becomes a second truth that drifts. A plugin downloaded at run time runs a stranger's code with the platform's rights. The design pins exact versions recorded on every Flight, upgrades by a reviewed one-line pull request, and runs only what was pulled in, scanned and stored.

## What a person does

| Step | One developer | An enterprise |
|---|---|---|
| Use | `uses: launchway/<template>` at an exact version. | The Organization's library, with required templates. |
| Publish | Not needed. | Tag the library repository; checks and tests run; the version is stored. |
| Upgrade | Merge the one-line pull request. | Review the preview across every pipeline, then merge. |
| Extend | Webhooks, API, MCP, expressions, widgets as data. | Out-of-process extensions under their own identity. |

## Guarantees

| Guarantee | Meaning | Held by |
|---|---|---|
| Versions never change | A published version is immutable; tags do not move. | [LIB-1](../../architecture/library/index.md#invariants) |
| Nothing unchecked is published | Checks and tests must pass. | [LIB-2](../../architecture/library/index.md#invariants) |
| Exact pins, no lock file | Every Flight records the digest it used. | [LIB-3, LIB-4](../../architecture/library/index.md#invariants) |
| No run-time downloads | Libraries and extensions come from the platform's store. | [LIB-6](../../architecture/library/index.md#invariants), [EXT-1](../../architecture/library/extensions.md#invariants) |
| No foreign steps | Another product's actions or plugins never run. | [EXT-7](../../architecture/library/extensions.md#invariants) |

## How it fits

```mermaid
%% alt: A tag in the library repository becomes a stored version; pipelines pin it; Stations fetch it once.
flowchart LR
  R["library repository"]
  V["stored version"]
  P["pipeline pins exact version"]
  S["Station"]
  R -- "tag, checks, tests" --> V
  P -- "uses at plan" --> V
  S -- "fetch once per Station and Flight" --> V
```

*Figure: once published, a version is read from the platform's store, never from its repository.*

## What it is not

It is not a marketplace of code, and it never embeds another site's panels in a page.

## Go deeper

- [Shared library architecture](../../architecture/library/index.md) and [Extensions](../../architecture/library/extensions.md).
- [Using the shared library](../../guide/library.md) and [Modules](../modules.md).
