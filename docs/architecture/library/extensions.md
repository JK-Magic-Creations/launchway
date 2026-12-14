---
title: "Extensions"
level: architecture
status: next
question: "In which ways can a developer extend the platform, and what is never downloaded or run?"
---

# Extensions

**In short.** The platform will be extensible three ways: compiled modules inside the server, out-of-process extensions that act through the API as their own principal, and outside systems connected through webhooks, the API and MCP. Every extension's code will be pulled in, scanned, approved and stored before it runs; nothing is downloaded at run time. Each extension will declare what it subscribes to, calls and reaches, and every action it takes will be in the ledger.

::: warning Planned
Nothing on this page is built except where a row says so. It is the specification that extension points are written against. Every invariant on it is planned, and a name in a code span is a planned spelling unless it names a built part.
:::

**Up:** [Shared library](index.md) · [Modules](../../concepts/modules.md)  
**Down:** [Add an API operation](../../development/add-an-api-operation.md)

## Problem and scope

A platform that cannot be extended forces forks; a platform that runs whatever is downloaded hands its security to strangers. Launchway is extended in three ways, none downloaded at run time: compiled modules, out-of-process extensions, and extension points. Steps and templates are extended through the [shared library](index.md).

| Who | What they get |
|---|---|
| One developer | Webhooks, the API and MCP server, expressions, widgets defined as data; nothing to install. |
| An enterprise | Out-of-process extensions they build or approve, run under their own identity and permissions; compiled modules in their own build of the platform. |

## Invariants

| Id | Property | Will be held by | Test that must fail it | Status |
|---|---|---|---|---|
| EXT-1 | Nothing is downloaded at run time to extend the platform; every extension's code was pulled in, scanned, approved and stored before it runs. | Intake; no fetch path in the server or Station. | Start an extension with outside network refused. | Planned |
| EXT-2 | A compiled module attaches through the module interface only and depends on the kernel only. | The manifest and the import rules of this project (see [layers](../../development/layers.md)). | A module that imports another module fails the build. | Built |
| EXT-3 | An out-of-process extension runs as its own principal with declared permissions and talks to the platform only through the API. | Extension principals in `kernel/access`. | An extension calls an operation outside its permissions. | Planned |
| EXT-4 | No extension code runs in the browser and no page embeds another origin's frame; widgets are data the web application renders. | Widget schema; the web application's content policy. | A widget definition with script is refused. | Planned |
| EXT-5 | Every outbound destination of webhooks and extensions is visible to the Organization and switched on by it. | Destination list per Organization. | A hook to an unlisted destination is refused. | Planned |
| EXT-6 | Every expression an extension point takes is CEL, checked on save and metered when run. | [Expressions](../expressions.md). | An over-cost expression is refused on save. | Built |
| EXT-7 | The platform never runs another product's actions, plugins, orbs, shared libraries or step images. The importer translates the customer's own files only. | No executor for foreign formats. | Import a file that uses a foreign action; it is reported as needing a person. | Planned |

## Components

| Component | Path | Responsibility | Status |
|---|---|---|---|
| Module interface | see [Modules](../../concepts/modules.md) | The manifest and the unit of work. | Built; see [the unit of work](../../internals/modules/unit-of-work.md). |
| Extension host | `modules/extensions` | Registers out-of-process extensions, their principals and permissions. | Planned |
| Webhooks | `modules/hooks` | Signed outbound events. | Planned |
| MCP server | `cmd/server` | Every contract operation as an MCP tool. | Planned |
| Widgets | `web` | Widgets as data. | Planned |

```mermaid
%% alt: Compiled modules attach inside the server; out-of-process extensions and outside systems reach it through the API, MCP and webhooks; nothing is fetched at run time.
flowchart LR
  MOD["compiled module"]
  K["kernel"]
  API["API and MCP"]
  EXT["out-of-process extension"]
  HOOK["webhooks"]
  OUT["outside system"]
  MOD -- "module interface" --> K
  EXT -- "API calls as its own principal" --> API
  API -- "operations" --> K
  K -- "signed events" --> HOOK
  HOOK -- "to listed destinations" --> OUT
```

*Figure: only compiled modules run inside the server, and they are part of the build; everything else crosses the API boundary.*

## Mechanism

### Compiled modules

A product feature is a module in `modules/<name>` built with the platform. It declares what it adds in one manifest and changes data through a unit of work, as [Modules](../../concepts/modules.md) describes; later record kinds, interface cards and documentation pages attach the same way. A module can be turned on and off per installation; pipelines and Git hosting are never off.

### Out-of-process extensions

An extension is a program the Organization runs or the platform runs for it, packaged as an image that went through intake (EXT-1). It declares the events it subscribes to, the operations it calls and the network destinations it reaches. It runs as its own principal (EXT-3), with limits and quotas, and its every action is in the ledger.

### Extension points

| Point | Design |
|---|---|
| Webhooks | Signed events to listed destinations (EXT-5), with delivery records and redelivery. |
| API and MCP | One contract; every operation the web application uses is in it; the API explorer shows and tries it; the MCP server offers it to agents. |
| Expressions | CEL on declared surfaces (EXT-6). |
| Widgets as data | A widget is a definition: a query of the API, a chart or table kind, filters and links; the web application draws it (EXT-4). |

### What is not offered

| Not offered | Why |
|---|---|
| A code marketplace | Code from strangers runs with the platform's rights. |
| Embedded-frame panels | A frame from another origin breaks the page's security model. |
| Run-time downloads | A fetch at run time is a supply-chain path no one approved (EXT-1). |
| Running another product's steps | EXT-7; the importer translates instead. |

## Data model

None beyond the module interface and the principals of [identity and access](../../concepts/next/identity-and-access.md); the extension host's tables are planned in `extensions`.

## Failure modes

| Situation | What happens |
|---|---|
| An extension exceeds its permissions | The API refuses with the permission error; the attempt is recorded. |
| A destination is not listed | The delivery is refused and recorded. |

## Limits

Extension quotas are visible settings per Organization.

## Trade-offs

| Decision | Rejected | Why | Cost accepted |
|---|---|---|---|
| Three ways, none downloaded. | A plugin marketplace. | Supply chain safety; every feature free and native. | Fewer third-party add-ons at first. |

## Verification

EXT-2 is held by the import rules of the architecture gate. The others are planned.

## Known limits

The packaging format of out-of-process extensions is not chosen.
