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
| `supersede` | `true`, `false` or mapping | `false` | true: the Flight of a newer push to a branch cancels the Flights that older pushes to the branch started and that have not ended. The default branch and tags are left alone; a mapping can add the default branch. For a pull request the default is `true`: a newer change to it cancels the Flight of the one before, unless `false` is written. |
| `defaults` | mapping | none | What every step takes unless it sets its own: image, env, timeout and retry. |
| `sandbox` | `strict` | a step may install packages where its Station and pool allow it | No step of the file is root in its container. [More below](#sandbox). |
| `containers` | mapping of [container](#a-container-containersname) name to container | none | Containers named once: images steps run in, which they pick with container: name, and with service: true those that run beside the steps, such as a database for the tests. |
| `inputs` | mapping of name to [input](#an-input-inputsname) | none | The typed values a run is started with, by name. A step reads each as `LAUNCHWAY_INPUT_<NAME>`. A value comes from the start, else from the variable from: names, else from default. |
| `station` | mapping | the pipeline's own pool, no labels | The pool and labels of the Stations that run the steps. [More below](#station). |
| `steps` | list of steps, or mapping of step name to step | required, at least one | The steps: a list that runs top to bottom, with `- parallel:` blocks, or a mapping where steps without `needs` start together. See [steps as a list](#steps-as-a-list). |

### `on`

| Key | Value | Default | Meaning |
|---|---|---|---|
| `push` | mapping, or empty | none | Start a Flight when a branch or tag is pushed. Written push: {} it starts for every branch and no tag; branches and tags narrow it. |
| `pull_request` | mapping or empty | none | Start a Flight for a pull request. Its steps run on the change merged with the target branch, by the pipeline file the target branch has, with no secret. Written pull_request: {} it matches every pull request. |

### `on.push`

| Key | Value | Default | Meaning |
|---|---|---|---|
| `branches` | text or list of patterns | none | Patterns of the branches that start a Flight: * stays within one part of the name, ** goes across slashes. |
| `tags` | text or list of patterns | none | Patterns of the tags that start a Flight. |
| `paths` | text or list of patterns | none | Start only if a changed file matches. Not with paths_ignore. |
| `paths_ignore` | text or list of patterns | none | Do not start if every changed file matches. Not with paths. |

### `on.pull_request`

| Key | Value | Default | Meaning |
|---|---|---|---|
| `into` | text or list of patterns | every pull request | Patterns of the branches a pull request must target. |
| `paths` | text or list of patterns | none | Start only if a changed file matches. Not with paths_ignore. |
| `paths_ignore` | text or list of patterns | none | Do not start if every changed file matches. Not with paths. |

A Flight for a pull request starts when it is opened or reopened and at each push to its branch. The steps check out the change **merged with the target branch**, which is what the target will hold, and the pipeline file is the one the target branch has, so a change cannot decide how it is tested. The scripts the file calls do come from the change: review them as you review the file. A change that touches the pipeline file starts a second Flight that reads the changed file: the pull request shows it as proposed, and no [required check](../architecture/git/review.md#required-checks) is satisfied by it. When the target branch has no pipeline file yet, the proposed one is the only one that runs, and it counts once it is merged. `paths` are compared with what the pull request changes. A pull request with conflicts starts none, and says so itself. The steps are given **no secrets**: a step that names some runs without them, and says why.

### `checkout`

| Key | Value | Default | Meaning |
|---|---|---|---|
| `depth` | whole number | `1` | Commits to fetch: 1 by default, 0 for the whole history. |
| `sparse` | text or list of paths | the whole tree | Paths to check out; the rest of the tree is left out. |
| `submodules` | `false`, `true` or `recursive` | `false` | false (default), true, or recursive. |
| `large_files` | `true` or `false` | `false` | true to fetch large files too. |

### `supersede`

| Key | Value | Default | Meaning |
|---|---|---|---|
| `default_branch` | `true` or `false` | `false` | true: a newer push replaces older ones on the default branch of the repository too. |

### `defaults`

| Key | Value | Default | Meaning |
|---|---|---|---|
| `image` | image reference | `defaults.image`; required if that is not set | The image of a step that names none. |
| `container` | container name | none | The container of a step that names neither one nor an image. Not with image. |
| `env` | mapping of name to text | none | Variables every step gets; a step's own value wins. |
| `timeout` | duration | `defaults.timeout`, then 1 hour | The timeout of a step that sets none. |
| `retry` | whole number or mapping | none | The retry of a step that sets none, written as for a step. |

### A step (`steps.<name>`)

| Key | Value | Default | Meaning |
|---|---|---|---|
| `kind` | `step` | `step` | What the step is: a script step. The other kinds are [written ahead and refused](#checked-ahead-and-refused). |
| `description` | one line of text | none | One line saying what the step is for. |
| `image` | image reference | `defaults.image`; required if that is not set | The image the commands run in: a registry address with a tag or a digest. Defaults to defaults.image. |
| `container` | container name | `defaults.container` | The container the commands run in, by its name under the top-level containers: its image, variables and size. Not with image. |
| `run` | text | required | The commands, run with sh -e. Nothing is ever placed into this text. |
| `needs` | step name or list of step names | none | The step or steps that must finish first. |
| `when` | `failed`, `always` or mapping | after every success | When the step runs: failed (a step before it failed), always (however those ended), or a mapping such as { if: "flight.branch == 'main'" }. |
| `timeout` | duration | `defaults.timeout`, then 1 hour | The longest one attempt may run: a duration such as 10m, from 1s to 24h. |
| `env` | mapping of name to text | none | Variables of the step. Names starting LAUNCHWAY_ are reserved. [What every step reads](#what-a-step-can-read) comes with them. |
| `secrets` | mapping of name to secret reference | none | Variable name to a reference (store, key, field) resolved on the Station. Never a value. |
| `artifacts` | list of artifacts | none | Files to keep from the workspace, by name. |
| `outputs` | mapping of name to output | none | Files and directories handed to the steps that need this one, by name: each finds them at the same path, on whichever Station it runs. A step that did not write one has failed. [More below](#an-output-outputsname). |
| `retry` | whole number or mapping | none | Extra attempts after a failure, 0 to 10, or { times, wait, backoff, on } to pause between them and say which causes are retried. |
| `on_failure` | `stop` or `continue` | `stop` | stop (default): a failure that is not retried fails the Flight. continue: the step ends failed (allowed), what needs it runs, and the Flight can still succeed. |
| `if_disconnected` | `continue` or `stop` | `continue` | What the step does while its Station cannot reach the server. [More below](#if_disconnected). |
| `sandbox` | `strict` | the file's `sandbox` | The step is not root in its container. [More below](#sandbox). |
| `split` | whole number of 2 to 100, or mapping | none | Divides the step into parts that run side by side. Goes with `list`. [More below](#split). |
| `list` | text | none; required with `split` | The command that names what is to be divided, one item a line, run with sh -e in the image of the step. |
| `resources` | mapping | the Station's | CPU and memory the step is promised (cpu, memory) and the most it may use (cpu_limit, memory_limit). |
| `services` | list of service names, or `all` | every service | The services this step starts, by their names under the top-level containers. Absent: every service. []: none. |
| `station` | mapping | the file's `station` | The pool and labels of the Stations that may run this step. [More below](#station). |

### An input (`inputs.<name>`)

A name starts with a letter and holds at most 64 letters, digits, `_`, `.` and `-`. A pipeline declares at most 30 inputs. A step reads an input as `LAUNCHWAY_INPUT_` and the name in upper case, with `-` and `.` as `_`: quote it, as in `"$LAUNCHWAY_INPUT_REGION"`. The value is never pasted into the commands. Variables are described in [variables](../guide/variables.md).

| Key | Value | Default | Meaning |
|---|---|---|---|
| `type` | `string`, `number`, `boolean` or `choice` | `string`, or `choice` when `options` are given | What the value may be. |
| `description` | text | none | What the value is for. |
| `default` | a value of the type | none | The value when the start gives none and no variable does. |
| `required` | `true` or `false` | `false` | true: a run with no value for it fails. |
| `from` | name of a variable | none | The variable whose value the input takes when the start gives none. |
| `options` | list of text | none | The values a choice may take. |

### A container (`containers.<name>`)

A name is lower-case letters, digits and hyphens, at most 40 characters; `workspace` and names starting `image-` are reserved. At most 20 containers, 10 of them services.

A step runs in a container by naming it: it takes the image and the variables, and the size when it writes no `resources` of its own. What a step writes itself wins over its container, and the container over `defaults`.

With `service: true` a container is a service, and no step runs in it. It is started fresh for each step that uses it, runs beside the step on one network with it, so the step reaches it at `localhost`, and is removed with the step. A step that writes no `services` starts every service of the file. Two services of one step cannot listen on the same port. The values under `env` are text in the file: a service is given no secret, and it sees neither the workspace nor the step's variables. What the Station does with a service is on [Run a Station](../guide/run-a-station.md#services-beside-a-step).

| Key | Value | Default | Meaning |
|---|---|---|---|
| `image` | image reference | required | The image: a registry address with a tag or a digest. |
| `env` | mapping of name to text | none | Variables of the service, or of every step that runs in the container; a step's own value wins. |
| `service` | `true` or `false` | `false` | true: it runs beside the steps, started fresh for each. Without it, steps run in it by naming it. |
| `command` | text or list of text | the image's own | For a service: the command to run instead of the image's own, one value or a list of arguments. |
| `ready` | mapping | ready once started | For a service: when it is ready. The step's commands start only then. |
| `cpu` | quantity | for a service 100m promised, and no more than a step may use | CPU promised, such as 500m or 2: the service's, or that of a step in it that writes no resources. |
| `memory` | quantity | for a service 512Mi | Memory promised, such as 512Mi or 2Gi, in the same way. |

```yaml
containers:
  go:
    image: registry.example/go:1
    env: { GOFLAGS: -mod=readonly }
  db:
    image: registry.example/postgres:17
    service: true
    env: { POSTGRES_PASSWORD: test }
    ready: { tcp: 5432 }
steps:
  - name: lint
    container: go
    run: make lint
    services: []
  - name: test
    container: go
    run: make test DATABASE=localhost:5432
    services: [db]
    resources: { memory: 4Gi }
```

### A service's ready check (`containers.<name>.ready`)

| Key | Value | Default | Meaning |
|---|---|---|---|
| `run` | text | one of run, tcp, http | A command run inside the service; ready when it exits 0. Exactly one of run, tcp and http. |
| `tcp` | port | one of run, tcp, http | A port on localhost that accepts connections. |
| `http` | mapping | one of run, tcp, http | A GET on localhost that answers 2xx: { path, port }. |
| `every` | duration | 2s | How often to check, at least 1s. |
| `within` | duration | 60s | How long to wait, at most 10m. |

When a service ends or is not ready in time, the step's commands do not run: the step fails with the result `could_not_run`, which `retry` counts as `infrastructure`, and its log has the service's last lines. The time a service takes is not part of the step's `timeout`.

### A service's http check (`containers.<name>.ready.http`)

| Key | Value | Default | Meaning |
|---|---|---|---|
| `path` | text | `/` | Starts with /, with no spaces or shell characters. |
| `port` | port | required | The port on localhost. |

### `resources`

| Key | Value | Default | Meaning |
|---|---|---|---|
| `cpu` | quantity | the Station's | CPU promised, such as 500m, 2 or 0.5; at least 1m. |
| `cpu_limit` | quantity | `cpu` | The most CPU the step may use. Not below cpu. |
| `memory` | quantity | the Station's | Memory promised, such as 512Mi, 6Gi or 2G (Ki Mi Gi Ti are powers of 1024, k M G T of 1000); from 1Mi to 16Ti. |
| `memory_limit` | quantity | `memory` | The most memory the step may use; above it the step is stopped. Not below memory. |

The operator of a Station says the most a step may ask for. A step that asks for more does not run there and its log names the setting; it is never run with less than it asked for.

### `retry`

A whole number is the same as `{ times: N }`. A step without `retry` runs once.

| Key | Value | Default | Meaning |
|---|---|---|---|
| `times` | whole number | required | Extra attempts after a failure, 0 to 10. |
| `wait` | duration | none | The pause before the first retry, 1s to 1h. |
| `backoff` | whole number | 1 | What the pause is multiplied by for each retry after the first, 1 to 10. Goes with wait. |
| `on` | list of causes | every cause, but for what is said below | The causes that are retried: exit, timeout, infrastructure. |

| Cause | What it covers |
|---|---|
| `exit` | The commands ended with a status other than 0, or were killed for using more memory than their limit, or an output was not written or is over a limit. |
| `timeout` | The attempt ran longer than `timeout`. |
| `infrastructure` | Nothing the commands did: the image or the repository could not be read, a secret could not be read, the files of a step before could not be fetched, or the Station that ran the attempt was lost. |

**What is repeated only when you name its cause.** Leaving out `on`, as `retry: 2` does, repeats a step that is known to have ended or not to have begun. It does not repeat one of these, because the step may have done part of its work, or would fail the same way:

| Name in `on` | To repeat also |
|---|---|
| `infrastructure` | a step whose Station was lost or revoked while it ran, a step the Station refused, a repository that refused the credential, and a step that ended with 0 and whose output did not reach the server |
| `exit` | a step that was killed for memory, and one whose commands had begun and whose end the Station did not see |

Name them for a step that may run twice without harm, such as a build or a test: `retry: { times: 2, on: [exit, timeout, infrastructure] }`.

### `on_failure`

With `continue`, a step that failed after its last attempt does not stop the Flight, whose `status` can be `succeeded` with `allowed_failures` 1 or more. **Do not write it on a security scan**, or on any other check that must hold: the pipeline would then pass with the check failed, and only the count says so. Use it for a step whose failure changes nothing for the change under test, such as a report.

### `if_disconnected`

A server that restarts, or a line that is cut, does not end your build. While a Station cannot reach the server, a step that nothing repeats by itself keeps running, keeps its log and its files on the Station, and reports when the server answers again. The Flight shows since when the Station is silent. After 30 minutes without the Station (the setting `pipelines.silent_station_minutes` of the Organization, 2 minutes to a day) the step has failed.

Two kinds of step are ended by their Station about 70 seconds after it last reached the server:

- one whose `retry` names `infrastructure` and that has an attempt left, because the next attempt must not run beside this one;
- one that says `if_disconnected: stop`. Write it on a step that must not go on unseen, such as one that changes a production system.

### `sandbox`

A step is root in its own container, with a root filesystem it can write, so `apt-get install`, `apk add`, `dnf install`, `npm install -g` and `pip install` work. It is only so where that root is nobody privileged on the machine: a Station that runs rootless Podman or Docker as an ordinary user ([Run a Station](../guide/run-a-station.md#steps-that-install-packages)). What is installed is gone when the step ends.

A step runs **strict** (no capability, a read-only root, the image's own user) when any of these says so: the Station (`--strict-steps`, or a machine where root would be more), the pool (`setStationPoolInstalls`), or the file or step with `sandbox: strict`. A file can only take away, never give. A failed strict step ends its log with why, and with where that is changed.

As root in its container a step behaves differently in two cases to know: PostgreSQL and some browsers refuse to run as root. Run them as another user, or set `sandbox: strict` on the step.

### `station`

| Key | Value | Default | Meaning |
|---|---|---|---|
| `pool` | name | the file's `pool`, then the pipeline's own pool | One pool of Stations of the Organization. |
| `labels` | list of labels | none | Labels a Station must all have. At most 16. |

```yaml
steps:
  - name: build
    image: registry.example.com/go:1
    run: make build
  - name: publish
    image: registry.example.com/go:1
    run: make publish
    station: { pool: cloud, labels: [arm64] }
```

**How a step and the file combine.** A step that writes `station` takes its labels from there and not from the file: labels of the two are never added together. Its pool is the one it names, else the one the file names, else the pipeline's own. A step that writes no `station` takes the file's as it is.

A clean-up step runs where its own `station` says, not where the step it cleans up after ran. When what it cleans is on that side, such as a test environment only one pool reaches, give it the same `station`. That means the same pool and labels, not the same machine. The containers and files of a step need no clean-up step: the Station that ran it removes them itself.

**Which pools a file may name.** A file is written by whoever pushes a branch, so the pool decides, not the file. A pool that was never limited takes only the work of the pipelines that chose it as their own. A member who manages Stations may list on the pool (Stations page, or `setStationPoolServes`) pipelines and repositories: the pool is then limited, and takes the work of what it lists and no other. It stays limited when the last one is taken off, until it is opened on purpose. A pool may also say which starts it takes (`push`, `pull_request`, `manual`); one that says nothing takes them all, and one set to `push` before there were pull request runs takes none of those. Every pull request is from a branch of the repository itself, so its author could push there; the one who pushed must hold `pipelines.run`, as for a push. A Flight whose file names a pool that does not take its work, or that does not exist, fails with `definition_invalid` before any step is queued; a pool that stops taking the work later fails the step with `pool_not_allowed`.

What a listing trusts:

- **A pipeline as it is now**: its address, repository link, file and default branch. When one of them changes, the listing ends and someone who manages Stations lists it again.
- **Only a run that read its file from there**: a run keeps where its definition was read from, and a repeat keeps the same. A pool that takes the work by its list takes a step, and a repeat, only while that is still where the pipeline reads from. A run that read it elsewhere, or that an older version started, is refused (`pool_not_allowed` for a step): start a new run.
- **The pipeline's own pool too.** Its Station reads the file that sends the step, so whoever runs that pool's machines can choose what the listed pool is asked to run.
- **Every branch.** No limit by branch exists yet: whoever may push a branch of the repository can reach the pool.

**Labels** choose a Station; only the pool is a boundary. Whoever writes the file may name any label, and a secret grant is not bound to a pool, so put machines that must be kept apart in pools of their own. Labels are given to a Station by the join code it joined with; a Station cannot declare its own. A queued step that no Station can take says in the run which pool or label it waits for.

Every step has a workspace and a clone of its own on the Station that runs it. The pipeline's file is read by a Station of the pipeline's own pool.

### `split`

Divides one step into parts that run at the same time, on as many Stations as there are, so that a long run of tests ends sooner:

```yaml
  - name: test
    image: registry.example/golang:1.25
    split: 8
    list: go list ./...
    run: xargs go test -json > tests.json
    reports: { tests: tests.json }
```

`list` names what there is to do, one item a line: packages, test files, or anything `run` can take. Each part runs the list, and the server answers with the lines of this part. They are on the standard input of `run`, and in the file whose name is in `$LAUNCHWAY_PART_FILE`. So it works with every tool that takes a list: `xargs go test`, `xargs npx playwright test`, `xargs pytest`.

| Key | Value | Default | Meaning |
|---|---|---|---|
| `time` | duration | required | How long the parts should take: the times of earlier runs say how many parts that needs. Without earlier runs there are as many as max says. |
| `max` | whole number of 2 to 100 | required | The most parts, with time. |

**How the items are dealt.** By how long each took in the earlier runs of the pipeline, the longest first, each to the part that has the least to do so far. The times come from `reports.tests`: an item is matched with the file, the suite or the package of a test. An item nobody has seen counts as the average of the others. With no times at all the items are dealt evenly by name, and the Flight says so once.

**Nothing is left out.** The first list fixes the division: every item is in exactly one part. A part that lists something else fails with `list_differs`, and its log names the items that are missing and those that are new. Write a list that gives the same lines each time. The lines may come in any order, an empty line is ignored, and a line that is there twice counts once.

- A part is a step of its own, named `test.1`, `test.2` and so on: it has its own attempts and its own log, and it can be [run again](../guide/pipelines.md) alone. What needs `test` waits for every part.
- When a Station is lost, only its part runs again, if [`retry`](#retry) says so, with the same items.
- A Flight that repeats another keeps the division of the first, so the same items meet the same way. Ask for a new division when you want one.
- A list that names nothing fails its part with `list_empty`, so that a list which broke before it named anything does not make the step green. When there are fewer items than parts, a part with nothing to do ends as succeeded and runs nothing. `time` never makes more parts with work than there are items.
- A list holds at most 10,000 items and 512 KiB, and one line at most 1,000 bytes. The lists of all divided steps of a Flight hold at most 8 MiB together. A longer one fails with `list_too_long`: list packages or files instead of single tests.
- **A list in a pipe can hide a failure.** A shell says of a pipe only how its last command ended: `go list ./... | grep -v /e2e` ends well when `go list` broke halfway. When it then gives the same shorter list each time, nobody can notice, and the items it left out are not run. Avoid pipes that hide a failure: write the list to a file first (`go list ./... > all && grep -v /e2e all`), or use `set -o pipefail` in a shell that has it.
- **`xargs` can read an item as an option.** A line such as `-exec=...` reaches the tool behind `xargs` like any other word. When someone you do not trust can name the items, put `--` before them if the tool knows it (`xargs mytool --`), or have the list give paths that start with `./`.
- The list runs in a container of its own, without the services of the step. What it installs is not there for `run`, so keep it light.
- The `timeout` of the step holds for the list and for `run`, each on its own.
- A line is data. The platform never places one into a script.
- An output of such a step has `$LAUNCHWAY_PART` in its path, for example `path: cover-$LAUNCHWAY_PART.out`, because the step that needs them finds them all side by side.

### `when`

| Key | Value | Default | Meaning |
|---|---|---|---|
| `if` | CEL expression | none | A CEL expression over flight.* that must be true for the step to run. |
| `after` | `failed` or `always` | after every success | failed: the step runs when a step before it failed. always: it runs however those ended, also when the Flight was canceled. Without it, it runs when all of them succeeded. |

A mapping holds at least one of the two. `when: failed` is short for `when: { after: failed }`, and `when: always` for `when: { after: always }`.

```yaml
steps:
  - name: test
    run: make test
  - name: tell
    when: failed
    run: ./tell-the-team "$LAUNCHWAY_FAILED_STEPS failed"
  - name: clean
    when: always
    run: make clean
```

- **What it waits for.** Such a step without `needs` waits for every step above it in a list, and in a mapping for every step that is not such a step itself. With `needs` it waits for those and everything before them. It starts once all of them have ended, so a clean-up never runs beside what it cleans up after.
- **What counts as a failure.** Any step before it that ended `failed`, however far before, also with `on_failure: continue`, and only after its last attempt.
- **What comes after it.** A step below it that waits for success runs only when everything above succeeded: a clean-up that succeeds opens nothing behind a failure. A `when: failed` step that had nothing to do is skipped and stops nothing.
- **What it can read.** `LAUNCHWAY_FLIGHT_STATE` and `LAUNCHWAY_FAILED_STEPS`, with [what every step reads](#what-a-step-can-read).
- **After a cancel.** `always` still runs, for at most 15 minutes after the cancel, or after the time in which a Station that does not answer may still run a step before it; `failed` does not. It does not run when no step of the Flight had begun. A person who cancels the Flight a second time stops it too.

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

### An output (`outputs.<name>`)

Every step starts with a workspace of its own, and two steps of one Flight can run on different Stations. An output hands a file or a directory from one step to the steps that need it:

```yaml
steps:
  build:
    run: make dist
    outputs:
      dist: { type: directory, path: dist }
  deploy:
    needs: build
    run: ./deploy.sh dist
```

| Key | Value | Default | Meaning |
|---|---|---|---|
| `type` | `file` or `directory` | required | What is at the path. A value, such as `string`, is not supported yet: write it to a file. |
| `path` | path | required | One place in the workspace, relative to its root, with no pattern. Not the whole workspace and nothing in `.git`. |

- **Who gets it.** A step that names the other in `needs`, in the same Flight, and no other step. A step further down names it in its own `needs` too. In a list, `needs` is the step above.
- **Where it is.** At the same path. What the checkout has at that path is replaced. For that reason two outputs of one file cannot have the same path, nor one inside the other. The modes of files, their times, and links are kept whose text names a place inside the output; where a link leads through another link is not followed up. No directory above the path may be a link, in the step that writes it and in the checkout it arrives in.
- **All or nothing.** A step that ends with 0 and did not write its output has failed (`output_missing`), and so has one whose output is over a [limit](limits.md#bytes-of-a-step-logs-and-artifacts) (`output_too_large`), or that holds a link that leads out of it, a socket or a device, or a file that could not be read or changed while it was read (`output_unusable`). The last line of the step's log names the file. A step that failed hands nothing on, so with `on_failure: continue` the steps after it start without the files.
- **Checked on arrival.** The Station that needs the files compares them with the SHA-256 kept by the server before it starts the step. When they cannot be fetched the step does not run (`input_unavailable`).
- **Kept for 7 days**, for a [repeat](../architecture/pipelines/index.md#running-a-flight-again) of the steps that failed. After that the repeat is refused and names the step to run again as well. An output is not listed or offered for download: files for people are `artifacts`.
- **Secrets.** The log is masked and the files are not: a step that writes a secret into its output hands the secret to the steps that need it, and it stays in the store, encrypted, for the 7 days. Do not write one there. Give the later step its own `secrets`.
- **Trust.** Files made on a less trusted pool of Stations can reach a step that has secrets: such a step should treat them as data. An earlier step can replace a script a later step runs, so do not run a script out of an output in a step that has secrets.

## Steps as a list

`steps` is a list that runs top to bottom: each step waits for the step above it. Write `- parallel:` with a list of at least two steps to run them together; the step after the block waits for all of them. A step in a list carries its name in `name`. `needs` stays available and means wait only for these steps: it may name any step above, and a step below or in the same block is refused. A block cannot hold another block. Step names are unique across the whole file, blocks included.

The order is the same graph `needs` writes, with the same rule: a step runs when every step it waits for succeeded. A step that failed, or that was skipped because its condition was false, leaves the steps that wait for it skipped, so in a list everything below it is skipped unless it says `needs` for something else, or [`when: failed` or `when: always`](#when).

The older form, a mapping of step names to steps, is still read: steps without `needs` start together. Both forms give the same normalized definition.

```yaml
steps:
  - name: build
    image: registry.example/go:1
    run: make build
  - parallel:
      - name: lint
        image: registry.example/go:1
        run: make lint
      - name: test
        image: registry.example/go:1
        run: make test
  - name: package
    image: registry.example/go:1
    run: make package
```

## What a step can read

Every step has these variables in its environment. One that has no value in this run is there and empty, so a script under `set -u` can ask for it, but for those that say in which steps they are.

| Variable | Value |
|---|---|
| `CI` | `true`. A file may write its own value. |
| `LAUNCHWAY` | `true`. A file may write its own value. |
| `LAUNCHWAY_RUN_ID` | The id of the Flight. |
| `LAUNCHWAY_RUN_NUMBER` | The number of the Flight in its pipeline, from 1. |
| `LAUNCHWAY_PIPELINE` | The name of the pipeline. |
| `LAUNCHWAY_STEP` | The name of the step, as the file writes it. |
| `LAUNCHWAY_PART` | Only in a step with [`split`](#split): which part this is, from 1. |
| `LAUNCHWAY_PARTS` | Only in a step with `split`: how many parts there are. |
| `LAUNCHWAY_PART_FILE` | Only in a step with `split`, while `run` runs: the file that holds the items of this part, one a line. |
| `LAUNCHWAY_ATTEMPT` | The attempt of the step, from 1. |
| `LAUNCHWAY_EVENT` | What started the Flight: `push`, `pull_request` or `manual`. A Flight that repeats another says what the first one said. |
| `LAUNCHWAY_REF` | The full name of the ref, such as `refs/heads/main` or `refs/tags/v1`, and `refs/launchway/pull/12/merge` for the pull request 12; the commit when the Flight was started for a commit. |
| `LAUNCHWAY_BRANCH` | The branch, such as `main`. Empty for a tag, a commit and a pull request. |
| `LAUNCHWAY_TAG` | The tag, such as `v1`. Empty for anything else. |
| `LAUNCHWAY_PULL_REQUEST` | The number of the pull request, such as `12`. Empty when the Flight is for none, as are the two below. |
| `LAUNCHWAY_PULL_REQUEST_INTO` | The target branch of the pull request, such as `main`. |
| `LAUNCHWAY_PULL_REQUEST_HEAD` | The full id of the newest commit of the pull request. |
| `LAUNCHWAY_COMMIT` | The full id of the commit the step has checked out; for a pull request, its change merged with the target branch. |
| `LAUNCHWAY_COMMIT_TIME` | When the commit was made, as `2026-11-20T12:46:16Z`. Only in a step that has a checkout, and not for a commit whose date cannot be read. |
| `SOURCE_DATE_EPOCH` | The same time in seconds, which many build tools read to give the same bytes each time. There when `LAUNCHWAY_COMMIT_TIME` is. A file may write its own value. |
| `LAUNCHWAY_FLIGHT_STATE` | Only in a step with `when: failed` or `when: always`: `succeeded`, `failed` or `canceled`, as things stand when it starts. |
| `LAUNCHWAY_FAILED_STEPS` | Only in such a step: the names of the steps that failed, at most 20, with commas between. |

There is no variable with the Project yet: a pipeline does not carry its Project so far.

A branch and a tag are named by whoever pushes them. Their names are values and never part of the script, so write them in quotes: `"$LAUNCHWAY_BRANCH"`.

## Checked ahead and refused

The keys and kinds of step below are written into the parser ahead of the parts of the platform that will run them. **A file that uses one is refused** with `not_yet_supported`, so no setting is ever accepted and then left out. Their values are checked at the same time, so a mistake in one is reported with the refusal. The tables give the shape that is checked. It becomes the file format for a key when the platform runs that key.

| Where | Key or kind | Value | Meaning |
|---|---|---|---|
| top level | `workspace` | mapping | What travels between steps: exclude lists paths left out of the workspace that is carried from step to step. |
| `defaults` | `cache` | list of caches | The caches of a step that sets none, written as for a step. |
| step | `cache` | list of caches | Directories kept between Flights: restored before the commands and saved after them. At most 10. |
| step | `reports` | mapping | Files the step writes that the platform reads once it ends, passed or failed: tests, findings, sbom, coverage, html. |
| step | `kind` | `approval`, `image`, `deploy`, `verify` or `rollback` | A step that does something other than run commands. |

### `workspace`

| Key | Value | Default | Meaning |
|---|---|---|---|
| `exclude` | text or list of patterns | none | Paths left out of the workspace that is carried from step to step, relative to the repository's root. A step's own files there stay in that step. At most 50; not `.`, `*` or `**`. |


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
| `findings` | text or list of patterns | none | Security scanner results in `SARIF` 2.1.0. |
| `sbom` | text or list of patterns | none | Software bills of materials in CycloneDX JSON, kept as the step's artifacts. |
| `coverage` | patterns or mapping | none | Coverage reports (Cobertura, JaCoCo, LCOV, Go `coverprofile`): files, or { paths, fail_under }. |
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

### Kinds of step

A step is a script step unless `kind` says otherwise. The kinds are `approval`, `image`, `deploy`, `verify` and `rollback`. A kind has its own closed list of keys. The body of a kind is validated when the file is read. Nothing runs a kind other than a script yet, so the file is refused; the normalized form keeps the body as a tree of values (`body`) for the stages that will run it.

#### An approval step (`step_approval`)

| Key | Value | Default | Meaning |
|---|---|---|---|
| `description` | text | none | One line saying what the step is for. |
| `needs` | text or list | none | The step or steps that must finish first. |
| `when` | `failed`, `always` or mapping (when) | none | When the step runs: failed (a step before it failed), always (however those ended), or a mapping such as { if: "flight.branch == 'main'" }. |
| `timeout` | text | none | The longest one attempt may run: a duration such as 10m, from 1s to 24h. |
| `kind` | `approval` | `step` | What the step is: step (the default, runs commands), approval, image, deploy, verify or rollback. |
| `message` | text | required | The question to decide: one line of at most 500 characters. |
| `approvers` | mapping (approvers) | none | Who may decide and how many distinct people must approve. Default: anyone with the operator role, one approval. |
| `deployment` | text | none | A deploy step this approval guards. The approval must need it. |

#### Approvers (`approvers`)

| Key | Value | Default | Meaning |
|---|---|---|---|
| `groups` | text or list | none | Groups, as the sign-in provider gives them. A member of any may decide. |
| `users` | text or list | none | Users. Any of them may decide. |
| `count` | whole number | `1` | How many distinct people must approve, 1 to 5. With users only, not more than the users listed. |

#### A rollback step (`step_rollback`)

| Key | Value | Default | Meaning |
|---|---|---|---|
| `description` | text | none | One line saying what the step is for. |
| `needs` | text or list | none | The step or steps that must finish first. |
| `timeout` | text | none | The longest one attempt may run: a duration such as 10m, from 1s to 24h. |
| `kind` | `rollback` | `step` | What the step is: step (the default, runs commands), approval, image, deploy, verify or rollback. |
| `deployment` | text | required | The deploy step it rolls back. The step must need it. |
| `abort_first` | `true` or `false` | `false` | Abort the deployment's rollout first, then revert. Needs a rollout on the deploy step. |

#### An image step (`step_image`)

| Key | Value | Default | Meaning |
|---|---|---|---|
| `description` | text | none | One line saying what the step is for. |
| `needs` | text or list | none | The step or steps that must finish first. |
| `when` | `failed`, `always` or mapping (when) | none | When the step runs: failed (a step before it failed), always (however those ended), or a mapping such as { if: "flight.branch == 'main'" }. |
| `timeout` | text | none | The longest one attempt may run: a duration such as 10m, from 1s to 24h. |
| `retry` | whole number or mapping (retry) | none | Extra attempts after a failure, 0 to 10, or { times, wait, backoff, on } to pause between them and say which causes are retried. |
| `on_failure` | `stop`, `continue` | none | stop (default): a failure that is not retried fails the Flight. continue: the step ends failed (allowed), what needs it runs, and the Flight can still succeed. |
| `kind` | `image` | `step` | What the step is: step (the default, runs commands), approval, image, deploy, verify or rollback. |
| `context` | text | `.` | The build context: a directory of the workspace. Default: the workspace. |
| `file` | text | none | The Dockerfile, relative to the workspace. Default: Dockerfile in the context. |
| `target` | text | none | A stage of the Dockerfile. |
| `platforms` | text or list | none | os/arch or os/arch/variant, one value or a list: at most 8, no repeats. Default: the builder's own. |
| `build_args` | mapping | none | Build arguments, name to a value. At most 50. Recorded in the provenance: never put a secret in one. |
| `secrets` | list | none | Build secrets, each { id, secret }. At most 20. They reach the build only as RUN --mount=type=secret. |
| `tags` | list | none | Names to push under: { registry, repository, tag }. At least 1, at most 20; required unless push is false. |
| `push` | `true` or `false` | `true` | Push the image. Pull-request and draft runs never push, whatever it says. Default true. |
| `cache` | mapping (image_cache) | none | A repository the build cache is read from and written to: { registry, repository }. |
| `sbom` | `true` or `false` | `false` | Make a CycloneDX SBOM of each platform's image. Default false. |
| `provenance` | `true` or `false` | `true` | Record where the image came from. Default true. |
| `sign` | `true` or `false` or mapping (image_sign) | none | true signs with the Station's own key; a mapping signs with a key from a secret store. |
| `scan` | `true` or `false` or mapping (image_scan) | none | true scans for known vulnerabilities and records them; a mapping sets the policy { mode, fail_on }. |

#### An image tag (`image_tag`)

| Key | Value | Default | Meaning |
|---|---|---|---|
| `registry` | text | none | A registry the Station's configuration names, in lower case. Default: the built-in registry. |
| `repository` | text | required | The repository in that registry, without the host, such as team/app. |
| `tag` | text or mapping | required | The tag: text, or { run: short_sha } or { output: step.key }. |

#### An image cache (`image_cache`)

| Key | Value | Default | Meaning |
|---|---|---|---|
| `registry` | text | required | A registry the Station's configuration names. |
| `repository` | text | required | The cache repository, such as team/cache/app. |

#### An image build secret (`image_secret`)

| Key | Value | Default | Meaning |
|---|---|---|---|
| `id` | text | required | The ID the Dockerfile uses in RUN --mount=type=secret,id=. Unique in the step. |
| `secret` | mapping (secret) | required | Where the value is kept: a secret reference. |

#### Image signing (`image_sign`)

| Key | Value | Default | Meaning |
|---|---|---|---|
| `key` | mapping (secret) | required | A cosign private key in a secret store: a secret reference. |
| `password` | mapping (secret) | none | The key's password, if it is encrypted: a secret reference. |

#### Image scanning (`image_scan`)

| Key | Value | Default | Meaning |
|---|---|---|---|
| `mode` | `report`, `enforce` | `report` | report records what is found; enforce fails the step, before anything is pushed, on a finding at fail_on or worse. Default report. |
| `fail_on` | `critical`, `high`, `medium`, `low` | none | critical, high, medium or low. Required with mode: enforce. |

#### A deploy step (`step_deploy`)

| Key | Value | Default | Meaning |
|---|---|---|---|
| `description` | text | none | One line saying what the step is for. |
| `needs` | text or list | none | The step or steps that must finish first. |
| `when` | `failed`, `always` or mapping (when) | none | When the step runs: failed (a step before it failed), always (however those ended), or a mapping such as { if: "flight.branch == 'main'" }. |
| `timeout` | text | none | The longest one attempt may run: a duration such as 10m, from 1s to 24h. |
| `kind` | `deploy` | `step` | What the step is: step (the default, runs commands), approval, image, deploy, verify or rollback. |
| `environment` | text or mapping | required | The environment: a name, or { input: name }. |
| `service` | text | none | What is deployed there. Default: the Project's name. |
| `version` | text or mapping | none | What the environment's current version shows. Default { run: short_sha }. |
| `address` | text or mapping | none | Where this deployment can be seen: an http or https address in place, or { output: step.key }. |
| `argocd` | mapping (argocd) | required | How to launch with Argo CD. |
| `rollout` | mapping (rollout_ref) | none | An Argo Rollouts rollout to wait for as well. |
| `on_cancel` | `leave`, `abort` | `leave` | leave (default), or abort: when the run is canceled by hand while the deployment is open, abort the rollout. abort needs rollout. |

#### Argocd (`argocd`)

| Key | Value | Default | Meaning |
|---|---|---|---|
| `application` | text | required | The Argo CD application. |
| `write_back` | mapping (write_back) | required | The commit to make: `{ repo, branch, changes }`. |
| `sync` | mapping (sync) | none | Whether and how to ask Argo CD to sync. |
| `health` | `application`, `resources` | `application` | application (default): the application's sync and health decide. resources: only the resources under sync.resources decide. |

#### Write_back (`write_back`)

| Key | Value | Default | Meaning |
|---|---|---|---|
| `repo` | text | required | A repository the launch Station's configuration names. |
| `branch` | text | required | The branch to commit to. |
| `changes` | list | required | The edits to make: at least 1, at most 50. |

#### A change (`change`)

| Key | Value | Default | Meaning |
|---|---|---|---|
| `file` | text | required | The file, relative to the repository's root. |
| `image` | text | none | The image whose references change, such as team/shop. With tag or digest. |
| `tag` | text or mapping | none | The new tag. |
| `digest` | text or mapping | none | The new digest, such as { output: image.digest }. |
| `format` | `tag`, `digest`, `tag_and_digest` | none | tag, digest or tag_and_digest. Default: from the values given. |
| `set` | text | none | The scalar to change, as a YAML path such as image.tag. With value. |
| `value` | text or mapping | none | Its new value. |

#### Sync (`sync`)

| Key | Value | Default | Meaning |
|---|---|---|---|
| `request` | `auto`, `always`, `never` | `auto` | auto (default: ask only if the application does not sync by itself), always or never. |
| `resources` | list | none | Sync, and judge, only these. At most 50. |
| `prune` | `true` or `false` | `false` | Prune resources Git no longer has. Default false. |
| `windows` | `wait`, `fail` | `wait` | While an Argo CD sync window does not allow the sync: wait (default) or fail. |
| `refresh` | `ask`, `never` | `ask` | ask (default): ask Argo CD to re-read the repository while waiting. never: wait for Argo CD to look by itself. |
| `leftovers` | `report`, `warn` | `report` | With pruning off, what to do about objects an earlier render made: report (default) or warn. |

#### A sync resource (`sync_resource`)

| Key | Value | Default | Meaning |
|---|---|---|---|
| `kind` | text | required | As Kubernetes writes it, such as Rollout or Deployment. |
| `name` | text | required | The resource's name. |
| `namespace` | text | none | The resource's namespace. |
| `group` | text | none | The API group. Required for kinds other than the common ones. |

#### Rollout (`rollout_ref`)

| Key | Value | Default | Meaning |
|---|---|---|---|
| `name` | text | required | The rollout's name. |
| `namespace` | text | required | Its namespace. |
| `until` | `healthy`, `paused` | `healthy` | healthy (default), or paused: end the step at the rollout's first indefinite pause. |
| `pauses` | `wait`, `promote`, `fail` | `wait` | What to do at an indefinite pause on the way to healthy: wait (default), promote or fail. Not with until: paused. |
| `unverified` | `true` or `false` | `false` | Say that real traffic may reach the new version before a verify step proved it. Default false. |

#### A verify step (`step_verify`)

| Key | Value | Default | Meaning |
|---|---|---|---|
| `description` | text | none | One line saying what the step is for. |
| `needs` | text or list | none | The step or steps that must finish first. |
| `when` | `failed`, `always` or mapping (when) | none | When the step runs: failed (a step before it failed), always (however those ended), or a mapping such as { if: "flight.branch == 'main'" }. |
| `timeout` | text | none | The longest one attempt may run: a duration such as 10m, from 1s to 24h. |
| `kind` | `verify` | `step` | What the step is: step (the default, runs commands), approval, image, deploy, verify or rollback. |
| `deployment` | text | none | The deploy step whose deployment to watch. One of deployment, or environment with service. |
| `environment` | text | none | Instead of deployment: the environment to watch, with service. |
| `service` | text | none | The service to watch, with environment. |
| `delay` | text | `0` | Before the first interval, to let the new version warm up: at most 1h. Default 0s. |
| `duration` | text | `600` | The window to watch: a whole number of intervals, at most 6h. Default 10m. |
| `interval` | text | `60` | How often readings are taken and judged, at least 10s. At most 120 intervals fit in the window. Default 1m. |
| `sensitivity` | `low`, `medium`, `high` | `medium` | low, medium (default) or high: how large a deviation must be to fail. |
| `baseline` | whole number or `false` | `3` | How many earlier passed verifications to compare with, 0 to 10, or false for none. Default 3. |
| `on_fail` | `fail`, `abort`, `rollback` | `fail` | fail (default), abort (also abort the rollout at once) or rollback (leave the revert to the roll back step). |
| `on_inconclusive` | `fail`, `pass`, `pause` | `fail` | fail (default), pass or pause (wait for a person). |
| `params` | mapping | none | Typed values the queries use as {{name}}: { run: sha }, { input: name }, { output: step.key } or { deployment: fact }. At most 30. |
| `metrics` | list | none | The metrics to read and judge. At most 20. At least one of metrics and logs. |
| `logs` | list | none | The log queries to read, cluster and compare. At most 10. |
| `decide` | `statistics` | `statistics` | statistics (default): the verdict is made by built-in statistics. |

#### A verify metric (`verify_metric`)

| Key | Value | Default | Meaning |
|---|---|---|---|
| `name` | text | required | Lower-case letters, digits, - and _, starting with a letter; unique among metrics and logs. |
| `source` | text | required | A health source of the Station. |
| `query` | text | none | The query in the source's language, at most 8 KiB. Exactly one of query, statement and check. |
| `stable_query` | text | none | The same for the stable version, read in the same interval. |
| `statement` | text | none | For SQL and HTTP sources: the name of a statement the source's operator wrote. |
| `index` | text | none | For Elasticsearch and OpenSearch: the index to search. |
| `check` | mapping (verify_check) | none | Instead of query: a call the Station makes itself to the service. |
| `direction` | `higher-is-worse`, `lower-is-worse`, `either` | `higher-is-worse` | higher-is-worse (default), lower-is-worse or either. |
| `max` | number | none | A fixed upper bound. |
| `min` | number | none | A fixed lower bound. Not above max. |
| `fail_fast` | mapping (verify_fail_fast) | none | { max, min }: a reading beyond these fails the whole verification at once. |
| `failures` | whole number | none | Failing intervals in a row that fail the metric, 1 to 120. Default 2. |
| `min_intervals` | whole number | none | Intervals with data a metric needs, 1 to 120. Default: half the intervals. |
| `min_points` | whole number | `1` | Readings an interval needs to count as having data, 1 to 500. Default 1. |
| `step` | text | `30` | The resolution of the readings, 5s to 1h. Default 30s. |
| `baseline` | `true` or `false` | `true` | false turns the comparison with earlier verifications off for this metric. Default true. |

#### Fail_fast (`verify_fail_fast`)

| Key | Value | Default | Meaning |
|---|---|---|---|
| `max` | number | none | A reading above this fails the verification at once. |
| `min` | number | none | A reading below this fails the verification at once. |

#### A verify check (`verify_check`)

| Key | Value | Default | Meaning |
|---|---|---|---|
| `kind` | `http`, `tcp` | `http` | http (default), or tcp: the call only connects. |
| `url` | text | required | http://host:port/path or https://...; for tcp host:port. No user, no password, no placeholders. |
| `method` | `GET`, `HEAD` | `GET` | GET (default) or HEAD: a health check never changes anything. |
| `status` | text or list | none | The statuses that count as healthy: 200, a class such as 2xx, or a range such as 200-299. Default [2xx]. |
| `body_contains` | text | none | Text the first 64 KiB of the answer must contain. |
| `json` | mapping (verify_check_json) | none | { path, equals }: the answer is JSON and the value at the dotted path equals the text. |
| `headers` | mapping | none | Headers sent as written, at most 10. Authorization and Cookie are refused here. |
| `secret_headers` | mapping | none | Header name to a secret reference; the Station reads the value for each interval and it is never shown. |
| `timeout` | text | `5` | One call, 1s to 30s. Default 5s. |
| `max_latency` | text | none | The slowest answer that counts as healthy, at least 1s here. |
| `every` | text | `5` | The time between calls, at least 1s. Default 5s. |
| `success` | number | `1` | The share of calls in an interval that must be healthy, above 0 and at most 1. Default 1. |
| `server_name` | text | none | The name to verify in the TLS certificate, when the address is not that name. |

#### A JSON check (`verify_check_json`)

| Key | Value | Default | Meaning |
|---|---|---|---|
| `path` | text | required | A dotted path into the JSON answer. |
| `equals` | text | required | The text the value there must equal. |

#### A verify log query (`verify_log`)

| Key | Value | Default | Meaning |
|---|---|---|---|
| `name` | text | required | As for a metric. |
| `source` | text | required | A health source, such as Loki, ClickHouse or Elasticsearch. |
| `query` | text | none | The query in the source's language. Exactly one of query and statement. |
| `stable_query` | text | none | The same for the stable version. |
| `statement` | text | none | The name of a statement the source's operator wrote. |
| `index` | text | none | For Elasticsearch and OpenSearch: the index to search. |
| `errors` | `auto`, `all` | `auto` | auto (default): clusters whose lines have words such as error, exception or panic are errors; all: the query selects only errors. |
| `max_lines` | whole number | `5000` | Lines read per interval, 1 to 50000. Default 5000. |
| `baseline` | `true` or `false` | `true` | false turns the comparison with earlier verifications off. Default true. |

## Keys that are refused

These keys are recognized so that a file that uses one fails when it is read. The code is `not_yet_supported`. Source: the `later` field of each key in `buildGrammar`.

| Mapping | Key | What is missing |
|---|---|---|
| top level | `libraries` | Shared libraries are not supported yet; write the steps in this file |
| top level | `timeout` | A limit for the whole Flight is not supported yet; set timeout on each step |
| top level | `lane` | Lanes are not supported yet |
| top level | `uses` | Using a pipeline template is not supported yet; write the steps in this file |
| top level | `with` | Using a pipeline template is not supported yet |
| top level | `change` | Changing the steps of a template, with change: and add:, is not supported yet |
| top level | `add` | Changing the steps of a template, with change: and add:, is not supported yet |
| `on` | `schedule` | Schedules are not supported yet |
| `on` | `webhook` | Named webhooks are not supported yet |
| `checkout` | `ref` | Cloning a ref other than the Flight's commit is not supported yet; the clone is always the Flight's commit |
| step | `interpreter` | Choosing the interpreter of the commands, as interpreter: python3, is not supported yet; the commands run with sh -e, and another language is started from run, for example python3 script.py |
| step | `uses` | Using a template or a custom step is not supported yet; write run: and image: here |
| step | `with` | Using a template or a custom step is not supported yet |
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
| `when` | `upstream` | How the steps before it ended is written when: failed, when: always, or after in a mapping |
| `when` | `changed` | Testing the changed files is not supported yet |
| artifact | `when` | Choosing when files are kept (on success, on failure or always) is not supported yet |
| artifact | `retain` | Choosing how long files are kept is not supported yet |
| approval step | `inputs` | Asking for typed answers is not supported yet |
| image step | `fetch` | Fetching artifacts of earlier steps into the build is not supported yet |
| deploy step | `fleet` | Delivering to a fleet of hosts is not supported yet |
| verify step | `model` | Explaining the verdict with a model is not supported yet |
| verify check | `insecure_tls` | Skipping the certificate check is not supported: verification of certificates is never turned off |
| top level | `workspace` | Choosing what travels between steps is not supported yet |
| `defaults` | `cache` | Caches are not supported yet |
| step | `cache` | Caches are not supported yet |
| `reports` | `findings` | Reading security findings is not supported yet |
| `reports` | `sbom` | Reading software bills of materials is not supported yet; keep the file with artifacts |
| `reports` | `coverage` | Reading coverage is not supported yet |
| `reports` | `html` | Hosting HTML reports is not supported yet; keep the directory with artifacts |
| `reports.tests` | `attachments` | Keeping the files a test report names is not supported yet; keep the directory with artifacts |

## Keys written another way

A key the format does not have is refused as `unknown_key`, and the problem suggests the key to write. Source: `topForeign`, `stepForeign` and `smallForeign` in `modules/pipelines/definition/keys.go`.

| Key | Where | Write instead |
|---|---|---|
| `runner` | top level, step | `station` |
| `params`, `parameters` | top level, step | `inputs` |
| `skip`, `extend`, `replace`, `stages` | top level, step | `change`, and `add` for new steps |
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
| Artifact name, output name | `^[a-z0-9][a-z0-9._-]{0,62}$` |
| Variable name | `^[A-Za-z_][A-Za-z0-9_]*$`; names starting `LAUNCHWAY_` are reserved |
| Secret store name | `^[a-z][a-z0-9_-]{0,62}$` |
| Pool of Stations | `^[a-z][a-z0-9-]{0,39}$` |
| Label of a Station | `^[a-z0-9][a-z0-9._=-]{0,62}$` |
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
| `implicit_needs` | `ImplicitNeeds` | 10,000 |
| none (an `invalid_value` problem) | `Parts` | 100 parts of one step |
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
| `outputs` | the constant `maxOutputs` of `outputs.go` | 10 |
| none (a warning, `inline_code_long`) | `InlineLines` | 10 lines of commands in a step |
| `patterns` | `Patterns` | 100 |
| `pattern_bytes` | `PatternBytes` | 256 |
| `image_bytes` | `ImageBytes` | 512 |
| `containers` | `Containers` | 20 |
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
| `schema` | The lowest version of the format that can read the definition. `Decode` refuses a higher one than `SchemaVersion`, which is 4. A definition needs 4 when it has `sandbox`, or a step has `split`; otherwise 3 when it has `services`, or a step has `after`, `resources` or `reports`, otherwise 2 when a step has `retry`, `on_failure` or `if_disconnected`, and 1 without. A key that a released version does not run raises the number, so that a server of that version refuses the definition and does not run it without the key. One that holds a setting [written ahead](#checked-ahead-and-refused) would need 5; the parser gives no such definition. |
| `name` | The pipeline name. |
| `on` | An object, always present. `push` and `pull_request` are members only when the file writes them. A `push` has `all_branches` (true when the file lists no branch and no tag: every branch, and no tag), `branches`, `tags`, `paths` and `paths_ignore`, each list present and empty when not written. A `pull_request` has `into`, `paths` and `paths_ignore`. |
| `checkout` | `enabled`, `depth`, `sparse`, `submodules` (`off`, `on` or `recursive`), `large_files`. |
| `supersede`, `supersede_default_branch` | `supersede` is present only when the file writes the key, and says whether a newer push replaces older Flights. `supersede_default_branch` is present, and true, only when the file says so for the default branch too. |
| `workspace` | Present only when the file writes it: `exclude`, sorted. |
| `services` | Present only when a container of the file has `service: true`: those containers by name, each with `image`, `env`, and when written `command`, `ready` (`kind`, `run` or `port`, `path`, `every_seconds`, `within_seconds`), `cpu_millis`, `memory_bytes`. |
| `station` | Present only when the file writes it: `pool` and `labels`. |
| `sandbox` | Present only when the file writes it: `strict`. A step has its own `sandbox` the same way. |
| `steps` | The steps in the order written (a list is flattened with every `needs` written out). Each has `name`, `kind` when it is not a script, `body` for the keys of a kind, `description`, `image`, `run`, `needs`, `when`, `timeout_seconds`, `env`, `secrets`, `artifacts`, and when written or defaulted `services` (the names the step starts, every service when the step names none), `resources` (`cpu_millis`, `cpu_limit_millis`, `memory_bytes`, `memory_limit_bytes`; a limit that is not written equals what is promised), `retry` (`times`, `wait_seconds`, `backoff`, `on`), `cache` (sorted by name; `name`, `paths`, `key`, `fallback`, `save`, `sensitive`, `share`, `max_age_seconds`), `reports` (`tests`, `findings`, `sbom`, `coverage`, `html`; each only when written), `on_failure` (`continue` only), `after` (`failed` or `always`), `if_disconnected` (`stop` only), `station`, `split` (`parts`, or `time_seconds` and `max`; `list`) and `member` (`of`, `part`, `parts`), which a part has in the definition of a Flight. |
| `steps[].image` | `ref`, `registry`, `repository`, `tag`, `digest`, `pinned`. |
| `steps[].needs` | Step names, sorted. |
| `steps[].env` | `defaults.env`, then the variables of the container the step names, then the step's own: a later one wins. |
| `steps[].secrets` | Variable name to `store`, `key` and `field`: where to find the value, never the value. |
| `steps[].when` | `if` and `language`, the version of the expression language it was checked under. |
| `steps[].artifacts` | `name` and `paths`, sorted by name. |
| `steps[].outputs` | `name`, `type` and `path`, sorted by name. |

## JSON Schema

Source: `Schema` in `modules/pipelines/definition/schema.go`; the golden file is `modules/pipelines/definition/testdata/schema.json`.

| Property | Value |
|---|---|
| Dialect | JSON Schema 2020-12 |
| Properties | The supported keys of each mapping, with their value shape and description; `steps` is a mapping or a list, and `kind` is `step` |
| Refused keys | Not properties, so an editor marks them; listed with their sentence under `x-not-yet-supported` |
| Extra keys | `additionalProperties` is false on every mapping |
| Limits | The schema follows the `Limits` it is given |
