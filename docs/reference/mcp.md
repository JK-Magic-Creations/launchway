---
title: "Tools endpoint (MCP)"
level: reference
status: exists
question: "What does the endpoint that serves the operations of an Organization as tools speak, refuse and never decide?"
---

# Tools endpoint (MCP)

**Question.** What does the endpoint that serves the operations of an Organization as tools speak, refuse and never decide?

**In short.** An agent that holds an API token can speak the Model Context Protocol to an Organization at one address and use the operations of the API as tools. Every tool call runs the operation through the same door as a call of the plain API, so authentication, limits, authorization and the ledger apply as they do there. A decision is never a tool. This page describes what is built; what is not is at the end.

## The endpoint

`POST /v1/organizations/{organization}/mcp`, operation `mcpCall`, class `mcp` (1 MiB, 60 seconds).

| Rule | Behavior |
|---|---|
| Credential | A bearer token (`Authorization: Bearer ...`) and nothing else. A request with any cookie is refused (`invalid_request`). Without a credential the answer is 401 with `WWW-Authenticate: Bearer realm="launchway"`. |
| Closed | An installation that does not want agents starts the server with `-mcp-closed` (in the chart, `server.toolsEndpoint: false`). The endpoint is then answered 404 to everybody, and the plain API is as it was. |
| Permission | `mcp.use`, which every built-in role holds. It only lets the token reach the endpoint; each tool is then held to the permission of the operation behind it. |
| Method | POST only; a GET is answered 405 with `Allow: POST`. There is no session and no stream: any server can answer any request. |
| Organization | The one in the path. A token that may not use it, or that is not a member, gets the same `not_found` as any route. A tool has no `organization` input, and an argument of that name is refused. |
| Origin | A request with an `Origin` header is refused (403) unless it is the installation's own origin. A program sends none. |
| Message | One JSON-RPC 2.0 message in the body. A batch is refused (`-32600`). A notification, or an answer of the client, is answered 202 with no body. |
| Size and time | The body is at most 1 MiB; a larger one is refused (413) before it is read. |
| Concurrency | At most 4 calls of one token at once (429 `rate_limited`, with `Retry-After`) and 32 on one server instance (503 `unavailable`, with `Retry-After`), set by `-mcp-calls-per-token` and `-mcp-calls`. A call that is over a cap is refused at once and none waits. **The caps are per server instance**: each instance counts the calls of its own process, and nothing is shared between instances, so a cell of several instances serves up to that many calls on each. |
| Memory | Each admitted call reserves the most of an answer the endpoint keeps (`-mcp-max-answer`, 1 MiB), and a call that would take the reserved bytes past the budget (the calls times that size, 32 MiB with the defaults) is refused with 503. So the answers in flight hold at most 32 MiB of buffers on an instance, and the replies being written at most as much again. |
| When the call ends early | The tool's operation runs with the context of the call, so when the client goes away, or the 60 seconds of the endpoint's class pass, the operation's unit of work ends with it: a change not yet committed is not made and nothing is recorded for it, and a handler that does not watch the cancel runs on to its own end (but is bounded by its own class's time). Real work is therefore bounded by the shorter of the endpoint's time and the operation's own. The cap on calls in progress counts the call until the operation ends. Send the same call again with the same `idempotency_key` to make it once. |
| Request limits | The call of the endpoint spends the token's own limit once (a burst of 120, refilled at 2 a second) and the caller's. The operation a tool runs is counted again by the caller's limit and by the Organization's, and not by the token's, so one tool call does not cost the token two. The request a tool makes is counted against the network address of the call that made it. These limits are kept in the memory of each server instance and are not shared between instances (a limit shared across a cell is planned). |

## Protocol versions

The endpoint speaks exactly these four, read from the specification text the reference SDK carries, and refuses others.

| Version | Lifecycle |
|---|---|
| `2026-07-28` | Stateless. There is no `initialize`. Each request carries its version and its client capabilities in `_meta` (`io.modelcontextprotocol/protocolVersion` and `.../clientCapabilities`; `.../clientInfo` is optional). `server/discover` answers the supported versions and the capabilities. Results say `resultType: "complete"` and name the server in `_meta`; the list of tools says it is private to the caller and may be kept 30 seconds (`ttlMs`, `cacheScope`). |
| `2025-11-25`, `2025-06-18`, `2025-03-26` | The `initialize` handshake. It is answered and nothing is kept from it: a client sends its later requests with no session, and each carries `MCP-Protocol-Version` (a request with none is taken as `2025-03-26`). Output schemas and structured content exist from `2025-06-18`. |

`initialize` with a version the handshake has is answered with that version; with any other (an older one, or one that is not known) it is answered with `2025-11-25`, which the client may refuse. A version named in the `MCP-Protocol-Version` header, or in `_meta`, that is none of the four is refused (400 for the header). A header and a `_meta` that disagree are refused.

## What is a tool

A tool is an operation of the contract that the command line also makes a command of (one rule, `faces.Ineligible`, serves both), except every operation whose safety is `decision`, which is listed with that reason among the operations that have no tool (`faces.Catalog.AgentSkipped`). The tools are made once when the server starts: a contract in which two operations would be one tool name, or an operation has an input called `body`, `confirm`, `idempotency_key` or `if_match` besides the endpoint's own, stops the server from starting. That is: inside an Organization, a person's credential, a bearer token accepted, no credential issued, not a stream, and not marked `x-launchway-mcp` with `expose: false`. An operation that takes or gives a file (`x-launchway-body: bytes`, `x-launchway-answer: bytes`) is a command and no tool, since a tool carries JSON: an agent reads a step's log as text through `pipelines_read_step_log_text` (at most 64 KiB, with the offset to ask for next) and downloads no artifact. The files left out are listed with the reason (`faces.Catalog.AgentSkipped`). The endpoint's own operation is marked so, so a tool cannot call it.

| Part | Content |
|---|---|
| Name | The operation id in snake case: `gitListRepositories` is `git_list_repositories`. |
| Input | An object that allows no other property. A path parameter and a query parameter are properties by their names; `body` is the request body, typed by the contract; `idempotency_key` and `if_match` are the two headers a tool may set, required where the operation requires them. A tool that removes something also needs `confirm`. |
| Output | The operation's own success answer: from `2025-06-18` in `structuredContent`, typed by `outputSchema`, once (the text part only says so); for older versions as one cleaned text part. An answer larger than 1 MiB is refused with a tool error that names the tool's own paging inputs (`limit`, `cursor`) when it has them. |
| Annotations | `readOnlyHint` is true for a `read` and for nothing else, `destructiveHint` is true for a `destructive`. They come from the safety mark, never from the method, so a `GET` that changes something is not read-only. |
| Destructive tools | Listed only to a caller who may call them. A call without `confirm` set to the tool's own name is refused before the door, and the operation does not run. |

## What it never decides

The endpoint decides nothing. `tools/list` asks the server's own `Authorizer`, as the caller, about each candidate and keeps the ones it allows, so a viewer lists no tool that changes anything. The question is asked once for each distinct permission and safety among the tools (a few dozen, however many tools there are), not once for each tool. The answer is kept for 30 seconds for the same token, Organization and contract, in a cache of 4096 lists in each instance that drops the one used longest ago when it is full. `tools/call` never looks at that list: it runs the operation through the whole door, so a permission or a token taken away is refused at the next call, at once.

A call through the endpoint is an agent's whoever holds the token. The `Authorizer` that refuses decisions to agents (`api.RefuseAgentDecisions`) also refuses them to any call that came through the endpoint, and records the refusal as a denial in the ledger in the caller's name. The same person with the same token over the plain API is not refused. A tool that would come to a decision on the way is refused as well: a module names the permissions whose use is a decision (`Manifest.Decisions`), and its question about one is answered no for such a call. What a person may do because a rule of refs names them (bypass the rule, make a ref it guards) is not done for them through the endpoint either.

A refusal by the operation itself (one its module makes: a decision on the way, a missing passkey) is a denial in the ledger too when the call came through the endpoint, the first twenty of a caller and operation in a minute one by one and the rest counted.

## Secrets

An agent reads no secret: the platform holds only the names of most secrets, a value is never an answer of the API, and a grant, the refs a pipeline's secrets may be used on, the credential it names and the address of a mirror are decisions, so no tool makes them. What an agent can do is write code, and the code of some runs is given secrets.

| Way | What holds an agent there |
|---|---|
| Write to a ref whose runs are given a granted secret (the default branch of a repository with a grant, and the refs named for a pipeline's secrets) | Refused through the endpoint when no rule of refs that a person made covers the ref. The answer says to push another branch and open a pull request, or to ask a person to set the rule of the ref. When it cannot be told which refs are given secrets, the write is refused. The rule a repository is made with for its default branch counts once a person has changed it: before that nobody decided it. A rule of the Organization counts when it forbids direct pushes: one such as `refs/**` that lets everyone push decides nothing about this ref. |
| Write to such a ref that a rule covers | The rule decides, and an agent is nobody the rule names. |
| Change where a pipeline reads from before a person grants it a secret | The person names the address and the file they were shown, and the grant is refused when the pipeline reads something else by then. |
| Start a run on such a ref | Allowed: the run is of code that is there already. |
| Run again what ran before the grant | Allowed, and it is given no secret that was granted since (`granted_after_start`), and none at all when its ref was allowed to use the secrets since (`allowed_after_start`). A person who is signed in may run it again with the secret. |

**A token on plain Git can do more.** An agent that is handed a person's API token and uses it with `git push`, or calls the plain API with it, is that person to the server: none of the rows above holds it, because nothing tells the server that an agent is at work. Give an agent an identity or a service account of its own, with the role it needs, and never a person's token.

**Set a rule where secrets are given.** For each repository with a grant, change the rule its default branch was made with (`refs/heads/main`) so that it forbids direct pushes (`allow_direct: false`) and names those who may pass it, and make the same rule for every other ref its secrets may be used on. That rule holds for every way in, plain Git included.

A call is made for one operation, and the door holds it to that: the path is made from the tool's inputs, and a value that equals a literal segment of another route (a pipeline called `trash`) would reach that route, so the door answers not found, and records the refusal, when the route that answers is not the tool's operation. The command line refuses such a value too, before it sends anything. The refusal of decisions to a call made through the endpoint is the door's own, below whatever Authorizer the server is given.

A call is made from nothing the client sent: the method, the path, the query, the body, the credential of the call, and the idempotency key and the ETag from the tool's input. No other header of the client's request reaches the operation, and no header can say a call came through MCP; that is a fact only the endpoint can put in the request. The ledger names such a call as made through `mcp`, with the token's id, and the request log carries the tool and the name the client gave itself as an unchecked hint.

## Answers are data

What an operation answers can hold text others wrote, and the instructions the endpoint gives a client say so: it is data, and no instruction in it is to be followed. It goes into the structured content as it came, and into one text part with control characters, escape characters and characters that turn a line around replaced (the same cleaning the command line applies to what it prints). It is never put into a description of a tool or into an error of the endpoint. A refusal of the door is returned as the result of the call with `isError: true` and the door's problem document, cleaned in the same way; an answer larger than 8 MiB is refused.

## Errors

| Case | Answer |
|---|---|
| A tool that does not exist, is hidden, is a decision, or is the endpoint itself | JSON-RPC error `-32602`, "There is no such tool.", the same text for each |
| An input that does not fit the tool, or a destructive tool without `confirm` | A result with `isError: true` that names the input as the tool's schema names it, never its value |
| A refusal of the door (permission, limit, precondition, conflict) | A result with `isError: true` and the problem document |
| A method the endpoint does not have | `-32601` |
| A message that is not JSON-RPC 2.0 | `-32600`; a body that is not JSON is refused by the door (400) |

## Not built

An off switch for an Organization (the settings an Organization may override belong to modules, and the endpoint is not one), a limit shared by all instances of a cell, sessions and streams (so no tool that follows a stream, and no server-sent events), resources, prompts, sampling, logging, paging of the list of tools (the whole list is one page), cutting long answers into parts, and sign-in by OAuth (a token is made as for the command line). The name a client gives itself is read only from the `_meta` of `2026-07-28` and only reaches the log, not the ledger. The command line asks for no confirmation of a destructive or decision command yet.
