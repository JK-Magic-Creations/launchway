---
title: "License and the contributor agreement"
level: contributing
status: exists
question: "Under which license is the code, and what does the contributor agreement state?"
---

# License and the contributor agreement

**Question.** Under which license is the code, and what does the contributor agreement state?

**Up:** [How to contribute](index.md)

## License

The code is under the GNU Affero General Public License, version 3 (AGPL-3.0-only). The text is in `LICENSE` at the repository root, and `COPYRIGHT` names the holder: JK Magic Creations. `LICENSING.md` summarizes the terms in plain words; the license text decides.

## What the license requires

| Your use | The license requires |
|---|---|
| Run the code on your own servers, for any purpose. | Nothing. |
| Change the code and use the result inside your own organization. | Nothing: no one is owed your changes. |
| Change the code and let other people use it over a network. | Offer those users the complete source of your modified version under the AGPL (section 13). |
| Give the code or a modified version to others. | Pass on the same rights you received, under the same license. |

The table is a summary. Read section 13 of `LICENSE` to decide what applies to you, and ask a lawyer when it is unclear.

The documentation site bundles its fonts and loads nothing from another address; `check:offline` refuses a page that does.

## Contributor agreement

A contributor keeps the copyright to a contribution and licenses it to JK Magic Creations in the contributor license agreement, `CLA.md`. The text is adapted from the Apache Software Foundation's individual agreement, version 2.2; the party names, the way of agreeing and the removal of the foundation's public-benefit undertaking are the only changes.

| Term | What it states |
|---|---|
| Copyright license (section 2) | Perpetual, worldwide, non-exclusive, no-charge, royalty-free and irrevocable, to reproduce, prepare derivative works of, display, perform, sublicense and distribute the contribution. It runs to JK Magic Creations and to the recipients of its software. |
| Patent license (section 3) | The same terms, for the patent claims the contribution necessarily infringes. It ends for an entity that starts patent litigation over the contribution or the work. |
| Authority (sections 4 and 5) | The contributor states the right to grant the license, and that the contribution is original. An employer's rights need the employer's permission. |
| How to agree | A comment on the pull request with the statement in `CLA.md`, naming the contributor and an e-mail address. One comment covers every later contribution. |

The text is awaiting review by a lawyer. Until that review is done, no agreement is accepted or recorded, and a pull request that needs one cannot be merged. A pull request from the [owner](../glossary.md#owner) does not need one.
