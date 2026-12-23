---
title: "Feature ledger: Pull requests and review"
level: reference
status: next
question: "Which capabilities does the platform specify in pull requests and review, and where is each specified?"
---

# Feature ledger: Pull requests and review

**In short.** 28 capabilities in this area. Opening, reading, listing, editing, closing and reopening a pull request, its revisions and files and diffs are built; so are reviews, review requests, what an approval must be, and comments on lines in threads, suggestions, viewed marks and merging; the merge queue, required checks, assignees, labels, forks and notifications are planned. The design notes and statuses are explained on the [feature ledger](../feature-ledger.md).

**Up:** [Feature ledger](../feature-ledger.md)

### Pull requests

| Capability | Design note | Specified in | Status |
|---|---|---|---|
| Open, list, read and edit a pull request from a branch to another branch of the same repository, with a title and a description | Built for branches of one repository; a pull request from a fork is planned | [Pull requests and review: Pull requests](../../architecture/git/review.md#pull-requests) | Built |
| Open a pull request from a fork | - | [Pull requests and review: Pull requests](../../architecture/git/review.md#pull-requests) | Planned |
| A pull request shows its changed files, with their owners, and the patch of each file, and follows the branches when a push moves them: every push adds a revision, a force push erases none, and two revisions can be compared | Built; a push gives its revision a moment later, in a job that follows the push, and the revision shows as pending until it has been read; the list of commits and mergeability are planned; there is no web page for pull requests yet, only the API, the command line and the tools endpoint | [Pull requests and review: Pull requests](../../architecture/git/review.md#pull-requests) | Built |
| A pull request shows its commits and whether it can be merged without conflict | Whether it can be merged is built; the list of commits is planned | [Pull requests and review: Pull requests](../../architecture/git/review.md#pull-requests) | Planned |
| Compare any two refs of a repository and see the files changed between them | - | [Pull requests and review: Pull requests](../../architecture/git/review.md#pull-requests) | Planned |
| A draft pull request cannot be merged until its author marks it ready | Built, also for a title that says work in progress | [Pull requests and review: Pull requests](../../architecture/git/review.md#pull-requests) | Built |
| Close and reopen a pull request | A reopening reads both branches again, with no lock held, and records a revision if they moved; a push that lands in between is picked up by a re-tip job | [Pull requests and review: Pull requests](../../architecture/git/review.md#pull-requests) | Built |
| Record the reason a pull request was closed | - | [Pull requests and review: Pull requests](../../architecture/git/review.md#pull-requests) | Planned |
| Revert a merged pull request as a new pull request | - | [Pull requests and review: Merging](../../architecture/git/review.md#merging) | Planned |

### Review

| Capability | Design note | Specified in | Status |
|---|---|---|---|
| Ask people and groups for a review; a review approves, comments or asks for changes | Built for people; asking a group is planned | [Pull requests and review: Review](../../architecture/git/review.md#review) | Built |
| Comments on single lines of the difference, in threads that can be resolved | Built: a comment follows its lines through a push, or says it is outdated | [Pull requests and review: Review](../../architecture/git/review.md#review) | Built |
| A suggested change in a comment that the author applies as a commit | Built: several at once make one commit, judged as a push | [Pull requests and review: Review](../../architecture/git/review.md#review) | Built |
| A new push can make earlier approvals stale, where the rule says so | Built: worked out from the head and the rule each time it is asked | [Pull requests and review: Review](../../architecture/git/review.md#review) | Built |
| An agent may comment and suggest but never approve; approval is a decision only a person gives | Built for comments, suggestions and verdicts | [Pull requests and review: Review](../../architecture/git/review.md#review) | Built |

### Owners and required checks

| Capability | Design note | Specified in | Status |
|---|---|---|---|
| The owners of each changed file are read from the owners file at the base commit and shown with the files | - | [Pull requests and review: Owners files](../../architecture/git/review.md#owners-files) | Built |
| An owners file in the repository names people or groups for paths, and the owners of changed paths are asked to review automatically | - | [Pull requests and review: Owners files](../../architecture/git/review.md#owners-files) | Planned |
| A merge rule can require the approval of the owners of the paths a change touches | - | [Pull requests and review: Owners files](../../architecture/git/review.md#owners-files) | Planned |
| A branch rule names required checks, and the pull request cannot merge until each one has passed at its head commit | Built: the pipeline file of the target branch decides, on the change merged with it | [Pull requests and review: Required checks](../../architecture/git/review.md#required-checks) | Built |
| A required check that a path filter skipped counts as satisfied, with the reason recorded | Built for the path rules of the pipeline file | [Pull requests and review: Required checks](../../architecture/git/review.md#required-checks) | Built |
| The Flights of a pull request report into it as one summary that is updated in place: tests, findings and what the change touches | - | [Pull requests and review: Required checks](../../architecture/git/review.md#required-checks) | Planned |

### Merging

| Capability | Design note | Specified in | Status |
|---|---|---|---|
| Merge methods per repository: merge commit, squash, and rebase with a fast-forward | The three methods are built; choosing them for a repository is planned | [Pull requests and review: Merging](../../architecture/git/review.md#merging) | Built |
| A merge commit made by the platform is signed with the signing key of the Organization, a platform-managed key for each Organization kept by the server's key part, not an entry of the Organization's vault and not one key for the installation | - | [Pull requests and review: Merging](../../architecture/git/review.md#merging) | Planned |
| A conflict with the target is shown on the pull request and blocks the merge | Built: the files are named | [Pull requests and review: Merging](../../architecture/git/review.md#merging) | Built |
| Auto-merge: a pull request merges by itself when its reviews and required checks are satisfied | - | [Pull requests and review: Merging](../../architecture/git/review.md#merging) | Planned |
| A merge queue tests each pull request on top of those ahead of it before it merges | - | [Pull requests and review: Merge queue](../../architecture/git/review.md#merge-queue) | Planned |
| Stacked pull requests, each aimed at the branch below, pointed at the new target when the one below merges | - | [Pull requests and review: Stacked pull requests](../../architecture/git/review.md#stacked-pull-requests) | Planned |

### Inbox

| Capability | Design note | Specified in | Status |
|---|---|---|---|
| An inbox lists the pull requests waiting for you, with the reason each is there | - | [Pull requests and review: Inbox and notifications](../../architecture/git/review.md#inbox-and-notifications) | Planned |
| Watch a repository or a pull request and choose the channel for its notices | - | [Pull requests and review: Inbox and notifications](../../architecture/git/review.md#inbox-and-notifications) | Planned |
