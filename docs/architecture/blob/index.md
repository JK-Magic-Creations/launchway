---
title: "Blob storage"
level: architecture
status: exists
question: "How are the bytes of an Organization stored, sealed, kept apart and removed?"
---

# Blob storage

**Question.** How are the bytes of an Organization stored, sealed, kept apart and removed?

**Up:** [Blob storage](../../concepts/blob.md)  
**Down:** [Blob storage mechanisms](../../internals/blob/index.md) · [Growing objects](growing.md) · [Blob storage reference](../../reference/blob.md) · [Encryption at rest](../crypt/index.md)

## Problem and scope

A module stores bytes: a source tree, a package, an image layer, an artifact, a log, a cache. The bytes must be kept apart by Organization, sealed, kept for the time the owner decided, gone when the Organization is deleted, and found again after a crash. The scope is `kernel/blob` and its stores: `store/filesystem`, `store/s3` (any service that speaks the S3 protocol), `store/remote` (a store behind a customer's agent, which carries no bytes through the platform) and `store/s3/fakes3`, the in-process S3 service of the tests. The keys come from the key service of [Encryption at rest](../crypt/index.md); every change is an entry in the [entry ledger](../ledger/index.md) of the Organization. The caller is a module, through `Service`.

Terms used exactly. An **object** is committed bytes with a row. A **session** is an upload in progress. A **reference** says which record of the Organization holds an object. A **hold** keeps an object, or with a platform hold the whole Organization. A **kind** is a declared class of content with a policy. A **participant** is a part the tenancy cell asks before and while it deletes an Organization. A **content scope** is the id of the repository whose content a lookup by digest may find.

Out of scope: what a module stores and who may read it inside an Organization (the module's), the registry formats built on top of objects, and the encryption of the disks of a store (the operator's).

## Invariants

Each invariant is a property a test can fail. The tests are in `kernel/blob`, `kernel/blob/store/...` and `kernel/crypt`.

| Id | Property | Enforced by | Test |
|---|---|---|---|
| BLOB-1 | One Organization cannot read, list, link, hold, delete, upload to or commit anything of another. | Every statement names `org_id`; every table is registered with `kernel.wall`. | `TestOneOrganizationCannotReachAnythingOfAnother`, `TestTheWallSuitePassesTheBlobTables` |
| BLOB-2 | A key in a store is `<organization id>/<kind>/<last two hex digits of the id>/<id>`, with `-<id of the making>` after it for an object made from a growing one, made here: one prefix for each Organization, and no part of a key comes from a caller. | `storeKey`, `attemptKey`, `store.ValidateKey`. | `TestTheStoreKeyIsMadeOfTheOrganizationTheKindAndAnIdAndNothingTheCallerSays` |
| BLOB-3 | The digest of a part is recorded once, and bytes that do not match it are never stored. | `ClaimPart` and the checked reader. | `TestBytesThatAreNotWhatWasDeclaredCommitNothing`, `TestAPartsDigestIsRecordedOnceAndAReissueWithAnotherDigestIsRefused` |
| BLOB-4 | An object, its first reference, the quota settlement and its ledger entry commit in one transaction, or none does. | `CommitTx`. | `TestACallerTransactionThatFailsAfterCommitTxRollsTheCommitBack` |
| BLOB-5 | Customer content is sealed; there is no option, field or seal mode that stores it unsealed. Every kind the platform keeps by default is customer content. | `newKinds` refuses an unsealed customer-content kind; `DefaultKinds`; no key service is `ErrNoKeys`. | `TestNoSettingTurnsSealingOffAndCustomerContentIsRefusedUnsealed`, `TestEveryDefaultKindIsCustomerContentAndSealed`, `TestNothingIsStoredForAKindThatMustBeEncryptedWhenThereIsNoKeyService` |
| BLOB-6 | A sealed object opens only as it was sealed: a moved chunk, a cut stream, a changed header or another key does not open. Each object has a key of its own and a commitment to it, both from `kernel/crypt`. | The sealed format of [the mechanisms](../../internals/blob/index.md#the-sealed-format); CRYPT-23. | `TestSealedBytesOpenOnlyAsTheyWereSealed`, `TestAnObjectOpensOnlyWithTheKeyThatSealedIt`, `TestEveryObjectHasAKeyAndACommitmentOfItsOwn` |
| BLOB-7 | The quota never over-commits, and a reservation never waits for a lock another request holds. | `ReserveOneSlice` and `ReserveQuota` use `SKIP LOCKED`. | `TestSessionsAtTheSameTimeCannotPassTheLimit`, `TestAReservationInFlightLeavesTheOtherSlicesToOtherRequests` |
| BLOB-8 | Syncs of the limit that run at the same time credit a change of the limit once, so the room given never passes the limit. | `syncLimits` writes the totals row first, at REPEATABLE READ: two syncs conflict and the second runs again from the state the first left. | `TestFoldsRunningTogetherAfterALimitChangeCreditItOnce` |
| BLOB-9 | A store the policy forbids, or one dedicated to another Organization, is never written; for an append to a growing object, see [how it holds there](growing.md#invariants). | `placement.allows`, `StoreSpec.usableBy`. | `TestAForbiddenStoreIsNeverWritten`, `TestAStoreDedicatedToOneOrganizationIsUsableByNoOther` |
| BLOB-10 | Every change of state is an entry in the ledger of the Organization, written in the transaction of the change; a change whose entry cannot be written does not happen. An append to a growing object changes no state and is not an entry ([growing objects](growing.md#invariants)). | `Config.Recorder`; `record` wraps a failure as `ErrNoAudit`. | `TestEveryChangeOfStateIsRecorded`, `TestEveryEntryIsInTheLedgerOfTheOrganizationThatMadeTheChange`, `TestAFailedEntryRefusesTheChange` |
| BLOB-11 | Content is found by digest only when verified, only in the Organization and the content scope given: the same bytes in two scopes or two Organizations are two objects that neither lookup finds from the other. The part asks who may read a scope itself: one the actor may not read answers exactly as one with nothing in it, and an upload into a scope the actor may not write is refused. | `FindByContent` reads a blind index over the scope and the digest; `Config.ContentScopes` is asked by `FindByContent` and `CreateSession`, and with none every content scope is refused. | `TestContentIsFoundOnlyInItsOwnScopeAndOrganizationAndOnlyOnceVerified`, `TestTheSameBytesAreTwoObjectsAndTwoKeys`, `TestAContentScopeTheActorMayNotReadAnswersAsNothingFound` |
| BLOB-12 | A digest is of the plaintext. An object whose content is not the digest its uploader declared is quarantined: unreadable, not deleted by a job, kept. The digest itself is stored sealed. | `verifyOne` reads the object whole and compares with `sameDigest`; `QuarantineObject`. | `TestAnAssertedDigestIsVerifiedByTheJobAndAWrongOneQuarantinesTheObject`, `TestTheDigestOfPlaintextIsVerifiedForOnePartAndAssertedOtherwise` |
| BLOB-13 | While a platform hold stands, the Organization can read and cannot write, and the sweep removes nothing. | `gate`, `Suspended`. | `TestAPlatformHoldSuspendsTheOrganizationAndOnlyThePlatformCanLiftIt` |
| BLOB-14 | A deletion with an active hold of any kind is refused. A hold placed while a deletion begins either commits first and refuses it, or is refused as gone. | The participant's `Refuse`, asked under the Organization's lock. | `TestAnActiveHoldOfAnyKindRefusesTheDeletionOfTheOrganizationAndSurvives`, `TestAHoldPlacedWhileTheDeletionBeginsEitherCommitsFirstAndRefusesItOrIsRefusedGone` |
| BLOB-15 | When an Organization is deleted its keys are destroyed first, no row goes before its bytes, and nothing is left under its prefix, also what no row names, temporary files a crash left, and what a store write that began before the deletion lands later; the erasure needs no key. | The participant's `Erase` works by rows and by listing the prefix, and says it is done only after a pass over every store made at least the erasure fence (`Service.ErasureFence`) after the erasure began finds nothing; the key participant is first (CRYPT-14). | `TestTheSweepWaitsForTheBlobPartAndDeletesNoRowUntilTheBytesAreGone`, `TestTheKeysAreDestroyedBeforeAnyByteIsRemovedAndTheSweepWaitsForThem`, `TestTheErasureRemovesWhatNoRowNamesUnderThePrefixOfTheOrganizationAndNothingElse`, `TestAStoreWriteInFlightWhenTheDeletionBeginsIsErasedAfterTheFence`, `TestATemporaryFileACrashLeftUnderThePrefixIsErased` |
| BLOB-16 | An upload open when a deletion begins cannot commit, and no new one starts. | The door refuses an Organization that is being deleted (`tenancy.ErrGone`). | `TestAnOrganizationBeingDeletedIsNotServedAndItsBytesGoBeforeAnyRow`, `TestAHoldPlacedWhileTheDeletionBeginsEitherCommitsFirstAndRefusesItOrIsRefusedGone` |
| BLOB-17 | An object ends with its lifetime, is taken back inside its undo window, and has no bytes left within the window and one day. | `expireDue`, `Restore`, `NextTombstones`; the sweep runs at least every 12 hours; a store that keeps what is deleted is refused (BLOB-18). | `TestAnObjectEndsWithItsLifetimeAndNothingElseDoes`, `TestADeletedObjectCanBeTakenBackInItsUndoWindowAndItsBytesAreGoneWithinTheWindowAndADay`, `TestTheDefaultPolicyOfEveryKindIsTheOwnersAndAPlacementOverridesIt` |
| BLOB-18 | A store that fails its self-check at start, a create-only conditional write included, is not written. An S3 bucket that keeps versions (on, or suspended), and so one that locks objects, fails it: a delete there leaves the bytes. A store that cannot answer whether it keeps versions (it answers "not implemented", or any error) fails it too. A store whose clock is further from ours than a tenth of the URL lifetime, at most `MaxStoreSkew` (6 minutes), fails it. | `CheckStores`, `usableStore`; the S3 store's `Check` reads the bucket's versioning. | `TestAStoreThatOverwritesOnASecondWriteFailsItsCheckAndGetsNoNewWrites`, `TestAStoreThatWasNeverCheckedIsNotUsed`, `TestTheCheckRefusesABucketThatKeepsVersions` |
| BLOB-21 | The part does not start in a cell that does not list its participant of deletion, nor, when it seals, the key service's. | `Config.Cell` (`tenancy.Participants`), asked by `New`. | `TestThePartDoesNotStartInACellThatDoesNotListItsParticipant`, `TestACellSaysWhichParticipantsItLists` |
| BLOB-19 | Bytes at an S3-compatible store that no row names, and uploads no session names, are found by listing and removed once old enough. | `reconcile`, `abortOrphanUploads`. | `TestTheReconcilerFindsOrphanObjectsAndUploadsAtTheS3Store`, `TestTheReconcilerRemovesBytesNoRowNamesAndOnlyWhenTheyAreOldEnough` |
| BLOB-20 | A part sent straight to an S3-compatible store by a signed URL carries its SHA-256 checksum, the upload is created with that algorithm, and the completion names the checksum of every part. | `store/s3`; the fake refuses what the protocol refuses. | `TestTheFakeRefusesWhatTheServiceRefusesAboutChecksums`, `TestTheStoreKeepsTheRulesOfARealService` |
| BLOB-31 | A key in a store is written by one upload only. Whatever cleans up after an upload that was given up, however late it runs and whatever the clock says, deletes no byte of an object, and a making that stalled commits nothing but its own upload. | A key of its own for each making (`attemptKey`); `CommitSession`, `SetUploadHandle` and every statement that claims, records, closes or removes a session or its parts name the key; `recheck` and the reconciliation compare keys, not ids. | `TestADelayedCleanupOfAnEarlierMakingDoesNotDeleteTheObject`, `TestAStalledMakingCannotCommitTheSessionOfALaterOne`, `TestTheReconciliationKeepsTheMadeObjectAndRemovesWhatAGivenUpMakingLeft`, `TestAStalledMakingRecordsNoPartInTheSessionOfALaterOne`, `TestALateCloserLeavesTheSessionOfALaterMaking`, `TestASessionWithAnOlderServersUploadEnds` |

Every statement is also held by an index: `TestStatementsOverTablesThatGrowAreServedByIndexes` seeds 3,000 rows of each growing table for two Organizations and fails on a sequential scan.

## Components

| Component | Path | Responsibility |
|---|---|---|
| Service | `kernel/blob` | Sessions, commit, read, references, holds, placements, quota, the jobs. |
| Kinds | `kernel/blob/kinds.go` | The declared kinds and their policy. |
| Sealing | `kernel/blob/seal.go`, `sealkeys.go`, `clientseal.go` | The sealed format; the key of each object comes from `kernel/crypt`. |
| Digests | `kernel/blob/digest.go` | The sealed digest of each object and its blind index. |
| Ledger entries | `kernel/blob/audit.go` | The kinds of entry and the facts they carry. |
| Stores | `kernel/blob/store/...` | The `Store` interface and its adapters; the in-process S3 service. |
| Participant | `kernel/blob/participant.go`, `erase.go` | The deletion seam with tenancy. |
| Queries | `kernel/blob/queries` | The statements, generated into `internal/blobdb`. |

```mermaid
%% alt: Dependencies of blob storage. Modules call kernel/blob. Blob storage runs its statements through kernel/tenancy, records entries through the ledger, enqueues jobs through kernel/jobs, writes to stores and asks kernel/crypt for the key of each object. The tenancy cell lists the key service first and blob storage after it as participants.
flowchart LR
  MOD["module"] -->|"calls"| BLOB["kernel/blob"]
  BLOB -->|"InOrg"| TEN["kernel/tenancy"]
  BLOB -->|"entries, same transaction"| LED["entry ledger"]
  BLOB -->|"enqueue"| JOBS["kernel/jobs"]
  BLOB -->|"sealed bytes"| STORE["store adapters"]
  BLOB -->|"ObjectKey"| CRYPT["kernel/crypt"]
  TEN -->|"Erase, first"| CRYPT
  TEN -->|"Refuse, Erase"| BLOB
```

*Figure: blob storage takes the key of each object from the key service, which the cell erases first; the cell then asks blob storage to erase the bytes.*

## Mechanism

### Upload and commit

```mermaid
%% alt: Sequence of an upload. The caller creates a session, which reserves quota and starts a multipart upload at the store. Parts are sent, each checked and recorded once. Commit completes the upload at the store, checks sizes and digests, and writes the object, reference, quota and ledger entry in one transaction.
sequenceDiagram
  participant C as Caller
  participant B as Blob
  participant DB as Database
  participant S as Store
  C->>B: "CreateSession"
  B->>DB: "reserve quota, insert session, entry (one transaction)"
  B->>S: "CreateUpload, with the SHA-256 algorithm"
  C->>B: "UploadPart n (digest declared first)"
  B->>DB: "ClaimPart, entry"
  B->>S: "UploadPart, with its checksum"
  C->>B: "Commit"
  B->>S: "CompleteUpload with the checksum of each part"
  B->>DB: "object, reference, settle quota, entry (one transaction)"
```

*Figure: a session reserves first, writes parts whose digests are recorded before their bytes, and commits the object and its rows together.*

1. `CreateSession` checks the kind and the placement, derives the key of the object in a read-only transaction and keeps the version of the key, reserves quota and records the session in one transaction, then starts the upload at the store. A failure closes the session and gives the reservation back.
2. `UploadPart` records the part digest once (`ClaimPart`), seals a hosted part a chunk at a time, and sends it to the store with its checksum. A client that seals its own parts sends them by a signed URL that binds their size and checksum.
3. `Finalize` completes the upload at the store, naming the checksum of each part, and checks the stored size.
4. `CommitTx` writes the object row, the reference, the settlement and the ledger entry in the caller's transaction. A plaintext digest the uploader declared is stored sealed; when the content was not seen whole as it arrived, the object is queued for the verifier (`blob.verify`).

### Lifecycle of an object

```mermaid
%% alt: State diagram of an object. Live becomes tombstoned when its last reference goes or its lifetime ends. A tombstoned object returns to live by Restore inside its undo window, or becomes removing and then gone. A live object with a wrong declared digest is quarantined.
stateDiagram-v2
  [*] --> live: "CommitTx"
  live --> tombstoned: "last reference gone, or lifetime over (no hold)"
  tombstoned --> live: "Restore, inside the undo window"
  tombstoned --> removing: "undo window over: ClaimRemoval"
  removing --> [*]: "store delete, then rows and quota"
  live --> live: "verifyOne: quarantined_at set, cleared by blob.release"
```

*Figure: an object becomes a tombstone by collection or by expiry, and its bytes are removed only after its undo window.*

The sweep (`blob.sweep`, each Organization, at most 12 hours apart) does what the event jobs would have done: it ends sessions, removes due tombstones (one that cannot be ended or removed does not stop the others; the job then fails with its error, and its retry is the next sweep), expires objects, writes the last use of caches, verifies digests, collects and folds. The last use of a cache is noted in memory when it is read and written by the sweep in one statement, so a read writes no row.

| Kind | Lifetime | Undo window |
|---|---|---|
| `artifact`, `log` | 90 days from creation | 7 days for an artifact, 1 hour for a log |
| `cache` | 7 days from its last use | 1 hour |
| `source`, `package`, `image-layer` | until deleted | 7 days |

An Organization sets its own numbers for one kind in its placement. The bytes of a deleted object are gone within its undo window and one day (BLOB-17).

### Deleting an Organization

The tenancy cell is made with participants in order of erasure: the key service's participant first (the cell refuses another order, CRYPT-14), then `DeletionParticipant`. The part is given the cell (`Config.Cell`) and does not start unless the cell lists both (BLOB-21).

1. `BeginDeletion` asks `Refuse` while it holds the Organization's lock: any active hold, customer or platform, refuses it (`tenancy.Refused(ErrOrganizationHeld)`, which is both `tenancy.ErrDeletionRefused` and `ErrOrganizationHeld`). Any other error is a failure to answer, not a refusal.
2. The ordinary door refuses the Organization (`tenancy.ErrGone`): no hold, no new session, no commit of an open one.
3. Every call of the sweep calls `Erase` of each participant, in order, before it deletes a row. The key service destroys every key of the Organization, so the content the platform sealed is unreadable at once; content a client sealed stays readable only to that client's own key, and the next step removes its bytes.
4. Blob `Erase` notes when the erasure began and its deadline (30 days), ends sessions at their stores, deletes object bytes and their rows, and then removes what the stores hold under the Organization's prefix that no row names, a bounded batch a call. It runs again, and at the same time on another server, without harm. It finds what to erase from its rows and by listing, never by opening sealed data, so it works after the keys are gone.
5. A store write that began before the deletion (a part sent by a signed URL, a part this part moves, the completion of an upload) runs outside any transaction and can land after a listing found the prefix empty. So `Erase` says it is done only when a pass over every store, made at least the erasure fence after the erasure began, finds nothing: no such write can land later. The fence is the longest such write can take: the longer of a part sent by a signed URL issued just before (the URL's longest lifetime, `MaxGrantTTL`, one hour, and the time a part is given to move, `PartTimeout`, 10 minutes) and the completion of the largest object (`StoreTimeout` and `CompletePerGiB` for each GiB of `MaxObjectSize`: 8 hours 33 minutes), and a margin for the clocks: `MaxStoreSkew`, the 6 minutes a store's clock may be off and still pass its self-check, since a signed URL is judged by the store's clock, and one minute for a server's clock, by which a URL's expiry is set. With the defaults it is 8 hours 40 minutes, so the bytes of a deleted Organization are gone within that of the start of the erasure when the stores answer, well inside the 30-day deadline, which must exceed it (`New` refuses otherwise). The fence is judged by one clock, the database's: `MarkErasing` writes the start of the erasure with the database's `now()`, and `ErasureDue` compares `now()` with that start plus the fence in the same statement, so servers whose clocks disagree still agree on when the fence has passed. The filesystem store also removes the temporary files a crash left under the prefix, and checks, just before it moves a joined object into place, that the call was not given up and the upload was not aborted.
6. Past the deadline, each call that finds bytes left logs a warning. A failing store stops the sweep with an error, and the next call tries again.

## Data model

```mermaid
%% alt: Entity relationship diagram of the blob tables. Objects, sessions, parts, refs, holds, candidates, placements and the quota tables all carry org_id.
erDiagram
  blob_placements { uuid org_id PK
    uuid id PK
    text kind_name
    text store
    int lifetime_days
    bigint undo_ms }
  blob_objects { uuid org_id PK
    uuid id PK
    text kind_name
    text state
    text store_key
    int key_version
    text content_check
    bytea content_digest_sealed
    bytea content_digest_bidx
    uuid content_scope
    timestamptz expires_at
    timestamptz remove_at
    timestamptz quarantined_at }
  blob_sessions { uuid org_id PK
    uuid id PK
    text state
    int key_version
    bytea content_digest_sealed }
  blob_parts { uuid org_id PK
    uuid session_id PK
    int part_number PK
    bytea digest }
  blob_refs { uuid org_id PK
    uuid id PK
    uuid object_id
    text holder_name }
  blob_holds { uuid org_id PK
    uuid id PK
    uuid object_id
    text holder_kind
    text holder_name }
  blob_candidates { uuid org_id PK
    uuid object_id PK }
  blob_quota_slices { uuid org_id PK
    int slice PK }
  blob_quota_totals { uuid org_id PK
    timestamptz erasing_at
    timestamptz erase_due_at }
  blob_quota_changes { uuid org_id PK
    uuid id PK }
  blob_objects ||--o{ blob_refs : "object_id, no foreign key"
  blob_objects ||--o{ blob_holds : "object_id, no foreign key"
  blob_sessions ||--o{ blob_parts : "session_id, no foreign key"
```

*Figure: ten walled tables; relations are held by statements, not foreign keys, so the deletion sweep never waits on a row another table needs.*

All ten tables start every key with `org_id` and are registered with `kernel.wall`; none is global. Migration `0018_blob.sql` declares the class of every table and column: `blob_objects` and `blob_sessions` are customer content, because they carry the digest of the content (sealed, with a blind index for the lookup of BLOB-11); the others are operational. No file name, content type or free text a customer wrote is stored. Check constraints hold the states of an object, the digest states (`none`, `asserted`, `verified`, `mismatch`, with a sealed digest exactly when the state is not `none`), the shape of a blind index, and the holder kinds (`customer`, `platform`).

## Failure modes

| Situation | What happens | Error value | Test |
|---|---|---|---|
| The store is down at a write | The request fails; no row says an object exists that does not. | `store.ErrTemporary` | `TestATemporaryStoreFailureAtCompleteLeavesTheSessionOpenForARetry` |
| A crash between the store write and the row | Bytes no row names; the reconciliation removes them once old enough. | none | `TestTheReconcilerRemovesBytesNoRowNamesAndOnlyWhenTheyAreOldEnough` |
| A crash between creating an upload and recording its token | An upload no session names; the reconciliation aborts it once old enough. | none | `TestTheReconcilerFindsOrphanObjectsAndUploadsAtTheS3Store` |
| A store failure while deleting an Organization's bytes | The sweep stops with an error, deletes no row, and tries again. | error of the store | `TestAStoreThatFailsStopsTheSweepBeforeAnyRowGoesAndItIsRetried` |
| The key service fails while deleting | The sweep stops before any byte is touched. | error of the key participant | `TestTheKeysAreDestroyedBeforeAnyByteIsRemovedAndTheSweepWaitsForThem` |
| A deletion begins while a hold is being placed | The deletion waits for the request, then sees the hold and is refused; or the hold is refused as gone. | `ErrOrganizationHeld`, `tenancy.ErrGone` | `TestAHoldPlacedWhileTheDeletionBeginsEitherCommitsFirstAndRefusesItOrIsRefusedGone` |
| The ledger entry cannot be written | The change is rolled back. | `ErrNoAudit` | `TestAFailedEntryRefusesTheChange` |
| Stored bytes were changed | The read fails; the content is not returned. | `ErrIntegrity` | `TestBytesChangedAtTheStoreAreCaughtOnEveryKindOfRead` |
| The content is not the digest declared | The object is quarantined and an entry is recorded. | `ErrQuarantined` on read | `TestAnAssertedDigestIsVerifiedByTheJobAndAWrongOneQuarantinesTheObject` |
| The store fails a read: refused, timed out or cut off | Nothing is set apart; the job is tried again. | `store.ErrTemporary` | `TestAFailedReadAtTheStoreDoesNotQuarantineAnObjectUnderVerification` |
| The store says it does not hold the bytes | Lost, and quarantined, only if the store shows other bytes of the Organization; otherwise tried again, since a disk that is not mounted answers the same. | `ErrQuarantined` on read | `TestAPartTheStoreLostQuarantinesTheGrowingObject` |
| A quarantined object reads right again | `blob.release` puts it back and records `blob.object.released`; content that is not what was declared stays. | none | `TestAQuarantinedObjectIsPutBackOnlyWhenItIsWhatWasDeclared` |
| A store fails its self-check at start | It is not used for new writes. | `ErrStoreNotUsable` | `TestAStoreThatListsWrongOrCannotReadBackFailsItsCheck` |
| The keys were destroyed | Nothing sealed under them opens, and nothing new is sealed. | `crypt.ErrDestroyed` | `TestAnOrganizationWhoseKeysAreDestroyedCannotSealOrOpenAgain` |

## Limits

| Limit | Value | Source |
|---|---|---|
| Sweep interval | 1 minute to 12 hours | `SweepInterval`, `MaxSweepInterval` in `config.go` |
| Erasure deadline | 30 days | `DefaultErasureDeadline` |
| Erasure fence | 8 hours 40 minutes with the defaults, derived from the settings; judged by the database's clock | `Service.ErasureFence` |
| Page of a listing | 500 | `MaxPage` |
| Object | 1 TiB | `DefaultMaxObjectSize` |
| Hosted part | 16 MiB | `DefaultMaxHostedPartSize` |
| Sealed bytes in flight | 256 MiB | `DefaultMaxBufferedBytes` |

The [reference](../../reference/blob.md) lists every default.

## Trade-offs

| Decision | Alternatives rejected | Why | Cost accepted |
|---|---|---|---|
| Blob is a deletion participant of the tenancy cell, after the key service. | A call the program makes before it deletes. | The sweep cannot delete a row until the part says its bytes are gone, and a program that forgot to list the part does not start (BLOB-21). | The cell is made with the part in its list, and the part with the cell. |
| The erasure waits out a fence before it is done. | Done at the first empty listing. | A write that began before the deletion can land after a listing; only time bounds it. | The rows of a deleted Organization stay for the fence (8 hours 34 minutes by default) after its erasure begins. |
| No deduplication across Organizations; lookup by content only inside one content scope. | One store of shared content. | A shared byte lets one Organization learn what another stores. | The same bytes are stored once for each Organization and scope. |
| The digest is sealed, with a blind index over the scope and the digest. | The digest in clear. | A digest of known content says what an Organization stores to anyone who reads the database. | A lookup reads the candidates of the blind index and opens each. |
| A quota in slices that an insert-only log folds. | One counter row. | A counter row makes every upload wait for the others. | A request can be told `ErrBusy` while room exists. |
| A key for each object derived by `kernel/crypt` from the key of the Organization. | One key for all objects; a format of this part's own. | Destroying the Organization's key destroys every object, no two objects share a key, and there is one construction to review. | A read-only transaction for each open of an object whose key is not in memory. |
| An undo window for each kind. | Immediate removal. | A deleted source can be taken back for a week. | Bytes stay until the window ends. |
| An overdue erasure is a log warning. | A ledger entry. | The Organization's ledger is erased with it. | The warning lives in the logs of the cell. |

## Verification

The gates that hold this page true are `arch` (the home of each construct, the migration check of `0018_blob.sql`), `generated` (the queries and the data inventory), and `test`. Integration tests run against PostgreSQL and the filesystem store, with the S3 service of `fakes3` in process; the fake refuses what the protocol refuses about checksums and conditional writes. `TestTheStoreKeepsTheRulesOfARealService` runs the same suite against a real S3-compatible service when `LAUNCHWAY_TEST_S3` names one, and fails, rather than skip, when `LAUNCHWAY_TEST_S3_REQUIRED` is 1 and none is named.

## Known limits

- **Open: age is judged by two clocks.** A segment of a growing object is written to its store before its row, and the reconciliation tells such bytes from an orphan only by their age (`ReconcileMinAge`, two hours), measured between the server's clock and the store's. A server ahead of a filesystem store by more than that can remove a segment between its write and its row; the append is then accepted and the data is lost while success is reported. Judging age by the store's own clock would close it. S3 refuses requests from a clock that far out.
- **Open: an object that stays committed is not reported.** A growing object whose making keeps failing stays `committed`; its parts are read all the same, but nothing raises an alert after hours without it being composed.
- **Open: a session that cannot be ended holds back an erasure.** While one remains, the objects of an Organization being erased are not reached, so their bytes stay until it ends. Going on to the objects when only failed sessions are left would close it.
- **Open: a store that hangs outlasts the sweep.** A hundred sessions that each wait 30 seconds for the store are more than the sweep's ten minutes.
- While servers of two releases run, a making that one begins and the other continues can fail until its session expires; the session then ends, the upload is aborted under both keys, and the next making succeeds. After a rollback, the second looks queued for keys of the newer form fail on the older release. No data is lost in either.
- Objects written in parts while they are read, and invariants BLOB-22 to BLOB-30, are on [Growing objects](growing.md).
- **Not built:** a scrub that reads stored bytes on a schedule; a lock enforced by the store (planned as opt-in, governance mode only); store credentials scoped to one Organization; the registry formats on top of objects; moving a placement (`RequestMove` says `ErrNotImplemented`).
- The real-service test runs in the daily gate `real-store` when the run names a service in `LAUNCHWAY_TEST_S3`; until one is configured, that gate says it did not run and fails, unless the run sets `LAUNCHWAY_TEST_S3_REQUIRED=0`.
- The fence counts on a part sent by a signed URL arriving within `PartTimeout` of the URL's expiry. A client whose request to the store runs longer than that can still land bytes after the fence; they are sealed with the client's own key (only content a client seals is sent by URL), and no later pass sees them.
- A bucket that keeps versions is refused, not served: deleting every version of an object is not built. A store that answers "not implemented" when asked whether it keeps versions is refused as well, since a delete there cannot be shown to remove the bytes.
- The erasure of an Organization whose bytes are at a store behind an agent removes them by its rows only: such a store cannot be listed, so bytes no row names stay there, sealed under destroyed keys.
- The digest of a client-sealed object stays `asserted`: the control plane cannot see inside it.
- A platform hold needs a `PlatformDoor` the program supplies.
- A download URL issued before a deletion begins works until it expires (five minutes by default, one hour at most) or the erasure removes the object, whichever comes first. Such a URL exists only for content its client sealed: bytes the platform sealed are never given by URL.
- The erasure of the bytes of a deleted Organization is held to 30 days by a warning, not by a store setting: a store that stays down holds bytes past it, sealed under destroyed keys.
