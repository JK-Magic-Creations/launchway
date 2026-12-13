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
**Down:** [Entries: internals](../../internals/ledger/entries.md) · [Ledger API](../../reference/ledger-api.md) · [Audit trail operations](../../reference/audit-trail.md)

**Also up:** [Audit trail](../../concepts/audit-trail.md)

## Problem and scope

A part that changes an Organization's data must leave an entry in the same transaction, and no code must be able to alter the entry afterwards. The scope is `kernel/records` (the recorder and the reader), `kernel/records/trail` (the API module that serves the reads), `kernel/records/entry` (the types, the registry of kinds and the memory recorder), `kernel/records/canon` (canonical JSON and framing), the tables `kernel.record_entries`, `kernel.record_private` and `kernel.cell_entries`, and the setup that makes them insert only. Callers are the door and any part that records. Sealing, a declarations check, the writing of private fields, anchors, export, retention, items, links and change control are not built; they are listed in [Known limits](#known-limits).

## Invariants

| Id | Property | Enforced by | Test |
|---|---|---|---|
| REC-1 | A change that rolls back leaves no entry, and an entry that cannot be written stops the change. | `Record` takes the caller's transaction and opens none. | `TestAFailedRecordRollsTheCallersChangeBack`, `TestARolledBackChangeLeavesNoEntry` |
| REC-2 | The actor and the call of an entry are those of the context. | `Entry` has no field for either; `Maker.Row` reads them from the context. | `TestACallerCannotNameTheActorTheCallTheTimeOrTheOrganization` |
| REC-3 | An entry is written only in a transaction bound to the scope's Organization. | The insert itself: the wall's policy refuses a row of another Organization, and the refusal is `entry.ErrWrongOrganization`. | `TestRecordOutsideATransactionOrForAnotherOrganizationIsRefused`, `TestTheOrganizationIsCheckedByTheInsertItself` |
| REC-4 | No login can update or truncate an entry, on any partition, and none but the erase login can delete one: only from the ledger of the Organizations, never from the cell's trail, and only the rows of an Organization that is being deleted. | The ledger script of the kernel's setup, filled in from the pinned list `data.AppendOnly`, after every kernel migration; the trigger `kernel.ledger_erasable`. | `TestTheTablesThatOnlyGrowRefuseUpdateDeleteAndTruncateToEveryLoginOnEveryPartition`, `TestAPartitionMadeLaterIsHeldTheSameWay`, `TestTheApplicationCannotDeleteTheLedgerOfAnOrganization`, `TestTheEraseLoginCannotEraseTheLedgerOfAnOrganizationThatIsNotBeingDeleted` |
| REC-5 | One Organization cannot read or change another's entries. | `kernel.record_entries` and `kernel.record_private` and each partition are registered with `kernel.wall`. | `TestTheWallSuitePassesTheLedger`, `TestTheTablesThatOnlyGrowRefuseUpdateDeleteAndTruncateToEveryLoginOnEveryPartition` |
| REC-6 | The sum is the form of [the internals page](../../internals/ledger/entries.md#the-sum), and the facts survive the database's round trip byte for byte. | `Row.ComputeSum`, `canon.FromJSON`. | `TestTheSumOfAnEntryMatchesTheGoldenVectors`, `TestFactsReadBackFromJSONBCanonicalizeToTheBytesThatWereHashed` |
| REC-7 | The writer's clock sets `happened_at` and the database sets `txn_at`, which files the entry into its month. | `Maker.Clock`; the column default `now()`. | `TestAnEntryIsWrittenWithTheActorTheCallAndTheClockOfTheWriter` |
| REC-8 | The four reads use an index that starts with `org_id` and read one month's partition for a window of a month. | `listEntries*` filters on `org_id` and `txn_at`. | `TestTheFourReadsUseAnIndexLedByTheOrganizationAndPrunePartitions` |
| REC-9 | The memory recorder answers and keeps what the real one does for the same script. | Both use `entry.Maker`. | `TestTheMemoryRecorderBehavesLikeTheRealOneForTheSameScript` |
| REC-10 | An undeclared kind or fact, a private field and a controlled kind are refused with distinct errors. | `Registry.Lookup`, `Maker.spec`. | `TestWhatIsRefusedLeavesNothingBehind`, `TestWhatTheKindDoesNotDeclareIsRefused` |
| REC-11 | Only the database sets `txn_at`: the application login cannot name it in an insert. | Column-level insert grant in the ledger script. | `TestTheApplicationCannotSupplyTheTimeOfTheWritingTransaction` |
| REC-12 | Writing an entry takes one statement and no lock of its own. | `Record` runs one insert; a frozen registry is read without its lock. | `BenchmarkRecord`, `TestAFrozenRegistryIsReadWithoutItsLock` |
| REC-13 | Only the part that authenticated the caller puts the actor and the call in the context; a job's handler runs as the system, by way of its job. | Rule `actor-context`; the jobs server stamps the context before a handler runs. | `TestAJobsEntryIsTheSystemsByWayOfTheJob`, `TestTheRecordOfALongJobIsTheSystemsByWayOfTheJob` |
| REC-14 | A kind is a constant, never text made at run time, outside the records part. | Rule `records-kinds`. | `TestDataBansRefuseViolationsAndPassCompliantCode` |
| REC-15 | A row whose month has no partition is the server's fault: it never reads as a refused value. | `records.ErrNoPartition`, `admin.ErrTrailHasNoMonth`, `tenancy.IsNoPartition`. | `TestAMonthWithNoPartitionIsTheServersFaultNotBadInput`, `TestATrailWithNoMonthIsTheServersFaultNotBadInput` |
| REC-16 | The server is not ready with fewer than three months of partitions ahead, and warns with fewer than six. | `records.New` runs `CheckHorizon` and returns no Recorder under three months. | `TestNewChecksTheMonthsAheadBeforeItHandsOutARecorder`, `TestTheServerIsNotReadyWhenTheMonthsAheadRunShort`, `TestATableWithNoMonthIsNotReady` |
| REC-17 | Canonical JSON refuses what it would otherwise change: a repeated key, a lone surrogate, invalid UTF-8 and an integer beyond 2^53. | `canon.FromJSON`. | `TestFromJSONRefusesWhatItWouldOtherwiseChange` |
| REC-18 | A deleted Organization holds no row, its ledger included. | The sweep deletes the ledger last, on the erase login. | `TestADeletedOrganizationHoldsNoRow` |
| REC-19 | A read of the trail returns only the entries of the route's Organization: no list, id, cursor or filter reaches another's. | Two layers: every statement names the Organization it is given in the condition of every index it scans, and runs in the transaction the door binds to the Organization, under the wall's policy; a cursor is bound to its operation, Organization and filter. | `TestNoRouteLeadsIntoAnotherOrganizationsTrail`, `TestAnEntryIsReadByItsIdOnlyInItsOrganizationAndItsWindow`, `TestTheWallSuitePassesTheLedger`, `TestEveryReadOfTheLedgerNamesTheOrganizationInEveryIndexItScans` |
| REC-20 | Each operation declares its permission (`audit.read`, `audit.export`, `cell.read`) and the `Authorizer` is asked with it; a caller without it in an Organization gets the answer of an Organization that does not exist. | `x-launchway-permission`, `AuthzRequest.Permission`; the door's denial. | `TestEachOperationNeedsThePermissionItDeclares`, `TestAnOrganizationOneMayNotReadAndOneThatDoesNotExistAnswerTheSame`, `TestARecordedReadIsInTheLedgerBeforeItIsAnswered` |
| REC-21 | Only an operator reads the installation's trail, whatever the `Authorizer` grants. | `Cell.ReadTrail` and `Cell.TrailEntryByID` refuse any other caller (`ErrNotOperator`); the handlers check the principal first, so the tenancy part is never asked for anyone else. | `TestOnlyAnOperatorReadsTheInstallationsTrailAndARefusalLeavesNothing`, `TestTheModuleRefusesAPersonBeforeItAsksTheInstallationsTrail`, `TestASignedInOperatorReadsTheInstallationsTrailAndTheReadIsInIt`, `TestEachOperationNeedsThePermissionItDeclares` |
| REC-22 | Every read of a trail that answers is recorded in the read's own transaction, before the answer: in the Organization's ledger, the first 20 reads of a caller and operation in a minute are entries `api.read` that say what was searched (the filter, the window and the page size, in ids and declared values), and the rest of the minute one entry `api.read_count`; every opening of private fields is its own entry, never counted. In the installation's trail every read is an entry `trail.read`. A read that cannot be recorded is not answered; a refused attempt is a denial (`api.denied`, by the rule of denials). The catalogs of kinds are not recorded. | `x-launchway-recorded-read` (`windowed` or `each`) and `door.Read`, which opens the transaction read-write through the kernel's own door; the windows of denials, shared; `Cell.ReadTrail` runs as global work. | `TestARecordedReadIsInTheLedgerBeforeItIsAnswered`, `TestARecordedReadThatCannotBeRecordedIsNotAnswered`, `TestTheEntryOfARecordedReadIsWrittenInTheReadsOwnTransaction`, `TestTheFirstReadsOfAMinuteAreRecordedWithWhatWasSearchedAndTheRestCounted`, `TestEveryOpeningOfPrivateFieldsIsItsOwnEntryWhateverTheMinute`, `TestAForbiddenAttemptOnTheTrailIsADenialInTheOrganizationsLedger`, `TestARecordedReadKeepsOnlyIdsAndDeclaredValuesOfWhatWasSearched`, `TestEveryReadOfTheTrailIsRecordedAndTheCatalogueIsNot`, `TestAnOperatorPagesTheInstallationsTrailNewestFirstAndEachPageIsInIt`, `TestTheInstallationsTrailIsFilteredAndEveryReadThatAnsweredIsInIt` |
| REC-23 | A list is newest first by the time the ledger recorded each entry (`txn_at`), then by id, paged by keyset on that pair: pages neither repeat nor skip an entry recorded before the first page, across a month, among many entries of one transaction and while entries are written; a cursor that was changed, belongs elsewhere or is older than 24 hours is refused. | `(txn_at, id) < cursor` and `ORDER BY txn_at DESC, id DESC`, never an offset; the signed cursor of the API part holds the pair. | `TestPagesStayWholeAcrossAMonthWhileEntriesAreWritten`, `TestEntriesOfOneTransactionArePagedByTheirIds`, `TestAnEntryIsFoundByWhenItWasRecordedWhateverItsWriterSaid`, `TestAnOrganizationReadsItsTrailNewestFirstInPagesOfTheMonthsThatCanBeSearched`, `TestACursorThatWasChangedOrHasExpiredIsRefused` |
| REC-24 | Thirteen months can be searched; a window that starts earlier is refused as archived, never answered as empty. An entry is read by its id in those months, and one older than them is not found. | `records.Window`, `records.SearchWindow`; the problem `trail_archived`. | `TestThirteenMonthsCanBeSearchedAndAnOlderStartIsRefusedNotEmptied`, `TestTheFiltersAndTheWindowOfASearch` |
| REC-25 | Each statement of a read reads only the partitions of its window: a search one month's partition per statement, a read by id the key of each month of the window, never an archived month. | Every statement bounds `txn_at`; the search gives each statement the bounds of one month (`records.Months`). | `TestEveryStatementOfAReadReadsOnlyWhatItReturnsFromOneMonth`, `TestAReadByIDProbesTheKeyOfEachMonth`, `TestEveryStatementOfAReadOfTheInstallationsTrailReadsOnlyWhatItReturns` |
| REC-26 | The work of a request is bounded whatever the filter, its value, the window and the statistics: a search runs at most one statement for each month of its window (at most 14), newest first, and stops when the page is full; each statement reads at most the rows the page still needs and one more, by the index that holds its filter and its order. A second filter is refused. | One index per filter, led by the Organization (the ledger), each `(…, filter, txn_at, id)`; the read's transaction turns off scans of whole tables, bitmaps, sorts and compiling (`data.HoldToIndexes`), so the walk of the statement's index is the only way left; a filter is written `= ANY` of one value and the order names its column, so no other index gives the order; a read by id is ordered by the key; the server does not start without every index the reads walk (`records.CheckSearches`, `ErrNoIndex`). | `TestEveryStatementOfAReadReadsOnlyWhatItReturnsFromOneMonth`, `TestAReadOfAnEmptyMonthOrANarrowWindowReadsNothingMore`, `TestAReadByIDProbesTheKeyOfEachMonth`, `TestEveryStatementOfAReadOfTheInstallationsTrailReadsOnlyWhatItReturns`, `TestAWindowIsWalkedMonthByMonthFromTheCursor` |
| REC-30 | A page is full unless the search has no more entries; the next page starts below its last entry. A search by kind or by request whose index the step after rollout has not built is refused, not read month by month whole. | `records.Read` reads month after month until it has the page and one more; `records.CheckSearches` reads the catalog at start-up and the trail module refuses those searches (`trail_search_not_ready`). | `TestAPageOfOneRequestReadsItsEntriesNewestFirstToTheEnd`, `TestAnOperatorPagesTheInstallationsTrailNewestFirstAndEachPageIsInIt`, `TestASearchWhoseIndexIsNotBuiltIsRefusedAndTheOthersServed` |
| REC-27 | Private fields are never in a list or an entry. They open only with `audit.export`, as a recorded read, only for their own entry (the seal is bound to its row) and only when they match the entry's commitment; erased, unreadable and altered fields are each refused with their own error. | `records.OpenPrivate`, `Row.PrivateCommit`. | `TestPrivateFieldsAreNeverListedAndOpenWithTheirOwnPermissionAsARecordedRead`, `TestEachWayPrivateFieldsCannotBeOpenedIsItsOwnAnswerAndNotARead`, `TestPrivateFieldsOpenOnlyForTheirEntryAndEachRefusalIsItsOwn`, `TestFieldsThatDoNotMatchTheCommitmentAreRefused` |
| REC-28 | A suspended Organization reads its trail, and the read is recorded; one being deleted is gone. | `door.Read` opens the read through the Organization's ordinary door, read-write so its entry rides in it; only when that door refuses the Organization as suspended, before the read ran, does it open the narrow mode that may write while suspended (`admin.Operate`). Both refuse one being deleted. | `TestASuspendedOrganizationReadsItsTrailAndOneBeingDeletedIsGone`, `TestAReadUsesTheNarrowModeOnlyForASuspendedOrganization`, `TestANameKeptForAnOrganizationThatDoesNotExistYetAnswersAsUnknown` |
| REC-31 | Each page of a list carries `settled_before`: the database's time at the start of the read less `data.SettleAfter` (the longest transaction, 60 s, and a margin of 5 s). Entries recorded before it are final in order and membership; at or after it, an entry of a transaction still open may appear among them. An export and a follower of the trail stop at it. | An entry's `txn_at` is the start of its transaction, and no transaction of the logins the server connects as lasts longer than `data.LongestTransaction` (stored on the logins by the setup, checked when a pool opens, and the cap of `MaxDuration`); `data.HoldToIndexes` reads the time in the statement that holds the planner. | `TestTheHoldBoundsEveryStatementThatFollows`, `TestAPoolOpensOnlyOnALoginHeldToTheLongestTransaction`, `TestAMaxDurationPastTheLongestTransactionIsRefused`, `TestAnOrganizationReadsItsTrailNewestFirstInPagesOfTheMonthsThatCanBeSearched`, `TestAnOperatorReadsTheInstallationsTrailAndTheReadIsInIt` |

## Components

| Component | Home | Responsibility |
|---|---|---|
| Recorder | `kernel/records` | `Record`, `EndCall`, `List`. `New` requires a clock (`ErrNoClock`): only the program's wiring chooses the real one. |
| Reader | `kernel/records` (`read.go`, `window.go`, `private.go`, `searches.go`) | `Read`, `Get`, `OpenPrivate`, `Window`, `SearchWindow`, `Months`, `CheckSearches`: one page, one entry, the private fields of one, the thirteen months that can be searched and the months of a window, and which searches have their index. |
| Trail module | `kernel/records/trail` | The API module of the seven reads; thin handlers over the reader and over `tenancy.InstallationTrail`. |
| Installation's trail reader | `kernel/tenancy/internal/core` (`trail.go`) | `Cell.ReadTrail`, `Cell.TrailEntryByID`: newest first, for an operator, each read recorded. |
| Entry types and registry | `kernel/records/entry` | `Entry`, `Actor`, `Call`, `Registry`, `Maker`, `MemoryRecorder`. Imports `kernel/tenancy` and `canon` only. |
| Canonical form | `kernel/records/canon` | RFC 8785 JSON, `Frame` for the sum. Standard library only. |
| Queries | `kernel/records/queries`, `kernel/records/internal/recordsdb` | One insert and five reads of one month of `kernel.record_entries` (the whole trail and one per filter), one entry, one side row of `kernel.record_private`, and two reads of the catalog: the end of the months and the valid indexes. |
| Horizon check | `kernel/records` (`horizon.go`) | `CheckHorizon`: how far ahead the months of the tables that only grow run. |
| Trail writer | `kernel/tenancy/internal/core` (`cellentry.go`) | `CellRecorder`, the default writer of `kernel.cell_entries`; `entry` re-exports the types. |
| Setup | `kernel/data/setup/ledger.sql`, `kernel/data/setup/appendonly.go` | The pinned list of the tables that only grow (`AppendOnly`) and the revokes that make them insert only. |

The dependency edges are: `kernel/records` imports `entry`, `canon`, `recordsdb` and `tenancy`; `entry` imports `tenancy` and `canon`; `tenancy` imports `canon`. The cell's writer lives in the tenancy core because `entry` imports `tenancy`, so `tenancy` cannot import `entry`.

## Mechanism

1. The part that authenticated the caller puts `entry.WithActor` and `entry.WithCall` on the context. For a job it is the jobs server: the actor is the system by way of a job, the operation is the job's kind and the request its id.
2. A handler calls `Recorder.Record(ctx, tx, scope, entry)` in its transaction.
3. `Record` refuses a nil transaction (`ErrNotInTx`) and a zero scope (`ErrWrongOrganization`). It does not read the binding: the wall's policy on the insert refuses a row of another Organization, and the refusal comes back as `ErrWrongOrganization`.
4. `Maker.Row` looks up the kind (`ErrUndeclared`), refuses private fields, a subject, a change or a controlled kind, checks each fact against the declared field (`ErrNotAllowedField`), builds the actor and call from the context, takes the time from the clock and the id from `uuid.NewV7`, and computes the sum.
5. `recordsdb.InsertEntry` inserts the row in one statement. The database sets `txn_at` and chooses the partition; when no partition takes the month, the error is `ErrNoPartition`.
6. `EndCall(changed)` does nothing when `changed` is false, and otherwise records one `api.call` entry whose target is the Organization.
7. Global work for no Organization calls `CellRecorder.RecordCell` in its transaction, in the name of the caller that `entry.WithActor` and `entry.WithCall` put in the context (an operator, or the system for a job and for work no one asked for); `Cell.Trail` reads the entries in id order. Repeated bookkeeping (heartbeats, turns, schedule firing, singleton holds, the catalog read) goes through `admin.Housekeep` and records nothing.
8. `records.New`, which every server calls to get its Recorder, checks the months ahead with its clock: fewer than three is `ErrHorizon` and no Recorder, so the server cannot start; fewer than six sets `Horizon.Warn` on the Recorder it returns. The records part has no log or metrics surface, and the kernel has no place for a cell-wide daily check yet, so the server's wiring (`cmd/server`, a placeholder today) must report the warning it reads from `Recorder.Horizon` and call `Recorder.CheckHorizon` once a day.
9. The sweep of an Organization that is being deleted deletes its rows from the ledger last, on the erase login (`Config.ErasePool`); the cell's trail keeps the entry that ends the deletion.
10. A read of the trail comes through the API: the door authenticates, asks the `Authorizer` with the operation's permission, opens a transaction bound to the Organization (`door.Read`: the ordinary door, read-write so the read's entry rides in it; for a suspended Organization alone, the narrow mode that may write while suspended), and the handler calls `records.Read`, `records.Get` or `records.OpenPrivate`. `records.Window` holds the search to the thirteen months that can be searched. When the handler answers, the entry `api.read` is written in the same transaction, or the read is counted in its caller's minute, and only after the commit is the answer sent.
11. A page cuts its window into months, newest first, from the cursor's position (`records.Months`), and reads them one statement each (`ListEntries`, or `ListEntriesOfKind`, `ListEntriesOfActor`, `ListEntriesOfTarget`, `ListEntriesOfRequest`), each for the rows the page still needs and one more, below the cursor in the cursor's month and from the month's end in the others. It stops when it has one more row than the page: the page is then full and the next page starts below its last row, which the cursor holds as `(txn_at, id)`; otherwise there is no next page. The installation's trail is read the same way (`Cell.ReadTrail`, given the months by the trail module).
12. Opening the private fields reads the side row in the entry's month, opens it with the Organization's key (the seal is bound to the entry's id), checks the SHA-256 of the salt and the fields against `private_commit`, and returns the canonical fields without the salt.
13. `Cell.ReadTrail` reads the installation's trail as global work in the operator's name, so the entry `trail.read` is written in the transaction of the read; it refuses any caller that is not an operator before it opens one.

## Data model

| Table | Scope | Key | Notes |
|---|---|---|---|
| `kernel.record_entries` | Walled by `org_id` | `(org_id, id, txn_at)` | Range partitioned by `txn_at`, 24 months from December 2026. Indexes on the parent, each copied to every partition: `(org_id, txn_at, id)`, `(org_id, actor_ref, txn_at, id)`, `(org_id, target_id, txn_at, id)` from the expanding step, and `(org_id, topic, txn_at, id)` and `(org_id, request, txn_at, id)` from the step after rollout, which also drops the three indexes of the earlier design. |
| `kernel.record_private` | Walled by `org_id` | `(org_id, id, txn_at)` | Partitioned the same way. Holds `subject_ref` and sealed `fields_sealed`: the salt (16 bytes) and the canonical JSON of the fields, sealed under the Organization's key and bound to the entry's id. `private_commit` of the entry is the SHA-256 of the same salt and fields. It has no writer yet; the reader opens it. |
| `kernel.cell_entries` | Global | `(id, txn_at)` | Partitioned the same way. No `org_id`; `subject_org_id` names the Organization an entry is about. Indexes `(txn_at, id)`, `(operator_ref, txn_at, id)`, `(subject_org_id, txn_at, id)` from the expanding step and `(topic, txn_at, id)` from the step after rollout. |

The columns, the CHECK constraints (closed vocabularies, lengths, 32-byte sums) and the partitions are in the migrations `0015_records.sql` and `0016_cell_entries.sql` and in [Schema](../../reference/schema.md).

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
| `txn_at` outside every partition | The database refuses the insert and the change rolls back | `records.ErrNoPartition`, `admin.ErrTrailHasNoMonth` | `TestAMonthWithNoPartitionIsTheServersFaultNotBadInput`, `TestATrailWithNoMonthIsTheServersFaultNotBadInput` |
| Fewer than three months of partitions ahead | The server is not ready | `records.ErrHorizon` | `TestTheServerIsNotReadyWhenTheMonthsAheadRunShort` |
| The database refuses the insert for another reason | The change rolls back | `records.ErrNotRecorded` | None: the recorder checks every value the table's constraints check |
| A sweep with ledger rows and no erase pool | The deletion is not finished | `admin.ErrNoErasePool` | `TestASweepWithNoEraseLoginLeavesTheDeletionUnfinished` |
| The recorder fails | The change rolls back | the recorder's error | `TestTheMemoryRecorderFailsOnRequestAndSettlesByHand` |
| A search that starts before the thirteen months | Refused, with the first moment that can be searched | `records.ErrArchived`, problem `trail_archived` | `TestTheFiltersAndTheWindowOfASearch` |
| An entry by its id older than the thirteen months | Not found | `records.ErrNoEntry`, problem `not_found` | `TestTheFiltersAndTheWindowOfASearch` |
| A search by kind or by request before the step after rollout has built its index | Refused until a start of the server finds the index valid; the other searches are served | problem `trail_search_not_ready` | `TestASearchWhoseIndexIsNotBuiltIsRefusedAndTheOthersServed` |
| Two filters, a kind nobody declared, an empty window | Refused | `records.ErrBadQuery`, `records.ErrBadWindow`, problem `invalid_request` | `TestTheFiltersAndTheWindowOfASearch` |
| Private fields asked of an entry with none, erased, under a destroyed or revoked key, or that do not match | Refused, each with its own answer | `records.ErrNoPrivate`, `ErrPrivateErased`, `ErrPrivateUnreadable` (and `crypt.ErrDestroyed` or `crypt.ErrKeyRevoked`), `ErrPrivateAltered` (an `internal_error`) | `TestPrivateFieldsOpenOnlyForTheirEntryAndEachRefusalIsItsOwn`, `TestEachWayPrivateFieldsCannotBeOpenedIsItsOwnAnswerAndNotARead` |
| The entry of a recorded read cannot be written | No answer | the recorder's error, `internal_error` (or `gone` when the Organization's deletion began) | `TestARecordedReadThatCannotBeRecordedIsNotAnswered` |
| A caller who is not an operator reads the installation's trail | Refused, nothing read or recorded | `tenancy.ErrNotOperator`, problem `forbidden` | `TestOnlyAnOperatorReadsTheInstallationsTrailAndARefusalLeavesNothing` |

## Limits

| Limit | Value | Source |
|---|---|---|
| Kind length | at most 80 characters | `entry.MaxKindLength`, `record_entries_topic_check` (the column is `topic`, because the migration check reads a column named `kind` as a closed list of values) |
| Facts | 2 KiB in canonical form; 4 KiB as the database stores them | `entry.MaxFactsBytes`, `record_entries_facts_check` |
| Operation and request | 1 to 200 characters | `entry.MaxTextBytes`, `record_entries_operation_check` |
| Integer fact | at most 2^53 in size | `canon.MaxSafeInteger` |
| Page of a read | 50 by default, 200 at most | `records.DefaultPageSize`, `records.MaxPageSize` |
| Statements of one search | At most 14, one per month of the window | `records.MaxMonths`, `tenancy.MaxTrailMonths` |
| Rows one statement reads | The rows the page still needs and one more | `kernel/records/plan_test.go` |
| Margin of a window's end past the server's time | One day | `records.skew` |
| Months that can be searched | 13: the server's month and the twelve before it | `records.SearchableMonths` |
| Partitions | 24 monthly partitions from December 2026 | `0015_records.sql`, `0016_cell_entries.sql` |
| Months ahead | warn under 6, not ready under 3; a test fails with under 12 from the day it runs | `records.WarnMonths`, `records.ReadyMonths`, `TestTheMigrationsMakeMonthsAtLeastAYearAhead` |

## Trade-offs

| Decision | Chosen | Not chosen | Reason | Cost accepted |
|---|---|---|---|---|
| Append only | A revoke of the rights to change, repeated after every kernel migration, from one pinned list | A trigger that refuses | A grant is checked before any statement runs, for the owner too, and a new partition gets it from the same step | A fourth login, the erase login, holds the right to delete from the ledger of the Organizations, for the sweep of a deleted one, held to that Organization by the wall and to an Organization being deleted by a trigger |
| Bookkeeping | Unrecorded (`admin.Housekeep`) | Recorded like other global work | A heartbeat every few seconds per server would fill the trail, which keeps every row, with entries nobody audits | The trail does not show when a server was alive |
| Two clocks | `happened_at` from the writer, `txn_at` from the database | One of them | The database's time cannot be forged and files the entry; the writer's time is testable with a fake clock | Two columns |
| Memory recorder | Shares `entry.Maker` with the real one | A separate fake | One set of refusals | `entry` carries the logic of the registry |
| Canonical JSON | Own RFC 8785 code | A library | No dependency in the part the sum depends on | The code is ours to test |
| Table drop | `kernel.audit_outbox` stays, retired and unused | Drop it in a migration | The migration check does not let a migration drop a table | An unused table until the check allows a drop in a contract file |
| Search by request | An index `(org_id, request, txn_at, id)`, built after rollout partition by partition | A bounded stretch of the key per page | A page is full unless the search ends, and its cost is the page | About 2.2 µs a write in a bulk insert, 20 percent of that insert; within the spread between runs through `Record` (see [Audit trail operations](../../reference/audit-trail.md#cost-of-the-indexes)); refused until built |
| Filters of the installation's trail | An index per filter, read the same way as the ledger's | A stretch of the key with every filter applied in it | The same bound as the ledger's, by the same tests | Three indexes on a small table |
| Recording a read | In the read's own transaction, opened read-write through the ordinary door (the narrow mode only for a suspended Organization); the first 20 a minute one by one, the rest one count; openings of private fields always one by one | A read-only read and the entry in a transaction of its own; every read its own entry | The read and its entry commit together; a caller who reads again and again cannot fill the ledger, as with denials; opening personal data is what someone answers for, each time | A recorded read writes, so it waits on a busy write path; the reads past 20 in a minute are a number, not a list |
| Order and window | By `txn_at`, the database's time of the writing transaction, then the id; one statement per month | By the id's time, or by the writer's clock | The database's time cannot be forged and files the entry in its month, so a month's statement reads one partition and the window means what the reader asks; nothing about an entry's month is worked out from its id | A long transaction can place an entry below a page already read; up to 14 statements a page |
| Holding the plan | One index per statement that holds all its predicates and its order, the transaction's scans of whole tables, bitmaps, sorts and compiling turned off, and each filter written so only its own index gives the order | The statement's shape alone; the planner's best plan | A plan made for any value prices a range of time at a small fixed share and chose to read a whole month and sort it; with the other ways off and one index that fits, the walk is the only plan left, which the plan tests check in every case | Two indexes more on every write; four settings of the planner, local to the read's transaction; a server does not start without an index the reads walk |
| Suspended Organization | Its trail can be read, and the read is recorded | Refused like a change | An Organization under suspension, and its operator, need its trail most | The record of a read is written to a suspended Organization's ledger |
| The boundary of thirteen months | Whole months, UTC, from the server's clock; a start before it is refused | Silently clip the window | A reader must not take an archived month for a month in which nothing happened | A search that starts too early must be sent again |

## Verification

The tests are Go tests; those with a database run against PostgreSQL in the test gate. The wall suite runs on `kernel.record_entries` with a hand-kept call table (`calltable_test.go`), and `TestTheCallTableNamesEveryQuery` fails when a query is missing from it. `kernel.record_private` has no writer, so the suite cannot seed it; the catalog test reads its row security and policy count on every partition instead. The golden vectors in `kernel/records/entry/testdata/sum_vectors.json` were computed by an independent implementation. The tests depend on the database's date lying in the 24 months of partitions. `TestTheMigrationsMakeMonthsAtLeastAYearAhead` reads the real date on purpose and fails a year before the last month ends.

## Known limits

- No seal: a removed row is not detected by the platform, and the ledger is not tamper-evident.
- No check that declared kinds match the code that records them.
- `kernel.record_private` has no writer, and a person's data cannot yet be kept apart from the entry. The reads and the opening are built and tested on rows the tests write as the owner.
- The months older than thirteen are not readable: the export of archived months is a later piece of work, and so is a search of text.
- A search of a trail takes one filter at a time.
- The record of a failed read (an entry not found, fields that cannot be opened) is not written; a refusal is, as a denial (`api.denied`).
- The count of reads past the first 20 in a minute is written when its caller's next minute begins or when the minute ends (once a minute) or the server stops; a server that crashes loses the count of the current minute. The windows are kept by each server, so each server records its own first 20.
- Reads of the installation's trail are each an entry `trail.read`, not windowed, and carry the call but not what was searched.
- An entry is recorded at its transaction's start: one whose transaction commits after a page below that time was read is not seen by that paging, by at most as long as the transaction ran; a new first page shows it.
- A server reads at start-up whether the indexes of the searches by kind and by request are built; one started before the step after rollout ends refuses those searches until it starts again.
- The server signs cursors with one key; changing the key ends every open cursor, and a reader starts again from the first page.
- The `sum` of an entry is shown and checked by nothing on the read path yet: it is not a proof until the ledger is sealed.
- The installation's trail is searched in the same thirteen months, by the server's clock, as the ledger.
- No anchors, export or retention.
- No job adds partitions yet: the months the migrations make end in December 2028, and `CheckHorizon` is the warning. The partition maintainer is a later piece of work; each partition it makes must be registered with the wall and must get the same revokes and column grants as the ledger script gives (the script runs after migrations only, so the maintainer must apply them itself).
- The cell's trail keeps its entries about a deleted Organization (ids, times and kinds), including the end of its deletion.
- No items, links or change control.
