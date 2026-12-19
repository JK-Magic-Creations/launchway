---
title: "Records"
level: concepts
status: in-development
question: "How will actions leave dependency, inventory and audit records?"
---

# Records

**Question.** How will actions leave dependency, inventory and audit records?

The software graph's write path is in development; nothing else on this page is built. It states the design's fixed points.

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
| The entry ledger | [Entries](../ledger.md) are written in the same transaction as the change and are insert only by grant. In development. |
| The software graph | [Nodes and edges](../../architecture/graph/index.md) of declared kinds, kept as spans with how each was established, written in the transaction of the work and committed only with its entry. In development. |
| The entry of every API change | [The API](../api.md) writes one entry of the ledger in the transaction of the effect, and one for each denial inside an Organization, up to twenty a minute and then a count. |

The ledger is the first slice of the audit view. It has no seal, so it is append-only and not yet tamper-evident.

## What is decided and what is not

Decided: the fixed points above, and that the same-transaction write of the ledger is the pattern.

Undecided: the shape of each record, where the store lives, how the three views are read, how tampering is detected, and how long records are kept. The write path of the dependency graph is in development; nothing exists for the inventory.
