# Home widgets: the contract

Home is a grid of widgets. A feature that wants a place on Home adds a widget; it does not edit the page, the server's Go code or a stylesheet.

A **widget** is one file in `web/src/dash/widgets/`, named by its id (`note.tsx` holds the widget `note`). It is a call to `defineWidget` (the types are in `web/src/dash/contract.ts`):

```ts
export default defineWidget<Item[]>({
  id: "prs",
  title: "Open pull requests",
  question: "Which pull requests need attention?",
  sizes: ["m", "l"],                // the first is the default
  levels: ["home"],
  load: (ctx, o) => read(ctx, o.background),
  show: { kind: "list", rows: (items) => items.map((p) => ({ key: p.id, title: p.title, primary: { label: "Open", href: p.href } })) },
  viewAll: () => "/inbox",
  empty: "No pull request waits on you.",
});
```

- `load` is the only place a widget reads data. `show` says how it looks: `list` (rows with a status, a linked title, a detail, a time, one main button and a "more" menu), `number` (a figure with chips and a bar) or `body` (a component in `web/src/dash/bodies/`, for what a list cannot draw). The shared shell (`Shell.tsx`) supplies the header, the count, **View all**, loading, empty and error states (with Try again), live reload, the row cap and confirmation. A widget file has no CSS and no buttons of its own.
- `controls` says what a person may change: `viewing` (the widget follows the page's one Mine / My Projects / Everything choice; the card has no select), `filters` (a Repository or branch), `asNumber` (show the list as its count) and `period`. `settings` declares the widget's own settings as text properties (a `line`, a `textarea` or an `address` on this server); a `title` setting titles the card. The server keeps only declared settings, each within its length. `multiple` lets a layout hold the widget several times (`note-2`). `who` (`administrator` or `runners`) says who may have it, and `hideWhenEmpty` hides it while it has nothing to show.
- Titles, questions and empty texts may hold the installation's words as tokens (`{runs}`, `{Clearances}`); the shell fills them in, so a widget never calls `terms()` at import time.
- Rows may offer actions: a link, a call (`run`), a confirmation, or a dialog. A row has at most one visible button; the rest go in `more`. An action that the person may not take says why through `allowed`, and the shell shows the reason under the row. Never put a secret in `settings`: a layout is read by the person's own devices and by administrators who manage defaults.
- Links go through the router, and an address from `settings` is checked to be on this server (`href.startsWith("/")`).

The registry (`web/src/dash/registry.ts`) holds every file of `widgets/`, so adding the file adds the widget to the page and the catalog panel.

## One source of truth

The server's catalog is generated from those definitions. After adding or changing a widget run:

```
cd web && npm run widgets:catalog
```

It rewrites `internal/api/widgets.json` (id, title, question, sizes, levels, viewing, filters, views, settings, who), which the server embeds (`internal/api/dashboard_catalog.go`) to check layouts and to answer `GET /api/v1/dashboard/widgets`, the CLI and the MCP tool. `web/src/dash/catalog.test.ts` fails when the file is out of date, and `TestWidgetCatalog` fails when a default layout names a widget the file does not hold, so a widget that exists on one side only cannot be hidden silently. The built-in defaults (`defaultDashboard`, `defaultAtLevel` in Go) still name widgets by id: add a widget to one only when it belongs there.

A layout is `{"widgets":[{id,size,settings?}],"viewing":"team","period":30}` (the page's viewing and period are kept with it): a person's own (`/api/v1/me/dashboard`) or a role's default (`/api/v1/dashboards/roles/{role}`). The server checks it before keeping it (known widgets, each once unless `multiple`, a size the widget supports, at most 24 widgets, at most 64 KB) and leaves out a stored widget the catalog no longer knows; a widget that was renamed (`activity` became `finished`) keeps its place.

Tests: a widget's rows and actions are tested by drawing it in the shell (`web/src/dash/ports.test.tsx` shows how); `web/src/pages/Home.test.tsx` has a widget that exists only in the registry, which proves the page needs nothing else. axe must find nothing in light and dark; the browser test is `web/e2e/home.spec.mjs`.

A new list that can grow long uses the Explorer instead; see [Every view has an address](views-have-addresses.md).

## What a widget is asked, and who filters

A widget's `load(ctx, …)` is given the context (`web/src/dash/contract.ts`: the level, the Project, Repository, application, environment and pipeline the page is about, the page's viewing, the period, the viewer) and hands it to the server with `read(path, ctx, …)` or `home(ctx, …)`, which write it with `toQuery` as `view`, `unit`, `project`, `application`, `environment`, `pipeline` and `days`. The server decides what Mine, My Projects and Everything I can see mean (one function, `viewFilter` in `internal/api/view.go`) and applies it inside the query. A widget never filters by viewing, by level or by the person's roles, and never reads what only the browser holds: `web/src/dash/viewing.test.ts` fails on a widget file that does.
