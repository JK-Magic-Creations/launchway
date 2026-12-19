---
title: "This documentation site"
level: how-to
status: exists
question: "How is a documentation page added and checked?"
---

# This documentation site

**Question.** How is a documentation page added and checked?

**Up:** [Build and check](build-and-check.md) · [Writing pages](../contributing/writing-pages.md) · [Make targets](make-targets.md)

The site is built from the `docs` folder with VitePress. Every page is a Markdown file with front matter, and the checks refuse a page that breaks the rules of [Writing documentation pages](../contributing/writing-pages.md). The commands run in `docs`.

## Steps

1. Install the packages once: `npm ci`. The versions are pinned in `package-lock.json`, and nothing is fetched from another site while the site builds or runs.
2. Create the page under `docs/`. Start with the front matter:

   ```yaml
   ---
   title: "Page title"
   level: how-to
   status: in-development
   question: "The one question the page answers?"
   ---
   ```

   `level` is one of `frame`, `concepts`, `architecture`, `internals`, `reference`, `how-to`, `contributing`. `status` is `exists`, `in-development` or `next`. The theme shows the status above the page; the text never states it.
3. Write the page with the sections its level requires, and the `Up` and `Down` lines that place it.
4. Link the page from the sidebar in `docs/.vitepress/config.mts`, and from the lists in `docs/learn/nav.json` when it belongs to a learning path. A page that is not in the sidebar fails `check:structure`.
5. Add a term to `docs/vocabulary.json` and to `docs/glossary.md` when the page defines one. Both must carry the term.
6. Write each diagram as a fenced `mermaid` block that starts with a `%% alt:` line, and put its caption directly below it. Draw it with `DOCS_CHROME=/path/to/chrome npm run diagrams`. The command writes a light and a dark SVG under `docs/public/diagrams`, named by a hash of the source; commit both.
7. Run `npm run check`. Fix what it reports, and run it again.
8. Run `make docs` from the repository root. It checks relative links and anchors in the Markdown, and spelling, with the same tools the pipeline runs.

`npm run dev` serves the site at `localhost:5173`, and `npm run preview` serves the built site at `localhost:4173`. The site is published under the path `/launchway/`.

## What the checks refuse

`npm run check` runs these in order and stops at the first that fails.

| Script | Refuses |
|---|---|
| `check:diagrams` | A diagram with no drawing, a drawing with no diagram, or a drawing whose hash differs from its source. |
| `check:vocabulary` | A British spelling; a shorthand where a full word is the term of record; text that must not appear on a public page; a term in `docs/vocabulary.json` that has no entry in `docs/glossary.md`. Code spans and fenced code are not read. |
| `check:nav` | A path in `docs/learn/nav.json` that names no page, or a list that breaks its rules. |
| `check:structure` | A page without a title, a valid `level`, a valid `status` or a question; a status tag typed in the text; a page missing from the sidebar. |
| `build` | A page VitePress cannot render, including a dead link inside the site. |
| `check:links` | A link or an anchor in the built site that names no file or heading. |
| `check:offline` | A script, style, frame or import that loads from another address. |
| `check:spelling` | A word `cspell` does not know, outside code spans, fenced code, links and tags. A word is added to `docs/cspell.json` only when it is a real term. |

`make docs` adds `tools/doccheck`, which reads the Markdown of the whole repository, and `scripts/quality/spell.sh`. The `docs` gate runs in `make check`, and the pipeline runs it as its own step.

The site check (`make docs-site`, which is `npm run check` after an install from the lock file) is a separate target and is not part of `make check`. It runs on every pull request and before every deploy of the site, in the two GitHub workflows. Running it in the repository's own pipeline is planned, not built: it needs the check image to carry Node and the packages to come through intake first.

The reviewer's list of banned phrases is on [Writing documentation pages](../contributing/writing-pages.md#phrases-a-page-does-not-contain). The scripts do not check it; a page that contains a phrase fails review.

## Checks on the content of the pages

These checks hold the pages to the tree.

| Check | What it refuses | Where |
|---|---|---|
| `docs` gate | A relative link or anchor that does not resolve, and a misspelling. | `main` |
| `docs-current` gate, rule on quoted identifiers | A code span of an Internals page of a built area that names an identifier or a path the repository does not hold. | `docs-current` branch |
| `docs-current` gate, rule on changes | A change to the code of an area that changes none of its pages in content. | `docs-current` branch |
| `docs-current` gate, rule on maturity | A maturity word that disagrees with the tree or with the status page. | `docs-current` branch |

A page on code that is not on `main` is not held to the tree by the quoted-identifier rule, because the code is on a branch. Such a page names the branch it was written against.

## Done when

- `npm run check` passes in `docs` and `make docs` passes at the root. `make docs-site` runs the whole site check from the root.
- The page has a place in the sidebar, an `Up` link to its parent and, when it has children, a `Down` line.
- Every number on the page names its source: a constant, a migration, a default or a test assertion.
- Each diagram has a caption that states a claim, and its SVG pair is committed.
- A page that describes work on a branch has `status: in-development` and names the branch. A page whose code is merged names no branch, and `npm run check:status` refuses a branch that is already merged.
- The status of each part lives in `docs/status.json` and nowhere else. The Concepts table, the roadmap's Now and four-week tables and counts, and the feature ledger's counts are generated from it and from the ledger rows: change the file, run `npm run status`, and commit the result. A count typed by hand, a stale table or a page whose front matter disagrees with the file fails `npm run check:status`.

## Local installs

`make docs-site` installs the site's packages into `docs/node_modules`, runs the whole check, and removes the install again, whether the check passed or failed. A preview install you made yourself with `npm ci` is removed the same way when you run it. The gates read the whole tree on purpose, with no exclusion for installed packages, so an install left in the tree would fail them. Install again for a preview, and remove it before you run the gates; `make docs-site` removes it itself.
