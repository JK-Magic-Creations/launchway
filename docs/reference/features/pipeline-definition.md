---
title: "Feature ledger: Pipeline definition"
level: reference
status: next
question: "Which capabilities of the original Launchway in pipeline definition does the rebuild keep, improve or replace, and where is each specified?"
---

# Feature ledger: Pipeline definition

**In short.** 303 capabilities of the original in this area: 199 kept, 78 improved, 26 replaced by another capability. Each row carries its own status: this area mixes rows that are built, being built and planned. The outcomes and statuses are explained on the [feature ledger](../feature-ledger.md).

**Up:** [Feature ledger](../feature-ledger.md)

### Files and identity

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Several pipelines per repository, each a file with its own events; one default file plus extra files keyed by file name; a bad file affects only itself and one push can start several Flights | Kept | [Pipeline definition: Files and identity](../../architecture/pipelines/definition.md#files-and-identity) | Planned |
| Default pipeline file at a fixed location in the repository, with a file size limit | Kept | [Pipeline definition: Files and identity](../../architecture/pipelines/definition.md#files-and-identity) | Planned |
| Limits on pipeline files: count, size, no symlinks or submodules, duplicate keys named | Improved: every limit is a visible setting | [Pipeline definition: Files and identity](../../architecture/pipelines/definition.md#files-and-identity) | Planned |
| Each Flight records the pipeline it ran, so history follows the pipeline across commits | Kept | [Pipeline definition: Files and identity](../../architecture/pipelines/definition.md#files-and-identity) | Planned |
| Pipelines live in Git at the commit the Flight is for; each branch runs its own pipeline text | Improved: no sync engine; the database only caches Git | [Pipeline definition: Files and identity](../../architecture/pipelines/definition.md#files-and-identity) | Planned |
| Server-held pipelines with versioned text and schema export | Replaced by pipeline files in Git with commit history | [Pipeline definition: Files and identity](../../architecture/pipelines/definition.md#files-and-identity) | Planned |
| Pipeline file is plain data with a typed graph and closed conditions, no program logic in the file | Improved: conditions stay data; CEL supplies meaning where a value must be computed | [Pipeline definition: Files and identity](../../architecture/pipelines/definition.md#files-and-identity) | Planned |
| Stored graph with each Flight so a re-run uses the graph the Flight ran | Kept | [Pipeline definition: Files and identity](../../architecture/pipelines/definition.md#files-and-identity) | Planned |
| Read the pipeline file at any branch or tag, defaulting to the default branch | Kept | [Pipeline definition: Files and identity](../../architecture/pipelines/definition.md#files-and-identity) | Planned |
| List every pipeline file at a ref with its name, trigger kinds and the problem of any file that cannot be used | Kept | [Pipeline definition: Files and identity](../../architecture/pipelines/definition.md#files-and-identity) | Planned |
| A file that holds only a template reference becomes a pipeline with a default name and default push and pull request triggers | Kept | [Pipeline definition: Files and identity](../../architecture/pipelines/definition.md#files-and-identity) | Planned |
| Pipeline without a file: starter chosen from the repository's files, recording what was detected and why | Kept | [Pipeline definition: Files and identity](../../architecture/pipelines/definition.md#files-and-identity) | Planned |
| Default pipeline set on an Organization, group or unit when the repository has none, with its origin recorded on the Flight | Kept | [Pipeline definition: Files and identity](../../architecture/pipelines/definition.md#files-and-identity) | Planned |
| Server-supplied pipeline from a library template for many repositories; the repository's own file wins | Kept | [Pipeline definition: Files and identity](../../architecture/pipelines/definition.md#files-and-identity) | Planned |
| Two-step starter file offered in the editor | Kept | [Pipeline definition: Files and identity](../../architecture/pipelines/definition.md#files-and-identity) | Planned |
| Scaffold a new pipeline or starter from the command line | Kept | [Pipeline definition: Files and identity](../../architecture/pipelines/definition.md#files-and-identity) | Planned |
| Few steps from adding a pipeline to its first Flight | Improved: shorter path | [Pipeline definition: Files and identity](../../architecture/pipelines/definition.md#files-and-identity) | Planned |
| Standards file in the repository and a per-repository standards table | Kept | [Pipeline definition: Files and identity](../../architecture/pipelines/definition.md#files-and-identity) | Planned |
| Edit a pipeline in the browser and save it as a commit made in the caller's name, refusing a stale base commit | Improved: an ordinary commit under the editor's identity and review rules; no drift from Git | [Pipeline definition: Files and identity](../../architecture/pipelines/definition.md#files-and-identity) | Planned |
| Editor save to a branch, a pull request or directly, with force and rebase choices | Improved: every save is a commit; force follows the force-push rules | [Pipeline definition: Files and identity](../../architecture/pipelines/definition.md#files-and-identity) | Planned |
| Editor recovers local edits when the base commit moved underneath them | Kept | [Pipeline definition: Files and identity](../../architecture/pipelines/definition.md#files-and-identity) | Planned |
| Editor with gutter problems, live validation and a step graph preview | Kept | [Pipeline definition: Files and identity](../../architecture/pipelines/definition.md#files-and-identity) | Planned |
| Editor shows the reference link for the key under the cursor | Kept | [Pipeline definition: Files and identity](../../architecture/pipelines/definition.md#files-and-identity) | Planned |
| Editor syntax highlighting and indentation helpers | Improved: syntax highlighting and key completion from the published schema | [Pipeline definition: Files and identity](../../architecture/pipelines/definition.md#files-and-identity) | Planned |
| Editor copy, download and discard | Kept | [Pipeline definition: Files and identity](../../architecture/pipelines/definition.md#files-and-identity) | Planned |
| Picker for choosing among pipeline files in a repository | Kept | [Pipeline definition: Files and identity](../../architecture/pipelines/definition.md#files-and-identity) | Planned |
| Playground for scratch editing and template expansion where nothing is saved | Kept | [Pipeline definition: Files and identity](../../architecture/pipelines/definition.md#files-and-identity) | Planned |
| Visual pipeline designer drawing the step graph, with split view, diffs and live Flight graph; edits are minimal text changes that keep comments and layout | Improved: edits the file as a commit and draws the graph from it | [Pipeline definition: Files and identity](../../architecture/pipelines/definition.md#files-and-identity) | Planned |
| Drawing canvas as a second view of one definition, with an AI-drafted pipeline from a design | Kept | [Pipeline definition: Files and identity](../../architecture/pipelines/definition.md#files-and-identity) | Planned |

### Top-level keys

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Pipeline name that is required and follows a fixed pattern and length | Kept | [Pipeline definition: Top-level keys](../../architecture/pipelines/definition.md#top-level-keys) | Planned |
| On: what starts a Flight; absent means manual only | Kept | [Pipeline definition: Top-level keys](../../architecture/pipelines/definition.md#top-level-keys) | Planned |
| Trigger push: branches, tags, path filters and ignore filters with negation, tags never filtered | Kept | [Pipeline definition: Top-level keys](../../architecture/pipelines/definition.md#top-level-keys) | Planned |
| Trigger pull request: target branches and path filters judged against the merge base | Kept | [Pipeline definition: Top-level keys](../../architecture/pipelines/definition.md#top-level-keys) | Planned |
| Trigger schedule: cron with shorthand names, time zone, ref and inputs, capped per pipeline | Improved: schedules are never dropped and daylight saving changes are handled | [Pipeline definition: Top-level keys](../../architecture/pipelines/definition.md#top-level-keys) | Planned |
| Trigger webhook: named address, ref and a closed mapping of body fields to inputs, with authentication held on the server | Kept | [Pipeline definition: Top-level keys](../../architecture/pipelines/definition.md#top-level-keys) | Planned |
| Schedules and webhooks read only from the default branch pipeline | Improved: any pipeline may declare them | [Pipeline definition: Top-level keys](../../architecture/pipelines/definition.md#top-level-keys) | Planned |
| Defaults block applying image, container, environment, timeout, retry and cache to every plain step unless it sets its own, with environment merged key by key | Kept | [Pipeline definition: Top-level keys](../../architecture/pipelines/definition.md#top-level-keys) | Planned |
| Named containers: tool images and services with image, environment, CPU, memory and command, shared by steps and reused across them; a raw image becomes an implicit container | Kept | [Pipeline definition: Top-level keys](../../architecture/pipelines/definition.md#top-level-keys) | Planned |
| Service containers with their own command that run for the whole Flight, with readiness by command, TCP port or HTTP path and an interval and wait limit | Kept | [Pipeline definition: Top-level keys](../../architecture/pipelines/definition.md#top-level-keys) | Planned |
| Reserved container names and reserved environment prefixes | Kept | [Pipeline definition: Top-level keys](../../architecture/pipelines/definition.md#top-level-keys) | Planned |
| Pipeline-level Station pool and labels choosing where the whole pipeline runs, with defaults for step resources and secret references | Improved: secret references resolved on the Station; step sizing automatic | [Pipeline definition: Top-level keys](../../architecture/pipelines/definition.md#top-level-keys) | Planned |
| Pipeline-level Flight timeout that excludes waiting for people, capped by an administrator maximum | Improved: the cap is a visible setting and its reason is shown when it applies | [Pipeline definition: Top-level keys](../../architecture/pipelines/definition.md#top-level-keys) | Planned |
| Lane: which Flights of a pipeline may run at once | Kept | [Pipeline definition: Top-level keys](../../architecture/pipelines/definition.md#top-level-keys) | Planned |
| Supersede: a new push or pull request Flight cancels older ones of the same ref, with a server default for pull requests | Kept | [Pipeline definition: Top-level keys](../../architecture/pipelines/definition.md#top-level-keys) | Planned |
| Workspace exclude: paths left out when the workspace travels between steps | Kept | [Pipeline definition: Top-level keys](../../architecture/pipelines/definition.md#top-level-keys) | Planned |
| Libraries: named shared libraries each pinned to an exact version, capped in number, with the built-in library implicit | Improved: tag or commit pins only | [Pipeline definition: Top-level keys](../../architecture/pipelines/definition.md#top-level-keys) | Planned |
| Steps mapping with at least one step and a cap on the count | Kept | [Pipeline definition: Top-level keys](../../architecture/pipelines/definition.md#top-level-keys) | Planned |
| Pipeline-level outputs for downstream pipelines | Improved: declared and typed | [Pipeline definition: Top-level keys](../../architecture/pipelines/definition.md#top-level-keys) | Planned |
| Whole-file template use with parameter values | Kept | [Pipeline definition: Top-level keys](../../architecture/pipelines/definition.md#top-level-keys) | Planned |
| Template adaptation at file level: skip stages, extend with steps before or after a stage, replace a stage, per-stage settings, default resources | Improved: change and add keys with an explain view | [Pipeline definition: Top-level keys](../../architecture/pipelines/definition.md#top-level-keys) | Planned |
| Requirements file describing platform, architectures, CPU, memory, storage, devices, operating system, ports, data stores and components, read by the software graph | Kept | [Pipeline definition: Top-level keys](../../architecture/pipelines/definition.md#top-level-keys) | Planned |
| Checkout options on the pipeline: shallow, full, sparse, submodules and large files | Improved: the original cloned in full only | [Pipeline definition: Top-level keys](../../architecture/pipelines/definition.md#top-level-keys) | Planned |

### Steps

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Steps as a mapping keyed by name, with a name rule and a one-line description | Kept | [Pipeline definition: Steps](../../architecture/pipelines/definition.md#steps) | Planned |
| Script step that runs commands in exactly one image or named container, with environment, working directory and shell | Kept | [Pipeline definition: Steps](../../architecture/pipelines/definition.md#steps) | Planned |
| Inline code in a language other than shell, chosen by an interpreter key or a first-line interpreter marker, with inline size limits shown and extraction to a file offered | Improved: any interpreter, limits shown, extraction to a file offered | [Pipeline definition: Steps](../../architecture/pipelines/definition.md#steps) | Planned |
| Run a script file from the repository by path, in any language, so it can be unit tested | Improved: script key and interpreter marker replace one fixed shell | [Pipeline definition: Steps](../../architecture/pipelines/definition.md#steps) | Planned |
| Values reach scripts only as environment variables and are never pasted into script text | Kept | [Pipeline definition: Steps](../../architecture/pipelines/definition.md#steps) | Planned |
| Per-step environment values merged with defaults, with a reserved platform prefix protected | Kept | [Pipeline definition: Steps](../../architecture/pipelines/definition.md#steps) | Planned |
| Per-attempt step timeout with a different default for each step kind, and separate waiting timeouts for input and approval steps | Improved: defaults and maximums are visible settings | [Pipeline definition: Steps](../../architecture/pipelines/definition.md#steps) | Planned |
| Retry policy by count, wait and back-off multiplier, selectable by exit code, timeout or infrastructure failure, in short or map form | Kept | [Pipeline definition: Steps](../../architecture/pipelines/definition.md#steps) | Planned |
| Retry parked for a person to retry after backing off; a lost attempt follows the retry policy and a refused step fails without retry | Kept | [Pipeline definition: Steps](../../architecture/pipelines/definition.md#steps) | Planned |
| Tolerated final failure that lets the Flight continue and counts as passed for steps that need it, for script and image steps | Kept | [Pipeline definition: Steps](../../architecture/pipelines/definition.md#steps) | Planned |
| Allowed failure never hides a real failure, does not roll back, leaves the Flight succeeded, survives resume and re-run, is counted in the summary, and a rule can block a Launch while one exists | Kept | [Pipeline definition: Steps](../../architecture/pipelines/definition.md#steps) | Planned |
| Exit code 127 means could not run even as an allowed failure; only the right exits count as could not run and the step shows it | Kept | [Pipeline definition: Steps](../../architecture/pipelines/definition.md#steps) | Planned |
| Failure response per step: stop, continue, ask a person to intervene, mark success, roll back, or run a clean-up group | Kept | [Pipeline definition: Steps](../../architecture/pipelines/definition.md#steps) | Planned |
| Cleanup steps, exit handlers and step hooks that run after a Flight or step on upstream success, failure or always | Kept | [Pipeline definition: Steps](../../architecture/pipelines/definition.md#steps) | Planned |
| Per-step Station pool, labels and workspace for a single step, with fresh checkout and artifact-only data flow | Kept | [Pipeline definition: Steps](../../architecture/pipelines/definition.md#steps) | Planned |
| Per-step service scoping, with a warning when services meet an executor that runs one pod per step | Kept | [Pipeline definition: Steps](../../architecture/pipelines/definition.md#steps) | Planned |
| Per-step switch to turn the default cache off | Kept | [Pipeline definition: Steps](../../architecture/pipelines/definition.md#steps) | Planned |
| Reports key naming files read after the step | Kept | [Pipeline definition: Steps](../../architecture/pipelines/definition.md#steps) | Planned |
| Typed step outputs and file or directory outputs; a reference to a missing output fails before the Flight starts | Improved: declared types, file outputs stored as blobs, loud size errors, checked before start | [Pipeline definition: Steps](../../architecture/pipelines/definition.md#steps) | Planned |
| Step outputs file with key and value lines, passed to later steps as environment variables named by step and key | Improved: limits loud, typed values, no silent cut | [Pipeline definition: Steps](../../architecture/pipelines/definition.md#steps) | Planned |
| Output reference value form usable in deploy, image and verify values and in conditions | Improved: usable in every field | [Pipeline definition: Steps](../../architecture/pipelines/definition.md#steps) | Planned |
| Deploy steps read outputs from earlier steps | Improved: any earlier step in the chain, not only direct needs | [Pipeline definition: Steps](../../architecture/pipelines/definition.md#steps) | Planned |
| Secret-type output kept masked | Kept | [Pipeline definition: Steps](../../architecture/pipelines/definition.md#steps) | Planned |
| Output reaching a template script as a real value, not as literal text | Improved: resolved before the script sees it | [Pipeline definition: Steps](../../architecture/pipelines/definition.md#steps) | Planned |
| Step outputs exposed by template steps to the steps that need them | Kept | [Pipeline definition: Steps](../../architecture/pipelines/definition.md#steps) | Planned |
| Template steps cannot be fetched from by other steps, with a clear error | Kept | [Pipeline definition: Steps](../../architecture/pipelines/definition.md#steps) | Planned |
| Template step that expands a library template with parameters into a group of the template's steps at Flight creation | Kept | [Pipeline definition: Steps](../../architecture/pipelines/definition.md#steps) | Planned |
| Custom step in any language, run from a manifest with typed inputs and outputs, a permission list and a pinned digest, with kits, sandbox and test kit; a step is a directory in Git | Kept | [Pipeline definition: Steps](../../architecture/pipelines/definition.md#steps) | Planned |
| Step-result reuse for steps declared pure when their inputs match, shown as reused and never for deploy steps | Kept | [Pipeline definition: Steps](../../architecture/pipelines/definition.md#steps) | Planned |
| Step fingerprint covering pipeline, Station, timeout, defaults, required library commits, where a secret is kept but not its value, and path plan inputs, deciding reuse or skip | Kept | [Pipeline definition: Steps](../../architecture/pipelines/definition.md#steps) | Planned |
| Database changes from a step: owner-role migration step with checksum and resume from batch, grants steps, application connection refusing schema changes, online steps and contract checks | Kept | [Pipeline definition: Steps](../../architecture/pipelines/definition.md#steps) | Planned |

### Order and conditions

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Steps ordered by needs as a directed graph: one or several earlier steps, independent steps run in parallel by default, and self, duplicate and cycle errors name the cycle | Kept | [Pipeline definition: Order and conditions](../../architecture/pipelines/definition.md#order-and-conditions) | Planned |
| No stages concept; levels are computed for display | Kept | [Pipeline definition: Order and conditions](../../architecture/pipelines/definition.md#order-and-conditions) | Planned |
| Closed when condition on branch, tag, event, input, step output, changed paths and upstream outcome, combined with AND | Improved: conditions stay data; a CEL condition covers the rest and skip reasons are given in words | [Pipeline definition: Order and conditions](../../architecture/pipelines/definition.md#order-and-conditions) | Planned |
| CEL condition on a step over the trigger, inputs and outputs, for what the closed fields cannot say | Replaced by CEL, one expression language for every condition | [Pipeline definition: Order and conditions](../../architecture/pipelines/definition.md#order-and-conditions) | Built |
| Template if condition that keeps or drops a step or list entry by parameter value | Replaced by CEL, one expression language for every condition | [Pipeline definition: Order and conditions](../../architecture/pipelines/definition.md#order-and-conditions) | Built |
| Condition by branch and tag glob lists | Kept | [Pipeline definition: Order and conditions](../../architecture/pipelines/definition.md#order-and-conditions) | Planned |
| Condition on event kind: push, manual, draft, pull request, schedule, webhook, and result trigger | Improved: result-triggered Flights are identified by their true origin, not shown as started by a person | [Pipeline definition: Order and conditions](../../architecture/pipelines/definition.md#order-and-conditions) | Planned |
| A step with a condition does not run in a draft Flight unless the draft event is named | Kept | [Pipeline definition: Order and conditions](../../architecture/pipelines/definition.md#order-and-conditions) | Planned |
| Condition on an input value equals | Kept | [Pipeline definition: Order and conditions](../../architecture/pipelines/definition.md#order-and-conditions) | Planned |
| Condition on a needed step's output equals; an output never written never matches, and a typo is an error, not a skipped step | Improved: a mistyped output name is refused | [Pipeline definition: Order and conditions](../../architecture/pipelines/definition.md#order-and-conditions) | Planned |
| Condition on how needed steps ended: succeeded, failed or always, for clean-up and rollback-style steps | Improved: a skipped need is not counted as failed | [Pipeline definition: Order and conditions](../../architecture/pipelines/definition.md#order-and-conditions) | Planned |
| Path filters with double-star globs, negation, renames counting both paths, and an unknown change running the step | Kept | [Pipeline definition: Order and conditions](../../architecture/pipelines/definition.md#order-and-conditions) | Planned |
| Per-step changed-path rule compared with the newest commit at which the step, as defined, last succeeded, per branch and pipeline file, never only the previous push; a changed step definition invalidates it | Improved: skip reasons shown in words; code not yet launched never skipped after a failed deploy | [Pipeline definition: Order and conditions](../../architecture/pipelines/definition.md#order-and-conditions) | Planned |
| Changed-path filter on scheduled and manual Flights | Improved: they use the last-success base | [Pipeline definition: Order and conditions](../../architecture/pipelines/definition.md#order-and-conditions) | Planned |
| Trigger skipped when its paths did not change since the last passing Flight; a base that failed never lets a later Flight skip | Kept | [Pipeline definition: Order and conditions](../../architecture/pipelines/definition.md#order-and-conditions) | Planned |
| Path-filtered planning for monorepos: skips steps whose paths a push did not touch, keeps every need of an unruled step, judges a pull request against the merge base, refuses drafts and too many steps | Kept | [Pipeline definition: Order and conditions](../../architecture/pipelines/definition.md#order-and-conditions) | Planned |
| Allowed failure never counts as a pass for path skipping; unsure cases resolve to run the step | Kept | [Pipeline definition: Order and conditions](../../architecture/pipelines/definition.md#order-and-conditions) | Planned |
| Sweep that removes old changed-since records after a set time | Kept | [Pipeline definition: Order and conditions](../../architecture/pipelines/definition.md#order-and-conditions) | Planned |
| Required check satisfied by a path-skipped Flight through covered-commit records, with extend and replace behavior defined | Improved: a skipped step reports not applicable to the required check, never a silent pass | [Pull requests and review: Required checks](../../architecture/git/review.md#required-checks) | Planned |
| Fixed evaluation order: condition, run, failure handling | Kept | [Pipeline definition: Order and conditions](../../architecture/pipelines/definition.md#order-and-conditions) | Planned |

### Matrices and loops

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| For-each loops with a cross product over written lists, a list input or a template list or object parameter, with value patterns, caps and at most a few keys | Improved: loop values may hold any characters | [Pipeline definition: Matrices and loops](../../architecture/pipelines/definition.md#matrices-and-loops) | Planned |
| Exclude partial combinations from a loop, each exclusion having to match something | Kept | [Pipeline definition: Matrices and loops](../../architecture/pipelines/definition.md#matrices-and-loops) | Planned |
| Add extra full combinations to a loop | Kept | [Pipeline definition: Matrices and loops](../../architecture/pipelines/definition.md#matrices-and-loops) | Planned |
| Max parallel bound on queued and running loop members, with members waiting their turn | Kept | [Pipeline definition: Matrices and loops](../../architecture/pipelines/definition.md#matrices-and-loops) | Planned |
| Stop-on-first-failure that stops the other members when one fails | Kept | [Pipeline definition: Matrices and loops](../../architecture/pipelines/definition.md#matrices-and-loops) | Planned |
| Continue-for: named members may fail without failing the Flight | Kept | [Pipeline definition: Matrices and loops](../../architecture/pipelines/definition.md#matrices-and-loops) | Planned |
| Serial members one after another, a failure ending the line | Kept | [Pipeline definition: Matrices and loops](../../architecture/pipelines/definition.md#matrices-and-loops) | Planned |
| Loop value forms with each, format, field from a record and default, usable in image, environment, with values, Station labels and cache names | Kept | [Pipeline definition: Matrices and loops](../../architecture/pipelines/definition.md#matrices-and-loops) | Planned |
| Stable member ids and member-carrying environment and output names, so a re-run finds the same steps | Kept | [Pipeline definition: Matrices and loops](../../architecture/pipelines/definition.md#matrices-and-loops) | Planned |
| Fan-in where needing a loop means needing all members; artifacts fetched from every member into directories or from one named member | Kept | [Pipeline definition: Matrices and loops](../../architecture/pipelines/definition.md#matrices-and-loops) | Planned |
| Loops over the typed output of an earlier step as dynamic fan-out, with generated steps validated like written ones | Improved: supported with a cap on members; generated steps previewed before they run | [Pipeline definition: Matrices and loops](../../architecture/pipelines/definition.md#matrices-and-loops) | Planned |
| Large fan-out with thousands of members per step | Improved: members stored as rows of one step, not separate steps | [Pipeline definition: Matrices and loops](../../architecture/pipelines/definition.md#matrices-and-loops) | Planned |
| Member and combination caps and a step limit per Flight | Improved: every cap is a visible setting | [Pipeline definition: Matrices and loops](../../architecture/pipelines/definition.md#matrices-and-loops) | Planned |
| Any step kind, including approval, image, deploy, rollback, rollout and input steps, may loop directly | Improved: no template needed to loop these kinds | [Pipeline definition: Matrices and loops](../../architecture/pipelines/definition.md#matrices-and-loops) | Planned |
| Named step groups expanded over combinations with a concurrency limit | Improved: limits counted before expansion, so oversized expansions are refused cheaply | [Pipeline definition: Matrices and loops](../../architecture/pipelines/definition.md#matrices-and-loops) | Planned |
| Test splitting across shards by timing, with split index and count given to each shard | Kept | [Pipeline definition: Matrices and loops](../../architecture/pipelines/definition.md#matrices-and-loops) | Planned |
| Barriers that synchronize parallel steps and resource constraints on shared resources | Kept | [Pipeline definition: Matrices and loops](../../architecture/pipelines/definition.md#matrices-and-loops) | Planned |

### Inputs and forms

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Typed Flight inputs: string, choice, boolean, number, list, date and date and time, capped in number, with label, placeholder, description, default and required flag | Kept | [Pipeline definition: Inputs and forms](../../architecture/pipelines/definition.md#inputs-and-forms) | Planned |
| Input name pattern, with the environment variable form of every input | Kept | [Pipeline definition: Inputs and forms](../../architecture/pipelines/definition.md#inputs-and-forms) | Planned |
| Further input types beyond the base types: duration, secret reference, file, map, group and repeatable group | Improved: more types than the original offered | [Pipeline definition: Inputs and forms](../../architecture/pipelines/definition.md#inputs-and-forms) | Planned |
| Input checks by pattern with message, number bounds, length bounds and list item bounds | Kept | [Pipeline definition: Inputs and forms](../../architecture/pipelines/definition.md#inputs-and-forms) | Planned |
| Cross-field rules, uniqueness, must-exist and named patterns on inputs | Improved: a hidden field cannot carry an unchecked value | [Pipeline definition: Inputs and forms](../../architecture/pipelines/definition.md#inputs-and-forms) | Planned |
| Canonical form for booleans, numbers, lists, dates and date and times, with size limits and a form state showing which fields are visible, required and valued | Improved: limits shown as settings | [Pipeline definition: Inputs and forms](../../architecture/pipelines/definition.md#inputs-and-forms) | Planned |
| Choice options as a fixed list or live from Git branches, tags, images, image tags, environments and Station pools, with search, version-order filter and cache time, filtered by the asker's permission | Improved: caches keyed per Organization | [Pipeline definition: Inputs and forms](../../architecture/pipelines/definition.md#inputs-and-forms) | Planned |
| Further option sources beyond the first set: commits, pull requests, registry tags, chart and package versions, Flights, artifacts, work items, people, groups, last success, outside lookups | Improved: more sources than the original offered | [Pipeline definition: Inputs and forms](../../architecture/pipelines/definition.md#inputs-and-forms) | Planned |
| Option lookups never block the form: debounce, paging, caching, circuit breaker and as-of time | Improved: cache keyed per Organization | [Pipeline definition: Inputs and forms](../../architecture/pipelines/definition.md#inputs-and-forms) | Planned |
| Multiple selection and custom values outside a looked-up list | Kept | [Pipeline definition: Inputs and forms](../../architecture/pipelines/definition.md#inputs-and-forms) | Planned |
| Conditional field visibility, required, enabled and default rules, with dependencies tracked, circular references refused and a hidden input taking its default | Replaced by CEL, one expression language for every condition | [Pipeline definition: Inputs and forms](../../architecture/pipelines/definition.md#inputs-and-forms) | Built |
| Computed default for an input | Replaced by a CEL expression | [Pipeline definition: Inputs and forms](../../architecture/pipelines/definition.md#inputs-and-forms) | Built |
| Option source parameter that is itself an expression over other inputs | Replaced by a CEL expression | [Pipeline definition: Inputs and forms](../../architecture/pipelines/definition.md#inputs-and-forms) | Built |
| Input default taken from a named variable, with locks refusing other values and an explicit binding of an input or parameter to a variable | Kept | [Pipeline definition: Inputs and forms](../../architecture/pipelines/definition.md#inputs-and-forms) | Planned |
| One input definition drawn as a form on the web and used by command line, API, MCP, schedules and webhooks; the server runs the same checks on every start path | Improved: the server re-checks every value on every path | [Pipeline definition: Inputs and forms](../../architecture/pipelines/definition.md#inputs-and-forms) | Planned |
| Required input without a default blocks push and pull request triggers; schedules and webhooks must supply it | Kept | [Pipeline definition: Inputs and forms](../../architecture/pipelines/definition.md#inputs-and-forms) | Planned |
| Show the inputs a pipeline declares at a ref so a start form can be drawn | Kept | [Pipeline definition: Inputs and forms](../../architecture/pipelines/definition.md#inputs-and-forms) | Planned |
| Work a start form out for the answers so far: fields shown, values, live options paged per field, problems and what is missing | Kept | [Pipeline definition: Inputs and forms](../../architecture/pipelines/definition.md#inputs-and-forms) | Planned |
| Form shows a plan preview of what will run before the Flight starts, also from a command line form command | Kept | [Pipeline definition: Inputs and forms](../../architecture/pipelines/definition.md#inputs-and-forms) | Planned |
| Publish a JSON Schema of the start form values for a ref and pipeline file | Kept | [Pipeline definition: Inputs and forms](../../architecture/pipelines/definition.md#inputs-and-forms) | Planned |
| Validate start-form answers as a start would without starting, returning problems by input name and the values that would be used | Kept | [Pipeline definition: Inputs and forms](../../architecture/pipelines/definition.md#inputs-and-forms) | Planned |
| Live summary, pre-filled link and last answers on the start form | Kept | [Pipeline definition: Inputs and forms](../../architecture/pipelines/definition.md#inputs-and-forms) | Planned |
| Named input presets stored as files in Git, layered and combined with event values | Kept | [Pipeline definition: Inputs and forms](../../architecture/pipelines/definition.md#inputs-and-forms) | Planned |
| Run forms as rich as a web app with a large lookup catalog, one form model on every pipeline object | Kept | [Pipeline definition: Inputs and forms](../../architecture/pipelines/definition.md#inputs-and-forms) | Planned |
| Inputs recorded with the Flight and visible to viewers, never for secrets | Kept | [Pipeline definition: Inputs and forms](../../architecture/pipelines/definition.md#inputs-and-forms) | Planned |
| Inputs stored with their chosen label and fetch time; a re-run validates them again | Improved: label and fetch time stored with the input | [Pipeline definition: Inputs and forms](../../architecture/pipelines/definition.md#inputs-and-forms) | Planned |
| Input step answers recorded with who answered | Kept | [Pipeline definition: Inputs and forms](../../architecture/pipelines/definition.md#inputs-and-forms) | Planned |
| Answer card for a waiting input step, with a deadline | Kept | [Pipeline definition: Inputs and forms](../../architecture/pipelines/definition.md#inputs-and-forms) | Planned |
| Answer an input step that waits mid-Flight, accepted only from the people the step names and checked like Flight inputs | Kept | [Pipeline definition: Inputs and forms](../../architecture/pipelines/definition.md#inputs-and-forms) | Planned |
| Resolve the fields, options and problems of a waiting input step for the answers so far | Kept | [Pipeline definition: Inputs and forms](../../architecture/pipelines/definition.md#inputs-and-forms) | Planned |
| List input steps waiting for a person's answers across visible repositories, each question shown as untrusted text with its fields | Kept | [Pipeline definition: Inputs and forms](../../architecture/pipelines/definition.md#inputs-and-forms) | Planned |
| The person who started a Flight may not answer its gate | Kept | [Pipeline definition: Inputs and forms](../../architecture/pipelines/definition.md#inputs-and-forms) | Planned |
| An agent session can relay an input step's answers | Kept | [Pipeline definition: Inputs and forms](../../architecture/pipelines/definition.md#inputs-and-forms) | Planned |

### Variables and outputs

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Variables at Organization, group, Project and repository levels, for everything or one environment, with typed values, descriptions and an optimistic version; the nearest level wins and a lock with a reason binds everything below | Improved: scopes, locks and history at every level | [Pipeline definition: Variables and outputs](../../architecture/pipelines/definition.md#variables-and-outputs) | Planned |
| Variable types: string, number, boolean, list, map, secret reference and connection; deleting a variable restores the overridden value | Kept | [Pipeline definition: Variables and outputs](../../architecture/pipelines/definition.md#variables-and-outputs) | Planned |
| Variables reach a step only when named explicitly | Kept | [Pipeline definition: Variables and outputs](../../architecture/pipelines/definition.md#variables-and-outputs) | Planned |
| Effective variable view for a repository and environment showing the whole chain: winning value, level, overridden values struck through, lock and reason, also while building a pipeline | Kept | [Pipeline definition: Variables and outputs](../../architecture/pipelines/definition.md#variables-and-outputs) | Planned |
| Variables page by level with scope, name, type, value, source, what it overrides and a lock badge, with actions to override, change, lock with reason, unlock, delete and add | Kept | [Pipeline definition: Variables and outputs](../../architecture/pipelines/definition.md#variables-and-outputs) | Planned |
| List variables at a level with what each inherits and whether the level may override it | Kept | [Pipeline definition: Variables and outputs](../../architecture/pipelines/definition.md#variables-and-outputs) | Planned |
| Set and delete variables at a level; lock and unlock by an administrator of that level with a required reason | Kept | [Pipeline definition: Variables and outputs](../../architecture/pipelines/definition.md#variables-and-outputs) | Planned |
| Variable values recorded at Flight start with the chain of levels considered, lock state and which steps used each; a re-run repeats and shows the original values | Kept | [Pipeline definition: Variables and outputs](../../architecture/pipelines/definition.md#variables-and-outputs) | Planned |
| Variable change history of who, action and old and new value as text, never the content a secret reference points at, and never removed | Kept | [Pipeline definition: Variables and outputs](../../architecture/pipelines/definition.md#variables-and-outputs) | Planned |
| Project facts offered as variables: project name, environments, protection and registry | Kept | [Pipeline definition: Variables and outputs](../../architecture/pipelines/definition.md#variables-and-outputs) | Planned |
| Standard variables for Flight id and number, Project, pipeline, step, attempt, event, ref, branch, tag, commit, commit time, pull request, input and loop values and library paths, with documented precedence | Kept | [Pipeline definition: Variables and outputs](../../architecture/pipelines/definition.md#variables-and-outputs) | Planned |
| Environment given to steps: unbuffered output setting, job environment, secrets resolved on the Station, platform variables and tools path | Kept | [Pipeline definition: Variables and outputs](../../architecture/pipelines/definition.md#variables-and-outputs) | Planned |
| Declared typed outputs on any step, written to an outputs file and read by later steps through conditions, value forms and environment | Kept | [Pipeline definition: Variables and outputs](../../architecture/pipelines/definition.md#variables-and-outputs) | Planned |
| Typed outputs for custom steps: string, number, boolean, list, record and secret, with a size limit refused loudly | Kept | [Pipeline definition: Variables and outputs](../../architecture/pipelines/definition.md#variables-and-outputs) | Planned |
| Closed value forms for step output, Flight fact, input, parameter, loop value and deployment fact, each with an optional format | Kept | [Pipeline definition: Variables and outputs](../../architecture/pipelines/definition.md#variables-and-outputs) | Planned |

### Step kinds

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Closed list of step kinds: plain, approval, input, lookup, image, deploy, rollout, rollback, verify, AI, plus a server-settled gate | Improved: one closed list of kinds, each with a typed contract | [Pipeline definition: Step kinds](../../architecture/pipelines/definition.md#step-kinds) | Planned |
| Release, promote and analysis step kinds | Replaced by deploy and verify steps; the old kinds are refused with a message naming the supported way | [Pipeline definition: Step kinds](../../architecture/pipelines/definition.md#step-kinds) | Planned |
| Executors by step kind: Station for scripts, images and AI; server and people for approvals and inputs; deployment Station for deploy, rollout, rollback and verify | Kept | [Pipeline definition: Step kinds](../../architecture/pipelines/definition.md#step-kinds) | Planned |
| Approval step with a required message, approver groups and users narrowing who may decide, a count of distinct approvals, quorum, expiry and rejection by any permitted person | Kept | [Pipeline definition: Step kinds](../../architecture/pipelines/definition.md#step-kinds) | Planned |
| Approval timeout up to a long maximum, with a default of one day | Kept | [Pipeline definition: Step kinds](../../architecture/pipelines/definition.md#step-kinds) | Planned |
| Approval linked to a deployment shows the live rollout and rejects itself if the rollout aborts | Kept | [Pipeline definition: Step kinds](../../architecture/pipelines/definition.md#step-kinds) | Planned |
| Input step that pauses mid-Flight and asks typed fields, with a timeout that fails or takes defaults; answers become step outputs, answered by web, command line, API, MCP or chat | Kept | [Pipeline definition: Step kinds](../../architecture/pipelines/definition.md#step-kinds) | Planned |
| Lookup step: sandboxed, time-limited producer of an option list, with size caps, no secrets and no network by default | Kept | [Pipeline definition: Step kinds](../../architecture/pipelines/definition.md#step-kinds) | Planned |
| AI step with instructions, a prompt, step and artifact inputs and schema-typed outputs from a configured model, with the provider key staying on the Station | Kept | [Pipeline definition: Step kinds](../../architecture/pipelines/definition.md#step-kinds) | Planned |
| Image step that builds, scans, produces a bill of materials, signs and pushes multi-architecture images, with keys for context, file, target, platforms, build arguments, secrets, tags, push, cache, provenance, sign and scan | Kept | [Pipeline definition: Step kinds](../../architecture/pipelines/definition.md#step-kinds) | Planned |
| Keyless image signing with a certificate and transparency log | Improved: offered as a signing option once the identity and transparency parts are built | [Pipeline definition: Step kinds](../../architecture/pipelines/definition.md#step-kinds) | Planned |
| Deploy step that commits a version to the delivery source and waits for the target to be healthy, with write-back commit, sync, health and rollout watch | Kept | [Pipeline definition: Step kinds](../../architecture/pipelines/definition.md#step-kinds) | Planned |
| Deploy value forms taking version, tag, digest or value from an output, the Flight or an input | Kept | [Pipeline definition: Step kinds](../../architecture/pipelines/definition.md#step-kinds) | Planned |
| Deploy address and preview link taken from a step output and validated as a web address | Kept | [Pipeline definition: Step kinds](../../architecture/pipelines/definition.md#step-kinds) | Planned |
| Deploy to a specific revision, source or other target | Improved: offered as a documented deploy option instead of refused | [Pipeline definition: Step kinds](../../architecture/pipelines/definition.md#step-kinds) | Planned |
| Rollout control steps promote, promote fully, abort and retry, with an until condition and pauses, run as short idempotent action jobs | Kept | [Pipeline definition: Step kinds](../../architecture/pipelines/definition.md#step-kinds) | Planned |
| Abort a rollout when the Flight is canceled by a person | Kept | [Pipeline definition: Step kinds](../../architecture/pipelines/definition.md#step-kinds) | Planned |
| Rollback step that reverts a Launch on a failed guard, with an abort-first option | Kept | [Pipeline definition: Step kinds](../../architecture/pipelines/definition.md#step-kinds) | Planned |
| Rollback Flight started by a person carrying a restore payload, with emergency and break-glass flags, never written in a file | Improved: rollback is never blocked by policy, lock or freeze | [Pipeline definition: Step kinds](../../architecture/pipelines/definition.md#step-kinds) | Planned |
| Verify step with metrics, logs, baselines, sensitivity and on-fail and on-inconclusive actions, with analysis folded into it | Kept | [Pipeline definition: Step kinds](../../architecture/pipelines/definition.md#step-kinds) | Planned |
| Built-in HTTP and TCP health checks inside verify metrics | Kept | [Pipeline definition: Step kinds](../../architecture/pipelines/definition.md#step-kinds) | Planned |
| Warning for deploys that serve live traffic before verification has run | Kept | [Pipeline definition: Step kinds](../../architecture/pipelines/definition.md#step-kinds) | Planned |
| Gate step added by the server for the standing inspection verdict, never written in a file | Kept | [Pipeline definition: Step kinds](../../architecture/pipelines/definition.md#step-kinds) | Planned |
| Check steps added by the standing inspection, marked as server-added | Kept | [Pipeline definition: Step kinds](../../architecture/pipelines/definition.md#step-kinds) | Planned |
| Custom step expanded into one step carrying its manifest permissions | Kept | [Pipeline definition: Step kinds](../../architecture/pipelines/definition.md#step-kinds) | Planned |
| Infrastructure step: plan, Clearance, then apply the reviewed plan | Kept | [Delivery: Infrastructure as code](../../architecture/pipelines/delivery.md#infrastructure-as-code) | Planned |
| Toggle switch step with verified ramps and auto-revert | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Resource step that applies any Kubernetes object and waits for a CEL condition, with cleanup modes | Replaced by a custom step from the shared library | [Pipeline definition: Step kinds](../../architecture/pipelines/definition.md#step-kinds) | Planned |
| HTTP step and daemon step | Replaced by a custom step from the shared library | [Pipeline definition: Step kinds](../../architecture/pipelines/definition.md#step-kinds) | Planned |
| Publish step for a built artifact or release | Replaced by a custom step from the shared library | [Pipeline definition: Step kinds](../../architecture/pipelines/definition.md#step-kinds) | Planned |
| Wait step that waits for a time or an outside event and holds no Station | Replaced by a custom step from the shared library | [Pipeline definition: Step kinds](../../architecture/pipelines/definition.md#step-kinds) | Planned |
| Outside step that runs or awaits a job in another system, with outside Flights listed beside native ones, gates on outside systems, observe and migrate | Replaced by a custom step from the shared library | [Pipeline definition: Step kinds](../../architecture/pipelines/definition.md#step-kinds) | Planned |
| Performance-testing step | Replaced by a custom step from the shared library | [Pipeline definition: Step kinds](../../architecture/pipelines/definition.md#step-kinds) | Planned |
| Chaos steps during CI, seeded and opt-in, never on required checks | Replaced by a custom step from the shared library | [Pipeline definition: Step kinds](../../architecture/pipelines/definition.md#step-kinds) | Planned |
| Container-graph steps with artifacts between its parts | Replaced by plain steps ordered by needs with artifacts fetched between them | [Pipeline definition: Step kinds](../../architecture/pipelines/definition.md#step-kinds) | Planned |
| Group step as a named set of steps | Replaced by a library template step expanded into a group | [Pipeline definition: Step kinds](../../architecture/pipelines/definition.md#step-kinds) | Planned |
| Expand step that generates steps | Replaced by matrix loops over an earlier step's typed output, with a preview of generated steps | [Pipeline definition: Step kinds](../../architecture/pipelines/definition.md#step-kinds) | Planned |
| Dynamic pipeline generation: a step written in the user's own language produces further steps or stages for the same Flight, checked against the same limits and rules as steps written in the file | Improved: generated steps are shown in a preview and recorded with the step that produced them | [Pipeline definition: Step kinds](../../architecture/pipelines/definition.md#step-kinds) | Planned |

### Resources and placement

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Step resources of CPU and memory with requests and limits, with defaults that apply when none are written | Kept | [Pipeline definition: Resources and placement](../../architecture/pipelines/definition.md#resources-and-placement) | Planned |
| Automatic step sizing learned from the peaks of earlier attempts, with named size hints | Improved: sizes shown beside the step with the evidence they came from | [Pipeline definition: Resources and placement](../../architecture/pipelines/definition.md#resources-and-placement) | Planned |
| Restricted-profile database images for services | Kept | [Pipeline definition: Resources and placement](../../architecture/pipelines/definition.md#resources-and-placement) | Planned |
| Run on Windows or macOS Stations | Improved: Station operating system and architecture are selectable labels | [Pipeline definition: Resources and placement](../../architecture/pipelines/definition.md#resources-and-placement) | Planned |
| Capacity-aware placement using free CPU and memory | Improved: placement considers free capacity and shows why a step waits | [Pipeline definition: Resources and placement](../../architecture/pipelines/definition.md#resources-and-placement) | Planned |

### Validation and limits

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Unknown or not-yet-supported keys refused with a hint naming the nearest valid key or the borrowed name from other systems | Improved: errors also give the column and the closest valid key | [Pipeline definition: Validation and limits](../../architecture/pipelines/definition.md#validation-and-limits) | Planned |
| Template-only keys and other stray keys left in an ordinary file are refused, not silently ignored | Improved: refused with a clear error | [Pipeline definition: Validation and limits](../../architecture/pipelines/definition.md#validation-and-limits) | Planned |
| Step keys not allowed on a step kind are refused with a long message | Kept | [Pipeline definition: Validation and limits](../../architecture/pipelines/definition.md#validation-and-limits) | Planned |
| Plain-language errors with file, library, line, column, key path and code, sorted by line, with a hint for tab characters and a suggested fix | Improved: column always given; schema version handled in one place | [Pipeline definition: Validation and limits](../../architecture/pipelines/definition.md#validation-and-limits) | Planned |
| Pipeline file records the minimum schema it requires, so an older server refuses a newer file and names the key instead of misreading it | Improved: each cell upgrades on its own and refuses newer keys by name | [Pipeline definition: Validation and limits](../../architecture/pipelines/definition.md#validation-and-limits) | Planned |
| Caps on pipeline file size and YAML depth and element count, with plain messages | Improved: every cap is a visible setting | [Pipeline definition: Validation and limits](../../architecture/pipelines/definition.md#validation-and-limits) | Planned |
| Anchors, aliases, merge keys and includes refused with a clear error advising defaults or a template | Improved: clear error naming the supported way to reuse | [Pipeline definition: Validation and limits](../../architecture/pipelines/definition.md#validation-and-limits) | Planned |
| Parsing cost bounded before expansion: step count, path-filter cost, template nesting, derived-default size, template fan-out and long deploy chains | Improved: every limit visible and checked first | [Pipeline definition: Validation and limits](../../architecture/pipelines/definition.md#validation-and-limits) | Planned |
| Raw step and expanded step caps | Improved: every limit is a visible setting | [Pipeline definition: Validation and limits](../../architecture/pipelines/definition.md#validation-and-limits) | Planned |
| Step id pattern and expanded id length | Kept | [Pipeline definition: Validation and limits](../../architecture/pipelines/definition.md#validation-and-limits) | Planned |
| Duplicate keys, steps, containers, parameters, inputs and artifacts refused | Kept | [Pipeline definition: Validation and limits](../../architecture/pipelines/definition.md#validation-and-limits) | Planned |
| Needs errors: self, missing, listed twice, and cycles reported once at the step line | Kept | [Pipeline definition: Validation and limits](../../architecture/pipelines/definition.md#validation-and-limits) | Planned |
| Output-test rules, with a warning and never an error when no step writes the named output | Kept | [Pipeline definition: Validation and limits](../../architecture/pipelines/definition.md#validation-and-limits) | Planned |
| Timeout ranges per step kind | Improved: every range is a visible setting | [Pipeline definition: Validation and limits](../../architecture/pipelines/definition.md#validation-and-limits) | Planned |
| Retry ranges: count, wait, backoff and delay cap | Improved: every range is a visible setting | [Pipeline definition: Validation and limits](../../architecture/pipelines/definition.md#validation-and-limits) | Planned |
| Name patterns for pipelines, steps, descriptions, containers, inputs, parameters, libraries, templates, lanes, webhooks and artifacts | Kept | [Pipeline definition: Validation and limits](../../architecture/pipelines/definition.md#validation-and-limits) | Planned |
| Reserved environment name prefixes; secrets and environment cannot both set a name | Kept | [Pipeline definition: Validation and limits](../../architecture/pipelines/definition.md#validation-and-limits) | Planned |
| Container rules: image required, readiness and command only for services, reserved names | Kept | [Pipeline definition: Validation and limits](../../architecture/pipelines/definition.md#validation-and-limits) | Planned |
| Loop caps on keys, values, combinations and members; exclude, add and continue-for must match | Improved: every cap is a visible setting | [Pipeline definition: Validation and limits](../../architecture/pipelines/definition.md#validation-and-limits) | Planned |
| Path pattern rules: size, count, no parent segments, include and ignore never both | Improved: every limit is a visible setting | [Pipeline definition: Validation and limits](../../architecture/pipelines/definition.md#validation-and-limits) | Planned |
| Trigger rules: push needs branches or tags; pull request filters by target branch only; lane and supersede are exclusive | Kept | [Pipeline definition: Validation and limits](../../architecture/pipelines/definition.md#validation-and-limits) | Planned |
| Image, deploy and verify validation rules, including interval and timeout consistency | Kept | [Pipeline definition: Validation and limits](../../architecture/pipelines/definition.md#validation-and-limits) | Planned |
| Validation refuses a service that cannot start under the restricted profile | Improved: caught at validate | [Pipeline definition: Validation and limits](../../architecture/pipelines/definition.md#validation-and-limits) | Planned |
| Non-blocking warnings: cache lint, service started for several steps, live traffic before verification, an output no step writes | Kept | [Pipeline definition: Validation and limits](../../architecture/pipelines/definition.md#validation-and-limits) | Planned |
| Validate a pipeline on the server through the API and the editor with the same parser, optionally expanding templates, with an input size cap | Kept | [Pipeline definition: Validation and limits](../../architecture/pipelines/definition.md#validation-and-limits) | Planned |
| Check pipeline text without running it, optionally against a repository, returning warnings such as a pull request filter that can never match | Kept | [Pipeline definition: Validation and limits](../../architecture/pipelines/definition.md#validation-and-limits) | Planned |
| Validate offline from the command line with library directories, skipping server-only checks, with project and resolved JSON output | Kept | [Pipeline definition: Validation and limits](../../architecture/pipelines/definition.md#validation-and-limits) | Planned |
| Resolved view that expands templates offline, shows the origin of every line and prints one precedence rule | Improved: expansion works without extra flags and every line shows its origin | [Pipeline definition: Validation and limits](../../architecture/pipelines/definition.md#validation-and-limits) | Planned |
| Offline template expansion matches the server's exactly | Kept | [Pipeline definition: Validation and limits](../../architecture/pipelines/definition.md#validation-and-limits) | Planned |
| Bind and preview a pipeline with defaults to show the step graph before any Flight | Kept | [Pipeline definition: Validation and limits](../../architecture/pipelines/definition.md#validation-and-limits) | Planned |
| Dry-run preview of generated pipeline steps | Kept | [Pipeline definition: Validation and limits](../../architecture/pipelines/definition.md#validation-and-limits) | Planned |
| Pipeline checks for deadlocks, unreachable steps and impossible conditions before any Flight | Kept | [Pipeline definition: Validation and limits](../../architecture/pipelines/definition.md#validation-and-limits) | Planned |
| Print the typed graph of a pipeline as JSON; file and code front ends must print identical graphs | Kept | [Pipeline definition: Validation and limits](../../architecture/pipelines/definition.md#validation-and-limits) | Planned |
| Published JSON Schema of the pipeline file for editors, served publicly and checked against drift | Improved: covers every key, step kind and condition | [Pipeline definition: Validation and limits](../../architecture/pipelines/definition.md#validation-and-limits) | Planned |
| Pipeline reference with every key, its meaning and worked examples, available to people and as a tool for agents | Kept | [Pipeline definition: Validation and limits](../../architecture/pipelines/definition.md#validation-and-limits) | Planned |
| Reference documentation and parser kept equal by an automatic test | Improved: the reference is generated from the same definition the parser reads | [Pipeline definition: Validation and limits](../../architecture/pipelines/definition.md#validation-and-limits) | Planned |
| Syntax-change safeguards: non-failing warnings, alias table, golden fixtures, schema and docs updated together | Kept | [Pipeline definition: Validation and limits](../../architecture/pipelines/definition.md#validation-and-limits) | Planned |
| Moving stable label for templates is not offered | Kept | [Pipeline definition: Validation and limits](../../architecture/pipelines/definition.md#validation-and-limits) | Planned |
| Lint of inline scripts and formatting commands that check, fix or extract them, with a convention that step logic lives in tested files | Kept | [Pipeline definition: Validation and limits](../../architecture/pipelines/definition.md#validation-and-limits) | Planned |
| Pipeline lint rules such as secret in pipeline and unpinned image, reported as findings | Kept | [Pipeline definition: Validation and limits](../../architecture/pipelines/definition.md#validation-and-limits) | Planned |
| One test command that covers steps, templates and policies | Improved: one command covers steps, templates and policies | [Pipeline definition: Validation and limits](../../architecture/pipelines/definition.md#validation-and-limits) | Planned |
| Command-line parity for outside pipelines: test, explain and outside verbs | Kept | [Pipeline definition: Validation and limits](../../architecture/pipelines/definition.md#validation-and-limits) | Planned |

### Expressions

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| CEL decisions with a typed yes or no result, no loops or side effects, and a cost limit | Kept | [Pipeline definition: Expressions](../../architecture/pipelines/definition.md#expressions) | Built |
| Second expression language producing text and lists, with its own built-ins, size cap and a check refusing the wrong language for a field | Replaced by CEL, one expression language for every field | [Pipeline definition: Expressions](../../architecture/pipelines/definition.md#expressions) | Built |
| Expressions checked when saved for type and cost | Kept | [Pipeline definition: Expressions](../../architecture/pipelines/definition.md#expressions) | Built |
| Conditions over arbitrary data with payload, variables, boolean logic and regular expressions | Replaced by CEL, one language in every field | [Pipeline definition: Expressions](../../architecture/pipelines/definition.md#expressions) | Built |
| Numeric and pattern tests on outputs and inputs, such as greater than, matches and in a set | Kept | [Pipeline definition: Expressions](../../architecture/pipelines/definition.md#expressions) | Built |
| Status logic across steps, such as succeeded, failed, skipped and omitted | Kept | [Pipeline definition: Expressions](../../architecture/pipelines/definition.md#expressions) | Built |
| Expression-driven retry, approval and gate conditions | Replaced by CEL, one language in every field | [Pipeline definition: Expressions](../../architecture/pipelines/definition.md#expressions) | Built |
| Computed values for environment, step inputs, tags and image names | Improved: a general computed value replaces a single format substitution | [Pipeline definition: Expressions](../../architecture/pipelines/definition.md#expressions) | Planned |
| Expressions as whole-field values in the pipeline-file fields that take one | Kept | [Pipeline definition: Expressions](../../architecture/pipelines/definition.md#expressions) | Planned |
| Each expression field declares the values it may read: trigger and inputs, event body and headers, finished Flight, the form and the person, or the change | Improved: each field's readable values are declared and listed | [Pipeline definition: Expressions](../../architecture/pipelines/definition.md#expressions) | Planned |
| Event filters, event-to-input mappings and dedupe keys over the event body, headers and source | Replaced by CEL | [Pipeline definition: Expressions](../../architecture/pipelines/definition.md#expressions) | Built |
| Result-trigger filters and mappings over the finished Flight, its outputs and Launch | Replaced by CEL | [Pipeline definition: Expressions](../../architecture/pipelines/definition.md#expressions) | Built |
| Form context of inputs, the current person with groups, and the Flight event, for input visibility, computed defaults and option parameters | Replaced by CEL | [Pipeline definition: Expressions](../../architecture/pipelines/definition.md#expressions) | Built |
| Verification rules, verify placeholders, routing matches and access rules written as expressions | Replaced by CEL | [Pipeline definition: Expressions](../../architecture/pipelines/definition.md#expressions) | Built |
| Notification text and policy conditions written as expressions, and dynamic pipeline generation from Flight data | Replaced by CEL | [Pipeline definition: Expressions](../../architecture/pipelines/definition.md#expressions) | Built |
| Expression-driven change risk weights and standard-change conditions over the change, service, component, environment, Flight and variables | Kept | [Pipeline definition: Expressions](../../architecture/pipelines/definition.md#expressions) | Built |
| Expression-driven transforms for software inventory records over record and value | Kept | [Pipeline definition: Expressions](../../architecture/pipelines/definition.md#expressions) | Built |
| Converter from the retired event filter and mapping language to CEL, keeping the original text and never evaluating it | Replaced by CEL, the retired event language is converted once | [Pipeline definition: Expressions](../../architecture/pipelines/definition.md#expressions) | Built |
| Shared helper functions for path walk, comparisons, membership, text, pattern match, glob, default, join, dates, hash, encoding and version | Improved: dates, hashes, encoding and version helpers added | [Pipeline definition: Expressions](../../architecture/pipelines/definition.md#expressions) | Built |
| Standard CEL library with optional types and literal-pattern limits | Kept | [Pipeline definition: Expressions](../../architecture/pipelines/definition.md#expressions) | Built |
| Evaluation work budget, timeout, depth, length, result size and per-owner and global limits, run sandboxed | Improved: every limit is a visible setting | [Pipeline definition: Expressions](../../architecture/pipelines/definition.md#expressions) | Built |
| Compile cache of programs shared across evaluations | Kept | [Pipeline definition: Expressions](../../architecture/pipelines/definition.md#expressions) | Built |
| JSON Schema check of event bodies with a size cap and no remote references | Kept | [Pipeline definition: Expressions](../../architecture/pipelines/definition.md#expressions) | Built |
| One documentation page listing every expression field, its readable values and worked examples | Improved: one language, one page | [Pipeline definition: Expressions](../../architecture/pipelines/definition.md#expressions) | Planned |
| Expression coverage that matches or beats the major CI products in every place a value is computed | Kept | [Pipeline definition: Expressions](../../architecture/pipelines/definition.md#expressions) | Planned |

### Import from other systems

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Importer translating pipeline files of other CI systems one way into a proposed pipeline, with a finding per construct and golden tests | Kept | [Pipeline definition: Import from other systems](../../architecture/pipelines/definition.md#import-from-other-systems) | Planned |
| Importer detects the source format from file name and first bytes | Kept | [Pipeline definition: Import from other systems](../../architecture/pipelines/definition.md#import-from-other-systems) | Planned |
| Importer reads hosted workflow files, with triggers, matrix, services, containers, concurrency, permissions, environment, needs and outputs | Kept | [Pipeline definition: Import from other systems](../../architecture/pipelines/definition.md#import-from-other-systems) | Planned |
| Importer reads stage-based YAML, with extends and anchors translated and remote includes needing a person | Kept | [Pipeline definition: Import from other systems](../../architecture/pipelines/definition.md#import-from-other-systems) | Planned |
| Importer reads declarative scripted pipelines, with fully scripted pipelines flagged and stages listed | Kept | [Pipeline definition: Import from other systems](../../architecture/pipelines/definition.md#import-from-other-systems) | Planned |
| Importer reads job-and-workflow configuration, with approval jobs becoming approval steps and shared packages needing a person | Kept | [Pipeline definition: Import from other systems](../../architecture/pipelines/definition.md#import-from-other-systems) | Planned |
| Importer reads task-pipeline files with deployment jobs, schedules and pull request triggers | Kept | [Pipeline definition: Import from other systems](../../architecture/pipelines/definition.md#import-from-other-systems) | Planned |
| Importer classifies each construct as exact, different or needing a person, with a next action, so nothing is dropped silently or invented | Kept | [Pipeline definition: Import from other systems](../../architecture/pipelines/definition.md#import-from-other-systems) | Planned |
| Importer guide page generated from the same construct tables | Kept | [Pipeline definition: Import from other systems](../../architecture/pipelines/definition.md#import-from-other-systems) | Planned |
| Importer dry mode that reports without creating a pipeline | Kept | [Pipeline definition: Import from other systems](../../architecture/pipelines/definition.md#import-from-other-systems) | Planned |
| Dry import disables delivering steps until one switch is turned on, found by command patterns and environment or job-name words | Kept | [Pipeline definition: Import from other systems](../../architecture/pipelines/definition.md#import-from-other-systems) | Planned |
| Importer rewrites plain jobs onto the built-in templates, with a per-job override and an opt-out, unless matrix, services, secrets, artifacts, environment or approval make the job different | Kept | [Pipeline definition: Import from other systems](../../architecture/pipelines/definition.md#import-from-other-systems) | Planned |
| Importer maps common hosted actions to built-in steps by name, with unknown ones needing a person | Kept | [Pipeline definition: Import from other systems](../../architecture/pipelines/definition.md#import-from-other-systems) | Planned |
| Importer converts matrix include, exclude, cancel-on-first-failure and max-parallel, with computed matrices needing a person | Kept | [Pipeline definition: Import from other systems](../../architecture/pipelines/definition.md#import-from-other-systems) | Planned |
| Importer converts approvals, services and variables | Kept | [Pipeline definition: Import from other systems](../../architecture/pipelines/definition.md#import-from-other-systems) | Planned |
| Importer maps source secrets to secret store references by name, never values | Kept | [Pipeline definition: Import from other systems](../../architecture/pipelines/definition.md#import-from-other-systems) | Planned |
| Importer offers fixes for missing images and untranslatable conditions and writes a report of findings with code, class, message, next action, file, line and step | Kept | [Pipeline definition: Import from other systems](../../architecture/pipelines/definition.md#import-from-other-systems) | Planned |
| Importer from the command line writes the first proposal as the pipeline file and the rest into a folder, with saved report, JSON output and refusal to overwrite without force; the same import serves the API | Kept | [Pipeline definition: Import from other systems](../../architecture/pipelines/definition.md#import-from-other-systems) | Planned |
| Importer advice to unshallow in the script where history is needed | Improved: shallow clone is the default and history depth is a checkout option | [Pipeline definition: Import from other systems](../../architecture/pipelines/definition.md#import-from-other-systems) | Planned |
| Importer readers never run, fetch, include or evaluate anything from the files they read, with limits on file count and total bytes | Improved: every limit is a visible setting | [Pipeline definition: Import from other systems](../../architecture/pipelines/definition.md#import-from-other-systems) | Planned |
| Source reference log of which public documentation each construct came from | Kept | [Pipeline definition: Import from other systems](../../architecture/pipelines/definition.md#import-from-other-systems) | Planned |
| Another product's actions, plugins and step images are never run; importers only translate | Kept | [Pipeline definition: Import from other systems](../../architecture/pipelines/definition.md#import-from-other-systems) | Planned |
| Importers for other CI systems' input sets and Stations, with an assistant for older controller-based systems and workflow-engine imports | Kept | [Pipeline definition: Import from other systems](../../architecture/pipelines/definition.md#import-from-other-systems) | Planned |
| Recreate a replaced Git host's CI as scoped pipelines | Kept | [Pipeline definition: Import from other systems](../../architecture/pipelines/definition.md#import-from-other-systems) | Planned |
| Adapters for outside registries, artifact stores and analysis tools, with results in the same findings, gates and reports | Kept | [Pipeline definition: Import from other systems](../../architecture/pipelines/definition.md#import-from-other-systems) | Planned |
