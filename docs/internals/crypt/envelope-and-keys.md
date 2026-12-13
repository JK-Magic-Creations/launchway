---
title: "Envelope and keys"
level: internals
status: exists
question: "How is a value sealed, how are keys stored and cached, and what does each lifecycle call do?"
---

# Envelope and keys

**Question.** How is a value sealed, how are keys stored and cached, and what does each lifecycle call do?

**Up:** [Encryption at rest](../../architecture/crypt/index.md)  
**Down:** [Data inventory](../../reference/data-inventory.md)

## Code map

| Path | What it holds |
|---|---|
| `kernel/crypt/envelope.go` | The format, `Sealed`, `Wrapped`, `sealBytes`, `openBytes`, `messageKey`. |
| `kernel/crypt/binding.go` | `Column`, `SealedColumn`, `BlindColumn`, the associated data, and the scanner `identifier` that checks a table or column name. |
| `kernel/crypt/service.go` | `New`, `Seal`, `Open`, `Blind`, `BlindCandidates`, `Warm`. |
| `kernel/crypt/object.go` | `ObjectKey`, `ObjectKeyOfVersion`, `DeriveObjectKey`: the keys of objects too large for a column. |
| `kernel/crypt/lifecycle.go` | `Provision`, `Rotate`, `Rewrap`, `Shred`. |
| `kernel/crypt/cache.go` | The cache, tombstones, flights and expiry. |
| `kernel/crypt/keyring.go` | The local `KeyProvider`. |
| `kernel/crypt/participant.go` | The participant of an Organization's deletion. |
| `kernel/crypt/keystore` | `Store`: the statements on `kernel.org_keys`. |
| `kernel/profile` | The sealed display name. |

## The envelope

Version 1, in bytes:

| Offset | Length | What |
|---|---|---|
| 0 | 1 | Version of the format: 1. |
| 1 | 1 | Algorithm: 1. |
| 2 | 4 | Version of the Organization's data key, big endian. |
| 6 | 24 | Salt, random for each value. |
| 30 | 16 | Key commitment. |
| 46 | n + 16 | AES-256-GCM ciphertext and tag. |

The shortest envelope is `MinSealedBytes` (62, for an empty value) and a value may be at most `MaxPlaintext` (4 MiB); more belongs in a blob store. The migration check requires each sealed column to carry `CHECK (octet_length(c) >= 62 AND get_byte(c, 0) = 1)`, so the database refuses a plain `INSERT` of short text. A CHECK cannot tell an envelope from other bytes of that shape; opening does.

### The cipher and the nonce

One HKDF-SHA256 derivation (`messageKey`), with the salt as its salt and the header in its info, gives 60 bytes: the 32-byte AES key, 16 bytes of **key commitment** and the 12-byte GCM nonce. The commitment is stored in the envelope and compared in constant time on opening. The nonce is derived, not drawn: every key is used for one message, because the 192-bit salt is random for each value. A key is never used with two nonces and there is no count of messages to bound. The associated data is the header and the binding: the label `launchway/crypt/v1/value`, the Organization, table, column and row, each length-prefixed so that no two bindings have the same bytes. A wrapped key is bound to the Organization, the purpose and the key version.

### Blind indexes

A **blind index** is an HMAC-SHA256 of the value under the Organization's index key, stored in a `_bidx` column as one version byte and 32 bytes of MAC. `BlindCandidates` gives one value for each live version of the index key, so a lookup during a rotation is `WHERE x_bidx = ANY(@candidates)`. It leaks equality of values in one column of one Organization and nothing else. Prefix, range and substring search are not offered.

### Object keys

A value larger than `MaxPlaintext` is an object of blob storage, sealed in chunks by `kernel/blob`. Its key is derived here, so the data key never leaves the part. `deriveObjectKey` runs HKDF-SHA256 twice over the root key with no salt: once with the info `launchway/crypt/v1/object-key` and the binding, for the 32-byte AES-256-GCM key, and once with `launchway/crypt/v1/object-commitment` and the binding, for the 32-byte commitment (`ObjectCommitLen`). The root is the Organization's active data key (`ObjectKey`), the data key of the version the object names (`ObjectKeyOfVersion`, which is `ErrDestroyed` after a shred), or a 32-byte root a customer holds (`DeriveObjectKey`, version 0). The binding is 1 to 1,024 bytes; blob storage passes the Organization, the object and the kind. `ObjectKey` hands out the cipher, the commitment and the version, never key bytes. The nonces under the key are the caller's: blob storage uses a counter of chunks.

## Keys

`KeyProvider` has `Wrap(ctx, ref, dataKey, bound)` and `Unwrap(ctx, ref, wrapped, bound)`. An implementation authenticates (only the bytes `Wrap` made unwrap, only with the same `bound`), keeps, logs and returns no key, reports `ErrUnknownRef`, `ErrKeyRevoked` or `ErrKeyUnavailable`, and is safe for concurrent use. `Keyring` is the local provider: key-encryption keys loaded from a file that only its owner can read (`LoadKeyring`, mode 0600), an all-zero key refused, and `Revoke` for a reference. A `RefPolicy` says which reference holds an Organization's keys, so each customer can bring one.

The wrapped keys are in `kernel.org_keys`, one row for each Organization, purpose (`data` or `index`) and version. The table is class `secret`, and its `key_wrapped` column is the one column of kind `wrapped` the migration check allows (the table is pinned in `quality/rules.json`, `wrapped_key_tables`).

## Algorithm

1. `Provision` reads the keys in a read-only `tenancy.InOrg` transaction. When there are none it makes a data key and an index key, wraps each with `providerWrap` with no transaction open, and inserts them in a second transaction that re-reads and refuses with `ErrConflict` when another server got there first.
2. `Rotate` does the same for a new version: it retires the active key of a purpose and inserts the next version. Old values open with the version the envelope names.
3. `Rewrap` unwraps every key and wraps it under a new reference with no transaction open, then replaces the wrapped bytes in a second transaction that checks they did not change.
4. `Shred` calls `store.Destroy` (the wrapped bytes become null and the state `destroyed`) and then `cache.bury`.
5. `Participant().Erase` does the same destruction through `Erasure.InOrg`, as the first step of the deletion of an Organization. The participant is a `tenancy.First`, so a cell that lists it anywhere but first is refused when it is made.

`Provision`, `Rotate`, `Rewrap` and `Shred` open their own transactions and refuse inside one with `tenancy.ErrNested`.

## The cache

Each process caches an Organization's unwrapped keys in a least-recently-used set of `CacheOrgs`, for `CacheTTL` by the injected clock, and each entry ends up to a tenth earlier by a random amount (`cache.jitter`) so refreshes spread out. The entry's time is taken before the read of the store (`load`), so the entry ends at most `CacheTTL` after anything the read could have missed. A read of the store for an Organization is shared by all callers at once (`flight`), and an unwrap of one key is shared by an entry's mutex. Each unwrapped key (`heldKey`) carries the time it may be used until: its unwrap plus `CacheTTL`. A refresh keeps the unwrapped keys whose wrapped bytes did not change and whose time is not up (`put`); after that time `keyOf` misses and the key service is asked again, which is how a revocation, which changes no row, reaches a process that keeps the Organization warm. A value that names a version the cache does not hold reloads the Organization at most once for each `minRefresh`; inside that second it is `ErrStale`, and after a reload that still lacks it, `ErrNoKey`. One caller at a time unwraps for an Organization (a one-place channel, `unwrapping`); another waits at most `ProviderTimeout`, or until its context ends, and then gives up. `Warm` unwraps only the active key of each purpose, and reads and unwraps again when less than half a TTL is left (`cache.margin`); `IsWarm` is true only while that much is left.

`load` reads the store only when `tenancy.ReadsCommitted` says the caller's transaction is at READ COMMITTED, where the statement sees every change committed before it began. In a REPEATABLE READ or SERIALIZABLE transaction it returns `ErrSnapshot`, since that snapshot may be older than a shred.

`cache.bury` records the Organization in a tombstone set; `put` and `isDead` consult it, so a transaction that read live key rows before the shred cannot refill the cache, and every call that begins after `bury` fails with `ErrDestroyed`. A call that already held the entry when `bury` ran may finish: `unwrapped` can still ask the key service for a key of that entry (it is not kept, because `remember` keeps keys only in the Organization's current entry). `Forget` drops an Organization's keys from memory and does not undo a shred.

## Transactions and locks

| Step | Transaction | Lock | Behavior when held |
|---|---|---|---|
| `Seal`, `Open` with keys cached | The caller's | None | None |
| `Seal`, `Open` with keys not cached | The caller's, at READ COMMITTED only | Read of `kernel.org_keys` rows of the bound Organization | The unwrap runs in the caller's transaction, bounded by `ProviderTimeout`; `Warm` does it before one opens; another isolation level gets `ErrSnapshot` |
| `Provision`, `Rotate`, `Rewrap` read | Own, read-only | None | |
| `Provision`, `Rotate`, `Rewrap` write | Own | Rows of the Organization's keys | A concurrent change gives `ErrConflict` |
| `Shred`, `Participant.Erase` | Own, bound to the Organization | Row writes of its keys | A trigger refuses a later write to a destroyed row |

## Concurrent cases

```mermaid
%% alt: Sequence of a transaction that started before a shred. Transaction T reads the key rows. Shred destroys them and buries the Organization. T then tries to put the keys it read into the cache and is refused because the Organization is buried.
sequenceDiagram
  participant T as transaction T
  participant S as Shred
  participant C as cache
  T->>C: miss, read key rows (snapshot)
  S->>C: bury(org) after destroying the rows
  T->>C: put(org, live keys)
  C-->>T: refused, ErrDestroyed
```

*Figure: a transaction whose snapshot predates a shred cannot put its keys back, because the cache refuses a buried Organization.*

Two lifecycle calls on one Organization at once: the write transaction of the second finds the keys changed and returns `ErrConflict`, and writes nothing (`TestAtMostOneOfManyRotationsAtOnceMakesEachVersion`).

## Complexity and scale

A read of the keys of one Organization is one indexed range read of at most `MaxKeys` rows on `org_keys_pkey` (`TestReadingKeysUsesTheIndexWithManyOrganizations`, 4,000 Organizations). Sealing or opening with warm keys makes no statement. The checking of a column name is a hand-written scanner with no allocation (`BenchmarkSealedColumn`). `BenchmarkSealAndOpen64Bytes` measures one seal and one open.

## Constants

| Constant | File | Meaning |
|---|---|---|
| `MinSealedBytes`, `MaxPlaintext` | `envelope.go` | 62 and 4 MiB |
| `MaxKeys` | `keys.go` | 200 keys of one Organization |
| `DefaultCacheOrgs`, `DefaultCacheTTL`, `DefaultProviderTimeout` | `service.go` | 10,000; 5 minutes; 10 seconds |
| `minRefresh` | `cache.go` | One reload for an unknown version each second |

## Errors

| Value | Raised when | What the caller does |
|---|---|---|
| `ErrMalformed` | Bytes are not an envelope shape | Treat the row as damaged |
| `ErrCannotOpen` | The value is not for this Organization, column and row, or was changed | Do not retry |
| `ErrNoKey` | The Organization has no such key or version | `Provision` first |
| `ErrDestroyed` | The keys were shredded | Stop; the data is gone |
| `ErrKeyUnavailable`, `ErrKeyRevoked`, `ErrUnknownRef` | The key service failed, revoked or does not know the reference | Retry later; revoked is final |
| `ErrConflict` | Another server changed the keys during the call | Try again |
| `ErrStale` | A value names a key version this process has not read, and its keys were read less than a second ago | Try again a moment later |
| `ErrKeyRefused` | The key service would not unwrap a stored key (other material under the reference, changed wrapped bytes) | Fix the key service; the value is not at fault |
| `ErrSnapshot` | The keys are not in memory and the transaction keeps one snapshot | `Warm` before the transaction, or work at READ COMMITTED |
| `ErrTooLarge` | The value is over `MaxPlaintext` | Use a blob store |
| `tenancy.ErrNested` | A lifecycle call inside a transaction | Call it outside |

## Tests

| File | What it proves | Kind |
|---|---|---|
| `kernel/crypt/envelope_test.go` | The pinned vector, the binding, the parser, the mutation run, the identifier scanner, the benchmarks | Unit, fuzz, benchmark |
| `kernel/crypt/keyring_test.go` | The provider guarantees | Unit |
| `kernel/crypt/service_test.go` | The lifecycle, the cache, the races, shred and deletion across two services | Integration against PostgreSQL |
| `kernel/crypt/keystore/keystore_test.go` | The statements, the plan, the destroyed trigger | Integration against PostgreSQL |
| `kernel/profile/profile_test.go` | The sealed display name and its deletion | Integration against PostgreSQL |
