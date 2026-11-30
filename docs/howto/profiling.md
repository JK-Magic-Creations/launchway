# Profiling a server or a Runner

A profile says where a running process spends its time and its memory. Every server and every runner can
give one, on request, while it works. It is for the people who run or build Launchway: a profile describes the
process, and on a hosted service **these endpoints are for the installation's operator only and are never
offered to Organizations**, and never to a step.

> **Verified** with the server built from this branch, started the way `go run ./cmd/launchway server`
> starts it: a 5-second CPU profile and a heap profile fetched with `curl` and the profiling token, and read
> with `go tool pprof -top`; the real binary refusing every profile path on the API's address and on the
> metrics port. **Not measured yet:** what profiling costs a busy installation. The figures below say how each
> kind works, not what it costs in your installation; measure it with `launchway-load`, as in
> [Load testing](../development/load-testing.md), before you rely on a number.

## Where profiles are served, and why

Profiles are served on **a listener of their own**, not on the web UI's and API's address and **not on the metrics
port**. The metrics port binds every address of the pod by default and the pods of steps in the same cluster can
reach it, so it is the wrong place for something that describes the process's insides. The profiling
listener binds the **loopback address only**, `127.0.0.1:9103`: nothing outside the pod or host can open a
connection to it. You reach it from where you are, through a tunnel.

It has its **own token**, the profiling token, set in the environment variable `LAUNCHWAY_PROFILING_TOKEN`. It is not
the metrics token, and neither opens the other's routes: an installation that gave its monitoring system the metrics
token has not given it the right to take a CPU profile. With no profiling token, **every profile answers 403**, whatever
else is sent.

## What you need

- A profiling token: a Secret holding a long random string, named in the chart as `profiling.token.existingSecret`,
  or `LAUNCHWAY_PROFILING_TOKEN` in the process's environment.
- Access to the pod or host as an operator: `kubectl port-forward` rights on the cluster, or a shell on the host.
- Go installed on the machine where you read the profile (`go tool pprof`).

## Take a profile

On Kubernetes, open a tunnel to the pod (the loopback address inside it is reachable through a port-forward) and leave it running:

```sh
kubectl port-forward pod/launchway-0 9103:9103
```

On a host, run the commands on the host. Then, with `$TOKEN` the profiling token:

```sh
# Where the CPU time goes over 30 seconds
curl -fsS -H "Authorization: Bearer $TOKEN" "http://127.0.0.1:9103/debug/pprof/profile?seconds=30" -o cpu.pb.gz
go tool pprof -top cpu.pb.gz

# What holds memory now, and where it was allocated
curl -fsS -H "Authorization: Bearer $TOKEN" "http://127.0.0.1:9103/debug/pprof/heap" -o heap.pb.gz
go tool pprof -top -sample_index=inuse_space heap.pb.gz
```

For a picture in the browser: `go tool pprof -http=:8080 cpu.pb.gz`. The token goes in the `Authorization` header (the
word `Bearer` in any case); it is never read from the address, because addresses end up in logs. A runner is the same, on its
own `--profile-listen` address.

| Route | What it shows | Notes |
|---|---|---|
| `/debug/pprof/profile?seconds=N` | CPU time by function | Runs for N seconds (default 30) and answers when done |
| `/debug/pprof/heap` | Live memory by allocation site | Use `-sample_index=inuse_space` for what is held now, `alloc_space` for everything allocated |
| `/debug/pprof/allocs` | Allocations since the process started, by site | Finds code that allocates a lot, even when it frees it |
| `/debug/pprof/goroutine` | Every goroutine, grouped by where it waits | Finds leaks and stuck loops |
| `/debug/pprof/mutex` | Time spent waiting for contended locks | Empty unless `mutex_fraction` is set |
| `/debug/pprof/block` | Time spent blocked on channels, locks and waits | Empty unless `block_rate` is set |
| `/debug/pprof/trace?seconds=N` | A short execution trace | At most 30 seconds. Read it with `go tool trace trace.out` |
| `/debug/pprof/` | The list above | Plain text |

Profiles come in the binary format that `go tool pprof` reads. The text forms (`?debug=1`, `?debug=2`) are not
served, and neither are the process's command line or environment.

## Limits

- **Duration.** A CPU profile or trace may ask for at most `max_seconds` (default 60, never more than 300; a
  trace is held to 30). A longer request is **refused** with `400` and a message naming the limit; it is not
  shortened.
- **One at a time.** A CPU profile and a trace share one slot. A second request while one runs gets `409`
  and "a CPU profile or trace is already running". The slot is released the moment the client disconnects.
- **Worst-case hold of the slot.** The requested seconds plus 15 seconds, even by a client that connects and reads nothing:
  after that the connection's write deadline cuts the response and the slot is free. With the default limit, 75 seconds.
- **Snapshots are spaced.** Heap, allocs, goroutine, mutex and block each pause the whole process briefly (a goroutine
  snapshot most, in proportion to the number of goroutines). At most one is served every `min_interval_seconds` (default 5);
  a faster request gets `429` with a `Retry-After` header.
- **Token.** No profiling token configured: `403`. A missing or wrong token: `401`. The token is compared in constant
  time. Wrong tokens are logged as a warning with the client's address, never with the token: the first one at once,
  then at most one summary line a minute with a count.
- **Switched off:** the listener is not started, so nothing answers.
- **Never the public ports.** The address of the web UI and the API answers `404` to every `/debug/` path, the metrics
  port serves no profile route, and no profile route is registered anywhere else.

## What it costs

**Not measured yet.** What follows says what each kind does, so you can judge when to take one; it is not a measured overhead,
and no claim is made that profiling is cheap for your installation.

Between requests nothing profiles. A CPU profile samples the process while it runs, on the order of 100 times a second. A heap
or allocs profile reads counters the Go runtime keeps anyway. A goroutine profile stops the process briefly, longer with more
goroutines. An execution trace is the heaviest: expect a visible slowdown and megabytes a second, so keep it short.

Mutex and block profiling cost run time **all the time they are on**, which is why they are off until you set a rate (and are only
switched on when a profiling token is set):

| Setting | Meaning | A conservative start |
|---|---|---|
| `observability.profiling.mutex_fraction` | Sample 1 in this many contended lock events | `100` |
| `observability.profiling.block_rate` | Sample one blocking event per this many nanoseconds blocked | `10000` (10 microseconds) |

Set them for a session of measuring and unset them afterwards. A rate high enough to change the numbers it is meant to
explain is the wrong rate.

## Settings

On a server, in the configuration file (see [Server configuration](../reference/server-config.md#observability)):

```yaml
observability:
  profiling:
    enabled: true
    listen: 127.0.0.1:9103   # loopback; any other address needs a token or the server refuses to start
    max_seconds: 60
    min_interval_seconds: 5
    mutex_fraction: 0
    block_rate: 0
```

The same settings are the environment variables `LAUNCHWAY_PROFILING_ENABLED`, `LAUNCHWAY_PROFILING_LISTEN`,
`LAUNCHWAY_PROFILING_MAX_SECONDS`, `LAUNCHWAY_PROFILING_MIN_INTERVAL_SECONDS`, `LAUNCHWAY_PROFILING_MUTEX_FRACTION` and
`LAUNCHWAY_PROFILING_BLOCK_RATE`, which is how a runner is set (it also has `--profile-listen`). The profiling token and the metrics token should differ; the process logs a warning at start if they are the same. A key in the server's file wins
over its variable. **A bad value stops the server and the runner from starting**, with a message naming the setting or the variable. With
the Helm charts, the values are `profiling.*` (see the [Helm values reference](../reference/helm-values.md#profiling)), and the token
comes from a Secret:

```yaml
profiling:
  token:
    existingSecret: launchway-profiling   # a Secret with a long random token
```

Switching profiling off (`profiling.enabled: false`) starts no listener. It does not depend on the metrics being on or off.

### Who else can reach a Runner's loopback

A step run by the host executor, and a container started on the host network, share the Runner's loopback address, so they
can open a connection to the profiling listener. They still need the profiling token, which a step running as the same user
could read from the Runner's environment, as is already true of the Runner's own token. Run untrusted steps in the isolated
executors (container or Kubernetes with their own network), not on the host.

### Changing the address

The chart adds no Service, no container port and no network policy rule for profiling, because the default address is only
reachable from inside the pod. `profiling.listen` lets you bind another address. **Do that only if you know what you are doing:**
that address becomes reachable from wherever it is reachable, including step pods in the same cluster unless a network policy
you wrote stops them. A non-loopback address with no profiling token is refused at start ("not a loopback address"), and the chart refuses to render it. A token of only blanks counts as none, and "localhost" is trusted only after the address it bound is checked. Even with a
token, prefer a port-forward.

## Who asked

On a server, every profile that is requested is written to the audit log as two entries, because the log is append-only:
`profile.start`, written **before** the profile begins (so a crash in the middle is still recorded), and `profile.end`, saying
what happened: `completed`, `client went away` or `failed: <reason>`. The entries name the profile, the duration, the client's
address (through a port-forward, the forwarder's) and the profiling listener it came in through. The token has no person behind
it, so the user is "profiling token". A request that is refused (a wrong token, too long, too soon, another profile running) leaves no
entry that reads as a profile taken.

A `profile.start` with no `profile.end` after it means the process died while the profile ran, or the end entry could
not be written. The end is written on every way out, a panic included.

**The server fails closed.** If the audit entry cannot be written, the profile is refused with `503` and a message saying so. A
**runner has no audit log**, so it writes the same facts to its own log only, and takes the profile even if nothing records it
elsewhere.

## What a profile does and does not reveal

A profile holds **function names, file paths of the Launchway source, counts and times**. A heap profile shows where memory was
allocated and how much, **not what it contains**: no variable, string, key or request body is in it. No heap
**dump** is offered, because a dump holds memory contents, secrets included.

An **execution trace** records what the scheduler did for as long as it ran: when goroutines started, ran and blocked, garbage
collections, system calls, with the function names of each. It holds no values either, but it shows how the process behaves
under real load in detail, and it would carry the names of tracing spans if spans were ever emitted in the process. Goroutine
profiles and traces can carry profiler labels (gRPC, for example, puts method names in them). Nothing in Launchway puts a
Repository name, branch, person or run id into a label, as it puts none into a metric label.

What a profile does reveal is how the process is built and what it is busy with. That is why profiles have a loopback listener, a
token of their own, and an audit entry for each one.

## Troubleshooting

| You see | Means |
|---|---|
| Connection refused | You are not on the loopback address of the pod or host: open a port-forward, or check `profiling.enabled` |
| `403` "no profiling token is configured" | Set `LAUNCHWAY_PROFILING_TOKEN` (the chart's `profiling.token.existingSecret`). The metrics token does not work here |
| `401` | The token is missing or wrong |
| `404` | You asked the API's address or the metrics port instead of the profiling address |
| `400` "seconds is at most N" | Ask for less, or raise `max_seconds` |
| `409` | Another CPU profile or trace is running; wait for it |
| `429` | A snapshot was taken less than `min_interval_seconds` ago; the `Retry-After` header says how long |
| `503` "the audit log could not record this request" | The server could not write the audit entry, so it took no profile |
| An empty mutex or block profile | `mutex_fraction` or `block_rate` is not set |

## What next

- [Metrics and traces](metrics-and-traces.md)
- [Monitor Launchway](monitoring.md)
- [Load testing](../development/load-testing.md)
