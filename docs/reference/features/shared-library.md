---
title: "Feature ledger: Shared pipeline library"
level: reference
status: next
question: "Which capabilities does the platform specify in shared pipeline library, and where is each specified?"
---

# Feature ledger: Shared pipeline library

**In short.** 16 capabilities in this area. Every row is planned: the pipeline file refuses the library keys until the library is built. The design notes and statuses are explained on the [feature ledger](../feature-ledger.md).

**Up:** [Feature ledger](../feature-ledger.md)

### Libraries and versions

| Capability | Design note | Specified in | Status |
|---|---|---|---|
| A library is a Git repository of reusable steps and templates, named in a pipeline by an alias, a repository and a version | - | [Shared library: Library repository](../../architecture/library/index.md#library-repository) | Planned |
| A library version is an exact tag; a branch, a moving reference and a latest version are refused | - | [Shared library: Pinning](../../architecture/library/index.md#pinning) | Planned |
| A published tag is stored as published with a fingerprint; a tag that later points elsewhere is refused | - | [Shared library: Publishing by tag](../../architecture/library/index.md#publishing-by-tag) | Planned |
| The version a Flight used is resolved when the Flight is planned and recorded on it | - | [Shared library: Pinning](../../architecture/library/index.md#pinning) | Planned |
| A library is fetched through the platform and never from an outside address while a Flight runs; there is no remote include | - | [Shared library: Fetching](../../architecture/library/index.md#fetching) | Planned |

### Using steps and templates

| Capability | Design note | Specified in | Status |
|---|---|---|---|
| A pipeline uses a step or a template by name with typed parameters, and a missing, unknown or mistyped parameter is refused on save | - | [Shared library: Templates as contracts](../../architecture/library/index.md#templates-as-contracts) | Planned |
| A template declares typed outputs that the steps after it can read | - | [Shared library: Templates as contracts](../../architecture/library/index.md#templates-as-contracts) | Planned |
| A pipeline changes a template only at the change and add points the template names | - | [Shared library: Templates as contracts](../../architecture/library/index.md#templates-as-contracts) | Planned |
| Explain shows, for every line of the planned pipeline, which file and which library it came from | - | [Shared library: Templates as contracts](../../architecture/library/index.md#templates-as-contracts) | Planned |
| A custom step is a container image with declared inputs and outputs, used like any library step | - | [Shared library: Custom steps](../../architecture/library/index.md#custom-steps) | Planned |

### Releasing and upgrading

| Capability | Design note | Specified in | Status |
|---|---|---|---|
| Try a candidate library version against the real consumers before it is released, and see which would break | - | [Shared library: Upgrades](../../architecture/library/index.md#upgrades) | Planned |
| Upgrade waves: a new version is proposed to consumers as pull requests, a few at a time | - | [Shared library: Upgrades](../../architecture/library/index.md#upgrades) | Planned |
| A withdrawn version is reported on every pipeline that still names it | - | [Shared library: Upgrades](../../architecture/library/index.md#upgrades) | Planned |
| A library from outside the Organization is pulled in, scanned and approved before any pipeline may use it | - | [Shared library: Fetching](../../architecture/library/index.md#fetching) | Planned |

### Library that ships with the platform

| Capability | Design note | Specified in | Status |
|---|---|---|---|
| A native library of steps for secret scanning, infrastructure-as-code scanning and image build | - | [Shared library: Native library](../../architecture/library/index.md#native-library) | Planned |
| Starter pipelines for common languages, copied into a repository and then owned by it | - | [Shared library: Native library](../../architecture/library/index.md#native-library) | Planned |
