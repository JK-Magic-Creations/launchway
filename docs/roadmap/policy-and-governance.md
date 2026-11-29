# Policies, Clearance and evidence {#standing-orders-clearance-and-evidence}

<p class="rm-crumbs"><a href="../roadmap.html">Roadmap</a> › Areas › policies, Clearance and evidence · <a href="../roadmap-list.html">as a list</a></p>

Before a change merges, a Flight (run) starts, an image is pushed or a Launch goes out, Launchway judges it against the same policies (policies and repository standards), asks the right people for Clearance (approval), and refuses to launch during a Freeze, while roll back (rollback) always stays open. <!-- roadmap-status --> **Status.** As of 28 November 2026, 16 milestone items name this page: 0 available, 0 in progress and 16 planned (what is already in the Available today list is counted there). <!-- /roadmap-status --> **In short:** Policies judged when a Flight starts, when an image is pushed and before a Launch, with waivers that expire, Clearances, change records and Freezes, are **available today** (see [policies](../guide/repository-policies.md), [policy rules](../guide/policies.md) and [changes](../guide/changes.md)); the merge point, the setting-change point and evidence packs are planned in [Milestone 3](milestone-3.md) and [Milestone 7](milestone-7.md).

## Every point where a change is judged

```mermaid
flowchart LR
  C["Commit"] --> M{"Merge<br/>(planned)"}
  M --> S{"Flight start<br/>(today)"}
  S --> B["Build, test, Security scan"]
  B --> P{"Image push<br/>(today)"}
  P --> L{"Before a Launch<br/>(today)"}
  L --> O["Post-launch watch"]
  X["A secret, variable or Switch changes"] --> K{"Setting change<br/>(planned)"}
  R["Rollback"] -.->|never blocked| T["Last stable state"]
```

Every path to production passes through these points; there is no side door. Every verdict is one of four answers (allow, warn, require a Clearance, deny), written to the record with its reasons and readable by a person.

## Set once, inherited with locks

```mermaid
flowchart TD
  B["Organization: only signed images in any production Environment (locked)"] --> W["Group: one other person clears production"]
  W --> Q["Project: tests before staging"]
  Q --> F1["Repository storefront: adds its own rule"]
  Q --> F2["Repository payments: two people clear production"]
  F2 -.->|tries to waive the locked rule| X["Refused"]
```

Rules are set at the Organization, Group, Project or Repository. A level above can lock a rule; a level below can only add or tighten. Planned: you can try a rule against last month's record before you enforce it, and see which Launches it would have stopped.

## Evidence as a by-product

Because every verdict, Clearance and Freeze is on one record, the evidence an auditor asks for already exists. Planned: one evidence pack per release, mapped to the controls of published frameworks, and a read-only view for an auditor. Launchway is not certified against any standard; it provides controls and evidence.

## What it will not do

A policy judges facts that are on the record; it cannot see what never reached Launchway. Roll back is never held for a rule or a Clearance.

Go back to the [Roadmap](../public/roadmap.html).
