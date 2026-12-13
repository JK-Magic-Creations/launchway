---
title: "Web application"
level: architecture
status: in-development
branch: web0
question: "How is the web application structured, and how does a page get data?"
---

# Web application

**Question.** How is the web application structured, and how does a page get data?

**Up:** [Web application](../../concepts/web-app.md)  
**Down:** [Web structure](../../internals/web/structure.md) · [Web security](security.md) · [Add a web page](../../development/add-a-web-page.md)

## Problem and scope

The platform needs a browser interface that shows the server's real state, that modules can add pages to without changing the core, and that holds the same standard as the server: no invented data, every error explained, every page usable by keyboard and screen reader.

In scope: the frame of the application, the registry of pages, the client of the API, the kit of interface parts and the pages of the core. Out of scope: the security policy ([Web security](security.md)) and the gates ([Web gates](../../development/gates/web-gates.md)).

## Invariants

| Id | Property | Enforced by | Test |
|---|---|---|---|
| WEB-1 | A call to the server names an operation of the contract; its method, address and parameters come from the client generated from `api/openapi.yaml`. No address of an operation is written by hand. | `call` in `web/src/api/http.ts` | `web/src/api/http.test.ts` |
| WEB-2 | An answer other than the operation's success becomes an `ApiError` with a kind for its status, the problem's code, detail and violations, the `Retry-After` seconds, and the request id. | `web/src/api/http.ts` | `web/src/api/http.test.ts` |
| WEB-3 | A page is shown only when its access rule holds for the caller's permissions, and the permissions come from the server only. Until the API reports them, the caller holds none and only public pages are shown or opened. | `web/src/app/access.ts` | `web/src/app/access.test.tsx` |
| WEB-4 | Two pages with the same address, from the core or any module, stop the application when it starts. | `defineModule`, `compose` in `web/src/app/define.ts` | `web/src/app/app.test.tsx` |
| WEB-5 | The bundle holds no test, no gate, no fixture, no development package and no text of the contract's examples. | gate `web-build` | its fixtures |
| WEB-6 | A page that fails while it draws is replaced by the failure page; the frame and navigation stay. | `ErrorBoundary` in `web/src/app/ErrorBoundary.tsx` | `web/src/app/app.test.tsx` |
| WEB-7 | Every page the links reach, and the page of an unknown address, has no automated accessibility violation at level A or AA in four views, and logs no error. | gate `web-e2e` | its fixtures |

## Components

| Component | Path | Responsibility |
|---|---|---|
| The client | `web/src/api/http.ts`, `web/src/api/problem.ts` | `call(operationId, input, signal)`: the one fetch; problem documents read into `ApiError`. |
| The generated contract | `web/src/api/contract.gen.ts` (not committed) | The schemas as types, each operation's input and result types, and each operation's method, address, parameters, answer kind, idempotency and time limit. |
| The registry | `web/src/app/define.ts`, `web/src/app/modules.ts` | `defineModule` and `compose`; the pages of the core and of every `modules/NAME/web/index.ts`, found when the application is built. |
| Access | `web/src/app/access.ts` | `useNavigation`, `usePage`: the pages the caller may see. |
| The frame | `web/src/app/App.tsx`, `web/src/app/Layout.tsx`, `web/src/app/shell.css` | Header, navigation, content, skip link, color choice, focus after a move. |
| The router | `web/src/app/router.ts`, `web/src/kit/Link.tsx` | The address, from the browser's history; a link moves without a reload. |
| Reading | `web/src/app/useRead.ts` | Loading, done or failed; the read is canceled when the page leaves. |
| The kit | `web/src/kit/` | Design tokens and the parts the pages use. |
| The pages of the core | `web/src/pages/` | Home, This installation, Sign in, Not found, the failure page. |

| Page | Address | Reads |
|---|---|---|
| Home | `/` | `getHealth`, `getReadiness`, `getContract`: the state of the server, each with its request id. |
| This installation | `/installation` | `getContract`: the title, version and operations of the contract the server serves. |
| Sign in | `/sign-in` | Nothing. It says that the platform does not offer sign-in yet. It has no form. |
| Not found | any other address | Nothing. |
| The failure page | in place of a page that failed | Nothing. |

## Mechanism

```mermaid
%% alt: A page calls an operation by id; the client builds the request from the generated contract and turns a problem into an error.
sequenceDiagram
  participant P as page
  participant C as client
  participant S as server
  P->>C: call(operationId, input)
  C->>S: method and address from the contract, same origin, no redirect, no cache
  alt success status
    S-->>C: document, X-Request-Id
    C-->>P: data and request id
  else problem
    S-->>C: problem document, X-Request-Id
    C-->>P: ApiError with kind, code, detail, violations, request id
  end
```

*Figure: the page never builds an address; the client takes it from the contract.*

1. The build finds the core's pages and every module's web package and composes one list of pages. An address claimed twice stops the application.
2. The frame reads the address, finds the page the caller may open (or shows Not found), sets the tab's title, and moves focus to the page's heading after a move.
3. A page reads with `useRead`. A read that fails with an `ApiError` is shown by `ErrorState`; any other error reaches the failure page.
4. `call` sends the request with the page's credentials to its own origin, refuses redirects, asks for no cache, and gives up after the operation's time limit plus two seconds. An operation that takes an idempotency key gets a new one unless the caller gives one.

| Status | Kind | Shown as |
|---|---|---|
| 400 | `invalid` | The request was not valid |
| 401 | `unauthenticated` | You are not signed in |
| 403 | `forbidden` | You may not do this |
| 404, 410 | `not_found` | Not found |
| 408, 504, or the time limit passed | `timeout` | The server took too long to answer |
| 409 | `conflict` | It changed since you read it |
| 422 | `unprocessable` | The server refused the request, with the fields |
| 429 | `rate_limited` | Too many requests, with when to try again |
| 503 | `unavailable` | The server cannot take requests now |
| any other | `failed` | Something went wrong on the server |
| no answer | `no_answer` | The server did not answer |

## Data model

None. The application stores nothing but the color choice, in the browser's local storage under `launchway.theme`.

## Failure modes

| Situation | What happens |
|---|---|
| The server does not answer | Each read shows "The server did not answer"; Home says the server did not answer the health check. |
| The server is not ready | Home says so and shows the problem with its request id. |
| A page throws while it draws | The failure page replaces it; the frame stays. |
| An answer is not a problem document | The error has the status's kind and no code or detail. |

## Limits

| Limit | Value | Source |
|---|---|---|
| Time of a call | the operation's `timeout-ms` plus 2 seconds | `web/src/api/http.ts` |
| Width at which the navigation folds | 48rem | `web/src/app/shell.css` |

## Trade-offs

**A client generated at build time.**
Rejected: a client written by hand, or one generated and committed.
Why: a written address drifts from the contract; a committed file can be edited by hand. The generator runs before every gate.
Cost: the generator reads only the parts of the schema language the contract uses, and refuses the rest.

**Modules found when the application is built.**
Rejected: loading a module's pages at run time.
Why: nothing is fetched from anywhere at run time, and the bundle is checked as a whole.
Cost: a module's pages need a new build.

**No permission is guessed.**
Rejected: showing pages and hiding them when the server refuses.
Why: the server is the one source of who may do what.
Cost: until the API reports permissions, only public pages exist.

## Verification

The unit tests under `web/src` hold WEB-1 to WEB-4 and WEB-6, with every file at or above the coverage floor. The gates `web-build` and `web-e2e` hold WEB-5 and WEB-7.

## Known limits

- The server of the repository does not serve the application yet; the browser gate uses a test server that answers with the contract's examples.
- The contract has no operation that reports a caller's permissions, so only public pages exist.
- Sign-in, the in-application documentation and the pages of the platform's objects are not built.
