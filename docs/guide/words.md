# The words Launchway uses

Launchway names its own levels and parts with a small set of words. This page lists each one, says what it means in plain terms, and shows how to change it.

## Plain words, and three theme words

Launchway uses plain words for its own parts: a **Project** is a folder, a **Repository** is a Git repository and its pipelines, a **Runner** does the work of the steps, **Artifacts** are what a pipeline keeps, **Policies** are the checks every repository gets. Three words keep the theme of the name, and each is always shown beside its plain meaning where you first meet it:

- **Flight**: one run of a pipeline. "Flight #42, a pipeline run."
- **Launch**: a deployment to an environment.
- **Clearance**: an approval, when a person says whether a change may go on.

Any single word can be renamed by an administrator (Settings, Words); the screens, the command line and the documentation then show the new word.

Three rules keep this safe:

- **Addresses are stable identifiers.** Page addresses, documentation file names and anchors never change with a word.
- **Only labels change.** Web addresses, API paths, JSON fields, pipeline keys, CLI commands and flags, configuration kind names, audit actions and database columns keep their plain names. A script, a pipeline file or a Terraform file never depends on a word you chose. In particular a Flight is `run` in the API and a Project is `unit`.
- **Words everyone knows stay ordinary.** Pipeline, step, alert, branch, pull request, commit, secret, variable, template and library mean what they always do.

## The words

<!-- vocabulary:guide -->
### Levels

| Key | Word | Plain meaning | What it means |
|---|---|---|---|
| `installation` | **Organization** | the same | The whole installation, and every customer's own walled-off space on the hosted service: the top level. |
| `organization` | **Group** | the same | A set of Projects that share people and settings: the second level. |
| `unit` | **Project** | the same | A named folder of Repositories and pipelines with its own people, settings, measures and cards: the third level. |
| `project` | **Repository** | the same | One repository and its pipelines: the fourth level. Its pipelines can be assigned to a Project. |

### Work

| Key | Word | Plain meaning | What it means |
|---|---|---|---|
| `runner` | **Runner** | the same | A machine or service that does the work of a pipeline's steps. |
| `runner_group` | **Runner pool** | the same | A group of runners that share a purpose, such as every runner that can build images. |
| `run` | **Flight** | Run | One execution of a pipeline, from the first step to the last. Written Flight #42, a pipeline run. |
| `queue` | **Queue** | the same | Where flights wait until a runner or a slot is free, and the reason each one is waiting. |
| `run_log` | **Logs** | the same | The recorded output of every step of a flight, kept so you can read what happened. |
| `debrief` | **Test report** | the same | The report of a flight's tests: what passed, what failed and why, which are flaky, and its exports. |
| `schedule` | **Schedule** | the same | A flight that starts by itself at set times, such as every night. |

### Delivery

| Key | Word | Plain meaning | What it means |
|---|---|---|---|
| `deploy` | **Launch / Launches** | Deploy | Put a version of your software into an environment, such as testing or production. A launch is a deployment. |
| `environment` | **Environment** | the same | A place your software runs, such as development, testing or production. |
| `rollback` | **Rollback** | the same | Go back to the previous working version after a launch. |
| `emergency_rollback` | **Emergency rollback** | the same | Go back at once, skipping the checks and waits, when production is hurt. |
| `canary` | **Canary** | the same | A small first share of traffic or machines that gets the new version before everyone, to catch problems early. |
| `post_deploy_watch` | **Post-launch watch** | the same | The time after a launch when Launchway keeps watching health signals and can go back by itself. |
| `toggle` | **Feature toggle** | the same | A setting that turns a feature on or off without a new launch. |
| `kill_switch` | **Kill switch** | the same | A switch that turns a feature off for everyone at once. |
| `release_unit` | **Release group** | the same | Several things that are released together and move as one. |
| `preflight` | **Checks** | the same | The checks made before a flight, a merge or a launch. |
| `checklist` | **Checklist** | the same | The list of things that must be true before a change goes on. |
| `clearance` | **Clearance** | Approval | A person decides whether a change may go on, by approving or rejecting it. A clearance is an approval. |
| `go` | **Approve** | the same | The recorded answer that lets the flight continue. |
| `no_go` | **Reject** | the same | The recorded answer that fails the step. |
| `hold` | **Freeze** | the same | A time when changes may not go out. |
| `flight_plan` | **Pipeline template** | the same | A complete, ready-made pipeline for a kind of repository, with a few things to fill in. |
| `maneuver` | **Step template** | the same | A reusable step, or a few steps, that a pipeline uses by name: build an image, deliver to an environment. |
| `hangar` | **Library** | the same | The library of pipeline templates and step templates that ships with Launchway, and the page that shows it. |
| `payload` | **Contents** | the same | What a change delivers. |
| `in_flight` | **In progress** | the same | A change on its way to production. |
| `launch_line` | **Delivery path** | the same | The path a change travels, from commit to production. |

### Platform

| Key | Word | Plain meaning | What it means |
|---|---|---|---|
| `home` | **Home** | the same | The first page: what needs you now, and a map of everything Launchway holds. |
| `monitoring` | **Monitoring** | the same | Health, metrics and the map of how services talk to each other. |
| `notifications` | **Notifications** | the same | Messages Launchway sends when something needs attention, and where they go. |
| `registry` | **Artifacts** | the same | Launchway's built-in store for container images, packages and charts. |
| `artifact` | **Artifact** | the same | A file or image a pipeline builds and keeps, such as a package or container image. |
| `standards` | **Policies** | the same | The checks every repository gets without asking, and the gates that block a change that introduces a serious problem. |
| `scan` | **Security scan** | the same | The stage the policies add to every flight: the security checks, then one verdict on what the change introduces. |
| `dependency_updates` | **Dependency updates** | the same | Proposed updates to the libraries a repository uses, opened as pull requests. |
| `chaos_test` | **Chaos test** | the same | A planned failure, such as stopping a service, to prove the system recovers. |
| `learn` | **Learn** | the same | Short lessons that teach Launchway by doing. |
| `first_run` | **Setup** | the same | The guided setup the first time Launchway starts. |
| `guide` | **Assistant** | the same | The helper panel beside every page: where you are and what you can do next. |
| `logbook` | **Audit log** | the same | The append-only record of who did what, and when. |
| `site_agent` | **Site agent** | the same | The small program Launchway runs inside a customer's own network, so the customer's systems never open a port to it. |

### Roles

| Key | Word | Plain meaning | What it means |
|---|---|---|---|
| `owner` | **Owner** | the same | Can do everything, including who may do what. Today the stored role is admin; there is no owner role. |
| `approver` | **Approver** | the same | Decides whether a change may go on. Today the stored role is operator; there is no approver role yet. |
| `developer` | **Developer** | the same | Writes code and starts flights. Today the stored role is operator; there is no developer role. |
| `viewer` | **Viewer** | the same | Can read everything and change nothing. The stored role is viewer, as the word says. |

### Statuses

| Key | Word | Plain meaning | What it means |
|---|---|---|---|
| `queued` | **Queued** | the same | Waiting for a runner or a free slot. |
| `running` | **Running** | the same | Working right now. |
| `succeeded` | **Succeeded** | the same | Finished, and everything passed. |
| `failed` | **Failed** | the same | Finished, and something did not pass. |
| `canceled` | **Canceled** | the same | Stopped on purpose before it finished. |
| `rolled_back` | **Rolled back** | the same | Went back to the previous version. |
| `waiting` | **Waiting** | the same | Paused until a person decides or a condition is met. |
<!-- /vocabulary:guide -->

These pages and the screens agree. The pipeline key for a step that waits for a person is still `kind: approval`, and a Flight is still a `run` in the API and the command line.

## Rename the words

An administrator opens **Settings → Words** to:

- rename any single word, with a plural for the level words (for example "Company" for the second level, "Companies" in lists);
- reset one word, or every word, to the defaults.

A word is one line of at most 40 characters, with no `<`, `>` or `&`. The choice is saved in the `terms` entry of the [installation settings](configuration.md), so it is versioned and in the audit log like any other change:

```yaml
terms:
  overrides:
    unit: Crew             # singular
    unit_plural: Crews     # optional; otherwise made from the singular
    guide: Co-pilot
```

The keys of `overrides` are the keys in the tables above that can be renamed; a key may end in `_plural`. An unknown key is refused. The same entry is read and written through the configuration API, the MCP tools and the CLI (`launchway config get installation`), like the rest of the installation settings. An older `terms.set` (`aviation` or `business`) is accepted and ignored: there is one set of words now.

Names you set under the older `levels` entry keep working: they are replaced by a rename in `terms`. Saving the words from Settings folds them into `terms`.

## In reference pages

The reference pages (HTTP API, CLI, configuration objects, pipeline keys) use the fixed plain names, because those are what scripts depend on. Where they mention a level they use the configuration kind name, for example `organisation`; the American spelling `organization` is accepted as an alias for that kind in the CLI and the API.
