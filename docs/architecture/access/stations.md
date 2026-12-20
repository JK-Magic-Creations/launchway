---
title: "Stations: identity and claims"
level: architecture
status: exists
question: "How does a Station join an Organization, prove who it is on every request, and claim work without another Station or Organization ever taking or changing it?"
---

# Stations: identity and claims

**Question.** How does a Station join an Organization, prove who it is on every request, and claim work without another Station or Organization ever taking or changing it?

**Up:** [Stations](../../concepts/next/stations.md) · [Pipeline execution](../pipelines/execution.md)  
**Down:** [Leases and fencing](../jobs/leases-and-fencing.md) · [Identity and access](index.md)

## Problem and scope

A Station runs on the customer's side and can only call the server. It needs an identity the server can check on every request without holding a secret that could be read back, and a way to take work that holds when Stations pause, die, come back or race each other, and when a million of them share the cell.

In scope: pools, join codes, a Station's key and signed requests, rotation and revocation (the identity part, `kernel/access`), the queue of **station items** with its long-poll waiting (`kernel/access/stations`), and the API operations that members and Stations call (see [API](#api)). A station item is generic: it names what it is for by a topic and the id of a row of the code that queued it, and holds nothing else of the work.

Out of scope in this slice: steps, logs, secrets and pipelines. The Station program is in scope only for joining, claiming, renewing, finishing and rotating its key; [The Station program](#the-station-program) says what it is.

Terms used exactly. A **pool** is a named set of an Organization's Stations. A **join code** lets at most a set number of Stations join one pool until it expires. An **assertion** is a request's signature: a compact token the Station signs with its key for one request: its method, path, query, body and idempotency key. A **fence** is the number an item's claim gives; every later write of that claim names it.

## Invariants

| Id | Property | Enforced by | Test |
|---|---|---|---|
| STN-34 | (STN-2 of [Pipeline execution](../pipelines/execution.md)) Every request of a Station carries an assertion signed by its own key, for the request's method, path and canonical query, valid for at most `AssertionLife` within `MaxSkew` of the server's clock, under its current key version, and naming its own Organization. A server accepts an assertion once. A revoked Station, or an assertion under a key that was rotated away, is refused on every server from its next request. | `authenticateStation` reads the Station's row on every request; `stationkey.Verify`; the replay memory of the server | `TestAStationsSignedRequestIsItsOwnOnceForItsPathAndTime`, `TestARevokedStationIsRefusedOnEveryServer`, `TestAStationsRotationEndsItsOldKey`, `TestAnAssertionIsRefusedForAnotherKeyOperationTimeLifeOrAlgorithm` |
| STN-35 | (STN-4 of [Pipeline execution](../pipelines/execution.md)) A claim holds a lease the Station renews. After it ends another Station may claim the item under a larger fence, and every renewal, finish and hand-back of the old holder is refused. | The claim statement raises the fence; the writes match the fence, the Station and the state, never the time | `TestAStationPausedPastItsLeaseCannotWriteAndAFinishTakesEffectOnce` |
| STN-18 | A join code joins at most its number of Stations, counted across servers, and only until it expires or is voided. A join must prove the private key of the public key it registers; the code alone joins nothing. Only a sealed verifier of the code is stored. | `UseJoinCode` takes a use under the row's lock; `VerifyJoinProof`; the verifier sealed under the Organization's key | `TestAStationJoinsOnceForEachUseOfItsCodeAcrossServers`, `TestAJoinCodeIsRefusedVoidedExpiredOrOutsideItsLimits`, `TestAMalformedJoinCodeIsRefused` |
| STN-19 | A rotation is accepted only when the old key signs a request that names the new key and the new key signs that request; the key version then grows by one. | `RotateStationKey`; `VerifyRotateProof`; the update matches the version the request was signed under | `TestAStationsRotationEndsItsOldKey`, `TestTheJoinAndRotationProofsBindTheirKeyAndWhatTheySign` |
| STN-20 | A Station is allowed only the permission `stations.work`, and only in its own Organization. | `authorizeStation` | `TestAStationIsAllowedOnlyItsOwnWorkInItsOwnOrganization` |
| STN-21 | A Station is offered only items of its own pool whose labels its own cover, and nothing once it is revoked. Its revocation makes the items it held claimable at once, in the revocation's transaction. | The claim reads the Station's pool (none when revoked) and labels, `labels <@` the Station's; `ReleaseStation` in `RevokeStation` | `TestAStationIsOfferedOnlyItsPoolsItemsItsLabelsCover` |
| STN-22 | An item is claimed by one Station at a time: Stations claiming at once never take the same item under the same fence. | One statement takes rows `FOR UPDATE SKIP LOCKED` and raises the fence | `TestEightStationsClaimingAtOnceTakeEachItemOnce` |
| STN-27 | Every change to an item is recorded in the Organization's ledger in its transaction except a claim (with the expiry and the loss of claims it finds), a renewal and the time a Station was seen, which are the kernel's bookkeeping because each Station makes them all the time: the queuing, the finish, the hand-back, the release of a revoked Station's items and the sweep each write an entry. An item of a module's kind is recorded by the module's own entry instead (STN-40). | The queue's code; `work.KernelBookkeeping` | `TestOnlyClaimsRenewalsAndTheTimeSeenGoUnrecorded` |
| STN-23 | A finish takes effect once and is recorded once in the Organization's ledger in its transaction. The same finish repeated under the same fence is answered as a replay and changes nothing; another result under that fence is a conflict. | `FinishItem` changes only a leased row under the fence; `finishedBefore` judges a finish that changed nothing | `TestAStationPausedPastItsLeaseCannotWriteAndAFinishTakesEffectOnce`, `TestTheQueueReleasesAStationsItemsFinishesAndSweeps` |
| STN-24 | An item whose lease ends with no claim left fails with outcome `lost` in the claim that finds it; an item handed back is queued again at once and its claim is not counted. | The claim statement; `ReleaseItem` | `TestAnItemLostTooOftenFailsAndOneHandedBackIsNotCounted` |
| STN-60 | An item whose module began it (`Units.BeginIn`, when the Station read what to do) is not handed back: the hand-back is refused as a conflict, and a second begin is refused. The revocation of the Station that holds it fails it as `lost` with the result code `station_revoked`, whether or not its lease ended, instead of offering it again, in the one statement that releases the Station's other items, and the lost hand-off tells the module. A begun item whose lease ended fails as `lost` at the next claim that finds it, whatever attempts it has left. The work may have had effects and is not run twice. | `begun_at`; `ReleaseItem`, `BeginItem` and `FailBegunStationItems` match on it | `TestABegunItemIsNotHandedBack`, `TestARevokedStationsBegunItemsFailAsRevoked` |
| STN-25 | A Station of one Organization never reads, claims or changes another Organization's pools, codes, Stations or items, by any query of the part, whatever ids it names. | The wall: every table is walled with `org_id` first; every statement is bound to its Organization | `TestTheWallSuitePassesTheStationsTables`, `TestTheWallSuitePassesTheStationItems`, `TestAStationOfOneOrganizationNeverReachesAnothersItems` |
| STN-26 | A waiting Station that may claim an item queued on its server is woken by it once the item's transaction has committed, and never by an item whose transaction rolled back; every waiting kind of Station is woken by the sweep at least once a `SweepEvery`, and a sweep's wake that finds work goes on to the next waiter of its kind; the waiters an item wakes are one per item, longest-waiting first, and a wake given to a waiter is never lost. | `Waiters`: groups by Organization, pool and labels; a channel of one; a wake passed on when its waiter leaves; `Enqueue` registers the wake as an after-commit function of the caller's unit (`work.AfterCommit`) | `TestAWaitingStationGetsAnItemAtOnceOrAtTheSweep`, `TestOnlyStationsThatMayClaimAreWoken`, `TestWakesAreAsManyAsItemsLongestWaitingFirst`, `TestAWakeBeforeTheWaiterSleepsIsKept`, `TestAWakeOfAWaiterThatLeftGoesToAnother`, `TestTheSweepWakesOneOfEachKind`, `TestAFruitlessWakeIsPassedOnAFewTimesAndItsWaiterGoesLast`, `TestASweepsWakeThatFoundWorkGoesOnToTheNext` |
| STN-28 | A server tells the other servers of the cell of work queued on it with at most one signal for each pool each `Every`, sent outside any transaction; a server that hears another's signal wakes as many waiters of that pool as the signal counts items, up to `MaxWake`, and ignores its own; a server that (again) begins to listen sweeps its waiters. | `Notifier`; `data.Pool.Signal` and `Listen` | `TestAPeriodsWorkIsOneSignalForEachPool`, `TestAPeriodSignalsAtMostItsPools`, `TestAnotherServersSignalWakesItsPoolsWaiters`, `TestListeningAgainSweepsAndAFailedSignalIsReported`, `TestASignalReachesEveryListenerOfItsChannel`, `TestAListenerThatLosesItsConnectionListensAgain` |
| STN-29 | An assertion is for one request exactly: its method, its path, its canonical query (the names and values in order, percent-encoded), the SHA-256 digest of the exact bytes of its body (of no bytes when there is none) and its `Idempotency-Key` header when it has one. A request whose query, body or key is not the one signed is refused as a credential that is not accepted, before any handler runs and before the replay memory is spent on it. | `stationkey.Audience`, `BodyDigest` and `Claims.BindsBody` and `BindsKey` define it in one place; `authenticateStation` checks the method, path, query and key; `api.StationBodyChecker` gives the identity part the body the API read, to `CheckStationBody`, for every route that accepts a Station's credential (a stream is given none) | `TestAStationsAssertionIsRefusedForAChangedBodyQueryOrIdempotencyKey`, `TestARevokedStationIsRefusedOnEveryServerAndAChangedRequestOnNone`, `TestTheCanonicalFormOfARequestIsOneText` |
| STN-30 | A stream a Station holds open (the claim) checks its Station again every `recheck-ms`, by reading the Station's row only: revoked, or on another key version, ends the stream (`identity_revoked`). The recheck does not take the replay memory again, because the request was accepted once; the same signed request sent to a new call is still refused. Only the recheck of a stream of a route that accepts a Station's credential takes this path. | `api.StationStreamRechecker`, implemented by `RecheckStationStream`; the API's `recheckIdentity` | `TestARevokedStationIsRefusedAndCutOffAtTheNextRecheck`, `TestARotatedKeyEndsAnOpenStreamAndAReplayedRequestIsStillRefused` |
| STN-31 | Every write a Station makes, other than the claim and the renewal (STN-36), is fenced or idempotent, so the identical request replayed to another server within its life (the known limit of STN-34); a replayed renewal is not among them, it is refused by the shared gate (STN-36) has no second effect: a renewal sets the end the first set, a finish is answered as the replay it is, a hand-back finds the item no longer held, and a rotation is refused because the key version it was signed under is gone. | The writes match the fence, the Station and the state, never the time; `RotateStationKey` matches the key version | `TestAnIdenticalRequestReplayedToAnotherServerHasNoSecondEffect`, `TestAnIdenticalRequestSentToTheOtherServerHasNoSecondEffect` |
| STN-32 | A claim of `want` items takes at most `want`, however few items the pool has. | The rows to take are chosen in a materialized step, which the update reads | `TestAClaimTakesNoMoreItemsThanItAsksFor` |
| STN-33 | A Station reaches only the operations that name `stations.work`, which no role holds, in its own Organization; a member's operation names a permission of the roles, which no Station holds. An item of another Organization, one that is not there and one the Station does not hold under its fence are answered the same. | The contract lint (`held: station`); `authorizeStation`; the queue's statements name the Organization | `TestTheLintHoldsStationRoutesAndTheirPermissionToTheirShape`, `TestAStationOfOneOrganizationCannotSeeOrClaimAnothersItems`, `TestAStationOfOneOrganizationCannotSeeOrClaimAnothersItemsOnTheRealServer` |
| STN-36 | A claim or a renewal whose assertion any server of the cell admitted is refused by every other: the assertion is remembered in the database, keyed by the Station, its key version and the assertion's own id, until no server could accept it. One cutoff of acceptance, `AcceptedUntil` (the end of the second the expiry and `MaxSkew` reach, exclusive), is used by verification; the record and this server's memory are kept until it plus `MaxSkew` more, the budget for the difference between the clocks of the servers of a cell, and dropped when the clock of the server that removes them has passed that. The record is written by the clock of the server and removed by the clock of whichever server removes it: a cell whose servers differ by more than `MaxSkew` is outside the guarantee. The assertion's lifetime is checked without overflow. Admission asks the clock again: an assertion verified earlier is admitted only while it is still accepted, checked before it is spent and, for the shared gate, again after its record is made and before the transaction commits, which rolls back if the cutoff has passed (another server may have removed the record meanwhile). Each admission removes a few expired records of its Organization, and a job for each Organization that has a Station sweeps the rest. | `CheckStationBody` takes the assertion in `kernel.station_claim_assertions` when `api.OperationID` is the claim or the renewal (`sharedReplayGate`); `stationkey.AcceptedUntil`, `KeepUntil`, `Verify`; `SweepClaims` | `TestAClaimReplayedToAnotherServerIsRefused`, `TestARenewalReplayedToAnotherServerIsRefusedAndExtendsNothing`, `TestAClaimSentToTheOtherServerAgainIsRefused`, `TestTheRecordOfAClaimOutlastsItsAcceptanceBySkewBetweenServers`, `TestTheCutoffOfAcceptanceIsOneInstantAndTheRecordOutlastsIt`, `TestALifetimeThatOverflowsIsRefused`, `TestAnAssertionIsNotAdmittedAfterItsAcceptanceEndedAndItsRecordWasPurged`, `TestAnAssertionIsNotAdmittedByMemoryAloneAfterItsAcceptanceEnded`, `TestTheClaimsRememberedAreRemovedByTheNextClaimAndBySweep` |
| STN-37 | A revocation serializes with the claims and item writes of its Station: every transaction that claims, renews, finishes or hands back first takes a shared lock on the Station's row and checks, in that transaction, that the Station is not revoked and is on the key version its request was accepted under; a revocation and a rotation take the row for update. A claim cannot commit a lease after a revocation, and the release on revocation grows the fence, so the old holder's writes are refused. A renewal never shortens a lease. | `holdStation`, `LockStation`, `ReleaseStationItems`, `RenewLease` | `TestARevocationWaitsForAClaimAndReleasesWhatItLeasedAndANextClaimIsRefused`, `TestAClaimAfterARevocationLeasesNothing`, `TestARevocationRacingARenewalLeavesTheItemClaimableAtOnce`, `TestAStationMovedToAnotherKeyIsRefusedInTheTransactionOfAnItemsMutation`, `TestARenewalNeverShortensALease` |
| STN-38 | A public key a Station registers, at the join or a rotation, is 32 bytes whose y coordinate is canonical and that is not a point of small order (the eight, in both signs); a proof under any other is refused. | `stationkey.ValidKey`, used by `DecodeKey`, `VerifyJoinProof` and `VerifyRotateProof` | `TestAKeyOfSmallOrderOrNotCanonicalIsRefused`, `TestAForgedProofUnderTheIdentityKeyIsRefusedAtJoinAndRotation` |
| STN-39 | A join code is shown once: the retry record of an `Idempotency-Key`, which keeps the answer to the first request, never holds it; a retry is answered with the code's id, end and uses and a note. | `api.KeepAnswerAs` in `issueJoinCodeCall` | `TestARetryOfTheIssueOfAJoinCodeIsAnsweredWithoutTheCode` |
| STN-40 | A module queues an item of a kind its manifest declares (`module.ItemKind`), finishes it, cancels it and reads it only in its own unit of work, and only the items of its own kinds: each form refuses another module's kind or another Organization's item with the answer for an item that is not there. A Station's form (the claim's holder reading or finishing an item) holds the Station in the unit's transaction with the same check as the kernel's routes (`access.HoldStation`), and refuses a unit whose actor is not that Station. The queue writes no entry of a module's item: the module records its own. The kernel's finish route refuses an item of a module's kind. A canceled item is a failed item with the result code `canceled`, and its holder is refused from then on. | `stations.Units` (`EnqueueIn`, `HeldIn`, `FinishIn`, `CancelIn`, `StateIn`); `module.Load` (`checkItems`); `finishIn` (the kernel's route) | `TestEnqueueInQueuesOnlyTheModulesKinds`, `TestTheFormsThatNameAStationRefuseAUnitThatIsNotItsStation`, `TestCancelInEndsAnItemAndRefusesItsHolder`, `TestTheGenericFinishRouteRefusesAModulesItemOnTheRealServer`, `TestAStationEchoIsQueuedClaimedAndFinishedThroughPingOnTheRealServer`, `TestAnEchoFinishReplayedToTheOtherServerHasNoSecondEffect`, `TestACanceledEchoIsRefusedToItsHolderOnTheRealServer`, `TestAStationOfAnotherOrganizationGetsTheAnswerForAMissingEchoOnTheRealServer`, `TestLoadRefusesAManifestItCannotHoldTheModuleTo`, `TestTheSetGivesTheQueueTheItemKindsOfEachModule` |

What STN-34 does not hold: a server remembers the assertions it admitted in its own memory, so an assertion replayed to another server within its life is admitted there once more, except on the routes that use the shared gate (STN-36): the claim and the renewal. The finish, the hand-back and the rotation keep the memory of their own server, and a replay of one has no second effect, because the assertion binds the whole request (STN-29) and each of them is fenced or idempotent (STN-31); the replay of a read, which changes nothing, is the limit that is left.

## Mechanism

### Identity

A member makes a pool and issues a join code for it, with labels, a number of uses and a life. The code is `lwj_` followed by the Organization, the code's id and a random secret; the server stores only a verifier of the secret, sealed under the Organization's key, and records the issue. A Station makes its own Ed25519 key pair and joins with the code, its public key and a proof: its signature over a digest of the code and the key. The join is refused the same way for every cause, and the tries of an address are limited as for every code of the identity part. The join is recorded in the Station's own name.

Every later request carries `Authorization: Station <assertion>`. The assertion is a compact JWS (`EdDSA`) whose issuer and subject are the Station, with its Organization, its key version, the audience (`METHOD path`, and `?` and the canonical query when there is one), the digest of the body, the `Idempotency-Key` when there is one, its times and an id used once. The form is defined once (`stationkey.Audience`, `BodyDigest`), so the Station and the server agree on it. The server reads the Station's row for every request: a revoked Station and an old key version are refused at once on every server. The API reads the body, which the identity part may not, and gives it back to the identity part to check against the digest before any handler runs. No bearer secret exists: the server stores the public key only.

### Claims

The queue is one table, `kernel.station_items`, with one partial index on `(org_id, pool_id, due_at)` over the rows that are queued or leased. A leased row's `due_at` is the end of its lease, so the one claim statement takes items that are queued and items whose lease ended alike, oldest first, `FOR UPDATE SKIP LOCKED`, raises their fence and counts the claim; an item whose claims are spent fails as `lost` in that statement. No sweeper is needed for expiry. Renewal, finish and hand-back match the fence, the Station and the state; the time does not judge them.

### Waiting

A Station with nothing to claim waits in a registry on its server, not in a loop of claims. Each item queued on that server wakes one waiter that may claim it, once the transaction that queued it has committed: `Enqueue` registers the wake as an after-commit function of the caller's unit of work, which runs only after the commit returned and never on a rollback, so the waiter it wakes finds the item. A waiter that finds nothing passes the wake on at most `Hops` times and goes to the back of its group. The sweep, every `SweepEvery`, wakes the longest-waiting waiter of each group, which finds work its wakes missed and leases that ended; a sweep's wake that finds work goes on to the next waiter of the group, so work the wakes missed drains at the speed of the claims, and the chain ends at the first waiter that finds none. The cost of the sweep grows with the kinds of Station, not with the Stations. A Station that has just finished its work asks again and claims at once, without a wake.

### Across servers

A Station waits on one server; work may be queued on another. A signal sent inside each transaction that queues an item would hold every commit for the database's queue of signals, one at a time, at high rates. So each server has one notifier: the after-commit wake of each item also marks its pool, and at most once each `Every` (50 ms) the notifier sends one small signal for each pool marked, outside any transaction, on the database's channel (`pg_notify`, at most `MaxPools` pools a period). The signal names the sending server, the Organization, the pool and the count of items, never more. Every server listens on that channel on one connection of its own, outside its pool of connections; a server that hears another's signal wakes as many waiters of the pool as the signal counts, up to `MaxWake`, and ignores its own. A lost connection is made again after a wait that doubles from 100 ms to 5 s, and the server sweeps its waiters as soon as it listens again, for what it missed.

The longest a waiting Station waits for an item it may claim, from the commit of the item, in each case:

| Case | Longest wait |
|---|---|
| Queued on the Station's server | The wake runs as the commit returns; then one claim. |
| Queued on another server | One `Every` (50 ms), the signal's delivery, then one claim. |
| The signal was lost (not sent, or the database dropped it) | One `SweepEvery` (2 s), the server's own sweep. |
| The listener was reconnecting | Until it listens again, when it sweeps: at most one `SweepEvery` either way, because the server's sweep runs on its own clock. |
| More pools marked than `MaxPools` in one period, or more items than `MaxWake` in one signal | One `SweepEvery`; the sweep's chain then drains the rest. |
| The queuing server stopped after the commit, before its signal | One `SweepEvery`. |

### API

Members call five operations with the permissions of their role (`stations.read`, `stations.manage`, held by roles of an Organization), a Station calls the rest with `stations.work`, which only Stations hold (`held: station` in the catalog; no role holds it).

| Operation | Route | Who | Notes |
|---|---|---|---|
| `createStationPool` | `POST /v1/organizations/{organization}/station-pools` | member, `stations.manage` | A name of lower-case words and dashes, unique in the Organization. |
| `listStationPools` | `GET .../station-pools` | member, `stations.read` | A page, in the order of ids. |
| `issueStationJoinCode` | `POST .../station-pools/{pool}/join-codes` | member, `stations.manage` | The code is in the answer once. |
| `listStations` | `GET .../station-pools/{pool}/stations` | member, `stations.read` | Revoked Stations stay in the list. |
| `revokeStation` | `DELETE .../stations/{station}` | member, `stations.manage` | Releases the items the Station held, in the same transaction. |
| `joinStation` | `POST /v1/stations/join` | nobody (a ceremony step, `station_join`) | The route the address's tries and the refused-credential limits of every ceremony hold. |
| `claimStationItems` | `GET .../station-claims?limit&wait` | Station | A stream: claims, waits holding no transaction, sends `claimed` or `empty`, and closes. |
| `renewStationItem` | `PUT .../station-items/{item}/lease` | Station | Under the fence. |
| `finishStationItem` | `PUT .../station-items/{item}/result` | Station | Once, under the fence. |
| `releaseStationItem` | `DELETE .../station-items/{item}/claim?fence` | Station | Under the fence. |
| `rotateStationKey` | `PUT .../station-key` | Station | The proof of the new key is in the `Station-Key-Proof` header, because the token binds the body and the proof signs the token. |

A route that accepts a Station's credential (`x-launchway-credential: station`) is in an Organization and names `stations.work`; the contract lint refuses a member's route that names it and a Station's route that names another. Such a route needs no header against forged requests (CSRF): a Station sends no cookie, and every request it makes is signed for itself. The claim is a `GET` because the stream class is, although it takes items for the Station. Fence conflicts, a finish with another result and an item that is not there or is another Organization's are one answer (409, `conflict`).

The claim stream opens a unit of work for each attempt to claim (`api.PartWork`) and holds none while it waits. Each `recheck-ms` the API asks the identity part again, through `StationStreamRechecker`, which reads the Station's row only (STN-30). A server that shuts down tells the stream to reconnect; the items a Station was sent and did not read return to the queue when their lease ends.

### Module work

A module reaches the queue only through `stations.Units`, which takes the module's unit of work and works on the kinds of item its manifest declares (`module.Manifest.Items`, each named with the module's name and a dot). The module queues an item in its unit (`EnqueueIn`) and records its own entry; the item becomes claimable when the unit commits, and its waiters are woken then. A Station reports the work to a route of the module, which reads the item under the Station's fence (`HeldIn`) or finishes it (`FinishIn`) in the same unit: the finish is exactly once, as the kernel's is, and writes no entry of the queue's. A member's route cancels a queued or leased item (`CancelIn`): the item becomes failed with the result code `canceled`, its fence grows, and its holder's next read, renewal or finish is refused. The lease that ends with no claim left fails the item as `lost` in the claim that finds it. A module that asks to hear of it names a job for the kind of item (`module.ItemKind.OnLost`): the kernel's hand-off job queues that job, in its own unit, with the kind, the subject, the attempts and the fence of the loss, and marks the item handed on, once (see [Lost items](#lost-items)).

### Lost items

The kernel's job `access.station-items-lost` runs for each Organization with a Station, every `DefaultItemsEvery` (a minute). Each run takes at most 100 items (the queue takes at most `MaxClaim` of them) that a claim failed as lost, of the kinds whose module names a lost job, and in the same transaction queues that job for each one and marks the item with `lost_notified_at`. An item that is marked is never taken again, and a transaction that rolls back marks none. The job of the module is an ordinary job of the module: it runs in the module's own unit of work and records its own entry. Its payload is versioned JSON (`v` is 1):

```json
{"v": 1, "kind": "ping.station_echo", "subject": "<the id of the module's row>", "attempt": 3, "fence": 4, "item": "<the id of the item>"}
```

`kind` is the kind of item, `subject` the id of the module's row the item is for, `attempt` the claims the item had, `fence` the fence the loss took and `item` the item's own id, which the module checks against the one its row names. A `code` of `station_revoked` is added when the loss is not a lease that ran out but the revocation of the Station that had begun the work. The hand-off records no entry: the module's job records what it does with the loss.

### Background jobs

Two kernel jobs keep the queue, each a schedule of its own for each Organization that has a Station:

| Job | Does | Period |
|---|---|---|
| `access.station-items-lost` | Hands lost items on to their modules' jobs (above). | `DefaultItemsEvery`, a minute |
| `access.station-items-sweep` | Removes finished items whose `finished_at` is older than `Retention`, at most `SweepBatch` a run, recording one entry of `access.station_items.swept` a run that removes any. | `DefaultItemsEvery`, a minute |

The schedule starts when a Station joins (the join subscribes the Organization to each job), as the sweep of claims does.

### Scale

A claim is one statement: two reads of the Station's row by its key, then an ordered range of the pool's partial index, bounded by the claim's size; it reads no row of another Organization or pool; it locks the items it takes and takes a shared lock on its own Station's row, which a revocation or a rotation of that Station waits for (STN-37) and which other claims do not conflict with. Finished items leave the index at once. They are to be removed after `Retention` by `Queue.Sweep`, at most `SweepBatch` a run, from the second partial index on `finished_at`; the kernel's sweep job removes them, once per period for each Organization that has a Station, at most `SweepBatch` a run (see [Background jobs](#background-jobs)). The last time a Station was seen is in a table of its own, written at most once a `SeenEvery`. Fairness between Organizations: a Station claims only its own Organization's rows, so one Organization's queue costs another's Stations nothing; the request limits of each Organization bound its claims. The claim rate measured with 3,000 Stations is in [Measured](#measured).

The table is not partitioned in this slice: its live part is the partial index, which holds only queued and leased rows. A known cost: an item no Station of its pool has the labels for stays at the head of its pool's index and is passed over by each claim of that pool.

### Measured

`BenchmarkThreeThousandStationsClaimAtOnce`: 3,000 joined Stations of one pool claim 30,000 items through one server's pool of 32 connections to the shared test database, one item to a transaction. On a 20-core workstation shared with other work (load average 15 to 19 during the run) it measured 8,578 claims a second for claims alone and 5,845 a second for a claim and its finish in one transaction; the job queue's own `BenchmarkBusyOrganization`, run in the same minute, gave 2,017 jobs a second. That is about 270 claims a second for each connection, so a server with the data layer's default pool of 10 connections serves about 2,700.

`BenchmarkAWaitingStationIsWokenByWorkQueued`: 3,000 Stations of one pool wait; 200 items are queued one at a time, each once the one before was claimed, and the time from each item's commit to its claim is measured. On the same server: 3.8 ms at the 50th percentile and 19.6 ms at the 99th. From another server (a second queue, registry, pool of connections and listener in the same process, so the signal goes through the database): 48.5 ms and 52.3 ms. Because each item is queued just after the claim of the one before, which follows a signal, each item waits nearly a whole period of the notifier; work that arrives at random waits half a period on average, and never more than one period and the signal's delivery. `BenchmarkEnqueueWithAndWithoutTheNotifier`: 32 writers, one item to a transaction, queued 7,794 to 8,298 items a second with no wake and 8,106 to 8,296 with the wake and the notifier running: the notifier does not slow the queuing, since it sends nothing inside a transaction.

An earlier form of the claim joined the Station's row to find its pool. The pool was then not a constant of the scan, so the planner could not read the pool's index in order and stop: with statistics it read the whole table and sorted it, and the claim also locked the Station's row. It measured under 500 claims a second. The claim now reads the Station's pool and labels once, before the scan, which is an ordered range of the pool's index that stops at the first rows it can lock.

## The Station program

The Station program is the customer-side program that the identity and the queue serve. Its code is in `station/` and its command in `cmd/station`: `station/state` keeps the identity on the machine, `station/client` makes each signed request as the server verifies it, and `station/agent` runs the loop that claims, renews and finishes items. It reads no environment variable and takes every setting as a flag. Its join code comes from a file only its owner can read, so it never shows in the process list.

The tree may import only the standard library, `github.com/google/uuid`, the signing package `kernel/access/stationkey` and the kernel's home packages for goroutines, time, waiting, HTTP and invariants. `TestEveryImportOfTheStationProgramIsAllowed` reads every file of the tree, and the rule `station-door` in `quality/rules.json` keeps nothing under `kernel/` or `modules/` from importing it. The program reaches one server: its connections go to loopback and private addresses only, and it never follows a redirect.

This version runs no work: it has no executor, so an item it claims is handed back. The guide [Run a Station](../../guide/run-a-station.md) shows the commands and the files the program keeps.

## Known limits

- A server whose clock differs from another's by more than `MaxSkew` is outside the guarantee of STN-36.
- An item no Station of its pool has the labels for stays at the head of its pool's index and is passed over by each claim.
- A lost item is handed to its module only when the module names a job for its kind (`OnLost`). A lost item of a kind with no such job stays lost with no word to anyone.
- An Organization that had a Station join before these two jobs existed runs them only after a Station of it joins again, because a join starts each Organization's schedule.
- The commit-time check does not refuse a module's unit that changes a queue item and records nothing, because the queue's table is bookkeeping; a module's own operations must record their entry, and each module's tests check it.

## Settings

| Setting | Default | Meaning |
|---|---|---|
| `JoinCodeLife`, `MaxJoinCodeLife` | 1 hour, 7 days | A join code's life when none is given, and the longest allowed. |
| `MaxJoinUses` | 1,000 | The most Stations one code may join. |
| `AssertionLife`, `MaxSkew` | 60 seconds, 2 minutes | The longest an assertion is valid; how far a Station's clock may be off. |
| `ReplayMemory` | 1,048,576 | Assertion ids a server remembers; full of live ids, it refuses new assertions. |
| `ReplayShare` | 65,536 | Assertion ids one Station or one replica may have in that memory; one that reaches it is refused alone. A server keeps one memory for Stations and one for replicas. |
| `Lease`, `MaxClaim`, `MaxAttempts` | 90 seconds, 32, 3 | A claim's lease; the most items one claim takes; the claims an item may have. |
| `Retention`, `SweepBatch`, `SeenEvery` | 7 days, 500, 1 minute | How long a finished item is kept; the most removed a run; how often the time seen is written. |
| `MaxWait`, `Hops`, `Scan`, `SweepEvery` | 30 seconds, 3, 64, 2 seconds | The waiting registry. |
| `Every`, `MaxPools`, `MaxWake` | 50 ms, 1,024, 64 | The notifier: how often it signals, the most pools a period, the most waiters one signal heard wakes. |

## Bookkeeping

A unit of work that changes a walled table must record an entry, or the table must be declared bookkeeping. `kernel.station_seen` and `kernel.station_items` are declared, because a claim recorded in the ledger would write an entry for each claim of each Station, thousands a second. The declaration is for the whole table, so the queue's code records every write of it other than a claim and a renewal, and STN-27 pins that.

`kernel.station_claim_assertions` is declared too, because the sweep removes its rows in a unit of work and a row of it records that a request was seen, not a change.

## Isolation limits of a step's container (open items)

The container executor runs a step with no privileges, but three limits are known and not yet closed. They are listed so that nobody reads the sandbox as stronger than it is.

**SELinux labelling is turned off for the step's container** (`label=disable`), so the workspace can be read on a system that labels home directories. On a host where SELinux separates containers from each other and from the host, a step therefore gets none of that separation. The fix is to label the workspace for the container (a private label on the mount) and keep the separation on; it is planned, not built.

**A step's container is on the runtime's bridge network, which can reach the Station's local network.** A step can open connections to any address the host can route to, including machines on the same LAN that the Station's own egress rules would refuse. The fix is a network of its own with the addresses of the local network blocked, or no network for steps that declare none; it is planned, not built.

**A step's secrets are given to the container as environment variables, so they are visible to anyone who can inspect the container through the runtime's API** while the step runs, and to a process of the step that reads its own environment. The output is masked, but the environment is not. The fix is to hand secrets to the step through a file in memory that only the step's user reads, deleted when the step ends; it is planned, not built.

