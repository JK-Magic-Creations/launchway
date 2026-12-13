---
title: "Web application"
level: architecture
status: exists
question: "How is the web application structured, and how does a page get data?"
---

# Web application

**Question.** How is the web application structured, and how does a page get data?

**Up:** [Web application](../../concepts/web-app.md)  
**Down:** [Web structure](../../internals/web/structure.md) · [Web security](security.md) · [Add a web page](../../development/add-a-web-page.md)

## Problem and scope

The platform needs a browser interface that shows the server's real state and that holds the same standard as the server: no invented data, every error explained, every page usable by keyboard and screen reader.

In scope: the frame of the application, the registry of pages, the client of the API, the operator's session and passkey ceremonies, the kit of interface parts and the pages of the core. Out of scope: the security policy ([Web security](security.md)) and the gates ([Web gates](../../development/gates/web-gates.md)).

## Invariants

| Id | Property | Enforced by | Test |
|---|---|---|---|
| WEB-1 | A call to the server names an operation of the contract; its method, address and parameters come from the client generated from `api/openapi.yaml`. No address of an operation is written by hand. | `call` in `web/src/api/http.ts` | `web/src/api/http.test.ts` |
| WEB-2 | An answer other than the operation's success becomes an `ApiError` with a kind for its status, the problem's code, detail and violations, the `Retry-After` seconds, and the request id. | `web/src/api/http.ts` | `web/src/api/http.test.ts` |
| WEB-3 | A page is open to anyone unless it is declared the operator's (`access: "operator"`). An operator's page is drawn only for a signed-in operator; a signed-out browser is sent to sign in, with the path back. A page in the operator's part of the navigation that is open to anyone stops the application when it starts. | `definePages` in `web/src/app/define.ts`, `OperatorOnly` in `web/src/access/OperatorOnly.tsx` | `web/src/app/app.test.tsx`, `web/src/pages/operator/account.test.tsx` |
| WEB-4 | Two pages with the same address, or an address without a leading slash, stop the application when it starts. | `definePages` in `web/src/app/define.ts` | `web/src/app/app.test.tsx` |
| WEB-5 | The bundle holds no test, no gate, no fixture, no development package and no text of the contract's examples. | gate `web-build` | its fixtures |
| WEB-6 | A page that fails while it draws is replaced by the failure page; the frame and navigation stay. When the frame itself fails, the failure page replaces the whole application, never a blank page. | `ErrorBoundary` in `web/src/app/ErrorBoundary.tsx`, around each page in `App.tsx` and around the application in `main.tsx` | `web/src/app/app.test.tsx`, `web/src/pages/pages.test.tsx` |
| WEB-7 | Every page the links reach, the page of an unknown address, and the sign-in and first-run pages signed out, have no automated accessibility violation at level A or AA in four views, log no error, and at 360 pixels wide do not scroll sideways. | gate `web-e2e` | its fixtures |
| WEB-8 | A change sent with the operator's session carries the header `X-Launchway-CSRF: 1` that the contract declares. A change the server refuses while the session is still good is said to be refused from this address; it does not end the session or send the browser to sign in. | `csrf`, `RefusedHere` in `web/src/access/operatorCall.ts` | `web/src/access/access.test.ts`, `web/src/pages/operator/account.test.tsx`; the browser gate's test server refuses a request without it, and a flow checks the refusal |
| WEB-9 | The path back after sign-in is a path of this origin: never another address, never a path a browser reads as a host, never the sign-in or first-run page. Anything else is dropped for the account page. | `returnPath` in `web/src/access/returnPath.ts` | `web/src/access/access.test.ts`, `web/src/pages/signin.test.tsx`, gate `web-e2e` |
| WEB-10 | The host code is sent once and kept nowhere: not in the page's markup, the address, the browser's storage, a log or an error. The field is uncontrolled and read only when the form is sent; it is emptied once the code is spent and when it leaves the page. | `web/src/kit/SecretField.tsx`, `web/src/pages/Setup.tsx` | `web/src/pages/signin.test.tsx`, gate `web-e2e` |
| WEB-11 | An operation that answers `step_up_required` asks the operator once, in one dialog shared by every page, and is sent once more after the passkey check; closing the dialog changes nothing. A request that arrives just after a confirmation does not open a second dialog, and the session is read again after it. | `operatorCall` in `web/src/access/operatorCall.ts`, `web/src/access/stepUp.ts`, `web/src/access/StepUpDialog.tsx` | `web/src/access/access.test.ts`, `web/src/pages/operator/account.test.tsx`, gate `web-e2e` |

## Components

| Component | Path | Responsibility |
|---|---|---|
| The client | `web/src/api/http.ts`, `web/src/api/problem.ts` | `call(operationId, input, signal)`: the one fetch; problem documents read into `ApiError`. |
| The generated contract | `web/src/api/contract.gen.ts` (not committed) | The schemas as types, each operation's input and result types, and each operation's method, address, parameters, answer kind, idempotency and time limit. |
| The registry | `web/src/app/define.ts`, `web/src/pages/core.ts`, `web/src/app/registry.ts` | `definePages`; the pages of the application; `navigation` and `pageAt`. |
| The frame | `web/src/app/App.tsx`, `web/src/app/Layout.tsx`, `web/src/app/shell.css` | Header, navigation, content, skip link, color choice, focus after a move. |
| The router | `web/src/app/router.ts`, `web/src/kit/Link.tsx` | The address, from the browser's history; a link moves without a reload. |
| Reading | `web/src/app/useRead.ts` | Loading, done or failed; the read is canceled when the page leaves. |
| Passkeys in the browser | `web/src/webauthn/` | `register` and `assert`: the options of the contract to the browser's credentials and back, in strict base64url without padding; each refusal of the browser as a `PasskeyError` with plain words. |
| The operator's session | `web/src/access/` | The session as the server answers it; the ceremonies; `operatorCall`, which sends the header against cross-site requests, asks for step-up and notices a session that ended; the path back after sign-in; how a refusal is worded. |
| The kit | `web/src/kit/` | Design tokens and the parts the pages use. |
| The pages of the core | `web/src/pages/` | Home, This installation, Sign in, Set up with a host code, Your account, Not found, the failure page. |

| Page | Address | Reads |
|---|---|---|
| Home | `/` | `getHealth`, `getReadiness`, `getContract`: the state of the server, each with its request id. |
| This installation | `/installation` | `getContract`: the title, version and operations of the contract the server serves. |
| Sign in | `/sign-in` | `startOperatorSignIn`, `finishOperatorSignIn`, then `getOperatorMe`. One button: sign in with a passkey. Then back to the checked path, or to the account. |
| Set up with a host code | `/setup` | `startOperatorSetup`, `finishOperatorSetup`, then `getOperatorMe`. Says what the operator is and how to print a code; takes the code and registers a passkey. The same page takes a recovery code. |
| Your account (the operator's) | `/operator/account` | `getOperatorMe`, `getInstallation`, `listOperatorPasskeys`, `listOperatorSessions`. Adds a passkey (`startOperatorPasskey`, `finishOperatorPasskey`), removes one (`removeOperatorPasskey`), ends a session (`revokeOperatorSession`), and explains recovery. |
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

1. The application's pages are one list, checked when it starts. Pages of modules are compiled in the same way when the first module brings any.
2. When it starts, the application asks the server who is signed in (`getOperatorMe`). A 401 means signed out. The answer is kept in memory only; the session itself is a cookie the page cannot read.
3. The frame reads the address, finds the page (or shows Not found), sets the tab's title, and moves focus to the page's heading after a move. An operator's page waits for the session; signed out, the frame replaces the address with `/sign-in?next=` and the path, query and fragment of the page.
4. A page reads with `useRead`. A read that fails with an `ApiError` is shown by `ErrorState`; any other error reaches the failure page.
5. `call` sends the request with the page's credentials to its own origin, refuses redirects, asks for no cache, and gives up after the operation's time limit plus two seconds. An operation that takes an idempotency key gets a new one unless the caller gives one.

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

A page may word an error code of the contract's catalog in its own terms (`Wording` in `web/src/access/Failure.tsx`): a wrong host code reads "The code was not accepted", not "You are not signed in". The request id is shown either way.

### A passkey ceremony

1. The page asks the server to start (with the host code, for the first run), and receives the options for the browser; the server sets a cookie that binds the ceremony to this browser.
2. The page passes the options to `navigator.credentials.create` or `get`; the authenticator asks the person and answers.
3. The page sends the answer to finish. The server answers 204 and sets the session cookie, and the page reads `getOperatorMe`.

The page holds the options and the answer only for the length of the ceremony.

Each step is announced in a live region ("Asking the server to start", "Waiting for your passkey", "Checking the passkey with the server"), and the button says it is busy. `registerWith` and `assertWith` in `web/src/webauthn/ceremony.ts` run the three steps for any kind of account; the operator's four ceremonies (`web/src/access/ceremony.ts`) (setup, sign-in, step-up, adding a passkey) are built on them, and another kind of account adds its own beside them. A change made with the session that the server answers with `step_up_required` opens the step-up dialog; after the passkey check the change is sent again once.

## Data model

None. The application stores nothing but the color choice, in the browser's local storage under `launchway.theme`. The session and the ceremony are cookies the server sets and the page cannot read; the host code lives in the field's input, never in the page's state or markup, until it is sent.

## Failure modes

| Situation | What happens |
|---|---|
| The server does not answer | Each read shows "The server did not answer"; Home says the server did not answer the health check. |
| The server is not ready | Home says so and shows the problem with its request id. |
| A page throws while it draws | The failure page replaces it; the frame stays. |
| An answer is not a problem document | The error has the status's kind and no code or detail. |
| The session ends (an hour idle, twelve hours, ended elsewhere) | The next call answers 401; the frame goes to sign-in with the path back and says the session ended. A 401 on sign-in itself sends nowhere, so there is no loop. Another page of the installation in the same browser notices at once, through a broadcast, or when it is shown again. |
| The server refuses a change as forged (wrong `Origin`, or no header against forged requests) | It answers 401, as for an ended session. The page reads the session once: still signed in, it says the change was refused from this address and why that happens, and stays. A sign-out refused this way says the session is still live and is to be ended from the installation's own address; only a session the server no longer names is cleared from the page. |
| The browser refuses or closes the passkey prompt | The page says so in plain words, and that nothing was changed. |
| The browser cannot use passkeys (no secure context, no support) | The sign-in and first-run pages say so and offer no button. |
| Tries are slowed (429) | The page says so, and when to try again from `Retry-After`. |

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

**Pages compiled in, never loaded at run time.**
Rejected: loading a module's pages from the server.
Why: nothing is fetched from anywhere at run time, and the bundle is checked as a whole.
Cost: a page needs a new build.

## Verification

The unit tests under `web/src` hold WEB-1 to WEB-4 and WEB-6, with every file at or above the coverage floor. The gates `web-build` and `web-e2e` hold WEB-5 and WEB-7.

## Known limits

- The server of the repository serves the application (`-web-dir`), but the browser gate runs without a database and uses a test server that answers with the contract's examples.
- No module has pages yet; they arrive with the first module that needs them, under the same gates.
- People's sign-in, the in-application documentation and the pages of the platform's objects are not built. The operator's pages are the only signed-in pages.
- A passkey has no name in the contract, so the account shows it by when it was added, when it was last used, whether it is synced and the model the authenticator states.
- No public read says whether the first operator exists, so the first-run page is reached from sign-in, and it explains that a code works only once.
