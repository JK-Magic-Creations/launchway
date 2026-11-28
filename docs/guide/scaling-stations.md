# Scaling Stations

Stations run the steps of your Sorties. When many pipelines start at once, steps wait in the holding
pattern until a Station is free. This page shows how to make the number of Stations follow the work, so a
burst is picked up quickly and the idle cost goes away afterwards. It is for operators of a Kubernetes
install.

Nothing here is on by default. Turn on one of the options below; never more than one for the same Stations,
because only one thing may set their replica count.

## The formula

Both queue-driven options use the same idea: enough Stations for every step that is running and every step that
is waiting, at the number of steps a Station takes at once (its concurrency).

```text
wanted = ceil((running steps + waiting steps) / concurrency)      (never below the busy Stations,
                                                                    kept between the minimum and the maximum)
```

A step does not count as waiting while it is a retry that is not due yet, or while its Sortie is held by a live
Station: only that Station takes it. A step that no pool was asked for counts for one pool, the first by name
of those that serve its Flight and event. The `launchway_queue_depth` metric that the event-driven option reads is
counted the same way.

Scaling up is immediate. Scaling down is slower on purpose: Stations are removed only after the pool has
needed fewer of them for a whole stable window (five minutes by default), and never below the number of Stations that
are busy.

### Scaling in never cuts a step off

Two things keep a step from being lost when a Station is removed:

- **Idle pods go first.** When something scales the Stations, each Station marks its own pod with
  `controller.kubernetes.io/pod-deletion-cost`: high while it holds a step, low when it is idle. The Deployment
  removes the lowest cost first, so a busy Station is chosen only when every Station is busy. For this the chart gives
  the Station pod its name through the downward API and a Role with the `patch` verb on pods in the release
  namespace (only when a scaler is on).
- **A stopping Station finishes its work.** On SIGTERM a Station takes no new step, but running steps carry on, with
  heartbeats and logs, until they finish or until `runner.terminationGracePeriodSeconds` less 30 seconds has passed
  (the default is 3600). Only then are the rest stopped and handed back to run again. A rolling update therefore
  waits for busy Stations as long.

## Choose an option

| | A: an event-driven autoscaler (connect) | B: the built-in pool autoscaler |
|---|---|---|
| Needs | An event-driven autoscaler installed in the cluster, and a Prometheus that scrapes the servers | Nothing besides Kubernetes |
| Reads | `launchway_queue_depth` and `launchway_leases_active` from Prometheus | The engine's own count of waiting steps and busy Stations |
| Scale to zero | Yes, with `minReplicas: 0` | Yes, with `minReplicas: 0` |
| Other workloads | Anything the autoscaler can scale | A Deployment or StatefulSet you name, in one namespace |
| Pick it when | You already run the autoscaler and Prometheus and want one scaling system | You want it to work out of the box |

If you already run an HPA setup of your own, the older `runner.autoscaling` still works (CPU, or your own
metrics through `extraMetrics`). Use it when that is what your platform standardizes on.

## Option B: the built-in pool autoscaler

The server looks at every configured Station pool every 15 seconds. For each pool it reads how many steps
wait and how many Stations hold a step, applies the formula, and sets the replica count of the Deployment or
StatefulSet that runs the pool's Stations. It uses the Kubernetes scale subresource and nothing else.

Turn it on in the chart:

```yaml
runner:
  terminationGracePeriodSeconds: 600
  stationScaling:
    enabled: true
    minReplicas: 2
    maxReplicas: 40
```

The chart then writes `station_scaling` into the server's file, gives the server pods their service account
token (they have none otherwise), and creates the Role described below. Pools other than the chart's own
are listed in `runner.stationScaling.extraPools`:

```yaml
runner:
  stationScaling:
    enabled: true
    extraPools:
      - { name: big, kind: StatefulSet, target: big-stations, minReplicas: 0, maxReplicas: 4 }
```

Without the chart, set the same in the server's file; see [the server configuration](../reference/server-config.md#station-scaling).

### The rules

- The target is busy plus waiting, never more than the maximum and never less than the minimum.
- Up is immediate.
- Down follows the largest wanted count of the stable window, and never goes below the busy Stations. A
  server that has just started counts the replicas it finds as the start of the window, so a restart never
  removes Stations at once.
- A waiting step counts for the one pool that serves it (see the formula), so a pool grows only for steps it can
  take.

### Several servers

Every server runs the loop and keeps its own window, so each reports the same status. Only one of them changes
the replica count: the holder of a PostgreSQL advisory lock taken on a connection of its own. If that server
stops, the lock goes with its connection and another server takes over with its window already full, so
the hand-over never scales down early. With the single-server SQLite database there is one server, which
always leads. The lock belongs to a database session, so the servers must connect to PostgreSQL directly or through
a connection proxy in session mode; a transaction-mode proxy (such as PgBouncer's default) gives the connection away and the
lock with it, and then more than one server may believe it leads.

### What it needs: access

The server needs `get` and `update` on the scale subresource of exactly the workloads you name, in one
namespace, and nothing else. The chart creates this Role and binds it to the server's service account:

```yaml
rules:
  - apiGroups: ["apps"]
    resources: ["deployments/scale"]
    resourceNames: ["launchway-runner"]
    verbs: ["get", "update"]
  - apiGroups: ["apps"]
    resources: ["statefulsets/scale"]
    resourceNames: ["big-stations"]
    verbs: ["get", "update"]
```

If you set `networkPolicy.enabled`, the chart also lets the servers reach the Kubernetes API on the ports in
`networkPolicy.runner.kubernetesAPI`. If you turn the autoscaler on without the chart, create the Role
yourself, run the server with a service account token, and set `station_scaling.namespace`.

### Turning it off, and removing a pool

Turning scaling off makes the chart write `replicas` on the Stations' Deployment again, from `runner.replicas`. The
count drops to that number at once and steps in flight are handed back. Before you turn it off, set `runner.replicas`
to the current count, then lower it later. A pool you remove from `extraPools` is simply left alone: the workload keeps
the last count the autoscaler set, and you scale it yourself from then on.

### Seeing what it does

The pools listing (`GET /api/v1/runner-pools`) gives each pool a `scaling` object:

```json
{ "pool": "default", "target": "launchway-runner", "kind": "Deployment", "min": 2, "max": 40,
  "current": 12, "desired": 12, "queued": 4, "busy": 8,
  "reason": "steady", "leader": true, "updated_at": "2026-11-26T10:00:00Z" }
```

`reason` says in a sentence why the count is what it is, for example `scaling up: 8 busy and 4 waiting need 12
Stations` or `holding 12 Stations: the last stable window needed up to 12`. `error` is set when Kubernetes
refused a read or a change; nothing is changed while it is, and the server logs a warning about it at most every
five minutes.

The metrics page lists `launchway_station_pool_desired_replicas`, `launchway_station_pool_replicas` and
`launchway_station_pool_scalings_total{direction}`, by pool.

## Option A: connect an event-driven autoscaler

If your cluster runs an event-driven autoscaler and a Prometheus that scrapes the servers
([Metrics and traces](../howto/metrics-and-traces.md)), the chart can create its ScaledObject for the Stations,
in the server chart and in the chart for remote Stations (`launchway-runner`):

```yaml
runner:
  queueScaling:
    keda:
      enabled: true
      pool: default
      minReplicas: 2
      maxReplicas: 40
      prometheus:
        serverAddress: http://prometheus.monitoring.svc:9090
```

The default query is the waiting steps plus the running steps of the pool:

```text
(sum(launchway_queue_depth{pool="default"}) or vector(0)) + (sum(launchway_leases_active{pool="default"}) or vector(0))
```

It is divided by `threshold`, which is the Stations' concurrency unless you set it, so a Station that takes two
steps at a time is counted once for every two steps. Scale-up has no delay; scale-down waits for the
`behavior.scaleDown.stabilizationWindowSeconds` (300 by default). `cooldownPeriod` matters only when the minimum
is 0. Set `prometheus.query` for a different signal, and `prometheus.authenticationRef` if your Prometheus needs
a credential.

The chart does not install the autoscaler, and it does not give it rights: that is part of installing it.

## The recommended install

`deploy/helm/launchway/examples/scaling.yaml` is a values file for the recommended Kubernetes install: the
servers scale on CPU with an HPA, and the Stations scale with the built-in pool autoscaler. It is an example,
not a default: the chart's values leave every kind of scaling off, so an upgrade changes nothing until you
choose.

```sh
helm upgrade --install launchway deploy/helm/launchway -n launchway \
  -f deploy/helm/launchway/examples/scaling.yaml
```

Before you rely on it, check the numbers. A Station that holds a step cannot be removed, so the
pool never shrinks below the work that is running; and `maxReplicas` bounds how much a burst can ask of your
nodes. Set it to what the cluster can place.
