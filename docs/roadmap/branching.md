# Branching patterns

<p class="rm-crumbs"><a href="../roadmap.html">Roadmap</a> › Areas › Branching patterns · <a href="../roadmap-list.html">as a list</a></p>

Launchway supports every major way teams branch and release, recognizes the one a repository already uses, and lets a team move to another step by step without rewriting its pipelines. <!-- roadmap-status --> **Status.** As of 28 November 2026, 4 milestone items name this page: 0 available, 0 in progress and 4 planned (what is already in the Available today list is counted there). <!-- /roadmap-status --> **In short:** branch rules, protected tags, the merge queue, forks and triggers on branches, tags and paths are **available today** (see [pull requests](../guide/pull-requests.md) and [forks](../guide/forks.md)); patterns as pipeline templates, branch roles and recognition are planned in [Milestone 3](milestone-3.md).

## Branches have roles

```mermaid
flowchart LR
  P["The pattern a Flight uses"] --> R["Each branch gets a role:<br/>trunk, change, integration,<br/>release, hotfix or Environment"]
  R --> T["Triggers read the role"]
  R --> S["Steps read the role"]
  R --> B["Branch rules read the role"]
```

A pattern is data, not a pipeline. Pipelines say what to do for a role, so changing pattern changes the roles, not the pipeline file.

## The patterns, as equals

Planned, each as a pipeline template: trunk-based development with short-lived branches; a main branch with feature branches and pull requests; release branches cut from main with fixes carried back; a long-lived integration branch with release and hotfix branches; a branch per environment; forks with pull requests from outside contributors; many Repositories in one repository; many repositories released together; tag-based releases for libraries and tools; and promotion by pull request. None is forced.

## Recognized from history

```mermaid
flowchart TD
  H["The repository's history"] --> A["Which pattern it looks like, and why"]
  A --> O["One reviewed change:<br/>pipeline template and branch rules"]
  O --> Y{"A person accepts?"}
  Y -->|yes| D["In use"]
  Y -->|correct it| A
```

Planned: when a repository is created or brought in, Launchway reads its history, says which pattern it looks like and why, and offers the matching setup as one change a person reviews. When history is not enough, a few plain questions lead to the simplest pattern that fits. It helps and never enforces.

## What it will not do

Launchway does not rewrite your branches. Moving to another pattern is a plan of small reviewed changes, each one you accept.

Go back to the [Roadmap](../public/roadmap.html).
