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
| `New(reg, opts...)` | function | `ErrNoRegistry` when `reg` is nil, `ErrNoClock` when no `entry.WithClock` is given |
| `Query`, `List` | type, function | `Target`, `Actor`, `Kind` (at most one), `From`, `Until`, `Before`, `Limit` |
| `DefaultPageSize`, `MaxPageSize` | constants | 50, 200 |
| `ErrBadQuery`, `ErrNoRegistry`, `ErrNoClock` | errors | |

## kernel/records/entry

| Identifier | Kind | Notes |
|---|---|---|
| `Entry`, `Ref`, `Row` | types | An entry has a kind, a target, an outcome and facts; `Private`, `Subject` and `Change` are refused |
| `Actor`, `Call`, `WithActor`, `ActorFrom`, `WithCall`, `CallFrom` | types, functions | The actor and the call of the context |
| `Kind`, `Outcome`, `ActorKind` | types | `Succeeded`, `Denied`, `Failed`; `ActorPerson`, `ActorService`, `ActorAgent`, `ActorSystem` |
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
| `ErrNumber`, `ErrString`, `ErrType`, `ErrTooLong` | errors | |

## Trail of the cell

`tenancy.CellEntry`, `tenancy.CellRecorder` and `tenancy.TrailEntry` are in the [tenancy API](tenancy-api.md); `Cell.Trail` reads them.
