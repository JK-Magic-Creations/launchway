# Quality and reports

<p class="rm-crumbs"><a href="../roadmap.html">Roadmap</a> › Areas › Quality and reports · <a href="../roadmap-list.html">as a list</a></p>

The test report becomes the one place where everything known about a change's quality comes together, judged by the same policies as everything else, and written out as one report for every Flight (run) and every release. <!-- roadmap-status --> **Status.** As of 28 November 2026, 14 milestone items name this page: 0 available, 0 in progress and 14 planned (what is already in the Available today list is counted there). <!-- /roadmap-status --> **In short:** Test reports from 13 formats, coverage, flaky-test history and hosted HTML reports are **available today** (see [the test report](../guide/the-test-report.md) and [test results](../guide/test-reports.md)); coverage of changed lines, quality gates as policies, one-file reports and trends are planned in [Milestone 2](milestone-2.md).

## What flows into the test report {#what-flows-into-the-debrief}

```mermaid
flowchart LR
  T["Tests, in every common format"] --> D["The test report"]
  C["Coverage"] --> D
  Q["Code quality"] --> D
  I["Security scan findings"] --> D
  P["Performance"] --> D
  S["Summaries and notes from any step"] --> D
  D --> G{"Quality gates:<br/>Policies"}
  G --> R["One report for the Flight"]
```

Each source has a built-in default or a connected tool, with one in charge. Planned quality gates read like plain rules: no new failures, coverage of the lines you changed, no new severe findings, each with waivers that have an owner and an end.

## One report you want to open

```mermaid
flowchart TD
  Rec["The record"] --> SR["Report for a Flight"]
  Rec --> RR["Report for a release:<br/>what changed, who cleared it,<br/>where it launched, how it behaved"]
  RR --> EP["The same facts as an evidence pack"]
```

Planned: each report is one self-contained file. It works offline, reads well on a phone, is accessible, can be attached to a pull request and can prove it was not edited. The release report and an auditor's evidence pack are the same facts in two views, compared with the last good release and shown over time.

## What it will not do

A report shows what was measured. Where there is not enough data it says so rather than show a flattering number, and quality figures are never a ranking of people.

Go back to the [Roadmap](../public/roadmap.html).
