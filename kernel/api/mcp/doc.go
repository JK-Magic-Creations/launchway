// Package mcp is the tools endpoint of the platform: the Model Context Protocol over Streamable HTTP, for an agent that holds an
// API token. It is the protocol side of one operation of the core contract, mcpCall (POST /v1/organizations/{organization}/mcp), and
// nothing else: the door has authenticated the caller, counted the request, found the Organization and asked the Authorizer for the
// permission mcp.use before this package sees a byte.
//
// What it speaks. One JSON-RPC 2.0 message in the body, one answer in the body, with no session and no stream: the answer to a
// request is 200 with the JSON-RPC answer, the answer to a notification is 202, a batch is refused, and a GET is refused by the door
// (405). The protocol versions are exactly four, each read from the text of the specification on this machine: 2026-07-28, which is
// stateless (no initialize; every request carries its version and capabilities in _meta, and server/discover tells a client what is
// supported), and 2025-11-25, 2025-06-18 and 2025-03-26, which use the initialize handshake (answered, and nothing is kept from
// it). Any other version a client names is answered with the newest version of the handshake, which the client may refuse, as the
// specification says; a version named in the MCP-Protocol-Version header that is none of the four is refused (400).
//
// What a tool is. A tool is an operation of the contract that the command line also makes a command of (faces.Ineligible is the one
// rule of both), without the operations marked as no tool and without every decision: a decision is never a tool, for any caller.
// The name of a tool is the operation id in snake case. The input is made from the contract (path parameters, query parameters, the
// body, and the idempotency key and the ETag where the operation takes them); the output is the operation's own answer, typed by its
// response schema. A destructive tool is listed only for a caller who has the right, says so in its annotations, and needs
// confirm: "<tool name>" in its input.
//
// What it never does. It never decides who may do what: tools/list asks the server's own Authorizer, as the caller, for each
// candidate and keeps the ones it allows (and lists the answer for 30 seconds for the same token, Organization and contract), and
// tools/call does not look at that list at all. A call runs the operation through the whole door again, as the caller and with the
// caller's own credential, which this package never sees: Inner.Do builds the request from nothing but the method, the path, the query
// and the three headers a tool sets, so nothing a client sent in its own request reaches the operation, and the door records the call
// as made through MCP. The text of an answer is data that others wrote: it goes into the structured content and into one text part,
// cleaned of what could move a terminal or turn a line around, and never into a description or an error of this package.
package mcp
