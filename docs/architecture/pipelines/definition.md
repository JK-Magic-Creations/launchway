---
title: "Pipeline definition"
level: architecture
status: in-development
question: "What does a pipeline file contain, key by key, and what does the planner refuse?"
---

# Pipeline definition

**Question.** What does a pipeline file contain, key by key, and what does the planner refuse?

The first slice of the parser is built in `modules/pipelines/definition`: the file locations, the closed key lists of the top level, `on`, `checkout`, `defaults`, a step, `when`, a secret reference and an artifact, steps written as a list with `parallel` blocks, the limits, the problem codes, the normalized model and the generated JSON Schema. [The file reference](../../reference/pipeline-file.md) lists each supported key. A key of this page that the reference does not list as supported is recognized and refused with the code `not_yet_supported`. The rest of the page is the specification that the planner and the later slices are written against, and a key in a code span there is the planned spelling of a key of the file format.

**Up:** [Pipelines](index.md)  
**Down:** [Pipeline execution](execution.md) · [Delivery](delivery.md) · [Shared library](../library/index.md) · [Expressions](../expressions.md)

## Problem and scope

A person writes a pipeline as a YAML file in the repository. The file must be short for a one-step pipeline, complete for an enterprise delivery, readable by a reviewer, and checkable without running anything. This page lists every key the definition carries, grouped by purpose. The words `uses`, `with`, `on`, `needs` and `lane` keep their meaning.

In scope: files and identity, top-level keys, steps, order and conditions, matrices, inputs and forms, variables and outputs, step kinds, resources and placement, validation and limits, expressions, and translation from other systems. Out of scope: how a Station runs a step ([Pipeline execution](execution.md)) and the library's own file ([Shared library](../library/index.md)).

## Invariants

| Id | Property | Will be held by | Test that must fail it | Status |
|---|---|---|---|---|
| PIPE-20 | The parser refuses an unknown key, a duplicate key, a tab indentation and an anchor or alias, and names the file, line, column and key path of each problem. | A closed key list per object (`modules/pipelines/definition/keys.go`, `object` in `parse.go`). | `TestKeysAreClosed` and `TestTheFileIsRead` assert the position of each refusal from a marker in the source. | Built |
| PIPE-21 | The published schema and the parser accept the same keys. | The schema is generated from the parser's key lists (`Schema` in `schema.go`). | `TestTheKeyTablesAreTheKeysTheParserReads` and `TestTheSchemaListsTheKeysOfTheParser`. | Built |
| PIPE-22 | Every expression field takes CEL. No second expression language and no `${{ }}` substitution exist. | The parser has one expression type, checked by `kernel/expression` (`parseIf` in `steps.go`). | A field with another syntax is refused: `TestConditionsAreChecked`. Built for `when.if`, the one expression field of the first slice. | Partly built |
| PIPE-23 | `needs` forms an acyclic graph. A cycle is refused once, naming the loop in order. | Graph check at parse (`checkCycles` in `graph.go`). | `TestNeedsAreChecked` refuses a three-step loop with its path. | Built |
| PIPE-24 | A reference to a library or template names an exact tag or a full commit. A branch, a range or a floating name is refused. | Reference parser. | `uses: lib/build@main` is refused. | Planned |
| PIPE-25 | A secret key takes a reference only. A literal value where a reference is expected is refused. | The reference type has no value field (`SecretRef`), and a value that has the shape of a credential is refused wherever text is read (`secrets.go`). | `TestSecretsAreReferences` and `TestInlineSecretsAreRefused`. | Built |
| PIPE-26 | The clone step is present unless the author writes `checkout: false` or defines a step named `checkout`. Removing it changes nothing else in the plan. | The planner inserts the step from the native library. | Plans with and without the key differ only by that step. | Planned |
| PIPE-27 | A step whose `run` text is longer than 10 lines gets a warning in a pipeline file, and is refused in a library template. An Organization may lower either number. | The warning is in the parser (`inlineLines` in `steps.go`, limit `InlineLines`); the refusal belongs to the library check. | `TestLongInlineCommandsGetAWarning`; the library check is planned. | Partly built |
| PIPE-28 | Values are placed only by the closed list of value forms; the commands text is never rewritten. | Value forms are typed objects, not string templates. | See PIPE-7 on [Pipelines](index.md#invariants). | Planned |
| PIPE-29 | A definition with a required input and no default cannot be started by an automatic trigger unless the trigger supplies the value. | Trigger check at plan. | A push to such a pipeline records the reason and starts nothing. | Planned |
| PIPE-30 | An image written with a tag is resolved to a digest when the step starts, the digest is recorded on the step attempt, and a re-run uses the recorded digest. The definition carries the tag and the registry; resolving is not the parser's. | The planner records the digest it reads (`image.pinned` says whether the file already holds one), and the Station resolves a tag at the start of the step (STN-7). | Move a tag between a Flight and its re-run; the re-run runs the first digest. | Planned |

## Components

| Component | Planned path | Responsibility |
|---|---|---|
| Parser | `modules/pipelines/definition` (built) | YAML to a typed model with positions; closed key lists. |
| Schema | `Schema` in `modules/pipelines/definition` (built) | The editor's schema, generated from the parser's key lists and checked against the parser. Publishing it from the server is planned. |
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
| Identity | A pipeline is its Organization and its name, unique among the Organization's live pipelines. The create operation makes it, with the repository address it reads from, a credential reference, a default branch and the path of the definition file. Planning never creates a pipeline. |
| No file | A repository with no file gets a starter chosen from its files (language files win over a container build file); the Flight records which starter and why. An Organization may set its own default pipeline. |
| Browser edit | The editor saves by committing to the branch, or to a new branch with a pull request. |
| Draft Flight | The editor can start a Flight from unsaved text, with library overrides, that never launches, publishes, pushes or writes a shared cache. |
| Several files | At most the visible limit of files per repository; links and submodules are refused; duplicate keys are named. |
| Code, not text | A `run` of more than 10 lines draws a warning suggesting a script file or a custom step (PIPE-27). |

### Top-level keys

| Key | Meaning | Default |
|---|---|---|
| `pipeline` | The pipeline's name. | the file key; `default` for `.launchway/pipeline.yaml` |
| `on` | What starts a Flight (see [triggers](delivery.md#triggers)). Absent means manual only. | manual |
| `checkout` | `false`, or the options of the clone step: `depth`, `sparse`, `submodules`, `large_files`, `ref`. | shallow clone of the Flight's commit |
| `libraries` | Libraries whose templates and steps the file uses, each with an exact version. | the native library |
| `containers` | Named images: tool images and service containers. | none |
| `defaults` | Image, environment, timeout, retry and cache that plain steps take unless they set their own. | none |
| `inputs` | Typed inputs of a Flight. | none |
| `station` | Pool and labels of the Stations that run the steps; a step's own replaces it. | the pipeline's own pool |
| `timeout` | Longest time a Flight stays open, waits excluded. | installation ceiling |
| `lane` | The lane of the pipeline. | none |
| `supersede` | Whether the Flight of a newer push to a branch cancels those of older ones: `true`, or `{ default_branch: true }` for the default branch too (see [replacing older Flights](index.md#replacing-older-flights)). | off |
| `workspace` | Paths left out when the workspace travels between steps. | none |
| `steps` | The steps: a list that runs top to bottom, or a mapping of name to step. Required, at least one. | |
| `uses`, `with` | The whole file is one use of a pipeline template (see [templates as contracts](../library/index.md#templates-as-contracts)). | |
| `change`, `add` | Adapt the used template: `change` by template step name (`skip`, a mapping of that step's own keys, or `replace` with a whole step), `add` an ordinary step before or after a template step. | |

What a template or a pipeline takes is called `inputs`: `{input: x}` in a value and `LAUNCHWAY_INPUT_X` in a script. A template is adapted with `change` and `add`. The words `uses`, `with`, `on`, `needs`, `lane` and `supersede` keep their names and meaning, and no alias spellings exist.

The parser reads `pipeline`, `on`, `checkout`, `supersede`, `containers`, `defaults`, `station` and `steps`. It refuses every other key of the table with the code `not_yet_supported` and the sentence that says what is missing, so a file that uses one fails when it is read and never runs with the key ignored. Some refused keys are written ahead: `workspace` at the top, `cache` under `defaults`; `cache` and `reports` on a step; and the step kinds `approval`, `image`, `deploy`, `verify` and `rollback`. Their values are also checked, so a mistake is reported with the refusal, and the [file reference](../../reference/pipeline-file.md#checked-ahead-and-refused) gives their shape. A key the format does not have (`runner`, `params`, `skip`, `extend`, `replace`, `stages`, `fetch`) is refused as `unknown_key`, and the problem suggests the key to write. A file that writes no `pipeline` takes its file name if it is in `.launchway/pipelines/`, and the default file is named `default`.

A `push` that lists no `branches` and no `tags` (`push: {}`) starts the pipeline for every branch and for no tag. A list of branches or of tags narrows it: a `push` with only `tags` starts for those tags and for no branch. The normalized model says so with `all_branches`.

### Patterns of a trigger

The patterns of `on.push.branches`, `on.push.tags`, `paths` and `paths_ignore` cover a whole name: a branch or tag without `refs/heads/` or `refs/tags/`, or the path of a file. `*` is any run of characters within one part of the name, between slashes. `**` is any run, slashes included, and `**/` at the start of a part is any number of whole parts, none included. `?` is one character, and `[a-z]` and `[^a-z]` one character in or not in a range; none of them is a slash. `globMatch` in an [expression](../expressions.md) gives them the same meaning. The match takes the length of the name times the length of the pattern, whatever the pattern (`definition.MatchPattern`).

| Pattern | Covers | Does not cover |
|---|---|---|
| `main` | `main` | `main2`, `a/main` |
| `release/*` | `release/1.2` | `release/1/2`, `release` |
| `release/**` | `release/1.2`, `release/1/2` | `release`, `releases/1` |
| `src/**` | `src/a.go`, `src/a/b/c.go` | `src`, `lib/src/a.go` |
| `**/go.mod` | `go.mod`, `a/b/go.mod` | `a/xgo.mod` |
| `src/**/a.go` | `src/a.go`, `src/x/y/a.go` | `src/xa.go` |
| `**.md` | `a.md`, `docs/x/a.md` | `a.mdx` |
| `v[0-9]*` | `v1`, `v1.2.3` | `vx`, `v1/2` |

The refs a secret may be used on (`secret_refs`) are matched otherwise: there `**` is the same as `*` and stays within one part (see [Pipeline execution](execution.md)).

### Steps

A plain step is an image plus commands. Every other key is optional. `steps` is a list or a mapping.

A **list** runs top to bottom: each step waits for the step above it. `- parallel:` with a list of at least two steps starts them together, and the step after the block waits for all of them. A step in a list carries its name in `name`. `needs` means wait only for these steps, and may name any step above; a step below or in the same block is refused. A **mapping** of step name to step keeps the steps in the order written, and steps without `needs` start together. Both forms give the same normalized definition, one graph. A step that failed or was skipped leaves the steps that wait for it skipped, in either form, but for those that say `when: failed` or `when: always`.

The name is how `needs` refers to a step, and it is the first segment of the key path in every problem (`steps.build.image`). A name is lower-case letters, digits, hyphens and underscores, at most 63 characters; `gate` is reserved for the step the server adds.

The parser reads `image`, `run`, `description`, `needs`, `when` (`failed`, `always`, `after` and `if`), `timeout`, `env`, `secrets`, `artifacts` (with `name` and `paths`) and `kind: step`. A step takes no other key yet: the rest of the table below is the design.

An image reference names its registry and carries a tag or a digest: `registry.example/team/tool:1.2` or `registry.example/team/tool@sha256:...`. A short name such as `alpine:3.22` is refused, because it silently means a public registry, and a name with neither tag nor digest is refused, because it silently means the tag `latest`. A tag is pinned to a digest when the step starts (STN-7); a digest is already pinned. Whether the registry is one the Organization connected is checked by the planner, which has the connections; the model carries the registry host for it.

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
| `if_disconnected` | `stop` has the Station end the step when it cannot reach the server; `continue` lets it run on and report later. | `continue` |
| `env` | Variables. Names starting `LAUNCHWAY_` are reserved. | none |
| `secrets` | Variable name to a reference: `store`, `key`, `field`, resolved on the Station (PIPE-25). | none |
| `outputs` | Declared, typed outputs the step writes to its outputs file, and files or directories handed to later steps: `outputs: { dist: { type: directory, path: dist } }`. A step that needs it finds them at the same path. Files and directories are built, [here](../../reference/pipeline-file.md#an-output-outputsname); values are planned. | none |
| `artifacts` | Files to keep: `name`, `paths`, `retain`, `when` (`success`, `failure`, `always`). | none |
| `cache` | Directories kept between Flights: `name`, `paths`, `key` (`files`, `text`, `versions`), `fallback`, `save`, `sensitive`, `share`, `max_age`. | none |
| `reports` | Files read after the step: `tests`, `coverage` (with `fail_under`), `findings`, `sbom`, `html`. | none |
| `resources` | CPU and memory requests and limits, when the automatic size is not wanted. | learned from earlier Flights |
| `services` | Which service containers start beside the step: a list, `all` or none. | all |
| `station` | Its own Station and workspace for this step. | the pipeline's |
| `uses`, `with`, `change`, `add` | Replace the step by a template or a custom step from a library, and adapt a template as at the top level. | none |
| `interpreter` | The language of `run`, for example `python3`, from a documented list of supported interpreters; a documented way adds any language. | `sh -e` |
| `split`, `list` | `split: 8` with `list: go list ./...` runs the step as parts that each get their share of what the list names, dealt by the times of earlier runs; `split: { time: 5m, max: 12 }` makes as many parts as that takes. Built, [here](../../reference/pipeline-file.md#split). | none |
| `kind` | One of the [step kinds](#step-kinds). | plain step |

A **service container** runs beside a step that uses it, started fresh for each: `image`, `command`, `env`, `cpu`, `memory`, and readiness by `run`, `tcp` or `http` with `every` and `within`. A step's commands start when every service it uses is ready. Built; see [Services](execution.md#services).

### Order and conditions

| Key | Meaning |
|---|---|
| `needs` | One step or a list. Steps without `needs` run in parallel. No self-reference, duplicate or cycle (PIPE-23). |
| `when.branch`, `when.tag` | Glob lists the ref must match. |
| `when.event` | Events the step runs for; a draft Flight must be named to run a guarded step. |
| `when.input` with `when.equals` | Run only for these input values. |
| `when.output` with `when.equals` | Run only if an output of a needed step has these values; an output never written never matches. |
| `when: failed`, `when: always`, or `when.after` with one of these words | How everything before the step must have ended: something failed, or whatever happened. Without it, all of it succeeded. |
| `when.changed` | Path globs; the step runs if a changed file matches. Changes are compared with the newest commit at which this step, as defined, last succeeded, never only the previous push. An unknown change runs the step. |
| `when.if` | A CEL condition over the trigger, inputs and outputs, for what the fields above cannot say. |

A step skipped by a path rule reports `not applicable` to a required check; it is never a silent pass (see [required checks](../git/review.md#required-checks)).

### Matrices and loops

| Key | Meaning | Default |
|---|---|---|
| `for_each.<key>` | A list, a list input or a template list input; at most five keys. | |
| `exclude` | Partial combinations to drop; each must match something. | none |
| `include` | Extra full combinations. | none |
| `max_parallel` | Members queued or running at once. | no bound |
| `fail_fast` | Stop the other members when one fails. | true |
| `continue_for` | Members that may fail without failing the Flight. | none |
| `serial` | Members one after another; a failure ends the line. | false |
| `{each: key}` | The member's value in an image, a variable, a `with` value or a Station label. | |

A list produced by an earlier step's typed output may drive a matrix, bounded by the same limits.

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

Value forms are a closed set: `{output: step.key}`, `{flight: commit | short_commit | branch | tag | number | commit_time}`, `{input: name}` (a run input, or in a template one of its inputs), `{each: key}`, `{deployment: fact}`, each with an optional `format`.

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

`station.pool` and `station.labels` choose Stations; every label must be present. Sizes are to be automatic by default (planned; today a step that says nothing has the Station's own size): learned from the peaks of earlier attempts of the same step, with headroom, never below the default and never above the ceiling. A step may declare `resources` to fix them (built), up to the most the Station's operator allows. `services` scopes service containers per step. `lane` is on [Pipelines](index.md#lanes-and-queues).

### Validation and limits

Validation runs on save in the editor, on every commit read, and offline in `launchway validate`. Problems carry file, library, line, column, key path and a code, sorted by line. Warnings never block: cache keys without a lock file, a cache of build output, a fallback without an age, a credential path in a cache, a service started for several steps, live traffic before verification, an output name no step writes, a long inline script. The editor gets the published schema and a preview of the step graph.

The parser of the first slice reports every problem in a file, not the first. A problem has a severity, a code, the file, the line and column from 1, the key path, a message, and a suggestion where one is cheap to know: the nearest key for a misspelt one, the step a `needs` meant, the sentence to write instead of another tool's key, the full address for a short image name. `Problems.Format` prints each problem with its line and a mark under the place. The four warnings built are a floating tag (`image_floating_tag`), another tool's substitution syntax in a value (`no_substitution`), a literal value for a variable named like a credential (`secret_name_literal`), and commands of more than 10 lines written inline (`inline_code_long`). A value or a key that has the shape of a credential is an error (`inline_secret`) wherever it is written, found before any field reads it. No message, key path or suggestion repeats it, and `Problems.Format` does not print a line that holds one. What a problem shows is bounded: its text is cut to a length, at most 50 problems and 64 KiB are printed, a long line is shown as a window, and at most 100 problems are listed. The text is scanned once before it is decoded, so a file that nests far beyond the limit, holds a second document or carries a tag is refused without a tree being built.

### Expressions

CEL is the one language (PIPE-22), checked when saved and metered when run by [the expression language](../expressions.md). The surface of a step condition, `pipeline step condition`, is declared in `modules/pipelines/definition/condition.go`. It has one value, `flight`, a map of text with the keys `branch`, `commit`, `event`, `ref`, `short_commit` and `tag`; a key that does not apply is empty text. A condition is at most 1,024 bytes with a check cost of at most 100,000 steps, and is saved with the version of the language it was checked under. A misspelt key of `flight` is refused with the nearest key when the file is read, because a map of text cannot tell the language a key is missing. Each field that takes an expression declares a surface with the values it may read: the trigger and inputs for conditions, `me` and the form for inputs, the event body and headers for event sources, the finished Flight for result triggers, and the change for change-risk rules. CEL is the only expression language.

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

| Situation | What happens | Code | Status |
|---|---|---|---|
| Unknown or duplicate key | Refused with its position. | `unknown_key`, `duplicate_key` | Built |
| A key that is recognized and not supported yet | Refused with what is missing. | `not_yet_supported` | Built |
| Tab indentation, a second document, text that is not YAML | Refused with the line and column. | `syntax` | Built |
| An anchor, an alias, a merge key or a tag | Refused where it stands. | `anchor`, `syntax` | Built |
| Cycle in `needs` | Refused once, at the first step of the loop, naming the loop. | `needs_cycle` | Built |
| `needs` names no step, itself, or a step twice | Refused at the entry. | `needs_unknown`, `needs_self`, `needs_duplicate` | Built |
| An image with no registry, tag or digest | Refused with the address to write. | `image_invalid` | Built |
| A value with the shape of a credential, or a secret written as a value | Refused; the message does not repeat the value. | `inline_secret` | Built |
| A condition that does not check | Refused with its place inside the text. | `expression_invalid` | Built |
| Limit exceeded | Refused, naming the limit. | `limit_exceeded` | Built |
| Library not listed, or version not exact | Refused. | `library_unknown`, `version_not_exact` | Planned |
| Wrong type for a template input | Refused at planning. | `input_type` | Planned |

## Limits

Each is a visible setting; each has a default. A built limit is a field of `Limits` in `modules/pipelines/definition/limits.go`, set from the Organization's settings by the module that calls the parser, and a refusal names it in `Problem.Limit`.

| Limit | Default | Setting | Status |
|---|---|---|---|
| File size | 256 KiB | `FileBytes` | Built |
| YAML depth, nodes | 32, 20,000 | `YAMLDepth`, `YAMLNodes` | Built |
| Steps written in a file | 500 | `Steps` | Built |
| Needs the order of a list makes for steps that write none | 10,000 | `ImplicitNeeds` | Built |
| Longest chain of `needs` | 100 | `NeedsDepth` | Built |
| Description of a step | 200 characters | `DescriptionRunes` | Built |
| Variables of a step, defaults included; their bytes | 100; 64 KiB | `EnvVars`, `EnvBytes` | Built |
| Secret references of a step; bytes of a store, key or field | 50; 512 | `Secrets`, `ReferenceBytes` | Built |
| Artifacts per step | 10 | `Artifacts` | Built |
| Bytes of a key | 256 | `KeyBytes` | Built |
| Problems listed for a file; the rest are counted | 100 | `Problems` | Built |
| "Did you mean" searches in a file | 50 | `SuggestionSearches` | Built |
| Patterns in a list; bytes of a pattern | 100; 256 | `Patterns`, `PatternBytes` | Built |
| Bytes of an image reference | 512 | `ImageBytes` | Built |
| Timeout of a step: least, default, most | 1 second, 1 hour, 24 hours | `MinTimeout`, `DefaultTimeout`, `MaxTimeout` | Built |
| Text of the definition once defaults are applied to every step | 4 MiB | `NormalizedBytes` | Built |
| Inputs | 50; value 4 KiB; list 100 items | | Planned |
| Options kept for a choice | 5,000 | | Planned |
| Matrix keys, values per key, combinations before exclusion | 5, 500, 2,000 | | Planned |
| Libraries per file | 10 | | Planned |
| Template inputs | 50 | | Planned |
| Caches per step | 10 | | Planned |
| Lines of commands written inline in a step before a warning | 10 | `InlineLines` | Built |

## Trade-offs

| Decision | Rejected | Why | Cost accepted |
|---|---|---|---|
| Closed key lists, no anchors. | Free YAML with anchors and merges. | A reviewer reads the file as it runs; anchors hide what a step takes. | Repetition moves to `defaults` and templates. |
| Value forms, no text substitution. | `${{ }}` substitution into commands. | Substitution into a shell is the main injection path in CI. | A few authors must read values from variables instead of inline text. |
| Clone as an ordinary step. | Two product modes, one that clones and one that does not. | One model; the author decides by leaving the step out. | The planner inserts a step the author did not write, shown in the plan. |
| A key that is not supported yet is refused by name. | Ignoring it, or accepting it and running without it. | A file that ran without its `services` or its `when` would pass checks it was written to enforce. | A file cannot use a planned key before the slice that runs it ships. |
| An image names its registry and a tag or a digest. | The short names of a public registry, and an implicit `latest`. | A short name runs code nobody connected or scanned (decision 3), and a missing tag is a moving target the reader cannot see. | An author writes the registry on every image, or sets `defaults.image` once. |
| `true` and `false` only; a number is text as written; an empty value is the empty text. | The readings of older YAML (`yes`, `no`, `on`, `off`, `1.10` as a number). | `GO_VERSION: 1.10` must stay `1.10`, and a country code `no` must not become false. | An author who wrote `yes` is told to write `true`. |

## Verification

The parser is held by tests in `modules/pipelines/definition`, none of which needs PostgreSQL:

| Test | Holds |
|---|---|
| `TestTheFileIsRead`, `TestKeysAreClosed`, `TestValuesAreChecked` | One case per refusal, each asserting the code, the key path and the line and column. |
| `TestTheKeyTablesAreTheKeysTheParserReads`, `TestTheSchemaListsTheKeysOfTheParser` | PIPE-21: a key is in the tables, the parser and the schema together. |
| `TestEveryLimitRefusesOneOverAndAcceptsTheBound`, `TestTheFileSizeLimit`, `TestFiveHundredStepsAreAccepted`, `TestTheNestingAndSizeOfTheFileAreBounded` | A file at each limit is accepted and one over is refused with the limit named. |
| `TestNormalizedDefinitionsMatchTheirGoldenFiles`, `TestTheSameMeaningGivesTheSameBytes`, `TestRefusedFilesMatchTheirRenderedProblems` | Golden files for the normalized JSON, and for the printed problems of the files in `testdata/invalid`. |
| `TestNoDiagnosticRepeatsACredential`, `TestAnExcerptOfALineThatHoldsACredentialIsNotShown` | A credential-shaped text in any of 23 places is refused, and appears in no printed problem, serialized problem or excerpt. |
| `TestTheNumberOfDiagnosticsIsBounded`, `TestEachExcerptAndEachPathIsBounded`, `TestSuggestionsAreBoundedAndNeverNameAnInvalidStep`, `TestAFileTooLargeIsRefusedBeforeAnythingIsCopied` | The output and the work of the diagnostics are bounded, measured in counts and allocations. |
| `TestDeepTextIsRefusedBeforeItIsDecoded`, `TestTagsAndComplexKeysAreRefusedWherever` | Depth, a second document and tags are refused before decoding. |
| `FuzzParse` | Any text gives a definition or problems, never both and never neither; every problem points inside its line. |

The tests do not cover the planner, the Station or the server: nothing reads the definition yet.

## Known limits

Templates that loop over Launch steps and the delivery keys of the [Delivery](delivery.md) page are specified there; package-manager-specific keys are left to library steps.

The built parser does not check that an image's registry is one the Organization connected, that a secret store exists on a Station, or that a label or pool exists: it has the file and nothing else. It does not expand templates, plan matrices or place values, and it does not publish the schema from the server.
