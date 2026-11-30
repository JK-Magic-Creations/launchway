# Running several servers

> **Changing.** Today a server with no database setting still keeps its data in an embedded SQLite file. PostgreSQL is becoming the only supported database, and installation by a Helm chart on a Kubernetes cluster is becoming the only install, so this mode is being replaced. See [Changed direction](../public/roadmap.html#h-direction) on the roadmap. Kubernetes is where the server is installed; a Runner never needs it, and still runs on a laptop or any machine and connects out to the server.

How several Launchway servers share one database, and how the Helm chart runs them.

## One database, several servers

Point every server at the same PostgreSQL database and put them behind a load balancer:

```yaml
# launchway.yaml
listen: 0.0.0.0:8080
database: postgres://launchway:...@db.internal:5432/launchway
auth:
  mode: oidc   # see Sign-in and access
  # ...
```

`LAUNCHWAY_DATABASE` overrides the file. Each server exposes `/healthz` (the process is up) and
`/readyz` (the database answers, and the server is not shutting down). A starting server waits up
to `database_wait` (default `60s`) for the database. On SIGTERM a server reports not ready at
once, keeps serving for `server.drain_delay` (default `0s`) so that load balancers checking
`/readyz` move away, and then gives requests in progress up to 15 seconds. Runners may connect to
any server. With no `database` setting a
single server keeps its data in an embedded SQLite file, which suits development and small
installs. Sessions, API tokens and sign-ins in progress are kept in the database too, so a browser
or script may be sent to any server.

### Several pipelines in one repository

A repository may hold several pipelines (`.launchway/pipelines/`), and one push may start a run of each. With
PostgreSQL this mode is on only while no connection of the database role may belong to a server that does not support
it. Each server names its connections `launchway-s<schema>` (schema 70 or newer is fine). These connections turn the
mode off while they are connected, and pushes then start only the default pipeline, as before:

- a connection with no name, or named just `launchway` (a server of an older release);
- a connection named `launchway-s<N>` with N below 70;
- a connection with any other name, except these well-known tools, which are allowed: `psql`, `pg_dump`, `pg_dumpall`,
  `pg_restore`, `pg_basebackup` and `launchway-test`. A monitoring agent or another program that shares the role
  and sets its own name turns the mode off, so give it its own role or have it name itself one of the allowed names.

The servers must connect directly: a connection pool in transaction mode hides the connection's name, and the mode
stays off. To see why it is off, read the server's log (it names the connections once, when the answer changes) or
`GET /api/v1/info`, whose `several_pipelines` field lists `blocked_by` the names of the connections (an empty name is
shown as `(no name)`); the field is absent while the mode is on. Giving the servers their own database role keeps other
sessions out of the question altogether.

## Riding through a short database outage

A failover, a restart of the database or a network break must not lose work. The server retries
database errors that pass by themselves (connection refused or reset, a failover in progress, a
read-only standby after a promotion, serialization failures, deadlocks, too many connections) with
growing pauses, in one place in its store layer, for up to `resilience.stall_budget` (default
`120s`). A request that outlives the budget is answered `503` with `Retry-After`, never `500`.
Errors that would fail again (a constraint, a syntax error, a missing row) are not retried, and a
statement that was cut off in the middle is never repeated unless repeating it is safe.

Every write a runner makes is safe to repeat: log batches carry their position and the server keeps
what it has, the end of a step is applied once, and other writes carry an `Idempotency-Key`. While
the server cannot be reached a runner keeps executing the step and keeps its logs and its result on
its own disk (`spool` in the runner's settings), then delivers them in order; the step's log shows
"The server could not be reached from 14:02:10 to 14:03:40; nothing was lost." After an outage
the server gives running steps a fresh lease, as after a restart, and judges leases on the
database's clock. When the connection that hears from other servers is back, the server also
re-reads the configuration; the revision poll remains the guarantee, so nothing depends on a
notification arriving. `/readyz` reports `read_only` for a database that answers but cannot be
written, and `launchway doctor database` says whether the installation would survive losing its
database.

## Run it on Kubernetes

Runners that serve several customers from the same nodes should read [Fast start](fast-start.md#shared-nodes)
before turning on image or pod warming.

`make image` builds a container image, and the Helm chart in `deploy/helm/launchway` runs
several servers against your PostgreSQL database, with runners that execute steps in pods in a
namespace of your choice:

```sh
helm install launchway deploy/helm/launchway -n launchway --create-namespace \
  --set externalURL=https://launchway.example.com --set database.existingSecret=launchway-database
```

See [deploy/README.md](https://github.com/JK-Magic-Creations/launchway/blob/main/deploy/README.md) for the required values, a high-availability example,
upgrades, and security notes.
