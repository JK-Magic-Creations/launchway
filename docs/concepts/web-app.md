---
title: "Web application"
level: concepts
status: in-development
branch: web-gates
question: "What does the web application show, and what can code in the page do?"
---

# Web application

**Question.** What does the web application show, and what can code in the page do?

**Up:** [Concepts](index.md)  
**Down:** [Web application](../architecture/web/index.md) · [Web security](../architecture/web/security.md)

The **web application** is the browser interface of the platform. It is a single-page application of eleven areas: home, projects, work, pipelines, images, deployments, traffic, changes, activity, library and settings. It is built to static files and talks to a server over HTTP.

## What it is for

A person who runs software delivery needs one place to see what needs a decision, what is running, what failed and what changed, and to act on it. The same screens show text that comes from outside the platform: names of repositories, output of pipelines, reports a pipeline produced and a terminal into a workload. The application must show all of it and must not let any of it run in the page.

## The model

- A page belongs to one of the eleven areas. A page that is not built opens a page that says so.
- A **card** is a unit of the home dashboard. It reads its data through one typed function and shows it, or says that the read failed.
- Text from outside becomes HTML only through one sanitizer. A terminal and a report each run in a frame with an opaque origin: no cookies, no storage and no access to the page.
- Until a server is connected, a preview server inside the page answers every call with fixed data.

```mermaid
%% alt: The browser holds the page and two kinds of frame; the frames have opaque origins and only the page has the page's origin.
flowchart LR
  B["browser"] -- "loads static files" --> W["page"]
  W -- "one typed function per card" --> S["server, or the preview server in the page"]
  S -- "text from outside" --> Z["one sanitizer"]
  Z -- "safe HTML" --> W
  W -- "message channel, opaque origin, no network" --> T["terminal frame"]
  W -- "sandbox, opaque origin" --> R["report frame"]
```

*Figure: text from outside reaches the page only through the sanitizer; the two frames are the places content from outside runs, each with an opaque origin.*

## Guarantees

| Guarantee | Condition | Held by |
|---|---|---|
| Content from outside cannot run in the page. Text that becomes HTML passes one sanitizer, and the page's content security policy refuses inline script, inline style and other origins. | The policy is served only by the server of the browser tests. No server of the platform sends it, so the sanitizer is the guarantee in a deployment. | [Web security invariants](../architecture/web/security.md#invariants) |
| A terminal or report from outside runs with an opaque origin, no cookies and no storage. | Holds for the frames the application creates. | [Web security invariants](../architecture/web/security.md#invariants) |
| The terminal frame cannot connect anywhere. It talks to the page through one message channel, and messages that do not match the contract are dropped. | The no-network rule comes from the terminal policy, which only the browser-test server serves. | [Web security invariants](../architecture/web/security.md#invariants) |
| A card never shows data read for another context, and says so when a read fails. | None. | [Web invariants](../architecture/web/index.md#invariants) |
| A page that is not built says so, and a card that is not built reads nothing. | None. | [Web invariants](../architecture/web/index.md#invariants) |
| Every route has no accessibility violation at level A or AA that the automated check reports, and can be reached and left by keyboard. | Every route except the Learn routes (the in-app documentation) when the documentation is not built. Automated checks do not find every violation. | [Web invariants](../architecture/web/index.md#invariants) |

## What it does not do

- It is not connected to [the API](api.md). Its calls are answered by the preview server in the page.
- It does not decide who may see what. Which cards and areas appear for a role is a preview of what a server will say.
- It does not hold the security policy on a server; see the condition above.

## Go deeper

- Architecture: [web application](../architecture/web/index.md), [web security](../architecture/web/security.md).
- Internals: [web structure](../internals/web/structure.md).
