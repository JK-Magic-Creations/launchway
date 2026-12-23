---
title: "Projects"
level: architecture
status: exists
question: "How are the Projects of an Organization kept, moved, frozen and removed, and how does a module's resource live in one?"
---

# Projects

**Question.** How are the Projects of an Organization kept, moved, frozen and removed, and how does a module's resource live in one?

**Up:** [Projects](../../concepts/projects.md)  
**Down:** [Projects reference](../../reference/projects.md) · [Modules](../modules/index.md) · [The tenancy wall](../tenancy/wall.md)

## Problem and scope

An Organization arranges what it keeps into folders that nest, are renamed and moved, are frozen when a piece of work ends, and are removed when empty. Modules keep things (repositories, pipelines, packages) that must each live in one folder, and a later part grants rights at a folder and everything below it, so the question "which folders is this one inside?" must be answered by an index read of a bounded size, never by walking rows.

The scope is `kernel/projects`: the Projects of each Organization, their old paths, the Organization's settings of them, the register of modules' resources, and the operations of the API that serve them. The caller is the API (operations bound as a kernel part) and a module, through its unit of work.

Terms used exactly. A **Project** is a folder. Its **name** is one segment (`^[a-z0-9][a-z0-9-]{0,62}$`); its **path** is the names from the top down joined by `/`. Its **ancestors** are the ids from the top Project down to itself; its **depth** is their number. A **subtree** is a Project and every Project below it. A Project is **archived** when its own state says so, and **frozen** when it or one of its ancestors is archived. An **old path** (an alias) is a path a Project had before a rename or a move. A **resource** is a thing a module keeps, of a **kind** the module declares (`<module>.<name>`), registered in one Project with a **visibility**.

Rights are held for the whole Organization today: a resource that is moved is listed elsewhere, and who may read or change it does not change. Rights per Project are planned.

Out of scope: who may do what in a Project (the rights part), what a resource is (its module's), and display names and descriptions (kept by whoever shows them).

## Invariants

Each invariant is a property a test can fail. The tests are in `kernel/projects` and `kernel/module`.

| Id | Property | Enforced by | Test |
|---|---|---|---|
| PROJ-1 | One Organization cannot read, find, resolve, place into, move or delete a Project, old path, setting or resource of another, and cannot tell whether one exists. | Every statement names `org_id`; every table is registered with `kernel.wall`; a Project of another Organization answers as one that does not exist. | `TestTheWallSuitePassesTheProjectsTables`, `TestAProjectIsMadeAtTheTopOrBelowAnother`, `TestAModulePlacesOnlyItsOwnKindsOfResource`, `TestTheProjectsOfAnOrganizationAreServedOverTheAPI` |
| PROJ-2 | Every Organization has a default Project, named `default`, whose id is fixed by the Organization's id. It reads the same (id, path, version, times) before and after it is first written, and it is never deleted, archived or moved below another. It may be renamed. | `DefaultID`; `defaultRow`; the first change of structure, or the first resource placed in it, writes it; `ErrDefault`. | `TestEveryOrganizationHasADefaultProjectBeforeAnyWrite`, `TestTheDefaultProjectStays` |
| PROJ-3 | A path names at most one Project of an Organization. | `UNIQUE (org_id, path)`; `take` refuses a path in use with `ErrTaken`. | `TestTwoProjectsCannotShareAPath` |
| PROJ-4 | No Project is made or moved deeper than the Organization's depth, which is at most the installation's ceiling (16 by default, never above 64). Lowering the depth keeps the Projects already deeper and refuses anything deeper still. | `Create` and `place` read `maxDepth`; `SetSettings` refuses a depth above the ceiling; the column's check. | `TestDepthIsBoundedByTheOrganizationsSetting` |
| PROJ-5 | A rename or a move carries every Project below, and their resources, in one transaction; the Project's ancestors, path and depth and those of its subtree stay consistent. A Project is never moved below itself. | `place` reads the subtree from one range of the path index and rewrites it with `MoveDescendants`, each row by its primary key; `ErrCycle`. | `TestAMoveCarriesEverythingBelowAndKeepsTheOldPath`, `TestAProjectCannotBeMovedBelowItself` |
| PROJ-6 | An old path resolves to the Project that had it, and a path below it to the Project now at the same place below, until another Project takes that path, which removes the old path and every old path below it in the same transaction. Past the Organization's limit of old paths the oldest go first. | `alias`, `take`, `Resolve`; `DropOldestAliases`. | `TestARenameKeepsTheOldPathUntilAnotherProjectTakesIt`, `TestTheOldestAliasesGoPastTheLimit` |
| PROJ-7 | A frozen Project is not renamed, moved, given a child or a resource, nor has a resource moved in or out or its visibility changed; it is read, and its resources are removed. Only the archived Project itself is restored. | `frozen`; `home` reads the ancestors with `LockAncestors` (`FOR SHARE`), so an archive waits for a placement in flight and a placement after it sees it. | `TestAnArchivedProjectIsFrozenWithEverythingBelow` |
| PROJ-8 | A Project is deleted only when it holds no resource and, unless the deletion is recursive, no child. A recursive deletion removes an empty subtree, deepest first, one ledger entry per Project, up to the subtree limit, or nothing. The default Project and a Project below an archived one are not deleted. | `Delete`; the foreign key of a resource to its Project. | `TestAProjectIsDeletedOnlyWhenItHoldsNothing` |
| PROJ-9 | Every change of a Project, of the settings, and of a resource's place or visibility is an entry in the Organization's ledger, written in the transaction of the change; a change whose entry cannot be written does not happen. | `record` through `Config.Recorder`; a module's changes go through its unit of work (`work.KernelOf`). | `TestAProjectIsMadeAtTheTopOrBelowAnother`, `TestAModuleKeepsItsResourcesInProjectsWithItsUnit` |
| PROJ-10 | A module places, moves, changes and removes only resources of the kinds it declares in its manifest, and reads only its own; another module's resource answers as one that does not exist. The kernel never names a module's kind. | `Manifest.Resources`; `owned`; the register is given only to modules that declare resources. | `TestAModulePlacesOnlyItsOwnKindsOfResource`, `TestAModuleKeepsItsResourcesInProjectsWithItsUnit`, `TestAModuleWithResourcesIsGivenTheRegister` |
| PROJ-11 | A resource is public only while the Organization allows public things. | `visible` reads `allow_public`; `ErrVisibility`. | `TestAModulePlacesOnlyItsOwnKindsOfResource` |
| PROJ-12 | Changes to the structure of one Organization's Projects are made one after the other, and each sees the tree the last one left. | `structure` locks the default Project's row (`FOR UPDATE`) before any creation, rename, move, archive, restore or deletion. | `TestAMoveCarriesEverythingBelowAndKeepsTheOldPath`, `TestAProjectCannotBeMovedBelowItself` |
| PROJ-13 | Every statement the part runs is served by an index that leads with the Organization, reads no table from beginning to end, and reads no more rows than its answer needs, with ten thousand Projects, nine thousand old paths and a million resources in one Organization. | The indexes of migration 0035; bounded counts read the primary key in order. | `TestEveryStatementOfProjectsReadsByIndexWithAMillionResources` |
| PROJ-14 | An Organization has at most its limit of Projects (10,000 by default). A move rewrites, and a recursive deletion removes, at most the subtree limit (1,000). | `limit`, `place`, `Delete`; `ErrLimit`. | `TestTheOrganizationsProjectsAreBounded`, `TestAMoveRewritesAtMostTheSubtreeLimit`, `TestAProjectIsDeletedOnlyWhenItHoldsNothing` |
| PROJ-15 | A change through the API is made only from the version the caller read: a stale `If-Match` is refused and nothing changes. | `CheckIfMatch` in the check given to `Update`, `Delete` and `SetSettings`, run on the locked row. | `TestTheProjectsOfAnOrganizationAreServedOverTheAPI`, `TestTheOrganizationsSettingsOfItsProjectsAreChangedFromTheVersionRead` |
| PROJ-16 | Each Project is a node of the Organization's software graph (`projects.project`: name, path, whether archived) and each resource's home an edge from it (`projects.holds`), written in the transaction of the change that made, renamed, moved, archived, deleted, placed, moved or removed it, below the Project too: the graph and the register never differ at a commit of this build; what an older build changed beside it is made right by the look at every Organization made after a change of build. A placement whose resource has no node is refused. | `graphwrite.go`, called from `Create`, `ensureDefault`, `place`, `setState`, `Delete`, `Place`, `moveResource`, `Remove` | `TestAProjectIsANodeOfTheGraphWrittenWithEachChange`, `TestAPlaceAndItsEdgeCommitTogether`, `TestAMoveEndsTheOldHoldsEdgeAndBeginsTheNew` |
| PROJ-17 | A module hears of every Project made, of every change of paths (a rename or a move, with the Projects below) and of every deletion, in the kernel's transaction, in the order of the modules' names, at most `HookBatch` Projects (500) a call; a hook that returns an error fails the change and leaves nothing. | `hooks.go`; `Manifest.ProjectHooks` | `TestTheHooksOfTheModulesHearOfTheProjectsInOrder`, `TestAHookThatRefusesFailsTheChangeAndLeavesNothing` |

## Components

| Component | Path | Responsibility |
|---|---|---|
| Service | `kernel/projects/projects.go`, `store.go` | The Projects: create, read, resolve, list, search, rename, move, archive, restore, delete. |
| Paths | `kernel/projects/paths.go` | Names, paths, the ranges of a subtree and of a prefix, the default Project's id. |
| Register | `kernel/projects/resources.go`, `unit.go` | The settings, and the resources of modules: place, move, visibility, remove, read; `Units` is the module's door. |
| Ledger entries | `kernel/projects/kinds.go` | The kinds of entry and the facts they carry. |
| API | `kernel/projects/api.go`, `contract.yaml` | The operations, bound as a kernel part. |
| Graph and hooks | `kernel/projects/graphwrite.go`, `hooks.go`, `jobs.go` | The writes into the software graph, the hooks the modules register, and the job that writes the Projects made before the graph. Once for each change of build, one server of the cell (a singleton, `projects.graph_resweep`) looks at every Organization, one short transaction at a time, resting as long as it worked and keeping where it is in `kernel.graph_sweeps`, so a takeover goes on from there: an Organization not filled yet is subscribed to the job, and one where something changed since it was filled (an older build served during a rollout or after a rollback) is looked at again, with the nodes of Projects deleted meanwhile ended. A change of build is another build than the recorded one, or the recorded one after none of its servers was there for three minutes (a rollback to a build that does not look, then forward); it starts after the settle delay. |
| Queries | `kernel/projects/queries` | The statements, generated into `internal/projectsdb`. |

```mermaid
%% alt: Dependencies of the Projects part. The API and modules call kernel/projects; a module only through its unit of work. The part runs its statements through kernel/tenancy and records entries through the ledger. kernel/module gives the register to modules that declare resources.
flowchart LR
  API["kernel/api (part operations)"] -->|"Service"| P["kernel/projects"]
  MOD["module"] -->|"Units, with its unit of work"| P
  KM["kernel/module"] -->|"Kit.Projects, only with declared kinds"| MOD
  P -->|"Organization transaction"| TEN["kernel/tenancy"]
  P -->|"entries, same transaction"| LED["entry ledger"]
```

*Figure: the API and modules reach Projects through the part; a module gets the register only when its manifest declares kinds of resource.*

## Mechanism

### The materialized path

Each Project row keeps its `path` as the bytes of its text, its `ancestors` (an array of ids, top first, ending with itself) and its `depth`. Three reads follow from that, each one index probe:

- The subtree of a Project is the range `[path + "/", path + "0")` of the `(org_id, path)` index: `0` is the byte after `/`, and paths are compared as bytes, so the range is the same whatever the database's collation.
- A search by prefix is the same kind of range.
- "Which Projects is this one inside?" is its own `ancestors`, already in the row: no walk, no join. The rights part checks a grant once per ancestor, a number bounded by the depth.

The other choice is a closure table: one row for each pair of a Project and an ancestor. It answers the same questions, with a row per pair to keep (at depth 8, eight rows per Project) and a move that deletes and inserts a row for each pair that crosses the moved edge, where the path rewrites one row per Project of the subtree. The measurement, with ten thousand Projects and a million resources in one Organization: reading the subtree of a Project of 100 children reads 101 index entries in 23 buffers; moving it reads them in one range and rewrites the 100 below it in one statement, by their ids; reading ancestors is a column of the row already read.

### Moves and old paths

A rename or a move locks the structure (PROJ-12), checks the new place (not below itself, not frozen, not past the depth or the subtree limit, the path free), rewrites the Project, then reads its subtree from the range of its old path and rewrites it in one statement, each row by its id with the new path made in Go and the ancestors above it swapped, and keeps the old path as an alias of the Project.

`Resolve` reads the path. When no Project has it, it reads the aliases of every prefix of the path, longest first, and continues below where the Project of the longest one is now. One hop is enough: an alias's path is never a prefix of a living Project's path, because a Project's ancestors all have paths and a Project that takes a path removes the aliases of that path and of every path below it (`take`). The loop is still bounded by the hard depth.

### Archive and the frozen subtree

Archiving writes the state of the one Project. Everything below is frozen by reading its ancestors: a change reads which of the ancestors are archived (`ArchivedIn`, one probe of the primary key per ancestor). A placement of a resource reads its Project's ancestors with `FOR SHARE`, and an archive takes the row `FOR UPDATE`: the archive waits for a placement that read the tree before it, and a placement that starts after it sees it (PROJ-7).

### Deletion

`Delete` locks the structure, refuses the default Project and a frozen-from-above one, collects the subtree when the deletion is recursive (deepest first, at most the subtree limit), refuses when any of them holds a resource, and deletes them one by one, each with its entry. A resource's foreign key to its Project also refuses, so a resource placed by a transaction the check did not see still stops the deletion.

### A module's resources

A module lists its kinds in `Manifest.Resources`. `module.Load` refuses a kind that breaks the grammar and a repeat, and `Set.Start` refuses to start a module with kinds when it is given no register; `module.Set.ResourceKinds` hands every module's kinds to `projects.New`. A started module reaches the register through `Kit.Projects()`, whose methods take the module's unit of work: the change runs in its transaction, and the unit refuses to commit without its entry. The register answers another module's resource as `ErrNotFound`. A resource is locked (`FOR UPDATE`) by every change of it, and a move names the Project the resource was read in, so two moves at once, or a move against a removal, run one after the other and leave the register and the graph's `projects.holds` edge in step; the one that finds the resource gone is refused. A listing leaves a private resource out entirely, and out of the count of a page, unless the caller holds `project.manage`; per-resource grants will refine this.

## Data model

```mermaid
%% alt: Entity relationship diagram of the Projects tables. Projects carry a parent, a path, ancestors and a depth; aliases and resources point at a Project; settings is one row per Organization. All carry org_id.
erDiagram
  projects { uuid org_id PK
    uuid id PK
    uuid parent_id
    text name
    bytea path
    uuid_array ancestors
    int2 depth
    bool is_default
    text state
    int8 version }
  project_aliases { uuid org_id PK
    uuid id PK
    bytea path
    uuid project_id
    timestamptz created_at }
  project_settings { uuid org_id PK
    uuid id PK
    int2 max_depth
    bool allow_public
    int8 version }
  resources { uuid org_id PK
    uuid id PK
    text kind_name
    uuid project_id
    text visibility }
  projects ||--o{ projects : "parent_id"
  projects ||--o{ project_aliases : "project_id, cascade"
  projects ||--o{ resources : "project_id, refuses deletion"
```

*Figure: every table leads with the Organization; a resource keeps its Project from being deleted, and an alias goes with its Project.*

| Index | Serves |
|---|---|
| `projects (org_id, id)` | Reading and locking a Project, its ancestors, counting to a bound. |
| `projects (org_id, path)`, unique | Resolving a path; the range of a subtree or of a prefix. |
| `projects (org_id, parent_id, path)` | Listing a folder in order; whether a Project has a child. |
| `projects (org_id) WHERE is_default`, unique | At most one default Project. |
| `project_aliases (org_id, path)`, unique | Resolving an old path; removing the old paths below a path. |
| `project_aliases (org_id, created_at, id)` | Dropping the oldest old paths. |
| `resources (org_id, project_id, kind_name, id)` | A page of one kind in a Project; whether a subtree holds anything. |

## Scale

`TestEveryStatementOfProjectsReadsByIndexWithAMillionResources` writes one Organization with 100 top Projects of 100 children, a million resources and nine thousand old paths, and a second Organization beside it, then plans every statement (PROJ-13) and measures the part's calls, each in its own transaction with one caller, on a test database on a busy developer machine: resolving a path about 1,000 to 1,650 a second, listing a page of 100 resources about 1,000 to 1,750, placing a resource with its ledger entry about 650 to 1,030.

## Failure modes

| Failure | What happens |
|---|---|
| Two changes of structure at once | The second waits for the first's lock on the default Project and then sees its result (PROJ-12). |
| A placement and an archive at once | The archive waits for the placement's shared lock, or the placement sees the archive (PROJ-7). |
| A deletion while a resource is placed | The check or the foreign key refuses the deletion (`ErrNotEmpty`). |
| The ledger cannot be written | The change rolls back (PROJ-9). |
| A move of a subtree larger than the limit | Refused with `ErrLimit`; nothing changes. |

## Trade-offs

- A move rewrites every Project of the subtree; the subtree limit bounds the work of one transaction. A closure table would rewrite more rows for the same move.
- Changes of structure in one Organization are serialized. They are rare beside reads and placements, which take no structure lock.
- An old path is kept until another Project takes it or the limit drops it: a link to a renamed folder keeps working, and an Organization's own new folder wins over an old link.
