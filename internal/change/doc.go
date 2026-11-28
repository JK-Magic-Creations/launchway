// Package change holds the pure rules of change management: what tier an Environment is, whether a Launch to it makes a
// change record and waits, when a window is open, how risk is scored (CEL decides, expr produces values) and which
// Clearance a change needs. It reads and writes nothing: internal/store keeps the records, internal/engine asks the
// questions at a Launch, and the API, the command line and the MCP server show the answers.
package change
