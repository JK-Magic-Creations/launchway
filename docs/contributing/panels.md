# Home widgets: the contract

Home is a grid of widgets. A feature that wants a place on Home adds a widget; it does not edit the page.

A **widget** is one definition in the catalog, `DashboardCatalog` in `internal/api/dashboard.go`, served by `GET /api/v1/dashboard/widgets`:

```go
{ID: "note", View: "text", Title: "Note", Summary: "...", Sizes: []string{"s", "m", "l"}, Multiple: true,
	Settings: textSettings("title", "Title", "line", 80, "text", "Text", "textarea", 4000)}
```

- `View` is how the page draws it (`list`, `number`, `chart`, `table`, `line-of-changes`, `text`, `link`); `Sizes` are `s` (one column), `m` (two) and `l` (four); `Scopes` lists the scope choices (`mine`, `team`, `all`) or is empty when the widget has no scope switch; `Source` names the call it reads.
- `Settings` declares the widget's own settings as text properties (a line, a `textarea`, an `address` on this server or a `project`). The page draws the editor from them and the server keeps only declared settings, each within its length. A layout item holds them: `{"id":"note","size":"m","settings":{"text":"..."}}`.
- `Multiple` lets a layout hold the widget several times: the second is `note-2`.
- Titles and descriptions may hold the installation's words as tokens (`{runs}`, `{Clearances}`); the page fills them in.
- The body is a component in `web/src/pages/home/widgets.tsx`, listed in `RENDERERS` by the widget's id. It draws inside `Card` (title, count, scope switch, **View all**), with its own loading, empty and error states. It reads data the server has already filtered by permission, and a scope only narrows it. Never put a secret in `settings`: a layout is read by the person's own devices and by administrators who manage defaults.
- Links go through the router (`onLink`), and an address from `settings` is checked to be on this server (`href.startsWith("/")`).

A layout is `{"widgets":[{id,size,scope?,settings?}]}`: a person's own (`/api/v1/me/dashboard`) or a role's default (`/api/v1/dashboards/roles/{role}`). The server checks it before keeping it (known widgets, each once unless `Multiple`, a size and a scope the widget supports, at most 24 widgets, at most 64 KB) and leaves out a stored widget the catalog no longer knows. The panels of the earlier Home (notes, saved views, one project) were moved into each person's layout as the widgets `note`, `pinned` and `project` the first time they opened Home; the work section is the widget `work`.

Tests: render `Home` with a catalog fixture (`web/src/pages/Home.test.tsx`) and check the widget appears, its empty and error states, and that axe finds nothing in light and dark; the browser test is `web/e2e/home.spec.mjs`.

A new list that can grow long uses the Explorer instead; see [Every view has an address](views-have-addresses.md).
