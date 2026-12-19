---
title: "Command line, MCP server and skills"
level: concepts
status: in-development
question: "How will people, scripts and agents use every operation of the platform with the same permissions?"
---

# Command line, MCP server and skills

**In short.** Every operation is meant to be reachable from the web application, a command line and an MCP server, with the same permission check. Each operation carries a safety mark, and an agent is refused every decision. The command line and the tools endpoint are built; skills that teach an agent which operations to use are planned.

::: warning Building
The command line, the safety marks and the tools endpoint of the MCP server are built. Streams that follow, file transfer, the skills, the MCP server over standard input and the parity check are planned.
:::

**Up:** [Product model](../product-model.md)  
**Down:** [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) · [Feature ledger: Command line, MCP server and skills](../../reference/features/command-line-mcp-and-skills.md)

The **command line** makes one command from each operation of the served contract. The **MCP server** offers the operations an agent may use. A **skill** is a written guide for an agent, checked by a lint.

## The problem it solves

A feature that exists only in the web page cannot be scripted or handed to an agent. The design makes the contract the single source, so a new operation appears in the API, the command line and the MCP server together, and a check blocks the build when one is missing.

## What a person does

| Step | One developer | An enterprise |
|---|---|---|
| Sign in | A token kept in a private file. | Sign in by browser and device code; the key store of the operating system. |
| Call | A command per operation, table or JSON output. | Idempotency keys, entity tags, streams that follow. |
| Delegate | An agent reads and changes. | An agent is refused decisions; approvals stay with people. |

## Guarantees

| Guarantee | Meaning | Held by |
|---|---|---|
| One permission check | The same check serves the web application, the command line and the MCP server. | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) |
| Marked operations | Every operation says whether it reads, changes, destroys or decides. | [Interfaces ledger](../../reference/features/command-line-mcp-and-skills.md) |

## How it fits

```mermaid
%% alt: The contract is the single source: the web application, the command line and the MCP server all call the same operations under one permission check, and an agent is refused decisions.
flowchart LR
  K["contract"]
  W["web application"]
  C["command line"]
  M["MCP server"]
  P["one permission check"]
  K --> W
  K --> C
  K --> M
  W --> P
  C --> P
  M --> P
```

*Figure: a new operation appears on every face at once, with the same check.*

## What it is not

It is not a second API. It is generated from the same contract.

## Go deeper

- [API contract](../api.md) and the [interfaces ledger](../../reference/features/command-line-mcp-and-skills.md).
