---
title: "Feature ledger: Extensions"
level: reference
status: next
question: "Which capabilities of the original Launchway in extensions does the rebuild keep, improve or replace, and where is each specified?"
---

# Feature ledger: Extensions

**In short.** 22 capabilities of the original in this area: 14 kept, 2 improved, 6 replaced by another capability. Every row in this area is planned: specified, not built. A row does not describe working software. The outcomes and statuses are explained on the [feature ledger](../feature-ledger.md).

**Up:** [Feature ledger](../feature-ledger.md)

### Compiled modules

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Extension contract with manifest, declared and enforced permissions, negotiation, kill switch, contribution points and a conformance kit | Replaced by compiled modules and out-of-process extensions; no third-party code in the server process | [Extensions: Compiled modules](../../architecture/library/extensions.md#compiled-modules) | Planned |
| Built-in step kinds registered through the module interface rather than hard-coded | Replaced by the module interface | [Extensions: Compiled modules](../../architecture/library/extensions.md#compiled-modules) | Planned |
| Extension user interface that feels native, built from forms and cards in manifests | Improved: drawn only by the platform's own components; no embedded frames | [Extensions: Compiled modules](../../architecture/library/extensions.md#compiled-modules) | Planned |
| Installed page listing modules, extensions, Stations and providers with version, support level, advisory and expiry | Kept | [Extensions: Compiled modules](../../architecture/library/extensions.md#compiled-modules) | Planned |
| Advisories matched by digest; a critical update refused with no grace; compatibility report before an upgrade | Kept | [Extensions: Compiled modules](../../architecture/library/extensions.md#compiled-modules) | Planned |

### Out-of-process extensions

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Out-of-process providers behind the extension host; provider kinds always run out of process with a conformance kit | Kept | [Extensions: Out-of-process extensions](../../architecture/library/extensions.md#out-of-process-extensions) | Planned |
| Extension development loop, private publish, safe uninstall and a shadow trial of providers | Kept | [Extensions: Out-of-process extensions](../../architecture/library/extensions.md#out-of-process-extensions) | Planned |
| Allow and deny reusable units by name or namespace with a server-allowed list and per-extension permissions | Improved: allowed names only, no URLs | [Extensions: Out-of-process extensions](../../architecture/library/extensions.md#out-of-process-extensions) | Planned |

### Extension points

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Widgets defined as data are an extension point with a view, sizes, audience and data source | Kept | [Extensions: Extension points](../../architecture/library/extensions.md#extension-points) | Planned |
| MCP endpoint with stateless HTTP, token or sign-in access, origin check and protected-resource metadata when sign-in is configured | Kept | [Extensions: Extension points](../../architecture/library/extensions.md#extension-points) | Planned |
| Every pipeline operation is also an MCP tool with read-only, destructive and idempotent hints; operator-only tools stay hidden from other tokens; changes audited | Kept | [Extensions: Extension points](../../architecture/library/extensions.md#extension-points) | Planned |
| An agent runs as a pipeline step through the ordinary step contract | Kept | [Extensions: Extension points](../../architecture/library/extensions.md#extension-points) | Planned |
| Signed outgoing webhooks and a cursor stream | Kept | [Extensions: Extension points](../../architecture/library/extensions.md#extension-points) | Planned |
| Feature-flag providers | Kept | [Extensions: Extension points](../../architecture/library/extensions.md#extension-points) | Planned |
| An infrastructure-as-code provider for every object | Kept | [Extensions: Extension points](../../architecture/library/extensions.md#extension-points) | Planned |
| One provider in charge per capability; pipelines name the capability, never the product | Kept | [Extensions: Extension points](../../architecture/library/extensions.md#extension-points) | Planned |
| Public index of the extension catalog as a static signed file anyone can mirror | Kept | [Extensions: Extension points](../../architecture/library/extensions.md#extension-points) | Planned |

### What is not offered

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Never run another product's plugins unchanged; importers report what was translated | Kept | [Extensions: What is not offered](../../architecture/library/extensions.md#what-is-not-offered) | Planned |
| Moving stable label for templates | Replaced by exact versions with trial and update waves | [Extensions: What is not offered](../../architecture/library/extensions.md#what-is-not-offered) | Planned |
| YAML anchors, includes and merge keys | Replaced by templates with change and add keys; one reuse mechanism | [Extensions: What is not offered](../../architecture/library/extensions.md#what-is-not-offered) | Planned |
| Pipelines written in a general programming language that emit the same graph | Replaced by generated steps and real programs for steps | [Extensions: What is not offered](../../architecture/library/extensions.md#what-is-not-offered) | Planned |
| Policy language from the retired design | Replaced by CEL | [Extensions: What is not offered](../../architecture/library/extensions.md#what-is-not-offered) | Planned |
