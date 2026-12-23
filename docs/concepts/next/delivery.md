---
title: "Delivery"
level: concepts
status: in-development
question: "How will a change that passed its checks reach an environment, be verified, and be undone if it fails?"
---

# Delivery

**In short.** A Flight will end in a Launch: a recorded change of an environment, by commit and image digest, with Clearances where the policy asks for them. A Launch will be verified, and a failed one will return the environment to the last good digest. Environments, locks, freezes, change records and toggles belong to the same records.

::: warning Building
Built: tiers, environments in promotion order with their protection, windows and freezes, and the check of whether a launch may go, served by the API, the command line and the tools endpoint ([Delivery: environments](../../architecture/delivery/index.md)). Freezes, windows and approval rules are not enforced yet: they are recorded and shown, and the check previews what freezes and windows would refuse, but no deployment is held by them and no change record is made. Not built: Launches, Clearances, promotion, verification and rollback, change records and toggles. The rest of this page states the design that the code is written against.
:::

**Up:** [Product model](../product-model.md)  
**Down:** [Delivery: environments](../../architecture/delivery/index.md) · [Delivery architecture](../../architecture/pipelines/delivery.md) · [Feature ledger: Delivery](../../reference/features/delivery.md)

A **Clearance** is an approval a policy requires before a step or Launch goes on. An **environment** is a named place such as staging or production with its own protection. A **Launch** is the record of one change reaching an environment.

## The problem it solves

A deploy that is a script on someone's laptop leaves no record of what is running, who allowed it, or what to return to. The design makes the deploy a record with its evidence, and makes the way back the same operation as the way forward.

## What a person does

| Step | One developer | An enterprise |
|---|---|---|
| Approve | Self-approval, recorded. | Approvers by group, a number required, no self-approval; an agent never gives a Clearance. |
| Deploy | A Launch to one environment. | Protected environments, locks and freeze windows. |
| Check | A verification after the Launch. | Verification gates the Launch and can start a rollback. |
| Record | What is where, from Launch records. | Change records and incident links; toggles roll back with a release. |

## Guarantees

| Guarantee | Meaning | Held by |
|---|---|---|
| A Launch is a record | Commit, digest, environment, Clearances and result are kept together. | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) |
| Rollback is verified | Return to the last good digest; a database is never rolled back. | [Delivery: Verification and rollback](../../architecture/pipelines/delivery.md#verification-and-rollback) |

## How it fits

```mermaid
%% alt: A Flight with a passed check asks for a Clearance, makes a Launch to an environment, is verified, and returns to the last good digest if verification fails.
flowchart LR
  F["Flight passed"]
  C["Clearance"]
  L["Launch to an environment"]
  V["verification"]
  R["rollback to last good digest"]
  F --> C --> L --> V
  V -- "failed" --> R
```

*Figure: the way back is the same kind of record as the way forward.*

## What it is not

It is not a replacement for the cluster's own controllers. A GitOps controller can do the sync; the Launch record is kept either way.

## Go deeper

- [Delivery architecture](../../architecture/pipelines/delivery.md) and the [Delivery ledger](../../reference/features/delivery.md).
- [Pipelines](pipelines.md).
