---
title: "Web gates: architecture"
level: architecture
status: exists
question: "What do the web gates refuse, and how does each one prove that it refuses?"
---

# Web gates: architecture

**Question.** What do the web gates refuse, and how does each one prove that it refuses?

**Up:** [Gates](index.md)  
**Down:** [Gates reference](../../gates.md) · [Make targets](../make-targets.md) · [Web application](../../architecture/web/index.md)

## Problem and scope

The Go gates do not read the web application. The web gates apply the same rules to it: one list of gates, exact versions, no tolerated finding, and a verdict that does not depend on who ran it. There is no baseline, no suppression comment and no allow-list: a finding is fixed in the code.

In scope: the nine gates, the program behind each one, the fixtures that prove each one bites, and their inputs. Out of scope: the content security policy itself ([Web security](../../architecture/web/security.md)) and the structure of the application ([Web application](../../architecture/web/index.md)).

## Invariants

| Id | Property | Enforced by | Test |
|---|---|---|---|
| DEV-W1 | The web gates are in the `Makefile`: nine in `GATES`, before `test`, and the browser gate in `BROWSER_GATES`, which the judge does not run. The pipeline runs every one of them in a blocking step, and the step `test` waits for those steps. | gate `arch` | `TestPipelineMatchesTheMakefileInRepository`, `TestPipelineCheckRefusesDrift` |
| DEV-W2 | Each web gate first runs its fixtures: every fixture that must be refused is refused with the expected finding, and every clean fixture passes. Only then does it check the application. A gate whose fixtures do not behave fails. | `gate` in `web/gates/lib.ts` | the fixtures under `web/gates/fixtures` |
| DEV-W3 | No comment in any text file under `web/` switches a check off: no lint suppression, no type-check directive, no coverage directive of any tool, no double assertion through `unknown`. No linter configuration other than `web/biome.json` and no test configuration other than `web/vite.config.ts` exists, and which files are measured for coverage is set by the gate. | `web-lint`, `web-test` | fixtures `lint/lint-comment`, `lint/type-comment`, `lint/coverage-comment`, `lint/js-file`, `lint/nested-config`, `lint/double-assertion`, `test/second-config` |
| DEV-W4 | Every package is at one exact version, from `https://registry.npmjs.org/`, with a `sha512` hash, under a license that `quality/rules.json` lists and that the installed package states itself, and no install script runs. The lock file is judged before anything is installed from it. No locked package has a known advisory. | `web-dependencies`, `web-audit`, `scripts/web/install.sh` | fixtures `dependencies/*`, `audit/*` |
| DEV-W5 | The bundle holds only TypeScript and CSS of `web/src` that is not a test, and the packages the application depends on to run; the output holds only the page, the icon and the hashed script and style sheet; no text of the contract's examples is in it. | `web-build` | fixtures `build/*` |
| DEV-W6 | These are protected paths: `web/package.json`, `web/package-lock.json`, `web/biome.json`, `web/tsconfig.json`, `web/vite.config.ts`, `web/security-headers.json`, `web/index.html`, `web/public/`, `web/gates/` and `scripts/web/`. | gate `arch` | `TestProtectedSetHoldsInRepository` |

## Components

| Component | Path | Responsibility |
|---|---|---|
| The runner | `scripts/web/gate.sh` | Runs `web/gates/NAME.ts` with the Node.js and packages of `bin/tools/web`. The make target `web-NAME` only calls it, so a step can run a gate in an image without `make`. |
| The web tools | `scripts/web/install.sh`, `scripts/web/install-node.sh` | Run by `make tools` (target `web-tools`): the pinned Node.js, its SHA-256 checked; then `web-dependencies` judges the lock file; then the locked packages, by `npm ci --ignore-scripts`, into `bin/tools/web`. They download only what is missing or changed, so the gates run offline once the tools are in place. |
| The gate library | `web/gates/lib.ts` | `gate` (fixtures, then the check), `fixture` (a scratch copy of a fixture), `run`, `tool`, `biome` (with the configuration file named). |
| The client generator | `web/gates/contract.ts` | Renders `web/src/api/contract.gen.ts` from `api/openapi.yaml`. The file is committed: `make generate` writes it (`web/gates/generate.ts`), and the `generated` gate (`web/gates/generated.ts`) fails when it is missing or differs from what the contract generates, so no gate needs another to have written it first. |
| The fixtures | `web/gates/fixtures/GATE/NAME` | Small projects, each file stored with the suffix `.fixture` so that no tool reads it in place. |
| The test server | `web/gates/serve.ts` | Serves the built application with the security headers, and the contract's examples for the operations: a response that names several examples is answered with the one named `default`. A scenario, which the browser gate can change while it runs, makes an operation answer another example its success names (`{ example: "empty" }`), a declared error status (with that response's example) or an error code the operation declares (with the problem document built from the catalog `x-launchway-errors` as the server builds it: type, title, status, code, request id, and the least value of each header the response declares, such as `Retry-After: 1`). It refuses a scenario the contract does not declare for the operation when the scenario is set. It checks each request for what the server refuses before an operation runs, and records every one it refuses: a change that needs a session and does not come from the page's own origin (by `Origin`, and by `Sec-Fetch-Site` when the browser sends it) with `X-Launchway-CSRF: 1` is answered 401 `unauthenticated`, as the server answers it; a path, query, header or cookie parameter, or a body, that breaks the operation's schemas, a query parameter the operation does not declare or one sent twice, and an integer not written in plain digits are answered 400 `invalid_request`. It sets no cookie, so it does not check that the session cookie is sent; no operation declares a required cookie today. |
| The pipeline steps | `.launchway/pipeline.yaml` | Step `web` (image `node`) runs the nine gates of `GATES`; step `web-browser` (image `playwright`) runs the script of `web-e2e`. Neither keeps a cache. |

| Gate | What it refuses | Fixtures that must be refused |
|---|---|---|
| `web-format` | A file that the formatter would change. | `format/bad` |
| `web-lint` | Any finding of the linter at any level; a linter configuration other than `web/biome.json`; in any text file, a suppression comment, a type-check directive, a coverage directive, a double assertion through `unknown`. | `lint/no-alt`, `lint/non-null`, `lint/focused-test`, `lint/lint-comment`, `lint/type-comment`, `lint/coverage-comment`, `lint/js-file`, `lint/nested-config`, `lint/double-assertion` |
| `web-types` | A type error under the strict settings of `web/tsconfig.json`. | `types/wrong-type`, `types/unchecked-index` |
| `web-design` | A color outside `tokens.css`, `!important`, a raw length for spacing, radius or shadow, a grid block that is not 3, 4, 6, 8, 9 or 12 columns, the name of another vendor's product, a British spelling ([Web design rules](../../architecture/web/design.md)). | `design/*` |
| `web-unused` | A file that no entry reaches (only tests, or nothing), and an export that no other file that is not a test imports. | `unused/dead` |
| `web-test` | A failing test, a focused test, a test configuration other than `web/vite.config.ts`, and any file of `web/src` below the coverage floor of `quality/rules.json` (80) in statements, branches, functions or lines, judged file by file. | `test/failing`, `test/focused`, `test/uncovered`, `test/second-config` |
| `web-build` | A bundled module that is not TypeScript or CSS of `web/src`, a test, or a development package; an output file other than the page, the icon and the hashed assets; a contract example's text in the output; a source map; inline script, inline style or an event attribute in `index.html`; a policy source other than `'self'` and `'none'`. It prints the size of every file it ships, as a report and never as a limit. | `build/test-in-bundle`, `build/dev-package`, `build/js-module`, `build/public-file`, `build/example-data`, `build/inline-script`, two policies |
| `web-dependencies` | A version range, `overrides` or similar keys, an install script, a lock file that disagrees with `package.json`, a package from elsewhere than the registry, a package without a `sha512` hash, a license not listed, a license the installed package does not state. It needs no network. | `dependencies/range`, `dependencies/source`, `dependencies/integrity`, `dependencies/license`, `dependencies/license-differs` |
| `web-audit` | Any advisory `npm audit` reports for a locked package, development packages included; an `.npmrc` in `web/`. It runs on a copy of the two package files, with the registry and an empty npm configuration given on the command line. The one web gate that needs the network. | `audit/vulnerable`, `audit/omit-dev` |
| `web-e2e` | In a browser, in four views (wide and narrow, light and dark), on every page the links reach, on an unknown address, on an Organization's members, and on the sign-in, first-run, Organization sign-in, joining and recovery pages with neither session: an accessibility violation that `axe-core` finds against the Web Content Accessibility Guidelines 2.2 at levels A and AA, a console error or warning, a page error, a failed request, a request to another origin, an unexpected error status, a narrow page that scrolls sideways. It also checks the keyboard path (skip link, focus on the heading after a move), the not-ready state of the server and the request id in an error. Then it runs the operator's passkey ceremonies with a virtual authenticator (first run, sign-in and the path back, a path back to another site, adding a passkey, step-up, removing one, the last passkey, ending other sessions, a change refused from this address, signing out, a session that ended, and each refusal of setup and sign-in; the host code is never in the page's markup, address or storage), the operator's Organization ceremonies (creating one with step-up and becoming its Owner, a slug taken, suspending and resuming, the Owners' member ids with step-up, a new invitation refused, deleting once the slug is typed again, a deletion refused), and a person's (joining with an invitation that is never kept in the page, signing in to an Organization and the path back, recovering with a host code, adding a passkey, giving a role with the person's step-up, the last Owner's role, signing out, and the refusals of joining, signing in and recovering) and fails on a flow that does not reach its end, on any of the findings above, and on any request the test server refused. | `e2e/inline-script`, `e2e/console-error`, `e2e/no-alt`, `e2e/other-origin`, a scenario the contract does not declare, an example the contract does not name, a named example of a response that has one, a change without the header against forged requests, a change from another origin, a body and a path parameter the contract does not allow |

**The lint rules.** `web/biome.json` turns on every rule of the accessibility group; the recommended rules of every other group and of the React domain; every rule of the test domain; and these stricter rules: `noBlankTarget`, `noDangerouslySetInnerHtml`, `noDangerouslySetInnerHtmlWithChildren`, `noGlobalEval`, `noScriptUrl`, `useIframeSandbox`, `noExcessiveCognitiveComplexity`, `noUselessStringConcat`, `noUnusedImports`, `noUnusedVariables`, `noUnusedFunctionParameters`, `useImportExtensions`, `noUndeclaredDependencies`, `noNonNullAssertion`, `useBlockStatements`, `noParameterAssign`, `useConst`, `noUselessElse`, `useDefaultSwitchClause`, `noInferrableTypes`, `useConsistentArrayType`, `noInlineStyles`, `useNodejsImportProtocol`, `useExportType`, `useImportType`, `noExplicitAny`, `noEmptyBlockStatements`, `noEvolvingTypes`, and `noConsole` in `web/src`. No rule is set to `off`. A rule outside these is not checked. Two are left out on purpose:

| Rule | Why it is not on |
|---|---|
| `noSecrets` | An entropy guess that flags ordinary names and class lists. Secrets are the `secrets` gate's, over the whole history. |
| `useReactFunctionComponents` (React domain, not recommended) | It refuses class components, and the error boundary must be one. |

```mermaid
%% alt: Each web gate proves its fixtures first, then checks the application; the generator writes the client before the checks.
flowchart LR
  M["make web-GATE"] --> S["scripts/web/gate.sh"]
  S -- "pinned Node, locked packages" --> P["web/gates/GATE.ts"]
  C["api/openapi.yaml"] -- "generator" --> G["src/api/contract.gen.ts"]
  P -- "fixtures first" --> F["refused or passed as they should"]
  F -- "then" --> A["the application"]
  G --> A
  A -- "findings" --> V["exit status"]
```

*Figure: a gate that cannot show it refuses its fixtures fails before it judges the application.*

## Mechanism

1. `make tools` runs `scripts/web/install.sh`. When the Node.js pin, the architecture, the lock file or `package.json` changed, it installs the pinned Node.js into `bin/tools/web/node`, runs `web-dependencies` on the lock file, and only if the lock passes installs its packages into `bin/tools/web/node_modules`. It links `web/node_modules` to them. `scripts/web/gate.sh NAME` runs the same installer, which does nothing when they are in place.
2. The gate program generates the client from the contract, then copies each fixture into a scratch directory with the gate configuration of `web/` and judges it. A fixture that must be refused names the finding it expects.
3. The program judges the application and prints every finding. It exits 1 on any finding.

## Data model

None. The gates keep no state between runs. Their inputs are `web/`, `api/openapi.yaml`, `quality/rules.json` (`licenses`, `coverage_floor`) and the `Makefile` (the list of gate programs that `web-unused` counts as entries).

## Failure modes

| Situation | What happens | Message |
|---|---|---|
| A fixture is not refused, or a clean fixture is refused | The gate fails before it judges the application. | `the gate does not bite` |
| The lock file is refused | Nothing is installed from it. | `nothing is installed from it` |
| No Chromium is found | `web-e2e` fails; it downloads none. | names `WEB_CHROME` |
| The registry cannot be reached | `make tools` fails when the packages are not installed yet; `web-audit` fails. The other web gates run offline. | the output of `npm` |
| The pinned Node cannot be downloaded or its hash differs | The installer fails. | names the release and the hash |

## Limits

| Limit | Value | Source |
|---|---|---|
| Node release | 26.15.0 | `scripts/web/install-node.sh` |
| Coverage floor, per file | 80 percent of statements, branches, functions and lines | `coverage_floor` in `quality/rules.json` |
| Cognitive complexity of a function | 15 | the linter's default |
| Views of the browser gate | 1280 by 800 and 360 by 780, each light and dark | `web/gates/e2e.ts` |

## Trade-offs

**One linter for lint and format.**
Rejected: the common lint stack with a separate formatter.
Why: its packages carry licenses the rules file does not list, and its accessibility plugin did not support its current release. One tool with accessibility rules built in is fewer packages and one configuration.
Cost: rules that tool does not have are not checked; it has no rules that need the types (such as a promise that nothing awaits).

**Fixtures before the check.**
Rejected: trusting that a gate works because it passes.
Why: a gate that passes because it checks nothing looks the same as one that passes because the code is clean.
Cost: every gate runs its fixtures each time, which adds seconds.

**The browser gate outside the judge's list.**
Rejected: a browser in the judge's image now.
Why: the judge runs `GATES` in the Go image, which has no browser; a gate there that cannot pass would fail every change.
Cost: the judge's verdict does not cover `web-e2e`; the pipeline's blocking step does, and the architecture checks require that step.

**A test server, not the real server, for the browser gate.**
Rejected: starting the composed server.
Why: the browser gate runs where there is no database, and the server refuses to start without one; the test server keeps to the server's rules for the files and its headers.
Cost: the browser gate sees the contract's examples, not a real server's answers. It cannot drift from the contract: every answer is an example, the contract document, or a problem built from the catalog for a code the operation declares, and the passkeys the ceremonies use are read from the examples too.

**The contract's relying party, resolved to the test server.**
Rejected: changing the examples to the loopback address, or a relying party only the gate knows.
Why: a passkey is bound to the relying party in the options, and the examples name a DNS host. For the ceremonies only, the gate starts a full Chromium (its headless shell has no virtual authenticator) that resolves that host to `127.0.0.1` and treats that one origin, over HTTP, as secure. The rest of the gate uses the browser without these flags.
Cost: the ceremonies need the full Chromium of the installed `playwright-core`, or the `WEB_CHROME` one.

## Verification

Each gate's fixtures are its own test: the gate fails when one of them does not behave. The pipeline runs the nine web gates of `GATES` in the step `web`, and `sh scripts/web/gate.sh e2e` (the gate `web-e2e`) in the step `web-browser`, whose image has no `make`. The step `test` waits for both. Locally, `make check` runs `GATES` and `make check-browser` runs `BROWSER_GATES`.

## Known limits

- The judge does not run `web-e2e`. See [The judge](judge.md#known-limits).
- `make tools` needs the registry and `nodejs.org` the first time; `web-audit` needs the registry on every run.
- The build gate finds the contract's examples in the bundle, not every invented value: a short or hand-written one passes it. Review is what keeps such data out.
- A generic helper that casts from `unknown` is not refused by the scan; the type check and review are what catch it.
- The browser gate checks against the contract's examples, not a running server: a finish answers 204 whatever the authenticator sent, so the gate proves the page's side of a ceremony, not the server's checks of it (those are the `test` gate's).
