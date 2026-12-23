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

A **tier** is a name the Organization chooses with one fixed meaning: production-like or not. Rules that guard production key on that meaning, never on the name, so an Organization that calls its live tier `prod-eu` or `live` is guarded the same. A tier of the same key as a built-in one replaces the built-in meaning for that Organization, with one exception: `production` is production-like in every Organization, and no tier, change or permission makes it otherwise.

An **environment** has a name (unique in any case), a tier, a place in the order a change is promoted through, and protection settings:

| Setting | Values | When left alone |
|---|---|---|
| Change | `none`, `record`, `required` | follows the tier, then the Organization: where production-like, the Organization's default (`record` until it says `required`; the setting is stored and says whether a change is to be recorded without waiting for a person, or also to wait for a Clearance; no change record is made yet), `none` elsewhere |
| Protection | `protected`, `open` | follows the tier: protected where production-like |
| Approvals | 1 to 10 different people | 1 |
| Self-approval | `inherit`, `allow`, `deny` | `inherit`: in a production-like tier the Organization's default (`deny` until it says `allow`), `allow` elsewhere |
| Emergency rollback | `inherit`, `allow`, `require_approval` | `inherit`: in a production-like tier the Organization's default (`allow` until it says `require_approval`), `allow` elsewhere |
| Window | days, from, to, zone, and whether a launch outside waits or is refused | always open |

The order is the Organization's: a new environment goes to the end, and one operation sets the whole order at once, refusing a list that leaves one out or repeats one. An environment is archived, not deleted, while anything may still name it; an archived one can be removed for good by typing its name. An environment with live deployments should not be archived: the deployment slice will refuse it, and until it exists nothing here knows of a deployment. Archiving a production-like environment needs `delivery.protect`.

A **freeze** is a period in which no launch is meant to be made, to one environment or to all of them, with a reason. Freezes, windows and approval rules are not enforced yet: they are recorded and shown, and the check previews what freezes and windows would refuse, but no deployment is held by them and no change record is made. A freeze that is lifted keeps its row, and so does a freeze of an environment that was removed for good: the row keeps the name the environment had, holds nothing from then on, and stays in the list as history. The list of freezes is paged, newest end first, and an index serves the list of all of an Organization's.

## The check

The check says whether a launch to an environment may go at a time, and it writes nothing. Freezes, windows and approval rules are not enforced yet: they are recorded and shown, and the check previews what freezes and windows would refuse, but no deployment is held by them and no change record is made. A launch is open, waits for its window to open, or is refused. It is refused when the environment is archived, when a freeze holds it, or when its window is closed and says to refuse; a window that cannot be read, whether the stored one or one set with a from and a to that are the same time, refuses, so the check fails closed. A window inside the hour that a spring-forward day skips does not open that day. A **rollback is never held by a window or a freeze**, so a bad change can always be taken back.

The check is **advisory**. A purpose a caller gives is a preview and is labeled so in the answer (`basis` is `preview`). When delivery launches something, the server sets the purpose from the facts of the run (a target that is a release deployed there earlier is a rollback), never the caller. The check does not look at approvals: that an emergency rollback with `require_approval` waits for a reviewer is for the approval step, which is not built.

## Nothing makes production weaker by accident

One principle holds the module together: **nothing makes a production-like environment weaker except a holder of `delivery.protect` (the owner), through an operation marked as a decision, with a ledger entry that says `weaker` and names what it was and what it became. A guess may only make things stricter.**

- **A tier read from a name is a guess, and a guess is strict.** The name is split on dash, dot and underscore, the digits at the end of a part are ignored, and the most protected tier any part names wins (`prod`, `prd`, `production` and `live` are production, and a part that starts with one of them is too, as in `prodeu`; reading too much as production is safe). A name that reads as nothing is taken to be production until a person sets its tier. An environment made without a tier given carries `tier_guessed`, in its record, its entry, the answer of the API and the signal, so a page can ask an owner to confirm it. Confirming it, or setting a stricter tier, is for whoever administers environments; setting a looser one is a decision of the owner.
- **Ensure never loosens.** It takes the stricter of the tier given and the one the name reads as, and says what was asked: when it applied a stricter tier than the one asked for, the entry and the answer carry `tier_asked`. Two requests for one name at the same moment both get the environment.
- **Create does not loosen for a maintainer.** A tier less strict than the one a recognizable name reads as (a person who chooses a tier for a name that reads as nothing, such as `payments` in `dev`, keeps it, and the entry says the tier given), or a setting looser than the tier's default (open protection, a change setting below the Organization's default, self-approval or an emergency rollback below what the Organization defaults to, in a production-like tier), is made only by the owner, and the entry says so; the entry records every setting that was given.
- **A tier is not a side door.** Making a tier not production-like loosens every environment in it, so it is the owner's, is recorded as weaker with how many environments it touches and the first of their names, and each of them is signalled. `production` itself cannot be made not production-like.
- **What else loosens is marked weaker:** moving a production-like environment ahead of one that is not in the promotion order (the entry holds the order before and after), widening a window or letting launches outside it wait where they were refused, self-approval or an emergency rollback that comes to less than it did once `inherit` is resolved (`deny` to `allow`, `require_approval` to `allow`, or to `inherit` when the default is `allow`), and leaving a change setting for the default when the default is lower.
- **The Organization's default.** An Organization sets what every production-like environment follows when it names none of its own: the change setting (`record` or `required`), self-approval (`deny` or `allow`) and the emergency rollback (`allow` or `require_approval`). The owner sets them, raising one is a plain change and lowering one is a decision recorded as weaker, one entry for each field. Compliance scopes that force `required` (a payment-data scope on a Project, say) arrive with the completeness and compliance slice; the seam is where the effective settings are worked out, which that scope will raise and nothing may lower.

## How other modules read environments

A module never imports another. Toggles and deployments keep the environment's **id** and **name** and read the rest through the API (`GET /environments/{name}`, `GET /environments/{name}/admission`), or, once the server wires it, through a read surface of the kernel that wraps `Records.Find`, `Records.Meaning` and `Records.Check`. The first thing that names an environment calls the ensure operation, which finds it or makes it only for a caller who holds the permission to make one. Every change of an environment sends the signal `delivery.environment_changed` in the transaction that made it, so a module that keeps state per environment can read it again; delivery is at least once. The payload carries the environment's **id** as well as its name (a name can be used again after a removal), its tier, whether the tier was only guessed, and what happened. A change of a tier's meaning signals each environment in it, and a change of the order or of the Organization's defaults is signalled with no environment. The module also declares the lookup `delivery.environment`: a module that needs it asks by id, or by the key, which is the environment's name read as every name is (case and accents folded), inside its own transaction, and learns the name, the tier, whether the tier is production-like or was only guessed, and whether the environment is archived, as attributes the kernel holds to its bounds (16 at most, lower-case names, values of 256 bytes at most). A second lookup, `delivery.production`, asked by the Organization's own id, finds the Organization when it has a production-like environment that is not archived; the toggles use it to tell whether a change can affect production at all.

A caller that is not delivery cannot make the purpose of a check: the preview read takes the caller's word and labels the answer a preview, and the module's own launch path builds the purpose from the facts of the run (a target that is a release earlier deployed there is a rollback).

## Who may do what

| Permission | Lets a member | Default roles |
|---|---|---|
| `delivery.read` | see environments, tiers and freezes, and ask the check | viewer and above |
| `delivery.create` | make an environment, or have a launch or toggle make one | maintainer, owner |
| `delivery.admin` | change a description, archive, order, set a freeze, define a tier, confirm or tighten an environment's tier | maintainer, owner |
| `delivery.protect` | change what protects an environment, make anything weaker than its tier says, lift a freeze, remove an environment, change or remove a tier, set the Organization's defaults | owner |

The operations that can loosen a protection are marked as decisions, so an agent can propose them and never make them: creating an environment, archiving, ordering, protecting, setting a tier, changing or removing a tier, and setting the defaults. A permission that is held by the person is checked again inside the operation when a request turns out to loosen something. Each change of a protection is its own entry in the ledger with what it was, what it became and whether it weakens a protection, which is the record an audit asks for.

## Bounds

| What | Limit | Where it is held |
|---|---|---|
| Environments of an Organization | 500 by default, at most 5,000, archived ones included | setting `max_environments_per_org` |
| Tiers an Organization defines | 50 by default, at most 500 | setting `max_tiers_per_org` |
| Freezes that have not ended | 200 by default, at most 5,000 | setting `max_open_freezes_per_org` |
| A freeze | at most a year, in the future, with a reason of 300 characters | the module |
| A name | 64 characters; a description 500; a tier key 40 | the module and the table |

A creation locks one row of its kind before it counts, so two creations at once cannot both take the last place.
