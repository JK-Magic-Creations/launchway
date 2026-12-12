---
title: "Web application"
level: architecture
status: in-development
branch: web-gates
question: "How is the web application structured, and how does a screen get data?"
---

# Web application

**Question.** How is the web application structured, and how does a screen get data?

**Up:** [Web application](../../concepts/web-app.md)  
**Down:** [Web structure](../../internals/web/structure.md) · [Repository layout](../../development/repository-layout.md)

## Problem and scope

The web application is the one place a person sees and changes what Launchway does: repositories, pipelines, runs, deployments, approvals and settings. It is a single-page application served as static files. This page describes how its source is divided, how a route becomes a screen, and how a screen gets its data. [Web security](security.md) describes what code in the page can do.

**In scope.** `web/src`, `web/index.html`, `web/terminal-frame.html`, `web/contract/widgets.json`.

**Out of scope.** A server for the application's data. Every request the application makes goes to a preview server inside the page; see [Known limits](#known-limits).

**Stack.** React 19.3.1, TypeScript 5.9.3, Vite 7.3.8, Vitest 5.1.1. The terminal uses `@xterm/xterm` 6.0.0 with its fit addon. The versions are from `web/package.json`.

## Invariants

| Id | Property | Enforced by | Test |
|---|---|---|---|
| WEB-1 | A file outside `src/pages/NAME/` imports inside it only through `index`, `shared` or `common`; a top-level page file imports no other top-level page. Existing exceptions are listed by pair in `architecture-known.json` and may not grow | `scripts/web/architecture.mjs` | gate `web-architecture` |
| WEB-2 | `src/kit`, `components`, `dash`, `api`, `styles`, `a11y`, `graph` and `explorer` import no page | `scripts/web/architecture.mjs` | gate `web-architecture` |
| WEB-3 | Only files named `*Api.ts`, `api.ts`, and the folders `src/api` and `src/devserver` call `fetch`, `XMLHttpRequest`, `WebSocket`, `EventSource` or `sendBeacon`; the two raw primitives of `src/api/rawApi.ts` are imported by API modules only, and an exported function of an API module has no parameter named `url`, `uri`, `address` or `endpoint` | `scripts/web/architecture.mjs` | gate `web-architecture` |
| WEB-4 | `src/devserver` is imported by `src/main.tsx`, tests and `src/test` only, and `main.tsx` names it once, behind `if (previewOn())` | `scripts/web/architecture.mjs` | gate `web-architecture` |
| WEB-5 | No computed `import()` or `require` | `scripts/web/architecture.mjs` | gate `web-architecture` |
| WEB-6 | Every page is placed in a section, and an address that names no page finds none | `locate` in `src/nav/model.ts` | `src/nav/model.test.ts`: "places every existing page in a section", "knows no page for a made-up address" |
| WEB-7 | A card never shows data read for another context: a read that finishes after the context changed is discarded | `useWidget` in `src/dash/Shell.tsx` | `src/dash/Shell.test.tsx`: "reads again when its context changes, and does not show the answer for the old one" |
| WEB-8 | A card whose read fails says so and offers to read again, and keeps what it showed before when a later read fails | `src/dash/Shell.tsx` | `Shell.test.tsx`: "says it could not be loaded, with the reason, and Try again reads again", "keeps what it had, and says so, when a later read fails" |
| WEB-9 | Each card definition is a file of `src/dash/widgets` and its id is the file's name; `web/contract/widgets.json` is what the definitions say | `src/dash/registry.ts`, `src/dash/catalog.ts` | `src/dash/registry.test.ts`: "holds every file of widgets/, by an id that is the name of its file"; `src/dash/catalog.test.ts`: "is what the definitions in src/dash/widgets say" |
| WEB-10 | A page that is not built opens a page that says so, and a card that is not built reads nothing | `isReal` in `src/shell/unbuilt.ts`, `useWidget` | `src/nav/model.test.ts`: "marks the pages that are not built yet"; `src/dash/comingLater.test.tsx`: "says it is coming later, with no number, and reads nothing" |
| WEB-11 | Every route of `web/e2e/routes.mjs`, except the Learn routes when the documentation is not built, in dark and light, with normal and hostile data, answers with no console message, failed request, other-origin request, unanswered preview call or policy violation | `scripts/web/e2e.mjs` | gates `web-e2e-1`, `web-e2e-2`, `web-e2e-3` |
| WEB-12 | Every route has no violation of the Web Content Accessibility Guidelines 2.0, 2.1 or 2.2 at level A or AA that axe reports, can be reached and left by keyboard, and every dialog traps focus and gives it back | `scripts/web/a11y.mjs` | gates `web-accessibility-1`, `web-accessibility-2` |

## Components

| Part | Path | Responsibility |
|---|---|---|
| Entry | `src/main.tsx`, `src/App.tsx` | Installs the preview server, applies the theme, loads the vocabulary, renders |
| Router | `src/router.ts`, `src/nav/model.ts`, `src/nav/pages.tsx` | History-based routing; the page table; lazy loading |
| Shell | `src/shell`, `src/nav` | Sidebar, tabs, trail, page frame, pages that are not built |
| Pages | `src/pages` | One folder per area; the screens |
| Cards | `src/dash` | The home screen's configurable cards: contract, registry, shell, widgets |
| Kit | `src/kit`, `src/components`, `src/styles` | Controls, layout, styles, the safe-HTML component |
| API | `src/api.ts`, `src/api/`, `src/*Api.ts` | Typed functions over `fetch` and `EventSource` |
| Preview server | `src/devserver` | In-page answers to every request the application makes |
| Terminal | `src/terminal`, `terminal-frame.html` | The terminal frame and its protocol |
| Accessibility | `src/a11y` | Focus, dialogs, announcements |

```mermaid
%% alt: Pages import the kit and the API but not each other; the kit and the API import no page; only main imports the preview server.
flowchart LR
  M["src/main.tsx"] -- "once, behind previewOn" --> D["src/devserver"]
  M -- "renders" --> A["src/App.tsx"]
  A -- "locate, lazy import" --> N["src/nav"]
  N -- "index only" --> P["src/pages/NAME"]
  P -- "imports" --> K["src/kit, src/components"]
  P -- "calls" --> API["src/api"]
  K -. "never imports" .-> P
  API -- "fetch" --> D
```

*Figure: imports run downward; a check refuses an edge from the kit or the API back to a page, and any import of the preview server except `main.tsx`.*

## Mechanism

### From address to screen

`usePath` follows the History API. `locate(path)` finds the first entry of the table `PAGES` whose pattern matches, and returns the entry and the parameters. A path under `/work` is matched as one page whose name is the rest of the address. An address in `MOVED` is replaced by its new address with its query kept. A path with no entry shows the not-found page.

`PageFor` in `src/nav/pages.tsx` then decides:

1. If `isReal(pattern, params)` is false, it renders `ComingPage`, which says what the area will show and links to what exists. `modulesBuilt()` turns every page real, and is false until a connected server says its modules exist.
2. Otherwise it renders the page of the pattern. Each page is a lazy import (`lz`), so its code is a chunk loaded when the route is first visited.

A section is one of eleven (`SectionId`): home, projects, work, pipelines, images, deployments, traffic, changes, activity, library, settings. The sidebar, the tabs and the trail come from the section and the page entry.

### How a screen gets data

```mermaid
%% alt: A page calls a typed API function, which calls fetch; the preview server answers inside the page, and a real server would answer over the network.
sequenceDiagram
  participant P as page
  participant A as src/*Api.ts
  participant F as window.fetch
  participant D as devserver router
  P->>A: typed function (no address)
  A->>F: call(method, path, body)
  F->>D: same-origin /api or /auth path: dispatch
  D-->>F: JSON, or an error with a code
  F-->>A: Response
  A-->>P: typed value, or ApiError
```

*Figure: a page never names an address; the API module does, and the preview server answers in the same shape a server would.*

`call` in `src/api.ts` sends the request with `credentials: "same-origin"` and the header `X-Launchway-CSRF: 1` for every method but `GET`, and `X-Launchway-Background: 1` for a read the page repeats on its own. A `401` dispatches the window event `launchway:signed-out`. An error body is `{error, code, problems, fields}`, and `ApiError` carries them. `openStream` and `getRaw` in `src/api/rawApi.ts` are the only raw primitives, and only API modules call them.

### Cards

A card is a definition made with `defineWidget`: an id, title, the question it answers, sizes, the levels it appears at, controls, how it shows rows (list, number or body), and a `load` function. The registry holds every file of `src/dash/widgets` by its file name. `web/contract/widgets.json` is the list of definitions in a form a server can read; `npm run widgets:catalog` regenerates it, and `catalog.test.ts` fails when it is out of date.

The shell `useWidget` gives a card its state.

```mermaid
%% alt: A card is coming later, loading, ready, empty, failed or stale; a change of context returns it to loading and discards the old answer.
stateDiagram-v2
  [*] --> coming_later: widget not built
  [*] --> loading: context set
  loading --> ready: rows read
  loading --> empty: no rows
  loading --> failed: read fails
  ready --> stale: later read fails
  stale --> ready: read succeeds
  failed --> loading: Try again
  ready --> loading: context changes
  empty --> loading: context changes
  stale --> loading: context changes
```

*Figure: each state shows different text; the card reads again when its context changes and never shows data read for the old context.*

A card shows 3 rows when small, 5 when medium and 8 when large, with "Show N more" up to 20. Reads are shared: `once(key, ask, maxAge)` returns a call made within `maxAge` for the same key (3000 ms; 500 ms for a repeated read), so several cards that need the same data make one request. An action that changes data calls `forget()`, and every card that depends on it reads again. A card with `live` topics reads again on those notices and polls every `every` ms (30 s by default) while the live channel is down.

## Data model

The application stores almost nothing. The browser holds the theme and the preview role in local storage and the route in the address. All other state is the answer of a call or the in-page store of the preview server (`src/devserver/store.ts`), which starts again when the page loads or the preview role changes.

## Failure modes

| Situation | What a person sees | Test |
|---|---|---|
| A card's read fails | "This could not be loaded." with the reason and a Try again button | `Shell.test.tsx`: "says it could not be loaded, with the reason, and Try again reads again" |
| A card's later read fails | The earlier rows stay, marked as not up to date | `Shell.test.tsx`: "keeps what it had, and says so, when a later read fails" |
| A card's data is for another context | Nothing from the old context | `Shell.test.tsx`: "reads again when its context changes, and does not show the answer for the old one" |
| The session ends (`401`) | The window event `launchway:signed-out`, which `src/App.tsx` handles | none |
| An area is not built | A page that says what will be there | `nav/model.test.ts`: "marks the pages that are not built yet" |
| The preview has no answer for a call | `404` with the code `not_in_preview`; the browser gate fails | `scripts/web/e2e.mjs` |
| A page throws while loading in a gate | The gate fails on the page error | `scripts/web/e2e.mjs` |

## Limits

| Limit | Value | Source |
|---|---|---|
| Layout widths checked | 360, 768, 1280, 1920 pixels | `web/e2e/layout.mjs` |
| Card rows | 3, 5, 8; at most 20 | `src/dash/Shell.tsx` |

## Trade-offs

**Lazy pages, one chunk per route.**
- *Rejected:* one bundle.
- *Why:* the initial JavaScript is the cost every visit pays; a page's code loads when it is first opened.
- *Cost accepted:* a first visit to a route loads one more file, so the request budget counts requests per route.

**A preview server in the page.**
- *Rejected:* a mock server process for the gates.
- *Why:* the gates, the tests and a person opening the built files all see the same data with nothing to start.
- *Cost accepted:* the preview must answer every call the application makes, and the gates fail when it does not.

## Verification

WEB-1 to WEB-12 are held by the checks listed on [Web gates](../../development/gates/web-gates.md).

## Known limits

- **The application does not call the API framework.** Its API modules address paths that begin with `/api/v1` and `/auth`, expect error bodies of the form `{error, code, problems, fields}`, and are answered by the preview server. The [API framework](../api/index.md) serves paths that begin with `/v1` and answers with problem documents. No code adapts one to the other.
- **Several areas are marked "coming later".** Their pages say so and read nothing; `modulesBuilt()` is false by default.
- **The preview data is the only data.** `previewOn()` returns true unless a server is connected, and `main.tsx` installs the preview server on that condition.
