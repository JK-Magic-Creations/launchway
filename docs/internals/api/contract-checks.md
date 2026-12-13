---
title: "Contract checks: internals"
level: internals
status: exists
question: "How is the contract built, linted and compared with the last release?"
---

# Contract checks: internals

**Question.** How is the contract built, linted and compared with the last release?

**Up:** [API framework](../../architecture/api/index.md)  
**Down:** [Add an API operation](../../development/add-an-api-operation.md) · [API contract](../../reference/api-contract.md)

## Code map

| What | Where |
|---|---|
| Merge, parse, serialize, accessors | `kernel/api/contract/document.go` |
| Operation model | `kernel/api/contract/operations.go` |
| Lint | `kernel/api/contract/lint.go`, `lint_body.go` |
| Schema validation of values | `kernel/api/contract/schema.go` |
| Breaking-change detector | `kernel/api/contract/breaking.go` |
| Handler and contract agreement | `Registry.verify` in `kernel/api/registry.go` |
| Core contract | `kernel/api/core.yaml` |
| Committed files | `api/openapi.yaml`, `api/released.yaml`, `api/approved-breaks.json` |
| Gates | `cmd/server/contract_test.go` |

## Algorithm

### Merge

`contract.Merge(core, fragments...)` builds one document.

1. The core is the base. A fragment may set only `paths`, `components`, `x-launchway-errors` and `tags`; any other key is `ErrMerge`.
2. Inside `components` a fragment may set only `schemas` and `parameters`.
3. A path, schema, parameter or error code that another fragment or the core already holds is refused, naming both. Fragments are applied in order of module name, so the result does not depend on the order they were given.
4. Tags are merged by name.
5. `x-launchway-open` is allowed only on the response of `getContract` in the core. A fragment that sets it is refused.
6. `build` reads the classes and the error catalog and lists the operations in a fixed order.

`Document.YAML` and `Document.JSON` serialize in a fixed order, so the same inputs give the same bytes. `server contract` writes the YAML; `/v1/openapi.json` serves the JSON of the compiled-in document.

### Operation model

`Operation` holds the operation id, method, path, class, scope, authentication and the idempotency mode (`none`, `optional`, `required`). It also holds the concurrency mode (`none`, `etag`), the declared error codes, the parameters, the request body, the responses, the list declaration and the stream declaration. `Safe()` is true for `GET`, `HEAD` and `OPTIONS`. `Success()` is the lowest 2xx status declared.

### Lint

`Document.Lint()` returns a sorted list of findings, each with an operation, a rule and a message. A document is accepted when the list is empty. The rules, by the name the finding carries:

| Rule | Requires |
|---|---|
| `openapi-version` | OpenAPI 3.1 |
| `info` | Title, version and description |
| `classes` | The class `default` exists and every class names a body size and a time |
| `problem-schema` | The schema `Problem` exists |
| `error-catalogue` | Every code has a status, a title and a description |
| `operation-id` | `^[a-z][a-zA-Z0-9]*$`, unique |
| `summary`, `description`, `tags` | A summary of at most 80 characters, a description of at least 20, at least one tag |
| `class` | A declared class |
| `scope` | `organization` has a `{organization}` path parameter and `x-launchway-auth: required`; `global` has none |
| `auth` | `required` or `none`; an operation whose method is not safe is `required`, in an Organization or not |
| `idempotency` | Only an unsafe Organization route; the header `Idempotency-Key` is declared exactly when the mode is not `none`; a `POST` or `PATCH` Organization route takes a key |
| `concurrency` | `etag` needs a required `If-Match` header and the codes `precondition_failed` and `precondition_required` |
| `path-param` | A required string with a pattern, an enum or a format, and a maximum length |
| `query-param` | An integer has a minimum and a maximum; a string has a maximum length or an enum |
| `request-body` | `POST`, `PUT` and `PATCH` declare one; `application/json` only; an example that validates |
| `request-example`, `response-example` | Examples that validate against their schemas |
| `closed-object` | `additionalProperties: false` on every object reachable from a request or response, except where `x-launchway-open` is allowed |
| `responses` | A 2xx response; every 4xx and 5xx response is `application/problem+json`; each has a schema, except 204 and 304 |
| `errors` | Declared codes are in the catalog and have a matching response; an operation with parameters, a body or an Organization declares codes |
| `list` | `GET`; at least one sort and a default sort in the list; `1 <= default-limit <= max-limit <= 200`; the `limit` maximum equals `max-limit`; `cursor` declared; `sort` enum equals the sorts; the response has `items` and `next_cursor` |
| `stream` | See [Streams](../../architecture/api/streams.md): `GET`, no body, no key, no ETag; 200 `text/event-stream`; declares `rate_limited` and `unavailable`; the bounds of the declared fields |
| `reference` | Every `$ref` resolves, and no reference loops |
| `schema-description` | Every schema and property has a description |
| `schema-key` | Every key of a schema object, at any depth, is a JSON Schema 2020-12 keyword, one OpenAPI 3.1 adds, or an `x-` extension; no key anywhere has a null value, except inside an example, a default, a `const` or an `enum`. This catches a one-line mapping whose unquoted description holds a comma, which YAML reads as an extra key with no value |

### Handlers against the contract

`Registry.verify` runs in `NewServer`. It returns a `MismatchError` listing every finding, each of a kind:

| Kind | Meaning |
|---|---|
| `MismatchNoHandler` | An operation has no handler |
| `MismatchNoOperation` | A handler names no operation |
| `MismatchScope` | The handler is for another scope than the operation |
| `MismatchStream` | A stream operation has a plain handler, or the reverse |
| `MismatchRequestExample` | A request example that the handler's input type cannot read with unknown fields refused |
| `MismatchResponseExample` | A response example that the handler's output type does not reproduce unchanged |

### Breaking changes

`Breaking(base, next)` compares two documents operation by operation, then the error catalog and the classes. It returns `Change` values with a `Key` of the form `<operation>:<kind>` or `<operation>:<kind>:<where>`, which does not move when the message changes; for the catalog and the classes the operation part is empty.

| Kind | Raised when |
|---|---|
| `removed-operation`, `moved-operation` | An operation is gone, or its method or path changed |
| `changed-scope`, `authentication-added` | The scope changed, or an operation that needed none now needs one |
| `idempotency-key-required`, `if-match-required` | A mode became stricter |
| `changed-streaming`, `removed-event` | A route stopped being a stream, or lost an event |
| `removed-param`, `param-now-required`, `new-required-param` | A parameter was removed, became required, or a required one was added |
| `removed-body`, `body-now-required`, `new-required-body` | The body was removed, or became required |
| `removed-response` | A response with a status below 300 was removed |
| `removed-error-code`, `changed-error-status` | A code of the catalog was removed or changed status |
| `removed-class`, `smaller-body-limit` | A class was removed or its body limit shrank |
| `removed-schema` | A referenced schema was removed |
| `changed-type`, `changed-format`, `changed-pattern`, `changed-bound`, `changed-composition` | A schema changed in a way that can refuse a value it accepted |
| `narrowed-enum`, `changed-enum`, `widened-enum` | A request enum shrank; a response enum widened |
| `removed-field`, `new-required-field`, `optional-field` | A response field went, or a required request field appeared, or a required response field became optional |

The comparison is directional: a request schema may widen and a response schema may narrow without a finding; the other directions are breaks. Additions are not breaking.

`Unreviewed(changes, overrides)` removes the changes whose key an `Override` names and returns what remains, and the overrides that matched nothing. An override has a `key` and a `reason`; an empty reason fails the gate.

## State machine

```mermaid
%% alt: A change to a module's contract passes lint, then comparison with the released contract, and the released contract moves only by a reviewed change.
stateDiagram-v2
  [*] --> edited: fragment or handler changed
  edited --> merged: Merge accepts
  merged --> linted: Lint returns nothing
  linted --> built: server contract matches api/openapi.yaml
  built --> compatible: Unreviewed returns nothing
  compatible --> [*]
  merged --> edited: ErrMerge
  linted --> edited: findings
  built --> edited: file differs
  built --> approved: api/approved-breaks.json names the break
  approved --> compatible
```

*Figure: a contract change reaches the committed files only after merge, lint, the byte comparison and the comparison with the release.*

## Transactions and locks

None. The contract is built at start and read-only afterward; the document is not changed while the server runs.

## Concurrent cases

The compiled-in document is shared by every request and never written. `Document.Operations` returns a copy of its list.

## Complexity and scale

`Merge`, `Lint` and `Breaking` are linear in the size of the document, with references followed to a bounded depth and a loop stopped (`TestAReferenceThatLoopsIsStopped`). Schema validation stops at 20 violations and 48 levels, so a response or request cannot make the check unbounded.

## Constants

| Name | Value | File |
|---|---|---|
| Summary length | at most 80 | `lint.go` |
| Description length | at least 20 | `lint.go` |
| Maximum page size | 200 | `lint_body.go` |
| Violations | 20 | `schema.go` |
| Schema depth | 48 | `schema.go` |

## Errors

`ErrMerge` reports an invalid fragment, and `MismatchError` a handler that disagrees. The list of lint findings reports a document that is not explorer-ready. In the gate, `a promise was broken` and `allows nothing: remove it` report the comparison.

## Tests

| Test | Holds |
|---|---|
| `TestTheCoreAndAModuleMergeAndLintClean`, `TestMergeIsTheSameWhateverTheOrderOfTheFragments`, `TestMergeRefusesWhatOnlyTheCoreMaySet`, `TestAModuleFragmentCannotMarkAnythingOpen` | Merge rules |
| `TestLintRefusesEachWayTheDocumentIsNotGoodEnough`, `TestLintFindingsAreWrittenWithTheirOperation`, `TestLintRefusesEachWayAStreamIsNotDeclaredWell`, `TestAnEventResponseWithoutStreamDeclarationIsRefused` | Lint rules |
| `TestBreakingNamesEachPromiseThatWasBroken`, `TestBreakingSeesWhatTheOtherWayRoundIsAnAddition`, `TestAdditionsAreNotBreaking`, `TestOverridesAllowOnlyWhatTheyNameAndGoStale`, `TestBreakingSeesAStreamThatStoppedBeingOneOrLostAnEvent` | Detector |
| `TestTheCommittedContractIsTheOneTheCodeBuilds` | `api/openapi.yaml` equals the built bytes |
| `TestTheBuiltContractIsGoodEnoughToBuildAnExplorerOn` | Lint of the built document |
| `TestTheContractHasBrokenNoPromiseOfTheReleasedOne` | The comparison, with `api/released.yaml` and `api/approved-breaks.json` read as `main` has them |
| `TestTheServerBuildsFromTheContractWithEveryHandlerBound` | Every operation of the real server has its handler |
| `TestTheServerDoesNotStartWhenTheContractAndTheHandlersDisagree` | `MismatchError` |
