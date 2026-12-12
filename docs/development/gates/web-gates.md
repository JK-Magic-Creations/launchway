---
title: "Web gates: architecture"
level: architecture
status: in-development
branch: web-gates
question: "What do the web gates refuse, and what is a ratchet?"
---

# Web gates: architecture

**Question.** What do the web gates refuse, and what is a ratchet?

**Up:** [Gates](index.md)  
**Down:** [Gates reference](../../gates.md) · [Make targets](../make-targets.md)

This page describes the gates on the branch `web-gates`. They are not on `main`. The gates of `main` are in [Gates](index.md).

## Problem and scope

The Go gates do not read the web application. The web gates apply the same rules to it: one list, exact versions, no ignored findings, and a verdict that does not depend on who ran it.

The one difference is existing debt. A web application with findings needs a way to record what is wrong now without allowing more. A **ratchet** is a number or a list in `quality/web/ratchets/` that the gates may lower and never raise. A security finding is never a ratchet: unsafe HTML, network origins, advisories, secrets, `eval` and violations of the content security policy are zero and enforced without a list.

In scope: the gates, their ratchets and their inputs. Out of scope: the content security policy directives and the page architecture of the web application.

## Invariants

| Id | Property | Enforced by | Test |
|---|---|---|---|
| DEV-W1 | The folder `quality/web/ratchets` holds exactly four files, each named by exact path in the architecture test; a fifth file, or a missing one, fails. | gate `arch` | `TestWebRatchetsAreExactlyTheFolder`, `TestNoToleratedListsInRepository` (`tools/archtest/nolists_test.go`) |
| DEV-W2 | A ceiling that is measured above its recorded value fails; a ceiling that is more than its slack below the measured value fails as stale. A ceiling's slack is 0 unless the caller passes one. | `Report.ceiling` in `scripts/web/lib.mjs` | not tested by a named test |
| DEV-W3 | Against the merge base with `main`, no number rises, no floor falls and no list gains an entry. | `web-ratchets` (`scripts/web/shrink-only-compare.mjs`) | `scripts/web/shrink-only-compare.test.mjs` |
| DEV-W4 | The web gates run from the same `Makefile` list as the Go gates and the pipeline runs every one of them. | gate `arch` | `TestPipelineMatchesTheMakefileInRepository` |
| DEV-W5 | Under the judge a web gate is shown as `skipped under the judge`; it never passes silently, and where `LAUNCHWAY_JUDGE` is set but the sandbox is absent, the gate fails. | `scripts/web/run.sh` | `TestWebGateRefusesToSkipOutsideTheJudge`, `TestWebGateSkipsInTheJudgesSandboxAndSaysSo`, `TestCheckTableNamesAGateSkippedUnderTheJudge` (`tools/gates/webrun_test.go`) |
| DEV-W6 | The installed packages are the ones the lock file names: exact versions, integrity hashes, the public registry address, reviewed install scripts, a clean install that does not change the lock file. | `web-install` (`scripts/web/install.mjs`) | not tested by a named test |
| DEV-W7 | Debt only falls: lint suppressions, page-to-page imports, double assertions, raw controls, bundle sizes and coverage floors may not move the wrong way compared with `main`. | `scripts/web/shrink-only-compare.mjs` | gate `web-ratchets`; `scripts/web/shrink-only-compare.test.mjs` |

## Components

| Component | Path | Responsibility |
|---|---|---|
| The programs | `scripts/web/*.mjs` | One program per gate, run by `scripts/web/run.sh`. |
| The report class | `scripts/web/lib.mjs` | `Report`, `ceiling`, `floor`, `nonZero`; the exit status. |
| The ratchets | `quality/web/ratchets/{baselines,architecture-known,eslint-suppressions,identities}.json` | Counts, floors, known imports, suppressions and inline-disable identities. |
| The policy files | `quality/web/` | Node version, performance budget, shard counts, advisory snapshot, install-script reviews, license reviews, unsafe HTML sinks, network origins, content security policy. |
| Browser tools | `playwright-core` 1.65.1, `axe-core` 4.14.1 | The browser gates drive the pages with `playwright-core` and report accessibility violations with `axe-core` (versions from `web/package.json`). |
| The pipeline steps | `.launchway/pipeline.yaml` | One step per gate group; the browser steps use the Playwright image. |

| Gate (Make target) | What it refuses |
|---|---|
| `web-install` | An install that differs from the lock file; see DEV-W6. |
| `web-format` | Trailing space, carriage return, missing or extra final newline, byte-order mark, tab indentation, conflict marker; each count is a ceiling. |
| `web-lint` | Lint findings; each ESLint suppression is a ratcheted identity, and an unused one is an error. |
| `web-typecheck` | Type errors; each double assertion and each type directive is a ratcheted identity. |
| `web-build` | A build with a warning; a source map; a network origin not named in `network-allow.json`; an inline script or style in `index.html`; a content security policy that allows inline code or `eval`. |
| `web-security` | An advisory that applies, a forbidden license, an unsafe HTML sink outside `unsafe-html.json`, a frame other than the terminal frame and the report frame, a Trusted Types policy name that differs from `csp.json`. |
| `web-secrets` | A secret in the history, by `scripts/web/secrets.sh`. |
| `web-architecture` | A page that imports another page's internals, a layer that imports `src/pages`, a network call outside an `api` module, a dynamic import. |
| `web-ratchets` | A ratchet that loosened against the merge base. |
| `web-test` | A test file that did not run, a skipped or retried test, coverage below the floor of a directory. |
| `web-e2e-1`, `web-e2e-2`, `web-e2e-3` | A failing browser test; the tests are split into three shards. |
| `web-accessibility-1`, `web-accessibility-2` | An accessibility violation in a page or dialog; two shards. |
| `web-performance` | A page that exceeds the request or size budget in `perf-budget.json`. |

```mermaid
%% alt: Web gates read the lock file and the ratchets; the ratchet comparison reads the merge base with main.
flowchart LR
  L["web/package-lock.json"] -- "exact versions, hashes" --> I["web-install"]
  Q["quality/web policy files"] -- "budgets, origins, sinks" --> G["web gates"]
  I -- "installed packages" --> G
  K["quality/web/ratchets"] -- "ceilings, floors, lists" --> G
  K -- "working tree" --> C["web-ratchets"]
  M["merge base with main"] -- "same files" --> C
  C -- "refuses a raised ceiling or a longer list" --> R["verdict"]
  G -- "exit status" --> R
```

*Figure: the ratchet files are read twice, by the gate that measures and by the comparison with the merge base.*

## Mechanism

```mermaid
%% alt: A ceiling ratchet moves between at baseline, below within slack, above, and below by more than slack.
stateDiagram-v2
  [*] --> AtBaseline: web-gate init writes the measured value
  AtBaseline --> Above: measured value rises
  Above --> Failed: ceiling check
  Failed --> AtBaseline: the cause is fixed
  AtBaseline --> BelowInSlack: measured value falls by no more than the slack
  BelowInSlack --> AtBaseline: the next run passes
  AtBaseline --> Stale: measured value falls by more than the slack
  Stale --> Failed: ceiling check
  Failed --> AtBaseline: WEB_UPDATE=1 lowers the record
```

*Figure: a record that is too high fails as stale, so a gain is written down and cannot be spent later.*

1. `scripts/web/run.sh` skips a gate in two cases: the repository has no `web/` directory and no `quality/web/ratchets/baselines.json`, or the gate runs inside the judge's run in the sandbox, where it reports `skipped under the judge`. It also refuses to run when the Node major version differs from `quality/web/node-version`.
2. The program measures. `Report.ceiling` compares the measure with the record: above fails; below by more than the slack fails as stale. `Report.floor` is the same for a value that may only rise.
3. `WEB_UPDATE=1` lowers a ceiling (or raises a floor) to the measured value. The `init` action creates a missing record and never raises one.
4. `web-ratchets` compares the files with the merge base of `HEAD` and `main` (override `WEB_BASE_REF`). Numbers are ceilings except under `coverage.`, `test.files`, `e2e.routes` and `a11y.dialogs_tested`, which are floors. A list may not gain an entry (counted per entry); a comment is not compared.
5. An identity names an inline suppression as `file`, symbol, tag and the first 8 characters of the SHA-1 of the line (with the next code line for a `disable-next-line`). A moved suppression keeps its identity; a new one has none and fails.

## Data model

| File | Content |
|---|---|
| `baselines.json` | Counts and floors of the format, lint, type, coverage, bundle and performance gates. |
| `architecture-known.json` | The page-to-page imports that exist; the list may only shrink. |
| `eslint-suppressions.json` | Bulk suppressions by file and rule. |
| `identities.json` | Identities of inline lint disables, double assertions, type directives and raw form controls. |

## Failure modes

| Situation | What happens | Message | Test |
|---|---|---|---|
| A web gate runs inside the judge | It reports `skipped under the judge`. | `skipped under the judge` | `TestWebGateSkipsInTheJudgesSandboxAndSaysSo` |
| `LAUNCHWAY_JUDGE` is set with no sandbox | The gate fails. | `refusing to skip` | `TestWebGateRefusesToSkipOutsideTheJudge` |
| The advisory snapshot is older than 30 days, or its fingerprint differs from the lock files | `web-security` fails. | the finding names the age or the file | `scripts/web/advisories.test.mjs` |
| The package registry mirror is not set in a pipeline run | `web-install` fails. | names `npm_registry` | not tested |
| The installed Node differs from the pinned major | The gate fails. | names both versions | not tested |

## Limits

| Limit | Value | Source |
|---|---|---|
| Age of the advisory snapshot | 30 days against the latest of the commit date, the tip of `main` and the run start | `MAX_AGE_DAYS` in `scripts/web/advisories.mjs` |
| Requests of a page at load | home 21, repository 51, pull request 30 | `quality/web/perf-budget.json` |
| Size of a lazy chunk, gzipped | 100000 bytes | `lazy_chunk_gz_max` in `quality/web/perf-budget.json` |
| Margin on the bundle size | 2 percent | `bundle_margin_pct` in `quality/web/perf-budget.json` |
| Shards | 3 for browser tests, 2 for accessibility | `quality/web/shards.json` |
| Slack of a floor | 5 points, with a margin of 1 | defaults of `Report.floor` in `scripts/web/lib.mjs` |
| Slack of a ceiling | 0 | default of `Report.ceiling` in `scripts/web/lib.mjs` |
| Initial JavaScript, raw and gzip | 477,134 and 147,938 bytes | `quality/web/ratchets/baselines.json`, `bundle` |
| Total JavaScript, raw and gzip | 2,698,727 and 858,491 bytes | `baselines.json` |
| Initial CSS, raw and gzip | 140,693 and 27,156 bytes | `baselines.json` |
| Slack above a baseline | 2 percent for JavaScript, 3 percent for CSS and known chunks | `perf-budget.json` `bundle_margin_pct` (JavaScript); `scripts/web/perf.mjs` (CSS and known chunks) |
| A lazy chunk without a baseline | 100,000 bytes gzip | `perf-budget.json` |
| Routes the browser gates walk | At least 51 (`e2e.routes`) | `baselines.json` |
| Dialogs the keyboard check opens | At least 16 (`a11y.dialogs_tested`) | `baselines.json` |
| Step timeouts | `web-install` 15m, `web-tests` 30m, each browser shard 20m | `.launchway/pipeline.yaml` on the branch |

## Trade-offs

**Ratchets instead of a clean start.**
Rejected: a baseline that the gates ignore.
Why: a gate that ignores a list can be satisfied by adding to the list. A ratchet is compared with `main`, so adding to it fails.
Cost: four files of recorded debt, which only an [owner](../../glossary.md#owner)-approved exemption in the architecture test names.

**Debt as identities, not counts.**
Rejected: a total that may not rise.
Why: with a total, a person fixes one suppression and adds another; an identity (file, enclosing symbol, kind, line hash) makes the new one a failure.
Cost: an edited line that holds a listed escape hatch counts as new.

**Stale records fail.**
Rejected: letting a record that is higher than the measure pass.
Why: the difference is room for a later regression.
Cost: a gain from a fix needs one commit that lowers the record.

**Skipped under the judge.**
Rejected: installing Node and a browser into the judge image.
Why: the judge image holds the Go gates only; the pipeline runs every web gate in its own step.
Cost: the judge's verdict does not cover the web application. The table says so on every run.

## Verification

The checks that hold the invariants WEB-1 to WEB-12 of the [web application](../../architecture/web/index.md#invariants) are these.

| Gate | Checks |
|---|---|
| `web-format`, `web-lint`, `web-typecheck` | Format, lint (with a ratchet on suppressions), types |
| `web-build` | The build has no warnings and meets [Web security](../../architecture/web/security.md) |
| `web-architecture` | WEB-1 to WEB-5 |
| `web-ratchets` | DEV-W7 |
| `web-test` | Vitest; per-folder coverage floors |
| `web-e2e-1`, `web-e2e-2`, `web-e2e-3` | WEB-11 |
| `web-accessibility-1`, `web-accessibility-2` | WEB-12 |
| `web-performance` | Bundle ceilings, request budget, lab scenes |

The shards of the browser gates come from `quality/web/shards.json` (3 for end-to-end, 2 for accessibility). `web-architecture` checks that each shard is a make target with `WEB_SHARD=K/N`, is in the gate list, and has its own pipeline step.

The tests of DEV-W5 are Go tests in `tools/gates`. The Node tests under `scripts/web` (`advisories`, `harness`, `identity`, `protected`, `shrink-only-compare`) check the advisory ranges, the test harness, the identity hash, the protected files and the ratchet comparison. The result of each gate on the real application is the result of its step.

## Known limits

- The content security policy file `quality/web/csp.json` is read by the web gates. No server of the repository sends it as a header.
- The judge does not run the web gates. See [The judge](judge.md#known-limits).
- Time to first paint, style recalculations and script time are printed but not asserted.
- A ratchet records debt; it does not reduce it. The records fall only when a change lowers them.
