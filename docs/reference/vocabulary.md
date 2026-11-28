# Vocabulary

The glossary of record for the words Launchway uses for its own concepts. The words themselves, and how to change one, are explained for people on [The words Launchway uses](../guide/words.md); this page is the rulebook the documentation, the screens and the tools follow. The same list is data in [`docs/vocabulary.json`](https://github.com/JK-Magic-Creations/launchway/blob/main/docs/vocabulary.json), which `make vocabulary` reads.

Launchway uses **plain words everywhere**, with three theme words kept from its name: **Flight**, **Launch** and **Clearance**. A theme word is used where it reads naturally and is always paired with its plain meaning where it is first introduced (a subtitle, a tooltip, the first mention on a documentation page): "Flight #42, a pipeline run", "a Launch (a deployment)", "a Clearance (an approval)". Launchway is not affiliated with or endorsed by any military service.

## The levels

The four levels have one permanent name in the API, flags and files, and one word people read. A **Project** is a folder: it holds Repositories and pipelines, and has its own people, settings and cards. A **Repository** is one Git repository and its pipelines; its pipelines can be assigned to a different Project from the repository's own. A **Group** is a set of Projects, and the **Organization** is the whole installation, the top level.

The permanent name of a Project is `unit` and of a Repository is `project`: API paths (`/api/v1/projects/...`), configuration kinds, `--project` and `--unit` flags, file keys, Terraform resources, tokens and the database keep those names, and the page of a Repository is still at `/projects/NAME`. A plan to give the machine names new names (with the old ones kept as aliases for a long time) comes before they change. The word **Flight** used to mean a Repository; it now means a pipeline run, and the machine name for a run is still `run`.

<!-- vocabulary:levels -->
| Stable name (API, flags, files) | Word | Plain meaning | What it is |
|---|---|---|---|
| `installation` | **Organization** | the same | The whole installation, and every customer's own walled-off space on the hosted service: the top level |
| `organization (kind name today: organisation)` | **Group** | the same | A set of Projects that share people and settings: the second level |
| `unit` | **Project** | the same | A named folder of Repositories and pipelines with its own people, settings, measures and cards: the third level |
| `project` | **Repository** | the same | One repository and its pipelines: the fourth level. Its pipelines can be assigned to a Project |
<!-- /vocabulary:levels -->

## The words

<!-- vocabulary:terms -->
### Levels

| Key (stable) | Word | Plain meaning | Meaning | Renameable | Never call it |
|---|---|---|---|---|---|
| `installation` | **Organization** | the same | The whole installation, and every customer's own walled-off space on the hosted service: the top level. | yes | tenant, workspace, account, instance, Base (word retired) |
| `organization` | **Group** | the same | A set of Projects that share people and settings: the second level. | yes | org, organisation, company (in product text), tenant, Wing (word retired) |
| `unit` | **Project** | the same | A named folder of Repositories and pipelines with its own people, settings, measures and cards: the third level. | yes | Squadron (word retired), folder, namespace, workspace, team |
| `project` | **Repository** | the same | One repository and its pipelines: the fourth level. Its pipelines can be assigned to a Project. | yes | Flight (that word now means a pipeline run), repo (as the level), app (that is an application, a deployed thing), codebase |

### Work

| Key (stable) | Word | Plain meaning | Meaning | Renameable | Never call it |
|---|---|---|---|---|---|
| `runner` | **Runner** | the same | A machine or service that does the work of a pipeline's steps. | yes | Station (word retired), agent (for a runner), worker, node |
| `runner_group` | **Runner pool** | the same | A group of runners that share a purpose, such as every runner that can build images. | yes | Ramp (word retired), runner group, fleet |
| `run` | **Flight** | Run | One execution of a pipeline, from the first step to the last. Written Flight #42, a pipeline run. | yes | Sortie (word retired), build (for any run), job (for a whole run), execution |
| `queue` | **Queue** | the same | Where flights wait until a runner or a slot is free, and the reason each one is waiting. | yes | Holding pattern (word retired), backlog |
| `run_log` | **Logs** | the same | The recorded output of every step of a flight, kept so you can read what happened. | yes | Flight recorder (word retired), console output |
| `debrief` | **Test report** | the same | The report of a flight's tests: what passed, what failed and why, which are flaky, and its exports. | yes | Debrief (word retired), post-mortem (for every run) |
| `schedule` | **Schedule** | the same | A flight that starts by itself at set times, such as every night. | yes | Patrol (word retired), cron job (in text a person reads) |

### Delivery

| Key (stable) | Word | Plain meaning | Meaning | Renameable | Never call it |
|---|---|---|---|---|---|
| `deploy` | **Launch / Launches** | Deploy | Put a version of your software into an environment, such as testing or production. A launch is a deployment. | yes | release (for the act of putting live), push to production |
| `environment` | **Environment** | the same | A place your software runs, such as development, testing or production. | yes | Airfield (word retired), stage (for a place), target |
| `rollback` | **Rollback** | the same | Go back to the previous working version after a launch. | yes | Return to base (word retired), revert (for a deployment), undo |
| `emergency_rollback` | **Emergency rollback** | the same | Go back at once, skipping the checks and waits, when production is hurt. | yes | Abort (word retired), panic button, kill (for a deployment) |
| `canary` | **Canary** | the same | A small first share of traffic or machines that gets the new version before everyone, to catch problems early. | yes | Pathfinder (word retired), test group |
| `post_deploy_watch` | **Post-launch watch** | the same | The time after a launch when Launchway keeps watching health signals and can go back by itself. | yes | Overwatch (word retired), soak (for the watch) |
| `toggle` | **Feature toggle** | the same | A setting that turns a feature on or off without a new launch. | yes | feature flag (in text a person reads) |
| `kill_switch` | **Kill switch** | the same | A switch that turns a feature off for everyone at once. | yes | Master switch (word retired), kill (for the act) |
| `release_unit` | **Release group** | the same | Several things that are released together and move as one. | yes | Formation (word retired), bundle |
| `preflight` | **Checks** | the same | The checks made before a flight, a merge or a launch. | yes | Preflight (word retired), pre-checks, gate checks |
| `checklist` | **Checklist** | the same | The list of things that must be true before a change goes on. | yes | gate list |
| `clearance` | **Clearance** | Approval | A person decides whether a change may go on, by approving or rejecting it. A clearance is an approval. | yes | sign-off, gate (for the thing a person gives) |
| `go` | **Approve** | the same | The recorded answer that lets the flight continue. | yes | Go (word retired) |
| `no_go` | **Reject** | the same | The recorded answer that fails the step. | yes | No-go (word retired), nogo, no go, NoGo |
| `hold` | **Freeze** | the same | A time when changes may not go out. | yes | Hold (word retired), blackout, code freeze |
| `flight_plan` | **Pipeline template** | the same | A complete, ready-made pipeline for a kind of repository, with a few things to fill in. | yes | Flight plan (word retired), blueprint, boilerplate |
| `maneuver` | **Step template** | the same | A reusable step, or a few steps, that a pipeline uses by name: build an image, deliver to an environment. | yes | Maneuver (word retired), macro, action (that is another product's word), module |
| `hangar` | **Library** | the same | The library of pipeline templates and step templates that ships with Launchway, and the page that shows it. | yes | Hangar (word retired), marketplace, store |
| `payload` | **Contents** | the same | What a change delivers. | yes | delivery contents, manifest (that is a file) |
| `in_flight` | **In progress** | the same | A change on its way to production. | yes | In flight (word retired) |
| `launch_line` | **Delivery path** | the same | The path a change travels, from commit to production. | yes | Launch line (word retired), pipeline view (a pipeline is the definition; the delivery path is the path of one change) |

### Platform

| Key (stable) | Word | Plain meaning | Meaning | Renameable | Never call it |
|---|---|---|---|---|---|
| `home` | **Home** | the same | The first page: what needs you now, and a map of everything Launchway holds. | yes | Tower (word retired), dashboard (for the first page) |
| `monitoring` | **Monitoring** | the same | Health, metrics and the map of how services talk to each other. | yes | Radar (word retired), observability (in screens) |
| `notifications` | **Notifications** | the same | Messages Launchway sends when something needs attention, and where they go. | yes | Comms (word retired) |
| `registry` | **Artifacts** | the same | Launchway's built-in store for container images, packages and charts. | yes | Depot (word retired), registry (in screens), repository (for the store) |
| `artifact` | **Artifact** | the same | A file or image a pipeline builds and keeps, such as a package or container image. | yes | Cargo (word retired), build output |
| `standards` | **Policies** | the same | The checks every repository gets without asking, and the gates that block a change that introduces a serious problem. | yes | Standing orders (word retired), compliance rules, default policy |
| `scan` | **Security scan** | the same | The stage the policies add to every flight: the security checks, then one verdict on what the change introduces. | yes | Inspection (word retired), scan job |
| `dependency_updates` | **Dependency updates** | the same | Proposed updates to the libraries a repository uses, opened as pull requests. | yes | Maintenance (word retired) |
| `chaos_test` | **Chaos test** | the same | A planned failure, such as stopping a service, to prove the system recovers. | yes | Drill (word retired) |
| `learn` | **Learn** | the same | Short lessons that teach Launchway by doing. | yes | Flight school (word retired) |
| `first_run` | **Setup** | the same | The guided setup the first time Launchway starts. | yes | In-processing (word retired) |
| `guide` | **Assistant** | the same | The helper panel beside every page: where you are and what you can do next. | yes | Wingman (word retired), guide, copilot, chatbot, bot |
| `logbook` | **Audit log** | the same | The append-only record of who did what, and when. | yes | Logbook (word retired), audit trail |
| `site_agent` | **Site agent** | the same | The small program Launchway runs inside a customer's own network, so the customer's systems never open a port to it. | yes | Detachment (word retired), delegate, remote agent, connector |

### Roles

| Key (stable) | Word | Plain meaning | Meaning | Renameable | Never call it |
|---|---|---|---|---|---|
| `owner` | **Owner** | the same | Can do everything, including who may do what. Today the stored role is admin; there is no owner role. | yes | Commander (word retired) |
| `approver` | **Approver** | the same | Decides whether a change may go on. Today the stored role is operator; there is no approver role yet. | yes | Controller (word retired) |
| `developer` | **Developer** | the same | Writes code and starts flights. Today the stored role is operator; there is no developer role. | yes | Pilot (word retired) |
| `viewer` | **Viewer** | the same | Can read everything and change nothing. The stored role is viewer, as the word says. | yes | Observer (word retired) |

### Statuses

| Key (stable) | Word | Plain meaning | Meaning | Renameable | Never call it |
|---|---|---|---|---|---|
| `queued` | **Queued** | the same | Waiting for a runner or a free slot. | no | Holding (word retired) |
| `running` | **Running** | the same | Working right now. | no | Airborne (word retired) |
| `succeeded` | **Succeeded** | the same | Finished, and everything passed. | no | Mission complete (word retired) |
| `failed` | **Failed** | the same | Finished, and something did not pass. | no | none |
| `canceled` | **Canceled** | the same | Stopped on purpose before it finished. | no | Scrubbed (word retired) |
| `rolled_back` | **Rolled back** | the same | Went back to the previous version. | no | Returned to base (word retired) |
| `waiting` | **Waiting** | the same | Paused until a person decides or a condition is met. | no | none |
<!-- /vocabulary:terms -->

Every word above can be renamed by an installation except the statuses. A rename changes only what people read: the **Word** column is what the screens and the documentation show, and the **Plain meaning** column is what a tooltip or a first mention says beside a theme word. For every word but Flight, Launch and Clearance the two are the same.

## The rules

<!-- vocabulary:rules -->
- **people-read.** What a person reads (screens, documentation, command help and output, the `error` and `next` sentences, MCP descriptions, notices, chart comments) uses these words and no others. Screens and messages the server builds ask the terms system ({key}, terms().label) so a rename takes effect; documentation writes the word itself.
- **plain-words.** Launchway uses plain words everywhere (Project, Repository, Pipeline, Step, Environment, Runner, Runner pool, Artifacts, Policies, Library, Pipeline template, Step template, Site agent, Assistant, Audit log), except three theme words: Flight (one run of a pipeline), Launch (a deployment to an environment) and Clearance (an approval).
- **theme-words.** A theme word is used only where it reads naturally, and it is always paired with its plain meaning where it first appears: a subtitle, a tooltip or the page's first mention in the documentation ("Flight #42, a pipeline run"). Its plain meaning is also what the machine names say: API paths, CLI commands, pipeline keys, environment variables and database columns keep the plain forms (run, deploy, approval) and never change with a word.
- **retired-words.** The aviation words of the earlier vocabulary (Base, Wing, Squadron, Sortie, Airfield, Station, Ramp, Depot, Cargo, Standing orders, Hangar, Maneuver, Detachment, Wingman, Logbook, Holding pattern, Flight recorder, Flight school and the rest of the retired list in `retired`) are not used in text a person reads. The word Flight is not retired: it now means a run, where it once meant a repository.
- **identifiers.** Stable identifiers (API JSON fields and paths, database tables and columns, configuration keys and kind names, command-line flags, metric names, event kinds, Go identifiers) cannot follow a renameable word. Each level has one neutral, permanent name: installation, organization, unit, project. They are documented as 'the API name of a Project' and are never themed.
- **buttons.** A button for a delivery action uses the word's verb: Launch (deploy), Roll back, Emergency rollback. The plain meaning is in the button's accessible description and in the confirmation text. Elsewhere an ordinary verb on a button stays acceptable (Save, Cancel, Approve, Reject).
<!-- /vocabulary:rules -->

## Retired words

The aviation words of the earlier vocabulary, and the business-set words nobody chose, are not used in text a person reads. The check lists them; the fixer replaces them. The word **Flight** is not retired: it now means a run.

<!-- vocabulary:retired -->
| Retired word | Use instead |
|---|---|
| Sortie | Flight |
| flight plan | pipeline template |
| flight recorder | logs |
| flight school | Learn |
| flight line | runner pool |
| in flight | in progress |
| holding pattern | queue |
| standing order | policy |
| Squadron | Project |
| Airfield | Environment |
| Station | Runner |
| Ramp | Runner pool |
| Depot | Artifacts |
| Cargo | Artifacts |
| Hangar | Library |
| Maneuver | Step template |
| Detachment | Site agent |
| Wingman | Assistant |
| Logbook | Audit log |
| Tower | Home |
| Radar | Monitoring |
| Comms | Notifications |
| Wing | Group |
| Base | Organization |
| Debrief | Test report |
| Patrol | Schedule |
| Pathfinders | Canary |
| Overwatch | Post-launch watch |
| Formation | Release group |
| Drill | Chaos test |
| Commander | Owner |
| Pilot | Developer |
| Observer | Viewer |
| Airborne | Running |
| Mission complete | Succeeded |
| Scrubbed | Canceled |
| returned to base | rolled back |
| returning to base | rolling back |
| returns to base | rolls back |
| return to base | roll back |
| master switches | kill switch |
| Inspection | Security scan |
| In-processing | Setup |
| launch line | delivery path |
| No-go | Reject |
| Preflight | Checks |
| run summary | test report |
| run log | log |
| runner groups | runner pool |
| Abort | Emergency rollback |
| Holding | Queued |
| Controller | Approver |
| Payload | Contents |
| Maintenance | Dependency updates |
<!-- /vocabulary:retired -->

## The two layers

**What a person reads** uses the words above, through the terms system, so a rename takes effect. **Stable identifiers** do not change with a rename: API paths and JSON fields, database tables and columns, configuration keys and kind names, command-line flags, metric names, event kinds and Go names. Each level has one permanent name there: `installation`, `organization`, `unit` and `project`. A script never depends on a label.

## The check

`make vocabulary` (part of `make check`) scans what people read in the documentation, the web interface, the command-line help, the API's sentences, the MCP descriptions, the library templates, the chart comments and the roadmap data. It fails when a retired word comes back, and when a plain word (run, deploy) is used where a theme word (Flight, Launch) belongs. Existing uses of the plain words are counted in `quality/vocabulary-baseline.json`, which may only shrink; justified uses (the terms system itself, another product's own word, this page) are in `quality/vocabulary-allow.json`. `scripts/vocabulary-fix` makes the mechanical replacements and lists what needs a person; run it again after merging other work. `scripts/vocabulary-fix --docs` rewrites the tables on this page from the data.

<!-- vocabulary:checks -->
| Rule | Kind | Use instead |
|---|---|---|
| `british-spelling` | fails the check | the American spelling (organization, color, behavior, license, initialize, customize ...) |
| `org-shorthand` | fails the check | the level word through the terms system ({organization}), or write the plain word |
| `tenant` | fails the check | the top level word ({installation}: Organization) or 'customer' |
| `approval-for-clearance` | review list | Clearance for the thing a person gives; approval stays for pull-request reviews and the step key |
| `level-unit` | fails the check | Project (the third level) |
| `level-installation` | fails the check | Organization (the top level); 'installation' stays for a running deployment |
| `team-as-level` | review list | Project when the third level is meant |
| `installation-as-level` | review list | Organization when the top level is meant |
| `audit-trail` | fails the check | the audit log ({logbook}) |
| `assistant-synonym` | fails the check | the assistant ({guide}) |
| `site-agent-synonym` | fails the check | Site agent |
<!-- /vocabulary:checks -->
