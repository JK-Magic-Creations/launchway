# Configuration as code

<p class="rm-crumbs"><a href="../roadmap.html">Roadmap</a> › Areas › Configuration as code · <a href="../roadmap-list.html">as a list</a></p>

Everything that configures a system is code in Git, and Launchway is the control center for it. <!-- roadmap-status --> **Status.** As of 28 November 2026, 16 milestone items name this page: 6 available, 0 in progress and 10 planned (what is already in the Available today list is counted there). <!-- /roadmap-status --> **In short:** first slice built (Ansible and OpenTofu steps, run reports, built-in state, drift as a check run); the rest is planned in [Milestone 3](milestone-3.md). The tools stay the tools: Terraform, OpenTofu and Ansible run as themselves, and Chef follows by choice.

## A configuration change is a plan

```mermaid
flowchart TD
  G["Change in Git"] --> P["Plan or dry run"]
  P --> R["Reviewed, then approved or rejected"]
  R --> A["Apply exactly what was reviewed"]
  A --> H["Results per host and task"]
  H --> D["Watch for drift"]
  D -.->|"converge now"| P
```

## The control center

Inventories, pipeline templates as job templates with a form for their inputs, schedules, credentials, role-based access and job output sit in one place. You see every host and every difference between what the code says and what is there.

## Honest limits

Ansible cannot apply a saved plan the way Terraform can, so a guard enforces it and the page says it is weaker. Check mode is not perfect in any tool. Some changes, such as a dropped database, cannot be undone by applying older code, so Launchway marks them before the apply.

Go back to the [Roadmap](../public/roadmap.html).
