# Run forms

The inputs of a pipeline are its form. Everything a person, a script or an agent gives a Flight (run) when it starts is declared once, in the pipeline, and the server works the form out for everyone who asks: the web form, `launchway runs form`, the API and the MCP tools all call the same functions, so none of them knows a rule the others do not. The aim is a form you could build in a web app, written as a few lines of YAML: nobody types a tag or a branch name when they can pick one, and where free text is needed it is checked.

## A first form

```yaml
pipeline: deploy
inputs:
  service:
    type: choice
    options_from: { source: depot.images }
    required: true
  version:
    type: choice
    description: The image tag to deploy
    options_from:
      source: depot.tags
      with: { image: { expr: inputs.service }, semver: "true" }
    required: true
  airfield:
    type: choice
    options_from: { source: airfields }
    required: true
  ticket:
    type: string
    label: Change ticket
    pattern: '^[A-Z]+-[0-9]+$'
    message: Use a ticket such as OPS-12
    when: inputs.airfield == "production"
    required: true
steps:
  deploy:
    image: alpine:3.22
    run: echo "deploying $LAUNCHWAY_INPUT_SERVICE $LAUNCHWAY_INPUT_VERSION to $LAUNCHWAY_INPUT_AIRFIELD"
```

The person picks a service from the artifacts, then a version: the list of versions is the tags of that service's repository, newest version first, and it is looked up again when they change the service. They pick an environment from the ones they may launch to. Only when it is `production` does the form ask for a ticket, and the ticket must look like one.

## Two languages, and no third

An input's `when` is a [CEL](../reference/expressions.md) condition: yes or no, over `inputs`, `me` and `run`. Its `default_expr` and the expressions inside `with` are [expr](../reference/expressions.md): they make a value.

```yaml
inputs:
  name:    { type: string, pattern: '^[a-z][a-z0-9-]*$' }
  host:    { type: string, default_expr: 'join([inputs.name, "example.test"], ".")' }
  replicas:
    type: number
    min: 1
    max: 20
    default: 2
    when: inputs.name != ""
```

A field is hidden when its `when` is false, and a hidden field takes its default whatever was sent. A field whose expression reads an answer that is not given yet waits for it: "choose service first". The inputs may not depend on each other in a circle.

## Field types and checks

`string`, `choice`, `boolean`, `number`, `list`, `date` and `datetime`, with `label`, `description`, `placeholder`, `required`, `default`, `pattern` with its `message`, `min` and `max` for numbers, `min_length` and `max_length` for text, `min_items` and `max_items` for lists and for a choice with `multiple: true`. A free-text field exists only where you declare a `string`, and it is always checked: by its pattern, by its length, and by the server again when the Flight starts. See [the inputs reference](../reference/pipeline.md#inputs) for every key.

## Where options come from

`options_from` names a source: the branches or tags of the repository (`git.branches`, `git.tags`, with a glob in `match` and `semver: "true"` for versions), the artifacts (`depot.images`, `depot.tags`), the environments you may launch to (`airfields`), runner pools (`stations`) or your own code (`lookup`). See [Options from a lookup](../reference/pipeline.md#options-from-a-lookup).

The server asks for the person who is filling in the form, so a list holds only what that person may see. An answer is kept for ten seconds (set `ttl`), identical questions share one call, a slow source fails its own field after five seconds and not the form, and a source that keeps failing is left alone for a minute. When a Flight starts, each value must still be one of the options, unless the input says `allow_custom: true`, in which case a typed value is accepted and must match the `pattern`.

## Code behind a form

When no source has what you need, write the source. A lookup step is a small script in any image, run on a runner and never in the server:

```yaml
pipeline: deploy-to-cluster
inputs:
  cluster:
    type: choice
    required: true
    options_from: { source: lookup, with: { step: clusters }, ttl: 60 }
  namespace:
    type: choice
    options_from: { source: lookup, with: { step: namespaces } }
steps:
  clusters:
    kind: lookup
    image: alpine:3.22
    run: |
      echo 'options=[{"value":"east","label":"East","description":"primary"},{"value":"west","label":"West"}]' >> "$LAUNCHWAY_OUTPUTS"
  namespaces:
    kind: lookup
    image: alpine:3.22
    timeout: 20s
    reads: [cluster]
    run: |
      echo "options=[\"$LAUNCHWAY_INPUT_CLUSTER-apps\",\"$LAUNCHWAY_INPUT_CLUSTER-data\"]" >> "$LAUNCHWAY_OUTPUTS"
  deploy:
    image: alpine:3.22
    run: echo "deploying to $LAUNCHWAY_INPUT_CLUSTER/$LAUNCHWAY_INPUT_NAMESPACE"
```

The contract is small. The step gets the answers of the inputs it lists under `reads` as `LAUNCHWAY_INPUT_<NAME>` and writes `options=` followed by a JSON list of `{"value": …, "label": …, "description": …}`, or of plain text, to `$LAUNCHWAY_OUTPUTS`. It has a timeout (30 seconds by default, two minutes at most), a list of at most 1 MiB, and no secrets. A Flight never runs it, and only someone with the operator role on the Repository can have a list made: it runs code, so a read-only person sees the field as unavailable. The Flight it starts gets no secrets, starts no result triggers and sends no notices; at most 3 are open for a Repository and 2 for a person, and the list is made again only when an answer the step reads changes. The form starts a Flight of its own that runs this one step, keeps its result under the answers it read, and shows "preparing the list" while a runner works. A form that asks for a list that is still being prepared asks again; it never blocks.

## Asking while a Flight runs {#asking-while-a-sortie-runs}

A step of `kind: input` asks named people for answers in the middle of a Flight, with the same fields, lookups and checks:

```yaml
pipeline: release
steps:
  build:
    image: alpine:3.22
    run: echo build
  ask:
    kind: input
    needs: build
    message: Which tag should be released?
    approvers: { groups: [release-managers] }
    timeout: 4h
    on_timeout: default
    inputs:
      tag:
        type: choice
        options_from: { source: git.tags, with: { match: "v*", semver: "true" } }
      notes:
        type: string
        default: ""
        max_length: 500
  release:
    image: alpine:3.22
    needs: ask
    when: { output: ask.tag, equals: [v1.0.0, v1.1.0] }
    run: echo release
```

Like an approval, a step that names who answers (`approvers`) is not answered by whoever started the Flight, unless the installation lets people approve their own runs; a step that names nobody can be answered by anyone with the operator role. It waits on the same screen as an approval and sends the same notices. Answer it in the web interface, with `launchway runs answer <run-id> <step> -i tag=v1.1.0`, with `POST /api/v1/runs/{id}/steps/{step}/answer` or with the MCP tool `answer_input`. The answers are the step's outputs and are in the audit log with who answered. When nobody answers in time, `on_timeout: fail` fails the step and `on_timeout: default` goes on with the fields' defaults (every required field then needs one).

## The form as an API

The form is data, and the server is its controller. Nothing is decided only in the browser.

| Call | What it does |
|---|---|
| `GET /api/v1/projects/{name}/inputs?ref=` | The form definition: every field with its settings |
| `GET /api/v1/projects/{name}/inputs/schema?ref=` | A JSON Schema of the values |
| `POST /api/v1/projects/{name}/inputs/resolve` | Given the answers so far, which fields are shown, what each holds, its options (page one field with `field`, `search` and `cursor`), what is missing or wrong, and what will run |
| `POST /api/v1/projects/{name}/inputs/validate` | Every check a start makes, without starting; the values it would use |
| `POST /api/v1/projects/{name}/runs` | Submits the form: starts the Flight, with the same checks again |
| `POST /api/v1/runs/{id}/steps/{step}/inputs/resolve` | `resolve` for an input step that waits |
| `POST /api/v1/runs/{id}/steps/{step}/answer` | Submits the answers of an input step |

The calls are stateless, check the caller's permissions, and send only the options the caller may see. The MCP tools `get_form`, `resolve_form`, `validate_form`, `list_waiting_inputs` and `answer_input` are the same calls, and `start_run` with `inputs` submits a start form. `launchway runs form` is the same for the command line.

### An agent fills a form

1. `get_form` with `project: shop`. The agent reads the fields: `service` (a choice, required), `version` (a choice, depends on `service`), `airfield`, and `ticket` (shown only for production).
2. `resolve_form` with no answers. `service` has its options; `version` says "choose service first".
3. `resolve_form` with `inputs: { service: "shop/api" }`. `version` now lists the tags, newest first; the agent picks `v1.10.0` from them, because anything else is refused.
4. `resolve_form` with `service`, `version` and `airfield: production`. `ticket` is now shown and required.
5. `validate_form` with all the answers and `ticket: "fix it"`. It answers `valid: false` and `ticket: "Use a ticket such as OPS-12"`. The agent corrects it.
6. `validate_form` again: `valid: true`, with the values the Flight will use. Then `start_run` with the same `inputs`.

## What this slice does not do

Some of what a form could be is not built yet: sections, columns and a step-by-step wizard (fields are one list, shown or hidden); asking for a lookup of a repository other than the pipeline's own, Helm charts, Kubernetes clusters, users and groups, work items, files in a path, artifacts and secret names as built-in sources (write them as a [lookup step](#code-behind-a-form) for now); a check of one field by your own code before the form is sent; key-value lists and file upload; and forms kept as their own versioned objects that several pipelines use. The form definition and the calls above are the model they will fit into.

## Answering an input step in the web interface

A Flight that reaches an `input` step waits, and its page shows a card with the same generated form, the time left to answer and what happens if nobody does (`on_timeout`). The same card is in **Activity, Waiting for a decision**, where **Waiting on me** keeps only what this person may decide or answer. The answer is checked again by the server and any refusal is shown on its field.
