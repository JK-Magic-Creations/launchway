// Package api is the kernel part for the programming interface: the interface is described by one file first (the contract, an
// OpenAPI 3.1 document), the server is built from it, and a request is checked against it before a handler sees it. Errors
// have one shape, lists have one way of paging, and a handler of an Organization route is handed a transaction already bound to
// the Organization.
//
// # Contract first
//
// The core part of the contract is core.yaml in this package; every module adds its own fragment (Module.Contract). The
// server merges them (package contract), refuses a document that is not explorer-ready (contract.Document.Lint), builds its
// route table from the operations of the document, and refuses to start unless every operation has a handler, every handler
// has an operation, and every example of the document can be read by the Go types of its handler (Registry). A route that is
// not in the document does not exist. The built document is the committed api/openapi.yaml, and it is served at /v1/openapi.json.
//
// # The order of a request
//
// The order is fixed, and the steps after authentication never run for a caller who is not known:
//
//  1. Request id: a new one, made by the server, returned and logged; a plain X-Request-Id from the caller is logged as a
//     correlation only, never the id of the request in the ledger.
//  2. Route: the escaped path is matched against the contract, segment by segment. No route is 404, a route that does not take
//     the method is 405 with Allow, a segment that decodes to a slash, a backslash or a control character is 400.
//  3. Size: a declared Content-Length above the route class's limit is 413 before anything is read.
//  4. A task starts under the class's timeout, with a recover, so a panic is one uniform 500 and a handler that ignores
//     cancellation is answered 504 when the time is up. Inside it:
//  5. Authentication (Authenticator; none configured means every request that needs one is refused).
//  6. Rate limit of the caller (RateLimiter).
//  7. Parameters: path, query and header parameters against their schemas; an undeclared or repeated query parameter is refused;
//     an operation that updates by ETag answers 428 without If-Match.
//  8. Organization: the route's Organization is looked up and the Authorizer is asked, always, whatever the lookup found; a
//     missing Organization and one the caller may not use are the same 404. A denial in an Organization that exists is recorded
//     off the path of the request: the first DeniedIndividually a minute one by one, the rest as a count.
//  9. Rate limit of the Organization.
//  10. Body: read within the class's limit, application/json only, no repeated name, then the schema (unknown fields are refused).
//  11. The handler, for an Organization route inside the transaction the door opens (read-only for a safe method), with the
//     caller and the call in the context, with the idempotency key, when there is one, claimed and its answer sealed and stored,
//     and with the call ended by one entry of the ledger when it changed something, all in the same transaction.
//  12. The answer is checked against the contract (unless switched off), written once, logged without bodies or credentials,
//     counted (Metrics) and, for a method that can change something, passed to the Auditor, a feed for logs and metrics.
//
// # Streams
//
// An operation that declares x-launchway-stream is a long-lived route served as server-sent events. It passes the same steps as
// every other route up to the Organization and its rate limit, then takes a slot from the StreamLimiter, and then runs for as long
// as it is allowed to: it has no timeout but a heartbeat, an idle time and a bounded buffer, it is checked again every
// recheck-ms, and it ends with a close or reconnect event naming the reason. Its opening and closing are passed to the Auditor; a change it makes through Work leaves one entry of the ledger.
//
// # What the hooks are
//
// Authenticator, Authorizer, RateLimiter, Auditor and Metrics are interfaces. The defaults are safe: no authenticator refuses
// everything, no authorizer allows nothing, the rate limiter is an in-memory token bucket per server, the auditor writes to the
// log, and metrics do nothing.
package api
