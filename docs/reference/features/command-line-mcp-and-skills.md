---
title: "Feature ledger: Command line, MCP server and skills"
level: reference
status: next
question: "Which capabilities does the platform specify in command line, MCP server and skills, and where is each specified?"
---

# Feature ledger: Command line, MCP server and skills

**In short.** 23 capabilities in this area. The command line, the safety marks of operations and the tools endpoint are built; the streams, the skills, the standard-input server and the rest are planned. The design notes and statuses are explained on the [feature ledger](../feature-ledger.md).

**Up:** [Feature ledger](../feature-ledger.md)

### Command line

| Capability | Design note | Specified in | Status |
|---|---|---|---|
| The launchway command has one command for each operation that a token can reach, made from the contract the server serves | - | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Built |
| Sign in with a token kept in a private file; a token is never an argument, never in an address and never printed | - | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Built |
| Output as a table, JSON or YAML, with exit codes that tell a refusal, a bad command line, a server failure and a missing thing apart | - | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Built |
| The server must be reached over HTTPS, except for the local machine, and the contract is cached for use when the server cannot be reached | - | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Built |
| Lists with paging, a flag to read every page, and a line-by-line output for lists | - | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Built |
| Streams of logs and events that follow | - | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Upload and download of bytes such as artifacts and bundles | - | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Safe repeats by idempotency keys, and refusal of a stale change by entity tags | - | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Built |
| Shell completion, and tokens held in the key store of the operating system | - | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Sign in as a person with a browser and a device code | - | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Operator commands for installing, checking and upgrading a server | - | [Server roles: Single-process mode](../../architecture/server-roles.md#single-process-mode) | Planned |
| Run a pipeline on a laptop with the same planner and executors, answering approvals in the terminal | - | [Pipeline execution: Local runs and CLI](../../architecture/pipelines/execution.md#local-runs-and-cli) | Planned |

### MCP server

| Capability | Design note | Specified in | Status |
|---|---|---|---|
| Every operation in the contract carries a safety mark: read, change, destructive or decision | - | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Built |
| A caller driven by an agent is refused every operation marked as a decision | - | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Built |
| The server serves the operations that agents may use to agent clients over the MCP protocol | - | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Built |
| The same operations are served over standard input and output by the launchway command, and an install command sets up a client | - | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Each tool states whether it reads, changes or destroys, and text that came from a user is marked as untrusted | - | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Agent clients sign in with an authorization flow, and each is limited by its own rate and size limits | - | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Resources let an agent read records such as a Flight or a log by address | - | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |

### Skills and parity

| Capability | Design note | Specified in | Status |
|---|---|---|---|
| A skill guide for each area tells an agent which operations to use and in what order, and is checked by a lint | - | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Composite operations an agent needs: start a Flight and wait for it, diagnose a failed Flight, and read the graph context of a change | - | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| A blocking check that every operation is reachable in the API, the command line and the MCP server | - | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| A provider for Terraform that covers every object | - | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
