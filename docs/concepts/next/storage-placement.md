---
title: "Storage placement"
level: concepts
status: in-development
question: "Where will each kind of stored content be held?"
---

# Storage placement

**Question.** Where will each kind of stored content be held?

Nothing on this page is built. It states the design's fixed points; the mechanism is not chosen.

**Up:** [Product model](../product-model.md)

The platform keeps bytes: source code, images, packages and artifacts, logs and caches. **Storage placement** is the choice of where each kind is held.

## What it is for

Where each kind of content lives is a policy of the customer, and the policy differs by kind. Some content must stay inside the customer's network. Some already lives in a system the customer runs and keeps as the source of truth. A design that writes every kind to one place cannot meet either policy.

## What is fixed

| Fixed point | Meaning |
|---|---|
| One interface for bytes. | Content is stored through one interface, never written to a local disk by a feature. |
| Placement is chosen per kind of content. | The kinds are code, images, packages and artifacts, logs and caches. Each Organization's policy places each kind. |
| Three placements. | Content is held by the service, held behind the customer's [Station](stations.md), or kept in a connected outside system that stays the source of truth. |
| A reference says where its content is held. | Every content reference records its placement. |
| A cache is marked as a cache. | A cache is never the only copy of any content. |

## What it builds on

A storage limit exists as a stored number per Organization, with a default of 10 GiB. Nothing enforces it: the part that uses a resource is the one that asks. Placement behind a Station depends on [Stations](stations.md), which are not built.

## What is decided and what is not

Decided: the fixed points above.

Undecided: the interface itself, what a content reference holds, how an Organization's policy is expressed and changed, and what enforces the storage limit.
