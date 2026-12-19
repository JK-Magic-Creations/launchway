---
title: "Encryption at rest"
level: architecture
status: exists
question: "How does the platform seal stored values under a key of each Organization, and what does that promise?"
---

# Encryption at rest

**Question.** How does the platform seal stored values under a key of each Organization, and what does that promise?

**Up:** [Encryption at rest](../../concepts/encryption-at-rest.md)  
**Down:** [Envelope and keys](../../internals/crypt/envelope-and-keys.md) · [Data classification](../classification/index.md) · [Data inventory](../../reference/data-inventory.md)

## Problem and scope

A copy of the database must not show a password, a token or a customer's content. The scope is `kernel/crypt` (the key service, the envelope, the local `Keyring`) and `kernel/crypt/keystore` (the table of wrapped keys). Callers are the modules that own a sealed column: `kernel/jobs/operate` (the payload and the last error of a job) and `kernel/profile` (the display name of an Organization), and `kernel/blob`, which seals the content of each object under a key of its own from `ObjectKey`.

This page covers the platform's own sealed columns, such as verifiers, under the Organization's key held by the key service. It is distinct from the values of the [vault](../vault/index.md): a vault value is opened only on a Station of the Organization, and the platform's own store holds ciphertext it cannot open. The vault uses a different key, a site key made on a Station host, which the platform never holds.

Out of scope: which column must be sealed ([Data classification](../classification/index.md)), the encryption of disks and backups (the operator's), a provider for a cloud key service, and searching sealed data beyond equality.

## Invariants

Each invariant is a property a test can fail. The Test column names a test in `kernel/crypt`, `kernel/crypt/keystore` or `kernel/profile`.

| Id | Property | Enforced by | Test |
|---|---|---|---|
| CRYPT-1 | A value opens only for the Organization, table, column and row it was sealed for, and no changed byte after the first six opens. The error does not say which part differed. | The binding is the associated data of the AEAD. | `TestAValueSealedForOneRowOpensThereAndNowhereElse`, `TestAnyChangedByteAndAnyOtherBindingFailToOpen` |
| CRYPT-2 | Sealing one plaintext twice gives two envelopes. | A random 24-byte salt for each value. | `TestTheMessageKeyIsNewForEveryValue` |
| CRYPT-3 | The envelope of a fixed key, salt and plaintext is a pinned byte string. | A vector checked against an independent implementation. | `TestTheFormatMatchesTheIndependentVector` |
| CRYPT-4 | After `Rotate` old values still open and new ones use the new version. After `Rewrap` every key is under the new reference and the data is unchanged. | Versioned keys; the version is in the envelope. | `TestRotationKeepsOldValuesReadable`, `TestRewrapMovesEveryKeyToTheNewReferenceAndTheDataStaysReadable` |
| CRYPT-5 | After `Shred`, `Seal` and `Open` fail with `ErrDestroyed` in the process that shredded, for good, including for a transaction whose snapshot is older than the shred. The wrapped bytes are gone and `Provision` cannot make new keys. | A tombstone in the cache; `put` refuses a buried Organization; a trigger refuses any write to a destroyed key row. | `TestATransactionThatStartedBeforeAShredCannotRefillTheCache`, `TestAnOrganizationWithoutKeysSealsNothingAndDestroyedKeysStayDestroyed`, `TestADestroyedKeyStaysDestroyedWhoeverWrites` |
| CRYPT-6 | A revoked key-encryption key makes `Open` fail with `ErrKeyRevoked`; a key service that is down fails with `ErrKeyUnavailable`. Nothing is cached from a failure. | `KeyProvider` errors; `Keyring.Revoke`. | `TestARevokedKeyEncryptionKeyIsACryptoShredOfWhatItProtects`, `TestAKeyringWrapsAndUnwrapsOnlyForTheSameContext` |
| CRYPT-7 | No error, log line or formatted output of a type of the part holds a plaintext, a key or wrapped bytes. | `String` and `GoString` print the length only; the tests seal a marker and search every output. | `TestNeitherAnErrorNorALogLineCarriesAKeyOrAPlaintext`, `TestNeitherTheBytesNorTheKeyIsPrinted` |
| CRYPT-8 | A comparison of blind indexes does not return early on a differing byte. | `crypto/subtle`. Held by review; no test measures time. | None |
| CRYPT-9 | A key is used unwrapped for at most `CacheTTL` after the key service unwrapped it, and the cache is bounded by the number of Organizations. | A least-recently-used set of `CacheOrgs`; each entry ends at `CacheTTL` from before its read, and each unwrapped key at `CacheTTL` from its unwrap. | `TestTheCacheIsBoundedAndExpires`, `TestReadingKeysUsesTheIndexWithManyOrganizations` |
| CRYPT-10 | The parser of an envelope never panics, and nothing it accepts opens unless it was sealed under the key. | The shape check is first; `FuzzParse` and a fixed-seed mutation run in `make test`. | `FuzzParse`, `TestTheParserHoldsOnMutatedEnvelopes` |
| CRYPT-11 | Many transactions that need one Organization's keys at once make one read of the store and one call to the key service. | One flight for each Organization and one unwrap for each key. | `TestManyTransactionsThatNeedTheSameKeysMakeOneReadAndOneUnwrap`, `TestManySealsAtOnceShareOneRead` |
| CRYPT-12 | A read of the store keeps the keys whose wrapped bytes did not change and that were unwrapped less than `CacheTTL` ago: the key service is asked once a `CacheTTL` for each key in use, and again for a key that changed. `Warm` unwraps only the active key of each purpose; a retired version is unwrapped when a value names it. | Carry-over by wrapped identity and unwrap time in the cache. | `TestARefreshReadsTheStoreAndAsksTheKeyServiceOnlyForWhatChangedOrOnceATTL`, `TestWarmUnwrapsOnlyTheActiveKeys` |
| CRYPT-13 | `Provision`, `Rotate` and `Rewrap` make no call to the key service inside a transaction. | A read-only transaction, then the calls with none open, then a write transaction that checks nothing changed. | `TestTheKeyServiceIsNotCalledFromInsideATransactionByTheLifeCycle` |
| CRYPT-14 | Deleting an Organization destroys its keys first: a cell whose list of participants does not put the key participant first cannot be made, and the sweep deletes no row before every participant has erased. | `Service.Participant` is a `tenancy.First` named `tenancy.FirstName`; the cell refuses a participant that is either anywhere but first (`ErrBadParticipant`), so a wrapper, which keeps the name every server records, keeps the place; `Sweep`. | `TestACellWithTheKeyParticipantAnywhereButFirstIsRefused`, `TestTheKeysAreDestroyedBeforeAnythingElseOfADeletedOrganizationIsErased` |
| CRYPT-15 | After an explicit shred of a live Organization commits, no server begins a `Seal` or an `Open` with its keys later than `CacheTTL` after the commit, also in a transaction that began before the shred. | The destroyed key rows are the committed mark; keys are read only at READ COMMITTED, and an entry's life is counted from before its read. | `TestAnExplicitShredHoldsOnAnotherServerWithinOneTTLEvenForATransactionThatBeganBefore`, `TestAnotherServerRefusesAShreddedOrganizationAfterTheTTLAtMost` |
| CRYPT-16 | An Organization that is being deleted is refused at once on every server. | The door serves no transaction for an Organization that is suspended (for writing) or being deleted. | `TestAnotherServerStopsSealingForAnOrganizationThatIsBeingDeletedAtOnce` |
| CRYPT-17 | One Organization cannot read the key rows of another. | `kernel.org_keys` is registered with `kernel.wall`. | `TestOneOrganizationCannotReadAnothersKeyRows` |
| CRYPT-18 | Of many rotations at once each version is made once; the others return `ErrConflict` and write nothing. | The write transaction re-reads and compares before it writes. | `TestAtMostOneOfManyRotationsAtOnceMakesEachVersion` |
| CRYPT-19 | A call to the key service that does not answer ends at `ProviderTimeout` with `ErrKeyUnavailable`. | A context deadline on each call. | `TestAKeyServiceThatDoesNotAnswerIsGivenUpOn` |
| CRYPT-21 | After a key-encryption key is revoked at the key service, no process begins a `Seal` or an `Open` with a key it wraps later than `CacheTTL` after the key service stops unwrapping under it (a service that applies a revocation late adds its own delay), also one that kept the Organization warm all along; the call fails with `ErrKeyRevoked`. | The unwrap time of each key (CRYPT-9). | `TestARevokedKeyEncryptionKeyStopsAProcessThatKeepsTheOrganizationWarmWithinOneTTL` |
| CRYPT-22 | Keys are never read from the snapshot of a REPEATABLE READ or SERIALIZABLE transaction: such a transaction is served from memory, and fails with `ErrSnapshot` when the keys are not there. | `tenancy.ReadsCommitted` before every read of the store. | `TestARepeatableReadTransactionUsesTheKeysWarmedBeforeIt`, `TestAnExplicitShredHoldsOnAnotherServerWithinOneTTLEvenForATransactionThatBeganBefore` |
| CRYPT-20 | An Organization's display name is stored only sealed and is gone with the Organization. | `kernel.organization_profiles` is walled and its column is `name_sealed`; the sweep removes the row. | `TestAnOrganizationsNameIsKeptSealedAndReadBack`, `TestTheNameOfADeletedOrganizationIsGoneWithItsKey` |
| CRYPT-23 | The key of an object is its own: another binding or another root gives an unrelated key and another commitment, and an object sealed before a rotation opens with the version it names. The data key never leaves the part. | `ObjectKey`, `ObjectKeyOfVersion` and `DeriveObjectKey` derive the key and the commitment with HKDF-SHA256 under labels of their own. | `TestTheKeyOfAnObjectIsItsOwnAndCommittedTo`, `TestAnObjectIsOpenedWithTheVersionItNamesAfterARotation`, `TestARootKeyGivesTheKeysOfItsObjects` |
| CRYPT-25 | The members of an object's key family each have a key of their own, the same again for the same member, and none is the key of the object or of a member of another object's or Organization's family; the family is derived from the data key under a label of its own and holds no key bytes a caller can read. | `ObjectKeyFamily`, `ObjectKeyFamilyOfVersion`, `ObjectKeyFamily.Key` derive with HKDF-SHA256 under `objectFamilyLabel`, then as `ObjectKey` from the family. | `TestEachMemberOfAKeyFamilyHasAKeyOfItsOwn` |
| CRYPT-24 | No object key comes from destroyed keys, and an empty or oversized binding or an all-zero root is refused. | The same key read as `Seal`; `validBinding`. | `TestNoObjectKeyComesFromDestroyedKeys`, `TestWhatAnObjectKeyIsMadeFromIsChecked` |

## Components

| Component | Path | Responsibility |
|---|---|---|
| `Service` | `kernel/crypt/service.go`, `lifecycle.go` | `Seal`, `Open`, `Blind`, `BlindCandidates`, `Provision`, `Rotate`, `Rewrap`, `Shred`, `Warm`, `Forget`, `IsWarm`. |
| Envelope | `kernel/crypt/envelope.go` | The format, `Sealed`, `Wrapped`, and the cipher. |
| Object keys | `kernel/crypt/object.go` | `ObjectKey`: the key and commitment of one object of [blob storage](../blob/index.md), derived from a data key or a customer's root key; `ObjectKeyFamily`: the keys of the segments of a [growing object](../blob/growing.md), one for each, derived in memory. |
| Cache | `kernel/crypt/cache.go` | The unwrapped keys, the tombstones and the flights. |
| `KeyProvider`, `Keyring` | `kernel/crypt/provider.go`, `keyring.go` | The interface to a key service, and the local provider. |
| `Participant` | `kernel/crypt/participant.go` | The step of an Organization's deletion that destroys its keys. |
| `keystore.Store` | `kernel/crypt/keystore` | The statements on `kernel.org_keys`. |
| `profile.Profiles` | `kernel/profile` | The sealed display name of an Organization. |

```mermaid
%% alt: Flowchart of the dependencies. The queue and the profile call the key service. The key service reads the store through the caller's transaction and calls the provider. The deletion calls the participant of the key service.
flowchart LR
  Q["jobs/operate"] -- "Seal, Open" --> S["crypt.Service"]
  P["profile"] -- "Seal, Open" --> S
  S -- "List, Insert, Destroy" --> K["keystore"]
  S -- "Wrap, Unwrap" --> V["KeyProvider"]
  D["tenancy Sweep"] -- "Erase, first" --> S
  K -- "statements" --> T[("kernel.org_keys")]
```

*Figure: modules seal through one service, which reads wrapped keys through the store and never holds the key-encryption key.*

## Mechanism

```mermaid
%% alt: Sequence of a seal when the keys are not in memory. The module calls Seal with its transaction. The service reads the key rows in that transaction, calls the provider to unwrap, caches the keys and returns the sealed bytes.
sequenceDiagram
  participant M as module
  participant S as crypt.Service
  participant K as org_keys
  participant P as KeyProvider
  M->>S: Seal(tx, scope, column, row, plaintext)
  S->>K: List(tx, org) when not cached
  K-->>S: wrapped keys
  S->>P: Unwrap(ref, wrapped, bound)
  P-->>S: data key
  S-->>M: Sealed, bound to org, table, column, row
```

*Figure: the first seal for an Organization in a process reads its key rows in the caller's transaction and unwraps them; later seals use memory.*

1. `Seal` checks the plaintext length against `MaxPlaintext` and the column against `SealedColumn`.
2. It takes the Organization's active data key from the cache. When the cache has none, or its entry or key is older than `CacheTTL`, it reads the key rows with `keystore.List` in the caller's transaction and unwraps the key with `KeyProvider.Unwrap`, bounded by `ProviderTimeout`. It reads only when the transaction is at READ COMMITTED (`tenancy.ReadsCommitted`), so the read sees every change committed before it began; the entry's life is counted from a moment taken before the read.
3. It draws a 24-byte salt, derives the message key, commitment and nonce with HKDF-SHA256, and seals with AES-256-GCM. The associated data holds the header and the binding.
4. `Open` reads the key version from the envelope, finds that key, checks the commitment in constant time and opens.
5. `Shred` destroys the rows in its own transaction, then buries the Organization in the cache. The destroyed rows are the mark every other server meets at its next read of the store: the trigger `org_keys_destroyed_stay` keeps them destroyed.

### Explicit shred and revocation across servers

A shred of a live Organization reaches another server through the store, not through a message. That server serves the Organization from memory until its entry ends, and the entry ends at most `CacheTTL` after a moment taken before the read that filled it. That read was at READ COMMITTED, so it saw every shred committed before it began. An entry that still holds live keys was therefore read before the shred committed, and it ends less than `CacheTTL` after the commit. A REPEATABLE READ or SERIALIZABLE transaction is never read from: its snapshot may be older than the shred. It is served from memory or fails with `ErrSnapshot`. A transaction that began before the shred therefore gets nothing newer than the entry gives it.

The worst case: on a server whose clock keeps time, no `Seal` and no `Open` with the shredded keys begins later than `CacheTTL` after the shred commits (5 minutes by default). A call already under way at that moment may finish: one that waits behind another caller's unwrap waits at most `ProviderTimeout` (or less, by its own context) and then gives up with `ErrKeyUnavailable`, and its own call to the key service is bounded by `ProviderTimeout` again, so such a call ends within twice `ProviderTimeout`. The process that shredded refuses at once. A revoked key-encryption key has the same bound, counted from the revocation, because an unwrapped key is used for at most `CacheTTL` after its unwrap whatever the store says.

## Data model

```mermaid
%% alt: Entity diagram of the walled table kernel.org_keys and the walled table kernel.organization_profiles.
erDiagram
  ORG_KEYS {
    uuid org_id PK
    uuid id PK
    text purpose UK
    int4 version UK
    text state
    text kek_ref
    bytea key_wrapped
  }
  ORGANIZATION_PROFILES {
    uuid org_id PK
    uuid id PK
    bytea name_sealed
  }
```

*Figure: `kernel.org_keys` and `kernel.organization_profiles` are walled; `key_wrapped` is null exactly when `state` is `destroyed`, and `name_sealed` is an envelope.*

`org_keys_key_wrapped_check` ties a null `key_wrapped` to the state `destroyed`. `org_keys_org_id_purpose_active_key` allows one active key for each purpose. The trigger `org_keys_destroyed_stay` refuses every update of a destroyed row. `organization_profiles_id_check` makes the row id equal to the Organization.

## Failure modes

| Situation | What happens | Error value | Test |
|---|---|---|---|
| The key service is down | Nothing is written; cached keys keep working until they expire. | `ErrKeyUnavailable` | `TestAKeyServiceThatDoesNotAnswerIsGivenUpOn` |
| A key-encryption key is revoked | The data under it is unreadable for good. | `ErrKeyRevoked` | `TestARevokedKeyEncryptionKeyIsACryptoShredOfWhatItProtects` |
| The Organization has no key | Refused; `Provision` first. | `ErrNoKey` | `TestAnOrganizationWithoutKeysSealsNothingAndDestroyedKeysStayDestroyed` |
| The keys were shredded | Refused for good. | `ErrDestroyed` | `TestATransactionThatStartedBeforeAShredCannotRefillTheCache` |
| The keys are not in memory and the transaction keeps one snapshot (REPEATABLE READ, SERIALIZABLE) | Refused; `Warm` before the transaction, or work at READ COMMITTED. `Warm` leaves the keys at least half a `CacheTTL` to live, and `IsWarm` is true only while they have that much, so such a transaction may seal and open for half a `CacheTTL` after `Warm` returns. | `ErrSnapshot` | `TestARepeatableReadTransactionUsesTheKeysWarmedBeforeIt`, `TestWarmLeavesAtLeastHalfATTL` |
| A value names a key version this process has not read, and it read the keys less than a second ago | Refused for now: the Organization rotated on another server since; the next call a moment later reads the keys again. A version still unknown after a read made then never existed: `ErrNoKey`. | `ErrStale` | `TestAJobSealedWithAKeyRotatedOnAnotherServerRunsHere` |
| The key service will not unwrap a key the store holds (other material under the reference, changed wrapped bytes) | Refused; it says nothing about the value, which is not taken for one that does not open. | `ErrKeyRefused` | `TestAKeyServiceThatFailsParksNothingAndTheJobsRunWhenItIsBack` |
| A value moved to another row, column, table or Organization, or changed | Does not open. | `ErrCannotOpen` | `TestAValueSealedForOneRowOpensThereAndNowhereElse` |
| A value longer than 4 MiB | Refused. | `ErrTooLarge` | `TestOversizeValuesAreRefused` |
| Another server changed the keys during a lifecycle call | Nothing written. | `ErrConflict` | `TestAtMostOneOfManyRotationsAtOnceMakesEachVersion` |
| The database holds bytes that are not an envelope | The CHECK refuses the write; a read of such bytes is refused. | `ErrMalformed` | `TestTheShapeIsCheckedBeforeAnythingElse` |

## Limits

| Limit | Value | Source |
|---|---|---|
| Plaintext of one value | 4 MiB | `MaxPlaintext` |
| Shortest envelope | 62 bytes | `MinSealedBytes` |
| Keys of one Organization | 200 | `MaxKeys`, and a compile-time assertion that it fits the key count |
| Organizations in the cache | 10,000 | `DefaultCacheOrgs` |
| Lifetime of a cached entry | 5 minutes from before its read, up to a tenth shorter by a random amount | `DefaultCacheTTL` |
| Use of an unwrapped key | 5 minutes from its unwrap, then the key service is asked again | `DefaultCacheTTL` |
| Last `Seal` or `Open` with shredded keys, or under a revoked key-encryption key, on another server | `CacheTTL` after the commit or the revocation, plus a call already under way (at most twice `ProviderTimeout`) | CRYPT-15, CRYPT-21 |
| Call to the key service | 10 seconds | `DefaultProviderTimeout` |
| Reload for an unknown key version | once a second for each Organization | `minRefresh` |

## Trade-offs

| Decision | Alternatives rejected | Why | Cost accepted |
|---|---|---|---|
| The nonce is derived with the key, and the key is new for each value. | A random nonce under one key (a count of messages to bound); XChaCha20-Poly1305 (not in the standard library). | One construction of the standard library and no nonce that can repeat. | One HKDF for each value; see `BenchmarkSealAndOpen64Bytes`. |
| A key commitment in the envelope. | A plain AEAD. | A plain AEAD does not commit to its key; two keys could open one ciphertext. | 16 bytes for each value. |
| A tombstone for each shredded Organization. | Dropping the cache entry only. | A transaction whose snapshot predates the shred would refill the cache with live keys. | A few dozen bytes for each shredded Organization for the life of the process. |
| Keys cached unwrapped in memory, each for `CacheTTL` from its unwrap. | An unwrap for each value; keeping a key while its wrapped bytes do not change. | Seal and open cost no round trip to the key service, and a revocation, which changes no row, is still noticed. | A revoked key-encryption key still opens and seals in a process that holds a key, for up to `CacheTTL`; one unwrap for each key in use each `CacheTTL`. |
| Keys read only at READ COMMITTED; an explicit shred is learned from the store. | Reading in any transaction; a message to every server. | The destroyed rows are a mark every server reads, with no channel to lose; a snapshot older than the shred is never trusted. | Other servers seal and open for up to `CacheTTL` after a shred; a REPEATABLE READ transaction needs `Warm` first. |
| The key participant is a `tenancy.First`. | Order kept by the configuration and a test of it. | A cell that lists it anywhere else cannot be made, so a deletion cannot run in the wrong order. | A small, general rule in the tenancy part. |

## Verification

Unit tests with a pinned vector, tests of every failure above with a fake provider, a test that no output holds a marker, `FuzzParse` and a fixed-seed mutation test, plan tests of the key store, and the run-time scan `testlib.Guard`: it reads every column named or declared sealed or wrapped in the database of every test that makes a cell, and fails a test that leaves anything there that is not null or an envelope. Tests that need two servers use two services on one database. Not tested: that a key is gone from memory after `Forget`, and the time of `EqualBlind`.

## Known limits

- A process that can call `Open` can read what it may open. The part protects the stored copy, not the running program, and clears the keys it holds but cannot stop the runtime from copying them.
- Storage-level encryption of the database, backups and replicas is the operator's. The part cannot see it.
- Metadata is visible: row counts, value sizes to within 62 bytes, write times, table and column names. A blind index shows equality.
- A sealed value can be put back where it was in an older version: the binding holds the place, not the moment.
- A backup made before a shred keeps the wrapped keys. The shred is complete when that backup expires or the key-encryption key is revoked at the key service.
- **Explicit shred of a live Organization:** the process that did it refuses at once. Another server opens and seals with the keys for up to `CacheTTL` after the shred commits (CRYPT-15), because it learns of the shred at its next read of the store. A value it seals in that time is unreadable from the start: `Open` of it fails with `ErrDestroyed`, like every other value of the Organization. When the Organization is being deleted, the door refuses it on every server at once, and a transaction that began before the state changed may finish.
- **A seal under way across a shred:** a `Seal` that took its key before the shred, in a transaction that commits after it, writes a value nobody can open. It is not refused: refusing it would need every sealing transaction to lock the key row of the Organization so that a shred waits for it, a statement and a row lock on the path of every `Seal`, and it would still not stop a server from sealing within its `CacheTTL`.
- A key family (CRYPT-25) is a derived secret its holder keeps in memory: blob storage keeps one for each growing object it appends to, for `Grow.CacheTTL`, which it refuses at start-up to set longer than `ShredBound` (this service's `CacheTTL`), so a family is never kept longer than the keys it comes from. Its appends still meet the bound of CRYPT-15, since each also seals the segment's digest through `Seal` in the transaction that makes it durable; a read derives the family again in its own transaction.
- An outage of the key service is not bridged: a refresh that fails is an error and a stale entry is not served past its time. A grace period is not built.
- The first unwrap of a key in a process happens in the caller's transaction for `Seal` and `Open`. `Warm` and `IsWarm` let a caller do it first (for the active keys; a retired version is unwrapped when a value names it), and `ProviderTimeout` bounds it, with a caller that waits behind another's unwrap giving up after `ProviderTimeout` or when its context ends; the queue warms an Organization before its claim transaction.
- A replay of a create request with the same key returns the first Organization and does not re-seal anything; the display name is set by a separate call.
- The local `Keyring` is as safe as its file (mode 0600) and an all-zero key is refused. A provider for a cloud key service or a customer-held key is not built; the interface and its tests are the specification.
- Re-sealing after a rotation is the job of the owner of the column; nothing here does it.
- Keys first (CRYPT-14) is held by what a participant declares: the `First` marker and the name `FirstName`. A participant that wraps the key participant and gives itself another name is not caught, and a cell made with no key participant at all is accepted by the tenancy part, which does not know of keys. The composition of the server must therefore require the key participant, first; that is for the part that composes the server to hold, and is not held here. The blob part holds it for itself: given a key service, it does not start in a cell that does not list the key participant (BLOB-21).
