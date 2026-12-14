---
title: "API explorer"
level: concepts
status: in-development
branch: explorer1
question: "How does a person read every operation of an installation and try one from the browser?"
---

# API explorer

**Question.** How does a person read every operation of an installation and try one from the browser?

**Up:** [Concepts](index.md)  
**Down:** [Web application](../architecture/web/index.md) · [Using the API explorer](../reference/api-explorer.md)

The **API explorer** is the page of the [web application](web-app.md) that reads the [contract](api.md) the server serves and shows every operation in it. Each operation has its own address, with what it takes, what it answers, who may send it and what it needs. A form on that page sends the operation with the session of the browser, and shows the whole answer and the same request as a command.

## The problem it solves

A person who writes a script against the API needs the exact address, parameters and body of an operation, and needs to see what the server answers. A reference that is a copy of the contract drifts from the server it describes: an operation a module adds is missing, or one that changed shows its old body. A try-it page that asks for a token teaches people to paste credentials into a web page. A change sent by accident from a page that only meant to read is a change made in the person's name.

## The model

- The page reads the contract from the server when it opens (`getContract`, the document at `/v1/openapi.json`). The application holds no copy of it, so the list is the operations this installation's server offers.
- Operations are grouped by their part (the contract's tag) and found by the words of their name, address, part or permission. The words and the operation are kept in the address.
- An operation is sent with the session the browser already holds: the operator's or a person's in an Organization. The page never asks for a token and keeps none.
- A read is sent at once. A change is sent only after a question that names the operation and shows exactly what will be sent, starting on Cancel; one that needs a recent passkey goes through the same passkey check as every other page.
- A stream, a step of a passkey ceremony, an operation that starts or ends the browser's session, a removal, and an operation whose own page asks for a name typed again are shown as reference only, with the reason and, for the last two, a link to the page that sends them.

## Guarantees

| Guarantee | Meaning | Held by |
|---|---|---|
| The operations shown are those of the contract the server serves. | No list is built into the page; an operation a module adds appears without a new build of the page. | [WEB-19](../architecture/web/index.md#invariants) |
| A change is sent only after the person confirms it by name, having seen what it sends. | Closing the question sends nothing; the request sent is the one the question showed. | [WEB-20](../architecture/web/index.md#invariants) |
| The page holds no credential. | The request goes with the browser's cookie and the header against forged requests; the command shown carries no credential. | [WEB-21](../architecture/web/index.md#invariants) |
| A refusal is shown as the server gave it. | The status, the request id, the problem, and each violation on the field it names. | [WEB-22](../architecture/web/index.md#invariants) |

## How it fits

```mermaid
%% alt: The explorer reads the contract from the server, then sends one operation with the browser's session through the same client as every page.
sequenceDiagram
  participant E as explorer page
  participant C as client (exchange)
  participant S as server
  E->>C: getContract
  C->>S: GET /v1/openapi.json
  S-->>E: the contract this server serves
  E->>C: operation id, parameters, body
  C->>S: same origin, session cookie, X-Launchway-CSRF on a change
  S-->>E: status, headers, body, request id
```

*Figure: the explorer never names an address of its own; both requests go through the client that every page uses.*

## What it is not

- It does not decide who may send what. The server does; the page says what the contract asks for and shows the server's answer.
- It is not the public reference of the documentation site, which has no server to send to.
- It does not run a passkey ceremony or open a stream; the pages that run them do.

## Go deeper

- Architecture: [web application](../architecture/web/index.md).
- Reference: [using the API explorer](../reference/api-explorer.md), [API contract](../reference/api-contract.md).
