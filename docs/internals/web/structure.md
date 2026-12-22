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
| `web/src/app/` | The pages' type, check and address patterns (`define.ts`), the navigation and lookup (`registry.ts`), the router and the parts of an address (`router.ts`), reads (`useRead.ts`), lists by cursor (`useKeyset.ts`), changes (`useAction.ts`), colors (`theme.ts`), the frame (`App.tsx`, `Layout.tsx`, `SessionMenu.tsx`, `ErrorBoundary.tsx`, `shell.css`). |
| `web/src/webauthn/` | `base64url.ts` (strict, no padding), `passkeys.ts` (`register`, `assert`, `passkeysAvailable`, `PasskeyError` and its words), `ceremony.ts` (`registerWith`, `assertWith` and `Step`, for any kind of account). |
| `web/src/access/` | A session kept in memory (`sessionStore.ts`), the operator's (`session.ts`) and a person's, which names their Organization (`memberSession.ts`), the ceremonies of both (`ceremony.ts`, `useCeremony.ts`), calls with a session (`operatorCall.ts`: `operatorCall`, `memberCall`), step-up (`stepUp.ts`, `StepUpDialog.tsx`), the path back (`returnPath.ts`), the guard of a page that needs a session (`SignedInOnly.tsx`), the wording of a refusal (`Failure.tsx`) and the live region of a ceremony (`progress.tsx`). |
| `web/src/kit/` | `tokens.css`, `kit.css`, and the parts: `Button`, `Link`, `SearchField`, `SecretField`, `TextField`, `SelectField`, `ShowMore`, `FocusHere`, `PageHeader`, `EmptyState`, `ErrorState`, `Loading`, `Notice`, `Pill`, `Table`, `Dialog`, `Time`, `Icon`, `Runway` and `StepStrip` (the light of a state, and the runway at its three sizes), `Charts` (the bars of runs) and `Numbers` (the figures of a period). `fonts/` holds the title font with its license, its origin and the script that cuts it. |
| `web/src/pages/` | The pages of the core and what they read (`server.ts`, `operations.ts`); the first run (`Setup.tsx`), sign-in (`SignIn.tsx`); a person's way in (`Join.tsx`, `OrganizationSignIn.tsx`, `Recover.tsx`), with the invitation and the slug (`invitation.ts`, `slug.ts`); the operator's pages under `operator/` (`Account.tsx`, `Organizations.tsx`, `NewOrganization.tsx`, `Organization.tsx`); a person's pages under `organization/` (`Open.tsx`, `Members.tsx`, `Account.tsx`); the passkeys and sessions of either account under `account/` (`Passkeys.tsx`, `Sessions.tsx`, and `ops.ts`, the operations of each); `core.ts` defines them. |
| `web/src/front/` | What a visitor gets: the front page (`Front.tsx`, `front.css`) and `Register.tsx`, each loaded when first opened. `app/VisitorBar.tsx` is the top of a visitor's page. |
| `web/gates/` | The gate programs and their fixtures. Never bundled. |
| `web/public/icon.svg` | The icon. |

## Algorithm

**The generated contract.** `web/gates/contract.ts` reads `api/openapi.yaml` and writes three things: an interface `Schemas` with one type per schema (read-only properties, optional where the schema does not require them); an interface `Operations` with, for each operation id, its path, query and header parameters, its body and its result; and a constant `operations` with each one's method, path, parameter names, answer kind (`json`, `stream` or `none`), success status, idempotency and time limit. It refuses a schema keyword or type it does not know, an object with properties that does not set `additionalProperties: false`, and an operation id used twice.

**A call.** `call(id, input, signal)` fills the path's parameters (escaped), adds the query, sets `Accept`, adds an idempotency key when the operation takes one and the caller gave none, and sends the body as JSON. The signal is the caller's, joined with a time limit. A caller's abort is passed through unchanged; the time limit becomes `timeout`; any other failure to fetch becomes `no_answer`. A success status returns `{ data, requestId }`; any other status returns the problem as an `ApiError`.

**A read.** `useRead(load)` starts `load` with a fresh signal when the component appears and aborts it when it leaves. Its state is `loading`, `done` with the value, or `failed` with an `ApiError`. Any other error is thrown again while drawing, so the error boundary shows the failure page. To read again, a page gives the reading component a new `key`.

**The session.** `sessionStore.ts` keeps one session in memory, and `session.ts` (the operator's, from `getOperatorMe`) and `memberSession.ts` (a person's, from `getMemberMe`, on the channel `launchway.member-session`) are two of them; what follows holds for each. The operator's keeps one value in memory: `unknown`, `signed-in` with the answer of `getOperatorMe`, `signed-out` with why (`not_yet`, `ended`, `signed_out`), or `failed`. `App` reads it once when it starts; `useSession` follows it. `ended()` is called by `operatorCall` (or `memberCall`, for a person's) on a 401 to a read that is not `step_up_required`, and `SignedInOnly` then replaces the address with the matching sign-in page and the path back. The server answers a change it refuses as forged with the same 401, so a 401 to a change reads the session once more: signed out ends it as above; still signed in throws `RefusedHere`, which `Failure` words as a change refused from this address, and the session stays. The sign-in page sends nobody anywhere on a 401, so neither can loop. A change of signed-in-ness is posted on the `BroadcastChannel` `launchway.session`; `watchSession`, started by `App`, reads the session again when another page posts, when the page becomes visible, and when the browser shows it again from its cache.

**The slug of a person's Organization.** `getMemberMe` names the Organization by its id and slug, so the session itself says which Organization every page is for and no page asks the person to type it. `useOrganizationSlug` reads it from `memberSession`; it is null only when no person is signed in. A page of an Organization whose address names another slug says it is not the person's and asks the server nothing. The one place a slug is typed is the sign-in page, which keeps the last one used on this device (not a secret) and offers it. A session store says to the other pages of the browser when its session is someone else's now (`identity`), as it does for a sign-in or sign-out. A page of a person that is open when that happens is drawn anew (`SignedInOnly` and Home are keyed by the member, a card's shared read by the member too, and the explorer withdraws a question it asked), and an answer about the session that arrives after a newer one, or after this page signed out, is dropped.

**An address with parts.** A page's address may hold parts `:name`, as `/o/:slug/members`. `pageAt` prefers an address written in full to a pattern, so `/operator/organizations/new` is never read as an id. `useParam(name)` gives the part, decoded; a page whose address has no such part throws.

**A list by cursor.** `useKeyset(load)` reads the first page when the list appears and the next one when asked, with the cursor the page before gave. The rows are kept with the reader that read them: when the reader changes, as when a filter does, the rows and cursor of the old one are neither shown nor continued. A failure of the first page replaces the list; a failure of a next page is shown under the rows read. To read from the start again, the caller draws the list anew with another key, as after a role is given or another state chosen.

**Step-up.** `askStepUp(signal, who)` opens one dialog for every request of that kind of account waiting on it, with the ceremony of whoever's session sent the request; an ask for the other kind waits until it is answered, then opens its own.

**Focus after an action.** An action whose control goes away puts its result in a `FocusHere` region or a `Notice` given `focus`, which take the focus when they appear, so the keyboard goes on from there and a screen reader reads it. A confirmation counts for ten seconds, so a request that was on its way when the operator confirmed is sent again without a second dialog. After the confirmation the session is read again (its time of the last passkey changed); a second `step_up_required` for the same request is its answer, worded as a confirmation that did not count.

**A secret field.** `SecretField` is an uncontrolled input: the page reads it through a handle when it sends, so the value is never in React's state nor in the markup's `value` attribute. The handle empties it; it is emptied when the field leaves the page. The first-run page empties it once the code is spent (after the registration finished, or failed at its finish).

**A ceremony.** `register(options, signal)` and `assert(options, signal)` turn the contract's options into the browser's (base64url to bytes), call `navigator.credentials`, and turn the answer back. A refusal of the browser becomes a `PasskeyError`: `AbortError` is `cancelled`; `NotAllowedError` is `timed_out` when the time of the options passed and `not_allowed` otherwise; `InvalidStateError` while registering is `already_registered`; `NotSupportedError` and `ConstraintError` are `no_authenticator`; `SecurityError` is `wrong_address`. An assertion without the user handle is `no_user_handle`, because the server needs it to find the passkey's account. The message of the browser is never shown. `registerWith` and `assertWith` run start, the authenticator, and finish, and call `step` as each begins.

**Step-up.** `operatorCall(id, input, signal)` is `call` for an operation of the session. On `step_up_required` it calls `askStepUp`, which opens the one `StepUpDialog` of the frame (a second ask while one is open shares it), and sends the call again once if the operator confirmed. Closing the dialog throws `StepUpDeclined`.

**Moving.** `Link` is a real link; a plain click calls `history.pushState` and sends the event `launchway:navigate`. `usePath` follows that event and `popstate`. `App` finds the page, sets `document.title` to `TITLE · Launchway`, and after a move focuses the page's first heading (whose `tabIndex` is -1).

## Constants

| Constant | Value | Where |
|---|---|---|
| Grace added to an operation's time limit | 2000 ms | `graceMs` in `web/src/api/http.ts` |
| Storage key of the color choice | `launchway.theme` | `web/src/app/theme.ts` |
| Navigation event | `launchway:navigate` | `web/src/kit/Link.tsx` |
| Longest path back after sign-in | 2048 characters | `web/src/access/returnPath.ts` |
| Longest host code the field takes | 80 characters | `web/src/pages/Setup.tsx`, `web/src/pages/Recover.tsx` |
| Organizations and members on a page of a list | 50 | `web/src/pages/operator/Organizations.tsx`, `web/src/pages/organization/Members.tsx` |
| Form of an invitation | `lwi_` and 86 characters of base64url | `web/src/pages/invitation.ts` |
| Form of a slug | lower-case words joined by single dashes, starting with a letter, at most 40 | `web/src/pages/slug.ts` |

## Errors

`ApiError` has `kind`, `status`, `code`, `detail`, `requestId`, `violations` and `retryAfter`. `ErrorState` shows the kind in words, the detail, each violation with its field, when to try again, and the request id in a code element. `Failure` takes a `Wording` (an error code of the catalog to a title and advice) so a page can say what a code means there; the generated `ErrorCode` type keeps the codes those of the catalog. A `PasskeyError` or `StepUpDeclined` is shown in its own plain words.

## Tests

Each file of `web/src` has its tests beside it (`*.test.ts`, `*.test.tsx`), run by `web-test` in a simulated document. The fetch is replaced in the tests that read (`web/src/api/testing.server.ts`), and the browser's credentials in the tests of ceremonies (`web/src/webauthn/testing.passkeys.ts`); files named `testing.*` are for tests only, and nothing else in `web/src` stands in for the server.
