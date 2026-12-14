---
title: "Feature ledger: Git hosting"
level: reference
status: next
question: "Which capabilities of the original Launchway in git hosting does the rebuild keep, improve or replace, and where is each specified?"
---

# Feature ledger: Git hosting

**In short.** 115 capabilities of the original in this area: 59 kept, 53 improved, 3 replaced by another capability. Each row carries its own status: this area mixes rows that are built, being built and planned. The outcomes and statuses are explained on the [feature ledger](../feature-ledger.md).

**Up:** [Feature ledger](../feature-ledger.md)

### Repositories

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Git hosting that matches major hosts for repositories, pull requests and CI | Kept | [Git hosting: Repositories](../../architecture/git/index.md#repositories) | Planned |
| A repository records visibility, archived flag, default branch, clone addresses, whether forks are allowed, template flag, mirror flag, home, and fork or template lineage with fork point, who forked and when | Kept | [Git hosting: Repositories](../../architecture/git/index.md#repositories) | Building |
| Create a repository with owner, name, visibility and default branch | Improved: any permitted person creates; template and README start offered in the dialog | [Git hosting: Repositories](../../architecture/git/index.md#repositories) | Building |
| Read one repository or list every repository a person may read | Kept | [Git hosting: Repositories](../../architecture/git/index.md#repositories) | Building |
| Rich repository list with last Flight, open pull requests, last change, status and Project column | Kept | [Git hosting: Repositories](../../architecture/git/index.md#repositories) | Planned |
| List tabs All, Mine, Starred, Last visited, Unassigned, plus filters, sorts and paging kept in the address, refreshed on a timer | Kept | [Git hosting: Repositories](../../architecture/git/index.md#repositories) | Planned |
| Repository frame with name, Project tag, hosted-on line, mirror and archived marks, and a tab bar with counts | Kept | [Git hosting: Repositories](../../architecture/git/index.md#repositories) | Planned |
| Frame actions: star, run a pipeline, clone dialog with HTTPS and SSH tabs and copy, cut a release | Kept | [Git hosting: Repositories](../../architecture/git/index.md#repositories) | Planned |
| Overview cards: README, About, Latest Flight, Security, Tests and coverage, Deploys, Releases, open pull requests, Activity, Contributors, Dependencies | Kept | [Git hosting: Repositories](../../architecture/git/index.md#repositories) | Planned |
| Overview card that offers a pipeline to a repository that has none | Kept | [Git hosting: Repositories](../../architecture/git/index.md#repositories) | Planned |
| Home card counting hosted repositories without a pipeline, with add a pipeline and browse the code | Kept | [Git hosting: Repositories](../../architecture/git/index.md#repositories) | Planned |
| Repository description, topics, avatar and website shown in the header | Improved: added description, topics, avatar and website | [Git hosting: Repositories](../../architecture/git/index.md#repositories) | Planned |
| Language bar showing the top language shares | Kept | [Git hosting: Repositories](../../architecture/git/index.md#repositories) | Planned |
| Contributors over the last 90 days, computed in the background with pending, done and failed states and a retry | Kept | [Git hosting: Repositories](../../architecture/git/index.md#repositories) | Planned |
| Activity feed per repository and per owner, covering only repositories the caller may read and never naming unreadable ones | Improved: the owner feed gets a page | [Git hosting: Repositories](../../architecture/git/index.md#repositories) | Planned |
| Star a repository, with favorites kept per person and applied at once in the page | Kept | [Git hosting: Repositories](../../architecture/git/index.md#repositories) | Planned |
| Rename a repository with old-address redirects for Git, web and API until another repository takes the path | Improved: an old address is reserved until it is released or its days set end, so it cannot be taken over, and a change sent to it is refused with the current name | [Git hosting: Repositories](../../architecture/git/index.md#repositories) | Building |
| Old-address notice printed to a Git client that clones a renamed repository | Kept | [Git hosting: Repositories](../../architecture/git/index.md#repositories) | Planned |
| Transfer a repository to another owner after typing the full path to confirm | Kept | [Git hosting: Repositories](../../architecture/git/index.md#repositories) | Planned |
| Visibility private, internal or public, with anonymous read of public repositories | Kept | [Git hosting: Repositories](../../architecture/git/index.md#repositories) | Planned |
| Change the default branch by choosing from existing branches | Improved: the default branch can never be deleted by a push | [Git hosting: Repositories](../../architecture/git/index.md#repositories) | Planned |
| Archive and unarchive a repository so it is read-only and refuses pushes | Kept | [Git hosting: Repositories](../../architecture/git/index.md#repositories) | Building |
| Delete a repository to a trash with a purge time | Kept | [Git hosting: Repositories](../../architecture/git/index.md#repositories) | Building |
| Trash page to restore under a new name or purge for good after typing the path | Improved: restore and purge cannot race each other, and each refuses a stale read; the rights at the destination are checked once repositories sit in Project folders | [Git hosting: Repositories](../../architecture/git/index.md#repositories) | Building |
| Trash retention period, with purge that can restart at any point | Improved: retention is a visible setting | [Git hosting: Repositories](../../architecture/git/index.md#repositories) | Planned |
| Typed-path confirmations for archive, delete, transfer and purge, and confirmation prompts for other destructive actions | Kept | [Git hosting: Repositories](../../architecture/git/index.md#repositories) | Planned |
| Assign a repository to a Project folder, with a preview of what moving changes, assignment rules and organize proposals | Kept | [Git hosting: Repositories](../../architecture/git/index.md#repositories) | Planned |
| Folder pages that list a Project's repositories, with add and assign, and creating a Project from a hosted repository that has no pipeline | Kept | [Git hosting: Repositories](../../architecture/git/index.md#repositories) | Planned |
| Per-Organization cap on the number of repositories | Improved: a visible setting per Organization | [Git hosting: Repositories](../../architecture/git/index.md#repositories) | Planned |
| Global caps on repository size, repositories per owner and creations per minute | Improved: visible settings, plus a size quota per repository | [Git hosting: Repositories](../../architecture/git/index.md#repositories) | Planned |
| Repository inspections: start a scan Flight now and list the latest scans | Kept | [Git hosting: Repositories](../../architecture/git/index.md#repositories) | Planned |
| Mark a repository as a template and generate a new repository from it | Improved: a page and a README start for new repositories | [Git hosting: Repositories](../../architecture/git/index.md#repositories) | Planned |
| Repository settings grouped into sections: general, danger zone, branch rules, merging, owners, pipelines, environments, secrets, scanning, hooks, access, mirroring, imported history, Project | Kept | [Git hosting: Repositories](../../architecture/git/index.md#repositories) | Planned |
| Old settings addresses that open the matching settings section | Replaced by one clean settings address scheme with no legacy aliases | [Git hosting: Repositories](../../architecture/git/index.md#repositories) | Planned |
| Older stub pages for repository reviews and files marked coming soon | Replaced by real Git hosting pages built once, with no placeholder pages | [Git hosting: Repositories](../../architecture/git/index.md#repositories) | Planned |
| Setup guide steps that turn on Git hosting and bring in repositories | Kept | [Git hosting: Repositories](../../architecture/git/index.md#repositories) | Planned |
| In-app guide entries for the list, import, trash, settings, inbox, keys and connections pages, and learn-more links on repository pages | Improved: every Git page has a guide entry and a learn-more link | [Git hosting: Repositories](../../architecture/git/index.md#repositories) | Planned |
| Documentation pages for pull requests, browsing, editing, searching, forks, SSH, write-back, machine credentials, renaming, policies, trash, verified commits, webhooks, notices | Kept | [Git hosting: Repositories](../../architecture/git/index.md#repositories) | Planned |
| Documentation for mirrors, protected tags, code owners and import | Improved: added pages for each | [Git hosting: Repositories](../../architecture/git/index.md#repositories) | Planned |
| Command palette and global search over repositories, pull requests, people, folders, Flights and documentation, with go-to for every tab | Kept | [Git hosting: Repositories](../../architecture/git/index.md#repositories) | Planned |
| Shortcuts dialog and a key that jumps to a filter, with single-key shortcuts that can be turned off | Kept | [Git hosting: Repositories](../../architecture/git/index.md#repositories) | Planned |

### Storage

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Refs and the pack list in the database, immutable packs in blob storage, a disposable cache on each server | Improved: refs in PostgreSQL, packs in S3-compatible blob storage, no shared disk | [Git hosting: Storage](../../architecture/git/index.md#storage) | Planned |
| Pack bytes held as stored objects, not rows in the database | Kept | [Blob storage](../../concepts/blob.md) | Building |
| Store marker that refuses to host on the wrong blob store | Kept | [Git hosting: Storage](../../architecture/git/index.md#storage) | Planned |
| Pack states pending, live, retired and orphan, with collection of leftover packs after a delay | Kept | [Git hosting: Storage](../../architecture/git/index.md#storage) | Planned |
| Housekeeping rounds: repack when live packs pile up, collect retired packs, verify packs with a consistency check | Kept | [Git hosting: Storage](../../architecture/git/index.md#storage) | Planned |
| Maintenance lease so one server maintains a repository at a time | Kept | [Git hosting: Storage](../../architecture/git/index.md#storage) | Planned |
| Maintenance driven by a dirty set instead of scanning every repository | Improved: added | [Git hosting: Storage](../../architecture/git/index.md#storage) | Planned |
| Git cache with a size cap and eviction of least recently used entries, never deleting a lock it holds | Improved: every server cache is bounded by a visible setting | [Git hosting: Storage](../../architecture/git/index.md#storage) | Planned |
| Bitmaps and commit-graph files for large repositories | Improved: added, so fetches of large repositories stay cheap | [Git hosting: Storage](../../architecture/git/index.md#storage) | Planned |
| Home servers per repository, a site cache and cross-region replication | Improved: added | [Git hosting: Storage](../../architecture/git/index.md#storage) | Planned |
| Streaming of large pushes without holding them whole in memory | Improved: added | [Git hosting: Storage](../../architecture/git/index.md#storage) | Planned |
| Hosting settings: archive size cap, trash retention, stale-branch age | Improved: all visible settings with a page | [Git hosting: Storage](../../architecture/git/index.md#storage) | Planned |
| Git hosting configuration form with public URL, default owner, size caps, rate limits, concurrency, cache, maintenance interval and SSH settings | Kept | [Git hosting: Storage](../../architecture/git/index.md#storage) | Planned |

### Push path

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Smart push over HTTPS and SSH that connects, authenticates, authorizes and admits a push | Kept | [Git hosting: Push path](../../architecture/git/index.md#push-path) | Planned |
| Same answer for a missing and a private repository, so existence does not leak | Kept | [Git hosting: Push path](../../architecture/git/index.md#push-path) | Planned |
| Pushes refused for archived repositories, mirrors, read-only keys and Flight credentials | Kept | [Git hosting: Push path](../../architecture/git/index.md#push-path) | Planned |
| Commit authors mapped from verified addresses only, kept separate from committers, with an unmapped author holding a regulated-data Clearance | Kept | [Git hosting: Push path](../../architecture/git/index.md#push-path) | Planned |
| Concurrency slots with a fair share per caller, a wait limit and a retry hint | Improved: limits are visible settings | [Git hosting: Push path](../../architecture/git/index.md#push-path) | Planned |
| Timeouts and size limits on advertisement, idle time, total time, push size and fetch body | Improved: every limit is a visible setting | [Git hosting: Push path](../../architecture/git/index.md#push-path) | Planned |
| Per-push pack size and repository size caps checked before the pack is stored | Kept | [Git hosting: Push path](../../architecture/git/index.md#push-path) | Planned |
| Large push cap, shown to the person who pushes | Improved: visible setting | [Git hosting: Push path](../../architecture/git/index.md#push-path) | Planned |
| Limits on push size, file type and path rules | Improved: added, as visible per-repository settings | [Git hosting: Push path](../../architecture/git/index.md#push-path) | Planned |
| One policy decision per push covering every ref update, reading changed files from the quarantine | Kept | [Git hosting: Push path](../../architecture/git/index.md#push-path) | Planned |
| A push is refused when the policy or its rules cannot be read | Kept | [Git hosting: Push path](../../architecture/git/index.md#push-path) | Planned |
| Every server-side write, including fork sync, passes the push policy | Improved: one policy path for every write | [Git hosting: Push path](../../architecture/git/index.md#push-path) | Planned |
| A push that updates several refs commits all of them or none, never some | Improved: every push is one transaction, atomic or not | [Entry ledger](../../concepts/ledger.md) | Building |
| Per-ref compare-and-swap with a ref log and tombstones | Improved: added | [Entry ledger](../../concepts/ledger.md) | Building |
| A push that loses a race changes nothing and reports it, and an unknown outcome is reported as such | Kept | [Git hosting: Push path](../../architecture/git/index.md#push-path) | Planned |
| Notice lines after a push with the address to open a pull request | Kept | [Git hosting: Push path](../../architecture/git/index.md#push-path) | Planned |
| Push options accepted from the client, limited in count | Kept | [Git hosting: Push path](../../architecture/git/index.md#push-path) | Planned |
| Audit entry for every push with result, refs, actor, address and credential note | Kept | [Audit trail](../../concepts/audit-trail.md) | Building |
| Audit of refused reads | Improved: read audit added | [Audit trail](../../concepts/audit-trail.md) | Building |
| After-commit work: tell push mirrors, send webhooks, update pull request heads and revisions, link work items from commit messages | Kept | [Git hosting: Push path](../../architecture/git/index.md#push-path) | Planned |
| Push consequences such as starting Flights survive a restart | Improved: durable follow-up | [Git hosting: Push path](../../architecture/git/index.md#push-path) | Planned |
| Merges, auto-merge and web edits run the same after-commit work as pushes | Kept | [Git hosting: Push path](../../architecture/git/index.md#push-path) | Planned |
| Software graph refreshed after a push to the default branch | Kept | [Git hosting: Push path](../../architecture/git/index.md#push-path) | Planned |
| A push wakes the pipelines that watch the repository so a Flight starts at once | Replaced by direct trigger events, with no polling loop | [Git hosting: Push path](../../architecture/git/index.md#push-path) | Planned |
| Git operation metrics for count, duration and bytes | Improved: emitted for SSH as well as HTTPS | [Git hosting: Push path](../../architecture/git/index.md#push-path) | Planned |

### Ref rules

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Force push to a branch | Improved: refused by default, allowed only by an explicit rule | [Git hosting: Ref rules](../../architecture/git/index.md#ref-rules) | Planned |
| Delete the default branch by pushing | Improved: refused always, whatever rules exist | [Git hosting: Ref rules](../../architecture/git/index.md#ref-rules) | Planned |
| Pipeline and deploy credentials pushing to branches and tags | Improved: judged by the same rules as people, with no bypass of protection or verified-only | [Git hosting: Ref rules](../../architecture/git/index.md#ref-rules) | Planned |
| Pushes to ref namespaces outside branches and tags, such as notes or arbitrary names | Improved: a closed list of namespaces; anything else is refused | [Git hosting: Ref rules](../../architecture/git/index.md#ref-rules) | Planned |
| Moving or deleting a tag | Improved: tags are immutable by default | [Git hosting: Ref rules](../../architecture/git/index.md#ref-rules) | Planned |
| Reserved refs for pull requests and imports that only the server writes | Kept | [Git hosting: Ref rules](../../architecture/git/index.md#ref-rules) | Planned |
| Repository head always follows the repository's chosen default branch | Improved: the stored head matches the default branch | [Git hosting: Ref rules](../../architecture/git/index.md#ref-rules) | Planned |
| Server-made moves (auto-merge, queue, web edits, branch create and delete, suggestion apply) judged by the same rules as pushes | Kept | [Git hosting: Ref rules](../../architecture/git/index.md#ref-rules) | Planned |
| Update branch, conflict resolution and suggestion apply honor the verified-only rule | Improved: no server-made move skips signing rules | [Git hosting: Ref rules](../../architecture/git/index.md#ref-rules) | Planned |
| Requirements proposal writes a branch | Improved: judged by the same ref rules | [Git hosting: Ref rules](../../architecture/git/index.md#ref-rules) | Planned |
| Pipelines create tags only where a protected-tag rule names them | Kept | [Git hosting: Ref rules](../../architecture/git/index.md#ref-rules) | Planned |

### Branch and tag protection

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Protected branch patterns with no deletion and direct push by repository administrators only | Improved: protection can be on by default for the default branch | [Git hosting: Branch and tag protection](../../architecture/git/index.md#branch-and-tag-protection) | Planned |
| Merge rules per branch pattern: approval count and role, required checks, checks by path, up to date, resolved threads, no self approval, owner approval, administrator bypass, with an editor page | Improved: rules have bypass lists, Organization rules and an evaluate-only mode | [Git hosting: Branch and tag protection](../../architecture/git/index.md#branch-and-tag-protection) | Planned |
| More merge rules: latest push approved by another person, dismiss stale approvals, merge queue, signed commits, verified push | Kept | [Git hosting: Branch and tag protection](../../architecture/git/index.md#branch-and-tag-protection) | Planned |
| Protected branch rules with required checks and a writer list that lets pipeline identities write protected branches for GitOps | Improved: allowed only by an explicit bypass entry; same rules as people otherwise | [Git hosting: Branch and tag protection](../../architecture/git/index.md#branch-and-tag-protection) | Planned |
| A writer rule on an unprotected branch warns instead of silently admitting nothing | Improved: warning | [Git hosting: Branch and tag protection](../../architecture/git/index.md#branch-and-tag-protection) | Planned |
| Pipeline writer rules limiting a deploy credential to Project, branch and file globs | Improved: a page, not only API and CLI | [Git hosting: Branch and tag protection](../../architecture/git/index.md#branch-and-tag-protection) | Planned |
| Protected tags per pattern with create role, change role and pipelines allowed to create or change | Improved: tags are immutable by default and pipeline tokens are judged by the same rules as people | [Git hosting: Branch and tag protection](../../architecture/git/index.md#branch-and-tag-protection) | Planned |
| Protection rules fail closed when they cannot be read | Kept | [Git hosting: Branch and tag protection](../../architecture/git/index.md#branch-and-tag-protection) | Planned |
| Organization-wide rulesets with an evaluate mode and bypass lists | Improved: added | [Git hosting: Branch and tag protection](../../architecture/git/index.md#branch-and-tag-protection) | Planned |
| Per-person allow lists, protected file paths, and a rule that the author matches the pusher | Improved: added | [Git hosting: Branch and tag protection](../../architecture/git/index.md#branch-and-tag-protection) | Planned |
| Branch rules kept in a reviewed file in Git | Improved: added | [Git hosting: Branch and tag protection](../../architecture/git/index.md#branch-and-tag-protection) | Planned |

### Signed commits

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| People register signing keys of SSH or OpenPGP kind, by purpose (fingerprint, expiry, add, revoke, delete) so commits and tags show as verified, and later commits show a revoked key | Kept | [Git hosting: Signed commits](../../architecture/git/index.md#signed-commits) | Planned |
| Weak key types are refused when adding signing keys | Improved: same key-strength rules as SSH access keys | [Git hosting: Signed commits](../../architecture/git/index.md#signed-commits) | Planned |
| The installation holds its own sealed signing key that signs platform-made commits, tags, merge commits and web edits, published at a well-known address | Improved: one key per Organization | [Git hosting: Signed commits](../../architecture/git/index.md#signed-commits) | Planned |
| Verified signature results are cached per object | Kept | [Git hosting: Signed commits](../../architecture/git/index.md#signed-commits) | Planned |
| Signature verification with badges on commit lists, commit page and pull request commits, with a click-to-explain popover | Kept | [Git hosting: Signed commits](../../architecture/git/index.md#signed-commits) | Planned |
| Signing keys and verification walled per Organization | Improved: walled per Organization | [Organizations and isolation](../../concepts/tenancy.md) | Built |
| Verified-only push that refuses unverified commits even from administrators | Kept | [Git hosting: Signed commits](../../architecture/git/index.md#signed-commits) | Planned |
| Verified-only rule on web edits so an edit is never silently unsigned | Improved: web edits are signed or refused | [Git hosting: Signed commits](../../architecture/git/index.md#signed-commits) | Planned |

### Forks

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Fork a repository, list forks, see status and sync a fork | Kept | [Git hosting: Forks](../../architecture/git/index.md#forks) | Planned |
| Fork settings per owner and per repository | Improved: a settings page | [Git hosting: Forks](../../architecture/git/index.md#forks) | Planned |
| Fork pull request gate: restricted Flight with the default branch pipeline and approval for a first-time contributor | Kept | [Git hosting: Forks](../../architecture/git/index.md#forks) | Planned |
| Let the pipeline of a fork's pull request run for its current head when its author has none merged; the Flight stays restricted with no secrets and no Launches | Kept | [Git hosting: Forks](../../architecture/git/index.md#forks) | Planned |
| Maintainer edits on a fork pull request and approving a fork Flight | Improved: a page, not only API | [Git hosting: Forks](../../architecture/git/index.md#forks) | Planned |
| Opening a pull request from a fork without revealing whether a private repository exists | Improved: no existence leak | [Git hosting: Forks](../../architecture/git/index.md#forks) | Planned |
