---
title: "Records"
level: concepts
status: next
question: "How will actions leave dependency, inventory and audit records?"
---

# Records

**Question.** How will actions leave dependency, inventory and audit records?

Nothing on this page is built. It states the design's fixed points; the mechanism is not chosen.

**Up:** [Product model](../product-model.md)

**Records** are what the platform keeps about what happened: what depended on what, what exists, and who changed what and when. They are kept as a side effect of the action, not by separate code.

## What it is for

A delivery system has to answer those three questions after the fact. Records written by separate code after an action drift from it: the action succeeds and the record is missing, or the record exists for an action that rolled back. The answers are then wrong exactly when they are needed.

## What is fixed

| Fixed point | Meaning |
|---|---|
| One record store, seen three ways. | The dependency graph, the inventory and the change and audit ledger are views of one store. |
| Records commit with the action. | A state-changing operation writes its records in the same transaction as the operation. |
| The audit ledger is append-only. | A written audit record must not be changed or removed. |
| The audit ledger is tamper-evident. | An alteration of an audit record must be detectable. |

## What it builds on

| Existing part | What it does now |
|---|---|
| An outbox of event rows | An event row is written in the same transaction as the work it records. Global work writes one, and setting an Organization's limit writes one. |
| The audit row of every API change | [The API](../api.md) writes one outbox row in the transaction of the effect. In development. |

The outbox is a precursor and not the ledger: the part that reads it may remove rows it has taken over, so the rows are not append-only.

## What is decided and what is not

Decided: the fixed points above, and that the same-transaction write already used for the outbox is the pattern.

Undecided: the shape of each record, where the store lives, how the three views are read, how tampering is detected, and how long records are kept. Nothing exists for the dependency graph or the inventory.
