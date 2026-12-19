// Package faces computes the command-line face of every operation of the contract, at run time, from the contract itself. Nothing
// is written per operation and no file is generated: a program reads the contract a server serves (GET /v1/openapi.json), hands the
// text to Build, and gets one Command for each operation a bearer token can reach, with its name, its inputs, its help and the
// columns of its answer. A newer or an older server therefore needs no new build of the program, and an operation cannot be missing
// from a face by an oversight: an operation that has no command is listed in Catalog.Skipped with the reason.
//
// The package does no input or output and reads no environment: it takes bytes and returns values, so the program that uses it
// (kernel/api/faces/cli) owns every file, connection and credential.
//
// # Names
//
// The area of a command is the first tag of its operation (pipelines, git, access). The verb is the operation id with the area
// prefix taken off, in kebab case: pipelinesStartFlight is "pipelines start-flight", and listAuditKinds, which has no prefix, is
// "audit list-audit-kinds". Two operations that would get one name are a collision: the first by operation id keeps the name, the
// other is skipped with the reason and listed in Catalog.Collisions, so a gate can fail on it without the user ever seeing it.
//
// # Inputs
//
// The parameters of the path other than the Organization are positional, in path order. The Organization comes from the program's
// profile or --org. Every query parameter, every header parameter that is not the server's own bookkeeping (Idempotency-Key, If-Match)
// and every top-level property of the body that is a scalar becomes a flag of the same name in kebab case. Any other body comes from
// a file or standard input as JSON, and the flags are laid over it.
package faces
