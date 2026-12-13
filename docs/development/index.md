---
title: "Developing Launchway"
level: contributing
status: exists
question: "How is this project's own code built and checked?"
---

# Developing Launchway

**Question.** How is this project's own code built and checked?

**Up:** [How to read these docs](../how-to-read.md)  
**Down:** [Build and check](build-and-check.md) · [Gates](gates/index.md) · [How to contribute](../contributing/index.md)

This section describes how this project's own code is built and checked. None of it is required of anyone who uses the platform: an Organization sets up its own pipelines and environment, and the platform does not impose these tools or rules (see [Your pipeline is yours](../concepts/your-pipeline-is-yours.md)).

## Build and check

| Page | Holds |
|---|---|
| [Build and check](build-and-check.md) | Prerequisites, the test database and the order of the gates. |
| [Make targets](make-targets.md) | Every `make` target. |
| [Repository layout](repository-layout.md) | What each directory holds. |
| [CI runner requirements](ci-runner-requirements.md) | What a runner must provide for this project's own pipeline. |

## Gates and the judge

| Page | Holds |
|---|---|
| [Gates](gates/index.md) | The gates, their invariants and the order they run in. |
| [The judge](gates/judge.md) | How a change is checked by the rules of the target branch. |
| [Judge threat model](gates/judge-threat-model.md) | What the judge defends against and its known limits. |
| [Judge stages](gates/judge-stages.md) | The stages of a run, with constants and tests. |
| [Web gates](gates/web-gates.md) | The gates for the web application. |
| [Architecture tests](gates/archtest.md) | The tests that hold import rules, bans and the shape of the tree. |
| [Layers and import rules](layers.md) | Which package may import which. |
| [Rules](rules.md) | Every ban, its home package and its replacement. |
| [Migration check](migration-check.md) | The development tool that refuses a migration that breaks the data conventions. |
| [Gates reference](../gates.md) | The tables of gates, judge statuses and messages. |

## Changing the code

| Page | Holds |
|---|---|
| [Add a walled table](add-a-walled-table.md) | The files a new walled table touches. |
| [Add a migration](add-a-migration.md) | A schema change under the rules. |
| [Add a query](add-a-query.md) | A generated query. |
| [Add a job kind](add-a-job-kind.md) | A new kind of job. |
| [Add an API operation](add-an-api-operation.md) | A new operation of the contract. |
| [Add a web page](add-a-web-page.md) | A new page of the web application, from the core or a module. |
| [Add a rule or a gate](add-a-rule-or-gate.md) | A new ban or check. |
| [The review standard](review-standard.md) | What a change meets before it is merged. |
| [Commit conventions](commits.md) | The form of a commit. |
| [This documentation site](this-site.md) | How a page is added and checked. |

## Contributing

| Page | Holds |
|---|---|
| [How to contribute](../contributing/index.md) | What to read before a pull request. |
| [License and the contributor agreement](../contributing/licensing.md) | The license and the agreement a contribution needs. |
| [Writing documentation pages](../contributing/writing-pages.md) | The rules a page follows. |
| [Security policy](../contributing/security.md) | Where to report a vulnerability. |
