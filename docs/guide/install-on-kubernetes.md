---
title: "Install on Kubernetes"
level: how-to
status: in-development
branch: ch1
question: "How do I install the server, its Git role and a Station on a Kubernetes cluster with the Helm chart?"
---

# Install on Kubernetes

**Question.** How do I install the server, its Git role and a Station on a Kubernetes cluster with the Helm chart?

**Up:** [Guides](index.md) · [Run the server](../reference/run-the-server.md) · [Run a Station](run-a-station.md)

The chart is `deploy/chart`. It installs the server (the programming interface and the web application), optionally the Git role, the migrations, the traffic rules, and optionally a **Station**. The Station is a chart of its own, `deploy/chart/charts/station`: it installs with the server, or alone on the machines and clusters the work runs on.

The chart makes no secret and takes none as a value. Every address, key and token is a reference to a Secret you made. Every image is named by its digest, and the chart refuses to render an image that is not.

## What is built and what is planned

| Part | State | What it means for the install |
|---|---|---|
| Server on Kubernetes (API, web application, probes, drain) | Built | `deploy/chart/templates/server.yaml` |
| Four database logins, migrate hook as the owner login | Built | The owner's address is mounted by the migrate Job alone |
| Git transport on its own listener | Built, with a limit | Anonymous clone and fetch work. Authenticated Git over a proxy that ends TLS is planned: the listener refuses Basic credentials on a request that did not arrive over TLS |
| SSH for Git | Planned | The values render the Service port map (22 to 2222) when `git.ssh.enabled` is true, and nothing listens behind it |
| Station: join, run, key rotation | Built | `station join` and `station run` |
| Station secret stores and ceiling (`--secret-stores`, `--ceiling`) | In development on a branch | Rendered when `station.secretStores.enabled` is true; a Station built before they land refuses the flags |
| Station Kubernetes executor | Built as a package, not started by `station run` | The Role it needs renders when `station.executor.kubernetes.enabled` is true |
| First Owner token from a host command | Planned | Operators sign in with a passkey until it exists |
| `/metrics`, backup and restore jobs, support bundle | Planned | The chart has no resources for them |
| Station image | No definition in the repository yet | Its digest is a required value |

## Before you start

- Kubernetes 1.30 or newer, and Helm 3.
- PostgreSQL 17 with an administrator who can make four logins.
- The server image from `deploy/images/server/Containerfile` (`make server-image`), pushed to your registry, and its digest.
- For the Git role: an image that holds the server program and a Git program 2.55.1 or newer. The server image holds no Git program, so the Git role takes an image of its own (`images.git`).
- For more than one server pod: a blob store every pod sees, either an S3-compatible bucket or a ReadWriteMany volume.
- A network plugin that enforces network policies, and the addresses of the database, of your ingress controller or gateway, and of the object store if you use one.

## Steps

1. Make the four logins (`lw_owner`, `lw_app`, `lw_read`, `lw_erase`, or names of your own) and run the scripts the server prints, as the database's administrator, once, before the first install. They need no database to be printed:

   ```sh
   docker run --rm registry.example.com/launchway/server@sha256:<digest> database-script \
     -owner-login lw_owner -app-login lw_app -read-login lw_read -erase-login lw_erase > setup.sql
   ```

   The scripts are described on [Run the server](../reference/run-the-server.md#steps).

2. Make the Secrets the chart names. Each holds one or more files you wrote; the chart reads only the keys it is told. The owner's address goes in a Secret that no other part of the chart names:

   ```sh
   kubectl -n launchway create secret generic launchway-owner --from-file=database-url=./owner-url
   kubectl -n launchway create secret generic launchway-app --from-file=database-url=./app-url
   kubectl -n launchway create secret generic launchway-erase --from-file=database-url=./erase-url
   kubectl -n launchway create secret generic launchway-keys --from-file=cursor-key=./cursor-key --from-file=keyring=./keyring
   ```

   The files are described on [Run the server](../reference/run-the-server.md#what-it-needs): the cursor key is at least 32 bytes of random data, and the keyring is `{"keys": {"<ref>": "<64 hex digits>"}}` with the reference named by `keyRef`.

3. Write the values. The smallest install that is safe is the file `deploy/chart/ci/minimal.yaml`; copy it and change the address, the digests and the names of your Secrets:

   ```yaml
   publicOrigin: https://launchway.example.com
   images:
     server: registry.example.com/launchway/server:v0.1.0@sha256:<digest>
   secrets:
     appDatabaseUrl: {name: launchway-app, key: database-url}
     eraseDatabaseUrl: {name: launchway-erase, key: database-url}
     cursorKey: {name: launchway-keys, key: cursor-key}
     keyring: {name: launchway-keys, key: keyring}
     ownerDatabaseUrl: {name: launchway-owner, key: database-url}
   networkPolicy:
     ingressFrom: [{namespace: ingress-nginx}]
     egress:
       database: [{cidr: 192.0.2.10/32}]
   ingress:
     enabled: true
     tls: {secretName: launchway-tls}
   ```

4. Check it offline. Neither command contacts a cluster:

   ```sh
   helm lint deploy/chart --strict -f values.yaml
   helm template launchway deploy/chart -n launchway -f values.yaml > rendered.yaml
   ```

5. Install:

   ```sh
   helm install launchway deploy/chart -n launchway -f values.yaml
   ```

   The migrate Job runs first, as a pre-install hook, and adds what this build needs. The server pods start when it has finished.

6. Print the one-time code that registers the first operator. It goes to standard output only:

   ```sh
   kubectl -n launchway exec deployment/launchway-server -c server -- /server setup-code \
     -database-url-file=/run/keys/database-url -keyring-file=/run/keys/keyring -key-ref=primary \
     -public-origin=https://launchway.example.com -cell=main
   ```

7. Open the public address, enter the code and register the first operator's passkey. Every passkey is bound to the host of `publicOrigin`, so set it before this step.

8. The first Owner token for the command line and for programs comes from a host command that is planned and not built: `server owner-token` does not exist yet. Until it does, nothing here creates a token.

9. On every later upgrade the pre-upgrade hook applies the migrations that only add. When the rollout has finished and no pod of the older build is left, apply the migrations that remove, once, with your word that the older build is gone:

   ```sh
   helm upgrade launchway deploy/chart -n launchway --reuse-values \
     --set migrate.removing.run=true --set migrate.removing.olderBuildsStopped=true
   ```

   The chart refuses `migrate.removing.run` without `migrate.removing.olderBuildsStopped`, because `server migrate -removing` cannot see the older servers itself.

## Add the Git role

Set `git.enabled: true`, name the Git image in `images.git`, and make the blob store shared. The Git role is a StatefulSet of exactly one pod: its repositories are on a volume one process owns, and the storage root and every directory below it must be mode 0700 and owned by the server's user, which `modules/git/role/storage.go` checks. The pod mounts a volume of its own at `/var/lib/launchway/git` and the program makes `root` below it, so the ownership step Kubernetes runs at mount (`fsGroupChangePolicy: OnRootMismatch`) never rewrites the modes of a directory the program made.

- `git.replicas` accepts only 1. The schema refuses 2.
- An upgrade or a restart replaces the pod, so Git stops for up to the stop time (75 seconds) while the API pods go on serving. No second pod ever mounts the volume.
- The path of the Git transport on the public address is `git.pathPrefix` (`/git`). The ingress and the HTTPRoute send it to the Git Service and everything else to the API.
- The listener does not see your TLS, so authenticated Git over a proxy that ends TLS waits for the server to read the forwarded protocol from trusted proxies. Anonymous clone and fetch of public repositories work.
- SSH is planned. With `git.ssh.enabled: true` the chart renders a Service that maps port 22 to the container port 2222, and the traffic rule for it; the server has no SSH listener, so a connection is refused until one exists.

## Add a Station

Set `station.enabled: true` with the Station's image, the server's public address, the Organization's slug and the Secret that holds a join code:

```yaml
station:
  enabled: true
  image: registry.example.com/launchway/station@sha256:<digest>
  server: {url: https://launchway.example.com, organization: acme}
  join: {enabled: true, codeSecret: {name: station-join, key: join-code}}
  networkPolicy:
    serverPeers: [{namespace: ingress-nginx}]
```

Each replica is a pod with a volume of its own for its identity and private key, and each joins with the code, so the code must allow as many uses as there are replicas. The join step runs only while `join.enabled` is true. After the first start set it to false: `station join` refuses a state directory that already holds an identity, and the pod would not start. A lost volume is a Station that must join again with a new code.

A Station refuses a server address that is not `https`. Its traffic rule lets it reach the addresses in `networkPolicy.serverPeers` and DNS, and nothing reaches it.

**The files the Station reads.** The program refuses a join code file or a store file that the group or others can read, a file another user owns, and a configuration directory that the group or others can write (`station/secrets` on the branch `v11`). A secret volume is readable by its group, and an `emptyDir` is writable by it. The chart therefore copies the files in a step that runs as the Station's user: it makes `/run/station/cfg` with mode 0700 in a memory volume, copies the store file and the ceiling into it with mode 0600, and the Station mounts that memory read-only. The test `TestChartTheStationsFilesSatisfyItsRules` runs the rendered step and checks the modes it makes.

**The rights of the Kubernetes executor.** With `station.executor.kubernetes.enabled: true` the chart renders a Role and a RoleBinding in one namespace and mounts the service account token into the Station pod, and only then. The Role is what `station/kubernetes` calls:

| Resource | Verbs | Used for |
|---|---|---|
| `pods` | `create`, `get`, `list`, `delete` | Make a pod for a step, watch it start, find and remove the pods of this Station |
| `pods/exec` | `create` | The step's output and the copy of the workspace |
| `limitranges`, `resourcequotas` | `list` | Say why a pod was refused |

Nothing is cluster-wide: no ClusterRole, no wildcard, no Secret, no ConfigMap.

## What the chart runs

| Part | Kind | Replicas | What may and may not scale |
|---|---|---|---|
| API and web application | Deployment | `server.replicas` (2), or a HorizontalPodAutoscaler | More than one pod needs a blob store every pod sees. On a volume one node mounts there is one pod, and the Deployment replaces it (`Recreate`) |
| Git role | StatefulSet | 1 | Never scaled out |
| Migrations | Job, hook | 1 | Before an install and an upgrade; the run that removes is a post-upgrade hook that runs only on your word |
| Station | StatefulSet | `station.replicas` | One identity and one volume for each replica |

Every pod of the chart runs as a user that is not root, with a read-only root file system, no added capability, no privilege escalation, the `RuntimeDefault` system-call filter, and requests and limits for CPU and memory in every container. No pod mounts a service account token unless it needs one. The server pods have a PodDisruptionBudget and spread over nodes and zones, wait 5 seconds before the stop signal, and have 75 seconds to stop: the server's own stop takes up to 69 seconds (`stopBudget` in `cmd/server/serve.go`).

## The four logins

| Login | Held by | Used for |
|---|---|---|
| Owner (`database.logins.owner`) | The migrate Jobs only | Migrates, and owns every table. The server refuses it |
| Application (`database.logins.app`) | The server and the Git role | Every request, through `secrets.appDatabaseUrl` |
| Erase (`database.logins.erase`) | The server and the Git role | Removes the ledger of a deleted Organization, through `secrets.eraseDatabaseUrl` |
| Read (`database.logins.read`) | No pod | No program connects as it yet; its name is given to `migrate`, which grants it its rights |

The four names must differ; the chart and `server migrate` both refuse equal names.

## Traffic rules

The chart renders a default deny for every pod of the namespace and the flows each part needs: the ingress controller or gateway to the API port, the database and the object store out, DNS, and the monitoring to the probe port when you name it. `global.networkPolicy.provider` chooses one authority: `kubernetes` for standard NetworkPolicy, or `cilium` for CiliumNetworkPolicy. The chart never renders both. A peer is `{cidr: ...}` or `{namespace: ..., podLabels: {...}}`.

Without `networkPolicy.egress.database` the chart does not render, because a default deny with no database flow would stop the server. Set `global.networkPolicy.enabled: false` only when another system holds the rules.

## A public address

`ingress` and `gateway` are off by default and exclusive. TLS is required: an Ingress needs `ingress.tls.secretName`, and a gateway needs `gateway.listenerIsHttps: true`, which is your word that the parent listener ends TLS. `insecureDevelopment: true` turns both refusals off and prints a warning in the notes. The server itself still needs an `https` public origin.

## What the gates check

| Check | What it refuses | Where |
|---|---|---|
| `helm lint --strict` of every values file | A chart that does not lint | `deploy/chart/check.sh` |
| The schema (`values.schema.json`) and the templates | An image without a digest or with `latest`, a missing Secret reference, a Secret given as a value, more than one Git pod, a public address without TLS, an unconfirmed gateway, two traffic-rule authorities, a limit removed, a misspelled value, and the other cases in `deploy/chart/refused` | `deploy/chart/check.sh` |
| Committed renders equal to the chart | A change to a template that was not rendered again | `deploy/chart/check.sh` |
| The tests that read the committed renders | A pod that may run as root or write to its image, a container without limits, an image without a digest, a token that is mounted without a Role, a default deny that is missing, a pod no policy names, the owner login anywhere but the migrate Job, a secret in a ConfigMap, a command line the server does not read, a stop that does not fit the grace, a second Git pod, a Station file with the wrong mode | `cmd/server/chart_test.go` |

The tests run in `make check` because they read committed renders and need no Helm. `deploy/chart/check.sh` needs Helm, which the check image does not have, so it is not part of `make check` yet.

## Done when

- `helm lint --strict` passes for your values file, and `helm template` renders without an error.
- The migrate Job has finished, and `kubectl -n launchway rollout status deployment/launchway-server` reports the rollout complete.
- The server's readiness answers 200 at `/v1/ready`, and the public address opens over HTTPS.
- The first operator is registered with a passkey.

## Known limits

- The chart does not install PostgreSQL, a certificate manager or an ingress controller.
- Authenticated Git over TLS that ends at a proxy, SSH for Git, `/metrics`, the backup and restore jobs, and the first Owner token are planned.
- A change to the peers of a traffic rule that the migrate Job needs applies to the Job's next run, because the hook runs before the release's own resources are updated.
