---
title: "Web structure: internals"
level: internals
status: in-development
branch: web-gates
question: "How is the web source laid out, and how do routes and preview data work?"
---

# Web structure: internals

**Question.** How is the web source laid out, and how do routes and preview data work?

**Up:** [Web application](../../architecture/web/index.md)  
**Down:** [Repository layout](../../development/repository-layout.md)

## Code map

The directories of `web/src`.

| Directory | Holds |
|---|---|
| `pages` | The screens, one file or one folder for each area |
| `components` | Shared pieces larger than a control: forms, tables, panels |
| `prose` | The words of each page and component as JSON, read through `prose.ts` |
| `dash` | The card system: contract, registry, shell, widgets, context, reads |
| `styles` | CSS files, one per area, loaded by `main.tsx` |
| `kit` | Controls and `SafeHtml.tsx` |
| `shell` | The page frame, navigation shells, pages that are not built |
| `devserver` | The in-page preview server |
| `a11y` | Focus, dialogs, announcements |
| `work` | The work area |
| `guided`, `launch`, `learn`, `explorer`, `pipelines`, `softgraph`, `graph` | Guided tours, deployments, in-app documentation, the API explorer, the pipeline editor and graphs |
| `api` | `rawApi.ts` and shared call helpers; the rest of the API modules sit beside `api.ts` |
| `nav` | `model.ts` (sections, pages, `locate`), `pages.tsx`, `sidebar.ts`, `crumbs.tsx` |
| `terminal` | `protocol.ts`, `link.ts`, `frame.ts` |
| `test` | Fixtures, the mock API, `setup.ts`, `axe.ts` |

Files outside the folders hold API modules (`*Api.ts`), types and helpers; the entry is `main.tsx`.

Outside `src`: `index.html`, `terminal-frame.html`, `vite.config.ts`, `vite.terminal.config.ts`, `vitest.config.ts`, `e2e/` (the routes and layout check of the browser gates), `contract/widgets.json`, `learn/`.

## Algorithm

### Route to page

`locate(path)` in `src/nav/model.ts`:

1. Remove a trailing slash.
2. If the path is `/work` or begins with `/work/`, return the one entry `WORK` with the rest of the path as its name.
3. For each entry of `PAGES` in order, call `match(pattern, path)` from `src/router.ts`. A pattern is a list of segments; `:name` takes one segment. The first match returns the entry and its parameters.
4. Otherwise return null.

The order of `PAGES` is the rule for patterns that could both match: a fixed address is listed before the pattern that would take it (`/projects/organize` before `/projects/:name`, `/config/wizard/x` before `/config/:kind/:name`).

`redirectFor(path, search)` checks the list `MOVED` of `[from, to]` pairs by equality, then the pairs of `MOVED_PREFIX` by prefix. A match replaces the address with the new one and keeps the query string.

### Page chunks

`src/nav/pages.tsx` defines each page with `lz()`, a wrapper over `React.lazy`, so the page's module loads when the route is first rendered. `PageFor` switches on `info.pattern` and returns the page element with its parameters; a page that receives a changing name is keyed by it, so state does not cross from one item to another.

### Built or not

`isReal(pattern, params)` in `src/shell/unbuilt.ts` is true when `modulesBuilt()` is true, when the pattern is in the set `REAL`, or, for `/repositories/:owner/:name/:view`, when the view is in `REAL_VIEWS`. Otherwise `PageFor` renders `ComingPage` with the entry `unbuiltFor(path)`: a sentence that says what the area does and what will appear. `REAL_SIDE` and `REAL_TABS` list the sidebar items and repository tabs that are real; the others are marked.

### Preview server

`main.tsx` has the line `if (previewOn()) installPreviewServer();`. `previewOn()` returns true unless `setPreview(false)` was called.

`installPreviewServer` replaces `window.fetch` and `window.EventSource`:

1. A `fetch` to the same origin with a path that begins with `/api/` or `/auth/` goes to `dispatch(method, url, body)`; any other request goes to the real `fetch`.
2. `dispatch` tests the registered routes (`route(method, pattern, handler)`) in registration order, with a regular expression made from the pattern: `:name` is one segment, `:name*` is the rest of the path. The handler receives the method, path, query, parameters and the parsed body.
3. A handler returns a value (answered `200` as JSON), nothing (`204`), or throws `HttpError(status, message, code)` or `ApiError`, which become `{error, code}` with the status.
4. A request no route takes is answered `404` with the code `not_in_preview`, and its method and path are added to `window.__previewUnhandled`, which the browser gates read.
5. An `EventSource` to a same-origin path under `/api/` is a quiet stream: it opens and sends nothing.

The data is a store in the page (`store.ts`, `seed.ts`, the files under `forge/`), kept in memory. The preview role (`developer`, `team-lead`, `approver`, `administrator`) is stored in local storage, and changing it reloads the page so the store starts again.

### Cards

`src/dash/registry.ts` collects every file of `src/dash/widgets` with `import.meta.glob`. A definition made by `defineWidget` (`src/dash/contract.ts`) holds an id that must equal its file name, a title, the question it answers, sizes, levels and controls. It also holds whether the card may appear more than once, who may see it (`who`), and either `load` or `comingLater`. `src/dash/catalog.ts` makes `web/contract/widgets.json` from the definitions. `catalog.test.ts` fails when the file differs, and `UPDATE_CATALOG=1` (`npm run widgets:catalog`) rewrites it.

## State machine

The state of a card is in [Web application](../../architecture/web/index.md#cards). The state of the application is the address, and the state of the preview is its store; neither has a stored machine of its own.

## Transactions and locks

None. The application holds no lock. Two reads of the same key within `maxAge` share one promise (`once` in `src/dash/once.ts`); a failed read removes its entry so the next read asks again.

## Concurrent cases

| Case | Outcome | Test |
|---|---|---|
| Several cards read the same endpoint | One call, shared for 3000 ms (500 ms for a repeated read) | none |
| The context changes during a read | The answer is discarded | `Shell.test.tsx`: "reads again when its context changes, and does not show the answer for the old one" |
| An action changes data | `forget()` clears the shared reads and tells the cards to read again | `Shell.test.tsx`: "runs an action, announces and shows its sentence, and reads the data again" |
| Two widgets share an id | The registry refuses it | `registry.test.ts`: "does not let two widgets share an id: the later one would hide the first" |

## Complexity and scale

- Finding a page walks the page table once. The cost grows with the number of entries and the length of the path.
- Each page is a chunk; the initial load holds the shell, the router, the kit and the cards of the first screen. The ceilings are in [Web application](../../architecture/web/index.md#limits).
- A card renders at most 20 rows.
- The preview store is held in memory for the life of the page.

## Constants

| Name | Value | File |
|---|---|---|
| Shared read window | 3000 ms; 500 ms for a repeated read | `src/dash/once.ts` |
| Card poll when live is down | 30,000 ms (`every`) | `src/dash/Shell.tsx` (`useLivePoll`) |
| Rows of a card | 3, 5, 8; at most 20 | `src/dash/Shell.tsx` |
| Sections | 11 | `SectionId` in `src/nav/model.ts` |
| Preview roles | 4 | `PREVIEW_ROLES` in `src/preview.ts` |
| Shards | 3 end-to-end, 2 accessibility | `quality/web/shards.json` |

## Errors

| Where | Error | Answer |
|---|---|---|
| `call` in `src/api.ts` | A non-2xx status | `ApiError` with the message, code, problems and fields of the body |
| `call` | `401` | The window event `launchway:signed-out` is dispatched |
| Preview `dispatch` | No route | `404` `not_in_preview` |
| Preview handler | `HttpError` | `{error, code}` with its status |
| `locate` | No page | The not-found page |

## Tests

| File | Holds |
|---|---|
| `src/nav/model.test.ts` | Sections, trail, `locate`, moved addresses |
| `src/nav/Navigation.test.tsx` | Sidebar and tabs |
| `src/dash/*.test.ts(x)` | Cards: shell states, registry, catalog, viewing context, coming later |
| `src/devserver/pulls.test.ts`, `src/test/*` | The preview data and the mock API the tests use |
| `scripts/web/*.test.mjs` | The gates themselves |
| `web/e2e/routes.mjs` | The routes of the browser gates: 35 normal and 16 with hostile data |

Coverage floors by folder are in `quality/web/ratchets/baselines.json` under `coverage`.
