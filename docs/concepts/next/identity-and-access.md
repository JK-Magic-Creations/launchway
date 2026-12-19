---
title: "Identity and access"
level: concepts
status: in-development
question: "Who or what can act, and how is that decided?"
---

# Identity and access

**Question.** Who or what can act, and how is that decided?

Nothing on this page is built. It states the design's fixed points; the mechanism is not chosen.

**Up:** [Product model](../product-model.md)  
**Down:** [API framework](../../architecture/api/index.md)

**Identity and access** decides who or what can act and what each may do. Every request and every unit of work has an actor.

## What it is for

The actors are not only people. A [Station](stations.md) acts for a customer's systems, and an automated agent acts without a person at the keyboard. If each kind of actor had its own permission system, the rules that limit one would not limit the others, and the audit trail could not say who acted.

## What is fixed

| Fixed point | Meaning |
|---|---|
| People, Stations and automated agents are principals. | Each is identified as itself. |
| Least privilege. | Every principal must hold the least privilege its work needs. |
| One permission system. | A single system decides what any principal may do. |
| A credential bound to an Organization acts only in it. | [The API](../api.md) already refuses such a credential for any other Organization. |

## What it builds on

| Existing part | What it does now |
|---|---|
| The seams of the API | The API calls an authenticator and an authorizer, and carries a principal with an identifier, a kind, an Organization and an operator flag. In development. |
| Fail-closed defaults | With no authenticator, every request that needs one is refused. With no authorizer, nothing is allowed. In development. |
| The entry of each change | Records the principal of each change in the ledger; see [Records](records.md). |

## What is decided and what is not

Decided: the fixed points above, and that the API's seams are where identity and permission attach.

Decided: a person signs in with passkeys only (see [decisions](../../open-decisions.md)). Undecided: how a Station or an agent proves its identity, how permissions are expressed and granted, and the form of a credential. Nothing implements an authenticator or an authorizer.
