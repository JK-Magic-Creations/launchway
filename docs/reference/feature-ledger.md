---
title: "Feature ledger"
level: reference
status: next
question: "Which capabilities of the original Launchway does the rebuild keep, improve or replace, and where is each specified?"
---

# Feature ledger

**Question.** Which capabilities of the original Launchway does the rebuild keep, improve or replace, and where is each specified?

The rebuild loses no capability of the original. This page lists every capability of the original's pipelines, delivery, Stations, shared library, extensions and Git hosting, one row each, with what the rebuild does with it and the section that specifies it. Each Outcome is one of:

- **Kept**: the rebuild does the same.
- **Improved**: the rebuild does it with a change stated in the row.
- **Replaced by**: another capability covers the need, named in the row.

Status is **Planned** (specified, not built), **Building** (on a branch or partly on `main`) or **Built** (on `main`, carried by the kernel part linked). A row that names a planned capability does not describe working software.

Capabilities the original promised but never finished are listed with the outcome the rebuild gives them. Undecided questions that affect a row are on [open decisions](../open-decisions.md); the order of work is on the [roadmap](../roadmap.md).

**Up:** [Reference](index.md) · [Roadmap](../roadmap.md)

## Git hosting

### Repositories

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Git hosting that matches major hosts for repositories, pull requests and CI | Kept | [Git hosting: Repositories](../architecture/git/index.md#repositories) | Planned |
| A repository records visibility, archived flag, default branch, clone addresses, whether forks are allowed, template flag, mirror flag, home, and fork or template lineage with fork point, who forked and when | Kept | [Git hosting: Repositories](../architecture/git/index.md#repositories) | Planned |
| Create a repository with owner, name, visibility and default branch | Improved: any permitted person creates; template and README start offered in the dialog | [Git hosting: Repositories](../architecture/git/index.md#repositories) | Planned |
| Read one repository or list every repository a person may read | Kept | [Git hosting: Repositories](../architecture/git/index.md#repositories) | Planned |
| Rich repository list with last Flight, open pull requests, last change, status and Project column | Kept | [Git hosting: Repositories](../architecture/git/index.md#repositories) | Planned |
| List tabs All, Mine, Starred, Last visited, Unassigned, plus filters, sorts and paging kept in the address, refreshed on a timer | Kept | [Git hosting: Repositories](../architecture/git/index.md#repositories) | Planned |
| Repository frame with name, Project tag, hosted-on line, mirror and archived marks, and a tab bar with counts | Kept | [Git hosting: Repositories](../architecture/git/index.md#repositories) | Planned |
| Frame actions: star, run a pipeline, clone dialog with HTTPS and SSH tabs and copy, cut a release | Kept | [Git hosting: Repositories](../architecture/git/index.md#repositories) | Planned |
| Overview cards: README, About, Latest Flight, Security, Tests and coverage, Deploys, Releases, open pull requests, Activity, Contributors, Dependencies | Kept | [Git hosting: Repositories](../architecture/git/index.md#repositories) | Planned |
| Overview card that offers a pipeline to a repository that has none | Kept | [Git hosting: Repositories](../architecture/git/index.md#repositories) | Planned |
| Home card counting hosted repositories without a pipeline, with add a pipeline and browse the code | Kept | [Git hosting: Repositories](../architecture/git/index.md#repositories) | Planned |
| Repository description, topics, avatar and website shown in the header | Improved: added description, topics, avatar and website | [Git hosting: Repositories](../architecture/git/index.md#repositories) | Planned |
| Language bar showing the top language shares | Kept | [Git hosting: Repositories](../architecture/git/index.md#repositories) | Planned |
| Contributors over the last 90 days, computed in the background with pending, done and failed states and a retry | Kept | [Git hosting: Repositories](../architecture/git/index.md#repositories) | Planned |
| Activity feed per repository and per owner, covering only repositories the caller may read and never naming unreadable ones | Improved: the owner feed gets a page | [Git hosting: Repositories](../architecture/git/index.md#repositories) | Planned |
| Star a repository, with favorites kept per person and applied at once in the page | Kept | [Git hosting: Repositories](../architecture/git/index.md#repositories) | Planned |
| Rename a repository with old-address redirects for Git, web and API until another repository takes the path | Kept | [Git hosting: Repositories](../architecture/git/index.md#repositories) | Planned |
| Old-address notice printed to a Git client that clones a renamed repository | Kept | [Git hosting: Repositories](../architecture/git/index.md#repositories) | Planned |
| Transfer a repository to another owner after typing the full path to confirm | Kept | [Git hosting: Repositories](../architecture/git/index.md#repositories) | Planned |
| Visibility private, internal or public, with anonymous read of public repositories | Kept | [Git hosting: Repositories](../architecture/git/index.md#repositories) | Planned |
| Change the default branch by choosing from existing branches | Improved: the default branch can never be deleted by a push | [Git hosting: Repositories](../architecture/git/index.md#repositories) | Planned |
| Archive and unarchive a repository so it is read-only and refuses pushes | Kept | [Git hosting: Repositories](../architecture/git/index.md#repositories) | Planned |
| Delete a repository to a trash with a purge time | Kept | [Git hosting: Repositories](../architecture/git/index.md#repositories) | Planned |
| Trash page to restore under a new name or purge for good after typing the path | Improved: restore checks the destination rights and cannot race a purge | [Git hosting: Repositories](../architecture/git/index.md#repositories) | Planned |
| Trash retention period, with purge that can restart at any point | Improved: retention is a visible setting | [Git hosting: Repositories](../architecture/git/index.md#repositories) | Planned |
| Typed-path confirmations for archive, delete, transfer and purge, and confirmation prompts for other destructive actions | Kept | [Git hosting: Repositories](../architecture/git/index.md#repositories) | Planned |
| Assign a repository to a Project folder, with a preview of what moving changes, assignment rules and organize proposals | Kept | [Git hosting: Repositories](../architecture/git/index.md#repositories) | Planned |
| Folder pages that list a Project's repositories, with add and assign, and creating a Project from a hosted repository that has no pipeline | Kept | [Git hosting: Repositories](../architecture/git/index.md#repositories) | Planned |
| Per-Organization cap on the number of repositories | Improved: a visible setting per Organization | [Git hosting: Repositories](../architecture/git/index.md#repositories) | Planned |
| Global caps on repository size, repositories per owner and creations per minute | Improved: visible settings, plus a size quota per repository | [Git hosting: Repositories](../architecture/git/index.md#repositories) | Planned |
| Repository inspections: start a scan Flight now and list the latest scans | Kept | [Git hosting: Repositories](../architecture/git/index.md#repositories) | Planned |
| Mark a repository as a template and generate a new repository from it | Improved: a page and a README start for new repositories | [Git hosting: Repositories](../architecture/git/index.md#repositories) | Planned |
| Repository settings grouped into sections: general, danger zone, branch rules, merging, owners, pipelines, environments, secrets, scanning, hooks, access, mirroring, imported history, Project | Kept | [Git hosting: Repositories](../architecture/git/index.md#repositories) | Planned |
| Old settings addresses that open the matching settings section | Replaced by one clean settings address scheme with no legacy aliases | [Git hosting: Repositories](../architecture/git/index.md#repositories) | Planned |
| Older stub pages for repository reviews and files marked coming soon | Replaced by real Git hosting pages built once, with no placeholder pages | [Git hosting: Repositories](../architecture/git/index.md#repositories) | Planned |
| Setup guide steps that turn on Git hosting and bring in repositories | Kept | [Git hosting: Repositories](../architecture/git/index.md#repositories) | Planned |
| In-app guide entries for the list, import, trash, settings, inbox, keys and connections pages, and learn-more links on repository pages | Improved: every Git page has a guide entry and a learn-more link | [Git hosting: Repositories](../architecture/git/index.md#repositories) | Planned |
| Documentation pages for pull requests, browsing, editing, searching, forks, SSH, write-back, machine credentials, renaming, policies, trash, verified commits, webhooks, notices | Kept | [Git hosting: Repositories](../architecture/git/index.md#repositories) | Planned |
| Documentation for mirrors, protected tags, code owners and import | Improved: added pages for each | [Git hosting: Repositories](../architecture/git/index.md#repositories) | Planned |
| Command palette and global search over repositories, pull requests, people, folders, Flights and documentation, with go-to for every tab | Kept | [Git hosting: Repositories](../architecture/git/index.md#repositories) | Planned |
| Shortcuts dialog and a key that jumps to a filter, with single-key shortcuts that can be turned off | Kept | [Git hosting: Repositories](../architecture/git/index.md#repositories) | Planned |

### Storage

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Refs and the pack list in the database, immutable packs in blob storage, a disposable cache on each server | Improved: refs in PostgreSQL, packs in S3-compatible blob storage, no shared disk | [Git hosting: Storage](../architecture/git/index.md#storage) | Planned |
| Pack bytes held as stored objects, not rows in the database | Kept | [Blob storage](../concepts/blob.md) | Building |
| Store marker that refuses to host on the wrong blob store | Kept | [Git hosting: Storage](../architecture/git/index.md#storage) | Planned |
| Pack states pending, live, retired and orphan, with collection of leftover packs after a delay | Kept | [Git hosting: Storage](../architecture/git/index.md#storage) | Planned |
| Housekeeping rounds: repack when live packs pile up, collect retired packs, verify packs with a consistency check | Kept | [Git hosting: Storage](../architecture/git/index.md#storage) | Planned |
| Maintenance lease so one server maintains a repository at a time | Kept | [Git hosting: Storage](../architecture/git/index.md#storage) | Planned |
| Maintenance driven by a dirty set instead of scanning every repository | Improved: added | [Git hosting: Storage](../architecture/git/index.md#storage) | Planned |
| Git cache with a size cap and eviction of least recently used entries, never deleting a lock it holds | Improved: every server cache is bounded by a visible setting | [Git hosting: Storage](../architecture/git/index.md#storage) | Planned |
| Bitmaps and commit-graph files for large repositories | Improved: added, so fetches of large repositories stay cheap | [Git hosting: Storage](../architecture/git/index.md#storage) | Planned |
| Home servers per repository, a site cache and cross-region replication | Improved: added | [Git hosting: Storage](../architecture/git/index.md#storage) | Planned |
| Streaming of large pushes without holding them whole in memory | Improved: added | [Git hosting: Storage](../architecture/git/index.md#storage) | Planned |
| Hosting settings: archive size cap, trash retention, stale-branch age | Improved: all visible settings with a page | [Git hosting: Storage](../architecture/git/index.md#storage) | Planned |
| Git hosting configuration form with public URL, default owner, size caps, rate limits, concurrency, cache, maintenance interval and SSH settings | Kept | [Git hosting: Storage](../architecture/git/index.md#storage) | Planned |

### Push path

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Smart push over HTTPS and SSH that connects, authenticates, authorizes and admits a push | Kept | [Git hosting: Push path](../architecture/git/index.md#push-path) | Planned |
| Same answer for a missing and a private repository, so existence does not leak | Kept | [Git hosting: Push path](../architecture/git/index.md#push-path) | Planned |
| Pushes refused for archived repositories, mirrors, read-only keys and Flight credentials | Kept | [Git hosting: Push path](../architecture/git/index.md#push-path) | Planned |
| Commit authors mapped from verified addresses only, kept separate from committers, with an unmapped author holding a regulated-data Clearance | Kept | [Git hosting: Push path](../architecture/git/index.md#push-path) | Planned |
| Concurrency slots with a fair share per caller, a wait limit and a retry hint | Improved: limits are visible settings | [Git hosting: Push path](../architecture/git/index.md#push-path) | Planned |
| Timeouts and size limits on advertisement, idle time, total time, push size and fetch body | Improved: every limit is a visible setting | [Git hosting: Push path](../architecture/git/index.md#push-path) | Planned |
| Per-push pack size and repository size caps checked before the pack is stored | Kept | [Git hosting: Push path](../architecture/git/index.md#push-path) | Planned |
| Large push cap, shown to the person who pushes | Improved: visible setting | [Git hosting: Push path](../architecture/git/index.md#push-path) | Planned |
| Limits on push size, file type and path rules | Improved: added, as visible per-repository settings | [Git hosting: Push path](../architecture/git/index.md#push-path) | Planned |
| One policy decision per push covering every ref update, reading changed files from the quarantine | Kept | [Git hosting: Push path](../architecture/git/index.md#push-path) | Planned |
| A push is refused when the policy or its rules cannot be read | Kept | [Git hosting: Push path](../architecture/git/index.md#push-path) | Planned |
| Every server-side write, including fork sync, passes the push policy | Improved: one policy path for every write | [Git hosting: Push path](../architecture/git/index.md#push-path) | Planned |
| A push that updates several refs commits all of them or none, never some | Improved: every push is one transaction, atomic or not | [Entry ledger](../concepts/ledger.md) | Building |
| Per-ref compare-and-swap with a ref log and tombstones | Improved: added | [Entry ledger](../concepts/ledger.md) | Building |
| A push that loses a race changes nothing and reports it, and an unknown outcome is reported as such | Kept | [Git hosting: Push path](../architecture/git/index.md#push-path) | Planned |
| Notice lines after a push with the address to open a pull request | Kept | [Git hosting: Push path](../architecture/git/index.md#push-path) | Planned |
| Push options accepted from the client, limited in count | Kept | [Git hosting: Push path](../architecture/git/index.md#push-path) | Planned |
| Audit entry for every push with result, refs, actor, address and credential note | Kept | [Audit trail](../concepts/audit-trail.md) | Building |
| Audit of refused reads | Improved: read audit added | [Audit trail](../concepts/audit-trail.md) | Building |
| After-commit work: tell push mirrors, send webhooks, update pull request heads and revisions, link work items from commit messages | Kept | [Git hosting: Push path](../architecture/git/index.md#push-path) | Planned |
| Push consequences such as starting Flights survive a restart | Improved: durable follow-up | [Git hosting: Push path](../architecture/git/index.md#push-path) | Planned |
| Merges, auto-merge and web edits run the same after-commit work as pushes | Kept | [Git hosting: Push path](../architecture/git/index.md#push-path) | Planned |
| Software graph refreshed after a push to the default branch | Kept | [Git hosting: Push path](../architecture/git/index.md#push-path) | Planned |
| A push wakes the pipelines that watch the repository so a Flight starts at once | Replaced by direct trigger events, with no polling loop | [Git hosting: Push path](../architecture/git/index.md#push-path) | Planned |
| Git operation metrics for count, duration and bytes | Improved: emitted for SSH as well as HTTPS | [Git hosting: Push path](../architecture/git/index.md#push-path) | Planned |

### Ref rules

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Force push to a branch | Improved: refused by default, allowed only by an explicit rule | [Git hosting: Ref rules](../architecture/git/index.md#ref-rules) | Planned |
| Delete the default branch by pushing | Improved: refused always, whatever rules exist | [Git hosting: Ref rules](../architecture/git/index.md#ref-rules) | Planned |
| Pipeline and deploy credentials pushing to branches and tags | Improved: judged by the same rules as people, with no bypass of protection or verified-only | [Git hosting: Ref rules](../architecture/git/index.md#ref-rules) | Planned |
| Pushes to ref namespaces outside branches and tags, such as notes or arbitrary names | Improved: a closed list of namespaces; anything else is refused | [Git hosting: Ref rules](../architecture/git/index.md#ref-rules) | Planned |
| Moving or deleting a tag | Improved: tags are immutable by default | [Git hosting: Ref rules](../architecture/git/index.md#ref-rules) | Planned |
| Reserved refs for pull requests and imports that only the server writes | Kept | [Git hosting: Ref rules](../architecture/git/index.md#ref-rules) | Planned |
| Repository head always follows the repository's chosen default branch | Improved: the stored head matches the default branch | [Git hosting: Ref rules](../architecture/git/index.md#ref-rules) | Planned |
| Server-made moves (auto-merge, queue, web edits, branch create and delete, suggestion apply) judged by the same rules as pushes | Kept | [Git hosting: Ref rules](../architecture/git/index.md#ref-rules) | Planned |
| Update branch, conflict resolution and suggestion apply honor the verified-only rule | Improved: no server-made move skips signing rules | [Git hosting: Ref rules](../architecture/git/index.md#ref-rules) | Planned |
| Requirements proposal writes a branch | Improved: judged by the same ref rules | [Git hosting: Ref rules](../architecture/git/index.md#ref-rules) | Planned |
| Pipelines create tags only where a protected-tag rule names them | Kept | [Git hosting: Ref rules](../architecture/git/index.md#ref-rules) | Planned |

### Branch and tag protection

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Protected branch patterns with no deletion and direct push by repository administrators only | Improved: protection can be on by default for the default branch | [Git hosting: Branch and tag protection](../architecture/git/index.md#branch-and-tag-protection) | Planned |
| Merge rules per branch pattern: approval count and role, required checks, checks by path, up to date, resolved threads, no self approval, owner approval, administrator bypass, with an editor page | Improved: rules have bypass lists, Organization rules and an evaluate-only mode | [Git hosting: Branch and tag protection](../architecture/git/index.md#branch-and-tag-protection) | Planned |
| More merge rules: latest push approved by another person, dismiss stale approvals, merge queue, signed commits, verified push | Kept | [Git hosting: Branch and tag protection](../architecture/git/index.md#branch-and-tag-protection) | Planned |
| Protected branch rules with required checks and a writer list that lets pipeline identities write protected branches for GitOps | Improved: allowed only by an explicit bypass entry; same rules as people otherwise | [Git hosting: Branch and tag protection](../architecture/git/index.md#branch-and-tag-protection) | Planned |
| A writer rule on an unprotected branch warns instead of silently admitting nothing | Improved: warning | [Git hosting: Branch and tag protection](../architecture/git/index.md#branch-and-tag-protection) | Planned |
| Pipeline writer rules limiting a deploy credential to Project, branch and file globs | Improved: a page, not only API and CLI | [Git hosting: Branch and tag protection](../architecture/git/index.md#branch-and-tag-protection) | Planned |
| Protected tags per pattern with create role, change role and pipelines allowed to create or change | Improved: tags are immutable by default and pipeline tokens are judged by the same rules as people | [Git hosting: Branch and tag protection](../architecture/git/index.md#branch-and-tag-protection) | Planned |
| Protection rules fail closed when they cannot be read | Kept | [Git hosting: Branch and tag protection](../architecture/git/index.md#branch-and-tag-protection) | Planned |
| Organization-wide rulesets with an evaluate mode and bypass lists | Improved: added | [Git hosting: Branch and tag protection](../architecture/git/index.md#branch-and-tag-protection) | Planned |
| Per-person allow lists, protected file paths, and a rule that the author matches the pusher | Improved: added | [Git hosting: Branch and tag protection](../architecture/git/index.md#branch-and-tag-protection) | Planned |
| Branch rules kept in a reviewed file in Git | Improved: added | [Git hosting: Branch and tag protection](../architecture/git/index.md#branch-and-tag-protection) | Planned |

### Signed commits

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| People register signing keys of SSH or OpenPGP kind, by purpose (fingerprint, expiry, add, revoke, delete) so commits and tags show as verified, and later commits show a revoked key | Kept | [Git hosting: Signed commits](../architecture/git/index.md#signed-commits) | Planned |
| Weak key types are refused when adding signing keys | Improved: same key-strength rules as SSH access keys | [Git hosting: Signed commits](../architecture/git/index.md#signed-commits) | Planned |
| The installation holds its own sealed signing key that signs platform-made commits, tags, merge commits and web edits, published at a well-known address | Improved: one key per Organization | [Git hosting: Signed commits](../architecture/git/index.md#signed-commits) | Planned |
| Verified signature results are cached per object | Kept | [Git hosting: Signed commits](../architecture/git/index.md#signed-commits) | Planned |
| Signature verification with badges on commit lists, commit page and pull request commits, with a click-to-explain popover | Kept | [Git hosting: Signed commits](../architecture/git/index.md#signed-commits) | Planned |
| Signing keys and verification walled per Organization | Improved: walled per Organization | [Organizations and isolation](../concepts/tenancy.md) | Built |
| Verified-only push that refuses unverified commits even from administrators | Kept | [Git hosting: Signed commits](../architecture/git/index.md#signed-commits) | Planned |
| Verified-only rule on web edits so an edit is never silently unsigned | Improved: web edits are signed or refused | [Git hosting: Signed commits](../architecture/git/index.md#signed-commits) | Planned |

### Forks

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Fork a repository, list forks, see status and sync a fork | Kept | [Git hosting: Forks](../architecture/git/index.md#forks) | Planned |
| Fork settings per owner and per repository | Improved: a settings page | [Git hosting: Forks](../architecture/git/index.md#forks) | Planned |
| Fork pull request gate: restricted Flight with the default branch pipeline and approval for a first-time contributor | Kept | [Git hosting: Forks](../architecture/git/index.md#forks) | Planned |
| Let the pipeline of a fork's pull request run for its current head when its author has none merged; the Flight stays restricted with no secrets and no Launches | Kept | [Git hosting: Forks](../architecture/git/index.md#forks) | Planned |
| Maintainer edits on a fork pull request and approving a fork Flight | Improved: a page, not only API | [Git hosting: Forks](../architecture/git/index.md#forks) | Planned |
| Opening a pull request from a fork without revealing whether a private repository exists | Improved: no existence leak | [Git hosting: Forks](../architecture/git/index.md#forks) | Planned |

## Pull requests and review

### Pull requests

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Create a pull request with a live compare, title from a single commit, Markdown body with preview, template and draft box | Kept | [Pull requests and review: Pull requests](../architecture/git/review.md#pull-requests) | Planned |
| A pull request starts with a description template read from the target branch, falling back to a default, and served to the create form | Kept | [Pull requests and review: Pull requests](../architecture/git/review.md#pull-requests) | Planned |
| Open a pull request from the terminal with push options for create, title and target | Kept | [Pull requests and review: Pull requests](../architecture/git/review.md#pull-requests) | Planned |
| Pull request created by web, API, push option, fork route, deploy write-back or dependency-update bot | Kept | [Pull requests and review: Pull requests](../architecture/git/review.md#pull-requests) | Planned |
| Pull request list with Open, Merged, Closed, Waiting on me and Mine, label filter, mergeability chip, checks line and reviewers | Improved: adds search, author filter and paging | [Pull requests and review: Pull requests](../architecture/git/review.md#pull-requests) | Planned |
| Pull request view with header, reverts link, lifecycle line, Conversation, Commits and Files tabs | Kept | [Pull requests and review: Pull requests](../architecture/git/review.md#pull-requests) | Planned |
| Pull request states open, merged and closed, with draft as a flag and cached mergeability | Kept | [Pull requests and review: Pull requests](../architecture/git/review.md#pull-requests) | Planned |
| Edit title and body, close and reopen, mark draft or ready | Improved: title and body edit on the page, applied all or nothing | [Pull requests and review: Pull requests](../architecture/git/review.md#pull-requests) | Planned |
| Labels, assignees, reviewers and reviewer groups on a pull request | Improved: adds a label catalog | [Pull requests and review: Pull requests](../architecture/git/review.md#pull-requests) | Planned |
| Revisions: one per push to the head, with forced marks and a changes-since-revision view | Kept | [Pull requests and review: Pull requests](../architecture/git/review.md#pull-requests) | Planned |
| Server refs for each pull request head and revision, with a fetch command shown | Kept | [Pull requests and review: Pull requests](../architecture/git/review.md#pull-requests) | Planned |
| Pull request Flights read pull heads from the platform's own storage | Improved: pull heads are always current, never read from a stale mirror | [Pull requests and review: Pull requests](../architecture/git/review.md#pull-requests) | Planned |
| Pull request page shows the pull request row on its Flights and marks older Flights of the same pull request superseded | Kept | [Pipelines: Flight lifecycle](../architecture/pipelines/index.md#flight-lifecycle) | Planned |
| Preview environments for a pull request | Improved: added | [Pull requests and review: Pull requests](../architecture/git/review.md#pull-requests) | Planned |

### Review

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Comments and threads with reply, resolve and reopen, outdated marks, and deleted comments shown as deleted | Improved: edit and delete on the page | [Pull requests and review: Review](../architecture/git/review.md#review) | Planned |
| Multi-line comment ranges and batched pending reviews | Improved: both available on the page | [Pull requests and review: Review](../architecture/git/review.md#review) | Planned |
| Reactions, pinning and edit history on comments | Improved: added | [Pull requests and review: Review](../architecture/git/review.md#review) | Planned |
| Suggestions applied as a single commit | Kept | [Pull requests and review: Review](../architecture/git/review.md#review) | Planned |
| Batch apply of several suggestions in one commit | Improved: a page control, not only API | [Pull requests and review: Review](../architecture/git/review.md#review) | Planned |
| Reviews of approve, request changes or comment, marked when made on an older version | Kept | [Pull requests and review: Review](../architecture/git/review.md#review) | Planned |
| Dismiss a review with a reason | Improved: a page control, not only API | [Pull requests and review: Review](../architecture/git/review.md#review) | Planned |
| Viewed marks per person, file and revision, reset when the file changes | Kept | [Pull requests and review: Review](../architecture/git/review.md#review) | Planned |
| Files view with unified and split diff, large files held back with load anyway, owner chips, first files open | Kept | [Pull requests and review: Review](../architecture/git/review.md#review) | Planned |
| Review keyboard shortcuts for next and previous file, viewed mark and a help list | Kept | [Pull requests and review: Review](../architecture/git/review.md#review) | Planned |
| Automatic reviewer assignment by owners, round robin or least loaded | Kept | [Pull requests and review: Review](../architecture/git/review.md#review) | Planned |
| Review nudges, suggested reviewers and an AI review and summary | Improved: added | [Pull requests and review: Review](../architecture/git/review.md#review) | Planned |
| Findings shown on the diff and one summary comment from a Flight | Improved: added | [Pull requests and review: Review](../architecture/git/review.md#review) | Planned |

### Owners files

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Owners file read at the base commit, with owners per file and an owner-approval rule | Improved: one owners file name everywhere, and the help and links name it | [Pull requests and review: Owners files](../architecture/git/review.md#owners-files) | Planned |
| Repository settings help for the owners file | Improved: names the real file and links to it | [Pull requests and review: Owners files](../architecture/git/review.md#owners-files) | Planned |
| Owner approval computed over the complete change list, never skipped for size, and a truncated comparison refuses rather than passes | Improved: truncation can never skip an owner | [Pull requests and review: Owners files](../architecture/git/review.md#owners-files) | Planned |
| Owners file linter and owners lookup for a pull request | Improved: a page, not only API | [Pull requests and review: Owners files](../architecture/git/review.md#owners-files) | Planned |

### Required checks

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Pull request checks showing Flight results for the head commit in the Flight page's words, with policy verdict, deployments, annotations, preview addresses, merge-queue test Flights and a progress rail | Kept | [Pull requests and review: Required checks](../architecture/git/review.md#required-checks) | Planned |
| A pull request links to its Flights by head commit so checks show for the head they ran against | Kept | [Pull requests and review: Required checks](../architecture/git/review.md#required-checks) | Planned |
| Required-check verdict for every commit with per-step statuses and a stable gate identity | Kept | [Pull requests and review: Required checks](../architecture/git/review.md#required-checks) | Planned |
| Flights counted as checks, newest per Project and pipeline, named by pipeline and step, with allowed failure counted as passed | Improved: walled per Organization and found by direct lookup | [Pull requests and review: Required checks](../architecture/git/review.md#required-checks) | Planned |
| Required check matching by exact name, bare step name or loop base, with the worst status winning | Kept | [Pull requests and review: Required checks](../architecture/git/review.md#required-checks) | Planned |
| A required check skipped by path filters counts as satisfied, through covered-commit records | Kept | [Pull requests and review: Required checks](../architecture/git/review.md#required-checks) | Planned |
| Required results from outside tools, through an inbound status API that counts as required checks | Improved: inbound status API added | [Pull requests and review: Required checks](../architecture/git/review.md#required-checks) | Planned |
| Checks view per Flight with tests, coverage, new findings, policy and deployments, visible only to readers of the Project | Kept | [Pull requests and review: Required checks](../architecture/git/review.md#required-checks) | Planned |
| Downstream verification of a library's dependents and linked change across repositories before merge | Improved: added | [Pull requests and review: Required checks](../architecture/git/review.md#required-checks) | Planned |

### Merging

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Merge readiness with each blocker stated in a sentence: draft, state, conflicts, checking, behind, approvals, changes requested, checks, threads, method | Improved: a rule that cannot be read blocks the merge, never unprotects it | [Pull requests and review: Merging](../architecture/git/review.md#merging) | Planned |
| Merge methods merge commit, squash and rebase, with an allowed set, a default and delete-branch-after-merge | Kept | [Pull requests and review: Merging](../architecture/git/review.md#merging) | Planned |
| Merge-only-when-the-branch-can-move-forward method and a mark for work merged by hand | Improved: added | [Pull requests and review: Merging](../architecture/git/review.md#merging) | Planned |
| Merge and squash message templates | Improved: editable on the page | [Pull requests and review: Merging](../architecture/git/review.md#merging) | Planned |
| Author trailers copied into the merge commit | Improved: copied only from the pull request authors, visibly | [Pull requests and review: Merging](../architecture/git/review.md#merging) | Planned |
| Deployment and Flight trailers in a merge commit come only from the platform, never from the pull request body | Improved: trailers cannot be forged | [Pull requests and review: Merging](../architecture/git/review.md#merging) | Planned |
| Merge needs an expected head so a changed branch is not merged by mistake | Kept | [Pull requests and review: Merging](../architecture/git/review.md#merging) | Planned |
| Administrator bypass that merges past the rules with a recorded reason | Kept | [Pull requests and review: Merging](../architecture/git/review.md#merging) | Planned |
| Gates of the pull request stand in for branch protection when landing, with every other rule still applied | Kept | [Pull requests and review: Merging](../architecture/git/review.md#merging) | Planned |
| Auto-merge when the rules pass, with a sweep that merges with the chosen method | Kept | [Pull requests and review: Merging](../architecture/git/review.md#merging) | Planned |
| Update branch by merging the base into the head | Kept | [Pull requests and review: Merging](../architecture/git/review.md#merging) | Planned |
| Conflicts view and conflict resolution in the web | Improved: a page, not only API | [Pull requests and review: Merging](../architecture/git/review.md#merging) | Planned |
| Revert a merged pull request by opening a new linked pull request | Kept | [Pull requests and review: Merging](../architecture/git/review.md#merging) | Planned |
| Cherry-pick and single-commit revert from the web | Improved: added | [Pull requests and review: Merging](../architecture/git/review.md#merging) | Planned |

### Merge queue

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Merge queue tests the updated head or real merged result with the real pipeline, records Flights against the queued head and reports to the pull request as checks | Kept | [Pull requests and review: Merge queue](../architecture/git/review.md#merge-queue) | Planned |
| Merge queue with priority, one entry at a time: update the branch, wait for checks, merge, with removal reasons | Kept | [Pull requests and review: Merge queue](../architecture/git/review.md#merge-queue) | Planned |
| A merge queue entry records pull request, head, tested commit, merge method, priority, queued by, state and the Flights testing it, and is removed when merged or dequeued | Kept | [Pull requests and review: Merge queue](../architecture/git/review.md#merge-queue) | Planned |
| Merge queue batches and speculative trains | Improved: added | [Pull requests and review: Merge queue](../architecture/git/review.md#merge-queue) | Planned |
| Speculative batches that bisect a failure | Kept | [Pull requests and review: Merge queue](../architecture/git/review.md#merge-queue) | Planned |
| Merge-queue lock that is correct with several servers | Improved: the lock lives in the database, not one server's memory | [Pull requests and review: Merge queue](../architecture/git/review.md#merge-queue) | Planned |
| Queue strip on the pull request page | Kept | [Pull requests and review: Merge queue](../architecture/git/review.md#merge-queue) | Planned |

### Stacked pull requests

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Dependent branches reviewed and merged in order, and stacked pull requests | Improved: added as stacked pull requests | [Pull requests and review: Stacked pull requests](../architecture/git/review.md#stacked-pull-requests) | Planned |

### Inbox and notifications

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Inbox of notifications newest first, filtered by unread and kind with paging, with Open, Unread, Done and All views, mark read, mark all read and mark done, and a top-bar count refreshed on a timer | Kept | [Pull requests and review: Inbox and notifications](../architecture/git/review.md#inbox-and-notifications) | Planned |
| Pull request inbox of open pull requests waiting on the caller: review asked of them or their groups, changes asked on their own, theirs removed from a merge queue | Kept | [Pull requests and review: Inbox and notifications](../architecture/git/review.md#inbox-and-notifications) | Planned |
| A person's notices record kind, repository, link, actor and read, done and mail states (queued, digest, sent, skipped), with repeats stopped by a dedupe key | Kept | [Pull requests and review: Inbox and notifications](../architecture/git/review.md#inbox-and-notifications) | Planned |
| Notices for review asked or given, merged, closed and removed from the queue | Kept | [Pull requests and review: Inbox and notifications](../architecture/git/review.md#inbox-and-notifications) | Planned |
| Notification settings: channel per kind, watch levels per repository or Project, quiet hours, daily digest and mail test | Kept | [Pull requests and review: Inbox and notifications](../architecture/git/review.md#inbox-and-notifications) | Planned |
| Chat-format notifications for repository events | Improved: added through chat channels | [Pull requests and review: Inbox and notifications](../architecture/git/review.md#inbox-and-notifications) | Planned |
| Open pull requests Home widget with sizes and a repository filter | Kept | [Pull requests and review: Inbox and notifications](../architecture/git/review.md#inbox-and-notifications) | Planned |
| Home widgets for needs, clearances, launches, metrics, finished and running Flights with repository filters, and note and pinned widgets | Kept | [Pull requests and review: Inbox and notifications](../architecture/git/review.md#inbox-and-notifications) | Planned |
| My Projects widget with a link to repositories not in a Project | Kept | [Pull requests and review: Inbox and notifications](../architecture/git/review.md#inbox-and-notifications) | Planned |
| Events page listing pushes, pull requests and webhook calls | Kept | [Pull requests and review: Inbox and notifications](../architecture/git/review.md#inbox-and-notifications) | Planned |

### Work items and releases

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Work item code table with branch, commit and pull request links, and closing the item when a pull request merges | Kept | [Pull requests and review: Work items and releases](../architecture/git/review.md#work-items-and-releases) | Planned |
| Work items linked from commit messages on push | Kept | [Pull requests and review: Work items and releases](../architecture/git/review.md#work-items-and-releases) | Planned |
| Show where a work item's merged change is running per environment from real Launches | Kept | [Pull requests and review: Work items and releases](../architecture/git/review.md#work-items-and-releases) | Planned |
| Create a branch from a work item and suggest a branch name | Improved: a page control, not only API | [Pull requests and review: Work items and releases](../architecture/git/review.md#work-items-and-releases) | Planned |
| Cut a release from a repository | Improved: a repository with no pipeline can still have a release | [Pull requests and review: Work items and releases](../architecture/git/review.md#work-items-and-releases) | Planned |
| Public releases and downloads | Kept | [Pull requests and review: Work items and releases](../architecture/git/review.md#work-items-and-releases) | Planned |
| Discussions and snippets | Improved: added | [Pull requests and review: Work items and releases](../architecture/git/review.md#work-items-and-releases) | Planned |

## Git access and integration

### Clone protocols

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Smart HTTP for ref advertisement, fetch and push under a clone address | Kept | [Git access and integration: Clone protocols](../architecture/git/access.md#clone-protocols) | Planned |
| Browser visit to a clone address redirects to the repository page | Kept | [Git access and integration: Clone protocols](../architecture/git/access.md#clone-protocols) | Planned |
| Dumb HTTP refused | Kept | [Git access and integration: Clone protocols](../architecture/git/access.md#clone-protocols) | Planned |
| Protocol version 2 with the client header checked | Kept | [Git access and integration: Clone protocols](../architecture/git/access.md#clone-protocols) | Planned |
| Partial clone with object filters, also accepted by the hosted server | Kept | [Git access and integration: Clone protocols](../architecture/git/access.md#clone-protocols) | Planned |
| Shallow clone, deepen and unshallow, also accepted by the hosted server | Kept | [Git access and integration: Clone protocols](../architecture/git/access.md#clone-protocols) | Planned |
| Rules for which object ids a client may request, kept under version 2 | Improved: tested under protocol version 2 | [Git access and integration: Clone protocols](../architecture/git/access.md#clone-protocols) | Planned |
| Bundle URIs so large clones come from stored bundles | Improved: added | [Git access and integration: Clone protocols](../architecture/git/access.md#clone-protocols) | Planned |
| Archive over SSH | Improved: client input is capped | [Git access and integration: Clone protocols](../architecture/git/access.md#clone-protocols) | Planned |
| Built-in SSH server that runs only fetch, push and archive, with no shell, terminal, agent or forwarding, and a greeting for the test command | Kept | [Git access and integration: Clone protocols](../architecture/git/access.md#clone-protocols) | Planned |
| SSH server off until an address is configured | Kept | [Git access and integration: Clone protocols](../architecture/git/access.md#clone-protocols) | Planned |
| SSH uses modern algorithms only: hybrid post-quantum key exchange, elliptic curves, authenticated ciphers, SHA-2 MACs, no SHA-1 | Kept | [Git access and integration: Clone protocols](../architecture/git/access.md#clone-protocols) | Planned |
| SSH user name picks the Organization | Replaced by the Organization named in the clone address | [Git access and integration: Clone protocols](../architecture/git/access.md#clone-protocols) | Planned |
| SSH host keys with fingerprints shown on the keys page | Kept | [Git access and integration: Clone protocols](../architecture/git/access.md#clone-protocols) | Planned |
| SSH connection limits: total, per address, authentication tries, bans after failures, grace, idle and longest session | Improved: every limit is a visible setting | [Git access and integration: Clone protocols](../architecture/git/access.md#clone-protocols) | Planned |
| Hosted shared SSH address and SSH on the standard port | Improved: added when hosted customers arrive | [Git access and integration: Clone protocols](../architecture/git/access.md#clone-protocols) | Planned |
| HTTPS credentials as Basic password, Basic user with empty password, and Bearer | Kept | [Git access and integration: Clone protocols](../architecture/git/access.md#clone-protocols) | Planned |
| Credentials in the URL query refused | Kept | [Git access and integration: Clone protocols](../architecture/git/access.md#clone-protocols) | Planned |
| Basic credentials refused over plain HTTP unless loopback or explicitly allowed | Kept | [Git access and integration: Clone protocols](../architecture/git/access.md#clone-protocols) | Planned |
| Failed-credential limiter per source address that answers too many requests | Improved: trusts forwarded addresses only from configured proxies | [Git access and integration: Clone protocols](../architecture/git/access.md#clone-protocols) | Planned |
| Anonymous clone of public repositories, with a challenge for private and missing ones | Kept | [Git access and integration: Clone protocols](../architecture/git/access.md#clone-protocols) | Planned |
| A Git request with no credential when sign-in is turned off | Improved: sign-in cannot be turned off; no caller becomes the server actor | [Organizations and their people](../concepts/organization-people.md) | Building |

### Keys and tokens

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Personal SSH keys with optional expiry, fingerprint, last used time and place, and delete | Kept | [Git access and integration: Keys and tokens](../architecture/git/access.md#keys-and-tokens) | Planned |
| Key strength rules: weak RSA and obsolete key types refused | Kept | [Git access and integration: Keys and tokens](../architecture/git/access.md#keys-and-tokens) | Planned |
| Deploy keys per repository, read-only unless push is allowed | Improved: expiry on every deploy key | [Git access and integration: Keys and tokens](../architecture/git/access.md#keys-and-tokens) | Planned |
| SSH user certificates from a trusted authority, with principals mapped to people | Improved: works in every Organization | [Git access and integration: Keys and tokens](../architecture/git/access.md#keys-and-tokens) | Planned |
| Personal API tokens with mandatory expiry, role cap, Project patterns, repository list, read or write access and source address ranges, shown once, recording the last address used and who minted them | Improved: tokens are judged by the same rules as people and are shown with their scope | [Git access and integration: Keys and tokens](../architecture/git/access.md#keys-and-tokens) | Planned |
| Tokens created only from a browser session | Kept | [Git access and integration: Keys and tokens](../architecture/git/access.md#keys-and-tokens) | Planned |
| Repository-limited tokens bound by repository identity that lose a deleted repository | Kept | [Git access and integration: Keys and tokens](../architecture/git/access.md#keys-and-tokens) | Planned |
| Administrators list and revoke everyone's tokens and set token limits | Kept | [Git access and integration: Keys and tokens](../architecture/git/access.md#keys-and-tokens) | Planned |
| Repository credential: a repository administrator mints a read or write credential for that repository | Improved: names never collide or get cut short | [Git access and integration: Keys and tokens](../architecture/git/access.md#keys-and-tokens) | Planned |
| A Flight gets a run token for a repository only when whoever started it can read that repository | Improved: run tokens judged by the same rules as people | [Git access and integration: Keys and tokens](../architecture/git/access.md#keys-and-tokens) | Planned |
| Short-lived read-only credential for one repository and one Flight, minted at claim time | Improved: the Station signs requests with its own key; no bearer credential is stored | [Git access and integration: Keys and tokens](../architecture/git/access.md#keys-and-tokens) | Planned |
| Short-lived deploy credential that pushes to the deployment branch and reads status | Improved: judged by the same rules as people and tied to the Station | [Git access and integration: Keys and tokens](../architecture/git/access.md#keys-and-tokens) | Planned |
| Credential kinds that reach Git: person token, limited token, repository credential, service account, agent, Flight, deploy, SSH key, deploy key, certificate | Kept | [Git access and integration: Keys and tokens](../architecture/git/access.md#keys-and-tokens) | Planned |
| Who can reach this repository: people with roles, deploy keys, limited tokens and mirrors | Improved: adds grant controls from the same page | [Git access and integration: Keys and tokens](../architecture/git/access.md#keys-and-tokens) | Planned |
| Keys-for-scripts page for tokens and an access hub for identity, groups and sign-in | Kept | [Git access and integration: Keys and tokens](../architecture/git/access.md#keys-and-tokens) | Planned |
| Store an API token from the command line by logging in to a server, with a credential helper and CLI browser sign-in for Git | Improved: added credential helper and browser sign-in for short-lived tokens | [Git access and integration: Keys and tokens](../architecture/git/access.md#keys-and-tokens) | Planned |
| A Git remote helper with its own address scheme | Kept | [Git access and integration: Keys and tokens](../architecture/git/access.md#keys-and-tokens) | Planned |
| OAuth applications, application installations and fine-grained scopes | Improved: added | [Git access and integration: Keys and tokens](../architecture/git/access.md#keys-and-tokens) | Planned |
| Passkeys, directory sign-in, single sign-on, provisioning, groups and collaborators for Git access | Improved: passkeys and one issuer, with the rest added | [Organizations and their people](../concepts/organization-people.md) | Building |

### Service accounts and agents

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Service accounts that can be created, updated, disabled and deleted, with their tokens removed on delete | Kept | [Git access and integration: Service accounts and agents](../architecture/git/access.md#service-accounts-and-agents) | Planned |
| Minting service-account tokens from a session or an administrator token | Kept | [Git access and integration: Service accounts and agents](../architecture/git/access.md#service-accounts-and-agents) | Planned |
| Agent credentials accepted for Git like other tokens | Improved: agents are principals with a stated expiry | [Git access and integration: Service accounts and agents](../architecture/git/access.md#service-accounts-and-agents) | Planned |
| Agent reviews: show what agents said and let an agent post a review | Kept | [Git access and integration: Service accounts and agents](../architecture/git/access.md#service-accounts-and-agents) | Planned |

### Webhooks

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Repository and owner webhooks with name, URL, secret shown once, event choice, active switch and active flag; turning one on clears its failure count and notice | Kept | [Git access and integration: Webhooks](../architecture/git/access.md#webhooks) | Planned |
| Owner-wide webhooks as for a repository: list, add, change, delete, test, list deliveries and redeliver across every repository of an owner | Kept | [Git access and integration: Webhooks](../architecture/git/access.md#webhooks) | Planned |
| Repository hooks page and owner hooks page | Kept | [Git access and integration: Webhooks](../architecture/git/access.md#webhooks) | Planned |
| Hook events for push, create, delete, repository, pull request (opened, edited, synchronize, closed, reopened, merged, ready, draft, review requested, auto-merge on and off), review, work item and ping | Kept | [Git access and integration: Webhooks](../architecture/git/access.md#webhooks) | Planned |
| Release, issue, status and fork events, and the list of changed files in pull request events | Improved: added | [Git access and integration: Webhooks](../architecture/git/access.md#webhooks) | Planned |
| Webhook signatures with a modern signature header | Improved: one modern signature; a payload is never sent unsigned | [Git access and integration: Webhooks](../architecture/git/access.md#webhooks) | Planned |
| Webhook secrets stored encrypted | Kept | [Encryption at rest](../concepts/encryption-at-rest.md) | Built |
| Delivery log with the newest deliveries, event, state, attempts, status, duration, error, response and request payload; redeliver one once and send a test ping with the state in words | Kept | [Git access and integration: Webhooks](../architecture/git/access.md#webhooks) | Planned |
| Outgoing webhook deliveries queued with attempts, next try, claim time, duration, response, error, test flag and a link to the delivery they redeliver, keeping the newest per hook | Kept | [Git access and integration: Webhooks](../architecture/git/access.md#webhooks) | Planned |
| Delivery workers with timeouts, retries with backoff, and disabling a hook after repeated failures with the reason shown and audited | Kept | [Job queue](../concepts/job-queue.md) | Built |
| Delivery that stops retrying unreadable payloads and leases work correctly | Improved: bad payloads fail once and are marked | [Job queue](../concepts/job-queue.md) | Built |
| Outbound webhooks with a delivery log, also at Organization level | Improved: signed webhooks and a cursor stream | [Git access and integration: Webhooks](../architecture/git/access.md#webhooks) | Planned |
| Webhook rate limits are counted per Organization and checked after the signature | Improved: counted per Organization | [Git access and integration: Webhooks](../architecture/git/access.md#webhooks) | Planned |
| Push payload shape accepted by common GitOps tools | Kept | [Git access and integration: Webhooks](../architecture/git/access.md#webhooks) | Planned |
| Inbound Git hook that triggers a poll, signed and de-duplicated | Replaced by signed inbound events that start Flights directly | [Git access and integration: Webhooks](../architecture/git/access.md#webhooks) | Planned |

### Mirroring

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Push and pull mirrors of hosted repositories run on an interval with direction, prune option, publish-releases option, failure count, last success and error, and a lease so one server runs each | Kept | [Git access and integration: Mirroring](../architecture/git/access.md#mirroring) | Planned |
| Pull mirror, at most one per repository, where the repository takes no pushes | Kept | [Git access and integration: Mirroring](../architecture/git/access.md#mirroring) | Planned |
| Pull mirror transport and object checks | Improved: HTTP only when allowed, and consistency checks ignore only what is needed | [Git access and integration: Mirroring](../architecture/git/access.md#mirroring) | Planned |
| Push mirrors that run soon after each push | Kept | [Git access and integration: Mirroring](../architecture/git/access.md#mirroring) | Planned |
| Mirror controls: interval, backoff, credential from an environment variable or file, prune, lag, sync now, pause, resume, remove | Kept | [Git access and integration: Mirroring](../architecture/git/access.md#mirroring) | Planned |
| Stop mirroring to promote a mirror to primary after a final sync | Kept | [Git access and integration: Mirroring](../architecture/git/access.md#mirroring) | Planned |
| Releases published to a mirror's outside host | Kept | [Git access and integration: Mirroring](../architecture/git/access.md#mirroring) | Planned |
| Egress guard with allow lists and pinned addresses for mirrors and adapters | Improved: allow by name works | [Git access and integration: Mirroring](../architecture/git/access.md#mirroring) | Planned |
| List of every mirror in the Organization | Improved: a page, not only API | [Git access and integration: Mirroring](../architecture/git/access.md#mirroring) | Planned |
| Mirror page under repository settings | Kept | [Git access and integration: Mirroring](../architecture/git/access.md#mirroring) | Planned |
| Mirror of a release branch behind required checks | Improved: added | [Git access and integration: Mirroring](../architecture/git/access.md#mirroring) | Planned |

### Connecting outside hosts

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Connections to outside Git hosts (cloud, self-managed and plain Git) with a capability matrix, test, webhook set-up and re-key | Kept | [Git access and integration: Connecting outside hosts](../architecture/git/access.md#connecting-outside-hosts) | Planned |
| Outside hosts stay the source of truth while Flights attach to their commits | Kept | [Git access and integration: Connecting outside hosts](../architecture/git/access.md#connecting-outside-hosts) | Planned |
| Manage connections to outside Git hosts: kind, base address, authentication kind, credential as a reference never the token, webhook secret reference, allowed owners, event choice, enabled flag and capabilities | Kept | [Git access and integration: Connecting outside hosts](../architecture/git/access.md#connecting-outside-hosts) | Planned |
| One connection model for outside hosts | Improved: the two models merge into one | [Git access and integration: Connecting outside hosts](../architecture/git/access.md#connecting-outside-hosts) | Planned |
| Authentication to outside hosts beyond access tokens | Improved: application and key-based sign-in added | [Git access and integration: Connecting outside hosts](../architecture/git/access.md#connecting-outside-hosts) | Planned |
| Show what each kind of outside Git host can do, generated from the providers' own declarations | Kept | [Git access and integration: Connecting outside hosts](../architecture/git/access.md#connecting-outside-hosts) | Planned |
| Connections page with host matrix and outside-host Project page | Kept | [Git access and integration: Connecting outside hosts](../architecture/git/access.md#connecting-outside-hosts) | Planned |
| Test a connection read-only: the account, the token's expiry, and for each feature the permission it needs and whether the token has it | Kept | [Git access and integration: Connecting outside hosts](../architecture/git/access.md#connecting-outside-hosts) | Planned |
| Remove a connection, refused while a Repository still keeps its code on it, and list the repositories a credential reaches, paged and searchable | Kept | [Git access and integration: Connecting outside hosts](../architecture/git/access.md#connecting-outside-hosts) | Planned |
| Attach a Repository to a repository on a connection, choosing whether to report statuses and one pull request summary comment edited in place, show webhook state and what its host cannot do with a workaround, and detach keeping the Git address | Kept | [Git access and integration: Connecting outside hosts](../architecture/git/access.md#connecting-outside-hosts) | Planned |
| Receive outside host webhooks verified by signature compared in constant time, size-capped, ignoring a delivery id seen before, with ids remembered per connection and bounded in number | Kept | [Git access and integration: Connecting outside hosts](../architecture/git/access.md#connecting-outside-hosts) | Planned |
| List the webhooks made on a connection's repositories with state (active, waiting, polling, orphan), mode and reason when polled; recreate one or change its secret | Kept | [Git access and integration: Connecting outside hosts](../architecture/git/access.md#connecting-outside-hosts) | Planned |
| Webhooks made on outside Git hosts record state, failure count, last check, rekey and verification times, and keep their secret sealed | Kept | [Git access and integration: Connecting outside hosts](../architecture/git/access.md#connecting-outside-hosts) | Planned |
| Each connection keeps what it heard so "why did this push not start a Flight" has an answer | Kept | [Git access and integration: Connecting outside hosts](../architecture/git/access.md#connecting-outside-hosts) | Planned |
| Poll fallback for an outside host after a quiet period | Kept | [Git access and integration: Connecting outside hosts](../architecture/git/access.md#connecting-outside-hosts) | Planned |
| Commit status write-back to outside Git hosts through a provider interface, and Flights for their merge requests | Kept | [Git access and integration: Connecting outside hosts](../architecture/git/access.md#connecting-outside-hosts) | Planned |
| GitOps write-back to outside hosts with a signed handle | Kept | [Git access and integration: Connecting outside hosts](../architecture/git/access.md#connecting-outside-hosts) | Planned |
| Hosted repository picked from the connect-repository wizard and address check | Kept | [Git access and integration: Connecting outside hosts](../architecture/git/access.md#connecting-outside-hosts) | Planned |
| Cut-over importer so a new repository replaces an outside one | Improved: added | [Git access and integration: Connecting outside hosts](../architecture/git/access.md#connecting-outside-hosts) | Planned |

### Large files and locking

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Git large files with batch transfers, signed transfers and quotas | Improved: bytes in blob storage under the Organization quota, with no size cap fixed in code | [Git access and integration: Large files and locking](../architecture/git/access.md#large-files-and-locking) | Planned |
| Large-file locking | Improved: browser shows lock holders | [Git access and integration: Large files and locking](../architecture/git/access.md#large-files-and-locking) | Planned |
| Large files, artifact store, registries and Git large-file parity | Kept | [Git access and integration: Large files and locking](../architecture/git/access.md#large-files-and-locking) | Planned |

### Browsing and rendering

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Tree view with name, last commit, author and changed time, a parent row and a bounded last-commit cache | Improved: partial last-commit columns are never cached | [Git access and integration: Browsing and rendering](../architecture/git/access.md#browsing-and-rendering) | Planned |
| List a repository's branches and tags for ref pickers | Kept | [Git access and integration: Browsing and rendering](../architecture/git/access.md#browsing-and-rendering) | Planned |
| Ref switcher for branches and tags with a find box, keyboard use and commit lookup | Kept | [Git access and integration: Browsing and rendering](../architecture/git/access.md#browsing-and-rendering) | Planned |
| File view with line numbers, line ranges, jump to line, copy path, permalink, raw, blame and history | Kept | [Git access and integration: Browsing and rendering](../architecture/git/access.md#browsing-and-rendering) | Planned |
| Large and binary files offer download, and symlinks and submodules are tagged | Kept | [Git access and integration: Browsing and rendering](../architecture/git/access.md#browsing-and-rendering) | Planned |
| Syntax highlighting for common file types | Kept | [Git access and integration: Browsing and rendering](../architecture/git/access.md#browsing-and-rendering) | Planned |
| Markdown renderer that never builds raw HTML, with suggestion blocks and safe links and images | Kept | [Git access and integration: Browsing and rendering](../architecture/git/access.md#browsing-and-rendering) | Planned |
| Rendering of diagrams, math, CSV, PDF and notebooks, a document view and rendered document diffs | Improved: added | [Git access and integration: Browsing and rendering](../architecture/git/access.md#browsing-and-rendering) | Planned |
| File icons by extension and special names | Kept | [Git access and integration: Browsing and rendering](../architecture/git/access.md#browsing-and-rendering) | Planned |
| README shown on the overview and under each folder, with a hint to add one | Kept | [Git access and integration: Browsing and rendering](../architecture/git/access.md#browsing-and-rendering) | Planned |
| Commit list grouped by day, filtered by author, time and path | Improved: paged without a fixed cap | [Git access and integration: Browsing and rendering](../architecture/git/access.md#browsing-and-rendering) | Planned |
| Commit page with message, author, signature, Flights for the commit and changed files with diff | Kept | [Git access and integration: Browsing and rendering](../architecture/git/access.md#browsing-and-rendering) | Planned |
| Unified and split diff with patch download | Kept | [Git access and integration: Browsing and rendering](../architecture/git/access.md#browsing-and-rendering) | Planned |
| Blame per line with anchors and ranges | Kept | [Git access and integration: Browsing and rendering](../architecture/git/access.md#browsing-and-rendering) | Planned |
| Compare page with base and head pick, commits, files, and a button to open a pull request | Improved: commit subjects listed on compare | [Git access and integration: Browsing and rendering](../architecture/git/access.md#browsing-and-rendering) | Planned |
| Branch list with default, protected, merged and stale chips, last Flight, open pull request and ahead and behind counts | Improved: last Flight shown only to those who may read it | [Git access and integration: Browsing and rendering](../architecture/git/access.md#browsing-and-rendering) | Planned |
| Create, rename and delete a branch, with the old commit returned as a way to bring it back | Kept | [Git access and integration: Browsing and rendering](../architecture/git/access.md#browsing-and-rendering) | Planned |
| Clean up stale branches with a dry list of reasons and then a confirmation | Kept | [Git access and integration: Browsing and rendering](../architecture/git/access.md#browsing-and-rendering) | Planned |
| Tags list, create and delete | Improved: fewer Git processes per annotated tag | [Git access and integration: Browsing and rendering](../architecture/git/access.md#browsing-and-rendering) | Planned |
| Archive download as tar and zip of any ref, capped and audited | Improved: the cap is a visible setting | [Git access and integration: Browsing and rendering](../architecture/git/access.md#browsing-and-rendering) | Planned |
| Code page keyboard keys: go to file, next and previous, permalink, blame, edit | Kept | [Git access and integration: Browsing and rendering](../architecture/git/access.md#browsing-and-rendering) | Planned |
| Empty repository help with the commands to push a first commit and a copy-all button | Kept | [Git access and integration: Browsing and rendering](../architecture/git/access.md#browsing-and-rendering) | Planned |
| Create, edit and delete one file in the browser as a commit to a branch or a new branch with a pull request | Improved: a conflict check and signed edits on every branch | [Git access and integration: Browsing and rendering](../architecture/git/access.md#browsing-and-rendering) | Planned |
| Upload several files in one commit, with overwrite choice and a direct or pull request path | Kept | [Git access and integration: Browsing and rendering](../architecture/git/access.md#browsing-and-rendering) | Planned |
| Editor that asks before losing typed text | Kept | [Git access and integration: Browsing and rendering](../architecture/git/access.md#browsing-and-rendering) | Planned |
| Multi-file editor with live preview | Improved: added | [Git access and integration: Browsing and rendering](../architecture/git/access.md#browsing-and-rendering) | Planned |
| Wiki and static pages with per-pull-request previews | Improved: added | [Git access and integration: Browsing and rendering](../architecture/git/access.md#browsing-and-rendering) | Planned |
| Branching-pattern recommender for a repository | Improved: added | [Git access and integration: Browsing and rendering](../architecture/git/access.md#browsing-and-rendering) | Planned |

### Search

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Code search inside one repository by text or pattern, match case, folder and extension, with grouped hits | Improved: indexed, so it does not walk the tree each time | [Git access and integration: Search](../architecture/git/access.md#search) | Planned |
| Search across every repository of an Organization, filtered by what the person may read | Improved: added | [Git access and integration: Search](../architecture/git/access.md#search) | Planned |
| Global search in the top bar for names of Projects, repositories, folders, Flights, pull requests, people and documentation | Kept | [Git access and integration: Search](../architecture/git/access.md#search) | Planned |

### Import and export

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Import page that offers sources of every supported outside host kind | Improved: not limited to two source kinds | [Git access and integration: Import and export](../architecture/git/access.md#import-and-export) | Planned |
| Bulk import with connection, owner, mirror option, dry-run preview, copy with wait and verify, as a background job with progress | Improved: runs as a background job and verify has a page | [Git access and integration: Import and export](../architecture/git/access.md#import-and-export) | Planned |
| Verify an import: prove every source repository exists here with exactly the same branches, tags and notes at the same commits | Kept | [Git access and integration: Import and export](../architecture/git/access.md#import-and-export) | Planned |
| Setup guide import with a pasted token, pick, copy and per-ref check, and retry | Kept | [Git access and integration: Import and export](../architecture/git/access.md#import-and-export) | Planned |
| Guided connection that creates the token entry for an import | Kept | [Git access and integration: Import and export](../architecture/git/access.md#import-and-export) | Planned |
| Issue and pull request archive: read-only lists and details with labels, milestone text and comments, with imported pull requests kept read-only | Kept | [Git access and integration: Import and export](../architecture/git/access.md#import-and-export) | Planned |
| Import of issues, pull requests, labels, milestones, releases and wikis as live objects | Improved: added | [Git access and integration: Import and export](../architecture/git/access.md#import-and-export) | Planned |
| Repository export and a restore drill | Improved: added | [Git access and integration: Import and export](../architecture/git/access.md#import-and-export) | Planned |

### Secret scanning at push

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Secret push protection that refuses pushes containing secrets, with a purge flow | Improved: added | [Git access and integration: Secret scanning at push](../architecture/git/access.md#secret-scanning-at-push) | Planned |

### API compatibility

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Compatibility API of another Git host for common repository, branch and user calls | Replaced by the platform's own API; whether to offer a compatible one is an open decision | [Git access and integration: API compatibility](../architecture/git/access.md#api-compatibility) | Planned |
| Every hosting action available in the API, the command line and MCP tools | Improved: and every one has a page too | [Git access and integration: API compatibility](../architecture/git/access.md#api-compatibility) | Planned |
| Infrastructure-as-code resources for repositories, hooks, deploy keys, protection, merge rules and settings | Improved: added | [Git access and integration: API compatibility](../architecture/git/access.md#api-compatibility) | Planned |
