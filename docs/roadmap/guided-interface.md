# The guided interface

<p class="rm-crumbs"><a href="../roadmap.html">Roadmap</a> › Areas › Guided interface · <a href="../roadmap-list.html">as a list</a></p>

An interface a complete beginner can use, that also keeps every detail an engineer needs. <!-- roadmap-status --> **Status.** As of 28 November 2026, 26 milestone items name this page: 10 available, 3 in progress and 13 planned (what is already in the Available today list is counted there). <!-- /roadmap-status --> **In short:** guided setup wizards, Home, the delivery path and decision cards that read on a phone are available today (see the [demo](../demo.md)); the rest below is in progress or planned in [Milestone 1](milestone-1.md#g-a-guided-interface-a-complete-beginner-can-use).

## Follow a change on its delivery path {#follow-a-change-on-its-launch-line}

```mermaid
flowchart TD
  I["Idea<br/>work item"] --> R["Review"]
  R --> T["Build and test"]
  T --> P["Package"]
  P --> D["Test environment"]
  D --> S["Staging"]
  S --> Pr["Production"]
  Pr --> H["Verified healthy"]
```

Each station is a place the change has to pass. Choose a station and its evidence opens beneath the line: the review, the tests, the image and its contents, the place and its health, or a decision card.

## Overview, focus, detail

```mermaid
flowchart TD
  O["Overview<br/>what is going on, problems first"] --> F["Focus<br/>one thing, one sentence, one action"]
  F --> Dt["Detail<br/>everything for engineers"]
  Dt -.->|"links in context"| O
```

Every topic uses the same three levels, and each page answers one question. Pages link to each other where the question lives: a toggle links to its application and its change, an alert to the timeline, an image to where it runs.

## Home

Home is a page of widgets: what needs you, Flights in the air, Clearances waiting, delivery measures and more, with a shared layout and your own on top (see [the Home guide](../guide/home-page.md)). It is built and available today; the same widgets appear on each Project.

## Design previews

These are static pictures of the design with sample data. They show the direction, not a released product.

![Design preview: one change on its delivery path, with everything connected to it](../images/roadmap/design-preview-journey.png)

*Design preview: the journey of one change.*

![Design preview: a rollout at 25 percent with checks and controls](../images/roadmap/design-preview-rollout.png)

*Design preview: a rollout in progress.*

## Principles

- Six plainly named sections. Anything switched off is not shown.
- Every task is a wizard of a few short screens that says what each is for.
- No page tells you to edit a file.
- No capability is lost when a screen is redesigned: screens and widgets may change, and what you could do stays possible.

Go back to the [Roadmap](../public/roadmap.html).
