---
title: "Run a Station"
level: how-to
status: in-development
question: "How do I join a Station program to a pool on my server, run it on my own machine and stop it?"
---

# Run a Station

A **Station** is the program you run on your own machines to take work from the server. You join it once to a pool with a join code, and then it asks the server for work, renews its lease while the work runs and reports the result. The program keeps its own key on your machine; the server keeps only the public half.

::: warning Limits of this version
This version joins, claims, renews and finishes work, rotates its key, and runs the work of a pipeline: it reads a pipeline's file from the Git commit, runs each step in a container or a Kubernetes pod, reads the step's secrets on the Station and masks them in the step's output, and reports how each step ended. `station run` takes `--executor container` or `--executor kubernetes`, `--work-dir` (where workspaces and the step logs are made) and `--git` (the absolute path of the git program), and the settings of the executor it names. A Station that runs steps refuses to start without `--secret-stores` and `--ceiling`, unless it is given `--no-secrets` to say its steps read no secrets (the flag cannot be combined with the two files). Not built yet: the step's log and its artifacts stay on the Station, in the log directory under `--work-dir`, until the server takes them. Follow the [roadmap](../roadmap.md) for when they do.
:::

## Before you start

- An Organization on the server, and a pool of Stations in it. A member with the `stations.manage` permission (an Owner, in the web application) issues a join code for the pool on the Stations page, found in Settings under your Organization. They choose the number of Stations that may use it, how long it works (15 minutes to 7 days) and the labels the Stations of the code get. The page shows the code once, with the commands below filled in with this server's address and your Organization's slug; the same page lists each pool's Stations, when each was last seen, and revokes one.
- To have one pipeline run steps in more than one place (say an office and a cloud network), make a pool for each, run Stations in each, and on the Stations page say under **What the pool serves** which pipelines may send steps there (a listing ends when the pipeline's address, repository, file or default branch changes, and whoever may push a branch of it can reach the pool). A pipeline file then names the pool, and the labels a Station must have, with [`station`](../reference/pipeline-file.md#station). A Station only ever opens connections to the server, so a Station in a private network needs no inbound rule.
- The server's address. It must be `https`. Only a loopback address (`127.0.0.1`, `::1` or `localhost`) may be `http`.
- For `--executor container`, a Linux kernel with nftables and its connection tracking (the modules `nf_tables` and `nft_ct`, which the usual distributions have) on the machine of the container runtime. Without them the Station does not start and says why, unless [the guard is off](#steps-and-the-clouds-metadata-service).
- A private certificate authority only if the server's certificate is signed by one. Keep its certificates in a PEM file and pass it with `--ca-file`.

## 1. Keep the join code in a file only you can read

Create the file with your editor, put the code in it and make it readable only by you:

```sh
chmod 600 ~/launchway-join-code.txt
```

The program refuses a file that another person can read. It trims the code and never prints it. You can also paste the code on standard input and pass `-` instead of a file name.

## 2. Join the pool

```sh
station join \
  --state-dir ~/launchway-station \
  --server https://launchway.example.com \
  --organization acme \
  --join-code-file ~/launchway-join-code.txt
```

The program makes a new key on your machine, sends its public key and a proof that it holds the private key, and keeps the identity the server answers. You should see one line:

```text
station: joined acme, in pool 0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a72
```

The join code works once for each use the pool gave it. Once every use is taken, or the code expires or is voided, the same command is refused and says the code is wrong, used up, voided or expired. `join` is safe to run at every start. A state directory that already holds the identity of this server and Organization is left as it is: `join` says so and succeeds, without reading the join code or reaching the server, so a start script or an init container may run it each time, on every replica (each replica keeps a state directory of its own). A state directory that holds the identity of another server or Organization is refused. Two commands never write the state directory at once: `join` and `rotate-key` hold an exclusive lock on the directory for their whole run, and a second one waits up to 30 seconds for the first, then finds the identity (a second `join` says it has already joined) or stops with a message that another command holds the directory. `run` takes a shared lock only while it reads the identity, so it waits for a join in progress (up to 30 seconds) and never starts on a half-made identity; it does not hold the lock while it runs. The lock is on the directory itself and needs a local file system or one whose locks work. A Station the server revoked joins again with `--rejoin` and a new join code: it makes a new key and takes the new identity.

## 3. Run the Station

```sh
station run --state-dir ~/launchway-station --max-items 2 --grace 30s
```

The program claims up to `--max-items` items at a time (one by default, at most 32) and waits on the server while there is no work. It logs what it does with each item, one line at a time, to standard error. Use `--log-format json` for one JSON object a line.

**Have something start it again.** The program ends by itself with code 1 when it finds that it is stuck, so that a fresh one takes its place, and a machine restarts now and then. Without a supervisor the Station then stays away, and its pool waits. In Kubernetes the pod's `restartPolicy: Always` does it; on a machine with systemd, a unit such as `/etc/systemd/system/launchway-station.service` does:

```ini
[Unit]
Description=Launchway Station
Wants=network-online.target
After=network-online.target

[Service]
User=station
ExecStart=/usr/local/bin/station run --state-dir /var/lib/launchway-station --max-items 2 --grace 30s
Restart=always
RestartSec=5
# Code 3: the server no longer accepts this Station. Starting it again does not help; it must join again.
RestartPreventExitStatus=3
# The grace, and time to end what still runs and to tell the server.
TimeoutStopSec=90

[Install]
WantedBy=multi-user.target
```

Give it the flags you run the Station with, and start it with `systemctl enable --now launchway-station`. The user needs the state directory and the container runtime.

## 4. Stop the Station

Press Ctrl-C, or send the process `SIGTERM`. The program stops claiming at once, and gives the work that is running `--grace` (30 seconds by default) to finish. Work still running after that is ended: a step's container is killed and removed first. What had not begun is handed back to the server, so another Station can take it. A step that had begun has no result, since it was the Station that ended it: it ends as `station_lost`, never as a failure of its own, and runs again if its `retry` names `infrastructure`. The program then exits with code 0.

A Station never runs the same item twice at once. If the server gives back an item whose earlier attempt is still running on this Station, for example after a lease was lost, the Station hands that claim back at once and the server offers the item again later. The claim is not counted as an attempt.

**When the server cannot be reached.** The steps go on. The Station keeps their logs and files and reports when the server answers again. What a proxy in front of the server answers while the server is away (a 401, 404, 409, 502 or 503 of its own) counts as no answer. The Station waits for up to 30 minutes after it last reached the server; an Organization sets another time with `pipelines.silent_station_minutes`. A restart of the server, of its database, or a cut line shorter than that ends no work. Two kinds of step are held for 90 seconds only, because something else may follow them: one whose `retry` names `infrastructure` and that has an attempt left, and one that says [`if_disconnected: stop`](../reference/pipeline-file.md#if_disconnected). When its time is over the Station asks a step that still runs to end (TERM) 20 seconds before, ends it by force 5 seconds before, and reports nothing for it. A step that had ended is not given up when that time is over: the Station then frees its slot, keeps its log, its files and its result on the disk and goes on trying beside other work, the log and the artifacts until 1 hour after the step ended, the outputs and the result until 24 hours. During the cut the Station cannot hear of a cancel: the Flight shows as stopping until the Station answers or its time is over. A machine that was suspended counts none of that time, so do not run a Station on one that sleeps: a step on it can go on for a short while after another Station was given it, until the first answer of the server ends it.

**When the program was killed.** A Station that starts ends the containers or pods of steps that an earlier run of it left and tells the server that they are over, before it takes any work or, while the result of a step that ended still waits to be sent, as soon as none does. What had ended before the program was killed is not lost: the Station wrote the result to its disk, sends it with the rest of the log when it starts again, and nothing runs twice. While the server cannot take it, the Station takes new work and tries again, for up to 24 hours after the step ended; the log and the artifacts are waited for one hour, and then the result goes without them. That works while the step is still its own (30 minutes for a step that nothing repeats, 90 seconds for one that is repeated), so keep the state directory and the work directory on a disk that outlives the program. A step that was still running ends as lost, and its log shows what was sent of it, with a last line that says the Station was lost there. A machine that does not come back is waited for as above: if you know that it is gone, cancel the Flight, and cancel it again with `force`, or revoke the Station. A Station that is revoked while it cannot reach the server does not hear of it: it keeps the step, and the secrets the step was given, until the time the step shows. If you revoke it because you no longer trust the machine, rotate the secrets the step held. A run that you start anew does not wait for that time, only a run again and a newer push with `supersede` do. If the container runtime or the cluster does not answer at the start, the Station waits for that. Run one program for each Station and work directory: a second one would end the first one's steps.

## 5. Rotate the key

```sh
station rotate-key --state-dir ~/launchway-station
```

The program makes a new key, the server accepts it in place of the old one, and the program keeps the new key. The old key is refused from that moment on, on every server. If the server accepts the rotation but the new key cannot be written to your state directory, the program says so and the Station must join again with a new join code.

## Reading secrets

**Status**: built as the Station's one store layer (`station/secrets`) and read at start by `station run`. No item kind uses it yet, so for now it is checked at start and handed to each handler, not exercised by a run.

Every secret a Station reads, a Git credential or a step's secret, goes through one layer that checks the request before any store is asked. Two files, both read once at start, set it up, and a Station that is given stores must be given a ceiling: with no ceiling it refuses to start, so a server that is wrong or hostile can never widen what the Station reads. Each file must be a regular file of at most 1 MiB, owned by the Station's user or by root, in a directory that neither the group nor others can write, and neither the group nor others may write it. The store file may also not be read by the group or others (mode 0600 or 0400), because it can hold values; the ceiling holds none and may be readable. A change needs a restart.

The **store file** (`--secret-stores`) names the stores:

```json
{"stores": [
  {"name": "files", "kind": "file", "dir": "/etc/station/secrets"},
  {"name": "local", "kind": "inline", "values": {"example": "a value kept in this file"}}
]}
```

A `file` store reads one file per key from its directory, and removes one trailing line break. A name that climbs out of the directory, or leads through a symbolic link out of it, answers as a missing file. An `inline` store holds its values in the file itself, which is why the file must not be writable by others. A step names a secret as `store:key`.

An `ecr` store holds no secret either. For each step that names it, the Station asks AWS for a sign-in to the private registries of its role (`{"name": "ecr", "kind": "ecr", "region": "us-east-2", "instance_profile": true}`, with `endpoint`, `ca_file` and `allow_networks` for a VPC endpoint) and hands it to the step as files. The pipeline names it as a secret with the key `login`, `secrets: {ECR: {store: ecr, key: login}}`, and the variable `ECR` holds the directory: `config.json` in the form Docker, Buildah, crane, Skopeo and Helm read, and `registry`, the host to push to. For example `export DOCKER_CONFIG="$ECR" HELM_REGISTRY_CONFIG="$ECR/config.json" REGISTRY_AUTH_FILE="$ECR/config.json"`, then push to `$(cat "$ECR/registry")`. Like every secret it needs a grant, and the ceiling's `uses` is `env`. Only a run started by a push or a person gets it. The files are read-only, are not in the workspace and are removed with the step.

**The role is the limit.** AWS gives one sign-in for every repository the role may use, and it works for up to 12 hours, also if a step copies it away. Give the role `ecr:GetAuthorizationToken` and push rights on only the repositories these pipelines push to. Only the container executor can hand a step files; a Kubernetes Station refuses such a step.

What the role may push to is shared by every pipeline that is granted this login on this Station: each can push over the images of the others. The grant and the ceiling decide who is given the login, never which registry repository it then reaches. So give each group of pipelines that trust each other its own Station and role, name their source repositories in the ceiling rule (`"repositories": ["acme/app"]`, the path of the repository's address; `v1/repos/app` for CodeCommit), and turn on immutable tags in the registry. Taking a grant away stops new logins but does not end one already given: to stop that, take the push rights from the role.

A `codecommit` store holds no secret. It makes the Git credential of one AWS CodeCommit repository, for each clone, from the AWS role the Station runs as: `{"name": "aws", "kind": "codecommit", "region": "us-east-2", "instance_profile": true}`. The key is the repository's name, so a repository source says `credential` `aws:app` and its address is `https://git-codecommit.us-east-2.amazonaws.com/v1/repos/app`, and the ceiling's `keys` says which repositories the role is used for. The role is taken from EKS Pod Identity or a web identity token when AWS hands the pod one, and from the machine's instance profile only with `instance_profile`. `endpoint` (host or host:port) names a VPC endpoint. The role needs only `codecommit:GitPull` on the repositories the pipelines clone; submodules that are other CodeCommit repositories are refused, as one credential is good for one repository. The credential is made only for that address and for Git; it is never a step's environment or a registry's password. Other kinds of store, such as HashiCorp Vault and Kubernetes Secrets, are planned and are refused until they are built.

Two more kinds read from outside the Station's own files. An `env` store reads variables of the Station program's own environment (never a step's) whose names start with its `prefix`, which it must have: `{"name": "vars", "kind": "env", "prefix": "CI_"}` reads `CI_TOKEN` as the key `TOKEN`. A store with no prefix is refused when the file is read, because a store that could reach every variable would reach `PATH`, the Station's cloud credentials and the token of a Vault store; give a prefix that reaches one of those only when you mean it. Whatever the prefix and the ceiling say, a name the Station keeps for itself (it starts with `LAUNCHWAY_` or `STATION_`, or holds `JOIN_CODE`, `STATE_DIR` or `PRIVATE_KEY`) and the `token_env` of any Vault store of the file answer as a missing secret, the same answer as an unset variable. A `vault` store reads one field of a secret of a HashiCorp Vault or OpenBao key-value engine:

```json
{"name": "vault", "kind": "vault", "address": "https://vault.example.com:8200", "mount": "secret", "kv_version": 2,
 "token_file": "/etc/station/vault-token", "ca_file": "/etc/station/vault-ca.pem", "allow_networks": ["10.20.0.0/16"]}
```

The key is the secret's path and the reference's field names the field: `apps/harbor` with field `password`. `kv_version` is 1 or 2 (default 2) and `mount` defaults to `secret`; `namespace` is sent for a namespace of an enterprise Vault. Give exactly one way to log in. `token_file` is a file that holds a token, and is the one to use: an environment variable leaks into every child process and into crash reports, a file does not. `token_env` names a variable of the Station's environment. `role` (with `jwt_file`, default the pod's service account token, and `auth_path`, default `kubernetes`) logs in with Kubernetes auth. `role_id_file` with `secret_id_file` (and `auth_path`, default `approle`) logs in with AppRole. A login token is kept in memory until shortly before its lease ends, and logins are made one at a time per store. A refusal of a token that is more than a minute old logs in again once; a refusal of a fresh token is taken as the store saying no (a policy), so a Station that asks for what it may not read does not log in over and over. The store is asked at its one address and a redirect is never followed. A value is never kept. The Station's HTTP client refuses a loopback, private or link-local address unless the store lists its network in `allow_networks`, and trusts the system's authorities plus `ca_file`. A Vault that is sealed or does not answer is an unavailable store (a retry may work), not a missing secret, and nothing Vault says is passed on.

A `kubernetes` store reads one data key of a Kubernetes Secret, with the service account token of the Pod the Station runs in, through the cluster's API (a plain HTTPS request, not a client library). It lists every Secret it may ever read, as `namespace/name`, and reads nothing else, without asking the API about anything not on the list:

```json
{"name": "cluster", "kind": "kubernetes", "secrets": ["ci/harbor", "ci/deploy-key"], "allow_networks": ["10.96.0.0/12"]}
```

The key is `namespace/name` and the reference's field is the data key, for example `ci/harbor` with field `password`. With no `address` the store uses `https://kubernetes.default.svc` and trusts the authority that every Pod is given (`/var/run/secrets/kubernetes.io/serviceaccount/ca.crt`); `address` and `ca_file` name another API server and its authority, and `token_file` another token (default the Pod's own, read again at every request, since Kubernetes rotates it). The API server's address is a private one, so the store lists its network in `allow_networks`. Least privilege is the cluster's job as much as the list's: give the service account a role that can `get` the named Secrets and nothing else, for example

```yaml
apiVersion: rbac.authorization.k8s.io/v1
kind: Role
metadata: {name: station-secrets, namespace: ci}
rules:
  - apiGroups: [""]
    resources: ["secrets"]
    resourceNames: ["harbor", "deploy-key"]
    verbs: ["get"]
```

bound to the Station's service account with a `RoleBinding` in each namespace. A role that can `list` or `watch` Secrets, or that is not limited by `resourceNames`, gives the Station more than it needs. A Secret that is missing, one the API answers 404 for and one that is not on the list all answer the same, as a missing secret; an API that is down, throttling, or refusing the Pod's token (401 or 403, which the operator must fix) is an unavailable store, and nothing the API says is passed on.

The **ceiling file** (`--ceiling`) says what this Station will ever read, whatever the server allows:

```json
{"rules": [
  {"stores": ["files"], "keys": ["deploy-*"], "uses": ["git"], "hosts": ["git.example.com/acme"]},
  {"stores": ["local"], "keys": ["*"], "uses": ["env"]}
]}
```

A store or key is a glob where `*` does not cross a slash. A rule may also limit who reads, by `repositories`, `branches` and `events` (globs of the Repository, the branch and the event of the run). A rule with `repositories` applies only to a run of a listed Repository. A rule with `branches` or `events` is for one kind of run only: its `events` must be exactly `["push"]` and it must list `branches` and `repositories`, since any other event can run code or take inputs that were never on the branch while the branch still names it. A request that does not say its Repository, branch or event never matches a limited rule. The branch is the bare name (`main`, not `refs/heads/main`), and a name that starts with `refs/` matches no limited rule.  A `use` is `env` (a step's environment variable), `git` or `registry`. A rule for `git` or `registry` lists the destinations the credential may be sent to, each a host, a `host:port` or either followed by a path prefix; `*` means anywhere. A rule lists the uses it allows, so a key allowed for `git` cannot be asked for as an `env` value to skip the destination check. A host in a list is a name of letters, digits, hyphens and dots, or a bracketed IPv6 address, with an optional port; a wildcard such as `*.example.com` is refused at start. The store of a refused request is never named: a request the ceiling refuses is answered the same whether or not that store or key exists.

A credential is sent only where **both** lists agree: the ceiling's and the list the server holds for that credential. The header is scoped to the narrower path prefix of the two, so Git itself sends it only under that prefix. A request that the stores, the ceiling or the lists refuse is refused before any store is read, and the answer is the same whether or not the secret exists. A store that is down is told apart from a secret that is missing: the first may be tried again, the second fails the step. A value is at most 64 KiB, at least four characters and without a NUL byte. A Git credential must also be one line, because it goes into a header.

**Masking.** Every value a step is given is searched for in what the step writes to its output and error streams, and each place it is found is replaced with `***` in the log, wherever the output is cut into writes. A value is found as it is, and also when the step writes it in base64 (the standard or URL-safe alphabet, padded or not, starting at any point in a group), as hex (either case), or with percent escapes. A base64 or hex text that the program wrapped over lines, as `base64` does at 76 characters and OpenSSL and PEM do at 64, is found too, when each line has at least four characters of it and the lines are separated by LF, CR or CRLF. A value of several lines, such as a private key, is searched for line by line: each line is taken without its indentation or trailing space, so it is hidden whether or not it was printed indented, and a line that is under four characters once trimmed (a blank line, a closing brace) is not searched for, because that would hide ordinary text. Matches that overlap are hidden as one. Each stream has its own writer, so a value printed whole on one stream is hidden whatever the other stream writes in between.

What is **not** hidden: a prefix or suffix of a value printed on its own (only whole values and whole lines are found); a line of a multi-line value under four characters; a value with characters escaped for JSON or a shell (a quote, backslash or newline written as an escape); hex with separators between the bytes; a value encoded twice, hashed or compressed; a value split between the two streams; and base64 or hex wrapped on lines of fewer than four characters, or separated by more than two line-break bytes. Masking is a safety net for accidents, not a way to make it safe for a step to print a secret. The last few characters of a line (up to three) may be written a little later, when the next line or the end of the step arrives, since the next character could complete a group of an encoding that starts a value; there is no timer that releases them sooner, because one would write characters that a value may still begin with. When the output ends, text held back because it is the start of a value is written as it is, since it is not the value: that is at most one byte less than the longest value, and in an encoded form up to three times that. Only a step that exits with 0 releases a held start as it is. When a step ends any other way (a non-zero exit, a signal or kill such as exit 137, a timeout, a cancel, an out-of-memory stop, or a runtime failure), the output may have been cut in the middle of a value, so a held start of eight bytes or more is hidden too. Once the output has ended the log takes nothing more: anything the step's output stream delivers after that is dropped, and a line of the log says that some of it is missing. The result of the step stays what it was. The step fails, with the result code `output_lost`, only if the masker finds a value after part of it was written.

A step may be given at most 256 secrets and 1 MiB of them in all, each at most 64 KiB; with more, the step fails before the image is pulled.

**Memory.** A Station needs, for each step that has secrets, a matcher of about 17 bytes for each byte of its secrets, plus about 64 bytes for each byte of the longest secret and about 40 KiB of buffers for each of the step's two streams. A token of 40 bytes costs about 100 KiB in all; a 2 KiB private key about 400 KiB. At the limits (1 MiB of secrets, one of 64 KiB) a step needs about 17.3 MiB for the matcher and under 5.0 MiB for each of its two streams, about 27.3 MiB in all, and building the matcher takes about three times its size for a moment. Plan for that for each step that runs at once.

## Running steps in containers

A step runs a container image on the machine the Station runs on. The executor talks to the container runtime's API over a unix socket. Podman and Docker both answer that API, so the same client works with either: Podman's rootless socket, started with `podman system service`, or Docker's socket, `/var/run/docker.sock`.

**Status**: built, as the container executor (`station/container`). The settings are the `station run` flags `--runtime`, `--socket`, `--step-memory-mib`, `--step-cpus`, `--max-step`, and the three of [Services beside a step](#services-beside-a-step).

| Setting | Meaning |
|---|---|
| Runtime | `docker` or `podman`. A Station set to `docker` whose socket is answered by Podman (`podman-docker` links the one to the other) does not start: set `podman`. |
| Socket | The absolute path of the runtime's API socket. |
| Memory | The memory limit of the container of a step that asks for none, at least 6 MiB. |
| CPUs | The CPU limit of the container of a step that asks for none, more than zero. |
| Longest step | The most a step may run, whatever its own timeout says, at most one day. |
| Poll window | How long one request to the runtime waits before it is made again, less than five minutes; two and a half minutes by default. A step's exit and its output are asked for in such windows, so a step may run for hours. |

**What a strict step's container may not do.** The sandbox gives each step that may not install packages:

- no privileges, no added capabilities (all are dropped) and no new privileges;
- a read-only root filesystem, with a private `/tmp` of 768 MiB in memory;
- the workspace the Station made for the step as the only mount from the Station's disk, read-write, at `/workspace`; no other host path is visible;
- a bridge network of its own, never the host's network or one it shares with another step ([below](#each-step-has-a-network-of-its-own));
- the image's own environment and the step's environment, and no environment of the Station's;
- the memory and CPU limits above, and at most 2048 processes.

The one setting that is not a restriction is that SELinux labelling is turned off for the container, so the workspace can be read on a system that labels home directories. The old executor made the same choice.

### Each step has a network of its own

The Station makes a bridge network for each step before anything of the step runs, and removes it after the step, also when the step fails or is cancelled. Only the step and its services are on it. If the runtime gives no network, the step is not run and says why. A network left by a Station that stopped mid-step is removed with its containers when the Station starts again.

**What keeps steps apart.** A step cannot reach another step that is on the machine at the same time, or its services. Two things see to that:

- The runtime keeps the step's network from every other, its default one included. With Podman the network is made isolated (`isolate=strict`). Docker keeps its bridge networks apart itself, which needs Docker to manage the firewall, as it does unless `iptables` is off.
- The guard, which is on unless you [switch it off](#steps-and-the-clouds-metadata-service), refuses every connection into the step's network from outside: from another step, from any other container and from the machine itself. A step and its services reach each other on `localhost`, and find each other by multicast and broadcast as before; multicast and broadcast from outside are refused like everything else. This does not depend on the runtime's firewall.

Addresses outside the runtime are reached as before, so this keeps steps from each other, not from your local network.

**Podman with netavark's iptables firewall** (its default before 1.12, and outside Fedora on many systems still). There the runtime's own isolation ends for every running step as soon as any one step ends, until the next one starts.

- With the guard on, steps still cannot reach each other. One gap remains: after some other step has ended, a step can reach a container of your own on another network of the same runtime. Do not run other containers on a Station's runtime, or use netavark's nftables firewall, which closes the gap.
- With `--block-metadata off`, nothing else keeps them apart: **steps can reach each other and each other's services once another step has ended**. Run one step at a time there (`--max-items 1`, and one Station on the runtime), or use the nftables firewall.

**Podman must be 4.6 or later, with netavark 1.7 or later.** It is tested with Podman 5.3 and 6.2. A Podman before 4.6 cannot isolate a network this way, so the Station runs no step on it: each fails and says which Podman is needed. Where netavark alone is older, the containers of a step do not start and, with the guard on, neither does the Station.

A runtime has a limited number of addresses for bridge networks, shared with everything else on the machine. Docker's default address pools hold about 30 networks (Podman's hold about 42,000). A step that finds none left on Docker waits for one; with a high `--max-items`, give the daemon more (`default-address-pools` in `daemon.json`). Do not run `docker network prune` or `podman network prune` while the Station has work: a prune between the making of a step's network and the start of its first container removes it, and that step fails.

**A step's output is not kept by the runtime.** The executor joins the container's output before it starts the step and reads it as the step writes it, and tells the runtime to keep no copy (the log driver `none`). The step log you read is the one the Station writes, with secrets masked; nothing on the machine holds the output unmasked, and `podman logs` or `docker logs` shows nothing for a step's container. A Station that cannot keep up holds the step back, so no line is dropped. If the stream breaks, or the step log cannot be written, the step is ended and fails with an error that says so.

### Steps that install packages

Where the container's root is only the Station's own user (rootless Podman or Docker, run by an ordinary user), a step is root in its container with a writable root, so it can install packages. It keeps only `CHOWN`, `DAC_OVERRIDE`, `FOWNER`, `KILL`, `SETGID` and `SETUID`, all of them void outside its container, and never `NET_ADMIN`, `NET_RAW` or `SYS_ADMIN`. The Station does not take the runtime's word: before each such step its own program, in a container of its own image, reads who root is on the machine. Anywhere else, a rootful Docker included, the step runs strict as described below, and a failed step says so. A Kubernetes Station does the same with pods that have users of their own ([In Kubernetes](#installing-packages-in-kubernetes)).

**Whoever may push a branch then runs code as root in that container, which on the machine is the Station's user.** Run the Station as a user of its own, with nothing else in that account. To give no step anything of root, start the Station with `--strict-steps`; for a whole pool, someone who manages Stations calls `setStationPoolInstalls` with `allowed: false`; for one file or step, write [`sandbox: strict`](../reference/pipeline-file.md#sandbox).

After such a step the Station takes back the files it left in the workspace that belong to another user, and removes set-user-id and set-group-id bits, in a container of its own with no network.

#### Installing packages in Kubernetes

A step's pod is given users of its own (`hostUsers: false`), so that root in the pod is nobody privileged on the node, and the step is root in it with the same few capabilities and a writable root. This needs three things: Kubernetes 1.30 or later with user namespaces on; nodes whose kernel and container runtime support them, for the file systems of the pod's volumes too; and a step namespace that admits the pod. **A namespace that enforces the `restricted` pod security standard refuses it; `baseline` does not.** The chart labels nothing itself and holds the namespace to `restricted` unless `executor.kubernetes.stepPodSecurity` is `baseline`, so out of the box steps in Kubernetes cannot install packages ([Install on Kubernetes](install-on-kubernetes.md)).

When it starts, the Station makes one pod of the same shape as a step's, with the helper image in place of the step's. Where the cluster cannot run it, every step runs strict, and the Station's log and each failed step say why. Where the answer is not known (the namespace's quota is full, the image is slow to come, the pod was evicted), steps run strict meanwhile, and a step that comes two minutes or more later asks again. Each step's pod is checked too: if the cluster dropped `hostUsers: false` or changed the check, or if root in the pod would be root on the node, nothing of the step is run and the step says so. An admission webhook that rewrites images, to a mirror for example, counts as changing the check, so steps stay strict: give `--helper-image` the address the webhook would write. If the namespace comes to refuse such pods while the Station runs, the step that meets that asks the cluster again and runs strict. Keep steps to nodes that can with a node selector. The helper is root in the pod's users as well, with `DAC_OVERRIDE` only, to read what the step wrote; services stay user 1000 with no capability. A strict pool, file or step, and a Station started with `--strict-steps`, get the pod as before.

**The disk.** A container runtime here has no limit of what one step writes, in its workspace or in its own writable layer. So the Station keeps a floor (`--disk-floor-mib`, 1024; 0 keeps none) on the disk of the workspaces and on the runtime's: every five seconds while steps run it reads what is free, and below the floor, or below 10000 free inodes, it ends the step whose workspace and container hold the most. That step fails and its log says why. When the room does not come back (a file that is deleted and still open is counted nowhere), it ends the next one. It is a floor, not a quota: a step that writes faster than five seconds of the floor can still fill the disk, and what services write is not counted. Give the storage a file system of its own where that matters. It is kept on Linux.

**Before you upgrade a Station to this release.** A container Station needs Podman 4.6 with netavark 1.7, or later ([Each step has a network of its own](#each-step-has-a-network-of-its-own)), and `--runtime podman` where Podman answers at the socket. With the guard on, nothing outside a step, the machine included, can open a step's or a service's port by its bridge address any more: to look into one, run a command in its container (`podman exec`). With `--block-metadata auto`, the default, a Station where the guard cannot run now does not start, where it used to start without the guard ([below](#steps-and-the-clouds-metadata-service)). A step that was not root in its container may be now, where the root is only the Station's own user. Some programs refuse to run as root (PostgreSQL's server does, and Chromium wants `--no-sandbox`), and the image's own `USER` is overridden. A step or a file that needs the old way writes [`sandbox: strict`](../reference/pipeline-file.md#sandbox); a whole Station starts with `--strict-steps`. Upgrade in this order: every server first, then set the pools that must stay strict, then the Stations; a server that is not yet upgraded says nothing of strict steps to a Station. A Station with little free disk has a step ended where it had none ended before: see the floor above.

### Steps and the cloud's metadata service

On a cloud machine, whoever asks the instance metadata service from the machine's network is given the machine's role. A step must not be, so the container executor keeps its steps from it (`--block-metadata`). Each step joins the network of a holder container that has first dropped every packet to these addresses (a packet filter in that network, and an unreachable route so that a program is told at once): `169.254.169.254`, `169.254.170.23`, `169.254.170.2`, `100.100.100.200`, `168.63.129.16` (Azure's, where name questions on port 53 still pass), `fd00:ec2::254`, `fd00:ec2::23` and `fd20:ce::254`. The holder's image is made by the Station from its own program and nothing else; the step's image never runs in it. It has `NET_ADMIN` only while it sets the rules, and then leaves user 0 (with `SETUID` and `SETGID`), which takes every capability from it. In the same change it sets the filter to refuse every connection from outside into that network ([Each step has a network of its own](#each-step-has-a-network-of-its-own)). A step has no capability over that network, so it cannot take the rules away. DNS and every other address work as before. The holder adds well under a second to each step. If it cannot be had, the step and its services are not started, and the step says why. One case remains: Podman starts a holder that has died again when a container joins it, so for that moment the container can run before the new holder has set its rules, until the check after its start ends it.

The guard stops the step's own packets. It does not stop a proxy or another service **on the Station's machine** that fetches from the metadata service on a step's behalf: do not run one that steps can reach.

`--block-metadata` is `auto` unless set, which is the same as `on`: the guard is on. The Station tries a holder at its start, and **does not start** where the runtime or the holder says it cannot be done, because it cannot tell whether the machine has a role that a step could take. `--block-metadata off` runs steps without the guard; set it only where no step can take anything from the metadata service. Without the guard, only the runtime's firewall keeps steps from each other, which is [not enough on every Podman](#each-step-has-a-network-of-its-own). A Station with a cloud identity of its own (a store that signs with a role, or AWS identity variables) refuses `off`. The runtime's host needs the kernel's packet filter with connection tracking ([Before you start](#before-you-start)). On AWS, also set the machine to require IMDSv2 (`HttpTokens=required`) with a hop limit of 1.

The program must be a static one, as the released Station is. In Kubernetes the steps' network policy keeps them from these addresses instead (chart `executor.kubernetes.stepNetwork`), so the cluster must enforce network policy.

When the Station starts it removes the containers that an earlier run of it left behind, those made for workspaces under its `--work-dir`, and the workspaces that run left there: the checkout of a step that was cut off does not stay. So give every Station its own `--work-dir`: two Stations that share one would remove each other's running steps.

**The step logs on the Station.** A Station now deletes a step's log from its work directory once the server has it; read finished logs in the Flight, with the command line or through the API. A log that the server did not take whole stays in `logs` under the `--work-dir`, named after the step's item, for up to seven days after it was last written, also when the Station is started again. These logs together hold no more than 2 GiB: past that the oldest are removed first, and the Station's own log names the item of each. Both are looked at when the Station starts and whenever a step ends, so on a Station that runs nothing an old log waits for the next step. The log of a step that runs, and of a step whose result still waits for the server, is not removed and does not count. When the server refused the rest of a log, the Flight has a warning that says why and that the Station has the log, and the last line of the file says it too:

| The warning says | What to do |
|---|---|
| The storage of the Organization is used up. | Remove artifacts or packages that are not needed, or raise the Organization's storage limit. |
| It is larger than the Organization allows. | Raise the setting `pipelines.log_max_bytes`, or have the step print less. |
| It has as many parts as an object may have. | Have the step print less, or run it as several steps. |
| A part of it did not arrive as it was sent, twice. | Look for something between the Station and the server that changes requests, such as a proxy. |
| The server refused a part of it. | Read the Station's own log for the server's answer. |

These files hold what the steps printed, with secrets masked, and only the Station's account can read them. While an Organization has no room for its logs, each step leaves its whole log here, so leave 2 GiB of the disk for them.

A machine that ran steps with an earlier version and whose runtime defaults to `journald` (Podman on several distributions) still holds that unmasked output in its journal. Delete it, and rotate any secret a step may have printed. Vacuuming removes the whole journal of the machine, not only the Station's entries, so save first what you must keep:

```sh
sudo journalctl --rotate
sudo journalctl --vacuum-time=1s
```

A journal that was forwarded elsewhere has to be cleaned there too.

**Images are resolved to digests.** Before a step runs, the Station pulls its image and resolves it to a digest, and runs the image at that digest. The log of the item starts with the digest, `image name@sha256:…`, so the record says what ran. An image that cannot be pulled, because the machine is offline or the image does not exist, fails the item before any container starts.

**Timeouts and memory.** A step that runs past its timeout is killed and reported as timed out. A step that the kernel kills for memory fails with the result `other` (there is no result of its own for it yet), and its log says it was killed for memory. Either way the step's container is removed, with its anonymous volumes, before the step ends, whether the step succeeded or not. A container that could not be removed does not change the step's result: the Station's log says so, and it is removed when the Station starts again. A step that is stopped early is killed first.

## Services beside a step

A pipeline's file may give a step a size of its own (`resources`) and services that run beside it (`containers` with `service: true`); the keys are in the [file reference](../reference/pipeline-file.md#a-container-containersname). Three settings say how far a step may go. By default no step gets more than `--step-memory-mib` and `--step-cpus` give every step.

| Flag | Chart value (passed only when set) | Default | Meaning |
|---|---|---|---|
| `--step-memory-max-mib` | `executor.kubernetes.stepMemoryMaxMiB` | `--step-memory-mib` | The most memory a step may ask for. |
| `--step-cpus-max` | `executor.kubernetes.stepCPUsMax` | `--step-cpus` | The most CPUs a step and its services may use together. |
| `--services-memory-mib` | `executor.kubernetes.servicesMemoryMiB` | 2048 | The memory all the services of one step may have together. A service that does not say has 512 MiB. With 0 the Station runs no step that has services. |

A step that asks for more fails before anything starts, with the result `could_not_run`, and its log names the flag. A service's memory is its request and its limit; each container is held to its CPUs, and all of them together to `--step-cpus-max`. A service that names none has half a CPU, or less when the services that name none would take more than half of what is left; a step that names none has the rest, up to `--step-cpus`. So with the default of 2 CPUs a step beside one database has 1.5 and the database 0.5.

**The disk.** In Kubernetes `--step-disk-mib` is for the step and its services together: each service may write 4 GiB, or less when the services would have more than half. A container runtime on a machine has no such limit here: the Station keeps a floor of free room instead and ends the step that uses the most ([Steps that install packages](#steps-that-install-packages)), and a machine where that matters gives the runtime's storage a file system of its own.

**What a service may do.** A service sees no workspace, no variable of the step and no secret, has no new privileges and only its own file system to write to, and is on the step's network alone: nothing of another step reaches it (in containers by the [step's own network](#each-step-has-a-network-of-its-own), in Kubernetes by the chart's network policy). How it runs differs in one thing, which matters for images that start as root:

- **In containers** a service starts as its image says. Every capability is dropped but five that let an image which starts as root hand over to a user of its own (`CHOWN`, `DAC_OVERRIDE`, `FOWNER`, `SETGID`, `SETUID`), so an ordinary database image runs as it comes.
- **In Kubernetes** a service runs as user 1000, with no capability at all, as the restricted pod security standard asks. Use an image that can run as any user, or point it at a directory that user can make: the PostgreSQL image on Debian runs with `PGDATA: /var/lib/postgresql/data/pgdata`, and its check names the user, `pg_isready -U postgres`, as the pod's user has no name of its own. The variables of a service are in the pod's spec, so anyone who may read the pods of the namespace reads them.

**The checks.** `run` needs `sh` in the service's image. `tcp` needs `cat`, and `http` needs `curl` or `wget`, in the service's image for containers and in the helper image for Kubernetes. A check is given 10 seconds.

**The last lines of a service.** When a service does not start, or the step fails, the step's log has the last 20 lines of each service, with the step's secrets masked. In Kubernetes this needs `get` on `pods/log` in the step namespace, which the chart's Role has; without it the log says so and nothing else changes.

Only what the Station writes to the step's log is masked. In Kubernetes the node keeps what a service itself writes, as it does for every pod, and whoever may read the pod's logs, or collects them, sees it as it was written. A step's secrets never reach a service by us; a step that sends one to a service, in a query for instance, may find it in the service's own output there. In containers that output is kept by the runtime until the step ends.

## Test reports

A step may name the files its tests write ([`reports`](../reference/pipeline-file.md)). They are the work of the code that ran, so the Station reads each in a process of its own with a limit of memory: a file that needs more ends that process, is named with the run as one that could not be read, and changes nothing for the other steps. The reports of one step are read at a time.

| Flag | Chart value (passed only when set) | Default | Meaning |
|---|---|---|---|
| `--reports-files` | `reports.files` | 5000 | The most files read for one attempt of a step. |
| `--reports-file-mib` | `reports.fileMiB` | 20 | The most of one file that is read; of a larger one the start is read, and the run says so. |
| `--reports-total-mib` | `reports.totalMiB` | 100 | The most of all the files of one attempt that is read. |

Reading one file takes up to 48 MiB of memory and 4 MiB for each MiB of `--reports-file-mib`: 128 MiB as it comes, which fits beside the Station in the 256 MiB the chart gives it. Raise the memory with the flag.

## Running steps in Kubernetes

**Status**: built, as the Kubernetes executor (`station/kubernetes`). Wired into `station run` as `--executor kubernetes` with `--namespace`, `--kubeconfig`, `--context`, `--helper-image`, `--step-memory-mib`, `--step-cpus`, `--step-disk-mib` and `--max-step`.

| Flag | Chart value | Default | Least | Meaning |
|---|---|---|---|---|
| `--step-memory-mib` | `executor.kubernetes.stepMemoryMiB` | 2048 | 128 | The memory request and limit of the container of a step that asks for none. `/tmp` (at most 768 MiB) is part of this memory. |
| `--step-cpus` | `executor.kubernetes.stepCPUs` | 2 | 0.25 | The CPU limit of the container of a step that asks for none. Such a step asks the cluster for 0.25 of a CPU. |
| `--step-disk-mib` | `executor.kubernetes.stepDiskMiB` (passed only when set) | 20480 | 1024 | The ephemeral storage limit of the step and its services together: the workspace, the home directory, the caches and what the services write. |

The helper container that holds the workspace has fixed sizes of its own (128 MiB of memory, a request of 0.05 and a limit of 1 CPU, 64 MiB of ephemeral storage), added to the step's: a LimitRange or ResourceQuota counts both. A pod the namespace can never admit fails the step and names the limit; one it has no room for yet waits. A step the kernel kills for memory fails with the result `other`, and its log names the setting to raise.

**A node that is cut off.** When the Station ends a step it deletes the step's pod. A node that the cluster cannot reach may go on running the pod's containers after the object is gone, until the node is back or is shut down: Kubernetes itself has no way to stop them sooner.

**Waiting for room.** When the namespace's quota is full, or no node has room for the pod, the Station tries the step again: after 5 seconds, then at growing intervals up to a minute, for up to 30 minutes in all, the time a pod waits to be scheduled included (the Station gives one pod 10 minutes to start). The step's own timeout starts when its pod runs, so the wait does not use it up. The step's log and the Station's log say why it waits. The step keeps its slot on the Station while it waits. The wait ends at once when the step is canceled or the Station stops, and after 30 minutes the step fails with the result `could_not_run`. No other failure is tried again. When a step cannot run, for this or any other reason, such as an image that cannot be pulled or a pod above a LimitRange, its log and the Station's log say why.

**How many steps fit a quota.** With the default sizes one step's pod counts 3 CPU and 2,176Mi of memory against `limits.cpu` and `limits.memory` (the step's 2 CPU and 2,048Mi, and the helper's 1 CPU and 128Mi), 0.3 CPU and 2,176Mi against the requests, and 20,544Mi of ephemeral storage. Each service adds its memory to both, and to the requests its CPU (0.1 when it names none). It adds nothing to the CPU limit, up to `--step-cpus-max`, or to the ephemeral storage: the step and its services share those. A quota of `limits.cpu: 16` therefore runs 5 steps at a time; the sixth waits for one of them to end.

A step runs as a pod of its own in a namespace of a cluster, with a helper container that holds the workspace. The host's workspace is never mounted into the pod: it is copied in before the step runs and copied back when the step ends. The step's output comes from the exec stream, and its environment is written into the pod as a file, so no value reaches the API server. The pod is removed when its step ends, and a reaper removes the pods a stopped Station leaves behind.

The copy back is checked before it replaces anything. The archive, its files and its entries are limited: by default 10 GiB of archive, 10 GiB of files and 1,000,000 entries, each set in the executor's settings, and a copy back over a limit is refused. The archive is extracted into a staging directory beside the workspace, and the workspace is replaced only when the whole archive passed. An entry is refused when its name is longer than 4096 bytes or more than 256 levels deep, when a link target is longer than 4096 bytes, when a link target is absolute or climbs above the workspace by its text, or when it is a hard link, a device or any type other than a file, a directory or a symbolic link. A file or directory is never written through a link. After the extraction, every link in the staged tree is resolved through any chain of links: a link whose target, resolved through the tree, leaves it is refused, and so is a cycle of links. A link to nothing is kept, unless its target climbs with a `..` element, because it would leave the tree if the name it climbs through later became a link. Links that climb and stay inside, such as those of a package manager, are kept. A refused or canceled copy back leaves the workspace as it was and no staging directory behind. The old tree is renamed aside before the new one is renamed in, and a stopped replacement is repaired the next time the workspace is copied in.

The sandbox is the same as the container executor's: no privileges and no capabilities, no privilege escalation, a read-only root filesystem with private `/tmp` and `/launchway`, the RuntimeDefault seccomp profile, and a user of 1000. A pod that cannot be admitted for lack of room is a wait for room (see above), not a failure at once. An image that cannot be pulled fails the step at once.

**What this executor does not do yet.** An image is resolved to its digest by asking its registry for the manifest with no login, so an image that needs a login cannot be resolved. The workspace is not limited when it is copied into the pod; what comes back is limited as described above.



`--state-dir` is required on every command; the program never picks a directory for you. It creates the directory with mode 0700 and keeps two files in it, both with mode 0600:

| File | Holds |
|---|---|
| `station.json` | The server's address, the Organization, the Station's id, the pool, the key version and the labels. Nothing secret. |
| `station.key` | The Station's private key. Anyone who reads it can act as the Station, so back it up only as you would any private key. |

A file that another person can read, or a directory another person can enter, is refused. The program writes each file in one step, so a write that is interrupted leaves the file it replaces.

## Git over HTTPS with a private authority

The Git the Station runs (for a step's checkout, and for the push of a mirror) verifies every HTTPS server against the machine's certificate authorities. A Git server whose certificate was signed by an authority of your own is trusted by passing its certificates in a PEM file: `station run --git-ca-file ~/launchway-git-ca.pem ...`. The Station adds the file to the system's authorities (it never replaces them) in a file of its own inside the state directory, mode 600, and hands that file to Git as `http.sslCAInfo`. The file must be a regular file that only its owner can read or write, and must hold at least one certificate: a file another user can read, or one with no certificate in it, stops the Station at start with a message that says so. A machine where the system's authorities cannot be found is refused too, rather than trusting less than it should or more.

The setting is for the whole Station: it applies to the steps' Git and to the mirrors' Git alike. It is not a way to skip verification, and nothing in the program can be told to skip it.

## Flags

| Flag | Commands | Meaning |
|---|---|---|
| `--state-dir DIR` | all but `version` | The directory of the identity. Required. |
| `--server URL` | `join` | The server's address, `https` (or `http` for a loopback address). |
| `--organization SLUG` | `join` | The Organization to join. |
| `--join-code-file PATH` | `join` | The file that holds the join code, or `-` for standard input. |
| `--max-items N` | `run` | How many items run at once, from 1 to 32. Default 1. |
| `--grace DURATION` | `run` | How long running work may go on after a stop. Default 30s. |
| `--disk-floor-mib` | `run` | The free disk the container executor keeps, 1024; 0 keeps none ([Steps that install packages](#steps-that-install-packages)). |
| `--strict-steps` | `run` | Give no step anything of root, so none installs packages ([Steps that install packages](#steps-that-install-packages)). |
| `--secret-stores PATH` | `run` | The store file: the stores this Station reads secrets from. |
| `--ceiling PATH` | `run` | The ceiling file: what this Station will ever read. Required with `--secret-stores`, and needs it. |
| `--ca-file PATH` | all but `version` | A PEM file of a private certificate authority, for the Station's own calls to the server. |
| `--git-ca-file PATH` | `run` | A PEM file of certificate authorities that the Station's Git trusts over HTTPS, added to the system's: for this installation's own Git server and for outside hosts that use a private authority. Readable and writable by its owner only (mode 600). There is no setting that turns verification off. See [Git over HTTPS with a private authority](#git-over-https-with-a-private-authority). |
| `--log-format text\|json` | all but `version` | The format of the log on standard error. Default text. |

The program reads no environment variables and takes no setting from a file besides the ones above and the two files of the secret layer, so a command line says everything it does.

## Exit codes

| Code | Meaning |
|---|---|
| 0 | The command ended as asked. |
| 1 | A failure: the server could not be reached, the state directory could not be read, or the like. |
| 2 | A usage error, such as a missing flag. |
| 3 | The server no longer accepts the Station's credential, because the Station was revoked or its key was moved. The program says so in one line. Join again with a new join code. |

## What can go wrong

- **The program says a join code file is readable by others.** Run `chmod 600` on it.
- **The join is refused.** Check the code, the Organization slug and that the pool still has uses left and has not expired.
- **`run` exits with code 3.** A member revoked the Station, or the key was rotated on another machine. The Station cannot recover its identity; join again with `station join --rejoin` and a new join code.
- **The program says that the clock is wrong.** The server takes a request only when it was signed near its own time. Set the machine's clock, for example with NTP: the Station is not refused, keeps its identity and goes on by itself.
- **The server cannot be reached.** The program waits and tries again, with a wait that grows from one second to thirty.
- **A certificate is refused.** Pass the private authority's PEM with `--ca-file`. The program still checks the certificate; it never skips the check.
