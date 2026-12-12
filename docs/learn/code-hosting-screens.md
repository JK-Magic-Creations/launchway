# 8. The code-hosting screens

<Status s="building" />

<p class="reading-time">About 4 minutes</p>

This is the part people will actually see. It is **being built now**. The screens are being brought across from the earlier version of Launchway, and they run against made-up data, so that they can be looked at before the real server exists.

## The idea

Writing a program is like writing a long book with many authors. Authors need a shared place for the manuscript. They need a history of every edit. They need a way to try out a new chapter without ruining the main text. And they need an editor to read each new chapter before it is added.

Code hosting is that shared place. Here is the vocabulary, in book terms:

| Code word | In everyday terms |
|---|---|
| **Repository** | The whole book, with all its pages and its full history. |
| **Commit** | One saved edit, with a note on who made it and why. Like a dated entry in a log. |
| **Branch** | A private copy of the book where an author tries out changes. The main text is not touched. |
| **Pull request** | A request to add a branch's changes to the main text. It asks colleagues to read the change first. |
| **Review** | A colleague reads the change, leaves comments, and approves it or asks for more work. |
| **Merge** | Adding the approved changes to the main text. |

```mermaid
%% alt: A repository holds the main text. An author makes a branch, saves commits on it, and opens a pull request. Colleagues review it and comment. If it is approved, it is merged into the main text.
flowchart LR
  M["Repository:<br/>the main text"] --> B["Author makes<br/>a branch"]
  B --> C["Author saves<br/>commits"]
  C --> P["Author opens<br/>a pull request"]
  P --> R["Colleagues review<br/>and comment"]
  R -->|"approved"| G["Merge into<br/>the main text"]
  R -->|"changes wanted"| C
  G --> M
```

## Why it matters

Without a shared, reviewed place, two authors overwrite each other's work. Nobody can tell who changed a line, or why. A mistake gets into the main text unnoticed. With review, a second pair of eyes sees every change before it counts.

## How it works

**Screens on made-up data.** The screens do not talk to a real server yet. They talk to a **preview back end** that supplies seeded, made-up information, with repositories, branches, commits and changes. A permanent "Preview data" marker on every page says so. When the real server is built, one line in the code switches the screens over.

**One contract.** The screens never ask for information in their own way. There is one written agreement, the **contract**, that describes exactly what a screen may ask for and what it gets back. The preview back end and the future real server both keep the same contract. That is why switching is easy.

**What you will see.** The screens being ported include:

- Lists of repositories, with their branches and commits.
- A change shown side by side, old and new.
- Pull requests with comments and approvals.
- A **home page of cards**. A card is a small panel that answers one question, such as "what needs my attention?". You can rearrange the cards and click one to see the full list.

**Not everything is there.** Areas that are not built yet show a plain "not built yet" page. They never show invented numbers.

**Made for everyone.** The interface is dark by default with a light option. It is meant to work from the keyboard alone, and on a phone. Fonts are bundled, so a page loads nothing from other sites.

## How we know it works

- **Tests of small pieces** check each part of a screen on its own.
- **Accessibility tests** check that people who cannot use a mouse, or cannot see well, can still use the screens: with a keyboard, with a program that reads the screen aloud, and with readable colors.
- **A walk-through test** visits every page and every main button in a real browser.
- **Contract tests** check that the preview back end keeps its promises.

## For engineers

- The web folder in the repository holds the screens. Its own README explains how to run them.
- [The gates](../gates.md) applies to the web code as it is merged.
- [Status](../start/status.md) tracks this part.

::: tip Words we use
- **Repository**: a project's whole body of code, with its full history.
- **Commit**: one saved change, with a note about who and why.
- **Branch**: a separate line of work that does not touch the main text.
- **Pull request**: a request to add a branch's changes, so colleagues can review them.
- **Review**: reading a change and giving feedback.
- **Merge**: adding approved changes to the main text.
- **Card**: a small panel on the home page that answers one question.
- **Contract**: the written agreement between a screen and the server.
- **Preview back end**: a stand-in that supplies made-up data.
:::

Next: [9. How we build](how-we-build.md).
