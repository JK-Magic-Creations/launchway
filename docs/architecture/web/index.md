---
title: "Web application"
level: architecture
status: exists
question: "How is the web application structured, and how does a page get data?"
---

# Web application

**Question.** How is the web application structured, and how does a page get data?

**Up:** [Web application](../../concepts/web-app.md)  
**Down:** [Web structure](../../internals/web/structure.md) · [Web security](security.md) · [Add a web page](../../development/add-a-web-page.md) · [Using the API explorer](../../reference/api-explorer.md)

## Problem and scope

The platform needs a browser interface that shows the server's real state and that holds the same standard as the server: no invented data, every error explained, every page usable by keyboard and screen reader.

In scope: the frame of the application, the registry of pages, the client of the API, the operator's session and passkey ceremonies, the kit of interface parts, the pages of the core, the trail pages and the [API explorer](../../concepts/api-explorer.md). Out of scope: the security policy ([Web security](security.md)) and the gates ([Web gates](../../development/gates/web-gates.md)).

## Invariants

| Id | Property | Enforced by | Test |
|---|---|---|---|
| WEB-1 | A call to the server names an operation of the contract; its method, address and parameters come from the client generated from `api/openapi.yaml`. No address of an operation is written by hand. | `call` in `web/src/api/http.ts` | `web/src/api/http.test.ts` |
| WEB-2 | An answer other than the operation's success becomes an `ApiError` with a kind for its status, the problem's code, detail and violations, the `Retry-After` seconds, and the request id. | `web/src/api/http.ts` | `web/src/api/http.test.ts` |
| WEB-3 | A visitor who is not signed in opens only the pages marked for a visitor (`visitor: true`: the front page at `/`, register, sign-in, first run, joining and recovery), with no navigation, search or server state; any other page sends the visitor to `/organization/sign-in` with the path back. A page declared the operator's (`access: "operator"`) or a person's (`access: "member"`) is drawn only for a browser with that session; without it, the browser is sent to the matching sign-in (`/sign-in` or `/organization/sign-in`), with the path back. A page in the operator's or the Organization's part of the navigation that is open to others stops the application when it starts. | `definePages` in `web/src/app/define.ts`, `SignedInOnly` and `SignInFirst` in `web/src/access/SignedInOnly.tsx` | `web/src/app/app.test.tsx`, `web/src/front/front.test.tsx`, `web/src/access/member.test.tsx`, `web/src/pages/operator/account.test.tsx` |
| WEB-4 | Two pages with the same address or the same pattern, an address without a leading slash, a part `:name` whose name is not a name, and a page in the navigation whose address has a part that changes, stop the application when it starts. | `definePages` in `web/src/app/define.ts` | `web/src/app/app.test.tsx` |
| WEB-5 | The bundle holds no test, no gate, no fixture, no development package and no text of the contract's examples. | gate `web-build` | its fixtures |
| WEB-6 | A page that fails while it draws is replaced by the failure page; the frame and navigation stay. When the frame itself fails, the failure page replaces the whole application, never a blank page. | `ErrorBoundary` in `web/src/app/ErrorBoundary.tsx`, around each page in `App.tsx` and around the application in `main.tsx` | `web/src/app/app.test.tsx`, `web/src/pages/pages.test.tsx` |
| WEB-7 | Every page the links reach (among them each trail and the searches its entries link to), the page of an unknown address, an Organization's members, and the sign-in, first-run, Organization sign-in, joining and recovery pages with neither session, have no automated accessibility violation at level A or AA in four views, log no error, and at 360 pixels wide do not scroll sideways. Every routed page, signed in with fixture data, also has none in both themes at 390, 768 and 1440 pixels (contrast and target size included), every control of it is reached by Tab in the order it is drawn, and its layout matches the committed baseline ([design rules](design.md), WD-80 and WD-81). | gate `web-e2e` | its fixtures |
| WEB-8 | A change sent with the operator's or a person's session carries the header `X-Launchway-CSRF: 1` that the contract declares. A change the server refuses while the session is still good is said to be refused from this address; it does not end the session or send the browser to sign in. | `csrf`, `RefusedHere` in `web/src/access/operatorCall.ts` | `web/src/access/access.test.ts`, `web/src/access/member.test.tsx`, `web/src/pages/operator/account.test.tsx`; the browser gate's test server refuses a request without it, and a flow checks the refusal |
| WEB-9 | The path back after sign-in is a path of this origin: never another address, never a path a browser reads as a host, never the sign-in or first-run page. Anything else is dropped for the account page. | `returnPath` in `web/src/access/returnPath.ts` | `web/src/access/access.test.ts`, `web/src/pages/signin.test.tsx`, gate `web-e2e` |
| WEB-10 | A host code, operator's or person's, is sent once and kept nowhere: not in the page's markup, the address, the browser's storage, a log or an error. The field is uncontrolled and read only when the form is sent; it is emptied once the code is spent and when it leaves the page. | `web/src/kit/SecretField.tsx`, `web/src/pages/Setup.tsx`, `web/src/pages/Recover.tsx` | `web/src/pages/signin.test.tsx`, `web/src/pages/people.test.tsx`, gate `web-e2e` |
| WEB-12 | An invitation is read from the part of the link after `#` once, taken out of the address at once, sent once in a body, and kept only in memory: never in the markup, the address, the history or the browser's storage. The page words each refusal without saying whether the invitation or its Organization exists. | `web/src/pages/Join.tsx`, `web/src/pages/invitation.ts` | `web/src/pages/people.test.tsx`, gate `web-e2e` |
| WEB-13 | A list the server pages is read with the cursor the page before gave, never an offset, and a page that fails after the first keeps the rows already read. | `useKeyset` in `web/src/app/useKeyset.ts` | `web/src/app/lists.test.tsx`, `web/src/pages/operator/organizations.test.tsx` |
| WEB-14 | The page shows and addresses a person's Organization by the slug in the server's last answer about the session, and by no other; a session that is now another Organization's is said to the other pages of the browser. | `web/src/access/memberSession.ts`, `web/src/access/sessionStore.ts` | `web/src/pages/people.test.tsx`, `web/src/access/member.test.tsx` |
| WEB-15 | Each sign-out names what it ends; with both sessions, the frame offers to sign out of both first. After an action whose control goes away, the focus moves to its result or its refusal. | `SessionMenu` in `web/src/app/SessionMenu.tsx`, `web/src/kit/FocusHere.tsx`, `web/src/kit/Notice.tsx` | `web/src/pages/people.test.tsx`, `web/src/pages/operator/organizations.test.tsx`, gate `web-e2e` |
| WEB-16 | A search of a trail sends at most one filter, and is kept in the address: the filter and the window are read from it, so Back and a shared link return the same search. A filter the address names that the server would refuse (an id that is not a UUID, a kind that is not a kind's name), a second filter, an unknown window and a moment that is not a time are dropped, never sent; an id is sent in lower case. A kind is sent only once the trail's catalog lists it: a kind it does not list is said, not searched (when the catalog cannot be read, the server is left to refuse it). A window whose end is not after its start is refused on its field. While one filter is filled in, the others are turned off, and each says why; clearing it searches again without it. | `parseSearch`, `searchAddress` in `web/src/pages/trail/search.ts`, `SearchForm` in `web/src/pages/trail/TrailView.tsx` | `web/src/pages/trail/search.test.ts`, `web/src/pages/trail.test.tsx`, gate `web-e2e` |
| WEB-17 | A trail is read newest first with the cursor the page before gave. A search's window is fixed when the search starts: what it sends is worked out once, with its address, and every page of it, the first and each older one, sends exactly that. Each page shows the server's `settled_before`, in the reader's zone, and `searchable_from` in UTC. Every time is written to the second with its zone named, and an opened entry shows both its times in UTC too. An entry's private fields are shown as sealed, never opened. | `TrailView` and `List` in `web/src/pages/trail/TrailView.tsx`, `Time` in `web/src/kit/Time.tsx` | `web/src/pages/trail.test.tsx`, gate `web-e2e` |
| WEB-18 | After a search the person started (the form, clearing the filter, a link that narrows it, or Back), the focus moves to the results' heading once they are read, and a live region says what the search found. Opening the page leaves the focus where the frame puts it. | `TrailView` in `web/src/pages/trail/TrailView.tsx` | `web/src/pages/trail.test.tsx`, gate `web-e2e` |
| WEB-19 | The API explorer lists the operations of the contract the server answers `getContract` with, read when the page opens; the bundle holds no copy of the contract and no list of operations. It sends an operation only through `exchange`, which takes the method and address from the generated contract, and only an operation that `callable` names. | `readReference` in `web/src/pages/explorer/reference.ts`, `exchange` and `callable` in `web/src/api/http.ts`; gate `web-build` (no text of the contract's examples in the bundle) | `web/src/pages/explorer/reference.test.ts`, `web/src/pages/explorer/explorer.test.tsx`, `web/src/api/http.test.ts`, gate `web-e2e` |
| WEB-20 | The explorer sends a change only after a question that names its operation id and shows exactly what is sent: the method, the whole address with its query, the headers the page adds, the whole body, and the values still the contract's example. The question starts on Cancel, Enter on the form only asks, and closing the question sends nothing. What is sent is the request the question showed: one function builds it, and the send refuses an address that is not that request's or not the operation's template. A part of the address is escaped, and an empty or dot part is refused. A stream, a step of a passkey ceremony, an operation that sets the session's cookies, a removal (`DELETE`) and an operation whose own page asks for a name typed again are never sent from it. | `Confirm` in `web/src/pages/explorer/TryIt.tsx`, `build`, `fitsTemplate` and `whyNot` in `web/src/pages/explorer/request.ts`, `tryIt` in `web/src/pages/explorer/tryIt.ts`, `addressOf` in `web/src/api/http.ts` | `web/src/pages/explorer/explorer.test.tsx`, `web/src/pages/explorer/request.test.ts`, `web/src/pages/explorer/tryIt.test.ts`, gate `web-e2e` |
| WEB-21 | The explorer sends with the browser's session under the same rules as every call (`asSession`: step-up, an ended session, a change refused from this address); it asks for no token, and the command it shows carries no cookie or credential. | `asSession` in `web/src/access/operatorCall.ts`, `curl` in `web/src/pages/explorer/request.ts` | `web/src/pages/explorer/tryIt.test.ts`, `web/src/pages/explorer/request.test.ts`, `web/src/pages/explorer/explorer.test.tsx` |
| WEB-22 | The explorer shows each answer whole: status, request id, readable headers and body, the first 65,536 characters of a longer body with the whole as a download, and each violation of a refusal on the field it names. | `web/src/pages/explorer/Answer.tsx`, `placeViolations` in `web/src/pages/explorer/request.ts` | `web/src/pages/explorer/explorer.test.tsx`, `web/src/pages/explorer/request.test.ts` |
| WEB-23 | A production build holds no sample data and no code only the sample pages use. Sample data (the source of Projects, repositories, pipelines and the sample server) is read by a dynamic import behind a test of `VITE_SAMPLE_DATA` that is written out where it is used, so a build without the flag cannot reach it; the pages that need it are listed in `core.ts` behind the same written-out test. A build made with the flag on is refused by the gate. | the written-out tests in `web/src/pages/core.ts`, `web/src/projects/source.ts`, `web/src/repositories/source.ts`, `web/src/pipelines/source.ts`, `web/src/main.tsx`; gate `web-build` (a module under `src/sample` or a `sample.ts` in the bundle, and `VITE_SAMPLE_DATA` set) | the gate's fixtures; `web/src/sample/sample.test.tsx`, the tests of each page with the flag on and off |
| WEB-11 | An operation that answers `step_up_required` asks once for the passkey of whoever's session sent it, operator or person, in one dialog shared by every page, and is sent once more after the passkey check; closing the dialog changes nothing. A request that arrives just after a confirmation does not open a second dialog, and the session is read again after it. The passkey of one kind of account never confirms for the other: an ask for the other kind waits until the open one is answered. | `operatorCall` and `memberCall` in `web/src/access/operatorCall.ts`, `web/src/access/stepUp.ts`, `web/src/access/StepUpDialog.tsx` | `web/src/access/access.test.ts`, `web/src/access/member.test.tsx`, `web/src/pages/operator/account.test.tsx`, gate `web-e2e` |

## Components

| Component | Path | Responsibility |
|---|---|---|
| The client | `web/src/api/http.ts`, `web/src/api/problem.ts` | `call(operationId, input, signal)`: the one fetch; problem documents read into `ApiError`. |
| The generated contract | `web/src/api/contract.gen.ts` (not committed) | The schemas as types, each operation's input and result types, and each operation's method, address, parameters, answer kind, idempotency and time limit. |
| The registry | `web/src/app/define.ts`, `web/src/pages/core.ts`, `web/src/app/registry.ts` | `definePages`; the pages of the application; `navigation` and `pageAt`. |
| The frame | `web/src/app/App.tsx`, `web/src/app/Layout.tsx`, `web/src/app/shell.css` | Header, navigation, content, skip link, color choice, focus after a move. |
| The router | `web/src/app/router.ts`, `web/src/kit/Link.tsx` | The address, from the browser's history; a link moves without a reload; `useParam` gives a part `:name` of the page's address. |
| Reading and acting | `web/src/app/useRead.ts`, `web/src/app/useKeyset.ts`, `web/src/app/useAction.ts` | Loading, done or failed; a list a page at a time by cursor; a change that is busy or failed. Each is canceled when the page leaves. |
| Passkeys in the browser | `web/src/webauthn/` | `register` and `assert`: the options of the contract to the browser's credentials and back, in strict base64url without padding; each refusal of the browser as a `PasskeyError` with plain words. |
| The sessions | `web/src/access/` | The operator's session and a person's, each as the server answers it; the ceremonies of each; `operatorCall` and `memberCall`, which send the header against cross-site requests, ask for step-up and notice a session that ended; the path back after sign-in; how a refusal is worded. |
| The kit | `web/src/kit/` | Design tokens and the parts the pages use. |
| The API explorer | `web/src/pages/explorer/` | The served contract read into operations by part (`reference.ts`); the form, the request and the command made from an operation (`request.ts`); the send (`tryIt.ts`); the list, the operation's page and the answer. |
| The pages of the core | `web/src/pages/` | The pages in the table below, the Not found page and the failure page. |

| Page | Address | Reads |
|---|---|---|
| Home | `/`, signed in | A person sees their Organization; the operator sees `getHealth`, `getReadiness` and `getContract`, each with its request id. |
| Front page | `/`, for a visitor | Nothing. It says what works and, apart, what is being built. |
| Register | `/register` | Nothing: no operation registers an Organization, so it says they are opened by invitation and asks for nothing. |
| This installation | `/installation` | `getContract`: the title, version and operations of the contract the server serves. |
| API explorer | `/api-explorer` | `getContract`: every operation by part, found by its words (`?q=`). |
| An operation | `/api-explorer/:operation` | `getContract`, then the operation itself when the person sends it, with the session it needs. |
| Sign in | `/sign-in` | `startOperatorSignIn`, `finishOperatorSignIn`, then `getOperatorMe`. One button: sign in with a passkey. Then back to the checked path, or to the account. |
| Set up with a host code | `/setup` | `startOperatorSetup`, `finishOperatorSetup`, then `getOperatorMe`. Says what the operator is and how to print a code; takes the code and registers a passkey. The same page takes a recovery code. Then `listOrganizations` with a limit of one: on an installation with none, it goes on to create the first Organization and hand it over, as on Create an Organization; otherwise to the account. |
| Your account (the operator's) | `/operator/account` | `getOperatorMe`, `getInstallation`, `listOperatorPasskeys`, `listOperatorSessions`. Adds a passkey (`startOperatorPasskey`, `finishOperatorPasskey`), removes one (`removeOperatorPasskey`), ends a session (`revokeOperatorSession`), and explains recovery. |
| Installation trail | `/operator/trail` | `listInstallationTrail`, `listInstallationTrailKinds`. See [the trail pages](#the-trail-pages). |
| Organizations | `/operator/organizations` | `listOrganizations`, a page of 50 at a time by its cursor, of one state or every state; the state is kept in the address (`?state=`), so Back returns to it. |
| Create an Organization | `/operator/organizations/new` | `createOrganization` with a key for each slug, so a retry returns the same Organization; a field the server refuses is shown on that field. Then the first Owner's invitation: show and copy the link for the person who will be its Owner, first; or, behind a question that says the invitation is then used and nobody else can join, become its Owner in this browser (`startInvitation`, `finishInvitation`, then `getMemberMe`). Once the link was shown, that offer is gone. |
| An Organization | `/operator/organizations/:id` | `getOrganization`. Suspends (`suspendOrganization`) or resumes (`resumeOrganization`) for a reason; issues the first Owner's invitation again (`reissueOwnerInvitation`); shows the Owners' member ids with the host's command (`listOrganizationOwners`); begins the deletion with the slug typed again, which the server checks (`beginOrganizationDeletion`); and follows it (`getOrganizationDeletion`). A refusal because it changed meanwhile offers to read it again. |
| Sign in to an Organization | `/organization/sign-in` | `startMemberSignIn` with the slug, `finishMemberSignIn`, then `getMemberMe`. Remembers the slug on this device and offers it next time. Then back to the checked path when a person may open it, or to Home. |
| Join an Organization | `/join` | `startInvitation`, `finishInvitation`, then `getMemberMe`. The invitation is the part of the link after `#`. |
| Recover access with a host code | `/recover` | `startMemberRecovery`, `finishMemberRecovery`, then `getMemberMe`. |
| Members | `/o/:slug/members` | `listMembers`, a page of 50 at a time by its cursor. An Owner gives a member another role (`changeMemberRole`). |
| Audit trail | `/o/:slug/trail` | `listAuditTrail`, `listAuditKinds`. See [the trail pages](#the-trail-pages). |
| Your account (a person's) | `/account` | `getMemberMe`, `listMemberPasskeys`, `listMemberSessions`. Adds a passkey (`startMemberPasskey`, `finishMemberPasskey`), removes one (`removeMemberPasskey`), ends a session (`revokeMemberSession`), and explains recovery. |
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
2. When it starts, the application asks the server who is signed in (`getOperatorMe` and `getMemberMe`). A 401 means signed out. The answer is kept in memory only; the session itself is a cookie the page cannot read.
3. The frame reads the address, finds the page (or shows Not found), sets the tab's title, and moves focus to the page's heading after a move. A page that needs a session waits for it; signed out, the frame replaces the address with `/sign-in?next=` (the operator's) or `/organization/sign-in?next=` (a person's) and the path, query and fragment of the page. A visitor who asks for a page that is not for a visitor is sent to the Organization's sign-in the same way.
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

### The trail pages

The Organization's audit trail and the installation's trail are one view (`TrailView` in `web/src/pages/trail/TrailView.tsx`) given each trail's filters, its call and how its entries read. The [concept page](../../concepts/trail-pages.md) says what each answer means to a reader.

1. The page reads the query string of the address and parses it into a search (`parseSearch`): the first filter the address names, in the order of the trail's filters, and the window (`window=1h|24h|7d|30d`, or `from` and `until`, or neither for all that can be searched).
2. The form starts from that search. Filling in one filter turns the others off, each with the reason in its hint, read with it. Sending the form checks the value (an id is a UUID, sent in lower case; a kind is picked from the catalog the server lists), then moves the address to the search (`searchAddress`); nothing is sent from the form itself.
3. Each new address starts a search: what it sends is worked out then, a span counted back from that moment, and kept with the address. The list sends exactly that, with a page size of 50, and reads older pages with the cursor of the page before (`useKeyset`). A kind is sent once the catalog lists it.
4. The first page's `settled_before` and `searchable_from` are shown above the entries. Each entry is a row with a `details` element that holds every field it has; the searches it narrows to are links, so they keep the same rules.
5. A refusal is worded by its code (`Wording`): `trail_search_not_ready`, `trail_index_unavailable`, `trail_archived`, `timeout`, `invalid_cursor`, and, by trail, `not_found` (an Organization's: the role, for a Viewer, who reads no Organization's trail; otherwise not open to you) and `forbidden` (the installation's: the session was refused, since every operator's session reads it).
6. Once the results are read, a live region says what was found; after a search the person started, the focus moves to the results' heading.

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
| The served contract has an operation this build has no client for | The explorer shows it as reference only and says the page was built without it. |
| The explorer is open without the session an operation needs | The reference and the command stay; sending is replaced by a link to the matching sign-in that comes back to the operation. |

## Limits

| Limit | Value | Source |
|---|---|---|
| Time of a call | the operation's `timeout-ms` plus 2 seconds | `web/src/api/http.ts` |
| Width at which the navigation folds | 48rem | `web/src/app/shell.css` |
| Characters of an answer the explorer draws | 65,536 | `shownLimit` in `web/src/pages/explorer/Answer.tsx` |
| Levels of nested schema the explorer draws | 8 | `deepest` in `web/src/pages/explorer/SchemaView.tsx` |

## Trade-offs

**A client generated at build time.**
Rejected: a client written by hand, or one generated and committed.
Why: a written address drifts from the contract; a committed file can be edited by hand. The generator runs before every gate.
Cost: the generator reads only the parts of the schema language the contract uses, and refuses the rest.

**The explorer reads the served contract, not a copy.**
Rejected: generating the explorer's data at build time from `api/openapi.yaml`, and a third-party explorer component.
Why: the served document is the one the server checks requests against, including what a module adds; a copy can drift, and a component from elsewhere needs inline styles the policy refuses.
Cost: the page reads the contract each time it opens, and an operation newer than the build is reference only.

**Pages compiled in, never loaded at run time.**
Rejected: loading a module's pages from the server.
Why: nothing is fetched from anywhere at run time, and the bundle is checked as a whole.
Cost: a page needs a new build.

**The `yaml` package is a runtime dependency.**
Rejected: a lossy editor that writes a pipeline's file again from a model; a second parser kept only for the editor.
Why: the editor changes the text of the file in place, and the parser that keeps comments and layout is `yaml`'s document API. The build gate refuses a package in the bundle that the application does not depend on to run, so the package is declared as one.
Cost: a build with the flag on ships it (about 130 KB); a build without the flag does not, because the pages that use it are folded out (WEB-23).

## Verification

The unit tests under `web/src` hold WEB-1 to WEB-4, WEB-6 and WEB-16 to WEB-22, with every file at or above the coverage floor. The gates `web-build` and `web-e2e` hold WEB-5 and WEB-7; the browser gate also walks a search of a trail by actor, an entry opened, an older page, and each refusal of a search; and the API explorer: a search, an operation opened, a read sent, Back and a reload, a change confirmed by name and sent after step-up, a narrow screen, and the reference while signed out.

## Known limits

- The server of the repository serves the application (`-web-dir`), but the browser gate runs without a database and uses a test server that answers with the contract's examples.
- No module has pages yet; they arrive with the first module that needs them, under the same gates.
- The in-application documentation and the pages of the platform's objects are not built.
- The contract carries no safety class, so the explorer treats every operation that is not a `GET` as a change and asks before it; `listOrganizationOwners`, a `POST` that reads, is asked about too.
- No single list in the application says which operations are destructive or need a name typed again, and the contract has no safety class, so the explorer sends no `DELETE` and not `beginOrganizationDeletion`; it names the pages that send them, and the operation whose page asks for a name, in `ownPages` and `typedAgain` in `web/src/pages/explorer/request.ts`.
- The explorer reads one contract for the installation; no operation gives the contract as one Organization sees it, so the list does not hide what the caller may not send.
- Inviting a member beyond the first Owner, pending invitations, removing a member, renaming or searching Organizations, and a list of a person's Organizations (a switcher) have no operation, so no page offers them.
- `getMemberMe` names the session's Organization by its id and slug. The contract gives it no display name, so the pages show the slug.
- No operation says which permissions a member holds, only the role, so the trail page asks and words a `not_found`; a Viewer is told the role is the reason.
- The trails are read newest first only; the pages do not open private fields (`openAuditTrailEntryPrivate`) nor show one entry on a page of its own (`getAuditTrailEntry`, `getInstallationTrailEntry`), since the list holds every other field.
- A passkey has no name in the contract, so the account shows it by when it was added, when it was last used, whether it is synced and the model the authenticator states.
- No public read says whether the first operator exists, so the first-run page is reached from sign-in, and it explains that a code works only once.
