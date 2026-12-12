# Status

**This is an early rebuild. Nothing here is usable yet.** This page was written on 2026-12-11 and lists what the repository holds on that day.

The words mean this:

- <span class="chip merged">merged</span> the work is on the main branch of the repository.
- <span class="chip review">in review</span> the work exists on a branch and is being reviewed. It is not on the main branch, and it can change before it is.
- <span class="chip planned">planned</span> nothing is written yet.

## The parts

| Part | State | What it is today |
|---|---|---|
| Quality gates and the judge | <span class="chip merged">merged</span> | A set of checks that every change must pass, run by one command, and a judge that runs the gates of the main branch over a change, so a change cannot weaken the checks that judge it. See [the gates](gates.md). |
| Data layer | <span class="chip merged">merged</span> | The database connection and transaction handling, three database logins with different rights, a migration runner, queries written as SQL files and turned into typed code, and a checker for migrations and query files. PostgreSQL is the only database. See [the data layer](data.md). |
| Placeholder server | <span class="chip merged">merged</span> | A program that prints a line and exits. It exists so that building, testing and running work from the first day. It does nothing else. |
| Tenancy | <span class="chip review">in review</span> | The wall between Organizations, enforced in the database so that no Organization can read or change another's rows. |
| Expression language | <span class="chip review">in review</span> | A package for the one expression language of the product (CEL): checked when a person saves an expression, evaluated later within strict limits. |
| Background job queue | <span class="chip review">in review</span> | A queue of background work kept in the database, with leases, retries and schedules, held behind the same wall between Organizations. |
| Web shell | <span class="chip review">in review</span> | The first piece of the web interface: its contract with the server and a preview back end that serves made-up data. A web shell with Git hosting screens running against that preview data is being built. The web folder on the main branch is empty. |
| Blob storage, the API framework, keys and secrets, events and audit, the module interface | <span class="chip planned">planned</span> | The kernel has a named place for each, with a description of its job and no working code. |
| Git hosting and pull requests | <span class="chip planned">planned</span> | Not started. |
| Pipelines, Flights and Runners | <span class="chip planned">planned</span> | Not started. |
| Shared libraries and templates | <span class="chip planned">planned</span> | Not started. |
| Modules, extensions and the catalogue | <span class="chip planned">planned</span> | Not started. |
| Artifact and container storage | <span class="chip planned">planned</span> | Not started. |
| Launches, Clearances, environments, security scanning, reports and delivery metrics | <span class="chip planned">planned</span> | Not started. |

## What you cannot do yet

You cannot host a repository, run a pipeline, sign in, open a web page or install anything. There is no release, no container image and no chart that does anything. The only thing you can do is read the code, build it and run its checks, as [Development](development.md) describes.

## What an earlier version had

An earlier version of Launchway had many of the features on the [roadmap](roadmap/index.md). That code is not in this repository, and this site does not describe it. The rebuild's rule is that none of those features is lost. Each comes back here, on the new foundation, and only then is it described as built.
