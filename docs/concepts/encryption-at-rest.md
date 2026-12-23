---
title: "Encryption at rest"
level: concepts
status: in-development
question: "How are stored secrets and customer content kept unreadable in a copy of the database?"
---

# Encryption at rest

**Question.** How are stored secrets and customer content kept unreadable in a copy of the database?

**Up:** [Concepts](index.md)  
**Down:** [Encryption at rest](../architecture/crypt/index.md) · [Data classification](data-classification.md)

**Encryption at rest** seals the values the platform stores, so that a copy of the database, a backup or a read-only mistake shows ciphertext and never a password, a token or a customer's content. Each Organization has its own **data key**. The database holds that key only wrapped by a key-encryption key that a **key service** holds or reaches.

## The problem it solves

A database dump taken for a test, a backup that is kept too long or a query run by the wrong person shows every column in the clear. One key for the whole platform makes one leak a leak of every customer. Deleting a customer's rows does not remove the copies in backups.

## The model

- Each Organization has a data key and a second key for blind indexes. A **blind index** lets a column be found by exact value without opening it.
- A sealed value is bound to the Organization, table, column and row it was made for. Copied elsewhere it does not open.
- The key service wraps and unwraps data keys. A cloud key service, or a key the customer holds, replaces the local one without a redesign.
- Destroying an Organization's keys (**shredding**) makes everything sealed under them unreadable. Deleting an Organization shreds it first.

```mermaid
%% alt: A module seals a value through the key service of the part; the sealed bytes go to a column of a walled table; the data key is stored wrapped by the key service and kept unwrapped only in memory.
flowchart LR
  M["module"] -- "Seal: value, column, row" --> C["crypt.Service"]
  C -- "wrapped key" --> K[("kernel.org_keys")]
  C -- "wrap, unwrap" --> P["key service"]
  C -- "sealed bytes" --> T[("a sealed column")]
```

*Figure: a module hands plaintext to the key service of the part and stores only the sealed bytes that come back.*

## Guarantees

| Guarantee | Meaning | Held by |
|---|---|---|
| A sealed value opens only in its place | Another Organization, table, column or row fails with one error that does not say which part differed. | [CRYPT-1](../architecture/crypt/index.md#invariants) |
| Shredding is final in the process that did it | Even a transaction that began before the shred cannot bring the keys back. | [CRYPT-5](../architecture/crypt/index.md#invariants) |
| Deleting an Organization destroys its keys first | Key destruction is the first step of the deletion, under the Organization's lock. | [CRYPT-14](../architecture/crypt/index.md#invariants) |
| No key and no plaintext appears in an error or a log | The tests seal a marker and search every output. | [CRYPT-7](../architecture/crypt/index.md#invariants) |

The conditions of each guarantee are in the [limits](../architecture/crypt/index.md#known-limits): another server can keep an explicitly shredded Organization's keys in memory for the cache lifetime, and a backup made before a shred keeps the wrapped keys.

## What it is not

- It does not decide which column must be sealed. [Data classification](data-classification.md) does, and the migration check refuses a change that leaves a protected value in the clear.
- It does not encrypt disks or backups. That is the operator's.
- It does not hide metadata: row counts, value sizes and table names are visible.

## Go deeper

[Architecture](../architecture/crypt/index.md) · [Envelope and keys](../internals/crypt/envelope-and-keys.md) · [Data inventory](../reference/data-inventory.md)
