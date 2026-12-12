# Web application internals

<Status s="building" />

Mechanisms and file-level reference for the web application. All paths are relative to the repository root and refer to the `web-shell` branch, which is in development and not on the main branch. See [architecture](../architecture/web-app.md) for the reasoning and [concepts](../concepts/web-app.md) for the summary.

## Tooling

| Item | Fact |
|---|---|
| Language and framework | TypeScript 5.9, React 19, built with Vite 7 (`web/package.json`) |
| Runtime dependencies | `react`, `react-dom`, `@xterm/xterm` and its fit addon |
| Tests | Vitest 5 with jsdom, Testing Library, axe-core (`web/vitest.config.ts`) |
| Scripts | `dev`, `build` (`tsc --noEmit && vite build`), `typecheck`, `lint`, `lint:baseline`, `lint:prune`, `test`, `widgets:catalog`, `size`, `size:update` |
| Lint | ESLint 9 with `typescript-eslint`, `react-hooks` and `jsx-a11y`; existing findings are recorded in `web/eslint-suppressions.json`, which `lint:prune` shrinks |
| Fonts | Inter, Montserrat and JetBrains Mono, Latin subsets, bundled in `web/src/assets/fonts/` and declared in `src/styles/fonts.css`; nothing is fetched from another site |
| Theme | Dark by default; the choice is stored under `lw-theme` (`src/shell/theme.ts`) |

## Directory map

| Path under `web/src/` | Contents |
|---|---|
| `main.tsx` | Entry. Calls `installPreviewServer()` when `previewOn()`, applies the theme, loads the vocabulary table, then renders `App` |
| `App.tsx` | Finds who is signed in (`api.me()`); renders setup, accept, sign-in, public learn pages or the shell |
| `preview.ts` | `previewOn()`, `setPreview()`, the four preview roles and `lw-preview-role` storage |
| `modules.ts` | `modulesBuilt()` and `setModulesBuilt()`; default `false` |
| `router.ts` | History API router: `navigate`, `replace`, `usePath`, `match`, `onLink` |
| `api.ts` | Types, `ApiError`, `SIGNED_OUT`, `call()` and the `api` object |
| `api/` | `dashboard.ts`, `approvals.ts`, `flow.ts`, `launch.ts`, `v2b.ts` |
| `*Api.ts` | One module per area, such as `forgeApi.ts`, `pullsApi.ts`, `repoListApi.ts`, `repoOverviewApi.ts`, `projectsApi.ts`, `browseApi.ts`, `changesApi.ts`, `organizeApi.ts`, `configApi.ts`, `signInApi.ts` |
| `dash/` | The card system: `contract.ts`, `registry.ts`, `Shell.tsx`, `Grid.tsx`, `pack.ts`, `catalog.ts`, `context.ts`, `once.ts`, `api.ts`, `widgets/*.tsx`, `bodies/` |
| `pages/` | Screens; `pages/home/` (layout, saver, widget editor, shared layouts), `pages/repo/` (repository code pages), `pages/projects/`, plus pull request pages |
| `shell/` | `Frame.tsx` (app frame and preview marker), `MainNav.tsx`, `SideNav.tsx`, `UserMenu.tsx`, `unbuilt.ts`, `Coming.tsx`, `theme.ts` |
| `nav/` | `model.ts` (sections, `locate`), `sidebar.ts`, `pages.tsx` (`PageFor`, the route switch), `crumbs.tsx` |
| `components/`, `kit/` | Shared interface components and primitives |
| `devserver/` | The preview data layer: `install.ts`, `router.ts`, `routes.ts`, `repos.ts`, `pulls.ts`, `projects.ts`, `home.ts`, `layouts.ts`, `store.ts`, `forge/` |
| `a11y/` | axe-core page scans and `baseline.json` |
| `styles/` | Design tokens and per-area style sheets |

Other paths under `web/`: `contract/widgets.json` (generated card catalog), `e2e/` (Playwright scripts), `scripts/` (browser accessibility, bundle-size and screenshot scripts), `index.html`, `vite.config.ts`.

## The preview data layer

`src/devserver/install.ts` exports `installPreviewServer()`. It does three things:

1. Stores the router's `unhandled` array on `window.__previewUnhandled`.
2. Replaces `window.EventSource` with a stream that opens and stays quiet for same-origin `/api/` URLs; other URLs use the real `EventSource`.
3. Replaces `window.fetch`. A request to another origin, or to a path not matching `^/(api|auth)/`, goes to the original `fetch`. Otherwise the method, URL and JSON-parsed body are passed to `dispatch()`.

`src/devserver/router.ts`:

- `route(method, pattern, handler)` compiles a pattern to a regular expression. `:name` matches one path segment (`[^/]+`), and `:name*` matches the rest (`.+`). Params are URI-decoded.
- `dispatch()` tries routes in registration order. A handler returns a value (sent as JSON, status 200), `undefined` (status 204), or throws `HttpError(status, message, code)` (sent as `{ error, code }`).
- With no match it pushes `"METHOD /path"` onto `unhandled` and answers 404 `{ error: "This is not part of the preview data yet.", code: "not_in_preview" }`.

State is held by one `DevForge` instance created in `src/devserver/store.ts`, an in-memory Git host in `src/devserver/forge/forge.ts`. Commits are full snapshots of files; `diff.ts` computes diffs and applies changes. The seed (`forge/seed.ts`) is asserted by `forge.test.ts` to contain two Organizations, six Projects and thirteen repositories, with pull requests in every state. The signed-in user in the preview is `riley`.

### Routes answered by the preview

| Area | Routes (all under `/api/v1`) |
|---|---|
| Identity and settings | `GET /info`, `GET /me`, `GET /config` |
| Dashboard | `GET /dashboard/widgets` (catalog built from the registry, with `roles` and `max_widgets: 24`), `GET`/`PUT`/`DELETE /me/dashboard`, `GET /dashboard/custom-widgets` |
| Home data | `GET /home`, `/pulls/inbox`, `/pulls/mine`, `/me/activity`, `/me/contributors`, `/me/branches`, `/attention`, `/inbox/count`, `/work/pull-reviews` |
| Projects | `GET /units`, `/units/:name`, `/inventory`, `/units/:name/inventory` (a Project is a "unit" in the API) |
| Repositories | `GET`/`POST /repositories`, `GET`/`PATCH /repositories/:owner/:name`, `GET /repository-list`, `POST /me/favorites` |
| Code | `.../files`, `.../commits`, `.../commits/:sha`, `.../diff`, `.../diff/patch`, `.../branches` (`GET`, `POST`, `DELETE`), `.../tags`, `.../protected-branches` (`GET`, `PUT`), `.../activity`, `.../languages`, `.../contributors`, `.../search`, `.../compare`, `.../signatures`, `.../inspections` |
| Pull requests | `GET`/`POST .../pulls`, `GET`/`PATCH .../pulls/:n`, `POST .../pulls/:n/merge`, `GET .../pulls/:n/files`, `/patch`, `/commits`, `/conversation`, `/checks`, `/viewed` (`GET`, `PUT`), `/owners`; `POST .../pulls/:n/comments`, `/reviews`; `GET .../merge-rules`, `.../pull-settings`, `.../pull-template` |

Lists for areas that are not built (`runs`, `environments`, `libraries`, `approvals`, `projects`, `pipelines`) answer an empty array, `.../inspections` answers `available: false` with the reason "Pipelines are not built yet.", and `.../checks` answers an empty list. This is why no page shows an invented number.

Merge rules in the preview (`forge.ts`, `blockers()`): a draft cannot merge; conflicting changes block the merge; if the target branch has a rule, it needs `requiredApprovals` approvals; any latest review of `changes_requested` blocks. `POST .../merge` takes `method` of `merge`, `squash` or `rebase` (default `squash`) and answers `400` with the first blocker.

## The card catalog

`contract/widgets.json` has the shape `{ "widgets": [CatalogEntry] }`, sorted by `id` by code point. `CatalogEntry` is defined in `src/dash/catalog.ts`:

| Field | Meaning |
|---|---|
| `id` | Widget id, equal to its file name in `src/dash/widgets/` |
| `title`, `description` | Title and the one question the card answers |
| `sizes` | `s`, `m`, `l`; the first is the default |
| `levels` | Where the card may appear: `home`, `project`, `application`, `environment`, `repository`, `pipeline` |
| `viewing` | `["mine","team","all"]` if the card follows the page's viewing, else empty |
| `views`, `filters` | Optional number view; optional filters (`project` is the machine key for a repository, and `branch`) |
| `multiple`, `who`, `hide_when_empty` | Optional: allowed more than once; `administrator` or `runners` only; hidden while empty |
| `settings` | JSON Schema object of string settings with `title`, `format` (`line`, `textarea`, `address`) and `maxLength` |

The catalog lists 19 widgets: `activity`, `branches`, `clearances`, `contributors`, `finished`, `launches`, `metrics`, `mine`, `needs`, `note`, `pinned`, `projects`, `prs`, `queue`, `recent`, `running`, `security`, `setup`, `work`. `note` and `pinned` are `multiple`; `queue` requires `runners` and `setup` requires `administrator`. Regenerate the file with `npm run widgets:catalog`, which runs `catalog.test.ts` with `UPDATE_CATALOG=1`; without the variable the same test fails when the file is out of date.

Cards read through `src/dash/context.ts` and `src/dash/api.ts`; custom widget definitions (`api/dashboard.ts`: `CustomWidget`, `WidgetQuery`, `CustomSource`) are typed, and the preview answers `GET /dashboard/custom-widgets` with an empty list.

## Layouts, roles and saved state

Default layouts in the preview (`src/devserver/layouts.ts`), by role at Home:

| Role | Cards |
|---|---|
| developer | needs, prs, mine, recent, projects, activity, running, clearances, finished |
| team-lead | needs, projects, recent, activity, metrics, security, queue |
| approver | clearances, needs, finished |
| administrator | needs, setup, projects, recent, activity, queue, security, metrics, finished |

Below Home, defaults are keyed by level (`project`, `repository`, `application`, `environment`, `pipeline`). Saved layouts are kept in a `Map` keyed `role|level|id`, in memory. A `PUT` merges the body into the current layout; a `DELETE` removes the saved entry, which restores the default.

## Routing

`locate(path)` in `src/nav/model.ts` matches a path against the route patterns and returns the pattern and its parameters. `PageFor` in `src/nav/pages.tsx` switches on the pattern and renders a lazily imported page. The key of each page includes its parameters, so navigating from one repository to another starts the page afresh.

```mermaid
%% alt: Route resolution: a path is located against the patterns. If the pattern is not on the allow list the Coming page renders; otherwise the page for the pattern renders. Repository views are checked against a list of working views.
flowchart TD
  P["Path"] --> L["locate(path)<br/>nav/model.ts"]
  L -->|"no match"| NF["Not found page"]
  L -->|"pattern"| R{"isReal(pattern, params)<br/>shell/unbuilt.ts"}
  R -->|"no"| C["ComingPage<br/>description, no numbers"]
  R -->|"yes"| V{"pattern is a<br/>repository view?"}
  V -->|"yes"| W["RepoCodeRoute<br/>by view name"]
  V -->|"no"| PG["Page for the pattern"]
```

*Figure: Route resolution in `PageFor`. Unbuilt areas are reached through the same route table, not through a separate one.*

Allow-listed patterns (`REAL` in `src/shell/unbuilt.ts`): `/`, `/projects`, `/projects/:name`, `/repositories`, `/repositories/:owner/:name`, `/repositories/:owner/:name/commit/:sha`, `.../pulls`, `.../pulls/new`, `.../pulls/:number`, `.../settings`, `/learn`, `/learn/:a`, `/learn/:a/:b` and `/kit`. For `/repositories/:owner/:name/:view`, the working views are `overview`, `code`, `blame`, `commits`, `compare`, `branches`, `tags` and `search` (`REAL_VIEWS`). The working sidebar items are `home`, `projects` and `repositories`; the working repository tabs are `overview`, `code`, `commits`, `branches`, `pulls` and `settings`.

Repository code views (`src/pages/repo/Route.tsx`, `RepoCodeRoute`) map a view name to a page: `overview`, `code`, `blame`, `commits`, `commit` (with a SHA), `compare`, `branches`, `tags` and `search`; other names (`security`, `pipelines`, `flights`, `releases`, `tests`, `insights`) have page components that only render when modules are marked built. An unknown view shows "Nothing here".

The pull request page (`src/pages/PullRequest.tsx`) keeps its tab (`conversation`, `commits`, `files`), diff mode and compared revision in the address, for example `?tab=files&mode=split&since=2`, so a review can be linked.

## Tests and checks

| Check | Command | What it covers |
|---|---|---|
| Types | `npm run typecheck` | Strict TypeScript |
| Lint | `npm run lint` | ESLint, with recorded suppressions |
| Unit and component tests | `npm test` | 167 test files under `src/`, including the card shell, widgets, layout functions, the navigation model, the preview Git host (`forge.test.ts`) and the unbuilt-areas rules |
| Accessibility | part of `npm test` | `src/a11y/*.a11y.test.tsx`: each routed page drawn whole in both themes and scanned with axe-core; `baseline.json` has `"pages": []` |
| Catalog consistency | part of `npm test` | `src/dash/catalog.test.ts` |
| Build | `npm run build` | Type check, then `vite build` |

The test setup (`src/test/setup.ts`) installs the vocabulary table, calls `setModulesBuilt(true)` and `setPreview(false)`, so component tests run each card against a mocked server (`src/test/mockApi`) rather than the preview. Tests that exercise the unbuilt behavior set `setModulesBuilt(false)` and restore it afterwards.

Scripts in `web/e2e/` and `web/scripts/` (Playwright-based smoke test, browser accessibility and keyboard scripts, content-security-policy check, screenshots, bundle-size check) are not wired into `npm test`. The bundle-size check reads `web/bundle-budget.json`, which is not on the branch.

## Not covered here

- Pages for unbuilt areas (pipelines, runs, deployments, insights, settings areas) exist in the source and render only when `setModulesBuilt(true)` is called; they are not part of the working application.
- Sign-in, setup and accept pages are in the source (`App.tsx`); the preview answers `/api/v1/me` as signed in, so they are not shown.

Related: [data layer](data-layer.md), [multi-tenancy](tenancy.md), [job queue](job-queue.md), [quality gates](quality-gates.md), [expression language](expressions.md), [glossary](../glossary.md).
