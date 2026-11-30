# Profiling a server or a Runner

A profile says where a running process spends its time and its memory. Every server and every runner can
give one, on request, while it works. It is for operators and for people building Launchway: a profile
describes the process, and an Organization's members never see one.

> **Verified** with the server built from this branch, started the way `go run ./cmd/launchway server`
> starts it: a 5-second CPU profile and a heap profile fetched with `curl` and a token, and read with
> `go tool pprof -top`. **Not verified:** the cost figures for a busy installation (measure them with
> `launchway-load`, as in [Load testing](../development/load-testing.md)).

## What you need

- A metrics token. Profiles are served on the metrics port, behind the same bearer token as `/metrics`, and
  they are **refused until a token is set**. See [Metrics and traces](metrics-and-traces.md#scrape-the-metrics).
- Network access to that port. With the Helm chart this is `metrics.port` (default `9102`), reachable only by
  the pods `networkPolicy.metrics.from` names. From your laptop, use `kubectl port-forward`.
- Go installed on the machine where you read the profile (`go tool pprof`).

## Take a profile

Replace `$ADDR` with the metrics address (such as `127.0.0.1:9102`) and `$TOKEN` with the token.

```sh
# Where the CPU time goes over 30 seconds
curl -fsS -H "Authorization: Bearer $TOKEN" "http://$ADDR/debug/pprof/profile?seconds=30" -o cpu.pb.gz
go tool pprof -top cpu.pb.gz

# What holds memory now, and where it was allocated
curl -fsS -H "Authorization: Bearer $TOKEN" "http://$ADDR/debug/pprof/heap" -o heap.pb.gz
go tool pprof -top -sample_index=inuse_space heap.pb.gz
```

For a picture in the browser: `go tool pprof -http=:8080 cpu.pb.gz`.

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
  and "a CPU profile or trace is already running". Heap, allocs, goroutine, mutex and block are snapshots and
  do not take the slot.
- **Token.** No token configured: `403`. A missing or wrong token: `401`. The token is compared in constant time.
- **Switched off:** every route answers `404`.
- **Never the public port.** The address of the web UI and the API answers `404` to every `/debug/` path, and no
  profile route is registered on it.

## What it costs

While no one asks, a profile costs nothing: nothing runs between requests. A CPU profile samples the process
100 times a second, which is a few percent of one core while it runs. A heap or allocs profile reads
counters the Go runtime keeps anyway. A goroutine profile stops the world briefly in proportion to the number
of goroutines. An execution trace is the heaviest: expect a visible slowdown and megabytes a second, so keep it short.

Mutex and block profiling cost run time **all the time they are on**, which is why they are off until you set a rate:

| Setting | Meaning | A conservative start |
|---|---|---|
| `observability.profiling.mutex_fraction` | Sample 1 in this many contended lock events | `100` |
| `observability.profiling.block_rate` | Sample one blocking event per this many nanoseconds blocked | `10000` (10 microseconds) |

Set them for a session of measuring and unset them afterwards. A rate low enough to change the numbers it is meant to explain is
the wrong rate.

## Switch it off, or change it

On a server, in the configuration file (see [Server configuration](../reference/server-config.md#observability)):

```yaml
observability:
  profiling:
    enabled: false          # every profile route answers 404
    max_seconds: 30
    mutex_fraction: 100
    block_rate: 10000
```

The same settings are the environment variables `LAUNCHWAY_PROFILING_ENABLED`, `LAUNCHWAY_PROFILING_MAX_SECONDS`,
`LAUNCHWAY_PROFILING_MUTEX_FRACTION` and `LAUNCHWAY_PROFILING_BLOCK_RATE`, which is how a runner is set (a runner
has no configuration file for this). A key in the server's file wins over its variable. With the Helm charts:

```yaml
metrics:
  profiling:
    enabled: false
```

The `launchway` chart documents `metrics.profiling.*` in the [Helm values reference](../reference/helm-values.md#metrics); the `launchway-runner` chart has the same four values under `metrics.profiling`. Turning metrics off turns profiles off with them,
because they share the listener.

## Who asked

Every profile that is taken is written down. A server writes an audit-log entry, action `profile.take`, with the
profile as its target, the client's address, and the duration in its detail, and a line in its log. A runner has
no audit log: it writes the same facts to its own log. The metrics token has no person behind it, so the entry
names it as "metrics token"; the address says where the request came from. A request with a wrong token is
not taken but is logged as a warning with its address. See [Events and audit log](../reference/events.md).

## What a profile does and does not reveal

A profile holds **function names, file paths of the Launchway source, counts and times**. A heap profile shows where memory was
allocated and how much, **not what it contains**: no variable, string, key or request body is in it. No heap
**dump** is offered, because a dump holds memory contents, secrets included.

What a profile does reveal is how the process is built and what it is busy with: which code paths run, how long
they take, and, in a goroutine profile, how many goroutines wait where. That is why profiles need the token and
are meant for operators. Launchway puts no Repository name, branch, person or run id into a profile, as it puts none into a
metric label.

## Troubleshooting

| You see | Means |
|---|---|
| `403` "no metrics token is configured" | Set the token: `metrics.token.existingSecret` in the chart, or `LAUNCHWAY_METRICS_TOKEN` |
| `401` | The token is missing or wrong |
| `404` | Profiling is switched off, or you asked the API's address instead of the metrics address |
| `400` "seconds is at most N" | Ask for less, or raise `max_seconds` |
| `409` | Another CPU profile or trace is running; wait for it |
| An empty mutex or block profile | `mutex_fraction` or `block_rate` is not set |

## What next

- [Metrics and traces](metrics-and-traces.md)
- [Monitor Launchway](monitoring.md)
- [Load testing](../development/load-testing.md)
