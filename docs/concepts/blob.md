---
title: "Blob storage"
level: concepts
status: in-development
branch: blob
question: "How are the bytes of an Organization stored, kept apart and removed?"
---

# Blob storage

**Question.** How are the bytes of an Organization stored, kept apart and removed?

**Up:** [Concepts](index.md)  
**Down:** [Blob storage](../architecture/blob/index.md)

**Blob storage** is the part that keeps the bytes the platform stores for an Organization: source, packages, image layers, artifacts, logs and caches. It writes them to a store (a directory, a service that speaks the S3 protocol, or a store behind a customer's agent), seals them before they leave the process, and keeps a row for every object, upload, reference and hold.

## The problem it solves

Bytes live outside the database, so the wall that isolates rows does not reach them. Deleting an Organization removes its rows and leaves its bytes in the store. A caller that can name a key in a store reads another Organization's bytes. A crash between a store write and the row that names it leaves bytes nobody can find.

## What it is

- Every key in a store is made by this part from the Organization, a declared kind and a generated id, under one prefix for each Organization. No part of a key comes from a caller.
- Everything a customer stores is sealed, under a key of its own for each object that the key service derives from the Organization's key. There is no setting that turns sealing off.
- Each kind has a policy: logs and artifacts live 90 days, a cache 7 days from its last use, everything else until it is deleted. A deleted object can be taken back for 7 days, a deleted log or cache for an hour.
- Every change is an entry in the Organization's ledger, written in the transaction that makes it.

```mermaid
%% alt: A module calls blob storage. Blob storage writes rows through tenancy and writes sealed bytes to a store, with keys from the key service. The tenancy cell asks the key service first and then blob storage, as deletion participants, to refuse or to erase.
flowchart LR
  M["module"] -- "upload, read, link, hold" --> B["kernel/blob"]
  B -- "rows, in an Organization's transaction" --> T["kernel/tenancy"]
  B -- "key of each object" --> K["kernel/crypt"]
  B -- "sealed bytes, keys made here" --> S[("store")]
  T -- "destroy keys, first" --> K
  T -- "refuse, erase before any row goes" --> B
```

*Figure: a module reaches bytes only through blob storage; when an Organization is deleted its keys go first and its bytes before any row.*

## Guarantees

| Guarantee | Condition | Held by |
|---|---|---|
| One Organization cannot reach the bytes or rows of another, and the same bytes are never shared between Organizations. | Every key is made here, every table is behind the wall. | [Invariants](../architecture/blob/index.md#invariants) |
| Customer content is never stored unsealed. | None: there is no option to change it. | [Invariants](../architecture/blob/index.md#invariants) |
| A hold keeps an object, and any active hold, the customer's or the platform's, refuses the deletion of the Organization. | The hold is active when the deletion begins. | [Deletion](../architecture/blob/index.md#deleting-an-organization) |
| When an Organization is deleted the content the platform sealed is unreadable at once, and its bytes go before any row, within hours of the start of the erasure when the stores answer and in any case within 30 days. Content a client sealed is readable only with that client's own key until its bytes go. | The cell lists the key participant first and this part after it; the part does not start otherwise. | [Deletion](../architecture/blob/index.md#deleting-an-organization) |
| A deleted object's bytes are gone within its undo window and one more day. | The sweep runs at least every 12 hours. | [Lifecycle](../architecture/blob/index.md#lifecycle-of-an-object) |
| An object whose content differs from the digest its uploader declared is set apart, never silently removed. | The object is not sealed by its client. | [Invariants](../architecture/blob/index.md#invariants) |
| The quota never over-commits, and no request waits for a quota lock. | None. | [Invariants](../architecture/blob/index.md#invariants) |

## What it does not do

- It does not make or hold keys. The key service of [Encryption at rest](encryption-at-rest.md) does.
- It does not move objects between stores. The check of a move exists; the move does not.
- It does not scrub stored bytes on a schedule, lock objects in the store, or scope store credentials to one Organization.
- It does not decide who may read a repository: it asks the authority the program gives it, and a repository the caller may not read looks empty.
- It does not implement a registry format. The formats are built on top of objects.

## Go deeper

- Architecture: [Blob storage](../architecture/blob/index.md).
- Internals: [Blob storage mechanisms](../internals/blob/index.md).
- Reference: [Blob storage reference](../reference/blob.md).
- Related: [Encryption at rest](encryption-at-rest.md), [Entry ledger](ledger.md), [Job queue](job-queue.md).
