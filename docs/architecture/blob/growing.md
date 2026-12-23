---
title: "Growing objects"
level: architecture
status: in-development
branch: blob2
question: "How is an object stored that one writer adds to for hours while others read it, and then made an ordinary object?"
---

# Growing objects

**Question.** How is an object stored that one writer adds to for hours while others read it, and then made an ordinary object?

**Up:** [Blob storage](index.md)  
**Down:** [Growing objects: mechanisms](../../internals/blob/growing.md) · [Blob storage reference](../../reference/blob.md)

## Problem and scope

An ordinary object is uploaded with its size known before the first byte and is readable only once committed. The log of a pipeline step is not like that: one writer adds to it for minutes or hours, readers follow it from its start while it grows, and its size and digest are known only at the end. A **growing object** is that object. It is written in **segments**, each one append, each stored as a sealed object of its own at the store and a row that says where it starts. It is readable up to its **durable size** (the bytes of every segment whose row committed) while it grows. Its writer **commits** it once with its final size and digest. The part then **composes** it: the segments are streamed, in order, into an ordinary object with the same id, which every later read, reference, hold, lifetime and erasure treats as any other object.

The scope is `kernel/blob` (`grow.go`, `growcache.go`, `growread.go`, `growcompose.go`, `growwriter.go`) and the key family of `kernel/crypt`. The HTTP handler is not in this slice: the door that gives kernel parts their transaction is changing, and the handler follows it.

Terms used exactly. A **lease** lets one writer append; its **token** grows by one each time another writer takes it after it ran out. A **step** is the room an object takes from the quota at once. A **follower** is a reader waiting for more bytes.

## Invariants

These extend [the invariants of blob storage](index.md#invariants); BLOB-1 to BLOB-21 hold for growing objects as written there, with BLOB-9 and BLOB-10 as stated below.

| ID | Invariant | Enforced by | Test |
|---|---|---|---|
| BLOB-22 | An append is durable once, at its offset: a repeat of a part the object holds is answered with what the object holds and stores nothing more; other content at that place, or a part that does not start where the object ends, is refused with what the object holds. | The append statement inserts only where `plain_size` equals the offset; `whyNotAppended` compares the digest of a repeat with the one recorded. | `TestARepeatedPartIsAnsweredWithWhatWasReceivedAndKeptOnce`, `TestAPartThatDoesNotStartWhereTheObjectEndsIsRefusedWithWhatItHolds` |
| BLOB-23 | Only the holder of the lease appends or commits. A lease is taken only after it ran out, by one taker at a time, and the token it gives fences every later append and commit of the writer before, also one already under way. | `TakeLease` changes the row only where `lease_expires_at <= now`; the append and commit statements name the token. | `TestALateAppendOfTheOldWriterIsRefusedAfterATakeover`, `TestOfTwoWritersTakingTheLeaseAtOnceOneGetsIt` |
| BLOB-24 | A reader sees the content from its start up to the durable size while the object grows, and the same content from the moment it is committed through its composition and after: there is no moment when neither the segments nor the object can be read. | `OpenGrowing` reads the segments until the row says composed, then the object; the segments go only `ComposeGrace` after that. | `TestAGrowingObjectIsReadableFromItsStartWhileItGrows`, `TestTheMakingOfTheObjectResumesAfterACrashAtAnyPointAndAReaderAlwaysSeesTheObject`, `TestThePartsGoAfterTheGraceAndNotBefore` |
| BLOB-25 | A committed object does not change: no append is taken after the commit, a second commit of the same size by the same holder is answered as the first, and the object made of it holds exactly the committed bytes, verified against the digest computed while it was made; a digest the writer declared and the content does not match quarantines it (BLOB-12). | `CommitGrowing`, `committedAlready`, `composeDigest`. | `TestCommitMakesAnOrdinaryObjectOfTheContentAndGivesBackWhatItDoesNotUse`, `TestTheObjectOfAWriterWhoDeclaredAnotherDigestIsQuarantined` |
| BLOB-26 | The quota counts a growing object as it grows: it holds room in steps, an append past the limit is refused with `ErrQuotaExceeded`, and the room it does not use is given back when it is made or removed. No durable byte is outside the room taken. Bytes at the store that the quota does not count yet are at most one part (`MaxSegmentSize`, sealed) per growing object on each server: a server takes one append of an object at a time, and a second sent while one is under way is `ErrBusy`. | `reserveFor` at a step; `trimReservation`; `DeleteGrowing` releases an abandoned object's room; `growCache.begin` in `Append`. | `TestTheQuotaIsCountedAsTheObjectGrowsAndRefusedAtTheLimit`, `TestCommitMakesAnOrdinaryObjectOfTheContentAndGivesBackWhatItDoesNotUse`, `TestAnAbandonedObjectIsRemovedAfterItsIdleSettingAndItsRoomGivenBack`, `TestAServerTakesOnePartOfAnObjectAtATime` |
| BLOB-27 | Each segment is sealed under a key of its own, derived from a family of the object (CRYPT-25), with its place in the object in its associated data: a segment moved to another place, object or Organization does not open. | `newSegmentSealer`; `segmentAAD`. | `TestAPartOpensOnlyAtItsOwnPlace`, `TestEachMemberOfAKeyFamilyHasAKeyOfItsOwn` |
| BLOB-28 | Making the object from its segments holds one part of the object in memory, whatever the object's size, and can stop at any point and resume from what the store already holds. | `composeParts` takes one part's buffer from `MaxBufferedBytes`; parts with a recorded ETag are read, not sent. | `TestTheMakingOfTheObjectHoldsOnePartInMemoryWhateverItsSize`, `TestTheMakingOfTheObjectResumesAfterACrashAtAnyPointAndAReaderAlwaysSeesTheObject` |
| BLOB-29 | A growing object nobody appended a part to for `IdleAfter` is abandoned and its segments removed, whether or not its writer still renews the lease; a committed one whose job was lost is made by the sweep; one that can never be made (a segment changed at the store, or its kind is now sealed by the uploader) is quarantined: kept with its segments, unreadable (`ErrQuarantined`), recorded once and named at the error level by each sweep until an operator acts. The sweep works on each object alone, so one that fails holds up no other. | `growSweep` in the sweep; `composeOrQuarantine`; `QuarantineGrowing`. | `TestAnAbandonedObjectIsRemovedAfterItsIdleSettingAndItsRoomGivenBack`, `TestAWriterThatOnlyRenewsItsLeaseGoesIdle`, `TestACommittedObjectWhoseJobWasLostIsMadeByTheSweep`, `TestAnObjectThatCannotBeMadeIsQuarantinedAndTheSweepGoesOnWithTheOthers` |
| BLOB-30 | An append on a server that has the object in memory is one transaction. What a server keeps is shared fairly: an Organization past its share (`CacheEntriesPerOrg`) makes room among its own entries, so one that starts many objects does not push out another's. | `growCache`; `makeDurable`. | `TestAnAppendOnAServerThatHasItsObjectIsOneTransaction`, `TestOneOrganizationCannotChurnAnothersObjectsOutOfTheServersMemory`, `BenchmarkAppendsWithThousandsOfObjectsGrowing` |
| BLOB-32 | An object can be ended without its writer, by the record that holds it: it keeps every part received whole, and the token moves on in the same statement, so the writer's next append and its commit are refused. An object that has ended is left as it is, and nobody but the holder ends one. | `EndIn`; `EndGrowing` names the holder and the state. | `TestAnObjectIsEndedWithoutItsWriter`, `TestAnEmptyObjectIsEndedAsEmpty`, `TestAnObjectIsEndedOnlyForTheRecordThatHoldsIt`, `TestTheLastPartAndTheEndDoNotMix` |

**BLOB-9, as it holds for appends.** No segment is made durable at a store the placement does not allow: the append statement requires the placement generation the object was started or last moved under. A server that has the object in memory writes the segment's bytes before that statement runs, so an append under way when the placement changes can put bytes at the store being left; the statement then refuses them and they are deleted from that store before the answer, whether or not the placement still allows the store (a delete the store itself fails is logged and left to the reconciliation), and the server learns the placement again (`TestAStoreThePlacementNoLongerAllowsGetsNoDurablePart` counts the files at the store left). A dedicated store of another Organization is never written: the store is chosen from the object's own placement.

**BLOB-10, as it holds for appends.** Every change of state of a growing object is an entry: started, lease taken, committed, composed, abandoned, quarantined, removed; the composed object's commit is the ordinary entry. An append is not an entry: it changes no state, its bytes are not readable outside the object, and an entry for each would make the ledger as busy as the log. The size an object reached is in the entry of its commit (`TestAGrowingObjectIsRecordedAtEachChangeOfStateAndNotAtEachAppend`).

The wall (BLOB-1), the platform hold (BLOB-13) and the erasure (BLOB-15) hold as for any object: `TestOneOrganizationCannotReachAGrowingObjectOfAnother`, `TestAPlatformHoldStopsAppends`, `TestTheGrowingObjectsOfAnOrganizationGoWithItAndTheirBytesFirst`.

## Components

| Component | Path | Responsibility |
|---|---|---|
| Growing objects | `kernel/blob/grow.go` | Start, take the lease, append, commit, abandon. |
| Facts in memory | `kernel/blob/growcache.go` | What a server knows of each object it appends to: store, kind, key family, placement generation. |
| Reads and followers | `kernel/blob/growread.go` | `OpenGrowing`, `GrowingState`, `Wait`, `Waker`. |
| Composition | `kernel/blob/growcompose.go` | The making of the object, the removal of segments, the sweep's round, the erasure. |
| Writer | `kernel/blob/growwriter.go` | `GrowWriter`: batching on an interval and a part size, renewal, resending from what the object holds. |
| Key family | `kernel/crypt/object.go` | `ObjectKeyFamily`. |

```mermaid
%% alt: Flow of a growing object. The writer appends segments; each segment is written to the store and then its row is inserted with the object's row advanced in one transaction. Readers read segments up to the durable size, and followers wait on a signal. At commit the compose job streams the segments into an ordinary object with the same id, marks the growing row composed, and after a grace removes the segments.
flowchart LR
  W["writer (GrowWriter)"] -->|"Append: segment bytes"| ST["store"]
  W -->|"Append: one transaction"| DB["blob_growing + blob_growing_parts"]
  R["reader"] -->|"OpenGrowing"| DB
  R -->|"segments"| ST
  F["follower"] -->|"Wait"| WK["Waker"]
  W -->|"after an append"| WK
  W -->|"CommitGrowing"| DB
  J["blob.compose"] -->|"streams segments"| OBJ["ordinary object, same id"]
  J -->|"marks composed"| DB
  RM["blob.growing.remove, after ComposeGrace"] -->|"deletes"| ST
```

*Figure: a growing object is segments and two kinds of row until it is composed into an ordinary object with its id.*

## Mechanism

### Writing

`CreateGrowing` checks the kind, the placement and the policy as an upload does, reserves the first step of room, derives the key family, and inserts the row with lease token 1, in one transaction with its entry. Only a placement sealed by the platform and a store the control plane writes can grow: a client-sealed placement is refused (`ErrSealMode`), since the platform could not compose what it cannot read, and a store behind an agent is refused (`ErrNeedsDirect`).

`Append(id, token, offset, body, size, sha256)` takes a segment of up to `MaxSegmentSize`. On a server that has the object's facts in memory (for `CacheTTL`) it seals the segment under its own key, writes it to the store under a key of its own id, and runs one transaction: one statement advances the object's row (only for the token, at the offset, within the reserved room, `MaxSegments` and the largest size, under the placement generation, with no platform hold) and inserts the segment row; the sealed digest of the segment is written with it. When that statement changes nothing, the same transaction says why: a repeat (BLOB-22), a fenced writer (BLOB-23), the end of the room (it takes the next step and runs the statement again), or a moved placement (the server learns it again and the append is tried once more). A server without the facts reads them first in one read-only transaction, which also answers a repeat or a refusal before any byte is written. An append of nothing renews the lease and says what is durable.

A lease runs `LeaseTTL` from the last append. A writer that stops is taken over with `TakeLease`, which answers with the new token and what the object holds; the new writer goes on from there.

### Reading and following

`OpenGrowing(id, offset, length)` reads up to the durable size. A range opens only the segments it touches and only their chunks it touches. A whole segment is checked against its sealed digest. `Wait(id, after)` returns when the object holds more than `after` bytes or is final. It subscribes to the `Waker` before it reads, so an append that lands between the read and the wait still wakes it, and otherwise rereads once every `FollowRecheck`: no read in a loop. The waker of the part is in-process (`LocalWaker`); a follower on another server learns of an append at its next recheck. The same wall and permissions apply as to any object: the caller of the part decides who may read, and the part keeps one Organization from another.

### Making the object

`CommitGrowing(id, token, size, digest)` fixes the size, seals the digest the writer declares (if any), and enqueues `blob.compose`. The job opens an upload session with the object's id, a store key of its own for this making ([BLOB-31](index.md#invariants)) and no room of its own (the object's room pays for it), streams the segments in order into parts of the ordinary object, sending only the parts the store does not hold yet, and computes the SHA-256 of the whole content. The object's digest is the computed one, verified, when the writer declared none or the same; when the writer declared another, the writer's is kept as asserted and the verifier quarantines the object. The commit of the object and the mark of the growing row as composed are one transaction, with its entries; the unused room goes back to the quota. The segments are removed `ComposeGrace` later, so a read that began on them can finish. Runs of the job for the same object at once end in one object: a run that finds it made is done, and one that met another run on its way, including one that sent a part after another run completed the upload at the store and before it committed the object, is `ErrBusy` and comes again (`TestRunsOfTheMakingOfOneObjectAtOnceEachEndCleanly`, `TestARunThatSendsAPartToAnUploadAnotherRunCompletedIsBusyAndNotLost`).

### Writers: what the interface is built for

The append is designed for a writer that batches. `GrowWriter` sends what it gathered every `FlushInterval` (5 seconds by default), or at once when a part of `PartSize` (1 MiB by default, at most `MaxSegmentSize`) is full, renews the lease when it has nothing to send for a third of `LeaseTTL`, and after a lost answer goes on from what the object says it holds. A writer that stops without flushing loses at most one interval of lines. Nothing small is refused: an append of one byte is taken, at the price of one transaction.

### Abandoned objects, retention and erasure

A growing object no part was appended to for `IdleAfter` (24 hours by default) is abandoned by the sweep, even when its writer still renews the lease, its segments are removed and its room is given back; its writer can abandon it at once with `AbandonGrowing`. A composed object follows the lifetime, undo window and holds of its kind like any object. The erasure of an Organization removes the segments of its growing objects by their rows before any row goes, then by the prefix walk, as for any object.

## Scale

The target is 3,500 objects growing at once, each appended to every 5 seconds: 700 appends a second.

| Measure | Value |
|---|---|
| Transactions per append, server with the object in memory | 1 (one more read-only transaction per object every `CacheTTL`) |
| Round trips per append transaction | 5: begin, bind the Organization, the append statement, the check of the bound Organization, commit |
| Statements per step of room (every `ReserveStep` bytes, 8 MiB) | a few more in the same transaction, no second transaction: the object's row, the platform hold, the placement, the reservation, the extension of the row and the hold, then the append statement again |
| Rows changed per append | the object's own row and one inserted segment row; no other row of the Organization or the cell |
| Measured: 3,500 objects, 64 appends at once, parts of 4 KiB, one test database on a laptop shared with other work, filesystem store, sealed | 2,560 to 3,551 appends a second over two runs each with one Organization and with 35; 1.000 transaction an append |

Segments are bounded. At the default flush a day-long object has 17,280 segments; `MaxSegments` (100,000) is 5.8 days of it. A read finds the segment its offset falls in by one step down the object's index of offsets and reads on in pages of `ReadPage` rows (200 by default), and `TestStatementsOverTablesThatGrowAreServedByIndexes` proves on an object of 1,440 segments among thousands of other objects' segments that no statement reads a segment of another object or one before the place. No compaction is needed before the commit: a segment costs one row of about 150 bytes (2.6 MB for a day-long object), a read of a range opens only the segments it touches, and composing a day-long object opens its 17,280 segments once, in order, inside a job that resumes where it stopped. The segment rows of all objects together are the objects now growing; they are deleted `ComposeGrace` after each object is made.

## Settings

Every limit and interval of growing objects is a setting. The part's settings are in `Config.Grow`; the writer's are in `WriterConfig`, a setting of the program that writes. The batches the part's sweep and erasure work through for every kind of object (`sweepBatch`, `eraseBatch`) and the time the sweep job may run are the part's own, fixed in code, and not particular to growing objects.

| Setting | Default | What it bounds |
|---|---|---|
| `Grow.LeaseTTL` | 2 minutes | How long a writer that stopped holds the object before another may take it. |
| `Grow.IdleAfter` | 24 hours | How long an object nobody appends to is kept before it is abandoned. |
| `Grow.ReserveStep` | 8 MiB | The room taken from the quota at once. |
| `Grow.MaxSegments` | 100,000 | The most segments of one object. |
| `Grow.MaxSegmentSize` | `MaxHostedPartSize` (16 MiB) | The largest append. |
| `MaxObjectSize` | 1 TiB | The largest object, growing or not. |
| `Grow.ComposeGrace` | 10 minutes | How long the segments stay after the object is made. |
| `Grow.CacheTTL` | 1 minute, at most `MaxGrantTTL` and at most the key service's `ShredBound` | How long a server appends from what it knows of an object, counted from before it read it; it is part of the erasure fence, and since what it keeps includes the key family of the segments, a part configured to keep it longer than the key service keeps the Organization's keys does not start (`TestThePartDoesNotStartKeepingAGrowingObjectLongerThanTheKeysAreKept`). |
| `Grow.CacheEntries` | 10,000 | How many objects a server keeps in memory. |
| `Grow.CacheEntriesPerOrg` | 1,000, at most `CacheEntries` | How many of them one Organization may hold. |
| `Grow.ReadPage` | 200 | How many segment rows one read of the index gives. |
| `Grow.ComposeTimeout` | 1 hour, at most the longest a job may run | How long one run of the job that makes the object may take; the next run resumes it. |
| `Grow.RemoveTimeout` | 10 minutes, at most the longest a job may run | How long one run of the job that removes the segments may take. |
| `Grow.FollowRecheck` | 2 seconds | How often a follower rereads when no signal comes. |
| `Grow.Waker` | in-process | How a follower hears of an append. |
| `WriterConfig.FlushInterval` | 5 seconds | How long written lines wait before they are sent, so what a reader lags and what a writer that stops may lose. |
| `WriterConfig.PartSize` | 1 MiB | How much makes a writer send without waiting. |

## Failure modes

| Situation | What happens | Error value | Test |
|---|---|---|---|
| The answer of an append was lost | The writer sends again; the object answers with what it holds; nothing is stored twice. | none | `TestAWriterWhoseAnswerWasLostCarriesOnFromWhatTheObjectHolds` |
| A writer stopped and another took over | Every later append and commit of the first is refused. | `ErrFenced` | `TestALateAppendOfTheOldWriterIsRefusedAfterATakeover` |
| The quota is used up | The append is refused; what was taken stays readable. | `ErrQuotaExceeded` | `TestTheQuotaIsCountedAsTheObjectGrowsAndRefusedAtTheLimit` |
| A crash while the object is being made | The job runs again and sends only what the store does not hold; readers read the segments meanwhile. | none | `TestTheMakingOfTheObjectResumesAfterACrashAtAnyPointAndAReaderAlwaysSeesTheObject` |
| The compose job was lost | The sweep makes the object. | none | `TestACommittedObjectWhoseJobWasLostIsMadeByTheSweep` |
| The placement moved while appending | No segment becomes durable at the store left; its bytes are deleted. | `ErrForbiddenStore` | `TestAStoreThePlacementNoLongerAllowsGetsNoDurablePart` |
| A segment's bytes were moved or changed at the store | The read fails. | `ErrIntegrity` | `TestAPartOpensOnlyAtItsOwnPlace` |
| A committed object can never be made | It is quarantined, kept and named by each sweep; the sweep goes on with the others. | `ErrQuarantined` | `TestAnObjectThatCannotBeMadeIsQuarantinedAndTheSweepGoesOnWithTheOthers` |
| A read of a part fails at the store | The object stays committed and is made later. | the store's error | `TestAFailedReadAtTheStoreDoesNotQuarantineAGrowingObject` |
| A quarantined object's parts read right again | `blob.release` returns it to committed and it is made. | none | `TestAQuarantinedGrowingObjectIsPutBackWhenItReadsRightAgain` |
| Two parts of one object sent to a server at once | The second is refused; the writer sends again. | `ErrBusy` | `TestAServerTakesOnePartOfAnObjectAtATime` |
| A platform hold | Appends are refused; reads go on. | `ErrSuspended` | `TestAPlatformHoldStopsAppends` |

## Trade-offs

| Decision | Alternatives rejected | Why | Cost accepted |
|---|---|---|---|
| Compose into an ordinary object at commit. | Keep segments as the object for ever. | Every later path (reads by URL, lifetime, holds, verification, erasure) stays one path. | The bytes are written twice, and the segments stay `ComposeGrace` longer. |
| A segment is an object of its own at the store. | Append to one object at the store. | No store appends in place; S3 cannot. | One store object per append until the object is made. |
| A key family for each object, a key for each segment. | One key for the object with a nonce per segment. | A nonce counter shared by servers that take the lease over is a nonce reused after a crash; a key per segment cannot repeat. | One HKDF per segment, in memory. |
| Facts of the object kept in memory for `CacheTTL`. | Read the object's row in each append. | It halves the transactions of an append. | An append under way when the placement changes can write bytes to the store left, which are refused and deleted (BLOB-9 above); the erasure fence is longer by `CacheTTL`. |
| One append of an object at a time on a server. | Any number at once. | It bounds the bytes at the store the quota does not count yet. | A writer that sends two parts at once to the same server gets `ErrBusy` for the second. Across servers the bound is one part for each server that takes the object's appends. |
| No entry for each append. | An entry for each. | The ledger would be as busy as the logs. | The ledger shows the states, not each line. |
| An in-process signal and a recheck for followers. | A notification across servers. | It needs nothing outside the part; a recheck bounds the delay. | A follower on another server lags up to `FollowRecheck`. |

## Verification

The `test` gate runs the tests named above against PostgreSQL and the filesystem store; `arch` checks migration `0034_blob_growing.sql` and the tables this part may use; `TestStatementsOverTablesThatGrowAreServedByIndexes` checks the plan of every new statement. The benchmark `BenchmarkAppendsWithThousandsOfObjectsGrowing` prints appends a second and fails when an append costs more than one transaction.

## Known limits

- **Not built:** the HTTP handler (it follows the change of the API door), a signal to followers across servers (they recheck), growing objects at a store behind an agent, client-sealed growing objects.
- The figure of appends a second is from one shared test machine; the count of transactions is what is held.
- After an explicit shred of a live Organization, a server that has a growing object in memory may still write a segment's bytes to the store until `Grow.CacheTTL` after it learned the object; the segment is never made durable, since the seal of its digest in the same transaction fails with `crypt.ErrDestroyed` within the bound of CRYPT-15, and the bytes are deleted.
- The segment rows are deleted as objects are made, so the table holds the objects now growing; with thousands of writers it is a table of steady inserts and deletes that autovacuum keeps, not one that grows.
