# The web shell

<Status s="review" />

The web shell is the frame of the web interface. The web folder on the main branch is empty today. A first piece is in review, and Git hosting screens are being ported on top of it.

## What the first piece holds

```mermaid
%% alt: The web interface talks to a contract. In development the contract is served by a preview back end with seeded data. Later the same contract is served by the real server.
flowchart LR
  UI["Web interface<br/>TypeScript, React, Vite"] --> CT["API contract"]
  CT --> PV["Preview back end<br/>seeded, made-up data<br/>(in review)"]
  CT -.-> SV["The real server<br/>(not built)"]
```

- **The contract.** The shapes of the data the interface asks for and gets, written once in TypeScript.
- **A preview back end.** A stand-in that serves made-up data (repositories, diffs, templates) with tests, so screens can be built and looked at before the real server exists.
- **Fonts bundled with the interface**, so it loads nothing from another site.

## What it is meant to be

The interface aims to be dark by default with a light theme, usable from the keyboard, and usable down to a phone. These are goals the screens will be held to. No screen is on the main branch yet.
