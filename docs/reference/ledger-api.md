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
| `Catalog` | type | `func(ctx, fn func(ctx, tenancy.Tx) error) error`: a transaction to read the catalogue in; the wiring passes `admin.Housekeep` bound to the cell |
| `Recorder.Horizon()`, `Recorder.CheckHorizon(ctx)` | methods | The months ahead at the last check, and a new check that replaces it. The records part has no log or metrics: the wiring reports `Horizon().Warn` after `New` and calls `CheckHorizon` once a day while the server runs |
| `Query`, `List` | type, function | `Target`, `Actor`, `Kind` (at most one), `From`, `Until`, `Before`, `Limit` |
| `DefaultPageSize`, `MaxPageSize` | constants | 50, 200 |
| `CheckHorizon(ctx, tx, now)`, `Horizon` | function, type | How far ahead the months of the tables that only grow run: `End`, `Table`, `Warn` |
| `WarnMonths`, `ReadyMonths` | constants | 6, 3 |
| `ErrBadQuery`, `ErrNoRegistry`, `ErrNoClock` | errors | |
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

## Trail of the cell

`tenancy.CellEntry`, `tenancy.CellRecorder` and `tenancy.TrailEntry` are in the [tenancy API](tenancy-api.md); `Cell.Trail` reads them. `admin.Housekeep` runs bookkeeping that leaves no entry, and `admin.ErrTrailHasNoMonth` is an entry no partition takes.
