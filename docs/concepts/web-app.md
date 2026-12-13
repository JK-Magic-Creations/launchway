---
title: "Web application"
level: concepts
status: in-development
branch: web0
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

- A **page** has an address, a title, a rule for who may open it, and a place in the navigation if it has one. The core has its pages; a module adds its own pages when the application is built.
- Who may open a page is the server's answer, never the page's guess. Until the API reports a caller's permissions, the application shows only public pages.
- Every call to the server goes through one client generated from the API contract. An answer the server refuses becomes an error the page shows, with the request id that finds the request in the server's log.
- The application is shaped as a frame: a header, the navigation, and the content of the page. It has light and dark colors, works on a narrow screen, and every part of it can be reached by keyboard and read by a screen reader.

Today the application has a home page that shows the server's health, readiness and contract; a page that lists the operations of this installation; a sign-in page that says sign-in is not offered yet; a page for an unknown address; and a page shown in place of a page that failed.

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

- It does not sign anyone in: the platform has no sign-in yet.
- It does not decide who may see what. That is the server's answer, and the server does not give it yet.
- The server of the repository does not serve the application yet.

## Go deeper

- Architecture: [web application](../architecture/web/index.md), [web security](../architecture/web/security.md).
- Internals: [web structure](../internals/web/structure.md).
- Development: [add a web page](../development/add-a-web-page.md), [web gates](../development/gates/web-gates.md).
