---
title: "Pipeline file reference"
level: reference
status: in-development
branch: pipedef1
question: "Which keys, values, limits and problem codes does the pipeline definition parser accept?"
---

# Pipeline file reference

**Question.** Which keys, values, limits and problem codes does the pipeline definition parser accept?

**Up:** [Reference](index.md)  
**Down:** [Pipeline definition](../architecture/pipelines/definition.md) · [Using pipelines](../guide/pipelines.md) · [Expressions reference](expressions.md)

This page is written by hand from `modules/pipelines/definition`, and `TestTheReferencePageListsTheParser` fails when a key, a limit or a code of the parser is missing from it. Each table names its source. Keys that the [definition page](../architecture/pipelines/definition.md) plans and the parser refuses are in [keys that are refused](#keys-that-are-refused).

## Files

Source: `PathKey` in `modules/pipelines/definition/parse.go`.

| Path | Pipeline key | Name when the file has no `pipeline` key |
|---|---|---|
| `.launchway/pipeline.yaml` | none (the default pipeline) | `default` |
| `.launchway/pipelines/<key>.yaml` | `<key>`, a valid pipeline name | `<key>` |

A file is one YAML document of mappings, lists and plain values. The parser refuses a second document, a tab used to indent, an anchor, an alias, a merge key and a tag, each at the place it stands.

## Keys

Source for every table in this section: `buildGrammar` in `modules/pipelines/definition/keys.go`. The keys of each mapping are closed: any other key is `unknown_key`.

### Top level

| Key | Value | Default | Meaning |
|---|---|---|---|
| `pipeline` | text | the file name; `default` for the default file | The pipeline's name: lower-case letters, digits and hyphens. A file in .launchway/pipelines/ takes its file name, and the default file is named default. |
| `on` | mapping | manual start only | What starts a Flight. Absent means manual start only. |
| `checkout` | `false` or mapping | shallow clone of the Flight's commit | false, or the options of the clone step. The clone is shallow unless depth says otherwise. |
| `defaults` | mapping | none | What every step takes unless it sets its own: image, env and timeout. |
| `steps` | mapping of step name to step | required, at least one | The steps, by name. At least one. |

### `on`

| Key | Value | Default | Meaning |
|---|---|---|---|
| `push` | mapping, or empty | none | Start a Flight when a branch or tag is pushed. Written push: {} it starts for every branch and no tag; branches and tags narrow it. |
| `pull_request` | mapping or empty | none | Start a Flight for a pull request. Written pull_request: {} it matches every pull request. |

### `on.push`

| Key | Value | Default | Meaning |
|---|---|---|---|
| `branches` | text or list of patterns | none | Patterns of the branches that start a Flight. |
| `tags` | text or list of patterns | none | Patterns of the tags that start a Flight. |
| `paths` | text or list of patterns | none | Start only if a changed file matches. Not with paths_ignore. |
| `paths_ignore` | text or list of patterns | none | Do not start if every changed file matches. Not with paths. |

### `on.pull_request`

| Key | Value | Default | Meaning |
|---|---|---|---|
| `into` | text or list of patterns | every pull request | Patterns of the branches a pull request must target. |
| `paths` | text or list of patterns | none | Start only if a changed file matches. Not with paths_ignore. |
| `paths_ignore` | text or list of patterns | none | Do not start if every changed file matches. Not with paths. |

### `checkout`

| Key | Value | Default | Meaning |
|---|---|---|---|
| `depth` | whole number | `1` | Commits to fetch: 1 by default, 0 for the whole history. |
| `sparse` | text or list of paths | the whole tree | Paths to check out; the rest of the tree is left out. |
| `submodules` | `false`, `true` or `recursive` | `false` | false (default), true, or recursive. |
| `large_files` | `true` or `false` | `false` | true to fetch large files too. |

### `defaults`

| Key | Value | Default | Meaning |
|---|---|---|---|
| `image` | image reference | `defaults.image`; required if that is not set | The image of a step that names none. |
| `env` | mapping of name to text | none | Variables every step gets; a step's own value wins. |
| `timeout` | duration | `defaults.timeout`, then 1 hour | The timeout of a step that sets none. |

### A step (`steps.<name>`)

| Key | Value | Default | Meaning |
|---|---|---|---|
| `description` | one line of text | none | One line saying what the step is for. |
| `image` | image reference | `defaults.image`; required if that is not set | The image the commands run in: a registry address with a tag or a digest. Defaults to defaults.image. |
| `run` | text | required | The commands, run with sh -e. Nothing is ever placed into this text. |
| `needs` | step name or list of step names | none | The step or steps that must finish first. |
| `when` | mapping | always | The condition under which the step runs, written when: { if: "flight.branch == 'main'" }. |
| `timeout` | duration | `defaults.timeout`, then 1 hour | The longest one attempt may run: a duration such as 10m, from 1s to 24h. |
| `env` | mapping of name to text | none | Variables of the step. Names starting LAUNCHWAY_ are reserved. |
| `secrets` | mapping of name to secret reference | none | Variable name to a reference (store, key, field) resolved on the Station. Never a value. |
| `artifacts` | list of artifacts | none | Files to keep from the workspace, by name. |

### `when`

| Key | Value | Default | Meaning |
|---|---|---|---|
| `if` | CEL expression | required | A CEL expression over flight.* that must be true for the step to run. |

### A secret reference (`secrets.<NAME>`)

| Key | Value | Default | Meaning |
|---|---|---|---|
| `store` | text | required | The secret store configured on the Station. |
| `key` | text | required | The secret's name in the store. |
| `field` | text | none | A field of the secret, when it holds several. |

### An artifact (`artifacts[]`)

| Key | Value | Default | Meaning |
|---|---|---|---|
| `name` | text | required | The name later steps and people fetch the files by. Unique in the step. |
| `paths` | text or list of patterns | required | Files and directories of the workspace, relative to its root. At least one. |

## Keys that are refused

These keys are recognized so that a file that uses one fails when it is read. The code is `not_yet_supported`. Source: the `later` field of each key in `buildGrammar`.

| Mapping | Key | What is missing |
|---|---|---|
| top level | `libraries` | Shared libraries are not supported yet; write the steps in this file |
| top level | `containers` | Named containers are not supported yet; write image: on each step, or set defaults.image |
| top level | `inputs` | Inputs for a run are not supported yet |
| top level | `station` | Choosing the Stations that run the pipeline is not supported yet; every step runs on a Station of the Project's pools |
| top level | `timeout` | A limit for the whole Flight is not supported yet; set timeout on each step |
| top level | `lane` | Lanes are not supported yet |
| top level | `supersede` | Canceling older Flights of the same ref is not supported yet |
| top level | `workspace` | Choosing what travels between steps is not supported yet |
| top level | `uses` | Using a pipeline template is not supported yet; write the steps in this file |
| top level | `with` | Using a pipeline template is not supported yet |
| top level | `change` | Changing the steps of a template, with change: and add:, is not supported yet |
| top level | `add` | Changing the steps of a template, with change: and add:, is not supported yet |
| `on` | `schedule` | Schedules are not supported yet |
| `on` | `webhook` | Named webhooks are not supported yet |
| `checkout` | `ref` | Cloning a ref other than the Flight's commit is not supported yet; the clone is always the Flight's commit |
| `defaults` | `container` | Named containers are not supported yet |
| `defaults` | `retry` | Retrying a step is not supported yet |
| `defaults` | `cache` | Caches are not supported yet |
| step | `container` | Named containers are not supported yet; write the image with image: |
| step | `retry` | Retrying a step is not supported yet |
| step | `on_failure` | Letting a failed step pass is not supported yet |
| step | `outputs` | Outputs are not supported yet: neither typed values nor files or directories handed to later steps, as outputs: { dist: { type: directory, path: dist } } |
| step | `interpreter` | Choosing the interpreter of the commands, as interpreter: python3, is not supported yet; the commands run with sh -e, and another language is started from run, for example python3 script.py |
| step | `split` | Splitting the tests of a step across members by their recorded durations, as split: { into: 8, tests: "tests/**/test_*.py" }, is not supported yet |
| step | `cache` | Caches are not supported yet |
| step | `reports` | Test, coverage and finding reports are not supported yet |
| step | `resources` | Setting CPU and memory is not supported yet |
| step | `services` | Service containers are not supported yet |
| step | `station` | Choosing a Station for one step is not supported yet |
| step | `uses` | Using a template or a custom step is not supported yet; write run: and image: here |
| step | `with` | Using a template or a custom step is not supported yet |
| step | `kind` | Only steps that run commands are supported yet; approvals, image builds and deliveries are not |
| step | `for_each` | Repeating a step over lists is not supported yet |
| step | `include` | Repeating a step over lists is not supported yet |
| step | `exclude` | Repeating a step over lists is not supported yet |
| step | `max_parallel` | Repeating a step over lists is not supported yet |
| step | `fail_fast` | Repeating a step over lists is not supported yet |
| step | `continue_for` | Repeating a step over lists is not supported yet |
| step | `serial` | Repeating a step over lists is not supported yet |
| step | `change` | Changing the steps of a template, with change:, is not supported yet |
| step | `add` | Adding steps to a template, with add:, is not supported yet |
| step | `approvers` | Approval steps are not supported yet |
| step | `message` | Approval steps are not supported yet |
| step | `deployment` | Delivery steps are not supported yet |
| step | `reads` | Lookup steps are not supported yet |
| `when` | `branch` | Testing the branch with a list is not supported yet; write when: { if: "flight.branch == 'main'" } |
| `when` | `tag` | Testing the tag with a list is not supported yet; write when: { if: "flight.tag != ''" } |
| `when` | `event` | Testing the event with a list is not supported yet; write when: { if: "flight.event == 'push'" } |
| `when` | `input` | Inputs are not supported yet |
| `when` | `output` | Outputs are not supported yet |
| `when` | `equals` | Inputs and outputs are not supported yet |
| `when` | `upstream` | Testing how the needed steps ended is not supported yet |
| `when` | `changed` | Testing the changed files is not supported yet |
| artifact | `when` | Choosing when files are kept (on success, on failure or always) is not supported yet |
| artifact | `retain` | Choosing how long files are kept is not supported yet |

## Keys written another way

A key the format does not have is refused as `unknown_key`, and the problem suggests the key to write. Source: `topForeign`, `stepForeign` and `smallForeign` in `modules/pipelines/definition/keys.go`.

| Key | Where | Write instead |
|---|---|---|
| `runner` | top level, step | `station` |
| `params`, `parameters` | top level, step | `inputs` |
| `skip`, `extend`, `replace`, `stages` | step | `change`, and `add` for new steps |
| `skip`, `extend`, `replace`, `stages`, `resources` | top level | `change`, and `add` for new steps |
| `fetch` | step | `outputs` |
| `shell`, `language` | step | `interpreter` |
| `history`, `fetch_depth`, `shallow`, `clone_depth` | `checkout` | `depth` |

## What a problem shows

Source: `Format` in `modules/pipelines/definition/problem.go`, and `clean` in `parse.go`.

| Rule | Value |
|---|---|
| A message, a suggestion and a key path are cut to | 600, 400 and 400 bytes |
| A part of a message or path that has the shape of a credential | replaced by `[redacted]` |
| A line that holds a credential, or a problem about a value written as a secret, in the printed excerpt | the line is not shown |
| A printed excerpt of a long line | a window of 120 characters around the place |
| Problems printed by `Format` | 50, and at most 64 KiB, then "and N more problems" |
| Text read before the YAML library builds a tree | refused when it nests more than twice `YAMLDepth` levels, holds a second document or a tag |

## Image reference

Source: `parseImage` in `modules/pipelines/definition/image.go`.

| Rule | Refused with |
|---|---|
| The first part is a registry address: a host name with a dot or a port, `localhost`, or an address in brackets. | `image_invalid`, with the reference written with a registry. |
| A tag (`:1.2`), a digest (`@sha256:` and 64 lower-case hexadecimal characters, or `sha512:` and 128), or both. | `image_invalid`: no tag and no digest means the tag `latest`. |
| A repository path of lower-case letters and digits separated by single dots, underscores or hyphens. | `image_invalid`. |
| A tag is at most 128 characters of letters, digits, underscores, dots and hyphens. | `image_invalid`. |
| The tag `latest` without a digest is accepted with a warning. | `image_floating_tag` (warning). |

## Names and patterns

Source: the constants of `modules/pipelines/definition/keys.go`.

| What | Rule |
|---|---|
| Pipeline name | `^[a-z0-9][a-z0-9-]{0,62}$` |
| Step name | `^[a-z0-9][a-z0-9_-]{0,62}$`; `gate` is reserved |
| Artifact name | `^[a-z0-9][a-z0-9._-]{0,62}$` |
| Variable name | `^[A-Za-z_][A-Za-z0-9_]*$`; names starting `LAUNCHWAY_` are reserved |
| Secret store name | `^[a-z][a-z0-9_-]{0,62}$` |
| Pattern (branches, tags, paths) | Valid for `path.Match`; no backslash; no leading `!`. A path pattern of an artifact or of `checkout.sparse` stays inside the workspace: no `..`, no leading `/`. |
| Duration | Whole hours, minutes and seconds, largest first, each unit once: `90s`, `10m`, `1h30m` |
| Boolean | `true` or `false` in lower case |

## Limits

Source: `DefaultLimits` in `modules/pipelines/definition/limits.go`. Each is a field of `Limits`, and a refusal names it in `Problem.Limit`.

| Limit name (`Problem.Limit`) | Field | Default |
|---|---|---|
| `file_bytes` | `FileBytes` | 256 KiB |
| `yaml_depth` | `YAMLDepth` | 32 |
| `yaml_nodes` | `YAMLNodes` | 20,000 |
| `steps` | `Steps` | 500 |
| `needs_depth` | `NeedsDepth` | 100 |
| `description_runes` | `DescriptionRunes` | 200 |
| `env_vars` | `EnvVars` | 100 |
| `env_bytes` | `EnvBytes` | 64 KiB |
| `secrets` | `Secrets` | 50 |
| `reference_bytes` | `ReferenceBytes` | 512 |
| `key_bytes` | `KeyBytes` | 256 |
| `problems` | `Problems` | 100 problems listed; the rest are counted |
| none (a suggestion is left out) | `SuggestionSearches` | 50 "did you mean" searches in a file |
| `artifacts` | `Artifacts` | 10 |
| none (a warning, `inline_code_long`) | `InlineLines` | 10 lines of commands in a step |
| `patterns` | `Patterns` | 100 |
| `pattern_bytes` | `PatternBytes` | 256 |
| `image_bytes` | `ImageBytes` | 512 |
| `normalized_bytes` | `NormalizedBytes` | 4 MiB |
| none (an `invalid_value` problem) | `MinTimeout`, `DefaultTimeout`, `MaxTimeout` | 1 second, 1 hour, 24 hours |

## Problem codes

Source: `Codes` in `modules/pipelines/definition/problem.go`.

| Code | Severity | Raised when |
|---|---|---|
| `syntax` | error | The text is not YAML, is indented with a tab, holds a second document or a tag, or is empty. |
| `unknown_key` | error | A key is in no list of its mapping. |
| `duplicate_key` | error | A key, a step, a variable or an artifact name is written twice. |
| `not_yet_supported` | error | A key is recognized and refused. |
| `anchor` | error | An anchor, an alias or a merge key is written. |
| `wrong_type` | error | A value is a list where text is expected, or the other way round. |
| `required` | error | A key a step, secret reference or artifact needs is missing, or `steps` is empty. |
| `invalid_value` | error | A value is of the right kind and outside its rule: a name, a duration, a pattern. |
| `reserved_name` | error | A step is named `gate`, or a variable starts `LAUNCHWAY_`. |
| `needs_unknown` | error | `needs` names a step that does not exist. |
| `needs_self` | error | A step needs itself. |
| `needs_duplicate` | error | `needs` names a step twice. |
| `needs_cycle` | error | Steps need each other in a loop. |
| `image_invalid` | error | An image reference breaks a rule of the image table. |
| `inline_secret` | error | A value has the shape of a credential, or a secret is written as a value. |
| `env_conflict` | error | A variable is set under `env` or `defaults.env` and under `secrets`. |
| `expression_invalid` | error | A condition does not check, or reads a key `flight` does not have. |
| `limit_exceeded` | error | A limit of the limits table is exceeded. |
| `image_floating_tag` | warning | An image has the tag `latest` and no digest. |
| `no_substitution` | warning | A value holds another tool's substitution syntax, which is not filled in. |
| `secret_name_literal` | warning | A variable named like a credential has a literal value. |
| `inline_code_long` | warning | The commands of a step written in `run` are more than 10 non-blank lines. |

## Step condition

Source: `modules/pipelines/definition/condition.go`.

| Item | Value |
|---|---|
| Surface name | `pipeline step condition` |
| Result | true or false |
| Value `flight` | A map of text with the keys `branch`, `commit`, `event`, `ref`, `short_commit`, `tag`; a key that does not apply is empty text |
| Longest expression | 1,024 bytes |
| Check cost | At most 100,000 steps |

## Normalized definition

Source: the types of `modules/pipelines/definition/model.go`. The JSON form is the output of `Definition.JSON`: fields in the order below, maps by key, no null, no position.

| Field | Meaning |
|---|---|
| `schema` | The lowest version of the format that can read the definition. `Decode` refuses a higher one than `SchemaVersion`. |
| `name` | The pipeline name. |
| `on` | An object, always present. `push` and `pull_request` are members only when the file writes them. A `push` has `all_branches` (true when the file lists no branch and no tag: every branch, and no tag), `branches`, `tags`, `paths` and `paths_ignore`, each list present and empty when not written. A `pull_request` has `into`, `paths` and `paths_ignore`. |
| `checkout` | `enabled`, `depth`, `sparse`, `submodules` (`off`, `on` or `recursive`), `large_files`. |
| `steps` | The steps in the order written. Each has `name`, `description`, `image`, `run`, `needs`, `when`, `timeout_seconds`, `env`, `secrets`, `artifacts`. |
| `steps[].image` | `ref`, `registry`, `repository`, `tag`, `digest`, `pinned`. |
| `steps[].needs` | Step names, sorted. |
| `steps[].env` | `defaults.env` with the step's own variables over it. |
| `steps[].secrets` | Variable name to `store`, `key` and `field`: where to find the value, never the value. |
| `steps[].when` | `if` and `language`, the version of the expression language it was checked under. |
| `steps[].artifacts` | `name` and `paths`, sorted by name. |

## JSON Schema

Source: `Schema` in `modules/pipelines/definition/schema.go`; the golden file is `modules/pipelines/definition/testdata/schema.json`.

| Property | Value |
|---|---|
| Dialect | JSON Schema 2020-12 |
| Properties | The supported keys of each mapping, with their value shape and description |
| Refused keys | Not properties, so an editor marks them; listed with their sentence under `x-not-yet-supported` |
| Extra keys | `additionalProperties` is false on every mapping |
| Limits | The schema follows the `Limits` it is given |
