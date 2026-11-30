# Triggers

<p class="rm-crumbs"><a href="../roadmap.html">Roadmap</a> › Areas › Triggers · <a href="../roadmap-list.html">as a list</a></p>

Something happens; Launchway decides in the open whether it starts a Flight (run), which pipeline at which commit and with which values, and writes down why, every time. <!-- roadmap-status --> **Status.** As of 29 November 2026. Of the 10 milestone items on this page: 1 available, 1 in progress, 8 planned. <!-- /roadmap-status --> **In short:** pushes, pull requests, tags, path filters, schedules, webhooks, event sources and triggers on the results of other pipelines are **available today** (see [triggers](../guide/triggers.md) and [result triggers](../guide/result-triggers.md)); the record of why every event did or did not start a Flight is available too; one condition for every trigger is in progress, and trying a trigger before it fires is planned in [Milestone 2](milestone-2.md).

## From "something happened" to "a Flight started" {#from-something-happened-to-a-sortie-started}

```mermaid
flowchart TD
  A["Something happens"] --> B["Event recorded"]
  B --> C{"Authentic?"}
  C -->|yes| D{"Passes the trigger's filter?"}
  D -->|yes| E{"Declared by reviewed code?"}
  E -->|yes| F["Event data becomes typed inputs"]
  F --> G{"Valid, and not a duplicate?"}
  G -->|yes| H["Queue and lane"]
  H --> I["Flight starts"]
  C -->|no| R["Decision recorded with its reason"]
  D -->|no| R
  E -->|no| R
  G -->|no| R
  I --> R
```

Every kind of event takes the same path. Only reviewed code can arm a trigger: a pull request cannot switch triggers on for itself, and forks and automation accounts start restricted Flights.

## Declared beside the pipeline

Triggers live in the pipeline file under `on:`, in Git, so they are reviewed like any other change. Planned: each trigger can carry a condition, a yes-or-no decision written in the expression language that decides (the same one event sources and result triggers use today, see [expressions](../reference/expressions.md)), every moment of a pull request's life can start a Flight, and a person who may write can start one by typing a command in a comment. Secrets and permissions for incoming endpoints stay in the product, never in the file.

## Tried before, explained after

```mermaid
flowchart LR
  Ev["A past or sample event"] --> Try["Try the trigger"]
  Try --> Ans["Would start, or would not,<br/>with the sentence why"]
  Rec["The record"] --> Why["Why did my push not start a Flight?"]
```

Planned: you can try a trigger against a real past event before you merge it, and ask afterwards why an event did or did not start a Flight. The triggers page says, for each connected code host, whether events arrive by webhook or by polling and how long a push took to become a Flight. Launchway's own events go out to other systems in one open standard event format.

## What it will not do

A trigger cannot see secrets it was not given, and it never starts a Flight from code nobody reviewed. When a code host does not send an event, Launchway can only notice by polling, and says so.

Go back to the [Roadmap](../public/roadmap.html).
