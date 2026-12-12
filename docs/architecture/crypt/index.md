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

A copy of the database must not show a password, a token or a customer's content. The scope is `kernel/crypt` (the key service, the envelope, the local `Keyring`) and `kernel/crypt/keystore` (the table of wrapped keys). Callers are the modules that own a sealed column: `kernel/jobs/operate` (the payload and the last error of a job) and `kernel/profile` (the display name of an Organization).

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
| CRYPT-9 | Keys are held unwrapped for at most the cache lifetime, and the cache is bounded by the number of Organizations. | A least-recently-used set of `CacheOrgs`, entries that end at `CacheTTL`. | `TestTheCacheIsBoundedAndExpires`, `TestReadingKeysUsesTheIndexWithManyOrganizations` |
| CRYPT-10 | The parser of an envelope never panics, and nothing it accepts opens unless it was sealed under the key. | The shape check is first; `FuzzParse` and a fixed-seed mutation run in `make test`. | `FuzzParse`, `TestTheParserHoldsOnMutatedEnvelopes` |
| CRYPT-11 | Many transactions that need one Organization's keys at once make one read of the store and one call to the key service. | One flight for each Organization and one unwrap for each key. | `TestManyTransactionsThatNeedTheSameKeysMakeOneReadAndOneUnwrap`, `TestManySealsAtOnceShareOneRead` |
| CRYPT-12 | A refresh keeps the keys whose wrapped bytes did not change, so calls to the key service follow changes of keys, not time. | Carry-over by wrapped identity in the cache. | `TestARefreshReadsTheStoreAndAsksTheKeyServiceOnlyForWhatChanged` |
| CRYPT-13 | `Provision`, `Rotate` and `Rewrap` make no call to the key service inside a transaction. | A read-only transaction, then the calls with none open, then a write transaction that checks nothing changed. | `TestTheKeyServiceIsNotCalledFromInsideATransactionByTheLifeCycle` |
| CRYPT-14 | Deleting an Organization destroys its keys first: the crypt participant is listed first, and the sweep deletes no row before every participant has erased. | `Service.Participant` and `Config.Participants` order; `Sweep`. | `TestTheKeysAreDestroyedBeforeAnythingElseOfADeletedOrganizationIsErased` |
| CRYPT-15 | After an explicit shred of a live Organization another server refuses it at the latest when its cached keys expire. | `CacheTTL`. | `TestAnotherServerRefusesAShreddedOrganizationAfterTheTTLAtMost` |
| CRYPT-16 | An Organization that is being deleted is refused at once on every server. | The door serves no transaction for an Organization that is suspended (for writing) or being deleted. | `TestAnotherServerStopsSealingForAnOrganizationThatIsBeingDeletedAtOnce` |
| CRYPT-17 | One Organization cannot read the key rows of another. | `kernel.org_keys` is registered with `kernel.wall`. | `TestOneOrganizationCannotReadAnothersKeyRows` |
| CRYPT-18 | Of many rotations at once each version is made once; the others return `ErrConflict` and write nothing. | The write transaction re-reads and compares before it writes. | `TestAtMostOneOfManyRotationsAtOnceMakesEachVersion` |
| CRYPT-19 | A call to the key service that does not answer ends at `ProviderTimeout` with `ErrKeyUnavailable`. | A context deadline on each call. | `TestAKeyServiceThatDoesNotAnswerIsGivenUpOn` |
| CRYPT-20 | An Organization's display name is stored only sealed and is gone with the Organization. | `kernel.organization_profiles` is walled and its column is `name_sealed`; the sweep removes the row. | `TestAnOrganizationsNameIsKeptSealedAndReadBack`, `TestTheNameOfADeletedOrganizationIsGoneWithItsKey` |

## Components

| Component | Path | Responsibility |
|---|---|---|
| `Service` | `kernel/crypt/service.go`, `lifecycle.go` | `Seal`, `Open`, `Blind`, `BlindCandidates`, `Provision`, `Rotate`, `Rewrap`, `Shred`, `Warm`, `Forget`, `IsWarm`. |
| Envelope | `kernel/crypt/envelope.go` | The format, `Sealed`, `Wrapped`, and the cipher. |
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
2. It takes the Organization's active data key from the cache. When the cache has none, it reads the key rows with `keystore.List` in the caller's transaction and unwraps each key with `KeyProvider.Unwrap`, bounded by `ProviderTimeout`.
3. It draws a 24-byte salt, derives the message key, commitment and nonce with HKDF-SHA256, and seals with AES-256-GCM. The associated data holds the header and the binding.
4. `Open` reads the key version from the envelope, finds that key, checks the commitment in constant time and opens.
5. `Shred` destroys the rows in its own transaction, then buries the Organization in the cache.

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
| Lifetime of a cached key | 5 minutes, up to a tenth shorter by a random amount | `DefaultCacheTTL` |
| Call to the key service | 10 seconds | `DefaultProviderTimeout` |
| Reload for an unknown key version | once a second for each Organization | `minRefresh` |

## Trade-offs

| Decision | Alternatives rejected | Why | Cost accepted |
|---|---|---|---|
| The nonce is derived with the key, and the key is new for each value. | A random nonce under one key (a count of messages to bound); XChaCha20-Poly1305 (not in the standard library). | One construction of the standard library and no nonce that can repeat. | One HKDF for each value; see `BenchmarkSealAndOpen64Bytes`. |
| A key commitment in the envelope. | A plain AEAD. | A plain AEAD does not commit to its key; two keys could open one ciphertext. | 16 bytes for each value. |
| A tombstone for each shredded Organization. | Dropping the cache entry only. | A transaction whose snapshot predates the shred would refill the cache with live keys. | A few dozen bytes for each shredded Organization for the life of the process. |
| Keys cached unwrapped in memory. | An unwrap for each value. | Seal and open cost no round trip to the key service. | A revoked key-encryption key still opens values in a process that holds the keys, until `CacheTTL`. |
| The key participant is first in the deletion. | The key table swept first by name. | The order is the configuration, visible and tested, and the step has its own transaction. | A deletion needs a configured participant. |

## Verification

Unit tests with a pinned vector, tests of every failure above with a fake provider, a test that no output holds a marker, `FuzzParse` and a fixed-seed mutation test, plan tests of the key store, and the run-time scan `testlib.Guard`: it reads every column named or declared sealed or wrapped in the database of every test that makes a cell, and fails a test that leaves anything there that is not null or an envelope. Tests that need two servers use two services on one database. Not tested: that a key is gone from memory after `Forget`, and the time of `EqualBlind`.

## Known limits

- A process that can call `Open` can read what it may open. The part protects the stored copy, not the running program, and clears the keys it holds but cannot stop the runtime from copying them.
- Storage-level encryption of the database, backups and replicas is the operator's. The part cannot see it.
- Metadata is visible: row counts, value sizes to within 62 bytes, write times, table and column names. A blind index shows equality.
- A sealed value can be put back where it was in an older version: the binding holds the place, not the moment.
- A backup made before a shred keeps the wrapped keys. The shred is complete when that backup expires or the key-encryption key is revoked at the key service.
- **Explicit shred of a live Organization:** the process that did it refuses at once. Another server opens values for up to `CacheTTL`, because nothing tells it. When the Organization is being deleted, the door refuses it on every server at once, and a transaction that began before the state changed may finish.
- An outage of the key service is not bridged: a refresh that fails is an error and a stale entry is not served past its time. A grace period is not built.
- The first unwrap of a key in a process happens in the caller's transaction for `Seal` and `Open`. `Warm` and `IsWarm` let a caller do it first, and `ProviderTimeout` bounds it; the queue warms an Organization before its claim transaction.
- A replay of a create request with the same key returns the first Organization and does not re-seal anything; the display name is set by a separate call.
- The local `Keyring` is as safe as its file (mode 0600) and an all-zero key is refused. A provider for a cloud key service or a customer-held key is not built; the interface and its tests are the specification.
- Re-sealing after a rotation is the job of the owner of the column; nothing here does it.
