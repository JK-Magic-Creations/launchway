# Status

<Status s="built" />

**This is an early rebuild. Nothing here is usable yet.** This page lists what the repository holds, and it is updated as parts land.

The four badges used across this site mean this:

- <span class="chip merged">Built</span> the work is on the main branch of the repository and is covered by the checks.
- <span class="chip review">In review</span> the work is written and on a branch, and a second reviewer is reading it. It is not on the main branch, and it can change before it is.
- <span class="chip building">Being built</span> the work is being written now, on a branch. Parts of it will change.
- <span class="chip planned">Next</span> it is the next part to be built. Nothing is written yet.

## The parts

| Part | Badge | What it is today |
|---|---|---|
| Quality gates and the judge | <span class="chip merged">Built</span> | Checks that every change must pass, run by one command, and a judge that runs the gates of the main branch over a change. See [the gates](../gates.md) and [the judge](../learn/gates-and-the-judge.md). |
| Data layer | <span class="chip merged">Built</span> | Connections and transactions, three database logins, a migration runner, queries written as SQL and generated into typed code, and a checker for migrations and queries. See [the data layer](../data.md). |
| Placeholder server | <span class="chip merged">Built</span> | A program that prints a line and exits. It exists so that building, testing and running work from the first day. |
| Tenancy | <span class="chip review">In review</span> | The wall between Organizations, enforced in the database. See [the wall](../learn/organizations-and-the-wall.md). |
| Expression language | <span class="chip review">In review</span> | The one expression language (CEL), checked on save and run within limits. See [the expression language](../learn/the-expression-language.md). |
| Job queue | <span class="chip review">In review</span> | Background work kept in the database, fair between Organizations. See [the job queue](../learn/the-job-queue.md). |
| Code-hosting screens | <span class="chip building">Being built</span> | The first screens of the web interface, a port of the earlier version's web application. The app is on a branch and not on the main branch. It has a home page of cards, Projects, repository pages (overview, code, commits, branches, tags, search, compare, settings) and pull requests (list, new, view), running on preview data. Areas for parts not yet built are marked Coming later. See [the code-hosting screens](../learn/code-hosting-screens.md). |
| Blob storage and the API framework | <span class="chip planned">Next</span> | They come after the parts above and have a named, empty place in the repository and no working code. |
| Code hosting with pull requests on a real server | <span class="chip planned">Next</span> | The first usable part. Nothing is written yet. |

## What you cannot do yet

You cannot host a repository, run a pipeline, sign in, open a web page or install anything. You can read the code, build it and run its checks, as [Development](../development/index.md) describes.
