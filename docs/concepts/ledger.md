---
title: "Entry ledger"
level: concepts
status: in-development
branch: records
question: "How does a change leave an entry that nobody can alter?"
---

# Entry ledger

**Question.** How does a change leave an entry that nobody can alter?

**Up:** [Concepts](index.md)  
**Down:** [Entry ledger](../architecture/ledger/index.md)

An **entry** is one row that says who changed what, through which call, with which outcome. The **ledger** is the walled table `kernel.record_entries` that holds the entries of each Organization, plus `kernel.cell_entries`, which holds the entries about what the cell did for no Organization.

## The problem it solves

A record written by separate code after a change drifts from it: the change succeeds and the record is missing, or the record exists for a change that rolled back. A record that a login can update or delete proves nothing. The ledger writes the entry in the transaction of the change, takes the actor and the call from the request and never from the caller, and refuses UPDATE and TRUNCATE to every login and DELETE to every login but the owner, which removes an Organization's ledger only when the Organization itself is deleted.

## Guarantees

| Guarantee | Meaning | Held by |
|---|---|---|
| An entry exists if and only if the change committed. | The entry is written in the caller's transaction. | [REC-1](../architecture/ledger/index.md#invariants) |
| The caller cannot choose the actor or the call. | They come from the context set by the part that authenticated the caller; for a job, the jobs server. | [REC-2](../architecture/ledger/index.md#invariants), [REC-13](../architecture/ledger/index.md#invariants) |
| An entry is written only for the transaction's own Organization. | A scope of another Organization is refused. | [REC-3](../architecture/ledger/index.md#invariants) |
| No login can change an entry, and only a deletion of its Organization removes it. | The grants are SELECT and INSERT, on every partition, now and later; a login of its own, the erase login, alone may delete, the database refuses it for an Organization that is not being deleted, and the sweep of a deleted Organization is the one thing that uses it. | [REC-4](../architecture/ledger/index.md#invariants), [LIFE-22](../architecture/tenancy/lifecycle.md#invariants) |
| One Organization cannot read another's entries. | The table is under [the wall](tenancy.md). | [REC-5](../architecture/ledger/index.md#invariants) |

## How it fits

A handler calls `Record` inside the transaction of its change, and the door calls `EndCall` when a call ends. Both write through the recorder to the ledger. Work that belongs to no Organization writes to the cell's trail by the same transaction rule. Tests use a memory recorder that gives the same answers.

## What it is not

- It is not tamper-evident yet. Nothing seals the entries, so a removed row is not detected by the platform; a seal, anchors and export are not built.
- It does not hold private fields about a person. The table for them exists and has no writer.
- It is not the dependency graph or the inventory, which are [next](next/records.md).
- It does not hold change control: a kind that needs a change and a decision is refused.

## Go deeper

- Architecture: [invariants, data model, failure modes and limits](../architecture/ledger/index.md).
- Internals: [the sum, the canonical form, partitions and grants](../internals/ledger/entries.md).
- Reference: [ledger API](../reference/ledger-api.md).
- Reading it: [Audit trail](audit-trail.md).
- Related: [Organizations and isolation](tenancy.md), [data layer](data-layer.md).
