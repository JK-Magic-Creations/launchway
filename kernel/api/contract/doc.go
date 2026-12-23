// Package contract is the model of the one contract file the programming interface is described by: an OpenAPI 3.1
// document, built from a core part and the fragments the modules contribute.
//
// The package reads and merges the fragments (Merge), answers what the document says (Operations, Classes, ErrorCodes),
// checks a value against a schema of the document (Document.Validate), says whether the document is good enough to build
// an explorer on (Lint) and whether it broke a promise an earlier document made (Breaking). It holds no server and no
// handler: the server is the package above, and it builds its route table from this model, so a route that is not in the
// document does not exist.
//
// # Extensions
//
// The document carries what the server needs in extensions, so the file stays the single source of truth:
//
//   - x-launchway-classes (document): route classes, each with max-body-bytes and timeout-ms.
//   - x-launchway-errors (document): the closed catalogue of error codes, each with a status, a title and a description.
//   - x-launchway-headers (document, core only): the headers the server sets on every answer, with their fixed values.
//   - x-launchway-class, x-launchway-scope (organization or global), x-launchway-auth (required or none),
//     x-launchway-idempotency (none, optional or required), x-launchway-concurrency (none or etag),
//     x-launchway-error-codes and x-launchway-list (operation): how the operation is served.
//   - x-launchway-permission (operation): the permission the caller needs, handed to the Authorizer with each request.
//   - x-launchway-credential (operation that needs authentication): the one kind of credential the route accepts: operator or
//     person outside any Organization; inside one a person's, or station for a route a Station calls with a request it signed.
//   - x-launchway-permissions (top level of a fragment): the catalogue of permissions, each with what it allows, where it is
//     held (organization, installation or station) and the built-in roles that hold it (none unless held in an Organization).
//   - x-launchway-safety (operation, required): read, change, destructive or decision. A read is a GET or HEAD and only that; a
//     deletion or a purge is destructive or a decision; a step of a ceremony is a change. A decision is what an agent is refused.
//   - x-launchway-mcp (operation): left out, or {expose: false, reason} to keep the operation from being a tool of an agent's
//     endpoint. Whether an operation is a tool is computed from the rest of the contract; expose: true is refused.
//   - x-launchway-session (operation without x-launchway-bearer that no other rule keeps from a token, required): why only a
//     signed-in person may call it, so that it has no command and no tool.
//   - x-launchway-records (operation that changes something, required): the kinds of the ledger the operation writes, or [] with
//     x-launchway-records-reason, the words for why it writes none of its own. Each kind is one some part declares (a test of the
//     server holds the lists to its catalogue).
//   - x-launchway-recorded-read (operation, a read inside an Organization): each or windowed; the read itself is recorded in the ledger.
package contract
