---
title: "Web application"
level: concepts
status: exists
question: "What does the web application show, and what can code in the page do?"
---

# Web application

**Question.** What does the web application show, and what can code in the page do?

**Up:** [Concepts](index.md)  
**Down:** [Web application](../architecture/web/index.md) · [Web security](../architecture/web/security.md)

The **web application** is the browser interface of the platform. It is a single-page application, built to static files, that talks to the server of its own installation over [the API](api.md) and to nothing else.

## What it is for

A person who runs software delivery needs one place to see the state of the platform and act on it. Every page shows what the server answers, and says so when the server does not answer or refuses. A page never shows data the server did not send.

## The model

- A **page** has an address, a title, and a place in the navigation if it has one. The pages are compiled into the application; pages of modules will be compiled in the same way.
- A page is open to anyone, or it is the **operator's**: the operator is the person who runs the installation, signs in with a passkey, and belongs to no Organization. An operator's page is shown only to a signed-in operator; anyone else is taken to sign in and brought back after. The operator's pages sit in their own part of the navigation, apart from the pages of an Organization that will come.
- Every call to the server goes through one client generated from the API contract. An answer the server refuses becomes an error the page shows, with the request id that finds the request in the server's log.
- The application is shaped as a frame: a header, the navigation, and the content of the page. It has light and dark colors, works on a narrow screen, and every part of it can be reached by keyboard and read by a screen reader.

Today the application has a home page that shows the server's health, readiness and contract; a page that lists the operations of this installation; the operator's first run with a code from the host, sign-in with a passkey, and account (passkeys, sessions, and the way back in); a page for an unknown address; and a page shown in place of a page that failed. See [The operator's first run and account](../development/operator-account.md).

```mermaid
%% alt: The browser loads the static files and calls the server's API through one generated client; nothing else is reached.
flowchart LR
  B["browser"] -- "loads static files" --> W["page"]
  W -- "one generated client" --> S["server of the installation"]
  S -- "answer, or a problem with a request id" --> W
```

*Figure: the page reaches only the origin it came from.*

## Guarantees

| Guarantee | Condition | Held by |
|---|---|---|
| The page loads code, styles and images only from its own origin, runs no inline script or style and calls no other origin. | Holds when the server sends the content security policy; the server of the repository does not serve the application yet. | [Web security invariants](../architecture/web/security.md#invariants) |
| A page shows only what the server answered; the bundle holds no invented data. | None. | [Web invariants](../architecture/web/index.md#invariants) |
| An error shows what went wrong in words, and the request id when the server gave one. | None. | [Web invariants](../architecture/web/index.md#invariants) |
| Every page has no accessibility violation that the automated check finds at level A or AA, and can be used by keyboard. | Automated checks do not find every violation. | [Web invariants](../architecture/web/index.md#invariants) |

## What it does not do

- It signs in only the operator; people's sign-in is not built yet.
- It does not decide who may do what. That is the server's answer; the page only asks and shows it.
- The server of the repository does not serve the application yet.

## Go deeper

- Architecture: [web application](../architecture/web/index.md), [web security](../architecture/web/security.md).
- Internals: [web structure](../internals/web/structure.md).
- Development: [add a web page](../development/add-a-web-page.md), [web gates](../development/gates/web-gates.md).
