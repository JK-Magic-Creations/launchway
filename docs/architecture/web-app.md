# Web application architecture

<Status s="building" />

This page describes how the web application is put together: its layers, how a screen gets data, how the dashboard stores and draws cards, what is enforced and where, and what happens when data is missing or a call fails. For the summary see [the concept page](../concepts/web-app.md); for file-level detail see [internals](../internals/web-app.md). Everything here is read from the code on the `web-shell` branch, which is in development and not on the main branch.

## Layers

```mermaid
%% alt: Five layers from top to bottom: shell, pages, widgets and components, API modules with the call function, and the preview data layer that intercepts fetch.
flowchart TB
  SH["Shell<br/>frame, navigation, route table,<br/>preview marker, theme"]
  PG["Pages<br/>Home, Projects, repository,<br/>pull requests"]
  WC["Widgets and components<br/>dash/ shell + widget files,<br/>kit/ and components/"]
  AP["API modules<br/>api.ts call(), *Api.ts,<br/>api/dashboard.ts, dash/api.ts"]
  PV["Preview data layer<br/>devserver/ router, routes,<br/>forge/ in-memory Git host"]
  SH --> PG --> WC --> AP --> PV
```

*Figure: Each layer calls only the one below it. The preview layer sits behind `window.fetch`, so layers above it do not know whether it is present.*

| Layer | Responsibility | Where |
|---|---|---|
| Shell | App frame, sign-in states, navigation, the route table, theme, the preview marker and the role switch | `src/App.tsx`, `src/shell/`, `src/nav/` |
| Pages | One component per screen, loaded lazily on first visit | `src/pages/`, `src/pages/repo/`, `src/pages/home/` |
| Widgets and components | The dashboard card shell and card definitions, plus shared interface components | `src/dash/`, `src/kit/`, `src/components/` |
| API modules | Typed functions that build a request and return typed data; one `call` function does the transport | `src/api.ts`, `src/*Api.ts`, `src/api/` |
| Preview data layer | A router and an in-memory Git host that answer `/api/v1/*` calls inside the page | `src/devserver/` |

## A screen loads data

The Home dashboard is the clearest example. A card declares a `load` function; the card shell calls it; the load function reads through `read()` in `src/dash/api.ts`, which shares identical requests made within three seconds and calls `call()`; `call()` uses `fetch`; the preview installation of `window.fetch` dispatches to a route handler.

```mermaid
%% alt: Sequence: a card shell calls the widget load function, which calls read, then call, then fetch. The preview fetch dispatches to a route handler that reads the in-memory Git host and returns JSON, and the shell draws rows.
sequenceDiagram
  participant Sh as Card shell (Shell.tsx)
  participant W as Widget load()
  participant R as read() with once()
  participant C as call() in api.ts
  participant F as Preview fetch
  participant H as Route handler
  participant G as Forge (in memory)
  Sh->>W: load(ctx, background)
  W->>R: read(path, ctx)
  R->>C: GET path?view=...&unit=...
  C->>F: fetch(path)
  F->>H: dispatch(method, url)
  H->>G: query repositories and pull requests
  G-->>H: records
  H-->>F: Response (JSON)
  F-->>C: Response
  C-->>W: typed data
  W-->>Sh: data
  Sh->>Sh: show.rows(data) and draw
```

*Figure: The path of one card read. Requests that fail `call()` raise `ApiError`, which the card shell turns into the "This could not be loaded" state.*

Details verified in code:

- `call()` sends `credentials: "same-origin"`, adds the header `X-Launchway-CSRF: 1` to every non-GET request, and adds `X-Launchway-Background: 1` when the caller marks the read as background (polling and live refresh). A `401` response dispatches the `launchway:signed-out` event; any non-2xx response throws `ApiError` carrying status, message, problems, fields and code.
- `toQuery()` in `src/dash/context.ts` turns a card's context into query parameters: `view` (viewing), `unit` (Project), `project` (repository, the machine key), `application`, `environment`, `pipeline`, `branch` and `days` (period). The page does not filter; it passes the context and displays what comes back.
- `once()` in `src/dash/once.ts` shares a request within three seconds (500 ms for background reads), so several cards that need the same data cause one call.

## The dashboard model

A card is a **widget**. A widget is one file in `src/dash/widgets/` that default-exports `defineWidget({...})`. The registry (`src/dash/registry.ts`) collects every file with `import.meta.glob("./widgets/*.tsx", { eager: true })`, so adding a file adds a widget. The shell (`src/dash/Shell.tsx`) draws everything common: header with count and "View all", loading skeleton, error with "Try again", empty text, rows with at most one visible button and a "more" menu, a row cap with "Show N more", confirmation dialogs and live reload.

A widget definition declares: `id`, `title`, `question`, `sizes` (the first is the default), `levels`, optional `controls` (viewing, period, filters, a number view), `multiple`, `settings`, `who`, `hideWhenEmpty`, `live`, `every`, `comingLater`, `load`, `show` (a list, a number, or a body component), and `empty`.

**Layout state.** A layout is an ordered list of items `{ id, size, settings? }`, plus for Home a `viewing` (`mine`, `team`, `all`) and a `period` (7, 30 or 90 days). Three places hold layout state:

1. The role default, from the server (`built_in` in the role response). In the preview, `src/devserver/layouts.ts` defines defaults for four roles: developer, team-lead, approver and administrator.
2. The person's own saved layout, read and written through `GET`, `PUT` and `DELETE /api/v1/me/dashboard` with `role`, and for a Project or repository page also `level` and `id` query parameters. The response carries `layout`, `default` and `customized`.
3. The unsaved edit in the page. Edits go through `queueSave()` in `src/pages/home/saver.ts`, which waits 350 ms, replaces a pending save for the same target, and writes immediately when the person finishes, switches target, leaves the page or closes the tab.

The pure edit functions (`moveTo`, `moveBy`, `resize`, `remove`, `add`) are in `src/pages/home/layout.ts`. `add` refuses a widget that is already on the layout unless it is `multiple`, refuses to exceed `max_widgets` (24 in the preview catalog), and gives a repeated widget the id `<id>-2`, `<id>-3` and so on.

**Roles.** `dashboardRole()` derives a person's role from `me`: an administrator is `administrator`; a group whose name contains lead or manager makes `team-lead`; for someone who may not operate anything, a group named approver makes `approver`; otherwise `developer`. In the preview, the user menu has a role selector that stores the choice in `localStorage` under `lw-preview-role` and reloads the page, because the preview data lives in the page.

**Drawing.** `src/dash/pack.ts` maps sizes to columns on a grid of four (`s`=1, `m`=2, `l`=4; two columns up to 1100 px, one up to 640 px) and widens the previous item so no row has a gap. The stored size never changes.

```mermaid
%% alt: State machine of one card: loading, ready, failed with Try again, stale when a background reload fails, and coming later when the module is not built.
stateDiagram-v2
  [*] --> ComingLater: comingLater set and modules not built
  [*] --> Loading
  Loading --> Ready: load resolves
  Loading --> Failed: load rejects
  Failed --> Loading: Try again
  Ready --> Ready: background reload succeeds
  Ready --> Stale: background reload fails
  Stale --> Ready: a later reload succeeds
  Ready --> Loading: context changes
```

*Figure: Card states in `useWidget` and `Shell`. A context change (viewing, period, Project, repository, settings) changes the key, so data read for another context is never shown.*

## Invariants and where they are enforced

| Invariant | Enforced in | How it is checked |
|---|---|---|
| The server-side catalog equals the widget definitions | `src/dash/catalog.ts`, `contract/widgets.json` | Unit test: `catalog.test.ts` regenerates the file content and fails when `contract/widgets.json` differs; another test requires every registry id to be listed once |
| Every catalog entry has sizes, levels, a title and a question ending in "?" | `catalog.test.ts` | Unit test |
| A card whose module is not built reads nothing and shows no number | `Shell.tsx` (`comingLater()`) | Component test `comingLater.test.tsx`: renders "Coming later", asserts `load` was not called, then asserts `load` is called after modules are marked built |
| A page is unbuilt unless allow-listed | `src/shell/unbuilt.ts` (`REAL`, `REAL_VIEWS`) | Unit test `unbuilt.test.ts`: allow-listed pages are real, others (`/activity`, `/deployments`, `/settings/access`, repository view `pipelines`) are not; unbuilt pages describe the area without digits |
| The sidebar marks only Home, Projects and Repositories as real | `REAL_SIDE`, `REAL_TABS` | Same test |
| Preview data is always labeled | `src/shell/Frame.tsx` renders the marker when `previewOn()` | Covered by the end-to-end smoke script, which looks for "Preview data:" |
| Pages have no detectable accessibility violations | `src/a11y/*.a11y.test.tsx` | axe-core scan of each routed page, light and dark; `baseline.json` lists tolerated findings and is empty (`"pages": []`); a stale baseline line also fails |
| Strict typing | `tsconfig.json` (`strict`, `noUnusedLocals`, `noUnusedParameters`) | `npm run typecheck`, run first by `npm run build` |

## Failure, empty and coming-later behavior

- **A card fails to load.** The card shows "This could not be loaded." with the reason (a network failure reads "The server could not be reached.") and a "Try again" button; the card has `role="alert"`.
- **A background reload fails after a success.** The old data stays and the card shows "Not up to date: the last try to read this again failed."
- **A card is empty.** The widget's `empty` sentence is shown.
- **A card is for an unbuilt module.** Seven catalog widgets carry `comingLater` (Clearances waiting, finished runs, latest deployments, delivery metrics, queue and runners, running runs, security findings). They show a "Coming later" chip and a sentence, and never call `load`. Modules count as built only if `setModulesBuilt(true)` is called; no application code calls it, so the application as it runs treats them as not built. The test setup calls it with `true` so card tests run against a mocked server.
- **A page is unbuilt.** `PageFor` renders `ComingPage` with a description of what the area will do and when it appears; it contains no numbers.
- **The preview has no handler for a call.** The router answers HTTP 404 with `{ error: "This is not part of the preview data yet.", code: "not_in_preview" }` and records `METHOD /path` in `window.__previewUnhandled`.
- **A preview operation is refused.** Handlers throw `HttpError`, serialized as `{ error, code }` with the status; pull request operations answer `400` with the message, such as a merge blocked by a draft, a conflict, missing approvals, or requested changes.
- **The session ends.** On `401` the app shows the sign-in page and announces the change to assistive technology.

## Accessibility and performance facts

What tests assert today:

- The axe-core scan over routed pages in both themes (above). It runs in jsdom with a mocked server, so it covers markup and not colors rendered by a real browser.
- Keyboard use is a design goal in the README; the tests cover accessible names, roles and live announcements in components, and a keyboard script exists in `scripts/`, but it is not part of `npm test`.

Performance mechanisms present in the code: every page is a lazy import, so the first screen carries only the shell; a Vite `manualChunks` rule groups modules reachable by static imports from `main.tsx` into one `core` chunk; shared reads are de-duplicated by `once()`; cards poll every 30 seconds by default (`every`) only as a fallback while the live channel is down. A bundle-size check script exists (`scripts/check-bundle.mjs`), but its budget file is not on the branch, so no size limit is asserted.

## Decision records

### Preview data lives behind `fetch`, not behind a mock of each module

- **Decision.** The preview server replaces `window.fetch` for same-origin `/api/` and `/auth/` URLs and answers with real `Response` objects.
- **Alternatives.** Mock each API module in the build; build a separate mock HTTP server.
- **Why.** The API modules, query building, headers and error handling run unchanged, so the screens exercise the same code path they would against a server. No extra process is needed to review the screens.
- **Consequence.** The preview must implement each route a screen calls. Missing routes are visible: they are recorded and answered with `not_in_preview`.

### Unbuilt pages are denied by default

- **Decision.** A route is unbuilt unless its pattern is in `REAL`, or its repository view is in `REAL_VIEWS`.
- **Alternatives.** A deny list of unbuilt routes.
- **Why.** A page added later cannot appear working by accident; adding it to the allow list is a deliberate act that review sees.

### Widgets are single files with a typed contract

- **Decision.** A widget is one file default-exporting `defineWidget`, and a shared shell draws everything else.
- **Alternatives.** Each card as a hand-written component with its own loading and error handling.
- **Why.** Loading, error, empty, retry, live refresh, confirmation and accessibility are written once. The catalog sent to a server is derived from the same definitions, and a test keeps the generated file equal to them, so a widget cannot exist on one side only.

### The page passes context; the server decides what "mine" means

- **Decision.** Cards send `view`, `unit`, `project`, `days` and related parameters, and do not filter results.
- **Why.** One definition of Mine, My Projects and Everything, applied where permissions are known, instead of the same filter repeated in every card.

### Layout edits are debounced and flushed on exit

- **Decision.** Edits are written after 350 ms of quiet, immediately on finishing, switching target or leaving.
- **Alternatives.** Save on every click; an explicit Save button.
- **Why.** Fewer writes and no lost edit when the tab closes. A pending job is tied to its target, so an edit is never written to the wrong layout.

## Limits to know

- Preview state, including saved layouts and pull request changes, lives in memory and resets on reload.
- The preview answers only the calls its handlers cover. The unhandled-call list shows the rest.
- The branch carries an ESLint suppressions file (`eslint-suppressions.json`); the code does not yet pass every lint rule without it.
- Whether a real server answers the same shapes is not tested, because no such server exists yet.

Related: [data layer](data-layer.md), [multi-tenancy](tenancy.md), [job queue](job-queue.md), [quality gates](quality-gates.md), [expression language](expressions.md), [glossary](../glossary.md).
