<!--
How this page is checked (read before editing).

Each table marked with the HTML comment "keys: runner" (written as a comment on the line
before the table) lists settings: its rows start with the setting's full path in a code span,
such as `kubernetes.namespace`. A list's items are written [] (`images.builders[].name`) and a
map's entries <name> (`secrets.<name>.type`). The Go test internal/config/docs_reference_test.go
finds every setting a runner's --config file may hold, by reflection over the structs the
loader decodes into (it refuses unknown keys), and fails if a setting has no row here, or a row
names a setting that does not exist. The server's runner: section is checked against this page
too, without the prefix.

A ```yaml block preceded by a line with the HTML comment "validate-config runner" is loaded
with the runner's loader by the same test.
-->

# Runner configuration reference {#runner-configuration-reference}

This page lists every setting of a runner's configuration file, read by
`launchway runner --config runner.yaml`, with the flags and environment variables that override
them. The same settings, except `server`, `name`, `data` and `deploy`, make up the `runner:`
section of the [server's configuration](server-config.md#runner), for the runner built into the
server. It is for operators who run [runners](../glossary.md#runner); for a walk-through, see
[Connect a runner](../howto/connect-runner.md).

## How settings are read

A runner takes each setting from the first of:

1. a flag on the command line;
2. an environment variable, for the server URL and the token only;
3. the `--config` file;
4. the default.

| Flag | Variable | File setting | Default |
|---|---|---|---|
| `--server URL` | `LAUNCHWAY_SERVER` | `server` | required |
| `--token T` | `LAUNCHWAY_RUNNER_TOKEN` | never in the file | the shared runner token or a pool's token; give this or `--join`, not both. Not needed once the runner is enrolled |
| `--join J` | `LAUNCHWAY_JOIN` | never in the file | a join token, to enrol the runner once and give it an identity of its own. Not needed once the runner is enrolled |
| `--labels a,b` | | `labels` | none |
| `--name NAME` | | `name` | the host name |
| `--data DIR` | | `data` | `launchway-runner` |
| `--concurrency N` | | `concurrency` | `2` |
| `--executor E` | | `executor` | `auto` |
| `--k8s-context C` | | `kubernetes.context` | the kubeconfig's current context |
| `--k8s-namespace NS` | | `kubernetes.namespace` | the context's namespace, else `default` |
| `--k8s-unrestricted` | | `kubernetes.restricted: false` | restricted. The flag also drops `run_as_user` and `run_as_group` from the file |
| `--secrets-config FILE` | | `secrets` | none. The file holds the same map as `secrets`, and replaces the file's `secrets` entirely |
| `--health-listen ADDR` | | | none. Serves `/healthz` (the process is up), `/livez` (the loop that takes work polled within five minutes) and `/readyz` (the server answered within two minutes), such as `:8081` |
| `--metrics-listen ADDR` | | | none. Serves `/metrics` (the [metrics reference](metrics.md)), such as `:9102`. A bearer token is read from `LAUNCHWAY_METRICS_TOKEN` if set. For a runner that also exports traces: `LAUNCHWAY_TRACING_ENDPOINT`, `LAUNCHWAY_TRACING_HEADERS` and `LAUNCHWAY_TRACING_SAMPLE_RATIO` |
| `--profile-listen ADDR` | | | `127.0.0.1:9103` (loopback), or `LAUNCHWAY_PROFILING_LISTEN`. Serves [profiles](../howto/profiling.md), on a listener of its own that is not the metrics one. They need `LAUNCHWAY_PROFILING_TOKEN` (not the metrics token); without it every profile answers 403. A non-loopback address with no token is refused at start. A bad `LAUNCHWAY_PROFILING_*` value is refused at start, naming the variable. A runner has no audit log: what is taken is written to its log |
| `--config FILE` | | | none |

The token is the shared runner token for build runners, or a
[runner pool's](server-config.md#runner-pools) token for a launch (deploy) runner. A runner enrolled with a
join token has no use for it: it keeps its identity (a key it made, under `<data>/identity`), and
starts without `--join` or `--token`. See
[runners on other machines and clusters](../guide/runner-identity.md). Relative paths in the
file are relative to the file's directory. Unknown settings are refused, naming the line.

`launchway run`, which runs a pipeline on your own machine, takes `--executor`, the `--k8s-*` flags,
`--secrets-config FILE` and `--images-config FILE` (a file with an `images:` section as below). It
also has an `env` secret store over your own environment.

## A complete example

<!-- validate-config runner -->
```yaml
server: https://launchway.example.com
name: build-2
data: /var/lib/launchway-runner
concurrency: 4
executor: kubernetes
kubernetes:
  namespace: builds
  helper_image: registry.example.com/busybox:1.37
  service_account: builder
  node_selector: { pool: builds }
  cpu: 250m
  memory: 256Mi
  memory_limit: 4Gi
  image_pull_secrets: [registry-credentials]
  keep_failed: 0s
  start_timeout: 10m
  restricted: true
  run_as_user: 1000
  run_as_group: 1000
  user_entry: true
secrets:
  vault:
    type: vault
    address: https://vault.example.com:8200
    role: launchway
    projects: [payments, "web-*"]
    keys: ["apps/*/*"]
  mounted:
    type: file
    dir: /var/run/launchway-secrets
reports:
  max_files: 100
  max_file_mib: 64
  max_total_mib: 20
```

## Runner settings {#runner-settings}

<!-- keys: runner -->
| Setting | Type | Default | Description |
|---|---|---|---|
| `server` | URL | required | The server's address. Runners only connect outbound, to any server sharing the database |
| `name` | text | the host name | Shown on the runners page. The runner's identity is `runner-<name>` |
| `data` | directory | `launchway-runner` | Where runs' workspaces are cloned |
| `concurrency` | whole number | `2` | Steps it runs at once. All of a Flight's steps go to the runner that took its first step, so a Flight's parallel steps share this |
| `allow_unsandboxed_steps` | boolean | `false` | Whether the host executor may run [custom steps](step-manifest.md), although it runs them as plain processes and cannot enforce their sandbox (no network, a read-only workspace). Off, a runner with the host executor refuses them and says why; only for a machine that runs code its owner trusts. The container and Kubernetes executors always sandbox them |
| `ai` | boolean | `false` | Whether this runner may call the AI models the server lists, for `ai` steps (and, on a launch runner, to explain verifications). Keys come from the runner's own secret stores and never enter a step's container. See [AI models](../guide/ai.md) |
| `executor` | text | `auto` | Where steps run: `auto` (Podman or Docker if found, else the host), `container` (Podman or Docker), `podman`, `docker`, `host` (directly on the machine: only for trusted pipelines) or `kubernetes` (one pod for each step) |
| `tools` | list of names | none | Programs of Launchway's own that this Runner puts into each step container it runs. Only `launchway-db` (the database change helper) exists. Unset, the Runner changes nothing and sends nothing. See [Tools](#tools) |
| `spool.max_mib` | whole number | `256` | While the server cannot be reached (no answer, or `503`), the runner keeps executing the step and keeps its log lines and its result on its own disk, under `<data>/spool`, and delivers them in order when the server answers. This is how many MiB of log lines it keeps per step; when it is full the oldest lines are dropped and one line in the log says how many. The result is never dropped. Nothing is written to disk until the first failure |
| `spool.max_age` | duration | `15m` | How old a kept log line may be before it is dropped, with the same marker. A runner that restarts during an outage delivers what it finds. The step's log shows a line such as "The server could not be reached from 14:02:10 to 14:03:40; nothing was lost." |
| `warm.images` | `true` or `false` | `false` | Keeps the images that waiting steps need, and the ones this runner's pool uses most, on the runner's machine, so that a step does not wait for a pull. The runner asks the server for the list every `warm.interval`. Only images its `accept:` section allows are kept. See [Fast start](/guide/fast-start) |
| `warm.interval` | duration | `30s` | How often the runner asks for the list and tends what it keeps. At least `5s` |
| `warm.max_images` | whole number | `20` | The most images kept this way, up to `500`. When more are listed the least recently used of those it warmed make room |
| `warm.max_bytes` | quantity | `20Gi` | The most disk the images a Podman or Docker runner pulled for this may take. The Kubernetes executor cannot tell an image's size, so it is bounded by `warm.max_images` and by the node's own image clean-up |
| `warm.pods` | whole number | `0` | Kubernetes only: how many idle step pods to keep ready for the kinds of step used most, up to `50`. A step that matches one exactly runs in it instead of waiting for a new pod. Each holds what its steps ask for while it waits, and counts against the namespace's quota |
| `warm.pod_idle` | duration | `30m` | How long a warm pod may wait before it is replaced by a fresh one |
| `warm.pod_max_memory` | quantity | `2Gi` | A step that asks for more memory than this gets no warm pod |
| `warm.pod_max_cpu` | quantity | `2` | A step that asks for more CPU than this gets no warm pod |
| `warm.node` | text | none | Kubernetes only: the name of the node the runner runs on, so that images are warmed there and not on whichever node the scheduler picks. Leave it empty unless the runner is pinned to one node |

## Identity, labels and the network

A runner enrolled with a join token has an identity of its own and belongs to a pool; see
[runners on other machines and clusters](../guide/runner-identity.md). These settings describe it
and its connection to the server. They are in the runner's file only: the runner built into the
server has no use for them.

<!-- keys: runner -->
| Setting | Type | Default | Description |
|---|---|---|---|
| `labels` | list | none | What the runner has, such as `arm64` or `gpu`. They add to the labels of its join token. A pipeline's `runner: { labels: [...] }` runs only on runners that have all of them |
| `proxy` | URL | `HTTPS_PROXY`, `HTTP_PROXY` | The proxy for the runner's requests to the server. Wins over the environment |
| `no_proxy` | text | `NO_PROXY` | Hosts reached without the proxy. Wins over the environment |
| `ca_file` | path | the system's | PEM certificates added to the system's, for a server or a proxy whose certificate a private authority signed, such as one that inspects TLS |

A runner waits for work in requests of up to 25 seconds, so a proxy must allow idle requests of at
least 30. Runners prove who they are inside each request, not with client certificates, so they
work through proxies that inspect TLS.

## What the runner accepts {#what-the-runner-accepts}

`accept` is the runner's own limit on the work the server may send it. It is checked on the runner
before anything runs: no clone, no secret looked up, no container started. The server cannot change
it, because it lives only in this file. A job it does not allow is refused: the step fails without
retries, saying why, and the refusal is audited (`runner.refused`). Every list that is empty allows
anything; a list that is set allows only what matches one of its patterns. In patterns, `*` matches
any run of characters (slashes included) and `?` one character.

<!-- keys: runner -->
| Setting | Type | Default | Description |
|---|---|---|---|
| `accept.projects` | list of patterns | any Repository | Repositories whose work the runner takes |
| `accept.repositories` | list of patterns | any | Repositories it clones, as URLs without credentials such as `https://git.example.com/shop/*`: the Flight's own and every library's |
| `accept.images` | list of patterns | any | Images steps and their containers may use, written in full (`docker.io/library/golang:1.27`, not `golang:1.27`), such as `registry.example.com/*` or `docker.io/library/golang@sha256:*` |
| `accept.images_by_digest` | boolean | `false` | Refuse images that are not pinned by digest (`name@sha256:…`) |
| `accept.executors` | list | any | The executors it may use: its own (`podman`, `docker`, `host`, `kubernetes`) for ordinary steps, `buildkit` for image steps and `deploy` for deploy steps |
| `accept.environments` | list of patterns | any | The environments a launch runner deploys to |
| `accept.pull_requests` | boolean | allowed | `false` refuses runs of pull requests: code anyone who can open one wrote |
| `accept.drafts` | boolean | allowed | `false` refuses draft runs: pipeline text that is not in Git |
| `accept.max_timeout` | duration | none | Refuses steps that may run longer, such as `2h` |
| `accept.env_deny` | list of patterns | none | Refuses steps that set environment variables (or secrets) with these names, such as `LD_PRELOAD`, `BASH_ENV` or `GIT_*` |

Whatever its settings, a runner also refuses IDs from the server that do not look like the server's
own (they become paths), and a Flight whose source is a directory of another machine (only
`launchway run` makes those). An enrolled runner does not fall back to running steps on its host
when it finds no Podman or Docker, unless `executor: host` is chosen.

`accept` limits what work reaches the runner's network and secrets. It cannot make the work it does
accept safe: a server that has been taken over can still send any script for a Repository, repository
and image the runner accepts. Keep `accept`, the secret stores and the network as narrow as the
pool's work.

<!-- validate-config runner -->
```yaml
server: https://launchway.example.com
labels: [arm64]
accept:
  projects: [shop, "web-*"]
  repositories: ["https://git.example.com/shop/*"]
  images: ["registry.example.com/*", "docker.io/library/golang@sha256:*"]
  executors: [podman, buildkit]
  pull_requests: false
  drafts: false
  max_timeout: 2h
  env_deny: [LD_PRELOAD, BASH_ENV, ENV, "GIT_*"]
```

## Kubernetes

Settings of the `kubernetes` executor: each step attempt gets a pod of its own in `namespace`, with the step's
container, a helper container holding the workspace and the Flight's services, made when the step starts and removed
when it ends (see [One pod for each step](#one-pod-for-each-step)).

<!-- keys: runner -->
| Setting | Type | Default | Description |
|---|---|---|---|
| `kubernetes.kubeconfig` | path | the usual rules, or in-cluster | The kubeconfig file |
| `kubernetes.context` | text | the current context | The kubeconfig context |
| `kubernetes.namespace` | text | the context's namespace, else `default` | Where step pods run. It must exist; the runner checks it can list pods there when it starts |
| `kubernetes.helper_image` | image | `docker.io/library/busybox:1.37` | The helper container's image. It needs `sh` and `tar` |
| `kubernetes.service_account` | text | none | The service account step pods run as. Without it, no token is mounted |
| `kubernetes.node_selector` | mapping | none | Node labels step pods must match |
| `kubernetes.priority_class_name` | text | none | The PriorityClass copied into every step pod, so that builds give way to your services when the node runs short of memory. It must be a name Kubernetes accepts (a DNS subdomain); the class itself must exist, with a low value |
| `kubernetes.urgent_priority_class_name` | text | none | The PriorityClass of the pods of steps on the release lane: steps that Launch, roll out or follow an approval. Give it a higher value than `priority_class_name`, so that those pods are scheduled first and evicted last. Without it they use `priority_class_name`. See [Fast start](/guide/fast-start) |
| `kubernetes.cpu` | quantity | `50m` | CPU request of each container, unless the pipeline's container asks for its own |
| `kubernetes.memory` | quantity | `64Mi` | Memory request of each container, unless the pipeline asks |
| `kubernetes.memory_limit` | quantity | none | Memory limit of each container that does not ask for memory |
| `kubernetes.max_cpu` | quantity | none (no cap) | The most CPU one container may ask for, as a request or a limit. A default the server chose (the installation's step resource defaults) is lowered to this, and the log says so; a step or container that explicitly asks for more fails before the pod is made, naming this setting |
| `kubernetes.max_memory` | quantity | none (no cap) | The most memory one container may ask for, as a request or a limit. Server defaults are lowered to it; an explicit ask above it fails the step, naming this setting |
| `kubernetes.image_pull_secrets` | list | none | Secrets in the namespace for pulling step images |
| `kubernetes.pod` | text | `per-step` | How much of a Flight one pod holds: `per-step` makes a pod for each step attempt; `per-run` is the earlier behavior, one pod for the whole Flight. `per-run` exists for one release so that an installation can go back without a downgrade, and will be removed (see [One pod for each step](#one-pod-for-each-step)) |
| `kubernetes.work_dir` | path | `kubernetes` in the runner's data directory | With `per-step`: where the runner keeps its copy of each running Flight's workspace, which the steps' pods are filled from and hand their files back to. It needs room for the workspaces of the Flights running on this runner (the chart's `runner.dataVolume.sizeLimit`) |
| `kubernetes.max_workspace` | quantity | `4Gi` | With `per-step`: the most one Flight's workspace may hold on the runner's disk. A step that grows it past this fails with a message that names the setting, and so does a checkout larger than it. Caches and paths left out with [`workspace.exclude`](pipeline.md#workspace) do not count, because they do not travel with the workspace |
| `kubernetes.max_workspaces` | quantity | `12Gi` | With `per-step`: the most all the workspace copies and the caches in transit on this runner may hold together; a step that would go past it fails with a message that says so. Each step's log says what the runner holds and the limits. Raise it together with the runner's data volume (`runner.dataVolume.sizeLimit` in the chart), which is where the copies live |
| `kubernetes.keep_failed` | duration | `0` | With `per-run`: a grace period before a failed or cancelled run's pod is removed. The default removes it as soon as the Flight ends: a running pod holds namespace quota, and a resume does not need it (see [What happens to a Flight's pod](#what-happens-to-a-runs-pod)). With `per-step` a step's pod goes when its step ends and nothing is kept |
| `kubernetes.max_pod_age` | duration | `24h` | The longest a step pod lives, whatever the server says about its Flight, unless a step of it is executing on this runner. Bounds what a crashed runner or a forgotten run can leave behind. `0` turns the bound off |
| `kubernetes.start_timeout` | duration | `10m` | How long to wait for a pod's images to be pulled and its containers to start |
| `kubernetes.restricted` | boolean | `true` | Every container, services included, runs as `run_as_user` with no privilege escalation, no capabilities and the `RuntimeDefault` seccomp profile, so step pods meet Pod Security `restricted`. `HOME` is `/home/launchway/user`, a directory only the step's user can read or write (mode 0700). `false` runs images as their own users, often root, and needs a namespace that allows it. Pipelines cannot change this |
| `kubernetes.run_as_user` | whole number | `1000` | With `restricted`: the user containers run as. Not 0 |
| `kubernetes.run_as_group` | whole number | `1000` | With `restricted`: the group (no volume gets a set-group-id bit, so a directory a step makes has the mode the step asked for) |
| `kubernetes.user_entry` | boolean | `true` | With `restricted`: give the step's user an account. A numeric user the image does not know makes `ssh`, `git` over ssh and some other tools fail with `No user exists for uid 1000`. With this on, an init container in each step image copies the image's `/etc/passwd` and `/etc/group` to a small in-memory volume, adds `launchway` (uid and gid as above, home `/home/launchway/user`, shell `/sbin/nologin`) in place of any entry for that uid or gid, and the step container mounts the two files read-only over the originals. `USER` and `LOGNAME` are `launchway`, `HOME` is `/home/launchway/user`, and each step's log starts with `Running as launchway (uid 1000, gid 1000)`. Set `false` for images that already handle a numeric user |

### The step's user

The Kubernetes executor runs steps as a numeric user (`run_as_user`) that most images' `/etc/passwd` does not list, so
`kubernetes.user_entry` (on by default) makes the user resolvable without relaxing anything: the user is still not root,
privilege escalation and all capabilities stay off, and the image is not changed (the two account files are read-only
mounts, so it also works with a read-only root filesystem). The init container needs only `/bin/sh` in the step's image,
which every step image needs anyway because steps run with `sh`; an image with no `/etc/passwd` or `/etc/group` is fine
(the files are made with `root` and `launchway`). An image that has no shell cannot be a step image at all, so there is no
shell-less case to support; services are untouched and keep their own account files. If the init container cannot run,
the step fails with a message that names the image and the setting. The container executor (`podman` or `docker`) runs
the image's own user, which the image's account files already describe, so it needs nothing.

### One pod for each step {#one-pod-for-each-step}

With `kubernetes.pod: per-step` (the default) a step attempt has a pod of its own. The pod holds the
step's own container (its image, with the requests and limits the server worked out for that step alone),
the helper container that holds the workspace, and the Flight's service containers, and nothing else. It
is made when the step starts and removed when the step ends, however it ends: succeeded, failed, canceled,
timed out, or its lease lost. The step namespace's quota is therefore held only while a step runs, and two steps that use one
image, even at the same time, have a pod and a memory limit each: one cannot take the other's memory or get it killed.
The pod's name is `launchway-<step>-a<attempt>-<hash>`, a valid DNS label, different for every attempt.

What it costs, and what it changes:

- **A pod start for each step.** Seconds on a node that already has the image (the rehearsal on a small
  cluster measured about 3 seconds for a step that does nothing, most of it Kubernetes starting the pod), plus
  the image pull on a node that does not. A Flight of many tiny steps is slower than before; a Flight of
  steps that take a minute or more is not noticeably so. Slower builds are chosen over an unstable platform.
- **The workspace goes through the runner.** A pod's workspace goes with the pod, so the runner keeps the
  Flight's workspace in a copy on its own disk (`kubernetes.work_dir`; the checkout itself is never written
  to). A step's pod is filled from the copy when it starts: a pod starts empty, so what it lacks is the
  workspace. When the step ends, before its pod is removed, what the step **changed** comes back: the runner
  remembers what it sent (from the archive's headers, so no file is read twice or hashed), the pod lists its files
  with the time each last changed (a time that tools restoring file times from an archive cannot set back), and
  only the files changed since the pod was filled, the new directories and the names of what was removed are
  taken. Files another step of the Flight wrote meanwhile are not touched. A step therefore sees what the
  steps before it left, as before. Reports, artifacts and image build contexts are read from the copy after the step, so a
  failed step's reports are still there. Steps of one stage that run at the same time each start from the
  workspace as it was and each hand back what they changed: they no longer share one filesystem live, so a step
  cannot read a file a parallel step is still writing. A step that needs another's files must `needs:` it, as it always had to.
- **Caches do not travel with the workspace.** The paths of a step's declared [caches](../guide/build-caches.md)
  are left out of the copy and of what is sent into the pod and read back. A cache is restored from the cache
  store into the step's own pod and, when it is saved after the step, what the step changed there is read back into a
  directory of that step (not the Flight's copy) that the cache feature saves from; the directory is removed
  afterwards. A cache of gigabytes therefore moves as it always did, store to pod and pod to store, and not also
  through the workspace in both directions for every step. For other large trees that later steps do not need,
  [`workspace.exclude`](pipeline.md#workspace) in the pipeline leaves them out too. Nothing is left out by
  name: only caches and `workspace.exclude` change what travels.
- **The runner's disk is bounded.** `kubernetes.max_workspace` limits one Flight's copy and
  `kubernetes.max_workspaces` everything the runner holds (copies and caches in transit). A step that goes past one
  fails with a plain message that names the setting; each step's log says what the runner holds. The copy is
  removed when the Flight ends (or after `max_pod_age`), and a cache directory when the step's caches are saved (or an hour
  after the step). The copy is on the runner's data volume (the chart's `runner.dataVolume`), which must be large
  enough.
- **Tool caches under `HOME` do not carry on.** A step's `HOME` (the Go build cache, the package managers' caches) is
  in its own pod and goes with it, so a later step starts with them cold. Declare what should carry on as a
  [`cache:`](../guide/build-caches.md), which is restored into the workspace.
- **Services start with each step's pod.** The Flight's service containers (`service: true`, a database for
  tests) are part of every step's pod and start with it, so each step gets its own fresh service; a
  service's state does not carry from one step to the next. Services count against the quota of every step pod
  that holds them.
- **A restart of a runner does not adopt a running step.** The step's lease is lost, the pod it made is
  removed by the restarted runner (see below), and the step runs again once on a lease of its own. Steps
  that already finished are kept.
- **Quota.** The check is made for the step's pod: its own container, the helper and any services. A step
  whose pod can never fit the namespace's quota fails at once, with both numbers. A step that does not fit
  now waits (see [queues](../guide/queues.md)), and the message names the steps of the same Flight
  that hold room, so you can tell a wait for room from a step that ran out of memory. Before it makes a pod, a
  Runner removes the pods of its own for the Flight that no step of its process runs in (an attempt whose lease was lost, a
  process that stopped), so a Flight never waits for room that its own abandoned pod holds. It says so in the step's log.

**When to use `pod: per-run`.** Only to go back to the earlier behavior, for one release, for example if a
Flight depends on a service keeping its state between steps, or on one step reading what a parallel step is still writing, and you cannot change
that yet. It keeps one pod for the whole Flight, with a container per image sized for the largest step that uses it, so same-image steps
share one memory limit and a Flight holds quota for as long as it runs. `per-run` will be removed. Switch by changing the setting (the chart's
`runner.kubernetes.pod`) and restarting the runners; no upgrade or downgrade is needed, and pods of the other kind
that a runner finds are removed as described next.

### What happens to a Flight's pod {#what-happens-to-a-runs-pod}

With `per-step` a pod holds one step and goes with it. This section is about the pods the reaper
removes: with `per-step` the pod of a step that ended without removing it (the runner was stopped
or could not reach the API), and with `per-run` the Flight's pod. A
running pod holds CPU and memory in the step namespace's quota for as long as it exists, so the
Runner does not keep one for a Flight that has ended.

With `per-step`, the reaper removes a step's pod when this runner made it and no step of this process runs
in it (the attempt no longer holds a lease: the process that made it stopped, or the step was taken
away), when it is another runner's and its Flight ended, or when it is older than `kubernetes.max_pod_age`.
A pod with a step executing on this runner is never removed. It also removes the copies of the workspaces of
Flights that ended. What follows describes `per-run`.

The runner's reaper removes a pod when any of these holds:

- the server says the Flight ended: succeeded, failed (at any step, including an image step, whether
  the later steps were skipped or not, and including a Flight that timed out) or canceled. A failed or
  canceled run's pod can be kept for a grace period with `kubernetes.keep_failed` (default 0, so no
  grace);
- the server does not know the Flight and this runner made the pod (pods of unknown runs that other
  Runners made are left to their runner, or to the age bound);
- the pod is older than `kubernetes.max_pod_age` (24h) and no step of its run is executing on this
  Runner, whatever the server says. This is what stops a crashed runner, or a Flight nobody holds a
  lease on, from leaking a pod;
- the server took a step away from this runner (its lease was lost, for example because the server
  could not be reached for longer than the lease lasts) and no other step of the Flight is executing
  here: the runner removes its pod of the Flight at once, so that the retry, wherever it runs, never
  waits for room that the abandoned attempt holds;
- this runner made it in an earlier process and the new process has not used it. A runner that
  restarts clears the pods its previous process left, even for Flights that are still going: the
  steps that used them have lost their leases.

A pod with a step executing on this runner is never removed. The reaper looks when the runner
starts (so a restarted runner clears what the crashed one left), soon after any step reports its
result, and every 30 seconds. A step that cannot start because the namespace's quota is used up
waits for room (see [queues](../guide/queues.md)). Its message says what the Flight has reserved
across how many pods, what the namespace allows and how much must be released first; it is a
reservation limit, not a step that ran out of memory.

**What a resume keeps (`per-run`).** The Flight's workspace is the runner's checkout of the commit, on the
Runner's disk under its data directory (kept 24 hours after it was last used), not the pod. A
resume, or a re-run from a step, makes a new pod and fills it from that checkout, so it still
starts from the same commit and the same libraries. The trade-off: files that earlier steps wrote
inside the pod (build output, downloaded dependencies) are not in the new pod, so a step that
depends on them must be run again, or hand them on as [artifacts](../guide/artifacts.md). This
costs a few seconds to start a pod and some re-work, and in return a failed Flight never holds quota.
An operator who prefers a resume to find the old pod may set `keep_failed` to a short period such
as `10m`; the pod then holds quota for that long, and `max_pod_age` is still the upper bound.

## Tools {#tools}

`tools: [launchway-db]` makes the Runner place the helper in the container of every step it runs, at
`/launchway/bin/launchway-db`, mode `0555` (and read-only: see the table), and set `LAUNCHWAY_TOOLS=/launchway/bin` for the step. A
step cannot set `LAUNCHWAY_TOOLS` itself; the Runner's value is applied after the step's. The files come
from `/usr/libexec/launchway` in the Launchway image, so the Runner must run from it. The program's contract is
[Database engines](database-engines.md), and a walk-through is [Change a database from a step](../howto/database-changes-from-a-step.md).

| Executor | How the tool gets there |
|---|---|
| `kubernetes` | One upload for each step pod, through the same path as the step's script, onto a volume of its own (in memory), mounted at `/launchway/bin` read-write in the Runner's workspace helper container, **read-only** in the step's container, and not at all in service containers. Needs `kubernetes.pod: per-step`, the default; `per-run` is refused. The file belongs to the pod's step user, so the mount, not the file mode, keeps the step from replacing it |
| `podman`, `docker` | Written to the step's own directory on the Runner's machine and mounted read-only at `/launchway/bin`, so the step cannot change it, whatever user it runs as |
| `host` | Refused when the Runner starts: there is no container to put it in |

When the Runner starts it checks that every tool is there and runs the tool's own `self-check`; a
Runner that cannot place its tools does not start. A Runner with no `tools` does none of this.

On Kubernetes the step's own files (its script, its environment, which holds its secrets, and its outputs) are on
a volume that only the step's container and the Runner's workspace helper mount. A service container, which
runs a third party's image and command, does not mount it, so it can neither read the step's secrets nor
change what the step runs or the helper it runs. A service still has the workspace and its own home and
temporary directories. It also shares the workspace, **read-write**, and the pod's network namespace. So a
service can change files in the workspace, migration files and `alembic.ini` included, before the step reads
them: when the migration files live in the workspace, a service image you do not trust can change what the
migration runs. And when the database address is `localhost`, a service can listen on that address in the
step's own network; use the database's real host name.

Use a Runner of its own for steps that need the helper (a pool that serves one database), not a general
one.

### What a step's process tree does when the step ends

A tool may start a program of its own (the helper starts the migration engine). What happens to it
when the step ends, is cancelled or times out depends on the executor:

- **Kubernetes** with `pod: per-step`: the step has a pod of its own, and the Runner deletes the pod
  when the step ends, which ends every process in it. This is why `tools` refuses `pod: per-run`:
  there the Flight's pod outlives the step, and only the step's own shell is signalled.
- **Podman and Docker**: the step is a container of its own with its own process namespace and an init
  process. When the step ends or is cancelled the Runner stops the container (`stop`, then `rm -f`
  after a grace period), which ends every process in it. A step container that joins a service pod
  does not share the pod's process namespace unless the engine is set up to.
- **Host**: not available with tools.

### Keep the secret out of the other commands of the step

A secret store's value reaches the step as an environment variable of the whole step. Every command in
the step's `run` can read it, not only the helper. So a step that migrates a database should have the
helper as its whole `run`: one command, no other program before or after it.

A Runner with `tools` enforces this for the stores that are [limited by branch and
event](#limit-a-store-by-branch-and-event). It refuses a step that reads one unless:

- the step's `run` is exactly one call of `$LAUNCHWAY_TOOLS/launchway-db` or `/launchway/bin/launchway-db`,
  whose arguments are plain words (letters, digits and `_ . / : = , @ % + -`, separated by single spaces): no
  second command, pipe, redirect, quote, variable, substitution, glob or comment;
- the step's `env` and its container's `env` do not set `PATH`, `PYTHONPATH` or `VIRTUAL_ENV`, which choose the
  program and the modules the engine runs (a `bin/alembic` in the workspace would run with the address);
- the arguments do not include `--command` (which names the program the helper starts), and `--dir` and
  `--config` have no `..` part. Both may be absolute or relative: the migration files are code that the engine
  runs wherever they are, in the workspace (a checkout of the pushed commit) or in the step image's own
  directory (`--dir /app`), and the step's image and the commit are what you trust, so confining the paths to the
  workspace would add no safety. The helper itself keeps the revision files it reads inside the project directory;
- the step has no `cache` with `key.versions`, because those commands run in the step's image with the
  step's whole environment, secrets included; and
- the step is not an image, `ai` or custom step.

The step fails with a message that says which. For such a step the Runner also sets `LAUNCHWAY_STORE_LIMITED=1`
(a name only the Runner can set: a pipeline cannot name `LAUNCHWAY_` variables), and the helper then refuses the
same `--command`, and `..` in `--dir` and `--config`, itself.

A service with a command of its own is not refused. On Kubernetes it does not mount the volume that holds the
step's environment and script, and it has its own process namespace, so it cannot read the secret.

What this is: a boundary for what the step's text may ask the helper to do. The `--command`, `PATH` and similar refusals stop the pipeline's text from asking the helper for something else; they do not constrain the reviewed commit or the step image, whose `env.py`, programs and modules run as the migration, with the address. It is **not a sandbox against a hostile step image**:
the step's own image provides the shell that runs the script and the program the helper starts (Alembic, and
whatever its configuration imports), so an image that is not trusted can do anything with the credential. Use an
image you built, and keep the Runner for those steps alone. A step that reads a store with no limits is not held to any of this, and neither is a step on a Runner without `tools`, even when it reads a limited store: that Runner applies none of these checks, and then anything else in the `run` sees the value.

## Secrets

`secrets` maps store names (`^[a-z][a-z0-9_-]{0,62}$`) to secret stores. A pipeline's
[secret references](pipeline.md#secret-references) name a store and a key; the runner looks values
up just before the step runs. A runner has only the stores you configure. See
[Manage secrets](../howto/secrets.md).

<!-- keys: runner -->
| Setting | Type | Default | Description |
|---|---|---|---|
| `secrets.<name>.type` | text | required | `env` (a variable of the runner process, not `LAUNCHWAY_*`), `file` (a file in a directory, such as a mounted Kubernetes Secret) or `vault` (a KV version 2 engine of HashiCorp Vault or OpenBao; references need `field`) |
| `secrets.<name>.projects` | list of patterns | every Repository | The Repositories whose steps may read the store. `*` does not cross `/` |
| `secrets.<name>.keys` | list of patterns | every key | The keys that may be read |
| `secrets.<name>.branches` | list of patterns | no limit | The branches whose runs may read the store: a lookup is allowed only when the lease's `LAUNCHWAY_BRANCH` matches one. `*` does not cross `/`, so `release/*` matches `release/1.2` and not `release/1.2/x`. See [Limit a store by branch and event](#limit-a-store-by-branch-and-event) |
| `secrets.<name>.events` | list of names | no limit | The events whose runs may read the store. The only value allowed is `push`, and a store with `branches` or `events` must set `events`, `branches` and `projects`: the Runner refuses to start otherwise. A lookup is allowed only when the lease's `LAUNCHWAY_EVENT` is `push` |
| `secrets.<name>.dir` | directory | required for `file` | The directory; nothing outside it can be read |
| `secrets.<name>.address` | URL | required for `vault` | Such as `https://vault.example.com:8200` |
| `secrets.<name>.mount` | text | `secret` | `vault`: the KV version 2 mount |
| `secrets.<name>.namespace` | text | none | `vault`: sent as `X-Vault-Namespace` |
| `secrets.<name>.ca_file` | path | the system's | `vault`: PEM certificates to trust |
| `secrets.<name>.token_env` | variable name | | `vault`: log in with the token in this variable. Exactly one of `token_env`, `token_file` or `role` |
| `secrets.<name>.token_file` | path | | `vault`: or with the token in this file |
| `secrets.<name>.role` | text | | `vault`: or with Kubernetes auth, as this role |
| `secrets.<name>.auth_path` | text | `kubernetes` | `vault` with `role`: where Kubernetes auth is mounted |
| `secrets.<name>.jwt_file` | path | `/var/run/secrets/kubernetes.io/serviceaccount/token` | `vault` with `role`: the service account token |

Settings that belong to another type are refused. Stores are checked when the runner starts, without
contacting them: a `file` store's directory must exist, and a `token_env` variable must be set. A store
that cannot be reached when a step needs it is asked again for 30 seconds, then the step is handed
back to run later.

### Limit a store by branch and event {#limit-a-store-by-branch-and-event}

`projects` and `keys` say which Repository and which key may read a store. They do not say which
branch. Without more, a push to any branch of an allowed Repository may read a production credential.
`branches` and `events` close that:

```yaml
secrets:
  shop-db:
    type: vault
    address: https://vault.example.com:8200
    token_env: VAULT_TOKEN
    projects: [shop]
    keys: [migrate-url]
    branches: [main]
    events: [push]
```

The Runner decides from two values that the **server** wrote into the lease: `LAUNCHWAY_BRANCH` and
`LAUNCHWAY_EVENT`. A limited store must list `projects`, `branches` and `events: [push]` (see below). They are written after the pipeline's own and the container's environment, and a
pipeline cannot name a variable that starts with `LAUNCHWAY_` (in `env`, in a container's `env` or as the
variable of a secret): the pipeline is refused. A step cannot choose where it appears to come from.

- It fails closed. When `branches` or `events` is set, a lookup needs both values to be present and not
  empty, and each list that is set must match. A run with no branch (a pull request or a tag) is refused by a limited store.
- A `pull_request` run is always refused, including one from a fork whose branch is called `main`: the
  event is checked, not only the branch.
- Callers that have no Flight behind them (a notification channel, a model key read by the server, a mail
  account) have no branch and no event, so a limited store refuses them. Give those their own store.
- Nothing is remembered between leases. A refusal and an answer are decided again for each lookup, and
  the Runner keeps no value.
- The refusal names the store and what did not match, never a value. The step fails, and is not tried
  again.

### Why only `push`, and what limits cannot do

`events` accepts `push` and nothing else. Every other event can run code, or take values, that were never
on the branch while `LAUNCHWAY_BRANCH` still names it:

- A `manual` run (started by an operator, a token, an agent, a [result trigger](../guide/result-triggers.md) or
  a replay) can override the version of a library at the start, which runs template steps that nobody
  reviewed, and takes inputs. A result trigger turns the outputs of another Repository's run, a pull
  request too, into the inputs of a manual Flight.
- A `webhook` and a `schedule` run choose their own ref and inputs in the same way.
- A `pull_request` run is the head commit of a change from someone who may not be able to push, and a `draft`
  run is text nobody committed.

So a Runner refuses to start when a limited store lists any of them, or leaves `events` out. Allowing
`manual` safely needs the server to mark runs with overrides, replays and result triggers, which it does
not yet do. Until then, a credential for a branch is read only by the run a push to that branch started.

The limits also mean nothing where a step can reach what backs the store another way. They do not hold on a
Runner with the host executor, where a step is a process of the Runner; when a step can read the token
the Runner uses for the store (a shared Vault token in the environment or a file the step can read); or
when the same value is also in a store that has no limit. Keep the value in one limited store, give the
Runner its own token for it, and use Podman, Docker or Kubernetes.

A limited store must list `branches`: with only `events: [push]` and `projects`, a push to any branch of those Repositories, an unreviewed feature branch included, would read it. And it must list `projects`: without it, a push to `main` of any Repository on the server, a
new one or a fork included, would read the store.

## Reports

Limits on the report files collected after each step. `0` means the default.

<!-- keys: runner -->
| Setting | Type | Default | Description |
|---|---|---|---|
| `reports.max_files` | whole number | `100` | Files collected per step attempt, the first in name order |
| `reports.max_file_mib` | whole number | `64` | MiB read of one file; a larger one is cut to this, or to what is left of `max_total_mib` if that is less. A cut report is shown with the words "the report was larger than the limit; N tests in the part that was kept", and a test that began in the cut-off part is missing, not errored. At most 1024 |
| `reports.max_total_mib` | whole number | `20` | MiB read of all of an attempt's files. At most 1024, and no more than the server accepts ([`tests.max_upload_mib`](server-config.md#tests)) |

## Images

`images` lets the runner take [image steps](pipeline.md#kind-image): the BuildKit daemons it sends
builds to and the artifacts (registries) it pushes to. Unset, the runner takes no image steps. See
[Build and sign an image](../tutorials/build-and-sign-image.md).

<!-- keys: runner -->
| Setting | Type | Default | Description |
|---|---|---|---|
| `images.builders[].name` | name | required | `^[a-z0-9][a-z0-9_-]{0,62}$`, unique |
| `images.builders[].address` | text | required | `tcp://host:port` (with mutual TLS) or `unix:///path` for a daemon on the runner's machine |
| `images.builders[].ca_file` | path | required for `tcp://` | The CA that signed the daemon's certificate |
| `images.builders[].cert_file` | path | required for `tcp://` | The runner's client certificate. Goes with `key_file` |
| `images.builders[].key_file` | path | required for `tcp://` | Its key |
| `images.builders[].server_name` | text | the address's host | The name in the daemon's certificate |
| `images.builders[].insecure` | boolean | `false` | A `tcp://` daemon without TLS. For tests on one machine only |
| `images.builders[].platforms` | list | every platform the daemon builds | The only platforms built here, such as `[linux/arm64]` |
| `images.builders[].projects` | list of patterns | every Repository | The Repositories that may build here |
| `images.max_context_mib` | whole number | `2048` | The largest build context a step may send. It is measured on what the ignore file keeps, not on the directory: see [What is sent as the build context](#image-build-context) |
| `images.max_image_mib` | whole number | `20480` | The largest image (all platforms, compressed) accepted back from a builder |

An image step uses the first builder that serves its Repository and every platform it asks for, or
one builder per platform when no single one does.

### What is sent as the build context {#image-build-context}

The ignore file is read first, the way the builder reads it: `<Dockerfile>.dockerignore` (for
`Dockerfile`, `Dockerfile.dockerignore`) beside the Dockerfile if there is one, else `.dockerignore`
in the root of the context. Its patterns work as the builder's do, so an allow-list that starts with
`*` and brings files back with `!` works. The Dockerfile and the ignore files themselves are always
kept, because the builder reads them from the context and applies the same rules again.

`images.max_context_mib` and the limit of 1,000,000 files apply to **what the ignore file keeps**, never to what it
leaves out. On Kubernetes with `pod: per-step` the workspace is the runner's copy of it, a directory on its
disk, so the runner checks the limits on the files the rules keep and sends the builder what they keep, copying nothing.
With `pod: per-run` the workspace is in the Flight's pod, so the runner lists the context's
files there with their sizes, applies the rules itself, and reads out of the pod only the files that are
kept (a directory the rules leave out, such as `node_modules` or a build cache, is not even walked, unless a `!`
rule could bring something in it back). The context is copied out of the pod as files, directories
and symbolic links; a link is copied as a link and never followed, a context that is itself a link
leading outside the workspace is refused, and nothing outside the context is read. Empty directories are not copied from a pod. The
helper image needs `find`, `stat` and `tar` (the default does).

When a context is over a limit, the step fails with a message that says how much was kept and in how
many files, which ignore file was used (or that there is none), how much the ignore file left out, and
the three largest directories kept, so that you can see what to ignore:

> the build context . keeps 3.1 GiB in 120431 files after .dockerignore, more than the 2 GiB that
> images.max_context_mib allows; the ignore file left out at least 4.2 GiB; the largest directories kept
> are cache/go-build (2.8 GiB), docs (300 MiB), assets (20 MiB). Add what the build does not read to
> .dockerignore, or raise images.max_context_mib

### Artifacts {#registries}

`images.registries` maps the names pipelines use (`tags: [{ registry: harbor, ... }]`) to
Artifacts. Names match `^[a-z0-9][a-z0-9_-]{0,62}$`. The name `launchway` is the [built-in artifacts](../guide/registry.md): a step that names it (or names no artifacts) is handed its address and a credential made for the run by the server, and nothing needs configuring here; an artifacts you configure under that name is used instead.

<!-- keys: runner -->
| Setting | Type | Default | Description |
|---|---|---|---|
| `images.registries.<name>.host` | text | required | The artifacts as written in image references: `harbor.example.com` or `localhost:5000` |
| `images.registries.<name>.credentials.username` | text | | The push (and pull) account. Written in place, or as `username_from` |
| `images.registries.<name>.credentials.username_from.store` | name | | Or the user name from a secret store |
| `images.registries.<name>.credentials.username_from.key` | text | | |
| `images.registries.<name>.credentials.username_from.field` | text | | |
| `images.registries.<name>.credentials.password.store` | name | required with `credentials` | The password or token, always from a secret store |
| `images.registries.<name>.credentials.password.key` | text | required with `credentials` | |
| `images.registries.<name>.credentials.password.field` | text | | |
| `images.registries.<name>.pull_credentials.username` | text | | A read-only account for pulling base images and reading the cache. As `credentials` |
| `images.registries.<name>.pull_credentials.username_from.store` | name | | |
| `images.registries.<name>.pull_credentials.username_from.key` | text | | |
| `images.registries.<name>.pull_credentials.username_from.field` | text | | |
| `images.registries.<name>.pull_credentials.password.store` | name | | |
| `images.registries.<name>.pull_credentials.password.key` | text | | |
| `images.registries.<name>.pull_credentials.password.field` | text | | |
| `images.registries.<name>.pull_projects` | list of patterns | every Repository | The Repositories whose builds get `pull_credentials`. Needs `pull_credentials` |
| `images.registries.<name>.ca_file` | path | the system's | A CA the runner trusts for this artifacts |
| `images.registries.<name>.insecure` | boolean | `false` | Plain HTTP. Only for an artifacts on the runner's machine or in tests |
| `images.registries.<name>.push[].projects` | list of patterns | required | Repositories a push rule allows |
| `images.registries.<name>.push[].repositories` | list of patterns | required | Repositories they may push to, without the host: `team/shop`, `team/*` (one level) or `team/**` (any depth). Nothing is pushed without a rule |

Pull-request and draft runs never push, never write the cache and never read `credentials`; they
get `pull_credentials` only when they may read secrets.

### Scanner and signing

<!-- keys: runner -->
| Setting | Type | Default | Description |
|---|---|---|---|
| `images.scanner.image` | image pinned by digest | a pinned Trivy | The image that makes SBOMs and finds vulnerabilities, run inside the builder. Must end in `@sha256:...` |
| `images.scanner.db_repository` | text | the scanner's own | Where it downloads its vulnerability database, for installations that mirror it |
| `images.scanner.java_db_repository` | text | the scanner's own | The same for its Java database |
| `images.signing.key_file` | path | required with `signing` | The runner's own cosign key, for steps that say `sign: true`. Steps never see it |
| `images.signing.password_file` | path | none | The key's password, if it is encrypted |

## Launch {#deploy}

A `deploy` section makes the runner a launch runner: it does the work of
[launch, roll back (rollback) and rollout steps](pipeline.md#kind-deploy) for the targets listed, through the
Kubernetes API with its own identity, and runs no other steps. Its token must be a
[runner pool's](server-config.md#runner-pools). `executor` and `kubernetes` do not apply.

<!-- keys: runner -->
| Setting | Type | Default | Description |
|---|---|---|---|
| `deploy.targets.<name>.kubernetes.in_cluster` | boolean | `false` | Use the pod's own service account. Either this, or `context` |
| `deploy.targets.<name>.kubernetes.kubeconfig` | path | the usual kubeconfig files | With `context` |
| `deploy.targets.<name>.kubernetes.context` | text | | The kubeconfig context. The current context is never used |
| `deploy.targets.<name>.argocd_namespace` | text | `argocd` | Where the Argo CD Applications are |
| `deploy.targets.<name>.applications[].projects` | list of patterns | required | Repositories a rule allows |
| `deploy.targets.<name>.applications[].names` | list of patterns | required | Applications they may launch. At least one rule is required |
| `deploy.targets.<name>.applications[].environments` | list of patterns | none | Limit the rule to Launch and revert steps for these environments. A step for another environment, or one that names none, is refused by this rule; a rule without the key holds for every environment. It binds the actions that write; watching a deployment, rollout commands and looking into a delivery carry no environment and match the rule by project and name |
| `deploy.targets.<name>.rollout_namespaces` | list | none | Namespaces whose Argo Rollouts rollouts deploy steps may watch |
| `deploy.targets.<name>.config_namespaces` | list | none | Namespaces where the runner may write the ConfigMaps Launchway owns (application configuration) and roll the workloads that read them; none: it delivers no configuration. See [Configuration and feature toggles](../guide/configuration-and-toggles.md) |
| `deploy.targets.<name>.refresh` | boolean | `true` | Ask Argo CD to look at the repository at once after a commit (the refresh annotation). Needs patch on the Application; without it, skipped with a note in the log |
| `deploy.targets.<name>.inspect.read` | boolean | `false` | Let the runner show the live tree of a delivery's objects and their manifests (names and keys of Secrets only), in `rollout_namespaces`. The cluster rights come from the chart value `delivery.deployRunner.rbac.inspect.read` |
| `deploy.targets.<name>.inspect.logs` | boolean | `false` | Let it read the logs of those pods, with secrets masked. Needs `inspect.read` |
| `deploy.targets.<name>.inspect.control` | boolean | `false` | Let it pause, resume, restart and scale the delivery's workload when the server asks (the server checks the person's role first). Needs `inspect.read` |
| `deploy.targets.<name>.inspect.exec` | boolean | `false` | Let it open an interactive shell in a pod of the delivery when the server asks (the server checks the person's grant first). Needs `inspect.read`. See [Access to running workloads](../guide/access-to-workloads.md) |
| `deploy.targets.<name>.inspect.forward` | boolean | `false` | Let it open a port of a pod, for the browser or a laptop. Needs `inspect.read` |
| `deploy.targets.<name>.inspect.debug` | boolean | `false` | Let it add a debug container to a pod. Needs `inspect.read` and `inspect.debug_images` |
| `deploy.targets.<name>.inspect.debug_images` | list | none | The images a debug container may use, exactly as written and pinned by digest (`name@sha256:...`); with none, debug containers are refused |
| `deploy.targets.<name>.inspect.debug_as_root` | boolean | `false` | Let a debug container run as root. By default it must not run as root, and the pod refuses an image that would |
| `deploy.targets.<name>.inspect.scale_max` | number | `0` | The most replicas a person may scale a workload to; `0` turns scaling off |
| `deploy.repos.<name>.url` | URL or path | required | The GitOps repository the runner clones and pushes to, by the name pipelines use (`write_back.repo`). No credentials in the URL |
| `deploy.repos.<name>.argocd_url` | URL | `url` | The repository's address as Argo CD's Applications write it, when it differs |
| `deploy.repos.<name>.credentials.store` | name | none | The token or password for HTTP basic authentication, from a secret store |
| `deploy.repos.<name>.credentials.key` | text | | |
| `deploy.repos.<name>.credentials.field` | text | | |
| `deploy.repos.<name>.username` | text | `launchway` | The user name sent with the credentials |
| `deploy.repos.<name>.hosted` | boolean | `false` | The repository is hosted by Launchway and `url` is its address. Deploy steps then write with their own credential, which the server gives each deployment (the environment's `write_back`), and never with a stored one; `credentials`, if any, only read. A hosted repository needs the environment's `write_back`, and `write_back` needs `hosted: true` |
| `deploy.repos.<name>.paths[].projects` | list of patterns | required | Repositories a rule allows |
| `deploy.repos.<name>.paths[].files` | list of patterns | required | Files they may change; `**` matches any number of directories. At least one rule is required |
| `deploy.repos.<name>.paths[].environments` | list of patterns | none | Limit the rule to Launch and revert steps for these environments, so that a step for a lower environment cannot name a production file. A step for another environment, or one that names none, may not change the files by this rule; a rule without the key holds for every environment |
| `deploy.repos.<name>.author.name` | text | `Launchway` | The commits' author |
| `deploy.repos.<name>.author.email` | text | `launchway@localhost` | |

Target and repository names match `^[a-z0-9][a-z0-9_-]{0,62}$`. At least one target is required.

<!-- validate-config runner -->
```yaml
server: https://launchway.example.com
deploy:
  targets:
    main-cluster:
      kubernetes: { in_cluster: true }
      argocd_namespace: argocd
      applications: [ { projects: [shop], names: [shop] } ]
      rollout_namespaces: [shop]
  repos:
    gitops:
      url: https://git.example.com/team/gitops.git
      argocd_url: http://git-http.git.svc:3000/team/gitops.git
      credentials: { store: vault, key: ci/gitops, field: token }
      paths: [ { projects: [shop], files: ["apps/shop/**", "helm-values/shop.yaml"] } ]
secrets:
  vault: { type: vault, address: https://vault.example.com:8200, role: launchway-deploy }
```

### Tying a rule to an environment

A rule names projects, not environments, so by default a step of a project for a lower
environment may name a production file or application. Add `environments` to a rule to hold it
to those environments. The environment is the one the step's Launch goes to; a rule that lists
environments refuses a step for any other, and also a step that names none.

<!-- validate-config runner -->
```yaml
server: https://launchway.example.com
deploy:
  targets:
    main-cluster:
      kubernetes: { in_cluster: true }
      applications:
        - { projects: [shop], names: [shop-sandbox], environments: [shop-sandbox] }
        - { projects: [shop], names: [shop-prod], environments: [shop-prod] }
  repos:
    gitops:
      url: https://git.example.com/team/gitops.git
      paths:
        - { projects: [shop], files: ["shop-sandbox/**"], environments: [shop-sandbox] }
        - { projects: [shop], files: ["shop-prod/**"], environments: [shop-prod] }
```

Things to know before relying on this:

- Rules are alternatives. A step is allowed when any one rule allows it. A single rule without
  `environments` that matches the same files or application (for example `files: ["**"]`)
  opens them to every environment again. Give every rule that can match a production file or
  application an `environments` list.
- Patterns are broad. `*` matches every environment, and `*-prod` matches every environment
  whose name ends so. Write the names out where you can. A step that names no environment never
  matches a rule that lists some, whatever the pattern.
- Reverting is held to the same rule. Before a revert, rollback or pin restore the runner reads
  the files the commit it undoes changed, and refuses when the step's project may not change
  one of them for the step's environment.
- The environment is named by the pipeline. A step says which environment its Launch goes to, and
  whoever can change the pipeline file on a branch chooses it. This binding stops a step for
  one environment from writing another's files; it does not stop a step from naming the
  production environment. Pair it with rules the pipeline cannot change: the server's
  environment `projects`, this runner's `accept.environments`, and [policies](policy-rules.md)
  scoped to the production environment, which live in the server's configuration and not in the
  pipeline file: a `refs` rule (for example `branches: [main]`) and an `approvals: { min: 1 }`
  rule, which fails a Launch unless an approval step by someone other than the person who started
  the Flight succeeded before it. An environment's `protected` setting only strengthens an
  approval step that exists, and a pipeline's author can delete that step, so do not rely on it
  alone.
- Watching a deployment, rollout commands and looking into a delivery do not carry the
  environment yet, so they match the `applications` rules by project and name only. Keep the
  cluster rights of the runner that serves production read-only until they do.
- A Git server that cannot be reached is waited for: fetch, push and clone failures that show a
  transport fault (a 5xx answer, a refused or reset connection, an unresolved name, a cut
  connection) are tried again with growing pauses, 2 seconds up to 30. An answer from the server,
  such as a refused credential or any 4xx status, fails at once. After 30 failures in a row for
  one action (about 13 minutes) the action fails; the step's own timeout also ends it.

## Health sources

On a launch runner, `health_sources` says where the monitoring systems are, for
[verification steps](../guide/verification.md). The server's `verification.sources` lists the same
names, types and Repositories; the launch runners that serve an environment's target hold the rest, because they are next
to the monitoring systems and never run anyone's script. A health source needs a `deploy` section.
Credentials are only secret references, read from the runner's own stores for each query.

<!-- keys: runner -->
| Setting | Type | Default | Description |
|---|---|---|---|
| `health_sources.<name>.type` | text | required | `prometheus` (also Thanos, Mimir, VictoriaMetrics), `loki`, `clickhouse`, `elasticsearch` or `opensearch`, `postgres`, `http`, or `check` (the launch runner's own health calls) |
| `health_sources.<name>.url` | URL | required (not for `check`) | The base URL. For `postgres`, a `postgres://` URL without a password |
| `health_sources.<name>.projects` | list of patterns | none: allows no Repository | The Repositories that may use the source |
| `health_sources.<name>.auth.type` | text | | `bearer`, `basic` or `header`. For `clickhouse` and `postgres` it may be left out: the user and the secret are the database account |
| `health_sources.<name>.auth.user` | text | | The user name, for `basic` and the databases |
| `health_sources.<name>.auth.header` | text | | The header that carries the secret, for `header` |
| `health_sources.<name>.auth.secret.store` | name | | The secret store holding the credential |
| `health_sources.<name>.auth.secret.key` | text | | The key in the store |
| `health_sources.<name>.auth.secret.field` | text | | The field of the key |
| `health_sources.<name>.headers` | mapping | none | Fixed headers that are not secret, such as `X-Scope-OrgID` to choose a tenant. `Authorization`, `Cookie` and the like are refused: use `auth` |
| `health_sources.<name>.ca_file` | path | the system's | PEM certificates to trust for this source |
| `health_sources.<name>.timeout` | duration | `10s` | The time one query may take, at most `60s` |
| `health_sources.<name>.limits.max_series` | whole number | `1` | Series a metric query may return. It can only be 1: a verification judges one series per query |
| `health_sources.<name>.limits.max_points` | whole number | `500` | Points of one metric query |
| `health_sources.<name>.limits.max_lines` | whole number | `5000` | Log lines of one query |
| `health_sources.<name>.limits.max_bytes` | whole number | 8 MiB | Bytes of one response |
| `health_sources.<name>.indices` | list of patterns | required for `elasticsearch` | The only indices pipelines may search |
| `health_sources.<name>.time_field` | text | `@timestamp` | `elasticsearch`: the document's time |
| `health_sources.<name>.message_field` | text | `message` | `elasticsearch`: the document's log line |
| `health_sources.<name>.hosts` | list | none | `check` only: the hosts a pipeline's health check may call: names (`api.example.com`, `*.shop.svc.cluster.local`), addresses and ranges. An address literal must be inside a listed range |
| `health_sources.<name>.namespaces` | list | none | `check` only: Kubernetes namespaces whose Services may be called as `<service>.<namespace>`, `.svc` or `.svc.cluster.local`. A `check` source needs `hosts` or `namespaces`; an empty list allows nothing |
| `health_sources.<name>.allow_insecure_tls` | boolean | `false` | `check` only: lets a pipeline's check skip certificate verification |
| `health_sources.<name>.statements.<name>.kind` | text | required | `metric` or `logs` |
| `health_sources.<name>.statements.<name>.sql` | text | | `clickhouse` and `postgres`: the query. ClickHouse uses parameters such as `{service:String}`, with `{start:DateTime64(3)}` and `{end:DateTime64(3)}` always passed; PostgreSQL uses `{{name}}` placeholders, sent as typed parameters, with `{{start}}` and `{{end}}`. A metric returns `t` and `value` columns (or one `value`); logs return `message` and optionally `t` |
| `health_sources.<name>.statements.<name>.path` | text | | `http`: the path added to the source's URL |
| `health_sources.<name>.statements.<name>.method` | text | `GET` | `http`: `GET` or `POST` |
| `health_sources.<name>.statements.<name>.body` | text | | `http` `POST`: a JSON document; `{{name}}` placeholders in its string values are replaced |
| `health_sources.<name>.statements.<name>.value` | text | | `http`: a dotted path into the JSON answer (numbers index arrays): a number, an array of numbers, or an array of `[time, value]` pairs for metrics; an array of strings for logs |
| `health_sources.<name>.statements.<name>.params` | mapping | none | The parameters a pipeline must pass, by name and type: a ClickHouse type such as `String` or `DateTime64(3)`; for PostgreSQL `text`, `int`, `float` or `timestamptz`; for `http` `string` |
| `health_sources.<name>.statements.<name>.projects` | list of patterns | the source's | Narrows which of the source's Repositories may run the statement |

Types `clickhouse`, `postgres` and `http` run only the named `statements`; pipelines never write
SQL of their own. Every query is read-only where the source can enforce it (ClickHouse with
`readonly=1`, PostgreSQL in a `READ ONLY` transaction, `http` only to the configured host and
without following redirects), has a timeout, and is bounded by the limits.

<!-- validate-config runner -->
```yaml
server: https://launchway.example.com
secrets:
  vault: { type: vault, address: https://vault.example.com:8200, role: launchway-deploy }
deploy:
  targets:
    main-cluster:
      kubernetes: { in_cluster: true }
      applications: [ { projects: [shop], names: [shop] } ]
  repos:
    gitops:
      url: https://git.example.com/team/gitops.git
      paths: [ { projects: [shop], files: ["apps/shop/**"] } ]
health_sources:
  prometheus:
    type: prometheus
    url: http://prometheus-operated.monitoring.svc:9090
    projects: ["*"]
  loki:
    type: loki
    url: http://loki-gateway.monitoring.svc
    headers: { X-Scope-OrgID: platform }
    auth: { type: bearer, secret: { store: vault, key: ci/loki, field: token } }
    projects: [shop]
    timeout: 15s
    limits: { max_points: 500, max_lines: 5000, max_bytes: 8388608 }
  clickhouse:
    type: clickhouse
    url: https://clickhouse.example.com:8443
    projects: [shop]
    statements:
      service_errors:
        kind: logs
        params: { service: String, version: String }
        sql: >
          SELECT ts AS t, message FROM logs
          WHERE service = {service:String} AND version = {version:String} AND level = 'error'
            AND ts >= {start:DateTime64(3)} AND ts < {end:DateTime64(3)}
          ORDER BY ts
```

## What next

- [Server configuration](server-config.md): Environments and runner pools that launch runners
  serve.
- [Helm values](helm-values.md): the chart renders this file for its runners from `runner.*` and
  `delivery.deployRunner.*`.
