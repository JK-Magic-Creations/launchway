---
title: "Git hosting"
level: concepts
status: in-development
question: "What will the built-in Git host and the connections to outside Git hosts provide, and what will they guarantee?"
---

# Git hosting

**In short.** Launchway will host Git repositories and pull requests itself, or connect to an outside Git host that stays the source of truth. A push will be judged against every rule in one call and acknowledged only after its refs and its ledger entry commit together. Safe defaults will hold with no setup: the default branch refuses force pushes and deletion, and tags never move.

::: warning Partly built
The repository record and its operations are built. So are clone, fetch and push over HTTPS with a token and over SSH with a person's key or a deploy key, push mirrors to outside hosts, and reading branches, commits, files, comparisons and blame through the API. So are rules for branches and tags, which every push over HTTPS and SSH is judged against before it is applied: see [the transport](../../architecture/git/transport.md). Not built: pull requests and review, a merge the server makes, and pull mirrors. The rest of this page states the design that the code is written against; those guarantees are planned.
:::

**Up:** [Product model](../product-model.md)  
**Down:** [Git hosting architecture](../../architecture/git/index.md) · [Using Git hosting](../../guide/git-hosting.md)

**Git hosting** is the platform's built-in home for [repositories](../../glossary.md#repository): storage, pushes, rules, [pull requests](../../glossary.md#pull-request) and review. It is one choice. A **connection** links an Organization to an outside Git host instead, which stays the source of truth while pipelines, statuses and records work the same way.

## The problem it solves

A Git host that lets a force push or a pipeline token rewrite a protected branch loses history no one can recover. A host that keeps repositories on one server's disk has an outage when that server fails. Review that disappears after a rebase must be done again. The design protects every branch by default, judges every writer by one set of rules, stores repositories with no shared disk, and keeps review across revisions.

## What a person does

| Step | One developer | An enterprise |
|---|---|---|
| Start | Create a repository or connect the host they use; push. | Import many repositories with verification; connect several hosts. |
| Protect | Nothing to do: force push and default-branch deletion are refused. | Organization rules, evaluate-only mode, recorded bypass lists. |
| Review | Open a pull request from the terminal; merge after the Flight passes. | Required approvals, owners, required checks, a merge queue. |
| Integrate | Webhooks, tokens with expiry. | Mirrors, service accounts, agent identities, audited reads. |

## Guarantees

| Guarantee | Meaning | Held by |
|---|---|---|
| A push commits whole or not at all | All refs of a push move together. | [GIT-1](../../architecture/git/index.md#invariants) |
| History is protected by default | Force push and default-branch deletion are refused; tags do not move. | [GIT-2, GIT-3, GIT-5](../../architecture/git/index.md#invariants) |
| One judge for every writer | No credential kind skips a rule. | [GIT-6](../../architecture/git/index.md#invariants) |
| No disk is the only copy | Packs are in object storage before refs commit. | [GIT-9](../../architecture/git/index.md#invariants) |
| A merge lands what was checked | The gate holds for the exact head; the queue lands what it tested. | [GIT-21, GIT-27](../../architecture/git/review.md#invariants) |
| Outside hosts stay in charge | A connection never exceeds the person's rights there. | [GIT-45](../../architecture/git/access.md#invariants) |

## How it fits

```mermaid
%% alt: People and machines push to the built-in host or to an outside host; both feed pipelines; the outside host is reached only through a Station.
flowchart LR
  P["people, tokens, agents"]
  H["built-in Git host"]
  X["outside Git host"]
  F["pipelines"]
  T["Station"]
  P -- "push, review" --> H
  P -- "push, review" --> X
  H -- "events, clone tokens" --> F
  X -- "webhooks" --> F
  T -- "statuses, comments, clone" --> X
```

*Figure: the built-in host and an outside host feed pipelines the same way, and only a Station calls the outside host.*

## What it is not

It is not required: hosting with the platform is optional. It is not a package registry; stores for packages and images are specified with the [shared library](library.md#go-deeper) and the roadmap.

## Go deeper

- [Git hosting architecture](../../architecture/git/index.md), [Pull requests and review](../../architecture/git/review.md), [Git access and integration](../../architecture/git/access.md).
- [Using Git hosting](../../guide/git-hosting.md) and the [feature ledger](../../reference/feature-ledger.md).
