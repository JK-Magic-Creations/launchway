---
title: "Add an API operation"
level: how-to
status: exists
question: "How do I add an operation to the API?"
---

# Add an API operation

**Question.** How do I add an operation to the API?

**Up:** [API framework](../architecture/api/index.md)

An operation is a path, a method, a contract entry and a handler. The contract entry comes first; the server does not start until the handler and the entry agree. `modules/ping` is a complete example: it declares `whoami` and `echo` in `modules/ping/contract.yaml` and binds them in `modules/ping/ping.go`.

## Steps

1. **Declare the operation in the fragment of your module.** Add the path and the operation to the module's contract file. Give it a lower-camel-case `operationId`, a `summary` of at most 80 characters, a `description` of at least 20, and at least one tag. Set the extensions of [API contract](../reference/api-contract.md#extensions): class, scope, authentication, idempotency, concurrency and the error codes the operation may answer.
2. **Declare the parameters.** An Organization operation takes the shared parameter `Organization` (`$ref: "#/components/parameters/Organization"`). Every path parameter has a pattern or enum and a maximum length. Every integer query parameter has a minimum and a maximum; every string query parameter has a maximum length or an enum.
3. **Declare the schemas.** Every object has `additionalProperties: false`, every schema and property has a description, and a request body has an `example` that validates. A response has the schema and an example for its success status and `application/problem+json` for each error status.
4. **Choose the idempotency and concurrency modes.**
   - An operation that creates something is `POST` and takes `Idempotency-Key`, `optional` or `required`; the lint refuses a `POST` or `PATCH` Organization route that takes none.
   - An operation that replaces or updates a resource sets `x-launchway-concurrency: etag`, declares a required `If-Match` header and the codes `precondition_failed` and `precondition_required`.
5. **Write the handler.** Use `api.HandleOrg(r, "<operationId>", fn)` for an Organization operation and `api.Handle` for a global one. `fn` receives the context, the call and the decoded request, and returns the response value and an error.
   - Read the Organization and the principal from `call.Scope` and `call.Principal`.
   - Use `call.Tx` for every statement of an Organization operation; it is the bound transaction.
   - Return an error made with `api.NewError("<code>", "<detail>")` for a code the operation declares, or return a tenancy error and let the framework map it.
   - Set a status other than the default with `call.SetStatus`, and `ETag` or `Location` with `call.SetETag` and `call.SetLocation`.
6. **Bind it in `Register`.** Add the call to the module's `Register`. An id that is empty or already bound is `ErrRegistry`.
7. **Make sure the module is run.** `cmd/server` lists the modules in `modules()`.
8. **Regenerate the committed contract.** Run `go run ./cmd/server contract > api/openapi.yaml`, then `make generate` to write the web client from it (`web/src/api/contract.gen.ts`, committed), and review both diffs.
9. **Write the tests.** Test the handler with the example and the refusals of its contract, and, if it writes, test that a change leaves its entry: run the server with the in-memory recorder `Memory()` of `internal/testlib/recordtest` as its `Recorder`, and give a test of a handler an actor with `internal/testlib/actortest`.

### For a list

Declare `x-launchway-list` with `sorts`, `default-sort`, `default-limit` and `max-limit`, and the parameters `cursor`, `limit` and `sort`; the `limit` maximum equals `max-limit`. In the handler call `call.Page()`, run the query with `PageRequest.Fetch()` as its limit and the position `After` as its keyset, and return `api.Paginate(page, rows, position)` as the `items` and `next_cursor` of the response.

### For a stream

Declare `x-launchway-stream` and use `api.HandleOrgStream`. The handler receives a `*api.StreamCall` and a `*api.Stream`. It sends with `Send` and returns when it is done or when its context ends; see [Streams](../architecture/api/streams.md).

## What the gates check

| Gate | Check | Test |
|---|---|---|
| `go test` | The fragment merges with the core and with the other modules | `TestTheCoreAndAModuleMergeAndLintClean` |
| `go test` | The built document passes every lint rule listed in [Contract checks](../internals/api/contract-checks.md#lint) | `TestTheBuiltContractIsGoodEnoughToBuildAnExplorerOn` |
| `go test` | Every operation has a handler of its scope; every example is read and reproduced by the handler's types | `TestTheServerBuildsFromTheContractWithEveryHandlerBound` |
| `go test` | `api/openapi.yaml` is what `server contract` writes | `TestTheCommittedContractIsTheOneTheCodeBuilds` |
| `go test` | The built contract breaks no promise of `api/released.yaml` | `TestTheContractHasBrokenNoPromiseOfTheReleasedOne` |
| `arch` | Only the door says who is acting and calls the recorded door of global work | rules `actor-context` and `global-work` |

A change to `api/released.yaml` or `api/approved-breaks.json` is a change to a protected path and needs the [owner](../glossary.md#owner)'s review.

## Done when

- `make check` passes, including the `docs` gate if a page changed.
- `api/openapi.yaml` is regenerated and its diff holds only the operation you added.
- Every error the handler can return is declared by the operation or is universal.
- A test shows the operation refusing a body, a parameter and a caller it must refuse.
- If the operation changes data, a test shows its entry in the same transaction.
