// Package graph is the software graph of each Organization, the records store's view of what depends on what: typed nodes and
// typed, directed edges whose kinds kernel parts and modules declare (Registry), recorded as a side effect of the work that learns
// them, in that work's transaction (Graph.Write for a kernel part, Units.WriteIn for a module's unit of work).
//
// Every node and edge is kept as spans: a change ends the span that held and begins another, so what held at any time stays
// answerable. Every span says how it was established (How) and which call of which writer recorded it; the entries of the ledger
// that record that call share its request and its transaction's time. The graph's rows are behind the wall and are not
// bookkeeping: a transaction that writes them and records no entry does not commit.
package graph
