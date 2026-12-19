---
title: "Feature ledger: Git: SSH, mirrors, import and large files"
level: reference
status: next
question: "Which capabilities does the platform specify in git: SSH, mirrors, import and large files, and where is each specified?"
---

# Feature ledger: Git: SSH, mirrors, import and large files

**In short.** 21 capabilities in this area. Every row is planned: the Git listener serves public fetch only. The design notes and statuses are explained on the [feature ledger](../feature-ledger.md).

**Up:** [Feature ledger](../feature-ledger.md)

### SSH transport and keys

| Capability | Design note | Specified in | Status |
|---|---|---|---|
| Clone, fetch and push over SSH on a listener of its own | - | [Git transport: Request](../../architecture/git/transport.md#request) | Planned |
| A person adds SSH keys to their account, each with a title and a last-used time, and removes them | - | [Git access and integration: Keys and tokens](../../architecture/git/access.md#keys-and-tokens) | Planned |
| A deploy key gives read or read and write access to one repository | - | [Git access and integration: Keys and tokens](../../architecture/git/access.md#keys-and-tokens) | Planned |
| A key can be limited to read, and can expire | - | [Git access and integration: Keys and tokens](../../architecture/git/access.md#keys-and-tokens) | Planned |
| Weak key types are refused when a key is added | - | [Git access and integration: Keys and tokens](../../architecture/git/access.md#keys-and-tokens) | Planned |
| Server host keys are kept across upgrades, shown as fingerprints, and rotated with notice | - | [Git access and integration: Keys and tokens](../../architecture/git/access.md#keys-and-tokens) | Planned |
| The same ref rules judge a push over SSH, a push over HTTPS and a move the server makes itself | - | [Git access and integration: Clone protocols](../../architecture/git/access.md#clone-protocols) | Planned |
| Commits signed with an SSH key are verified | - | [Git access and integration: Keys and tokens](../../architecture/git/access.md#keys-and-tokens) | Planned |

### Mirrors

| Capability | Design note | Specified in | Status |
|---|---|---|---|
| A push mirror sends a repository to an outside Git host after every change; a Station does the push, never the server | - | [Git access and integration: Mirroring](../../architecture/git/access.md#mirroring) | Planned |
| The credential of a mirror is a vault entry bound to the target host, opened only on the Station that pushes, and never kept in the mirror record | - | [Git access and integration: Mirroring](../../architecture/git/access.md#mirroring) | Planned |
| Each mirror shows its last success, its lag and its last failure on the repository and in the graph | - | [Git access and integration: Mirroring](../../architecture/git/access.md#mirroring) | Planned |
| A failed mirror push is retried with backoff and reported through notifications | - | [Git access and integration: Mirroring](../../architecture/git/access.md#mirroring) | Planned |
| A pull mirror keeps a read-only repository in step with an outside repository, on a schedule or on demand | - | [Git access and integration: Mirroring](../../architecture/git/access.md#mirroring) | Planned |

### Import and export

| Capability | Design note | Specified in | Status |
|---|---|---|---|
| Import a repository from another host with all of its branches, tags and notes | - | [Git access and integration: Import and export](../../architecture/git/access.md#import-and-export) | Planned |
| Bring over pull requests and their review comments where the other host offers them | - | [Git access and integration: Import and export](../../architecture/git/access.md#import-and-export) | Planned |
| Every imported repository is verified: each ref is compared with the source and an integrity report is kept with the record | - | [Git access and integration: Import and export](../../architecture/git/access.md#import-and-export) | Planned |
| Import many repositories in one run, with a report for each | - | [Git access and integration: Import and export](../../architecture/git/access.md#import-and-export) | Planned |
| Export a repository as a complete bundle | - | [Git access and integration: Import and export](../../architecture/git/access.md#import-and-export) | Planned |

### Large files and locking

| Capability | Design note | Specified in | Status |
|---|---|---|---|
| Large-file storage served for a repository, with the objects held in blob storage and encrypted for the Organization | - | [Git access and integration: Large files and locking](../../architecture/git/access.md#large-files-and-locking) | Planned |
| Large-file objects count against the Organization quota and are verified by hash when uploaded | - | [Git access and integration: Large files and locking](../../architecture/git/access.md#large-files-and-locking) | Planned |
| File locking: lock a path, list locks, and let an administrator break one | - | [Git access and integration: Large files and locking](../../architecture/git/access.md#large-files-and-locking) | Planned |
