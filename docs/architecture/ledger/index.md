---
title: "Entry ledger"
level: architecture
status: in-development
branch: records
question: "How are entries declared, written and held append only?"
---

# Entry ledger

**Question.** How are entries declared, written and held append only?

**Up:** [Entry ledger](../../concepts/ledger.md)  
**Down:** [Entries: internals](../../internals/ledger/entries.md) · [Ledger API](../../reference/ledger-api.md)

## Problem and scope

A part that changes an Organization's data must leave an entry in the same transaction, and no code must be able to alter the entry afterwards. The scope is `kernel/records` (the recorder and the reader), `kernel/records/entry` (the types, the registry of kinds and the memory recorder), `kernel/records/canon` (canonical JSON and framing), the tables `kernel.record_entries`, `kernel.record_private` and `kernel.cell_entries`, and the setup that makes them insert only. Callers are the door and any part that records. Sealing, a declarations check, private fields, anchors, export, retention, items, links and change control are not built; they are listed in [Known limits](#known-limits).

## Invariants

| Id | Property | Enforced by | Test |
|---|---|---|---|
| REC-1 | A change that rolls back leaves no entry, and an entry that cannot be written stops the change. | `Record` takes the caller's transaction and opens none. | `TestAFailedRecordRollsTheCallersChangeBack`, `TestARolledBackChangeLeavesNoEntry` |
| REC-2 | The actor and the call of an entry are those of the context. | `Entry` has no field for either; `Maker.Row` reads them from the context. | `TestACallerCannotNameTheActorTheCallTheTimeOrTheOrganization` |
| REC-3 | An entry is written only in a transaction bound to the scope's Organization. | `InTransaction` calls `tenancy.BoundTo`. | `TestRecordOutsideATransactionOrForAnotherOrganizationIsRefused` |
| REC-4 | No login can update, delete or truncate an entry, on any partition. | The ledger script of the kernel's setup revokes the three rights from the application and the owner after every kernel migration. | `TestTheTablesThatOnlyGrowRefuseUpdateDeleteAndTruncateToEveryLoginOnEveryPartition`, `TestAPartitionMadeLaterIsHeldTheSameWay` |
| REC-5 | One Organization cannot read or change another's entries. | `kernel.record_entries` and `kernel.record_private` and each partition are registered with `kernel.wall`. | `TestTheWallSuitePassesTheLedger`, `TestTheTablesThatOnlyGrowRefuseUpdateDeleteAndTruncateToEveryLoginOnEveryPartition` |
| REC-6 | The sum is the form of [the internals page](../../internals/ledger/entries.md#the-sum), and the facts survive the database's round trip byte for byte. | `Row.ComputeSum`, `canon.FromJSON`. | `TestTheSumOfAnEntryMatchesTheGoldenVectors`, `TestFactsReadBackFromJSONBCanonicalizeToTheBytesThatWereHashed` |
| REC-7 | The writer's clock sets `happened_at` and the database sets `txn_at`, which files the entry into its month. | `Maker.Clock`; the column default `now()`. | `TestAnEntryIsWrittenWithTheActorTheCallAndTheClockOfTheWriter` |
| REC-8 | The four reads use an index that starts with `org_id` and read one month's partition for a window of a month. | `listEntries*` filters on `org_id` and `txn_at`. | `TestTheFourReadsUseAnIndexLedByTheOrganizationAndPrunePartitions` |
| REC-9 | The memory recorder answers and keeps what the real one does for the same script. | Both use `entry.Maker`. | `TestTheMemoryRecorderBehavesLikeTheRealOneForTheSameScript` |
| REC-10 | An undeclared kind or fact, a private field and a controlled kind are refused with distinct errors. | `Registry.Lookup`, `Maker.spec`. | `TestWhatIsRefusedLeavesNothingBehind`, `TestWhatTheKindDoesNotDeclareIsRefused` |

## Components

| Component | Home | Responsibility |
|---|---|---|
| Recorder | `kernel/records` | `Record`, `EndCall`, `List`. `New` requires a clock (`ErrNoClock`): only the program's wiring chooses the real one. |
| Entry types and registry | `kernel/records/entry` | `Entry`, `Actor`, `Call`, `Registry`, `Maker`, `MemoryRecorder`. Imports `kernel/tenancy` and `canon` only. |
| Canonical form | `kernel/records/canon` | RFC 8785 JSON, `Frame` for the sum. Standard library only. |
| Queries | `kernel/records/queries`, `kernel/records/internal/recordsdb` | One insert and four reads of `kernel.record_entries`. |
| Trail writer | `kernel/tenancy/internal/core` (`cellentry.go`) | `CellRecorder`, the default writer of `kernel.cell_entries`; `entry` re-exports the types. |
| Setup | `kernel/data/setup/ledger.sql` | The revokes that make the tables insert only. |

The dependency edges are: `kernel/records` imports `entry`, `canon`, `recordsdb` and `tenancy`; `entry` imports `tenancy` and `canon`; `tenancy` imports `canon`. The cell's writer lives in the tenancy core because `entry` imports `tenancy`, so `tenancy` cannot import `entry`.

## Mechanism

1. The door puts `entry.WithActor` and `entry.WithCall` on the context.
2. A handler calls `Recorder.Record(ctx, tx, scope, entry)` in its transaction.
3. `entry.InTransaction` refuses a nil transaction (`ErrNotInTx`) and a transaction not bound to the scope's Organization (`ErrWrongOrganization`).
4. `Maker.Row` looks up the kind (`ErrUndeclared`), refuses private fields, a subject, a change or a controlled kind, checks each fact against the declared field (`ErrNotAllowedField`), builds the actor and call from the context, takes the time from the clock and the id from `uuid.NewV7`, and computes the sum.
5. `recordsdb.InsertEntry` inserts the row. The database sets `txn_at` and chooses the partition.
6. `EndCall(changed)` does nothing when `changed` is false, and otherwise records one `api.call` entry whose target is the Organization.
7. Work for no Organization calls `CellRecorder.RecordCell` in its transaction; `Cell.Trail` reads the entries in id order.

## Data model

| Table | Scope | Key | Notes |
|---|---|---|---|
| `kernel.record_entries` | Walled by `org_id` | `(org_id, id, txn_at)` | Range partitioned by `txn_at`, 24 months from December 2026. Indexes `record_entries_target_id_idx (org_id, target_id, id)`, `record_entries_actor_ref_idx (org_id, actor_ref, id)`, `record_entries_topic_idx (org_id, topic, id)` on the parent. |
| `kernel.record_private` | Walled by `org_id` | `(org_id, id, txn_at)` | Partitioned the same way. Holds `subject_ref` and sealed `fields_sealed`. It has no writer. |
| `kernel.cell_entries` | Global | `(id, txn_at)` | Partitioned the same way. No `org_id`; `subject_org_id` names the Organization an entry is about. |

The columns, the CHECK constraints (closed vocabularies, lengths, 32-byte sums) and the partitions are in the migrations `0008_records.sql` and `0009_cell_entries.sql` and in [Schema](../../reference/schema.md).

## Failure modes

| Situation | What happens | Error value | Test |
|---|---|---|---|
| Kind not declared | Refused before any write | `entry.ErrUndeclared` | `TestWhatIsRefusedLeavesNothingBehind` |
| Fact not declared or of another type | Refused | `entry.ErrNotAllowedField` | `TestWhatIsRefusedLeavesNothingBehind` |
| No transaction | Refused | `entry.ErrNotInTx` | `TestRecordOutsideATransactionOrForAnotherOrganizationIsRefused` |
| Scope of another Organization, or a transaction bound to none | Refused | `entry.ErrWrongOrganization` | `TestRecordOutsideATransactionOrForAnotherOrganizationIsRefused` |
| No actor in the context | Refused | `entry.ErrNoActor` | `TestWhatIsRefusedLeavesNothingBehind` |
| `EndCall` with a change and no call | Refused | `entry.ErrNoCall` | `TestEndCallWritesOneCallEntryWhenTheCallChangedAndNothingWhenItDidNot` |
| Private field or subject | Refused | `entry.ErrPrivateNotAvailable` | `TestWhatIsRefusedLeavesNothingBehind` |
| Change, or a kind declared controlled | Refused | `entry.ErrControlledNotAvailable` | `TestWhatIsRefusedLeavesNothingBehind` |
| `txn_at` outside every partition | The database refuses the insert and the change rolls back | a database error | None: the migration covers 24 months and the job that adds more is not built |
| The recorder fails | The change rolls back | the recorder's error | `TestTheMemoryRecorderFailsOnRequestAndSettlesByHand` |

## Limits

| Limit | Value | Source |
|---|---|---|
| Kind length | at most 80 characters | `entry.MaxKindLength`, `record_entries_topic_check` (the column is `topic`, because the migration check reads a column named `kind` as a closed list of values) |
| Facts | 2 KiB in canonical form; 4 KiB as the database stores them | `entry.MaxFactsBytes`, `record_entries_facts_check` |
| Operation and request | 1 to 200 characters | `entry.MaxTextBytes`, `record_entries_operation_check` |
| Integer fact | at most 2^53 in size | `canon.MaxSafeInteger` |
| Page of a read | 50 by default, 200 at most | `records.DefaultPageSize`, `records.MaxPageSize` |
| Partitions | 24 monthly partitions from December 2026 | `0008_records.sql`, `0009_cell_entries.sql` |

## Trade-offs

| Decision | Chosen | Not chosen | Reason | Cost accepted |
|---|---|---|---|---|
| Append only | A revoke of three rights, repeated after every kernel migration | A trigger that refuses | A grant is checked before any statement runs, for the owner too, and a new partition gets it from the same step | The sweep of a deleted Organization cannot remove its entries; they stay until the owner's maintenance job exists |
| Two clocks | `happened_at` from the writer, `txn_at` from the database | One of them | The database's time cannot be forged and files the entry; the writer's time is testable with a fake clock | Two columns |
| Memory recorder | Shares `entry.Maker` with the real one | A separate fake | One set of refusals | `entry` carries the logic of the registry |
| Canonical JSON | Own RFC 8785 code | A library | No dependency in the part the sum depends on | The code is ours to test |
| Table drop | `kernel.audit_outbox` stays, retired and unused | Drop it in a migration | The migration check does not let a migration drop a table | An unused table until the check allows a drop in a contract file |

## Verification

The tests are Go tests; those with a database run against PostgreSQL in the test gate. The wall suite runs on `kernel.record_entries` with a hand-kept call table (`calltable_test.go`), and `TestTheCallTableNamesEveryQuery` fails when a query is missing from it. `kernel.record_private` has no writer, so the suite cannot seed it; the catalog test reads its row security and policy count on every partition instead. The golden vectors in `kernel/records/entry/testdata/sum_vectors.json` were computed by an independent implementation. The tests depend on the database's date lying in the 24 months of partitions.

## Known limits

- No seal: a removed row is not detected by the platform, and the ledger is not tamper-evident.
- No check that declared kinds match the code that records them.
- `kernel.record_private` has no writer, and a person's data cannot yet be kept apart from the entry.
- No anchors, export, retention or job that adds partitions.
- The sweep of a deleted Organization skips insert-only tables. Its entries in `kernel.record_entries` (and `kernel.record_private`) stay after the deletion: nobody reads them through the door, which refuses a deleted Organization, and nothing removes them until a retention job of the owner login exists. The entry of a deletion is therefore kept; `kernel.cell_entries` about the Organization stays too.
- No items, links or change control.
- The reads by actor and by kind may use the primary key and discard rows when the filter is rare in a month; the plan test requires an index that starts with `org_id` and one partition, not the best index.
