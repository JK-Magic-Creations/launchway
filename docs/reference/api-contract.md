---
title: "API contract"
level: reference
status: exists
question: "Which extensions, classes and operations does the contract define?"
---

# API contract

**Question.** Which extensions, classes and operations does the contract define?

**Up:** [API framework](../architecture/api/index.md)

The contract is an OpenAPI 3.1 document made by `contract.Merge` from `kernel/api/core.yaml` and the fragment of each module. The built document is `api/openapi.yaml` and is served at `/v1/openapi.json`. The paths of the API begin with `/v1`; there is one version, and it only grows.

## Extensions

The extensions are keys the server reads. A key with the prefix `x-launchway-` that is not listed here is ignored by the server and refused by no rule.

### Document

| Key | Holds | Source |
|---|---|---|
| `x-launchway-classes` | A map from class name to `max-body-bytes` and `timeout-ms` | `kernel/api/core.yaml`; read by `kernel/api/contract/document.go` |
| `x-launchway-errors` | The closed catalog: a map from code to `status`, `title`, `description` and `universal` (optional, default false) | `kernel/api/core.yaml`; read by `kernel/api/contract/document.go` |

Only the core sets `x-launchway-classes`. A fragment may add codes to `x-launchway-errors`; a code already taken is refused.

### Operation

| Key | Values | Meaning | Source |
|---|---|---|---|
| `x-launchway-class` | A class name | Largest body and time of the route | `kernel/api/contract/operations.go`; rules in `lint.go` |
| `x-launchway-scope` | `organization`, `global` | An `organization` route has the path parameter `{organization}` and runs in a transaction bound to that Organization | `kernel/api/contract/operations.go`; rules in `lint.go` |
| `x-launchway-auth` | `required`, `none` | `none` is allowed on a global route only | `kernel/api/contract/operations.go`; rules in `lint.go` |
| `x-launchway-idempotency` | `none`, `optional`, `required` | Whether the operation takes the header `Idempotency-Key` | `kernel/api/contract/operations.go`; rules in `lint.go` |
| `x-launchway-concurrency` | `none`, `etag` | `etag` requires `If-Match` and answers `precondition_required` without it | `kernel/api/contract/operations.go`; rules in `lint.go` |
| `x-launchway-error-codes` | A list of codes | The non-universal codes the operation may answer | `kernel/api/contract/lint_body.go` |
| `x-launchway-list` | A map; see [List fields](#list-fields) | The operation is a paged list | `kernel/api/contract/lint_body.go` |
| `x-launchway-stream` | A map; see [Stream fields](#stream-fields) | The operation is a stream | `kernel/api/contract/lint_body.go` |
| `x-launchway-permission` | `<resource>.<verb>` in lower-case words, such as `audit.read` | The permission the caller needs; the server hands it to the `Authorizer` with each request (`AuthzRequest.Permission`). Only on a route that authenticates its caller | `kernel/api/contract/operations.go`; rules in `lint.go` |
| `x-launchway-bearer` | `true` | The route also accepts a bearer token: an API token (`Authorization: Bearer lwp_…` or `lws_…`) on a person's route inside an Organization, a host-issued credential on an operator's route outside one. Needs `x-launchway-auth: required`; refused on a step of a ceremony, on an operation marked `x-launchway-issues-credential`, on a person's route that has `x-launchway-step-up`, and on `/v1/access/` and `/v1/me`. A route with it declares the header `X-Launchway-CSRF` optional, since a token needs no CSRF header or `Origin` | `kernel/api/contract/lint_permissions.go`, rule `bearer` |
| `x-launchway-session` | A sentence of at least 20 characters | Why a route that takes no bearer token takes only a signed-in person, when neither its passkey (`x-launchway-step-up`) nor the credential it issues already says so. Such a route has no command and no tool, and no delegation of an area reaches it. A test fails on a route that takes no token and declares no reason, and names each route that has this mark | `kernel/api/contract/lint_marks.go`, rule `session`; `kernel/api/faces/parity_test.go` |
| `x-launchway-issues-credential` | `true` | The operation hands out or registers a secret a caller can come in with later: a session cookie, a passkey, a join code, an invitation, a Station's identity or an API token. A test over the contract holds every operation that sets a session cookie, answers with a schema that carries a secret or registers a passkey to it. The lint refuses `x-launchway-bearer` on it | `kernel/api/contract/operations.go`; rule `bearer` |
| `x-launchway-recorded-read` | `each`, `windowed` | The read is itself recorded in the Organization's ledger, in the read's own transaction, after the handler and before the answer is sent; no answer when it cannot be written. `each`: every read is an entry `api.read`. `windowed`: the first 20 reads of a caller and operation in a minute are entries, the rest one entry `api.read_count`, as for denials. Only on a safe operation inside an Organization that is not a stream | `kernel/api/exec.go`; rules in `lint.go` |
| `x-launchway-body` | `bytes` | The request body is raw bytes (`application/octet-stream`, a binary string, required): the operation is a `PUT` or a `POST` in the class `bytes`, takes no idempotency key and declares the required header `X-Content-SHA256`, the lower-case hexadecimal SHA-256 of the body, which the server checks against the bytes before the handler runs. A body that declares more than the class allows is refused (413) without a byte of it read | `kernel/api/contract/lint_body.go` (`bytesBody`) |
| `x-launchway-answer` | `bytes` | The success answer is a file, not JSON: the operation is a `GET` in the class `bytes` whose `200` (and `206`) is one media type of `application/octet-stream` and `text/plain`, with no schema. The handler decides in its unit of work and gives an opener the server runs after the unit has ended (`api.HandleOrgFile`); the server writes the media type, the length, `Accept-Ranges`, `Content-Range` for a part (206), `nosniff` as for every answer, and for a name an attachment disposition. A `Range` header names one range of bytes (`bytes=first-last`, `bytes=first-`, `bytes=-count`); one that is not that is ignored and a range that starts past the end is 416 with `Content-Range: bytes */length` (`range_not_satisfiable`). The command line writes the file where `--out` says and takes the range as `--range`; the agents' endpoint has no tool for it, and the catalog lists the operation with the reason (`Catalog.AgentSkipped`) | `kernel/api/contract/lint_body.go` (`bytesAnswer`), `kernel/api/file.go`, `kernel/api/faces` |
| `x-launchway-safety` | `read`, `change`, `destructive`, `decision` | How much harm a call can do. Required on every operation. `read` is for a `GET` or `HEAD` and for nothing else (a `GET` that changes something is a named exception, see below); a `DELETE`, and any operation whose id holds `purge`, is `destructive` or `decision`; a step of a ceremony is `change`. The server hands it to the `Authorizer` with each request (`AuthzRequest.Safety`), and an agent is refused every `decision` there, whichever way it came in (the server wraps its `Authorizer` in `RefuseAgentDecisions`). See [Decisions](#decisions) | `kernel/api/contract/lint_marks.go`, rule `safety`; the agent rule is `api.RefuseAgentDecisions` in `kernel/api/hooks.go` |
| `x-launchway-mcp` | Left out, or `{expose: false, reason: <at least 20 characters>}` | Keeps the operation from being a tool of the [tools endpoint](mcp.md) (and a command of the command line, which follows the same rule). Whether an operation is a tool is computed from the rest of the contract (inside an Organization, a person's credential, a bearer token accepted, no credential issued), never asserted: `expose: true` is refused | `kernel/api/contract/lint_marks.go`, rule `mcp` |
| `x-launchway-unit` | `none` | The handler of the operation runs without the unit of work the door opens for an operation inside an Organization: the door still authenticates, limits and authorizes it, but the handler is given no transaction, because what it does is run other operations through the door, each of which opens its own. Only the operations the lint names may say it (today `mcpCall`), on a `POST` inside an Organization; such an operation takes no idempotency key and may answer 202 with no body | `kernel/api/contract/lint_marks.go`, rule `unit` |
| `x-launchway-records` | A list of ledger kinds such as `pipelines.pipeline_created`, or `[]` | What the operation writes to a ledger for what it changes, besides the one `api.call` entry the server writes for every call that changes something. Required on every operation that is not a `GET` or `HEAD`; a read declares none. A kind is one some part registers: a test of the server checks each against the catalog | `kernel/api/contract/lint_marks.go`, rule `records`; the catalog check is `cmd/server/marks_test.go` |
| `x-launchway-records-reason` | A sentence of at least 20 characters | Why an operation that declares `x-launchway-records: []` writes no entry of its own. Allowed with the empty list only | `kernel/api/contract/lint_marks.go`, rule `records` |

#### Decisions

A `decision` is a call that settles what a person must settle: approving or refusing anything that waits for a person, changing who may do what (roles, memberships, grants, bindings), making, rotating or revoking a credential (and so making an Organization, which issues its first Owner's invitation), changing a protection rule or a policy (the configuration profiles and assignments of the fleet among them), and purging. Archiving and moving to the trash are not decisions. Three operations are decisions for now because of what they can do to a repository's visibility: changing a repository (`gitUpdateRepository`) and making one (`gitCreateRepository`) can both make it public, and restoring one from the trash (`gitRestoreRepository`) can bring back one that is not private. A separate operation for visibility is planned, with creation private-only for agents; then the rest of a change becomes an ordinary change. Suspending and resuming an Organization are decisions. An operation that issues a credential and is no step of a ceremony or of a step-up is a decision, which the lint holds.

The refusal sits in the `Authorizer` the server is made with (`api.RefuseAgentDecisions`), below every face, so a raw HTTP client meets it as the command line does. It is closed: a caller that is an agent, or that came in through the agents' endpoint, is let do only what is `read`, `change` or `destructive`; a decision, a missing safety or one nobody knows is refused. The refusal is `ErrDenied`, so the door answers and records it as any other denial. A service account with the same role is not refused, nor is a person over the plain API. Every call through the tools endpoint ([Tools endpoint](mcp.md)) is treated as an agent's, so a personal token used through it is refused the decisions, and the same token over the plain API is not. The list of decisions is held by a test of the server (`TestTheDecisionsAreTheOnesTheRulingNames`), so a change to it shows in review.

A safe method is a read, with one named exception: `claimStationItems` is a `GET` that takes the next item for a Station and raises its fence, so it is a `change` that records, and no face may treat it as a read. The list of such exceptions is closed and pinned by a test; moving the claim to a `POST` is planned.

`x-launchway-records` names the kinds an operation's handler writes besides the entries the door writes itself for every call (`api.call`, and for a global route its own `api.` kind). The test of the server proves that each kind named is one some part declares; it does not prove that the handler writes it.

### Schema

| Key | Meaning | Source |
|---|---|---|
| `x-launchway-open` | Marks a schema whose members are not the contract's own. Allowed only on the response of `getContract` in the core | `kernel/api/contract/document.go` |

## Route classes

| Class | `max-body-bytes` | `timeout-ms` | Meaning | Source |
|---|---|---|---|---|
| `quick` | 0 | 5000 | A route that takes no body and answers from memory or one cheap check | `kernel/api/core.yaml`, `x-launchway-classes` |
| `default` | 1048576 | 15000 | An ordinary operation. The class every document must declare | `kernel/api/core.yaml`, `x-launchway-classes` |
| `bulk` | 8388608 | 60000 | An operation with a larger body or more work | `kernel/api/core.yaml`, `x-launchway-classes` |
| `ending` | 65536 | 15000 | An operation that ends a session. Its requests have a limit of their own, apart from the caller's others | `kernel/api/core.yaml`, `x-launchway-classes` |
| `mcp` | 1048576 | 60000 | The [tools endpoint](mcp.md): one message in, one answer out; the time covers the operation a tool runs | `kernel/api/core.yaml`, `x-launchway-classes` |
| `bytes` | 16777216 | 120000 | An operation that takes or gives a file (`x-launchway-body: bytes`, `x-launchway-answer: bytes`): the bytes are read or written whole within the time. A part of a log or an artifact is at most 16 MiB | `kernel/api/core.yaml`, `x-launchway-classes` |
| `stream` | 0 | 5000 | A [stream](../architecture/api/streams.md); the time is the time to accept | `kernel/api/core.yaml`, `x-launchway-classes` |

## Stream fields

All eight fields of `x-launchway-stream` are required. A stream is a `GET` with no body, no idempotency key and no ETag, class `stream`, and a `200` response of media type `text/event-stream`; it declares `rate_limited` and `unavailable`.

| Field | Unit | Allowed | Meaning | Source |
|---|---|---|---|---|
| `events` | names | At least one | The event names the stream may send | `kernel/api/contract/lint_body.go` |
| `heartbeat-ms` | ms | At least 1 | Interval of the heartbeat comment, and the tick of the loop | `kernel/api/contract/lint_body.go` |
| `idle-ms` | ms | Above `heartbeat-ms` | Time without `Send` or `Touch` before the stream ends with `idle` | `kernel/api/contract/lint_body.go` |
| `recheck-ms` | ms | At least `heartbeat-ms` | Interval of the check of the credential, Organization and authorization | `kernel/api/contract/lint_body.go` |
| `write-timeout-ms` | ms | At least 1 | Time one write may take before the stream ends with `write_timeout` | `kernel/api/contract/lint_body.go` |
| `buffer-events` | events | 1 to 10000 | Events held for a client that is slow to read | `kernel/api/contract/lint_body.go` |
| `max-event-bytes` | bytes | 1 to 1048576 | Largest data of one event | `kernel/api/contract/lint_body.go` |
| `reconnect-ms` | ms | At least 1 | The `retry` the client is told to wait before reconnecting | `kernel/api/contract/lint_body.go` |

## List fields

`x-launchway-list` makes an operation a keyset-paged list. The operation is a `GET` and declares the parameters `cursor`, `limit` and `sort`, and its `200` response has the properties `items` and `next_cursor`.

| Field | Allowed | Meaning | Source |
|---|---|---|---|
| `sorts` | At least one name | The values `sort` may take; the `sort` parameter's enum equals this list | `kernel/api/contract/lint_body.go` |
| `default-sort` | One of `sorts` | The sort used when none is sent | `kernel/api/contract/lint_body.go` |
| `default-limit` | At least 1, at most `max-limit` | The page size used when none is sent | `kernel/api/contract/lint_body.go` |
| `max-limit` | At most 200 | The largest page; equals the `maximum` of the `limit` parameter | `kernel/api/contract/lint_body.go` |

## Shared parameters and schemas

| Name | Kind | Definition | Source |
|---|---|---|---|
| `Organization` | Path parameter `organization` | A slug of the pattern `^[a-z][a-z0-9]*(-[a-z0-9]+)*$`, at most 40 characters | `kernel/api/core.yaml`, `components` |
| `IdempotencyKey` | Header `Idempotency-Key` | Optional; `^[A-Za-z0-9._~-]+$`, 8 to 128 characters | `kernel/api/core.yaml`, `components` |
| `IfMatch` | Header `If-Match` | Required; at most 200 characters | `kernel/api/core.yaml`, `components` |
| `Cursor` | Query `cursor` | Optional; at most 1024 characters | `kernel/api/core.yaml`, `components` |
| `Problem` | Schema | The problem document of [Errors](errors.md#http-problem-catalog) | `kernel/api/core.yaml`, `components` |
| `Violation` | Schema | `pointer` and `message` | `kernel/api/core.yaml`, `components` |
| `Health` | Schema | `status`, always `ok` | `kernel/api/core.yaml`, `components` |

## Core operations

The core defines three operations, all `global`, class `quick`, authentication `none`, and no key and no ETag.

| Operation id | Method and path | Answers | Codes | Source |
|---|---|---|---|---|
| `getHealth` | `GET /v1/health` | `200` `Health` while the process runs; does not look at the database | none | `kernel/api/core.yaml`, `paths` |
| `getReadiness` | `GET /v1/ready` | `200` `Health` when every `ReadyCheck` passes, else `503` `unavailable`; the answer is reused for `ReadyCacheFor` (2 s), counted from the end of the checks. One request at a time runs them, detached from it with a limit of 3 s, so a caller that hangs up does not decide the answer for others; a waiting request stops waiting when it ends | `unavailable` | `kernel/api/core.yaml`, `paths` |
| `getContract` | `GET /v1/openapi.json` | `200`, the built document as JSON | none | `kernel/api/core.yaml`, `paths` |

### Operations of the example module

The committed contract adds the operations of `modules/ping`.

| Operation id | Method and path | Scope and class | Notes | Source |
|---|---|---|---|---|
| `ping` | `GET /v1/ping` | `global`, `quick`, authentication `none` | Answers `{"message": "pong"}` | `modules/ping/contract.yaml` |
| `whoami` | `GET /v1/organizations/{organization}/whoami` | `organization`, `default` | Sets an ETag from the principal and the Organization; honors `If-None-Match` | `modules/ping/contract.yaml` |
| `echo` | `POST /v1/organizations/{organization}/echo` | `organization`, `default`, idempotency `optional` | Declares `not_found` and `organization_suspended` | `modules/ping/contract.yaml` |
| `watch` | `GET /v1/organizations/{organization}/watch` | `organization`, `stream` | Events `hello` and `tick`; query `count`, 0 to 20, default 3; declares `not_found`, `rate_limited` and `unavailable` | `modules/ping/contract.yaml` |

## Headers

| Header | Direction | Meaning | Source |
|---|---|---|---|
| `X-Request-Id` | Request and response | Matched against `^[A-Za-z0-9._-]{8,64}$`; replaced by a new id otherwise; always returned | `kernel/api/serve.go`, `respond.go` |
| `Idempotency-Key` | Request | See [Idempotency and audit](../internals/api/idempotency-and-audit.md) | `kernel/api/exec.go`, `etag.go` |
| `Idempotency-Replayed` | Response | `true` on a replay | `kernel/api/serve.go`, `respond.go` |
| `If-Match`, `If-None-Match` | Request | Optimistic concurrency and conditional `GET` | `kernel/api/exec.go`, `etag.go` |
| `ETag`, `Location` | Response | Set by the handler with `SetETag` and `SetLocation` | `kernel/api/exec.go`, `etag.go` |
| `Retry-After` | Response | Whole seconds, on `rate_limited` and `unavailable` | `kernel/api/serve.go`, `respond.go` |
| `Allow` | Response | On `method_not_allowed` | `kernel/api/serve.go`, `respond.go` |
| `Cache-Control: no-store`, `X-Content-Type-Options: nosniff` | Response | On every answer; `Cache-Control` adds `no-transform` when the answer has an `ETag` | `kernel/api/serve.go`, `respond.go` |
| `X-Forwarded-For` | Request | Read only from `Config.TrustedProxies` | `kernel/api/pressure.go` |

## Compatibility rules

| File | Meaning | Source |
|---|---|---|
| `api/openapi.yaml` | What `server contract` writes; a test fails when it differs | `cmd/server/contract_test.go` |
| `api/released.yaml` | The contract as last released; the built contract may not break a promise it makes | `cmd/server/contract_test.go` |
| `api/approved-breaks.json` | A list of `{key, reason}` that allow named breaks; an entry that allows nothing fails the gate | `cmd/server/contract_test.go` |

The kinds of break are listed in [Contract checks](../internals/api/contract-checks.md#breaking-changes).
