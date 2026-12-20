---
title: "Delivery: environments"
level: architecture
status: in-development
question: "How does an Organization name its environments, tiers and freezes, and how do toggles and deployments read them?"
---

# Delivery: environments

**Question.** How does an Organization name its environments, tiers and freezes, and how do toggles and deployments read them?

**Up:** [Architecture](../index.md)

## Problem and scope

Software is delivered to places: a development cluster, a staging namespace, production in two regions. Every Organization names these differently, promotes through them in its own order, and protects some of them more than others. Toggles keep their state per environment and deployments target one, so there must be one record of what an environment is, owned by neither. The scope is the module `modules/delivery`: tiers, environments, freezes, and the check of whether a launch may go. It keeps no deployment, no approval and no toggle of its own; those modules read it.

An Organization starts with none of it. The four built-in tiers (dev, test, staging and production) exist in the code, and an environment is made by a person, or by the first deployment or toggle that names it when the caller may make one.

## The model

A **tier** is a name the Organization chooses with one fixed meaning: production-like or not. Rules that guard production key on that meaning, never on the name, so an Organization that calls its live tier `prod-eu` or `live` is guarded the same. A tier of the same key as a built-in one replaces the built-in meaning for that Organization.

An **environment** has a name (unique in any case), a tier, a place in the order a change is promoted through, and protection settings:

| Setting | Values | When left alone |
|---|---|---|
| Change | `none`, `record`, `required` | follows the tier: `record` where production-like (a change record is made and nothing waits for a person), `none` elsewhere; an Organization sets `required` to hold launches for a Clearance |
| Protection | `protected`, `open` | follows the tier: protected where production-like |
| Approvals | 1 to 10 different people | 1 |
| Self-approval | `inherit`, `allow`, `deny` | inherit from the Organization |
| Emergency rollback | `inherit`, `allow`, `require_approval` | inherit from the Organization |
| Window | days, from, to, zone, and whether a launch outside waits or is refused | always open |

The order is the Organization's: a new environment goes to the end, and one operation sets the whole order at once, refusing a list that leaves one out or repeats one. An environment is archived, not deleted, while anything may still name it; an archived one can be removed for good, with its freezes, by typing its name.

A **freeze** is a period when no launch is allowed, for one environment or for all of them, with a reason. A freeze that is lifted keeps its row.

## The check

The check says whether a launch to an environment may go at a time, and it writes nothing. A launch is open, waits for its window to open, or is refused. It is refused when the environment is archived, when a freeze holds it, or when its window is closed and says to refuse; a window that cannot be read refuses, so the check fails closed. A **rollback is never held by a window or a freeze**, so a bad change can always be taken back.

## How other modules read environments

A module never imports another. Toggles and deployments keep the environment's **id** and **name** and read the rest through the API (`GET /environments/{name}`, `GET /environments/{name}/admission`), or, once the server wires it, through a read surface of the kernel that wraps `Records.Find`, `Records.Meaning` and `Records.Check`. The first thing that names an environment calls the ensure operation, which finds it or makes it only for a caller who holds the permission to make one. Every change of an environment sends the signal `delivery.environment_changed` in the transaction that made it, so a module that keeps state per environment can read it again; delivery is at least once.

## Who may do what

| Permission | Lets a member | Default roles |
|---|---|---|
| `delivery.read` | see environments, tiers and freezes, and ask the check | viewer and above |
| `delivery.create` | make an environment, or have a launch or toggle make one | maintainer, owner |
| `delivery.admin` | change a description, archive, order, set a freeze, define a tier | maintainer, owner |
| `delivery.protect` | change what protects an environment, lift a freeze, remove an environment, change or remove a tier | owner |

The operations that loosen a protection are marked as decisions, so an agent can propose them and never make them. Each change of a protection is its own entry in the ledger with what it was, what it became and whether it weakens a protection, which is the record an audit asks for.

## Bounds

| What | Limit | Where it is held |
|---|---|---|
| Environments of an Organization | 500 by default, at most 5,000, archived ones included | setting `max_environments_per_org` |
| Tiers an Organization defines | 50 by default, at most 500 | setting `max_tiers_per_org` |
| Freezes that have not ended | 200 by default, at most 5,000 | setting `max_open_freezes_per_org` |
| A freeze | at most a year, in the future, with a reason of 300 characters | the module |
| A name | 64 characters; a description 500; a tier key 40 | the module and the table |

A creation locks one row of its kind before it counts, so two creations at once cannot both take the last place.
