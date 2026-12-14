---
title: "Software graph"
level: architecture
status: in-development
branch: graph1
question: "How are the nodes and edges of an Organization's software graph declared, written with the work that learns them, and kept over time?"
---

# Software graph

**Question.** How are the nodes and edges of an Organization's software graph declared, written with the work that learns them, and kept over time?

**Up:** [Records](../../concepts/next/records.md)  
**Also up:** [Entry ledger](../ledger/index.md) · [Modules](../modules/index.md)

## Problem and scope

The platform must answer what depends on what, what runs where, and what held at a time in the past, from records that cannot drift from the work that made them. The scope is `kernel/records/graph` (the catalogue of kinds, the write path, the reads), its statements in `kernel/records/queries/graph.sql`, and the tables `kernel.graph_nodes` and `kernel.graph_edges` (migration `0035_graph.sql`). Callers are kernel parts, through `Graph.Write`, and modules, through `graph.Units.WriteIn` with their unit of work. The public query API, the MCP server, the inventory views and the code graph of a repository are not built; they are listed in [Known limits](#known-limits).

## Model

| Term | Meaning |
|---|---|
| Kind | The type of a node or an edge: the owner's name, a dot and a name (`notes.repository`). An owner is a kernel part or a module; each declares its kinds once, in a catalogue that is sealed before any write. |
| Node | A thing named by its kind and its **key**, the thing's stable external name (a path, a digest). Its id is derived from the Organization, the kind and the key (`graph.NodeID`, a name-based UUID), so the same thing recorded twice is one node. |
| Edge | A directed relation of a kind from one node to another. Its kind names the kinds of node each end may be, of any owner. |
| Span | One row: what was known of a node or an edge from `begun_at` to `ended_at`. A span that still holds ends at `infinity`. |
| How | How a span was established: `observed` by the platform, `declared` by a person, derived by a `rule`, or derived by a model (`ai`, reserved: refused in this slice). |
| Properties | Only the typed properties the kind declares (`string`, `int`, `bool`, `time`), bounded in bytes. |

## Invariants

| Id | Property | Enforced by | Test |
|---|---|---|---|
| GRAPH-1 | A write that repeats what holds changes nothing; a change of the properties or the how of a node or edge ends the span that held and begins the next at the same instant; an end of an edge or a removal of a node sets `ended_at`, never deletes. | `Graph.write`: the statements `EndChangedNodes`, `InsertNodes`, `EndChangedEdges`, `InsertEdges`, `EndEdges`, `EndNodes`; the unique keys `(org_id, node_id, ended_at)` and `(org_id, from_id, kind_name, ended_at, to_id)` | `TestTheSameThingRecordedTwiceIsOneNodeAndAChangeKeepsItsHistory` |
| GRAPH-2 | A span begun and then changed or ended in the same transaction, which no other transaction saw, is changed in place or deleted: no empty span is kept (`ended_at > begun_at` is a check of both tables). | `ChangeNodesBegunHere`, `ChangeEdgesBegunHere`, `DeleteNodesBegunHere`, `DeleteEdgesBegunHere` (a span begun at `now()` by the same writer and request) | `TestASpanBegunAndEndedInOneTransactionLeavesNoHistory` |
| GRAPH-3 | A writer writes only the kinds it declared, removes only nodes of its own kinds, and gives each property the declared type and size; the ends of an edge are of the kinds its kind names and hold now; a batch is refused whole and leaves nothing. | `Graph.prepare` (`ErrUndeclared`, `ErrNotYourKind`, `ErrBadWrite`, `ErrTooLarge`), `MissingNodes` (`ErrNoNode`); the unit's transaction rolls back | `TestAWriteThatBreaksTheCatalogueIsRefusedAndLeavesNothing` |
| GRAPH-4 | No writer can say a span was derived by a model. | `Graph.prepare` (`ErrReserved`) | `TestAWriteThatBreaksTheCatalogueIsRefusedAndLeavesNothing` |
| GRAPH-5 | A graph change commits only with an entry of the ledger in the same transaction: the graph's tables are behind the wall and are not bookkeeping. | The check at commit of every walled table ([MOD-5](../modules/index.md#invariants)) | `TestAGraphWriteWithNoEntryDoesNotCommit` |
| GRAPH-6 | Every span names the writer, the operation and the request of the call that recorded it, and the call that ended it; `begun_at` is the start of the writing transaction, the time the ledger stamps the call's entries with, so the entries that record a span are those of its request and time. | `Graph.write` refuses a call with no operation or request (`ErrNoCall`); the columns are `NOT NULL` | `TestEachSpanNamesTheCallWhoseEntriesRecordIt` |
| GRAPH-7 | One Organization cannot read or change another's graph, and the same key in two Organizations is two nodes. | `kernel.wall` on both tables; `NodeID` includes the Organization | `TestTheWallSuitePassesTheLedger`, `TestTheGraphOfOneOrganizationIsNotAnothers` |
| GRAPH-8 | A kernel part writes only in a transaction bound to the Organization of its scope; a module writes only in its unit, as its module, and a read-only unit writes nothing. | `Graph.Write` (`tenancy.BoundTo`, `ErrNoTransaction`), `Units.WriteIn` (`ErrReadOnly`, the unit's `ErrUnitEnded`) | `TestAKernelPartWritesItsOwnKindsInItsTransaction`, `TestAReadOnlyUnitWritesNothing` |
| GRAPH-9 | Removing a node ends every edge that holds to or from it, of any owner's kind, or, past the setting `MaxEndedByRemove`, does nothing. | `Graph.remove` (`ErrTooManyEdges`) | `TestRemovingANodeEndsItsEdgesWithinTheSetting` |
| GRAPH-10 | A declaration is refused whole when a kind lacks its owner's prefix, is declared twice, has a property twice or untyped, or an edge kind names no end; the catalogue refuses declarations once sealed, and seals only when every end names a declared kind of node. | `Registry.Declare`, `Registry.Seal` (`ErrDeclaration`), `New` (`ErrNotReady`) | `TestTheCatalogueRefusesBadDeclarations` |

## Decisions

| Decision | Reason |
|---|---|
| A graph change rides on the caller's entry, and is neither an entry of its own nor bookkeeping. | The action is recorded once, by the part that knows what it did; the span carries the call's request and time, which name that entry. An entry per span would double the ledger for no new fact, and bookkeeping would let a graph change commit with no record, which only the owner may allow. |
| A node's id is derived from its kind and key. | An edge names its ends without a read, a batch needs no lookup, and two writers of the same thing meet on one node. |
| History is spans in the same tables, with `ended_at = infinity` for what holds. | One key serves the current read (`ended_at = infinity`, an equality) and the read at a time (`ended_at > t`, a range); no copy to a history table is made on a change. |
| No partitioning. | Every read and write is a walk of an index that leads with the Organization (and the node); its cost grows with the logarithm of the table, not with its size, and the measured plans at five million edges in one Organization are the same walks. Partitioning by time would split one node's history across partitions; by hash of the Organization it would not shorten a walk. The upkeep is ordinary vacuum; retention of ended spans is a known limit. |

## Failure modes

| Failure | Behavior | Error |
|---|---|---|
| A batch breaks the catalogue or the settings | Nothing of the batch is written; the unit fails | `ErrUndeclared`, `ErrNotYourKind`, `ErrBadWrite`, `ErrTooLarge`, `ErrReserved` |
| An edge names a node that does not hold | Nothing is written | `ErrNoNode` |
| Two transactions begin the first span of the same node or edge at once | The second waits for the first, then fails on the unique key; the caller retries | `tenancy.IsDuplicate` |
| The unit records no entry | The transaction does not commit | `work.ErrUnrecorded` |

## Known limits

- No module can declare kinds or write yet: the manifest field and `Kit.Graph` need names added to the module surface (`quality/rules.json`, rule `module-surface`), which is the owner's decision.
- The public query API, the MCP server, the inventory, overrides with a reason, per-source refreshes and the code graph of a repository are not built.
- Ended spans are kept until the Organization is erased; no retention setting exists.
- The permission of a read is asked once per Organization; the check per Project comes with scoped permissions.
