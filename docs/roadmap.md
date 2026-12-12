# Roadmap

This page lists what is in development now and what comes next. It has no dates and it is updated as work lands.

Maturity labels: **Available** (on the main branch and covered by the checks), **In review** (written, on a branch), **In development** (being written now), **Next** (nothing written yet).

## Now

| Area | Maturity | What it provides |
|---|---|---|
| [Quality gates and the judge](concepts/quality-gates.md) | Available | The checks every change must pass, and a judge that runs them with the main branch's rules. |
| [Data layer](concepts/data-layer.md) | Available | Bounded connections and transactions, three logins, checked migrations, generated queries. |
| [Multi-tenancy](concepts/tenancy.md) | Available | Organizations isolated by the database. |
| [Expression language](concepts/expressions.md) | In review | One expression language, checked on save and metered when run. |
| [Job queue](concepts/job-queue.md) | In review | Background work in the database, fair between Organizations. |
| [Web application](concepts/web-app.md) | In development | A dashboard of cards, Projects, repository pages and pull requests, running on preview data. |
| Blob storage and the API framework | Next | Named parts in `kernel/storage` and `kernel/api` with no working code yet. |

## Next

**Code hosting with pull requests on a real server.** Repositories, code browsing and pull requests with reviews, served by the application instead of preview data. It is the first area that lets a person do real work.

Nothing beyond this is listed until it is in development.

## What you can do today

The server is a placeholder that prints a line and exits. You can read the code, build it and run its checks; [Development](development/index.md) describes how.
