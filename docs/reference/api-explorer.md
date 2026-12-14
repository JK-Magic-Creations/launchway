---
title: "Using the API explorer"
level: reference
status: in-development
branch: explorer1
question: "Which addresses, controls, states and contract members make up the API explorer?"
---

# Using the API explorer

**Question.** Which addresses, controls, states and contract members make up the API explorer?

**Up:** [API explorer](../concepts/api-explorer.md)

The tables list what a person meets in the API explorer and what the page reads from the contract, each with the file that holds it.

## Addresses

| Address | Shows | Source |
|---|---|---|
| `/api-explorer` | Every operation of the served contract, by part, with the count shown. In the navigation as API explorer. | `web/src/pages/explorer/Explorer.tsx` |
| `/api-explorer/:operation` | One operation by its id: its facts, parameters, request body, answers and the try-it form. An id the contract does not have shows No such operation. | `web/src/pages/explorer/OperationPage.tsx` |
| `/api-explorer?q=words` | The operations whose id, summary, method, address, part or permission hold every word, in any case. Typing replaces the address, so Back and a reload keep the search. | `matches` in `web/src/pages/explorer/reference.ts` |

## Controls

| Control | What it does | Source |
|---|---|---|
| Cancel | Closes the question before a change; nothing is sent. The question opens with the focus on it, so Enter closes it; Escape does the same. | `web/src/pages/explorer/TryIt.tsx` |
| Copy the command | Copies the request as a `curl` command, with no credential, and says whether the browser let it. | `web/src/pages/explorer/TryIt.tsx` |
| Example, Fill in the example | Fills the fields of the body from the example the contract names; the first example fills them when the page opens. | `prefill` in `web/src/pages/explorer/request.ts` |
| Find an operation | Searches the list; see the address `?q=`. | `web/src/pages/explorer/Explorer.tsx` |
| Send `operationId` | Sends a change, from the question that names it. The question shows the method, the whole address with its query, the headers the page adds, the whole body in a box that scrolls, and the fields whose value is still the contract's example. | `web/src/pages/explorer/TryIt.tsx` |
| Send the request | Sends a read at once; for a change, asks first, as Enter in a field does. Shown only when the browser holds the session the operation needs. | `web/src/pages/explorer/TryIt.tsx` |

## Fields

| Field | Made from | Sent as | Source |
|---|---|---|---|
| A member of the body that is an object or an array | Its schema | JSON, parsed before sending; text that is not JSON is refused on the field | `fieldsOf`, `build` in `web/src/pages/explorer/request.ts` |
| A member of the body with a closed list, or a truth | Its `enum`, or `true` and `false` | The value chosen; Leave it out sends none | same |
| A member of the body that is a number | Its schema | A number when typed as one, otherwise the text, for the server to refuse | same |
| A parameter in the address | The operation's `path` parameter | Escaped into its own part of the address, so a slash, a question mark, a hash or a percent sign stays inside it; an empty one, and `.`, `..` or their escaped forms, are refused before sending, and a send whose address is not the operation's template is refused | same |
| A parameter in the query or a header | The operation's parameter | Left out when empty | same |
| `organization` in the address of a person's operation | The slug of the Organization this browser is signed in to, when the page knows it, else the contract's example | As typed | `web/src/pages/explorer/TryIt.tsx` |
| `X-Launchway-CSRF` | Never a field | `1` on every change sent with a session | `build` in `web/src/pages/explorer/request.ts` |

## States

| State | What the page shows | Source |
|---|---|---|
| A refusal with violations (400, 422) | Each violation on the field its pointer or parameter name names; the rest listed under the problem | `placeViolations` in `web/src/pages/explorer/request.ts` |
| An answer longer than 65,536 characters | The first 65,536 characters, and a link that downloads the whole answer | `shownLimit` in `web/src/pages/explorer/Answer.tsx` |
| Any answer | The status with the contract's words for it, the request id, the headers the browser lets the page read and the body | `web/src/pages/explorer/Answer.tsx` |
| No answer, or the time limit passed | The server did not answer, or took too long; no status | `exchange` in `web/src/api/http.ts` |
| Refused with 403 | You may not do this, with the permission the operation needs | `web/src/pages/explorer/Answer.tsx` |
| Signed out of the session the operation needs | The reference and the command; a link to the matching sign-in that comes back to the operation | `web/src/pages/explorer/TryIt.tsx` |
| The passkey check closed | Nothing was changed, with the server's answer that asked for it | `web/src/access/Failure.tsx` |
| The person's role does not hold the permission | A warning before sending; the server still judges | `web/src/pages/explorer/TryIt.tsx` |
| Who is signed in could not be read | The form can send; the server judges | `web/src/pages/explorer/TryIt.tsx` |

## Reference only

| Operation | Why the explorer does not send it | Source |
|---|---|---|
| An operation this build of the page has no client for | The page sends only operations of the contract it was built from | `callable` in `web/src/api/http.ts` |
| An operation that needs a credential other than a session | The page sends with the browser's session only | `whyNot` in `web/src/pages/explorer/request.ts` |
| A step of a passkey ceremony, or one that sets the session's cookies (`x-launchway-ceremony`, `x-launchway-sets-cookies`) | Sent from here, it would change the session the explorer itself uses | same |
| A stream (`x-launchway-stream`) | The explorer sends one request and shows one answer | same |
| A removal (`DELETE`) | The contract has no safety class yet; the explorer does not make a removal easier than the page that shows what it removes, so it links to that page | `whyNot`, `realPage` in `web/src/pages/explorer/request.ts` |
| `beginOrganizationDeletion` | Its own page sends it only with the Organization's slug typed again; the explorer links to that page | same |

## Contract members read

| Member | Used for | Source |
|---|---|---|
| `examples`, `example` | The named examples of a body and an answer, and the first value of a field | `web/src/pages/explorer/reference.ts` |
| `tags` | The parts, in the order the document lists them, with their descriptions | same |
| `x-launchway-auth`, `x-launchway-credential`, `x-launchway-scope` | Whose session sends the operation | same |
| `x-launchway-ceremony`, `x-launchway-sets-cookies`, `x-launchway-stream` | Reference only | same |
| `x-launchway-error-codes` | The refusals the operation names | same |
| `x-launchway-idempotency` | What sending it again does | same |
| `x-launchway-permission`, `x-launchway-permissions` | The permission, its description and the roles that hold it | same |
| `x-launchway-step-up` | The passkey check the operation needs | same |

## Constants

| Constant | Value | Source |
|---|---|---|
| `deepest` | 8 levels of nested schema drawn | `web/src/pages/explorer/SchemaView.tsx` |
| `shownLimit` | 65,536 characters of an answer drawn | `web/src/pages/explorer/Answer.tsx` |
