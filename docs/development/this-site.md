# This documentation site

<Status s="built" />

The site is built from the `docs` folder with VitePress and published under the path `/launchway/`.

```text
cd docs
npm ci
npm run check
```

`npm run check` runs these, in order:

| Script | What it checks |
|---|---|
| `check:diagrams` | Every diagram has its light and dark drawing, and no drawing is unused. |
| `check:vocabulary` | The words of record are used, with no British spelling or private text. |
| `build` | The site builds. A diagram without a drawing stops the build. |
| `check:links` | Every internal link and anchor in the built site resolves. |
| `check:offline` | The built site loads nothing from another site. |
| `check:spelling` | The spelling of every page. |

## Diagrams

A diagram is a `mermaid` block whose first line is `%% alt: what it shows`. `npm run diagrams` draws each one once in light and once in dark, with a headless browser, into `public/diagrams`, named by a hash of the source. The drawings are committed, so building the site needs no browser and draws nothing in the reader's browser. Drawing needs a Chromium: set `DOCS_CHROME` to its path.

## Status badges

A page about a part starts with a badge: `<Status s="built" />` (shown as Available), `review`, `building` (shown as In development) or `next`. Available means on the main branch. In review means written and on a branch, with a second reviewer reading it. In development means being written now. Next means nothing is written yet.

## Pages the repository also checks

The repository's own `docs` gate reads every Markdown file, including these, and refuses a broken relative link or a misspelling.
