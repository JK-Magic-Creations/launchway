---
title: "Web design rules"
level: architecture
status: exists
question: "What rules does every page of the web application follow, and which of them does a gate refuse to break?"
---

# Web design rules

**Question.** What rules does every page of the web application follow, and which of them does a gate refuse to break?

**Up:** [Web application](index.md)

The rules are written once, here. A rule is worth having only if something fails when it is broken, so each one says how it is checked: a **gate** (a program that fails the build), a **test** (a unit test that runs under `web-test`), or a **checklist** (a person looks, because no program can say). A rule that only a checklist holds is marked so, and is the first to turn into a gate when a way to check it appears.

## Layout

| Id | Rule | Checked by |
|---|---|---|
| WD-1 | The page content sits on one twelve-column grid with fixed gutters, inside the content width of the frame. A page is composed from `Page`, `Grid`, `Split`, `Stack`, `Row` and `Focal` of `web/src/kit/layout.tsx`, and holds no layout of its own: a page style sheet places nothing in a grid, sets no width, no float and no section-sized margin, and a page file names no layout class. A drawing surface (the runway of the pipeline editor, the relationship map) is the one exception: it lives in a style sheet named `*.surface.css` that is on the list in `web/gates/design.ts` with its reason, and any other file of that name is refused. A page uses no inline style. | gate `web-design` (layout), kit tests |
| WD-2 | The rule of thirds is the default split. A page with a main area and a side area is two thirds and one third (8 + 4 columns). Three equal cards are thirds (4 + 4 + 4). Tiles are quarters (3) or thirds (4). A block takes 3, 4, 6, 8, 9 or 12 columns, never another width. | gate `web-design` (spans), type `Span` in `web/src/kit/Card.tsx` |
| WD-3 | A page has one purpose, and the thing it is for sits in the first two thirds of the first screen, above the fold at 1366 × 768. | page brief (WD-16), checklist |
| WD-4 | A page has at most one primary action, at the right edge of its header. | test (`web/src/pages/structure.test.tsx`) |
| WD-5 | Every page has the same header: breadcrumb where the page has a parent, one `h1`, one line that says what the page is for, then the page's actions. | test (structure) |

## Composition

| Id | Rule | Checked by |
|---|---|---|
| WD-10 | Every page has one focal point: the one thing the eye should land on first. It is the largest, highest-contrast element of the first screen, and nothing else is given the same weight. Home: what needs the person. A repository: the branch bar. A pipeline: the runway. A run: why it failed, or that it passed. A project: its health. | page brief and `Focal` (WD-16), test (structure: exactly one focal element) |
| WD-11 | The focal point sits on a thirds line of the first screen: its leading edge on the left edge of the content or on a third line, or its center on a third line (within 7 % of the content width), in the left two thirds and the upper two thirds. It is fully visible without scrolling at 1440 × 900 and 1366 × 768. The primary action sits in the top right third. Secondary information goes in the right third. Reference detail goes below the fold. An entrance (sign in, join, recover: one small form, centered on purpose) is exempt from the thirds line only. | browser gate `web-e2e` (`composition` in `web/gates/pagecheck.ts`, every routed page, fixtures that fail) |
| WD-12 | The first screen reads in an F or a Z: title and focal point at the top left, the action at the top right, then the supporting row. | checklist |
| WD-13 | A screen has at most three levels of visual weight: focal, supporting and quiet (`data-weight`). They are set by size, weight and the contrast tokens, never by extra colors. Exactly one element of the first screen has the focal weight. | `Focal`, `Card` and `StatTile` in `web/src/kit`, kit tests, browser gate `web-e2e` (composition) |
| WD-14 | Whitespace is part of the composition. Sections are separated by space from the spacing scale before lines or boxes. A card needs a reason to be a card. The first screen holds at most seven blocks (a strip of tiles counts as one). | browser gate `web-e2e` (composition) |
| WD-15 | Every page has a short written brief (WD-16), and only what answers one of its three questions is in the first screen. Numbers shown are ones a person acts on; decoration and vanity counts are out. | gate: a routed page without a brief fails `web-test` |

## Spacing, size and shape

| Id | Rule | Checked by |
|---|---|---|
| WD-20 | One spacing scale on a 4 px base, one type scale, one set of radii and shadows, all tokens in `web/src/kit/tokens.css`. | gate `web-design` |
| WD-21 | No raw length for spacing (`padding`, `margin`, `gap`), radius or shadow in any style sheet except `tokens.css`. Zero, `1px` borders and percentages are allowed. | gate `web-design` |
| WD-22 | Reading text is 45 to 90 characters wide. | checklist |
| WD-23 | A control is at least 44 × 44 px to touch. | browser gate `web-e2e` (axe target size), checklist |

## Color and meaning

| Id | Rule | Checked by |
|---|---|---|
| WD-30 | Color is a token. No hexadecimal, `rgb`, `hsl` or named color outside `tokens.css`. No inline style, no `!important`. | gates `web-design`, `web-lint` |
| WD-31 | One accent (`signal`) marks what can be acted on. Green is only for healthy or passed, red only for failed, amber only for waiting, hold or warning. | checklist |
| WD-32 | Meaning is never carried by color alone: a word or an icon goes with it. | browser gate `web-e2e` (axe), checklist |
| WD-33 | Text and controls meet the Web Content Accessibility Guidelines 2.2 contrast requirements at level AA in both themes. Dark and light are both first class. | browser gate `web-e2e` (axe, both themes) |

| WD-34 | The steps of a run are always drawn as a runway, at three sizes: a light each in a row of a list (`web/src/kit/StepStrip.tsx`), one run across its page and a pipeline down its page (`web/src/kit/Runway.tsx`). It is dark as far as the run came, and a light says each state by its drawing as well as its color. The last runs of a thing are bars (`web/src/kit/Charts.tsx`): a taller bar took longer, and one that did not pass carries a mark. Neither is ever decoration. | kit tests, checklist |
| WD-37 | The surfaces are black and neutral. Blue is only the mark at the top left, a link, the main button, the focus and a running state (with the mark of the page one is on in the sidebar). | checklist |
| WD-35 | Titles and the one large fact of a page are in the title face; all other text is in the system's face. A label is in sentence case, never in capitals, and facts beside each other are joined by commas or words, not by dots. | gate `web-build` (one font file), checklist |
| WD-36 | Paper is for a thing that is one thing: what needs the person, a log, a list to work through. What supports it stands on the page under a rule, with no box, and no box stands in a box. | checklist |

## Hierarchy and states

| Id | Rule | Checked by |
|---|---|---|
| WD-40 | One `h1` per page. Headings go in order, without skipping a level. | test (structure) |
| WD-41 | Defaults show less. Detail is behind a click: a panel, a "more", a tab. | checklist |
| WD-42 | An empty state is a title, one sentence and one action. | checklist |
| WD-43 | A region that reads data has four states: loading, value, empty, and failed with a way to try again. | test for each page that reads (`web/src/pages/**`), checklist |
| WD-44 | A number that is partial says so ("first 25", "100+"). | test for each place that caps a read |

## Words

| Id | Rule | Checked by |
|---|---|---|
| WD-50 | Plain words and U.S. spelling. The words are run, deployment, approval, Product, Project and Component. | gate `web-design` (word list in `web/gates/words.json`) |
| WD-51 | Headings and buttons are in sentence case. No marketing text in the product. | checklist |
| WD-52 | No name of another vendor's product appears in the application, except in a file that `allowedVendorNames` in `web/gates/words.json` lists with a reason: a connector's own page (a page that connects or imports from that product). Each entry is reviewed; an empty reason is refused. | gate `web-design` (word list) |

## Interaction

| Id | Rule | Checked by |
|---|---|---|
| WD-60 | Everything is reachable by keyboard, with a visible focus, in the order the page draws it: the browser gate presses Tab through every routed page and fails on a control it never reaches, a tabindex above zero, and an order that goes back up the page. | browser gate `web-e2e` (`keyboard`), tests |
| WD-61 | Whatever can be dragged can also be moved without dragging. | test (runway, `web/src/pipelines`) |
| WD-62 | A destructive action asks first, and names the thing it removes. | test for each such action |
| WD-63 | Nothing moves when data arrives: the space is reserved. Motion respects the reduced-motion setting. | checklist; CSS for the runway |
| WD-64 | The page works from 390 px wide. A form has its label above the field, its help under it, and its errors at the field in words. | browser gate `web-e2e` (every routed page, no sideways scroll at 390 px), checklist |

## Performance

| Id | Rule | Checked by |
|---|---|---|
| WD-70 | What ships stays under the numbers in `web/gates/budgets.json`, all gzipped: each script of the first load (those the page names), each script loaded later (a page or a part of one, at most 20,000 bytes), each style sheet, and the sum of every file. | gate `web-build` |
| WD-71 | A page's first reads are bounded and shared: one read serves every card that asks for it, and a list reads each row only when the row is seen. A page makes at most the number of requests that `requests` in `web/gates/budgets.json` allows while it opens: the requests the page itself causes when a person opens it from inside the app (the reads of its data and any file it loads), counted from when the page before it has finished and gone quiet, not the document, script and style sheet loaded at sign-in; measured on the build that ships against a server that answers the contract's examples (not the sample build). A list reads the runs of its first two rows when it opens and of the others once the person scrolls; Home reads the runs of at most six pipelines. | tests of `useSection` and the lists, browser gate `web-e2e` (request count of every routed page) |

## Regression

| Id | Rule | Checked by |
|---|---|---|
| WD-80 | The layout of every routed page is a text baseline, with no picture committed: for both themes at 1440 and 390 px wide, with fixture data, each landmark and each primitive of the kit with its box (rounded to the 4 px grid), the columns it fills, its weight, heading level, type size, color pair (as tokens) and contrast ratio, in `web/gates/layouts/*.json`. The gate fails on any difference beyond rounding and names each in words ("Home: card 'My recent runs' moved from column 9-12 to 7-12"). A change that was meant is a reviewed update of the files: `WEB_LAYOUTS=update sh scripts/web/gate.sh e2e` (it draws the pages, writes the files and runs nothing else). The run saves a picture of each page in each view outside the repository, for people to look at. | browser gate `web-e2e` (`web/gates/walk.ts`, `layout.ts`), fixtures that fail |
| WD-81 | Every routed page, signed in with fixture data (the entrances and the front page signed out), has no axe violation (contrast and target size included) in both themes at 390, 768 and 1440 px, and does not scroll sideways at 390 px. | browser gate `web-e2e` (`accessibility`) |

## Page briefs

**WD-16.** Beside the registry of pages, `web/src/pages/briefs.ts` holds one small typed object for every routed page: who it is for, the three questions it must answer in the first screen, its focal element (a real one: the list, the form or the card the page is for, never the heading) and its one primary action (each a selector), and what is deliberately left behind a click. The test `web/src/pages/structure.test.tsx` fails if a page of the application has no brief, if a brief has not exactly three questions, and (for the pages it renders) if the focal point or the primary action the brief names is not on the page.

## Held by a checklist

WD-3, WD-12, WD-22, WD-31, WD-41, WD-42, WD-51 and the finer points of WD-63 still need a person's eye. The thirds line of WD-11 is measured by a program and the look is judged by people: the pictures a run saves are for that.

## Verification

The gate `web-design` holds WD-1, WD-2, WD-20, WD-21, WD-30, WD-50 and WD-52, each with a fixture that proves it fails when the rule is broken. `web-build` holds WD-70 and the refusal of sample data in the server image. `web-test` holds the briefs and the structure of every page. `web-e2e` holds WD-11, WD-13, WD-14, WD-60, WD-64, WD-71, WD-80 and WD-81 on every routed page, each with a fixture that proves it fails.
