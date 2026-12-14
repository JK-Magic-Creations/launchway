---
title: "Pipeline definition"
level: architecture
status: next
question: "What does a pipeline file contain, key by key, and what does the planner refuse?"
---

# Pipeline definition

**Question.** What does a pipeline file contain, key by key, and what does the planner refuse?

Nothing on this page is built. It is the specification that the parser and the planner are written against. Every invariant on it is planned, and a key in a code span is the planned spelling of a key of the file format, not an identifier that exists in the repository.

**Up:** [Pipelines](index.md)  
**Down:** [Pipeline execution](execution.md) · [Delivery](delivery.md) · [Shared library](../library/index.md) · [Expressions](../expressions.md)

## Problem and scope

A person writes a pipeline as a YAML file in the repository. The file must be short for a one-step pipeline, complete for an enterprise delivery, readable by a reviewer, and checkable without running anything. This page lists every key the definition carries, grouped by purpose, with the keys of the original Launchway kept and the improvements the rebuild adds. The words `uses`, `with`, `on`, `needs` and `lane` keep their meaning.

In scope: files and identity, top-level keys, steps, order and conditions, matrices, inputs and forms, variables and outputs, step kinds, resources and placement, validation and limits, expressions, and translation from other systems. Out of scope: how a Station runs a step ([Pipeline execution](execution.md)) and the library's own file ([Shared library](../library/index.md)).

## Invariants

| Id | Property | Will be held by | Test that must fail it | Status |
|---|---|---|---|---|
| PIPE-20 | The parser refuses an unknown key, a duplicate key, a tab indentation and an anchor or alias, and names the file, line, column and key path of each problem. | A closed key list per object. | One case per refusal, each asserting the position. | Planned |
| PIPE-21 | The published schema and the parser accept the same keys. | The schema is generated from the parser's key lists. | A test fails when a key is in one and not the other. | Planned |
| PIPE-22 | Every expression field takes CEL. No second expression language and no `${{ }}` substitution exist. | The parser has one expression type. | A field with another syntax is refused. | Planned |
| PIPE-23 | `needs` forms an acyclic graph. A cycle is refused once, naming the loop in order. | Graph check at parse. | A three-step loop is refused with its path. | Planned |
| PIPE-24 | A reference to a library or template names an exact tag or a full commit. A branch, a range or a floating name is refused. | Reference parser. | `uses: lib/build@main` is refused. | Planned |
| PIPE-25 | A secret key takes a reference only. A literal value where a reference is expected is refused. | The reference type has no value field. | A step with a literal secret is refused. | Planned |
| PIPE-26 | The clone step is present unless the author writes `checkout: false` or defines a step named `checkout`. Removing it changes nothing else in the plan. | The planner inserts the step from the native library. | Plans with and without the key differ only by that step. | Planned |
| PIPE-27 | A step whose `run` text is longer than the visible threshold gets a warning, never a refusal. | Lint, not parse. | A long script plans and shows one warning. | Planned |
| PIPE-28 | Values are placed only by the closed list of value forms; the commands text is never rewritten. | Value forms are typed objects, not string templates. | See PIPE-7 on [Pipelines](index.md#invariants). | Planned |
| PIPE-29 | A definition with a required input and no default cannot be started by an automatic trigger unless the trigger supplies the value. | Trigger check at plan. | A push to such a pipeline records the reason and starts nothing. | Planned |

## Components

| Component | Planned path | Responsibility |
|---|---|---|
| Parser | `modules/pipelines/definition` | YAML to a typed model with positions; closed key lists. |
| Schema | generated from the parser | The editor's schema, published by the server and checked against the parser. |
| Planner | `modules/pipelines/plan` | Templates, matrices, conditions, inputs, limits; the step graph. |
| Linter | `modules/pipelines/lint` | Warnings that never block. |
| Offline tools | `cmd/launchway validate`, `cmd/launchway run` | The same parser and planner with libraries from directories. |
| Importer | `modules/pipelines/importer` | Translates files of other CI systems into this format. |

```mermaid
%% alt: A file is parsed, templates come from stored library versions, the planner expands it, and the same code runs offline in the command line.
flowchart LR
  F["pipeline file at a commit"]
  P["parser"]
  L["stored library versions"]
  PL["planner"]
  G["step graph"]
  CLI["launchway validate"]
  F -- "bytes" --> P
  P -- "typed model" --> PL
  L -- "templates, custom steps" --> PL
  PL -- "expanded steps, skips, waits" --> G
  CLI -- "same parser and planner, libraries from directories" --> PL
```

*Figure: one parser and one planner serve the server, the editor preview and the command line, so a file that validates offline plans the same way on the server.*

## Mechanism

### Files and identity

| Item | Design |
|---|---|
| Location | `.launchway/pipeline.yaml` is the repository's default pipeline. `.launchway/pipelines/<key>.yaml` adds further pipelines, keyed by the file name. |
| Identity | A pipeline is the pair of repository and key. It is created the first time a file with that key is read at a commit. |
| No file | A repository with no file gets a starter chosen from its files (language files win over a container build file); the Flight records which starter and why. An Organization may set its own default pipeline. |
| Browser edit | The editor saves by committing to the branch, or to a new branch with a pull request. |
| Draft Flight | The editor can start a Flight from unsaved text, with library overrides, that never launches, publishes, pushes or writes a shared cache. |
| Several files | At most the visible limit of files per repository; links and submodules are refused; duplicate keys are named. |
| Code, not text | A long `run` script draws a warning suggesting a script file or a custom step (PIPE-27). |

### Top-level keys

| Key | Meaning | Default |
|---|---|---|
| `pipeline` | The pipeline's name. | the file key |
| `on` | What starts a Flight (see [triggers](delivery.md#triggers)). Absent means manual only. | manual |
| `checkout` | `false`, or the options of the clone step: `depth`, `sparse`, `submodules`, `large_files`, `ref`. | shallow clone of the Flight's commit |
| `libraries` | Libraries whose templates and steps the file uses, each with an exact version. | the native library |
| `containers` | Named images: tool images and service containers. | none |
| `defaults` | Image, environment, timeout, retry and cache that plain steps take unless they set their own. | none |
| `inputs` | Typed inputs of a Flight. | none |
| `station` | Pool and labels of the Stations that may run the pipeline. | the Project's pools |
| `timeout` | Longest time a Flight stays open, waits excluded. | installation ceiling |
| `lane` | The lane of the pipeline. | none |
| `supersede` | Whether a newer Flight of the same ref cancels older ones. | on for pull requests |
| `workspace` | Paths left out when the workspace travels between steps. | none |
| `steps` | The steps. Required, at least one. | |
| `uses`, `with`, `skip`, `extend`, `replace`, `stages`, `resources` | The whole file is one use of a pipeline template, adapted (see [templates as contracts](../library/index.md#templates-as-contracts)). | |

The original key `runner` becomes `station`; nothing else is renamed.

### Steps

A plain step is an image plus commands. Every other key is optional.

| Key | Meaning | Default |
|---|---|---|
| `image` or `container` | The image (a reference resolved to a digest when the step starts) or a named container. | `defaults.image` |
| `run` | The commands, run with `sh -e`. | required for a plain step |
| `description` | One line. | none |
| `needs` | Steps that must finish first. | none |
| `when` | Conditions (see below). | always |
| `timeout` | Per attempt. | 1 hour |
| `retry` | A count, or `times`, `wait`, `backoff`, `on` (`exit`, `timeout`, `infrastructure`). | 0 |
| `on_failure` | `continue` lets a final failure not fail the Flight; it counts as passed for `needs`. | `stop` |
| `env` | Variables. Names starting `LAUNCHWAY_` are reserved. | none |
| `secrets` | Variable name to a reference: `store`, `key`, `field`, resolved on the Station (PIPE-25). | none |
| `outputs` | Declared, typed outputs the step writes to its outputs file. | none |
| `artifacts` | Files to keep: `name`, `paths`, `retain`, `when` (`success`, `failure`, `always`). | none |
| `fetch` | Artifacts of earlier steps to place in the workspace: `from`, `name`, `into`, `member`. | none |
| `cache` | Directories kept between Flights: `name`, `paths`, `key` (`files`, `text`, `versions`), `fallback`, `save`, `sensitive`, `share`, `max_age`. | none |
| `reports` | Files read after the step: `tests`, `coverage` (with `fail_under`), `findings`, `sbom`, `html`. | none |
| `resources` | CPU and memory requests and limits, when the automatic size is not wanted. | learned from earlier Flights |
| `services` | Which service containers start beside the step: a list, `all` or none. | all |
| `station` | Its own Station and workspace for this step. | the pipeline's |
| `uses`, `with` | Replace the step by a template or a custom step from a library. | none |
| `kind` | One of the [step kinds](#step-kinds). | plain step |

A **service container** runs beside the steps for the Flight: `image`, `command`, `env`, `cpu`, `memory`, and readiness by `run`, `tcp` or `http` with `every` and `within`. The first step starts when every service it uses is ready.

### Order and conditions

| Key | Meaning |
|---|---|
| `needs` | One step or a list. Steps without `needs` run in parallel. No self-reference, duplicate or cycle (PIPE-23). |
| `when.branch`, `when.tag` | Glob lists the ref must match. |
| `when.event` | Events the step runs for; a draft Flight must be named to run a guarded step. |
| `when.input` with `when.equals` | Run only for these input values. |
| `when.output` with `when.equals` | Run only if an output of a needed step has these values; an output never written never matches. |
| `when.upstream` | `succeeded`, `failed` or `always`: how needed steps must have ended. |
| `when.changed` | Path globs; the step runs if a changed file matches. Changes are compared with the newest commit at which this step, as defined, last succeeded, never only the previous push. An unknown change runs the step. |
| `when.if` | A CEL condition over the trigger, inputs and outputs, for what the fields above cannot say. |

A step skipped by a path rule reports `not applicable` to a required check; it is never a silent pass (see [required checks](../git/review.md#required-checks)).

### Matrices and loops

| Key | Meaning | Default |
|---|---|---|
| `for_each.<key>` | A list, a list input or a template list parameter; at most five keys. | |
| `exclude` | Partial combinations to drop; each must match something. | none |
| `add` | Extra full combinations. | none |
| `max_parallel` | Members queued or running at once. | no bound |
| `fail_fast` | Stop the other members when one fails. | true |
| `continue_for` | Members that may fail without failing the Flight. | none |
| `serial` | Members one after another; a failure ends the line. | false |
| `{each: key}` | The member's value in an image, a variable, a `with` value or a Station label. | |

Improvement on the original: a list produced by an earlier step's typed output may drive a matrix, bounded by the same limits.

### Inputs and forms

| Key | Meaning |
|---|---|
| `inputs.<name>.type` | `string`, `choice`, `boolean`, `number`, `list`, `date`, `datetime`. |
| `label`, `placeholder`, `description`, `default`, `required` | Form text and default. |
| `options`, `multiple`, `allow_custom` | Choices. |
| `options_from` | Live options: Git branches, Git tags, images, image tags, environments, Station pools, or a `lookup` step; with `search` and a cache time. |
| `pattern`, `message`, `min`, `max`, `min_length`, `max_length`, `min_items`, `max_items` | Checks. |
| `when` | A CEL condition that shows and checks the input only when true. |
| `default_from` | A CEL expression or a variable that computes the default. |

Values are kept in one canonical form per type, and every path that starts a Flight (form, API, MCP, schedule, webhook, command line) runs the same checks. An `input` step pauses a Flight and asks typed fields; the answers are its outputs.

### Variables and outputs

Variables are kept per Organization, Project and repository, with locks and a history of changes, and are read explicitly with `default_from` or `env`. A step writes typed outputs; a needed step reads them through `when.output`, value forms and its environment. The platform sets the standard variables: Flight id and number, Project, pipeline, step, attempt, event, ref, branch, tag, commit, commit time (also as the reproducible-build epoch), pull request, input and loop values, library paths.

Value forms are a closed set: `{output: step.key}`, `{flight: commit | short_commit | branch | tag | number | commit_time}`, `{input: name}`, `{param: name}`, `{each: key}`, `{deployment: fact}`, each with an optional `format`.

### Step kinds

| Kind | What it does | Where it runs |
|---|---|---|
| plain | Runs `run` in the image. | Station |
| `approval` | A Clearance: pauses for people (`approvers`: groups, people, count), with `message`, `timeout` and an optional `deployment` link. | server and people |
| `input` | Pauses and asks typed fields. | server and a person |
| `lookup` | Code that produces options for a form field; never part of a Flight; no secrets. | Station |
| `image` | Builds an image: `context`, `file`, `target`, `platforms`, `build_args`, `secrets`, `tags`, `push`, `cache`, `sbom`, `provenance`, `sign`, `scan`. | Station's image builder |
| `deploy` | A Launch to an environment (see [Launches](delivery.md#launches)). | deployment Station |
| `rollout` | Promote, promote fully, abort or retry a progressive rollout. | deployment Station |
| `rollback` | Revert a Launch when a guarding step did not succeed. | deployment Station |
| `verify` | Watch metrics, logs and checks over a window and give a verdict. | deployment Station and server |
| `ai` | One model call with typed outputs. | Station, with the key from its own secret store |
| `gate` | The verdict of the standing checks; added by the server, never written in a file. | server |

A step with `uses` expands into a template's steps or a custom step at planning; see [Shared library](../library/index.md).

### Resources and placement

`station.pool` and `station.labels` choose Stations; every label must be present. Sizes are automatic by default: learned from the peaks of earlier attempts of the same step, with headroom, never below the default and never above the ceiling. A step may declare `resources` to fix them. `services` scopes service containers per step. `lane` is on [Pipelines](index.md#lanes-and-queues).

### Validation and limits

Validation runs on save in the editor, on every commit read, and offline in `launchway validate`. Problems carry file, library, line, column, key path and a code, sorted by line. Warnings never block: cache keys without a lock file, a cache of build output, a fallback without an age, a credential path in a cache, a service started for several steps, live traffic before verification, an output name no step writes, a long inline script. The editor gets the published schema and a preview of the step graph.

### Expressions

CEL is the one language (PIPE-22), checked when saved and metered when run by [the expression language](../expressions.md). Each field that takes an expression declares a surface with the values it may read: the trigger and inputs for conditions, `me` and the form for inputs, the event body and headers for event sources, the finished Flight for result triggers, and the change for change-risk rules. The original's second language is retired; saved expressions of the original are translated to CEL on import.

### Import from other systems

The importer translates pipeline files of other CI systems into this format and reports each construct as exact, different, or needing a person. It never runs another product's actions, plugins or step images (see [what is not offered](../library/extensions.md#what-is-not-offered)).

## Data model

```mermaid
%% alt: A definition is stored by hash and expands into one plan; the plan holds steps, each with its kind and its resolved template origin.
erDiagram
  DEFINITIONS ||--o{ FLIGHTS : "planned from"
  FLIGHTS ||--o{ STEP_ATTEMPTS : "steps"
  FLIGHTS }o--o{ LIBRARY_VERSIONS : "used"
```

*Figure: a Flight names its definition by hash and every library version it used, so the plan can be computed again from stored data alone.*

The definition body is stored in `pipelines.definitions` by hash. The library versions a Flight used are recorded with their digests (see [pinning](../library/index.md#pinning)).

## Failure modes

| Situation | What happens | Planned code |
|---|---|---|
| Unknown or duplicate key | Refused with its position. | `unknown_key`, `duplicate_key` |
| Cycle in `needs` | Refused once, at the first step of the loop. | `needs_cycle` |
| Library not listed, or version not exact | Refused. | `library_unknown`, `version_not_exact` |
| Wrong type for a template input | Refused at planning. | `input_type` |
| Limit exceeded | Refused, naming the limit. | `limit_exceeded` |

## Limits

Each is a visible setting; the defaults are the original's.

| Limit | Planned default |
|---|---|
| File size | 256 KiB |
| YAML depth, nodes | 32, 20,000 |
| Inputs | 50; value 4 KiB; list 100 items |
| Options kept for a choice | 5,000 |
| Matrix keys, values per key, combinations before exclusion | 5, 500, 2,000 |
| Libraries per file | 10 |
| Template parameters | 50 |
| Artifacts, fetches, caches per step | 10, 20, 10 |
| Globs per list | 20 to 100 by kind |

## Trade-offs

| Decision | Rejected | Why | Cost accepted |
|---|---|---|---|
| Closed key lists, no anchors. | Free YAML with anchors and merges. | A reviewer reads the file as it runs; anchors hide what a step takes. | Repetition moves to `defaults` and templates. |
| Value forms, no text substitution. | `${{ }}` substitution into commands. | Substitution into a shell is the main injection path in CI. | A few authors must read values from variables instead of inline text. |
| Clone as an ordinary step. | Two product modes, one that clones and one that does not. | One model; the author decides by leaving the step out. | The planner inserts a step the author did not write, shown in the plan. |

## Verification

Not built. The parser is to be held by table tests per key, a fuzz test, the schema drift test (PIPE-21), and limit tests one over each bound.

## Known limits

Templates that loop over Launch steps and the delivery keys of the [Delivery](delivery.md) page are specified there; package-manager-specific keys are left to library steps.
