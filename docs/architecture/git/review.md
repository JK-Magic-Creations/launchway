---
title: "Pull requests and review"
level: architecture
status: next
question: "How is a pull request opened, reviewed, checked and merged, and what must hold before it lands?"
---

# Pull requests and review

**Question.** How is a pull request opened, reviewed, checked and merged, and what must hold before it lands?

This page is the specification of the pull-request part of the Git module, and says under [Built so far](#built-so-far) what of it runs. An invariant is planned unless its status says otherwise, and so is a name in a code span that the built part does not name.

**Up:** [Git hosting](index.md)  
**Down:** [Git access and integration](access.md) · [Delivery](../pipelines/delivery.md)

## Problem and scope

A **pull request** is a proposed change to a repository, reviewed before it is merged. The review has to survive force pushes and rebases, handle diffs of any size, and say whose turn it is. The merge has to land exactly what was checked, under rules a change cannot loosen, including when an agent wrote the change.

In scope: pull requests, review, owners files, required checks, merging, the merge queue, stacked pull requests, the inbox and notifications, work items and releases. Out of scope: the push path ([Git hosting](index.md)).

| Who | What they get |
|---|---|
| One developer | Open from the terminal with a push option, merge their own pull request after its Flight passes; self-approval allowed by default and recorded. |
| An enterprise | Required approvals by role, owner approval, dismissal of stale approvals, the last pusher cannot approve, required checks from pipelines and outside tools, a merge queue with batches, agent authorship marked and routed. |

## Invariants

| Id | Property | Will be held by | Test that must fail it | Status |
|---|---|---|---|---|
| GIT-21 | A merge lands only if the target branch's merge rule holds for the exact head commit being merged; a head that moved since the check refuses the merge. | Merge with an expected head; the gate evaluated in the merge transaction. | Push to the head between check and merge. | Built, the results of pipelines too: `TestARunThatStartsDuringAMergeHoldsItBack`, `TestAHeadThatMovedSinceItWasReadRefusesTheMerge`, `TestAMergeIsJudgedAgainRightBeforeGitIsAsked` |
| GIT-22 | Where the rule says so, approvals given before a new commit are dismissed, and the person who pushed the latest commit cannot approve it, also when somebody else opened or reopened the pull request after that push. | Approvals recorded against a revision and counted when asked for; the last push of each branch kept with who made it. | Approve, push, ask what the approval is worth; push, let another open the pull request, approve. | Built: `TestLatestPushMustBeApprovedBySomeoneElse`, `TestWhoPushedTheBranchBeforeThePullRequestIsNotIndependentOfIt` |
| GIT-23 | Owners are read from one file, `.launchway/owners`, at the base commit. The settings help, the linter and the docs name that file, generated from one constant. Owner approval, where required, is never skipped by the size of the change. | One constant; help generated from it. | A change of more files than any bound still needs owner approval. | Planned |
| GIT-24 | A required check is satisfied only by a passing result or by an explicit "not applicable" from the pipeline's path rules. A missing result is pending, never a pass. | Three states for each required check. | A check whose pipeline never ran blocks the merge. | Built: `TestARequiredCheckHoldsTheMergeBack` |
| GIT-25 | When the merge rule cannot be read, the merge is refused. | Fail closed. | Make the rule read fail. | Built: `TestAnApprovalLiftsNothingOnceItsGiverMayNotMoveTheBranch` |
| GIT-26 | A merge past the rules ("bypass") needs the bypass right, records the reason and the rule bypassed, and is still judged by every branch rule that is not part of the merge gate. | The landing goes through GIT-6's judge. | Bypass a review rule on a verified-only branch with an unsigned commit. | Planned |
| GIT-27 | The merge queue lands exactly the commit it tested: a candidate that changes after testing is tested again. | Queue entries hold the tested commit. | Push to a queued pull request. | Planned |
| GIT-28 | Comments and approvals are attached to a revision and carried to later revisions with a view of what changed between them; a force push creates a revision, never erases one. | Revisions table. | Force push; the earlier comments remain at their revision. | Built, but for the view across a force push |
| GIT-29 | The merge-queue lock and every pull-request sweep are held in the database, so several servers never merge the same entry twice. | Queue rows with a lease. | Two servers sweep at once. | Planned |
| GIT-30 | A pull request, comment or review written by an agent is marked as written by an agent, naming the person whose rights it narrows. | Agent principals. | An agent's comment shows the mark in the API. | Built: `TestAnAgentsReviewIsMarkedAsAnAgents`, `TestAThreadIsRepliedToResolvedAndItsCommentsChangedByTheirWriters` |

## Components

| Component | Planned path | Responsibility |
|---|---|---|
| Pull requests | `modules/git/pulls` | Pull requests, revisions, reviews, comments, merge, queue. |
| Owners | `modules/git/owners` | Parse the owners file, resolve owners per file, offer them by API. |
| Checks | `modules/git/checks` | Required checks from Flights and outside tools. |

```mermaid
%% alt: A pull request opens, becomes ready, gathers reviews and checks, and merges directly, by auto-merge or through the queue, or closes.
stateDiagram-v2
  [*] --> draft: open as draft
  [*] --> open: open
  draft --> open: ready for review
  open --> draft: back to draft
  open --> queued: add to merge queue
  queued --> open: removed with a reason
  open --> merged: merge when the gate holds
  queued --> merged: tested commit lands
  open --> closed: close
  closed --> open: reopen
  merged --> [*]
```

*Figure: every path to merged passes the same gate, evaluated for the exact head commit.*

## Mechanism

### Pull requests

A pull request is opened from a branch, from a fork, from the terminal by push option, by a Launch's write-back, by the dependency updater or by an agent. The compare view updates as the person types; the title comes from a single commit; a template fills the body; Markdown has a preview. A pull request can be a draft, edited, closed and reopened, labeled (from a label catalog), assigned, and given reviewers and reviewer groups. Reviewers can be assigned automatically by owners, round robin or least load. Every push adds a revision (GIT-28). A revert opens a new pull request linked to the original.

### Review

A review approves, requests changes or comments, and can be batched as pending comments before it is sent. Comments sit on a line, a range of lines or a file, form threads that are resolved and reopened, are edited and deleted (shown as deleted), and are marked outdated when the code moves. A suggestion is applied as a commit, alone or in a batch. Viewed marks are kept per person and file, for the change that was seen, and read as changed when the file changes. The files view shows unified or split diffs, owner chips per file, and loads very large diffs by file and by hunk with no fixed cap. Findings from scans appear on the lines they concern. Reviews may be dismissed with a reason. Keyboard shortcuts move between files and comments.

### Owners files

The owners file maps path patterns to people and groups (GIT-23). Owners per file are shown on the files view and offered by the API. A linter checks the file and reports unknown owners. A rule may require an owner's approval.

### Required checks

A branch rule lists required checks by name: a pipeline, a pipeline step, or a matrix base name, where the worst member wins. Results come from Flights of the platform, from Flights on outside hosts through a connection, and from outside tools that post a result through the API. Path-skipped work reports "not applicable" explicitly (GIT-24). Checks of a pull request show tests, coverage, new findings, policy decisions and Launches, with detail only for people who can read the Project.

### Merging

Methods: merge commit, squash, rebase and fast-forward only; a repository sets the allowed set and the default, message templates for merge and squash, and whether to delete the branch afterwards. Merge commits are signed by the Organization's key. The merge gate per branch rule: not a draft, no conflicts, up to date where required, enough approvals of the required role with no self-approval where required and stale approvals dismissed (GIT-22), owner approval, latest push approved by someone else, no changes requested, threads resolved, required checks satisfied (GIT-24), signed commits where required, an allowed method. The page states the blockers as a sentence. Auto-merge merges when the gate holds. A branch can be updated from its base. Conflicts can be resolved in the browser. Cherry-pick and revert of a single commit are available in the browser.

### Merge queue

Entries are ordered by priority and time. The queue tests each candidate on top of the ones ahead of it, in batches, and lands exactly what it tested (GIT-27). A page shows what is being tested with what, and why an entry was removed. A flaky test in quarantine does not remove an entry.

### Stacked pull requests

A pull request can target another pull request's branch. The stack is shown as one chain, rebased together when a lower entry changes, and merged bottom up; approvals stay with their revisions (GIT-28).

### Inbox and notifications

Every open pull request names whom it is waiting on: the author, a reviewer or an owner. The inbox lists review requests, changes asked, queue failures and notices, with open, unread, done and all views and a count in the top bar. Notification settings set a channel per kind, watch levels per repository or Project, quiet hours and a daily digest. A Home widget lists open pull requests.

### Work items and releases

Work items (with labels, milestones and a board) link to branches, commits and pull requests and close when a pull request merges; a branch can be created from a work item. Releases are cut per repository or per Project, carry notes and files, and can be published to a connected host.

## Data model

```mermaid
%% alt: A pull request has revisions, reviews, comments on revisions, viewed marks and queue entries; all tables are walled.
erDiagram
  PULL_REQUESTS ||--o{ REVISIONS : "one per push"
  REVISIONS ||--o{ COMMENTS : "anchored"
  PULL_REQUESTS ||--o{ REVIEWS : "against a revision"
  PULL_REQUESTS ||--o{ QUEUE_ENTRIES : "tested commit"
  PULL_REQUESTS ||--o{ CHECK_RESULTS : "required checks"
```

*Figure: reviews and comments point at revisions, so a force push adds history and never rewrites it.*

| Planned table | Notes |
|---|---|
| `git.pull_requests` (built) | `org_id`, `repository_id`, `number`, `state`, `is_draft`, `head`, `base`, `author_principal`, with the description sealed (`body_sealed`) and the title kept in the clear |
| `git.pull_counters`, `git.pull_revisions` (built) | The next number of a repository; one revision per push, never rewritten |
| `git.pull_reviews`, `git.pull_reviewers` (built) | Verdict, revision and head of each review, its text sealed; who is asked |
| `git.pull_threads`, `git.pull_comments` (built) | Where a thread was written and where its lines are now, the lines sealed; each comment, its text sealed |
| `git.pull_viewed` (built) | The person, the path and the id of the change they saw |
| `git.queue_entries` | `tested_commit`, lease, removal reason |
| `git.check_results` | source (Flight, outside tool), state (`pending`, `passed`, `failed`, `not_applicable`) |

## Failure modes

| Situation | What happens |
|---|---|
| Head moved during merge | Refused; checks run again (GIT-21). |
| Rule unreadable | Merge refused (GIT-25). |
| Queue candidate fails | Removed with the reason; the next candidates are retested without it. |
| Outside check never reports | Pending until a visible timeout, then reported missing. |

## Limits

| Limit | Planned default |
|---|---|
| Required checks per rule | 20 |
| Branch rule patterns per repository | 100 |
| Queue batch size | a visible setting |
| Diff size | no fixed cap; loaded by file and hunk |

## Trade-offs

| Decision | Rejected | Why | Cost accepted |
|---|---|---|---|
| "Not applicable" as a state. | Counting a path-skipped check as passed silently. | A silent pass was a real security hole on another host. | Pipelines report applicability. |
| Revisions kept on force push. | Rewriting the review with the branch. | Review must survive rebases. | Storage of every revision's comment anchors. |

## Built so far

**What is built** is the life of a pull request, what it changes, its reviews, its checks and its merge. A pull request is merged by a person who asks for it: there is no automatic merge and no queue yet.

- **Checks.** A run for a pull request reports what it came to, the pipeline as a whole and each step, in the unit that starts or ends it (`git.pull_check`), and `gitListPullChecks` lists them for the commit the pull request is at. What counts is the run of the pipeline file the **target branch** has, on the change merged with the target (PIPE-9); the scripts it calls are those of the change. When that file cannot be read, the check fails. When the change touches that file, or brings the first one, the file of the change runs besides, without secrets, as a check marked `proposed`: it is shown, no rule rests on it, and it becomes the file that counts when the pull request is merged. The newest run has the last word on a check: a result of an earlier merge or an earlier run that comes late changes nothing.
- **Required checks.** A rule of refs names the checks a merge into its branches needs (`required_checks`, at most 20): a pipeline (`build`) or one of its steps (`build/test`, where the worst member of a matrix wins), by its exact name. The checks of every rule that covers the branch are asked for together. A check satisfies only when it passed, or was left out by the path rules of the target's file, for the very head that is merged; one that failed, was stopped, goes on or never reported holds the merge back, and the answer says which (GIT-24). A merge locks the checks of the pull request when it decides, so a run that starts meanwhile is seen by it or comes after it. Only the head has to be the one that was tested. When the target moved on since a run, the check is marked `old` and still counts, so two changes that pass alone can break the target together: a rule that asks for an up to date branch is not built. Two things to know when you set one. Required checks hold **merges**: where the rule also allows a direct push (`allow_direct`), whoever may push goes round them, and the answer to saving such a rule warns of it. And a check is matched by the **name** of the pipeline, so whoever may change pipelines can give the name of a required one to a pipeline that reads a weaker file: give that permission to those you trust with the checks. `gitTestPullRequest` has the change merged with the target as it is now and tested again, for whoever may change the pull request. Results from outside tools are not built.

- **The merge a pull request is tested with.** When a pull request is opened, when it is reopened with its branches somewhere else, and each time its source moves or somebody asks (`gitTestPullRequest`), a job (`git.pull_test`) merges the change with the target, with no transaction open, and keeps the merge under `refs/launchway/pull/<number>/merge`. No push writes that namespace, no rule of the repository is about it, and no branch moves. The job records the merge (`git.pull_test_merged`) and sends the signal `git.pull_request_test_merge`, with the commit of the change, the commit of the target, the merge, the paths the pull request changes, and who made the change with the permissions they hold, so a pipeline tests what the target will hold and not the change alone. However often the job runs, one request for a test is one signal. A change with conflicts gives no signal, so nothing is tested, and `gitGetPullMergeability` names the files. A move of the target makes nothing again: the signal carries the target's commit, so a result can be told to be old. When it is not known who moved the source (a push that the server found by reading the branches), the author of the pull request stands for them.
- **The life of a pull request.** A pull request can be opened, listed, read, edited, closed and reopened through the API (`gitOpenPullRequest`, `gitListPullRequests`, `gitGetPullRequest`, `gitUpdatePullRequest`, `gitClosePullRequest`, `gitReopenPullRequest`), under the permission `git.pull_write` (developer and above); reading needs `git.read`. A pull request keeps the head and base commits its two branches were at when it was opened, as its first revision. A branch with nothing the other lacks is refused, and so is a branch that does not exist (422, naming the field). A title is one line, counted in characters, with no control character and none of the characters that reorder or hide text (the bidirectional controls and the zero-width and byte-order marks). A list leaves the description out of its items, and can be narrowed by state, by author, by source branch or by target branch, and by one of the last three together with a state; each of those lists is read through an index that ends in the number, so a page reads the rows it shows and one more, and any other combination is refused (422). A search of titles is not built. A pull request is not opened, edited or reopened in an archived repository (409); it can still be read and closed there. **The rules that hold everywhere:** (1) the push record takes no pull lock and writes no pull request row, ever: it records the push, queues what must follow, and sends the signal `git.ref_updated`, whatever pull requests exist; (2) no Git read happens while a unit holds the repository's pull lock or the lock of a pull request row; (3) no call to the key service happens under either, so the keys of the Organization are warmed before the lock is taken; (4) every unit that locks more than one pull request row takes the repository's pull lock first, the purge included (the one exception, the erasure of a deleted Organization, runs when the Organization is frozen and no push, open or read can reach it, which the code names with the places that guarantee it). Opening and reopening read both branches, and seal the description, before they take any lock, and record the tips they read (an opening looks again, under the lock, that the repository is still live, so one that went to the trash meanwhile gets no pull request); a push that lands after that read is picked up by a job (`git.pull_retip`), not by a second read under the lock.
- **One live pull request between two branches.** A table index holds it: there is one open or queued pull request for a repository, a source branch and a target branch. Two opens at once end with one created and the other refused (409); a closed pull request cannot be reopened while another is live between the same branches.
- **Who may change one.** Its author, or a maintainer (a holder of `git.pull_admin`), may edit, close and reopen it; another developer may read it and may not change it (403). The author is the actor's own identity, the same one a bypass of a rule of refs matches: an agent is not the person it acts for (the person opened by an agent is shown, and the person may not change it by being that person), and a deploy key or a pipeline item is never an author, whatever its id. An agent that opens a pull request is its author under its own account id (marked as written by an agent); when the call comes over a token, no person is shown as the author. This page claims no more than that: naming the person whose rights an agent narrows (GIT-30) is not built.
- **Revisions.** Every push that moves the source or the target of a live pull request gives it a revision (GIT-28); a force push adds one and erases none. **The delay:** the revision is not made by the push itself. The push record sends `git.ref_updated` and ends; a subscriber of that signal inside the git module (`git.pull_follow`), run as a job of its own after the record committed, takes the repository's pull lock and gives each live pull request that names the branch its next revision from the new head and base commit ids, in one statement. Between the push and that job (normally well under a second, longer if the queue is busy) the pull request still shows the commits it had; the API and the page show a revision as `pending: true` until it has been read, and a revision that does not exist yet simply is not listed. Signals are delivered at least once and in no promised order, so each pull request keeps, for each side, the number the push record gave the last push it followed; a signal that carries a lower or equal number moves no tip, so a duplicate or a late signal never takes a pull request back. The number is given when the push is recorded, after Git moved the branch, so two pushes that come together can be numbered in the other order than the one Git made them in, and the number alone does not prove where the branch is. So every signal that gave a pull request a new number queues, in the same unit, one job that reads the branch (`git.pull_branch`): one for a branch, whatever the number of pull requests that name it and however many pushes come while it waits to start. Its read has ten seconds. Every signal with a higher number that names a branch of a pull request moves that number, even when the branch is already at the commit the pull request holds. A branch that was made or deleted moves only the number: a deletion leaves the pull request as it is, and a branch made again is brought to its new tip by that read. The job reads the branch once, with no lock, after every push up to its number moved the branch; then, under the pull lock, one statement brings to that commit every live pull request that names the branch, holds another commit and has followed no later push, each with a revision. If it moved one, or left one alone that a later push had moved elsewhere, and pushes were numbered since, it queues itself again at the last number, so what it read before a later push never stays; a read that finds nothing to do ends the series. A read that cannot be made is tried again as a re-tip is (below), while a live pull request names the branch. A pull request opened from a read of Git takes the number of the last push recorded before it read, so a late signal of a push recorded earlier cannot move it back; the signal of a push that was in the read and was recorded after it can, and the read it queues brings the pull request to the branch again. A copy of the repository that lags behind the disk that takes the pushes may not serve that read, which must see every push recorded before it. The subscriber follows a push for a repository in the trash too, so a signal that arrives after the move to the trash is not lost when the repository is restored; it does nothing for one that is being purged. What needs the repository's history, whether the push rewrote it and the merge base, is read afterwards by two jobs. The first (`git.pull_settle`) takes the pull lock (so it waits for a push that is being followed and does not miss its revisions), takes a page of pending revisions in a short unit, marks them as held by that job with a time, and queues the second (`git.pull_read`) and, as a safeguard, itself again after a lease, so a read job that was lost is replaced and its revisions are taken again. The second reads Git with no transaction and no lock open, for no longer than a set time in all (`PullSettleBudget`), each read for no longer than a set time of its own (`PullReadLimit`, which must be less than the budget or the module refuses to start), and writes what it found in one short unit that takes the repository's pull lock first, then the pull requests in the order of their ids, and settles, releases or defers only the revisions it still holds. A revision is charged an attempt only for a cause that is its own: a read that is too large (`too_large`), a read that took longer than the role allows one read (`too_slow`), or a Git command that failed (`git_failed`). After each it waits before it is taken again, five seconds at first and twice as long each time, to at most five minutes. At eight such attempts it is given up on: it is shown with `unread: true` and the `unread_reason`, is no longer pending, and is tried again by the next push to its branch, by a reopening or by a re-tip. Any other cause (Git not ready, killed before it could answer, busy, the repository not on the server, a transport error) costs no attempt: the revision stays pending and is put off, for 30 seconds at first and twice as long each time, to at most five minutes; but only for a day in all: a revision that could not be read for 24 hours is given up on as `unread` with the reason `unavailable`, and an entry says so. A run that ran out of its own time gives back the revisions it did not reach, and the one it was reading, with a wait of a few seconds, so the next run does not take them at once; it costs them no attempt. Until a revision is read it shows `pending: true` and its `forced` mark means nothing. Each revision is compared with the head of the revision before it (the pull request's own history, not where the branch was before the push), so a branch deleted and made again, or moved while the pull request was closed, is compared with what the pull request held. It is marked `forced` only when that earlier head is readable and the new head does not contain it, or when the earlier head is gone and the new one is readable; when the new head itself cannot be found the revision is `unknown: true`, never `forced`. Reopening reads both branches again and records a revision if either moved, and queues a re-tip if a push moves them after that read; a source branch that is gone refuses the reopening (422). Revisions are listed a page at a time (`gitListPullRevisions`); a long-lived pull request against a busy target gains a revision for each push to the target, and for now that is bounded only by paging. The re-tip job (`git.pull_retip`) is what closes the gap between the read of an opening or a reopening and its commit: it reads both branches again with no lock, and writes a revision only when the pull request is still at the revision it was queued for, none of its push numbers moved since, and a tip differs; the push numbers are what stop a read that was made between a push away from a commit and a push back to it from writing the commit that is no longer the tip. Two re-tips of the same pull request, revision and numbers are one job. When it cannot read, or when the pull request moved on and is not at the tips it read, it queues itself again later at what the pull request is then; it stops when the pull request is no longer open, and after a day, with an entry.
- **Reviews.** A review (`gitReviewPullRequest`) approves, asks for changes or comments, at the commit its reviewer read, which the request names: when the pull request is at another commit by then, also when a push is followed while the review waits, the review is refused (409). So nobody approves code they did not see. The last decision of a reviewer takes the place of the earlier one, and a comment leaves it. Only a person approves or asks for changes: the table refuses any other row. An agent or a service account comments, and is marked as one (GIT-30).
- **What an approval is worth** is worked out each time it is asked for (`gitGetPullReviewStanding`), from the reviews, the head and the rules, and written nowhere, so no push has to reach a review for its approval to fall. A rule of refs says it for the branches it covers, the strictest rule holding: an approval counts only for the commit it was given for (`fresh_only`), the author's does not count (`not_by_author`, which takes in the person an agent opened it for), and nor does that of whoever pushed the latest commit (`not_by_pusher`). With no such rule every approval counts, the author's own too, which the ledger marks. The approval of someone who may no longer review never counts. When a rule or the right of a reviewer cannot be read the answer is an error, never a count. Each decision says whether it is of the very head (`for_head`): whatever gives something out for an approval takes only those.
- **Asking and dismissing.** A member who may review can be asked for a review, and is asked until they give one. A review can be dismissed with a reason, which stays beside it: by its reviewer, or by a maintainer, who must be a person. The author of a change cannot clear a request for changes out of its way.
- **Comments.** A thread (`gitStartPullThread`) is about the pull request, a file, or lines of the old or the new side of one, and keeps the lines as they were. The request names the commit that was read, and a line the file does not have is refused (422), so no comment hangs on nothing. A review can carry comments, all of them or none. Whoever may review replies (`gitReplyPullThread`) and resolves or reopens a thread (`gitResolvePullThread`), with an entry for each. Only its writer changes a comment; its writer or a maintainer deletes it, which removes the words for good and leaves that there was one. No entry holds what was written.
- **Where a comment is after a push.** A push asks for the read of its revision, and that asks for a job of its own (`git.pull_place`) which looks for the lines of each thread, with no transaction open. While only commits were added, the patch of the file says where the lines went; after a rewrite the kept lines are looked for in the new file, and count as found only where they are there once. Until the job has run a thread says its place is `pending`; when its lines were changed or are gone it says `outdated`, and still shows the lines and the commit it was written about (GIT-28).
- **Suggestions.** A comment on lines of the new side can hold a `suggestion` block: the lines that take the place of those it is on. `gitApplyPullSuggestions` makes one commit on the source branch of the suggestions of up to as many comments as the contract allows, all of them or none. It is the commit of `gitCommitFiles` in every respect, so it needs `git.push`, is judged by the rules of the branch and is recorded as a push of the one who applies it. The request names the head that was read. A suggestion whose lines changed since, two that touch the same lines, and one whose place is still `pending` are refused with the reason. Applying a suggestion does not resolve its thread.
- **Viewed marks.** A person marks a changed file as viewed (`gitMarkPullFileViewed`), and the list of files answers `yes`, `no` or `changed` for whoever asks. The mark holds the id of the change to the file, not the revision, so a push that leaves the file as it was leaves the mark, and one that changes it makes it `changed`. Nobody sees the marks of another, an agent has none, and they are not in the ledger, since reading is not an act on the change. A person holds at most 5,000 marks on one pull request.
- **What it changes.** `gitGetPullFiles` lists the changed files with their owners, `gitGetPullDiff` gives the patch of one file and `gitComparePullRevisions` compares two revisions by number, all read from the repository's own storage at the commits the pull request holds. Owners come from the owners file at the base commit, never from the branch that proposes the change. The work of matching is bounded before it begins, by the bytes of the patterns times the bytes of the changed paths, so a file of patterns made to be slow cannot hold the server. The owners answer says it is not complete when the list of files was cut, when the owners file could not be read, when its patterns are more work than that bound (no file is matched then), and when the owners file has a line that is not valid (such a line owns nothing, which must never read as "no owner is needed"). When the commits can no longer be read because the source branch was deleted or rewritten, the answer says so. **A limit:** the head a force push replaced is no longer reachable from any branch and a read follows only reachable commits, so revisions on either side of a force push cannot be compared until the server keeps a reference for each revision; that is not built.
- **Whether it can be merged.** `gitGetPullMergeability` answers `ready`, `waiting` (for reviewers), `blocked` (by something its author can change), `checking` (Git has not said yet), `merged` or `closed`, and names each reason with whose turn it is. The merge is tried in Git without changing anything, so files in conflict are named. It is the same judgement the merge makes: a draft or a title that says work in progress, conflicts, a request for changes that stands, too few approvals (`required`, 0 to 10, in a rule of refs, the highest number holding), and what the rules of the target branch say, the checks they ask for too. When no rule asks for a check `checks_judged` is false in both answers, so nobody reads "can be merged" as "its checks passed".
- **The merge.** `gitMergePullRequest` merges the commit its caller names as the one they read (GIT-21). `merge` makes a commit with both histories; `squash` makes one commit, by the one who merges, that names the authors of the commits; `rebase` makes the commits again on the target, each with its author, date and message, and the one who merges as its committer. The commit is made beside the repository, everything is judged again right before Git is asked, and Git moves the target only from the commit the merge was made on: a push that arrives first is never lost, nothing is merged, and the merge can be sent again (409). When Git's answer is lost, a job asks what became of the merge and records it once, for the one who merged. A merge is recorded as the push it is (so pipelines start) and as a merge. `delete_branch` removes the source in the same move, but never the default branch, a branch a rule keeps, or one another live pull request needs: the merge is then made and `branch_kept` says why.
- **Merging into the default branch.** Only a holder of `git.push_default` moves the default branch, or a branch that may use secrets, and a merge is no way around that. Anyone else who may merge needs, besides what the rules ask, the approval of somebody who holds that permission now, who is neither the author nor anyone who ever pushed that commit to the pull request, given for the very commit that is merged. The approval of an agent never counts. A branch whose rule takes no direct push takes a merge.
- **Erasure.** When an Organization is deleted its revisions and pull requests are erased a batch at a time, before its repositories, so no repository takes thousands of rows with it in one statement. Purging one repository does the same for that repository's revisions and pull requests, a batch in each unit: the purge marks the repository as being purged at once, so it cannot be restored or listed half erased, a job (`git.repository_purge`) erases one batch after another, each unit of the purge taking the repository's pull lock before the row of the repository, and the repository row goes with the last, recording how many pull requests went with it. A purge whose job was lost is driven on by asking again: the request that purges a repository that is already being purged queues the next step.

The pure rules are in `modules/git/pulls` and `modules/git/owners`.

**Who can read.** Every operation here requires a member of the Organization who holds `git.read`; there is no anonymous or outside read of the API. A repository's visibility (including showing it outside the Organization) governs the Git transport, not these operations, so a pull request's description is not opened to people outside the Organization today. If an outside read of a public repository's pull requests is ever added, the description would be shown to them by design and that must be decided then.

The description is customer content and is kept sealed under the Organization's key. The title is kept in the clear, as a repository's name is, so a list can be found by it; it is a label for people to read and is expected to hold no secret, which a person who writes one into a title chooses against the guidance in the operation. No entry of the ledger holds a title or a description, only numbers, branch names, commit ids and states.

Reviewing needs `git.review` (developer and above). Merging needs `git.merge` (developer and above). `git.bypass` (owner), to go past the reviews, is planned; a decision (approve, dismiss, merge, bypass, queue, auto-merge, settings) is never taken by an agent.

## Verification

Tests of the pure rules are in `modules/git/pulls` and `modules/git/owners`; the operations built are tested through the API in `modules/git`. Planned tests per invariant remain, and a multi-server test of the queue (GIT-29).

## Known limits

Who pushed a branch last, and the commit they left it at, is kept with each push (`git.branch_pushes`). When somebody else opens or reopens the pull request, that person is saved with the revision and is the pusher for `not_by_pusher`, and is never independent of the commit. What is not known: who pushed a branch before the server kept this, for which whoever opened or reopened the pull request is taken, and who pushed the same commit to another branch or to one that was deleted since.

A merge into a branch that others push to all the time is refused each time a push comes first, and has to be sent again; the queue is what ends that. A repository cannot choose its methods or its messages yet, and commits made by the server are not signed.

AI review that can be required, and review nudges, are recorded in the [feature ledger](../../reference/feature-ledger.md) as planned; their rules are not specified on this page.

## Rules of refs and a merge

A merge moves a ref like any other writer and goes through the same judge, with the move marked as the server's, so a protected branch binds the merge button as it binds a push, and a bypass of a rule is recorded with who and why. A rule that takes no direct push takes the merge; every other part of it holds. What a merge must have (the number of approvals and which of them count) sits beside the rule of the branch, not in a table of its own. A push can write nothing under the server's own namespace `refs/launchway/` (GIT-4). What the server keeps there is the merge of a pull request that is tested; a replaced head is still unreachable for a read, as said above.
