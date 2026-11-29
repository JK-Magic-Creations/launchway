# Speed and continuous deployment

<p class="rm-crumbs"><a href="../roadmap.html">Roadmap</a> › Areas › Speed and continuous deployment · <a href="../roadmap-list.html">as a list</a></p>

Speed is something Launchway measures, explains and defends for every pipeline, so a change reaches production as fast as it safely can. <!-- roadmap-status --> **Status.** As of 28 November 2026, 8 milestone items name this page: 0 available, 0 in progress and 8 planned (what is already in the Available today list is counted there). <!-- /roadmap-status --> **In short:** caches that never change a result, re-running only what failed, and flaky-test history are **available today** (see [build caches](../guide/build-caches.md) and [approvals and re-runs](../guide/approvals-and-reruns.md)); where the time goes, building only what a change affects, speed budgets and continuous deployment are planned in [Milestone 2](milestone-2.md) and [Milestone 8](milestone-8.md).

## Where the time goes

```mermaid
flowchart LR
  W["Waiting for a Runner"] --> St["Starting"]
  St --> Fe["Fetching"]
  Fe --> Bu["Building"]
  Bu --> Te["Testing"]
  Te --> Pe["Waiting on people"]
  Pe --> L["Launch"]
```

Planned: every Flight (run) shows these parts, each measured from the record, so a slow pipeline says why it is slow.

## Only what a change can affect

```mermaid
flowchart TD
  Ch["Files changed"] --> G["The software graph and what each step reads"]
  G --> Run["Steps that must run"]
  G --> Reuse["Steps whose inputs did not change:<br/>result reused"]
  G --> Skip["Steps the change cannot reach:<br/>skipped, with the reason"]
  Run --> Why["Why? on every line"]
  Reuse --> Why
  Skip --> Why
```

Planned: Launchway works out the set from the software graph and from what each step declares it reads, shows the reason for every step it runs, reuses or skips, and lets a person widen it. A cached or reused result is only used when it cannot differ.

## A speed budget for every pipeline

Planned: every pipeline has a budget. A slowdown is reported like a failing test and traced to the change that caused it. Tests are split across runners by how long they take, and runners and images are warm before a Flight needs them.

## Continuous deployment where the rules allow

Planned: a merged change goes to production with no person in the way wherever every policy allows it, with post-launch watch (the watch after a Launch) and automatic roll back (rollback) as the safety. A Clearance (approval) that a level above requires stays. For each manual step that remains, Launchway gathers the evidence that would show whether it can go.

## What it will not do

Speed never wins over a result: a step is skipped or reused only when it cannot change the outcome, and a Flight says when it cannot be sure.

Go back to the [Roadmap](../public/roadmap.html).
