---
title: "Feature ledger: Pull requests and review"
level: reference
status: next
question: "Which capabilities of the original Launchway in pull requests and review does the rebuild keep, improve or replace, and where is each specified?"
---

# Feature ledger: Pull requests and review

**In short.** 79 capabilities of the original in this area: 46 kept, 33 improved, 0 replaced by another capability. Every row in this area is planned: specified, not built. A row does not describe working software. The outcomes and statuses are explained on the [feature ledger](../feature-ledger.md).

**Up:** [Feature ledger](../feature-ledger.md)

### Pull requests

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Create a pull request with a live compare, title from a single commit, Markdown body with preview, template and draft box | Kept | [Pull requests and review: Pull requests](../../architecture/git/review.md#pull-requests) | Planned |
| A pull request starts with a description template read from the target branch, falling back to a default, and served to the create form | Kept | [Pull requests and review: Pull requests](../../architecture/git/review.md#pull-requests) | Planned |
| Open a pull request from the terminal with push options for create, title and target | Kept | [Pull requests and review: Pull requests](../../architecture/git/review.md#pull-requests) | Planned |
| Pull request created by web, API, push option, fork route, deploy write-back or dependency-update bot | Kept | [Pull requests and review: Pull requests](../../architecture/git/review.md#pull-requests) | Planned |
| Pull request list with Open, Merged, Closed, Waiting on me and Mine, label filter, mergeability chip, checks line and reviewers | Improved: adds search, author filter and paging | [Pull requests and review: Pull requests](../../architecture/git/review.md#pull-requests) | Planned |
| Pull request view with header, reverts link, lifecycle line, Conversation, Commits and Files tabs | Kept | [Pull requests and review: Pull requests](../../architecture/git/review.md#pull-requests) | Planned |
| Pull request states open, merged and closed, with draft as a flag and cached mergeability | Kept | [Pull requests and review: Pull requests](../../architecture/git/review.md#pull-requests) | Planned |
| Edit title and body, close and reopen, mark draft or ready | Improved: title and body edit on the page, applied all or nothing | [Pull requests and review: Pull requests](../../architecture/git/review.md#pull-requests) | Planned |
| Labels, assignees, reviewers and reviewer groups on a pull request | Improved: adds a label catalog | [Pull requests and review: Pull requests](../../architecture/git/review.md#pull-requests) | Planned |
| Revisions: one per push to the head, with forced marks and a changes-since-revision view | Kept | [Pull requests and review: Pull requests](../../architecture/git/review.md#pull-requests) | Planned |
| Server refs for each pull request head and revision, with a fetch command shown | Kept | [Pull requests and review: Pull requests](../../architecture/git/review.md#pull-requests) | Planned |
| Pull request Flights read pull heads from the platform's own storage | Improved: pull heads are always current, never read from a stale mirror | [Pull requests and review: Pull requests](../../architecture/git/review.md#pull-requests) | Planned |
| Pull request page shows the pull request row on its Flights and marks older Flights of the same pull request superseded | Kept | [Pipelines: Flight lifecycle](../../architecture/pipelines/index.md#flight-lifecycle) | Planned |
| Preview environments for a pull request | Improved: added | [Pull requests and review: Pull requests](../../architecture/git/review.md#pull-requests) | Planned |

### Review

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Comments and threads with reply, resolve and reopen, outdated marks, and deleted comments shown as deleted | Improved: edit and delete on the page | [Pull requests and review: Review](../../architecture/git/review.md#review) | Planned |
| Multi-line comment ranges and batched pending reviews | Improved: both available on the page | [Pull requests and review: Review](../../architecture/git/review.md#review) | Planned |
| Reactions, pinning and edit history on comments | Improved: added | [Pull requests and review: Review](../../architecture/git/review.md#review) | Planned |
| Suggestions applied as a single commit | Kept | [Pull requests and review: Review](../../architecture/git/review.md#review) | Planned |
| Batch apply of several suggestions in one commit | Improved: a page control, not only API | [Pull requests and review: Review](../../architecture/git/review.md#review) | Planned |
| Reviews of approve, request changes or comment, marked when made on an older version | Kept | [Pull requests and review: Review](../../architecture/git/review.md#review) | Planned |
| Dismiss a review with a reason | Improved: a page control, not only API | [Pull requests and review: Review](../../architecture/git/review.md#review) | Planned |
| Viewed marks per person, file and revision, reset when the file changes | Kept | [Pull requests and review: Review](../../architecture/git/review.md#review) | Planned |
| Files view with unified and split diff, large files held back with load anyway, owner chips, first files open | Kept | [Pull requests and review: Review](../../architecture/git/review.md#review) | Planned |
| Review keyboard shortcuts for next and previous file, viewed mark and a help list | Kept | [Pull requests and review: Review](../../architecture/git/review.md#review) | Planned |
| Automatic reviewer assignment by owners, round robin or least loaded | Kept | [Pull requests and review: Review](../../architecture/git/review.md#review) | Planned |
| Review nudges, suggested reviewers and an AI review and summary | Improved: added | [Pull requests and review: Review](../../architecture/git/review.md#review) | Planned |
| Findings shown on the diff and one summary comment from a Flight | Improved: added | [Pull requests and review: Review](../../architecture/git/review.md#review) | Planned |

### Owners files

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Owners file read at the base commit, with owners per file and an owner-approval rule | Improved: one owners file name everywhere, and the help and links name it | [Pull requests and review: Owners files](../../architecture/git/review.md#owners-files) | Planned |
| Repository settings help for the owners file | Improved: names the real file and links to it | [Pull requests and review: Owners files](../../architecture/git/review.md#owners-files) | Planned |
| Owner approval computed over the complete change list, never skipped for size, and a truncated comparison refuses rather than passes | Improved: truncation can never skip an owner | [Pull requests and review: Owners files](../../architecture/git/review.md#owners-files) | Planned |
| Owners file linter and owners lookup for a pull request | Improved: a page, not only API | [Pull requests and review: Owners files](../../architecture/git/review.md#owners-files) | Planned |

### Required checks

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Pull request checks showing Flight results for the head commit in the Flight page's words, with policy verdict, deployments, annotations, preview addresses, merge-queue test Flights and a progress rail | Kept | [Pull requests and review: Required checks](../../architecture/git/review.md#required-checks) | Planned |
| A pull request links to its Flights by head commit so checks show for the head they ran against | Kept | [Pull requests and review: Required checks](../../architecture/git/review.md#required-checks) | Planned |
| Required-check verdict for every commit with per-step statuses and a stable gate identity | Kept | [Pull requests and review: Required checks](../../architecture/git/review.md#required-checks) | Planned |
| Flights counted as checks, newest per Project and pipeline, named by pipeline and step, with allowed failure counted as passed | Improved: walled per Organization and found by direct lookup | [Pull requests and review: Required checks](../../architecture/git/review.md#required-checks) | Planned |
| Required check matching by exact name, bare step name or loop base, with the worst status winning | Kept | [Pull requests and review: Required checks](../../architecture/git/review.md#required-checks) | Planned |
| A required check skipped by path filters counts as satisfied, through covered-commit records | Kept | [Pull requests and review: Required checks](../../architecture/git/review.md#required-checks) | Planned |
| Required results from outside tools, through an inbound status API that counts as required checks | Improved: inbound status API added | [Pull requests and review: Required checks](../../architecture/git/review.md#required-checks) | Planned |
| Checks view per Flight with tests, coverage, new findings, policy and deployments, visible only to readers of the Project | Kept | [Pull requests and review: Required checks](../../architecture/git/review.md#required-checks) | Planned |
| Downstream verification of a library's dependents and linked change across repositories before merge | Improved: added | [Pull requests and review: Required checks](../../architecture/git/review.md#required-checks) | Planned |

### Merging

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Merge readiness with each blocker stated in a sentence: draft, state, conflicts, checking, behind, approvals, changes requested, checks, threads, method | Improved: a rule that cannot be read blocks the merge, never unprotects it | [Pull requests and review: Merging](../../architecture/git/review.md#merging) | Planned |
| Merge methods merge commit, squash and rebase, with an allowed set, a default and delete-branch-after-merge | Kept | [Pull requests and review: Merging](../../architecture/git/review.md#merging) | Planned |
| Merge-only-when-the-branch-can-move-forward method and a mark for work merged by hand | Improved: added | [Pull requests and review: Merging](../../architecture/git/review.md#merging) | Planned |
| Merge and squash message templates | Improved: editable on the page | [Pull requests and review: Merging](../../architecture/git/review.md#merging) | Planned |
| Author trailers copied into the merge commit | Improved: copied only from the pull request authors, visibly | [Pull requests and review: Merging](../../architecture/git/review.md#merging) | Planned |
| Deployment and Flight trailers in a merge commit come only from the platform, never from the pull request body | Improved: trailers cannot be forged | [Pull requests and review: Merging](../../architecture/git/review.md#merging) | Planned |
| Merge needs an expected head so a changed branch is not merged by mistake | Kept | [Pull requests and review: Merging](../../architecture/git/review.md#merging) | Planned |
| Administrator bypass that merges past the rules with a recorded reason | Kept | [Pull requests and review: Merging](../../architecture/git/review.md#merging) | Planned |
| Gates of the pull request stand in for branch protection when landing, with every other rule still applied | Kept | [Pull requests and review: Merging](../../architecture/git/review.md#merging) | Planned |
| Auto-merge when the rules pass, with a sweep that merges with the chosen method | Kept | [Pull requests and review: Merging](../../architecture/git/review.md#merging) | Planned |
| Update branch by merging the base into the head | Kept | [Pull requests and review: Merging](../../architecture/git/review.md#merging) | Planned |
| Conflicts view and conflict resolution in the web | Improved: a page, not only API | [Pull requests and review: Merging](../../architecture/git/review.md#merging) | Planned |
| Revert a merged pull request by opening a new linked pull request | Kept | [Pull requests and review: Merging](../../architecture/git/review.md#merging) | Planned |
| Cherry-pick and single-commit revert from the web | Improved: added | [Pull requests and review: Merging](../../architecture/git/review.md#merging) | Planned |

### Merge queue

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Merge queue tests the updated head or real merged result with the real pipeline, records Flights against the queued head and reports to the pull request as checks | Kept | [Pull requests and review: Merge queue](../../architecture/git/review.md#merge-queue) | Planned |
| Merge queue with priority, one entry at a time: update the branch, wait for checks, merge, with removal reasons | Kept | [Pull requests and review: Merge queue](../../architecture/git/review.md#merge-queue) | Planned |
| A merge queue entry records pull request, head, tested commit, merge method, priority, queued by, state and the Flights testing it, and is removed when merged or dequeued | Kept | [Pull requests and review: Merge queue](../../architecture/git/review.md#merge-queue) | Planned |
| Merge queue batches and speculative trains | Improved: added | [Pull requests and review: Merge queue](../../architecture/git/review.md#merge-queue) | Planned |
| Speculative batches that bisect a failure | Kept | [Pull requests and review: Merge queue](../../architecture/git/review.md#merge-queue) | Planned |
| Merge-queue lock that is correct with several servers | Improved: the lock lives in the database, not one server's memory | [Pull requests and review: Merge queue](../../architecture/git/review.md#merge-queue) | Planned |
| Queue strip on the pull request page | Kept | [Pull requests and review: Merge queue](../../architecture/git/review.md#merge-queue) | Planned |

### Stacked pull requests

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Dependent branches reviewed and merged in order, and stacked pull requests | Improved: added as stacked pull requests | [Pull requests and review: Stacked pull requests](../../architecture/git/review.md#stacked-pull-requests) | Planned |

### Inbox and notifications

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Inbox of notifications newest first, filtered by unread and kind with paging, with Open, Unread, Done and All views, mark read, mark all read and mark done, and a top-bar count refreshed on a timer | Kept | [Pull requests and review: Inbox and notifications](../../architecture/git/review.md#inbox-and-notifications) | Planned |
| Pull request inbox of open pull requests waiting on the caller: review asked of them or their groups, changes asked on their own, theirs removed from a merge queue | Kept | [Pull requests and review: Inbox and notifications](../../architecture/git/review.md#inbox-and-notifications) | Planned |
| A person's notices record kind, repository, link, actor and read, done and mail states (queued, digest, sent, skipped), with repeats stopped by a dedupe key | Kept | [Pull requests and review: Inbox and notifications](../../architecture/git/review.md#inbox-and-notifications) | Planned |
| Notices for review asked or given, merged, closed and removed from the queue | Kept | [Pull requests and review: Inbox and notifications](../../architecture/git/review.md#inbox-and-notifications) | Planned |
| Notification settings: channel per kind, watch levels per repository or Project, quiet hours, daily digest and mail test | Kept | [Pull requests and review: Inbox and notifications](../../architecture/git/review.md#inbox-and-notifications) | Planned |
| Chat-format notifications for repository events | Improved: added through chat channels | [Pull requests and review: Inbox and notifications](../../architecture/git/review.md#inbox-and-notifications) | Planned |
| Open pull requests Home widget with sizes and a repository filter | Kept | [Pull requests and review: Inbox and notifications](../../architecture/git/review.md#inbox-and-notifications) | Planned |
| Home widgets for needs, clearances, launches, metrics, finished and running Flights with repository filters, and note and pinned widgets | Kept | [Pull requests and review: Inbox and notifications](../../architecture/git/review.md#inbox-and-notifications) | Planned |
| My Projects widget with a link to repositories not in a Project | Kept | [Pull requests and review: Inbox and notifications](../../architecture/git/review.md#inbox-and-notifications) | Planned |
| Events page listing pushes, pull requests and webhook calls | Kept | [Pull requests and review: Inbox and notifications](../../architecture/git/review.md#inbox-and-notifications) | Planned |

### Work items and releases

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Work item code table with branch, commit and pull request links, and closing the item when a pull request merges | Kept | [Pull requests and review: Work items and releases](../../architecture/git/review.md#work-items-and-releases) | Planned |
| Work items linked from commit messages on push | Kept | [Pull requests and review: Work items and releases](../../architecture/git/review.md#work-items-and-releases) | Planned |
| Show where a work item's merged change is running per environment from real Launches | Kept | [Pull requests and review: Work items and releases](../../architecture/git/review.md#work-items-and-releases) | Planned |
| Create a branch from a work item and suggest a branch name | Improved: a page control, not only API | [Pull requests and review: Work items and releases](../../architecture/git/review.md#work-items-and-releases) | Planned |
| Cut a release from a repository | Improved: a repository with no pipeline can still have a release | [Pull requests and review: Work items and releases](../../architecture/git/review.md#work-items-and-releases) | Planned |
| Public releases and downloads | Kept | [Pull requests and review: Work items and releases](../../architecture/git/review.md#work-items-and-releases) | Planned |
| Discussions and snippets | Improved: added | [Pull requests and review: Work items and releases](../../architecture/git/review.md#work-items-and-releases) | Planned |
