# Quality gates and the judge

<Status s="built" />

Every change to Launchway must pass a fixed set of automated checks, called **gates**, before it can be merged. A **judge** runs those gates using the rules of the main branch, never the rules the change itself carries. A change cannot lower the bar it is measured against.

## Why it exists

A platform that builds and delivers other people's software has to hold its own code to the standard it will later enforce on others. Review alone does not scale to that: reviewers miss things, and a rule that can be edited in the same change that breaks it protects nothing. The gates make the standard mechanical, and the judge makes it tamper-resistant.

## What it guarantees

- **One definition.** Each gate is one `make` target. A developer's machine and the pipeline run the same targets in the same order. A test fails if the pipeline and the Makefile disagree.
- **No tolerated findings.** There is no baseline, no allow-list, no suppression comment and no switch that turns a gate off. A wrong rule is fixed for everyone, in `quality/rules.json` or in the tool.
- **Rules are enforced on code structure, not on text.** The architecture gate uses the Go type checker, so a banned call is refused whether it is written directly, through an alias, or as a function value.
- **The standard cannot be edited by the change it judges.** The judge assembles a scratch tree in which the gate files (the Makefile, scripts, tools, rules, lint configuration, pipeline) are exactly as `main` has them. A change to any of them is allowed but is never judged by its own version: it needs the maintainer's approval.
- **Tests that cannot fail are refused.** Skipped tests, tests with no reachable assertion, and loops over empty tables are all rejected by the gates.

## Overview

```mermaid
%% alt: A change enters the judge. The judge builds a scratch tree with the protected files from main and everything else from the change, runs the gates of main in isolation, and returns one of four results: pass, fail, pass with approval required, or fail with approval required.
flowchart LR
  C["Change"] --> J["Judge"]
  M["main:<br/>protected files"] --> J
  J --> S["Scratch tree"]
  S --> G["Gates of main<br/>run in isolation"]
  G --> V{"Verdict"}
  V -->|"0"| P["Pass"]
  V -->|"1"| F["Fail"]
  V -->|"3"| A["Pass,<br/>maintainer approves"]
  V -->|"4"| D["Fail,<br/>maintainer decides"]
```

*Figure: The judge combines the protected files of `main` with the rest of the change, runs the gates in isolation, and reports one of four exit statuses.*

## What the gates check

| Area | Gates |
|---|---|
| Code hygiene | formatting, `go vet`, module tidiness, generated code is current |
| Architecture | import layers, banned calls, shape of the repository, migrations and queries, pipeline matches Makefile |
| Static analysis | a strict `golangci-lint` configuration, `shellcheck` over every script |
| Documentation | relative links and anchors, spelling |
| Supply chain | reachable known vulnerabilities, dependency licenses, secrets anywhere in Git history |
| Tests | every test under the race detector, a statement-coverage floor of 80% for every package |

## Maturity

The gates, the judge and the self-tests that prove each gate refuses a violation are on the main branch. The pipeline definition that runs them is `.launchway/pipeline.yaml`. Details of what is verified today are in [the architecture page](../architecture/quality-gates.md).

## Go deeper

- [Architecture: components, flow and design decisions](../architecture/quality-gates.md)
- [Internals: each gate, the judge's verdict flow, exit statuses and error messages](../internals/quality-gates.md)
- [The gate list as a reference table](../gates.md)
- Related areas: [data layer](data-layer.md), [multi-tenancy](tenancy.md), [expression language](expressions.md)
