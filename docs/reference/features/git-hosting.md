---
title: "Feature ledger: Git hosting"
level: reference
status: next
question: "Which capabilities does the platform specify in git hosting, and where is each specified?"
---

# Feature ledger: Git hosting

**In short.** 43 capabilities in this area. Each row carries its own status: this area mixes rows that are built, being built and planned. The design notes and statuses are explained on the [feature ledger](../feature-ledger.md).

**Up:** [Feature ledger](../feature-ledger.md)

### Repositories

| Capability | Design note | Specified in | Status |
|---|---|---|---|
| Git hosting that matches major hosts for repositories, pull requests and CI | - | [Git hosting: Repositories](../../architecture/git/index.md#repositories) | Planned |
| A repository records visibility, archived flag, default branch, clone addresses, whether forks are allowed, template flag, mirror flag, home, and fork or template lineage with fork point, who forked and when | - | [Git hosting: Repositories](../../architecture/git/index.md#repositories) | Building |
| Create a repository with owner, name, visibility and default branch | Any permitted person creates | [Git hosting: Repositories](../../architecture/git/index.md#repositories) | Built |
| Template and README start offered when a repository is created | Offered in the creation dialog | [Git hosting: Repositories](../../architecture/git/index.md#repositories) | Planned |
| Read one repository or list every repository a person may read | - | [Git hosting: Repositories](../../architecture/git/index.md#repositories) | Built |
| Rich repository list with last Flight, open pull requests, last change, status and Project column | - | [Git hosting: Repositories](../../architecture/git/index.md#repositories) | Planned |
| Repository frame with name, Project tag, hosted-on line, mirror and archived marks, and a tab bar with counts | - | [Git hosting: Repositories](../../architecture/git/index.md#repositories) | Planned |
| Frame actions: star, run a pipeline, clone dialog with HTTPS and SSH tabs and copy, cut a release | - | [Git hosting: Repositories](../../architecture/git/index.md#repositories) | Planned |
| Repository description, topics, avatar and website shown in the header | Added description, topics, avatar and website | [Git hosting: Repositories](../../architecture/git/index.md#repositories) | Planned |
| Rename a repository; the old name keeps leading to it and stays reserved for it until it is released or ends after a number of days that is set | An old name cannot be taken over while it is reserved | [Git hosting: Repositories](../../architecture/git/index.md#repositories) | Built |
| Old-address redirects for Git, web and API, and a change sent to an old name is refused with the current name | - | [Git hosting: Repositories](../../architecture/git/index.md#repositories) | Planned |
| Old-address notice printed to a Git client that clones a renamed repository | - | [Git hosting: Repositories](../../architecture/git/index.md#repositories) | Planned |
| Visibility private, internal or public, with anonymous read of public repositories | Set by its own operation with its own permission; anonymous clone and fetch of public repositories work. A restored repository returns private. Internal is kept as a value and is not yet judged apart from private | [Git hosting: Repositories](../../architecture/git/index.md#repositories) | Building |
| Change the default branch by choosing from existing branches | The default branch can never be deleted by a push | [Git hosting: Repositories](../../architecture/git/index.md#repositories) | Planned |
| Archive and unarchive a repository so it is read-only and refuses pushes | - | [Git hosting: Repositories](../../architecture/git/index.md#repositories) | Building |
| Delete a repository to a trash, where it holds no name until it is restored or purged | - | [Git hosting: Repositories](../../architecture/git/index.md#repositories) | Built |
| Trash page to restore under a new name or purge for good after typing the path | Restore and purge cannot race each other, and each refuses a stale read; the rights at the destination are checked once repositories sit in Project folders | [Git hosting: Repositories](../../architecture/git/index.md#repositories) | Building |
| Trash retention period, with purge that can restart at any point | Retention is a visible setting | [Git hosting: Repositories](../../architecture/git/index.md#repositories) | Planned |

### Storage

| Capability | Design note | Specified in | Status |
|---|---|---|---|
| Refs and the pack list in the database, immutable packs in blob storage, a disposable cache on each server | Refs in PostgreSQL, packs in S3-compatible blob storage, no shared disk | [Git hosting: Storage](../../architecture/git/index.md#storage) | Planned |
| Pack bytes held as stored objects, not rows in the database | - | [Blob storage](../../concepts/blob.md) | Building |
| Store marker that refuses to host on the wrong blob store | - | [Git hosting: Storage](../../architecture/git/index.md#storage) | Planned |
| Pack states pending, live, retired and orphan, with collection of leftover packs after a delay | - | [Git hosting: Storage](../../architecture/git/index.md#storage) | Planned |
| Streaming of large pushes without holding them whole in memory | Added | [Git hosting: Storage](../../architecture/git/index.md#storage) | Planned |

### Push path

| Capability | Design note | Specified in | Status |
|---|---|---|---|
| Smart push over HTTPS and SSH that connects, authenticates, authorizes and admits a push | Push works with a token and with an SSH key; the one-call judgment against rules is not built | [Git hosting: Push path](../../architecture/git/index.md#push-path) | Building |
| Same answer for a missing and a private repository, so existence does not leak | - | [Git hosting: Push path](../../architecture/git/index.md#push-path) | Built |
| Pushes refused for archived repositories, mirrors, read-only keys and Flight credentials | - | [Git hosting: Push path](../../architecture/git/index.md#push-path) | Planned |
| Concurrency slots with a fair share per caller, a wait limit and a retry hint | Limits are visible settings | [Git hosting: Push path](../../architecture/git/index.md#push-path) | Built |
| Timeouts and size limits on advertisement, idle time, total time, push size and fetch body | Every limit is a visible setting | [Git hosting: Push path](../../architecture/git/index.md#push-path) | Built |
| Per-push pack size and repository size caps checked before the pack is stored | - | [Git hosting: Push path](../../architecture/git/index.md#push-path) | Planned |
| One policy decision per push covering every ref update, reading changed files from the quarantine | - | [Git hosting: Push path](../../architecture/git/index.md#push-path) | Planned |
| A push is refused when the policy or its rules cannot be read | - | [Git hosting: Push path](../../architecture/git/index.md#push-path) | Planned |
| A push that updates several refs commits all of them or none, never some | Every push is one transaction, atomic or not | [Entry ledger](../../concepts/ledger.md) | Building |
| Per-ref compare-and-swap with a ref log and tombstones | Added | [Entry ledger](../../concepts/ledger.md) | Building |
| A push that loses a race changes nothing and reports it, and an unknown outcome is reported as such | - | [Git hosting: Push path](../../architecture/git/index.md#push-path) | Planned |
| Notice lines after a push with the address to open a pull request | - | [Git hosting: Push path](../../architecture/git/index.md#push-path) | Planned |
| Audit entry for every push with result, refs, actor, address and credential note | - | [Audit trail](../../concepts/audit-trail.md) | Building |
| Audit of refused reads | Read audit added | [Audit trail](../../concepts/audit-trail.md) | Building |

### Ref rules

| Capability | Design note | Specified in | Status |
|---|---|---|---|
| Force push to a branch | Refused by default, allowed only by an explicit rule | [Git hosting: Ref rules](../../architecture/git/index.md#ref-rules) | Building |
| Delete the default branch by pushing | Refused always, whatever rules exist | [Git hosting: Ref rules](../../architecture/git/index.md#ref-rules) | Building |
| Moving or deleting a tag | Tags are immutable by default | [Git hosting: Ref rules](../../architecture/git/index.md#ref-rules) | Building |
| Reserved refs for pull requests and imports that only the server writes | - | [Git hosting: Ref rules](../../architecture/git/index.md#ref-rules) | Planned |
| Repository head always follows the repository's chosen default branch | The stored head matches the default branch, so a clone checks it out | [Git hosting: Ref rules](../../architecture/git/index.md#ref-rules) | Building |

### Signed commits

| Capability | Design note | Specified in | Status |
|---|---|---|---|
| Signing keys and verification walled per Organization | Walled per Organization | [Organizations and isolation](../../concepts/tenancy.md) | Built |
