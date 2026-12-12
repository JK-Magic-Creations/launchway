# Status

<Status s="built" />

**This is an early rebuild. Nothing here is usable yet.** This page lists what the repository holds, and it is updated as parts land.

The three badges used across this site mean this:

- <span class="chip merged">Built (on main)</span> the work is on the main branch of the repository and is covered by the checks.
- <span class="chip review">In review</span> the work exists on a branch and is being reviewed. It is not on the main branch, and it can change before it is.
- <span class="chip planned">Designed, not built</span> nothing is written yet.

## The parts

| Part | Badge | What it is today |
|---|---|---|
| Quality gates and the judge | <span class="chip merged">Built (on main)</span> | Checks that every change must pass, run by one command, and a judge that runs the gates of the main branch over a change. See [the gates](../gates.md) and [the judge](../learn/the-judge.md). |
| Data layer | <span class="chip merged">Built (on main)</span> | Connections and transactions, three database logins, a migration runner, queries written as SQL and generated into typed code, and a checker for migrations and queries. See [the data layer](../data.md). |
| Placeholder server | <span class="chip merged">Built (on main)</span> | A program that prints a line and exits. It exists so that building, testing and running work from the first day. |
| Tenancy | <span class="chip review">In review</span> | The wall between Organizations, enforced in the database. See [the wall](../learn/the-wall.md). |
| Expression language | <span class="chip review">In review</span> | The one expression language (CEL), checked on save and run within limits. See [the expression language](../learn/expression-language.md). |
| Job queue | <span class="chip review">In review</span> | Background work kept in the database, fair between Organizations. See [the job queue](../learn/jobs.md). |
| Web shell | <span class="chip review">In review</span> | The contract between the web interface and the server, and a preview back end that serves made-up data. Git hosting screens are being ported on top of it. The web folder on the main branch is empty. See [the web shell](../learn/web-shell.md). |
| Other kernel parts | <span class="chip planned">Designed, not built</span> | Blob storage, the API framework, keys and secrets, events and audit, and the module interface have a named, empty place in the repository and no working code. |

## What you cannot do yet

You cannot host a repository, run a pipeline, sign in, open a web page or install anything. You can read the code, build it and run its checks, as [Development](../development/index.md) describes.
