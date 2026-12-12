# Encryption at rest

This is the part that seals the values the platform stores, so that a copy of the database, a backup or a read-only mistake shows ciphertext and never a password, a token or a customer's content. Which column holds what, and which must be sealed, is decided by [the classification](classification.md); the migration check holds every table to it. This page is how the sealing works, what it promises and what it does not.

## Principles

- **One key for each Organization, wrapped by a key service.** Each Organization has its own data key (and a second key for blind indexes). The database holds them only wrapped by a key-encryption key that a `KeyProvider` holds or reaches. The platform never needs the key-encryption key itself, so a cloud key service, or a key the customer holds, can take its place without a redesign.
- **A sealed value belongs to its place.** A value is bound to the Organization, the table, the column and the row it was made for. Copied into another row, another column or another Organization it does not open.
- **The plaintext type does not exist outside the call.** A column holds a `crypt.Sealed`, which has no way to be read as text. A key is a value that is cleared when the part is done with it, and no error and no log line holds a key or a plaintext.
- **Losing a key is losing the data, and that is a feature.** Destroying an Organization's keys (or a customer revoking theirs) makes everything sealed under them unreadable, at once and for every copy and backup. That is crypto-shredding.
- **No cleverness in the construction.** The standard library only, one authenticated cipher, a key derived for each value, a format with a version byte.

## Testable invariants

Each is a test in `kernel/crypt` or `kernel/crypt/keystore`.

1. Sealing then opening with the same Organization, table, column and row returns the plaintext; changing any one of the four, or any byte of the envelope, fails with `ErrCannotOpen`, and the error does not say which.
2. Sealing the same plaintext twice gives two different envelopes.
3. The envelope of a fixed key, salt and plaintext is a pinned byte string (a vector checked against an independent implementation), so a change of the construction fails a test.
4. After `Rotate`, old values still open and new values are made under the new version; after `Rewrap`, every wrapped key is under the new reference and the data is unchanged.
5. After `Shred`, `Seal` and `Open` fail with `ErrDestroyed`, the wrapped bytes are gone, and `Provision` cannot make the Organization new keys.
6. A provider that reports a revoked key makes `Open` fail with `ErrKeyRevoked`; one that is down fails with `ErrKeyUnavailable`, and nothing is cached from a failure.
7. No error, log line or `fmt` output of any type of the part contains the plaintext, a key or the wrapped bytes (the tests seal a marker and search every output).
8. `EqualBlind` does not return early on a differing byte (they use `crypto/subtle`).
9. A key that is cached is held in memory for at most the cache's time to live, and the cache is bounded by the number of Organizations (a plan test with thousands of Organizations reads one row of one index).
10. A parser for an envelope never panics and never accepts what `Seal` would not make (a fuzz test; a short run is in `make test`, `make fuzz-crypt` runs longer).

## The envelope

Version 1, in bytes:

| Offset | Length | What |
|---|---|---|
| 0 | 1 | version of the format, 1 |
| 1 | 1 | algorithm, 1 |
| 2 | 4 | version of the Organization's data key, big endian |
| 6 | 24 | salt, random for each value |
| 30 | 16 | key commitment |
| 46 | n + 16 | AES-256-GCM ciphertext and tag |

The shortest envelope is 62 bytes (`MinSealedBytes`, for an empty value); a value may be at most 4 MiB (`MaxPlaintext`): more than that belongs in a blob store. Every sealed column carries a CHECK that the database holds to the first byte and the length, so a plain `INSERT` of text is refused by the database itself.

### The cipher, and the nonce

The cipher is AES-256-GCM from the standard library. For each value one HKDF-SHA256 derivation (`crypto/hkdf`), with the salt as its salt and the header as part of its info, gives 60 bytes: the 32-byte AES key, 16 bytes of **key commitment** (stored in the envelope and compared in constant time on opening) and the 12-byte GCM nonce. The nonce is derived and not drawn at random, and this is the decision to read twice: it is safe because every key is used for exactly one message, since the 192-bit salt is random for each value, so a key is never used with two nonces. The two usual dangers of GCM go away together: there is no count of messages under a key to bound, and a nonce cannot repeat under the same key.

Why not XChaCha20-Poly1305, whose 192-bit random nonce is the usual answer to the same problem: it is not in the standard library (it is in `golang.org/x/crypto`, a new dependency of this module), AES-GCM is what FIPS-validated modules provide, and a plain AEAD does not commit to its key, so an attacker who holds two keys can make one ciphertext that opens under both. The derived commitment closes that. The price is one HKDF for each value (a few hundred nanoseconds), measured against a database round trip it does not show.

The associated data of the AEAD is the header and the binding: the label `launchway/crypt/v1/value`, the Organization, the table, the column and the row, each length-prefixed so that no two bindings have the same bytes. A wrapped key is bound the same way, to the Organization, the purpose and the version of the key it holds.

### Blind indexes

A column that must be found by exact value (an address for sign-in) cannot be indexed over a sealed value, which is different each time. A **blind index** is an HMAC-SHA256 of the value, under a key of the Organization that is not the data key, and is stored in a `_bidx` column: one version byte and 32 bytes of MAC. `BlindCandidates` gives one value for each live version of the index key, so a lookup during a rotation is `WHERE x_bidx = ANY(@candidates)`. The index key is separate from the data key, so seeing an index does not help to open a value.

What a blind index leaks, by design: equality. Two rows of one Organization and one column with the same value have the same index, so an attacker who can read the database learns which rows share a value and how often, and can confirm a guess by computing the index of it only if they hold the key. Nothing else (no order, no prefix, no length beyond the value's own). Searching by prefix, by range or by substring is not offered and is not designed here.

## Keys

`KeyProvider` is the interface for a key service: `Wrap(ctx, ref, dataKey, bound)` and `Unwrap(ctx, ref, wrapped, bound)`. What an implementation must guarantee is in the comment of the interface and is tested by `Keyring`: authenticated (only the bytes `Wrap` made unwrap, only with the same `bound`), no key or wrapped bytes kept, logged or put in an error, errors that say `ErrUnknownRef`, `ErrKeyRevoked` or `ErrKeyUnavailable`, works for everything it ever wrapped for as long as the reference lives, safe for concurrent use. A `RefPolicy` says which reference holds an Organization's keys; with a policy that returns the Organization's own reference, each customer can bring a key without the code changing.

**What is provided:** `Keyring`, a local provider. It holds key-encryption keys loaded from a file (`LoadKeyring`, which refuses a file that others can read: mode 0600), wraps with the same construction as a value, and can `Revoke` a reference. **What is not provided:** a provider for a cloud key service, a hardware module, or a customer's own service. They are an implementation of the one interface; the guarantees above are the specification, and the tests of `Keyring` are the ones a new provider must pass.

The wrapped keys are in `kernel.org_keys`, one row for each Organization, purpose (`data` or `index`) and version, behind the wall like every table; a unique index allows one active key for each purpose. The table is `secret` and its wrapped bytes are the one column of class secret and kind `wrapped` that the migration check lets exist (the table is pinned in `quality/rules.json`, `wrapped_key_tables`).

`Provision`, `Rotate`, `Rewrap` and `Shred` each run their own transaction bound to the Organization and are not callable inside one: they refuse with `tenancy.ErrNested`. `Seal`, `Open` and `Blind` take the caller's transaction and use it only when the keys are not cached.

- **Rotate** makes a new version and retires the old one for sealing; old values are still opened with the version they name. Moving old values to the new version is a re-seal that the owner of the column does (open, seal, write), and nothing here does it for them.
- **Rewrap** wraps every key of the Organization under a new reference. The data is untouched. It is what moves an Organization to another key-encryption key, or a customer's key.
- **Shred** replaces each wrapped key by nothing and marks it `destroyed`. The rows stay, so that the Organization cannot be given new keys under the same versions by mistake, and the cache of every process forgets it within its time to live.

### The cache, and when it is stale

Each process caches an Organization's unwrapped keys, in a least-recently-used set bounded by the number of Organizations (`CacheOrgs`, 10,000 by default), for `CacheTTL` (5 minutes by default) by the injected clock. A value that names a version the cache does not hold reloads the Organization at most once a second, so a rotation done by another process is seen at once and a forged version does not make a read of the store for each value. The limit this makes: **after a shred or a revocation, a process that has the keys cached can still open values for up to the time to live.** `Forget` drops an Organization at once, in this process. Keep the time to live short for the reason you keep keys revocable.

## Failure modes

| What happens | What the caller sees | What is true afterwards |
|---|---|---|
| the key service is down | `ErrKeyUnavailable` | nothing was written; cached keys keep working until they expire |
| a key-encryption key is revoked | `ErrKeyRevoked` | the data under it is unreadable for good; this is the shred |
| the Organization has no key | `ErrNoKey` | `Provision` it first |
| the keys were shredded | `ErrDestroyed` | the data is gone, for every copy |
| a value is moved to another row, column, table or Organization | `ErrCannotOpen` | nothing was changed |
| a value is changed | `ErrCannotOpen` | nothing was changed |
| a value is longer than 4 MiB | `ErrTooLarge` | it belongs in a blob store |
| the database holds bytes that are not an envelope | the CHECK refuses the write; `ErrMalformed` on a read of bytes that got in some other way | |

## What a hand-written query can and cannot do

Every column named `*_sealed` is typed `crypt.Sealed` in generated code, and every column named `*_wrapped` is typed `crypt.Wrapped`, by the overrides of `sqlc.yaml`, whatever table it is in. The generated code therefore cannot hand such a column a string or return one as text. The migration check closes the ways round that: a name must match the declared kind in both directions; a query may only select or return a sealed column, test it for NULL, and write it from a plain parameter (no cast, no expression, no literal); a configuration that reads or writes one must carry both overrides; and the database refuses a non-envelope by the CHECK. Details are in [the classification](classification.md).

## Limits, plainly

- **A process that can call `Open` can read what it is allowed to open.** The part protects the stored copy, not the running program: a module with a bug, or an attacker inside the process, reads what the process reads. It also does not keep a plaintext out of memory; it clears the keys it holds, and the Go runtime may have copied them.
- **Storage-level encryption of the database is the operator's.** The platform checks what it can see from the database (the declarations, the CHECKs, the run-time scan in tests). It cannot see whether the disk, the backups or the replication are encrypted, and it does not check. The operator must provide encrypted volumes and encrypted backups; sealing protects the columns when they are not.
- **Metadata is not hidden.** Row counts, the size of a value (to within the 62 bytes of overhead), which rows were written when, and the table and column names are visible. The blind index shows equality.
- **A backup holds sealed values and the wrapped keys of its day.** A shred destroys the wrapped keys in the live database; a backup made before it still holds them, wrapped by the key-encryption key. The shred is complete when that key is revoked at the provider, or when the backups expire. Say which of the two applies when a customer asks for deletion.
- **The local keyring is only as safe as its file.** It is for development and for an operator who keeps the file in a secrets store of their own; it has no rotation of its own beyond adding a reference.
- **Searching beyond equality** (prefix, range, full text over sealed data) is not built.
- **Re-sealing after a rotation or a change of class is the job of the column's owner**, and the part gives them `Rotate` and the version of each value (`KeyVersion`) to find what is old.

## How it is verified

Unit tests with a pinned vector (reproduced by an independent implementation), property tests of the binding (change each of the four parts), tests of every failure above with a fake provider that fails on demand, a test that no output holds the marker, a fuzz test of the parser, a plan test of the key store at 4000 Organizations, and the run-time scan of the test database, which fails a test whose database holds non-envelope bytes in a sealed column or a marker in any other (`testlib.Guard`).

## What is NOT done

- A provider for a cloud key service, a hardware module or a customer-held key (the interface and the guarantees are done).
- A job that re-seals a column after a rotation.
- Searchable encryption beyond equality.
- A check that the operator's disks and backups are encrypted.
- A proof that a key is gone from memory: it is cleared, and that is all that is promised.
- Sealing of the arguments of the job queue (see [the jobs](jobs.md): a payload is parameters, never data).
