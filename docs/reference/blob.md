---
title: "Blob storage reference"
level: reference
status: exists
question: "Which kinds, defaults, errors, ledger entries and jobs does blob storage define?"
---

# Blob storage reference

**Question.** Which kinds, defaults, errors, ledger entries and jobs does blob storage define?

**Up:** [Blob storage mechanisms](../internals/blob/index.md) · [Reference](index.md)

Tables for `kernel/blob`. The reasons are in [Blob storage](../architecture/blob/index.md); the mechanisms are in [Blob storage mechanisms](../internals/blob/index.md).

## Kinds

Every kind is customer content and is sealed. The numbers are the defaults of `DefaultKinds` in `kernel/blob/kinds.go`.

| Kind | Lifetime | Counted from | Undo window |
|---|---|---|---|
| `artifact` | 90 days | creation | 7 days |
| `cache` | 7 days | last use | 1 hour |
| `image-layer` | until deleted | | 7 days |
| `log` | 90 days | creation | 1 hour |
| `package` | until deleted | | 7 days |
| `source` | until deleted | | 7 days |

An Organization changes the lifetime and the undo window of one kind with `Placement.LifetimeDays` and `Placement.Undo`: a lifetime of 0 to 36,500 days, an undo window of 1 minute to 365 days.

## Defaults

| Setting | Default | Source |
|---|---|---|
| `CompletePerGiB` | 30 seconds for each GiB of an object, added to `StoreTimeout` for its completion | `DefaultCompletePerGiB` in `kernel/blob/config.go` |
| `ErasureDeadline` | 30 days; must exceed the erasure fence | `DefaultErasureDeadline` in `kernel/blob/config.go` |
| Erasure fence | 8 hours 40 minutes: the longest of `MaxGrantTTL` plus `PartTimeout`, `Grow.CacheTTL` plus `PartTimeout`, and the completion of a `MaxObjectSize` object, and seven minutes for the clocks (`MaxStoreSkew` and one minute); not set, derived; judged by the database's clock | `Service.ErasureFence` in `kernel/blob/service.go` |
| `Grow.CacheEntries` | 10,000 growing objects a server keeps in memory | `DefaultGrowCacheEntries` in `kernel/blob/config.go` |
| `Grow.CacheEntriesPerOrg` | 1,000 of them for one Organization, at most `Grow.CacheEntries` | `DefaultGrowCacheEntriesPerOrg` in `kernel/blob/config.go` |
| `Grow.CacheTTL` | 1 minute, at most `MaxGrantTTL` and at most the key service's `ShredBound`; part of the erasure fence | `DefaultGrowCacheTTL` in `kernel/blob/config.go` |
| `Grow.ComposeGrace` | 10 minutes | `DefaultComposeGrace` in `kernel/blob/config.go` |
| `Grow.ComposeTimeout` | 1 hour, at most the longest a job may run | `DefaultComposeTimeout` in `kernel/blob/config.go` |
| `Grow.FollowRecheck` | 2 seconds | `DefaultFollowRecheck` in `kernel/blob/config.go` |
| `Grow.IdleAfter` | 24 hours | `DefaultIdleAfter` in `kernel/blob/config.go` |
| `Grow.LeaseTTL` | 2 minutes | `DefaultLeaseTTL` in `kernel/blob/config.go` |
| `Grow.MaxSegments` | 100,000 | `DefaultMaxSegments` in `kernel/blob/config.go` |
| `Grow.MaxSegmentSize` | `MaxHostedPartSize` | `kernel/blob/config.go` |
| `Grow.ReadPage` | 200 segment rows a read of the index gives | `DefaultGrowReadPage` in `kernel/blob/config.go` |
| `Grow.RemoveTimeout` | 10 minutes, at most the longest a job may run | `DefaultGrowRemoveTimeout` in `kernel/blob/config.go` |
| `Grow.ReserveStep` | 8 MiB | `DefaultReserveStep` in `kernel/blob/config.go` |
| `WriterConfig.FlushInterval` | 5 seconds | `DefaultFlushInterval` in `kernel/blob/growwriter.go` |
| `WriterConfig.PartSize` | 1 MiB, at most `Grow.MaxSegmentSize` | `DefaultWriterPartSize` in `kernel/blob/growwriter.go` |
| `GrantTTL` | 5 minutes, at most 1 hour | `DefaultGrantTTL`, `MaxGrantTTL` in `kernel/blob/config.go` |
| `MaxBufferedBytes` | 256 MiB | `DefaultMaxBufferedBytes` in `kernel/blob/config.go` |
| `MaxHostedPartSize` | 16 MiB | `DefaultMaxHostedPartSize` in `kernel/blob/config.go` |
| `MaxObjectSize` | 1 TiB | `DefaultMaxObjectSize` in `kernel/blob/config.go` |
| `MaxObjectsPerOrg` | 10,000,000 | `DefaultMaxObjects` in `kernel/blob/config.go` |
| `MaxPartSize` | 256 MiB | `DefaultMaxPartSize` in `kernel/blob/config.go` |
| `PartTimeout` | 10 minutes | `DefaultPartTimeout` in `kernel/blob/config.go` |
| `PartSize` | 8 MiB | `DefaultPartSize` in `kernel/blob/layout.go` |
| `ReconcileInterval` | 24 hours | `DefaultReconcileInterval` in `kernel/blob/config.go` |
| `ReconcileMinAge` | 2 hours | `DefaultReconcileMinAge` in `kernel/blob/config.go` |
| `SessionTTL` | 24 hours, at most 7 days | `DefaultSessionTTL`, `MaxSessionTTL` in `kernel/blob/config.go` |
| `StoreTimeout` | 30 seconds | `DefaultStoreTimeout` in `kernel/blob/config.go` |
| `SweepInterval` | 1 hour, from 1 minute to 12 hours | `DefaultSweepInterval`, `MaxSweepInterval` in `kernel/blob/config.go` |

## Errors

| Error | Raised when | Source |
|---|---|---|
| `ErrFenced` | The lease of a growing object is another writer's, or a lease that still runs was asked for. | `kernel/blob/grow.go` |
| `ErrForbiddenStore` | The placement does not allow the store, or the store is dedicated to another Organization. | `kernel/blob/errors.go` |
| `ErrHeld` | The object is on a hold. | `kernel/blob/errors.go` |
| `ErrIncomplete` | An upload is not complete. | `kernel/blob/errors.go` |
| `ErrIntegrity` | Bytes do not match their digest, or a sealed object does not open. | `kernel/blob/errors.go` |
| `ErrNotAtEnd`, `*OffsetError` | A part of a growing object does not start where it ends; `Received` says where it does. | `kernel/blob/grow.go` |
| `ErrNotGrowing` | An append to a growing object that was committed or abandoned. | `kernel/blob/grow.go` |
| `ErrNoAudit` | The ledger entry of a change could not be written; the change did not happen. | `kernel/blob/errors.go` |
| `ErrNoKeys` | A kind that must be sealed is used with no key service. | `kernel/blob/errors.go` |
| `ErrNotPlatform` | A platform hold was placed or lifted outside the platform's door. | `kernel/blob/errors.go` |
| `ErrOrganizationHeld` | An active hold refuses the deletion of the Organization. | `kernel/blob/errors.go` |
| `ErrQuarantined` | The object is set apart after a digest that did not match, or a growing object that can never be made an object. | `kernel/blob/errors.go` |
| `ErrQuotaExceeded` | The Organization's limit is used up. | `kernel/blob/errors.go` |
| `ErrStoreNotUsable` | A store failed its self-check or was not checked. | `kernel/blob/storecheck.go` |
| `ErrSuspended` | A platform hold makes the Organization read-only. | `kernel/blob/errors.go` |

## Ledger entries

Each change of state is an entry in the ledger of the Organization, written in the transaction of the change; an append to a growing object is not (see [Growing objects](../architecture/blob/growing.md#invariants)). The kinds are declared by `DeclareKinds` in `kernel/blob/audit.go`; the facts are ids, sizes, names from code and states, never content or anything a customer named.

| Kind | Recorded when |
|---|---|
| `blob.session.created` | An upload began and took its room from the quota. |
| `blob.upload.started` | The store was asked to take the parts of an upload. |
| `blob.part.recorded` | A part was received and its checksum recorded. |
| `blob.object.committed` | An upload was completed and its object made. |
| `blob.session.closing` | An upload was abandoned, by its uploader or because its time ran out. |
| `blob.session.closed` | An abandoned upload was removed from its store and its room given back. |
| `blob.session.purged` | The record of a finished upload was removed. |
| `blob.quota.created` | The quota of the Organization's storage was set up. |
| `blob.object.linked` | A record began to refer to an object. |
| `blob.object.unlinked` | A record stopped referring to an object. |
| `blob.object.tombstoned` | An object was deleted and can be taken back until its undo window ends. |
| `blob.object.removed` | The bytes of a deleted object were removed. |
| `blob.object.expired` | An object's lifetime ended. |
| `blob.object.restored` | A deleted object was taken back. |
| `blob.object.verified` | A declared digest was checked and was right. |
| `blob.object.quarantined` | An object's content was not the digest declared, or a growing object could not be made from its parts. |
| `blob.object.released` | A quarantined object was read again, found sound and put back. |
| `blob.hold.placed` | A customer hold was placed. |
| `blob.hold.released` | A customer hold was lifted. |
| `blob.platform_hold.placed` | A platform hold suspended the Organization. |
| `blob.platform_hold.released` | A platform hold was lifted. |
| `blob.placement.set` | The store and the policy of a kind were set. |
| `blob.url.issued` | A signed address was issued for one request to a store. |
| `blob.orphan.removed` | Bytes no record named were removed by the reconciliation. |
| `blob.growing.started` | An object that is written in parts while it is read began, and took its first room from the quota. |
| `blob.growing.lease_taken` | Another writer took over an object that is written in parts; the last writer can no longer add to it. |
| `blob.growing.committed` | An object that was written in parts was given its final size; nothing more is added to it. |
| `blob.growing.composed` | An object that was written in parts was made an ordinary object. |
| `blob.growing.abandoned` | An object that was written in parts was given up, by its writer or because nobody wrote to it for too long. |
| `blob.growing.removed` | The parts of an object that was written in parts were removed from its store. |

The erasure of a deleted Organization's bytes writes no entry: the Organization's ledger is erased with it. An erasure past its deadline is a warning to `Config.Logger`; the destruction of its keys is the key service's to record.

## Jobs

| Job | Triggered by | Source |
|---|---|---|
| `blob.collect` | A released reference. | `kernel/blob/jobs.go` |
| `blob.compose` | The commit of a growing object; the sweep for one whose job was lost. | `kernel/blob/jobs.go` |
| `blob.expire` | The end of a session. | `kernel/blob/jobs.go` |
| `blob.fold` | A change of the quota. | `kernel/blob/jobs.go` |
| `blob.growing.remove` | A composed growing object, `Grow.ComposeGrace` after it was made. | `kernel/blob/jobs.go` |
| `blob.reconcile` | Each Organization, every `ReconcileInterval`. | `kernel/blob/jobs.go` |
| `blob.recheck` | The end of a session. | `kernel/blob/jobs.go` |
| `blob.release` | An hour after a quarantine, then daily while it lasts; the sweep asks again for one whose job was lost. | `kernel/blob/jobs.go` |
| `blob.remove` | A tombstone, at the end of its undo window. | `kernel/blob/jobs.go` |
| `blob.sweep` | Each Organization, every `SweepInterval`. | `kernel/blob/jobs.go` |
| `blob.verify` | The commit of an object with an asserted digest. | `kernel/blob/jobs.go` |

## Test settings

| Variable | Meaning | Source |
|---|---|---|
| `LAUNCHWAY_TEST_S3` | An S3-compatible service and bucket for `TestTheStoreKeepsTheRulesOfARealService`, as `https://KEY:SECRET@host[:port]/bucket[?region=REGION&style=virtual]`. Unset: the test runs against the in-process fake. | `EnvS3` in `internal/testlib/s3.go` |
| `LAUNCHWAY_TEST_S3_REQUIRED` | `1` makes the test fail when `LAUNCHWAY_TEST_S3` is not set. The `real-store` gate fails without a service unless this is `0`, which shows it as skipped. | `EnvS3Required` in `internal/testlib/s3.go` |
