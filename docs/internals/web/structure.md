---
title: "Web structure: internals"
level: internals
status: exists
question: "How is the web source laid out, and how do pages, reads and errors work in code?"
---

# Web structure: internals

**Question.** How is the web source laid out, and how do pages, reads and errors work in code?

**Up:** [Web application](../../architecture/web/index.md)  
**Down:** [Add a web page](../../development/add-a-web-page.md) · [Repository layout](../../development/repository-layout.md)

## Code map

| Path | Holds |
|---|---|
| `web/index.html` | The one page: a root element and the module script. No inline code. |
| `web/src/main.tsx` | Applies the saved colors, loads the style sheets, draws `App`. |
| `web/src/api/` | `http.ts` (`call`, `ApiError`), `problem.ts` (`readProblem`), and the generated `contract.gen.ts`. |
| `web/src/app/` | The pages' type and check (`define.ts`), the navigation and lookup (`registry.ts`), the router (`router.ts`), reads (`useRead.ts`), colors (`theme.ts`), the frame (`App.tsx`, `Layout.tsx`, `ErrorBoundary.tsx`, `shell.css`). |
| `web/src/kit/` | `tokens.css`, `kit.css`, and the parts: `Button`, `Link`, `SearchField`, `PageHeader`, `EmptyState`, `ErrorState`, `Loading`, `Notice`, `Table`, `Icon`. |
| `web/src/pages/` | The pages of the core and what they read (`server.ts`, `operations.ts`); `core.ts` defines them. |
| `web/gates/` | The gate programs and their fixtures. Never bundled. |
| `web/public/icon.svg` | The icon. |

## Algorithm

**The generated contract.** `web/gates/contract.ts` reads `api/openapi.yaml` and writes three things: an interface `Schemas` with one type per schema (read-only properties, optional where the schema does not require them); an interface `Operations` with, for each operation id, its path, query and header parameters, its body and its result; and a constant `operations` with each one's method, path, parameter names, answer kind (`json`, `stream` or `none`), success status, idempotency and time limit. It refuses a schema keyword or type it does not know, an object with properties that does not set `additionalProperties: false`, and an operation id used twice.

**A call.** `call(id, input, signal)` fills the path's parameters (escaped), adds the query, sets `Accept`, adds an idempotency key when the operation takes one and the caller gave none, and sends the body as JSON. The signal is the caller's, joined with a time limit. A caller's abort is passed through unchanged; the time limit becomes `timeout`; any other failure to fetch becomes `no_answer`. A success status returns `{ data, requestId }`; any other status returns the problem as an `ApiError`.

**A read.** `useRead(load)` starts `load` with a fresh signal when the component appears and aborts it when it leaves. Its state is `loading`, `done` with the value, or `failed` with an `ApiError`. Any other error is thrown again while drawing, so the error boundary shows the failure page. To read again, a page gives the reading component a new `key`.

**Moving.** `Link` is a real link; a plain click calls `history.pushState` and sends the event `launchway:navigate`. `usePath` follows that event and `popstate`. `App` finds the page, sets `document.title` to `TITLE · Launchway`, and after a move focuses the page's first heading (whose `tabIndex` is -1).

## Constants

| Constant | Value | Where |
|---|---|---|
| Grace added to an operation's time limit | 2000 ms | `graceMs` in `web/src/api/http.ts` |
| Storage key of the color choice | `launchway.theme` | `web/src/app/theme.ts` |
| Navigation event | `launchway:navigate` | `web/src/kit/Link.tsx` |

## Errors

`ApiError` has `kind`, `status`, `code`, `detail`, `requestId`, `violations` and `retryAfter`. `ErrorState` shows the kind in words, the detail, each violation with its field, when to try again, and the request id in a code element.

## Tests

Each file of `web/src` has its tests beside it (`*.test.ts`, `*.test.tsx`), run by `web-test` in a simulated document. The fetch is replaced in the tests that read; nothing in `web/src` outside a test file stands in for the server.
