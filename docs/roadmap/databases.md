# Databases

<p class="rm-crumbs"><a href="../roadmap.html">Roadmap</a> › Areas › Databases · <a href="../roadmap-list.html">as a list</a></p>

Two jobs: keep Launchway working when a database machine fails, and deliver changes to your own databases safely. <!-- roadmap-status --> **Status.** As of 28 November 2026, 22 milestone items name this page: 0 available, 1 in progress and 21 planned (what is already in the Available today list is counted there). <!-- /roadmap-status --> **In short:** the application side already rides through an outage; the rest is planned in [Milestone 10](milestone-10.md).

## One writer, always with an up-to-date copy

```mermaid
flowchart TD
  Servers["Launchway servers"] --> Primary["Primary database"]
  Primary -->|"not done until<br/>a copy has it"| Copy1["Copy 1"]
  Primary --> Copy2["Copy 2"]
  Watcher["Operator"] -.->|"promotes a copy<br/>if the primary dies"| Copy1
```

Launchway keeps one writer at a time because several decisions need one agreed order: which Flight (run) takes a lane, what number a Flight gets, who holds a lease. When the primary dies a copy is promoted without a person, and Launchway waits, retries and buffers meanwhile.

## A database change as a plan

```mermaid
flowchart TD
  A["Change set in Git"] --> B["Checks"]
  B --> C["Backup"]
  C --> D["Apply with a standard tool"]
  D --> E["Watch"]
  E --> F["Promote"]
```

A change set is checked before it runs: what it will run, what it will lock, and whether it removes something a running version still uses. Liquibase is the first supported tool. Roll back (rollback) for data means rolling forward, a compensating change, or a restore, and Launchway never claims a roll back it cannot do.

Go back to the [Roadmap](../public/roadmap.html).
