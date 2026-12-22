---
title: "Servers and saturation: internals"
level: internals
status: exists
question: "How do servers share the Round, and what happens when one stops?"
---

# Servers and saturation: internals

**Question.** How do servers share the Round, and what happens when one stops?

**Up:** [Job queue](../../architecture/jobs/index.md)  
**Down:** [Failure, schedules and singletons](failure-schedules-singletons.md) · [Jobs API](../../reference/jobs-api.md)

## Code map

| Code | Holds |
|---|---|
| `kernel/jobs/operate/peers.go` | `forgetServersAfter`, `refreshPeers`, `unsaturated`, `forgetServer` |
| `kernel/jobs/operate/server.go` | `saturationSamples`, `Running.saturated`, `watch`, `Stop` |
| `kernel/jobs/operate/claim.go` | `useShare`, `share.buckets`, `nextBatch`, `stealEvery` |
| `kernel/jobs/claimqueries` | `RegisterServer`, `LiveServers`, `ForgetServer`, `ForgetStaleServers`, `CountServers` |

## Algorithm

The table `kernel.job_servers` has one row for each server: `id`, `name` (unique, 1 to 200 characters), `seen_at`, `is_saturated` and `has`, the numbers of what the server has of what kinds need (null for a server of an older build, which does not say). The name is `Config.Server`, or a unique name when it is empty.

The task `watch` runs each `Tick` (1 s). Every `PeerEvery / Tick` ticks (5 s by default) except tick 0, it takes one saturation sample and calls `refreshPeers` with the result.

1. `Running.saturated` takes a sample. If the reserved slots are at least `Concurrency`, it counts a full sample and resets the free count; otherwise the reverse. After `saturationSamples` (2) full samples in a row the server is saturated. After 2 free samples in a row it is not.
2. `refreshPeers` opens one global transaction and runs `RegisterServer` (an upsert by name that writes `seen_at` and `is_saturated`), `ForgetStaleServers` (deletes rows older than `forgetServersAfter × PeerEvery`, 10 periods) and `LiveServers` (rows seen within `3 × PeerEvery`).
3. `unsaturated` removes saturated names. When every live server is saturated, all of them stay.
4. The rank is the index of this server's name in the sorted list. `useShare(rank, n)` sets the part. A server whose name is not in the list takes the part 0 of 1, which is the whole Round.
5. A batch reads the part: the Organizations whose bucket modulo `n` is the rank. If the part is empty, the batch falls back to the whole Round. Every fourth batch (`stealEvery`) reads the whole Round from a random cursor when `n > 1`.
6. `useNeedShare` sets a second part among the live unsaturated servers that have something this one has, for the Organizations whose jobs need it (see [What a server has](../../architecture/jobs/fairness.md#what-a-server-has)).
7. Wake tasks, fold tasks and the walks of old wakes use the same part for the buckets they read.
8. `Stop` stops claims, waits for the tasks until its context ends, cancels the rest, and calls `forgetServer`, which deletes the row so the others take the part at their next refresh.

## State machine

```mermaid
%% alt: State diagram of the row of a server. A server registers and is live. It is left out of the parts when it is saturated. A live server that stops refreshing is left out of the parts at most four periods after its last refresh and its row is removed after ten. A clean stop removes the row at once.
stateDiagram-v2
  [*] --> live: "RegisterServer"
  live --> saturated: "2 samples: every worker busy"
  saturated --> live: "2 samples: a worker free"
  live --> silent: "no refresh for 3 x PeerEvery"
  saturated --> silent: "no refresh for 3 x PeerEvery"
  silent --> live: "refresh"
  silent --> [*]: "ForgetStaleServers at 10 x PeerEvery"
  live --> [*]: "ForgetServer on Stop"
```

*Figure: A server is in the parts while it is live and not saturated, and its row is removed when it stops cleanly or is 10 periods old.*

## Transactions and locks

Each statement runs in the global transaction of one refresh, at the isolation read committed.

| Statement | Lock | Who else may hold it | When held | Index |
|---|---|---|---|---|
| `RegisterServer` | the server's own row, upsert by `name` | None; one row, one writer | Not applicable | `job_servers_name_key` |
| `ForgetStaleServers` | the rows it deletes | Another server running the same delete | The second delete waits for the first transaction, which is one refresh | `job_servers_seen_at_idx` |
| `LiveServers` | none | None | Not applicable | `job_servers_seen_at_idx` |
| `ForgetServer` | the server's own row | None | Not applicable | `job_servers_name_key` |

One refresh is one transaction, so a server never sees a half-written list. A row has one writer.

## Concurrent cases

```mermaid
%% alt: Sequence diagram. Servers A, B and C refresh. Server C is killed and stops refreshing. At most four periods after its last refresh the other servers read a list without C and take its part of the Round. Wakes of C's buckets older than four polls are applied by any server in the meantime. After ten periods A removes C's row.
sequenceDiagram
  participant A as Server A
  participant DB as PostgreSQL
  participant B as Server B
  participant C as Server C
  A->>DB: "refresh: live A, B, C"
  C-xDB: "killed: no more refreshes"
  B->>DB: "stale wakes of C's buckets, older than 4 polls: applied"
  A->>DB: "refresh at 3 periods: live A, B"
  B->>DB: "refresh at 3 periods: live A, B"
  A->>A: "useShare(0, 2)"
  B->>B: "useShare(1, 2)"
  A->>DB: "refresh at 10 periods: ForgetStaleServers removes C"
```

*Figure: A killed server's part is taken by the others at most four periods after its last refresh, and its wakes are applied meanwhile by the rule for old wakes.*

- A killed server leaves its leases. They end after `Lease`, and the next visit of each Organization expires them (LEASE-4).
- While the number of servers changes, two servers may briefly visit the same Organization. The Round row lock (`LockOrganization`) makes the visits exclusive, so the overlap costs a skipped visit and no correctness.
- A server that is not registered, or whose row is old, reads the whole Round. This costs collisions and not jobs.
- A saturated server is not in the list of unsaturated names, so it reads the whole Round as part 0 of 1 and still visits what its free workers can take. The row lock keeps its visits exclusive with those of the others.

## Complexity and scale

| Quantity | Bound | Constant |
|---|---|---|
| Rows written by a server for peers | 1 each `PeerEvery` | `DefaultPeerEvery` 5 s |
| Rows in `kernel.job_servers` | servers seen in the last `10 × PeerEvery` | `forgetServersAfter` |
| Parts | one for each live unsaturated server, 16 buckets | `bucketCount` |
| Steal | one batch in 4 | `stealEvery` |
| Time to leave a saturated server's part | two samples and one refresh; derived, not asserted in seconds | `saturationSamples`, `PeerEvery` |
| Time to leave a silent server's part | at most `4 × PeerEvery` after its last refresh (the live window and the next refresh of the others); derived, not asserted in seconds | `LiveServers` window |
| Time to remove a silent server's row | `10 × PeerEvery` | `forgetServersAfter` |

`TestTenThousandReadyOrganizationsOfASaturatedServerAreServedAtTheIdleServersOrdinaryRate` asserts that the idle server needs at most `ready / 8 + 5` batches for 10,000 ready Organizations in a saturated server's part. The bound is in batches, so it is the same for one Organization and for a million. The test of many servers is described in [Claim path](claim-path.md#complexity-and-scale) and [Fairness](../../architecture/jobs/fairness.md#invariants).

## Constants

| Constant | Value | Unit | File |
|---|---|---|---|
| `DefaultPeerEvery` | 5 | s | `queue.go` |
| `forgetServersAfter` | 10 | periods of `PeerEvery` | `peers.go` |
| live window | 3 | periods of `PeerEvery` | `peers.go` |
| `saturationSamples` | 2 | samples | `server.go` |
| `stealEvery` | 4 | batches | `claim.go` |
| `bucketCount` | 16 | buckets | `claim.go` |
| `Tick` | 1 | s | `Config` |

## Errors

| Error | Handling | Caller action |
|---|---|---|
| A refresh fails | The observer's `Error("servers", err)` is called. The server keeps its last part and tries again at the next period. | Alert on a run of failures. No action for one. |
| `forgetServer` fails on `Stop` | `Error("forget server", err)` is called. The row ages out at `10 × PeerEvery`. | None. |
| A name longer than 200 characters or empty | The check constraint on `job_servers.name` refuses the row. | Give the server a name of 1 to 200 characters. |

## Tests

| Test | Kind | Proves |
|---|---|---|
| `TestAServerIsSaturatedAfterTwoFullSamplesAndFreeAfterTwoFreeOnes` | Integration | Two samples in each direction. |
| `TestTheRoundIsSharedByTheServersThatAreNotSaturated` | Integration | Saturated servers are left out of the parts. |
| `TestTenThousandReadyOrganizationsOfASaturatedServerAreServedAtTheIdleServersOrdinaryRate` | Scale | At most `ready / 8 + 5` batches. |
| `TestAnOrganizationReadyInThePartOfABusyServerIsVisitedByAnotherWithinAFewBatches` | Integration | Four batches with two Organizations ready. |
| `TestTheRowsOfKilledServersAreRemovedByTheServersThatLive` | Integration | Four rows stay at 9 periods and one stays after 11. |
| `TestRandomRequestsServersKilledFoldsAndSuspensionsLoseNoJobAndLeaveTheCountsExact` | Soak | Killed servers lose no job. |
