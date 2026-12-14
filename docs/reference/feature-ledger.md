---
title: "Feature ledger"
level: reference
status: next
question: "Which capabilities of the original Launchway does the rebuild keep, improve or replace, and where is each specified?"
---

# Feature ledger

**Question.** Which capabilities of the original Launchway does the rebuild keep, improve or replace, and where is each specified?

The rebuild loses no capability of the original. This page lists every capability of the original's pipelines, delivery, Stations, shared library, extensions and Git hosting, one row each, with what the rebuild does with it and the section that specifies it. Each Outcome is one of:

- **Kept**: the rebuild does the same.
- **Improved**: the rebuild does it with a change stated in the row.
- **Replaced by**: another capability covers the need, named in the row.

Status is **Planned** (specified, not built), **Building** (on a branch or partly on `main`) or **Built** (on `main`, carried by the kernel part linked). A row that names a planned capability does not describe working software.

Capabilities the original promised but never finished are listed with the outcome the rebuild gives them. Decisions that affect a row, made on 2026-12-13, are on [decisions](../open-decisions.md); the order of work is on the [roadmap](../roadmap.md).

**Up:** [Reference](index.md) · [Roadmap](../roadmap.md)

## Pipeline definition

### Files and identity

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Several pipelines per repository, each a file with its own events; one default file plus extra files keyed by file name; a bad file affects only itself and one push can start several Flights | Kept | [Pipeline definition: Files and identity](../architecture/pipelines/definition.md#files-and-identity) | Planned |
| Default pipeline file at a fixed location in the repository, with a file size limit | Kept | [Pipeline definition: Files and identity](../architecture/pipelines/definition.md#files-and-identity) | Planned |
| Limits on pipeline files: count, size, no symlinks or submodules, duplicate keys named | Improved: every limit is a visible setting | [Pipeline definition: Files and identity](../architecture/pipelines/definition.md#files-and-identity) | Planned |
| Each Flight records the pipeline it ran, so history follows the pipeline across commits | Kept | [Pipeline definition: Files and identity](../architecture/pipelines/definition.md#files-and-identity) | Planned |
| Pipelines live in Git at the commit the Flight is for; each branch runs its own pipeline text | Improved: no sync engine; the database only caches Git | [Pipeline definition: Files and identity](../architecture/pipelines/definition.md#files-and-identity) | Planned |
| Server-held pipelines with versioned text and schema export | Replaced by pipeline files in Git with commit history | [Pipeline definition: Files and identity](../architecture/pipelines/definition.md#files-and-identity) | Planned |
| Pipeline file is plain data with a typed graph and closed conditions, no program logic in the file | Improved: conditions stay data; CEL supplies meaning where a value must be computed | [Pipeline definition: Files and identity](../architecture/pipelines/definition.md#files-and-identity) | Planned |
| Stored graph with each Flight so a re-run uses the graph the Flight ran | Kept | [Pipeline definition: Files and identity](../architecture/pipelines/definition.md#files-and-identity) | Planned |
| Read the pipeline file at any branch or tag, defaulting to the default branch | Kept | [Pipeline definition: Files and identity](../architecture/pipelines/definition.md#files-and-identity) | Planned |
| List every pipeline file at a ref with its name, trigger kinds and the problem of any file that cannot be used | Kept | [Pipeline definition: Files and identity](../architecture/pipelines/definition.md#files-and-identity) | Planned |
| A file that holds only a template reference becomes a pipeline with a default name and default push and pull request triggers | Kept | [Pipeline definition: Files and identity](../architecture/pipelines/definition.md#files-and-identity) | Planned |
| Pipeline without a file: starter chosen from the repository's files, recording what was detected and why | Kept | [Pipeline definition: Files and identity](../architecture/pipelines/definition.md#files-and-identity) | Planned |
| Default pipeline set on an Organization, group or unit when the repository has none, with its origin recorded on the Flight | Kept | [Pipeline definition: Files and identity](../architecture/pipelines/definition.md#files-and-identity) | Planned |
| Server-supplied pipeline from a library template for many repositories; the repository's own file wins | Kept | [Pipeline definition: Files and identity](../architecture/pipelines/definition.md#files-and-identity) | Planned |
| Two-step starter file offered in the editor | Kept | [Pipeline definition: Files and identity](../architecture/pipelines/definition.md#files-and-identity) | Planned |
| Scaffold a new pipeline or starter from the command line | Kept | [Pipeline definition: Files and identity](../architecture/pipelines/definition.md#files-and-identity) | Planned |
| Few steps from adding a pipeline to its first Flight | Improved: shorter path | [Pipeline definition: Files and identity](../architecture/pipelines/definition.md#files-and-identity) | Planned |
| Standards file in the repository and a per-repository standards table | Kept | [Pipeline definition: Files and identity](../architecture/pipelines/definition.md#files-and-identity) | Planned |
| Edit a pipeline in the browser and save it as a commit made in the caller's name, refusing a stale base commit | Improved: an ordinary commit under the editor's identity and review rules; no drift from Git | [Pipeline definition: Files and identity](../architecture/pipelines/definition.md#files-and-identity) | Planned |
| Editor save to a branch, a pull request or directly, with force and rebase choices | Improved: every save is a commit; force follows the force-push rules | [Pipeline definition: Files and identity](../architecture/pipelines/definition.md#files-and-identity) | Planned |
| Editor recovers local edits when the base commit moved underneath them | Kept | [Pipeline definition: Files and identity](../architecture/pipelines/definition.md#files-and-identity) | Planned |
| Editor with gutter problems, live validation and a step graph preview | Kept | [Pipeline definition: Files and identity](../architecture/pipelines/definition.md#files-and-identity) | Planned |
| Editor shows the reference link for the key under the cursor | Kept | [Pipeline definition: Files and identity](../architecture/pipelines/definition.md#files-and-identity) | Planned |
| Editor syntax highlighting and indentation helpers | Improved: syntax highlighting and key completion from the published schema | [Pipeline definition: Files and identity](../architecture/pipelines/definition.md#files-and-identity) | Planned |
| Editor copy, download and discard | Kept | [Pipeline definition: Files and identity](../architecture/pipelines/definition.md#files-and-identity) | Planned |
| Picker for choosing among pipeline files in a repository | Kept | [Pipeline definition: Files and identity](../architecture/pipelines/definition.md#files-and-identity) | Planned |
| Playground for scratch editing and template expansion where nothing is saved | Kept | [Pipeline definition: Files and identity](../architecture/pipelines/definition.md#files-and-identity) | Planned |
| Visual pipeline designer drawing the step graph, with split view, diffs and live Flight graph; edits are minimal text changes that keep comments and layout | Improved: edits the file as a commit and draws the graph from it | [Pipeline definition: Files and identity](../architecture/pipelines/definition.md#files-and-identity) | Planned |
| Drawing canvas as a second view of one definition, with an AI-drafted pipeline from a design | Kept | [Pipeline definition: Files and identity](../architecture/pipelines/definition.md#files-and-identity) | Planned |

### Top-level keys

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Pipeline name that is required and follows a fixed pattern and length | Kept | [Pipeline definition: Top-level keys](../architecture/pipelines/definition.md#top-level-keys) | Planned |
| On: what starts a Flight; absent means manual only | Kept | [Pipeline definition: Top-level keys](../architecture/pipelines/definition.md#top-level-keys) | Planned |
| Trigger push: branches, tags, path filters and ignore filters with negation, tags never filtered | Kept | [Pipeline definition: Top-level keys](../architecture/pipelines/definition.md#top-level-keys) | Planned |
| Trigger pull request: target branches and path filters judged against the merge base | Kept | [Pipeline definition: Top-level keys](../architecture/pipelines/definition.md#top-level-keys) | Planned |
| Trigger schedule: cron with shorthand names, time zone, ref and inputs, capped per pipeline | Improved: schedules are never dropped and daylight saving changes are handled | [Pipeline definition: Top-level keys](../architecture/pipelines/definition.md#top-level-keys) | Planned |
| Trigger webhook: named address, ref and a closed mapping of body fields to inputs, with authentication held on the server | Kept | [Pipeline definition: Top-level keys](../architecture/pipelines/definition.md#top-level-keys) | Planned |
| Schedules and webhooks read only from the default branch pipeline | Improved: any pipeline may declare them | [Pipeline definition: Top-level keys](../architecture/pipelines/definition.md#top-level-keys) | Planned |
| Defaults block applying image, container, environment, timeout, retry and cache to every plain step unless it sets its own, with environment merged key by key | Kept | [Pipeline definition: Top-level keys](../architecture/pipelines/definition.md#top-level-keys) | Planned |
| Named containers: tool images and services with image, environment, CPU, memory and command, shared by steps and reused across them; a raw image becomes an implicit container | Kept | [Pipeline definition: Top-level keys](../architecture/pipelines/definition.md#top-level-keys) | Planned |
| Service containers with their own command that run for the whole Flight, with readiness by command, TCP port or HTTP path and an interval and wait limit | Kept | [Pipeline definition: Top-level keys](../architecture/pipelines/definition.md#top-level-keys) | Planned |
| Reserved container names and reserved environment prefixes | Kept | [Pipeline definition: Top-level keys](../architecture/pipelines/definition.md#top-level-keys) | Planned |
| Pipeline-level Station pool and labels choosing where the whole pipeline runs, with defaults for step resources and secret references | Improved: secret references resolved on the Station; step sizing automatic | [Pipeline definition: Top-level keys](../architecture/pipelines/definition.md#top-level-keys) | Planned |
| Pipeline-level Flight timeout that excludes waiting for people, capped by an administrator maximum | Improved: the cap is a visible setting and its reason is shown when it applies | [Pipeline definition: Top-level keys](../architecture/pipelines/definition.md#top-level-keys) | Planned |
| Lane: which Flights of a pipeline may run at once | Kept | [Pipeline definition: Top-level keys](../architecture/pipelines/definition.md#top-level-keys) | Planned |
| Supersede: a new push or pull request Flight cancels older ones of the same ref, with a server default for pull requests | Kept | [Pipeline definition: Top-level keys](../architecture/pipelines/definition.md#top-level-keys) | Planned |
| Workspace exclude: paths left out when the workspace travels between steps | Kept | [Pipeline definition: Top-level keys](../architecture/pipelines/definition.md#top-level-keys) | Planned |
| Libraries: named shared libraries each pinned to an exact version, capped in number, with the built-in library implicit | Improved: tag or commit pins only | [Pipeline definition: Top-level keys](../architecture/pipelines/definition.md#top-level-keys) | Planned |
| Steps mapping with at least one step and a cap on the count | Kept | [Pipeline definition: Top-level keys](../architecture/pipelines/definition.md#top-level-keys) | Planned |
| Pipeline-level outputs for downstream pipelines | Improved: declared and typed | [Pipeline definition: Top-level keys](../architecture/pipelines/definition.md#top-level-keys) | Planned |
| Whole-file template use with parameter values | Kept | [Pipeline definition: Top-level keys](../architecture/pipelines/definition.md#top-level-keys) | Planned |
| Template adaptation at file level: skip stages, extend with steps before or after a stage, replace a stage, per-stage settings, default resources | Improved: change and add keys with an explain view | [Pipeline definition: Top-level keys](../architecture/pipelines/definition.md#top-level-keys) | Planned |
| Requirements file describing platform, architectures, CPU, memory, storage, devices, operating system, ports, data stores and components, read by the software graph | Kept | [Pipeline definition: Top-level keys](../architecture/pipelines/definition.md#top-level-keys) | Planned |
| Checkout options on the pipeline: shallow, full, sparse, submodules and large files | Improved: the original cloned in full only | [Pipeline definition: Top-level keys](../architecture/pipelines/definition.md#top-level-keys) | Planned |

### Steps

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Steps as a mapping keyed by name, with a name rule and a one-line description | Kept | [Pipeline definition: Steps](../architecture/pipelines/definition.md#steps) | Planned |
| Script step that runs commands in exactly one image or named container, with environment, working directory and shell | Kept | [Pipeline definition: Steps](../architecture/pipelines/definition.md#steps) | Planned |
| Inline code in a language other than shell, chosen by an interpreter key or a first-line interpreter marker, with inline size limits shown and extraction to a file offered | Improved: any interpreter, limits shown, extraction to a file offered | [Pipeline definition: Steps](../architecture/pipelines/definition.md#steps) | Planned |
| Run a script file from the repository by path, in any language, so it can be unit tested | Improved: script key and interpreter marker replace one fixed shell | [Pipeline definition: Steps](../architecture/pipelines/definition.md#steps) | Planned |
| Values reach scripts only as environment variables and are never pasted into script text | Kept | [Pipeline definition: Steps](../architecture/pipelines/definition.md#steps) | Planned |
| Per-step environment values merged with defaults, with a reserved platform prefix protected | Kept | [Pipeline definition: Steps](../architecture/pipelines/definition.md#steps) | Planned |
| Per-attempt step timeout with a different default for each step kind, and separate waiting timeouts for input and approval steps | Improved: defaults and maximums are visible settings | [Pipeline definition: Steps](../architecture/pipelines/definition.md#steps) | Planned |
| Retry policy by count, wait and back-off multiplier, selectable by exit code, timeout or infrastructure failure, in short or map form | Kept | [Pipeline definition: Steps](../architecture/pipelines/definition.md#steps) | Planned |
| Retry parked for a person to retry after backing off; a lost attempt follows the retry policy and a refused step fails without retry | Kept | [Pipeline definition: Steps](../architecture/pipelines/definition.md#steps) | Planned |
| Tolerated final failure that lets the Flight continue and counts as passed for steps that need it, for script and image steps | Kept | [Pipeline definition: Steps](../architecture/pipelines/definition.md#steps) | Planned |
| Allowed failure never hides a real failure, does not roll back, leaves the Flight succeeded, survives resume and re-run, is counted in the summary, and a rule can block a Launch while one exists | Kept | [Pipeline definition: Steps](../architecture/pipelines/definition.md#steps) | Planned |
| Exit code 127 means could not run even as an allowed failure; only the right exits count as could not run and the step shows it | Kept | [Pipeline definition: Steps](../architecture/pipelines/definition.md#steps) | Planned |
| Failure response per step: stop, continue, ask a person to intervene, mark success, roll back, or run a clean-up group | Kept | [Pipeline definition: Steps](../architecture/pipelines/definition.md#steps) | Planned |
| Cleanup steps, exit handlers and step hooks that run after a Flight or step on upstream success, failure or always | Kept | [Pipeline definition: Steps](../architecture/pipelines/definition.md#steps) | Planned |
| Per-step Station pool, labels and workspace for a single step, with fresh checkout and artifact-only data flow | Kept | [Pipeline definition: Steps](../architecture/pipelines/definition.md#steps) | Planned |
| Per-step service scoping, with a warning when services meet an executor that runs one pod per step | Kept | [Pipeline definition: Steps](../architecture/pipelines/definition.md#steps) | Planned |
| Per-step switch to turn the default cache off | Kept | [Pipeline definition: Steps](../architecture/pipelines/definition.md#steps) | Planned |
| Reports key naming files read after the step | Kept | [Pipeline definition: Steps](../architecture/pipelines/definition.md#steps) | Planned |
| Typed step outputs and file or directory outputs; a reference to a missing output fails before the Flight starts | Improved: declared types, file outputs stored as blobs, loud size errors, checked before start | [Pipeline definition: Steps](../architecture/pipelines/definition.md#steps) | Planned |
| Step outputs file with key and value lines, passed to later steps as environment variables named by step and key | Improved: limits loud, typed values, no silent cut | [Pipeline definition: Steps](../architecture/pipelines/definition.md#steps) | Planned |
| Output reference value form usable in deploy, image and verify values and in conditions | Improved: usable in every field | [Pipeline definition: Steps](../architecture/pipelines/definition.md#steps) | Planned |
| Deploy steps read outputs from earlier steps | Improved: any earlier step in the chain, not only direct needs | [Pipeline definition: Steps](../architecture/pipelines/definition.md#steps) | Planned |
| Secret-type output kept masked | Kept | [Pipeline definition: Steps](../architecture/pipelines/definition.md#steps) | Planned |
| Output reaching a template script as a real value, not as literal text | Improved: resolved before the script sees it | [Pipeline definition: Steps](../architecture/pipelines/definition.md#steps) | Planned |
| Step outputs exposed by template steps to the steps that need them | Kept | [Pipeline definition: Steps](../architecture/pipelines/definition.md#steps) | Planned |
| Template steps cannot be fetched from by other steps, with a clear error | Kept | [Pipeline definition: Steps](../architecture/pipelines/definition.md#steps) | Planned |
| Template step that expands a library template with parameters into a group of the template's steps at Flight creation | Kept | [Pipeline definition: Steps](../architecture/pipelines/definition.md#steps) | Planned |
| Custom step in any language, run from a manifest with typed inputs and outputs, a permission list and a pinned digest, with kits, sandbox and test kit; a step is a directory in Git | Kept | [Pipeline definition: Steps](../architecture/pipelines/definition.md#steps) | Planned |
| Step-result reuse for steps declared pure when their inputs match, shown as reused and never for deploy steps | Kept | [Pipeline definition: Steps](../architecture/pipelines/definition.md#steps) | Planned |
| Step fingerprint covering pipeline, Station, timeout, defaults, required library commits, where a secret is kept but not its value, and path plan inputs, deciding reuse or skip | Kept | [Pipeline definition: Steps](../architecture/pipelines/definition.md#steps) | Planned |
| Database changes from a step: owner-role migration step with checksum and resume from batch, grants steps, application connection refusing schema changes, online steps and contract checks | Kept | [Pipeline definition: Steps](../architecture/pipelines/definition.md#steps) | Planned |

### Order and conditions

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Steps ordered by needs as a directed graph: one or several earlier steps, independent steps run in parallel by default, and self, duplicate and cycle errors name the cycle | Kept | [Pipeline definition: Order and conditions](../architecture/pipelines/definition.md#order-and-conditions) | Planned |
| No stages concept; levels are computed for display | Kept | [Pipeline definition: Order and conditions](../architecture/pipelines/definition.md#order-and-conditions) | Planned |
| Closed when condition on branch, tag, event, input, step output, changed paths and upstream outcome, combined with AND | Improved: conditions stay data; a CEL condition covers the rest and skip reasons are given in words | [Pipeline definition: Order and conditions](../architecture/pipelines/definition.md#order-and-conditions) | Planned |
| CEL condition on a step over the trigger, inputs and outputs, for what the closed fields cannot say | Replaced by CEL, one expression language for every condition | [Pipeline definition: Order and conditions](../architecture/pipelines/definition.md#order-and-conditions) | Built |
| Template if condition that keeps or drops a step or list entry by parameter value | Replaced by CEL, one expression language for every condition | [Pipeline definition: Order and conditions](../architecture/pipelines/definition.md#order-and-conditions) | Built |
| Condition by branch and tag glob lists | Kept | [Pipeline definition: Order and conditions](../architecture/pipelines/definition.md#order-and-conditions) | Planned |
| Condition on event kind: push, manual, draft, pull request, schedule, webhook, and result trigger | Improved: result-triggered Flights are identified by their true origin, not shown as started by a person | [Pipeline definition: Order and conditions](../architecture/pipelines/definition.md#order-and-conditions) | Planned |
| A step with a condition does not run in a draft Flight unless the draft event is named | Kept | [Pipeline definition: Order and conditions](../architecture/pipelines/definition.md#order-and-conditions) | Planned |
| Condition on an input value equals | Kept | [Pipeline definition: Order and conditions](../architecture/pipelines/definition.md#order-and-conditions) | Planned |
| Condition on a needed step's output equals; an output never written never matches, and a typo is an error, not a skipped step | Improved: a mistyped output name is refused | [Pipeline definition: Order and conditions](../architecture/pipelines/definition.md#order-and-conditions) | Planned |
| Condition on how needed steps ended: succeeded, failed or always, for clean-up and rollback-style steps | Improved: a skipped need is not counted as failed | [Pipeline definition: Order and conditions](../architecture/pipelines/definition.md#order-and-conditions) | Planned |
| Path filters with double-star globs, negation, renames counting both paths, and an unknown change running the step | Kept | [Pipeline definition: Order and conditions](../architecture/pipelines/definition.md#order-and-conditions) | Planned |
| Per-step changed-path rule compared with the newest commit at which the step, as defined, last succeeded, per branch and pipeline file, never only the previous push; a changed step definition invalidates it | Improved: skip reasons shown in words; code not yet launched never skipped after a failed deploy | [Pipeline definition: Order and conditions](../architecture/pipelines/definition.md#order-and-conditions) | Planned |
| Changed-path filter on scheduled and manual Flights | Improved: they use the last-success base | [Pipeline definition: Order and conditions](../architecture/pipelines/definition.md#order-and-conditions) | Planned |
| Trigger skipped when its paths did not change since the last passing Flight; a base that failed never lets a later Flight skip | Kept | [Pipeline definition: Order and conditions](../architecture/pipelines/definition.md#order-and-conditions) | Planned |
| Path-filtered planning for monorepos: skips steps whose paths a push did not touch, keeps every need of an unruled step, judges a pull request against the merge base, refuses drafts and too many steps | Kept | [Pipeline definition: Order and conditions](../architecture/pipelines/definition.md#order-and-conditions) | Planned |
| Allowed failure never counts as a pass for path skipping; unsure cases resolve to run the step | Kept | [Pipeline definition: Order and conditions](../architecture/pipelines/definition.md#order-and-conditions) | Planned |
| Sweep that removes old changed-since records after a set time | Kept | [Pipeline definition: Order and conditions](../architecture/pipelines/definition.md#order-and-conditions) | Planned |
| Required check satisfied by a path-skipped Flight through covered-commit records, with extend and replace behavior defined | Improved: a skipped step reports not applicable to the required check, never a silent pass | [Pull requests and review: Required checks](../architecture/git/review.md#required-checks) | Planned |
| Fixed evaluation order: condition, run, failure handling | Kept | [Pipeline definition: Order and conditions](../architecture/pipelines/definition.md#order-and-conditions) | Planned |

### Matrices and loops

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| For-each loops with a cross product over written lists, a list input or a template list or object parameter, with value patterns, caps and at most a few keys | Improved: loop values may hold any characters | [Pipeline definition: Matrices and loops](../architecture/pipelines/definition.md#matrices-and-loops) | Planned |
| Exclude partial combinations from a loop, each exclusion having to match something | Kept | [Pipeline definition: Matrices and loops](../architecture/pipelines/definition.md#matrices-and-loops) | Planned |
| Add extra full combinations to a loop | Kept | [Pipeline definition: Matrices and loops](../architecture/pipelines/definition.md#matrices-and-loops) | Planned |
| Max parallel bound on queued and running loop members, with members waiting their turn | Kept | [Pipeline definition: Matrices and loops](../architecture/pipelines/definition.md#matrices-and-loops) | Planned |
| Stop-on-first-failure that stops the other members when one fails | Kept | [Pipeline definition: Matrices and loops](../architecture/pipelines/definition.md#matrices-and-loops) | Planned |
| Continue-for: named members may fail without failing the Flight | Kept | [Pipeline definition: Matrices and loops](../architecture/pipelines/definition.md#matrices-and-loops) | Planned |
| Serial members one after another, a failure ending the line | Kept | [Pipeline definition: Matrices and loops](../architecture/pipelines/definition.md#matrices-and-loops) | Planned |
| Loop value forms with each, format, field from a record and default, usable in image, environment, with values, Station labels and cache names | Kept | [Pipeline definition: Matrices and loops](../architecture/pipelines/definition.md#matrices-and-loops) | Planned |
| Stable member ids and member-carrying environment and output names, so a re-run finds the same steps | Kept | [Pipeline definition: Matrices and loops](../architecture/pipelines/definition.md#matrices-and-loops) | Planned |
| Fan-in where needing a loop means needing all members; artifacts fetched from every member into directories or from one named member | Kept | [Pipeline definition: Matrices and loops](../architecture/pipelines/definition.md#matrices-and-loops) | Planned |
| Loops over the typed output of an earlier step as dynamic fan-out, with generated steps validated like written ones | Improved: supported with a cap on members; generated steps previewed before they run | [Pipeline definition: Matrices and loops](../architecture/pipelines/definition.md#matrices-and-loops) | Planned |
| Large fan-out with thousands of members per step | Improved: members stored as rows of one step, not separate steps | [Pipeline definition: Matrices and loops](../architecture/pipelines/definition.md#matrices-and-loops) | Planned |
| Member and combination caps and a step limit per Flight | Improved: every cap is a visible setting | [Pipeline definition: Matrices and loops](../architecture/pipelines/definition.md#matrices-and-loops) | Planned |
| Any step kind, including approval, image, deploy, rollback, rollout and input steps, may loop directly | Improved: no template needed to loop these kinds | [Pipeline definition: Matrices and loops](../architecture/pipelines/definition.md#matrices-and-loops) | Planned |
| Named step groups expanded over combinations with a concurrency limit | Improved: limits counted before expansion, so oversized expansions are refused cheaply | [Pipeline definition: Matrices and loops](../architecture/pipelines/definition.md#matrices-and-loops) | Planned |
| Test splitting across shards by timing, with split index and count given to each shard | Kept | [Pipeline definition: Matrices and loops](../architecture/pipelines/definition.md#matrices-and-loops) | Planned |
| Barriers that synchronize parallel steps and resource constraints on shared resources | Kept | [Pipeline definition: Matrices and loops](../architecture/pipelines/definition.md#matrices-and-loops) | Planned |

### Inputs and forms

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Typed Flight inputs: string, choice, boolean, number, list, date and date and time, capped in number, with label, placeholder, description, default and required flag | Kept | [Pipeline definition: Inputs and forms](../architecture/pipelines/definition.md#inputs-and-forms) | Planned |
| Input name pattern, with the environment variable form of every input | Kept | [Pipeline definition: Inputs and forms](../architecture/pipelines/definition.md#inputs-and-forms) | Planned |
| Further input types beyond the base types: duration, secret reference, file, map, group and repeatable group | Improved: more types than the original offered | [Pipeline definition: Inputs and forms](../architecture/pipelines/definition.md#inputs-and-forms) | Planned |
| Input checks by pattern with message, number bounds, length bounds and list item bounds | Kept | [Pipeline definition: Inputs and forms](../architecture/pipelines/definition.md#inputs-and-forms) | Planned |
| Cross-field rules, uniqueness, must-exist and named patterns on inputs | Improved: a hidden field cannot carry an unchecked value | [Pipeline definition: Inputs and forms](../architecture/pipelines/definition.md#inputs-and-forms) | Planned |
| Canonical form for booleans, numbers, lists, dates and date and times, with size limits and a form state showing which fields are visible, required and valued | Improved: limits shown as settings | [Pipeline definition: Inputs and forms](../architecture/pipelines/definition.md#inputs-and-forms) | Planned |
| Choice options as a fixed list or live from Git branches, tags, images, image tags, environments and Station pools, with search, version-order filter and cache time, filtered by the asker's permission | Improved: caches keyed per Organization | [Pipeline definition: Inputs and forms](../architecture/pipelines/definition.md#inputs-and-forms) | Planned |
| Further option sources beyond the first set: commits, pull requests, registry tags, chart and package versions, Flights, artifacts, work items, people, groups, last success, outside lookups | Improved: more sources than the original offered | [Pipeline definition: Inputs and forms](../architecture/pipelines/definition.md#inputs-and-forms) | Planned |
| Option lookups never block the form: debounce, paging, caching, circuit breaker and as-of time | Improved: cache keyed per Organization | [Pipeline definition: Inputs and forms](../architecture/pipelines/definition.md#inputs-and-forms) | Planned |
| Multiple selection and custom values outside a looked-up list | Kept | [Pipeline definition: Inputs and forms](../architecture/pipelines/definition.md#inputs-and-forms) | Planned |
| Conditional field visibility, required, enabled and default rules, with dependencies tracked, circular references refused and a hidden input taking its default | Replaced by CEL, one expression language for every condition | [Pipeline definition: Inputs and forms](../architecture/pipelines/definition.md#inputs-and-forms) | Built |
| Computed default for an input | Replaced by a CEL expression | [Pipeline definition: Inputs and forms](../architecture/pipelines/definition.md#inputs-and-forms) | Built |
| Option source parameter that is itself an expression over other inputs | Replaced by a CEL expression | [Pipeline definition: Inputs and forms](../architecture/pipelines/definition.md#inputs-and-forms) | Built |
| Input default taken from a named variable, with locks refusing other values and an explicit binding of an input or parameter to a variable | Kept | [Pipeline definition: Inputs and forms](../architecture/pipelines/definition.md#inputs-and-forms) | Planned |
| One input definition drawn as a form on the web and used by command line, API, MCP, schedules and webhooks; the server runs the same checks on every start path | Improved: the server re-checks every value on every path | [Pipeline definition: Inputs and forms](../architecture/pipelines/definition.md#inputs-and-forms) | Planned |
| Required input without a default blocks push and pull request triggers; schedules and webhooks must supply it | Kept | [Pipeline definition: Inputs and forms](../architecture/pipelines/definition.md#inputs-and-forms) | Planned |
| Show the inputs a pipeline declares at a ref so a start form can be drawn | Kept | [Pipeline definition: Inputs and forms](../architecture/pipelines/definition.md#inputs-and-forms) | Planned |
| Work a start form out for the answers so far: fields shown, values, live options paged per field, problems and what is missing | Kept | [Pipeline definition: Inputs and forms](../architecture/pipelines/definition.md#inputs-and-forms) | Planned |
| Form shows a plan preview of what will run before the Flight starts, also from a command line form command | Kept | [Pipeline definition: Inputs and forms](../architecture/pipelines/definition.md#inputs-and-forms) | Planned |
| Publish a JSON Schema of the start form values for a ref and pipeline file | Kept | [Pipeline definition: Inputs and forms](../architecture/pipelines/definition.md#inputs-and-forms) | Planned |
| Validate start-form answers as a start would without starting, returning problems by input name and the values that would be used | Kept | [Pipeline definition: Inputs and forms](../architecture/pipelines/definition.md#inputs-and-forms) | Planned |
| Live summary, pre-filled link and last answers on the start form | Kept | [Pipeline definition: Inputs and forms](../architecture/pipelines/definition.md#inputs-and-forms) | Planned |
| Named input presets stored as files in Git, layered and combined with event values | Kept | [Pipeline definition: Inputs and forms](../architecture/pipelines/definition.md#inputs-and-forms) | Planned |
| Run forms as rich as a web app with a large lookup catalog, one form model on every pipeline object | Kept | [Pipeline definition: Inputs and forms](../architecture/pipelines/definition.md#inputs-and-forms) | Planned |
| Inputs recorded with the Flight and visible to viewers, never for secrets | Kept | [Pipeline definition: Inputs and forms](../architecture/pipelines/definition.md#inputs-and-forms) | Planned |
| Inputs stored with their chosen label and fetch time; a re-run validates them again | Improved: label and fetch time stored with the input | [Pipeline definition: Inputs and forms](../architecture/pipelines/definition.md#inputs-and-forms) | Planned |
| Input step answers recorded with who answered | Kept | [Pipeline definition: Inputs and forms](../architecture/pipelines/definition.md#inputs-and-forms) | Planned |
| Answer card for a waiting input step, with a deadline | Kept | [Pipeline definition: Inputs and forms](../architecture/pipelines/definition.md#inputs-and-forms) | Planned |
| Answer an input step that waits mid-Flight, accepted only from the people the step names and checked like Flight inputs | Kept | [Pipeline definition: Inputs and forms](../architecture/pipelines/definition.md#inputs-and-forms) | Planned |
| Resolve the fields, options and problems of a waiting input step for the answers so far | Kept | [Pipeline definition: Inputs and forms](../architecture/pipelines/definition.md#inputs-and-forms) | Planned |
| List input steps waiting for a person's answers across visible repositories, each question shown as untrusted text with its fields | Kept | [Pipeline definition: Inputs and forms](../architecture/pipelines/definition.md#inputs-and-forms) | Planned |
| The person who started a Flight may not answer its gate | Kept | [Pipeline definition: Inputs and forms](../architecture/pipelines/definition.md#inputs-and-forms) | Planned |
| An agent session can relay an input step's answers | Kept | [Pipeline definition: Inputs and forms](../architecture/pipelines/definition.md#inputs-and-forms) | Planned |

### Variables and outputs

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Variables at Organization, group, Project and repository levels, for everything or one environment, with typed values, descriptions and an optimistic version; the nearest level wins and a lock with a reason binds everything below | Improved: scopes, locks and history at every level | [Pipeline definition: Variables and outputs](../architecture/pipelines/definition.md#variables-and-outputs) | Planned |
| Variable types: string, number, boolean, list, map, secret reference and connection; deleting a variable restores the overridden value | Kept | [Pipeline definition: Variables and outputs](../architecture/pipelines/definition.md#variables-and-outputs) | Planned |
| Variables reach a step only when named explicitly | Kept | [Pipeline definition: Variables and outputs](../architecture/pipelines/definition.md#variables-and-outputs) | Planned |
| Effective variable view for a repository and environment showing the whole chain: winning value, level, overridden values struck through, lock and reason, also while building a pipeline | Kept | [Pipeline definition: Variables and outputs](../architecture/pipelines/definition.md#variables-and-outputs) | Planned |
| Variables page by level with scope, name, type, value, source, what it overrides and a lock badge, with actions to override, change, lock with reason, unlock, delete and add | Kept | [Pipeline definition: Variables and outputs](../architecture/pipelines/definition.md#variables-and-outputs) | Planned |
| List variables at a level with what each inherits and whether the level may override it | Kept | [Pipeline definition: Variables and outputs](../architecture/pipelines/definition.md#variables-and-outputs) | Planned |
| Set and delete variables at a level; lock and unlock by an administrator of that level with a required reason | Kept | [Pipeline definition: Variables and outputs](../architecture/pipelines/definition.md#variables-and-outputs) | Planned |
| Variable values recorded at Flight start with the chain of levels considered, lock state and which steps used each; a re-run repeats and shows the original values | Kept | [Pipeline definition: Variables and outputs](../architecture/pipelines/definition.md#variables-and-outputs) | Planned |
| Variable change history of who, action and old and new value as text, never the content a secret reference points at, and never removed | Kept | [Pipeline definition: Variables and outputs](../architecture/pipelines/definition.md#variables-and-outputs) | Planned |
| Project facts offered as variables: project name, environments, protection and registry | Kept | [Pipeline definition: Variables and outputs](../architecture/pipelines/definition.md#variables-and-outputs) | Planned |
| Standard variables for Flight id and number, Project, pipeline, step, attempt, event, ref, branch, tag, commit, commit time, pull request, input and loop values and library paths, with documented precedence | Kept | [Pipeline definition: Variables and outputs](../architecture/pipelines/definition.md#variables-and-outputs) | Planned |
| Environment given to steps: unbuffered output setting, job environment, secrets resolved on the Station, platform variables and tools path | Kept | [Pipeline definition: Variables and outputs](../architecture/pipelines/definition.md#variables-and-outputs) | Planned |
| Declared typed outputs on any step, written to an outputs file and read by later steps through conditions, value forms and environment | Kept | [Pipeline definition: Variables and outputs](../architecture/pipelines/definition.md#variables-and-outputs) | Planned |
| Typed outputs for custom steps: string, number, boolean, list, record and secret, with a size limit refused loudly | Kept | [Pipeline definition: Variables and outputs](../architecture/pipelines/definition.md#variables-and-outputs) | Planned |
| Closed value forms for step output, Flight fact, input, parameter, loop value and deployment fact, each with an optional format | Kept | [Pipeline definition: Variables and outputs](../architecture/pipelines/definition.md#variables-and-outputs) | Planned |

### Step kinds

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Closed list of step kinds: plain, approval, input, lookup, image, deploy, rollout, rollback, verify, AI, plus a server-settled gate | Improved: one closed list of kinds, each with a typed contract | [Pipeline definition: Step kinds](../architecture/pipelines/definition.md#step-kinds) | Planned |
| Release, promote and analysis step kinds | Replaced by deploy and verify steps; the old kinds are refused with a message naming the supported way | [Pipeline definition: Step kinds](../architecture/pipelines/definition.md#step-kinds) | Planned |
| Executors by step kind: Station for scripts, images and AI; server and people for approvals and inputs; deployment Station for deploy, rollout, rollback and verify | Kept | [Pipeline definition: Step kinds](../architecture/pipelines/definition.md#step-kinds) | Planned |
| Approval step with a required message, approver groups and users narrowing who may decide, a count of distinct approvals, quorum, expiry and rejection by any permitted person | Kept | [Pipeline definition: Step kinds](../architecture/pipelines/definition.md#step-kinds) | Planned |
| Approval timeout up to a long maximum, with a default of one day | Kept | [Pipeline definition: Step kinds](../architecture/pipelines/definition.md#step-kinds) | Planned |
| Approval linked to a deployment shows the live rollout and rejects itself if the rollout aborts | Kept | [Pipeline definition: Step kinds](../architecture/pipelines/definition.md#step-kinds) | Planned |
| Input step that pauses mid-Flight and asks typed fields, with a timeout that fails or takes defaults; answers become step outputs, answered by web, command line, API, MCP or chat | Kept | [Pipeline definition: Step kinds](../architecture/pipelines/definition.md#step-kinds) | Planned |
| Lookup step: sandboxed, time-limited producer of an option list, with size caps, no secrets and no network by default | Kept | [Pipeline definition: Step kinds](../architecture/pipelines/definition.md#step-kinds) | Planned |
| AI step with instructions, a prompt, step and artifact inputs and schema-typed outputs from a configured model, with the provider key staying on the Station | Kept | [Pipeline definition: Step kinds](../architecture/pipelines/definition.md#step-kinds) | Planned |
| Image step that builds, scans, produces a bill of materials, signs and pushes multi-architecture images, with keys for context, file, target, platforms, build arguments, secrets, tags, push, cache, provenance, sign and scan | Kept | [Pipeline definition: Step kinds](../architecture/pipelines/definition.md#step-kinds) | Planned |
| Keyless image signing with a certificate and transparency log | Improved: offered as a signing option once the identity and transparency parts are built | [Pipeline definition: Step kinds](../architecture/pipelines/definition.md#step-kinds) | Planned |
| Deploy step that commits a version to the delivery source and waits for the target to be healthy, with write-back commit, sync, health and rollout watch | Kept | [Pipeline definition: Step kinds](../architecture/pipelines/definition.md#step-kinds) | Planned |
| Deploy value forms taking version, tag, digest or value from an output, the Flight or an input | Kept | [Pipeline definition: Step kinds](../architecture/pipelines/definition.md#step-kinds) | Planned |
| Deploy address and preview link taken from a step output and validated as a web address | Kept | [Pipeline definition: Step kinds](../architecture/pipelines/definition.md#step-kinds) | Planned |
| Deploy to a specific revision, source or other target | Improved: offered as a documented deploy option instead of refused | [Pipeline definition: Step kinds](../architecture/pipelines/definition.md#step-kinds) | Planned |
| Rollout control steps promote, promote fully, abort and retry, with an until condition and pauses, run as short idempotent action jobs | Kept | [Pipeline definition: Step kinds](../architecture/pipelines/definition.md#step-kinds) | Planned |
| Abort a rollout when the Flight is canceled by a person | Kept | [Pipeline definition: Step kinds](../architecture/pipelines/definition.md#step-kinds) | Planned |
| Rollback step that reverts a Launch on a failed guard, with an abort-first option | Kept | [Pipeline definition: Step kinds](../architecture/pipelines/definition.md#step-kinds) | Planned |
| Rollback Flight started by a person carrying a restore payload, with emergency and break-glass flags, never written in a file | Improved: rollback is never blocked by policy, lock or freeze | [Pipeline definition: Step kinds](../architecture/pipelines/definition.md#step-kinds) | Planned |
| Verify step with metrics, logs, baselines, sensitivity and on-fail and on-inconclusive actions, with analysis folded into it | Kept | [Pipeline definition: Step kinds](../architecture/pipelines/definition.md#step-kinds) | Planned |
| Built-in HTTP and TCP health checks inside verify metrics | Kept | [Pipeline definition: Step kinds](../architecture/pipelines/definition.md#step-kinds) | Planned |
| Warning for deploys that serve live traffic before verification has run | Kept | [Pipeline definition: Step kinds](../architecture/pipelines/definition.md#step-kinds) | Planned |
| Gate step added by the server for the standing inspection verdict, never written in a file | Kept | [Pipeline definition: Step kinds](../architecture/pipelines/definition.md#step-kinds) | Planned |
| Check steps added by the standing inspection, marked as server-added | Kept | [Pipeline definition: Step kinds](../architecture/pipelines/definition.md#step-kinds) | Planned |
| Custom step expanded into one step carrying its manifest permissions | Kept | [Pipeline definition: Step kinds](../architecture/pipelines/definition.md#step-kinds) | Planned |
| Infrastructure step: plan, Clearance, then apply the reviewed plan | Kept | [Delivery: Infrastructure as code](../architecture/pipelines/delivery.md#infrastructure-as-code) | Planned |
| Toggle switch step with verified ramps and auto-revert | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Resource step that applies any Kubernetes object and waits for a CEL condition, with cleanup modes | Replaced by a custom step from the shared library | [Pipeline definition: Step kinds](../architecture/pipelines/definition.md#step-kinds) | Planned |
| HTTP step and daemon step | Replaced by a custom step from the shared library | [Pipeline definition: Step kinds](../architecture/pipelines/definition.md#step-kinds) | Planned |
| Publish step for a built artifact or release | Replaced by a custom step from the shared library | [Pipeline definition: Step kinds](../architecture/pipelines/definition.md#step-kinds) | Planned |
| Wait step that waits for a time or an outside event and holds no Station | Replaced by a custom step from the shared library | [Pipeline definition: Step kinds](../architecture/pipelines/definition.md#step-kinds) | Planned |
| Outside step that runs or awaits a job in another system, with outside Flights listed beside native ones, gates on outside systems, observe and migrate | Replaced by a custom step from the shared library | [Pipeline definition: Step kinds](../architecture/pipelines/definition.md#step-kinds) | Planned |
| Performance-testing step | Replaced by a custom step from the shared library | [Pipeline definition: Step kinds](../architecture/pipelines/definition.md#step-kinds) | Planned |
| Chaos steps during CI, seeded and opt-in, never on required checks | Replaced by a custom step from the shared library | [Pipeline definition: Step kinds](../architecture/pipelines/definition.md#step-kinds) | Planned |
| Container-graph steps with artifacts between its parts | Replaced by plain steps ordered by needs with artifacts fetched between them | [Pipeline definition: Step kinds](../architecture/pipelines/definition.md#step-kinds) | Planned |
| Group step as a named set of steps | Replaced by a library template step expanded into a group | [Pipeline definition: Step kinds](../architecture/pipelines/definition.md#step-kinds) | Planned |
| Expand step that generates steps | Replaced by matrix loops over an earlier step's typed output, with a preview of generated steps | [Pipeline definition: Step kinds](../architecture/pipelines/definition.md#step-kinds) | Planned |
| Dynamic pipeline generation: a step written in the user's own language produces further steps or stages for the same Flight, checked against the same limits and rules as steps written in the file | Improved: generated steps are shown in a preview and recorded with the step that produced them | [Pipeline definition: Step kinds](../architecture/pipelines/definition.md#step-kinds) | Planned |

### Resources and placement

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Step resources of CPU and memory with requests and limits, with defaults that apply when none are written | Kept | [Pipeline definition: Resources and placement](../architecture/pipelines/definition.md#resources-and-placement) | Planned |
| Automatic step sizing learned from the peaks of earlier attempts, with named size hints | Improved: sizes shown beside the step with the evidence they came from | [Pipeline definition: Resources and placement](../architecture/pipelines/definition.md#resources-and-placement) | Planned |
| Restricted-profile database images for services | Kept | [Pipeline definition: Resources and placement](../architecture/pipelines/definition.md#resources-and-placement) | Planned |
| Run on Windows or macOS Stations | Improved: Station operating system and architecture are selectable labels | [Pipeline definition: Resources and placement](../architecture/pipelines/definition.md#resources-and-placement) | Planned |
| Capacity-aware placement using free CPU and memory | Improved: placement considers free capacity and shows why a step waits | [Pipeline definition: Resources and placement](../architecture/pipelines/definition.md#resources-and-placement) | Planned |

### Validation and limits

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Unknown or not-yet-supported keys refused with a hint naming the nearest valid key or the borrowed name from other systems | Improved: errors also give the column and the closest valid key | [Pipeline definition: Validation and limits](../architecture/pipelines/definition.md#validation-and-limits) | Planned |
| Template-only keys and other stray keys left in an ordinary file are refused, not silently ignored | Improved: refused with a clear error | [Pipeline definition: Validation and limits](../architecture/pipelines/definition.md#validation-and-limits) | Planned |
| Step keys not allowed on a step kind are refused with a long message | Kept | [Pipeline definition: Validation and limits](../architecture/pipelines/definition.md#validation-and-limits) | Planned |
| Plain-language errors with file, library, line, column, key path and code, sorted by line, with a hint for tab characters and a suggested fix | Improved: column always given; schema version handled in one place | [Pipeline definition: Validation and limits](../architecture/pipelines/definition.md#validation-and-limits) | Planned |
| Pipeline file records the minimum schema it requires, so an older server refuses a newer file and names the key instead of misreading it | Improved: each cell upgrades on its own and refuses newer keys by name | [Pipeline definition: Validation and limits](../architecture/pipelines/definition.md#validation-and-limits) | Planned |
| Caps on pipeline file size and YAML depth and element count, with plain messages | Improved: every cap is a visible setting | [Pipeline definition: Validation and limits](../architecture/pipelines/definition.md#validation-and-limits) | Planned |
| Anchors, aliases, merge keys and includes refused with a clear error advising defaults or a template | Improved: clear error naming the supported way to reuse | [Pipeline definition: Validation and limits](../architecture/pipelines/definition.md#validation-and-limits) | Planned |
| Parsing cost bounded before expansion: step count, path-filter cost, template nesting, derived-default size, template fan-out and long deploy chains | Improved: every limit visible and checked first | [Pipeline definition: Validation and limits](../architecture/pipelines/definition.md#validation-and-limits) | Planned |
| Raw step and expanded step caps | Improved: every limit is a visible setting | [Pipeline definition: Validation and limits](../architecture/pipelines/definition.md#validation-and-limits) | Planned |
| Step id pattern and expanded id length | Kept | [Pipeline definition: Validation and limits](../architecture/pipelines/definition.md#validation-and-limits) | Planned |
| Duplicate keys, steps, containers, parameters, inputs and artifacts refused | Kept | [Pipeline definition: Validation and limits](../architecture/pipelines/definition.md#validation-and-limits) | Planned |
| Needs errors: self, missing, listed twice, and cycles reported once at the step line | Kept | [Pipeline definition: Validation and limits](../architecture/pipelines/definition.md#validation-and-limits) | Planned |
| Output-test rules, with a warning and never an error when no step writes the named output | Kept | [Pipeline definition: Validation and limits](../architecture/pipelines/definition.md#validation-and-limits) | Planned |
| Timeout ranges per step kind | Improved: every range is a visible setting | [Pipeline definition: Validation and limits](../architecture/pipelines/definition.md#validation-and-limits) | Planned |
| Retry ranges: count, wait, backoff and delay cap | Improved: every range is a visible setting | [Pipeline definition: Validation and limits](../architecture/pipelines/definition.md#validation-and-limits) | Planned |
| Name patterns for pipelines, steps, descriptions, containers, inputs, parameters, libraries, templates, lanes, webhooks and artifacts | Kept | [Pipeline definition: Validation and limits](../architecture/pipelines/definition.md#validation-and-limits) | Planned |
| Reserved environment name prefixes; secrets and environment cannot both set a name | Kept | [Pipeline definition: Validation and limits](../architecture/pipelines/definition.md#validation-and-limits) | Planned |
| Container rules: image required, readiness and command only for services, reserved names | Kept | [Pipeline definition: Validation and limits](../architecture/pipelines/definition.md#validation-and-limits) | Planned |
| Loop caps on keys, values, combinations and members; exclude, add and continue-for must match | Improved: every cap is a visible setting | [Pipeline definition: Validation and limits](../architecture/pipelines/definition.md#validation-and-limits) | Planned |
| Path pattern rules: size, count, no parent segments, include and ignore never both | Improved: every limit is a visible setting | [Pipeline definition: Validation and limits](../architecture/pipelines/definition.md#validation-and-limits) | Planned |
| Trigger rules: push needs branches or tags; pull request filters by target branch only; lane and supersede are exclusive | Kept | [Pipeline definition: Validation and limits](../architecture/pipelines/definition.md#validation-and-limits) | Planned |
| Image, deploy and verify validation rules, including interval and timeout consistency | Kept | [Pipeline definition: Validation and limits](../architecture/pipelines/definition.md#validation-and-limits) | Planned |
| Validation refuses a service that cannot start under the restricted profile | Improved: caught at validate | [Pipeline definition: Validation and limits](../architecture/pipelines/definition.md#validation-and-limits) | Planned |
| Non-blocking warnings: cache lint, service started for several steps, live traffic before verification, an output no step writes | Kept | [Pipeline definition: Validation and limits](../architecture/pipelines/definition.md#validation-and-limits) | Planned |
| Validate a pipeline on the server through the API and the editor with the same parser, optionally expanding templates, with an input size cap | Kept | [Pipeline definition: Validation and limits](../architecture/pipelines/definition.md#validation-and-limits) | Planned |
| Check pipeline text without running it, optionally against a repository, returning warnings such as a pull request filter that can never match | Kept | [Pipeline definition: Validation and limits](../architecture/pipelines/definition.md#validation-and-limits) | Planned |
| Validate offline from the command line with library directories, skipping server-only checks, with project and resolved JSON output | Kept | [Pipeline definition: Validation and limits](../architecture/pipelines/definition.md#validation-and-limits) | Planned |
| Resolved view that expands templates offline, shows the origin of every line and prints one precedence rule | Improved: expansion works without extra flags and every line shows its origin | [Pipeline definition: Validation and limits](../architecture/pipelines/definition.md#validation-and-limits) | Planned |
| Offline template expansion matches the server's exactly | Kept | [Pipeline definition: Validation and limits](../architecture/pipelines/definition.md#validation-and-limits) | Planned |
| Bind and preview a pipeline with defaults to show the step graph before any Flight | Kept | [Pipeline definition: Validation and limits](../architecture/pipelines/definition.md#validation-and-limits) | Planned |
| Dry-run preview of generated pipeline steps | Kept | [Pipeline definition: Validation and limits](../architecture/pipelines/definition.md#validation-and-limits) | Planned |
| Pipeline checks for deadlocks, unreachable steps and impossible conditions before any Flight | Kept | [Pipeline definition: Validation and limits](../architecture/pipelines/definition.md#validation-and-limits) | Planned |
| Print the typed graph of a pipeline as JSON; file and code front ends must print identical graphs | Kept | [Pipeline definition: Validation and limits](../architecture/pipelines/definition.md#validation-and-limits) | Planned |
| Published JSON Schema of the pipeline file for editors, served publicly and checked against drift | Improved: covers every key, step kind and condition | [Pipeline definition: Validation and limits](../architecture/pipelines/definition.md#validation-and-limits) | Planned |
| Pipeline reference with every key, its meaning and worked examples, available to people and as a tool for agents | Kept | [Pipeline definition: Validation and limits](../architecture/pipelines/definition.md#validation-and-limits) | Planned |
| Reference documentation and parser kept equal by an automatic test | Improved: the reference is generated from the same definition the parser reads | [Pipeline definition: Validation and limits](../architecture/pipelines/definition.md#validation-and-limits) | Planned |
| Syntax-change safeguards: non-failing warnings, alias table, golden fixtures, schema and docs updated together | Kept | [Pipeline definition: Validation and limits](../architecture/pipelines/definition.md#validation-and-limits) | Planned |
| Moving stable label for templates is not offered | Kept | [Pipeline definition: Validation and limits](../architecture/pipelines/definition.md#validation-and-limits) | Planned |
| Lint of inline scripts and formatting commands that check, fix or extract them, with a convention that step logic lives in tested files | Kept | [Pipeline definition: Validation and limits](../architecture/pipelines/definition.md#validation-and-limits) | Planned |
| Pipeline lint rules such as secret in pipeline and unpinned image, reported as findings | Kept | [Pipeline definition: Validation and limits](../architecture/pipelines/definition.md#validation-and-limits) | Planned |
| One test command that covers steps, templates and policies | Improved: one command covers steps, templates and policies | [Pipeline definition: Validation and limits](../architecture/pipelines/definition.md#validation-and-limits) | Planned |
| Command-line parity for outside pipelines: test, explain and outside verbs | Kept | [Pipeline definition: Validation and limits](../architecture/pipelines/definition.md#validation-and-limits) | Planned |

### Expressions

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| CEL decisions with a typed yes or no result, no loops or side effects, and a cost limit | Kept | [Pipeline definition: Expressions](../architecture/pipelines/definition.md#expressions) | Built |
| Second expression language producing text and lists, with its own built-ins, size cap and a check refusing the wrong language for a field | Replaced by CEL, one expression language for every field | [Pipeline definition: Expressions](../architecture/pipelines/definition.md#expressions) | Built |
| Expressions checked when saved for type and cost | Kept | [Pipeline definition: Expressions](../architecture/pipelines/definition.md#expressions) | Built |
| Conditions over arbitrary data with payload, variables, boolean logic and regular expressions | Replaced by CEL, one language in every field | [Pipeline definition: Expressions](../architecture/pipelines/definition.md#expressions) | Built |
| Numeric and pattern tests on outputs and inputs, such as greater than, matches and in a set | Kept | [Pipeline definition: Expressions](../architecture/pipelines/definition.md#expressions) | Built |
| Status logic across steps, such as succeeded, failed, skipped and omitted | Kept | [Pipeline definition: Expressions](../architecture/pipelines/definition.md#expressions) | Built |
| Expression-driven retry, approval and gate conditions | Replaced by CEL, one language in every field | [Pipeline definition: Expressions](../architecture/pipelines/definition.md#expressions) | Built |
| Computed values for environment, step inputs, tags and image names | Improved: a general computed value replaces a single format substitution | [Pipeline definition: Expressions](../architecture/pipelines/definition.md#expressions) | Planned |
| Expressions as whole-field values in the pipeline-file fields that take one | Kept | [Pipeline definition: Expressions](../architecture/pipelines/definition.md#expressions) | Planned |
| Each expression field declares the values it may read: trigger and inputs, event body and headers, finished Flight, the form and the person, or the change | Improved: each field's readable values are declared and listed | [Pipeline definition: Expressions](../architecture/pipelines/definition.md#expressions) | Planned |
| Event filters, event-to-input mappings and dedupe keys over the event body, headers and source | Replaced by CEL | [Pipeline definition: Expressions](../architecture/pipelines/definition.md#expressions) | Built |
| Result-trigger filters and mappings over the finished Flight, its outputs and Launch | Replaced by CEL | [Pipeline definition: Expressions](../architecture/pipelines/definition.md#expressions) | Built |
| Form context of inputs, the current person with groups, and the Flight event, for input visibility, computed defaults and option parameters | Replaced by CEL | [Pipeline definition: Expressions](../architecture/pipelines/definition.md#expressions) | Built |
| Verification rules, verify placeholders, routing matches and access rules written as expressions | Replaced by CEL | [Pipeline definition: Expressions](../architecture/pipelines/definition.md#expressions) | Built |
| Notification text and policy conditions written as expressions, and dynamic pipeline generation from Flight data | Replaced by CEL | [Pipeline definition: Expressions](../architecture/pipelines/definition.md#expressions) | Built |
| Expression-driven change risk weights and standard-change conditions over the change, service, component, environment, Flight and variables | Kept | [Pipeline definition: Expressions](../architecture/pipelines/definition.md#expressions) | Built |
| Expression-driven transforms for software inventory records over record and value | Kept | [Pipeline definition: Expressions](../architecture/pipelines/definition.md#expressions) | Built |
| Converter from the retired event filter and mapping language to CEL, keeping the original text and never evaluating it | Replaced by CEL, the retired event language is converted once | [Pipeline definition: Expressions](../architecture/pipelines/definition.md#expressions) | Built |
| Shared helper functions for path walk, comparisons, membership, text, pattern match, glob, default, join, dates, hash, encoding and version | Improved: dates, hashes, encoding and version helpers added | [Pipeline definition: Expressions](../architecture/pipelines/definition.md#expressions) | Built |
| Standard CEL library with optional types and literal-pattern limits | Kept | [Pipeline definition: Expressions](../architecture/pipelines/definition.md#expressions) | Built |
| Evaluation work budget, timeout, depth, length, result size and per-owner and global limits, run sandboxed | Improved: every limit is a visible setting | [Pipeline definition: Expressions](../architecture/pipelines/definition.md#expressions) | Built |
| Compile cache of programs shared across evaluations | Kept | [Pipeline definition: Expressions](../architecture/pipelines/definition.md#expressions) | Built |
| JSON Schema check of event bodies with a size cap and no remote references | Kept | [Pipeline definition: Expressions](../architecture/pipelines/definition.md#expressions) | Built |
| One documentation page listing every expression field, its readable values and worked examples | Improved: one language, one page | [Pipeline definition: Expressions](../architecture/pipelines/definition.md#expressions) | Planned |
| Expression coverage that matches or beats the major CI products in every place a value is computed | Kept | [Pipeline definition: Expressions](../architecture/pipelines/definition.md#expressions) | Planned |

### Import from other systems

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Importer translating pipeline files of other CI systems one way into a proposed pipeline, with a finding per construct and golden tests | Kept | [Pipeline definition: Import from other systems](../architecture/pipelines/definition.md#import-from-other-systems) | Planned |
| Importer detects the source format from file name and first bytes | Kept | [Pipeline definition: Import from other systems](../architecture/pipelines/definition.md#import-from-other-systems) | Planned |
| Importer reads hosted workflow files, with triggers, matrix, services, containers, concurrency, permissions, environment, needs and outputs | Kept | [Pipeline definition: Import from other systems](../architecture/pipelines/definition.md#import-from-other-systems) | Planned |
| Importer reads stage-based YAML, with extends and anchors translated and remote includes needing a person | Kept | [Pipeline definition: Import from other systems](../architecture/pipelines/definition.md#import-from-other-systems) | Planned |
| Importer reads declarative scripted pipelines, with fully scripted pipelines flagged and stages listed | Kept | [Pipeline definition: Import from other systems](../architecture/pipelines/definition.md#import-from-other-systems) | Planned |
| Importer reads job-and-workflow configuration, with approval jobs becoming approval steps and shared packages needing a person | Kept | [Pipeline definition: Import from other systems](../architecture/pipelines/definition.md#import-from-other-systems) | Planned |
| Importer reads task-pipeline files with deployment jobs, schedules and pull request triggers | Kept | [Pipeline definition: Import from other systems](../architecture/pipelines/definition.md#import-from-other-systems) | Planned |
| Importer classifies each construct as exact, different or needing a person, with a next action, so nothing is dropped silently or invented | Kept | [Pipeline definition: Import from other systems](../architecture/pipelines/definition.md#import-from-other-systems) | Planned |
| Importer guide page generated from the same construct tables | Kept | [Pipeline definition: Import from other systems](../architecture/pipelines/definition.md#import-from-other-systems) | Planned |
| Importer dry mode that reports without creating a pipeline | Kept | [Pipeline definition: Import from other systems](../architecture/pipelines/definition.md#import-from-other-systems) | Planned |
| Dry import disables delivering steps until one switch is turned on, found by command patterns and environment or job-name words | Kept | [Pipeline definition: Import from other systems](../architecture/pipelines/definition.md#import-from-other-systems) | Planned |
| Importer rewrites plain jobs onto the built-in templates, with a per-job override and an opt-out, unless matrix, services, secrets, artifacts, environment or approval make the job different | Kept | [Pipeline definition: Import from other systems](../architecture/pipelines/definition.md#import-from-other-systems) | Planned |
| Importer maps common hosted actions to built-in steps by name, with unknown ones needing a person | Kept | [Pipeline definition: Import from other systems](../architecture/pipelines/definition.md#import-from-other-systems) | Planned |
| Importer converts matrix include, exclude, cancel-on-first-failure and max-parallel, with computed matrices needing a person | Kept | [Pipeline definition: Import from other systems](../architecture/pipelines/definition.md#import-from-other-systems) | Planned |
| Importer converts approvals, services and variables | Kept | [Pipeline definition: Import from other systems](../architecture/pipelines/definition.md#import-from-other-systems) | Planned |
| Importer maps source secrets to secret store references by name, never values | Kept | [Pipeline definition: Import from other systems](../architecture/pipelines/definition.md#import-from-other-systems) | Planned |
| Importer offers fixes for missing images and untranslatable conditions and writes a report of findings with code, class, message, next action, file, line and step | Kept | [Pipeline definition: Import from other systems](../architecture/pipelines/definition.md#import-from-other-systems) | Planned |
| Importer from the command line writes the first proposal as the pipeline file and the rest into a folder, with saved report, JSON output and refusal to overwrite without force; the same import serves the API | Kept | [Pipeline definition: Import from other systems](../architecture/pipelines/definition.md#import-from-other-systems) | Planned |
| Importer advice to unshallow in the script where history is needed | Improved: shallow clone is the default and history depth is a checkout option | [Pipeline definition: Import from other systems](../architecture/pipelines/definition.md#import-from-other-systems) | Planned |
| Importer readers never run, fetch, include or evaluate anything from the files they read, with limits on file count and total bytes | Improved: every limit is a visible setting | [Pipeline definition: Import from other systems](../architecture/pipelines/definition.md#import-from-other-systems) | Planned |
| Source reference log of which public documentation each construct came from | Kept | [Pipeline definition: Import from other systems](../architecture/pipelines/definition.md#import-from-other-systems) | Planned |
| Another product's actions, plugins and step images are never run; importers only translate | Kept | [Pipeline definition: Import from other systems](../architecture/pipelines/definition.md#import-from-other-systems) | Planned |
| Importers for other CI systems' input sets and Stations, with an assistant for older controller-based systems and workflow-engine imports | Kept | [Pipeline definition: Import from other systems](../architecture/pipelines/definition.md#import-from-other-systems) | Planned |
| Recreate a replaced Git host's CI as scoped pipelines | Kept | [Pipeline definition: Import from other systems](../architecture/pipelines/definition.md#import-from-other-systems) | Planned |
| Adapters for outside registries, artifact stores and analysis tools, with results in the same findings, gates and reports | Kept | [Pipeline definition: Import from other systems](../architecture/pipelines/definition.md#import-from-other-systems) | Planned |

## Pipelines

### Planning

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Planning a Flight creates it, gives it a Flight number and admits it to a queue or lane in one transaction | Improved: the number comes from a counter per pipeline, so Flights of different pipelines never wait on one lock | [Pipelines: Planning](../architecture/pipelines/index.md#planning) | Planned |
| Plan-only start that shows what a Flight would run, using the same planner as the server and the offline check | Kept | [Pipelines: Planning](../architecture/pipelines/index.md#planning) | Planned |
| Definition and per-step fingerprints recorded for path plans and re-run reuse | Kept | [Pipelines: Planning](../architecture/pipelines/index.md#planning) | Planned |
| Pipeline text stored once per content hash, with the exact text a Flight ran shown on the Flight | Kept | [Pipelines: Planning](../architecture/pipelines/index.md#planning) | Planned |
| Pipeline parsed once per content digest so hundreds of pipelines can start at once | Kept | [Pipelines: Planning](../architecture/pipelines/index.md#planning) | Planned |
| Start a Flight by hand and receive the created Flight | Kept | [Pipelines: Planning](../architecture/pipelines/index.md#planning) | Planned |
| Station asks the server to start a Flight | Kept | [Pipelines: Planning](../architecture/pipelines/index.md#planning) | Planned |
| Draft Flight from unsaved pipeline text with a library override and a hash, secrets only by opt-in; it never deploys, joins a lane, supersedes or satisfies a required check | Kept | [Pipelines: Planning](../architecture/pipelines/index.md#planning) | Planned |
| Draft Flight badge and notice on the Flight | Kept | [Pipelines: Planning](../architecture/pipelines/index.md#planning) | Planned |
| Library override badge and callout on a Flight | Kept | [Pipelines: Planning](../architecture/pipelines/index.md#planning) | Planned |
| Replay of a Flight with edited text | Kept | [Pipelines: Planning](../architecture/pipelines/index.md#planning) | Planned |
| Server-set marker on Flights started with overrides, replays and result triggers | Kept | [Pipelines: Planning](../architecture/pipelines/index.md#planning) | Planned |
| Lookup runs that build option lists for forms, with no secrets, never part of a Flight | Kept | [Pipelines: Planning](../architecture/pipelines/index.md#planning) | Planned |
| Trigger event kinds: push, manual, draft, pull request, schedule, webhook, rollback and lookup | Kept | [Pipelines: Planning](../architecture/pipelines/index.md#planning) | Planned |
| Trigger record on the Flight: event, ref, branch, tag, commit, commit time, actor, message, author, pull request details, fork flag, target branch, inputs, schedule, webhook and changed files | Improved: recorded in state rows with the trigger and its reason | [Pipelines: Planning](../architecture/pipelines/index.md#planning) | Planned |
| Source record: Git or directory source, outside-host credential, resolved addresses pinned by the egress check, and the libraries with their commits | Improved: credentials resolved on the Station from a reference, never stored | [Pipelines: Planning](../architecture/pipelines/index.md#planning) | Planned |
| Each step attempt records what it was given, with where each value came from, a truncated flag, and secret references never values | Improved: values are never stored, only references resolved on the Station | [Pipelines: Planning](../architecture/pipelines/index.md#planning) | Planned |
| Exactly-once push claim per commit, with older mirrors unable to move refs back | Kept | [Pipelines: Planning](../architecture/pipelines/index.md#planning) | Planned |
| Per-pipeline push claims when several pipelines match one push | Kept | [Pipelines: Planning](../architecture/pipelines/index.md#planning) | Planned |
| Push decision history of started, ignored, error and skipped-by-path outcomes per ref | Kept | [Pipelines: Planning](../architecture/pipelines/index.md#planning) | Planned |

### Flight lifecycle

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Flight state as a deterministic fold of an append-only event log | Replaced by state in rows, not an event log | [Pipelines: Flight lifecycle](../architecture/pipelines/index.md#flight-lifecycle) | Planned |
| Engine state as rows keyed by Organization with a snapshot per Flight and a notify channel | Improved: state in rows, partitioned history, an outbox replaces the notify channel | [Pipelines: Flight lifecycle](../architecture/pipelines/index.md#flight-lifecycle) | Planned |
| History of a Flight's state changes listed in order with type, time and data, with an event log tab and timeline | Replaced by history rows and entry-ledger entries shown on the Flight | [Pipelines: Flight lifecycle](../architecture/pipelines/index.md#flight-lifecycle) | Planned |
| Flight and step events: created, cancel requested, resumed, finished, reviewed, queued, skipped, leased, started, lost, canceled and reset | Improved: kept as state and history rows | [Pipelines: Flight lifecycle](../architecture/pipelines/index.md#flight-lifecycle) | Planned |
| Approval events: waiting, approved, rejected and each approval recorded for multi-approver Clearances | Kept | [Pipelines: Flight lifecycle](../architecture/pipelines/index.md#flight-lifecycle) | Planned |
| Reuse record when a re-run takes an earlier outcome | Kept | [Pipelines: Flight lifecycle](../architecture/pipelines/index.md#flight-lifecycle) | Planned |
| Deploy, rollout command and verify events: waiting for lock, waiting for change, opened, action done, observing, phase, closed, command, taken, interval, verdict and override | Kept | [Pipelines: Flight lifecycle](../architecture/pipelines/index.md#flight-lifecycle) | Planned |
| Queue and lane events: held, admitted, bumped, trusted, waiting, started, replaced and skipped | Kept | [Pipelines: Flight lifecycle](../architecture/pipelines/index.md#flight-lifecycle) | Planned |
| Policy evaluated record, with policy and verification decisions written in the same transaction as what they allow so the record alone reproduces them | Kept | [Pipelines: Flight lifecycle](../architecture/pipelines/index.md#flight-lifecycle) | Planned |
| Facts carried with Flight records: project, number, trigger, source, step, attempt, lease, Station, outcome, exit code, outputs, skip kind, deadline, cause, lane, queue, inputs, re-run link, reuse, approvals, tests, findings, bill of materials, artifacts, caches, image, coverage, policy, verify and AI | Kept | [Pipelines: Flight lifecycle](../architecture/pipelines/index.md#flight-lifecycle) | Planned |
| Flight statuses: queued, running, succeeded, failed, canceled | Kept | [Pipelines: Flight lifecycle](../architecture/pipelines/index.md#flight-lifecycle) | Planned |
| Step statuses: pending, queued, claimed, running, waiting, succeeded, failed, skipped, canceled | Kept | [Pipelines: Flight lifecycle](../architecture/pipelines/index.md#flight-lifecycle) | Planned |
| Flight states shown beside status: cancel requested with reason, superseded-by, lane state, queue hold, restriction, review of an emergency rollback | Kept | [Pipelines: Flight lifecycle](../architecture/pipelines/index.md#flight-lifecycle) | Planned |
| Flight created with all steps pending, moving to running on the first normal step claim; a deploy-kind claim does not start it | Kept | [Pipelines: Flight lifecycle](../architecture/pipelines/index.md#flight-lifecycle) | Planned |
| Advance rules queue a step when its needs are met, condition matches, no hold applies, policy and gates pass, resources are available and secrets are allowed | Kept | [Pipelines: Flight lifecycle](../architecture/pipelines/index.md#flight-lifecycle) | Planned |
| Step skipped when upstream is blocked or its condition, path or restriction does not match | Kept | [Pipelines: Flight lifecycle](../architecture/pipelines/index.md#flight-lifecycle) | Planned |
| Step fails when a policy gate blocks, secrets are refused in a draft or pull request Flight, or an image or resources are refused | Kept | [Pipelines: Flight lifecycle](../architecture/pipelines/index.md#flight-lifecycle) | Planned |
| Step canceled by a Flight cancel or by a failed stop-on-first-failure member | Kept | [Pipelines: Flight lifecycle](../architecture/pipelines/index.md#flight-lifecycle) | Planned |
| Finish rule: failed if any step not allowed to fail failed, canceled if any canceled, else succeeded | Kept | [Pipelines: Flight lifecycle](../architecture/pipelines/index.md#flight-lifecycle) | Planned |
| Skip kind recorded for each skipped step: condition, upstream, not needed, superseded, paths or restricted | Kept | [Pipelines: Flight lifecycle](../architecture/pipelines/index.md#flight-lifecycle) | Planned |
| Structured failure cause per step in a closed list: exit, timeout or infrastructure, with the exit code | Kept | [Pipelines: Flight lifecycle](../architecture/pipelines/index.md#flight-lifecycle) | Planned |
| One row per step attempt, so earlier attempts are never lost | Improved: attempts are kept | [Pipelines: Flight lifecycle](../architecture/pipelines/index.md#flight-lifecycle) | Planned |
| A step that never started shows no start or end time | Improved: no false times | [Pipelines: Flight lifecycle](../architecture/pipelines/index.md#flight-lifecycle) | Planned |
| Newer push or pull request Flight cancels older Flights of the same ref and pipeline, on by default for pull requests | Kept | [Pipelines: Flight lifecycle](../architecture/pipelines/index.md#flight-lifecycle) | Planned |
| Superseded Flight records the newer Flight that replaced it, with the cancel reason and a notice | Kept | [Pipelines: Flight lifecycle](../architecture/pipelines/index.md#flight-lifecycle) | Planned |
| Learned sizing recorded at hand-out so a lost attempt keeps its sizing | Kept | [Pipelines: Flight lifecycle](../architecture/pipelines/index.md#flight-lifecycle) | Planned |
| Lease per step attempt with expiry and loss detection | Kept | [Pipelines: Flight lifecycle](../architecture/pipelines/index.md#flight-lifecycle) | Planned |
| Log ordering across servers by a per-lease sequence | Kept | [Pipelines: Flight lifecycle](../architecture/pipelines/index.md#flight-lifecycle) | Planned |
| Deployment phases and verification verdicts shown on the Flight | Kept | [Pipelines: Flight lifecycle](../architecture/pipelines/index.md#flight-lifecycle) | Planned |
| Time-remaining estimate learned from typical step times, from median and percentile ranges of earlier Flights, ignoring outliers and saying when samples are too few | Kept | [Pipelines: Flight lifecycle](../architecture/pipelines/index.md#flight-lifecycle) | Planned |
| Live stream of Flight, step, log and deployment messages across servers over server-sent events, with keepalive, slow-client cutoff and re-authentication | Kept | [Pipelines: Flight lifecycle](../architecture/pipelines/index.md#flight-lifecycle) | Planned |
| Version-skew guard: a Flight with features this server does not understand is shown but never acted on | Improved: cells upgrade one at a time, and an older server never acts on a newer Flight | [Pipelines: Flight lifecycle](../architecture/pipelines/index.md#flight-lifecycle) | Planned |
| Compare a Flight side by side with the system it replaces | Kept | [Pipelines: Flight lifecycle](../architecture/pipelines/index.md#flight-lifecycle) | Planned |
| Pull request Flights record the target branch and link to the pull request | Kept | [Pipelines: Flight lifecycle](../architecture/pipelines/index.md#flight-lifecycle) | Planned |
| Commit page lists the Flights for that commit; repository and branch lists show the last Flight | Kept | [Pipelines: Flight lifecycle](../architecture/pipelines/index.md#flight-lifecycle) | Planned |
| Failed-but-allowed steps shown distinctly from failures | Kept | [Pipelines: Flight lifecycle](../architecture/pipelines/index.md#flight-lifecycle) | Planned |

### Waits and reasons

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Every wait names its reason in words, who or what releases it, a countdown where one exists and the time it first waited | Improved: every wait shows its reason and who or what releases it | [Pipelines: Waits and reasons](../architecture/pipelines/index.md#waits-and-reasons) | Planned |
| Wait kinds with reasons: quota full, cluster full, no Station, Stations busy, retry pause, Flight limit, held and behind priority | Improved: each reason is named and shown in words | [Pipelines: Waits and reasons](../architecture/pipelines/index.md#waits-and-reasons) | Planned |
| Waits on people and environments: person, lock, observe, change Clearance and paused verification, each recording what it waits for | Improved: the reason is named | [Pipelines: Waits and reasons](../architecture/pipelines/index.md#waits-and-reasons) | Planned |
| Held or lane-waiting Flight stays queued with no step queued and shows why | Improved: the reason is shown | [Pipelines: Waits and reasons](../architecture/pipelines/index.md#waits-and-reasons) | Planned |
| Why a Flight did not run recorded for event-started Flights, with the filter, rule or limit that refused it | Kept | [Pipelines: Waits and reasons](../architecture/pipelines/index.md#waits-and-reasons) | Planned |
| Capacity wait: a Station reports quota or cluster full and the step is queued again with a growing pause up to a cap, with the reason displayed | Kept | [Pipelines: Waits and reasons](../architecture/pipelines/index.md#waits-and-reasons) | Planned |
| Capacity wait with a maximum, or none when turned off | Improved: visible setting | [Pipelines: Waits and reasons](../architecture/pipelines/index.md#waits-and-reasons) | Planned |
| A step asking for more than the namespace or quota allows fails naming the limit; a quota wait names its real cause | Improved: the real cause is named | [Pipelines: Waits and reasons](../architecture/pipelines/index.md#waits-and-reasons) | Planned |
| Launch pickup wait with its own limit and failure cause when no Station takes it | Improved: visible setting | [Pipelines: Waits and reasons](../architecture/pipelines/index.md#waits-and-reasons) | Planned |
| Queue wait measured per cause from when needs are met | Improved: measured per cause | [Pipelines: Waits and reasons](../architecture/pipelines/index.md#waits-and-reasons) | Planned |
| Early warnings and queue-wait time shown to the person waiting | Improved: every wait shows its reason | [Pipelines: Waits and reasons](../architecture/pipelines/index.md#waits-and-reasons) | Planned |
| Silent waits get phase lines and a quiet heartbeat naming the cause, and a live-but-quiet indicator with time since last output | Improved: it says why it is quiet | [Pipelines: Waits and reasons](../architecture/pipelines/index.md#waits-and-reasons) | Planned |
| Time-and-capacity breakdown page showing where each Flight's time went, reserved versus used | Kept | [Pipelines: Waits and reasons](../architecture/pipelines/index.md#waits-and-reasons) | Planned |
| Approval wait with quorum from approvers and the environment minimum, self-approval rule recorded at creation, and a protected environment asking again | Improved: a solo developer approves own work by default | [Pipelines: Waits and reasons](../architecture/pipelines/index.md#waits-and-reasons) | Planned |
| Verify paused for a person: approve means passed, reject means failed, with override | Kept | [Pipelines: Waits and reasons](../architecture/pipelines/index.md#waits-and-reasons) | Planned |
| Deploy lock wait with queue of newest or all, free locks handed on | Kept | [Pipelines: Waits and reasons](../architecture/pipelines/index.md#waits-and-reasons) | Planned |
| Deploy wait for change Clearance | Kept | [Pipelines: Waits and reasons](../architecture/pipelines/index.md#waits-and-reasons) | Planned |
| Deploy window and freeze waits, with an emergency Launch going through with a reason and holds holding no lock | Improved: rollback never blocked by a window, lock or freeze | [Pipelines: Waits and reasons](../architecture/pipelines/index.md#waits-and-reasons) | Planned |
| Deploy observe wait while deployment Stations watch the outcome | Kept | [Pipelines: Waits and reasons](../architecture/pipelines/index.md#waits-and-reasons) | Planned |
| Suspend and resume of input and approval steps, with a durable wait that holds no lease | Kept | [Pipelines: Waits and reasons](../architecture/pipelines/index.md#waits-and-reasons) | Planned |
| Restricted Flight for forks, first-time contributors and automation accounts: no secrets, Launch, cache save or push until a person grants run with secrets | Kept | [Pipelines: Waits and reasons](../architecture/pipelines/index.md#waits-and-reasons) | Planned |
| Secrets in a draft or pull request Flight fail before the claim unless allowed | Kept | [Pipelines: Waits and reasons](../architecture/pipelines/index.md#waits-and-reasons) | Planned |
| The record says why a Flight was held or superseded | Improved: shown from state rows | [Pipelines: Waits and reasons](../architecture/pipelines/index.md#waits-and-reasons) | Planned |
| A waiting Flight is announced once per change to assistive technology | Improved: announced once | [Pipelines: Waits and reasons](../architecture/pipelines/index.md#waits-and-reasons) | Planned |

### Retries, timeouts, cancel and re-run

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Retry delay computed as wait multiplied by a back-off factor raised to the failure count, capped, with failures counted since creation or resume | Kept | [Pipelines: Retries, timeouts, cancel and re-run](../architecture/pipelines/index.md#retries-timeouts-cancel-and-re-run) | Planned |
| A retry records a failed attempt and a queued next attempt with a not-before time and a stated reason; the Station is given it only after the back-off | Kept | [Pipelines: Retries, timeouts, cancel and re-run](../architecture/pipelines/index.md#retries-timeouts-cancel-and-re-run) | Planned |
| Retry by kind of failure with back-off: exit code, timeout or infrastructure | Improved: a lost Station is retried by default and a failed test is not; one set of back-off curves | [Pipelines: Retries, timeouts, cancel and re-run](../architecture/pipelines/index.md#retries-timeouts-cancel-and-re-run) | Planned |
| Memory-killed step queued again once with doubled memory when sizing was automatic | Kept | [Pipelines: Retries, timeouts, cancel and re-run](../architecture/pipelines/index.md#retries-timeouts-cancel-and-re-run) | Planned |
| Lost lease recovery with a reaper, a loss limit and the step retry policy | Kept | [Pipelines: Retries, timeouts, cancel and re-run](../architecture/pipelines/index.md#retries-timeouts-cancel-and-re-run) | Planned |
| Lease grace after a server restart so running steps are not marked lost | Kept | [Pipelines: Retries, timeouts, cancel and re-run](../architecture/pipelines/index.md#retries-timeouts-cancel-and-re-run) | Planned |
| Coverage floor failure after success is final; quarantine can flip failures | Kept | [Pipelines: Retries, timeouts, cancel and re-run](../architecture/pipelines/index.md#retries-timeouts-cancel-and-re-run) | Planned |
| Re-run and resume reset failure counts | Kept | [Pipelines: Retries, timeouts, cancel and re-run](../architecture/pipelines/index.md#retries-timeouts-cancel-and-re-run) | Planned |
| Step timeout enforced on the Station: terminate, grace period, then kill, with a hint about network policy | Kept | [Pipelines: Retries, timeouts, cancel and re-run](../architecture/pipelines/index.md#retries-timeouts-cancel-and-re-run) | Planned |
| Separate expiry for input and approval waits | Improved: a slow store never stalls deadlines | [Pipelines: Retries, timeouts, cancel and re-run](../architecture/pipelines/index.md#retries-timeouts-cancel-and-re-run) | Planned |
| Flight timeout excluding waits for approval, lane and holds and the time between its end and a resume, with a fresh budget on resume, the maximum holding for re-runs and resumes, and exactly one server expiring it | Kept | [Pipelines: Retries, timeouts, cancel and re-run](../architecture/pipelines/index.md#retries-timeouts-cancel-and-re-run) | Planned |
| Launch time limit starting when a Station takes the step | Kept | [Pipelines: Retries, timeouts, cancel and re-run](../architecture/pipelines/index.md#retries-timeouts-cancel-and-re-run) | Planned |
| Installation-wide maximum Flight timeout that pipelines may not exceed, with the upper bound visible | Improved: every limit is a visible setting with its default shown | [Pipelines: Retries, timeouts, cancel and re-run](../architecture/pipelines/index.md#retries-timeouts-cancel-and-re-run) | Planned |
| Cancel a Flight: refused when finished, safe to repeat, pending and waiting steps canceled at once and running steps told on the next heartbeat | Kept | [Pipelines: Retries, timeouts, cancel and re-run](../architecture/pipelines/index.md#retries-timeouts-cancel-and-re-run) | Planned |
| Cancel of a Flight with an open Launch and abort-on-cancel sends an abort | Kept | [Pipelines: Retries, timeouts, cancel and re-run](../architecture/pipelines/index.md#retries-timeouts-cancel-and-re-run) | Planned |
| A Launch still open is never abandoned by supersede or lane replace, and Flights holding an open Launch are skipped | Kept | [Pipelines: Retries, timeouts, cancel and re-run](../architecture/pipelines/index.md#retries-timeouts-cancel-and-re-run) | Planned |
| An assistant that proposes a fix for a failed Flight as a pull request, for people to review and merge, never pushing to a protected branch | Improved: a new capability, offered after the first pipelines run | [Pipelines: Retries, timeouts, cancel and re-run](../architecture/pipelines/index.md#retries-timeouts-cancel-and-re-run) | Planned |
| Cancel reason recorded when not by hand: superseded, Flight timeout, replaced in lane, skipped because lane busy, policy | Kept | [Pipelines: Retries, timeouts, cancel and re-run](../architecture/pipelines/index.md#retries-timeouts-cancel-and-re-run) | Planned |
| Supersede cancels older queued or running Flights of the same Project, ref and pipeline file in one transaction, with the pull request default switchable off | Kept | [Pipelines: Retries, timeouts, cancel and re-run](../architecture/pipelines/index.md#retries-timeouts-cancel-and-re-run) | Planned |
| Resume a failed or canceled Flight from the steps that did not succeed, resetting failed, canceled and upstream-skipped steps in the same Flight and workspace while it is kept | Kept | [Pipelines: Retries, timeouts, cancel and re-run](../architecture/pipelines/index.md#retries-timeouts-cancel-and-re-run) | Planned |
| Resume refused for rollback Flights, after a Launch opened and over the maximum, retaking its lane, with advice naming an action that works | Kept | [Pipelines: Retries, timeouts, cancel and re-run](../architecture/pipelines/index.md#retries-timeouts-cancel-and-re-run) | Planned |
| Resume gives a timed-out Flight a fresh timeout and restates whether a draft may use secrets | Kept | [Pipelines: Retries, timeouts, cancel and re-run](../architecture/pipelines/index.md#retries-timeouts-cancel-and-re-run) | Planned |
| Re-run as a new Flight linked to the earlier one, with the same commit, graph, library commits and trigger, recording from which steps it ran | Kept | [Pipelines: Retries, timeouts, cancel and re-run](../architecture/pipelines/index.md#retries-timeouts-cancel-and-re-run) | Planned |
| Re-run from one or several steps, reusing earlier outcomes and outputs and recording which Flight and attempt each reused outcome came from | Kept | [Pipelines: Retries, timeouts, cancel and re-run](../architecture/pipelines/index.md#retries-timeouts-cancel-and-re-run) | Planned |
| Re-run failed steps with the smallest start set covering every failure | Kept | [Pipelines: Retries, timeouts, cancel and re-run](../architecture/pipelines/index.md#retries-timeouts-cancel-and-re-run) | Planned |
| Re-run keeps approvals before the start step and asks again for those after it | Kept | [Pipelines: Retries, timeouts, cancel and re-run](../architecture/pipelines/index.md#retries-timeouts-cancel-and-re-run) | Planned |
| Re-run plan preview and dialog offering whole, failed steps or from a step, showing what runs, what is reused and which approvals are asked again | Kept | [Pipelines: Retries, timeouts, cancel and re-run](../architecture/pipelines/index.md#retries-timeouts-cancel-and-re-run) | Planned |
| Re-run reuse by skip kind: condition, not needed and paths reused; upstream, superseded and restricted evaluated again | Kept | [Pipelines: Retries, timeouts, cancel and re-run](../architecture/pipelines/index.md#retries-timeouts-cancel-and-re-run) | Planned |
| Re-run from a step restores skipped steps' outputs or refuses naming the step | Improved: outputs restored | [Pipelines: Retries, timeouts, cancel and re-run](../architecture/pipelines/index.md#retries-timeouts-cancel-and-re-run) | Planned |
| Re-run advice from one planner-checked function | Improved: advice is always runnable | [Pipelines: Retries, timeouts, cancel and re-run](../architecture/pipelines/index.md#retries-timeouts-cancel-and-re-run) | Planned |
| Re-run refusals with advice: a deploy step is not reused when unsuccessful or when its Launch parts run again, and rollback Flights cannot be re-run | Kept | [Pipelines: Retries, timeouts, cancel and re-run](../architecture/pipelines/index.md#retries-timeouts-cancel-and-re-run) | Planned |
| Re-run planner supports one matrix combination and shows reused findings and results | Kept | [Pipelines: Retries, timeouts, cancel and re-run](../architecture/pipelines/index.md#retries-timeouts-cancel-and-re-run) | Planned |
| Re-run of a draft states whether secrets are allowed; re-run of a pull request keeps its secret permission | Kept | [Pipelines: Retries, timeouts, cancel and re-run](../architecture/pipelines/index.md#retries-timeouts-cancel-and-re-run) | Planned |
| Reused-steps note on a re-run Flight | Kept | [Pipelines: Retries, timeouts, cancel and re-run](../architecture/pipelines/index.md#retries-timeouts-cancel-and-re-run) | Planned |
| Re-run with debug logging | Kept | [Pipelines: Retries, timeouts, cancel and re-run](../architecture/pipelines/index.md#retries-timeouts-cancel-and-re-run) | Planned |
| Run steps according to the outcome of the previous Flight, including fixed and regressed | Kept | [Pipelines: Retries, timeouts, cancel and re-run](../architecture/pipelines/index.md#retries-timeouts-cancel-and-re-run) | Planned |
| Bisect to find the commit that broke a pipeline, with a draft fix pull request | Kept | [Pipelines: Retries, timeouts, cancel and re-run](../architecture/pipelines/index.md#retries-timeouts-cancel-and-re-run) | Planned |
| Rebuild proof for deterministic builds | Kept | [Pipelines: Retries, timeouts, cancel and re-run](../architecture/pipelines/index.md#retries-timeouts-cancel-and-re-run) | Planned |

### Lanes and queues

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Lanes: a named group in which one Flight runs at a time, split by ref, pull request or input | Improved: lane keys are escaped so two different inputs never collide | [Pipelines: Lanes and queues](../architecture/pipelines/index.md#lanes-and-queues) | Planned |
| Lane policy when busy: wait with newest only or all in order, replace the holder, or skip, never combined with supersede | Kept | [Pipelines: Lanes and queues](../architecture/pipelines/index.md#lanes-and-queues) | Planned |
| Flight records the lane it joined, its label, its state of waiting, holding, replaced or skipped, and the Flight on the other side | Kept | [Pipelines: Lanes and queues](../architecture/pipelines/index.md#lanes-and-queues) | Planned |
| Lane holders and waiting Flights kept in order; a lane is released when its holder fails or is canceled, a canceled waiter leaves the line, drafts and re-runs do not join, and a lane with waiters and no live holder recovers by itself | Kept | [Pipelines: Lanes and queues](../architecture/pipelines/index.md#lanes-and-queues) | Planned |
| List a repository's lanes with the holding Flight and the waiting Flights in start order | Kept | [Pipelines: Lanes and queues](../architecture/pipelines/index.md#lanes-and-queues) | Planned |
| Lane banners for waiting, replaced and skipped Flights, and a lane filter | Kept | [Pipelines: Lanes and queues](../architecture/pipelines/index.md#lanes-and-queues) | Planned |
| Scheduled Flights wait in the lane and state why | Improved: the queued reason is shown | [Pipelines: Lanes and queues](../architecture/pipelines/index.md#lanes-and-queues) | Planned |
| Separate release lane for deploys with a Kubernetes priority class, off by default, that gets steps first in a pool that asks without starving builds | Kept | [Pipelines: Lanes and queues](../architecture/pipelines/index.md#lanes-and-queues) | Planned |
| Concurrency limits per Project, pipeline, event kind and automation account hold a Flight with a stable reason code, treating automation-started Flights separately | Improved: every limit is a visible setting and every hold shows its reason | [Pipelines: Lanes and queues](../architecture/pipelines/index.md#lanes-and-queues) | Planned |
| A push to a protected branch or tag, and the main-branch build, is never held by a queue limit | Kept | [Pipelines: Lanes and queues](../architecture/pipelines/index.md#lanes-and-queues) | Planned |
| A burst of automation pull requests is held so the main build goes | Kept | [Pipelines: Lanes and queues](../architecture/pipelines/index.md#lanes-and-queues) | Planned |
| Operator hold on a queued Flight is never released by the limits themselves | Kept | [Pipelines: Lanes and queues](../architecture/pipelines/index.md#lanes-and-queues) | Planned |
| Operator actions on a queued Flight: run next, hold and release, refused with a reason when the Flight cannot move | Kept | [Pipelines: Lanes and queues](../architecture/pipelines/index.md#lanes-and-queues) | Planned |
| Queue panel titled Waiting for room showing why each entry waits, which Flights it waits behind and its position | Kept | [Pipelines: Lanes and queues](../architecture/pipelines/index.md#lanes-and-queues) | Planned |
| Queue order: operator bump first, then priority by class, then age, with protected push, push, pull request, schedule, manual and automation last | Kept | [Pipelines: Lanes and queues](../architecture/pipelines/index.md#lanes-and-queues) | Planned |
| Held Flights go by priority and operator action, in arrival order for one instant, and a held Flight wakes only its holder | Kept | [Pipelines: Lanes and queues](../architecture/pipelines/index.md#lanes-and-queues) | Planned |
| Fair share across Organizations by a maximum running count and a weight, so one Organization cannot starve another | Improved: fair share across Organizations is a visible setting per Organization | [Pipelines: Lanes and queues](../architecture/pipelines/index.md#lanes-and-queues) | Planned |
| Hierarchical fair share across Organization, Project, repository and pipeline weights, with a queue indexed by pool | Improved: fairness extends inside an Organization, with ceilings | [Pipelines: Lanes and queues](../architecture/pipelines/index.md#lanes-and-queues) | Planned |
| Environment queue policy of newest | Kept | [Pipelines: Lanes and queues](../architecture/pipelines/index.md#lanes-and-queues) | Planned |
| Step-level shared limit, semaphore and named lock across repositories and an Organization | Kept | [Pipelines: Lanes and queues](../architecture/pipelines/index.md#lanes-and-queues) | Planned |
| Loop max-parallel waits shown as a hold | Kept | [Pipelines: Lanes and queues](../architecture/pipelines/index.md#lanes-and-queues) | Planned |
| Supersede is all or nothing, sparing open Launches and sibling pipelines, and a superseded Flight is canceled with its step states told truthfully | Improved: states are true after cancel | [Pipelines: Lanes and queues](../architecture/pipelines/index.md#lanes-and-queues) | Planned |

### History and retention

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Keep a Flight, and release it again, so retention never removes it, with a button on the Flight | Kept | [Pipelines: History and retention](../architecture/pipelines/index.md#history-and-retention) | Planned |
| Retention policy: days a finished Flight is kept, days audit entries are kept, archive on or off, pruning on or off, with per-Repository and per-Flight overrides | Improved: each limit is a visible setting with its default shown | [Pipelines: History and retention](../architecture/pipelines/index.md#history-and-retention) | Planned |
| Per-pipeline retention and notification settings | Improved: settable for one pipeline, every limit visible | [Pipelines: History and retention](../architecture/pipelines/index.md#history-and-retention) | Planned |
| Preview of what pruning would remove now, or why nothing would be, shown before pruning can be turned on | Kept | [Pipelines: History and retention](../architecture/pipelines/index.md#history-and-retention) | Planned |
| Each finished Flight archived as one bundle in blob storage with its digest and a small searchable index, the index row staying after the Flight is removed | Kept | [Pipelines: History and retention](../architecture/pipelines/index.md#history-and-retention) | Planned |
| Flight children partitioned by time, with archive and retention by detaching whole partitions | Kept | [Pipelines: History and retention](../architecture/pipelines/index.md#history-and-retention) | Planned |
| Protection by reference: a Flight that deploys, pushes an image, is rolled back to, releases, keeps an artifact, saves infrastructure state or proposes work is kept past retention | Improved: protection is shown on the Flight with the reason | [Pipelines: History and retention](../architecture/pipelines/index.md#history-and-retention) | Planned |
| Retention keeps Launch evidence while removing artifacts and images | Improved: Launch evidence protected from pruning | [Pipelines: History and retention](../architecture/pipelines/index.md#history-and-retention) | Planned |
| Pruning runs in chunks and looks again later when a Flight is protected or pruning could not finish | Improved: pruning is a scheduled job from the job queue with a visible reason | [Pipelines: History and retention](../architecture/pipelines/index.md#history-and-retention) | Planned |
| Retention sweeps for path bases, ended caches, Station identities, variable changes, configuration changes, images, deployment timelines, commands, change and incident records, notices and notifications | Improved: every kept table has a retention setting and a sweep | [Pipelines: History and retention](../architecture/pipelines/index.md#history-and-retention) | Planned |
| Find Flights by Repository, status, branch, tag, actor, commit prefix, pipeline file and date range, including archived Flights | Kept | [Pipelines: History and retention](../architecture/pipelines/index.md#history-and-retention) | Planned |
| Archived Flight page, read-only, with steps, test summaries, audit entries, log line counts and step logs read from the bundle with search | Kept | [Pipelines: History and retention](../architecture/pipelines/index.md#history-and-retention) | Planned |
| Download an archive bundle as line-delimited JSON, with audit entries reduced to ids and hashes unless the caller is an administrator | Kept | [Pipelines: History and retention](../architecture/pipelines/index.md#history-and-retention) | Planned |
| Cross-Flight log search streaming matching lines with totals, bounded by days, number of Flights and number of matches | Kept | [Pipelines: History and retention](../architecture/pipelines/index.md#history-and-retention) | Planned |
| Live event stream, log search, history, archive and retention | Improved: logs in storage objects, archives bounded, no cut splitting characters | [Pipelines: History and retention](../architecture/pipelines/index.md#history-and-retention) | Planned |

### Records

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Hash-chained audit log with export, verification and a stream to standard output | Kept | [Audit trail](../concepts/audit-trail.md) | Building |
| Side effects around steps: policy gates, test report parsing and quarantine, coverage floors, findings and bills of materials, artifact bookkeeping, cache results | Kept | [Pipelines: Records](../architecture/pipelines/index.md#records) | Planned |
| Side effects around steps: step notes, usage for sizing, estimates, attention facts, notifications, audit, delivery metrics, live publishing | Kept | [Pipelines: Records](../architecture/pipelines/index.md#records) | Planned |
| Debrief report for every Flight with per-step covered-commit records and badges | Kept | [Pipelines: Records](../architecture/pipelines/index.md#records) | Planned |
| Evidence pack and change receipt per production Launch as a by-product | Kept | [Pipelines: Records](../architecture/pipelines/index.md#records) | Planned |
| Software graph per repository and global, showing impact, build order, needs and where each piece runs, with refresh and a requirements proposal | Kept | [Pipelines: Records](../architecture/pipelines/index.md#records) | Planned |
| Trace export of Flights to outside tracing tools, off unless an administrator sets an endpoint, with a sampling ratio, trace id derived from the Flight id, and an allow-list of attributes excluding command lines, environment, tokens, secret names and paths | Kept | [Pipelines: Records](../architecture/pipelines/index.md#records) | Planned |
| Metrics endpoint with counters and gauges in a standard scrape format, a generated catalog and disk usage metrics | Kept | [Pipelines: Records](../architecture/pipelines/index.md#records) | Planned |
| Idempotency keys on write requests | Kept | [Pipelines: Records](../architecture/pipelines/index.md#records) | Planned |
| Published performance target for time to first feedback | Kept | [Pipelines: Records](../architecture/pipelines/index.md#records) | Planned |

### Interfaces

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Pipelines list with one row per pipeline file showing status, repository and name, ref, commit, stage dots with one dot per step of the latest Flight, duration, started-by and time | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Pipelines opened as a finder on Mine with search first, a tree of Projects and repositories, stable copyable addresses and a keyboard shortcut to open it | Improved: finder for thousands of pipelines, Projects as folders, never one flat list | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Pipelines list filters All, Mine, Starred, Failing, Scheduled and By hand with counts, a filter box with state held in the address, group by, sort and show more | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Star a pipeline | Improved: stars follow the person across browsers | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Pipeline list actions: open, run with an inputs form, row menu with Flights, ways to run, edit and repository, add buttons and try without saving | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Start a Flight dialog with branch or tag picker, declared inputs drawn as a form with every input type, the server resolving again after each change, a what-will-run preview, variables in effect and library overrides | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Pipeline types for utility, CI and release work that change screens, defaults and measures but not rules | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Folders derived from pipeline names such as payments, api and build | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| One pipeline shown in more than one Project, with one home | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Project pipeline navigation with pages for Pipeline, Flights, Tests, Security, Standards, Insights, Caches, Configuration, Variables, Toggles and Code host, and a trend and pass rate | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Pipeline page header with status, path at the default branch, trigger summary, problem callout, running-now banner, recent Flights strip with success rate, and tiles for median duration, Flight count and slowest step | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Pipeline view modes Live, Text, History and Draw, with a graph, list or text toggle and the validated file shown at the default branch commit | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Pipeline Flights tab with filters by branch or tag, mine, failed, running, started-by kind and date range, paging, log link and whole-Flight re-run | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Applications a pipeline launches, with state tiles, search, view and environment filters, grouping, open Launch, rollback control and paging for pipelines launching hundreds | Improved: the server keeps the list of applications a pipeline launched | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Pipeline insights tab with duration trend, slowest steps, failure causes and queue wait median | Improved: computed from per-step records | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Ways to run tab listing by hand, triggers from the file with schedules and next due time, webhooks with signing state and copyable address, and command-line, API and MCP snippets, with who may run it | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Called-by-other-pipelines panel, and the pipelines this one calls | Improved: Flights record which pipeline started them | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Test delivery of a webhook trigger | Improved: a test delivery shows what would start | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Pipeline start form tab listing the declared inputs | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Pipeline settings tab with concurrency, who can run it, environments it may launch to and editing the file | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Pipeline editor with branch picker, unsaved-changes pill, tab indent, problem list with jump, live preview with steps, and containers | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Editor variables-in-effect aside and library override editor | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Editor actions to run this draft and to run this branch after saving | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Import wizard: choose files from the repository or paste, pick a source format, side-by-side result with findings anchored to lines, dry toggle, fixes, then commit as a pull request or download | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Flights list across the repositories the caller may see, newest first, with needs-attention, in-progress and all pills, list or by-place views, include archived, state chips, filters, search, paging, an events variant and a trend strip | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Flights list with a Launch line per row | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Flight page header with Project, pipeline, number, commit title, status including canceling and every wait kind, allowed-failure, draft and library-override badges, live dot, ref and commit chips, sentence line, estimate line and trace link | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Flight stats band: status, duration, steps, tests and security | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Flight page density toggle between summary and everything, adding lane, timeout countdown, cancel reason and could-not-run steps | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Flight banners: restricted Flight with run with secrets, rollback with acknowledgement, needs newer server, Station and pool hints, superseded, draft, library override, no pipeline file, started-with, variables in effect, verification waiting, deploy waiting, lane position, failed-but-allowed and cannot be resumed | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Flight graph with level columns, status markers, badges, group and chain folding, loop collapse, minimap and keyboard navigation, with skip reasons in words | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Live Flight graph, timeline, critical path, replay and value-stream view | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Matrix and loop panel with a grid of members | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Step panel with attempt chips, timing line with usual time and progress, why it waits, reused-from note, Launch link, deployment, verification and AI result | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Step panel with failed-tests callout, cache results, custom step notes, policy block callout, cause, excerpt, explain failure and image result | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Step facts: group or template, needs, when, on failure, retry, secret references, timeout, waited for a Station and outputs | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Per-attempt inputs view with variable, value, source, standard values and script as given, and where memory and CPU sizing came from | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Failure panel naming what went wrong, such as exit, timeout, killed by memory, policy, deploy, infrastructure, could not run or unknown, with advice and actions | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Flight page shows the running command, time since last output, CPU and memory | Improved: quiet steps are visible | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Flight page tabs for steps and logs, graph outline, tests, coverage, reports, images, verification, security, artifacts, Launches, policy, history and pipeline definition with an edit-as-draft action | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Flight page with progress graphic, Clearance card with evidence and the Flight's data: levels, trigger detail, findings, deployments, re-runs, source and draft | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Flight actions: re-run whole, re-run failed steps, re-run from a step, keep and release a kept Flight, cancel, resume, run next, hold, release and run with secrets | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Flight page live updates through a stream with refetch guards and a running clock | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Failure-first Flight page with a what-failed card showing the last log lines, stage timeline with Clearance gate markers, timing waterfall, critical path and queue time apart from run time | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Flight page tabs are accessible with correct roles and keyboard use | Improved: accessible | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Launch view with overview, details, logs, history, traffic and object tree | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Launches page, release matrix, what-is-where view and Application record | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Clearances page of everything waiting for a decision, with per-person filtering | Improved: Clearances are filtered per person | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Home in one answer: what needs the person, Flights running now with the person's first, Repositories by Project with health, and favorites | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Attention list: what needs a person with why and what to do, items set aside for the caller only with an optional snooze, brought back singly or together, and failures a newer Flight is already retrying | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Attention rule used everywhere: a failed Flight appears only when nothing newer is running, waiting or has succeeded on its branch or pull request | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Activity page and continue list showing each Flight once, including push-started Flights | Improved: no duplicates and no missing Flights | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Personal activity trail with recent items and their exact addresses, what changed since for a Flight, and record, pause, resume and clear | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Test results tab and debrief summary with an empty state that names the cause | Improved: the cause is named | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Tests and coverage page across Flights | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Build caches page | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Stations and pools settings page | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Policy rules settings page | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Variables pages at Project and installation level | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Library pages for starters, templates and steps with used-by and tabs | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Event sources and events page with the decision per trigger | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Insights pages at installation, group and Flight level | Improved: numbers computed from records | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Flights search, log search and audit log pages | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Dependencies page with dependency list and update previews | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Repository page with Overview and Files tabs, branches with trend, tags, about, recent push decisions, badges and links to tests and security | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Repository settings for pipelines: triggers and schedules table, environments allowed, security scanning, webhooks, merge rules, protected tags and badges | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Repositories page by Project | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Pipeline Reviews tab, Hosts, Machine images and Traffic pages | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Work boards, backlog, sprints, items and agents pages | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Work-item stream with action, agent assigned, review requested, handed back and state messages | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Explorer trees with favorites, collections, move and new dialogs | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Group list with tabs All, Mine, Starred, Last visited and compliance scope, an organize wizard, and group pages with a stat band, tabs, and move-Projects and move-Flights actions | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| First-run wizard and setup guide with skip and resume | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Wizards for adding a pipeline, Station with a copyable join command and live appearance, environment, health source, model, policy and connecting a repository, each with a check-and-create summary | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Bring-in-repositories wizard importing from another Git server with select all, import count, stop and retry of failed ones | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Guided interface for a beginner | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Home dashboard of widgets with a viewing switch of mine, my groups or everything, a period choice, and banners for repositories without pipelines, no group and a shared layout | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Home customization: drag and keyboard reorder, small, medium and large sizes, edit settings, remove, add from catalog and make a widget | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Home layout saved per user, adopt or follow a shared layout, stop following without losing the view, with a widget cap | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Role default dashboards that administrators set and reset, with a person able to reset to the role default, and sharing a Project's layout | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Placeholder for a widget not in this version | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Needs-attention widget with setup rows and failed, stuck and needs-a-look items, re-run failed steps or see why, set aside and bring back | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Clearances waiting widget with Project, message, who, expiry, quorum and evidence, with clear and hold | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Flights in the air widget with status, duration and progress, with cancel | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Finished Flights widget with run again as re-run failed steps with a plan and undo | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Latest Launches widget with rollback actions | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Delivery metrics widget with the four measures, ratings and trend against the previous period | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| My groups widget with Project counts and health words | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Open pull requests widget | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Queue and Stations widget showing the number of Flights waiting and the Stations answering, narrowed by the dashboard view | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Security findings widget with critical and high counts and chips | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Finish setting up widget for administrators | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| My work items widget | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Note widget and pinned-view widget at any level | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Custom widgets as data with title, view, sizes, audience of only me, a Project or everyone, settings and a data source, fed by a list, an insights measure or a step that runs code | Improved: defined as data, with preview | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Widget frame with title, count, view all, skeleton, error with try again, stale banner, row caps with show more, empty line, confirm dialog, toasts with undo, focus handoff, primary row action with more menu and number mode | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Widgets mountable below Home at Project, application, environment, repository and pipeline levels | Improved: every level mounts widgets | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Counts that match across header, card and list | Improved: one computation feeds every place a count appears | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Canceled Flights never shown as passed | Improved: canceled is its own state everywhere | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Load failures shown as errors, not as empty | Improved: a failed load shows an error | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Inbox page of personal notices with open and all filter, mark read and dismiss | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Notification settings with per-kind channel, watches per repository or group with level, quiet hours and time zone, digest hour and mail server test | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Top bar with logo, action bar, inbox with count, theme toggle and help button | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Pulse line showing whole-installation health as quiet, running, waiting or failing, announced to screen readers | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Left sidebar grouped as Home, Groups, Repositories, Pipelines, Flights, Clearances, Launches and Artifacts, then Work, Insights, Activity, Library, Access and Settings, collapsible with counts | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Phone tab bar and drawer with Home, Flights, Clearances, Launches and Menu with badges, and one-handed approve | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Phone app with one-tap Clearances | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Breadcrumbs with a per-page override of the last crumb | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Action bar opened by slash or a key chord, searching wizards, actions, pages, Projects, see-why-it-failed and decide-what-is-waiting | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Keyboard shortcuts dialog and tree navigation keys, with single-key shortcuts that can be turned off | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Guide rail on each page saying in plain words where the person is, what they can do and a learn link, with an optional question to a configured model | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| User menu with name and role, search hint, sign out, shortcut toggle, density and theme | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Dark and light theme and density preference, remembered per person | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Skip link, announced page titles, focus management on page change and roles on trees and tabs | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Accessibility rules: no color-only status, no moving primary action, no graph that scrolls only sideways | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Status pill vocabulary of queued, running, passed, failed, waiting for Clearance, canceled, skipped, degraded and unknown, each with shape, color and word | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Page skeleton with breadcrumb, header with title, subtitle, one primary action and status, address-backed tabs, an identical list toolbar and a freshness indicator | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Error boundary per page, tab and widget that resets on navigation | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Footer showing the version | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Banner when no sign-in is configured | Improved: sign-in required from day one | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Pages for features not yet built are hidden until they exist, never a button that does not work | Improved: hidden, not placeholder pages | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Server computes one list of available actions per resource with a reason and who may act | Improved: tested both ways, so no button that does not work | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Buttons that change state show a busy state and cannot be submitted twice | Improved: busy state | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Every list has a visible limit and cursor paging, with cost that does not grow with history | Improved: cursor paging, visible limits, no whole-table reads | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| In-app documentation with search, public and bundled, and a Learn app readable without sign-in with a shipped search index and sections Start here, Concepts, Tutorials, How-to, Guide, Reference and Security, with reader paths for developers, operators, security reviewers and decision makers | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Concept, tutorial, guide, how-to and reference documents covering pipelines, Flights, templates, variables, toggles, policies, environments, Clearances, releases, configuration and Stations, with security and the command line | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Page-to-documentation and wizard-to-documentation links, and plain-word explain links for waits, locks, stopped Flights and Clearances | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Explain-a-failure and AI step help | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Public documentation site with an owner | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Built-in documentation and a try-it API explorer | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| One API contract generating documentation, an API explorer and MCP tools | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Built |
| Command-line client with groups for Flights, releases, Launches, repositories, admin, work, toggles, inventory, fleet, doctor and install, generated from the API contract | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Flight commands: start, list, show, logs, cancel, lanes, resume, re-run, queue, trust, answer and form | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Start a Flight through the API with ref, inputs, libraries and an idempotency key | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Pipeline commands in the command-line tool and tools for agents over MCP, with parity between interfaces | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| MCP tools to validate, write and import a pipeline, read the reference, start, wait for and retry a Flight, decide a Clearance and diagnose a failure | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Wait for a Flight to finish, or to wait on a Clearance, for a bounded time with progress notifications | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Parity table mapping every operation to its MCP, command-line, API and infrastructure-as-code equivalents, with a ratchet on gaps | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Command-line exit codes distinguishing success, failure, usage error, refused by the server, not found and interrupt, including a second interrupt | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Scriptable Flight read as JSON with allowed failures marked | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Platform operations commands: doctor checks, migrate, install, users, a version command and a self-check | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Command-line client and MCP server refuse to send a credential over plain HTTP to a non-local server | Improved: credentials are never sent in plain text | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Language server, device-code sign-in bridge and editor plugins | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Pipeline SDKs in common languages that generate the pipeline document | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Software development kits and feature evaluation endpoints for applications | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Configuration objects API for environments, Station pools, bindings, policies, health sources, libraries, models, secret stores and groups, with history, revision counter, restore, export, apply and import records | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Infrastructure-as-code provider exposing every configuration kind as a resource | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Status and release badges as images for a Repository, pipeline or environment, off by default, switched on by a Repository administrator or shown when the repository is public, with the Markdown to paste | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| API route for step outputs | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Server info with version, schema and whether sign-in is on, public | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| List Repositories the caller may see and show one | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Public demo of the platform | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| The platform builds itself with its own pipeline | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |
| Published, measured parity checklist against the major hosting, CI, delivery and registry platforms | Kept | [Pipelines: Interfaces](../architecture/pipelines/index.md#interfaces) | Planned |


## Pipeline execution

### Station protocol

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Station protocol messages cover lease, start, finish, heartbeat, leave, logs, warm, artifacts, caches, Launch work and state credential | Kept | [Pipeline execution: Station protocol](../architecture/pipelines/execution.md#station-protocol) | Planned |
| Protocol version and capability exchange between Station and server | Kept | [Pipeline execution: Station protocol](../architecture/pipelines/execution.md#station-protocol) | Planned |
| Enrolled-agent principal with an attestation slot, pull and report | Kept | [Pipeline execution: Station protocol](../architecture/pipelines/execution.md#station-protocol) | Planned |
| Upgrade path to the next Station protocol version and certificate-based transport with rotation | Kept | [Pipeline execution: Station protocol](../architecture/pipelines/execution.md#station-protocol) | Planned |
| Station makes only outbound calls over HTTPS with JSON bodies, idempotency keys on retried calls and trace headers | Improved: encrypted by default | [Pipeline execution: Station protocol](../architecture/pipelines/execution.md#station-protocol) | Planned |
| One long-lived outbound encrypted stream per Station, resumable, over the standard encrypted port | Kept | [Pipeline execution: Station protocol](../architecture/pipelines/execution.md#station-protocol) | Planned |
| A Station starts a Flight through the protocol | Kept | [Pipeline execution: Station protocol](../architecture/pipelines/execution.md#station-protocol) | Planned |
| A Station reports a step still running and learns whether it was canceled; several failed beats in a row lose the lease | Kept | [Pipeline execution: Station protocol](../architecture/pipelines/execution.md#station-protocol) | Planned |
| Start call returns whether to cancel | Kept | [Pipeline execution: Station protocol](../architecture/pipelines/execution.md#station-protocol) | Planned |
| Heartbeat kept separate from log flushing | Improved: heartbeat never blocked by a log flush | [Pipeline execution: Station protocol](../architecture/pipelines/execution.md#station-protocol) | Planned |
| Finish call reports how a step ended (succeeded, failed, canceled, lost, refused, waiting) with cause, wait code, memory-killed flag and exit code | Kept | [Pipeline execution: Station protocol](../architecture/pipelines/execution.md#station-protocol) | Planned |
| Finish call also carries outputs, failure excerpt, tests, findings, coverage, collected reports, deploy facts, image record, caches, notes, usage and AI results | Kept | [Pipeline execution: Station protocol](../architecture/pipelines/execution.md#station-protocol) | Planned |
| A result sent again for a finished lease answers success | Kept | [Pipeline execution: Station protocol](../architecture/pipelines/execution.md#station-protocol) | Planned |
| A too-large result is retried without report files | Kept | [Pipeline execution: Station protocol](../architecture/pipelines/execution.md#station-protocol) | Planned |
| Write requests carry idempotency keys and the first answer is replayed for a retention period, so a repeated write returns the first result | Kept | [Pipeline execution: Station protocol](../architecture/pipelines/execution.md#station-protocol) | Planned |
| Protocol response meanings: nothing or stop, lease lost, too large, conflict and refresh credentials | Kept | [Pipeline execution: Station protocol](../architecture/pipelines/execution.md#station-protocol) | Planned |
| Client and response size limits | Improved: every limit a visible setting | [Pipeline execution: Station protocol](../architecture/pipelines/execution.md#station-protocol) | Planned |
| Transient server errors tell the Station to retry rather than that the deployment is gone | Improved: retry signaled, not deletion | [Pipeline execution: Station protocol](../architecture/pipelines/execution.md#station-protocol) | Planned |
| Disk spool holds logs and results while the server is unreachable, flushed with retry back-off, results kept until accepted | Kept | [Pipeline execution: Station protocol](../architecture/pipelines/execution.md#station-protocol) | Planned |
| Spool flush tolerates lines older than the maximum age | Improved: no crash | [Pipeline execution: Station protocol](../architecture/pipelines/execution.md#station-protocol) | Planned |
| Config jobs and config-done routes for application configuration delivery | Kept | [Pipeline execution: Station protocol](../architecture/pipelines/execution.md#station-protocol) | Planned |
| Verify lease and interval routes for verification Stations | Kept | [Pipeline execution: Station protocol](../architecture/pipelines/execution.md#station-protocol) | Planned |
| Pull-request write-back route for GitOps changes | Kept | [Pipeline execution: Station protocol](../architecture/pipelines/execution.md#station-protocol) | Planned |
| Rolling-upgrade gate: servers and Stations of different versions coexist and a server leaves a Flight alone until it understands its newest records | Kept | [Pipeline execution: Station protocol](../architecture/pipelines/execution.md#station-protocol) | Planned |
| A Station asks in batches for the state of Flights it holds work for, so it can remove workspaces of finished Flights | Kept | [Pipeline execution: Station protocol](../architecture/pipelines/execution.md#station-protocol) | Planned |
| Leave call releases a Station's holds so others take over | Kept | [Pipeline execution: Station protocol](../architecture/pipelines/execution.md#station-protocol) | Planned |

### Enrollment and identity

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Join code names a pool, labels, uses, lifetime, ephemeral flag and description; stored only as a hash and shown once | Kept | [Pipeline execution: Enrollment and identity](../architecture/pipelines/execution.md#enrollment-and-identity) | Planned |
| List unexpired join codes without values, create one with labels, limited uses, bounded lifetime and an ephemeral option, and revoke one | Kept | [Pipeline execution: Enrollment and identity](../architecture/pipelines/execution.md#enrollment-and-identity) | Planned |
| Join codes shown with copy commands for each platform | Kept | [Pipeline execution: Enrollment and identity](../architecture/pipelines/execution.md#enrollment-and-identity) | Planned |
| Join proof signed over the join code and public key, with a per-address failure limit on joining | Kept | [Pipeline execution: Enrollment and identity](../architecture/pipelines/execution.md#enrollment-and-identity) | Planned |
| Outbound-only Station enrollment with a join code and key proof, no inbound port, returning identity, pool, kind and labels | Improved: Station keys and signed requests replace shared runner tokens | [Pipeline execution: Enrollment and identity](../architecture/pipelines/execution.md#enrollment-and-identity) | Planned |
| Requests signed with a short validity and a server nonce so no signed assertion is accepted twice by any server | Kept | [Pipeline execution: Enrollment and identity](../architecture/pipelines/execution.md#enrollment-and-identity) | Planned |
| Short-lived access tokens exchanged for signed assertions | Replaced by signed requests from the Station key, with no long-lived bearer token | [Pipeline execution: Enrollment and identity](../architecture/pipelines/execution.md#enrollment-and-identity) | Planned |
| Shared Station tokens, pool tokens and three credential kinds, with an option to require identity | Replaced by Station keys and signed requests for every Station | [Pipeline execution: Enrollment and identity](../architecture/pipelines/execution.md#enrollment-and-identity) | Planned |
| Deploy pool credential limited to Launch work and the pool's targets | Replaced by Station keys and signed requests scoped to the pool | [Pipeline execution: Enrollment and identity](../architecture/pipelines/execution.md#enrollment-and-identity) | Planned |
| Station identity record keeps public key, key age, who enrolled it, the code used, revoke reason and rotation request; revoked rather than deleted | Kept | [Pipeline execution: Enrollment and identity](../architecture/pipelines/execution.md#enrollment-and-identity) | Planned |
| Key rotation on a schedule or on administrator request, new key written beside the old, crash-safe | Improved: signed handover proving both keys | [Pipeline execution: Enrollment and identity](../architecture/pipelines/execution.md#enrollment-and-identity) | Planned |
| Clock-skew tolerance with server time reported so the Station corrects its offset | Kept | [Pipeline execution: Enrollment and identity](../architecture/pipelines/execution.md#enrollment-and-identity) | Planned |
| Revocation checked on every request by any server; revoke takes the Station's leases and queues its held steps again | Improved: immediate across the cell | [Pipeline execution: Enrollment and identity](../architecture/pipelines/execution.md#enrollment-and-identity) | Planned |
| Server-set fields never taken from the Station: Organization, pool, kind, authentication and identity | Kept | [Pipeline execution: Enrollment and identity](../architecture/pipelines/execution.md#enrollment-and-identity) | Planned |
| Enrolled Station is the only caller who may act on its lease or claim its id | Kept | [Pipeline execution: Enrollment and identity](../architecture/pipelines/execution.md#enrollment-and-identity) | Planned |
| Ephemeral Stations that revoke themselves on leave | Kept | [Pipeline execution: Enrollment and identity](../architecture/pipelines/execution.md#enrollment-and-identity) | Planned |
| Token prefixes that secret scanners recognize | Kept | [Pipeline execution: Enrollment and identity](../architecture/pipelines/execution.md#enrollment-and-identity) | Planned |
| Accept rules checked before anything runs: Projects, repositories, images and digests, executors, environments, pull requests, drafts, maximum timeout and denied environment names | Kept | [Pipeline execution: Enrollment and identity](../architecture/pipelines/execution.md#enrollment-and-identity) | Planned |
| Accept list lives in the Station's own file and the server cannot change it | Kept | [Pipeline execution: Enrollment and identity](../architecture/pipelines/execution.md#enrollment-and-identity) | Planned |
| Accept rules reported to the server so it avoids offering refused work | Kept | [Pipeline execution: Enrollment and identity](../architecture/pipelines/execution.md#enrollment-and-identity) | Planned |
| Refusal is an outcome that is audited and shows its reason | Kept | [Pipeline execution: Enrollment and identity](../architecture/pipelines/execution.md#enrollment-and-identity) | Planned |
| Station labels from configuration and join code; a pipeline selector needs all labels; a step selector gives its own Station and workspace | Kept | [Pipeline execution: Enrollment and identity](../architecture/pipelines/execution.md#enrollment-and-identity) | Planned |
| Station features such as image building and AI so a Flight waits for a capable Station | Kept | [Pipeline execution: Enrollment and identity](../architecture/pipelines/execution.md#enrollment-and-identity) | Planned |
| Live Station roster with kind, executor, operating system, architecture, version, pool, labels, targets, features and accept rules, pruned when stale | Kept | [Pipeline execution: Enrollment and identity](../architecture/pipelines/execution.md#enrollment-and-identity) | Planned |
| Stations page listing online, offline and revoked state, pool, labels, key fingerprint and age, accepts, running work, last seen, pool autoscaler status and summary | Kept | [Pipeline execution: Enrollment and identity](../architecture/pipelines/execution.md#enrollment-and-identity) | Planned |
| Rotate key and revoke with a reason from the Stations page, with a pools table | Kept | [Pipeline execution: Enrollment and identity](../architecture/pipelines/execution.md#enrollment-and-identity) | Planned |
| Add-Station wizard that polls for the first appearance | Kept | [Pipeline execution: Enrollment and identity](../architecture/pipelines/execution.md#enrollment-and-identity) | Planned |
| A Station that never connects shows a reason rather than an endless spinner | Improved: reason shown | [Pipeline execution: Enrollment and identity](../architecture/pipelines/execution.md#enrollment-and-identity) | Planned |
| A Station reports a permanent refusal differently from a network error | Improved: distinct readiness message | [Pipeline execution: Enrollment and identity](../architecture/pipelines/execution.md#enrollment-and-identity) | Planned |
| Station pools of kind build or deploy with Projects, events, targets, labels, system selectors, require-identity and release-first settings; a default pool always exists | Kept | [Pipeline execution: Enrollment and identity](../architecture/pipelines/execution.md#enrollment-and-identity) | Planned |
| Station pools for macOS, Windows, GPU and mobile builds | Kept | [Pipeline execution: Enrollment and identity](../architecture/pipelines/execution.md#enrollment-and-identity) | Planned |
| Station on Linux, macOS and Windows with no Kubernetes needed | Kept | [Pipeline execution: Enrollment and identity](../architecture/pipelines/execution.md#enrollment-and-identity) | Planned |
| Customer-side site agent: outbound only, relaying, with local stores, the one program touching customer systems | Kept | [Pipeline execution: Enrollment and identity](../architecture/pipelines/execution.md#enrollment-and-identity) | Planned |
| Deploy Station pool with deploy rights and a target observer | Kept | [Pipeline execution: Enrollment and identity](../architecture/pipelines/execution.md#enrollment-and-identity) | Planned |
| One-command join of a Station on a laptop or server, with a service unit | Kept | [Pipeline execution: Enrollment and identity](../architecture/pipelines/execution.md#enrollment-and-identity) | Planned |
| Station doctor command that checks its own setup | Kept | [Pipeline execution: Enrollment and identity](../architecture/pipelines/execution.md#enrollment-and-identity) | Planned |
| Station command-line options: enroll with a join code, concurrency, executor, labels, Kubernetes, secrets, health and metrics listeners, profiling, tracing, ephemeral cleanup and host-executor guard | Improved: join codes and keys only; shared bearer tokens are gone | [Pipeline execution: Enrollment and identity](../architecture/pipelines/execution.md#enrollment-and-identity) | Planned |
| Admin commands to list, join, revoke and rotate Stations | Kept | [Pipeline execution: Enrollment and identity](../architecture/pipelines/execution.md#enrollment-and-identity) | Planned |
| Station configuration from flags, environment, file and defaults in that order; unknown keys refused with the line; relative paths relative to the file | Kept | [Pipeline execution: Enrollment and identity](../architecture/pipelines/execution.md#enrollment-and-identity) | Planned |
| Station settings for spool, warm images, proxy, accept rules, Kubernetes, secrets, reports, images, deploy and health sources | Improved: every limit a visible setting | [Pipeline execution: Enrollment and identity](../architecture/pipelines/execution.md#enrollment-and-identity) | Planned |
| Station packaged as a system package, service unit, install script and chart | Kept | [Pipeline execution: Enrollment and identity](../architecture/pipelines/execution.md#enrollment-and-identity) | Planned |
| Station self-update from a signed channel with version window, waves, atomic swap and rollback | Kept | [Pipeline execution: Enrollment and identity](../architecture/pipelines/execution.md#enrollment-and-identity) | Planned |
| Station auto-update on hosted pools; expiry published as API data; notice to self-hosted owners | Kept | [Pipeline execution: Enrollment and identity](../architecture/pipelines/execution.md#enrollment-and-identity) | Planned |
| Station pool update policy | Kept | [Pipeline execution: Enrollment and identity](../architecture/pipelines/execution.md#enrollment-and-identity) | Planned |
| Customer-held job-policy hook on a Station | Kept | [Pipeline execution: Enrollment and identity](../architecture/pipelines/execution.md#enrollment-and-identity) | Planned |
| Role for managing Stations | Kept | [Pipeline execution: Enrollment and identity](../architecture/pipelines/execution.md#enrollment-and-identity) | Planned |

### Claiming work

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Hand back a leased step that has not started so another Station can take it, also when a Station disconnects, same attempt | Kept | [Pipeline execution: Claiming work](../architecture/pipelines/execution.md#claiming-work) | Planned |
| Pool and label hints on a Flight steer its steps to matching Stations | Kept | [Pipeline execution: Claiming work](../architecture/pipelines/execution.md#claiming-work) | Planned |
| Step goes only to Stations with the needed feature | Kept | [Pipeline execution: Claiming work](../architecture/pipelines/execution.md#claiming-work) | Planned |
| Long-poll lease request: first poll immediate, then long waits up to a cap, waiters grouped by pool, labels, features and accept rules | Improved: one signed stream on which the server offers work | [Pipeline execution: Claiming work](../architecture/pipelines/execution.md#claiming-work) | Planned |
| Fair wake: one waiter per queued step, longest-waiting first, matching Stations only, idle Stations found among busy ones, fruitless wakes passed on | Kept | [Pipeline execution: Claiming work](../architecture/pipelines/execution.md#claiming-work) | Planned |
| Periodic sweep so steps queued on other servers are found | Kept | [Pipeline execution: Claiming work](../architecture/pipelines/execution.md#claiming-work) | Planned |
| Idle Stations preferred over busy ones for new Flights | Kept | [Pipeline execution: Claiming work](../architecture/pipelines/execution.md#claiming-work) | Planned |
| Flight affinity sends all steps of a Flight to the Station holding its workspace | Kept | [Pipeline execution: Claiming work](../architecture/pipelines/execution.md#claiming-work) | Planned |
| Takeover by another Station only after the holder is silent, from a fresh workspace with a warning, logged with where the Flight moved | Kept | [Pipeline execution: Claiming work](../architecture/pipelines/execution.md#claiming-work) | Planned |
| Restarted Station does not adopt a running step: the lease is gone and the step runs again once | Kept | [Pipeline execution: Claiming work](../architecture/pipelines/execution.md#claiming-work) | Planned |
| Leases with time-to-live, heartbeat renewal and a fencing token | Improved: fenced, time from the database clock | [Pipeline execution: Claiming work](../architecture/pipelines/execution.md#claiming-work) | Planned |
| Lease grant carries lease id, Station, inputs and, for deploy kinds, a deadline | Kept | [Pipeline execution: Claiming work](../architecture/pipelines/execution.md#claiming-work) | Planned |
| Heartbeat and log appends both renew the lease and mark the Station seen | Kept | [Pipeline execution: Claiming work](../architecture/pipelines/execution.md#claiming-work) | Planned |
| Lost lease, unrequested cancel, lost outcome, retry, memory retry and capacity wait return the step to the queue with a not-before time | Kept | [Pipeline execution: Claiming work](../architecture/pipelines/execution.md#claiming-work) | Planned |
| Reaper on every server expires leases, approval and Launch deadlines and Flight time limits, recovers lanes and queues, and dispatches locks | Kept | [Pipeline execution: Claiming work](../architecture/pipelines/execution.md#claiming-work) | Planned |
| Expired lease deleted conditionally so exactly one server wins, the step requeued within a lost-attempt budget separate from retry | Kept | [Pipeline execution: Claiming work](../architecture/pipelines/execution.md#claiming-work) | Planned |
| Server restart gives every lease a fresh period so a working Station carries on and a gone one expires | Kept | [Pipeline execution: Claiming work](../architecture/pipelines/execution.md#claiming-work) | Planned |
| A Station that learns its lease is lost stops the step and discards its result; late writes are refused | Kept | [Pipeline execution: Claiming work](../architecture/pipelines/execution.md#claiming-work) | Planned |
| Draining server answers nothing; a disconnect during a lease releases it | Kept | [Pipeline execution: Claiming work](../architecture/pipelines/execution.md#claiming-work) | Planned |
| Urgent release lane for deploys, rollouts and steps after a Clearance, ordered first in pools that say so | Kept | [Pipeline execution: Claiming work](../architecture/pipelines/execution.md#claiming-work) | Planned |
| Credentials for registry push and outside-host write-back minted only at lease time | Improved: resolved on the Station from a reference | [Pipeline execution: Claiming work](../architecture/pipelines/execution.md#claiming-work) | Planned |
| Job contents cover step, image, script, environment, timeout, source, containers, sizing, workspace, library, reports, artifacts, cache and deploy, with secret references only | Improved: references only | [Pipeline execution: Claiming work](../architecture/pipelines/execution.md#claiming-work) | Planned |
| A Station says when a step has started and when it is leaving | Kept | [Pipeline execution: Claiming work](../architecture/pipelines/execution.md#claiming-work) | Planned |
| Placement by free CPU and memory; a personal machine holds back | Kept | [Pipeline execution: Claiming work](../architecture/pipelines/execution.md#claiming-work) | Planned |
| Cache-aware placement and a Git-cache role for a site Station | Kept | [Pipeline execution: Claiming work](../architecture/pipelines/execution.md#claiming-work) | Planned |
| Step queue claimed in a short indexed transaction without scanning every queued step | Improved: indexed claim | [Pipeline execution: Claiming work](../architecture/pipelines/execution.md#claiming-work) | Planned |

### Step execution

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Executors: host, rootless container sandbox, Kubernetes pod and a lightweight wrapper | Improved: one execution path; option injection in image names closed; deadlines on API calls | [Pipeline execution: Step execution](../architecture/pipelines/execution.md#step-execution) | Planned |
| Host executor runs a process group with a minimal environment for trusted pipelines only, refusing services, resource asks and custom steps | Improved: isolation stated on the Flight; limits enforced or the step refused | [Pipeline execution: Step execution](../architecture/pipelines/execution.md#step-execution) | Planned |
| Container executor: one container per step with workspace and step files mounted, services as sibling containers in a pod, resource flags and graceful stop | Kept | [Pipeline execution: Step execution](../architecture/pipelines/execution.md#step-execution) | Planned |
| Container executor detects the engine on its own and samples usage from control groups | Kept | [Pipeline execution: Step execution](../architecture/pipelines/execution.md#step-execution) | Planned |
| Kubernetes executor: one pod per step attempt with step, helper, service and optional init containers, reserving only what the step needs | Improved: reservation per step, not per Flight or stage | [Pipeline execution: Step execution](../architecture/pipelines/execution.md#step-execution) | Planned |
| Restricted pod security by default: non-root, no privilege escalation, all capabilities dropped, runtime-default seccomp, private home | Kept | [Pipeline execution: Step execution](../architecture/pipelines/execution.md#step-execution) | Planned |
| Passwd entry overlay through an init container so any user ID works | Kept | [Pipeline execution: Step execution](../architecture/pipelines/execution.md#step-execution) | Planned |
| Crash-looping pods and bad images fail the step with their own reason | Kept | [Pipeline execution: Step execution](../architecture/pipelines/execution.md#step-execution) | Planned |
| Workspace handed into a pod and only changed files handed back, with size caps | Kept | [Pipeline execution: Step execution](../architecture/pipelines/execution.md#step-execution) | Planned |
| Quota-aware start waits for room, fails at once with both numbers when a step can never fit, and names the cause | Improved: cause shown | [Pipeline execution: Step execution](../architecture/pipelines/execution.md#step-execution) | Planned |
| Pod reaper removes leaked pods of finished, unknown, orphaned, overage or lease-lost Flights and keeps failed pods for debugging | Improved: removes only its own Station's pods | [Pipeline execution: Step execution](../architecture/pipelines/execution.md#step-execution) | Planned |
| Pod priority classes for build and urgent release-lane work | Kept | [Pipeline execution: Step execution](../architecture/pipelines/execution.md#step-execution) | Planned |
| Out-of-memory detection that reports a memory-killed cause | Kept | [Pipeline execution: Step execution](../architecture/pipelines/execution.md#step-execution) | Planned |
| Out-of-memory kill retried once with doubled memory | Kept | [Pipeline execution: Step execution](../architecture/pipelines/execution.md#step-execution) | Planned |
| Tools setting places helper tools read-only in the step container, checked at start, refused on the host executor | Kept | [Pipeline execution: Step execution](../architecture/pipelines/execution.md#step-execution) | Planned |
| Image-build, deploy, AI and verify step modes | Kept | [Pipeline execution: Step execution](../architecture/pipelines/execution.md#step-execution) | Planned |
| Cancel path: server flag, heartbeat, step cancel, executor stop, outcome canceled; a lost lease stops without a report; shutdown hands work back | Kept | [Pipeline execution: Step execution](../architecture/pipelines/execution.md#step-execution) | Planned |
| Graceful shutdown with a grace period that hands work back | Kept | [Pipeline execution: Step execution](../architecture/pipelines/execution.md#step-execution) | Planned |
| Health endpoints for liveness and readiness on a Station | Kept | [Pipeline execution: Step execution](../architecture/pipelines/execution.md#step-execution) | Planned |
| Vitals watchdog that exits a stalled Station, including one whose lease loop is stuck | Kept | [Pipeline execution: Step execution](../architecture/pipelines/execution.md#step-execution) | Planned |
| Metrics, profiling and tracing listeners on a Station | Kept | [Pipeline execution: Step execution](../architecture/pipelines/execution.md#step-execution) | Planned |
| Proxy and custom certificate authority support in the Station HTTP client | Kept | [Pipeline execution: Step execution](../architecture/pipelines/execution.md#step-execution) | Planned |
| Trace context propagated from the Flight to the Station and back | Kept | [Pipeline execution: Step execution](../architecture/pipelines/execution.md#step-execution) | Planned |

### Checkout

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Shallow checkout of the exact commit by default for Flights | Improved: shallow default; the original only did full clones | [Pipeline execution: Checkout](../architecture/pipelines/execution.md#checkout) | Planned |
| Full-history, sparse, partial, submodule and large-file checkout options, and no checkout, set by a checkout control key | Improved: added to the original's full clones | [Pipeline execution: Checkout](../architecture/pipelines/execution.md#checkout) | Planned |
| A step can tell whether its checkout is shallow or has full history | Improved: exposed | [Pipeline execution: Checkout](../architecture/pipelines/execution.md#checkout) | Planned |
| Detached checkout with tags available for describe | Kept | [Pipeline execution: Checkout](../architecture/pipelines/execution.md#checkout) | Planned |
| Fork and pull request heads reachable for a Flight clone | Improved: pull refs fetched explicitly when needed | [Pipeline execution: Checkout](../architecture/pipelines/execution.md#checkout) | Planned |
| Read-only per-Flight credential for clones of hosted repositories | Improved: judged by the same rules as people, resolved on the Station from a reference | [Pipeline execution: Checkout](../architecture/pipelines/execution.md#checkout) | Planned |
| Clone credential for an outside host scoped to its origin, with resolved addresses pinned, never sent to other hosts | Improved: resolved on the Station from a reference; ambient server credentials never used | [Pipeline execution: Checkout](../architecture/pipelines/execution.md#checkout) | Planned |
| Clone credential set for one process only and never written to the workspace | Improved: resolved on the Station from a reference | [Pipeline execution: Checkout](../architecture/pipelines/execution.md#checkout) | Planned |
| Clone credentials for an outside host never handed to restricted or fork Flights | Improved: withheld | [Pipeline execution: Checkout](../architecture/pipelines/execution.md#checkout) | Planned |
| Library repositories hosted here get their own read credentials | Improved: resolved on the Station from a reference | [Pipeline execution: Checkout](../architecture/pipelines/execution.md#checkout) | Planned |
| Git hardening on the Station: argument lists never shell, environment allow-list, no system or user config, no prompts, dangerous settings overridden | Kept | [Pipeline execution: Checkout](../architecture/pipelines/execution.md#checkout) | Planned |
| Git hardening on the Station: safe transports only, process group killed on timeout, output and memory ceilings, credentials redacted | Kept | [Pipeline execution: Checkout](../architecture/pipelines/execution.md#checkout) | Planned |
| Per-Station bare mirror per repository so clones fetch only new objects, with partial and sparse checkout | Improved: reference mirror and filtered fetch | [Pipeline execution: Checkout](../architecture/pipelines/execution.md#checkout) | Planned |
| Directory source for local runs refused on remote Stations | Kept | [Pipeline execution: Checkout](../architecture/pipelines/execution.md#checkout) | Planned |

### Workspace

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Workspace carried between steps on the Station's disk or as an archive of changed files, with size limits and merging of concurrent steps | Kept | [Pipeline execution: Workspace](../architecture/pipelines/execution.md#workspace) | Planned |
| Workspace content-addressed so steps do not re-clone | Kept | [Pipeline execution: Workspace](../architecture/pipelines/execution.md#workspace) | Planned |
| Workspace exclusion list for what carries between steps | Kept | [Pipeline execution: Workspace](../architecture/pipelines/execution.md#workspace) | Planned |
| Workspace moves with a Flight when another Station takes over: new workspace id, fresh checkout | Kept | [Pipeline execution: Workspace](../architecture/pipelines/execution.md#workspace) | Planned |
| Workspace layout on the Station: per-Flight workspace, step files, spool, identity, copies, library mirrors and staging, with a per-Flight lock | Kept | [Pipeline execution: Workspace](../architecture/pipelines/execution.md#workspace) | Planned |
| Libraries mirrored into the workspace per address, one fetch at a time, commit-pinned, executable bits kept and size-limited | Kept | [Pipeline execution: Workspace](../architecture/pipelines/execution.md#workspace) | Planned |
| Workspace garbage collection removes workspaces older than a day | Improved: never removes a workspace in use | [Pipeline execution: Workspace](../architecture/pipelines/execution.md#workspace) | Planned |
| Resume keeps the workspace for a limited time, refused after a deployment opened; a re-run uses a fresh checkout | Kept | [Pipeline execution: Workspace](../architecture/pipelines/execution.md#workspace) | Planned |
| Path joins in a shared workspace resist symlink swaps | Improved: path checks and use are one step | [Pipeline execution: Workspace](../architecture/pipelines/execution.md#workspace) | Planned |

### Images

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Image identity resolved to a digest, so one tag is never two meanings in cache keys | Kept | [Pipeline execution: Images](../architecture/pipelines/execution.md#images) | Planned |
| Image build through a rootless container image builder per build, never inside the step pod | Improved: builder chosen by trust level; multi-tag push safe | [Pipeline execution: Images](../architecture/pipelines/execution.md#images) | Planned |
| Builder daemon run by the operator over mutual TLS, one builder per platform allowed, permitted by the executor accept list | Kept | [Pipeline execution: Images](../architecture/pipelines/execution.md#images) | Planned |
| Image-build mode of a Station: no script, builder client | Kept | [Pipeline execution: Images](../architecture/pipelines/execution.md#images) | Planned |
| Multi-platform image output as an OCI layout pushed by the Station, with multi-architecture index and digest outputs | Kept | [Pipeline execution: Images](../architecture/pipelines/execution.md#images) | Planned |
| Build context from the workspace with multi-stage target and platform list; paths cannot escape the workspace | Kept | [Pipeline execution: Images](../architecture/pipelines/execution.md#images) | Planned |
| Build context ignore rules, size and file count limits, an error naming the biggest kept directories, and refusal of expansion bombs and hostile archives | Kept | [Pipeline execution: Images](../architecture/pipelines/execution.md#images) | Planned |
| Build arguments from literals, Flight id, step output or input | Kept | [Pipeline execution: Images](../architecture/pipelines/execution.md#images) | Planned |
| Build secrets passed to the image builder by reference, passing only over the builder session, never into pods, layers, logs, events or the database | Kept | [Pipeline execution: Images](../architecture/pipelines/execution.md#images) | Planned |
| Image tags across several registries including the built-in one; a tag naming none uses the built-in registry | Kept | [Pipeline execution: Images](../architecture/pipelines/execution.md#images) | Planned |
| Pull requests and drafts never push images or write build cache | Kept | [Pipeline execution: Images](../architecture/pipelines/execution.md#images) | Planned |
| Image names that look like options are refused | Improved: option injection closed | [Pipeline execution: Images](../architecture/pipelines/execution.md#images) | Planned |
| Image scan inside the builder with fail threshold and report or enforce mode, failing before push, and a bill of materials | Kept | [Pipeline execution: Images](../architecture/pipelines/execution.md#images) | Planned |
| Scanner image pinned and vulnerability databases mirrored; scan steps never taken from build cache | Kept | [Pipeline execution: Images](../architecture/pipelines/execution.md#images) | Planned |
| Image signing with the Station's own key that steps never see, or a secret-store key, with signatures and attestations | Kept | [Pipeline execution: Images](../architecture/pipelines/execution.md#images) | Planned |
| Keyless image signing | Kept | [Pipeline execution: Images](../architecture/pipelines/execution.md#images) | Planned |
| Build provenance written by the Station as a signed statement; bill of materials and provenance kept as artifacts | Kept | [Pipeline execution: Images](../architecture/pipelines/execution.md#images) | Planned |
| Image build cache per trust scope, with a protected scope written only by default-branch pushes and fork pull requests importing only their own | Improved: one tag per scope, not a single mutable tag | [Pipeline execution: Images](../architecture/pipelines/execution.md#images) | Planned |
| Image build cache kept in a registry repository, named separately from step caches | Improved: renamed to build cache | [Pipeline execution: Images](../architecture/pipelines/execution.md#images) | Planned |
| Station accept rule that refuses images not on its list or, when set, not named by digest | Kept | [Pipeline execution: Images](../architecture/pipelines/execution.md#images) | Planned |
| Image pull policy chosen per step with tag drift refreshed, and private registry pull secrets | Improved: per-step policy with tag refresh | [Pipeline execution: Images](../architecture/pipelines/execution.md#images) | Planned |
| Registry push credential verified when a Station starts, and registry-to-project mismatch caught at configuration time | Improved: caught early | [Pipeline execution: Images](../architecture/pipelines/execution.md#images) | Planned |
| Built-in registry credential issued per Flight | Kept | [Pipeline execution: Images](../architecture/pipelines/execution.md#images) | Planned |
| Live build progress output | Kept | [Pipeline execution: Images](../architecture/pipelines/execution.md#images) | Planned |
| Image step outputs and record: digest, image, tags, whether pushed and whether signed | Kept | [Pipeline execution: Images](../architecture/pipelines/execution.md#images) | Planned |
| Image names, tags, digests and platforms recorded per build so the Flight that built a digest is found; records outlive the Flight | Kept | [Pipeline execution: Images](../architecture/pipelines/execution.md#images) | Planned |
| A step can run in the image the same Flight built | Kept | [Pipeline execution: Images](../architecture/pipelines/execution.md#images) | Planned |
| Images tab on a Flight: digest, size, platforms, tags, signature, build, vulnerabilities and download | Kept | [Pipeline execution: Images](../architecture/pipelines/execution.md#images) | Planned |
| Image detail: where it came from, base images, signature and bill of materials, findings by severity and where it is deployed | Kept | [Pipeline execution: Images](../architecture/pipelines/execution.md#images) | Planned |
| Image lookup by digest, reference, tag or component, with a latest-image card and the Flight that built each | Kept | [Pipeline execution: Images](../architecture/pipelines/execution.md#images) | Planned |
| Mobile builds for Android, iOS and macOS | Kept | [Pipeline execution: Images](../architecture/pipelines/execution.md#images) | Planned |
| Built-in OCI registry with push and pull, holding images and chart packages, needing no configuration | Kept | [Pipeline execution: Images](../architecture/pipelines/execution.md#images) | Planned |
| Registry page: push and pull instructions, repositories with quota meters, image delete and the policy in force with where each part comes from | Kept | [Pipeline execution: Images](../architecture/pipelines/execution.md#images) | Planned |
| List a repository's images newest first with digest, tags, size, platforms, creator, Flight, signature, bill of materials and vulnerability counts; inspect a manifest | Kept | [Pipeline execution: Images](../architecture/pipelines/execution.md#images) | Planned |
| Inspect an image or OCI artifact by tag or digest with attachments, platforms and pull reference | Kept | [Pipeline execution: Images](../architecture/pipelines/execution.md#images) | Planned |
| Delete an image or only a tag, by a Repository administrator, refused for an immutable tag or protected image | Kept | [Pipeline execution: Images](../architecture/pipelines/execution.md#images) | Planned |
| Registry policy at installation, Group or Repository level: quota, retention and immutable tags; a Repository administrator may lower but not raise the quota | Improved: caps are visible settings | [Pipeline execution: Images](../architecture/pipelines/execution.md#images) | Planned |
| Retention rules by untagged days, keep last N and keep tags, with a preview showing the reason for each deletion candidate before running | Kept | [Pipeline execution: Images](../architecture/pipelines/execution.md#images) | Planned |
| Tags per repository capped by default; untagged manifests stay until an opt-in retention policy removes them; expired uploads removed; uploads resumable on any server | Improved: caps and retention are visible settings | [Pipeline execution: Images](../architecture/pipelines/execution.md#images) | Planned |
| Registry status: on or off, address, host to write before a repository, plain HTTP or not, blob store, limits and repository count | Kept | [Pipeline execution: Images](../architecture/pipelines/execution.md#images) | Planned |
| Registry blobs encrypted at rest with keys held per Organization | Kept | [Pipeline execution: Images](../architecture/pipelines/execution.md#images) | Built |
| Registry blobs shared inside one Organization only, so deduplication never crosses Organizations | Kept | [Pipeline execution: Images](../architecture/pipelines/execution.md#images) | Planned |
| A registry manifest records the Flight that pushed it, protecting that Flight from pruning, with artifact type, annotations and a subject for attachments | Kept | [Pipeline execution: Images](../architecture/pipelines/execution.md#images) | Planned |
| Registry garbage collection with a dry run listing blobs, bytes and strays, one server at a time, and the last report shown | Kept | [Pipeline execution: Images](../architecture/pipelines/execution.md#images) | Planned |
| Registry replication, outside-registry connections, copy by digest and pull-through | Kept | [Pipeline execution: Images](../architecture/pipelines/execution.md#images) | Planned |
| Named outside registries with credentials from a secret store, pull credentials for listed Projects, certificate authority file and per-registry push rules | Kept | [Pipeline execution: Images](../architecture/pipelines/execution.md#images) | Planned |
| Registry push rules and robot credentials per Project | Kept | [Pipeline execution: Images](../architecture/pipelines/execution.md#images) | Planned |

### Services

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Service containers run beside a step as sidecars with command, environment, CPU and memory, in the step pod or the container engine's pod | Kept | [Pipeline execution: Services](../architecture/pipelines/execution.md#services) | Planned |
| Service readiness by command, TCP or HTTP; the first step starts only when all its services are ready, with clear mistakes reported | Kept | [Pipeline execution: Services](../architecture/pipelines/execution.md#services) | Planned |
| A step lists the services it needs; only those start, fresh for each step | Kept | [Pipeline execution: Services](../architecture/pipelines/execution.md#services) | Planned |
| Service container logs streamed to the Flight | Kept | [Pipeline execution: Services](../architecture/pipelines/execution.md#services) | Planned |
| Warning when many steps use the same service | Kept | [Pipeline execution: Services](../architecture/pipelines/execution.md#services) | Planned |

### Logs

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Station batches log lines by time and buffer size and slows the sender when the server is behind | Kept | [Pipeline execution: Logs](../architecture/pipelines/execution.md#logs) | Planned |
| Logs stored as growing compressed objects in storage, with a manifest and live relay, on customer storage where chosen | Improved: no log rows in the database | [Pipeline execution: Logs](../architecture/pipelines/execution.md#logs) | Planned |
| Log append with an offset so repeated writes are skipped and gaps answered with what was received | Improved: growing objects in storage | [Pipeline execution: Logs](../architecture/pipelines/execution.md#logs) | Planned |
| Line batch and line size caps with a truncation marker; lines cut only on character boundaries | Improved: cuts respect characters | [Pipeline execution: Logs](../architecture/pipelines/execution.md#logs) | Planned |
| Per-step log size limit is a visible setting, and an over-limit Flight is still archived and pruned | Improved: logs bounded and always archived | [Pipeline execution: Logs](../architecture/pipelines/execution.md#logs) | Planned |
| Partial lines from progress output held until complete or idle, unless their tail could be a secret prefix | Improved: partial lines joined | [Pipeline execution: Logs](../architecture/pipelines/execution.md#logs) | Planned |
| Read a step's log with paging, a stream filter, tail, head or after a sequence number, never all at once | Improved: growing objects in storage | [Pipeline execution: Logs](../architecture/pipelines/execution.md#logs) | Planned |
| Live event stream of a Flight to the interface | Replaced by the job queue and a push channel from the cell | [Pipeline execution: Logs](../architecture/pipelines/execution.md#logs) | Planned |
| Live Flight and Launch updates carry the Organization and are filtered by it | Improved: walled per Organization | [Pipeline execution: Logs](../architecture/pipelines/execution.md#logs) | Planned |
| A failed log fetch shows an error, not an empty No output | Improved: error shown | [Pipeline execution: Logs](../architecture/pipelines/execution.md#logs) | Planned |
| Inspect bodies stored in object storage | Kept | [Pipeline execution: Logs](../architecture/pipelines/execution.md#logs) | Planned |
| A failed step keeps the last lines of its masked output as an excerpt, plus a sentence on why it failed or was skipped | Kept | [Pipeline execution: Logs](../architecture/pipelines/execution.md#logs) | Planned |
| Structured step cause: analysis, rollout or sync failed, timeout, script exit, refused, Station lost, no Station, command failed, could not run, other | Kept | [Pipeline execution: Logs](../architecture/pipelines/execution.md#logs) | Planned |
| Attempt failure cause (exit, timeout or infrastructure) derived from what the Station reports, with custom-step notes | Improved: structured cause from the Station | [Pipeline execution: Logs](../architecture/pipelines/execution.md#logs) | Planned |
| Flight page shows the running command, time since the last output line, CPU and memory | Kept | [Pipeline execution: Logs](../architecture/pipelines/execution.md#logs) | Planned |
| Warning when a step has printed nothing for five minutes | Improved: shows the reason it is quiet | [Pipeline execution: Logs](../architecture/pipelines/execution.md#logs) | Planned |
| Log viewer with colored terminal output and collapsible groups, folding by section, with the failed step open | Kept | [Pipeline execution: Logs](../architecture/pipelines/execution.md#logs) | Planned |
| Log viewer toolbar: find with previous and next, regex and case toggles, timestamps, wrap, follow with jump to live, raw view and raw download | Kept | [Pipeline execution: Logs](../architecture/pipelines/execution.md#logs) | Planned |
| Log viewer for very large logs: virtualized window, load older, jump to latest, screen-reader live announcement | Kept | [Pipeline execution: Logs](../architecture/pipelines/execution.md#logs) | Planned |
| Error-first view with error gutter markers | Kept | [Pipeline execution: Logs](../architecture/pipelines/execution.md#logs) | Planned |
| Highlight of lines absent from the last good Flight | Kept | [Pipeline execution: Logs](../architecture/pipelines/execution.md#logs) | Planned |
| Secrets shown as masked with a lock chip, and an explanation when a log has expired | Kept | [Pipeline execution: Logs](../architecture/pipelines/execution.md#logs) | Planned |
| Dropped-lines notice | Kept | [Pipeline execution: Logs](../architecture/pipelines/execution.md#logs) | Planned |
| Line permalinks and copy link to a line or line range | Kept | [Pipeline execution: Logs](../architecture/pipelines/execution.md#logs) | Planned |
| Search within one Flight's logs, case-insensitive, across every step's newest attempt, streamed so hits open the step at the line | Kept | [Pipeline execution: Logs](../architecture/pipelines/execution.md#logs) | Planned |
| Cross-Flight log search page with text, Project, branch and days back, streamed matches and stop | Kept | [Pipeline execution: Logs](../architecture/pipelines/execution.md#logs) | Planned |

### Artifacts

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| A step keeps artifacts by name, paths, retention and when to keep (success, failure or always) | Kept | [Pipeline execution: Artifacts](../architecture/pipelines/execution.md#artifacts) | Planned |
| Keeping an artifact never changes a step's outcome | Kept | [Pipeline execution: Artifacts](../architecture/pipelines/execution.md#artifacts) | Planned |
| Artifacts have a name, kind (ordinary, bill of materials, provenance, HTML report, test attachments), size, retention and a state of uploading, kept or ended | Kept | [Pipeline execution: Artifacts](../architecture/pipelines/execution.md#artifacts) | Planned |
| Artifact files keep path, size, checksum and mode; files kept twice are stored once by content within one Organization | Improved: deduplication stays inside one Organization | [Pipeline execution: Artifacts](../architecture/pipelines/execution.md#artifacts) | Planned |
| Artifact retention runs from upload completion; an artifact ends by expiry, deletion, Flight pruning or quota, with the reason recorded | Kept | [Pipeline execution: Artifacts](../architecture/pipelines/execution.md#artifacts) | Planned |
| Artifact retention and a per-Repository byte quota with usage shown | Improved: retention and quota are visible settings, with the reason a store is full | [Pipeline execution: Artifacts](../architecture/pipelines/execution.md#artifacts) | Planned |
| Artifact limits per file, per step and per Flight, with retention default and maximum, all visible settings | Improved: every limit visible | [Pipeline execution: Artifacts](../architecture/pipelines/execution.md#artifacts) | Planned |
| Resumable chunked upload with begin, chunk and commit, checksum verification, restart after mismatch and already-kept files skipped, continuing on any server | Improved: bytes go straight to storage with signed addresses | [Pipeline execution: Artifacts](../architecture/pipelines/execution.md#artifacts) | Planned |
| Artifact bytes stored in S3-compatible object storage | Improved: never in or through the database | [Pipeline execution: Artifacts](../architecture/pipelines/execution.md#artifacts) | Building |
| Move stored artifact bytes between stores, resumable | Kept | [Pipeline execution: Artifacts](../architecture/pipelines/execution.md#artifacts) | Planned |
| Typed and file outputs stored as blobs | Improved: stored in blob storage | [Pipeline execution: Artifacts](../architecture/pipelines/execution.md#artifacts) | Planned |
| Fetch artifacts of earlier steps, including transitive needs, by name, destination and loop member, checksum verified; a failed fetch fails the step | Kept | [Pipeline execution: Artifacts](../architecture/pipelines/execution.md#artifacts) | Planned |
| File or directory outputs replace fetch for hand-off between steps | Kept | [Pipeline execution: Artifacts](../architecture/pipelines/execution.md#artifacts) | Planned |
| Fetch a file of an earlier artifact for a step's fetch setting | Kept | [Pipeline execution: Artifacts](../architecture/pipelines/execution.md#artifacts) | Planned |
| Step-level test results and artifacts passed across stages | Kept | [Pipeline execution: Artifacts](../architecture/pipelines/execution.md#artifacts) | Planned |
| Artifacts tab per step with state chips, a file table with size and checksum, download of one file or all as an archive | Kept | [Pipeline execution: Artifacts](../architecture/pipelines/execution.md#artifacts) | Planned |
| Download as a zip archive or one file with range requests, ETag and checksum header | Kept | [Pipeline execution: Artifacts](../architecture/pipelines/execution.md#artifacts) | Planned |
| Delete a Flight's kept artifact with confirmation; list kept artifacts with their files | Kept | [Pipeline execution: Artifacts](../architecture/pipelines/execution.md#artifacts) | Planned |
| Read part of an artifact file as text by offset and byte limit | Kept | [Pipeline execution: Artifacts](../architecture/pipelines/execution.md#artifacts) | Planned |
| Artifacts tree with size, checksum, preview and retention; annotations as Markdown cards | Kept | [Pipeline execution: Artifacts](../architecture/pipelines/execution.md#artifacts) | Planned |
| Show where the artifact store keeps artifacts and how full it is, with a storage meter | Kept | [Pipeline execution: Artifacts](../architecture/pipelines/execution.md#artifacts) | Planned |
| Report collection of tests, findings, coverage and bill of materials after a step | Kept | [Pipeline execution: Artifacts](../architecture/pipelines/execution.md#artifacts) | Planned |
| Reports collected even when the step failed, timed out or was canceled, but not when the lease was lost | Kept | [Pipeline execution: Artifacts](../architecture/pipelines/execution.md#artifacts) | Planned |
| Hosted HTML reports behind freshly signed short-lived links scoped to one report, with an optional separate origin and a sandboxing content policy | Kept | [Pipeline execution: Artifacts](../architecture/pipelines/execution.md#artifacts) | Planned |
| Reports tab shows HTML reports in a sandboxed frame with signed addresses relinked on a timer | Kept | [Pipeline execution: Artifacts](../architecture/pipelines/execution.md#artifacts) | Planned |
| Hosted HTML reports served with size and concurrency limits | Improved: limits visible | [Pipeline execution: Artifacts](../architecture/pipelines/execution.md#artifacts) | Planned |
| Artifact catalog with search, formats, build info, download rights and promotion with a Clearance | Kept | [Pipeline execution: Artifacts](../architecture/pipelines/execution.md#artifacts) | Planned |
| Package stores for common language ecosystems and generic files, with proxy and group repositories | Kept | [Pipeline execution: Artifacts](../architecture/pipelines/execution.md#artifacts) | Planned |
| Placement of logs, artifacts, caches and images per customer, with visible retention and an undo window | Kept | [Pipeline execution: Artifacts](../architecture/pipelines/execution.md#artifacts) | Planned |
| Step output files and streams are streamed, never read whole into memory | Improved: streamed | [Pipeline execution: Artifacts](../architecture/pipelines/execution.md#artifacts) | Planned |
| Publishing is one step with a short-lived credential | Improved: short-lived credential | [Pipeline execution: Artifacts](../architecture/pipelines/execution.md#artifacts) | Planned |

### Caches

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Step cache entries with name, paths, key from files, text or tool versions, fallback, save mode, sensitive flag, share flag and maximum age | Kept | [Pipeline execution: Caches](../architecture/pipelines/execution.md#caches) | Planned |
| Cache key built from author inputs, image identity, tool versions, operating system, architecture and cache name | Improved: versions and image in the key | [Pipeline execution: Caches](../architecture/pipelines/execution.md#caches) | Planned |
| Cache key derived from declared inputs and checked again on save against the key used on restore | Improved: key from declared inputs, checked | [Pipeline execution: Caches](../architecture/pipelines/execution.md#caches) | Planned |
| Cache restore before the script and save after | Kept | [Pipeline execution: Caches](../architecture/pipelines/execution.md#caches) | Planned |
| Immutable cache entries stored as archives in blob storage with name, key, platform, size, content digest and hit count | Kept | [Pipeline execution: Caches](../architecture/pipelines/execution.md#caches) | Planned |
| Cache generations: a newer one is saved when cached paths changed, restore takes the newest, and a maximum age restarts the chain | Kept | [Pipeline execution: Caches](../architecture/pipelines/execution.md#caches) | Planned |
| Cache growth capped; eviction never deletes an entry in use | Improved: growth capped | [Pipeline execution: Caches](../architecture/pipelines/execution.md#caches) | Planned |
| Cache scope (default, branch, pull request) worked out by the server and never stated by a Station, with per-pipeline isolation | Kept | [Pipeline execution: Caches](../architecture/pipelines/execution.md#caches) | Planned |
| A Flight reads its own scope then the default and writes only its own; pull request and draft Flights never write default scopes | Kept | [Pipeline execution: Caches](../architecture/pipelines/execution.md#caches) | Planned |
| Trust scopes (protected, branch, pull request, fork, draft) that never write upward | Kept | [Pipeline execution: Caches](../architecture/pipelines/execution.md#caches) | Planned |
| Default-scope cache not readable by pull request code; credential-named files refused | Improved: trust scopes | [Pipeline execution: Caches](../architecture/pipelines/execution.md#caches) | Planned |
| Sensitive caches read only from the scope that wrote them | Kept | [Pipeline execution: Caches](../architecture/pipelines/execution.md#caches) | Planned |
| A cache is shared between pipelines or steps only when named shared, so a lint pipeline cannot seed a release pipeline | Improved: explicit sharing | [Pipeline execution: Caches](../architecture/pipelines/execution.md#caches) | Planned |
| Cache lookup: exact key in the Flight's scope then the default, or the newest entry of the name and platform; restore from an offset | Kept | [Pipeline execution: Caches](../architecture/pipelines/execution.md#caches) | Planned |
| Fallback keys are bounded and never grow forever; restore is a seed with the resolution recorded | Improved: bounded | [Pipeline execution: Caches](../architecture/pipelines/execution.md#caches) | Planned |
| Secrets in cached paths refused; cache commands never run with step secrets | Improved: cache commands never run with step secrets | [Pipeline execution: Caches](../architecture/pipelines/execution.md#caches) | Planned |
| Git directory refused as a cached path | Kept | [Pipeline execution: Caches](../architecture/pipelines/execution.md#caches) | Planned |
| Cache keys prefixed per Organization so caches never cross Organizations | Kept | [Pipeline execution: Caches](../architecture/pipelines/execution.md#caches) | Planned |
| Cache quota per Repository with least-recently-used eviction, pull request entries first, idle pruning and cleanup of stalled uploads | Kept | [Pipeline execution: Caches](../architecture/pipelines/execution.md#caches) | Planned |
| Cache policy for installation and per Repository: enabled flag, entry size, byte quota, idle days and maximum age, showing whether default or set | Improved: every limit a visible setting showing where its value comes from | [Pipeline execution: Caches](../architecture/pipelines/execution.md#caches) | Planned |
| Override or clear the cache policy for one Repository | Kept | [Pipeline execution: Caches](../architecture/pipelines/execution.md#caches) | Planned |
| Cache usage counts and hit counting with last-used time | Kept | [Pipeline execution: Caches](../architecture/pipelines/execution.md#caches) | Planned |
| What the Flight restored from cache: entry key, age and generation, shown on the Flight | Improved: shown on the Flight | [Pipeline execution: Caches](../architecture/pipelines/execution.md#caches) | Planned |
| Cache never changes a step's outcome; cache results are recorded | Kept | [Pipeline execution: Caches](../architecture/pipelines/execution.md#caches) | Planned |
| Cache rules: never silently older than asked, only speeds up and never changes a result, says where it is not guaranteed | Kept | [Pipeline execution: Caches](../architecture/pipelines/execution.md#caches) | Planned |
| Cache recipes per build tool, so keys come from the recipe, not the author | Kept | [Pipeline execution: Caches](../architecture/pipelines/execution.md#caches) | Planned |
| Immutable versus mutable-reference classification per tool recipe; mutable references re-resolved every build, and an exact hit never serves stale | Improved: freshness rule enforced | [Pipeline execution: Caches](../architecture/pipelines/execution.md#caches) | Planned |
| Signed and encrypted cache entries | Improved: entries encrypted at rest | [Pipeline execution: Caches](../architecture/pipelines/execution.md#caches) | Planned |
| Cache integrity: checksum per chunk and whole entry, regular files only, safe placement of hostile archives | Kept | [Pipeline execution: Caches](../architecture/pipelines/execution.md#caches) | Planned |
| Cache restores keep modification times, symlinks and permissions | Improved: preserved | [Pipeline execution: Caches](../architecture/pipelines/execution.md#caches) | Planned |
| Upload cache entries in chunks with begin, commit and download, declaring name, key, platform, size and checksum; entries never change | Improved: bytes go to object storage, not through the database | [Pipeline execution: Caches](../architecture/pipelines/execution.md#caches) | Planned |
| Discard a cache entry a Station proved damaged so the next Flight saves a good one | Kept | [Pipeline execution: Caches](../architecture/pipelines/execution.md#caches) | Planned |
| Build caches page with quota meter, entries table (scope, platform, size, last used, hits, writer) and per-entry or per-cache delete | Kept | [Pipeline execution: Caches](../architecture/pipelines/execution.md#caches) | Planned |
| Per-step cache results showing restored, expired and key composition | Kept | [Pipeline execution: Caches](../architecture/pipelines/execution.md#caches) | Planned |
| Cache section on the Flight page, cache warnings as findings, and cache settings with locks | Kept | [Pipeline execution: Caches](../architecture/pipelines/execution.md#caches) | Planned |
| End one cache entry, or every entry of a named cache in all scopes and keys | Kept | [Pipeline execution: Caches](../architecture/pipelines/execution.md#caches) | Planned |
| Cache list, delete and policy through command line, API and MCP | Kept | [Pipeline execution: Caches](../architecture/pipelines/execution.md#caches) | Planned |
| Cache lint warnings: build outputs, whole tool home, key without lock file, fallback without maximum age, credential path, save always, dependency folders | Kept | [Pipeline execution: Caches](../architecture/pipelines/execution.md#caches) | Planned |
| Cache bytes placed by the customer on the Station side; hosted side holds counters only; default retention counts from last use | Kept | [Pipeline execution: Caches](../architecture/pipelines/execution.md#caches) | Planned |
| Existing cache keys keep working through a migration | Kept | [Pipeline execution: Caches](../architecture/pipelines/execution.md#caches) | Planned |
| Hosted remote build caches speaking common build-tool protocols, including for monorepo build tools | Kept | [Pipeline execution: Caches](../architecture/pipelines/execution.md#caches) | Planned |
| Registry pull-through cache for images and packages that never serves a stale mutable version | Kept | [Pipeline execution: Caches](../architecture/pipelines/execution.md#caches) | Planned |
| Container layer caching and remote caches for build tools | Kept | [Pipeline execution: Caches](../architecture/pipelines/execution.md#caches) | Planned |
| Site cache next to Stations | Kept | [Pipeline execution: Caches](../architecture/pipelines/execution.md#caches) | Planned |
| Step-result reuse across Flights | Kept | [Pipeline execution: Caches](../architecture/pipelines/execution.md#caches) | Planned |
| Automatic inference of caching for common tools | Kept | [Pipeline execution: Caches](../architecture/pipelines/execution.md#caches) | Planned |
| Build intelligence that learns from past Flights, with a content-addressed operation cache | Kept | [Pipeline execution: Caches](../architecture/pipelines/execution.md#caches) | Planned |
| Cache self-test | Kept | [Pipeline execution: Caches](../architecture/pipelines/execution.md#caches) | Planned |

### Secrets

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Secret references name store, key and field and are resolved on the Station immediately before the step; the server holds references only | Improved: no value ever reaches the server | [Pipeline execution: Secrets](../architecture/pipelines/execution.md#secrets) | Planned |
| Secret references shown per step as store, key and field, never as values | Kept | [Pipeline execution: Secrets](../architecture/pipelines/execution.md#secrets) | Planned |
| Secret variable type whose values are never shown | Kept | [Pipeline execution: Secrets](../architecture/pipelines/execution.md#secrets) | Planned |
| Station secret stores: Kubernetes Secret in its namespace, environment, file directory and outside secret managers with several login methods | Improved: resolved on the Station from a reference | [Pipeline execution: Secrets](../architecture/pipelines/execution.md#secrets) | Planned |
| Built-in sealed store for user secrets | Kept | [Pipeline execution: Secrets](../architecture/pipelines/execution.md#secrets) | Planned |
| Stored secrets sealed in columns by a keyring | Kept | [Pipeline execution: Secrets](../architecture/pipelines/execution.md#secrets) | Built |
| Secret store outage retried with doubling pause, then outcome lost for re-run; missing or denied is a failure and not retried | Kept | [Pipeline execution: Secrets](../architecture/pipelines/execution.md#secrets) | Planned |
| Limited stores usable only on push events and named branches, with allow-lists by Project, key, branch and event | Kept | [Pipeline execution: Secrets](../architecture/pipelines/execution.md#secrets) | Planned |
| A limited store must list all three allow-lists or the Station refuses to start | Kept | [Pipeline execution: Secrets](../architecture/pipelines/execution.md#secrets) | Planned |
| Pull requests always refused by a limited store | Kept | [Pipeline execution: Secrets](../architecture/pipelines/execution.md#secrets) | Planned |
| Limited store used only by exactly one helper call with plain arguments | Kept | [Pipeline execution: Secrets](../architecture/pipelines/execution.md#secrets) | Planned |
| Secret release rules by branch and Flight kind; a project secret is not readable by any branch's build step | Improved: release rules enforced per branch and Flight kind | [Pipeline execution: Secrets](../architecture/pipelines/execution.md#secrets) | Planned |
| Which secrets a Project may read is decided by server-side records, not a Station file | Improved: server decides | [Pipeline execution: Secrets](../architecture/pipelines/execution.md#secrets) | Planned |
| Pull request and draft steps with secrets fail before reaching a Station unless the server allows | Kept | [Pipeline execution: Secrets](../architecture/pipelines/execution.md#secrets) | Planned |
| Secrets masked in logs and results: every resolved value and values added by custom steps, before line splitting, with partial secrets held back | Improved: masking also covers artifacts and build arguments | [Pipeline execution: Secrets](../architecture/pipelines/execution.md#secrets) | Planned |
| Short secret values are not masked and are flagged | Kept | [Pipeline execution: Secrets](../architecture/pipelines/execution.md#secrets) | Planned |
| Masking in outputs by key and value | Kept | [Pipeline execution: Secrets](../architecture/pipelines/execution.md#secrets) | Planned |
| Transformed and encoded forms of secrets masked in stored logs | Improved: encoded forms masked | [Pipeline execution: Secrets](../architecture/pipelines/execution.md#secrets) | Planned |
| One shared set of secret-masking patterns for logs, audit and events, applied on the server, on local runs and on the command line | Improved: same masking everywhere | [Pipeline execution: Secrets](../architecture/pipelines/execution.md#secrets) | Planned |
| A step's secret never appears in spans or metrics | Kept | [Pipeline execution: Secrets](../architecture/pipelines/execution.md#secrets) | Planned |
| Per-step cloud identity through short-lived workload tokens, with no stored keys | Improved: steps receive short-lived cloud identity tokens without stored keys | [Pipeline execution: Secrets](../architecture/pipelines/execution.md#secrets) | Planned |
| Per-step workload identity issuer with credential modes identity, ambient, secret and none | Improved: per-Organization issuer keys with a key set | [Pipeline execution: Secrets](../architecture/pipelines/execution.md#secrets) | Planned |
| Short-lived state credential for a step under a lease to use the built-in infrastructure state backend | Improved: resolved on the Station from a reference | [Pipeline execution: Secrets](../architecture/pipelines/execution.md#secrets) | Planned |
| Organization secrets and per-Organization token keys | Kept | [Pipeline execution: Secrets](../architecture/pipelines/execution.md#secrets) | Planned |
| Secret rotation as a gated plan | Kept | [Pipeline execution: Secrets](../architecture/pipelines/execution.md#secrets) | Planned |

### Isolation and egress

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Server-side egress guard for every fetch of a user-supplied address: blocks loopback, link-local, metadata and private ranges unless listed, at connect time | Kept | [Pipeline execution: Isolation and egress](../architecture/pipelines/execution.md#isolation-and-egress) | Planned |
| Egress allow-list scoped per Organization and per repository, not installation-wide | Improved: scoped allow-list | [Pipeline execution: Isolation and egress](../architecture/pipelines/execution.md#isolation-and-egress) | Planned |
| Every outbound call from a Station, including AI calls, passes egress control | Improved: no bypass | [Pipeline execution: Isolation and egress](../architecture/pipelines/execution.md#isolation-and-egress) | Planned |
| URL redaction removing credentials from text | Kept | [Pipeline execution: Isolation and egress](../architecture/pipelines/execution.md#isolation-and-egress) | Planned |
| Log forging guard that escapes control characters | Kept | [Pipeline execution: Isolation and egress](../architecture/pipelines/execution.md#isolation-and-egress) | Planned |
| Custom-step sandbox: network off unless hosts listed, read-only root, writable only on listed paths, dropped capabilities | Improved: host and path rules enforced by name on every executor | [Pipeline execution: Isolation and egress](../architecture/pipelines/execution.md#isolation-and-egress) | Planned |
| Container isolation: init process, read-only tools, read-only root and tmpfs for sandboxed custom steps, all capabilities dropped, no new privileges, process cap | Kept | [Pipeline execution: Isolation and egress](../architecture/pipelines/execution.md#isolation-and-egress) | Planned |
| Container isolation: network off unless hosts listed | Kept | [Pipeline execution: Isolation and egress](../architecture/pipelines/execution.md#isolation-and-egress) | Planned |
| Kubernetes isolation: per-step pod, service containers without the step's secrets volume or environment file, network-policy label, service account only when set | Improved: file protected from services | [Pipeline execution: Isolation and egress](../architecture/pipelines/execution.md#isolation-and-egress) | Planned |
| Step pods use a step-specific service account with no service links, no cross-project pull secrets, and an egress rule for the platform API | Improved: per-step identity and egress rules on every step pod | [Pipeline execution: Isolation and egress](../architecture/pipelines/execution.md#isolation-and-egress) | Planned |
| Station service unit sandbox: dedicated user, state directory, umask, graceful stop | Kept | [Pipeline execution: Isolation and egress](../architecture/pipelines/execution.md#isolation-and-egress) | Planned |
| Restricted Flight for fork and automation-account pull requests and drafts: no secrets, Launches, saved caches or registry pushes until a maintainer trusts it | Improved: restriction is the default for forks, with the reason shown on the Flight page | [Pipeline execution: Isolation and egress](../architecture/pipelines/execution.md#isolation-and-egress) | Planned |
| A first-time contributor's pull request waits for approval | Kept | [Pipeline execution: Isolation and egress](../architecture/pipelines/execution.md#isolation-and-egress) | Planned |
| A maintainer chooses Run with secrets on a restricted Flight, with a recorded comment, so steps not yet started may read secrets and launch | Improved: a person's decision that an agent cannot give | [Pipeline execution: Isolation and egress](../architecture/pipelines/execution.md#isolation-and-egress) | Planned |
| Sandboxed hosted Stations in a strong isolation tier, with own namespaces, default-deny network, quotas and abuse controls | Kept | [Pipeline execution: Isolation and egress](../architecture/pipelines/execution.md#isolation-and-egress) | Planned |
| Builds never take capacity from the platform: separate namespace and quotas | Kept | [Pipeline execution: Isolation and egress](../architecture/pipelines/execution.md#isolation-and-egress) | Planned |

### Capacity and autoscaling

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| CPU and memory requests and limits on step containers, merged with defaults, with explicit asks failing and defaults lowered when they do not fit | Kept | [Pipeline execution: Capacity and autoscaling](../architecture/pipelines/execution.md#capacity-and-autoscaling) | Planned |
| Tool parallelism taken from the memory granted | Kept | [Pipeline execution: Capacity and autoscaling](../architecture/pipelines/execution.md#capacity-and-autoscaling) | Planned |
| CPU request defaults as a fraction of the limit with a floor for small clusters | Kept | [Pipeline execution: Capacity and autoscaling](../architecture/pipelines/execution.md#capacity-and-autoscaling) | Planned |
| Defaults per step kind and installation maxima, including memory per thread, validated, with named sizes | Kept | [Pipeline execution: Capacity and autoscaling](../architecture/pipelines/execution.md#capacity-and-autoscaling) | Planned |
| Server works out CPU and memory per container from step, container and installation defaults, showing the sizing source: declared, learned, default or raised | Kept | [Pipeline execution: Capacity and autoscaling](../architecture/pipelines/execution.md#capacity-and-autoscaling) | Planned |
| Learned sizing from recent measured Flights with headroom, never overriding declared memory; a memory kill raises it once and says so | Kept | [Pipeline execution: Capacity and autoscaling](../architecture/pipelines/execution.md#capacity-and-autoscaling) | Planned |
| Automatic memory and CPU right-sizing from recorded peaks, with a per-Organization switch and advice | Improved: out-of-memory detected from the exit signal; estimates never shared between Organizations | [Pipeline execution: Capacity and autoscaling](../architecture/pipelines/execution.md#capacity-and-autoscaling) | Planned |
| Each attempt records CPU time, peak CPU and memory, and whether it was memory-killed, for sizing and shown in a log line | Kept | [Pipeline execution: Capacity and autoscaling](../architecture/pipelines/execution.md#capacity-and-autoscaling) | Planned |
| Station-reported real resource numbers and a time-and-capacity breakdown page | Kept | [Pipeline execution: Capacity and autoscaling](../architecture/pipelines/execution.md#capacity-and-autoscaling) | Planned |
| Customer cost and time insight per step | Kept | [Pipeline execution: Capacity and autoscaling](../architecture/pipelines/execution.md#capacity-and-autoscaling) | Planned |
| Disk limits for workspaces, with a per-step disk limit | Improved: per-step disk limit added | [Pipeline execution: Capacity and autoscaling](../architecture/pipelines/execution.md#capacity-and-autoscaling) | Planned |
| Waiting for room re-queues the step with back-off | Kept | [Pipeline execution: Capacity and autoscaling](../architecture/pipelines/execution.md#capacity-and-autoscaling) | Planned |
| Pool autoscaler sets Station counts from queued steps and busy Stations: up at once, down after a stable window, never below busy | Kept | [Pipeline execution: Capacity and autoscaling](../architecture/pipelines/execution.md#capacity-and-autoscaling) | Planned |
| Pod deletion cost protects busy Stations from scale-down | Kept | [Pipeline execution: Capacity and autoscaling](../architecture/pipelines/execution.md#capacity-and-autoscaling) | Planned |
| Station chart with horizontal and queue-driven scaling, network policy, priority classes and deploy Station templates | Kept | [Pipeline execution: Capacity and autoscaling](../architecture/pipelines/execution.md#capacity-and-autoscaling) | Planned |
| Warm images: the server lists images waiting steps need; Stations pre-pull them honoring accept rules, evicting least-recently-used within a byte cap | Kept | [Pipeline execution: Capacity and autoscaling](../architecture/pipelines/execution.md#capacity-and-autoscaling) | Planned |
| Warm pods: opt-in idle pods claimed by exact match, removed after one step, replaced in the background, never crossing Flights; leaked ones reaped | Kept | [Pipeline execution: Capacity and autoscaling](../architecture/pipelines/execution.md#capacity-and-autoscaling) | Planned |
| Warm pods carry the network-policy label from creation | Improved: label at creation | [Pipeline execution: Capacity and autoscaling](../architecture/pipelines/execution.md#capacity-and-autoscaling) | Planned |
| Pipelines start without waiting for a pod to connect back | Kept | [Pipeline execution: Capacity and autoscaling](../architecture/pipelines/execution.md#capacity-and-autoscaling) | Planned |
| Hundreds of pipelines start at once; a pipeline is parsed once per content digest; limits published | Improved: limits published and load-tested | [Pipeline execution: Capacity and autoscaling](../architecture/pipelines/execution.md#capacity-and-autoscaling) | Planned |

### Local runs and CLI

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Run a pipeline locally without a server from a file, with inputs, secrets, libraries and image settings; steps without a sandbox need a flag | Improved: PostgreSQL-free local engine | [Pipeline execution: Local runs and CLI](../architecture/pipelines/execution.md#local-runs-and-cli) | Planned |
| Local run answers approvals and inputs in the terminal; Ctrl-C cancels | Kept | [Pipeline execution: Local runs and CLI](../architecture/pipelines/execution.md#local-runs-and-cli) | Planned |
| Local run with parity: whole pipeline on a laptop, deploy steps dry, strict mode | Kept | [Pipeline execution: Local runs and CLI](../architecture/pipelines/execution.md#local-runs-and-cli) | Planned |
| Run one step alone with cached inputs, replay of a recorded event and a CI-like mode, locally or in a Flight | Kept | [Pipeline execution: Local runs and CLI](../architecture/pipelines/execution.md#local-runs-and-cli) | Planned |
| Following a started Flight from the command line, with a second Ctrl-C ending the local run | Kept | [Pipeline execution: Local runs and CLI](../architecture/pipelines/execution.md#local-runs-and-cli) | Planned |
| Every required pipeline check can be run locally with one command before pushing | Improved: local equivalent for every required check | [Pipeline execution: Local runs and CLI](../architecture/pipelines/execution.md#local-runs-and-cli) | Planned |
| Explain command that previews whether a push event will start each pipeline, with the reason | Kept | [Pipeline execution: Local runs and CLI](../architecture/pipelines/execution.md#local-runs-and-cli) | Planned |
| Doctor, self-check and graph commands | Kept | [Pipeline execution: Local runs and CLI](../architecture/pipelines/execution.md#local-runs-and-cli) | Planned |
| Draft Flight of unsaved pipeline text against a branch, with secrets by opt-in | Kept | [Pipeline execution: Local runs and CLI](../architecture/pipelines/execution.md#local-runs-and-cli) | Planned |
| Run a draft from the editor with per-Flight library version overrides | Kept | [Pipeline execution: Local runs and CLI](../architecture/pipelines/execution.md#local-runs-and-cli) | Planned |
| Start a draft through the API | Kept | [Pipeline execution: Local runs and CLI](../architecture/pipelines/execution.md#local-runs-and-cli) | Planned |
| A draft keeps the hash of its text, runs with secrets restricted, cannot deploy, never joins a lane and never satisfies a required check | Kept | [Pipeline execution: Local runs and CLI](../architecture/pipelines/execution.md#local-runs-and-cli) | Planned |
| Replay a Flight with edited pipeline text | Kept | [Pipeline execution: Local runs and CLI](../architecture/pipelines/execution.md#local-runs-and-cli) | Planned |
| Playground page to try a pipeline without saving | Kept | [Pipeline execution: Local runs and CLI](../architecture/pipelines/execution.md#local-runs-and-cli) | Planned |
| Pipeline debugger: shell into a failed step, held for debugging, time-boxed, audited, with no extra secrets and off for restricted Flights | Improved: a held failed step opens a shell | [Pipeline execution: Local runs and CLI](../architecture/pipelines/execution.md#local-runs-and-cli) | Planned |
| Debugger with breakpoints and step-through that never satisfies a required check | Kept | [Pipeline execution: Local runs and CLI](../architecture/pipelines/execution.md#local-runs-and-cli) | Planned |
| Shell, debug and port-forward sessions fail closed when their sign-in record cannot be read | Improved: fails closed | [Pipeline execution: Local runs and CLI](../architecture/pipelines/execution.md#local-runs-and-cli) | Planned |
| Developer access to running workloads: shell, debug and port forward for Kubernetes | Kept | [Pipeline execution: Local runs and CLI](../architecture/pipelines/execution.md#local-runs-and-cli) | Planned |
| Pipeline editor with problem markers, highlighting, completion and a format command; graph preview includes loops, lanes and caches | Improved: highlighting, completion and format | [Pipeline execution: Local runs and CLI](../architecture/pipelines/execution.md#local-runs-and-cli) | Planned |

## Shared library

### Library repository

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Libraries are ordinary Git repositories; one tag versions templates and scripts together | Kept | [Shared library: Library repository](../architecture/library/index.md#library-repository) | Planned |
| Libraries fetched from the built-in Git host and from outside hosts | Kept | [Shared library: Library repository](../architecture/library/index.md#library-repository) | Planned |
| Three shelves, reviewed publishing and rules across Organizations | Kept | [Shared library: Library repository](../architecture/library/index.md#library-repository) | Planned |
| Sharing: anyone offers a library, pulled in through intake that scans, approves and stores an immutable copy | Kept | [Shared library: Library repository](../architecture/library/index.md#library-repository) | Planned |
| List the shared libraries pipelines may use with the time of the last fetch, the platform's own library always first | Kept | [Shared library: Library repository](../architecture/library/index.md#library-repository) | Planned |

### Publishing by tag

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Library release, validate and announce with version rules and update notices | Kept | [Shared library: Publishing by tag](../architecture/library/index.md#publishing-by-tag) | Planned |
| Support level states who maintains a library, never who may use it | Kept | [Shared library: Publishing by tag](../architecture/library/index.md#publishing-by-tag) | Planned |
| Intake scans pulled-in code for vulnerabilities, secrets, license, malware and conformance, then approves and stores it immutable | Kept | [Shared library: Publishing by tag](../architecture/library/index.md#publishing-by-tag) | Planned |
| Community step-template catalog admitted through intake | Kept | [Shared library: Publishing by tag](../architecture/library/index.md#publishing-by-tag) | Planned |
| In-product catalog of shared templates and steps with usage counts, and a catalog page | Kept | [Shared library: Publishing by tag](../architecture/library/index.md#publishing-by-tag) | Planned |
| Federated public index of templates and custom steps | Kept | [Shared library: Publishing by tag](../architecture/library/index.md#publishing-by-tag) | Planned |

### Pinning

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Library version is an exact Git tag or full commit, stored immutable, fingerprint recorded on every Flight, mismatch refused; no lock file | Improved: tags cannot move; exact pin only | [Shared library: Pinning](../architecture/library/index.md#pinning) | Planned |
| Libraries are Git repositories on a server-allowed list named in a libraries block, never by URL; the platform library is implicit | Improved: allowed names only, no URLs | [Shared library: Pinning](../architecture/library/index.md#pinning) | Planned |
| Library versions never re-resolved on resume | Kept | [Shared library: Pinning](../architecture/library/index.md#pinning) | Planned |
| Signed-tag verification and version lines | Improved: pin exact tag or commit; tags cannot move | [Shared library: Pinning](../architecture/library/index.md#pinning) | Planned |
| Signed and verified steps and pipelines checked against a policy, with a signing identity per Organization | Kept | [Shared library: Pinning](../architecture/library/index.md#pinning) | Planned |
| Supply-chain trust for borrowed steps: signed-tag check and pin by digest | Kept | [Shared library: Pinning](../architecture/library/index.md#pinning) | Planned |
| Everything external pinned by digest | Improved: exact tag or commit, no lock file | [Shared library: Pinning](../architecture/library/index.md#pinning) | Planned |
| Libraries require libraries by tag or full commit, never a branch; a library cannot use a library it does not require or require in a circle | Kept | [Shared library: Pinning](../architecture/library/index.md#pinning) | Planned |

### Upgrades

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Try a library change on real consumers in waves with a halt, with upgrade proposals and an Updates page | Improved: upgrade is a one-line pull request with preview | [Shared library: Upgrades](../architecture/library/index.md#upgrades) | Planned |
| Run a pipeline with a library at another branch or commit to test before release | Improved: tried on real consumers; override no one reviewed refused for protected refs | [Shared library: Upgrades](../architecture/library/index.md#upgrades) | Planned |
| List steps and templates with versions, what changed, who uses them and an update on offer | Improved: update notices for templates too | [Shared library: Upgrades](../architecture/library/index.md#upgrades) | Planned |
| Template catalog and deprecation notices | Kept | [Shared library: Upgrades](../architecture/library/index.md#upgrades) | Planned |

### Templates as contracts

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Templates list and template page with tabs Overview, Interface with inputs and outputs, Versions and Used by | Kept | [Shared library: Templates as contracts](../architecture/library/index.md#templates-as-contracts) | Planned |
| List a library's templates at a version with their parameters and outputs | Kept | [Shared library: Templates as contracts](../architecture/library/index.md#templates-as-contracts) | Planned |
| Template file with a name matching the file, description, parameters, containers, steps and outputs | Kept | [Shared library: Templates as contracts](../architecture/library/index.md#templates-as-contracts) | Planned |
| Template parameter types: string, number, boolean, list, objects, environment, service, secret reference and step output, with options | Kept | [Shared library: Templates as contracts](../architecture/library/index.md#templates-as-contracts) | Planned |
| Derived parameter defaults with format, non-empty and override | Kept | [Shared library: Templates as contracts](../architecture/library/index.md#templates-as-contracts) | Planned |
| Parameter taken from a variable; objects parameter with allowed fields; a file whose parameter is a locked variable is refused | Kept | [Shared library: Templates as contracts](../architecture/library/index.md#templates-as-contracts) | Planned |
| Object parameters as lists of records feeding loops and entries | Kept | [Shared library: Templates as contracts](../architecture/library/index.md#templates-as-contracts) | Planned |
| Parameter value formats, conditional list entries, per-entry fan-out and list parameters spliced into pattern lists | Kept | [Shared library: Templates as contracts](../architecture/library/index.md#templates-as-contracts) | Planned |
| Template step switch on a parameter being equal, in a set, empty or all | Kept | [Shared library: Templates as contracts](../architecture/library/index.md#templates-as-contracts) | Planned |
| Use step with parameter values (scalars, input references, loop values, output references), capped; keys outside a closed set are refused | Kept | [Shared library: Templates as contracts](../architecture/library/index.md#templates-as-contracts) | Planned |
| Template outputs exposed to steps that need the using step | Improved: typed outputs | [Shared library: Templates as contracts](../architecture/library/index.md#templates-as-contracts) | Planned |
| Template as a contract with typed outputs, fixed steps, examples, tests and a contract-diff check | Improved: typed inputs and outputs; nesting and size caps checked first | [Shared library: Templates as contracts](../architecture/library/index.md#templates-as-contracts) | Planned |
| Adapt a template use by skip, extend before or after, replace a stage and per-stage resource and service overrides | Improved: change and add keys replace them | [Shared library: Templates as contracts](../architecture/library/index.md#templates-as-contracts) | Planned |
| Change and add keys and fixed steps modify a template in set ways, replacing a template's steps as a set | Kept | [Shared library: Templates as contracts](../architecture/library/index.md#templates-as-contracts) | Planned |
| Eject a template; explain with per-line origin and a resolved view | Kept | [Shared library: Templates as contracts](../architecture/library/index.md#templates-as-contracts) | Planned |
| Required templates and fixed steps, with a page showing what comes from above | Kept | [Shared library: Templates as contracts](../architecture/library/index.md#templates-as-contracts) | Planned |
| Templates nest to a visible cap and expand to a capped step count, with library count and step id limits; a template authorizes nothing | Improved: every limit a visible setting; size counted before expansion | [Shared library: Templates as contracts](../architecture/library/index.md#templates-as-contracts) | Planned |
| Local templates referenced by relative path | Kept | [Shared library: Templates as contracts](../architecture/library/index.md#templates-as-contracts) | Planned |
| Deploy, verify, rollback and rollout steps allowed inside library templates | Kept | [Shared library: Templates as contracts](../architecture/library/index.md#templates-as-contracts) | Planned |
| Templates take secret references, marked as such | Kept | [Shared library: Templates as contracts](../architecture/library/index.md#templates-as-contracts) | Planned |
| Whole-library pipeline applied to many repositories | Kept | [Shared library: Templates as contracts](../architecture/library/index.md#templates-as-contracts) | Planned |

### Custom steps

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Custom steps in any language: a directory in Git with a manifest, typed contract and test kit | Kept | [Shared library: Custom steps](../architecture/library/index.md#custom-steps) | Planned |
| Custom step manifest: name, contract version, description, image or toolchain, command, resources and timeout | Kept | [Shared library: Custom steps](../architecture/library/index.md#custom-steps) | Planned |
| Custom step typed inputs including secret references and records, with defaults, options and bounds | Kept | [Shared library: Custom steps](../architecture/library/index.md#custom-steps) | Planned |
| Custom step declared outputs enforced after the step | Kept | [Shared library: Custom steps](../architecture/library/index.md#custom-steps) | Planned |
| Custom step declares permissions for network hosts, writable workspace paths and secrets, read-only otherwise | Improved: enforced by name on every executor | [Shared library: Custom steps](../architecture/library/index.md#custom-steps) | Planned |
| Custom step runtime contract: inputs and outputs files, results lines for summary, annotation, finding, test, mask and needs-a-person, artifacts, reports and workspace facts | Kept | [Shared library: Custom steps](../architecture/library/index.md#custom-steps) | Planned |
| Custom step exit codes: pass, fail, failed-but-allowed as pass with warning, needs a person with a question, crash | Improved: needs a person is a waiting state that pauses the Flight and shows who must act | [Shared library: Custom steps](../architecture/library/index.md#custom-steps) | Planned |
| Step kits in common languages, including TypeScript, with matching test vectors | Improved: TypeScript kit added | [Shared library: Custom steps](../architecture/library/index.md#custom-steps) | Planned |
| Step SDKs in common languages with a protocol spec | Kept | [Shared library: Custom steps](../architecture/library/index.md#custom-steps) | Planned |
| Step manifest synthesized into a template for custom steps | Kept | [Shared library: Custom steps](../architecture/library/index.md#custom-steps) | Planned |
| Custom steps of the same repository referenced by relative path | Kept | [Shared library: Custom steps](../architecture/library/index.md#custom-steps) | Planned |
| Custom steps can repeat over records, declare resources, carry permissions and be required from libraries, but cannot take services | Kept | [Shared library: Custom steps](../architecture/library/index.md#custom-steps) | Planned |
| Create a new step, test and validate it from the command line, running like a Station | Kept | [Shared library: Custom steps](../architecture/library/index.md#custom-steps) | Planned |
| Step test runs a step in its image with no network and a read-only workspace and checks output types | Kept | [Shared library: Custom steps](../architecture/library/index.md#custom-steps) | Planned |
| Step validate compares a contract against a Git ref, including permission widening | Kept | [Shared library: Custom steps](../architecture/library/index.md#custom-steps) | Planned |
| Test commands for templates, libraries and any step, with snapshot tests of template output | Kept | [Shared library: Custom steps](../architecture/library/index.md#custom-steps) | Planned |
| Custom steps list: each custom step of a library at a version with typed inputs, outputs and what it may do | Kept | [Shared library: Custom steps](../architecture/library/index.md#custom-steps) | Planned |
| Custom step page: manifest, tagged versions, what each version changed in inputs, outputs and permissions, and which Repositories use it | Kept | [Shared library: Custom steps](../architecture/library/index.md#custom-steps) | Planned |
| Warning when the newest step version widens permissions | Kept | [Shared library: Custom steps](../architecture/library/index.md#custom-steps) | Planned |
| Each Flight records the library, commit, manifest digest and requested permissions of every custom step it used | Kept | [Shared library: Custom steps](../architecture/library/index.md#custom-steps) | Planned |
| Share a custom step; write-your-own-step wizard | Kept | [Shared library: Custom steps](../architecture/library/index.md#custom-steps) | Planned |

### Native library

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Platform library in the same format as user libraries, released on its own track separate from the server and Stations, with release notes | Kept | [Shared library: Native library](../architecture/library/index.md#native-library) | Planned |
| Built-in library implicit with no declaration | Kept | [Shared library: Native library](../architecture/library/index.md#native-library) | Planned |
| Delivery features are steps in the platform library | Kept | [Shared library: Native library](../architecture/library/index.md#native-library) | Planned |
| Built-in starters for common languages and delivery shapes, recipes, flight plans and best-practice repository files, versioned with the release | Improved: own release track | [Shared library: Native library](../architecture/library/index.md#native-library) | Planned |
| Ready flight-plan templates for common languages, containers, charts, infrastructure and static sites | Kept | [Shared library: Native library](../architecture/library/index.md#native-library) | Planned |
| Step templates for build, check, test, scan, deliver and infrastructure | Kept | [Shared library: Native library](../architecture/library/index.md#native-library) | Planned |
| Shipped custom steps for license collection and secret scanning | Kept | [Shared library: Native library](../architecture/library/index.md#native-library) | Planned |
| Starters page with search and kind filter, inputs, example file and a what-it-runs graph | Kept | [Shared library: Native library](../architecture/library/index.md#native-library) | Planned |
| Use-this saves a starter on a branch with a pull request link | Kept | [Shared library: Native library](../architecture/library/index.md#native-library) | Planned |
| Starter detection proposing a pipeline for a repository without one | Kept | [Shared library: Native library](../architecture/library/index.md#native-library) | Planned |
| Starters used only when they match the server's plan release | Kept | [Shared library: Native library](../architecture/library/index.md#native-library) | Planned |
| Two-step beginner pipeline text | Kept | [Shared library: Native library](../architecture/library/index.md#native-library) | Planned |
| First green Flight with no setup | Improved: starters give a first green Flight with no setup | [Shared library: Native library](../architecture/library/index.md#native-library) | Planned |
| Hardened default pipelines per language from an init command | Kept | [Shared library: Native library](../architecture/library/index.md#native-library) | Planned |
| Built-in starter library whose own files produce no findings | Kept | [Shared library: Native library](../architecture/library/index.md#native-library) | Planned |
| Worked examples for local runs, caches, release flows, service templates, rollout and monorepo pipelines, signed image build, deploy tutorial and agent steps | Kept | [Shared library: Native library](../architecture/library/index.md#native-library) | Planned |
| Branch-strategy templates and a branching-pattern recommender when a repository is created | Kept | [Shared library: Native library](../architecture/library/index.md#native-library) | Planned |

### Fetching

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Library fetched once per Station and once per Flight, never once per step, and mounted read-only | Kept | [Shared library: Fetching](../architecture/library/index.md#fetching) | Planned |
| Library mirror cache on the Station keyed per Organization | Improved: never shared across Organizations | [Shared library: Fetching](../architecture/library/index.md#fetching) | Planned |
| Platform library files mounted read-only in the step with a hash that must match or the Station refuses | Kept | [Shared library: Fetching](../architecture/library/index.md#fetching) | Planned |

## Extensions

### Compiled modules

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Extension contract with manifest, declared and enforced permissions, negotiation, kill switch, contribution points and a conformance kit | Replaced by compiled modules and out-of-process extensions; no third-party code in the server process | [Extensions: Compiled modules](../architecture/library/extensions.md#compiled-modules) | Planned |
| Built-in step kinds registered through the module interface rather than hard-coded | Replaced by the module interface | [Extensions: Compiled modules](../architecture/library/extensions.md#compiled-modules) | Planned |
| Extension user interface that feels native, built from forms and cards in manifests | Improved: drawn only by the platform's own components; no embedded frames | [Extensions: Compiled modules](../architecture/library/extensions.md#compiled-modules) | Planned |
| Installed page listing modules, extensions, Stations and providers with version, support level, advisory and expiry | Kept | [Extensions: Compiled modules](../architecture/library/extensions.md#compiled-modules) | Planned |
| Advisories matched by digest; a critical update refused with no grace; compatibility report before an upgrade | Kept | [Extensions: Compiled modules](../architecture/library/extensions.md#compiled-modules) | Planned |

### Out-of-process extensions

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Out-of-process providers behind the extension host; provider kinds always run out of process with a conformance kit | Kept | [Extensions: Out-of-process extensions](../architecture/library/extensions.md#out-of-process-extensions) | Planned |
| Extension development loop, private publish, safe uninstall and a shadow trial of providers | Kept | [Extensions: Out-of-process extensions](../architecture/library/extensions.md#out-of-process-extensions) | Planned |
| Allow and deny reusable units by name or namespace with a server-allowed list and per-extension permissions | Improved: allowed names only, no URLs | [Extensions: Out-of-process extensions](../architecture/library/extensions.md#out-of-process-extensions) | Planned |

### Extension points

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Widgets defined as data are an extension point with a view, sizes, audience and data source | Kept | [Extensions: Extension points](../architecture/library/extensions.md#extension-points) | Planned |
| MCP endpoint with stateless HTTP, token or sign-in access, origin check and protected-resource metadata when sign-in is configured | Kept | [Extensions: Extension points](../architecture/library/extensions.md#extension-points) | Planned |
| Every pipeline operation is also an MCP tool with read-only, destructive and idempotent hints; operator-only tools stay hidden from other tokens; changes audited | Kept | [Extensions: Extension points](../architecture/library/extensions.md#extension-points) | Planned |
| An agent runs as a pipeline step through the ordinary step contract | Kept | [Extensions: Extension points](../architecture/library/extensions.md#extension-points) | Planned |
| Signed outgoing webhooks and a cursor stream | Kept | [Extensions: Extension points](../architecture/library/extensions.md#extension-points) | Planned |
| Feature-flag providers | Kept | [Extensions: Extension points](../architecture/library/extensions.md#extension-points) | Planned |
| An infrastructure-as-code provider for every object | Kept | [Extensions: Extension points](../architecture/library/extensions.md#extension-points) | Planned |
| One provider in charge per capability; pipelines name the capability, never the product | Kept | [Extensions: Extension points](../architecture/library/extensions.md#extension-points) | Planned |
| Public index of the extension catalog as a static signed file anyone can mirror | Kept | [Extensions: Extension points](../architecture/library/extensions.md#extension-points) | Planned |

### What is not offered

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Never run another product's plugins unchanged; importers report what was translated | Kept | [Extensions: What is not offered](../architecture/library/extensions.md#what-is-not-offered) | Planned |
| Moving stable label for templates | Replaced by exact versions with trial and update waves | [Extensions: What is not offered](../architecture/library/extensions.md#what-is-not-offered) | Planned |
| YAML anchors, includes and merge keys | Replaced by templates with change and add keys; one reuse mechanism | [Extensions: What is not offered](../architecture/library/extensions.md#what-is-not-offered) | Planned |
| Pipelines written in a general programming language that emit the same graph | Replaced by generated steps and real programs for steps | [Extensions: What is not offered](../architecture/library/extensions.md#what-is-not-offered) | Planned |
| Policy language from the retired design | Replaced by CEL | [Extensions: What is not offered](../architecture/library/extensions.md#what-is-not-offered) | Planned |

## Kernel parts

### Encryption at rest

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Encryption keyring: a root key outside the database wraps installation keys, which wrap data keys per Organization and purpose | Kept | [Encryption at rest](../concepts/encryption-at-rest.md) | Built |
| Customer key custody with a per-Organization key-encryption key held by the customer, retired key versions kept | Kept | [Encryption at rest](../concepts/encryption-at-rest.md) | Built |
| Sealed columns for event source secrets, infrastructure state, outside host secrets and inventory connection settings | Improved: event-source credentials sealed under the Organization's own key | [Encryption at rest](../concepts/encryption-at-rest.md) | Built |
| Sealing of data stored in the clear proceeds with progress shown during key rotation | Kept | [Encryption at rest](../concepts/encryption-at-rest.md) | Built |
| Show encryption at rest: whether encrypted, who holds the root key and its strength, keys, columns, and how many secrets are sealed or remain | Kept | [Encryption at rest](../concepts/encryption-at-rest.md) | Built |
| Take a recovery copy of the root key after re-checking password and second factor, wrapped with a passphrase, and show when one was taken | Kept | [Encryption at rest](../concepts/encryption-at-rest.md) | Built |
| Encryption operations from the command line: initialize, status, rotate, rewrap and recover | Kept | [Encryption at rest](../concepts/encryption-at-rest.md) | Built |
| A person's second-factor secret is stored sealed and needs a root key; a key can rotate or be revoked mid-step | Kept | [Encryption at rest](../concepts/encryption-at-rest.md) | Built |
| Server refuses to start without a key holder rather than running unencrypted | Improved: refuses to start | [Encryption at rest](../concepts/encryption-at-rest.md) | Built |

### Audit trail

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Audit entry records action, outcome, source (web, API, command line, MCP), target, user, token used and a hash chained to the previous entry | Improved: chained per Organization in the entry ledger and verified on read | [Audit trail](../concepts/audit-trail.md) | Building |
| Audit entries for pipeline actions: start, draft, save, cancel, resume, re-run, keep, queue, trust, approve, reject, answer, explain, verification override | Kept | [Audit trail](../concepts/audit-trail.md) | Building |
| Audit entries for Launch commands, access sessions, artifact and cache deletes, variable changes, triggers, event sources and replays | Kept | [Audit trail](../concepts/audit-trail.md) | Building |
| Audit entries for change records, incidents, releases, Station joins and revokes, state backend actions, policy waivers, accepted findings, webhooks, toggles and configuration | Kept | [Audit trail](../concepts/audit-trail.md) | Building |
| Station actions audited under the Station's own identity | Kept | [Audit trail](../concepts/audit-trail.md) | Building |
| Audit entries streamed as structured lines with request id, verifiable and exportable | Kept | [Audit trail](../concepts/audit-trail.md) | Building |
| Logbook page showing the audit log with filters for administrators | Kept | [Audit trail](../concepts/audit-trail.md) | Building |
| Verify the audit log's hash chain and name the first entry that breaks it | Kept | [Audit trail](../concepts/audit-trail.md) | Building |
| Read the audit log newest first with paging, and export it oldest first as line-delimited JSON with each entry's hash, bounded by date | Kept | [Audit trail](../concepts/audit-trail.md) | Building |
| Audit entries protect the Flights they mention from pruning | Kept | [Audit trail](../concepts/audit-trail.md) | Building |
| Archived audit entries hidden from viewers, retention keeps the chain whole, and the audit stream redacts and never breaks the action it records | Kept | [Audit trail](../concepts/audit-trail.md) | Building |
| Audit ledger append-only, sealed within minutes and anchored outside the cell, with long searchable and archived retention | Kept | [Audit trail](../concepts/audit-trail.md) | Building |

### Records

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Software graph items cover repositories, packages, components, pipelines, environments, deployments, machines and owners, with origin, confidence, first and last seen and a removed mark | Kept | [Records](../concepts/next/records.md) | Planned |
| Software graph edges record source, the commit read at, confidence and a validity span that is closed rather than deleted so as-of questions work | Kept | [Records](../concepts/next/records.md) | Planned |
| People can override graph edges and order, with a reason | Kept | [Records](../concepts/next/records.md) | Planned |
| Each graph refresh records the items and edges it saw and closed per source and scope | Kept | [Records](../concepts/next/records.md) | Planned |
| Software graph page with Explore, What it affects, Build order, What it needs and Where it runs views, focus, expand and path | Kept | [Records](../concepts/next/records.md) | Planned |
| Software graph page with requirements-file editing by pull request, and corrections | Kept | [Records](../concepts/next/records.md) | Planned |
| Software graph commands: list, search, item, neighbors, path, impact, where, contents, order, rebuild set, overrides, needs, placement, reach, rescan and rebuild | Kept | [Records](../concepts/next/records.md) | Planned |
| Software graph kept per Organization | Improved: one graph per Organization, not per installation | [Records](../concepts/next/records.md) | Planned |
| Software graph with observed workloads, rescans of stored bills of materials and a patch queue | Kept | [Records](../concepts/next/records.md) | Planned |
| Projects, components, business applications and sync with an outside configuration database for applications, services and dependencies | Kept | [Records](../concepts/next/records.md) | Planned |
| Inventory keeps business applications above Projects with an owner, configuration-database id and source | Kept | [Records](../concepts/next/records.md) | Planned |
| A Project records its service facts: owner, support group, business application, configuration-database id and regulated-scope flag | Kept | [Records](../concepts/next/records.md) | Planned |
| Components (repositories, pipelines, images) have a home Project, source and last-seen time, and belong to Projects manually or by rule | Kept | [Records](../concepts/next/records.md) | Planned |
| Assignment rules place a component under a Project by configuration-database id, topic or name pattern | Kept | [Records](../concepts/next/records.md) | Planned |
| List inventory components with their Projects, home, configuration-database id and allowed environments, filtered by unassigned or pending links | Kept | [Records](../concepts/next/records.md) | Planned |
| Assign a component to a Project, confirm a proposed link, unassign it so rules cannot put it back, and see ranked suggestions with reasons | Kept | [Records](../concepts/next/records.md) | Planned |
| Allowed-to-deploy rules limit a component to named environments, with none meaning no limit; a Launch to another environment is refused | Kept | [Records](../concepts/next/records.md) | Planned |
| Tie a change record to a Project and optionally file it in the configuration database in charge | Kept | [Records](../concepts/next/records.md) | Planned |
| Close an incident kept in the inventory, tie it to a Project, component and causal change, and optionally file it in the configuration database | Kept | [Records](../concepts/next/records.md) | Planned |
| A connection to an outside configuration database keeps sealed settings and last sync status, counts and error | Kept | [Records](../concepts/next/records.md) | Planned |
| Field conflicts between this platform and the outside configuration database are recorded with each side's value and marked resolved, never removed | Kept | [Records](../concepts/next/records.md) | Planned |
| Every state change writes graph, inventory and change records in the same transaction | Kept | [Records](../concepts/next/records.md) | Planned |

### Scale model

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Cells as the unit of scale with an operator and control plane | Kept | [Scale model](../concepts/scale-model.md) | Planned |
| Operator and custom resources for cells, Station pools and releases; the database stays the source of truth | Kept | [Scale model](../concepts/scale-model.md) | Planned |
| High availability of the control plane with no single controller | Kept | [Scale model](../concepts/scale-model.md) | Planned |
| Per-Organization limits cap running Flights and repositories and set a fair-share weight | Kept | [Scale model](../concepts/scale-model.md) | Planned |
| Migration safety with compatibility classes, online migrations and schema repair | Improved: online migrations per cell with a ledger | [Scale model](../concepts/scale-model.md) | Planned |
| Schema version, minimum compatible code version and catalog fingerprint recorded, with each migration recording when it ran, build, compatibility class, duration and checksum | Kept | [Scale model](../concepts/scale-model.md) | Planned |
| Online migrations run as leased, cursor-driven steps with fences, retries and heartbeats; operator repair and accept decisions recorded with a reason and audited | Kept | [Scale model](../concepts/scale-model.md) | Planned |
| Database upgrades run online with checks per step and a contract check for every migration | Kept | [Scale model](../concepts/scale-model.md) | Planned |
| Optimistic append guard so two servers cannot append the same position | Replaced by state in rows with version checks | [Scale model](../concepts/scale-model.md) | Planned |
| Install chart for high availability, bundled or external PostgreSQL, ingress, Station chart, network policy and security contexts | Improved: chart refuses unsafe values and is tested for probes, limits and disruption budgets | [Scale model](../concepts/scale-model.md) | Planned |
| Observability: structured logs with trace IDs, metrics, traces, alert rules and dashboards | Kept | [Scale model](../concepts/scale-model.md) | Planned |
| Published availability targets and published limits by measurement | Kept | [Scale model](../concepts/scale-model.md) | Planned |
| Database connection pool size and connection lifetime are settings | Improved: every limit a visible setting | [Scale model](../concepts/scale-model.md) | Planned |
| Forwarded-address headers trusted only from configured proxies | Improved: trust list explicit | [Scale model](../concepts/scale-model.md) | Planned |
| Server in-flight limit answering with a retry-after | Kept | [Scale model](../concepts/scale-model.md) | Planned |
| Profiling hooks on server and Station on a token-protected loopback listener; metrics listener never open without a token | Kept | [Scale model](../concepts/scale-model.md) | Planned |

### Organizations and isolation

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Organization as a tenant with a wall covering Stations, tokens and repositories, Organization first in every key and row-level separation | Kept | [Organizations and isolation](../concepts/tenancy.md) | Built |
| Repository and Project names, Flight numbers, releases and event sources are unique per Organization, so two Organizations may use the same name | Improved: every table is walled per Organization and keys include the Organization | [Organizations and isolation](../concepts/tenancy.md) | Built |
| Stored bytes and registry blobs deduplicated only inside one Organization, never across Organizations | Improved: content hashes are scoped by Organization | [Organizations and isolation](../concepts/tenancy.md) | Built |
| Organization lifecycle: create, suspend, export, delete with real shredding, move between cells | Kept | [Organizations and isolation](../concepts/tenancy.md) | Built |
| Only the installation operator creates, suspends or deletes an Organization | Kept | [Organizations and isolation](../concepts/tenancy.md) | Built |

### Identity and access

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| First-run setup guide: sign-in, encryption and recovery copy, Station, Git hosting, import, first pipeline and security checklist, with done, skipped and todo states | Kept | [Identity and access](../concepts/next/identity-and-access.md) | Planned |
| Passkeys and step-up sign-in | Kept | [Identity and access](../concepts/next/identity-and-access.md) | Planned |
| Platform as a single sign-on and identity provider for people with its own directory | Kept | [Identity and access](../concepts/next/identity-and-access.md) | Planned |
| Check single sign-in answers against the identity provider and return the settings block | Kept | [Identity and access](../concepts/next/identity-and-access.md) | Planned |
| Role-based access for who runs a pipeline, sees logs and approves | Kept | [Identity and access](../concepts/next/identity-and-access.md) | Planned |
| Projects as folders holding repositories, with labels and a pipeline shown in more than one Project | Kept | [Identity and access](../concepts/next/identity-and-access.md) | Planned |
| Plans, metering, billing, spend caps and a free tier with every feature on every plan | Kept | [Identity and access](../concepts/next/identity-and-access.md) | Planned |
| Sign-up and a vendor console | Kept | [Identity and access](../concepts/next/identity-and-access.md) | Planned |
| Device management | Kept | [Identity and access](../concepts/next/identity-and-access.md) | Planned |
| Every administrator setting, from Repositories and Station pools to role bindings and policies, is a typed configuration object with a version and history | Kept | [Identity and access](../concepts/next/identity-and-access.md) | Planned |
| Configuration objects by kind at Organization, Group, Project and Repository levels: listed, created, read with version, replaced idempotently, checked with every problem listed | Kept | [Identity and access](../concepts/next/identity-and-access.md) | Planned |
| A configuration object records who manages it (API, file or infrastructure code), who created and last changed it, and its before and after | Kept | [Identity and access](../concepts/next/identity-and-access.md) | Planned |
| Apply many configuration changes all or none, with put, delete and restore actions and optimistic versions | Kept | [Identity and access](../concepts/next/identity-and-access.md) | Planned |
| Delete a configuration object kept for restore, refused while something depends on it or active Flights use it, and restore it as it was | Kept | [Identity and access](../concepts/next/identity-and-access.md) | Planned |
| Validate configuration changes as applying would, without storing, returning every problem so wizards check as people answer | Kept | [Identity and access](../concepts/next/identity-and-access.md) | Planned |
| Check a repository with the server's own credentials before saving, with internal addresses and local paths refused | Improved: the server never holds Git credentials; the check runs from a Station | [Identity and access](../concepts/next/identity-and-access.md) | Planned |
| Show what applies to a Repository and where each part comes from: Organization, Group, Project or Repository | Kept | [Identity and access](../concepts/next/identity-and-access.md) | Planned |
| Export every configuration object as YAML, and import with a plan, an optional prune and an apply of exactly the planned changes | Kept | [Identity and access](../concepts/next/identity-and-access.md) | Planned |
| Configuration history of every object newest first with who, when, action and changed fields, and the list of past imports | Kept | [Identity and access](../concepts/next/identity-and-access.md) | Planned |
| Each configuration import records actor, digest, origin and summary, including the one-time import at first start | Kept | [Identity and access](../concepts/next/identity-and-access.md) | Planned |
| Servers watch a configuration revision counter per Organization and reload when it changes | Kept | [Identity and access](../concepts/next/identity-and-access.md) | Planned |

### Blob storage

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Stored bytes live in S3-compatible object storage, with keys following one convention and no byte chunks kept in database rows | Improved: bytes are never proxied or stored through the database | [Blob storage](../concepts/blob.md) | Building |
| Per-Organization encrypted objects in blob storage, with blob identity, holds and byte usage | Kept | [Blob storage](../concepts/blob.md) | Building |
| Unreferenced stored objects and abandoned uploads are swept automatically | Kept | [Blob storage](../concepts/blob.md) | Building |
| Stored bytes deleted after their row is gone are retried, with a sweep for strays | Improved: no permanent orphans | [Blob storage](../concepts/blob.md) | Building |
| Blob copy moves every kind of stored bytes, not only artifacts | Improved: all kinds moved | [Blob storage](../concepts/blob.md) | Building |

### Expression language

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| CEL decides conditions, event filters and policy; typed, no loops or side effects, with a cost limit | Kept | [Expression language](../concepts/expressions.md) | Built |
| Second expression language that produced values (inputs, outputs, mappings, names, text) | Replaced by CEL; one language for deciding and for producing values | [Expression language](../concepts/expressions.md) | Built |
| Expressions checked at save for type and cost; a field declares its language; a missing field is an error | Kept | [Expression language](../concepts/expressions.md) | Built |
| Shared context names for Flight, event, inputs, steps and variables in one data model | Improved: one context model with steps and variables included | [Expression language](../concepts/expressions.md) | Built |
| Helper functions with safety limits: bounded regular expressions, list and text helpers, comparisons, glob, join, default, dates, hashes, base64, semantic versions and JSON | Improved: dates, hashes, base64, versions and JSON added | [Expression language](../concepts/expressions.md) | Built |
| Sandboxed evaluators with no input or output, limits on length, nesting, cost, time and memory | Kept | [Expression language](../concepts/expressions.md) | Built |
| Retired language: code SDKs with expandable parts | Replaced by typed step contracts and steps in any language | [Expression language](../concepts/expressions.md) | Built |

### Job queue

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Each background job is claimed by one server, with leases and timers on database time and fencing numbers checked on write | Kept | [Job queue](../concepts/job-queue.md) | Built |
| Fair queue with weighted round-robin across Organizations, then Projects, claimed without blocking others | Improved: fairness across Organizations and Projects | [Job queue](../concepts/job-queue.md) | Built |

### Storage placement

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Code, images, packages, logs and caches placed where the customer chooses; caches never the only copy | Kept | [Storage placement](../concepts/next/storage-placement.md) | Planned |

### Modules

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Every module has a built-in face and a connected face behind one contract | Kept | [Modules](../concepts/modules.md) | Building |

## Delivery

### Triggers

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Push trigger with branch and tag patterns, path filters and ignored paths | Improved: every branch is expressible | [Delivery: Triggers](../architecture/pipelines/delivery.md#triggers) | Planned |
| Tag trigger on name patterns | Improved: tag creation is judged by the same rules as any other push | [Delivery: Triggers](../architecture/pipelines/delivery.md#triggers) | Planned |
| Pushes to a hosted repository start triggers straight from its own refs, with no token and never from a request body | Replaced by direct delivery of push events to triggers | [Delivery: Triggers](../architecture/pipelines/delivery.md#triggers) | Planned |
| Polling of watched outside repositories at an interval, for hosts that cannot call back or missed a delivery | Replaced by push events; polling remains only as a fallback for outside hosts | [Delivery: Triggers](../architecture/pipelines/delivery.md#triggers) | Planned |
| Outside Git host push and pull request webhooks make the platform look at the repository at once | Kept | [Delivery: Triggers](../architecture/pipelines/delivery.md#triggers) | Planned |
| Webhook signature checks for common outside hosts, with deduplicated deliveries | Kept | [Delivery: Triggers](../architecture/pipelines/delivery.md#triggers) | Planned |
| Platform accepts the push webhook shape that outside deployment tools send | Kept | [Delivery: Triggers](../architecture/pipelines/delivery.md#triggers) | Planned |
| A push starts one Flight per moved ref tip; deletions and the first sighting of refs start nothing | Kept | [Delivery: Triggers](../architecture/pipelines/delivery.md#triggers) | Planned |
| Each change and each pipeline of a push is claimed exactly once, so several servers never start it twice | Kept | [Delivery: Triggers](../architecture/pipelines/delivery.md#triggers) | Planned |
| A ref is never moved back by a server with an older view | Kept | [Delivery: Triggers](../architecture/pipelines/delivery.md#triggers) | Planned |
| Follow-up work of a push survives a restart | Improved: follow-up work is a durable job | [Delivery: Triggers](../architecture/pipelines/delivery.md#triggers) | Planned |
| Cap on Flights started by one change | Improved: the cap is a visible setting | [Delivery: Triggers](../architecture/pipelines/delivery.md#triggers) | Planned |
| Flights for a hosted repository match its exact identity, not a path suffix | Improved: exact repository match | [Delivery: Triggers](../architecture/pipelines/delivery.md#triggers) | Planned |
| Per-ref record of what a push did (started, ignored, error or skipped by paths) with the reason in words, including pushes from outside hosts | Improved: the reason a push did not start a Flight is always shown in words | [Delivery: Triggers](../architecture/pipelines/delivery.md#triggers) | Planned |
| Skip marker in the tip commit subject skips a push Flight but not a pull request Flight | Kept | [Delivery: Triggers](../architecture/pipelines/delivery.md#triggers) | Planned |
| Push may skip commits by author or path | Kept | [Delivery: Triggers](../architecture/pipelines/delivery.md#triggers) | Planned |
| Each pipeline picks its own triggers from push, pull request, schedule and named webhook | Kept | [Delivery: Triggers](../architecture/pipelines/delivery.md#triggers) | Planned |
| Pipeline tiers: a feature branch runs affected tests only; a pull request runs everything merged with the target | Kept | [Delivery: Triggers](../architecture/pipelines/delivery.md#triggers) | Planned |
| Pull request trigger running at the pull request head, for any or selected target branches and paths | Kept | [Delivery: Triggers](../architecture/pipelines/delivery.md#triggers) | Planned |
| Pull request trigger runs only if the default branch pipeline also declares it | Improved: the rule and the reason a pull request did not run are shown | [Delivery: Triggers](../architecture/pipelines/delivery.md#triggers) | Planned |
| Pull request lifecycle events as triggers: closed, merged, labeled, reviewed, commented, plus issue events | Improved: more pull request events | [Delivery: Triggers](../architecture/pipelines/delivery.md#triggers) | Planned |
| Draft pull request Flights read the default cache and write none | Kept | [Delivery: Triggers](../architecture/pipelines/delivery.md#triggers) | Planned |
| Pull requests from forks, automation accounts and first-time contributors run the default branch pipeline as restricted Flights | Kept | [Delivery: Triggers](../architecture/pipelines/delivery.md#triggers) | Planned |
| Restricted Flights get no secrets, deploys, cache saves or registry pushes until a maintainer grants running with secrets, with a notice and a button | Kept | [Delivery: Triggers](../architecture/pipelines/delivery.md#triggers) | Planned |
| A maintainer approves a fork pull request to run, from the interface and the command line | Kept | [Delivery: Triggers](../architecture/pipelines/delivery.md#triggers) | Planned |
| Pull request Flights get secrets only if the Project allows them | Kept | [Delivery: Triggers](../architecture/pipelines/delivery.md#triggers) | Planned |
| Named webhook trigger with its own address, a ref and inputs mapped from the JSON body | Kept | [Delivery: Triggers](../architecture/pipelines/delivery.md#triggers) | Planned |
| Webhook authentication by bearer token or signed body with a time window, a body size limit and a uniform not-found answer | Kept | [Delivery: Triggers](../architecture/pipelines/delivery.md#triggers) | Planned |
| Webhook deliveries and idempotency keys are remembered for a set time; a repeat gets the answer of the first Flight | Kept | [Delivery: Triggers](../architecture/pipelines/delivery.md#triggers) | Planned |
| Manual start from the interface, API, command line and MCP with a ref, inputs, library pins and an idempotency key | Kept | [Delivery: Triggers](../architecture/pipelines/delivery.md#triggers) | Planned |
| Manual Flights with forms and dispatch inputs | Kept | [Delivery: Triggers](../architecture/pipelines/delivery.md#triggers) | Planned |
| Dispatch trigger from an API call carrying inputs | Kept | [Delivery: Triggers](../architecture/pipelines/delivery.md#triggers) | Planned |
| Run pipeline button on the repository frame | Kept | [Delivery: Triggers](../architecture/pipelines/delivery.md#triggers) | Planned |
| Result trigger starts a Flight when another repository's Flight ends (any outcome) or its Launch ends, with a filter and mapped inputs | Improved: declared in the pipeline file in Git, with a CEL filter | [Delivery: Triggers](../architecture/pipelines/delivery.md#triggers) | Planned |
| Two-sided consent for result triggers: the upstream repository allows or withdraws downstream ones and chooses whether step outputs are shared | Kept | [Delivery: Triggers](../architecture/pipelines/delivery.md#triggers) | Planned |
| A withdrawn result trigger stays in place and is refused with the reason | Kept | [Delivery: Triggers](../architecture/pipelines/delivery.md#triggers) | Planned |
| Result triggers apply only to results after they exist, and no secret, log or file crosses; only chosen step outputs are shared | Kept | [Delivery: Triggers](../architecture/pipelines/delivery.md#triggers) | Planned |
| Result triggers refuse cycles at save | Kept | [Delivery: Triggers](../architecture/pipelines/delivery.md#triggers) | Planned |
| Event cursors so a result trigger fires once per upstream result | Kept | [Delivery: Triggers](../architecture/pipelines/delivery.md#triggers) | Planned |
| Result triggers declared in the pipeline file that start other pipelines in the same repository | Kept | [Delivery: Triggers](../architecture/pipelines/delivery.md#triggers) | Planned |
| Create, list and delete result triggers on other repositories' Flights or Launches, refused when not allowed or when they would loop | Kept | [Delivery: Triggers](../architecture/pipelines/delivery.md#triggers) | Planned |
| Result trigger rules apply to re-runs, and trigger problems and pull request triggers are checked and shown | Kept | [Delivery: Triggers](../architecture/pipelines/delivery.md#triggers) | Planned |
| Result triggers planned from the software graph build order and created for repositories that allowed them | Kept | [Delivery: Triggers](../architecture/pipelines/delivery.md#triggers) | Planned |
| Graph of result triggers, and a report per upstream repository of whether it has allowed this one, in build order | Kept | [Delivery: Triggers](../architecture/pipelines/delivery.md#triggers) | Planned |
| Dependency-order triggers: start a pipeline when an upstream pipeline publishes, with build-storm controls and version-skew handling | Kept | [Delivery: Triggers](../architecture/pipelines/delivery.md#triggers) | Planned |
| Pipeline chaining as parent and child, with a mirror or depend strategy for status | Kept | [Delivery: Triggers](../architecture/pipelines/delivery.md#triggers) | Planned |
| Triggers page per pipeline showing what starts it, what it starts and recent decisions | Kept | [Delivery: Triggers](../architecture/pipelines/delivery.md#triggers) | Planned |
| Triggers that do more than start a Flight: promote, call a signed webhook, set a toggle, open a pull request, publish a message | Kept | [Delivery: Triggers](../architecture/pipelines/delivery.md#triggers) | Planned |
| Triggers on release published, promoted or returned | Improved: release and environment events are trigger kinds | [Delivery: Triggers](../architecture/pipelines/delivery.md#triggers) | Planned |
| Triggers on registry push, image push and artifact publication | Kept | [Delivery: Triggers](../architecture/pipelines/delivery.md#triggers) | Planned |
| Deploy trigger that starts a Launch with inputs on a configured ref | Kept | [Delivery: Triggers](../architecture/pipelines/delivery.md#triggers) | Planned |
| Merge queue and review-app triggers, with an environment created per pull request | Kept | [Delivery: Triggers](../architecture/pipelines/delivery.md#triggers) | Planned |

### Event sources

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Event log of every received event from every source kind, with source name, commit, a sentence, a signature-verified flag and a scrubbed payload | Kept | [Delivery: Event sources](../architecture/pipelines/delivery.md#event-sources) | Planned |
| Event payloads keep no credential-looking values, so replay and inspection never expose secrets | Improved: payloads are masked on the Station and server, and credentials are only references | [Delivery: Event sources](../architecture/pipelines/delivery.md#event-sources) | Planned |
| Every trigger decision on an event (started, held, waiting, filtered, superseded, skipped, duplicate, refused, error) with a sentence a person can act on | Improved: every decision shows its reason in words | [Delivery: Event sources](../architecture/pipelines/delivery.md#event-sources) | Planned |
| Exactly one start or one recorded reason per event per trigger, claimed in the Flight-creating transaction | Improved: a transient database error never becomes a permanent verdict | [Delivery: Event sources](../architecture/pipelines/delivery.md#event-sources) | Planned |
| Events page with filters by Project, source, decision and verified flag, the body as kept, the reason and the linked Flight | Kept | [Delivery: Event sources](../architecture/pipelines/delivery.md#event-sources) | Planned |
| Show one event with the decisions made on it, hidden when the caller cannot read its repository | Kept | [Delivery: Event sources](../architecture/pipelines/delivery.md#event-sources) | Planned |
| Event retention with a default period, longer for events that started Flights, with older events pruned on a schedule | Improved: retention is a visible setting | [Delivery: Event sources](../architecture/pipelines/delivery.md#event-sources) | Planned |
| Event log bounds unverified events, records filtered pushes and manual starts, and holds the source limit under concurrent creation | Kept | [Delivery: Event sources](../architecture/pipelines/delivery.md#event-sources) | Planned |
| Replay a verified event to start the Flight again at the same commit and inputs, by an operator of its repository | Improved: re-decided through current rules, never bypassing verification | [Delivery: Event sources](../architecture/pipelines/delivery.md#event-sources) | Planned |
| Replayed events record that they were replayed and from which earlier event | Kept | [Delivery: Event sources](../architecture/pipelines/delivery.md#event-sources) | Planned |
| Replay as re-decide or repeat, with per-trigger retry and back-off | Kept | [Delivery: Event sources](../architecture/pipelines/delivery.md#event-sources) | Planned |
| Dead-letter list of undelivered events with retry of one or all, kept for a set time | Improved: every undelivered event is listed with its reason | [Delivery: Event sources](../architecture/pipelines/delivery.md#event-sources) | Planned |
| Dry-run tester showing what a sample event would start, judging schema, filter, key, mapping and inputs without recording or starting anything | Kept | [Delivery: Event sources](../architecture/pipelines/delivery.md#event-sources) | Planned |
| Event source with a signed secret, JSON schema, filter, mapping and dedupe key, created per Project | Replaced by CEL: filters, keys and mappings are CEL expressions | [Delivery: Event sources](../architecture/pipelines/delivery.md#event-sources) | Planned |
| Event filters, mappings and dedupe keys written in one expression language, with legacy filters converted and checked for equivalence | Replaced by CEL; the second expression language and the legacy event language are retired | [Delivery: Event sources](../architecture/pipelines/delivery.md#event-sources) | Built |
| Event source adapters for cron ticks and windows, signed webhooks, queues, object stores and stream brokers | Kept | [Delivery: Event sources](../architecture/pipelines/delivery.md#event-sources) | Planned |
| Schedule sources tick or open and close a window, with time zone and duration | Kept | [Delivery: Event sources](../architecture/pipelines/delivery.md#event-sources) | Planned |
| Queue and bus sources with at-least-once delivery, acknowledged only after filter, key, mapping and trigger have answered | Kept | [Delivery: Event sources](../architecture/pipelines/delivery.md#event-sources) | Planned |
| Message broker and stream adapters for publish-subscribe, log-based, subject-based, queue-protocol and key-value streams, with consumer groups, persistent sessions, client certificates and pending-list recovery | Kept | [Delivery: Event sources](../architecture/pipelines/delivery.md#event-sources) | Planned |
| Object store sources reading notifications and listings by prefix | Kept | [Delivery: Event sources](../architecture/pipelines/delivery.md#event-sources) | Planned |
| More source kinds: cluster object changes, registry push, toggle change, dependency advisory, review and comment events, cloud message services, object storage keys | Kept | [Delivery: Event sources](../architecture/pipelines/delivery.md#event-sources) | Planned |
| More source kinds: monitoring alerts, calendar and chat commands | Kept | [Delivery: Event sources](../architecture/pipelines/delivery.md#event-sources) | Planned |
| Standard cloud event formats accepted as triggers | Kept | [Delivery: Event sources](../architecture/pipelines/delivery.md#event-sources) | Planned |
| Adapters read by a Station, connect outward only, show when they fall behind, and keep their position durably | Improved: source position kept durably, not in memory | [Delivery: Event sources](../architecture/pipelines/delivery.md#event-sources) | Planned |
| Signed incoming calls verified by timestamp and HMAC, valid for a short window and usable once | Improved: one signature scheme and one verification path, with replay refusal | [Delivery: Event sources](../architecture/pipelines/delivery.md#event-sources) | Planned |
| Restricted mode for untrusted origins, with size and rate limits | Kept | [Delivery: Event sources](../architecture/pipelines/delivery.md#event-sources) | Planned |
| Webhook delivery limits per outside host and per source, with a default and maximum body size | Improved: every limit is a visible setting | [Delivery: Event sources](../architecture/pipelines/delivery.md#event-sources) | Planned |
| Per-source body size limit, rate per minute, optional JSON schema, on and off switch and last-received time | Improved: every limit is a visible setting | [Delivery: Event sources](../architecture/pipelines/delivery.md#event-sources) | Planned |
| Debounce and batch windows collect events and inputs and fire once when due | Kept | [Delivery: Event sources](../architecture/pipelines/delivery.md#event-sources) | Planned |
| All-of and any-of conditions across several sources within a window, ordered by a correlation key | Kept | [Delivery: Event sources](../architecture/pipelines/delivery.md#event-sources) | Planned |
| Duplicate events recognized by a dedupe key remembered for a set time, starting nothing | Kept | [Delivery: Event sources](../architecture/pipelines/delivery.md#event-sources) | Planned |
| Event deduplication, cancellation and concurrency control, with webhook-first intake and a worker pool | Improved: creating a trigger is safe to repeat | [Delivery: Event sources](../architecture/pipelines/delivery.md#event-sources) | Planned |
| Event intake fans out with no poll per pipeline, with one event model in the database and no broker | Kept | [Delivery: Event sources](../architecture/pipelines/delivery.md#event-sources) | Planned |
| Event source health: state, last error, last message and counts received, delivered, duplicate and failed | Kept | [Delivery: Event sources](../architecture/pipelines/delivery.md#event-sources) | Planned |
| Event sources page: table with health and counts, a new-source form per kind with secret inputs, filter, dedupe key and debounce | Kept | [Delivery: Event sources](../architecture/pipelines/delivery.md#event-sources) | Planned |
| Rotate a source secret (shown once), turn a source off without deleting it, delete it, and try a body against it | Kept | [Delivery: Event sources](../architecture/pipelines/delivery.md#event-sources) | Planned |
| List the kinds of event source with their settings, marking required and secret ones | Kept | [Delivery: Event sources](../architecture/pipelines/delivery.md#event-sources) | Planned |
| Create, list, change and delete event sources from every interface, with the secret never returned | Improved: every interface can create them | [Delivery: Event sources](../architecture/pipelines/delivery.md#event-sources) | Planned |
| Event source credentials and signing secrets are never shown | Improved: credentials are references resolved on the Station or by the connector | [Delivery: Event sources](../architecture/pipelines/delivery.md#event-sources) | Planned |
| Delivery contract page for event sources | Kept | [Delivery: Event sources](../architecture/pipelines/delivery.md#event-sources) | Planned |

### Schedules

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Schedule with a cron list, time zone, ref and inputs, read from the default branch's pipeline file, alongside the push triggers | Kept | [Delivery: Schedules](../architecture/pipelines/delivery.md#schedules) | Planned |
| Several schedules per pipeline, with a limit that is a visible setting | Improved: the limit is a visible setting | [Delivery: Schedules](../architecture/pipelines/delivery.md#schedules) | Planned |
| Cron time zones with daylight-saving gaps skipped and folds fired once | Kept | [Delivery: Schedules](../architecture/pipelines/delivery.md#schedules) | Planned |
| Each schedule firing is claimed once across servers, with its outcome (started, error, skipped) and recent history kept | Improved: no scan by every server | [Delivery: Schedules](../architecture/pipelines/delivery.md#schedules) | Planned |
| A schedule fire waits for a free slot instead of being dropped | Improved: schedules are never dropped and show why one is late | [Delivery: Schedules](../architecture/pipelines/delivery.md#schedules) | Planned |
| A missed schedule gets one catch-up Flight on recovery, and says so | Improved: a missed fire runs once on recovery and says so | [Delivery: Schedules](../architecture/pipelines/delivery.md#schedules) | Planned |
| A late start records why | Improved: the delay and its cause are recorded | [Delivery: Schedules](../architecture/pipelines/delivery.md#schedules) | Planned |
| A schedule never fires for times before it was first seen | Kept | [Delivery: Schedules](../architecture/pipelines/delivery.md#schedules) | Planned |
| Schedule list per repository showing next fire, last fire, recent firings and webhook triggers | Improved: schedules show next fire, last fire and why one is late | [Delivery: Schedules](../architecture/pipelines/delivery.md#schedules) | Planned |
| Schedules and triggers table in repository settings | Kept | [Delivery: Schedules](../architecture/pipelines/delivery.md#schedules) | Planned |
| Optional jitter and coalescing of schedule fires | Replaced by on-time firing that queues when no slot is free | [Delivery: Schedules](../architecture/pipelines/delivery.md#schedules) | Planned |
| A failed scheduled Flight reaches a person | Improved: the person is notified | [Delivery: Schedules](../architecture/pipelines/delivery.md#schedules) | Planned |

### Status back to Git hosts

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Commit status per pipeline and per failed step written back to outside Git hosts | Improved: written through a Station that can reach the host | [Delivery: Status back to Git hosts](../architecture/pipelines/delivery.md#status-back-to-git-hosts) | Planned |
| One pull request summary comment edited in place by later Flights | Kept | [Delivery: Status back to Git hosts](../architecture/pipelines/delivery.md#status-back-to-git-hosts) | Planned |
| Pull request summary and file-and-line annotations produced by ordinary steps | Kept | [Delivery: Status back to Git hosts](../architecture/pipelines/delivery.md#status-back-to-git-hosts) | Planned |
| Flights reported as checks on hosted pull requests | Kept | [Delivery: Status back to Git hosts](../architecture/pipelines/delivery.md#status-back-to-git-hosts) | Planned |
| Public status interface for outside tools to post results that a branch rule can require | Kept | [Delivery: Status back to Git hosts](../architecture/pipelines/delivery.md#status-back-to-git-hosts) | Planned |
| Pull request checks view: per-pipeline status, tests, coverage, findings, policy verdict and deployments for the head commit | Kept | [Delivery: Status back to Git hosts](../architecture/pipelines/delivery.md#status-back-to-git-hosts) | Planned |
| Status badge for a pipeline or release, public by a switch per Flight | Kept | [Delivery: Status back to Git hosts](../architecture/pipelines/delivery.md#status-back-to-git-hosts) | Planned |
| Outside host webhooks created and managed by the platform, with a sealed secret, verify and rekey state and failure counters | Kept | [Delivery: Status back to Git hosts](../architecture/pipelines/delivery.md#status-back-to-git-hosts) | Planned |
| Flights for Projects attached to repositories on outside connections | Kept | [Delivery: Status back to Git hosts](../architecture/pipelines/delivery.md#status-back-to-git-hosts) | Planned |

### Clearances

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Approve or reject a waiting approval step with a comment, recorded in the audit trail | Kept | [Delivery: Clearances](../architecture/pipelines/delivery.md#clearances) | Planned |
| Approval step with a message, approver groups or people, a count, a timeout and a link to the deployment it guards | Kept | [Delivery: Clearances](../architecture/pipelines/delivery.md#clearances) | Planned |
| Approver count taken from the rule or from the environment's minimum number of approvals | Kept | [Delivery: Clearances](../architecture/pipelines/delivery.md#clearances) | Planned |
| The role held on the environment decides who may approve | Kept | [Delivery: Clearances](../architecture/pipelines/delivery.md#clearances) | Planned |
| Approval linked to a deployment becomes a guard after the Launch | Kept | [Delivery: Clearances](../architecture/pipelines/delivery.md#clearances) | Planned |
| Quorum of distinct approvers, showing who has approved and how many are still needed | Kept | [Delivery: Clearances](../architecture/pipelines/delivery.md#clearances) | Planned |
| Any allowed person may reject, which ends the wait | Kept | [Delivery: Clearances](../architecture/pipelines/delivery.md#clearances) | Planned |
| Approval deadline stored on the waiting step with who decided, when and the comment; nobody deciding in time rejects it | Kept | [Delivery: Clearances](../architecture/pipelines/delivery.md#clearances) | Planned |
| An input step may take its defaults at the deadline instead of being rejected, and after the deadline only expiry decides | Improved: no decision race | [Delivery: Clearances](../architecture/pipelines/delivery.md#clearances) | Planned |
| Self-approval rule fixed when the Flight is created | Kept | [Delivery: Clearances](../architecture/pipelines/delivery.md#clearances) | Planned |
| A solo developer approves their own work by default, with a plain note in the record | Improved: solo developers are not blocked, and teams can require separation | [Delivery: Clearances](../architecture/pipelines/delivery.md#clearances) | Planned |
| Separation of duties between author, approver and deployer on every Flight however started, as one setting that applies equally to service accounts and agents | Improved: one setting for people, service accounts and agents | [Delivery: Clearances](../architecture/pipelines/delivery.md#clearances) | Planned |
| Separation of duties for card-data scope, forcing change records in production | Kept | [Delivery: Clearances](../architecture/pipelines/delivery.md#clearances) | Planned |
| Service accounts and agents may clear only where a rule allows, judged by the same rules as people | Improved: agents judged by the same rules as people | [Delivery: Clearances](../architecture/pipelines/delivery.md#clearances) | Planned |
| Approval checks and decisions are recorded atomically | Improved: check-then-act done in one operation | [Delivery: Clearances](../architecture/pipelines/delivery.md#clearances) | Planned |
| An approval nobody may give is detected, shown with a way out and announced | Improved: stated with a reason and a way out | [Delivery: Clearances](../architecture/pipelines/delivery.md#clearances) | Planned |
| A second approval gate on a Flight is announced once | Improved: announced | [Delivery: Clearances](../architecture/pipelines/delivery.md#clearances) | Planned |
| Approval steps with approver-provided inputs and a context screen | Kept | [Delivery: Clearances](../architecture/pipelines/delivery.md#clearances) | Planned |
| Approval and gate conditions and approver lists computed from data; an approval is skipped when its condition fails | Kept | [Delivery: Clearances](../architecture/pipelines/delivery.md#clearances) | Planned |
| A waiting approval survives server restarts and changes | Kept | [Delivery: Clearances](../architecture/pipelines/delivery.md#clearances) | Planned |
| A Clearance given before a re-run's start is kept with its approvers; one given after is asked again | Kept | [Delivery: Clearances](../architecture/pipelines/delivery.md#clearances) | Planned |
| An approved restricted Flight may read secrets | Kept | [Delivery: Clearances](../architecture/pipelines/delivery.md#clearances) | Planned |
| Aborting a Flight rejects its linked approval and rolls back | Kept | [Delivery: Clearances](../architecture/pipelines/delivery.md#clearances) | Planned |
| Clearance card on a Flight with who may clear, quorum, the not-the-starter rule and expiry | Kept | [Delivery: Clearances](../architecture/pipelines/delivery.md#clearances) | Planned |
| Clearance card evidence chips for tests, findings, signed image, bill of materials and earlier Launch | Kept | [Delivery: Clearances](../architecture/pipelines/delivery.md#clearances) | Planned |
| Clearance card actions: a comment, Clear for launch and Hold, with a required reason for Hold | Kept | [Delivery: Clearances](../architecture/pipelines/delivery.md#clearances) | Planned |
| Clearance banner with who, count, timer, change diff, comment, approve, reject and request changes | Kept | [Delivery: Clearances](../architecture/pipelines/delivery.md#clearances) | Planned |
| Approval panel inside a step | Kept | [Delivery: Clearances](../architecture/pipelines/delivery.md#clearances) | Planned |
| Clearances page with All, For me and Answers views, evidence per card, and links to the change and the Flight | Kept | [Delivery: Clearances](../architecture/pipelines/delivery.md#clearances) | Planned |
| Clearances page and approval cards state exactly why someone cannot clear, with an all-clear state | Improved: a refusal always carries its reason | [Delivery: Clearances](../architecture/pipelines/delivery.md#clearances) | Planned |
| Clearance settings: who may give a Clearance, with allow-self options | Kept | [Delivery: Clearances](../architecture/pipelines/delivery.md#clearances) | Planned |
| Clearance widget on Home | Kept | [Delivery: Clearances](../architecture/pipelines/delivery.md#clearances) | Planned |
| Inbox of Clearances waiting on me, ones I requested and history, with deep-link notifications | Improved: filtered to the person | [Delivery: Clearances](../architecture/pipelines/delivery.md#clearances) | Planned |
| One Clearance record for every sign-off, so approvals are one policy outcome with an inbox that does not load per item | Improved: one record, not four places | [Delivery: Clearances](../architecture/pipelines/delivery.md#clearances) | Planned |
| List approval steps waiting for a decision in visible repositories | Kept | [Delivery: Clearances](../architecture/pipelines/delivery.md#clearances) | Planned |
| Approve a waiting change from outside chat channels, with the same rules and record as the page | Kept | [Delivery: Clearances](../architecture/pipelines/delivery.md#clearances) | Planned |
| Approve from the command line, phone or API, with signed decision events | Kept | [Delivery: Clearances](../architecture/pipelines/delivery.md#clearances) | Planned |
| Signed approvals with passkeys, checked by deployment Stations | Kept | [Delivery: Clearances](../architecture/pipelines/delivery.md#clearances) | Planned |
| Phone app with one-tap Clearances | Kept | [Delivery: Clearances](../architecture/pipelines/delivery.md#clearances) | Planned |
| Approval through the API, and scheduled automatic approval | Kept | [Delivery: Clearances](../architecture/pipelines/delivery.md#clearances) | Planned |
| Automatic approval by policy for low-risk change, with Clearance by change risk and a board quorum for high risk | Improved: the risk gate refuses when it cannot decide | [Delivery: Clearances](../architecture/pipelines/delivery.md#clearances) | Planned |
| Approval by an outside ticketing or callback system, held as a durable wait | Kept | [Delivery: Clearances](../architecture/pipelines/delivery.md#clearances) | Planned |
| Deployment protection answered by an outside provider that approves or denies | Kept | [Delivery: Clearances](../architecture/pipelines/delivery.md#clearances) | Planned |
| Dual control for protected secrets, a two-person rule | Kept | [Delivery: Clearances](../architecture/pipelines/delivery.md#clearances) | Planned |
| Launch waits for the Clearance of its change record | Kept | [Delivery: Clearances](../architecture/pipelines/delivery.md#clearances) | Planned |
| Give or refuse a Clearance on a change with an optional comment, by the operator role the policy names; the author may refuse | Kept | [Delivery: Clearances](../architecture/pipelines/delivery.md#clearances) | Planned |
| Each person's Clearance decision on a change is one decision, at the Clearance or change-board stage, kept as evidence with a comment | Kept | [Delivery: Clearances](../architecture/pipelines/delivery.md#clearances) | Planned |
| Clearance groups require a number of distinct people from a named group, with change-board quorum for high risk | Kept | [Delivery: Clearances](../architecture/pipelines/delivery.md#clearances) | Planned |
| Organization change policy: weighted risk rules with CEL conditions, editable thresholds, who may give a Clearance, and a board; every condition checked before saving | Replaced by CEL conditions; the legacy event language no longer appears in risk rules | [Delivery: Clearances](../architecture/pipelines/delivery.md#clearances) | Built |
| A risk rule that cannot be judged counts as fired | Kept | [Delivery: Clearances](../architecture/pipelines/delivery.md#clearances) | Planned |
| Standard change templates read from Git, pre-approved by a condition; a template that errors does not match | Kept | [Delivery: Clearances](../architecture/pipelines/delivery.md#clearances) | Planned |

### Environments

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| One lock per environment and service admits one Launch at a time, held from open until every step is done | Kept | [Delivery: Environments](../architecture/pipelines/delivery.md#environments) | Planned |
| Launches waiting for the lock queue; the queue takes the newest or all, and the newest supersedes older waiters | Kept | [Delivery: Environments](../architecture/pipelines/delivery.md#environments) | Planned |
| Environment and service locks, freezes and history, with rollback never blocked by a lock or freeze | Improved: rollback is never blocked by a lock or freeze | [Delivery: Environments](../architecture/pipelines/delivery.md#environments) | Planned |
| Deploy windows hold Launches outside them; an emergency Launch proceeds with a recorded reason | Improved: windows never block a rollback | [Delivery: Environments](../architecture/pipelines/delivery.md#environments) | Planned |
| Freezes per environment or all, per repository or Organization, edited by administrators only, listed as in force, coming and recently over | Improved: one freeze mechanism that never blocks a rollback | [Delivery: Environments](../architecture/pipelines/delivery.md#environments) | Planned |
| Launches and promotions wait while a freeze lasts and go on at once when it lifts; an administrator may override with a reason | Kept | [Delivery: Environments](../architecture/pipelines/delivery.md#environments) | Planned |
| Change calendar: changes by day with each environment's windows and freezes over a date range, narrowed by environment or Project | Kept | [Delivery: Environments](../architecture/pipelines/delivery.md#environments) | Planned |
| Change calendar and overdue changes from the command line | Kept | [Delivery: Environments](../architecture/pipelines/delivery.md#environments) | Planned |
| Environment protection with a protected flag, minimum approvals and a Project allow-list, checked when the Flight is created | Kept | [Delivery: Environments](../architecture/pipelines/delivery.md#environments) | Planned |
| Wait timers and per-environment branch rules | Kept | [Delivery: Environments](../architecture/pipelines/delivery.md#environments) | Planned |
| Checks that live on the environment, so pipeline authors cannot remove them | Kept | [Delivery: Environments](../architecture/pipelines/delivery.md#environments) | Planned |
| Environment protection and bindings decided from stored rows within each Organization | Kept | [Delivery: Environments](../architecture/pipelines/delivery.md#environments) | Planned |
| A Launch is refused when its target does not belong to its environment; rollout commands, inspection and sessions respect the environment | Improved: the environment is carried and checked on every job | [Delivery: Environments](../architecture/pipelines/delivery.md#environments) | Planned |
| Environment as one thin object with a tier recognized from common names and a change setting of none, record or required | Kept | [Delivery: Environments](../architecture/pipelines/delivery.md#environments) | Planned |
| Environments and health sources defined once, not in two places | Improved: one definition | [Delivery: Environments](../architecture/pipelines/delivery.md#environments) | Planned |
| Environments page: every service per environment with version, since when, by which Flight, drift callout, verification list, history, protection tooltip, lock holder and rollback | Kept | [Delivery: Environments](../architecture/pipelines/delivery.md#environments) | Planned |
| Environment state per service: what is deployed, since when, what Stations last observed, and drift between declared and observed state with detail | Kept | [Delivery: Environments](../architecture/pipelines/delivery.md#environments) | Planned |
| Environment matrix with promote arrows and gates | Kept | [Delivery: Environments](../architecture/pipelines/delivery.md#environments) | Planned |
| Environment timeline showing Launches and toggle changes together, with revert, and a watch window; a toggle change is not an automatic gate | Kept | [Delivery: Environments](../architecture/pipelines/delivery.md#environments) | Planned |
| Environment comparison where each difference links to its cause, and making one like the other opens a pull request | Kept | [Delivery: Environments](../architecture/pipelines/delivery.md#environments) | Planned |
| Environment parity across clusters and promotion flows | Kept | [Delivery: Environments](../architecture/pipelines/delivery.md#environments) | Planned |
| Preview environments per branch or pull request, with an address shown on the pull request and removed when it closes | Kept | [Delivery: Environments](../architecture/pipelines/delivery.md#environments) | Planned |

### Launches

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Deploy step naming an environment (by name or input), service, version and address, with the version defaulting to the short commit | Kept | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| Deploy steps do not run in draft, pull request or local Flights | Kept | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| Image pinned by digest at deploy | Kept | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| Deploy, rollout and rollback timeouts | Kept | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| Behavior on cancel: leave the Launch or abort it | Kept | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| Deploy queue with a pickup wait that ends with a named cause when no Station takes the Launch | Improved: the wait is a visible setting and ends with a named cause | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| Production reached only through the platform's own pipeline, with a server-side production gate | Kept | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| A deploy step names a target, and only Stations serving that target take it | Kept | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| Deployment Station pools with targets and required identity, and a target observer reading rollout state through the Kubernetes API | Kept | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| Deploy targets by in-cluster account or named cluster context, never the current context, with application rules and GitOps repository rules per Project | Kept | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| Launch record: environment, service, version and previous version, commit and Git facts, address where it can be seen, observed phase, verdict and failure causes | Improved: image digest recorded | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| Launch verdicts of deployed, failed, rolled back, rollback failed and abandoned | Kept | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| Launch timeline of phase changes, with a watch specification for what to watch after the Flight is over | Kept | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| Detailed Launch phases from unobserved through syncing, progressing, degraded, rollout states, healthy, comparison error, crash looping and leftovers, observed by a deployment Station | Kept | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| Launch phase written only by the Flight command | Improved: single writer | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| Health judged on what the Launch changed, so a degraded state that existed before it does not fail the Launch | Improved: baseline health recorded before the Launch | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| Health judged on the whole application or on selected resources | Kept | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| Deployment address recorded per Launch | Kept | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| List Launches newest first by environment, Project or service, and list environments with what runs in each | Kept | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| Launch line on Flight rows with one dot per place from commit to verified, each with state and a one-line reason | Kept | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| Launches overview: what is running where, a needs-a-look list with why, an environments sheet and the emergency-rollback review sheet | Kept | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| Launches page and matrix by Project, with a what-is-where view | Kept | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| Launches model: Project to Application to Environment to instance, with states In step, Launching, Drifting, Failing, Not reported, Not launched and Not allowed | Kept | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| Applications list and application page with health, sync, drift, rollout steps, history, tabs and terminal and port-forward dialogs | Kept | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| Application as a stored record with instances and a Project applications tab, with a what-runs-where widget | Kept | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| Cluster object with health, nodes and quotas, and Kubernetes management views with a perspective switcher | Kept | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| Per-resource action lists computed by the server for a deployed application | Kept | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| Launch page with Overview, Objects, Logs, Traffic and tests, and History tabs | Kept | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| Launch overview: rollout steps, what is wrong card, what happens next, traffic split bar and controls to pause, resume, restart and scale | Kept | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| Emergency abort of a rollout with typed confirmation | Kept | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| Rollout control buttons from the page: pause, resume, promote, promote fully with a comment, abort with confirmation | Kept | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| Deployment summary inside a Flight: each Launch with phase, version, observed application, rollout detail, timeline, commands, rollback controls and a table of health calls | Kept | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| Object tree of what a Launch made, keyboard-navigable, with health, role, replicas, events, what changed, rollout steps and leftovers, with secret data masked | Kept | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| Live manifest of one object on demand as redacted YAML, refused for objects not in the delivery's tree | Kept | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| Launch logs: source select, stable beside canary, follow, earlier container, wrap, time range, search and download | Kept | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| Read the end of logs of a pod, ReplicaSet, role or Job merged by time with each line tagged, and follow them live | Kept | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| Log streams are limited per person and per environment | Kept | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| Merge the events of a delivery's pods by time, warnings only, gated by environment role or an access grant | Kept | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| Why a pod was killed, could not be scheduled or could not pull its image, shown from merged pod events | Kept | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| Traffic and tests tab: where requests go, analysis runs, pre-traffic checks, verification and test pods | Kept | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| A live delivery as its Station sees it: rollout strategy, steps, desired and actual canary weight, pre-traffic address and each ReplicaSet | Kept | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| Launch history tab: commands given to the rollout and what the deployment Station saw | Kept | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| Abort a rollout, promote a paused rollout one step or fully, and retry an aborted rollout | Kept | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| A rollout command records who gave it, from where, and what it expects, and is applied only if the rollout still matches | Kept | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| A command result is applied, already applied, not applied, failed or released | Kept | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| A Station takes a command for a limited time, with counted tries and a retry cap | Kept | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| Withdraw a Launch command that no deployment Station has taken, and show which commands the caller may give and why not the others | Kept | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| Rollout step in a pipeline: promote, promote fully, abort or retry, until healthy or paused, with pause behavior of wait, promote or fail | Kept | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| Deployment Station protocol separate from builds: watch, observe, commands, configuration jobs, verify, write-back, inspect and access input | Kept | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| Deployment Station leases apply and revert work on its targets, and a step between actions holds no lease | Kept | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| Deploy, rollout and rollback are short idempotent action jobs | Kept | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| One deployment Station at a time observes each target, by a soft lease that another takes over when it lapses | Kept | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| A deployment Station long-polls for the Launches to watch and reports what the cluster shows | Kept | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| A deployment Station waits for people's Launch commands and reports how each went | Kept | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| Deploy mode of a Station applies and reverts GitOps repositories, runs rollout commands, delivers configuration, inspects and verifies, and never runs scripts | Kept | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| Observation reduced to a typed snapshot of GitOps controller and rollout state, without manifests or secrets, with the server deciding done, failed and phase | Kept | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| A deployment Station asks the server to open or read a write-back pull request, with a credential for that deployment only | Improved: the credential is resolved on the Station from a reference | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| GitOps write-back commits the new version to a hosted or outside configuration repository, directly or by pull request | Kept | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| Write-back changes an image tag, a digest or a path in a YAML file | Kept | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| Write-back makes one commit with a deployment trailer, reverts with a revert trailer, and never force-pushes | Improved: the identity is a pipeline token judged like people | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| Write-back is safe to repeat across machines and uses a work branch | Kept | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| Write-back edits YAML-aware, preserving bytes and re-parsing to check, with the same path rules on revert | Kept | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| Write-back pushes retry transport faults with pauses up to a limit and find their own commit by trailer | Kept | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| Server refusals of a write-back push fail at once | Kept | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| Write-back limited by writer rules to a Project, branch and file patterns | Kept | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| Write-back pushes to its own branch or a deploy branch and opens a pull request, merging automatically unless a person must | Improved: judged by the same rules as people, with signed commits | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| Deploy-credential push window and a longer status window | Improved: visible settings | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| A revert uses the same rules as the original deploy, and the revert commit is recorded | Kept | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| Sync controls: request mode (automatic, always, never), resource list, prune, windows wait or fail, refresh, and leftovers report or warn | Kept | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| Sync through the cluster API without a token or command-line tool, handling sync windows, hard refresh, chart pairing, rights checks and leftover sweeps | Kept | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| Waiting for a sync window holds no lock | Improved: the lock is released while waiting | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| Wait for a running controller operation before syncing, and respect app-of-apps pin ordering | Kept | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| Mixed-render detection with a corrective sync | Kept | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| GitOps controls inside the platform: sync now or selected, preview, refresh, hard refresh, stop sync and pause automation | Kept | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| Desired-versus-live diff and sync history for GitOps applications, across multiple clusters | Kept | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| Application sets, app-of-apps and custom health checks for GitOps controllers | Kept | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| GitOps rollout tools as first class, without requiring them | Kept | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| Built-in apply of chart-based and plain Kubernetes manifests at deploy time, with prune and drift, without a GitOps tool | Improved: built-in apply is an option | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| Kubernetes manifests validated against their schemas before deploy | Improved: schema check on every object kind | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| Chart-based, plain Kubernetes, host and machine-image deploy backends | Kept | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| Deployment strategies: all at once, rolling, canary, blue-green and drift | Kept | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| Built-in progressive delivery: replica-weighted, gateway-based and blue-green, with header and mirror routing, analysis and experiments | Kept | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| Service mesh support and traffic by client type to different pods | Kept | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| Phase-by-phase rollout templates and zero-downtime strategies with an assistant | Kept | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| Delivery as library steps over a small mechanism, including a GitOps sync step | Kept | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| Configuration delivery as an owned configuration object with a restart hash and a drift report | Kept | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| Application configuration delivery job to a target, and drift look reports | Kept | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| Workload inspect, exec, forward and debug, gated by Station configuration | Kept | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| Show what the caller may do with a delivery's pods: view, forward, shell and debug | Kept | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| Pod access shows whether the target is production, whether a reason is needed and whether sessions are recorded | Kept | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| Pause, resume, restart or scale a delivery's workload within a bound, with a required reason; applied, already applied, or refused with why | Kept | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| Describe a pod in words with status, containers, events and its manifest with secrets hidden, gated by role or access grant | Kept | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| Workload inspector: objects, manifests, logs, events and per-resource actions | Improved: logs redacted, and a Station cannot write another Station's inspect session | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| A deployment Station answers requests to look into a delivery, or says why not | Kept | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| A deployment Station streams followed log lines until the viewer leaves | Kept | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| An inspect request is pending, taken, done, failed or canceled, and old requests are purged | Kept | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| Inspect request and response bodies stored as objects | Kept | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| Inspection never shows secret values, only names and keys, and debug sessions use pinned debug images within a concurrency cap | Kept | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| Open an interactive exec, debug or port-forward session in a pod with a reason and an optional read-only mode | Kept | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| Send typed input and terminal resizes to a live session, dropped for a read-only session and accepted only from the person who opened it | Kept | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| Stream a session's output live with notices, exit code and an added debug container | Kept | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| A deployment Station long-polls for what people type in a session it holds, and reports frames and whether to stop | Kept | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| Record shell and debug sessions as downloadable terminal recordings kept for a set time, readable by administrators with the read audited | Kept | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| Open a pod's port in the browser through a one-use short-lived link tied to the opener's sign-in | Kept | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| Port forwarding sets a session cookie and offers a forward origin option | Kept | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| Access grants for sessions: who, which environments, which permissions and whether a reason is needed, with the limits shown to administrators | Kept | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| Ask for session access through a Clearance, with break-glass and replay | Kept | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| List recent pod sessions for the caller, or everyone's for an administrator, and end one's own | Kept | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| Host fleet delivery over SSH in rolling batches, with a reachability probe first, drain from a load balancer and return to service | Improved: the server schedules fleets inside a Flight, not only a command on a Station | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| Per-host health check, with return to base and quarantine for touched hosts on a failed check | Kept | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| Fleet inventory: hosts of an environment with address, pinned SSH host key, deploy user, group (stable or new) and load balancer member | Kept | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| Fleet host inventory derived from configuration-management inputs | Kept | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| Load balancer drain through its runtime API | Kept | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| Weighted bring-up of a new host group, with verification between steps and automatic weight rollback | Kept | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| Image-based host delivery: stage an image, drain, reboot, check, and roll back with a reboot and a machine identity check | Kept | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| Fleet providers include static SSH hosts and a local hypervisor, with every remote action audited | Kept | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| Cloud provider targets for virtual machines and bare metal | Improved: delivered through extensions with the same Launch model | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| One Launch model for every kind of target, including serverless, hosts and virtual machines launched from a Flight | Improved: every target kind uses the same Launch model | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| Delivery of operating system images: build, boot-test in a throwaway virtual machine, promote by digest | Kept | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| Adopt an existing machine by read-only scan, generate playbooks and prove no change | Kept | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| Network functions such as firewall, DNS server and VPN as delivery targets | Kept | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| DNS records managed as part of a deployment | Kept | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| Database delivery step with a declared database, phases, rehearsal, a schema floor and dry run | Kept | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| An in-cluster job step and a health check that judges the database part | Kept | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| Database phases: back up, rehearse on a sealed restored copy, schema change, old application, record; expand and contract | Kept | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| Database helper verbs for current, pending, verify, preview and apply, with a role check and an advisory lock | Kept | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| Common migration engines with lint, schema fingerprint, drift probe, a dry-run panel in the pull request, preview databases and masked copies | Kept | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| Database helper hardening: environment allow-list, URL secret scrubbing, retry only when transactional, refusing superuser roles | Improved: bypass through connection options closed | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| Database helper protected from being swapped inside the cluster | Improved: protected | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| Delivery plans, shifters, proofs and a watch period | Kept | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| Tenant dimension: one release to many customer copies of an environment | Kept | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| Promotion of a product across environments, moving a bundle of artifacts together with verification before it becomes available | Kept | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| Hosts and machine images areas | Improved: shipped as real pages | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |
| Traffic map with error rates in one pane and protection signals, with protection, reliability and toggles areas | Improved: shipped as real pages | [Delivery: Launches](../architecture/pipelines/delivery.md#launches) | Planned |

### Verification and rollback

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Verify step with delay, duration, interval, sensitivity, baseline count, and actions on fail and on inconclusive | Kept | [Delivery: Verification and rollback](../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| Verify parameters include deployment facts and query placeholders | Replaced by CEL values in queries, with no per-language escaping | [Delivery: Verification and rollback](../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| Metric checks with source, query, stable-version query, direction, bounds, stop-on-first-failure, minimum points and step | Kept | [Delivery: Verification and rollback](../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| Metric statistics with immediate-fail, fixed limits and baseline comparison, with sensitivity and consecutive failing intervals | Kept | [Delivery: Verification and rollback](../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| Verification compares with the stable version and requires a minimum number of intervals | Kept | [Delivery: Verification and rollback](../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| Log checks with source, query, error mode and line cap | Kept | [Delivery: Verification and rollback](../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| Log clustering by template that flags unknown templates and unexpected frequency and groups error clusters | Kept | [Delivery: Verification and rollback](../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| Log samples are redacted on the Station before they reach any model | Kept | [Delivery: Verification and rollback](../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| A log line containing the word error does not make a healthy Launch inconclusive; log level is weighed | Improved: structured signals and log level are weighed | [Delivery: Verification and rollback](../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| Baselines taken from earlier passed verifications, recorded per environment and service | Kept | [Delivery: Verification and rollback](../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| Verification works with statistics and log clustering alone, without AI | Kept | [Delivery: Verification and rollback](../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| A model may only make a verification verdict worse, never better; the analysis gate is optional and off by default | Improved: statistics decide, and a model can only add caution | [Delivery: Verification and rollback](../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| Optional model explanation of a verification result | Kept | [Delivery: Verification and rollback](../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| Inconclusive verification pauses for a person and is never a silent pass | Kept | [Delivery: Verification and rollback](../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| Verification shows what it watches, its outcome (running, passed, failed, inconclusive) and why, with each interval's readings, queries read, log clusters and explanation | Kept | [Delivery: Verification and rollback](../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| Mark a running or paused verification passed or failed with a recorded reason, with a check on whether the caller may and why not | Kept | [Delivery: Verification and rollback](../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| Health sources: metrics stores, log stores, column stores, search stores, SQL stores, HTTP endpoints and checks run from the Station | Kept | [Delivery: Verification and rollback](../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| Health sources read only through a statement catalog with read-only enforcement and limits | Kept | [Delivery: Verification and rollback](../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| List the health sources a caller's repositories may use, never showing where they are or how they are reached | Kept | [Delivery: Verification and rollback](../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| Verification requests connect only to the checked host and name | Improved: host and name checked together | [Delivery: Verification and rollback](../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| Built-in health proof by the deployment Station: HTTP or TCP, status, body, JSON path, headers, latency and success rate | Kept | [Delivery: Verification and rollback](../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| Health proof semantics: a local cause fails the Flight by default, an unreachable source does not, and a proof fails with a plain sentence | Kept | [Delivery: Verification and rollback](../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| Verification job leased by the deployment Station, which reports each interval's readings while the server judges and says whether to go on | Kept | [Delivery: Verification and rollback](../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| Verify outputs of verdict and summary | Kept | [Delivery: Verification and rollback](../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| Failed verification fails, aborts, rolls back or opens a draft incident, as the step says | Kept | [Delivery: Verification and rollback](../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| A canary gated by verification promotes on a verified pass, pauses on inconclusive for a person, and aborts and rolls back on failure | Kept | [Delivery: Verification and rollback](../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| Verification by statistics on health sources, pre-traffic tests and a watch period with automatic return | Kept | [Delivery: Verification and rollback](../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| Watch after deploy, return to stable, toggle revert and preflight, on by default and tunable | Kept | [Delivery: Verification and rollback](../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| Extension point for a stable-state rollback | Kept | [Delivery: Verification and rollback](../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| Significance tests, error budgets, a readiness scan and service-level objectives in verification | Kept | [Delivery: Verification and rollback](../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| Performance testing as a delivery step, and load tests with baselines in verification | Kept | [Delivery: Verification and rollback](../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| Chaos steps and temporary capacity for tests in environments | Kept | [Delivery: Verification and rollback](../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| Rollback step reverts a Launch when a Launch was made and a guarding step did not succeed, with an abort-first option | Improved: never blocked by policy, lock or freeze | [Delivery: Verification and rollback](../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| Rollback step trigger matrix over rejection, approval timeout, earlier failure and abort | Improved: does not run on a rejected approval of an earlier stage | [Delivery: Verification and rollback](../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| A rollback is a Flight of its own that restores an earlier Launch, recording what, who, why and which Launches it undoes | Kept | [Delivery: Verification and rollback](../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| One-tap rollback from the Launch | Improved: also automatic when a verification fails and the pipeline says so | [Delivery: Verification and rollback](../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| Show what a service can be rolled back to in an environment: what runs now, the lock holder and the choices | Kept | [Delivery: Verification and rollback](../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| Roll a service back to a chosen Launch or version, by default the previous successful one, with a required reason and optional queueing | Improved: rollback is never blocked by policy, lock or freeze | [Delivery: Verification and rollback](../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| Return an environment to base through the existing rollback, with a reason and optional queueing | Improved: rollback is never blocked by policy, lock or freeze | [Delivery: Verification and rollback](../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| Rollback with a schema floor rule and a guard naming the release it expects | Improved: a rollback that cannot run is known before deploy, and is never blocked | [Delivery: Verification and rollback](../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| Rollback across a merge commit | Improved: merge commits are handled and rollback is never blocked | [Delivery: Verification and rollback](../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| Emergency rollback on a protected environment needs a later acknowledgement by a reviewer with a comment | Improved: the rollback itself is never blocked; only the after-the-fact review is required | [Delivery: Verification and rollback](../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| Acknowledge an emergency rollback with a required comment, refused for the person who asked unless self-review is allowed | Kept | [Delivery: Verification and rollback](../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| Acknowledgement is refused for people the environment leaves out | Kept | [Delivery: Verification and rollback](../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| List emergency rollbacks of protected environments that no approver has acknowledged, with whether the caller may acknowledge and why not | Kept | [Delivery: Verification and rollback](../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| Break-glass rollback needs a reason and review; an unprotected environment needs no review | Improved: never blocked by policy, lock or freeze | [Delivery: Verification and rollback](../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| A rollback after success is a Flight of its own that cannot be resumed or re-run | Kept | [Delivery: Verification and rollback](../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| A rollback is offered only with a Station, write access and a cause, and is refused for an environment the component may not use | Kept | [Delivery: Verification and rollback](../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| Facts about rollbacks, reverts and what is in effect, feeding delivery measures | Kept | [Delivery: Verification and rollback](../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| Verification rules, risk-rule conditions, routing matches and access rules written in CEL | Replaced by CEL; one language for every rule | [Delivery: Verification and rollback](../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| Observations, verifications and baselines recorded per Launch | Kept | [Delivery: Verification and rollback](../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |

### Releases and change

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Release list with filters and chips, by state (draft, candidate, published, withdrawn), drafts shown only to operators, across every visible repository | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Create a draft release from a branch, tag or commit, with title, notes or generated notes, an adopted tag and a Flight's outputs | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Cut a release from the repository page, with an option to publish at once | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Move a draft release to candidate, and publish it by making an annotated tag or adopting the tag at its commit | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Withdraw a candidate or published release with a required reason | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Releases are immutable once published and edits are refused, with release version rules enforced | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Delete a draft release with its files, and edit title and notes of a draft or candidate | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Release page: at a glance, editable and regenerated notes, changelog, artifacts and images, install on a phone by code, promotions, Clearances and compare | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Look up one release by version, tag, identifier or latest, showing notes, assets, promotions, Clearances and what the caller may do | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Compare two releases: changes, files, deployment configuration changed and image digests of each | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Release record of branch, commit, tag object, pre-release flag, previous version, image digests and notes, generated or written | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Release records who made it candidate, who published it and who withdrew it and why | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| A release template expands with the digests of its build | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Release settings per repository: version scheme, tag prefix, changelog file and public downloads | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Version scheme of semantic, calendar, natural or creation order is fixed once a release is a candidate, with no lower version unless allowed | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Propose the next version from changes since the last release, with the reason for each change and an optional pre-release label | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Next version follows conventional commit prefixes and pull request labels: breaking is major, feature is minor, fix is patch | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Pre-release counter | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Generate release notes from merged pull requests and commits grouped as breaking changes, security, features, fixes and dependencies | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Preview generated release notes without saving, and regenerate notes of a draft or candidate | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Propose release notes at the top of the changelog file as a pull request on a new branch, never pushing to the release branch | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Attach a Flight's artifacts and images to a release as assets copied with checksums verified, and remove an asset from a draft or candidate | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Release assets with checksum, provenance and source Flight, kept in their own stored copy apart from expiring artifacts | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Upload a release asset with an optional required checksum; an asset is never replaced and a second file of the same name is refused | Improved: the size limit is a visible setting | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Add a small file to a draft release through MCP, with larger files uploaded through the API or command line | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Download a release asset with its checksum in a header and range support, so a broken download resumes | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Release asset download page, with download counts per asset and last download time | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Public release page and file downloads without sign-in, only when the installation, the repository and the release all allow it | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Allow or forbid public release downloads installation-wide | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Publish a release page with notes and files to an outside Git host after the tag mirrors | Improved: publishing is a background job with visible status, attempts and next try | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Retry or request publishing of a release to an outside host after a failure or after the setting was turned on | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Release checklist per environment: required checks, notes, no blocking findings, soak time, number and roles of Clearances, change window and previous environment | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Judge a release for an environment now, each checklist line passing, failing, waiting or skipped, and whether an administrator may override | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Administrator override with reason for a window or freeze, never for an image digest mismatch | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Give a release Clearance for an environment, refused to the person who published the release; Clearances are unique per release, environment and person | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Promote a release to an environment by starting the pipeline at the release tag with release, version, environment, commit and image digest inputs | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Promotion record: which release went to which environment, with the Flight, exact commit and image digests | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Promotion record keeps its planned time, any gate override and who made it | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Promote checklist dialog and Return | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Release gates, checklists, freezes and windows | Improved: one freeze mechanism, not two | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Release matrix: for each repository and environment the running version, since when, who started it, health and any Launch in progress | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Release matrix shows what the caller may promote, with promote latest and roll back | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Release calendar with entries and hold or freeze windows, planned promotions as reminders, and in-progress and done promotions | Improved: rollback is never blocked by a freeze | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Release formation: releases from several repositories ordered explicitly or from the software graph and promoted in order | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| A formation stops unless every member passes its checklist and refuses unpublished releases | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Formation members stand as waiting, started, launched, failed or not started, and the next member starts when the one before has launched | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Release as a plan with members; build and release in dependency order; sync waves; formation rollback; cross-service releases | Improved: a read never advances a formation; override escalation is refused | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Release sign-offs recorded as Clearances | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Work item delivery view showing a merged change against environments | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Branch-strategy templates and release tracks | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Change management pages for freezes, approval rules and tickets | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Patching loop through change management and an advisory campaign across all affected | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Patch promotion by digest | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Dependency updater discovers dependencies, reads version sources and a vulnerability index, plans under policy and proposes pull requests | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Found-not-updated lists and a settings preview for the dependency updater | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Dependency updates for module files of compiled languages | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Dependency updates for web package manifests, also updating the lock files of other package managers | Improved: all common lock file formats are updated | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Dependency updates for requirement files of scripting languages | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Dependency updates for container image references and image lines, with digest pins | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Dependency updates for pipeline step versions pinned by tag or commit | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| More dependency ecosystems for build tools, packages, chart packages and infrastructure providers | Improved: more ecosystems, shown only when supported | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Vulnerability-driven security updates applied at once, not bound to the schedule | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Update schedule of daily, weekly or monthly, in a time zone, with cooldown days for non-security updates | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Grouping updates into one pull request | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Limits on open update pull requests per pass and per ecosystem | Improved: every limit is a visible setting | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Ignore ranges and constraints such as staying on a major version | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Opt-in auto-merge by kind or group when checks pass | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Update policy layered from installation to a repository file with locks, ignored items recorded, and commit and branch prefixes, labels, reviewers and assignees | Improved: every limit is a visible setting | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Update proposals regenerate the lock file in a restricted Flight with no secrets and only allowed registries | Improved: lock regeneration is a restricted Flight with an allow-listed registry | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| The server takes back only the expected files from a lock regeneration | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Read-only preview of what the updater would propose, shared by the dependency view, settings, command line and scheduled run | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Version sources include module proxies, package registries, container tags and host tags, with several version orderings | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Circuit breaker for failing update sources | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Feature toggle creation with type (boolean, string, number, JSON), kind, default, safe value, owner, expiry, client visibility and tags; it starts off | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Toggle kinds: release, kill, experiment, operational and permission | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Toggle rules with clauses, segments, semantic version and number comparisons, and set-membership, prefix, suffix, contains and exists operators | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Percentage rollout by a salted hash bucket, with fine weights and monotonic growth | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Toggle segments with included, excluded and rule clauses, reusable at each level, listed, replaced and removed, refused while a rule names one | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Toggle safeguards per environment: reason, approval, approval count, watch minutes and lock, on by default and defaulting to approval in protected environments | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Toggle definition validation | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Toggle detail with a per-environment editor: prerequisites, ordered rules, percentage rollouts, segments, scheduled change, history with revert and usage | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| A toggle definition may change but never its key or type | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Set what a toggle does in an environment: on, off value, prerequisites, rules and fallthrough, with a reason and an optional scheduled time | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Feature toggles page: list with state per environment, stale callout, owner, expected removal date, changes waiting and inherited toggles, and a new-toggle dialog | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Stale-toggle nudge when an expiry passes or a state has settled for long | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Kill-switch toggles are never held for approval, and a toggle revert is never held | Improved: a toggle revert is never held for approval | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Toggle changes waiting for approval with approve, reject and withdraw, a revert saying how many later changes it also undid | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Toggle history: every change newest first with who, when, why, how, before and after, approvals, status, route and what it reverted | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Revert every toggle change made in an environment since a time, with a dry run | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Scheduled toggle changes, listed and canceled before they run, with results recorded | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| A scheduled toggle change claimed by a server that dies is recovered | Improved: recovered automatically | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Try an evaluation context against a toggle in every environment without counting or storing anything | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Delete a toggle with a required reason, kept in history so it can be reverted; a toggle referenced in code cannot be deleted | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Lock a toggle shared from a level above its repositories, by an administrator of that level, and unlock it | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Toggle usage: evaluation counts per environment, value, day and reason, with last evaluation time and never who | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| A counter per Organization is raised by every toggle change so servers refresh their snapshots | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Toggle file: export toggles and segments as YAML and show how a file differs from live state without changing anything | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Apply a toggle file to make live state match, each change passing safeguards and approval, never removing what the file omits | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Watch breach marks a toggle change | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Toggle SDKs for two languages: server-side local evaluation with server keys and browser remote evaluation with client keys, with shared conformance vectors | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Toggle SDK keys of server or client kind with origins, shown once, listed without secrets, revoked and rotated with an overlap period | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Client keys see only client-visible toggles, never rules, and only from the websites the key names | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Serve a server key the environment's ruleset with an entity tag and conditional fetch | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| One refusal never says whether a toggle key is unknown, revoked or expired | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Stream ruleset changes to server SDKs as server-sent events with resume from the last event id and keep-alive pings | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Accept aggregated evaluation counts from SDKs with no context | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Serve flags in the definition format of an open feature-flag standard for file and HTTP sync sources, per zone with an entity tag | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Compiled toggle definitions for a flag daemon | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Serve the open remote flag evaluation protocol: configuration, bulk evaluation with conditional fetch, and single-flag evaluation with defined errors | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Signed rule snapshots and relay mode for toggles | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Toggle code references, hygiene and experiments, and import from outside flag services | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Feature toggles with a pipeline switch step, ramps, auto-revert and a clean-up pull request | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Application configuration: settings with type, static or live mode, rules and a safe value, layered per environment and zone | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Each configuration value is shown with the rule that decided it | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Compare application configuration between two environments and explain why a setting has its value: winning layer, shadowed layers and the rule in one sentence | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Application configuration delivery state: where static settings are delivered, whether each is behind, and drift | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| A Station's observed hash is compared with the delivered hash, and each environment chooses how it receives settings: runtime, Kubernetes, host or serverless | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| A deployment Station asks for configuration to deliver to a target or, with none waiting, to look for drift in a cluster | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Application configuration history: who, why, how, before and after, retreat and the change record | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Import application configuration from environment-file or config-map text as a plan or applied, never importing secret-looking names as values | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Application configuration keys of server or client kind, with origin refusal for server keys and stored as hashes only | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Configuration keys carry expiry and last use, and are revoked and rotated with an overlap period | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Render static settings as a file in environment, properties, JSON or YAML form with a hash for a step template | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Retreat an application configuration value to its safe or previous value, never held for approval and always recorded | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Remove a setting with a reason, refused while a protected environment has a value; a secret setting holds a reference, never the secret | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Set or unset a setting value per environment and zone, checked against rules, waiting for approval in a protected environment | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Approve, reject, revert or withdraw a waiting application configuration change, where the approver is not the requester and holds the operator role | Improved: a solo developer approves own work by default, and the reason is shown when refused | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Change record with a type (standard, normal, emergency), summary, why, commit authors and back-out plan | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| A change record holds the number of Clearances needed and the standard-change template matched, one per Launch | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| A change moves through draft, assess, awaiting Clearance, awaiting change board, scheduled, implementing, watching, then closes as succeeded, failed, rolled back, canceled or recorded | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| A change closes with a result and detail: succeeded, failed, rolled back, rejected, canceled, abandoned or caused an incident | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| A change gets a computed risk level, score and reasons, and a service criticality tier | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Plan destroys count toward change risk, and scans that could not run raise it | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| A record-only change is a receipt of what happened, and a linked change keeps an outside change number | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Each change keeps its timeline and its evidence | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| List change records newest first with Project, repository, environment, version, type, state, risk and result, and show one with evidence, risk reasons and timeline | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Withdraw a waiting change with a reason, ending its Launch, and withdrawing or refusing a Clearance ends its Launch | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| A cleared change still waits for its window or freeze, while low-risk and standard changes do not wait | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Conflicting changes are flagged | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Declare an emergency change that skips waits for Clearance, window or freeze, by administrators only, with a required reason | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| An emergency change gets a follow-up review by someone who did not make it | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| List emergency changes nobody reviewed within the policy's period | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Incidents opened by a failed verification or a fault after a Launch, or declared by a person | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| An incident stays a draft until a person confirms it or a second signal agrees | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| List incidents newest first, filtered by Project, repository, state, draft, open and dates, visible by repository access | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Declare an incident with severity and environment, look for its likely cause at once, and confirm a draft incident | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Incident record: severity, source, state (open, mitigated, resolved), times opened, mitigated and resolved, and an outside incident number and provider | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Suggested causal changes for an incident, each with a score, reason and strength, which a person can confirm or reject | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Cause suggestion scores changes launched before the incident within a window, closer scoring higher; auto-confirm is opt-in and only for a strong link | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Show an incident with timeline, suggested and linked causal changes, time to restore, and what one tap of rolling back would do | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Link a Launch as the likely cause of an incident, mitigate, resolve with a note, and roll back to the Launch before the cause | Improved: rollback is never blocked by policy, lock or freeze | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Time to restore as mean and median, or no figure when there is no data | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Change records and incidents kept in one store with freezes | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Cause analysis for failed Launches, with matrix and measures from Launches | Kept | [Delivery: Releases and change](../architecture/pipelines/delivery.md#releases-and-change) | Planned |

### Infrastructure as code

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Readers for infrastructure plan, state and configuration-management output | Kept | [Delivery: Infrastructure as code](../architecture/pipelines/delivery.md#infrastructure-as-code) | Planned |
| State backend over the standard HTTP protocol, returning current state or none, with credentials from a Flight's state credential | Improved: state is encrypted at rest and never returned in plain text | [Delivery: Infrastructure as code](../architecture/pipelines/delivery.md#infrastructure-as-code) | Planned |
| State versions kept per workspace, sealed with the encryption keys and never stored as plain text | Improved: sealed at rest, and the kept-version limit is a visible setting | [Delivery: Infrastructure as code](../architecture/pipelines/delivery.md#infrastructure-as-code) | Planned |
| Each state version records actor, Flight, source, restored-from version, resource count, size and checksum | Kept | [Delivery: Infrastructure as code](../architecture/pipelines/delivery.md#infrastructure-as-code) | Planned |
| A state workspace has a lineage, serial and environment | Kept | [Delivery: Infrastructure as code](../architecture/pipelines/delivery.md#infrastructure-as-code) | Planned |
| State locking: a lock records who holds it, the Flight and lock information, and an expired lock is taken over | Kept | [Delivery: Infrastructure as code](../architecture/pipelines/delivery.md#infrastructure-as-code) | Planned |
| Fencing so a stale writer cannot overwrite state | Improved: state writes are fenced | [Delivery: Infrastructure as code](../architecture/pipelines/delivery.md#infrastructure-as-code) | Planned |
| State writes refuse an older serial, another lineage, the same serial with other content and writes under another's lock | Kept | [Delivery: Infrastructure as code](../architecture/pipelines/delivery.md#infrastructure-as-code) | Planned |
| State credential issued to a Station through a signed request, valid for one workspace and one Flight | Improved: issued as a reference resolved on the Station, never a value sent from the server | [Delivery: Infrastructure as code](../architecture/pipelines/delivery.md#infrastructure-as-code) | Planned |
| State credentials are read-only for pull request and draft Flights and follow the same secret restrictions as other credentials | Kept | [Delivery: Infrastructure as code](../architecture/pipelines/delivery.md#infrastructure-as-code) | Planned |
| State download never reveals secret values | Improved: sensitive values are withheld | [Delivery: Infrastructure as code](../architecture/pipelines/delivery.md#infrastructure-as-code) | Planned |
| List state workspaces with serial, version, lock and whether state is sealed at rest | Kept | [Delivery: Infrastructure as code](../architecture/pipelines/delivery.md#infrastructure-as-code) | Planned |
| Show the resources and output names of a state version, sensitive ones marked and never their values | Kept | [Delivery: Infrastructure as code](../architecture/pipelines/delivery.md#infrastructure-as-code) | Planned |
| List kept state versions with serial, size, resource count, source, who, which Flight and when | Kept | [Delivery: Infrastructure as code](../architecture/pipelines/delivery.md#infrastructure-as-code) | Planned |
| Roll state back to an earlier version as a new higher serial, changing only stored state and refused while locked | Kept | [Delivery: Infrastructure as code](../architecture/pipelines/delivery.md#infrastructure-as-code) | Planned |
| Lock a workspace by hand with a reason for a maintenance window | Improved: force-unlock is fenced | [Delivery: Infrastructure as code](../architecture/pipelines/delivery.md#infrastructure-as-code) | Planned |
| Force-unlock needs a reason and is refused while the holding Flight is still going | Improved: force-unlock is fenced | [Delivery: Infrastructure as code](../architecture/pipelines/delivery.md#infrastructure-as-code) | Planned |
| Pull the raw state document with a required, audited reason | Kept | [Delivery: Infrastructure as code](../architecture/pipelines/delivery.md#infrastructure-as-code) | Planned |
| Push a state document as the next version for an import or repair, refused for another lineage unless adopted | Kept | [Delivery: Infrastructure as code](../architecture/pipelines/delivery.md#infrastructure-as-code) | Planned |
| Delete a state workspace and its versions, refused while locked | Kept | [Delivery: Infrastructure as code](../architecture/pipelines/delivery.md#infrastructure-as-code) | Planned |
| State diff, drift and outputs as variables | Kept | [Delivery: Infrastructure as code](../architecture/pipelines/delivery.md#infrastructure-as-code) | Planned |
| Private module and provider registry | Kept | [Delivery: Infrastructure as code](../architecture/pipelines/delivery.md#infrastructure-as-code) | Planned |
| Provider for managing the platform itself as infrastructure code | Kept | [Delivery: Infrastructure as code](../architecture/pipelines/delivery.md#infrastructure-as-code) | Planned |
| Plan, then Clearance bound to the plan, then apply of the reviewed plan, with state locking and drift | Kept | [Delivery: Infrastructure as code](../architecture/pipelines/delivery.md#infrastructure-as-code) | Planned |
| Plan summary shows add, change, destroy and replace with attribute differences and sensitive values hidden | Improved: the risk gate fails closed | [Delivery: Infrastructure as code](../architecture/pipelines/delivery.md#infrastructure-as-code) | Planned |
| Plan risk summary lists destroys first, shows no cost estimate and feeds change risk | Improved: the risk gate fails closed | [Delivery: Infrastructure as code](../architecture/pipelines/delivery.md#infrastructure-as-code) | Planned |
| Configuration-management report page: hosts-by-plays matrix with changed and drift views and the failed task first | Kept | [Delivery: Infrastructure as code](../architecture/pipelines/delivery.md#infrastructure-as-code) | Planned |
| Report page shows recap, failed and unreachable tasks, per-host changes and hosts to run again | Kept | [Delivery: Infrastructure as code](../architecture/pipelines/delivery.md#infrastructure-as-code) | Planned |
| Configuration-management and plan reports parsed, redacted and kept one per step attempt and kind, with check-mode flag, recap, environment and commit | Kept | [Delivery: Infrastructure as code](../architecture/pipelines/delivery.md#infrastructure-as-code) | Planned |
| Tasks marked no-log are never stored | Kept | [Delivery: Infrastructure as code](../architecture/pipelines/delivery.md#infrastructure-as-code) | Planned |
| Drift from check mode shown per host and as a summary | Kept | [Delivery: Infrastructure as code](../architecture/pipelines/delivery.md#infrastructure-as-code) | Planned |
| Re-run only the hosts that failed or were unreachable as a new Flight of the same repository and branch | Kept | [Delivery: Infrastructure as code](../architecture/pipelines/delivery.md#infrastructure-as-code) | Planned |
| Configuration page per environment: last apply, last check-mode Flight (drift), last plan and the state workspaces, with a state card | Kept | [Delivery: Infrastructure as code](../architecture/pipelines/delivery.md#infrastructure-as-code) | Planned |
| Plan-without-state warning and filters on the configuration report page | Kept | [Delivery: Infrastructure as code](../architecture/pipelines/delivery.md#infrastructure-as-code) | Planned |
| Configuration-management playbook steps run in check mode with reports | Kept | [Delivery: Infrastructure as code](../architecture/pipelines/delivery.md#infrastructure-as-code) | Planned |
| Control center for configuration management with inventories, job templates, surveys and role-based access | Kept | [Delivery: Infrastructure as code](../architecture/pipelines/delivery.md#infrastructure-as-code) | Planned |
| Operating system images, first boot and build-time configuration | Kept | [Delivery: Infrastructure as code](../architecture/pipelines/delivery.md#infrastructure-as-code) | Planned |
| Configuration objects exported and imported with a plan first, each marked as managed by a file | Kept | [Delivery: Infrastructure as code](../architecture/pipelines/delivery.md#infrastructure-as-code) | Planned |
| Per-repository standards file and Git-owned object sets with a propose-this-change action | Kept | [Delivery: Infrastructure as code](../architecture/pipelines/delivery.md#infrastructure-as-code) | Planned |
| Workload description file with import from a common workload spec and declarative onboarding | Kept | [Delivery: Infrastructure as code](../architecture/pipelines/delivery.md#infrastructure-as-code) | Planned |

### Test reports

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Test debrief page per Flight: headline, result bar, change against the default branch's last good Flight and failures with expected-versus-actual diff | Kept | [Delivery: Test reports](../architecture/pipelines/delivery.md#test-reports) | Planned |
| Debrief failures show stack, captured output and attachments | Kept | [Delivery: Test reports](../architecture/pipelines/delivery.md#test-reports) | Planned |
| Debrief shows flaky, quarantined and slowest tests, suites, combinations and coverage of changed files with trend, with notes on what was left out | Kept | [Delivery: Test reports](../architecture/pipelines/delivery.md#test-reports) | Planned |
| Debrief report model as versioned JSON for each Flight | Kept | [Delivery: Test reports](../architecture/pipelines/delivery.md#test-reports) | Planned |
| Debrief branding with the installation name and logo | Kept | [Delivery: Test reports](../architecture/pipelines/delivery.md#test-reports) | Planned |
| List of tests slower than on the base | Kept | [Delivery: Test reports](../architecture/pipelines/delivery.md#test-reports) | Planned |
| Since-a-Flight view of new, fixed and still-failing tests, comparing with the previous Flight of the same ref | Kept | [Delivery: Test reports](../architecture/pipelines/delivery.md#test-reports) | Planned |
| Pass-rate trend over Flights as a chart | Kept | [Delivery: Test reports](../architecture/pipelines/delivery.md#test-reports) | Planned |
| Failure annotations placed at file and line | Kept | [Delivery: Test reports](../architecture/pipelines/delivery.md#test-reports) | Planned |
| Assertion diffs find expected and actual values in messages, with a line diff and inline highlights | Kept | [Delivery: Test reports](../architecture/pipelines/delivery.md#test-reports) | Planned |
| Debrief handles very large numbers of test cases | Kept | [Delivery: Test reports](../architecture/pipelines/delivery.md#test-reports) | Planned |
| Offline HTML export in one file, with no script, working in light and dark and never by color alone | Kept | [Delivery: Test reports](../architecture/pipelines/delivery.md#test-reports) | Planned |
| PDF export with cover, contents and charts, typeset in-process | Kept | [Delivery: Test reports](../architecture/pipelines/delivery.md#test-reports) | Planned |
| Merged common test report export, annotated with flaky and quarantine status | Kept | [Delivery: Test reports](../architecture/pipelines/delivery.md#test-reports) | Planned |
| One replaceable pull request comment block with a Markdown summary and line annotations, edited in place by later Flights | Kept | [Delivery: Test reports](../architecture/pipelines/delivery.md#test-reports) | Planned |
| Test results explorer with since-Flight compare, filters, ordering, grouping and a per-case view with tries, steps, request and response, and properties | Kept | [Delivery: Test reports](../architecture/pipelines/delivery.md#test-reports) | Planned |
| Test attachments full-size viewer, HTTP exchange view, steps and tries, with branch history | Kept | [Delivery: Test reports](../architecture/pipelines/delivery.md#test-reports) | Planned |
| Play and seek test attachments (screenshots, video, trace) through range requests, served as downloads and never as pages | Kept | [Delivery: Test reports](../architecture/pipelines/delivery.md#test-reports) | Planned |
| Tests tab with failed tests first, grouped by suite, with a flaky flag and history | Kept | [Delivery: Test reports](../architecture/pipelines/delivery.md#test-reports) | Planned |
| Tests tab with duration regressions and links from a failure to its log excerpt | Kept | [Delivery: Test reports](../architecture/pipelines/delivery.md#test-reports) | Planned |
| Show a Flight's test totals by step, its results failures first then slowest, and one result in full with trace and captured output | Kept | [Delivery: Test reports](../architecture/pipelines/delivery.md#test-reports) | Planned |
| Project tests page: results and time charts, failing-most, flaky and slowest lists, coverage over Flights, and single-test history with an every-branch option | Kept | [Delivery: Test reports](../architecture/pipelines/delivery.md#test-reports) | Planned |
| Flaky list with score, affected branches, first seen and a suggested quarantine entry to copy, with flaky badges | Kept | [Delivery: Test reports](../architecture/pipelines/delivery.md#test-reports) | Planned |
| Per-test progress for long test steps | Improved: progress is shown | [Delivery: Test reports](../architecture/pipelines/delivery.md#test-reports) | Planned |
| An empty test report is reported as did not run, and an empty test tab names the cause | Improved: the cause is named and not read as ran | [Delivery: Test reports](../architecture/pipelines/delivery.md#test-reports) | Planned |
| Test summary per step attempt: total, passed, failed, errored, skipped, flaky, duration and whether anything was truncated or pruned | Kept | [Delivery: Test reports](../architecture/pipelines/delivery.md#test-reports) | Planned |
| Each test result records suite, name, file, variant, tags, status, duration, message, output, retries, steps, attachments and properties, with a stable identity | Kept | [Delivery: Test reports](../architecture/pipelines/delivery.md#test-reports) | Planned |
| Earlier tries of a test kept and capped | Kept | [Delivery: Test reports](../architecture/pipelines/delivery.md#test-reports) | Planned |
| Step-level detail with depth and keywords inside a test case | Kept | [Delivery: Test reports](../architecture/pipelines/delivery.md#test-reports) | Planned |
| HTTP exchanges per test case with credentials hidden | Kept | [Delivery: Test reports](../architecture/pipelines/delivery.md#test-reports) | Planned |
| Test attachments of screenshots, videos and traces bound to cases, embedded when small, with the attachments directory kept as an artifact | Kept | [Delivery: Test reports](../architecture/pipelines/delivery.md#test-reports) | Planned |
| Test results pruned by age and by a per-repository cap, whether or not the Flight is kept | Improved: both limits are visible settings | [Delivery: Test reports](../architecture/pipelines/delivery.md#test-reports) | Planned |
| Per-test statistics outlive result pruning: first and last Flight, Flight count, failures, average and maximum duration, feeding shard balancing and flaky detection | Kept | [Delivery: Test reports](../architecture/pipelines/delivery.md#test-reports) | Planned |
| A step publishes tests, HTML report folders, coverage, findings and bills of materials through report keys | Kept | [Delivery: Test reports](../architecture/pipelines/delivery.md#test-reports) | Planned |
| Report keys select files by pattern, list or paths and are parsed when the step ends, even after failure or cancel | Kept | [Delivery: Test reports](../architecture/pipelines/delivery.md#test-reports) | Planned |
| HTML reports published sandboxed as artifacts | Kept | [Delivery: Test reports](../architecture/pipelines/delivery.md#test-reports) | Planned |
| Test result files found when no paths are declared; a missing report is not scored as failed | Improved: common outputs are found automatically | [Delivery: Test reports](../architecture/pipelines/delivery.md#test-reports) | Planned |
| Test format detection from content, not file name | Kept | [Delivery: Test reports](../architecture/pipelines/delivery.md#test-reports) | Planned |
| Time, memory and depth bounds on hostile report input, with a cut report saying so | Kept | [Delivery: Test reports](../architecture/pipelines/delivery.md#test-reports) | Planned |
| Test reports read with no XML entities and with credentials in URLs, headers and properties hidden | Kept | [Delivery: Test reports](../architecture/pipelines/delivery.md#test-reports) | Planned |
| Test format: common XML results including reruns and flaky failures | Kept | [Delivery: Test reports](../architecture/pipelines/delivery.md#test-reports) | Planned |
| Test format: compiled-language test JSON with packages, nested tests and build failures as errors | Kept | [Delivery: Test reports](../architecture/pipelines/delivery.md#test-reports) | Planned |
| Test format: behavior-driven test JSON with steps and tags | Kept | [Delivery: Test reports](../architecture/pipelines/delivery.md#test-reports) | Planned |
| Test format: API test JSON with HTTP exchanges | Kept | [Delivery: Test reports](../architecture/pipelines/delivery.md#test-reports) | Planned |
| Test format: browser end-to-end JSON with projects as variants, retries and attachments | Kept | [Delivery: Test reports](../architecture/pipelines/delivery.md#test-reports) | Planned |
| Test format: script test runner report JSON | Kept | [Delivery: Test reports](../architecture/pipelines/delivery.md#test-reports) | Planned |
| Test format: common test report JSON | Kept | [Delivery: Test reports](../architecture/pipelines/delivery.md#test-reports) | Planned |
| Test formats: two XML result formats of managed-language test tools and an assembly result format | Kept | [Delivery: Test reports](../architecture/pipelines/delivery.md#test-reports) | Planned |
| Test format: Test Anything Protocol with skip and todo | Kept | [Delivery: Test reports](../architecture/pipelines/delivery.md#test-reports) | Planned |
| Test format: keyword-driven XML output with keywords as steps | Kept | [Delivery: Test reports](../architecture/pipelines/delivery.md#test-reports) | Planned |
| Coverage tab: totals with change and threshold, failed-under callout, by step, by package and a files table | Kept | [Delivery: Test reports](../architecture/pipelines/delivery.md#test-reports) | Planned |
| Per-file coverage with line ranges, with search, sort by path, lines or missed, and paging | Kept | [Delivery: Test reports](../architecture/pipelines/delivery.md#test-reports) | Planned |
| Show a Flight's coverage by step with the previous Flight of its ref and the default branch to compare | Kept | [Delivery: Test reports](../architecture/pipelines/delivery.md#test-reports) | Planned |
| Show a repository's coverage over its last Flights of a ref, with a coverage trend per Project | Kept | [Delivery: Test reports](../architecture/pipelines/delivery.md#test-reports) | Planned |
| Coverage formats from common tools: two XML formats, a third XML format, line-trace files, a compiled-language profile and a JSON summary | Kept | [Delivery: Test reports](../architecture/pipelines/delivery.md#test-reports) | Planned |
| Coverage merge of several files and formats into one report, with totals recomputed from line data and never trusted from the file | Kept | [Delivery: Test reports](../architecture/pipelines/delivery.md#test-reports) | Planned |
| Coverage of a change computed from patch lines against covered lines | Kept | [Delivery: Test reports](../architecture/pipelines/delivery.md#test-reports) | Planned |
| Coverage floors that fail a step under a lines, branches or functions threshold, overall or per kind | Kept | [Delivery: Test reports](../architecture/pipelines/delivery.md#test-reports) | Planned |
| Coverage retention and pruning, capped per repository | Kept | [Delivery: Test reports](../architecture/pipelines/delivery.md#test-reports) | Planned |
| Coverage files with hostile input are refused | Improved: hostile coverage input refused | [Delivery: Test reports](../architecture/pipelines/delivery.md#test-reports) | Planned |
| Flake detection: a test that passed and failed on the same commit or passed on retry is flaky, else results alternating at least twice | Kept | [Delivery: Test reports](../architecture/pipelines/delivery.md#test-reports) | Planned |
| Flake score is the share of commits showing the flake, and consecutive failing commits are a break, not a flake | Kept | [Delivery: Test reports](../architecture/pipelines/delivery.md#test-reports) | Planned |
| Quarantine file read at the tested commit, listing test patterns with a required owner, a required expiry and a reason | Kept | [Delivery: Test reports](../architecture/pipelines/delivery.md#test-reports) | Planned |
| An expired quarantine entry excuses nothing | Kept | [Delivery: Test reports](../architecture/pipelines/delivery.md#test-reports) | Planned |
| Quarantine limited to a year and scoped to the branch or pull request that carries it, checked against the base | Kept | [Delivery: Test reports](../architecture/pipelines/delivery.md#test-reports) | Planned |
| Quarantined failures are counted and shown but do not fail the Flight | Kept | [Delivery: Test reports](../architecture/pipelines/delivery.md#test-reports) | Planned |
| A quarantined test excuses only its known failure | Kept | [Delivery: Test reports](../architecture/pipelines/delivery.md#test-reports) | Planned |
| Shard splitting by recorded timings with a longest-first balance and stable ties | Improved: one split key and no recipe needed | [Delivery: Test reports](../architecture/pipelines/delivery.md#test-reports) | Planned |
| A test with no history gets the average duration, and the command line offers the split and timings | Improved: one split key and no recipe needed | [Delivery: Test reports](../architecture/pipelines/delivery.md#test-reports) | Planned |
| Split tests into balanced shards for a chosen count, and list each test's typical duration slowest first | Kept | [Delivery: Test reports](../architecture/pipelines/delivery.md#test-reports) | Planned |
| Test impact selection that removes tests only when the mapping is fresh and complete | Kept | [Delivery: Test reports](../architecture/pipelines/delivery.md#test-reports) | Planned |
| Re-run only the failed tests | Kept | [Delivery: Test reports](../architecture/pipelines/delivery.md#test-reports) | Planned |
| Weekly flaky-test digest per repository | Improved: the digest is sent as a scheduled notification and never dropped | [Delivery: Test reports](../architecture/pipelines/delivery.md#test-reports) | Planned |
| Per-report sealed test documents with history | Kept | [Delivery: Test reports](../architecture/pipelines/delivery.md#test-reports) | Planned |

### Security scans and findings

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Flight security tab: finding counts new, existing and fixed against the previous Flight, severity chips, search and filters | Kept | [Delivery: Security scans and findings](../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Security tab per-finding rows with a rule link, and a bill of materials download | Kept | [Delivery: Security scans and findings](../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Project security page: findings per Flight by severity, open findings with filters, and a trend | Kept | [Delivery: Security scans and findings](../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Security tile showing the newest scanned Flight per pipeline, its age, and new versus backlog findings | Improved: shows the age of the scan | [Delivery: Security scans and findings](../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Accept a risk or mark a finding a false positive with a reason and an expiry at most a year away, and reopen it | Kept | [Delivery: Security scans and findings](../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Finding decisions record who decided, the reason, the expiry and who reopened it | Kept | [Delivery: Security scans and findings](../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Accept every open finding under a path pattern in one decision, for example test vectors that are not secrets | Kept | [Delivery: Security scans and findings](../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Findings read from one standard static-analysis results format, with other formats adapted to it and a simple native format for connecting any tool | Kept | [Delivery: Security scans and findings](../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Findings held in one model whatever the tool: kind, severity, check, rule, file, lines, package, version, fixed version and advisories | Kept | [Delivery: Security scans and findings](../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| A finding records a suggested fix, whether vulnerable code is reachable or exploited, and a stable fingerprint | Kept | [Delivery: Security scans and findings](../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Rule metadata kept with the findings that refer to it | Kept | [Delivery: Security scans and findings](../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Findings summary per step attempt counting critical, high, medium, low, unknown and suppressed findings and the tools that ran | Kept | [Delivery: Security scans and findings](../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Five severities by ordered rule: numeric score bands, then tool severity word or tag, then level | Kept | [Delivery: Security scans and findings](../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Secret findings are never rated below high, their snippets are never read, messages are replaced and key-shaped strings are masked | Kept | [Delivery: Security scans and findings](../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Linter findings mapped to the right severity, never rated high | Improved: lint is not high severity | [Delivery: Security scans and findings](../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Finding fingerprints stable across Flights so new, existing and fixed can be told apart, with duplicates numbered and placeholders ignored | Kept | [Delivery: Security scans and findings](../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Findings counted once per issue across Flights | Improved: one finding per issue | [Delivery: Security scans and findings](../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Repository-relative path normalization for findings | Kept | [Delivery: Security scans and findings](../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Hostile-input limits on findings parsing | Kept | [Delivery: Security scans and findings](../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| A step publishes findings and bills of materials through report keys, from files or an image step | Kept | [Delivery: Security scans and findings](../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Bills of materials read in standard formats, with nested components to a depth limit and licenses as identifier, name or expression | Kept | [Delivery: Security scans and findings](../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Bill of materials stored per Flight, with a summary of components and licenses | Kept | [Delivery: Security scans and findings](../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Each component records name, version, type, package URL and licenses | Kept | [Delivery: Security scans and findings](../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Component search across bills of materials showing which Projects use it and which Flights list it, by name and version | Kept | [Delivery: Security scans and findings](../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Stored bills of materials re-matched against new advisories | Kept | [Delivery: Security scans and findings](../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Portfolio bill of materials with ageing and exploitability statements | Kept | [Delivery: Security scans and findings](../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Findings backlog: default-branch findings recorded once with first and last seen Flight, fixed time, severity and status, and not failing the first Flight | Kept | [Delivery: Security scans and findings](../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Findings export as JSON, CSV or a standard static-analysis results format, with a fingerprint carried for matching | Kept | [Delivery: Security scans and findings](../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| The standards profile version is recorded per Flight | Kept | [Delivery: Security scans and findings](../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Open findings by day, mean days to fix and the oldest open finding, from a daily rollup per repository | Kept | [Delivery: Security scans and findings](../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| List a repository's findings by status, severity, check, text and age with totals, and show one finding with its decision | Kept | [Delivery: Security scans and findings](../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Show a repository's findings over its last Flights of a ref | Kept | [Delivery: Security scans and findings](../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Summarize findings by severity across the newest Flight of each pipeline, narrowed by dashboard filters | Kept | [Delivery: Security scans and findings](../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Show a Flight's security scan: verdict and sentence, the profile in force, each check and whether it ran, and findings by standing | Kept | [Delivery: Security scans and findings](../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Image scan that fails before push at a chosen severity | Kept | [Delivery: Security scans and findings](../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Image vulnerabilities carry package, version and fixed-in version | Improved: the fields are present | [Delivery: Security scans and findings](../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Image scanning reports every severity with comparable counts | Improved: comparable counts | [Delivery: Security scans and findings](../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Find which Flight built an image digest, the latest image of a repository and tag, or a repository's images | Kept | [Delivery: Security scans and findings](../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Show the images a Flight's image steps built: digest, tags, platforms, signature, provenance, bill of materials and scan | Kept | [Delivery: Security scans and findings](../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Image builds with a rootless image builder per build, the builder chosen by trust level | Improved: builder chosen by trust level | [Delivery: Security scans and findings](../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Signing and provenance attestations made with no setup, including keyless signing | Improved: keyless signing is complete | [Delivery: Security scans and findings](../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Admission verification of image signatures before a Launch | Improved: verified before Launch | [Delivery: Security scans and findings](../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Signing keys by purpose and people's signing keys | Kept | [Delivery: Security scans and findings](../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Signing keys are removed on every exit path | Improved: never left on disk after a failure | [Delivery: Security scans and findings](../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| An empty scan report is distinct from nothing found | Improved: an empty report is flagged | [Delivery: Security scans and findings](../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| A skipped analysis step is reported as could not run | Improved: skipped is shown as could-not-run | [Delivery: Security scans and findings](../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| A scheduled secret scan reads full history, and a scan that could not read history reports could-not-run | Improved: shallow history never passes a secret scan | [Delivery: Security scans and findings](../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| A custom step cannot take the name of a built-in scanner; identity is by kind, not name | Improved: refused | [Delivery: Security scans and findings](../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Scanner data from a local advisory mirror available to steps, with tool images stored by the platform | Improved: scanner data is mirrored and stored, with no silent download | [Delivery: Security scans and findings](../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Security and license tools run at pinned versions, never floating | Improved: pinned | [Delivery: Security scans and findings](../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Findings explain themselves in plain words, with the fix, reachable versus present, and one item per vulnerability | Improved: plain words | [Delivery: Security scans and findings](../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Text audit output of package tools converted to findings | Kept | [Delivery: Security scans and findings](../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Triage with baselines, exceptions, exploitability statements, SLA and priority | Kept | [Delivery: Security scans and findings](../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Fix proposals, campaigns, pull request annotations and a merge gate | Kept | [Delivery: Security scans and findings](../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Software graph of observed workloads with rescans of stored bills of materials and a patch queue | Kept | [Delivery: Security scans and findings](../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Dynamic application scanning | Kept | [Delivery: Security scans and findings](../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Infrastructure-as-code scanning depth | Kept | [Delivery: Security scans and findings](../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Patch-deadline clock, posture scores and auditor reports | Kept | [Delivery: Security scans and findings](../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Security checklist supporting card-payment and health-data programs | Kept | [Delivery: Security scans and findings](../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |

### Policies and standing checks

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Policy rules written in CEL with levels, a save-time check, tests and replay against past Flights | Replaced by CEL; one policy language with tests and replay | [Delivery: Policies and standing checks](../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Typed delivery policies that warn, require a Clearance or deny, with waivers | Improved: a CEL policy language replaces the retired policy language | [Delivery: Policies and standing checks](../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Optional rule type in an outside policy language, and import of such policies translated to CEL | Replaced by CEL policy checks | [Delivery: Policies and standing checks](../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Policy checks at save, start, image push, Launch, Clearance and merge | Improved: the policy language replaces a fixed rule list | [Delivery: Policies and standing checks](../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Policy rule catalog: library versions, required templates, step images, maximum timeout, forbidden secrets, tests and findings | Improved: rules are written as policy | [Delivery: Policies and standing checks](../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Policy rules on bill of materials, deployed images, approvals by people other than the starter, refs, allowed failures and image push | Improved: rules are written as policy | [Delivery: Policies and standing checks](../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Policy rule requiring an approval step before a protected Launch | Kept | [Delivery: Policies and standing checks](../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Policy rule restricting which refs and events may Launch to production | Improved: fails closed on waivers, misspelled environments and tag pushers | [Delivery: Policies and standing checks](../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Policy hook on cache lint warnings | Improved: policy can block on lint warning codes | [Delivery: Policies and standing checks](../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Explain and fix text for a failing policy rule | Improved: policy language carries explanations | [Delivery: Policies and standing checks](../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Policy levels where a lower level can only add | Improved: a lower level only adds | [Delivery: Policies and standing checks](../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Policy modes of report and enforce, scoped by Project, pipeline, environment, branch and event | Kept | [Delivery: Policies and standing checks](../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Policies judged at Flight start, before a step, Launch or rollout promotion, and before an image push, recording policy, input, waivers and time | Kept | [Delivery: Policies and standing checks](../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Gating before a Launch and before an image push, where a blocked Launch starts no verification and report mode changes nothing | Kept | [Delivery: Policies and standing checks](../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Policy decisions at Flight and step level recorded on the Flight, with inputs, reproducible and able to be replayed by identifier | Kept | [Delivery: Policies and standing checks](../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Policy fails closed when its source cannot be loaded, and an that cannot be loaded source cannot be waived | Kept | [Delivery: Policies and standing checks](../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Policies from Git pinned to a tag or commit, with versions and decisions as rows | Kept | [Delivery: Policies and standing checks](../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Policies are loaded so every server judges from the same policies, showing load time and fetch errors | Kept | [Delivery: Policies and standing checks](../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Policies set in server settings or from Git | Kept | [Delivery: Policies and standing checks](../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Policies cannot be opted out of by a pipeline | Kept | [Delivery: Policies and standing checks](../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Time-limited waivers with role and expiry, audited and role-gated, with history | Kept | [Delivery: Policies and standing checks](../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| A waiver records policy, rule or finding, environment, Flight, reason, who granted it and who revoked it and why | Kept | [Delivery: Policies and standing checks](../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| A policy may refuse all waivers | Kept | [Delivery: Policies and standing checks](../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Waive one rule of one policy on a repository, list waivers and revoke a waiver, each recorded | Kept | [Delivery: Policies and standing checks](../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Policy tab on a Flight: each decision with point, verdict, rules passing, failing or waived, and evidence | Kept | [Delivery: Policies and standing checks](../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| A waive form with reason and expiry shows whether the caller may waive | Kept | [Delivery: Policies and standing checks](../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Policy tab scope and revoke, and a banner when policy fails closed | Kept | [Delivery: Policies and standing checks](../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Policy settings page: policies set in the platform and from Git, a catalog of rules and recent verdicts | Kept | [Delivery: Policies and standing checks](../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Policy settings page lists waivers in force or all, with grant and revoke | Kept | [Delivery: Policies and standing checks](../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| List the rule catalog, policies in force with their sources and versions, and recent verdicts of visible Flights | Kept | [Delivery: Policies and standing checks](../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Policy list, run, grant and revoke from the command line | Kept | [Delivery: Policies and standing checks](../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Production-evidence policy report that can be enforced | Kept | [Delivery: Policies and standing checks](../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Policy contract that records CEL decisions, one contract instead of four approval places | Improved: one contract for every approval place | [Delivery: Policies and standing checks](../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Change control in the core: risk tier, approval, separation of duties and freeze windows for every operation | Kept | [Delivery: Policies and standing checks](../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Compliance profiles for common frameworks with evidence packs, and setup profiles with overrides and audit teaching | Kept | [Delivery: Policies and standing checks](../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Set-up questions that choose a security profile | Kept | [Delivery: Policies and standing checks](../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Every check the public workflow runs is blocking in the platform's own pipeline | Kept | [Delivery: Policies and standing checks](../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Pipeline lint rules such as a secret in a pipeline and an unpinned image shown as findings once | Improved: each finding is written once | [Delivery: Policies and standing checks](../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Pipeline lint baseline that an update cannot add findings to, refusing incomplete exemptions | Kept | [Delivery: Policies and standing checks](../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Pipeline lint notices a job that cannot fail on a pending step, and checks charts for the post-rollout job a guard depends on | Kept | [Delivery: Policies and standing checks](../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Standing checks: server-injected inspection steps run in parallel with no secrets, so they run in restricted Flights | Kept | [Delivery: Policies and standing checks](../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| A gate step combines standing check verdicts and can be required by name on a pull request | Kept | [Delivery: Policies and standing checks](../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Standing scans on by default for every repository, changeable at each level; vulnerability, secret, license and language-practice checks | Improved: one visible page shows what is added from above | [Delivery: Policies and standing checks](../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Standard checks covering secrets, dependency vulnerabilities, reachability, static analysis, license and bill of materials | Kept | [Delivery: Policies and standing checks](../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Standard checks covering container files, misconfiguration, Kubernetes practice, shell, pipeline lint and image scan | Kept | [Delivery: Policies and standing checks](../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Standard checks run through tool images pinned by digest, with each license noted | Kept | [Delivery: Policies and standing checks](../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Static analysis sets for common languages in the standing inspection | Kept | [Delivery: Policies and standing checks](../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Ecosystem detection from files that decides which checks apply | Kept | [Delivery: Policies and standing checks](../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Check states of off, advise or block; secret, vulnerability, code and configuration checks may block, while license, inventory and style never block unless asked | Kept | [Delivery: Policies and standing checks](../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Standards settings layered at installation, Organization, group, Project and repository file, with broader levels able to lock keys | Kept | [Delivery: Policies and standing checks](../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Read and replace standards settings at a level with optimistic versioning, a weaker value than a locked one refused with plain problems | Kept | [Delivery: Policies and standing checks](../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Standards settings page: coverage matrix, off switch with reason, gate selects, license lists and per-field locks | Kept | [Delivery: Policies and standing checks](../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Standards coverage across a level's repositories: whether policies are off, each check's state and open findings by severity | Kept | [Delivery: Policies and standing checks](../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| A repository's effective standards profile: each check, the gate, license lists, exemptions, where every value comes from, locks and what was detected | Kept | [Delivery: Policies and standing checks](../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Show the repository's standards file as written with its problems, and the file the repository's own settings would make | Kept | [Delivery: Policies and standing checks](../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Project standards page: found ecosystems, checks table, gates and licenses, exemptions in force, settings file, findings backlog with export and trend | Kept | [Delivery: Policies and standing checks](../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Show the standards profile: every check with purpose, ecosystem, tool, license, image digest, default state, whether it can block, time budget and needs | Kept | [Delivery: Policies and standing checks](../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Standards model: check manifest, profile, floor locks and language profiles, with a profile per ecosystem and a Flight inspection verdict | Kept | [Delivery: Policies and standing checks](../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Gate that blocks on new findings against the target branch by severity, with fail-on and require-fix | Kept | [Delivery: Policies and standing checks](../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| A scan that found something but could not finish still blocks | Kept | [Delivery: Policies and standing checks](../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Incomplete-policy choice of pass or fail | Kept | [Delivery: Policies and standing checks](../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| License policy with allow and deny lists | Kept | [Delivery: Policies and standing checks](../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Ignore decisions with expiry, and accept or reopen decisions | Kept | [Delivery: Policies and standing checks](../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| A scan that cannot run is marked could-not-run with its exit code, counts as not run, and is never a pass | Kept | [Delivery: Policies and standing checks](../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Gate records for each Flight its verdict counts: accepted, blocked, new and existing findings, with a summary | Kept | [Delivery: Policies and standing checks](../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Daily history of standing-check verdicts | Kept | [Delivery: Policies and standing checks](../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Adapters turning shell-check, license and native JSON output into findings | Kept | [Delivery: Policies and standing checks](../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Standards service with prompt tests | Kept | [Delivery: Policies and standing checks](../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |

### Notifications

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Inbox and notification settings page with kinds, watches, quiet hours, digest and an email test | Kept | [Delivery: Notifications](../architecture/pipelines/delivery.md#notifications) | Planned |
| In-app inbox and mail notices for review requested and submitted, comment, mention, and pull request merged and closed | Kept | [Delivery: Notifications](../architecture/pipelines/delivery.md#notifications) | Planned |
| Notices for Flight failed and fixed, approval waiting, Launch finished and rolled back, release published and credential expiring | Kept | [Delivery: Notifications](../architecture/pipelines/delivery.md#notifications) | Planned |
| Per-kind delivery in app, mail or off, with per-person preferences, a mute list and one-click unsubscribe | Kept | [Delivery: Notifications](../architecture/pipelines/delivery.md#notifications) | Planned |
| Watch levels of all, participating or none, per repository or Flight | Kept | [Delivery: Notifications](../architecture/pipelines/delivery.md#notifications) | Planned |
| Quiet hours with a time zone and an optional daily digest at a chosen hour | Kept | [Delivery: Notifications](../architecture/pipelines/delivery.md#notifications) | Planned |
| Signed mute link in every notice opening a confirmation page, and a mail program's one-click unsubscribe muting one kind without a session | Kept | [Delivery: Notifications](../architecture/pipelines/delivery.md#notifications) | Planned |
| Mail for a private repository carries no title, comment or code unless the installation allows private details | Kept | [Delivery: Notifications](../architecture/pipelines/delivery.md#notifications) | Planned |
| Mail queue with attempts and next try, body emptied once sent or failed for good, and finished mail pruned after a retention time | Kept | [Delivery: Notifications](../architecture/pipelines/delivery.md#notifications) | Planned |
| Show whether the installation's mail sender works, with messages waiting and the last error, and send a test message to the caller | Kept | [Delivery: Notifications](../architecture/pipelines/delivery.md#notifications) | Planned |
| Notification channel for signed webhooks, signed when a secret is set | Kept | [Delivery: Notifications](../architecture/pipelines/delivery.md#notifications) | Planned |
| Notification channel for chat channels | Kept | [Delivery: Notifications](../architecture/pipelines/delivery.md#notifications) | Planned |
| Notification addresses and keys held only as secret references, never shown and stored in no table | Kept | [Delivery: Notifications](../architecture/pipelines/delivery.md#notifications) | Planned |
| Notification rules by event, Project, environment and branch to outgoing webhooks and chat channels | Kept | [Delivery: Notifications](../architecture/pipelines/delivery.md#notifications) | Planned |
| Notification events: approval requested, Flight failed, Launch succeeded, failed or rolled back, rollback needs review, a step waiting a long time and release published | Kept | [Delivery: Notifications](../architecture/pipelines/delivery.md#notifications) | Planned |
| Notification events: release promoted or returned and freeze started | Kept | [Delivery: Notifications](../architecture/pipelines/delivery.md#notifications) | Planned |
| Late-commit events produce notices | Improved: no skipped or doubled sends | [Delivery: Notifications](../architecture/pipelines/delivery.md#notifications) | Planned |
| Notifications recorded once per event and channel, sent once even with several servers, retried with attempts and next try | Improved: each notice is delivered once, with no event skipped | [Delivery: Notifications](../architecture/pipelines/delivery.md#notifications) | Planned |
| Log of notifications sent or tried with channel, event, status, attempts and why a delivery failed, never storing addresses | Kept | [Delivery: Notifications](../architecture/pipelines/delivery.md#notifications) | Planned |
| Approval and Flight notices announced in chat with approve and reject replies, and signed one-tap Clearance links on chat and phone channels | Kept | [Delivery: Notifications](../architecture/pipelines/delivery.md#notifications) | Planned |
| Expiring-credential notices | Kept | [Delivery: Notifications](../architecture/pipelines/delivery.md#notifications) | Planned |
| Outgoing webhooks panel with a delivery log | Kept | [Delivery: Notifications](../architecture/pipelines/delivery.md#notifications) | Planned |
| Outbound notifications on trigger events, tied to the triggers page | Kept | [Delivery: Notifications](../architecture/pipelines/delivery.md#notifications) | Planned |
| Notification text computed from Flight data | Replaced by CEL expressions over Flight data | [Delivery: Notifications](../architecture/pipelines/delivery.md#notifications) | Planned |
| One event vocabulary for notifications, triggers and the API | Improved: one vocabulary | [Delivery: Notifications](../architecture/pipelines/delivery.md#notifications) | Planned |
| Notification rules match only within their own Organization | Improved: rules are walled per Organization | [Delivery: Notifications](../architecture/pipelines/delivery.md#notifications) | Planned |

### Insights and metrics

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Home page as a per-person grid of widgets, reordered by drag or keyboard, with size and settings per widget, and role defaults | Kept | [Delivery: Insights and metrics](../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Home role layouts edited by administrators, and layouts shared to a Project to copy or follow | Kept | [Delivery: Insights and metrics](../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Home switch of Mine, My groups and Everything with a period, filtered on the server | Kept | [Delivery: Insights and metrics](../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Home header sentence counting what needs a person and which Clearances wait | Kept | [Delivery: Insights and metrics](../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Row actions inside widgets: cancel, clear, hold, re-run failed, roll back, snooze and set aside, with confirm and undo | Kept | [Delivery: Insights and metrics](../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Widgets that declare the level they apply at, such as Project, environment, repository or pipeline | Kept | [Delivery: Insights and metrics](../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Card for hosted repositories with no pipeline, offering to add one | Kept | [Delivery: Insights and metrics](../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Setup checklist widget showing the next setup step | Kept | [Delivery: Insights and metrics](../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Needs-attention list and running-now list, with snooze, set aside and bring back, and an activity feed | Kept | [Delivery: Insights and metrics](../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Custom widgets as list, number, chart or table | Improved: widgets are defined as data | [Delivery: Insights and metrics](../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Delivery metric tiles with a rating band and a trend | Kept | [Delivery: Insights and metrics](../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Four delivery measures: deployment frequency, lead time, change failure rate and time to restore, computed per change from commit time | Improved: lead time from stored commit time, with one failure definition | [Delivery: Insights and metrics](../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Insights pages for Project, group and installation with period, branch filter, glance tiles, success rate and duration | Improved: correct buckets and units, with numbers verified against the data | [Delivery: Insights and metrics](../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Insights show median and tail duration, queue wait, test failure rate and slowest and flakiest steps | Improved: correct buckets and units, with numbers verified against the data | [Delivery: Insights and metrics](../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Insights measures: Flight outcomes, success rate, first-time success, working time versus wall-clock, waiting for people and waiting for a Station | Improved: waiting time is separated from run time | [Delivery: Insights and metrics](../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Insights measures: Station time lost to failures, step failure rate and cost, flaky steps, test results, Clearance coverage and self-approved share | Improved: waiting time is separated from run time | [Delivery: Insights and metrics](../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Insights widgets for measure, findings, outcomes, duration band, time split, failing ranked, flaky, tests and Clearance coverage | Kept | [Delivery: Insights and metrics](../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Insights widgets by environment and by group, with click-through to the underlying list | Kept | [Delivery: Insights and metrics](../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Insights bucketed in the Organization time zone with a previous period and enough-data flags | Improved: no data is shown as no data, not zero | [Delivery: Insights and metrics](../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Insights numbers over a period for a repository, a Project or everything visible, with team or mine views | Kept | [Delivery: Insights and metrics](../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Insights export as CSV, copy chart as image and a table of numbers | Kept | [Delivery: Insights and metrics](../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Insights and delivery metrics read from roll-ups rather than raw Flights, with no cap on history | Improved: roll-ups | [Delivery: Insights and metrics](../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Release report of what shipped and the four delivery measures over a period, as self-contained HTML or JSON | Kept | [Delivery: Insights and metrics](../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Release report shows when each release reached each environment, lead time from merge, failures and returns | Kept | [Delivery: Insights and metrics](../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Delivery health view from push to feedback, merge and production, with failure rate and recovery time | Kept | [Delivery: Insights and metrics](../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Value-stream view from event timings | Kept | [Delivery: Insights and metrics](../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Cloud cost per Flight, step and environment | Kept | [Delivery: Insights and metrics](../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Cost and time insight per step | Kept | [Delivery: Insights and metrics](../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Cost transparency with no per-minute surprises | Kept | [Delivery: Insights and metrics](../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Breakdown of where Flight time goes, profiling and comparison with free hosted runners | Kept | [Delivery: Insights and metrics](../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Trace export of Flights over HTTP as JSON, off by default | Kept | [Delivery: Insights and metrics](../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Trace identifier derived from the Flight identifier | Kept | [Delivery: Insights and metrics](../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Trace context headers following a standard format | Kept | [Delivery: Insights and metrics](../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Trace attribute allow-list that cannot carry secrets | Kept | [Delivery: Insights and metrics](../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Metrics covering queue, Flights, steps, Stations, cache, deploys, approvals, database and sign-ins, exported in a standard format | Kept | [Delivery: Insights and metrics](../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Disk free and total metrics | Kept | [Delivery: Insights and metrics](../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Metrics listener never open without a token | Improved: a token is required | [Delivery: Insights and metrics](../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Git metrics that count Station clones and SSH correctly | Improved: counted correctly | [Delivery: Insights and metrics](../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Pipeline observability: queue depth, leases and readiness gauges per server | Improved: gauges per cell, readiness not failing on a slow database, and alert rules shipped | [Delivery: Insights and metrics](../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Server in-flight limit answering busy with a retry hint | Improved: the limit is a visible setting | [Delivery: Insights and metrics](../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Profiling hooks on server and Station behind a token | Kept | [Delivery: Insights and metrics](../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Standing performance programme with published budgets, scale limits, load tests, queue and lease metrics and alert rules | Kept | [Delivery: Insights and metrics](../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Roll-ups of Insights and fleet views across cells for the operator | Kept | [Delivery: Insights and metrics](../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Dashboard views that never disagree, nothing stays stuck, and empty pages say why | Kept | [Delivery: Insights and metrics](../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Hosting price list and support tooling for the hosted service | Kept | [Delivery: Insights and metrics](../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |

### AI assistance

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| AI is off until an Organization turns it on, and its controls are hidden unless a model is configured | Kept | [Delivery: AI assistance](../architecture/pipelines/delivery.md#ai-assistance) | Planned |
| Explain a failed step with a model from its redacted log tail, failed tests and findings | Kept | [Delivery: AI assistance](../architecture/pipelines/delivery.md#ai-assistance) | Planned |
| An explanation is kept with the Flight, recording who asked, the model, tokens, cost and text | Kept | [Delivery: AI assistance](../architecture/pipelines/delivery.md#ai-assistance) | Planned |
| Errored tests reach the AI failure explanation | Improved: errors are included | [Delivery: AI assistance](../architecture/pipelines/delivery.md#ai-assistance) | Planned |
| Explain, draft a pipeline and summarize a release in the product | Kept | [Delivery: AI assistance](../architecture/pipelines/delivery.md#ai-assistance) | Planned |
| MCP tool that diagnoses a failed Flight | Kept | [Delivery: AI assistance](../architecture/pipelines/delivery.md#ai-assistance) | Planned |
| AI step with a model, instructions, prompt, inputs from outputs or artifacts, JSON schema, token and temperature limits and a timeout | Kept | [Delivery: AI assistance](../architecture/pipelines/delivery.md#ai-assistance) | Planned |
| AI step outputs of text, model, token counts and schema properties, with the response kept as an artifact | Kept | [Delivery: AI assistance](../architecture/pipelines/delivery.md#ai-assistance) | Planned |
| AI step answer validated against a JSON schema, and treated as untrusted data | Kept | [Delivery: AI assistance](../architecture/pipelines/delivery.md#ai-assistance) | Planned |
| An AI step is queued only if its model allows the repository, the Flight may read secrets and quotas allow | Kept | [Delivery: AI assistance](../architecture/pipelines/delivery.md#ai-assistance) | Planned |
| An AI step runs on a Station with the AI feature | Kept | [Delivery: AI assistance](../architecture/pipelines/delivery.md#ai-assistance) | Planned |
| AI sends nothing unless an operator lists a model with provider, endpoint, key as a secret reference and allowed Projects | Improved: the key is resolved on the Station, never at the server | [Delivery: AI assistance](../architecture/pipelines/delivery.md#ai-assistance) | Planned |
| A listed model carries input and token limits, a timeout, calls per Flight and tokens per day | Kept | [Delivery: AI assistance](../architecture/pipelines/delivery.md#ai-assistance) | Planned |
| AI mode of a Station calls models with keys from the Station's own secret stores | Improved: the key is resolved on the Station from a reference | [Delivery: AI assistance](../architecture/pipelines/delivery.md#ai-assistance) | Planned |
| The AI step key never enters the step container | Kept | [Delivery: AI assistance](../architecture/pipelines/delivery.md#ai-assistance) | Planned |
| List configured models the caller may use with limits and use, never endpoints or keys | Kept | [Delivery: AI assistance](../architecture/pipelines/delivery.md#ai-assistance) | Planned |
| Two model provider kinds: a hosted API and a compatible local server with no key | Kept | [Delivery: AI assistance](../architecture/pipelines/delivery.md#ai-assistance) | Planned |
| AI usage budgets per Project, model and day, with calls per Flight and tokens per day, recorded per provider with calls, tokens and cost | Improved: a budget refuses further calls when spent | [Delivery: AI assistance](../architecture/pipelines/delivery.md#ai-assistance) | Planned |
| Models trained on the platform's own data and run locally | Kept | [Delivery: AI assistance](../architecture/pipelines/delivery.md#ai-assistance) | Planned |
| AI per-call ledger with immutable model versions and eval results | Kept | [Delivery: AI assistance](../architecture/pipelines/delivery.md#ai-assistance) | Planned |
| Agent-based CI that boots its own automation under lease, with MCP and autonomy levels with a kill switch | Kept | [Delivery: AI assistance](../architecture/pipelines/delivery.md#ai-assistance) | Planned |
| AI model gateway with provider choice and usage limits | Kept | [Delivery: AI assistance](../architecture/pipelines/delivery.md#ai-assistance) | Planned |
| Tracker connections with a planner agent, with server-enforced refusals for agents | Kept | [Delivery: AI assistance](../architecture/pipelines/delivery.md#ai-assistance) | Planned |

## Git hosting

### Repositories

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Git hosting that matches major hosts for repositories, pull requests and CI | Kept | [Git hosting: Repositories](../architecture/git/index.md#repositories) | Planned |
| A repository records visibility, archived flag, default branch, clone addresses, whether forks are allowed, template flag, mirror flag, home, and fork or template lineage with fork point, who forked and when | Kept | [Git hosting: Repositories](../architecture/git/index.md#repositories) | Planned |
| Create a repository with owner, name, visibility and default branch | Improved: any permitted person creates; template and README start offered in the dialog | [Git hosting: Repositories](../architecture/git/index.md#repositories) | Planned |
| Read one repository or list every repository a person may read | Kept | [Git hosting: Repositories](../architecture/git/index.md#repositories) | Planned |
| Rich repository list with last Flight, open pull requests, last change, status and Project column | Kept | [Git hosting: Repositories](../architecture/git/index.md#repositories) | Planned |
| List tabs All, Mine, Starred, Last visited, Unassigned, plus filters, sorts and paging kept in the address, refreshed on a timer | Kept | [Git hosting: Repositories](../architecture/git/index.md#repositories) | Planned |
| Repository frame with name, Project tag, hosted-on line, mirror and archived marks, and a tab bar with counts | Kept | [Git hosting: Repositories](../architecture/git/index.md#repositories) | Planned |
| Frame actions: star, run a pipeline, clone dialog with HTTPS and SSH tabs and copy, cut a release | Kept | [Git hosting: Repositories](../architecture/git/index.md#repositories) | Planned |
| Overview cards: README, About, Latest Flight, Security, Tests and coverage, Deploys, Releases, open pull requests, Activity, Contributors, Dependencies | Kept | [Git hosting: Repositories](../architecture/git/index.md#repositories) | Planned |
| Overview card that offers a pipeline to a repository that has none | Kept | [Git hosting: Repositories](../architecture/git/index.md#repositories) | Planned |
| Home card counting hosted repositories without a pipeline, with add a pipeline and browse the code | Kept | [Git hosting: Repositories](../architecture/git/index.md#repositories) | Planned |
| Repository description, topics, avatar and website shown in the header | Improved: added description, topics, avatar and website | [Git hosting: Repositories](../architecture/git/index.md#repositories) | Planned |
| Language bar showing the top language shares | Kept | [Git hosting: Repositories](../architecture/git/index.md#repositories) | Planned |
| Contributors over the last 90 days, computed in the background with pending, done and failed states and a retry | Kept | [Git hosting: Repositories](../architecture/git/index.md#repositories) | Planned |
| Activity feed per repository and per owner, covering only repositories the caller may read and never naming unreadable ones | Improved: the owner feed gets a page | [Git hosting: Repositories](../architecture/git/index.md#repositories) | Planned |
| Star a repository, with favorites kept per person and applied at once in the page | Kept | [Git hosting: Repositories](../architecture/git/index.md#repositories) | Planned |
| Rename a repository with old-address redirects for Git, web and API until another repository takes the path | Kept | [Git hosting: Repositories](../architecture/git/index.md#repositories) | Planned |
| Old-address notice printed to a Git client that clones a renamed repository | Kept | [Git hosting: Repositories](../architecture/git/index.md#repositories) | Planned |
| Transfer a repository to another owner after typing the full path to confirm | Kept | [Git hosting: Repositories](../architecture/git/index.md#repositories) | Planned |
| Visibility private, internal or public, with anonymous read of public repositories | Kept | [Git hosting: Repositories](../architecture/git/index.md#repositories) | Planned |
| Change the default branch by choosing from existing branches | Improved: the default branch can never be deleted by a push | [Git hosting: Repositories](../architecture/git/index.md#repositories) | Planned |
| Archive and unarchive a repository so it is read-only and refuses pushes | Kept | [Git hosting: Repositories](../architecture/git/index.md#repositories) | Planned |
| Delete a repository to a trash with a purge time | Kept | [Git hosting: Repositories](../architecture/git/index.md#repositories) | Planned |
| Trash page to restore under a new name or purge for good after typing the path | Improved: restore checks the destination rights and cannot race a purge | [Git hosting: Repositories](../architecture/git/index.md#repositories) | Planned |
| Trash retention period, with purge that can restart at any point | Improved: retention is a visible setting | [Git hosting: Repositories](../architecture/git/index.md#repositories) | Planned |
| Typed-path confirmations for archive, delete, transfer and purge, and confirmation prompts for other destructive actions | Kept | [Git hosting: Repositories](../architecture/git/index.md#repositories) | Planned |
| Assign a repository to a Project folder, with a preview of what moving changes, assignment rules and organize proposals | Kept | [Git hosting: Repositories](../architecture/git/index.md#repositories) | Planned |
| Folder pages that list a Project's repositories, with add and assign, and creating a Project from a hosted repository that has no pipeline | Kept | [Git hosting: Repositories](../architecture/git/index.md#repositories) | Planned |
| Per-Organization cap on the number of repositories | Improved: a visible setting per Organization | [Git hosting: Repositories](../architecture/git/index.md#repositories) | Planned |
| Global caps on repository size, repositories per owner and creations per minute | Improved: visible settings, plus a size quota per repository | [Git hosting: Repositories](../architecture/git/index.md#repositories) | Planned |
| Repository inspections: start a scan Flight now and list the latest scans | Kept | [Git hosting: Repositories](../architecture/git/index.md#repositories) | Planned |
| Mark a repository as a template and generate a new repository from it | Improved: a page and a README start for new repositories | [Git hosting: Repositories](../architecture/git/index.md#repositories) | Planned |
| Repository settings grouped into sections: general, danger zone, branch rules, merging, owners, pipelines, environments, secrets, scanning, hooks, access, mirroring, imported history, Project | Kept | [Git hosting: Repositories](../architecture/git/index.md#repositories) | Planned |
| Old settings addresses that open the matching settings section | Replaced by one clean settings address scheme with no legacy aliases | [Git hosting: Repositories](../architecture/git/index.md#repositories) | Planned |
| Older stub pages for repository reviews and files marked coming soon | Replaced by real Git hosting pages built once, with no placeholder pages | [Git hosting: Repositories](../architecture/git/index.md#repositories) | Planned |
| Setup guide steps that turn on Git hosting and bring in repositories | Kept | [Git hosting: Repositories](../architecture/git/index.md#repositories) | Planned |
| In-app guide entries for the list, import, trash, settings, inbox, keys and connections pages, and learn-more links on repository pages | Improved: every Git page has a guide entry and a learn-more link | [Git hosting: Repositories](../architecture/git/index.md#repositories) | Planned |
| Documentation pages for pull requests, browsing, editing, searching, forks, SSH, write-back, machine credentials, renaming, policies, trash, verified commits, webhooks, notices | Kept | [Git hosting: Repositories](../architecture/git/index.md#repositories) | Planned |
| Documentation for mirrors, protected tags, code owners and import | Improved: added pages for each | [Git hosting: Repositories](../architecture/git/index.md#repositories) | Planned |
| Command palette and global search over repositories, pull requests, people, folders, Flights and documentation, with go-to for every tab | Kept | [Git hosting: Repositories](../architecture/git/index.md#repositories) | Planned |
| Shortcuts dialog and a key that jumps to a filter, with single-key shortcuts that can be turned off | Kept | [Git hosting: Repositories](../architecture/git/index.md#repositories) | Planned |

### Storage

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Refs and the pack list in the database, immutable packs in blob storage, a disposable cache on each server | Improved: refs in PostgreSQL, packs in S3-compatible blob storage, no shared disk | [Git hosting: Storage](../architecture/git/index.md#storage) | Planned |
| Pack bytes held as stored objects, not rows in the database | Kept | [Blob storage](../concepts/blob.md) | Building |
| Store marker that refuses to host on the wrong blob store | Kept | [Git hosting: Storage](../architecture/git/index.md#storage) | Planned |
| Pack states pending, live, retired and orphan, with collection of leftover packs after a delay | Kept | [Git hosting: Storage](../architecture/git/index.md#storage) | Planned |
| Housekeeping rounds: repack when live packs pile up, collect retired packs, verify packs with a consistency check | Kept | [Git hosting: Storage](../architecture/git/index.md#storage) | Planned |
| Maintenance lease so one server maintains a repository at a time | Kept | [Git hosting: Storage](../architecture/git/index.md#storage) | Planned |
| Maintenance driven by a dirty set instead of scanning every repository | Improved: added | [Git hosting: Storage](../architecture/git/index.md#storage) | Planned |
| Git cache with a size cap and eviction of least recently used entries, never deleting a lock it holds | Improved: every server cache is bounded by a visible setting | [Git hosting: Storage](../architecture/git/index.md#storage) | Planned |
| Bitmaps and commit-graph files for large repositories | Improved: added, so fetches of large repositories stay cheap | [Git hosting: Storage](../architecture/git/index.md#storage) | Planned |
| Home servers per repository, a site cache and cross-region replication | Improved: added | [Git hosting: Storage](../architecture/git/index.md#storage) | Planned |
| Streaming of large pushes without holding them whole in memory | Improved: added | [Git hosting: Storage](../architecture/git/index.md#storage) | Planned |
| Hosting settings: archive size cap, trash retention, stale-branch age | Improved: all visible settings with a page | [Git hosting: Storage](../architecture/git/index.md#storage) | Planned |
| Git hosting configuration form with public URL, default owner, size caps, rate limits, concurrency, cache, maintenance interval and SSH settings | Kept | [Git hosting: Storage](../architecture/git/index.md#storage) | Planned |

### Push path

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Smart push over HTTPS and SSH that connects, authenticates, authorizes and admits a push | Kept | [Git hosting: Push path](../architecture/git/index.md#push-path) | Planned |
| Same answer for a missing and a private repository, so existence does not leak | Kept | [Git hosting: Push path](../architecture/git/index.md#push-path) | Planned |
| Pushes refused for archived repositories, mirrors, read-only keys and Flight credentials | Kept | [Git hosting: Push path](../architecture/git/index.md#push-path) | Planned |
| Commit authors mapped from verified addresses only, kept separate from committers, with an unmapped author holding a regulated-data Clearance | Kept | [Git hosting: Push path](../architecture/git/index.md#push-path) | Planned |
| Concurrency slots with a fair share per caller, a wait limit and a retry hint | Improved: limits are visible settings | [Git hosting: Push path](../architecture/git/index.md#push-path) | Planned |
| Timeouts and size limits on advertisement, idle time, total time, push size and fetch body | Improved: every limit is a visible setting | [Git hosting: Push path](../architecture/git/index.md#push-path) | Planned |
| Per-push pack size and repository size caps checked before the pack is stored | Kept | [Git hosting: Push path](../architecture/git/index.md#push-path) | Planned |
| Large push cap, shown to the person who pushes | Improved: visible setting | [Git hosting: Push path](../architecture/git/index.md#push-path) | Planned |
| Limits on push size, file type and path rules | Improved: added, as visible per-repository settings | [Git hosting: Push path](../architecture/git/index.md#push-path) | Planned |
| One policy decision per push covering every ref update, reading changed files from the quarantine | Kept | [Git hosting: Push path](../architecture/git/index.md#push-path) | Planned |
| A push is refused when the policy or its rules cannot be read | Kept | [Git hosting: Push path](../architecture/git/index.md#push-path) | Planned |
| Every server-side write, including fork sync, passes the push policy | Improved: one policy path for every write | [Git hosting: Push path](../architecture/git/index.md#push-path) | Planned |
| A push that updates several refs commits all of them or none, never some | Improved: every push is one transaction, atomic or not | [Entry ledger](../concepts/ledger.md) | Building |
| Per-ref compare-and-swap with a ref log and tombstones | Improved: added | [Entry ledger](../concepts/ledger.md) | Building |
| A push that loses a race changes nothing and reports it, and an unknown outcome is reported as such | Kept | [Git hosting: Push path](../architecture/git/index.md#push-path) | Planned |
| Notice lines after a push with the address to open a pull request | Kept | [Git hosting: Push path](../architecture/git/index.md#push-path) | Planned |
| Push options accepted from the client, limited in count | Kept | [Git hosting: Push path](../architecture/git/index.md#push-path) | Planned |
| Audit entry for every push with result, refs, actor, address and credential note | Kept | [Audit trail](../concepts/audit-trail.md) | Building |
| Audit of refused reads | Improved: read audit added | [Audit trail](../concepts/audit-trail.md) | Building |
| After-commit work: tell push mirrors, send webhooks, update pull request heads and revisions, link work items from commit messages | Kept | [Git hosting: Push path](../architecture/git/index.md#push-path) | Planned |
| Push consequences such as starting Flights survive a restart | Improved: durable follow-up | [Git hosting: Push path](../architecture/git/index.md#push-path) | Planned |
| Merges, auto-merge and web edits run the same after-commit work as pushes | Kept | [Git hosting: Push path](../architecture/git/index.md#push-path) | Planned |
| Software graph refreshed after a push to the default branch | Kept | [Git hosting: Push path](../architecture/git/index.md#push-path) | Planned |
| A push wakes the pipelines that watch the repository so a Flight starts at once | Replaced by direct trigger events, with no polling loop | [Git hosting: Push path](../architecture/git/index.md#push-path) | Planned |
| Git operation metrics for count, duration and bytes | Improved: emitted for SSH as well as HTTPS | [Git hosting: Push path](../architecture/git/index.md#push-path) | Planned |

### Ref rules

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Force push to a branch | Improved: refused by default, allowed only by an explicit rule | [Git hosting: Ref rules](../architecture/git/index.md#ref-rules) | Planned |
| Delete the default branch by pushing | Improved: refused always, whatever rules exist | [Git hosting: Ref rules](../architecture/git/index.md#ref-rules) | Planned |
| Pipeline and deploy credentials pushing to branches and tags | Improved: judged by the same rules as people, with no bypass of protection or verified-only | [Git hosting: Ref rules](../architecture/git/index.md#ref-rules) | Planned |
| Pushes to ref namespaces outside branches and tags, such as notes or arbitrary names | Improved: a closed list of namespaces; anything else is refused | [Git hosting: Ref rules](../architecture/git/index.md#ref-rules) | Planned |
| Moving or deleting a tag | Improved: tags are immutable by default | [Git hosting: Ref rules](../architecture/git/index.md#ref-rules) | Planned |
| Reserved refs for pull requests and imports that only the server writes | Kept | [Git hosting: Ref rules](../architecture/git/index.md#ref-rules) | Planned |
| Repository head always follows the repository's chosen default branch | Improved: the stored head matches the default branch | [Git hosting: Ref rules](../architecture/git/index.md#ref-rules) | Planned |
| Server-made moves (auto-merge, queue, web edits, branch create and delete, suggestion apply) judged by the same rules as pushes | Kept | [Git hosting: Ref rules](../architecture/git/index.md#ref-rules) | Planned |
| Update branch, conflict resolution and suggestion apply honor the verified-only rule | Improved: no server-made move skips signing rules | [Git hosting: Ref rules](../architecture/git/index.md#ref-rules) | Planned |
| Requirements proposal writes a branch | Improved: judged by the same ref rules | [Git hosting: Ref rules](../architecture/git/index.md#ref-rules) | Planned |
| Pipelines create tags only where a protected-tag rule names them | Kept | [Git hosting: Ref rules](../architecture/git/index.md#ref-rules) | Planned |

### Branch and tag protection

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Protected branch patterns with no deletion and direct push by repository administrators only | Improved: protection can be on by default for the default branch | [Git hosting: Branch and tag protection](../architecture/git/index.md#branch-and-tag-protection) | Planned |
| Merge rules per branch pattern: approval count and role, required checks, checks by path, up to date, resolved threads, no self approval, owner approval, administrator bypass, with an editor page | Improved: rules have bypass lists, Organization rules and an evaluate-only mode | [Git hosting: Branch and tag protection](../architecture/git/index.md#branch-and-tag-protection) | Planned |
| More merge rules: latest push approved by another person, dismiss stale approvals, merge queue, signed commits, verified push | Kept | [Git hosting: Branch and tag protection](../architecture/git/index.md#branch-and-tag-protection) | Planned |
| Protected branch rules with required checks and a writer list that lets pipeline identities write protected branches for GitOps | Improved: allowed only by an explicit bypass entry; same rules as people otherwise | [Git hosting: Branch and tag protection](../architecture/git/index.md#branch-and-tag-protection) | Planned |
| A writer rule on an unprotected branch warns instead of silently admitting nothing | Improved: warning | [Git hosting: Branch and tag protection](../architecture/git/index.md#branch-and-tag-protection) | Planned |
| Pipeline writer rules limiting a deploy credential to Project, branch and file globs | Improved: a page, not only API and CLI | [Git hosting: Branch and tag protection](../architecture/git/index.md#branch-and-tag-protection) | Planned |
| Protected tags per pattern with create role, change role and pipelines allowed to create or change | Improved: tags are immutable by default and pipeline tokens are judged by the same rules as people | [Git hosting: Branch and tag protection](../architecture/git/index.md#branch-and-tag-protection) | Planned |
| Protection rules fail closed when they cannot be read | Kept | [Git hosting: Branch and tag protection](../architecture/git/index.md#branch-and-tag-protection) | Planned |
| Organization-wide rulesets with an evaluate mode and bypass lists | Improved: added | [Git hosting: Branch and tag protection](../architecture/git/index.md#branch-and-tag-protection) | Planned |
| Per-person allow lists, protected file paths, and a rule that the author matches the pusher | Improved: added | [Git hosting: Branch and tag protection](../architecture/git/index.md#branch-and-tag-protection) | Planned |
| Branch rules kept in a reviewed file in Git | Improved: added | [Git hosting: Branch and tag protection](../architecture/git/index.md#branch-and-tag-protection) | Planned |

### Signed commits

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| People register signing keys of SSH or OpenPGP kind, by purpose (fingerprint, expiry, add, revoke, delete) so commits and tags show as verified, and later commits show a revoked key | Kept | [Git hosting: Signed commits](../architecture/git/index.md#signed-commits) | Planned |
| Weak key types are refused when adding signing keys | Improved: same key-strength rules as SSH access keys | [Git hosting: Signed commits](../architecture/git/index.md#signed-commits) | Planned |
| The installation holds its own sealed signing key that signs platform-made commits, tags, merge commits and web edits, published at a well-known address | Improved: one key per Organization | [Git hosting: Signed commits](../architecture/git/index.md#signed-commits) | Planned |
| Verified signature results are cached per object | Kept | [Git hosting: Signed commits](../architecture/git/index.md#signed-commits) | Planned |
| Signature verification with badges on commit lists, commit page and pull request commits, with a click-to-explain popover | Kept | [Git hosting: Signed commits](../architecture/git/index.md#signed-commits) | Planned |
| Signing keys and verification walled per Organization | Improved: walled per Organization | [Organizations and isolation](../concepts/tenancy.md) | Built |
| Verified-only push that refuses unverified commits even from administrators | Kept | [Git hosting: Signed commits](../architecture/git/index.md#signed-commits) | Planned |
| Verified-only rule on web edits so an edit is never silently unsigned | Improved: web edits are signed or refused | [Git hosting: Signed commits](../architecture/git/index.md#signed-commits) | Planned |

### Forks

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Fork a repository, list forks, see status and sync a fork | Kept | [Git hosting: Forks](../architecture/git/index.md#forks) | Planned |
| Fork settings per owner and per repository | Improved: a settings page | [Git hosting: Forks](../architecture/git/index.md#forks) | Planned |
| Fork pull request gate: restricted Flight with the default branch pipeline and approval for a first-time contributor | Kept | [Git hosting: Forks](../architecture/git/index.md#forks) | Planned |
| Let the pipeline of a fork's pull request run for its current head when its author has none merged; the Flight stays restricted with no secrets and no Launches | Kept | [Git hosting: Forks](../architecture/git/index.md#forks) | Planned |
| Maintainer edits on a fork pull request and approving a fork Flight | Improved: a page, not only API | [Git hosting: Forks](../architecture/git/index.md#forks) | Planned |
| Opening a pull request from a fork without revealing whether a private repository exists | Improved: no existence leak | [Git hosting: Forks](../architecture/git/index.md#forks) | Planned |

## Pull requests and review

### Pull requests

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Create a pull request with a live compare, title from a single commit, Markdown body with preview, template and draft box | Kept | [Pull requests and review: Pull requests](../architecture/git/review.md#pull-requests) | Planned |
| A pull request starts with a description template read from the target branch, falling back to a default, and served to the create form | Kept | [Pull requests and review: Pull requests](../architecture/git/review.md#pull-requests) | Planned |
| Open a pull request from the terminal with push options for create, title and target | Kept | [Pull requests and review: Pull requests](../architecture/git/review.md#pull-requests) | Planned |
| Pull request created by web, API, push option, fork route, deploy write-back or dependency-update bot | Kept | [Pull requests and review: Pull requests](../architecture/git/review.md#pull-requests) | Planned |
| Pull request list with Open, Merged, Closed, Waiting on me and Mine, label filter, mergeability chip, checks line and reviewers | Improved: adds search, author filter and paging | [Pull requests and review: Pull requests](../architecture/git/review.md#pull-requests) | Planned |
| Pull request view with header, reverts link, lifecycle line, Conversation, Commits and Files tabs | Kept | [Pull requests and review: Pull requests](../architecture/git/review.md#pull-requests) | Planned |
| Pull request states open, merged and closed, with draft as a flag and cached mergeability | Kept | [Pull requests and review: Pull requests](../architecture/git/review.md#pull-requests) | Planned |
| Edit title and body, close and reopen, mark draft or ready | Improved: title and body edit on the page, applied all or nothing | [Pull requests and review: Pull requests](../architecture/git/review.md#pull-requests) | Planned |
| Labels, assignees, reviewers and reviewer groups on a pull request | Improved: adds a label catalog | [Pull requests and review: Pull requests](../architecture/git/review.md#pull-requests) | Planned |
| Revisions: one per push to the head, with forced marks and a changes-since-revision view | Kept | [Pull requests and review: Pull requests](../architecture/git/review.md#pull-requests) | Planned |
| Server refs for each pull request head and revision, with a fetch command shown | Kept | [Pull requests and review: Pull requests](../architecture/git/review.md#pull-requests) | Planned |
| Pull request Flights read pull heads from the platform's own storage | Improved: pull heads are always current, never read from a stale mirror | [Pull requests and review: Pull requests](../architecture/git/review.md#pull-requests) | Planned |
| Pull request page shows the pull request row on its Flights and marks older Flights of the same pull request superseded | Kept | [Pipelines: Flight lifecycle](../architecture/pipelines/index.md#flight-lifecycle) | Planned |
| Preview environments for a pull request | Improved: added | [Pull requests and review: Pull requests](../architecture/git/review.md#pull-requests) | Planned |

### Review

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Comments and threads with reply, resolve and reopen, outdated marks, and deleted comments shown as deleted | Improved: edit and delete on the page | [Pull requests and review: Review](../architecture/git/review.md#review) | Planned |
| Multi-line comment ranges and batched pending reviews | Improved: both available on the page | [Pull requests and review: Review](../architecture/git/review.md#review) | Planned |
| Reactions, pinning and edit history on comments | Improved: added | [Pull requests and review: Review](../architecture/git/review.md#review) | Planned |
| Suggestions applied as a single commit | Kept | [Pull requests and review: Review](../architecture/git/review.md#review) | Planned |
| Batch apply of several suggestions in one commit | Improved: a page control, not only API | [Pull requests and review: Review](../architecture/git/review.md#review) | Planned |
| Reviews of approve, request changes or comment, marked when made on an older version | Kept | [Pull requests and review: Review](../architecture/git/review.md#review) | Planned |
| Dismiss a review with a reason | Improved: a page control, not only API | [Pull requests and review: Review](../architecture/git/review.md#review) | Planned |
| Viewed marks per person, file and revision, reset when the file changes | Kept | [Pull requests and review: Review](../architecture/git/review.md#review) | Planned |
| Files view with unified and split diff, large files held back with load anyway, owner chips, first files open | Kept | [Pull requests and review: Review](../architecture/git/review.md#review) | Planned |
| Review keyboard shortcuts for next and previous file, viewed mark and a help list | Kept | [Pull requests and review: Review](../architecture/git/review.md#review) | Planned |
| Automatic reviewer assignment by owners, round robin or least loaded | Kept | [Pull requests and review: Review](../architecture/git/review.md#review) | Planned |
| Review nudges, suggested reviewers and an AI review and summary | Improved: added | [Pull requests and review: Review](../architecture/git/review.md#review) | Planned |
| Findings shown on the diff and one summary comment from a Flight | Improved: added | [Pull requests and review: Review](../architecture/git/review.md#review) | Planned |

### Owners files

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Owners file read at the base commit, with owners per file and an owner-approval rule | Improved: one owners file name everywhere, and the help and links name it | [Pull requests and review: Owners files](../architecture/git/review.md#owners-files) | Planned |
| Repository settings help for the owners file | Improved: names the real file and links to it | [Pull requests and review: Owners files](../architecture/git/review.md#owners-files) | Planned |
| Owner approval computed over the complete change list, never skipped for size, and a truncated comparison refuses rather than passes | Improved: truncation can never skip an owner | [Pull requests and review: Owners files](../architecture/git/review.md#owners-files) | Planned |
| Owners file linter and owners lookup for a pull request | Improved: a page, not only API | [Pull requests and review: Owners files](../architecture/git/review.md#owners-files) | Planned |

### Required checks

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Pull request checks showing Flight results for the head commit in the Flight page's words, with policy verdict, deployments, annotations, preview addresses, merge-queue test Flights and a progress rail | Kept | [Pull requests and review: Required checks](../architecture/git/review.md#required-checks) | Planned |
| A pull request links to its Flights by head commit so checks show for the head they ran against | Kept | [Pull requests and review: Required checks](../architecture/git/review.md#required-checks) | Planned |
| Required-check verdict for every commit with per-step statuses and a stable gate identity | Kept | [Pull requests and review: Required checks](../architecture/git/review.md#required-checks) | Planned |
| Flights counted as checks, newest per Project and pipeline, named by pipeline and step, with allowed failure counted as passed | Improved: walled per Organization and found by direct lookup | [Pull requests and review: Required checks](../architecture/git/review.md#required-checks) | Planned |
| Required check matching by exact name, bare step name or loop base, with the worst status winning | Kept | [Pull requests and review: Required checks](../architecture/git/review.md#required-checks) | Planned |
| A required check skipped by path filters counts as satisfied, through covered-commit records | Kept | [Pull requests and review: Required checks](../architecture/git/review.md#required-checks) | Planned |
| Required results from outside tools, through an inbound status API that counts as required checks | Improved: inbound status API added | [Pull requests and review: Required checks](../architecture/git/review.md#required-checks) | Planned |
| Checks view per Flight with tests, coverage, new findings, policy and deployments, visible only to readers of the Project | Kept | [Pull requests and review: Required checks](../architecture/git/review.md#required-checks) | Planned |
| Downstream verification of a library's dependents and linked change across repositories before merge | Improved: added | [Pull requests and review: Required checks](../architecture/git/review.md#required-checks) | Planned |

### Merging

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Merge readiness with each blocker stated in a sentence: draft, state, conflicts, checking, behind, approvals, changes requested, checks, threads, method | Improved: a rule that cannot be read blocks the merge, never unprotects it | [Pull requests and review: Merging](../architecture/git/review.md#merging) | Planned |
| Merge methods merge commit, squash and rebase, with an allowed set, a default and delete-branch-after-merge | Kept | [Pull requests and review: Merging](../architecture/git/review.md#merging) | Planned |
| Merge-only-when-the-branch-can-move-forward method and a mark for work merged by hand | Improved: added | [Pull requests and review: Merging](../architecture/git/review.md#merging) | Planned |
| Merge and squash message templates | Improved: editable on the page | [Pull requests and review: Merging](../architecture/git/review.md#merging) | Planned |
| Author trailers copied into the merge commit | Improved: copied only from the pull request authors, visibly | [Pull requests and review: Merging](../architecture/git/review.md#merging) | Planned |
| Deployment and Flight trailers in a merge commit come only from the platform, never from the pull request body | Improved: trailers cannot be forged | [Pull requests and review: Merging](../architecture/git/review.md#merging) | Planned |
| Merge needs an expected head so a changed branch is not merged by mistake | Kept | [Pull requests and review: Merging](../architecture/git/review.md#merging) | Planned |
| Administrator bypass that merges past the rules with a recorded reason | Kept | [Pull requests and review: Merging](../architecture/git/review.md#merging) | Planned |
| Gates of the pull request stand in for branch protection when landing, with every other rule still applied | Kept | [Pull requests and review: Merging](../architecture/git/review.md#merging) | Planned |
| Auto-merge when the rules pass, with a sweep that merges with the chosen method | Kept | [Pull requests and review: Merging](../architecture/git/review.md#merging) | Planned |
| Update branch by merging the base into the head | Kept | [Pull requests and review: Merging](../architecture/git/review.md#merging) | Planned |
| Conflicts view and conflict resolution in the web | Improved: a page, not only API | [Pull requests and review: Merging](../architecture/git/review.md#merging) | Planned |
| Revert a merged pull request by opening a new linked pull request | Kept | [Pull requests and review: Merging](../architecture/git/review.md#merging) | Planned |
| Cherry-pick and single-commit revert from the web | Improved: added | [Pull requests and review: Merging](../architecture/git/review.md#merging) | Planned |

### Merge queue

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Merge queue tests the updated head or real merged result with the real pipeline, records Flights against the queued head and reports to the pull request as checks | Kept | [Pull requests and review: Merge queue](../architecture/git/review.md#merge-queue) | Planned |
| Merge queue with priority, one entry at a time: update the branch, wait for checks, merge, with removal reasons | Kept | [Pull requests and review: Merge queue](../architecture/git/review.md#merge-queue) | Planned |
| A merge queue entry records pull request, head, tested commit, merge method, priority, queued by, state and the Flights testing it, and is removed when merged or dequeued | Kept | [Pull requests and review: Merge queue](../architecture/git/review.md#merge-queue) | Planned |
| Merge queue batches and speculative trains | Improved: added | [Pull requests and review: Merge queue](../architecture/git/review.md#merge-queue) | Planned |
| Speculative batches that bisect a failure | Kept | [Pull requests and review: Merge queue](../architecture/git/review.md#merge-queue) | Planned |
| Merge-queue lock that is correct with several servers | Improved: the lock lives in the database, not one server's memory | [Pull requests and review: Merge queue](../architecture/git/review.md#merge-queue) | Planned |
| Queue strip on the pull request page | Kept | [Pull requests and review: Merge queue](../architecture/git/review.md#merge-queue) | Planned |

### Stacked pull requests

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Dependent branches reviewed and merged in order, and stacked pull requests | Improved: added as stacked pull requests | [Pull requests and review: Stacked pull requests](../architecture/git/review.md#stacked-pull-requests) | Planned |

### Inbox and notifications

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Inbox of notifications newest first, filtered by unread and kind with paging, with Open, Unread, Done and All views, mark read, mark all read and mark done, and a top-bar count refreshed on a timer | Kept | [Pull requests and review: Inbox and notifications](../architecture/git/review.md#inbox-and-notifications) | Planned |
| Pull request inbox of open pull requests waiting on the caller: review asked of them or their groups, changes asked on their own, theirs removed from a merge queue | Kept | [Pull requests and review: Inbox and notifications](../architecture/git/review.md#inbox-and-notifications) | Planned |
| A person's notices record kind, repository, link, actor and read, done and mail states (queued, digest, sent, skipped), with repeats stopped by a dedupe key | Kept | [Pull requests and review: Inbox and notifications](../architecture/git/review.md#inbox-and-notifications) | Planned |
| Notices for review asked or given, merged, closed and removed from the queue | Kept | [Pull requests and review: Inbox and notifications](../architecture/git/review.md#inbox-and-notifications) | Planned |
| Notification settings: channel per kind, watch levels per repository or Project, quiet hours, daily digest and mail test | Kept | [Pull requests and review: Inbox and notifications](../architecture/git/review.md#inbox-and-notifications) | Planned |
| Chat-format notifications for repository events | Improved: added through chat channels | [Pull requests and review: Inbox and notifications](../architecture/git/review.md#inbox-and-notifications) | Planned |
| Open pull requests Home widget with sizes and a repository filter | Kept | [Pull requests and review: Inbox and notifications](../architecture/git/review.md#inbox-and-notifications) | Planned |
| Home widgets for needs, clearances, launches, metrics, finished and running Flights with repository filters, and note and pinned widgets | Kept | [Pull requests and review: Inbox and notifications](../architecture/git/review.md#inbox-and-notifications) | Planned |
| My Projects widget with a link to repositories not in a Project | Kept | [Pull requests and review: Inbox and notifications](../architecture/git/review.md#inbox-and-notifications) | Planned |
| Events page listing pushes, pull requests and webhook calls | Kept | [Pull requests and review: Inbox and notifications](../architecture/git/review.md#inbox-and-notifications) | Planned |

### Work items and releases

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Work item code table with branch, commit and pull request links, and closing the item when a pull request merges | Kept | [Pull requests and review: Work items and releases](../architecture/git/review.md#work-items-and-releases) | Planned |
| Work items linked from commit messages on push | Kept | [Pull requests and review: Work items and releases](../architecture/git/review.md#work-items-and-releases) | Planned |
| Show where a work item's merged change is running per environment from real Launches | Kept | [Pull requests and review: Work items and releases](../architecture/git/review.md#work-items-and-releases) | Planned |
| Create a branch from a work item and suggest a branch name | Improved: a page control, not only API | [Pull requests and review: Work items and releases](../architecture/git/review.md#work-items-and-releases) | Planned |
| Cut a release from a repository | Improved: a repository with no pipeline can still have a release | [Pull requests and review: Work items and releases](../architecture/git/review.md#work-items-and-releases) | Planned |
| Public releases and downloads | Kept | [Pull requests and review: Work items and releases](../architecture/git/review.md#work-items-and-releases) | Planned |
| Discussions and snippets | Improved: added | [Pull requests and review: Work items and releases](../architecture/git/review.md#work-items-and-releases) | Planned |

## Git access and integration

### Clone protocols

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Smart HTTP for ref advertisement, fetch and push under a clone address | Kept | [Git access and integration: Clone protocols](../architecture/git/access.md#clone-protocols) | Planned |
| Browser visit to a clone address redirects to the repository page | Kept | [Git access and integration: Clone protocols](../architecture/git/access.md#clone-protocols) | Planned |
| Dumb HTTP refused | Kept | [Git access and integration: Clone protocols](../architecture/git/access.md#clone-protocols) | Planned |
| Protocol version 2 with the client header checked | Kept | [Git access and integration: Clone protocols](../architecture/git/access.md#clone-protocols) | Planned |
| Partial clone with object filters, also accepted by the hosted server | Kept | [Git access and integration: Clone protocols](../architecture/git/access.md#clone-protocols) | Planned |
| Shallow clone, deepen and unshallow, also accepted by the hosted server | Kept | [Git access and integration: Clone protocols](../architecture/git/access.md#clone-protocols) | Planned |
| Rules for which object ids a client may request, kept under version 2 | Improved: tested under protocol version 2 | [Git access and integration: Clone protocols](../architecture/git/access.md#clone-protocols) | Planned |
| Bundle URIs so large clones come from stored bundles | Improved: added | [Git access and integration: Clone protocols](../architecture/git/access.md#clone-protocols) | Planned |
| Archive over SSH | Improved: client input is capped | [Git access and integration: Clone protocols](../architecture/git/access.md#clone-protocols) | Planned |
| Built-in SSH server that runs only fetch, push and archive, with no shell, terminal, agent or forwarding, and a greeting for the test command | Kept | [Git access and integration: Clone protocols](../architecture/git/access.md#clone-protocols) | Planned |
| SSH server off until an address is configured | Kept | [Git access and integration: Clone protocols](../architecture/git/access.md#clone-protocols) | Planned |
| SSH uses modern algorithms only: hybrid post-quantum key exchange, elliptic curves, authenticated ciphers, SHA-2 MACs, no SHA-1 | Kept | [Git access and integration: Clone protocols](../architecture/git/access.md#clone-protocols) | Planned |
| SSH user name picks the Organization | Replaced by the Organization named in the clone address | [Git access and integration: Clone protocols](../architecture/git/access.md#clone-protocols) | Planned |
| SSH host keys with fingerprints shown on the keys page | Kept | [Git access and integration: Clone protocols](../architecture/git/access.md#clone-protocols) | Planned |
| SSH connection limits: total, per address, authentication tries, bans after failures, grace, idle and longest session | Improved: every limit is a visible setting | [Git access and integration: Clone protocols](../architecture/git/access.md#clone-protocols) | Planned |
| Hosted shared SSH address and SSH on the standard port | Improved: added when hosted customers arrive | [Git access and integration: Clone protocols](../architecture/git/access.md#clone-protocols) | Planned |
| HTTPS credentials as Basic password, Basic user with empty password, and Bearer | Kept | [Git access and integration: Clone protocols](../architecture/git/access.md#clone-protocols) | Planned |
| Credentials in the URL query refused | Kept | [Git access and integration: Clone protocols](../architecture/git/access.md#clone-protocols) | Planned |
| Basic credentials refused over plain HTTP unless loopback or explicitly allowed | Kept | [Git access and integration: Clone protocols](../architecture/git/access.md#clone-protocols) | Planned |
| Failed-credential limiter per source address that answers too many requests | Improved: trusts forwarded addresses only from configured proxies | [Git access and integration: Clone protocols](../architecture/git/access.md#clone-protocols) | Planned |
| Anonymous clone of public repositories, with a challenge for private and missing ones | Kept | [Git access and integration: Clone protocols](../architecture/git/access.md#clone-protocols) | Planned |
| A Git request with no credential when sign-in is turned off | Improved: sign-in cannot be turned off; no caller becomes the server actor | [Organizations and their people](../concepts/organization-people.md) | Building |

### Keys and tokens

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Personal SSH keys with optional expiry, fingerprint, last used time and place, and delete | Kept | [Git access and integration: Keys and tokens](../architecture/git/access.md#keys-and-tokens) | Planned |
| Key strength rules: weak RSA and obsolete key types refused | Kept | [Git access and integration: Keys and tokens](../architecture/git/access.md#keys-and-tokens) | Planned |
| Deploy keys per repository, read-only unless push is allowed | Improved: expiry on every deploy key | [Git access and integration: Keys and tokens](../architecture/git/access.md#keys-and-tokens) | Planned |
| SSH user certificates from a trusted authority, with principals mapped to people | Improved: works in every Organization | [Git access and integration: Keys and tokens](../architecture/git/access.md#keys-and-tokens) | Planned |
| Personal API tokens with mandatory expiry, role cap, Project patterns, repository list, read or write access and source address ranges, shown once, recording the last address used and who minted them | Improved: tokens are judged by the same rules as people and are shown with their scope | [Git access and integration: Keys and tokens](../architecture/git/access.md#keys-and-tokens) | Planned |
| Tokens created only from a browser session | Kept | [Git access and integration: Keys and tokens](../architecture/git/access.md#keys-and-tokens) | Planned |
| Repository-limited tokens bound by repository identity that lose a deleted repository | Kept | [Git access and integration: Keys and tokens](../architecture/git/access.md#keys-and-tokens) | Planned |
| Administrators list and revoke everyone's tokens and set token limits | Kept | [Git access and integration: Keys and tokens](../architecture/git/access.md#keys-and-tokens) | Planned |
| Repository credential: a repository administrator mints a read or write credential for that repository | Improved: names never collide or get cut short | [Git access and integration: Keys and tokens](../architecture/git/access.md#keys-and-tokens) | Planned |
| A Flight gets a run token for a repository only when whoever started it can read that repository | Improved: run tokens judged by the same rules as people | [Git access and integration: Keys and tokens](../architecture/git/access.md#keys-and-tokens) | Planned |
| Short-lived read-only credential for one repository and one Flight, minted at claim time | Improved: the Station signs requests with its own key; no bearer credential is stored | [Git access and integration: Keys and tokens](../architecture/git/access.md#keys-and-tokens) | Planned |
| Short-lived deploy credential that pushes to the deployment branch and reads status | Improved: judged by the same rules as people and tied to the Station | [Git access and integration: Keys and tokens](../architecture/git/access.md#keys-and-tokens) | Planned |
| Credential kinds that reach Git: person token, limited token, repository credential, service account, agent, Flight, deploy, SSH key, deploy key, certificate | Kept | [Git access and integration: Keys and tokens](../architecture/git/access.md#keys-and-tokens) | Planned |
| Who can reach this repository: people with roles, deploy keys, limited tokens and mirrors | Improved: adds grant controls from the same page | [Git access and integration: Keys and tokens](../architecture/git/access.md#keys-and-tokens) | Planned |
| Keys-for-scripts page for tokens and an access hub for identity, groups and sign-in | Kept | [Git access and integration: Keys and tokens](../architecture/git/access.md#keys-and-tokens) | Planned |
| Store an API token from the command line by logging in to a server, with a credential helper and CLI browser sign-in for Git | Improved: added credential helper and browser sign-in for short-lived tokens | [Git access and integration: Keys and tokens](../architecture/git/access.md#keys-and-tokens) | Planned |
| A Git remote helper with its own address scheme | Kept | [Git access and integration: Keys and tokens](../architecture/git/access.md#keys-and-tokens) | Planned |
| OAuth applications, application installations and fine-grained scopes | Improved: added | [Git access and integration: Keys and tokens](../architecture/git/access.md#keys-and-tokens) | Planned |
| Passkeys, directory sign-in, single sign-on, provisioning, groups and collaborators for Git access | Improved: passkeys and one issuer, with the rest added | [Organizations and their people](../concepts/organization-people.md) | Building |

### Service accounts and agents

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Service accounts that can be created, updated, disabled and deleted, with their tokens removed on delete | Kept | [Git access and integration: Service accounts and agents](../architecture/git/access.md#service-accounts-and-agents) | Planned |
| Minting service-account tokens from a session or an administrator token | Kept | [Git access and integration: Service accounts and agents](../architecture/git/access.md#service-accounts-and-agents) | Planned |
| Agent credentials accepted for Git like other tokens | Improved: agents are principals with a stated expiry | [Git access and integration: Service accounts and agents](../architecture/git/access.md#service-accounts-and-agents) | Planned |
| Agent reviews: show what agents said and let an agent post a review | Kept | [Git access and integration: Service accounts and agents](../architecture/git/access.md#service-accounts-and-agents) | Planned |

### Webhooks

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Repository and owner webhooks with name, URL, secret shown once, event choice, active switch and active flag; turning one on clears its failure count and notice | Kept | [Git access and integration: Webhooks](../architecture/git/access.md#webhooks) | Planned |
| Owner-wide webhooks as for a repository: list, add, change, delete, test, list deliveries and redeliver across every repository of an owner | Kept | [Git access and integration: Webhooks](../architecture/git/access.md#webhooks) | Planned |
| Repository hooks page and owner hooks page | Kept | [Git access and integration: Webhooks](../architecture/git/access.md#webhooks) | Planned |
| Hook events for push, create, delete, repository, pull request (opened, edited, synchronize, closed, reopened, merged, ready, draft, review requested, auto-merge on and off), review, work item and ping | Kept | [Git access and integration: Webhooks](../architecture/git/access.md#webhooks) | Planned |
| Release, issue, status and fork events, and the list of changed files in pull request events | Improved: added | [Git access and integration: Webhooks](../architecture/git/access.md#webhooks) | Planned |
| Webhook signatures with a modern signature header | Improved: one modern signature; a payload is never sent unsigned | [Git access and integration: Webhooks](../architecture/git/access.md#webhooks) | Planned |
| Webhook secrets stored encrypted | Kept | [Encryption at rest](../concepts/encryption-at-rest.md) | Built |
| Delivery log with the newest deliveries, event, state, attempts, status, duration, error, response and request payload; redeliver one once and send a test ping with the state in words | Kept | [Git access and integration: Webhooks](../architecture/git/access.md#webhooks) | Planned |
| Outgoing webhook deliveries queued with attempts, next try, claim time, duration, response, error, test flag and a link to the delivery they redeliver, keeping the newest per hook | Kept | [Git access and integration: Webhooks](../architecture/git/access.md#webhooks) | Planned |
| Delivery workers with timeouts, retries with backoff, and disabling a hook after repeated failures with the reason shown and audited | Kept | [Job queue](../concepts/job-queue.md) | Built |
| Delivery that stops retrying unreadable payloads and leases work correctly | Improved: bad payloads fail once and are marked | [Job queue](../concepts/job-queue.md) | Built |
| Outbound webhooks with a delivery log, also at Organization level | Improved: signed webhooks and a cursor stream | [Git access and integration: Webhooks](../architecture/git/access.md#webhooks) | Planned |
| Webhook rate limits are counted per Organization and checked after the signature | Improved: counted per Organization | [Git access and integration: Webhooks](../architecture/git/access.md#webhooks) | Planned |
| Push payload shape accepted by common GitOps tools | Kept | [Git access and integration: Webhooks](../architecture/git/access.md#webhooks) | Planned |
| Inbound Git hook that triggers a poll, signed and de-duplicated | Replaced by signed inbound events that start Flights directly | [Git access and integration: Webhooks](../architecture/git/access.md#webhooks) | Planned |

### Mirroring

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Push and pull mirrors of hosted repositories run on an interval with direction, prune option, publish-releases option, failure count, last success and error, and a lease so one server runs each | Kept | [Git access and integration: Mirroring](../architecture/git/access.md#mirroring) | Planned |
| Pull mirror, at most one per repository, where the repository takes no pushes | Kept | [Git access and integration: Mirroring](../architecture/git/access.md#mirroring) | Planned |
| Pull mirror transport and object checks | Improved: HTTP only when allowed, and consistency checks ignore only what is needed | [Git access and integration: Mirroring](../architecture/git/access.md#mirroring) | Planned |
| Push mirrors that run soon after each push | Kept | [Git access and integration: Mirroring](../architecture/git/access.md#mirroring) | Planned |
| Mirror controls: interval, backoff, credential from an environment variable or file, prune, lag, sync now, pause, resume, remove | Kept | [Git access and integration: Mirroring](../architecture/git/access.md#mirroring) | Planned |
| Stop mirroring to promote a mirror to primary after a final sync | Kept | [Git access and integration: Mirroring](../architecture/git/access.md#mirroring) | Planned |
| Releases published to a mirror's outside host | Kept | [Git access and integration: Mirroring](../architecture/git/access.md#mirroring) | Planned |
| Egress guard with allow lists and pinned addresses for mirrors and adapters | Improved: allow by name works | [Git access and integration: Mirroring](../architecture/git/access.md#mirroring) | Planned |
| List of every mirror in the Organization | Improved: a page, not only API | [Git access and integration: Mirroring](../architecture/git/access.md#mirroring) | Planned |
| Mirror page under repository settings | Kept | [Git access and integration: Mirroring](../architecture/git/access.md#mirroring) | Planned |
| Mirror of a release branch behind required checks | Improved: added | [Git access and integration: Mirroring](../architecture/git/access.md#mirroring) | Planned |

### Connecting outside hosts

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Connections to outside Git hosts (cloud, self-managed and plain Git) with a capability matrix, test, webhook set-up and re-key | Kept | [Git access and integration: Connecting outside hosts](../architecture/git/access.md#connecting-outside-hosts) | Planned |
| Outside hosts stay the source of truth while Flights attach to their commits | Kept | [Git access and integration: Connecting outside hosts](../architecture/git/access.md#connecting-outside-hosts) | Planned |
| Manage connections to outside Git hosts: kind, base address, authentication kind, credential as a reference never the token, webhook secret reference, allowed owners, event choice, enabled flag and capabilities | Kept | [Git access and integration: Connecting outside hosts](../architecture/git/access.md#connecting-outside-hosts) | Planned |
| One connection model for outside hosts | Improved: the two models merge into one | [Git access and integration: Connecting outside hosts](../architecture/git/access.md#connecting-outside-hosts) | Planned |
| Authentication to outside hosts beyond access tokens | Improved: application and key-based sign-in added | [Git access and integration: Connecting outside hosts](../architecture/git/access.md#connecting-outside-hosts) | Planned |
| Show what each kind of outside Git host can do, generated from the providers' own declarations | Kept | [Git access and integration: Connecting outside hosts](../architecture/git/access.md#connecting-outside-hosts) | Planned |
| Connections page with host matrix and outside-host Project page | Kept | [Git access and integration: Connecting outside hosts](../architecture/git/access.md#connecting-outside-hosts) | Planned |
| Test a connection read-only: the account, the token's expiry, and for each feature the permission it needs and whether the token has it | Kept | [Git access and integration: Connecting outside hosts](../architecture/git/access.md#connecting-outside-hosts) | Planned |
| Remove a connection, refused while a Repository still keeps its code on it, and list the repositories a credential reaches, paged and searchable | Kept | [Git access and integration: Connecting outside hosts](../architecture/git/access.md#connecting-outside-hosts) | Planned |
| Attach a Repository to a repository on a connection, choosing whether to report statuses and one pull request summary comment edited in place, show webhook state and what its host cannot do with a workaround, and detach keeping the Git address | Kept | [Git access and integration: Connecting outside hosts](../architecture/git/access.md#connecting-outside-hosts) | Planned |
| Receive outside host webhooks verified by signature compared in constant time, size-capped, ignoring a delivery id seen before, with ids remembered per connection and bounded in number | Kept | [Git access and integration: Connecting outside hosts](../architecture/git/access.md#connecting-outside-hosts) | Planned |
| List the webhooks made on a connection's repositories with state (active, waiting, polling, orphan), mode and reason when polled; recreate one or change its secret | Kept | [Git access and integration: Connecting outside hosts](../architecture/git/access.md#connecting-outside-hosts) | Planned |
| Webhooks made on outside Git hosts record state, failure count, last check, rekey and verification times, and keep their secret sealed | Kept | [Git access and integration: Connecting outside hosts](../architecture/git/access.md#connecting-outside-hosts) | Planned |
| Each connection keeps what it heard so "why did this push not start a Flight" has an answer | Kept | [Git access and integration: Connecting outside hosts](../architecture/git/access.md#connecting-outside-hosts) | Planned |
| Poll fallback for an outside host after a quiet period | Kept | [Git access and integration: Connecting outside hosts](../architecture/git/access.md#connecting-outside-hosts) | Planned |
| Commit status write-back to outside Git hosts through a provider interface, and Flights for their merge requests | Kept | [Git access and integration: Connecting outside hosts](../architecture/git/access.md#connecting-outside-hosts) | Planned |
| GitOps write-back to outside hosts with a signed handle | Kept | [Git access and integration: Connecting outside hosts](../architecture/git/access.md#connecting-outside-hosts) | Planned |
| Hosted repository picked from the connect-repository wizard and address check | Kept | [Git access and integration: Connecting outside hosts](../architecture/git/access.md#connecting-outside-hosts) | Planned |
| Cut-over importer so a new repository replaces an outside one | Improved: added | [Git access and integration: Connecting outside hosts](../architecture/git/access.md#connecting-outside-hosts) | Planned |

### Large files and locking

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Git large files with batch transfers, signed transfers and quotas | Improved: bytes in blob storage under the Organization quota, with no size cap fixed in code | [Git access and integration: Large files and locking](../architecture/git/access.md#large-files-and-locking) | Planned |
| Large-file locking | Improved: browser shows lock holders | [Git access and integration: Large files and locking](../architecture/git/access.md#large-files-and-locking) | Planned |
| Large files, artifact store, registries and Git large-file parity | Kept | [Git access and integration: Large files and locking](../architecture/git/access.md#large-files-and-locking) | Planned |

### Browsing and rendering

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Tree view with name, last commit, author and changed time, a parent row and a bounded last-commit cache | Improved: partial last-commit columns are never cached | [Git access and integration: Browsing and rendering](../architecture/git/access.md#browsing-and-rendering) | Planned |
| List a repository's branches and tags for ref pickers | Kept | [Git access and integration: Browsing and rendering](../architecture/git/access.md#browsing-and-rendering) | Planned |
| Ref switcher for branches and tags with a find box, keyboard use and commit lookup | Kept | [Git access and integration: Browsing and rendering](../architecture/git/access.md#browsing-and-rendering) | Planned |
| File view with line numbers, line ranges, jump to line, copy path, permalink, raw, blame and history | Kept | [Git access and integration: Browsing and rendering](../architecture/git/access.md#browsing-and-rendering) | Planned |
| Large and binary files offer download, and symlinks and submodules are tagged | Kept | [Git access and integration: Browsing and rendering](../architecture/git/access.md#browsing-and-rendering) | Planned |
| Syntax highlighting for common file types | Kept | [Git access and integration: Browsing and rendering](../architecture/git/access.md#browsing-and-rendering) | Planned |
| Markdown renderer that never builds raw HTML, with suggestion blocks and safe links and images | Kept | [Git access and integration: Browsing and rendering](../architecture/git/access.md#browsing-and-rendering) | Planned |
| Rendering of diagrams, math, CSV, PDF and notebooks, a document view and rendered document diffs | Improved: added | [Git access and integration: Browsing and rendering](../architecture/git/access.md#browsing-and-rendering) | Planned |
| File icons by extension and special names | Kept | [Git access and integration: Browsing and rendering](../architecture/git/access.md#browsing-and-rendering) | Planned |
| README shown on the overview and under each folder, with a hint to add one | Kept | [Git access and integration: Browsing and rendering](../architecture/git/access.md#browsing-and-rendering) | Planned |
| Commit list grouped by day, filtered by author, time and path | Improved: paged without a fixed cap | [Git access and integration: Browsing and rendering](../architecture/git/access.md#browsing-and-rendering) | Planned |
| Commit page with message, author, signature, Flights for the commit and changed files with diff | Kept | [Git access and integration: Browsing and rendering](../architecture/git/access.md#browsing-and-rendering) | Planned |
| Unified and split diff with patch download | Kept | [Git access and integration: Browsing and rendering](../architecture/git/access.md#browsing-and-rendering) | Planned |
| Blame per line with anchors and ranges | Kept | [Git access and integration: Browsing and rendering](../architecture/git/access.md#browsing-and-rendering) | Planned |
| Compare page with base and head pick, commits, files, and a button to open a pull request | Improved: commit subjects listed on compare | [Git access and integration: Browsing and rendering](../architecture/git/access.md#browsing-and-rendering) | Planned |
| Branch list with default, protected, merged and stale chips, last Flight, open pull request and ahead and behind counts | Improved: last Flight shown only to those who may read it | [Git access and integration: Browsing and rendering](../architecture/git/access.md#browsing-and-rendering) | Planned |
| Create, rename and delete a branch, with the old commit returned as a way to bring it back | Kept | [Git access and integration: Browsing and rendering](../architecture/git/access.md#browsing-and-rendering) | Planned |
| Clean up stale branches with a dry list of reasons and then a confirmation | Kept | [Git access and integration: Browsing and rendering](../architecture/git/access.md#browsing-and-rendering) | Planned |
| Tags list, create and delete | Improved: fewer Git processes per annotated tag | [Git access and integration: Browsing and rendering](../architecture/git/access.md#browsing-and-rendering) | Planned |
| Archive download as tar and zip of any ref, capped and audited | Improved: the cap is a visible setting | [Git access and integration: Browsing and rendering](../architecture/git/access.md#browsing-and-rendering) | Planned |
| Code page keyboard keys: go to file, next and previous, permalink, blame, edit | Kept | [Git access and integration: Browsing and rendering](../architecture/git/access.md#browsing-and-rendering) | Planned |
| Empty repository help with the commands to push a first commit and a copy-all button | Kept | [Git access and integration: Browsing and rendering](../architecture/git/access.md#browsing-and-rendering) | Planned |
| Create, edit and delete one file in the browser as a commit to a branch or a new branch with a pull request | Improved: a conflict check and signed edits on every branch | [Git access and integration: Browsing and rendering](../architecture/git/access.md#browsing-and-rendering) | Planned |
| Upload several files in one commit, with overwrite choice and a direct or pull request path | Kept | [Git access and integration: Browsing and rendering](../architecture/git/access.md#browsing-and-rendering) | Planned |
| Editor that asks before losing typed text | Kept | [Git access and integration: Browsing and rendering](../architecture/git/access.md#browsing-and-rendering) | Planned |
| Multi-file editor with live preview | Improved: added | [Git access and integration: Browsing and rendering](../architecture/git/access.md#browsing-and-rendering) | Planned |
| Wiki and static pages with per-pull-request previews | Improved: added | [Git access and integration: Browsing and rendering](../architecture/git/access.md#browsing-and-rendering) | Planned |
| Branching-pattern recommender for a repository | Improved: added | [Git access and integration: Browsing and rendering](../architecture/git/access.md#browsing-and-rendering) | Planned |

### Search

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Code search inside one repository by text or pattern, match case, folder and extension, with grouped hits | Improved: indexed, so it does not walk the tree each time | [Git access and integration: Search](../architecture/git/access.md#search) | Planned |
| Search across every repository of an Organization, filtered by what the person may read | Improved: added | [Git access and integration: Search](../architecture/git/access.md#search) | Planned |
| Global search in the top bar for names of Projects, repositories, folders, Flights, pull requests, people and documentation | Kept | [Git access and integration: Search](../architecture/git/access.md#search) | Planned |

### Import and export

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Import page that offers sources of every supported outside host kind | Improved: not limited to two source kinds | [Git access and integration: Import and export](../architecture/git/access.md#import-and-export) | Planned |
| Bulk import with connection, owner, mirror option, dry-run preview, copy with wait and verify, as a background job with progress | Improved: runs as a background job and verify has a page | [Git access and integration: Import and export](../architecture/git/access.md#import-and-export) | Planned |
| Verify an import: prove every source repository exists here with exactly the same branches, tags and notes at the same commits | Kept | [Git access and integration: Import and export](../architecture/git/access.md#import-and-export) | Planned |
| Setup guide import with a pasted token, pick, copy and per-ref check, and retry | Kept | [Git access and integration: Import and export](../architecture/git/access.md#import-and-export) | Planned |
| Guided connection that creates the token entry for an import | Kept | [Git access and integration: Import and export](../architecture/git/access.md#import-and-export) | Planned |
| Issue and pull request archive: read-only lists and details with labels, milestone text and comments, with imported pull requests kept read-only | Kept | [Git access and integration: Import and export](../architecture/git/access.md#import-and-export) | Planned |
| Import of issues, pull requests, labels, milestones, releases and wikis as live objects | Improved: added | [Git access and integration: Import and export](../architecture/git/access.md#import-and-export) | Planned |
| Repository export and a restore drill | Improved: added | [Git access and integration: Import and export](../architecture/git/access.md#import-and-export) | Planned |

### Secret scanning at push

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Secret push protection that refuses pushes containing secrets, with a purge flow | Improved: added | [Git access and integration: Secret scanning at push](../architecture/git/access.md#secret-scanning-at-push) | Planned |

### API compatibility

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Compatibility API of another Git host for common repository, branch and user calls | Replaced by the platform's own API; no compatible one is offered (decided 2026-12-13) | [Git access and integration: API compatibility](../architecture/git/access.md#api-compatibility) | Planned |
| Every hosting action available in the API, the command line and MCP tools | Improved: and every one has a page too | [Git access and integration: API compatibility](../architecture/git/access.md#api-compatibility) | Planned |
| Infrastructure-as-code resources for repositories, hooks, deploy keys, protection, merge rules and settings | Improved: added | [Git access and integration: API compatibility](../architecture/git/access.md#api-compatibility) | Planned |

