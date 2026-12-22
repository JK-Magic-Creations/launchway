---
title: "Software graph"
level: architecture
status: in-development
question: "How are the nodes and edges of an Organization's software graph declared, written with the work that learns them, and kept over time?"
---

# Software graph

**Question.** How are the nodes and edges of an Organization's software graph declared, written with the work that learns them, and kept over time?

**Up:** [Records](../../concepts/next/records.md)  
**Also up:** [Entry ledger](../ledger/index.md) · [Modules](../modules/index.md)

## Problem and scope

The platform must answer what depends on what, what runs where, and what held at a time in the past, from records that cannot drift from the work that made them. The scope is `kernel/records/graph` (the catalog of kinds, the write path, the reads), its statements in `kernel/records/queries/graph.sql`, and the tables `kernel.graph_nodes` and `kernel.graph_edges` (migration `0039_graph.sql`), with the evidence in `kernel.graph_scopes`, `kernel.graph_evidence` and `kernel.graph_subjects` (migration `0080_graph_evidence.sql`, statements in `evidence.sql`). Callers are kernel parts, through `Graph.Write`, and modules, through the door `Kit.Graph()` (`graph.Units`) with their unit of work: [What a module can do](#what-a-module-can-do). The public query API, the MCP server, the inventory views and the code graph of a repository are not built; they are listed in [Known limits](#known-limits).

## Model

| Term | Meaning |
|---|---|
| Kind | The type of a node or an edge: the owner's name, a dot and a name (`notes.repository`). An owner is a kernel part or a module; each declares its kinds once, in a catalog that is sealed before any write. |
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
| GRAPH-3 | A writer writes only the kinds it declared, removes only nodes of its own kinds, and gives each property the declared type and size; the ends of an edge are of the kinds its kind names and hold now; a batch is refused whole and leaves nothing. | `Graph.prepare` (`ErrUndeclared`, `ErrNotYourKind`, `ErrBadWrite`, `ErrTooLarge`), `MissingNodes` (`ErrNoNode`); the unit's transaction rolls back | `TestAWriteThatBreaksTheCatalogIsRefusedAndLeavesNothing` |
| GRAPH-4 | No writer can say a span was derived by a model. | `Graph.prepare` (`ErrReserved`) | `TestAWriteThatBreaksTheCatalogIsRefusedAndLeavesNothing` |
| GRAPH-5 | A graph change commits only with an entry of the ledger in the same transaction: the graph's tables are behind the wall and are not bookkeeping. | The check at commit of every walled table ([MOD-5](../modules/index.md#invariants)) | `TestAGraphWriteWithNoEntryDoesNotCommit` |
| GRAPH-6 | Every span names the writer, the operation and the request of the call that recorded it, and the call that ended it; `begun_at` is the start of the writing transaction, the time the ledger stamps the call's entries with, so the entries that record a span are those of its request and time. | `Graph.write` refuses a call with no operation or request (`ErrNoCall`); the columns are `NOT NULL` | `TestEachSpanNamesTheCallWhoseEntriesRecordIt` |
| GRAPH-7 | One Organization cannot read or change another's graph, and the same key in two Organizations is two nodes. | `kernel.wall` on both tables; `NodeID` includes the Organization | `TestTheWallSuitePassesTheLedger`, `TestTheGraphOfOneOrganizationIsNotAnothers` |
| GRAPH-8 | A kernel part writes only in a transaction bound to the Organization of its scope; a module writes only in its unit, as its module, and a read-only unit writes nothing. | `Graph.Write` (`tenancy.BoundTo`, `ErrNoTransaction`), `Units.WriteIn` (`ErrReadOnly`, the unit's `ErrUnitEnded`) | `TestAKernelPartWritesItsOwnKindsInItsTransaction`, `TestAReadOnlyUnitWritesNothing` |
| GRAPH-9 | Removing a node ends every edge of the remover's own kinds that holds to or from it, or, past the setting `MaxEndedByRemove`, does nothing. An edge another owner drew to the node stays and points at a node that has ended: the removal is never held back by, and never counts, edges its writer cannot read. | `Graph.remove`, `Registry.touching` (`ErrTooManyEdges`) | `TestRemovingANodeEndsItsEdgesWithinTheSetting`, `TestRemovingANodeLeavesTheEdgesOfOtherModulesAlone` |
| GRAPH-10 | A declaration is refused whole when a kind lacks its owner's prefix, is declared twice, has a property twice or untyped, or an edge kind names no end; the catalog refuses declarations once sealed, and seals only when every end names a declared kind of node. | `Registry.Declare`, `Registry.Seal` (`ErrDeclaration`), `New` (`ErrNotReady`) | `TestTheCatalogRefusesBadDeclarations` |
| GRAPH-11 | Every read asks the viewer once, through one function, whether it may read the Organization's graph (permission `graph.read`), and runs only in a transaction bound to the Organization of its scope; a kind the catalog does not hold and a cursor no read made are refused. | `Graph.allowed` (`ErrDenied`), `tenancy.BoundTo`, `ErrUndeclared`, `ErrBadCursor` | `TestEveryReadAsksThePermissionAndHoldsToItsOrganization` |
| GRAPH-12 | A node read now returns the span that holds; read at a time, the span that held then (`begun_at <= t < ended_at`); a removed node is not found now and is found at the times it held. | `Graph.Node` (`GraphNodeHolding`, `GraphNodeAt`) | `TestANodeIsFoundByItsKeyNowAndAtATime` |
| GRAPH-13 | A page of neighbors reads at most `Limit + 1` rows of one index, whatever the history of the node: a page at a time leaves out what began after the time and may be short, with a `Next`. Followed to the end, the pages give each edge that held once. | `Graph.Neighbors` | `TestNeighborsArePagedByKindAndDirectionNowAndAtATime` |
| GRAPH-14 | A walk goes breadth first, one statement for each level, reaches a node once (a cycle ends it), reads at most its budget of rows, steps at most its depth and runs at most its time, each a setting with a most; it says why it stopped (`Cut`), and says nothing was cut only when it saw every node it could reach. | `Graph.Walk`, `Settings.WalkDepth`, `WalkRows`, `WalkTime` and their most | `TestAWalkIsBoundedAndSaysWhereItWasCut` |
| GRAPH-15 | What changed between two times is listed in the order of time, each beginning and each end once, across pages. | `Graph.Changes`: four walks of the indexes of the times, merged | `TestWhatChangedBetweenTwoTimesIsListedInOrderOnce` |
| GRAPH-16 | The graph of a deleted Organization, its history included, is erased with it, as the owner login counts it (no row of either table); another Organization's is untouched. | The sweep finds both tables by their Organization column | `TestTheGraphOfADeletedOrganizationIsErasedWithIt` |
| GRAPH-17 | At five million edges in one Organization (checked by a release step) and at 100,000 edges (checked in every run), every statement of the reads and of the write path walks only the indexes named for it, holds every scan to the Organization, scans no table from start to end, sorts nothing, and reads no more rows than its page, its node or its batch needs, planned for its values and for any value. | The statements' shape: each element of a batch is one probe in a `LATERAL` subquery with `LIMIT 1`, a span to change is named by its id | `TestEveryReadAndWriteOfTheGraphWalksOnlyItsIndexes` (every run), `TestAtFiveMillionEdgesEveryReadWalksOnlyItsIndexes` (release step) |
| GRAPH-18 | A module cannot write the graph by the form of a kernel part, which takes a transaction and the name of a writer. | The package of the graph is not importable by a module (the closed list of packages a module may import), and the rule `module-surface` lists by name the value types as `kernel/module` aliases and the forms of `graph.Units` (write, node, neighbors, walk and those of evidence), never the forms of `graph.Graph`; the example module writes its node and places its resource by these names alone | `TestDataBansRefuseViolationsAndPassCompliantCode` (fixture "a module writes the graph by the form of a kernel part, as another writer") |
| GRAPH-19 | A module declares the kinds it owns in its manifest (`Manifest.Graph`); each name is the module's own and a dot, each kind is explained, each end of an edge kind names a kind of the module, of a module it needs, or of a kernel part, and each kind of resource the module declares is also a kind of node of the same name. A manifest that breaks one is refused when the modules are loaded. | `module.checkGraph`, `Set.checkGraphEnds`, `graph.CheckDecl` | `TestAModulesGraphKindsAreHeldToItsNamesAndItsNeeds`, `TestAResourceKindWithNoNodeKindIsRefusedAtLoad` |
| GRAPH-20 | A module writes and retires only the kinds of its own manifest, and only through the door of its own kit, in a unit of its own module. | `Units.begin`, `Graph.own`, `Graph.ownEdge` | `TestAModuleWritesOnlyTheKindsItsManifestDeclares` |
| GRAPH-21 | A module reads its own kinds and those of the modules it needs, and no others; a walk does not reach a node of a kind it may not read and does not go through it, and a page leaves out an edge whose other end is such a kind. | `Units.mayNode`, `Units.mayEdge`, the filter of `Graph.walk` and of `Units.NeighborsIn` | `TestAModuleReadsOnlyItsOwnKindsAndTheKindsOfItsNeeds` |
| GRAPH-22 | A module reads in its unit's transaction, so what it wrote in the unit it reads back, and each read runs in a savepoint that is rolled back when it ends, on success and on error: the planner settings and the statement timeout are the unit's own again, and a statement the database ended (a walk's time ran out) does not abort the unit. The time of a walk in a unit is the database's statement timeout, a share of the budget for each of its at most Depth + 1 statements, never the context's. | `tenancy.HoldToIndexesBriefly`, `Units.open`, `Graph.walk` | `TestAGraphReadInAUnitLeavesTheUnitsOwnStatementsUnheld`, `TestAWalkThatRunsOutOfTimeLeavesTheUnitAliveAndItsWritesKept`, `TestABriefHoldIsUndoneAndSurvivesAStatementItEnded` |
| GRAPH-23 | A node or an edge of an evidenced kind holds while any evidence of it does: it begins with the first piece of any scope and ends with the last, so what two sources say never takes from each other. Such a node has no properties of its own, and such a kind is not written directly. | `Units.SayIn`, `DropIn`: the counts of `kernel.graph_subjects`; `Graph.direct` (`ErrEvidenced`) | `TestASharedNodeHoldsWhileAnySourceSaysIt`, `TestEvidenceIsHeldToItsRules` |
| GRAPH-24 | A page replaces exactly its range of its scope. An unchanged run writes no evidence, no count and no span, and a page said again changes nothing. | The order of a run (`SortEvidence`), `ListEvidenceRange`, the difference of what is held and what is said | `TestAnUnchangedScanWritesNothing`, `TestARunIsSaidInBoundedPages` |
| GRAPH-25 | A run older than the newest a scope has seen changes nothing, however late it starts or finishes. | The run number and commit kept in the locked row of the scope (`ErrStaleRun`, `ErrOutOfOrder`) | `TestAnOlderRunNeverReplacesANewerOne` |
| GRAPH-26 | A scope that says an edge says its evidenced ends. | `evidence.ends` (`ErrNoNode`); the unit rolls back | `TestEvidenceIsHeldToItsRules` |
| GRAPH-27 | A dropped scope ends everything it said, a page at a time, edges before nodes, and takes nothing until it is reopened. | `Units.DropIn`, `ReopenIn` (`ErrScopeClosed`) | `TestADroppedScopeTakesNothingUntilItIsReopened` |
| GRAPH-28 | A scope that is too large is refused before anything changes and keeps the last finished run, and says which run failed and why. | `Total` on the first page (`ErrScopeFull`), `FailIn`, `EvidenceIn` | `TestAFailedRunKeepsTheLastState` |
| GRAPH-29 | Scans side by side that say and drop the same nodes succeed, one waiting for another or running again; no advisory lock is taken. | The row of each node and edge in `kernel.graph_subjects`, locked in the order of the ids | `TestManyScansSideBySideOnSharedNodes` |
| GRAPH-30 | Each statement on the evidence walks an index that leads with the Organization and reads a small multiple of its batch. | The statements in `kernel/records/queries/evidence.sql` | `TestEveryStatementOnTheEvidenceWalksOnlyItsIndexes` |
| GRAPH-31 | A node is not removed while the remover's own evidence speaks of it, and a node begun again ends no edge that evidence says. | `Graph.refuseSaid` (`ErrStillHeld`), `endStaleEdges` | `TestANodeThatEvidenceSpeaksOfIsNotRemoved`, `TestANodeBegunAgainKeepsTheEdgesEvidenceSays` |
| GRAPH-32 | One edge that flaps never stops its scope from being said: at the most spans it may have, an edge that evidence says is held by its last span again, and the write says so. | `Graph.holdToTheSpanLimit`, `Result.EdgesAtLimit` | `TestAnEdgeAtItsMostSpansHoldsAgainAndDoesNotRefuseTheScope` |
| GRAPH-33 | The limit of scopes counts the open ones and is asked only by what opens one; a failure and a drop are always recorded; the row of a dropped scope goes once its node has been gone for a while. | `Graph.withinTheMostScopes`, `forgetClosedScopes` | `TestOnlyOpeningAScopeIsHeldToTheLimit`, `TestTheRowOfADroppedScopeGoesAfterItsNode` |
| GRAPH-34 | A page holds the node its scope is about against removal, so a removal beside a first page waits and sees the scope. | `evidence.openToSay` | `TestARemovalBesideAFirstPageLeavesNoScopeBehind` |
| GRAPH-35 | Every statement of the write path finds its spans by a key, with or without statistics. | the statements in `kernel/records/queries/graph.sql` | `TestTheWriteStatementsWalkTheKeysWithNoStatistics` |
| GRAPH-36 | A read of the kinds a reader may see walks to those kinds only, gives each edge once whether or not its row has its far ids, and compares the real kinds, so an id shows nothing and hides nothing. | `FarID`, the `*Among` statements in `kernel/records/queries/graph.sql`, `Graph.FillFarIDs` | `TestTheFarIDNeverChanges`, `TestAReadJoinsFilledAndUnfilledEdgesWithNoGapAndNoDouble`, `TestAFarIDShowsNothingTheKindsDoNot` |
No key, file, property or commit holds a control character, a mark that changes the direction of writing or bytes that are not text (`ErrBadWrite`); in the reason of a failed run each becomes a space, so a scope can always record why.

The look at every Organization after a change of build does not write to a suspended Organization: it records that the look is owed and makes it after the Organization is resumed: within a beat (30 s) while no more than a hundred are owed one, and a beat more for each further hundred.

## What a module can do

A module lists in its manifest the kinds of node and of edge it owns (`Manifest.Graph`, a `module.GraphDecl`), each named with the module's name and a dot. An edge kind names the kinds of node it may join: the module's own, those of a module it lists in `Needs`, and those of a kernel part (`projects.project`). The word `graph.AnyResource` as an end stands for every kind of resource of the module and of the modules it needs (for the kernel's own `projects.holds` edge, of every module); it is replaced by the kinds when the server is composed, so the catalog holds kinds only. A kind of resource a module places in Projects is also a kind of node of the same name. A node a Project still holds (the edge `projects.holds` into it) cannot be removed: the removal is refused with `ErrStillHeld` (a kernel part's kind of edge says it pins its far end), so the graph and the register of Projects keep agreeing; the module takes the resource out of the register (`RemoveIn`), then removes the node.

The module is given one door, `Kit.Graph()`, which works only inside a unit of work of that module:

| Form | What it does |
|---|---|
| `WriteIn(ctx, unit, graph.Batch)` | Upserts nodes and edges, ends edges and removes nodes, of the module's own kinds only, in the transaction of the module's own change. A node's id comes from its kind and its key, so the same thing recorded twice is one node. Each node and edge says how it is known: `observed` (the platform saw it), `declared` (a person said so) or `rule` (a rule derived it). A repeat changes nothing. An edge that stops holding is ended with `Batch.Ends` (or by removing a node), which closes its span and keeps it: `begun_at` and `ended_at` say when it held. The unit must record an entry of its own. |
| `NodeIn(ctx, unit, ref, at)` | The span of a node now, or at a time. |
| `NeighborsIn(ctx, unit, query)` | A page of the edges of one kind out of or into a node, with the node at the other end, now or at a time. |
| `WalkIn(ctx, unit, query)` | The nodes reached from a node by edges of the kinds named, breadth first, within a budget of depth, rows and time, saying why it stopped. |
| `SortEvidence`, `SayIn`, `FailIn`, `DropIn`, `ReopenIn`, `EvidenceIn`, `ScopesIn` | What a source of the module says of one thing, for the kinds that hold by [evidence](#evidence-what-holds-because-a-source-says-so). |

The reads are of the module's own kinds and of the modules it needs. A kind of another module is refused (`ErrNotReadable`), and a kernel part's kinds are not read by a module. The limits are the graph's settings (below): a batch, a key, the bytes of the properties and the size of a page are bounded, a walk is bounded in depth, rows and time whatever it asks for, and the properties are the typed values their kind declares, data and never code. The permission to read the graph (`graph.read`) is the one the module's own operation already asked; the public reads of the graph by API, command line and MCP are a later part. No module writes the graph yet.

## Evidence: what holds because a source says so

A kind of node or edge marked `Evidenced` (a package, a manifest's dependency on it) is not written directly. A **source** (a module's name, a dot and a name) says what it found about one thing, the **scope**: everything `notes.manifests` says about one repository. Each piece of evidence is a node or an edge, the file it was seen in, how it is known and, for a node, its properties. A node or an edge holds while any evidence of it does; the commit at which it was seen belongs to the scope, never to the node or the edge.

A scope is said as a **run** in pages, in the order `SortEvidence` gives (nodes, then edges, by id and file). The run has the number of the push that was looked at, and its commit. `SayIn` takes a page: between where the run had come to and the page's last item, the scope then holds the page's items and nothing else. There is no mark-and-sweep, and no staging table. The first page says how many items the run has (`Total`), and a run larger than `MaxScopeRows` is refused there, so the scope keeps what the last finished run said. A source that cannot scan the whole thing (a cut) does not start to say it, and records why with `FailIn`. A run that stops between two pages leaves the scope part old and part new, and `EvidenceIn` says so (`Updating`) until the same run or a newer one finishes. A reader of a scope is told "as of commit X, last try failed because Y" from `Commit`, `Failed` and `Failure`.

When a repository is deleted or put in the trash, a source is turned off, or a repository moves to another Project, `DropIn` ends everything each of its scopes said (`ScopesIn` lists a source's scopes), and `ReopenIn` lets it be said again after a restore. A node written directly is not removed while the remover's own evidence speaks of it, as a scope about it or an edge of it (`ErrStillHeld`): ending such an edge would leave its evidence standing and the edge would never come back. What another owner says stays, as its other edges do; an edge that evidence says is also kept when its end is removed and begun again.

The table is for what a repository names: packages, images, manifests, up to 200,000 rows in a scope. Symbols inside code do not go in it; they get a store of their own.

## Reads and their cost

Every read runs after `tenancy.HoldToIndexes`, so the database plans it as a walk of an index or refuses it, and returns the time before which the graph is settled (`SettledBefore`): a read at a later time may still change as open transactions commit.

| Read | Statements | Cost |
|---|---|---|
| `Node` now or at a time | `GraphNodeHolding` or `GraphNodeAt` | One probe of the key `(org_id, node_id, ended_at)`, at most one row. |
| `Neighbors` of a kind, out or in, now or at a time | `GraphOutHolding` / `GraphInHolding`, then at a time `GraphOutEndedAfter` / `GraphInEndedAfter` | At most `Limit + 1` rows of one index of the edges from the cursor, and one probe of the nodes for each. |
| `Walk` | `GraphFrontierOut` / `GraphFrontierIn`, one for each level | At most `Depth + 1` statements; at most `Rows` edges read in all, each one probe of an index of the edges and one of the nodes; stopped at `Time`. |
| `Changes` between two times | `GraphNodesBegun`, `GraphNodesEnded`, `GraphEdgesBegun`, `GraphEdgesEnded` | Four walks of the indexes of the times from the cursor, each at most `Limit + 1` rows. |

A read that may see only some kinds of node (a module's) does not read the edges to the others and throw them away. Each edge row carries two far ids, one for each direction, derived from the kind of the edge and the kind of the node at that end (`FarID`), and the indexes lead with the node and the far id, so such a read is one probe for each kind it may see. A server of an earlier release writes no far ids; those rows are read through a partial index of the unfilled ones and compared one by one, and the look after a change of build fills them, at most `MaxBatch` in a transaction.

The reads take the transaction, the scope and a `Viewer`, and return pages with opaque cursors, the shape the public query API and the MCP server will serve.

## Measured

The plans are held twice. `TestEveryReadAndWriteOfTheGraphWalksOnlyItsIndexes` runs in the ordinary run: 20,000 nodes, 100,000 edges and a node with 20,000 more, every statement planned for its values and for any value, also with a list of the kinds a reader may see. `TestAtFiveMillionEdgesEveryReadWalksOnlyItsIndexes` is a release step, run on a server before a release, and not part of the ordinary run because it fills a database of several gigabytes: it carries the build tag `scale`, and runs with `go test -tags scale -run TestAtFiveMillionEdges ./kernel/records/graph/` against a test database of its own that has the room. It writes one Organization's graph through the write path, a batch of 1000 to a unit of work with its entry, four units at once: a million nodes, five million edges among them and a node with twenty thousand more, then ends and changes some. On a developer workstation with the test database in memory it wrote 55,000 nodes and 50,000 edges a second. Read one at a time, each in a transaction of its own (the opening and binding of the transaction included), it served 800 nodes by key, 470 pages of 100 neighbors of the large node, 150 walks of depth 3 and 240 pages of 100 changes a second. The test's database is dropped when it ends. These figures are one machine's, logged by the test; what the test asserts is the plans (GRAPH-17).

A first run of evidence of 100,000 nodes and edges (50,000 packages, pages of 1000) on a developer workstation took 7 s, and a run that then drops half of them 3 s. Before the probes of the node that holds were written as probes of its latest span the first run took 75 s: with no statistics yet, the planner walked every holding span of the Organization for each node, in the statements that write nodes.

## Settings

| Setting | Default | Most |
|---|---|---|
| `MaxBatch`: the most nodes, edges, ends and removals in one write | 1000 | 100000 |
| `MaxKeyBytes`, `MaxPropsBytes`, `MaxStringBytes` | 512, 5120, 1024 | 512, 8192 (the tables' checks) |
| `MaxEndedByRemove`: the most edges the removals of one write end | 10000 | 1000000 |
| `Page`, `MaxPage`: the items of a page | 100 | 10000 |
| `WalkDepth`, `WalkRows`, `WalkTime`: a walk's budget | 8, 2000, 5 s | `MaxWalkDepth` 64, `MaxWalkRows` 50000, `MaxWalkTime` 1 min |
| `ReopenGap`: an edge that comes back within this gap of ending reopens its last span. Off by default (every gap is a span), because a reopened span says the edge held through the gap; a kind with `EdgeKind.KeepsEveryGap` (`projects.holds`) is never reopened; a negative gap is refused | 0 | 1 h |
| `MaxScopeRows`: the most pieces of evidence of one scope | 200000 | 1000000 |
| `MaxScopeBytes`: the most bytes of text in the evidence of one scope | 100 MiB | 1 GiB |
| `MaxScopes`: the most open scopes of one Organization | 100000 | 10000000 |
| `KeepClosedScopes`: how long a dropped scope's node has been gone before the scope's row is removed | 7 days | none |
| `MaxEdgeSpans`: the most spans one edge keeps | 1000 | 1000000 |

## Decisions

| Decision | Reason |
|---|---|
| A graph change rides on the caller's entry, and is neither an entry of its own nor bookkeeping. | The action is recorded once, by the part that knows what it did; the span carries the call's request and time, which name that entry. An entry per span would double the ledger for no new fact, and bookkeeping would let a graph change commit with no record, which only the owner may allow. |
| A node's id is derived from its kind and key. | An edge names its ends without a read, a batch needs no lookup, and two writers of the same thing meet on one node. |
| History is spans in the same tables, with `ended_at = infinity` for what holds. | One key serves the current read (`ended_at = infinity`, an equality) and the read at a time (`ended_at > t`, a range); no copy to a history table is made on a change. |
| No partitioning. | Every read and write is a walk of an index that leads with the Organization (and the node); its cost grows with the logarithm of the table, not with its size, and the plans at five million edges in one Organization are the same walks (GRAPH-17). Partitioning by time would split one node's history across partitions; by hash of the Organization it would not shorten a walk. The upkeep is ordinary vacuum and analyze; retention of ended spans is a known limit. |
| A batch is probed element by element, and a span changed is named by its id. | Over a batch of a thousand, a join with the table looks cheaper to the planner than a thousand probes while the table is small, and then costs the whole table on every batch as it grows. A `LATERAL` subquery that names the element and stops at one row can only be a probe. |
| A page at a time is bounded by what it reads, not by what it returns. | Which edges held at a past time is a question of intervals that no B-tree answers in one walk: the edges that hold now but began after the time are read and left out. Bounding the rows read keeps every page cheap; a short page with a `Next` says there is more. |
| A walk runs level by level from the program, not as a recursive statement. | The budget of rows, depth and time is kept exactly and the reason for a cut is known; a recursive statement can only be stopped by its own limits, after its work. |

## Failure modes

| Failure | Behavior | Error |
|---|---|---|
| A batch breaks the catalog or the settings | Nothing of the batch is written; the unit fails | `ErrUndeclared`, `ErrNotYourKind`, `ErrBadWrite`, `ErrTooLarge`, `ErrReserved` |
| An edge names a node that does not hold | Nothing is written | `ErrNoNode` |
| Two transactions record the same node or edge at once | The second waits for the first, then looks again and writes what it was given over what it finds (the same contents change nothing). A batch is written in the order of the ids, so two batches do not wait for each other in a circle | none |
| A unit writes the same things as another in several batches taken in different orders | PostgreSQL ends one of the two as a deadlock, a conflict like any other: the unit runs again | `tenancy.IsConflicting` |
| A transaction that began before another wrote acts after it (its `now()` is too early for the spans) | Nothing is written; the unit runs again with a new `now()` | `tenancy.IsConflicting` |
| A node is removed while an edge to it is written | One waits for the other: the removal ends the edge, or the edge is refused | `ErrNoNode` |
| The unit records no entry | The transaction does not commit | `work.ErrUnrecorded` |
| An edge has kept `MaxEdgeSpans` spans and is seen again after it ended | Nothing of the batch is written and the unit fails; the failed call is what is recorded, since a failed unit's transaction keeps no entry of its own | `ErrTooManySpans` |
| The same for an edge that evidence says | The write is made: its last span holds again, the gap since it ended is not kept in its history, a log line says how many edges did this, and `Result.EdgesAtLimit` counts them. |
| A walk reaches its budget | It returns what it reached and the reason it stopped; an edge to a node the reader may not read is left out in the statement, before the rows are counted, so it takes none of the budget | `Cut` is `depth`, `rows` or `time` |
| The graph tables have never been analyzed | A connection may keep a plan made for an empty table, which scans the table for each element of a batch, until the table is analyzed; autovacuum analyzes it after its first rows | none: the write is slow, not wrong |

## Known limits

- One module's hook that fails blocks the catch-up of the modules after it: the backfill of the hook marks goes module by module in one order, and a hook that keeps failing holds the later ones at the mark where it stopped. Not built: a catch-up that goes on past a failing module and reports it.
- A hook makes one round trip to the database for each Project it is told of, in the transaction of the change; a hook that does a lot of work for many Projects is slow. Not built: a hook that receives the Projects of a change as one batch.
- A read of the graph does not yet leave out what only hidden evidence says. Until it does, no public read of an evidenced kind exists.
- While a run is between pages, an edge of the scope can point at a node that the run has already taken away.
- No module writes the graph yet: the door exists (`Kit.Graph`), and the Git, pipelines and inventory modules are to adopt it.
- A module reads only its own kinds and those of the modules it needs, and the kernel kinds a kernel part marks shared when the module lists them in `Manifest.GraphReads` (checked at load): today `projects.project`, of which a module sees the name and path and no other property, and `projects.holds`. A shared read is filtered in the query, before the page's limit, so a page is as full as what the module may read and says nothing of what it may not. Per-Project permission on a read comes with scoped permissions.
- The word `graph.AnyResource` stands for at most 64 kinds of resource at one end of an edge kind (`MaxEndKinds`).
- The public query API (and its command line and MCP form), the inventory, overrides with a reason, per-source refreshes and the code graph of a repository are not built.
- Ended spans are kept until the Organization is erased; no retention setting exists. Every gap of an edge is a span of its own unless the setting `ReopenGap` is set, which trades history for rows: an edge that comes back within it, with the same properties and the same way of knowing, reopens its last span, so a read at a time in the gap says it held and followers of `Changes` are told nothing. A flapping edge is bounded by the cap: an edge that has kept `MaxEdgeSpans` spans is refused with `ErrTooManySpans` rather than grown further. The cap is a failed write, never a silent drop: the owner learns its edge flaps and decides. It is also seen outside the failed call: the graph counts it (`Graph.SpansRefused`, a count kept in the process; no metric reads it yet), waits for the record of it at server shutdown (`Graph.Drain`, called after the requests and the jobs have stopped), logs a line that names the Organization, the owner and the kind of edge (no key and no property value), and records an entry of kind `graph.edge.refused` in a transaction of its own, so the record stays although the caller's unit rolled back. The relation stays refused: every later write of that edge fails the same way until an operator resets or compacts its spans, an operation that is the next step and is not built. The kernel's own edge of a resource held in a Project (`projects.holds`) has a cap of its own, 100,000 spans (`EdgeKind.MaxSpans`, for a kernel part's kind only), in place of the setting: people make and end it, each act recorded, so a person who moves a resource back and forth is not stopped soon, and still nothing grows without bound. A move that passes the cap answers 409 with a plain sentence and changes nothing.
- A node removed by its owner ends only the owner's edges; an edge another module drew to it stays, and reads that reach the node through it mark it `ended`; a walk reports it and does not go on through it. When the owner makes the node again, the edges of every owner that touch it are ended first, in the same write (at most `MaxEndedByRemove`), so a live edge never points at a node that was not live when the edge began; an edge another module wants after the node is back is drawn again by that module. This rule was chosen over a node generation or a check at read time because it costs nothing on a read and is provable from the write alone.
- A read at a time of a node with many edges begun since that time pages through them: each page is cheap and may be short.
- The permission of a read is asked once per Organization; the check per Project comes with scoped permissions.
