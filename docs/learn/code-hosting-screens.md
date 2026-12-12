# 8. The code-hosting screens

<Status s="building" />

<p class="reading-time">About 4 minutes</p>

This is the part people will actually see. It is **being built now**. The screens are a **port** (brought across from the earlier version of Launchway), and they run on **seeded** (pre-filled with example) made-up data, supplied by a stand-in **back end** (the hidden part that stores information and answers the screens), so that they can be looked at before the real server exists.

## The idea

Writing a program is like writing a long book with many authors. Authors need a shared place for the manuscript. They need a history of every edit. They need a way to try out a new chapter without ruining the main text. And they need an editor to read each new chapter before it is added.

Code hosting is that shared place. Here is the vocabulary, in book terms:

| Code word | In everyday terms |
|---|---|
| **Repository** | The whole book, with all its pages and its full history. |
| **Commit** | One saved edit, with a note on who made it and why. Like a dated entry in a log. |
| **Branch** | A private copy of the book where an author tries out changes. The main text is not touched. |
| **Pull request** | A request to add a branch's changes to the main text. It asks a second reviewer to read the change first. |
| **Review** | A colleague reads the change, leaves comments, and approves it or asks for more work. |
| **Merge** | Adding the approved changes to the main text. |

```mermaid
%% alt: A repository holds the main text. An author makes a branch, saves commits on it, and opens a pull request. Colleagues review it and comment. If it is approved, it is merged into the main text.
flowchart LR
  M["Repository:<br/>the main text"] --> B["Author makes<br/>a branch"]
  B --> C["Author saves<br/>commits"]
  C --> P["Author opens<br/>a pull request"]
  P --> R["A second reviewer<br/>comments"]
  R -->|"approved"| G["Merge into<br/>the main text"]
  R -->|"changes wanted"| C
  G --> M
```

## Why it matters

Without a shared, reviewed place, two authors overwrite each other's work. Nobody can tell who changed a line, or why. A mistake gets into the main text unnoticed. With review, a second pair of eyes sees every change before it counts.

## How it works

**A port of the earlier web application.** The screens are a port of the web application of the earlier version of Launchway. They are being brought across whole, area by area, with the names updated. Nothing is dropped silently: a written port list says, for each area, whether it is ported as it was, ported with changes, or not done yet.

**Screens on made-up data.** There is no real server yet. The screens run on **preview data**: a stand-in back end inside the page supplies seeded, made-up repositories, branches, commits and pull requests. It answers the same requests a real server would be asked. A permanent "Preview data" marker on every page says so.

**Many small agreements.** The screens ask for information through a set of small modules, one for each kind of thing (repositories, pull requests, the home page and so on). The stand-in answers the same requests that the screens make. Whether a real server will answer them the same way is not yet tested, because there is no real server.

**What you will see.** The screens now include:

- A **home page of cards**. A card is a small panel that answers one question. You can customize the cards, and each role starts with its own default set.
- **Projects**, which are folders of repositories.
- **Repository pages**: overview, code, commits, branches, tags, search, compare and settings.
- **Pull requests**: a list, a form to open a new one, and a page to view one.

**Not everything is there.** Areas that are not built yet are marked "Coming later". They never show invented numbers.

**Made for everyone.** The interface is dark by default with a light option. It is meant to work from the keyboard alone, and on a phone. Fonts are bundled, so a page loads nothing from other sites.

## How we know it works

- **Tests of small pieces** check each part of a screen on its own.
- **Accessibility tests** check that people who cannot use a mouse, or cannot see well, can still use the screens: with a keyboard, with a program that reads the screen aloud, and with readable colors.
- **A walk-through test** visits the main pages and buttons in a real browser.

## For engineers

- The screens are written in TypeScript with React. The web app is on a branch in review, not on the main branch. Its own README explains how to run it, and its port list records what is done.
- The branch carries a file of lint suppressions: the code does not yet pass every lint rule.
- [The gates](../gates.md) applies to the web code as it is merged.
- [Status](../start/status.md) tracks this part.

::: tip Words we use
- **Repository**: a project's whole body of code, with its full history.
- **Commit**: one saved change, with a note about who and why.
- **Branch**: a separate line of work that does not touch the main text.
- **Pull request**: a request to add a branch's changes, so a second reviewer can review them.
- **Review**: reading a change and giving feedback.
- **Merge**: adding approved changes to the main text.
- **Card**: a small panel on the home page that answers one question.
- **Preview data**: made-up information supplied by a stand-in inside the page, because there is no real server yet.
- **Port**: bringing something across from an earlier version, instead of writing it again from nothing.
- **Back end**: the part that stores information and answers the screens' requests. The screens are the front end.
- **Seeded**: filled in at the start with example information.
:::

Next: [9. How we build](how-we-build.md).
