---
title: "Growing objects: mechanisms"
level: internals
status: in-development
branch: blob2
question: "How do the append, the lease, the reads, the composition and the removal of a growing object work, statement by statement?"
---

# Growing objects: mechanisms

**Question.** How do the append, the lease, the reads, the composition and the removal of a growing object work, statement by statement?

**Up:** [Growing objects](../../architecture/blob/growing.md)  
**Down:** [Blob storage reference](../../reference/blob.md)

## Code map

| File in `kernel/blob` | Holds |
|---|---|
| `grow.go` | `CreateGrowing`, `TakeLease`, `Append`, `makeDurable`, `whyNotAppended`, `notAtEnd`, `CommitGrowing`, `AbandonGrowing` |
| `growcache.go` | `growCache`, `growFactsFor`, `refreshFacts`, `moveGeneration` |
| `growread.go` | `OpenGrowing`, `GrowingState`, `Wait`, `Waker`, `LocalWaker`, `segmentReader` |
| `growcompose.go` | `compose`, `composeParts`, `composeDigest`, `markComposed`, `removeGrowing`, `growSweep`, `eraseGrowing` |
| `growwriter.go` | `GrowWriter`, `WriterConfig` |
| `sealkeys.go` | `segmentFamilyBinding`, `segmentAAD`, `newSegmentSealer` |
| `queries/blob.sql` | The statements of `blob_growing` and `blob_growing_parts` |

## Algorithm

### The append

1. `Append` with a size of zero runs `RenewLease` (the lease, for the token, still growing) and returns the durable size.
2. `growFactsFor` returns the facts of the object from `growCache` when a server has them for less than `CacheTTL`. Otherwise one read-only transaction runs `GetGrowing`, answers there a repeat, a fenced writer or a part not at the end (`notAtEnd`), checks the platform hold, and makes the facts: the store, the kind, the seal mode, the key family (`ObjectKeyFamilyOfVersion` over `segmentFamilyBinding`) and the placement generation. A generation behind the placement's runs `SetGrowingGeneration` when the placement still allows the store, and is refused with `ErrForbiddenStore` when it does not.
3. The segment gets a new id. Its bytes are read through a checked reader (the SHA-256 the caller declared), sealed with `newSegmentSealer` and `Put` at `<organization id>/<kind>/<2 hex>/<segment id>`.
4. `makeDurable` runs one transaction: the segment's digest is sealed into `content_digest_sealed` (bound to `blob_growing_parts`, its column and the segment id), then `AppendSegment`: a `WITH` that updates the object's row where the state is `growing`, the token matches, `plain_size` is the offset, the stored size fits in `reserved_bytes`, `segments < MaxSegments`, the size stays within `min(MaxObjectSize, MaxPartNumber × PartSize)`, the placement still has the generation the row names and no platform hold stands; and inserts the segment row from it. One row changed is the answer; the `Waker` is told after the commit.
5. When no row changed, `whyNotAppended` in the same transaction reads the row and says why: `notAtEnd` for a repeat (`GetSegmentAt` at the offset with the same size and digest: the answer is the durable size and the bytes just written are deleted), another writer (`ErrFenced`), a committed object (`ErrNotGrowing`), or a part elsewhere (`*OffsetError` with the durable size); `ErrSuspended` for a platform hold; `errStalePlacement` for a moved placement, on which `Append` forgets the facts, learns them again and runs `makeDurable` once more with the same bytes; `ErrInvalid` at `MaxSegments` or the largest size; otherwise the room is used up, so `reserveFor` takes `max(ReserveStep, stored size)` from the quota, `ExtendReservation` adds it to the row and `holdBytes` records it, and the statement runs again.
6. Bytes a refused append wrote are deleted at once; a failed delete is a warning and the reconciliation removes them later.

### The lease

`TakeLease` runs `UPDATE … SET lease_token = lease_token + 1 … WHERE state = 'growing' AND lease_expires_at <= now RETURNING`. Two takers at once: the first changes the row; the second waits for its lock, rereads it, finds `lease_expires_at` in the future and changes nothing, so it is `ErrFenced`. The old writer's append under way then fails the token test of `AppendSegment`, whatever its server had in memory.

### Reads

`OpenGrowing` reads the row. Growing or committed: a `segmentReader` from the offset to the end of the range or the durable size. Composed, or no row (its segments are gone): `Open` of the ordinary object. Abandoned: `ErrNotFound`. Quarantined: `ErrQuarantined`. `segmentReader` pages through `SegmentsFrom` (`Grow.ReadPage` rows): the last segment that starts at or before the place, then the ones after it, each half one range of the index `(org_id, object_id, plain_offset)`. For each segment it opens the store at the chunks the range touches: the header and chunks `first` to `last` at `HeaderSize + first × (ChunkSize + TagSize)`. A segment read whole (the composition, a read from its start to its end) is checked against its sealed digest and the length in its row.

`Wait` subscribes to the `Waker` for the object, reads the state, and returns when it holds more than `after` bytes or is final. Otherwise it waits for the signal, a beat of `FollowRecheck` from `Grow.Pacer`, or the end of its context, and reads again. The subscription comes first, so a signal between the read and the wait is kept in its channel of one.

### Composition

1. `CommitGrowing` runs `CommitGrowing` (for the token, at the durable size), seals the declared digest into the row with `asserted`, records the entry and enqueues `blob.compose`. A second commit that finds the object committed or composed at the same size by the same token is answered as the first (`committedAlready`).
2. `compose` returns at once for a composed or quarantined object. A run that fails rereads the state: composed (or gone), another run made it and this one is done; a duplicate session, or a session another run closed, is `ErrBusy`; so is a part sent to an upload the store no longer has while the store holds the whole object (another run completed the upload and has not committed yet). An upload the store no longer has and no object in its place is lost, and stays the store's not-found (`TestAnUploadTheStoreLostIsNotSaidToBeAnotherRunsWork`). It finds or opens the internal session: id the object's, no reservation, no hold. `composeParts` reads the parts the session has recorded (`ListParts` with an ETag), takes one part's buffer from `MaxBufferedBytes`, and for each part of the object reads its plaintext from the segments, adds it to the whole SHA-256, and calls `UploadPart` unless it is recorded. It checks the segments end at the committed size.
3. `composeDigest` runs `SetSessionDigest`: the computed digest, `verified`, when the writer declared none or the same; the declared one, `asserted`, otherwise.
4. `Finalize`, then one transaction: `CommitTx` (object, reference, settlement, entry) and `markComposed`: `MarkComposed`, the release of the room beyond the object's size (`trimReservation`), a fold, `blob.growing.remove` at `composed_at + ComposeGrace`, and the entry.
5. `removeGrowing` deletes each segment's key at the store, then `DeleteSegments` by their ids, page by page, then `DeleteGrowing`, which also gives back the room an abandoned object held.

### The sweep's round and the erasure

`growSweep` runs in `sweep`: `NextIdleGrowing` (abandoned by `AbandonGrowing` with no token, then removed), `NextCommittedGrowing` older than `SweepInterval` (composed by `composeOrQuarantine`), `NextEndedGrowing` (abandoned, or composed past the grace: removed), then `NextQuarantinedGrowing`, each named in an error-level log line. Each object is worked on alone: a failure is logged with the object and the step and left to the next sweep. A pass ends after three objects in a row that the store failed to serve, so a store that hangs does not outlast the job; a committed object whose making failed is dated anew (`DeferGrowing`), which puts it behind the others; and another sweep is asked for at once only after a full batch of which at least one was done. `composeOrQuarantine`, in the sweep and in `blob.compose`, turns `ErrIntegrity` (a segment does not open, or is lost: `missingIsLost`) and `ErrSealMode` (the kind is now sealed by the uploader) into `QuarantineGrowing` and a `blob.object.quarantined` entry with the reason; the segments and the room stay. `AbandonGrowing` without a token needs only `written_at` older than `IdleAfter`: a renewal moves the lease, not `written_at`. The erasure's `eraseBatchOnce` reads `NextGrowing` after sessions and objects, and `eraseGrowing` deletes the segments' keys before their rows; no quota is given back, since the Organization's quota goes with it. The reconciliation counts a segment's id as named (`ExistingIDs`).

## State machine

```mermaid
%% alt: State diagram of a growing object. It starts growing. From growing it is committed by its writer or abandoned by its writer or the sweep. Committed becomes composed when the object is made, or quarantined when it can never be made. Composed and abandoned rows are deleted when their segments are removed; a quarantined row stays until an operator acts.
stateDiagram-v2
  [*] --> growing: "CreateGrowing"
  growing --> growing: "Append, TakeLease"
  growing --> committed: "CommitGrowing"
  growing --> abandoned: "AbandonGrowing, or idle past IdleAfter"
  committed --> composed: "blob.compose"
  committed --> quarantined: "a segment does not open, or the kind is sealed by the uploader"
  quarantined --> committed: "blob.release: the segments read right"
  composed --> [*]: "after ComposeGrace, segments removed"
  abandoned --> [*]: "segments removed, room given back"
```

*Figure: a growing object grows, is committed and composed, or is abandoned; the row goes with its segments. A quarantined one stays until it reads right.*

## Transactions and locks

| Step | Transaction | Lock taken | Who else can hold it | Behavior when held |
|---|---|---|---|---|
| `AppendSegment` | Organization, write | the object's row | the same object's commit, lease taking, a second append | waits, then rereads: the token and offset decide |
| `TakeLease` | Organization, write | the object's row | an append, another taker | waits; the second taker changes nothing (`ErrFenced`) |
| Step of room | the append's transaction | one quota slice, `SKIP LOCKED` | another reservation | another slice, or `ErrBusy` |
| `CommitTx` and `markComposed` | Organization, write | the object's and the growing row | a second compose | the second finds it composed |

No append takes a lock on any row but its object's and, at a step, one quota slice. Before it writes to the store, `Append` marks the object as under way in the server's memory (`growCache.begin`); a second append of the object on the same server meanwhile is `ErrBusy`.

`growCache` keeps a map for each Organization. `put` on an Organization at `CacheEntriesPerOrg` drops one of its own entries (one whose time is up, else any); when the whole is at `CacheEntries`, it drops one of the Organization that holds the most. An entry's life is counted from the moment before the row was read.

## Concurrent cases

```mermaid
%% alt: Sequence of a late append. The old writer writes a segment to the store and is held. Its lease runs out and a new writer takes the lease with token 2 on another server. The old writer's statement runs with token 1 and changes no row; its bytes are deleted and it is told it is fenced.
sequenceDiagram
  participant O as Old writer (token 1)
  participant S as Store
  participant N as New writer
  participant D as Database
  O->>S: "Put segment"
  N->>D: "TakeLease: token 2"
  O->>D: "AppendSegment token 1: no row"
  O->>S: "Delete segment"
  O-->>O: "ErrFenced"
```

*Figure: the token in the append statement fences a writer whose server still has the object in memory.*

## Complexity and scale

An append on a warm server is one transaction of five round trips (begin, bind, `AppendSegment`, the check of the bound Organization, commit) and one insert; the sealing of the segment's digest asks the key service nothing when the Organization's keys are in memory. A read of a range is one index step plus pages of `ReadPage` rows, and opens only the segments and chunks it touches. A composition opens every segment once, in order, and holds one part. `TestStatementsOverTablesThatGrowAreServedByIndexes` seeds 3,000 growing objects in each state for two Organizations, and one object of 1,440 segments, and checks every new statement.

## Constants

| Constant | Value | Identifier |
|---|---|---|
| Label of the segment binding | `lw-blob-segments-v1` | `segmentLabel` in `sealkeys.go` |
| Label of the key family | `launchway/crypt/v1/object-family` | `objectFamilyLabel` in `kernel/crypt/object.go` |
| Batches of the sweep and the erasure, shared with every object | 100, 50 | `sweepBatch` in `sweep.go`, `eraseBatch` in `erase.go` |

Every limit and interval of growing objects is in [the settings](../../architecture/blob/growing.md#settings).

## Errors

| Value | Raised when | What the caller does |
|---|---|---|
| `ErrFenced` | The token is not the lease's; or a lease that runs is taken. | Stops writing; a takeover goes on from `TakeLease`'s answer. |
| `ErrNotGrowing` | An append to a committed, composed, abandoned or quarantined object. | Nothing more to write. |
| `ErrBusy` | Another append of the object is under way on this server; or another run is making the object. | Sends again; the job runs again. |
| `ErrQuarantined` | A read of an object that can not be made. | `blob.release` tries again; a damaged one needs an operator. |
| `*OffsetError` (`ErrNotAtEnd`) | A part that does not start where the object ends, or other content at a place it holds. | Sends again from `Received`. |
| `ErrQuotaExceeded` | A step does not fit the limit. | Commits what it has, or waits for room. |
| `ErrForbiddenStore` | The placement no longer allows the object's store. | Commits what it has; a new object follows the new placement. |
| `ErrSealMode`, `ErrNeedsDirect` | A start under a client-sealed placement, or at a store behind an agent. | Uses an ordinary upload. |

## Tests

| File | What it proves | Kind |
|---|---|---|
| `growing_test.go` | Reads while growing, repeats, offsets, fencing, racing takers, quota, commit, quarantine, abandonment, followers, one transaction an append, segment binding, platform hold, placement change, the writer. | Integration against PostgreSQL |
| `growcompose_test.go` | Crash points of the composition, the memory of one part, the grace, the sweep, reconciliation, erasure, the wall, the entries. | Integration |
| `growbench_test.go` | Appends a second with 3,500 objects growing, and one transaction an append. | Benchmark |
| `plan_test.go`, `calltable_grow_test.go` | Index plans of every new statement; the wall suite. | Integration |
| `kernel/crypt/object_test.go` | The key family. | Integration |
