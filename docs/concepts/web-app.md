# Web application

<Status s="building" />

The web application is the browser interface to Launchway. It is a single-page application written in TypeScript with React, built with Vite. Today it covers the Home dashboard, Projects, repository pages and pull requests. It runs against **preview data**: a stand-in server inside the page that serves seeded, made-up repositories. The code is on a branch and is not on the main branch yet.

## What it is

The interface has three parts.

- **Home**, a dashboard made of cards. Each card answers one question, such as "Which pull requests need attention?". A person arranges the cards, and each role starts from its own default arrangement.
- **Projects and repositories.** A Project is a folder of repositories. A repository has an overview and pages for code, commits, branches, tags, search and compare, plus settings.
- **Pull requests.** A list per repository, a form to open one, and a page to read and decide one: conversation, commits, changed files, reviews and merge.

Areas that depend on parts of the platform that do not exist yet are marked **Coming later**. They state what they will hold and show no numbers.

## Why it exists

A platform for delivering software is used mostly through its screens. Building them against a stand-in lets the interface be designed, tested and reviewed before the server behind it exists, and it keeps the interface honest: a screen can only show what the data layer it calls actually provides.

## Guarantees

- **No invented numbers.** A card or page for an unbuilt area shows a "Coming later" sentence instead of a figure. Tests assert this for the dashboard cards and for the page list.
- **Preview data is always marked.** While the preview server is on, every page shows the marker "Preview data: not connected to a server".
- **Deny by default for unbuilt pages.** A route is treated as unbuilt unless its pattern is on an explicit allow list.
- **Accessibility is scanned.** Every routed page is drawn whole, in the light and the dark theme, and scanned with axe-core. Any finding fails the test run.
- **Nothing loads from another site.** Fonts are bundled with the application.

## Overview

```mermaid
%% alt: Screens call small API modules, which call fetch. In the preview, a router in the page answers from an in-memory Git host; the same fetch calls go to a server's /api/v1 otherwise.
flowchart LR
  S["Screens<br/>(Home, Projects,<br/>repositories, pull requests)"] --> A["API modules<br/>(*Api.ts, call)"]
  A --> F["fetch /api/v1/..."]
  F -->|"preview on"| P["Preview router<br/>in the page"]
  P --> G["In-memory<br/>Git host"]
  F -->|"preview off"| R["A server<br/>at the same origin"]
```

*Figure: Screens never talk to the preview data directly. They go through API modules and `fetch`; the preview intercepts the calls it knows.*

## Go deeper

- [Architecture of the web application](../architecture/web-app.md): layers, the load sequence, the dashboard model, failure behavior and design decisions.
- [Internals of the web application](../internals/web-app.md): directory map, catalog schema, preview handlers, routes, tests and checks.
- Related areas: [data layer](data-layer.md), [multi-tenancy](tenancy.md), [job queue](job-queue.md), [quality gates](quality-gates.md), [expression language](expressions.md).
- Terms are defined in the [glossary](../glossary.md).
