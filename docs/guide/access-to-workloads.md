# Access to running workloads {#access-to-workloads}

Read the logs, events and description of the pods of a delivery, open a pod's port in the browser or on
your machine, and get a shell or a debug container in a pod, from Launchway, without a kubeconfig.

Everything on this page is **off until an administrator turns it on, for an Airfield (environment), for a
group or a person**. Looking at logs, events and a description is the least of it; a shell is the most, and
is treated that way.

## How it reaches the pod

Launchway's server never connects into a cluster. A launch Station (runner), a Station inside the cluster's network,
asks the server for work over its outbound connection, as it does for everything else it does. When you open a
session the server records the request; the Station takes it, opens the shell, port or debug container with
its own cluster rights, and carries the bytes back to the server, which carries them to you. Nothing in your
network accepts a connection from outside, and no cluster credential is ever on the server or in your browser.

Only the pods of the delivery are reachable: a pod that the delivery's own object tree does not list cannot
be named.

## The four permissions

| Permission | What it lets a person do |
|---|---|
| `access.view` | Read logs (followed, earlier container, merged across pods), events and describe |
| `access.forward` | Open a pod's port: in the browser, or on this machine with `launchway port-forward` |
| `access.shell` | An interactive shell in a container (`launchway exec`) |
| `access.debug` | A debug container next to a container: for images with no shell (`launchway exec --debug IMAGE`) |

**Defaults.** Nothing is granted. Logs keep the rule they always had: the operator role on the Flight
(Flight (codebase)) and the Airfield. `access.view` extends that to people without the operator role; events and
describe follow the same rule. Forward, shell and debug need all of these:

1. the operator role on the Flight, from a binding that covers the Airfield;
2. a **grant** that names the permission, the person's group or name, and the Airfield;
3. the Airfield's launch Station to allow it (`inspect.exec`, `inspect.forward`, `inspect.debug` in its target,
   and the matching cluster rights from the chart; see [Station settings](../reference/runner-config.md));
4. sign-in turned on, so that every session has a name in the Logbook. People only: an agent, a token for
   automation or the MCP endpoint never gets a shell, a debug container or a port.

Grants are in the server's configuration, under `workload_access`:

```yaml
workload_access:
  grants:
    - group: developers
      permissions: [access.view, access.forward, access.shell, access.debug]
      airfields: [dev-*]
    - group: reviewers
      permissions: [access.shell]
      airfields: [dev-*]
      read_only: true
    - group: sre
      permissions: [access.view, access.shell]
      airfields: [prod-eu]
```

### Production

A **production Airfield** is one marked protected, or whose name contains `prod`. There, forward, shell and
debug count only for a grant that **names the Airfield exactly**: a pattern such as `*` or `prod-*` does not
reach it, so a broad grant written for development cannot leak into production by accident. A session on a
production Airfield asks for a **reason**, which goes in the Logbook. `access.view` follows the ordinary
Airfield rules.

## What a session is bounded by

| Limit | Default | Setting |
|---|---|---|
| Idle: nobody types | 10 minutes | `workload_access.idle_timeout` |
| Total length | 1 hour, at most 8 | `workload_access.max_duration` |
| Open sessions per person | 3 | `workload_access.sessions_per_user` |
| Open sessions per Airfield | 12 | fixed |
| Bytes one session carries (forward) | 64 MiB, at most 1 GiB | `workload_access.forward_bytes` |
| A forward to the browser | 30 minutes, 8 MiB per response, 4 requests at once | |

The Station holds to the same limits as the server. Taking a grant away ends a session that is running within
fifteen seconds.

**Read-only.** A grant with `read_only: true` gives a shell with nothing to type into, and anyone can ask
for read-only with `--read-only`. A read-only session runs the default shell only: it refuses a command and
refuses a debug container (a command can do anything on its own), and the shell's input is closed from the
start, so nothing typed can reach the process. What is typed is also dropped on the server and on the Station.

## What is recorded

- **The Logbook** has an entry when a session starts (who, which pod and container, the command, the debug
  image, the port, read-only or not, recorded or not, the reason) and when it ends (how long, why it ended,
  bytes in and out, the exit code, the recording's key), whoever or whatever ends it, as well as the request
  itself. Reading logs, events and describe is in the Logbook too.
- **The terminal stream** of a shell or debug container is kept in the blob store as an
  [asciicast](https://docs.asciinema.org/manual/asciicast/v2/) file, unless `workload_access.record` is
  `false`. It holds what the terminal **printed**, not what was typed, so a password typed with the echo off
  is not in it. Output is not scanned: anything a shell prints is in the file. A session ends when it has
  carried 16 MiB, so what is held in the database for it while it runs is bounded. If recording is on and the
  server has no blob store, sessions do not open. Only an administrator can download a recording
  (`GET /api/v1/access/sessions/{sid}/recording`), found by the session's id. Recordings are deleted after
  `workload_access.recording_retention_days` (90 by default), when sessions end.
- **What was typed** is held only until the Station has taken it, then forgotten, and anything left is removed
  when the session ends. When recording is off, what was shown is not kept either.
- A forward is recorded as a session (who, which pod and port, how long, bytes) but its traffic is not.

Closing the page or the command ends the session.

## Logs, events and describe

```text
launchway pods logs     RUN DEPLOYMENT --pod P [--container C] [--previous] [--tail N] [--follow]
launchway pods logs     RUN DEPLOYMENT --replica-set R        # all its pods, merged by time
launchway pods events   RUN DEPLOYMENT --role canary [--warnings]
launchway pods describe RUN DEPLOYMENT --pod P
```

The tools `get_delivery_logs`, `get_delivery_events` and `describe_pod` read the same things for an agent.
Values of Secrets that the release holds are masked in logs and manifests.

## Ports

```text
launchway port-forward RUN DEPLOYMENT --pod P 8080            # 127.0.0.1:8080
launchway port-forward RUN DEPLOYMENT --pod P 5433:5432 --reason "check the replica"
```

The command listens on `127.0.0.1` only and carries all its connections over one session.

In the browser, a session of mode `http` answers with a **one-time start address**, `/access/f/start/TOKEN`,
valid for two minutes. Using it once sets a cookie (`HttpOnly`, `SameSite=Strict`, limited to the path of that
one session) and redirects to the port, so a copy of the address is worthless after the first use. Each
request the browser makes under that path is passed to the pod and the answer comes back. The grant is checked
again at least every minute: when the person's sign-in ends, or the grant is taken away, the port closes.
Opening a port in the browser needs a signed-in browser session.

**A pod's page must not share an origin with Launchway.** Set `workload_access.forward_origin`
(for example `https://pods.example.com`, with its own DNS name and certificate pointing at the same server)
and pages are served from that origin alone, which refuses everything else; this is required for use in
production. Without it, a pod's page is served on Launchway's own origin, **sandboxed** (an empty origin: it
cannot read the server's cookies or call its API), which means its own scripts and subresources cannot carry
the port's cookie: scripts and workers are refused unless the request is a top-level navigation, and only a
single self-contained page works. In both modes cookies, `Link`, `Refresh`, `Clear-Site-Data` and
`Service-Worker-Allowed` of the pod's answers are dropped, redirects stay inside the address, and request
bodies up to 1 MiB are carried. A page that links to absolute paths (`/app.js`) will not find them; use one
that links relatively. WebSockets are not carried; use `launchway port-forward` for those.

## Shell and debug container

```text
launchway exec RUN DEPLOYMENT --pod P [--container C] [--read-only] [--reason TEXT] [-- COMMAND...]
launchway exec RUN DEPLOYMENT --pod P --debug IMAGE [--container TARGET] [--reason TEXT]
```

The default command is `/bin/sh`. The exit code of the command is the command's. A **debug container** is an
ephemeral container added to the pod; it shares the target container's processes, runs with no extra
capabilities, without privilege escalation and **not as root** (the pod refuses an image that would;
`inspect.debug_as_root` allows it), and its input ends with the session (`stdinOnce`). It can use only an
image the Airfield lists in `inspect.debug_images`, and each must be **pinned by digest**
(`name@sha256:...`), so what runs beside a production container is the image that was reviewed.
Kubernetes cannot remove an ephemeral container: it stays in the pod's description, ended, until the pod is
replaced. Because it shares the target's processes, it can read the variables they were started with in `/proc/PID/environ`,
secrets passed as variables included: grant `access.debug` as you would read access to those
secrets.

## What this does not do

- It does not block commands inside a shell. Anything can be typed or scripted, so control is by identity,
  grant, recording and review, not by a list of forbidden words.
- It does not use the person's own identity in the cluster: the launch Station's rights apply. Grant the
  Station only what a shell may use it for.
- Network policy is not part of it. If the cluster does not enforce one, the shell can reach what the pod can.

## See also

[Server settings](../reference/server-config.md#access-to-running-workloads),
[Station settings](../reference/runner-config.md), [Helm values](../reference/helm-values.md),
[The command line](../reference/cli.md#launchway-pods-exec-and-port-forward),
[HTTP API](../reference/http-api.md).
