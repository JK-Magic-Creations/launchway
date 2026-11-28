# Load testing

Status: the harness is built (stage 0 of design doc 77, "measure before building"). Nothing in the server has been tuned for what it shows.

The harness is `test/load`, with the command `test/load/cmd/launchway-load`. It drives a running server with many fake Stations and a stream of Sorties, and measures what the server does with them. It changes nothing in the server and uses only the API and the Station protocol.

## The bar

The proposed targets, which the harness exists to check:

- 500 Sorties running at once on the recommended Kubernetes install.
- Push to first step under 10 seconds at p95 when Stations are free.
- A million Stations is the design size. The harness cannot reach it on one machine; it shows how the cost grows with the number of Stations, so that the curve can be read.

The design note predicts what breaks first: Flight recorder output stored as one row per line, cache and Cargo bytes streamed through the server, and the Station long-poll fan-in. The first and the third are measured here; Cargo and cache traffic is not made yet (see "What it does not do").

## What it does

A fake Station enrols with a join token the harness makes through the API, gets access tokens by signing assertions with its own key, and then does what a real Station does for a step: it long-polls `lease`, calls `start`, heartbeats every beat the server asks for, sends log lines in batches every 150 ms with the line offset, and calls `finish` with the outcome succeeded. It runs nothing: a step lasts a set time and writes a set number of lines a second. It uses `internal/runner`'s client, so its calls are the real ones.

Sorties are started through the API (`POST /api/v1/projects/{name}/runs`) on a Flight whose pipeline has a chain of steps. Starting through the API measures the server's start path; a push also waits for the poll or the webhook, which the harness does not measure.

The server adds steps of its own to every Sortie (the standing checks), so a Sortie of three steps is leased as five. The report counts what was really leased.

## Scenarios

| Scenario | What it makes | Measures |
|---|---|---|
| `idle-stations` | N Stations and no work, for a time | The cost of polling alone: lease calls a second, server CPU and memory with nothing to do |
| `burst` | M Sorties at once | Start rate, push to first step, wait in the Holding pattern when Stations run out |
| `log-heavy` | Steps that write many lines a second | Flight recorder intake: lines a second accepted, batch latency, database cost |
| `steady` | A rate of Sorties for a time | Whether the server holds a rate over minutes |

Every number of a scenario is a flag (`--stations`, `--runs`, `--steps`, `--rate`, `--lines`, `--step-duration`, `--duration`, `--poll-wait`, `--timeout`, and `--images` and `--warm-every`, which make steps use several images and make each Station ask which images to keep ready, as a Station with `warm.images` on does) that replaces the scenario's own value. The defaults are small.

## Running it on this machine

```sh
make load-local
```

This builds the server and the harness, starts a throwaway server on SQLite in a temporary directory, runs 50 Stations and 100 Sorties of 3 steps with 20 lines a second per step (a minute or less), prints the summary and writes `report.json` and `summary.txt` to a new temporary directory, or to `LOAD_OUT` if set. If `LAUNCHWAY_TEST_POSTGRES` is set in the shell (see `make test-postgres`), the server uses that database instead; give it an empty one.

To run a different scenario by hand:

```sh
go build -o /tmp/launchway ./cmd/launchway
go run ./test/load/cmd/launchway-load --scenario log-heavy --spawn /tmp/launchway --stations 50 --runs 20 --lines 200 --out /tmp/load-out
```

Keep local runs small. A run with hundreds of Stations on a laptop measures the laptop, because the Stations, the harness and the server share its cores. Check the free memory first.

## Running it against a dev installation on Kubernetes

Do this only on a development installation that its owner has agreed to load: the harness starts real Sorties and writes real Flight recorder rows. Nothing here is applied by the repository.

1. Make a Flight for the test, whose pipeline is the chain of steps `step1` to `stepK` (`launchway-load` prints nothing of it; the file is made by `Scenario.Pipeline`, and a pipeline of any `image` and `run` with that chain works). Give it a repository the server can reach.
2. Make an API token of an administrator or of a service account that may start Sorties on the Flight and make join tokens (Settings, Tokens).
3. Turn the metrics endpoint on if it is not (`observability.metrics`), and make it reachable from where the harness runs, for example with `kubectl port-forward` to the server's metrics port. Without it the report has no server side.
4. Build the harness into an image: `CGO_ENABLED=0 go build -o launchway-load ./test/load/cmd/launchway-load` and copy the binary into a small image your cluster can pull.
5. Run it in the cluster, close to the server, so that the numbers are the server's and not the network's. A Job:

```yaml
apiVersion: batch/v1
kind: Job
metadata:
  name: launchway-load
  namespace: launchway-load
spec:
  backoffLimit: 0
  ttlSecondsAfterFinished: 86400
  template:
    spec:
      restartPolicy: Never
      containers:
        - name: load
          image: registry.example.com/launchway-load:dev
          args:
            - --scenario=burst
            - --server=http://launchway.launchway.svc:8080
            - --project=load-test
            - --stations=200
            - --runs=500
            - --steps=3
            - --lines=20
            - --metrics-url=http://launchway-metrics.launchway.svc:9102/metrics
            - --out=/out
          env:
            - name: LAUNCHWAY_LOAD_TOKEN
              valueFrom: { secretKeyRef: { name: launchway-load, key: api-token } }
          volumeMounts: [{ name: out, mountPath: /out }]
          resources:
            requests: { cpu: "2", memory: 1Gi }
            limits: { memory: 2Gi }
      volumes:
        - name: out
          emptyDir: {}
```

The report is in the Job's log (the summary is printed) and in `/out`; use `kubectl logs` and `kubectl cp`, or send `report.json` to storage you have. A Job of this kind does not belong in the server's Helm chart, because it is a test and not part of an installation; keep it with the dev cluster's own manifests.

6. Raise the numbers in steps (50, 200, 500 Stations; 100, 500 Sorties) and keep each report. Watch the server's own dashboards in the same window.

A hosted installation is measured the same way, with the owner's agreement and a test Squadron of its own.

## What the numbers mean

- **Start to first step leased**: from the harness sending the request that starts a Sortie to a Station leasing the first of its steps. It includes the start request itself, the time waiting for a Station, and the lease. This is the number the "under 10 seconds at p95" target is about, but only when Stations are free: when there are more Sorties than Stations it measures the Holding pattern, which is capacity and not speed. Use at least as many Stations as Sorties to measure the server, and fewer to measure the wait.
- **Wait of later steps**: from a step finishing to the next step of the same Sortie being leased. With free Stations it is the server's hand-over time; with none it is the wait for one.
- **Lease calls**: how often Stations ask. The long-poll routes show a count but no latency, because their latency is the wait they were asked to make.
- **Log lines accepted, and batch latency**: what the server took of the Flight recorder, and how long one batch call took.
- **HTTP requests and errors**: every request of the harness, by route. A 410 (lease lost) and a 409 (log gap) are answers the protocol expects and are not errors; anything else from 400, and any failed connection, is.
- **Server**: from the metrics endpoint, as the change between the start and the end of the test, and the peaks of the gauges. `db statements per step` is every database statement the server made, divided by the steps finished: it is the best single measure of how much work one step costs the server. The server's statement counts do not include the log line inserts, which are made inside a transaction that the counter does not time; use the lines accepted and the batch latency for those.
- **Server process**: CPU and memory of the server process, read from `/proc`, when the harness started the server itself or is given `--server-pid`.

## What it does not do

- It does not push to a Git host or receive a webhook; Sorties are started through the API.
- It does not move cache or Cargo bytes, so the second predicted bottleneck is not measured yet. It needs a step kind that uploads, and is the next addition.
- A fake Station has one lease loop. A launch Station also polls `deploy/watch`, `deploy/commands` and `deploy/inspect`; those routes are in the protocol but are not made.
- On one machine the harness and the server compete for cores. Read CPU figures of a local run as an upper bound of what the server needs.

## Results

### The lease wake-up, 26 November 2026

Machine: a laptop, SQLite, the server and the harness on the same cores, so read CPU as an upper bound. Scenario: `burst`, 40 Sorties of 3 steps, 1 s steps, no log lines, 1 Sortie per free Station at best (`--runs 40 --steps 3 --lines 0 --step-duration 1s`). The server adds two standing-check steps to each Sortie.

Before, every step entering the Holding pattern (queue) woke every waiting Station, and each ran the lease queries again. After, a step entering the Holding pattern wakes only as many Stations as there are new steps, only those that may take them (the holder of a held run, otherwise the longest-waiting Station of a kind that the pool, labels and accept rules allow); a woken Station that finds nothing passes the wake on three times at most; and a sweep every two seconds wakes one Station of each kind, which covers work waiting on another server and holders that have gone.

| Stations | Statements per step (before / after) | Server CPU, % of one core (before / after) | Start to first step p50 (before / after) | p95 (before / after) | p99 (before / after) |
|---|---|---|---|---|---|
| 25 | 120 / 108 | 75 / 85 | 550 ms / 486 ms | 3382 ms / 3364 ms | 3443 ms / 3416 ms |
| 50 | 172 / 102 | 181 / 133 | 767 ms / 484 ms | 1331 ms / 893 ms | 1377 ms / 925 ms |
| 200 | 398 / 108 | 403 / 156 | 1702 ms / 436 ms | 2972 ms / 884 ms | 3081 ms / 916 ms |

The "after" column is the final version: the sweep prefers idle Stations and passes its wake on, wakes go to idle Stations first, and a wake lost with a disconnected client is passed on. The statements per step are flat (the sweep adds a constant few), and the CPU figures are noisier than the rest because the laptop was shared with other work during these Sorties (run). The database cost of a step does not grow with the number of Stations. At 25 Stations the p95 is the wait for a free Station (40 Sorties of five steps on 25 Stations), not the server. Single runs, not averages; the shape is what counts.
