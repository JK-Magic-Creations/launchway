---
title: "Ledger API"
level: reference
status: in-development
branch: records
question: "Which identifiers do the ledger packages export?"
---

# Ledger API

**Question.** Which identifiers do the ledger packages export?

**Up:** [Entry ledger](../architecture/ledger/index.md)

Three packages export the ledger: `kernel/records` (the recorder), `kernel/records/entry` (the types) and `kernel/records/canon` (the canonical form). In the tables, `records.` is `kernel/records`, `entry.` is `kernel/records/entry` and `canon.` is `kernel/records/canon`.

## kernel/records

| Identifier | Kind | Notes |
|---|---|---|
| `Recorder` | type | `Record(ctx, tx, scope, entry.Entry)`, `EndCall(ctx, tx, scope, changed)` |
| `New(ctx, reg, catalog, opts...)` | function | Checks the months ahead through `catalog` at the clock's time before it hands out a Recorder: `ErrHorizon` with fewer than three months left, and no Recorder. `ErrNoRegistry` when `reg` is nil, `ErrNoCatalog` when `catalog` is nil, `ErrNoClock` when no `entry.WithClock` is given |
| `Catalog` | type | `func(ctx, fn func(ctx, tenancy.Tx) error) error`: a transaction to read the catalog in; the wiring passes `admin.Housekeep` bound to the cell |
| `Recorder.Horizon()`, `Recorder.CheckHorizon(ctx)` | methods | The months ahead at the last check, and a new check that replaces it. The records part has no log or metrics: the wiring reports `Horizon().Warn` after `New` and calls `CheckHorizon` once a day while the server runs |
| `Query`, `List`, `Read`, `Page`, `Position` | types, functions | `Target`, `Actor`, `Kind`, `Request` (at most one, `ErrBadQuery` otherwise), `From`, `Until` (required, at most `MaxMonths` months, `ErrBadWindow` otherwise), `After` (a `Position`: `At`, the recording time, and `ID`), `Limit`. `Read` walks the months newest first, one statement each, and returns the rows and `Next`, the `After` of the next page (nil on the last) |
| `Months(from, until, after)`, `Month`, `MaxMonths` | function, type, constant | The months of a window, newest first, each cut to the window, the first starting below the position given: `From`, `Until`, `Cursor`; 14 |
| `Get(ctx, tx, scope, id, from, until)` | function | One entry by its id in the window, one statement probing the key of each month of it; `ErrNoEntry` when there is none there |
| `OpenPrivate(ctx, tx, scope, opener, row)`, `Opener`, `Private` | function, types | Opens the sealed private fields of an entry and checks them against `Row.PrivateCommit`; `ErrNoPrivate`, `ErrPrivateErased`, `ErrPrivateUnreadable`, `ErrPrivateAltered` |
| `SearchableMonths`, `SearchableFrom(now)`, `Window(now, from, until)`, `SearchWindow(now)` | constant, functions | 13 months; `ErrArchived` for a start before them, `ErrBadWindow` for an empty window; an end more than a day after `now` is cut to that; `SearchWindow` is the whole of the months that can be searched |
| `Searches`, `SearchesOf(...)`, `AllSearches()`, `Searches.Has(index)`, `Searches.Missing()`, `Searches.MissingRequired()`, `CheckSearches(ctx, tx)` | type, functions | Which indexes of the trails are built and valid, from the catalog (`MissingRequired` names those of `RequiredIndexes` that are not); `CheckSearches` refuses with `ErrNoIndex` when one that every read walks is not. The index names are `TimeIndex`, `ActorIndex`, `TargetIndex`, `KindIndex`, `RequestIndex`, `InstallationTimeIndex`, `InstallationOperatorIndex`, `InstallationOrganizationIndex`, `InstallationKindIndex` |
| `Recorder.WatchSearches(ctx)`, `SearchWatch.Searches()`, `SearchWatch.Run(ctx, pacer, seen)`, `SearchCheckEvery` | functions, constant | Reads the indexes when the server starts (`ErrNoIndex` when a required one is not valid), then again every `SearchCheckEvery` (30 s); the trail module asks `Searches` before each read |
| `DeclaredKind(reg, text)` | function | The kind a reader names, when a part declared it |
| `DefaultPageSize`, `MaxPageSize`, `SaltBytes` | constants | 50, 200, 16 |
| `CheckHorizon(ctx, tx, now)`, `Horizon` | function, type | How far ahead the months of the tables that only grow run: `End`, `Table`, `Warn` |
| `WarnMonths`, `ReadyMonths` | constants | 6, 3 |
| `ErrBadQuery`, `ErrNoEntry`, `ErrNoRegistry`, `ErrNoClock` | errors | |
| `ErrNoPartition`, `ErrNotRecorded`, `ErrHorizon` | errors | No partition takes the entry's month (the server's fault); the database refused the insert for another reason; fewer than three months ahead |

## kernel/records/entry

| Identifier | Kind | Notes |
|---|---|---|
| `Entry`, `Ref`, `Row` | types | An entry has a kind, a target, an outcome and facts; `Private`, `Subject` and `Change` are refused |
| `Actor`, `Call`, `WithActor`, `ActorFrom`, `WithCall`, `CallFrom` | types, functions | The actor and the call of the context; rule `actor-context` keeps `WithActor` and `WithCall` to the part that authenticated the caller |
| `Kind`, `Outcome`, `ActorKind` | types | `Succeeded`, `Denied`, `Failed`; `ActorPerson`, `ActorService`, `ActorStation`, `ActorAgent`, `ActorSystem`, `ActorOperator`, `ActorVendor` |
| `Actors`, `Vias` | functions | The closed vocabularies |
| `Recorder`, `CellEntry`, `CellRecorder` | interface, aliases | The interface of `records.Recorder` and `MemoryRecorder` |
| `Registry`, `NewRegistry`, `Spec`, `Field`, `FieldType` | types | `Declare`, `Freeze`, `Frozen`, `Lookup`, `Kinds`; `FieldString`, `FieldInt`, `FieldBool`, `FieldUUID`, `FieldTime` |
| `CallKind`, `MaxKindLength` | constants | `api.call`, 80 |
| `Maker`, `Option`, `Settings`, `WithRegistry`, `WithClock`, `WithIDs`, `Resolve` | types, functions | Builds rows; shared by both recorders |
| `Memory`, `MemoryRecorder` | function, type | `Record`, `EndCall`, `Entries`, `Pending`, `Settle`, `FailWith`, `InOrg`, `Registry` |
| `InTransaction`, `TargetOfCall`, `TimeLayout`, `SumMagic`, `MaxTextBytes` | functions, constants | |
| Errors | values | `ErrUndeclared`, `ErrNotAllowedField`, `ErrNotInTx`, `ErrWrongOrganization`, `ErrNoActor`, `ErrNoCall`, `ErrBadEntry`, `ErrTooLarge`, `ErrPrivateNotAvailable`, `ErrControlledNotAvailable`, `ErrFrozen`, `ErrBadDeclaration`, `ErrDuplicateKind` |

## kernel/records/canon

| Identifier | Kind | Notes |
|---|---|---|
| `Marshal(v)`, `FromJSON(text)` | functions | RFC 8785 form of a Go value, and of JSON text |
| `Frame(magic, fields...)` | function | Length-prefixed framing for the sum |
| `MaxSafeInteger` | constant | 2^53 |
| `ErrNumber`, `ErrString`, `ErrType`, `ErrTooLong`, `ErrDuplicateKey` | errors | `FromJSON` also refuses a lone surrogate or invalid UTF-8 (`ErrString`) and an integer beyond 2^53 (`ErrNumber`) |

## kernel/records/trail

| Identifier | Kind | Notes |
|---|---|---|
| `Module`, `New(Config)`, `Config` | type, function | The API module of the reads; `Config` holds the `Registry`, the `Opener` (the key service), the `Installation` (the cell) and the `InstallationKinds`. `ErrConfig` when a part is missing; the zero `Module` carries its contract and registers nothing |
| `Entry`, `EntryPage`, `Private`, `Kinds`, `InstallationEntry`, `InstallationPage` | types | The answers; see [Audit trail operations](audit-trail.md) |
| `EntryTarget` | constant | `records.entry`, the target of a recorded read of one entry |

## Trail of the cell

`tenancy.CellEntry`, `tenancy.CellRecorder` and `tenancy.TrailEntry` are in the [tenancy API](tenancy-api.md); `Cell.Trail` reads them oldest first and is not recorded. `Cell.ReadTrail` and `Cell.TrailEntryByID` (the interface `tenancy.InstallationTrail`) read them newest first for an operator, and each read that answers is an entry `trail.read`; `tenancy.TrailKinds` and `operate.TrailKinds` are the catalog. `admin.Housekeep` runs bookkeeping that leaves no entry, and `admin.ErrTrailHasNoMonth` is an entry no partition takes.
