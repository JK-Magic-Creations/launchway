---
title: "Pipeline file reference"
level: reference
status: in-development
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
| `supersede` | `true` or `false` | a push does not supersede, a pull request does | true: a new Flight started by a push or a pull request cancels the older Flights of the same ref that are still going. Without it a push does not and a pull request does. |
| `workspace` | mapping | none | What travels between steps: exclude lists paths left out of the workspace that is carried from step to step. |
| `services` | mapping of service name to service | none | Service containers defined once by name (a database for the tests, say). A step names the ones it needs with services: [name]. |
| `station` | mapping | any Station of the Project's pools | Which Stations may run the pipeline: a pool, labels a Station must all have, or both. |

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
| `retry` | whole number or mapping | none | The retry of a step that sets none, written as for a step. |
| `cache` | list of caches | none | The caches of a step that sets none, written as for a step. |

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
| `cache` | list of caches | `defaults.cache`, then none | Directories kept between Flights: restored before the commands and saved after them. At most 10. |
| `reports` | mapping | none | Files the step writes that the platform reads once it ends, passed or failed: tests, findings, sbom, coverage, html. |
| `retry` | whole number or mapping | `defaults.retry`, then none | Extra attempts after a failure, 0 to 10, or { times, wait, backoff, on } to pause between them and say which causes are retried. |
| `on_failure` | `stop` or `continue` | `stop` | stop (default): a final failure fails the Flight. continue: the step ends failed (allowed) and the Flight's outcome ignores it. |
| `resources` | mapping | the Station's defaults | CPU and memory the step is promised (cpu, memory) and the most it may use (cpu_limit, memory_limit). |
| `services` | list of service names | every service of the pipeline | The services this step starts, by the names under the top-level services. Absent: every service. []: none. |
| `station` | mapping | the pipeline's | Which Stations may run this step: a pool, labels a Station must all have, or both. The step then has a workspace of its own. |

### `workspace`

| Key | Value | Default | Meaning |
|---|---|---|---|
| `exclude` | text or list of patterns | none | Paths left out of the workspace that is carried from step to step, relative to the repository's root. A step's own files there stay in that step. At most 50; not `.`, `*` or `**`. |

### A service (`services.<name>`)

A name is lower-case letters, digits and hyphens, at most 40 characters; `workspace` and names starting `image-` are reserved. At most 10 services.

| Key | Value | Default | Meaning |
|---|---|---|---|
| `image` | image reference | required | The service's image: a registry address with a tag or a digest. |
| `env` | mapping of name to text | none | Variables of the service. |
| `command` | text or list of text | the image's own | The command to run instead of the image's own, one value or a list of arguments. |
| `ready` | mapping | ready once started | When the service is ready: the first step starts only then. |
| `cpu` | quantity | the Station's | CPU the service is promised, such as 500m or 2. |
| `memory` | quantity | the Station's | Memory the service is promised, such as 512Mi or 2Gi. |

### A service's ready check (`services.<name>.ready`)

| Key | Value | Default | Meaning |
|---|---|---|---|
| `run` | text | one of run, tcp, http | A command run inside the service; ready when it exits 0. Exactly one of run, tcp and http. |
| `tcp` | port | one of run, tcp, http | A port on localhost that accepts connections. |
| `http` | mapping | one of run, tcp, http | A GET on localhost that answers 2xx: { path, port }. |
| `every` | duration | 2s | How often to check, at least 1s. |
| `within` | duration | 60s | How long to wait, at most 10m. |

### A service's http check (`services.<name>.ready.http`)

| Key | Value | Default | Meaning |
|---|---|---|---|
| `path` | text | `/` | Starts with /, with no spaces or shell characters. |
| `port` | port | required | The port on localhost. |

### `retry`

A whole number is the same as `{ times: N }`.

| Key | Value | Default | Meaning |
|---|---|---|---|
| `times` | whole number | required | Extra attempts after a failure, 0 to 10. |
| `wait` | duration | none | The pause before the first retry, 1s to 1h. |
| `backoff` | whole number | 1 | What the pause is multiplied by for each retry after the first, 1 to 10. Goes with wait. |
| `on` | list of causes | every cause | The causes that are retried: exit, timeout, infrastructure. |

### `resources`

| Key | Value | Default | Meaning |
|---|---|---|---|
| `cpu` | quantity | the Station's | CPU promised, such as 500m, 2 or 0.5; at least 1m. |
| `cpu_limit` | quantity | `cpu` | The most CPU the step may use. Not below cpu. |
| `memory` | quantity | the Station's | Memory promised, such as 512Mi, 6Gi or 2G (Ki Mi Gi Ti are powers of 1024, k M G T of 1000); from 1Mi to 16Ti. |
| `memory_limit` | quantity | `memory` | The most memory the step may use; above it the step is stopped. Not below memory. |

### `station`

| Key | Value | Default | Meaning |
|---|---|---|---|
| `pool` | name | any pool that serves the Project | One pool of Stations that serves the Project. |
| `labels` | list of labels | none | Labels a Station must all have. At most 16. |

### A cache (`cache[]`)

| Key | Value | Default | Meaning |
|---|---|---|---|
| `name` | text | required | The cache's name: lower-case letters, digits, dots, hyphens and underscores. Unique in the step. |
| `paths` | text or list of patterns | required | Directories or files to keep, relative to the workspace. At most 20. |
| `key` | mapping | required | What the entry's key is made of: files, text, versions. |
| `fallback` | `none` or `latest` | `none` | none (default) or latest: start from the newest entry of the same name when none has the exact key. |
| `save` | `success`, `always` or `never` | `success` | After which outcomes the paths are saved. |
| `sensitive` | `true` or `false` | `false` | true: the cache is never read outside the scope that wrote it. |
| `share` | text | none | A group name: caches of the Project with the same group and name see each other's entries. |
| `max_age` | age | the cache policy's | How old an entry may be before it counts as missing: 90m, 36h or 7d; from 1 hour to 365 days. |

### A cache key (`cache[].key`)

| Key | Value | Default | Meaning |
|---|---|---|---|
| `files` | text or list of patterns | none | Files whose paths and contents are hashed, such as a lock file. At most 20 globs. |
| `text` | text | none | Text mixed into the key, so that changing it starts the cache over. At most 256 bytes. |
| `versions` | list | none | Things the key depends on: a command run in the step's image (its output is part of the key) or { file }. At most 10. |

A key needs `files` or `text`.

### A cache version (`cache[].key.versions[]`)

| Key | Value | Default | Meaning |
|---|---|---|---|
| `run` | text | one of run, file | A command run in the step's image before the commands; its output is part of the key. |
| `file` | pattern | one of run, file | A file whose SHA-256 is part of the key. |

### `reports`

| Key | Value | Default | Meaning |
|---|---|---|---|
| `tests` | patterns or mapping | none | Test results in JUnit XML, go test -json and other formats: files, or { paths, attachments }. |
| `findings` | text or list of patterns | none | Security scanner results in SARIF 2.1.0. |
| `sbom` | text or list of patterns | none | Software bills of materials in CycloneDX JSON, kept as the step's artifacts. |
| `coverage` | patterns or mapping | none | Coverage reports (Cobertura, JaCoCo, LCOV, Go coverprofile): files, or { paths, fail_under }. |
| `html` | mapping or list of mappings | none | Directories of HTML reports, hosted sandboxed: { name, path, index } or a list of them. At most 10. |

### `reports.tests` as a mapping

| Key | Value | Default | Meaning |
|---|---|---|---|
| `paths` | text or list of patterns | required | The test result files. |
| `attachments` | directory | none | A directory below the workspace holding the screenshots, videos and traces the reports name. |

### `reports.coverage` as a mapping

| Key | Value | Default | Meaning |
|---|---|---|---|
| `paths` | text or list of patterns | required | The coverage files. |
| `fail_under` | percentage or mapping | none | The step fails when coverage is below it: a percentage of lines (80, 72.5 or "80%", above 0 and at most 100) or { lines, branches, functions }. |

### `reports.coverage.fail_under` as a mapping

| Key | Value | Default | Meaning |
|---|---|---|---|
| `lines` | percentage | none | The least percentage of lines covered. |
| `branches` | percentage | none | The least percentage of branches covered. |
| `functions` | percentage | none | The least percentage of functions covered. |

### An HTML report (`reports.html`)

| Key | Value | Default | Meaning |
|---|---|---|---|
| `name` | text | the last part of `path` | The report's name. Unique in the step. |
| `path` | directory | required | The directory the tool wrote its report to, below the workspace. |
| `index` | file | `index.html` | The page the report opens at, relative to path. |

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
| top level | `timeout` | A limit for the whole Flight is not supported yet; set timeout on each step |
| top level | `lane` | Lanes are not supported yet |
| top level | `uses` | Using a pipeline template is not supported yet; write the steps in this file |
| top level | `with` | Using a pipeline template is not supported yet |
| top level | `change` | Changing the steps of a template, with change: and add:, is not supported yet |
| top level | `add` | Changing the steps of a template, with change: and add:, is not supported yet |
| `on` | `schedule` | Schedules are not supported yet |
| `on` | `webhook` | Named webhooks are not supported yet |
| `checkout` | `ref` | Cloning a ref other than the Flight's commit is not supported yet; the clone is always the Flight's commit |
| `defaults` | `container` | Named containers are not supported yet |
| step | `container` | Named containers are not supported yet; write the image with image: |
| step | `outputs` | Outputs are not supported yet: neither typed values nor files or directories handed to later steps, as outputs: { dist: { type: directory, path: dist } } |
| step | `interpreter` | Choosing the interpreter of the commands, as interpreter: python3, is not supported yet; the commands run with sh -e, and another language is started from run, for example python3 script.py |
| step | `split` | Splitting the tests of a step across members by their recorded durations, as split: { into: 8, tests: "tests/**/test_*.py" }, is not supported yet |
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
| `services` | `Services` | 10 |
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
| `schema` | The lowest version of the format that can read the definition. `Decode` refuses a higher one than `SchemaVersion`, which is 2: a definition that uses services, resources, retry, on_failure, station, supersede or workspace has `schema` 2, any other 1. |
| `name` | The pipeline name. |
| `on` | An object, always present. `push` and `pull_request` are members only when the file writes them. A `push` has `all_branches` (true when the file lists no branch and no tag: every branch, and no tag), `branches`, `tags`, `paths` and `paths_ignore`, each list present and empty when not written. A `pull_request` has `into`, `paths` and `paths_ignore`. |
| `checkout` | `enabled`, `depth`, `sparse`, `submodules` (`off`, `on` or `recursive`), `large_files`. |
| `supersede` | Present only when the file writes it. |
| `workspace` | Present only when the file writes it: `exclude`, sorted. |
| `services` | Present only when the file defines services: by name, each with `image`, `env`, and when written `command`, `ready` (`kind`, `run` or `port`, `path`, `every_seconds`, `within_seconds`), `cpu_millis`, `memory_bytes`. |
| `station` | Present only when the file writes it: `pool` and `labels`. |
| `steps` | The steps in the order written. Each has `name`, `description`, `image`, `run`, `needs`, `when`, `timeout_seconds`, `env`, `secrets`, `artifacts`, and when written or defaulted `services` (the names the step starts, every service when the step names none), `resources` (`cpu_millis`, `cpu_limit_millis`, `memory_bytes`, `memory_limit_bytes`; a limit that is not written equals what is promised), `retry` (`times`, `wait_seconds`, `backoff`, `on`), `cache` (sorted by name; `name`, `paths`, `key`, `fallback`, `save`, `sensitive`, `share`, `max_age_seconds`), `reports` (`tests`, `findings`, `sbom`, `coverage`, `html`; each only when written), `on_failure` (`continue` only) and `station`. |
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
