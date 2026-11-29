<!--
How this page is checked (read before editing).

Every key the parser accepts is listed in a table marked with an HTML comment on the line
before it:

  <!- - keys: NAME - ->        (written without the spaces between the dashes)
  | Key | ... |
  |---|---|
  | `key` | ... |

Each row of a marked table starts with the key in a code span. The Go test
internal/pipeline/docs_reference_test.go works out which keys the parser accepts at each NAME
(by adding an unknown key there and reading the parser's "expected one of" message) and fails
if a marked table lists a key the parser does not accept, or leaves one out. The table
step-common has a second column naming, in code spans, the kinds each row applies to; the keys
of a kind are those rows plus the table kind-<kind>. To document a new mapping, add a marked
table here and a probe for it in that test. Unmarked tables are not checked.

Examples: a ```yaml block preceded by a line <!- - validate - -> (without the spaces) must be a
complete pipeline that `launchway validate` accepts; one preceded by <!- - validate-template - ->
must be a complete template that reads without problems using its parameters' defaults. The
Go test parses both kinds, and scripts/docs/check-pipeline-examples.sh runs the real binary on
the pipelines. Fragments are not marked.
-->

# Pipeline file reference

This page lists every key of the pipeline file, `.launchway/pipeline.yaml`, and of the
template files of a [shared library](../glossary.md#library): its type, default, allowed values
and limits. It is for anyone who writes or reviews pipelines and wants the exact rules; for a
guided start, see [Your first pipeline](../tutorials/first-pipeline.md).

Everything here is checked by the same parser that the server, the editor and
[`launchway validate`](cli.md) use. A mistake is reported with its line number before anything
runs, and an unknown key is always an error: the message lists the keys allowed at that place.

## Conventions

- **Pattern** means a glob as Go's `path.Match` reads it: `*` matches any characters except
  `/`, `?` one character, and `[a-z]` a class. `release/*` matches `release/1.2` but not
  `release/1.2/fix`.
- **Duration** means a Go duration such as `30s`, `10m`, `1h30m` (units `s`, `m`, `h`).
- **One value or a list** means either `needs: build` or `needs: [build, lint]`.
- **Boolean** values are written `true`, `false`, `yes` or `no`.
- **Name** limits are given as regular expressions where they matter, for example
  `^[a-z0-9][a-z0-9-]{0,62}$` (lower-case letters, digits and hyphens, 1 to 63 characters).
- A file may be at most 256 KiB. The parser looks for `.launchway/pipeline.yaml`, then
  `.launchway/pipeline.yml`.
- A step has no expression language. Values are written in place, or taken from a small closed set
  of [value forms](#value-forms). In a pipeline file only three fields take an expression (see
  [Expressions](expressions.md)): an input's `when` (CEL), `default_expr` and the
  `with` values of an option source (expr).

## A complete example

<!-- validate -->
```yaml
pipeline: my-service
on:
  push: { branches: [main, "release/*"], tags: ["v*"] }
  pull_request: {}
supersede: true

steps:
  test:
    description: Run the unit tests
    image: golang:1.27
    run: go test ./...
    retry: 1
    timeout: 20m

  build:
    image: alpine:3.22
    needs: test
    run: |
      echo "building $LAUNCHWAY_COMMIT"
      echo digest=sha256:0123 >> "$LAUNCHWAY_OUTPUTS"

  publish:
    image: alpine:3.22
    needs: build
    when: { branch: main }
    run: echo "publishing $LAUNCHWAY_NEEDS_BUILD_DIGEST"
```

Steps with no unmet `needs` run in parallel. Each step's script runs with `sh -e` in the
repository checkout. A step passes values to the steps that need it by writing `key=value` lines
to the file named by `$LAUNCHWAY_OUTPUTS`; those steps receive them as
`LAUNCHWAY_NEEDS_<STEP>_<KEY>`. The [environment variables reference](environment-variables.md)
lists every variable a step receives.

## Top-level keys

<!-- keys: top -->
| Key | Type | Default | Description |
|---|---|---|---|
| `pipeline` | name | required | The pipeline's name. `^[a-z0-9][a-z0-9-]{0,62}$` |
| `on` | mapping | none | The events that start a Flight (run); see [Triggers](#triggers). Without it, runs start only by hand |
| `supersede` | boolean | `false` for pushes, `true` for pull requests | `supersede: true`: a new Flight started by a push or a pull request cancels the older Flights of the same ref still going, if they too were started by a push or a pull request. Runs started by hand, draft runs and re-runs never supersede and are never superseded. A Flight holding an open [deployment](../glossary.md#deployment) is never cancelled. Pull-request runs supersede by default (the installation's `queues.supersede_pull_requests`); `supersede: false` keeps every run of this pipeline's pull requests |
| `inputs` | mapping | none | The [run inputs](#inputs): values a run is started with. At most 50 |
| `libraries` | mapping | none | The [shared libraries](#libraries) whose templates steps use. At most 10 |
| `containers` | mapping | none | Named [containers and services](#containers) the steps run in or beside |
| `defaults` | mapping | none | What every script step takes unless it says otherwise: image, environment, timeout, retry, caches; see [Defaults](#defaults) |
| `runner` | mapping | none | Which runners may run the pipeline's steps; see [runner](#runner) |
| `workspace` | mapping | none | Hints about the [workspace](#workspace): paths a runner that carries the workspace from step to step leaves out of it |
| `lane` | mapping | none | Makes runs of the Repository take turns, and says what a Flight that arrives while another goes does; see [Lane](#lane). Not together with `supersede`. Needs schema 24 |
| `timeout` | duration | none | How long a run may stay open, from its creation: `1m` to `720h`, and no more than the installation's `max_run_timeout` where it sets one (`launchway run-limits`). A Flight past it is canceled, with the reason `run timeout of 2h reached`; a deployment it holds is handled as a cancel by hand handles it. **Time spent waiting for an approval does not count**, nor does time between a Flight's end and its resume. Needs schema 24 |
| `steps` | mapping | required | The [steps](#steps), by name; at least one. Written order is kept for display. Not with `uses` |
| `uses` | `library/template` | none | A file that is only a use of one pipeline template: `uses: launchway/go-service`. It stands for a pipeline named `ci` that runs on pushes to `main` and on pull requests (docs-only changes skipped), superseding older Flights, with one step `ci`; what the file writes itself (`pipeline`, `on`, `supersede`, `containers`) is kept. See [Starters](../guide/starters.md) |
| `with` | mapping | none | With `uses`: the values of the pipeline template's parameters, as for [a step that uses a template](#a-step-that-uses-a-template) |
| `skip` | list of stage names | none | With `uses`: stages of the pipeline template to leave out; see [Changing what a template runs](#changing-what-a-template-runs) |
| `extend` | list | none | With `uses`: steps to add before or after a stage |
| `replace` | mapping | none | With `uses`: stages to take over wholesale |
| `stages` | mapping | none | With `uses`: settings of single stages by name, such as `stages: { test: { resources: { memory: 6Gi } } }`; see [Changing what a template runs](#changing-what-a-template-runs) |
| `resources` | mapping | none | With `uses`: the resources of every stage that runs a script and sets none of its own; see [Resources](#resources) |

Keys that the design has but are not built yet are refused with a hint: `outputs` (write to
`$LAUNCHWAY_OUTPUTS` instead) and `runs_on` (use [`runner`](#runner)). Names other tools use for
things Launchway already has are refused with the name to use: `matrix` is [`for_each`](#for-each),
and a pipeline-level `env` is [`defaults`](#defaults)` env`.

## Defaults

`defaults` is written once for the pipeline and read as if each script step had written it. A step's
own value always wins.

<!-- keys: defaults -->
| Key | Type | Default | Description |
|---|---|---|---|
| `image` | text | none | The image of steps that name no `image` or `container` |
| `container` | name | none | A named [container](#containers) for steps that name no `image` or `container`. Not with `image` |
| `env` | mapping | none | Variables for every step. A step's `env` is merged with it key by key: the step adds to the defaults, and wins where it sets the same name |
| `timeout` | duration | none | The timeout of steps that set none |
| `retry` | number or mapping | none | The retry of steps that set none, as for a step |
| `cache` | list | none | The [caches](#cache) of steps that set none |

Only steps that run a script take them. Approvals, image, launch (deploy), verify, roll back (rollback) and AI steps, and
steps that use a template, keep their own settings: a template is an interface, and what it runs is
its own. A mistake in a default is reported in the same words as in a step, at the line of the
default.

<!-- validate -->
```yaml
pipeline: with-defaults
defaults:
  image: docker.io/library/golang:1.27
  env: { TZ: UTC, CGO_ENABLED: "0" }
  timeout: 20m
  retry: 1
steps:
  vet: { run: go vet ./... }
  test:
    needs: vet
    env: { CGO_ENABLED: "1" }      # adds to the defaults, and wins for this name
    run: go test ./...
  lint:
    image: docker.io/golangci/golangci-lint:v2
    run: golangci-lint run         # its own image; the defaults' env, timeout and retry still apply
```

## Triggers

`on` says which events start a Flight. A run can always be started by hand, from the UI, the API or
[`launchway runs start`](cli.md), whatever `on` says.

<!-- keys: on -->
| Key | Type | Default | Description |
|---|---|---|---|
| `push` | mapping | none | Start a Flight when a matching branch or tag is pushed |
| `pull_request` | mapping | none | Start a Flight when a pull request is opened or its head moves. Write `pull_request: {}` (or the key with no value) for every pull request, or filter by the branch they target with `into` (see [Pull request](#pull-request)) |
| `schedule` | list | none | Start Flights at times written as cron expressions. At most 20 |
| `webhook` | mapping, or a list of mappings | none | Let other systems start Flights by calling a URL. At most 20 |

The server polls each Repository (every 30 seconds by default; see
[`projects[].poll`](server-config.md#projects)), so a push starts a Flight at the next poll, or at once
when the Git host calls the Repository's Git webhook.

### Push

<!-- keys: on-push -->
| Key | Type | Default | Description |
|---|---|---|---|
| `branches` | pattern, one value or a list | none | Branch names that start a Flight, such as `main` or `release/*` |
| `tags` | pattern, one value or a list | none | Tag names that start a Flight, such as `v*` |
| `paths` | [path patterns](#path-filters) | none | A push to a branch starts a Flight only if a changed file matches one |
| `paths_ignore` | [path patterns](#path-filters) | none | A push to a branch starts a Flight unless every changed file matches one. Not together with `paths` |

At least one of `branches` or `tags` is required. `paths` and `paths_ignore` filter branch pushes
only; a tag push always runs.

### Pull request

Pull-request runs run the pipeline at the pull request's head commit (`refs/pull/<n>/head`). They
run only if the pipeline on the Repository's default branch also has `pull_request`, so a pull request
cannot turn pull-request runs on for itself. A pull request has no branch or tag of its own:
`when: { branch: ... }` never matches a pull-request run, and `branches` and `tags` are not keys of
`pull_request`. What it has is the branch it would land on, and `into` filters by that:

<!-- keys: on-pull-request -->
| Key | Type | Default | Description |
|---|---|---|---|
| `into` | pattern, one value or a list | any branch | Run only for pull requests that target a branch matching one of the patterns, written as the `branches` of [`push`](#push). The step environment gets `LAUNCHWAY_PULL_REQUEST_INTO`. Needs schema 24 |
| `paths` | [path patterns](#path-filters) | none | Run only if a file the pull request changed (since it left the target branch) matches one |
| `paths_ignore` | [path patterns](#path-filters) | none | Run unless every file the pull request changed matches one. Not together with `paths` |

The server sees only each pull request's head, so it learns the target from the Repository's **forge
connection**, and does so when it first sees each head, reading the pipeline on the default branch
(the reviewed one) to know whether to filter. If the Repository has no forge connection, a pipeline
with `into` runs no pull requests, and the Repository's recent pushes say so, once: *waiting: pull request
#12 not run: the pipeline filters by target branch and the Repository has no forge connection*. The head
is not marked as seen, so every poll looks at it again, and it runs once the Repository has a forge. If the forge
cannot be reached, the pull request is not run either (the server never runs unfiltered): the
decision says *waiting: forge unreachable*, and the next poll tries again for as long as the head
is the newest. The target is read once for each head; when a pull request is retargeted and its
head moves, it is read again and the decision says that the target changed. The target is kept on
the Flight (`pull_request_into` in the Flight JSON) and shown with the pull request. `pull_request: {}`
needs no forge and no newer server.

<!-- validate -->
```yaml
pipeline: checks
on:
  pull_request: { into: [main, "release/*"] }
steps:
  test:
    image: alpine:3.22
    run: echo "testing a change into $LAUNCHWAY_PULL_REQUEST_INTO"
```

Steps of pull-request runs may not read secrets unless the server's configuration allows it
([`pull_requests.secrets`](server-config.md#drafts-and-pull-requests)). See
[Pull requests](../tutorials/pull-requests.md).

### Schedule

<!-- keys: on-schedule -->
| Key | Type | Default | Description |
|---|---|---|---|
| `cron` | text | required | Five fields: minute (0-59), hour (0-23), day of the month (1-31), month (1-12 or `JAN`-`DEC`), day of the week (0-7 or `SUN`-`SAT`; 0 and 7 are Sunday). Each field is `*`, a value, a range `a-b`, a list `a,b,c`, or any of those with a step (`*/15`, `1-30/2`). `@hourly`, `@daily`, `@weekly`, `@monthly` and `@yearly` work too. When both day fields are restricted, a day matches if either does |
| `timezone` | IANA time zone | UTC | Such as `Europe/Berlin` or `America/Chicago`. `Local` is refused |
| `ref` | branch or tag | the default branch | The branch or tag whose pipeline runs |
| `inputs` | mapping | none | Values for the pipeline's [inputs](#inputs), by input name; the others take their defaults. A list input takes a YAML list |

Schedules are read only from the pipeline on the Repository's default branch. A time that does not
exist because the clocks go forward is skipped; a time that happens twice fires once. Two identical
entries are refused. Runs started by a schedule have the event `schedule`.

### Webhook

`webhook` is one mapping, or a list of them.

<!-- keys: on-webhook -->
| Key | Type | Default | Description |
|---|---|---|---|
| `name` | name | required | The trigger's name, the last part of its URL: `POST /api/v1/projects/<project>/webhooks/<name>`. `^[a-z0-9][a-z0-9-]{0,62}$`, unique in the pipeline |
| `ref` | branch or tag | the default branch | The branch or tag whose pipeline runs |
| `inputs` | mapping | none | Input name to a field of the request's JSON body, written `body.field` or `body.a.b` (at most 10 parts, each `[A-Za-z0-9_-]{1,64}`). A missing or `null` field gives no value, so the input takes its default |

Webhook triggers are read only from the default branch. A trigger can be called only if the
server's configuration says what callers must prove
([`projects[].webhooks`](server-config.md#projects)). Runs started this way have the event
`webhook`.

<!-- validate -->
```yaml
pipeline: nightly
on:
  push: { branches: [main] }
  schedule:
    - { cron: "0 3 * * *", timezone: America/Chicago, ref: main, inputs: { environment: prod } }
    - { cron: "*/15 9-17 * * MON-FRI" }
  webhook:
    name: deploy-request
    ref: main
    inputs: { version: body.release.version, environment: body.environment }
inputs:
  environment: { type: choice, options: [dev, prod], default: dev }
  version: { type: string, default: latest }
steps:
  report:
    image: alpine:3.22
    run: echo "$LAUNCHWAY_EVENT $LAUNCHWAY_INPUT_ENVIRONMENT $LAUNCHWAY_INPUT_VERSION"
```

## Path filters

`on.push.paths`, `on.push.paths_ignore`, the same two keys of `on.pull_request`, and a step's
`when: { changed: [...] }` take a list of path patterns, which mean the same everywhere:

- A path is relative to the repository root and written with `/`. A leading `/` in a pattern is
  ignored.
- `*` matches any characters but `/`, `?` one character but `/`, `[abc]` one of them. A whole
  segment `**` matches any number of directories, none included: `src/**` is everything under
  `src`, `**/*.md` every Markdown file at any depth. A pattern ending in `/` means everything under
  that directory.
- **Case matters**: `README.md` is not `readme.md`.
- A pattern starting with `!` takes back what the patterns before it matched, and the last pattern
  that matches a file decides: `[docs/**, "!docs/api/**"]`. A list that starts with a `!` pattern
  begins with every file selected, so `paths: ["!vendor/**"]` means everything but `vendor`.
- A **renamed** file counts under both its old and its new path, and a deleted file under the path
  it had.

What is compared: a **push** is compared with the branch's previous head (every file between the
two, so a merge commit counts what it brings in); a **pull request** with the merge base of its
target branch and its head. A Flight starts when the filter says so, and when it cannot tell: the
first push of a branch, a force-push that left the previous head out of the new history, more than
1000 changed files, a tag push, or a git error all **run**. A Flight that does not start leaves a
decision in the Repository's recent pushes (outcome `skipped_paths`) that says why, for example *no
changed file matches paths (src/**, go.mod); changed: README.md, docs/a.md*. A pull request whose
head was kept from running this way satisfies the required checks of its target branch's merge
rules: nothing needed to run. A step skipped by `changed` is shown as skipped (skip kind `paths`)
with *skipped by path rule: no file under src/ changed*, and also counts as passed for a required
check. `launchway validate` prints what each filter in the file means.

## Inputs

`inputs` declares the values a run is started with: a mapping of input names to settings. Names
match `^[a-z][a-z0-9_-]{0,39}$`, and two names may not become the same variable (`a-b` and `a_b`).
Each step receives every input as `LAUNCHWAY_INPUT_<NAME>` (upper case, `-` as `_`).

<!-- keys: inputs -->
| Key | Type | Default | Description |
|---|---|---|---|
| `type` | text | `string` | `string`, `choice`, `boolean`, `number`, `list` (a list of text values), `date` (`2026-11-26`) or `datetime` (UTC, `2026-11-26T14:30:00Z`) |
| `label` | text | the input's name | The name a form shows. One line of at most 200 characters |
| `placeholder` | text | none | Grey text in an empty field of a form. One line of at most 200 characters |
| `description` | text | none | One line of at most 200 characters, shown in the form |
| `default` | value | none | Used when no value is given. A list's default is a YAML list. Checked against the other settings |
| `required` | boolean | `false` | A value must be given when there is no default; for a string, it may not be empty. A pipeline that pushes or pull requests start may not have a required input without a default, and a schedule or webhook must give one |
| `options` | one value or a list | none | A `choice`'s values: required for a choice without `options_from`, refused for other types. At most 200, no repeats |
| `pattern` | regular expression | none | `string`, and `choice` with `allow_custom`: an RE2 expression the value must match. Write `^` and `$` to match the whole value. At most 500 characters |
| `message` | text | none | What a form says when the value does not match `pattern`, for example `Use a ticket such as OPS-12`. Needs `pattern` |
| `min_length` | whole number | none | `string` only: the fewest characters |
| `max_length` | whole number | none | `string` only: the most characters; not less than `min_length` |
| `min_items` | whole number | none | A `list`, or a `choice` with `multiple`: the fewest items |
| `max_items` | whole number | none | The same: the most items; not less than `min_items` |
| `multiple` | boolean | `false` | `choice` only: the person may pick several options; the value is a list |
| `allow_custom` | boolean | `false` | A `choice` with `options_from` only: a typed value that is not among the options is accepted, and still has to match `pattern`. Without it, a value must be one of the options when the Flight starts |
| `when` | CEL condition | always shown | A [CEL](expressions.md) condition over the other answers, such as `inputs.service == "api"`. The input is shown, and checked, only when it is true; a hidden input takes its default, whatever was given. Write a name with a hyphen as `inputs["my-input"]`. The inputs may not depend on one another in a circle |
| `default_expr` | expr expression | none | An [expr](expressions.md) expression over the other answers that makes the default, such as `upper(inputs.service)`. `default` is used when it gives nothing or something that does not fit |
| `min` | number | none | `number` only: the smallest value allowed |
| `max` | number | none | `number` only: the largest value allowed; not less than `min` |
| `from` | variable name | none | The [variable](../guide/variables.md) (set at a level) the input takes when a run is not given a value: it stands before `default`. A variable that is locked refuses any other value. Not for secrets or maps |
| `options_from` | mapping | none | `choice` only: where the options come from instead of `options`; see [Options from a lookup](#options-from-a-lookup) |

Values travel as text in one canonical form: `true` or `false`; a number in its shortest decimal
form (`2`, `2.5`); a list as a JSON array (`["3.12","3.13"]`). A string value is at most 4096 bytes;
a list has at most 100 items and 16 KiB. Runs started by a push, a pull request or a draft use the
defaults. An input that is not required, has no default and is not given is empty (`false` for a
boolean, `[]` for a list).

An input is used in exactly these places: its variable; a step's
[`when: { input: name, equals: value }`](#when); a template's parameter
([`with: { name: { input: name } }`](#value-forms)); a loop's list
([`for_each: { key: { input: name } }`](#for-each)); and a deploy step's `version`, an image
tag or a written value, and a deploy step's `environment` ([value forms](#value-forms)).
Inputs are recorded with the Flight and shown to everyone who can see it: never use them for
secrets.

### Options from a lookup

A `choice` may look its options up instead of listing them, so nobody types a branch, a release tag or an image tag. The server asks, for the person who is filling in the form: it shows only what that person may see, keeps the answer for a few seconds, pages long lists, and never lets a slow source hold the form: the field says it could not load, and the rest of the form works. At most 5000 options are kept. When a Flight is started, a value must still be one of the options, unless the input says `allow_custom`.

<!-- keys: options-from -->
| Key | Type | Default | Description |
|---|---|---|---|
| `source` | text | required | One of the sources below |
| `with` | mapping | none | The source's parameters. Each is a value, or `{ expr: "..." }`, an [expr](expressions.md) expression over the other answers: `with: { image: { expr: inputs.service } }`. The field waits until every input it reads is answered, and is cleared when one changes and the old value is no longer an option |
| `search` | boolean | `false` | Say that clients should search the list as the person types |
| `ttl` | whole number | `10` | Seconds an answer is kept, 1 to 600 |

| Source | Gives | Parameters (`with`) |
|---|---|---|
| `git.branches` | The repository's branches | `match`: a glob such as `release/*` |
| `git.tags` | The repository's tags, newest first | `match`; `semver: "true"` keeps only versions and orders them as versions |
| `depot.images` | The repositories in the artifacts the person may read | `match` |
| `depot.tags` | The tags of one artifacts repository, newest first | `image` (required); `match`; `semver` |
| `airfields` | The environments the person may launch to | none |
| `stations` | The runner pools | none |
| `lookup` | The answer of a [lookup step](#kind-lookup), your own code | `step` (required): the step's name |

Each option has a `value`, a `label` and a `description` that the form shows; only the value is recorded.

<!-- validate -->
```yaml
pipeline: choose-a-release
inputs:
  service:
    type: choice
    options_from: { source: depot.images, with: { match: "team/*" } }
    required: true
  version:
    type: choice
    options_from:
      source: depot.tags
      with: { image: { expr: inputs.service }, semver: "true" }
    required: true
  airfield:
    type: choice
    options_from: { source: airfields }
  ticket:
    type: string
    pattern: '^[A-Z]+-[0-9]+$'
    message: Use a ticket such as OPS-12
    when: inputs.airfield == "production"
steps:
  release:
    image: alpine:3.22
    run: echo "$LAUNCHWAY_INPUT_SERVICE $LAUNCHWAY_INPUT_VERSION"
```

An input's `when`, its `default_expr` and the expressions in `with` read the same names: `inputs` (each declared input, null while unanswered), `me` (`me.user`, `me.groups`; null when nobody is asking) and `run.event`. See [expressions](expressions.md).

## Libraries

`libraries` names the shared libraries the pipeline uses templates from, by the name steps use in
`uses: <name>/<template>`. Names match `^[a-z][a-z0-9-]{0,39}$`.

<!-- keys: libraries -->
| Key | Type | Default | Description |
|---|---|---|---|
| `repo` | name | required | One of the libraries the server's configuration allows ([`libraries[].name`](server-config.md#libraries)). Never an address |
| `version` | tag, branch or full commit id | required | At most 128 letters, digits and `. _ / + -`, starting with a letter or digit, without `..` or `//`. Resolved when a run is created: a tag first, then a branch, then a commit id |

See [Templates](#template-files) and [Reuse steps with library templates](../tutorials/library-templates.md).

### Libraries that use libraries

A template of a library may use the starters that ship with Launchway, written `uses: launchway/go-test`, with no entry anywhere. It may also use
templates of other libraries, which the library names in a file at its root, `library.yaml`, each at a version it pins:

```yaml
# library.yaml, at the root of the library
requires:
  tools: { repo: shared-tools, version: v2.1.0 }
```

`tools` is what the library's templates call it (`uses: tools/lint`); `repo` is a library the server's configuration allows, as in a pipeline's `libraries`, and `version` is
a **tag or a full commit id**, never a branch: what a library pins does not move by itself, and a version that resolves to a branch is refused. When a Flight is created each
requirement is resolved to a commit (and what it requires in turn, at most 4 levels down; libraries that require each other in a circle are refused), and the libraries it
resolved are listed with the pipeline's own, with `required_by` naming the library that asked for each, in `launchway validate --resolved` and in the Flight's record, so a
resume and every runner use exactly those files. A step of a required library finds that library's scripts at `$LAUNCHWAY_LIB`. Offline, `--library tools=DIRECTORY` gives the
directory of a required library, by the name the requiring library calls it. A template that uses a template of a library its own library does not require is refused,
naming the ones it does.

## Containers

`containers` names images once, so steps can use them by name, and declares services that run
beside the steps for the whole Flight (a database for tests, say). All of a Flight's containers share the
workspace; on Kubernetes a step's pod holds its own container and the services, so services are reachable at `localhost`
and start with each step's pod (a service's state does not carry on to the next step).

**A service for more than one step.** Where each step has a pod of its own, a service is started afresh with every
step, so a database that one step migrated is empty for the next. `launchway validate` warns (code `service-per-step`)
about a pipeline whose service is started for more than one step, and names the steps. **Say which steps need it:** a step that
writes `services: [db]` starts only those services, `services: []` starts none, and a step that writes nothing (or `services: all`)
starts every service, as before; the warning names the steps that still start it. A pipeline template stage takes the same key under
[`stages`](#changing-what-a-template-runs), and the built-in language plans (Go, Node, Python) start the services of the pipeline for
their `test` stage only. A name that is not a service of the pipeline is refused, with the services it has. The Docker executor
and a Kubernetes runner set to `kubernetes.pod: per-run` make the services once for the Flight, so there every step still sees
them. Other ways: make the state in the step that needs it (migrate, then test, in one step, or have each step load its own fixtures); or
carry what the later steps need as [artifacts](../guide/artifacts.md) or [outputs](#outputs). Other executors, and a runner set to
`kubernetes.pod: per-run`, keep one service for the whole Flight, so the warning is about where the pipeline may run, not a mistake in it.

Names match `^[a-z0-9]([a-z0-9-]{0,38}[a-z0-9])?$`. `workspace` and names starting with `image-`
are reserved.

<!-- keys: containers -->
| Key | Type | Default | Description |
|---|---|---|---|
| `image` | image reference | required | The container image |
| `env` | mapping | none | Environment variables, name to value. Names match `^[A-Za-z_][A-Za-z0-9_]*$`; names starting with `LAUNCHWAY_` are reserved |
| `cpu` | quantity | the runner's | A CPU request on Kubernetes, such as `500m` or `2` |
| `memory` | quantity | the runner's | A memory request on Kubernetes, such as `512Mi` or `2Gi` |
| `service` | boolean | `false` | Run the container's own command for the whole Flight instead of running steps in it. Steps cannot use a service as their `container` |
| `command` | one value or a list | the image's own | Services only: the command to run |
| `ready` | mapping | ready once started | Services only: when the service is ready; see [Service readiness](#service-readiness) |

### Service readiness

Without `ready` a service is used as soon as it has started, so a test can race a database that is
still initializing. With it, the first step starts only when the service is ready:

<!-- keys: container-ready -->
| Key | Type | Default | Description |
|---|---|---|---|
| `run` | text | | A command run inside the service's container, with no extra privileges; ready when it exits 0. Exactly one of `run`, `tcp` or `http` |
| `tcp` | port | | A port on `localhost` that accepts connections |
| `http` | mapping | | `{ path: /health, port: 8080 }`: a GET on `localhost` that answers 2xx |
| `every` | duration | `2s` | How often to check, at least `1s` |
| `within` | duration | `60s` | How long to wait, at most `10m` |

<!-- keys: container-ready-http -->
| Key | Type | Default | Description |
|---|---|---|---|
| `path` | text | `/` | Starts with `/`, with no spaces or shell characters |
| `port` | port | required | The port on `localhost` |

On Kubernetes the check is the container's `readinessProbe` (`exec`, `tcpSocket` or `httpGet`; the
period is `every`, the failure threshold `within / every`) and the pod is waited for until it is
ready. On Podman it is the container's health check (`--health-cmd`), run inside the service's
container: a `run` check needs its command in the image, a `tcp` check needs `nc` or `bash`, and an
`http` check needs `wget` or `curl`. The Docker and host executors do not support services; the
error says to use Podman or Kubernetes. The step log says `Waiting for service postgres...` and
`Service postgres ready after 6 s`. A service that is not ready within `within` fails the step as an
infrastructure problem, with the check and the last lines of the service's output.

<!-- validate -->
```yaml
pipeline: java-service
containers:
  maven: { image: "maven:3.9-eclipse-temurin-21", memory: 2Gi, cpu: "1" }
  postgres: { image: "postgres:17", service: true, env: { POSTGRES_PASSWORD: test } }
steps:
  build: { container: maven, run: mvn -B package }
  test:
    container: maven
    needs: build
    env: { DATABASE_URL: "postgres://postgres:test@localhost:5432/postgres" }
    run: mvn -B verify
```

### Running a database image under the restricted profile {#service-restricted}

A Kubernetes Runner runs every container of a step's pod, services included, as a numeric non-root user with no added
capabilities, and only the home and `/tmp` volumes are writable by it. An image that expects to be root, or to own
directories of its own, stops at start. The official PostgreSQL image is one: its data directory `/var/lib/postgresql/data`
and socket directory `/run/postgresql` belong to root, `initdb` cannot change their permissions, and the service stops
with `chmod: ... Operation not permitted`. `launchway validate` does not know what an image does, so it cannot warn about
this; the step fails when the pod starts, with the service's output. The settings that work, for `postgres:17-alpine`
(the image makes up a user entry for the unknown user by itself):

```yaml
containers:
  postgres:
    image: docker.io/library/postgres:17-alpine
    service: true
    env:
      POSTGRES_PASSWORD: test
      PGDATA: /tmp/pgdata              # a place the step's user can write
      PGSERVICEFILE: /tmp/pg_service.conf
      PGSERVICE: local                 # the image's setup client talks to its temporary server on the default socket path
    command:
      - sh
      - -c
      - printf '[local]\nhost=/tmp\n' > /tmp/pg_service.conf && exec docker-entrypoint.sh postgres -c unix_socket_directories=/tmp
    ready:
      run: PGPASSWORD=test psql -h 127.0.0.1 -U postgres -tAc 'select 1' | grep -qx 1
```

The `run` check logs in over TCP, so it passes only when the server accepts logins; `tcp: 5432` passes as soon as the
port is open. Run it in Podman with `--user 1000:1000 --cap-drop=all --security-opt=no-new-privileges --read-only` and
`/tmp` and the home directory as the only writable volumes to see the same behavior before a Flight does.

## Steps

`steps` is a mapping of step names to steps. Names match `^[a-z0-9][a-z0-9_-]{0,62}$`. A step's
`kind` decides what it does and which keys it takes:

| Kind | What it does | Section |
|---|---|---|
| `step` (the default) | Runs a script in a container image | [Kind step](#kind-step) |
| `approval` | Waits for a person to approve or reject | [Kind approval](#kind-approval) |
| `input` | Pauses the Flight and asks named people for typed answers | [Kind input](#kind-input) |
| `lookup` | Makes the option list of a form field with your own small code, on a runner | [Kind lookup](#kind-lookup) |
| `image` | Builds, scans, signs and pushes a container image | [Kind image](#kind-image) |
| `deploy` | Deploys a version to an environment with Argo CD | [Kind launch](#kind-deploy) |
| `rollback` | Reverts a deployment when a step guarding it did not succeed | [Kind roll back](#kind-rollback) |
| `rollout` | Promotes, aborts or retries a deployment's Argo Rollouts rollout | [Kind rollout](#kind-rollout) |
| `verify` | Watches a deployment's metrics and logs for a window of time and decides passed, failed or inconclusive | [Kind verify](#kind-verify) |
| `ai` | Asks a model the operator configured one question, with inputs from earlier steps | [Kind ai](#kind-ai) |

A step with `uses:` is replaced by a template's steps; it is not a kind, but it takes its own set of
keys ([A step that uses a template](#a-step-that-uses-a-template)). The kinds `release`, `promote`
and `analysis` are recognized and refused as not available yet.

### Step keys common to all kinds

The second column says which kinds take the key. `uses` stands for a step that uses a template.

<!-- keys: step-common -->
| Key | Kinds | Type | Default | Description |
|---|---|---|---|---|
| `kind` | `step` `approval` `input` `lookup` `image` `deploy` `rollback` `rollout` `verify` `ai` | text | `step` | What the step is. A step that uses a template takes no `kind` |
| `description` | `step` `approval` `input` `lookup` `uses` `image` `deploy` `rollback` `rollout` `verify` `ai` | text | none | One line of at most 200 characters, shown under the step's name and on the graph |
| `needs` | `step` `approval` `input` `uses` `image` `deploy` `rollback` `rollout` `verify` `ai` | step names, one value or a list | none | Steps that must end first. By default a step runs only if all of them succeeded; see [`when.upstream`](#when). A step cannot need itself, and needs may not form a loop. Needing a step that uses a template, or a loop, means needing all of its steps |
| `when` | `step` `approval` `input` `uses` `image` `deploy` `verify` `ai` | mapping | none | Conditions for the step to run; see [When](#when). Otherwise the step is skipped |
| `timeout` | `step` `approval` `input` `lookup` `uses` `image` `deploy` `rollback` `rollout` `verify` `ai` | duration | depends on the kind | How long the step may take. Defaults and bounds per kind are in the kind's section |
| `retry` | `step` `uses` `image` `ai` | whole number, or a mapping | `0` | Extra attempts after a failure, 0 to 10; the mapping also says how long to wait and for which causes (see [Retry](#retry)) |
| `on_failure` | `step` `image` | `stop` or `continue` | `stop` | What a failure that is final (after its retries) does to the Flight. With `continue` the step ends `failed (allowed)`: the Flight's outcome ignores it, `fail_fast` ignores it, and the steps that need it run as if it had succeeded, unless they say `when: { upstream: failed }`. A roll back step also counts it as a success: a tolerated failure does not roll a deployment back. A Flight that succeeded with such failures says so: its summary (`GET /api/v1/runs`, `runs show`, the Flight list and page) carries `allowed_failures` (a count) and `allowed_failure_steps` (their names), and a policy's `allowed_failures` rule can refuse to launch after one. Not for launch, roll back, rollout, verify, ai or approval steps (each has its own failure handling), and not on a step that uses a template: set it inside the template. Needs schema 24 |

For a step that uses a template, `when`, `retry` and `timeout` apply to every step of the
template that does not set its own.

### Kind step

A step that runs a script. `timeout` is per attempt: default `1h`, from `1s` to `24h`.

<!-- keys: kind-step -->
| Key | Type | Default | Description |
|---|---|---|---|
| `image` | image reference | one of `image` or `container` is required | The container image the step runs in. Each image used this way gets a container of its own in the Flight |
| `container` | container name | | A container from [`containers`](#containers), instead of `image`. Not a service |
| `run` | text | required | The shell script, run with `sh -e` in the workspace (the repository checkout) |
| `env` | mapping | none | Environment variables, name to value. Names match `^[A-Za-z_][A-Za-z0-9_]*$`; `LAUNCHWAY_*` is reserved. In a looped step a value may be [`{ each: key }`](#value-forms) |
| `secrets` | mapping | none | Environment variables whose values a runner looks up: variable name to a [secret reference](#secret-references). A name may not also be under `env` |
| `reports` | mapping | none | Files the step writes that Launchway reads once it ends, passed or failed; see [Reports](#reports) |
| `resources` | mapping | the installation's default for the kind | The CPU and memory the step asks for; see [Resources](#resources) |
| `services` | list of container names, or `all` | `all` | The service containers (`service: true` under [`containers`](#containers)) that run beside this step; `[]` for none. Where each step has a pod of its own, only these are started with it |
| `runner` | mapping | the Flight's runner | A runner and a workspace of this step's own; see [A runner for one step](#a-runner-for-one-step) |
| `artifacts` | list | none | Files the step keeps once it has run; see [artifacts](#artifacts) |
| `fetch` | list | none | Artifacts of earlier steps to put in the workspace first; see [Fetch](#fetch) |
| `cache` | list | none | Directories to restore before the script and save after it, so that a dependency install does not start from nothing every Flight; see [Cache](#cache) |
| `for_each` | mapping | none | Repeat the step once for each combination of values; see [For each](#for-each) |
| `exclude` | list | none | With `for_each`: combinations to leave out |
| `max_parallel` | whole number | no bound | With `for_each`: how many members may be queued or running at once, 1 to 500 |
| `fail_fast` | boolean | `true` | With `for_each`: once a member fails for good, cancel the others not started and stop those running |
| `add` | list | none | With `for_each`: whole combinations to add outside the lists, one value for every key; see [For each](#for-each) |
| `continue_for` | list | none | With `for_each`: members, matched like `exclude` entries, that may fail without failing the Flight (as `on_failure: continue`) |
| `serial` | boolean | `false` | With `for_each`: each member waits for the one before it (see [For each](#for-each)) |

A step that fails keeps its last few lines of output with the step, so the reason shows where the
run says it failed. Secret values are masked in logs and outputs; values shorter than 4 characters
are not masked, and the log says so. See [Manage secrets](../howto/secrets.md).

### Kind approval

An approval pauses the run until a person approves or rejects it. It runs nothing. `timeout` is
how long to wait for a decision: default `24h`, from `1s` to `30d` (`720h`). Rejecting, or nobody
deciding in time, fails the step and the steps after it are skipped. An approval cannot be repeated
by `for_each`. See [Launch with an approval](../tutorials/deploy-with-approval.md).

<!-- keys: kind-approval -->
| Key | Type | Default | Description |
|---|---|---|---|
| `message` | text | required | The question to decide, one line of at most 500 characters |
| `approvers` | mapping | anyone with the operator role, one approval | Who may decide and how many distinct people must approve; see [Approvers](#approvers) |
| `deployment` | step name | none | A deploy step this approval guards: the approval then shows the live rollout, is rejected by itself if the rollout is aborted, and needs the operator role on that environment. The approval must need the deploy step, directly or not, and takes no `when.upstream`. In a template, name a deploy step of the same template |

<!-- validate -->
```yaml
pipeline: approval-example
steps:
  smoke-test:
    image: alpine:3.22
    run: echo smoke
  approve-prod:
    kind: approval
    needs: smoke-test
    when: { branch: main }
    message: Deploy 2.14 to production?
    timeout: 48h
  deploy-prod:
    image: alpine:3.22
    needs: approve-prod
    run: ./deploy.sh
```

#### Approvers

`approvers` narrows who may decide an approval and asks for more than one approval:

<!-- keys: approvers -->
| Key | Type | Default | Description |
|---|---|---|---|
| `groups` | list of names | none | Groups, as the sign-in provider gives them and bindings name them. A member of any may decide |
| `users` | list of names | none | Users, as written in bindings. Any of them may decide |
| `count` | whole number | `1` | How many distinct people must approve, 1 to 5. With `users` only, not more than the users listed |

The caller must still have the operator role on the Repository (and on the environment, for an
approval that names a deployment): `approvers` only narrows, never widens. It is judged by the
server's engine for the web, the API, MCP and the command line alike, by name and groups at the
time of the decision. Each approval is recorded (`step.approval_recorded`, with who, when and the
comment) and the step goes on waiting until `count` different people have approved; the same
person twice is refused, and the person who started the run does not count unless the server
allows approving one's own runs. A rejection by anyone allowed ends the step at once; an expiry
rejects it, whatever has been approved. A re-run reuses the decision with its people.

An environment with `protected: true` can set `min_approvals` (1 to 5) in the server's
configuration: for an approval that names a deployment there, the number needed is the larger of
`count` and the environment's `min_approvals`, so editing a pipeline cannot weaken production. The
approval shows the number and where it comes from. The Flight page, the approvals page, the API
(`approvals`, `approvals_needed`), MCP (`list_approvals`, `decide_approval`) and
`launchway approvals list` show "1 of 2 approved" with names.

### A step that uses a template

A step with `uses` is replaced, when a run is created, by the steps of a template from one of the
pipeline's [libraries](#libraries). Its steps get the names `<step>/<template-step>`, such as
`ci/lint`. See [Template files](#template-files).

<!-- keys: kind-uses -->
| Key | Type | Default | Description |
|---|---|---|---|
| `uses` | `library/template` or `./steps/name` | required | The library, as named under `libraries`, and the template or [custom step](step-manifest.md) (`steps/<name>/step.yaml` of the library). `./steps/<name>` is a custom step of the repository the pipeline is in, at the Flight's commit. In a template, a template of the same library is written by name alone, a starter as `launchway/<name>`, and a template of a library the library [requires](#libraries-that-use-libraries) as `<name>/<template>` |
| `with` | mapping | none | Values for the template's parameters, by name; at most 50, each at most 4096 bytes. A value is text, a YAML list (for a `list` parameter), or [`{ input: name }`](#value-forms) with an optional `format` |
| `for_each` | mapping | none | Repeat the whole template once for each combination; see [For each](#for-each) |
| `exclude` | list | none | With `for_each`: combinations to leave out |
| `max_parallel` | whole number | no bound | With `for_each`: members queued or running at once, 1 to 500 |
| `fail_fast` | boolean | `true` | With `for_each`: stop the other members once one fails |
| `add` | list | none | With `for_each`: whole combinations to add outside the lists |
| `continue_for` | list | none | With `for_each`: members that may fail without failing the Flight; the template's steps that run a script or build an image then behave as `on_failure: continue` |
| `serial` | boolean | `false` | With `for_each`: each member waits for the one before it, in the order of the lists, so a delivery goes through dev, then staging, then prod and a failure ends the line. A member's rolls back are not waited for |
| `skip` | list of stage names | none | Stages of the template to leave out; what needed one then needs what it needed. A name the template does not have is refused, with the stages it has |
| `extend` | list | none | Steps to add next to a stage; see [Changing what a template runs](#changing-what-a-template-runs) |
| `replace` | mapping | none | Steps that take over a stage of the template, keeping its place |
| `stages` | mapping | none | Settings of single stages, by stage name: `resources` (the stage's CPU and memory, as a step's [`resources`](#resources); what it names wins over the stage's own, key by key) and `services` (the service containers the stage starts, as a step's [`services`](#containers); `all` takes back what the plan switched off). A name the template does not have is refused, with the stages it has; so is a stage that runs no script |
| `resources` | mapping | none | The [resources](#resources) of every stage of the template that runs a script and sets none of its own (a stage's own keys, and `stages`, win key by key). Reaches stages of templates the template uses as well |

`launchway validate` checks such a step without reading the template; the server's editor and
`POST /api/v1/validate?project=NAME` expand it. `launchway validate FILE --resolved` shows the steps that result, for the starters that ship with Launchway with no server (`--environment dev --environment prod:protected` and `--project-name NAME` stand in for what a server knows of the Repository, `--variable NAME=VALUE` for variables).

#### Changing what a template runs

A pipeline template's steps are its **stages**. A use can switch stages off, add steps and take stages over, in one line each, and the result is what `--resolved` lists:

<!-- keys: extend -->
| Key | Type | Default | Description |
|---|---|---|---|
| `after` | stage name | | Add the steps after this stage: they need it, and what needed it needs them too. One of `after` and `before` |
| `before` | stage name | | Add the steps before this stage: they need what it needed, and it needs them |
| `steps` | mapping | required | The steps to add, as a pipeline's steps (a plain step, an approval or a launch; no `for_each`, no use of a template). Their names may not be a stage's |

```yaml
steps:
  ci:
    uses: launchway/python-service
    skip: [licenses, analysis]
    extend:
      - after: test
        steps:
          docs: { image: alpine:3.22, run: ./check-docs.sh }
    replace:
      check: { image: python:3.13, run: ruff check . }
```

A replaced stage keeps its needs unless it gives its own, and stays off if its own switch (such as `lint: false`) turned it off.

### Kind input

An input step pauses the Flight and asks named people for typed answers, in the same field types, lookups and checks as the [inputs](#inputs) that start a Flight. It waits the way an approval does: it shows on the same waiting screen, sends the same notices, and counts the time it waits as time the Flight's own `timeout` does not count. One person answers; they may be anyone `approvers` allows. The answers are the step's outputs, so a later step reads them with `when: { output: ask.version, equals: v1 }`, and they are recorded in the Flight with who answered and when. Answer on the web, with `launchway runs answer`, through the API (`POST /api/v1/runs/{id}/steps/{step}/answer`) or with the MCP tool `answer_input`. An input step cannot be repeated by `for_each`.

`timeout` is how long to wait: default `24h`, from `1s` to `30d`. When nobody answers in time, `on_timeout: fail` (the default) fails the step as an approval nobody decided does, and `on_timeout: default` goes on with the default of every field, which every required field must have.

<!-- keys: kind-input -->
| Key | Type | Default | Description |
|---|---|---|---|
| `message` | text | required | What is asked, one line of at most 500 characters |
| `approvers` | mapping | anyone with the operator role | Who may answer; see [Approvers](#approvers). `count` is 1: one person answers |
| `inputs` | mapping | required | The fields, from 1 to 20, written exactly as [inputs](#inputs) are. A field's `when` and `options_from` read the other fields of this step |
| `on_timeout` | `fail` or `default` | `fail` | What happens when nobody answers in time |

<!-- validate -->
```yaml
pipeline: input-example
steps:
  build:
    image: alpine:3.22
    run: echo build
  ask:
    kind: input
    needs: build
    message: Which version should go out?
    approvers: { groups: [release-managers] }
    timeout: 4h
    on_timeout: default
    inputs:
      version:
        type: choice
        description: The version to release
        options_from: { source: git.tags, with: { semver: "true" } }
      note:
        type: string
        default: ""
        max_length: 200
  ship:
    image: alpine:3.22
    needs: ask
    run: echo ship
```

### Kind lookup

A lookup step is your own small piece of code that makes the options of a form field. It runs on a runner, never in the server, in a Flight of its own (event `lookup`) that only the form starts, and only for someone with the operator role on the Repository: a person who may only read it sees "you need the operator role" in that field. That Flight gets no secrets, starts no result triggers and sends no notices, and at most 3 are open for a Repository and 2 for a person. It gets the answers of the inputs it lists under `reads` as `LAUNCHWAY_INPUT_<NAME>` and writes its list, as JSON, to the output `options`. A Flight never runs it, nothing can `need` it, and it takes no secrets. A field of an input step cannot use a lookup. Name it from a field with `options_from: { source: lookup, with: { step: <name> } }`.

`timeout` defaults to `30s` and is at most `2m`. The list is at most 1 MiB and 5000 options. The result is kept for the field's `ttl` (10 seconds when not set) and is keyed by the answers the lookup read, so a field that depends on another is looked up again when the other changes. While the runner works the form says "preparing the list" and keeps working.

<!-- keys: kind-lookup -->
| Key | Type | Default | Description |
|---|---|---|---|
| `image` | image reference | one of `image` or `container` is required | The container image the code runs in |
| `container` | container name | | A container from [`containers`](#containers), instead of `image` |
| `run` | text | required | The script. It writes `options=<JSON>` to `$LAUNCHWAY_OUTPUTS`, a list of `{"value": "...", "label": "...", "description": "..."}` or of plain text |
| `env` | mapping | none | Environment variables, as for a [step](#kind-step) |
| `reads` | list of input names | none | The inputs whose answers the step reads, as `LAUNCHWAY_INPUT_<NAME>`. It is given those and no others, and its list is made again only when one of them changes; a step that lists none gets no answers |

<!-- validate -->
```yaml
pipeline: lookup-example
inputs:
  cluster:
    type: choice
    required: true
    options_from: { source: lookup, with: { step: clusters }, ttl: 60 }
steps:
  clusters:
    kind: lookup
    image: alpine:3.22
    timeout: 20s
    reads: []
    run: |
      echo 'options=[{"value":"east","label":"East"},{"value":"west","label":"West"}]' >> "$LAUNCHWAY_OUTPUTS"
  deploy:
    image: alpine:3.22
    run: echo "deploying to $LAUNCHWAY_INPUT_CLUSTER"
```

### Kind image

An image step builds a container image from a Dockerfile in the workspace with a BuildKit daemon
the runner's operator runs, and scans, signs and pushes it. It runs no script and has no
container in the Flight. `timeout` defaults to `1h`, from `1m` to `24h`. It may be in a template, and
cannot be repeated by `for_each` yet. See [Build and sign an image](../tutorials/build-and-sign-image.md).

<!-- keys: kind-image -->
| Key | Type | Default | Description |
|---|---|---|---|
| `context` | path | `.` | The build context: a directory relative to the workspace, without `..` or a leading `/` |
| `file` | path | `<context>/Dockerfile` | The Dockerfile, relative to the workspace |
| `target` | text | none | A stage of the Dockerfile. `^[A-Za-z0-9][A-Za-z0-9_.-]{0,127}$` |
| `platforms` | one value or a list | the builder's own | `os/arch` or `os/arch/variant`, such as `linux/amd64`, `linux/arm64`. At most 8, no repeats |
| `build_args` | mapping | none | Build arguments, name to a [value](#value-forms). At most 50. Recorded in the provenance: never put a secret in one |
| `secrets` | list | none | Build secrets, each `{ id, secret }`; see [Image build secrets](#image-build-secrets). At most 20. They reach the build only as `RUN --mount=type=secret,id=...` |
| `tags` | list | required unless `push: false` | Names to push under; see [Image tags](#image-tags). At least 1, at most 20 |
| `push` | boolean | `true` | Push the image. Pull-request and draft runs never push, whatever it says |
| `cache` | mapping | none | A repository the build cache is read from and, on runs that push there, written to; see [Image cache](#image-cache) |
| `sbom` | boolean | `false` | Make a CycloneDX SBOM of each platform's image, kept as the step's artifacts `sbom` |
| `provenance` | boolean | `true` | Record where the image came from, kept as the step's artifacts `provenance` |
| `sign` | boolean or mapping | none | `true` signs with the runner's own key; a mapping signs with a key from a secret store; see [Image signing](#image-signing) |
| `scan` | boolean or mapping | none | `true` scans for known vulnerabilities and records them; a mapping sets the policy; see [Image scan](#image-scan) |
| `fetch` | list | none | Artifacts of earlier steps to put in the workspace before the build; see [Fetch](#fetch) |

An image step's outputs are `digest`, `image` (`host/repository@sha256:...`, empty when nothing was
pushed), `tags` (comma-separated) and `pushed` (`true` or `false`). Steps that need it receive them as
`LAUNCHWAY_NEEDS_<STEP>_DIGEST` and so on; deploy steps read them as `{ output: <step>.digest }`.
Other output names are refused.

#### Image tags

<!-- keys: image-tag -->
| Key | Type | Default | Description |
|---|---|---|---|
| `registry` | name | `launchway` in `tags` (required in `cache`) | A registry the runner's configuration names ([`images.registries`](runner-config.md#images)), in lower case; or `launchway`, the [built-in registry](../guide/registry.md), which needs no runner configuration: the step gets its address and a credential made for the Flight. A tag that names no registry uses it, and its `repository` may leave out the Repository (`api` in Repository `cart` is `cart/api`) |
| `repository` | text | required | The repository in that registry, without the host, such as `team/app` |
| `tag` | [value](#value-forms) | required | The tag, such as `latest` or `{ run: short_sha }` |

#### Image cache

<!-- keys: image-cache -->
| Key | Type | Default | Description |
|---|---|---|---|
| `registry` | name | required | A registry the runner's configuration names |
| `repository` | text | required | The cache repository, such as `team/cache/app` |

The cache is kept per trust scope, as a script step's caches are: the tag `buildcache` is the
protected cache, written only by a default-branch run that pushes; a branch, tag or pull request
exports to `buildcache-<scope>` (`pull-<n>`, or `ref-` and a hash of the ref), imports its own and
the protected one, and a fork's pull request imports only its own. A pull request or draft that may
not read secrets has no artifacts credentials and only reads. The build log says what is imported and
exported, and that a failed export does not fail the build (`ignore-error`).

#### Image build secrets

<!-- keys: image-secret -->
| Key | Type | Default | Description |
|---|---|---|---|
| `id` | text | required | The ID the Dockerfile uses in `RUN --mount=type=secret,id=...`. `^[A-Za-z0-9_][A-Za-z0-9_.-]{0,63}$`, unique in the step |
| `secret` | [secret reference](#secret-references) | required | Where the value is kept |

#### Image signing

<!-- keys: image-sign -->
| Key | Type | Default | Description |
|---|---|---|---|
| `key` | [secret reference](#secret-references) | required | A cosign private key (ECDSA, as `cosign generate-key-pair` makes it) or a PKCS#8 PEM key, in a secret store |
| `password` | [secret reference](#secret-references) | none | The key's password, if it is encrypted. Goes with `key` |
| `keyless` | none | none | Not available yet (keyless signing with an OIDC identity); refused. Sign with `sign: true` or a key |

#### Image scan

<!-- keys: image-scan -->
| Key | Type | Default | Description |
|---|---|---|---|
| `mode` | text | `report` | `report` records what is found; `enforce` fails the step, before anything is pushed, on a finding at `fail_on` or worse |
| `fail_on` | text | none | `critical`, `high`, `medium` or `low`. Required with `mode: enforce` |

<!-- validate -->
```yaml
pipeline: shop
on:
  push: { branches: [main] }
steps:
  test:
    image: golang:1.27
    run: go test ./... && echo version=1.4.2 >> "$LAUNCHWAY_OUTPUTS"
  image:
    kind: image
    needs: test
    context: .
    file: Dockerfile
    target: runtime
    platforms: [linux/amd64, linux/arm64]
    build_args: { VERSION: { output: test.version }, COMMIT: { run: sha }, CREATED: { run: commit_time } }
    secrets:
      - { id: npm_token, secret: { store: vault, key: ci/npm, field: token } }
    tags:
      - { registry: harbor, repository: team/shop, tag: { run: short_sha } }
      - { registry: harbor, repository: team/shop, tag: latest }
    cache: { registry: harbor, repository: team/cache/shop }
    sbom: true
    sign: true
    scan: { fail_on: high, mode: enforce }
```

### Kind `deploy`

A deploy step commits a version to a GitOps repository, asks Argo CD to sync if it must, and waits
until the application (and its Argo Rollouts rollout, if one is named) is healthy on that version.
A launch runner serving the environment's target does the work. `timeout` covers the whole step:
default `30m`, from `1m` to `24h`. Deploy steps cannot be repeated by `for_each`, take no `when.upstream`, and do not run in draft runs, pull-request runs or
`launchway run`. See [Launch with an approval](../tutorials/deploy-with-approval.md).

<!-- keys: kind-deploy -->
| Key | Type | Default | Description |
|---|---|---|---|
| `environment` | name, or `{ input: name }` | required | One of the server's [environments](server-config.md#environments): it gives the lock and the record. `^[a-z0-9][a-z0-9-]{0,62}$`. `{ input: name }` takes it from a `choice` input whose options are all environment names |
| `service` | name | the Repository's name | What is deployed there. `^[a-z0-9][a-z0-9-]{0,62}$` |
| `version` | [value](#value-forms) | `{ run: short_sha }` | What the environment's "current version" shows |
| `address` | [value](#value-forms) | none | Where this deployment can be seen, such as a preview: written in place or `{ output: step.key }` from a step it needs. An http or https address of at most 2000 characters, without spaces or a user name; one written in place that is not is refused when the pipeline is read, one that an output gave and is not is left out and the deployment goes on without a link. It is shown as text and as a link, on the deployment, the Flight and the pull request's results |
| `argocd` | mapping | one of `argocd` or `fleet` | How to launch with Argo CD; see [Argo CD](#argo-cd) |
| `fleet` | mapping | one of `argocd` or `fleet` | How to deliver to a fleet of hosts over SSH; see [Fleet](#fleet) |
| `rollout` | mapping | none | An Argo Rollouts rollout to wait for as well; see [Rollout](#rollout) |
| `on_cancel` | text | `leave` | `leave`, or `abort`: when the run is cancelled by hand while the deployment is open, abort the rollout. `abort` needs `rollout` |

The keys `revision` and `source` (syncing to a revision without a commit) are refused as not
available yet. Two deploy steps of the same service and environment must be ordered by `needs`.

#### Argo CD

<!-- keys: argocd -->
| Key | Type | Default | Description |
|---|---|---|---|
| `application` | Kubernetes name | required | The Argo CD application |
| `write_back` | mapping | required | The commit to make; see [Write back](#write-back) |
| `sync` | mapping | `request: auto`, `windows: wait` | Whether and how to ask Argo CD to sync; see [Sync](#sync) |
| `health` | text | `application`, or `resources` when `sync.resources` is set | `application`: the application's sync and health decide. `resources`: only the resources under `sync.resources` decide |

#### Fleet

A `fleet` block delivers to hosts (virtual machines or bare metal) instead of through Argo CD. A runner reaches each
host over SSH with a key from a secret store (never written in the file), takes the host out of the load balancer's
rotation (drains it), changes it, health-checks it with `check`, and puts it back, in batches of `max_unavailable`. A
failed check returns every touched host to its previous release and stops. The hosts, their pinned public keys and their
load balancer names are the environment's inventory (schema 50), not part of the pipeline. A runner runs the step with
`launchway fleet run`; the server does not schedule fleet steps yet and refuses a Flight (run) that has one.

<!-- keys: fleet -->
| Key | Type | Default | Description |
|---|---|---|---|
| `method` | text | `systemd` | `systemd`: a release artifacts run by a systemd unit. `bootc`: an operating-system image, switched to by digest, staged, then booted |
| `strategy` | text | `rolling` | `rolling`: in place, in batches. `pathfinder`: a second group of hosts takes 10, 50, then 100 percent of the traffic by weights, verified between steps (method `systemd` only) |
| `service` | name | the step's `service` | The systemd unit (method `systemd`) |
| `artifact` | path | required for `systemd` | The file to install, inside the workspace |
| `image` | [value](#value-forms) | required for `bootc` | The image by digest, `name@sha256:...`; a tag is refused because it can move |
| `max_unavailable` | number | `1` | How many hosts change at once, 1 to 100; with a load balancer it must leave one host serving |
| `drain` | duration | `30s` | The longest to wait for in-flight requests before a host is changed |
| `check` | [check](../guide/verification.md#the-built-in-health-proof) | required | The health check made on each host before it is admitted; its `url` is a path such as `/healthz` |
| `traffic` | mapping | required unless `allow_no_traffic` | The load balancer; see below |
| `ssh` | mapping | required | `{ key: { store, key, field } }`: the key the runner reaches hosts with, by reference |
| `pathfinder` | mapping | none | For `strategy: pathfinder`; see below |
| `allow_no_traffic` | yes or no | `false` | Accept that hosts are unavailable while they change because there is no load balancer |

<!-- keys: fleet-traffic -->
| Key | Type | Default | Description |
|---|---|---|---|
| `provider` | text | required | `haproxy`: its runtime API drains hosts and sets weights without a reload |
| `admin` | text | required | The admin socket: `unix:/path` or `tcp:host:port`. It controls the balancer, so it must never be open to a network |
| `url` | text | none | The balancer's own address, `http://host:port`; required for a canary, which verifies each step by calling the `check` through it |

<!-- keys: fleet-pathfinder -->
| Key | Type | Default | Description |
|---|---|---|---|
| `steps` | list of numbers | `[10, 50, 100]` | The new group's share of traffic in percent, rising, ending at most at 100 |
| `bake` | duration | `30s` | How long each step is watched before it is judged |
| `watch` | duration | none | Post-launch watch after 100 percent; the old group stays at weight 0 for the way back |
| `stable_group` | name | `stable` | The inventory group serving now |
| `new_group` | name | `new` | The inventory group that gets the release |

#### Write back

<!-- keys: write-back -->
| Key | Type | Default | Description |
|---|---|---|---|
| `repo` | name | required | A repository the launch runner's configuration names ([`deploy.repos`](runner-config.md#deploy)). `^[a-z0-9][a-z0-9_-]{0,62}$` |
| `branch` | branch name | required | The branch to commit to |
| `changes` | list | required | The edits to make, at least 1 and at most 50; see [Changes](#changes) |

#### Changes

Each change edits one file: either every reference to an image gets a tag or a digest, or the
scalar at a YAML path gets a value. Comments and layout are kept.

<!-- keys: change -->
| Key | Type | Default | Description |
|---|---|---|---|
| `file` | path | required | The file, relative to the repository's root, without `..` or a leading `/` |
| `image` | image name | with `tag` or `digest` | The image whose references change, such as `team/shop`. A file with no reference to it is an error |
| `tag` | [value](#value-forms) | | The new tag |
| `digest` | [value](#value-forms) | | The new digest, such as `{ output: image.digest }`: references become `image@sha256:...`, which nobody can move. With a `tag` as well, they become `image:tag@sha256:...`: readable and pinned |
| `format` | text | from the values given | `tag`, `digest` or `tag_and_digest`. Without it a tag alone writes the tag, a digest alone pins by digest, and both write `image:tag@sha256:...`. Rolling back restores the previous text exactly, both parts |
| `set` | YAML path | with `value` | The scalar to change, such as `image.tag` |
| `value` | [value](#value-forms) | | Its new value |

#### Sync

<!-- keys: sync -->
| Key | Type | Default | Description |
|---|---|---|---|
| `request` | text | `auto` | `auto` (ask only if the application does not sync by itself), `always` or `never` |
| `resources` | list | the whole application | Sync, and judge, only these; at most 50; see [Sync resources](#sync-resources) |
| `prune` | boolean | `false` | Prune resources Git no longer has |
| `windows` | text | `wait` | While an Argo CD sync window does not allow the sync: `wait` (until the deadline) or `fail`. Windows are never overridden |
| `refresh` | text | `ask` | `ask`: while the step waits for Argo CD to notice its commit, the launch runner asks Argo CD to re-read the repository (a hard refresh of the Application, and of its parent when the step changes the Application's own manifest), again and again with a growing pause, and says so in the step. A refresh is not a sync: it changes nothing in the cluster, so `request: never` does not forbid it. It needs the right to patch the Application; without it the step keeps waiting and says which refresh to request (`argocd app get NAME --hard-refresh`). `never`: it asks for nothing, and the step waits for Argo CD to look by itself, which can take minutes |
| `leftovers` | text | `report` | With pruning off, objects an earlier render made that the release no longer renders stay in the cluster. Hook objects of the current render (`helm.sh/hook`, the controller's own hooks, including those a delete policy leaves in place), their Jobs and pods, objects owned by something the release renders, and objects without the release's tracking identity are never leftovers. `report`: the deployment is delivered and shown as "delivered, with a problem to fix" (phase `leftovers`) when any leftover is security-relevant (NetworkPolicy, Role, RoleBinding, ClusterRole, ClusterRoleBinding, ServiceAccount, Ingress and route kinds, Secret); `warn`: only a note. Leftovers never fail the step and never cause a roll back (`fail` is accepted as an older spelling of `report`). Nothing is deleted |

#### Sync resources

<!-- keys: sync-resource -->
| Key | Type | Default | Description |
|---|---|---|---|
| `kind` | text | required | As Kubernetes writes it, such as `Rollout` or `Deployment` |
| `name` | Kubernetes name | required | The resource's name |
| `namespace` | namespace | none | The resource's namespace |
| `group` | API group | known for common kinds | Required for kinds other than `Rollout`, `AnalysisTemplate` (`argoproj.io`), `Deployment`, `StatefulSet`, `DaemonSet`, `ReplicaSet` (`apps`), `Job`, `CronJob` (`batch`), `Ingress` (`networking.k8s.io`), and `Service`, `ConfigMap`, `ServiceAccount`, `PersistentVolumeClaim` (core, empty) |

#### Rollout

<!-- keys: rollout-ref -->
| Key | Type | Default | Description |
|---|---|---|---|
| `name` | Kubernetes name | required | The rollout's name |
| `namespace` | namespace | required | Its namespace |
| `until` | text | `healthy` | `healthy`, or `paused`: end the step at the rollout's first indefinite pause. With `paused`, a [`kind: rollout`](#kind-rollout) step naming this deployment must carry it on |
| `pauses` | text | `wait` | What to do at an indefinite pause on the way to healthy: `wait` (a person promotes from the Flight (run) page), `promote` (promote each such pause once) or `fail`. Not with `until: paused` |
| `unverified` | boolean | `false` | Say that real traffic may reach the new version before a verify step proved it. Without it, `launchway validate` warns when a rollout has no verify step watching it, or when the deploy step waits until the rollout is healthy (after real traffic arrived). See [testing before real traffic](../guide/testing-before-real-traffic.md) |

The key `target` (a rollout on another target) is refused as not available yet.

### Kind roll back {#kind-rollback}

A roll back step reverts what its deploy step committed, asks Argo CD to sync if it must, and waits
until the previous version is healthy. It runs if and only if its deployment was made and one of
the steps it needs did not succeed; otherwise it is skipped as not needed. `timeout` defaults to
`15m`, from `1m` to `24h`. It takes no `when`.

<!-- keys: kind-rollback -->
| Key | Type | Default | Description |
|---|---|---|---|
| `deployment` | step name | required | The deploy step it rolls back. It must need that step, directly or not; a deploy step has at most one roll back step |
| `abort_first` | boolean | `false` | Emergency rollback the deployment's rollout first, then revert. Needs a `rollout` on the deploy step |

`needs` is required: the steps that guard the deployment. None of them, directly or not, may run
after failures (`when.upstream: failed` or `always`), and a roll back cannot need another roll back.

### Kind rollout

A rollout step acts on the Argo Rollouts rollout of a deployment and then watches it. `timeout`
defaults to `30m`, from `1m` to `24h`. It takes no `when`: it runs when the steps it needs have
succeeded, and none of them, directly or not, may run after failures.

<!-- keys: kind-rollout -->
| Key | Type | Default | Description |
|---|---|---|---|
| `deployment` | step name | required | The deploy step whose rollout it acts on. It must need that step, directly or not, and that step must name a `rollout` |
| `action` | text | required | `promote` (past an indefinite pause), `promote-full` (skip the remaining steps and analyses), `abort` or `retry` (after an abort) |
| `until` | text | `healthy` | `healthy`, or `paused`: watch until the next indefinite pause. Not for `abort` |
| `pauses` | text | `wait` | As for a deploy step's [`rollout.pauses`](#rollout). Not for `abort`, nor with `until: paused` |

`needs` is required. A rollout step cannot come after a roll back step.

<!-- validate -->
```yaml
pipeline: shop
on:
  push: { branches: [main] }
steps:
  build:
    image: alpine:3.22
    run: echo tag=1.4.2 >> "$LAUNCHWAY_OUTPUTS"
  deploy-prod:
    kind: deploy
    needs: build
    when: { branch: main }
    environment: prod
    service: shop
    version: { output: build.tag }
    timeout: 30m
    argocd:
      application: shop
      write_back:
        repo: gitops
        branch: main
        changes:
          - { file: apps/shop/rollout.yaml, image: team/shop, tag: { output: build.tag } }
          - { file: helm-values/shop.yaml, set: image.tag, value: { output: build.tag } }
      sync:
        request: auto
        resources:
          - { kind: Rollout, name: shop, namespace: shop }
        prune: false
        windows: wait
    rollout: { name: shop, namespace: shop, until: paused }
    on_cancel: abort
  canary-smoke:
    image: curlimages/curl:8.10.1
    needs: deploy-prod
    run: ./ci/smoke.sh http://shop-canary.shop.svc
  approve-full:
    kind: approval
    needs: canary-smoke
    deployment: deploy-prod
    message: "The canary passed its smoke test. Promote shop to 100%?"
  promote:
    kind: rollout
    needs: approve-full
    deployment: deploy-prod
    action: promote
    until: healthy
  rollback-prod:
    kind: rollback
    deployment: deploy-prod
    needs: [promote]
    abort_first: true
```

### Kind verify

A verify step watches a deployment (or an environment) for a window of time, reads its metrics and
logs from [health sources](runner-config.md#health-sources) an operator configured, and decides
**passed**, **failed** or **inconclusive** with built-in statistics. It runs no script: a launch
Runner next to the monitoring systems reads the data. `timeout` defaults to the delay and the
window plus an hour, and must leave room for the delay, the window and a minute more; at most
`24h`. It may be in a template (see [Template steps](#template-steps)); it cannot be in a loop. It needs a server that knows verify steps (schema
19). See [Verifying a deployment](../guide/verification.md) for how the verdict is reached.

<!-- keys: kind-verify -->
| Key | Type | Default | Description |
|---|---|---|---|
| `deployment` | step name | one of `deployment` or `environment` with `service` | The deploy step whose deployment to watch: its environment, service and pods |
| `environment` | name | | Instead of `deployment`: the environment to watch, with `service` |
| `service` | name | | The service to watch, with `environment` |
| `delay` | duration | `0s` | Before the first interval, to let the new version warm up. At most `1h` |
| `duration` | duration | `10m` | The window to watch: a whole number of intervals, at most `6h` |
| `interval` | duration | `1m` | How often readings are taken and judged, at least `10s`. At most 120 intervals fit in the window |
| `sensitivity` | text | `medium` | `low`, `medium` or `high`: how large a deviation must be to fail (high fails on smaller ones) |
| `baseline` | whole number or `false` | `3` | How many earlier passed verifications of the same environment and service to compare with, 0 to 10. `false` or `0` compares with none |
| `on_fail` | text | `fail` | `fail` (the step fails, and a roll back step that needs it then runs), `abort` (also abort the deployment's rollout at once) or `rollback` (abort the rollout if there is one, and leave the revert to the deployment's roll back step, which must need this step) |
| `on_inconclusive` | text | `fail` | `fail`, `pass` or `pause` (wait for a person to mark it passed or failed, like an approval) |
| `params` | mapping | none | Typed values the queries use as `{{name}}`, at most 30: `{ run: sha }`, `{ input: name }`, `{ output: step.key }`, or `{ deployment: fact }` with a fact of the deployment (`canary_hash`, `stable_hash`, `namespace`, `rollout`, `application`, `version`, `previous_version`, `environment`, `service`). Names start with a lower-case letter and use letters, digits and `_`; `start` and `end` are filled in by the launch runner |
| `metrics` | list | none | At most 20 metrics to read and judge; see below. At least one of `metrics` and `logs` is required |
| `logs` | list | none | At most 10 log queries to read, cluster and compare; see below |
| `model` | text | none | A model of the server's `ai.models`, to explain the verdict. See [AI models](../guide/ai.md) |
| `decide` | text | `statistics` | `statistics`, or `model-assisted`: the model may turn a pass into inconclusive or a fail, never a fail into a pass. Needs `model` |

The step's outputs are `verdict` and `summary`. A placeholder in a query is checked and escaped for
the language it goes into, or sent as a typed parameter (SQL); one outside a quoted string is
refused when the pipeline is checked. Every placeholder a query uses must be under `params`.

Each metric in `metrics`:

<!-- keys: verify-metric -->
| Key | Type | Default | Description |
|---|---|---|---|
| `name` | name | required | Lower-case letters, digits, `-` and `_`, starting with a letter; unique among metrics and logs |
| `source` | text | required | A health source of the server's `verification.sources` |
| `query` | text | | The query in the source's language (PromQL, or an Elasticsearch query as JSON), at most 8 KiB. Exactly one of `query` or `statement` |
| `stable_query` | text | none | The same for the stable version, read in the same interval to compare with |
| `statement` | text | | For ClickHouse, PostgreSQL and HTTP sources: the name of a statement the source's operator wrote |
| `index` | text | | For Elasticsearch and OpenSearch: the index to search |
| `check` | mapping | | Instead of `query`: a call the launch runner makes itself to the service, see below. The metric is then the share of calls that answered as expected, which is lower-is-worse and must reach the check's `success`; `source` names a source of type `check` |
| `direction` | text | `higher-is-worse` | `higher-is-worse`, `lower-is-worse` (throughput, say) or `either` |
| `max` | number | none | A fixed upper bound |
| `min` | number | none | A fixed lower bound. Not above `max` |
| `fail_fast` | mapping | none | `{ max, min }`: a reading beyond these fails the whole verification at once |
| `failures` | whole number | `2` (`1` when the window has one interval) | Failing intervals in a row that fail the metric, 1 to 120 |
| `min_intervals` | whole number | half the intervals | Intervals with data a metric needs, or the verification is inconclusive, 1 to 120 |
| `min_points` | whole number | `1` | Readings an interval needs to count as having data, 1 to 500 |
| `step` | duration | `30s` | The resolution of the readings, `5s` to `1h` |
| `baseline` | boolean | `true` | `false` turns the comparison with earlier verifications off for this metric |

A `check` is the built-in health proof. The launch runner calls the address again and again while
each interval runs (not afterwards) and records every call. Nothing has to scrape the service
first. See [the health proof](../guide/verification.md#the-built-in-health-proof) for examples and
the limits the launch runner enforces.

<!-- keys: verify-check -->
| Key | Type | Default | Description |
|---|---|---|---|
| `kind` | text | `http` | `http`, or `tcp` (the call only connects; there is no gRPC health check yet) |
| `url` | text | required | `http://host:port/path` or `https://...`; for `tcp` `host:port`. A Service address such as `api.shop.svc.cluster.local:8080`. No user, no password, no placeholders |
| `method` | text | `GET` | `GET` or `HEAD`: a health check never changes anything |
| `status` | list | `[2xx]` | The statuses that count as healthy: `200`, a class such as `2xx`, or a range such as `200-299` |
| `body_contains` | text | none | Text the first 64 KiB of the answer must contain |
| `json` | mapping | none | `{ path, equals }`: the answer is JSON and the value at the dotted path (numbers index arrays) equals the text |
| `headers` | mapping | none | Headers sent as written, at most 10. `Host` sets the request's host, for a service that routes by it. `Authorization` and `Cookie` are refused here |
| `secret_headers` | mapping | none | Header name to a secret reference (`store`, `key`, `field`); the launch runner reads the value for each interval and it is never shown or recorded |
| `timeout` | duration | `5s` | One call, 1s to 30s |
| `max_latency` | duration | none | The slowest answer that counts as healthy: a slower one fails the call even when its status and body are right. 1ms or more, within the timeout |
| `every` | duration | `5s` | The time between calls, at least `1s`; an interval of `30s` makes six calls |
| `success` | number | `1` | The share of calls in an interval that must be healthy, above 0 and at most 1. `0.95` allows one failure in twenty. It becomes the metric's `min` unless the metric sets its own bounds |
| `server_name` | text | | The name to verify in the TLS certificate, when the address is not that name |
| `insecure_tls` | boolean | `false` | Skip the certificate check. Refused unless the launch runner's source sets `allow_insecure_tls` |

<!-- keys: verify-check-json -->
| Key | Type | Default | Description |
|---|---|---|---|
| `path` | text | required | A dotted path into the JSON answer |
| `equals` | text | required | The text the value there must equal |

Each log query in `logs`:

<!-- keys: verify-log -->
| Key | Type | Default | Description |
|---|---|---|---|
| `name` | name | required | As for a metric |
| `source` | text | required | A health source, such as Loki, ClickHouse or Elasticsearch |
| `query` | text | | The query in the source's language (LogQL, or an Elasticsearch query as JSON). Exactly one of `query` or `statement` |
| `stable_query` | text | none | The same for the stable version |
| `statement` | text | | The name of a statement the source's operator wrote |
| `index` | text | | For Elasticsearch and OpenSearch: the index to search |
| `errors` | text | `auto` | `auto`: clusters whose lines have words such as error, exception or panic are errors; `all`: the query selects only errors |
| `max_lines` | whole number | `5000` | Lines read per interval, 1 to 50000, within the source's own limit |
| `baseline` | boolean | `true` | `false` turns the comparison with earlier verifications off |

<!-- validate -->
```yaml
pipeline: shop
on:
  push: { branches: [main] }
steps:
  build:
    image: alpine:3.22
    run: echo tag=1.4.2 >> "$LAUNCHWAY_OUTPUTS"
  deploy-prod:
    kind: deploy
    needs: build
    environment: prod
    service: shop
    version: { output: build.tag }
    argocd:
      application: shop
      write_back:
        repo: gitops
        branch: main
        changes:
          - { file: apps/shop/rollout.yaml, image: team/shop, tag: { output: build.tag } }
    rollout: { name: shop, namespace: shop, until: paused }
  verify-canary:
    kind: verify
    needs: deploy-prod
    deployment: deploy-prod
    delay: 1m
    duration: 10m
    interval: 1m
    on_fail: abort
    on_inconclusive: pause
    params:
      ns: { deployment: namespace }
      canary: { deployment: canary_hash }
    metrics:
      - name: error-rate
        source: prometheus
        query: 'sum(rate(http_requests_total{namespace="{{ns}}",pod_template_hash="{{canary}}",code=~"5.."}[1m]))'
        max: 0.01
        fail_fast: { max: 0.2 }
    logs:
      - { name: app, source: loki, query: '{namespace="{{ns}}", pod_template_hash="{{canary}}"}' }
  promote:
    kind: rollout
    needs: verify-canary
    deployment: deploy-prod
    action: promote-full
  rollback-prod:
    kind: rollback
    deployment: deploy-prod
    needs: [promote]
    abort_first: true
```

### Kind ai

An ai step asks a model one question: instructions, a prompt and inputs taken from earlier steps'
outputs and artifacts. It runs no script. The runner makes the call with a key from its own secret
stores (`ai: true` in its configuration); the key never enters a step's container. The model's
answer is untrusted text: it can become the step's outputs and an artifact, never run anything. The
model must be one of the server's [`ai.models`](server-config.md#ai-models) that the Repository may
use. `timeout` defaults to `10m`, from `10s` to `1h`. It may be in a template, where `model`, `instructions` and `prompt` may be `{ param: … }` and its inputs name steps of the same template; the model is checked against the server's `ai.models` after expansion. It cannot be in a loop, and
takes no `run`, `image`, `env`, `secrets`, `artifacts`, `reports` or `fetch`. It needs a server that
knows ai steps (schema 19). See [AI models](../guide/ai.md).

<!-- keys: kind-ai -->
| Key | Type | Default | Description |
|---|---|---|---|
| `model` | text | required | The model's name in the server's `ai.models` |
| `instructions` | text | none | The system prompt, at most 64 KiB |
| `prompt` | text | required | What to ask, at most 64 KiB |
| `inputs` | list | none | At most 20 inputs the model is given; see below |
| `schema` | mapping | none | A JSON schema, written as a mapping, the answer must follow; the top level is `type: object`. At most 16 KiB. Each top-level property of a string, number, integer or boolean type becomes an output |
| `max_tokens` | whole number | `2048` | The most the model may write, 1 to 128000 (the operator's own limit for the model may be lower) |
| `temperature` | number | the model's own | 0 to 2. Only for OpenAI-compatible models; Anthropic models refuse sampling settings |

An ai step's outputs are `text`, `model`, `input_tokens` and `output_tokens`, and with a `schema` its
properties. The whole answer is kept as the artifacts `response` (`response.txt`, and
`response.json` with a schema). An answer that does not follow the schema fails the step.

Each input in `inputs`:

<!-- keys: ai-input -->
| Key | Type | Default | Description |
|---|---|---|---|
| `label` | text | the source's name | What the input is called in the prompt: letters, digits, spaces, `_`, `.` and `-`, at most 60 characters; unique in the step |
| `output` | `step.key` | | An output of a step this one needs. One of `output` or `artifact` |
| `artifact` | `step/name` | | An artifact a step this one needs kept |
| `file` | path | every file | With `artifact`: one file of it, without `..` or a leading `/` |
| `max_bytes` | whole number | `65536` | How much of it is sent, 1 to 1048576; more is cut, saying so |

<!-- validate -->
```yaml
pipeline: release-notes
steps:
  changes:
    image: alpine/git:2.47.2
    run: |
      mkdir -p out
      git log --format='%h %s' -n 50 > out/commits.txt
    artifacts:
      - { name: log, paths: [out/commits.txt] }
  notes:
    kind: ai
    needs: changes
    model: local
    instructions: You write short release notes for operators. Plain words, no marketing.
    prompt: Write the release notes for these commits, and say how risky the release looks.
    inputs:
      - { artifact: changes/log, file: out/commits.txt, label: commits, max_bytes: 32768 }
    schema:
      type: object
      properties:
        notes: { type: string }
        risk: { type: string, enum: [low, medium, high] }
      required: [notes, risk]
    max_tokens: 800
  publish:
    needs: notes
    image: alpine:3.22
    run: printf '%s\n' "$LAUNCHWAY_NEEDS_NOTES_NOTES" > RELEASE_NOTES.md
```

## Runner {#runner}

`runner` says which runners may run the pipeline's steps. It is written once, for the whole
pipeline, because a Flight's steps share the workspace of the runner that took its first step. It
needs a server that knows runner pools; see
[runners on other machines and clusters](../guide/runner-identity.md). Name a pool, labels, or both.

<!-- keys: runner -->
| Key | Type | Default | Description |
|---|---|---|---|
| `pool` | name | any pool that serves the Repository | One of the server's [runner pools](server-config.md#runner-pools); it must serve the Repository. Lower-case letters, digits, `.`, `_` and `-` |
| `labels` | list | none | Labels a runner must all have, from its join token and its own [`labels`](runner-config.md). At most 16, each written as a pool name is |

A Flight that no runner may take says why on its page: no pool serves the Repository, the pool it asks for
does not, or none of the runners seen lately has the labels or accepts it.

<!-- validate -->
```yaml
pipeline: model-training
runner: { pool: gpu, labels: [cuda] }
steps:
  train:
    image: python:3.13
    run: python train.py
```

### A runner for one step {#a-runner-for-one-step}

`runner` on a step gives that step a runner and a workspace of its own, so one run can build or
test on different platforms. The step gets a fresh checkout of the Flight's commit on any runner
that has the pool and labels (and the features the step needs), shared with no other step; files
travel between such steps only through [`artifacts` and `fetch`](#fetch). Steps without `runner`
keep the Flight's shared workspace and the top-level [`runner`](#runner), exactly as before,
and a step with its own runner neither takes over the Flight's runner nor waits for it. Not on image,
launch, roll back, rollout, approval, verify, ai or `uses` steps (an ai step already runs on any
Runner that calls models).

<!-- keys: step-runner -->
| Key | Type | Default | Description |
|---|---|---|---|
| `pool` | name | any pool that serves the Repository | A build pool that serves the Repository and the event. In a template it may be `{ param: name }` |
| `labels` | list | none | Labels a runner must all have. In a looped step an item may be `{ each: key }` (with `format`); in a template the list may be `{ param: name }` |

A retry of the step reuses its workspace; a step whose labels no runner has waits ("waiting for a
Runner with labels arm64") and does not hold back steps that do not need it. A pool that does not
exist or does not serve the Repository makes the pipeline invalid when the run is created.

<!-- validate -->
```yaml
pipeline: two-platforms
steps:
  build:
    for_each: { arch: [amd64, arm64] }
    runner: { labels: [ { each: arch } ] }
    image: golang:1.25
    run: go build -o out/app .
    artifacts: [ { name: binary, paths: [out/app] } ]
  package:
    needs: build
    image: alpine:3.22
    run: ls dist
    fetch: [ { from: build, name: binary, into: dist } ]
```

## Resources

`resources` says how much CPU and memory a step needs. Without it a step gets the installation's
default for its kind, which an administrator keeps in the database (see
[`launchway step-resources`](cli.md#launchway-step-resources) and `GET /api/v1/step-resources` in the
[HTTP API](http-api.md)); the defaults that a new installation starts from are in the table below.
Only a step that runs a script (kind `step`) takes it: an image step is built by the builder, whose
memory is set where the builder is deployed, launch, rollout, roll back, verify and ai steps run in
the runner itself, and an approval runs nothing. A step that uses a template sets the resources of
the template's stages in two ways: `resources` on the step is the default of every stage that runs a
script and writes none of its own, and `stages: { test: { resources: { memory: 6Gi } } }` sets one
stage's. A key a stage writes itself comes first, then the key under `stages`, then the step's
`resources`; each key (`cpu`, `cpu_limit`, `memory`, `memory_limit`) is settled on its own.

```yaml
steps:
  ci:
    uses: launchway/go-service
    resources: { memory: 3Gi }                       # every script stage
    stages:
      test: { resources: { cpu: 4, memory: 8Gi } }   # this stage only
```

Each of CPU and memory has an amount the step is **promised** (`cpu`, `memory`: the scheduler keeps
that much free for it) and a **limit** (`cpu_limit`, `memory_limit`: the most it may use). A limit
left out is the same as the amount promised, so `memory: 6Gi` is a step that is given 6 GiB and is
stopped, not slowed down, if it uses more. Where a step writes anything about CPU (or memory), the
default's CPU (or memory) is not used at all; what it leaves out of its own is filled in as the table
says.

<!-- keys: step-resources -->
| Key | Type | Default | Description |
|---|---|---|---|
| `cpu` | quantity | the default's | CPU promised, such as `500m`, `2` or `0.5`; at least `1m` |
| `cpu_limit` | quantity | `cpu` | The most CPU the step may use. Not below `cpu` |
| `memory` | quantity | the default's | Memory promised, such as `512Mi`, `6Gi` or `2G` (`Ki` `Mi` `Gi` `Ti` are powers of 1024, `k` `M` `G` `T` of 1000) |
| `memory_limit` | quantity | `memory` | The most memory the step may use; above it the step is killed. Not below `memory` |

<!-- validate -->
```yaml
pipeline: compile
steps:
  build:
    image: golang:1.27
    run: go build ./...
    resources: { cpu: 4, memory: 6Gi }
  test:
    image: golang:1.27
    needs: build
    run: go test ./...
    resources: { cpu: 1, cpu_limit: 8, memory: 2Gi, memory_limit: 6Gi }
```

**Defaults.** A new installation starts with these for kind `step`, and an administrator changes
them without a restart; a change applies to the next step that starts, on a Kubernetes runner that makes a pod
for each step (with `pod: per-run`, to the next pod a Flight starts: its pod is made once, for its first step, and kept
for the others). The values live in the database, so every server of
an installation agrees.

**Upgrading does not change your pipelines.** An installation that is upgraded from a release before
step resources starts with nothing sized: every kind's default is empty, so a step that writes no
`resources` gets what the namespace gives, as it did before (a step that does write `resources` is
sized as written). To adopt the recommended values below, an administrator runs
`launchway step-resources set-default step --recommended` (or `PUT /api/v1/step-resources/defaults/step`
with `{"recommended": true}`, or the MCP tool `set_step_resource_default`), or sets values of their
own with `--cpu`, `--cpu-limit`, `--memory` and `--memory-limit`. `launchway step-resources get`
shows what an installation has; `updated_by` says `seed` for a new installation and `upgrade` for an
upgraded one until someone changes it. The recommended values are:

| Setting | Recommended | Meaning |
|---|---|---|
| `cpu`, `cpu_limit` | `1`, `4` | A step is promised one CPU and may use four |
| `memory`, `memory_limit` | `2Gi`, `6Gi` | A step is promised 2 GiB and may use six |
| `max_cpu`, `max_memory` | not set | The most any step may ask for, on the installation |
| `memory_per_thread` | `1Gi` | The memory one parallel job is assumed to need (see below) |

**Steps that share an image share a container.** A Flight's steps that use the same image run in one
container, so on Kubernetes the container gets the largest of what its steps ask for, and every
step in it may use that much. A container written under `containers` with its own `cpu` or `memory`
counts as asking for them.

**Parallelism follows the memory.** A container that may use 2 GiB but sees 32 CPUs makes `go build`
start about 32 compilations and run out of memory. So alongside the limits, Launchway tells the
tools how many jobs to start: the smaller of the CPUs it may use (rounded up) and its memory limit
divided by `memory_per_thread`, never fewer than one. It sets `GOMAXPROCS` (which `go build` also
uses for how many packages it compiles at once), `MAKEFLAGS=-jN`, `CARGO_BUILD_JOBS`,
`CMAKE_BUILD_PARALLEL_LEVEL`, `UV_THREADPOOL_SIZE` and, for your own scripts,
`LAUNCHWAY_PARALLELISM`. A variable the step sets under `env` is left as it wrote it. With the
starting defaults that is 4 jobs; `memory: 6Gi` with no CPU written is 4 as well, and
`cpu: 16, memory: 6Gi` is 6.

**Automatic memory.** A step that writes no memory of its own (no `memory` or `memory_limit` in its
`resources`, in its stage's, in its plan's, and no `memory` on its container under `containers`) does
not have to be sized by hand. Each attempt is measured (see `launchway runs usage`), and when the
installation sizes steps at all (its default for the kind has a memory), the server reads the highest
memory use of the step's last 20 measured attempts on the same pipeline of the same Repository and the
same branch family (`main` is its own family; `feat/a` and `feat/b` are the family `feat`). From 3
attempts on it takes the 95th percentile, adds a quarter, rounds up to 64Mi and gives the step that,
promised and as its limit. It never gives less than the installation's default, so learning only
raises; it never gives more than the installation's `max_memory` (twice the default's limit where none
is set). A step killed for memory (exit 137, with the runner's explanation) that was sized this way is
run once more with twice the memory it had, within the same cap, and its log says so; a second kill
fails the step. A step that writes its own memory is never changed and never run again for memory.
The step's log says where its memory came from, and so do the Flight page, `runs show` and
`GET /api/v1/runs/{id}/usage`: *declared in the pipeline file*, *learned from N runs*, *default*, or
*raised after a memory kill*. CPU is not learned.

**Where it is applied.** Kubernetes sets the pod's requests and limits. Podman and Docker run each
step with `--memory`, `--memory-reservation` and `--cpus`. The host executor cannot limit anything:
a step that writes `resources` there is refused with a message saying so. A step that does not
(another step that uses the same image may) runs, the defaults are not applied, and its log has one
line, "resources not enforced on the host executor", saying what it would have been given. The runner log says what each container was given.

**Checks.** `launchway validate` checks the quantities. A run is refused when it is created if a
step asks for more than the installation's `max_cpu` or `max_memory`, the message naming the step,
the value and the limit. On Kubernetes the executor checks again before it creates the pod, against
the namespace's LimitRange (the container's and the pod's maximum) and ResourceQuota, and against
the runner's own `kubernetes.max_cpu` and `kubernetes.max_memory`; the step then fails at once with
a message naming which of them it exceeds. That applies to what the step, or the container under
`containers`, asked for. A default that the installation chose never fails a step: if it is above
what the runner or the namespace allows one container, the runner lowers it to the most allowed
(the runner's `kubernetes.max_cpu` and `kubernetes.max_memory`, and each LimitRange's container
maximum) and writes one line to the step's log saying what it lowered and why. A step that asks for
memory only is held to its memory, and its CPU default is lowered if need be, and the other way
round.

**What a step really used.** Whatever a step asks for, the runner measures what it uses: the most
memory and the most CPU of its container, read from the container's cgroup (cgroup v2 `memory.peak`
and `cpu.stat`, or the v1 equivalents), the same for every language. The Flight page shows it next to
each step (`reserved 4.0Gi, used 1.1Gi peak`), `launchway runs show` and the API's `usage` field give
it, and the step's log ends with it. Nothing is read from the cluster's metrics API, so no extra
permission is needed on Kubernetes. A step that could not be measured says `use not measured` and why.

## Workspace {#workspace}

On Kubernetes a step runs in a pod of its own, and the runner carries the Flight's workspace from one step's pod to the
next's. A step's declared [caches](../guide/build-caches.md) are never carried that way: each is restored into the step's
own pod from the cache store and saved from there, so a cache of gigabytes does not also travel with the workspace. A
tree that is not a cache and that no later step needs from the earlier one (a dependency directory the step that needs it
installs itself, a build output nothing downstream reads) can be left out with `workspace.exclude`: what a step makes
there stays in that step's pod and is gone with it. Other executors ignore the hint, because their steps share one
directory anyway. A path left out is never in a later step's workspace, so list only what later steps do not read.

```yaml
workspace:
  exclude: [web/node_modules, docs/node_modules, backend/dist]
```

<!-- keys: workspace -->
| Key | Type | Default | Description |
|---|---|---|---|
| `exclude` | list of paths | none | Paths, globs as for [artifacts](../guide/artifacts.md) paths (a path names itself and everything under it), relative to the repository root, left out of the workspace that is carried between steps. At most 50, each at most 200 characters, no `..`, not absolute, not `!`, and not everything (`.`, `*`, `**`) |

## Lane

A lane makes runs take turns: at most one run of a lane goes at a time. A Flight that arrives while the
lane is held waits its turn, replaces the Flight that holds it, or is skipped. A lane belongs to one
Repository; two pipelines of a Repository that give their lanes the same `name` (and `per`) share one.

<!-- keys: lane -->
| Key | Type | Default | Description |
|---|---|---|---|
| `name` | name | the pipeline's name | The lane's name: lower-case letters, digits, hyphens and underscores, as a step's |
| `per` | list | none | What splits the name into separate lanes, so that runs of different branches do not wait for each other: `ref` (each branch, tag or pull-request ref), `pull_request` (each pull request) or `input:<name>` (each value of a `string` or `choice` [input](#inputs)) |
| `when_busy` | `wait`, `cancel` or `skip` | `wait` | What a Flight that arrives while the lane is held does. `wait`: it is created and queued, with no step queued, and starts when the run before it ends. `cancel`: the Flight that holds the lane and every Flight waiting for it are canceled, saying `replaced in lane … by run #N`, and the new Flight goes; a holder with an open deployment finishes it first, and the new Flight waits. `skip`: the new run is created and canceled at once, saying `skipped: lane busy (run #N)`; it appears in lists and status posts and runs no step |
| `queue` | `newest` or `all` | `newest` | For `wait`. `newest`: a newer run replaces an older one that is still waiting, which ends canceled saying `replaced in lane … by run #N`, so at most one Flight waits. `all`: every Flight waits, and they start in order |

Runs started by a push, a pull request, a schedule, a webhook or by hand are all subject to the lane.
A draft run never joins one, and a re-run does not either. A Flight that waits for its lane does not
count that time against its [`timeout`](#top-level-keys). Cancel a waiting run with the cancel button
(or `launchway runs cancel`): it leaves the line. Resuming a finished run of a lane is refused while
another Flight holds it, and takes the lane otherwise. A lane is released whenever its holder ends, however
it ends: a Flight that fails, is canceled or is lost to a server that died frees the lane, and a server that
finds a lane with runs waiting and no live holder starts the first of them.

A Flight that waits for an approval still holds its lane, until the approval is decided or expires (its
`timeout`, 24 hours by default), so runs behind it wait that long too. The Flight's own `timeout` does
not count that wait (see `timeout` in [top-level keys](#top-level-keys)), so only the approval's `timeout` ends it. If that is too long
for the lane, give the approval a shorter `timeout`, or put the approval in a pipeline of its own.
There is no key that lets a Flight give its lane up while it waits; that is on the backlog.

<!-- validate -->
```yaml
pipeline: release
lane:
  name: release
  per: [ref]        # one lane for each branch
  when_busy: wait
  queue: all        # every run goes, in turn
steps:
  ship:
    image: alpine:3.22
    run: ./ship.sh
```

`supersede: true` stays as the short form of `lane: { per: [ref], when_busy: cancel }` for runs
started by a push or a pull request; writing both is an error.

## Retry

`retry: 2` retries a failed step twice at once, whatever the cause. The mapping form adds a pause and
the causes worth retrying:

<!-- keys: retry -->
| Key | Type | Default | Description |
|---|---|---|---|
| `times` | whole number | required | Extra attempts after a failure, 0 to 10 |
| `wait` | duration | none | The pause before the first retry, `1s` to `1h`. The step is queued but not handed to a runner until it is over; the Flight page says `retrying in 20s (attempt 2 of 4)` |
| `backoff` | number | `1` | What the pause is multiplied by for each retry after the first, 1 to 10; no pause is longer than `1h`. Goes with `wait` |
| `on` | list of causes | every cause | The causes that are retried: `exit` (the script ended non-zero, and any failure that is none of the others), `timeout` (the step ran past its `timeout`) and `infrastructure` (the machinery failed: the image could not be pulled, the workspace or the fetched artifacts could not be prepared, or, only when `infrastructure` is listed here, a runner refused the step). A cause not listed fails the step at once. A runner states the cause itself (an older one sends none, and the server then works it out from the error text). An attempt lost to a failure of the infrastructure (a pod that disappeared, a runner that stopped responding) follows the same policy: it is tried again unless `on` leaves out `infrastructure`, after `wait` and `backoff`, and at most the server's `max_lost` times (3 by default), whatever `times` says, because `times` counts the step's own failures |

A step whose runner is lost, or whose secret store is unavailable, is run again whatever `retry` says,
a bounded number of times, as before. A step that fails its coverage threshold, is refused by a
policy or is rejected is never retried. In a template, `times`, `wait`, `backoff` and `on` may be
`{ param: name }`, and a `retry` written on the step that uses the template applies to the
template's steps that write none of their own. The failed attempt's cause is shown on the step, in
the API as `failure_cause`.

<!-- validate -->
```yaml
pipeline: flaky-integration
timeout: 2h
steps:
  integration:
    image: alpine:3.22
    run: ./integration.sh
    retry: { times: 3, wait: 20s, backoff: 2, on: [timeout, infrastructure] }
```

## When

`when` holds conditions; every condition written must hold for the step to run, and within one,
any listed value may match. It is a closed set of tests, not an expression language.

<!-- keys: when -->
| Key | Type | Default | Description |
|---|---|---|---|
| `branch` | pattern, one value or a list | none | The Flight's branch matches one. A tag run, a pull-request run and a run with no branch never match |
| `tag` | pattern, one value or a list | none | The Flight's tag matches one |
| `event` | one value or a list | none | The Flight's event is one of `push`, `manual`, `draft`, `pull_request`, `schedule`, `webhook` |
| `input` | input name | none | The step runs only if this [input](#inputs)'s value is one of `equals`. A `boolean` input alone means `equals: true`. A `list` input cannot be tested. Not in a template |
| `output` | `step.key` | none | The step runs only if this output of a step it needs (directly or through others) is one of `equals`. The step must be in `needs`, may not repeat (`for_each`) and may not be a step that uses a template. An output that was never written never matches, and the skip says which output was missing and what the step wrote instead: `the output "changed" of step scan was not set: scan did not write it (it wrote: other)`. Needs schema 24 |
| `equals` | one value or a list | `true` for a boolean `input` | The values `input` or `output` is compared with, as text: a boolean is written `true` or `false`. A condition tests an input or an output, not both |
| `changed` | [path patterns](#path-filters) | none | The step runs only if a file the Flight's change touched matches one. When the change is not known (the first push of a branch, a force-push, a Flight started by hand, by a schedule or by a webhook, a draft, more than 1000 files) the step runs. A step skipped by this is shown as skipped with the reason, and counts as passed for a pull request's required checks |
| `upstream` | text | `succeeded` | How the steps it needs must have ended: `succeeded` (all of them), `failed` (at least one failed, was cancelled, or was not run because of a failure) or `always` (whatever happened). The step then waits until every step it needs has ended |

In a [draft run](../glossary.md#draft-run) a step with a `when` runs only if its `event` names
`draft`, so `when: { branch: main }` alone does not run in a draft of `main`. A `when` that only says
`upstream` does not keep a step out of drafts. A deploy step, and an approval that names a
deployment, take no `upstream`. In a template, the lists may be `{ param: name }`.

A condition on an output reads what a step it needs wrote to `$LAUNCHWAY_OUTPUTS`; the step is
skipped (a skip by condition, which a re-run reuses) when the output differs, and the skip says what
the value was:

<!-- validate -->
```yaml
pipeline: output-example
steps:
  scan:
    image: alpine:3.22
    run: ./scan.sh   # writes changed=true or changed=false to "$LAUNCHWAY_OUTPUTS"
  fix:
    image: alpine:3.22
    needs: scan
    when: { output: scan.changed, equals: true }
    run: ./fix.sh
  lint:
    image: alpine:3.22
    on_failure: continue   # a failing lint is reported but does not fail the run
    run: ./lint.sh
  build:
    image: alpine:3.22
    needs: [fix, lint]
    when: { upstream: always }
    run: make
```

<!-- validate -->
```yaml
pipeline: cleanup-example
inputs:
  dry_run: { type: boolean, default: true }
steps:
  build:
    image: alpine:3.22
    run: make
  deploy:
    image: alpine:3.22
    needs: build
    when: { event: [push, manual], branch: main, input: dry_run, equals: false }
    run: ./deploy.sh
  notify-failure:
    image: alpine:3.22
    needs: [build, deploy]
    when: { upstream: failed }
    run: ./notify.sh
  cleanup:
    image: alpine:3.22
    needs: [build, deploy]
    when: { upstream: always }
    run: ./tear-down.sh
```

## For each

`for_each` repeats a step, or a step that uses a template, once for each combination of values.
It maps up to 5 keys to lists; key names match `^[a-z][a-z0-9_-]{0,39}$`. A list is written in
place, comes from a Flight input of type `list` (`{ input: name }`), or in a template from a parameter
of type `list` (`{ param: name }`). Lists produced by an earlier step while the Flight goes are not
available yet.

When a run is created the step becomes one step per combination, named
`<step>[<key>=<value>,...]` such as `test[python=3.12,os=debian]`, in the order the lists are
written. Each member receives its values as `LAUNCHWAY_EACH_<KEY>`, and
[`{ each: key }`](#value-forms) puts a value in its `image`, an `env` value or a `with` value. A
step that needs the loop needs every member.

- Values are 1 to 40 characters: letters, digits, `.`, `_`, `+` and `-`, starting with a letter or
  digit. Put other text around a value with `format`.
- `exclude` is a list of mappings from keys to values; a combination matching every key of an
  entry is left out. With every list written in place, an entry that matches nothing is an error.
- `add` is a list of whole combinations (every key of the loop, values from the same alphabet,
  allowed to lie outside the lists). They are appended after the cross product in the order
  written, take part in `max_parallel` and `fail_fast` like any member, and count toward the
  limit below. Members keep ids made of the loop keys only, so adding an entry never changes the
  id of a member the lists make. An entry that is already a combination of the lists, is left out
  by `exclude`, or is written twice is an error.
- `continue_for` is a list of entries matched like `exclude` entries (one or more keys). A matching
  member behaves as `on_failure: continue`: if it fails for good it ends as failed (allowed), the
  steps that need the loop treat it as succeeded and it does not trigger `fail_fast`. An entry
  that matches no member is an error. In a loop over a template, the template's steps that run a
  script or build an image are tolerated; other kinds of step cannot tolerate a failure. Members
  that `continue_for` does not select still stop the others.
- A loop has at most 64 combinations unless the server allows more
  ([`loops.max_members`](server-config.md#loops), at most 500), and a run at most 500 steps.
  An expanded step name may be at most 200 bytes.
- `serial: true` makes each member wait for the member before it (not for its rolls back, which are
  skipped when all went well), so the members go in the order of the lists and a failure ends the
  line: how the starters deliver through a Repository's environments. A loop over a template may hold
  approval, launch, verify and roll back steps.
- Approval, image, launch, roll back and rollout steps cannot be repeated. Fetching from a loop's
  members is not available yet.

The loop list forms are mappings with one key:

<!-- keys: loop-list-input -->
| Key | Type | Default | Description |
|---|---|---|---|
| `input` | input name | required | A Flight input of type `list`. Not in a template |

<!-- keys: loop-list-param -->
| Key | Type | Default | Description |
|---|---|---|---|
| `param` | parameter name | required | Templates only: a parameter of type `list` |

<!-- validate -->
```yaml
pipeline: python-matrix
inputs:
  systems: { type: list, default: [debian, alpine] }
steps:
  lint:
    image: python:3.13
    run: ruff check .
  test:
    needs: lint
    for_each:
      python: ["3.11", "3.12", "3.13"]
      os: { input: systems }
    exclude: [ { python: "3.11", os: alpine } ]
    add: [ { python: "3.14", os: debian } ]
    continue_for: [ { python: "3.14" } ]
    max_parallel: 3
    fail_fast: false
    image: { each: python, format: "python:%s" }
    env: { TARGET_OS: { each: os } }
    run: pytest
  summary:
    image: alpine:3.22
    needs: test
    run: echo "every combination passed"
```

## Value forms

Some values may be written in place or as a mapping with one of these closed forms.

### Output run and input values

Used by a deploy step's `version`, a change's `tag`, `digest` and `value`, an image step's
`build_args` and its tags' `tag`. Write a plain value, or exactly one of:

<!-- keys: value -->
| Key | Type | Default | Description |
|---|---|---|---|
| `output` | `step.key` | | An output of a step this step needs (directly, for a deploy step), such as `{ output: build.tag }` |
| `run` | text | | A fact about the Flight: `sha`, `short_sha`, `branch`, `tag`, `number` or `commit_time` (the commit's committer time in UTC, such as `2026-11-20T06:12:56Z`; read when the run is created and kept for re-runs; a run with no commit has none, and a pipeline that uses it is refused) |
| `input` | input name | | A Flight input of type `string`, `choice` or `number`. Not in a template |

A deploy step's `environment` may be a mapping with one key:

<!-- keys: value-environment -->
| Key | Type | Default | Description |
|---|---|---|---|
| `input` | input name | required | A `choice` input whose options are all environment names |

### Input values in with

A value under `with` may come from a Flight input. Not in a template.

<!-- keys: value-with-input -->
| Key | Type | Default | Description |
|---|---|---|---|
| `input` | input name | required | The Flight input, such as `{ input: environment }` |
| `format` | text | none | Text with exactly one `%s` where the value goes, and no other `%`. For `string` and `choice` inputs |

### Loop values

In a step with `for_each`, the `image`, an `env` value or a `with` value may be the member's value:

<!-- keys: value-each -->
| Key | Type | Default | Description |
|---|---|---|---|
| `each` | loop key | required | A key under the step's `for_each` |
| `format` | text | none | Text with exactly one `%s`, and no other `%`, such as `"python:%s"` |
| `field` | field name | none | For a list taken from a template parameter of type `objects`: the member's record's field to take instead of its name (`name` is the name itself). A record without the field is refused when the template is read, unless `default` is given |
| `default` | text | none | With `field`: what to take when the member's record has no such field |

### Parameter values

In a template, a value written in place (a container's or step's `image`, `env` values, `timeout`,
`retry`, `when` lists, report and artifacts globs, image step values, and the `with` of a template
it uses) may be a parameter's value:

<!-- keys: value-param -->
| Key | Type | Default | Description |
|---|---|---|---|
| `param` | parameter name | required | A parameter the template declares |
| `format` | text | none | Text with exactly one `%s`, and no other `%`. For `string` parameters |

A parameter of type `list` is a list wherever a list of patterns or paths is accepted: `when.branch`, `when.tag`, `when.event`, `when.changed`, `skip`, report globs
(`reports.tests`, `findings` and the others), artifacts `paths`, cache `paths` and `key.files`, `platforms` and `runner.labels`. `when: { branch: { param: branches } }` with
`branches: [feat/*, fix/*]` is the two patterns `feat/*` and `fix/*`, and `{ param: branches }` may stand next to other items of a list (`branch: [release, { param: branches }]`).
Written as a single value where one is expected, a list parameter is its JSON text, as it always was.

## Secret references

A secret reference says where a value is kept; it never holds the value. The runner looks it up
just before the step runs, from its own [secret stores](runner-config.md#secrets), and masks it in
the step's output. Used by a step's `secrets`, an image step's build secrets and signing keys.

<!-- keys: secret-ref -->
| Key | Type | Default | Description |
|---|---|---|---|
| `store` | name | required | A store configured on the runner, such as `vault`. `^[a-z][a-z0-9_-]{0,62}$` |
| `key` | text | required | The secret's name or path in that store |
| `field` | text | none | A field within the secret, for stores that have them (required for `vault`) |

In a template, `store`, `key` and `field` may be `{ param: name }` (with `format:` for text around
it) of a parameter of type `string`, so a use chooses which secret a step is given; a list, a number
or a boolean is refused there. The expanded steps hold plain values, so the runner and the server
see exactly what they see for a pipeline written by hand, and `GET /api/v1/libraries/{library}/templates`
(and MCP `list_templates`, and `launchway templates list`) mark each parameter used this way with
`secret_reference`.

Steps of [draft runs](../glossary.md#draft-run) and pull-request runs that ask for secrets fail
before any runner sees them, unless the server's configuration allows it.

## Reports

`reports` names files a step writes that Launchway reads once the step ends, whether it passed or
failed. Each key takes one glob or a list of at most 20, relative to the workspace. A path part `**`
matches any number of directories; absolute paths, `..` and empty globs are refused; a glob is at
most 256 bytes. Reading reports never changes the step's outcome. See
[Tests and reports](../tutorials/tests-and-reports.md) and [security scans](../tutorials/security-scans.md).

<!-- keys: reports -->
| Key | Type | Default | Description |
|---|---|---|---|
| `tests` | glob, one value or a list; or a mapping | none | Test results in any of the [13 formats](../guide/test-reports.md#formats), such as JUnit XML, `go test -json`, Playwright or Cucumber JSON. A mapping adds attachments: see [`tests` as a mapping](#tests-as-a-mapping) |
| `findings` | glob, one value or a list | none | Security scanner results in SARIF 2.1.0 |
| `sbom` | glob, one value or a list | none | Software bills of materials in CycloneDX JSON, kept as the step's artifacts `sbom` |
| `coverage` | glob, one value or a list; or a mapping | none | Coverage reports: Cobertura XML, JaCoCo XML, LCOV or a Go coverprofile. A mapping adds a threshold: see [Coverage](#coverage) |
| `html` | mapping, or a list of them | none | Directories of HTML reports the tools wrote, hosted sandboxed on the server: see [HTML reports](#html-reports). At most 10 per step |

### `tests` as a mapping

<!-- keys: reports-tests -->
| Key | Type | Default | Description |
|---|---|---|---|
| `paths` | glob, one value or a list | required | The test result files, as for the plain form |
| `attachments` | directory | none | A directory below the workspace holding the screenshots, videos and traces that the reports name. The workspace itself is refused. Kept whole or not at all, within the server's [`reports.max_attachment_files`](server-config.md#reports) and `max_attachment_mib` |

### Coverage

`coverage` may be one glob or a list, or a mapping that also sets a threshold.

<!-- keys: reports-coverage -->
| Key | Type | Default | Description |
|---|---|---|---|
| `paths` | glob, one value or a list | required | The coverage files |
| `fail_under` | percentage, or a mapping | none | The step fails when coverage is below it: a percentage of lines (`80`, `72.5`, `"80%"`, above 0 and at most 100), or the mapping below |

<!-- keys: reports-fail-under -->
| Key | Type | Default | Description |
|---|---|---|---|
| `lines` | percentage | none | The least percentage of lines covered |
| `branches` | percentage | none | The least percentage of branches covered |
| `functions` | percentage | none | The least percentage of functions covered |

### HTML reports

<!-- keys: reports-html -->
| Key | Type | Default | Description |
|---|---|---|---|
| `name` | text | the last part of `path` | Lower-case letters, digits, `.`, `-` and `_`, starting with a letter or digit, unique in the step |
| `path` | directory | required | The directory the tool wrote its report to, such as `playwright-report`. A directory below the workspace; the workspace itself cannot be published |
| `index` | file | `index.html` | The page the report opens at, relative to `path` |

Hosted reports are served sandboxed, behind a signed link that only people who may see the run are
given; see [test reports](../guide/test-reports.md#html-reports).

## Artifacts {#artifacts}

`artifacts` is a list of named sets of files a step keeps once it has run, for people to download
and later steps to [fetch](#fetch). At most 10 per step.

<!-- keys: artifacts -->
| Key | Type | Default | Description |
|---|---|---|---|
| `name` | text | required | `^[a-z0-9][a-z0-9._-]{0,63}$`, unique in the step. `sbom` is taken when the step has `reports.sbom` |
| `paths` | glob, one value or a list | required | Files to keep, relative to the workspace, as for reports; a directory keeps everything below it. At most 20 |
| `retain` | text | the server's `artifacts.retain` | How long to keep the files: whole days (`30d`), weeks (`2w`) or a duration (`12h`). From `1h` to `3650d`; never longer than the server's `artifacts.max_retain` |
| `when` | text | `success` | After which outcomes the files are kept: `success`, `failure` (a failed attempt, including a timeout) or `always` |

Names, paths and `into` are plain text: `{ input: ... }` and `{ each: ... }` are refused there. Secret
values are not masked in artifacts.

## Fetch

`fetch` is a list of artifacts of earlier steps to put in the workspace before the step runs. At
most 20 per step.

<!-- keys: fetch -->
| Key | Type | Default | Description |
|---|---|---|---|
| `from` | step or loop name | required | The step that keeps the artifacts, or a `for_each` loop whose members each keep it (in a pipeline, a loop inside a template is written `use/loop`). The fetching step must need it, directly or not. Not a step that uses a template |
| `name` | text | required | The artifacts's name |
| `into` | directory | the workspace | A directory relative to the workspace to put the files in, keeping their paths below it. Required when `from` is a loop and there is no `member` |
| `member` | mapping | all members | With a loop: one member, named by a value for every key of the loop, such as `{ os: linux, arch: amd64 }`. Its files go directly in `into` |

A step that runs only after a failure (`when.upstream: failed`) cannot fetch an artifact kept only
on success.

Fetching from a loop: `{ from: build, name: binary, into: dist }` puts every member's files in
`dist/<member>/…`, `<member>` being the member's values joined by `_` in key order
(`dist/linux_amd64/…`), so two members never share a path. `{ from: build, name: binary, member:
{ os: linux, arch: amd64 }, into: out }` fetches one member directly into `out`. A member that was
skipped, or that failed, was allowed to (`continue_for`) and kept nothing, is left out of the
all-members form; a member that succeeded without keeping the artifacts fails the step, as a
missing artifacts does for any step. The limit of 20 counts the entries written, not the members.
`launchway validate` refuses a `member` with a missing or unknown key or a value the loop does not
have, and the all-members form without `into`.

<!-- validate -->
```yaml
pipeline: artifacts-example
steps:
  build:
    image: golang:1.27
    run: make dist
    reports:
      tests: [reports/*.xml]
      findings: reports/security/*.sarif
      sbom: reports/sbom.cdx.json
    artifacts:
      - name: binary
        paths: [bin/app, "dist/*.tar.gz"]
        retain: 30d
        when: success
      - { name: logs, paths: [logs], when: failure }
  check:
    image: alpine:3.22
    needs: [build]
    fetch:
      - { from: build, name: binary, into: out }
    run: ./out/bin/app --version
```

## Cache

`cache` is a list of directories a step keeps between runs. Before the script, after `fetch`, the
Runner works out each cache's key and restores the entry that has it; after the script, it saves the
paths under that key if there was none. At most 10 per step. A cache is an optimisation: when one
cannot be restored or saved the step runs on, the reason is in the step's log, and its outcome never
changes. Only a step that runs a script has `cache`; an image step's own `cache` key, a registry repository
that keeps build layers, is a different thing with a different shape.

<!-- keys: cache -->
| Key | Type | Default | Description |
|---|---|---|---|
| `name` | text | required | `^[a-z0-9][a-z0-9._-]{0,63}$`, unique in the step. It groups the entries of one cache across keys. In a template it may be a [parameter](#parameter-values), in a looped step an [`{ each: key }`](#value-forms) |
| `paths` | glob, one value or a list | required | Directories or files to keep, relative to the workspace, as for [artifacts](#artifacts): a directory keeps everything below it. At most 20. Only regular files are kept; symbolic links are left out and the log says how many |
| `key` | mapping | required | What the entry's key is made of: the keys below |
| `fallback` | text | `none` | `latest`: when no entry has the exact key, start from the newest entry of the same name and platform that the run may read and that is younger than the maximum age. Set `max_age` with it |
| `save` | text | `success` | After which outcomes the paths are saved: `success`, `always` (the step succeeded or failed) or `never` |
| `sensitive` | boolean | `false` | `true`: the cache is never read outside the scope that wrote it. A pull request, another branch or a draft does not restore what the default branch saved, and an entry saved as sensitive stays unreadable to them even if their own pipeline says otherwise |
| `share` | text | none | A group name, as for `name`. Caches of one Repository that name the same group, the same cache `name` and the same scope see each other's entries, whichever pipeline they are in. Without it a cache belongs to its pipeline: two pipelines that use one cache name do not share it |
| `max_age` | duration | the policy's, 7 days | How old an entry may be, counted from when it was made, before a restore treats it as missing and the step rebuilds it: `7d`, `36h`, `90m`; between 1 hour and 365 days. An administrator's cache policy sets the longest allowed |

<!-- keys: cache-key -->
| Key | Type | Default | Description |
|---|---|---|---|
| `files` | glob, one value or a list | none | Files whose paths and contents are hashed, in sorted order, such as a lock file. At most 20 globs. If the globs match no file the cache is not used and the log says so |
| `text` | text | none | Mixed into the key literally, so that a team can start over by hand by changing it. At most 256 characters |
| `versions` | list | none | Things the cache depends on that Launchway cannot know: a command run in the step's image, whose output is part of the key (`java -version`, `node --version`), or `{ file: .nvmrc }`, whose contents are. A plain string is a command; `{ run: ... }` says so. At most 10, each command at most 200 characters |

<!-- keys: cache-version -->
| Key | Type | Default | Description |
|---|---|---|---|
| `run` | text | none | A command run in the step's image before the script; its output is part of the key. A command that fails counts as its output and exit status |
| `file` | glob | none | A file whose SHA-256 is part of the key. Exactly one of `run` and `file` |

A key needs `files`, `text` or both. Always part of the key, whatever the author wrote: the format of
the entry, the runner's operating system and architecture (an entry saved on `linux/amd64` is never
restored on `linux/arm64`), the cache's name, and **the step's image resolved to its digest**, so a
tag that moves to another JDK, Node or Python is a different key, not an incompatible restore. A
reference that carries a digest is used as it is; for others a container engine reports its own copy
of the image and the Kubernetes executor asks the image's artifacts. If neither can say, the key uses
the reference as written and the step's log says so: pin the image by digest, or name the tool's
version under `versions`. The Flight page and `launchway runs show` list everything a key was made of.
Entries made before this was added have keys of the old shape and are never restored again; they
age out under the cache policy.

An entry is never changed once saved. A step that restored an entry and left different contents saves
the next **generation** of the same key (a restore takes the newest; the older ends); one that left
the paths as restored saves nothing; a changed lock file is a new key, so a new entry. An entry
whose contents were started from scratch longer ago than `max_age` is not restored (the Flight says
`expired`), so a chain of refreshes or fallbacks is rebuilt from nothing. Restored files keep the
modification time they were saved with, never later than the restore, so they are older than the
sources of the fresh checkout. A cache that holds a file that looks like a credential is not saved.
Cache patterns that hand a build stale or unsafe content (build output directories, a whole
`.m2`, a dependency cache with no lock file in its key, `fallback: latest` without `max_age`,
`save: always`, paths where tools leave credentials) are reported as warnings by `launchway validate`
and the pipeline editor; they do not stop the pipeline, and each carries a code (`cache-build-outputs`,
`cache-whole-tool-home`, `cache-key-without-lock`, `cache-fallback-without-max-age`,
`cache-credential-path`, `cache-save-always`) for an installation's policy to treat as blocking
later (no policy does today). See the [build caches guide](../guide/build-caches.md). What a run may read and write depends on how it started, and the
server decides it, not the runner:

| Run | Reads | Writes |
|---|---|---|
| A push, schedule, webhook or manual run on the Repository's default branch | `default` | `default` |
| Another branch or a tag | its own scope (`ref:` and the full ref), then `default` | its own scope |
| A pull request | `pull:<number>`, then `default` | `pull:<number>` |
| A pull request from a fork | `pull:<number>` only | `pull:<number>` |
| A draft run | `default` | nothing |

Within a scope, an entry belongs to its pipeline (or the `share` group the cache names), and a
`sensitive` cache is read only from the scope that wrote it. So a pull request, which runs code from anyone who can open one, starts from what the default
branch built but can never put anything where the default branch will read it. Nothing is shared
between Repositories. How much a Repository keeps (10 GiB), how large one entry may be (2 GiB) and how long
an entry nobody restored is kept (7 days) are the [cache policy](http-api.md#build-caches), set by an
administrator in the database; when a save would pass the quota the Repository's least recently used
entries are evicted (those of pull requests and branches before the default branch's), and with caching switched off for a Repository every lookup misses and nothing is
saved, while the pipeline still validates. The step's log says what happened to each cache
(`Cache pip: restored key 3f9c… (exact, 118 MB, 4 s)`, `Cache pip: no entry; the step runs without
it`, `Cache pip: saved 120 MB as key 3f9c…`, `Cache pip: not saved: …`), and the same is in the Flight
page, `launchway runs show` and the MCP tool `get_run`. Runners that know caches say so, and a step
with `cache` is only given to them.

<!-- validate -->
```yaml
pipeline: cache-example
steps:
  test:
    image: docker.io/library/python:3.13-slim
    cache:
      - name: pip
        paths: [.cache/pip]
        key: { files: [requirements.txt, requirements-dev.txt], text: v1 }
        fallback: latest
        save: success
    env: { PIP_CACHE_DIR: .cache/pip }
    run: pip install -r requirements.txt && pytest
```

## Custom steps

A **custom step** is a directory with a manifest, `steps/<name>/step.yaml`, and code in any language. It
is used as `uses: <library>/<name>` (a library's step, at the library's pinned tag or commit) or
`uses: ./steps/<name>` (a step of the same repository), with `with:` checked against the manifest's
inputs before a Flight starts: an unknown input, a value of the wrong type, one out of its range or a
missing required input is a plain error on the line of the `with` value. It becomes one step, named
`<step>/run`, whose Flight record names the step, the library and the commit. The step receives its
inputs and returns its outputs under the [step contract](step-contract.md), runs in the sandbox its
[manifest](step-manifest.md) asks for and no wider, and shows what it may do wherever it is added.
The expanded step carries a `custom` object: `name`, `library` (`self` for the repository), `commit`,
`contract`, `digest` (of the manifest), `network`, `write`, `secrets`, and the input and output types.

A secret input is given by reference: `with: { token_store: vault, token_key: apps/shop/token, token_field: value }`
(the field is optional). A list is written as a YAML list, a record as JSON text.

## Template files

A shared library is a Git repository with templates in `templates/<name>.yaml` and any other files
(scripts) they use. Template names match `^[a-z0-9][a-z0-9-]{0,62}$`. A template file has the same
step syntax as a pipeline, plus typed parameters and the outputs it exposes. See
[Reuse steps with library templates](../tutorials/library-templates.md).

<!-- keys: template-top -->
| Key | Type | Default | Description |
|---|---|---|---|
| `template` | name | required | The template's name; must match its file name |
| `description` | text | none | One line of at most 200 characters |
| `params` | mapping | none | The parameters it takes; at most 50 |
| `containers` | mapping | none | As in a pipeline's [`containers`](#containers). They are added to the run as `<step>-<name>` |
| `steps` | mapping | required | As in a pipeline's [`steps`](#steps), with the differences below |
| `outputs` | mapping | none | Step outputs it exposes to steps that need the using step |
| `step_manifest` | text | none | Set only in the template Launchway makes from a [custom step](step-manifest.md): the step's `step.yaml`, which carries what the step may do into the Flight (run). A library does not write it |

### Parameters

Each entry of `params` maps a name (`^[a-z][a-z0-9_-]{0,39}$`) to its settings.

<!-- keys: template-param -->
| Key | Type | Default | Description |
|---|---|---|---|
| `type` | text | `string` | `string`, `number`, `boolean`, `list`, `objects` (a list of records, see [Lists of records](#lists-of-records)), `environment`, `application` or `output`. `environment` and `application` are strings that mean something: an environment's name (lower-case letters, digits, hyphens) and an Argo CD application's name. A use that passes anything else is refused when it is written, not when the launch runs. Both take `options` and `format` as a string does |
| `default` | value | none: the parameter is required | Used when `with` gives no value. A list's default is a YAML list. A string parameter's default may be taken from another string parameter: `default: { param: name, format: "apps/%s/base.yaml" }`, where `%s` (once or more) stands for the other parameter's value (without `format`, the value itself). A value given under `with` still wins, and a default that does not fit (an option not in `options`) is refused where the template is used, saying so |
| `description` | text | none | One line of at most 200 characters |
| `options` | one value or a list | none | The values allowed. For `string` and `number` only |
| `fields` | list of names | any | For `objects`: the fields a record may have besides `name`; a record with another is refused, naming the fields it may have |
| `from` | variable name | none | The [variable](../guide/variables.md) (set at a level) the parameter takes when `with` gives no value: it stands before `default`. A locked variable refuses a different value written under `with`, with the level that locked it and who can change it. Not for secrets or maps |

A default can also be worked out. These forms are for string, number, boolean, environment and application parameters:

<!-- keys: template-derived-default -->
| Key | Type | Default | Description |
|---|---|---|---|
| `param` | parameter name | none | Take another parameter's value, in `format` where `%s` stands |
| `format` | text | the value itself | With `param` |
| `text` | text | none | A text with `{name}` where another parameter's value goes: `apps/{service}/base.yaml` |
| `nonempty` | list parameter name | none | `true` when the list has something in it |
| `override` | mapping | none | Replace the worked-out value by an entry of a list parameter written `key=value` |

<!-- keys: template-override -->
| Key | Type | Default | Description |
|---|---|---|---|
| `param` | list parameter name | required | The list, such as `overrides` |
| `key` | text | required | The entry's key, with `{name}` filled in: `{environment}.application` |

A parameter of type `output` takes a step's output from the file that uses the template: `with: { digest: { output: image.digest } }`. Starters also read what Launchway knows of the Repository through variables (`from: launchway_project`, `launchway_environments`, `launchway_protected`), which the Flight records like any variable it used.

A parameter reaches the template in exactly three ways, all resolved when the run is created:
every step of the template receives it as `PARAM_<NAME>` (names starting with `PARAM_` are reserved
in templates); a value written in place may be [`{ param: name }`](#parameter-values); and
[`if`](#template-steps) leaves a step out. Values are at most 4096 bytes.

### Outputs

Each entry of `outputs` maps an output name (`^[A-Za-z_][A-Za-z0-9_-]{0,62}$`) to:

<!-- keys: template-output -->
| Key | Type | Default | Description |
|---|---|---|---|
| `from` | `step.key` | required | An output of one of the template's steps, not a looped one. A step that needs the using step receives it as `LAUNCHWAY_NEEDS_<USING_STEP>_<NAME>` |

### Template steps

Steps in a template take every key a pipeline's steps take, launch, roll back, rollout, verify and
approval steps included, with these differences. A deploy step's text values (`environment`,
`service`, `argocd.application`, the write-back `repo`, `branch`, `file` and `image`, the `sync`
settings, resource and rollout names) may be [`{ param: name }`](#parameter-values), and so may a
change's `tag`, `digest` and `value` and a verify step's `params`; give the environment and the
application the `environment` and `application` parameter types. The names a step gives other steps
(`needs`, `deployment`, `{ output: step.key }`) are the template's own, and become
`<uses-step>/<step>` when the run is created. A template authorizes nothing: once expanded, every
step is checked as if the pipeline had written it, so a Repository cannot use a template to reach an
Environment it is not listed for ([`projects`](server-config.md#environments)), policies apply to
the deployment, and problems name the step by its expanded name. A template reads no Flight inputs:
`{ input: ... }` and
`when.input` are refused (pass the input to a parameter instead); `uses` names a template of the
same library by name alone; and they take one more key:

<!-- keys: template-step-extra -->
| Key | Type | Default | Description |
|---|---|---|---|
| `if` | mapping | none | Leave the step out unless the test holds; what needed it then needs what it needed. Steps of every kind (`step`, `approval`, `image`, `deploy`, `rollback`, `rollout`, `verify`) and steps that use a template. A list entry may carry `if` too, and is left out unless it holds: an image step's `tags` and build `secrets`, a deploy step's `write_back.changes` and `sync.resources`, a verify step's `metrics` and `logs`, an ai step's `inputs`. An entry may also carry `for_each`, see [Lists of records](#lists-of-records) |

<!-- keys: template-if -->
| Key | Type | Default | Description |
|---|---|---|---|
| `param` | parameter name | required | A `boolean` parameter, alone; or any parameter with `equals`, `in` or `empty` |
| `equals` | value | none | Keep the step when the parameter has this value |
| `in` | list parameter name | none | Keep the step when the parameter's value is one of the list's: `if: { param: environment, in: protected }` |
| `empty` | boolean | none | For a list or text parameter: `empty: false` keeps the step when it has something, `empty: true` when it has nothing |
| `all` | list of tests | none | Alone: keep the step when every test holds, each written as above |

#### Lists of records

A parameter of type `objects` is a list of records, each with a `name` and the fields the template lists under `fields`: the images of an
application, the workloads it runs. A use writes them as a YAML list of mappings:

```yaml
with:
  apps:
    - { name: backend, repository: shop/backend, dockerfile: backend/Dockerfile }
    - { name: frontend, repository: shop/frontend }
```

A record's name is unique in the list, and is its value in a loop, so where the list drives a step it is written as a loop value is (letters, digits, `. _ + -`). Every field is
a single value of at most 512 bytes; at most 32 records. The list is kept as a JSON array with the fields in alphabetical order, so two ways of writing the same
list are one value, and `if: { param: apps, empty: false }` tests whether it has records.

The list repeats things in two ways, so that one template delivers one workload or several:

- **A step**, with [`for_each`](#for-each): `for_each: { app: { param: apps } }` makes one member for each record, named `step[app=<name>]`, and `{ each: app, field: dockerfile, default: Dockerfile }`
  (see [Loop values](#loop-values)) puts the record's field in the member's `with`, `env` or `image`.
- **An entry of a list**: a deploy step's `write_back.changes` and `sync.resources`, a verify step's `metrics` and `logs`, an image step's `tags` and build `secrets`, an ai step's
  `inputs`, may carry `for_each` with one key and one list (a parameter of type `list` or `objects`, or written in place) and is then written once for each value, with each
  `{ each: app, field: f }` in it, anywhere in the entry, replaced by the text of that record's field. The reference to another step's output, to the tag of the member's build,
  is `tag: { output: { each: app, format: "build[app=%s].tag" } }`.

```yaml
steps:
  build:
    uses: build
    for_each: { app: { param: apps } }
    with: { repository: { each: app, field: repository } }
  deploy:
    kind: deploy
    needs: [build]
    argocd:
      write_back:
        changes:
          - for_each: { app: { param: apps } }
            file: { each: app, field: manifest }
            image: { each: app, field: repository }
            tag: { output: { each: app, format: "build[app=%s].tag" } }
      sync:
        resources:
          - for_each: { app: { param: apps } }
            kind: Rollout
            name: { each: app, field: workload }
```

Inside a template, steps refer to each other by the names the template gives them; files of the
library are at `$LAUNCHWAY_LIB`. Templates may use templates down to 4 levels.

<!-- validate-template -->
```yaml
template: python-service
description: Lint, test and scan a Python service
params:
  test_command: { type: string, default: "python3 -m pytest -q", description: How to run the tests }
  scan: { type: boolean, default: true }
  python: { type: string, default: "3.13", options: ["3.12", "3.13"] }
containers:
  py: { image: { param: python, format: "docker.io/library/python:%s-slim" } }
steps:
  lint: { container: py, run: "$LAUNCHWAY_LIB/scripts/lint.sh" }
  test: { container: py, needs: lint, run: "$PARAM_TEST_COMMAND" }
  scan: { container: py, needs: lint, if: { param: scan }, run: "$LAUNCHWAY_LIB/scripts/scan.sh" }
outputs:
  coverage: { from: test.coverage }
```

A pipeline that uses it:

<!-- validate -->
```yaml
pipeline: weather-service
libraries:
  platform: { repo: ci-templates, version: v3 }
inputs:
  target: { type: choice, options: [dev, prod], default: dev }
steps:
  ci:
    uses: platform/python-service
    with: { test_command: "pytest -q tests/", python: "3.12" }
  report:
    image: alpine:3.22
    needs: ci
    run: echo "coverage was $LAUNCHWAY_NEEDS_CI_COVERAGE"
```

## Several pipelines in one repository

A repository may hold more than one pipeline, one file each. The default pipeline is still
`.launchway/pipeline.yaml`. Every other pipeline is a file in `.launchway/pipelines/`:

```text
.launchway/pipeline.yaml            the default pipeline (key "")
.launchway/pipelines/release.yaml   the pipeline with key "release"
.launchway/pipelines/tools.yml      the pipeline with key "tools"
```

Each file has the same keys and limits as the default file, and is checked by the same parser.

### Keys

A file's key is its name without the `.yaml` or `.yml` extension. A key matches
`^[a-z0-9][a-z0-9-]{0,62}$`: lower-case letters, digits and hyphens, 1 to 63 characters, and no
hyphen at the start. A file whose name is not a key, or that sits in a folder under
`.launchway/pipelines/`, is a problem of its own. The other files still run.

### Limits

- At most 50 pipeline files in one commit, the default file included. Files past the 50th are
  reported as one problem together; the others still run.
- A file is at most 256 KiB, as the default file is.
- One change (a push or a pull request) starts at most 50 Flights.

### Triggers per file

Each file has its own `on:`, and a push or a pull request starts one run of each pipeline whose
`on:` matches it. Two pipelines may watch the same branch; each gets its own run.

- A supersede replaces only the older Flights of the same pipeline file. Flights of the other pipelines
  are left alone.
- Every Flight records its file in `pipeline_file`. The default file is an empty value.
- A broken file gets its own problem, shown by `launchway validate`, the editor and the repository
  check. It does not stop the other files from starting their Flights.

### Pipelines that run by hand

A file with no `on:` runs only when someone starts it. Start it from the web UI, with the API or
with the MCP tools. On the command line, `launchway run --file .launchway/pipelines/tools.yml`
runs it on this machine. Its inputs are the ones its own `inputs:` declares.

When a repository has more than one pipeline, the pipeline page and the editor show a file picker.
Through the API, `?file=<key>` on `GET` and `POST /api/v1/projects/{name}/pipeline` and on draft
runs picks the file; `GET /api/v1/projects/{name}/pipelines` lists them all, and `pipeline_file` on
run start and on the inputs endpoint picks the one to start. The MCP tool `get_project` returns
`pipelines`, and `start_run` takes `pipeline_file`.

### Example

Three files in one repository. The first runs on pushes and pull requests, the second on tags, and
the third only by hand, with an input.

<!-- validate -->
```yaml
# .launchway/pipeline.yaml
pipeline: service
on:
  push: { branches: [main] }
  pull_request: {}
supersede: true

steps:
  test:
    image: golang:1.27
    run: go test ./...
```

<!-- validate -->
```yaml
# .launchway/pipelines/release.yaml
pipeline: release
on:
  push: { tags: ["v*"] }

steps:
  publish:
    image: alpine:3.22
    run: echo "releasing $LAUNCHWAY_REF"
```

<!-- validate -->
```yaml
# .launchway/pipelines/tools.yml
pipeline: tools
inputs:
  target:
    type: choice
    options: [staging, production]
    required: true

steps:
  show:
    image: alpine:3.22
    run: echo "target is $LAUNCHWAY_INPUT_TARGET"
```

The third file has no `on:`, so a push never starts it. Start it by hand with `target` set.

### Known limits

- Result triggers and event sources start only the default pipeline.
- A file under `.launchway/pipelines/` stops a pipeline that the server is set up to use for the
  Repository from being used (see [A pipeline from a library](server-config.md#a-pipeline-from-a-library)).
- Several-pipeline mode needs every server to know schema 70, and direct database connections with
  their own role. See [High availability](../guide/high-availability.md#several-pipelines-in-one-repository).

## Limits

| What | Limit |
|---|---|
| Pipeline or template file | 256 KiB |
| Pipeline files in one repository | 50, the default file included |
| Runs started by one push or pull request | 50 |
| Inputs per pipeline | 50 |
| Libraries per pipeline | 10 |
| Schedules, webhooks per pipeline | 20 each |
| Step `retry` | 0 to 10 |
| Step `timeout` | `1s` to `24h` (default `1h`) |
| Approval `timeout` | `1s` to `720h` (default `24h`) |
| Image step `timeout` | `1m` to `24h` (default `1h`) |
| Launch, rollout `timeout` | `1m` to `24h` (default `30m`) |
| Roll back `timeout` | `1m` to `24h` (default `15m`) |
| `description` | one line, 200 characters |
| Approval `message` | one line, 500 characters |
| Report globs | 20 per kind, 256 bytes each |
| Artifacts, fetches per step | 10, 20 |
| Caches per step, paths per cache, key files per cache | 10, 20, 20 |
| Loop keys, combinations | 5; 64 by default, at most 500 |
| Steps in a run once expanded | 500 |
| Template parameters, `with` values | 50, 4096 bytes each |
| Template nesting | 4 levels |
| Launch `changes`, `sync.resources` | 50 each |
| Image tags, platforms, build arguments, build secrets | 20, 8, 50, 20 |

## Schema versions

Some keys need a server that knows them. A pipeline that uses them is refused, not misread, by an
older server. Use them only once every server and runner is upgraded; see
[Database migrations](../development/migrations.md).

| Schema | Keys |
|---|---|
| 9 | `on.pull_request`, `supersede` |
| 10 | `reports` |
| 11 | launch and roll back steps |
| 12 | `artifacts`, `fetch`, `reports.findings`, `reports.sbom` |
| 13 | `inputs`, `when.input`, `when.upstream`, `for_each`, `on.schedule`, `on.webhook` |
| 14 | rollout steps, `rollout.until: paused`, `rollout.pauses`, an approval's `deployment`, `abort_first`, `on_cancel: abort` |
| 15 | image steps, a change's `digest` |
| 22 | a step's `resources` |
| 24 | `when.output`, `on_failure`, `retry` with `wait`, `backoff` or `on`, the pipeline's `timeout`, `lane`, `on.pull_request.into` |
| 25 | a step's `cache` |
| 63 | `uses` of a [custom step](step-manifest.md) |

## What next

- [Your first pipeline](../tutorials/first-pipeline.md) walks through writing and running one.
- [Server configuration](server-config.md) and [runner configuration](runner-config.md) list what
  operators set: Environments, secret stores, artifacts and limits.
- [Environment variables](environment-variables.md) lists what each step receives.
