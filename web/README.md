# Web

The web application of the platform: a single-page application built to static files, which talks only to the server of its
own installation through a client generated from `api/openapi.yaml`.

- `src/` the application: `api/` the client, `app/` the frame and the registry of pages, `kit/` the interface parts,
  `pages/` the pages of the core.
- `gates/` the programs of the web gates and their fixtures. They are never built into the application.
- `security-headers.json` the content security policy and the other headers the server must send with the application.

Run a gate with `make web-format` (and the others: see `docs/development/make-targets.md`). `make tools` installs the pinned Node.js and
the locked packages into `bin/tools/web`, with no install scripts. How to add a page: `docs/development/add-a-web-page.md`.
