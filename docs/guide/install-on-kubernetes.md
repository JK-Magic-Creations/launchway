---
title: "Install on Kubernetes"
level: how-to
status: exists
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
| Station secret stores and ceiling (`--secret-stores`, `--ceiling`) | Built | Rendered when `station.secretStores.enabled` is true |
| Station Kubernetes executor | Built | The chart starts `station run` with it: it is required, and the Role it needs renders in the step namespace |
| First Owner token from a host command | Planned | Operators sign in with a passkey until it exists |
| Nightly backup of the database and blob store, and a weekly restore drill | Built, off by default | [Back up and restore](backup-and-restore.md); it covers the database, the blob store and the Git repositories |
| `/metrics`, support bundle | Planned | The chart has no resources for them |
| Station image | Built | `deploy/images/station/Containerfile`, built with `make station-image`; its digest is a required value |

## Before you start

- Kubernetes 1.30 or newer, and Helm 3.
- PostgreSQL 17 with an administrator who can make four logins.
- The server image from `deploy/images/server/Containerfile` (`make server-image`), pushed to your registry, and its digest.
- A helper image with `sh` and `install`, in your registry too, by digest. A step of every pod copies each secret file into memory, owner-only, before the program starts, and the program refuses a secret file its group can read. No image has a default: the chart pulls from no registry you did not name, and refuses an image without a digest.
- For the Git role: an image that holds the server program and a Git program 2.55.1 or newer. The server image holds no Git program, so the Git role takes an image of its own (`images.git`).
- For more than one server pod: a blob store every pod sees, either an S3-compatible bucket or a ReadWriteMany volume.
- A network plugin that enforces network policies, and the addresses of the database, of your ingress controller or gateway, and of the object store if you use one.

## Steps

1. Make the four logins (`lw_owner`, `lw_app`, `lw_read`, `lw_erase`, or names of your own) and run the scripts the server prints, as the database's administrator, once, before the first install. They need no database to be printed:

   ```sh
   docker run --rm registry.internal.example/launchway/server@sha256:<digest> database-script \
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

   The files are described on [Run the server](../reference/run-the-server.md#what-it-needs): the cursor key is at least 32 bytes of random data, and the keyring is `{"keys": {"<ref>": "<64 hex digits>"}}` with the reference named by `keyRef`. **Do not take an old root key out of the keyring by hand.** A new `-key-ref` does not move what is already wrapped: follow [Changing the root key](backup-and-restore.md#changing-the-root-key).

3. Write the values. The smallest install that is safe is the file `deploy/chart-tests/ci/minimal.yaml`; copy it and change the address, the digests and the names of your Secrets:

   ```yaml
   publicOrigin: https://launchway.example.com
   images:
     server: registry.internal.example/launchway/server:v0.1.0@sha256:<digest>
     helper: registry.internal.example/launchway/helper:v0.1.0@sha256:<digest>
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

   `server.settings` (the cell's settings of modules) are arguments of the server's command line, which anyone who can read the pod can read. Never put a password, a key or a token in them: a secret goes in a Secret you made, by reference, under `secrets`.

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

9. On every later upgrade the pre-upgrade hook applies the migrations that only add. When the rollout has finished and no pod of the older build is left, apply the migrations that remove, once, with your word that the older build is gone. Put that word in a values file of its own, used for this one upgrade:

   ```yaml
   # removing.yaml: for the one upgrade that follows a finished rollout
   migrate:
     removing:
       run: true
       olderBuildsStopped: true
       rolledOutImage: registry.internal.example/launchway/server:v0.1.0@sha256:<digest>
   ```

   ```sh
   helm upgrade launchway deploy/chart -n launchway -f values.yaml -f removing.yaml
   ```

   The upgrade that brings [running a Flight again](../architecture/pipelines/index.md) needs this step before anyone can do so: until it has run, asking for a repeat answers 409 and names it.

   The upgrade that brings [trying a failed step again](../reference/pipeline-file.md) starts only when this step was done for the release that brought running a Flight again: the pipelines' migrations `0024_contract_reruns` and `0025_contract_validate_reruns` must have run. Otherwise the server refuses to start and names them. While servers of both builds run, do not cancel Flights: a server of the older build ends a canceled Flight after two minutes, also when its Station does not answer and may still run the step.

   The upgrade that brings runs for pull requests tests none before this step: they wait, and start by themselves after it. Name required checks in a rule of refs only when no server of the older release is left, since such a server merges without them. A pool with no list of starts then takes pull requests too, which nobody has merged or approved: see [How a pull request starts a Flight](../architecture/pipelines/delivery.md#how-a-pull-request-starts-a-flight).

   The upgrade that brings sign-in through an [identity provider](connect-an-identity-provider.md) needs this step before anyone uses one. Connect no provider until every server of the older release has stopped: an older server takes a provider's word for a passkey. Launchway refuses to turn a connection on until the removing migrations have run, and says so. Turn every connection off before you go back to the older release.

   **The upgrade that brings [a Station for each step](../reference/pipeline-file.md):** while servers of both releases run, leave no plan open. A plan is the step in which a Station reads the pipeline file at the start of a run. A server of the older release hands one out without recording where it was read from, and such a run is not given to a pool that lists its pipelines. Start no run during the upgrade, and wait until the runs that are being planned have their steps. A server of the older release does not know what a pool serves, so limit a pool only when every server runs the new release. After going back to the older release, every pool takes every pipeline again: stop the Stations of a pool that must not, before you go back.

   **The upgrade that brings uploads kept outside memory:** while an API server and a Git server of the two releases run side by side, a commit, a merge or an upload of more than 1 MiB can be refused, and so can any upload. Nothing is written by a refused one; send it again when the rollout has finished.

   **Stations after servers.** Upgrade every server first and the Stations then. A server knows what an older Station cannot do and gives it no such step; a newer Station may report what an older server does not take.

   **An upgrade that skips a release** needs a short stop, so plan it, or go from release to release, each with its removing run, which needs none. The pre-upgrade hook leaves out the migrations that remove, and those of the new build that come after them. When there are any, the new server refuses to start: it names the migrations of the unfinished release and the run that helps. The older server pods go on serving meanwhile, but the one Git pod is already replaced and waits. Nothing is lost. To upgrade across releases, stop the older build first (`kubectl -n launchway scale deployment/launchway-server --replicas=0`, and `statefulset/launchway-git` when the Git role is on), wait until its pods are gone, and make the upgrade with `removing.yaml` and without `--wait`. The one run applies everything that is left, and the servers start. With `server.autoscaling` on, scale the Deployment back to its least number of replicas yourself. The upgrade that brings reviews and merging of pull requests is one of these: a cell that skips the release before it, which gave the key of the cell's peers a table of its own, needs one removing run with every older server stopped. A merge that is under way while its server is replaced may be recorded by an older server that still runs, which records the push and not the merge: the pull request then stays open although its commits are in the target branch. Close it by hand.

   The next upgrade, with `-f values.yaml` alone, has `run` off, because it is off in the chart. Never use `--reuse-values` with these settings: it keeps them, and the next upgrade would run the removing migrations while the pods of the next build roll. The chart refuses `run` unless `olderBuildsStopped` is true and `rolledOutImage`, the digest of the server image that is fully rolled out, equals `images.server`. That is your word written down twice, not a check: the chart cannot see the cluster (an offline render and a GitOps tool see no pods). The guard that holds is the server refusing the removing migrations while a server of an older build is alive, which needs each server to report its build and is planned.

## Add the Git role

Set `git.enabled: true`, name the Git image in `images.git`, and make the blob store shared. The Git role is a StatefulSet of exactly one pod: its repositories are on a volume one process owns, and the storage root and every directory below it must be mode 0700 and owned by the server's user, which `modules/git/role/storage.go` checks. The pod mounts a volume of its own at `/var/lib/launchway/git`, and the storage root is `root` below it. The program makes `root` (mode 0700) at its first start on a new volume: the start accepts a root that is not there when the volume's directory is one its user can write and enter (the `fsGroup` of the pod gives it that), and the check itself makes nothing. A root that is there must be usable as it is: a file, a directory its user cannot use, or a link of any kind (the storage refuses a root that is a link, so the start does too, and the storage root must be a real directory) is refused in words that name the path and the user, and, except for a link, its mode and its owner; so is a volume's directory the user cannot write. Readiness is stricter than the start: it never accepts a root that is not there, so a root that disappears after the start makes the pod not ready.

The server's user does not own a new volume, so the pod sets `fsGroup`, and Kubernetes gives the volume to that group at its first mount. With `fsGroupChangePolicy: OnRootMismatch` it changes the group and the modes of every file of the volume only when the volume's root directory does not already have that group and mode. That happens at the first mount of an empty volume, where there is nothing to widen. It can happen later after a restore or a copy that left the root directory different, and after a change of the group. An ordinary restart does not do it. When it does, it adds group access to every repository directory, and the storage check of the server (mode 0700, owned by the server's user) then refuses each of them. To recover: scale the Git role to zero, mount the volume in a pod that runs as the server's user, run `chmod -R go-rwx` on the storage root, and start the Git role again. To keep it from happening by a change of the values, the ids in `podSecurity` are fixed at install: the volume claim of the StatefulSet carries them, Kubernetes does not let an upgrade change a volume claim, and so an upgrade that changes them fails at that StatefulSet. It does not roll back: Helm may already have updated other resources of the release before it reached the StatefulSet, so read the release after such a failure. Do not work around the error by deleting the StatefulSet with `--cascade=orphan` and installing it again with the new ids: that is exactly what makes Kubernetes give the volume to the new group and rewrite the modes of every repository. To change the ids on purpose, plan it as the recovery above: stop the Git role, change the ownership and modes of the volume yourself as the old and the new user, and only then recreate the StatefulSet. `git.persistence.accessModes` is `ReadWriteOncePod` (the default) or `ReadWriteOnce`; the chart refuses `ReadWriteMany`, because a second pod on the volume is what the storage root cannot take.

- The other server pods read repositories and commit to them by asking the Git role, on a second Service of it, `<release>-git-peer` (port `git.peerPort`, 8443). You route nothing to it: no Ingress or HTTPRoute names it, the traffic rules admit only the server pods, and it answers no caller without the cell's key, which every server reads from the database and unwraps with your key provider. While the Git role is down, those reads and commits answer 503 with a time to try again, and everything else goes on.
- With `backup.enabled`, the Git pod also writes a bundle of every repository every `backup.gitBundles.every` (`6h`). `backup.gitBundles.timeout` is the longest one repository may take, in minutes or hours up to 24 hours (`-git-bundle-timeout`); left empty it is the server's default of 2 hours. See [Back up and restore](backup-and-restore.md#how-the-git-repositories-are-kept).
- `git.replicas` accepts only 1. The schema refuses 2. `git.pdb` (on, `minAvailable: 1`) refuses the voluntary eviction of that one pod; see [Rolling out safely](#rolling-out-safely).
- An upgrade or a restart replaces the pod, so Git stops for up to the stop time (75 seconds) while the API pods go on serving. No second pod ever mounts the volume.
- The path of the Git transport on the public address is `git.pathPrefix` (`/git`, one word after a slash). The ingress and the HTTPRoute send it to the Git Service and everything else to the API, and the chart passes it to the Git role as `-git-address-prefix`, so the role answers at `/git/<owner>/<name>.git` as well as at the bare `/<owner>/<name>.git`; a route of your own needs no rewrite.
- Set `git.publicURL` to the address clients reach the hosted Git at, over https, with the path prefix if the route has one (`https://git.example.com`, or `https://example.com/git`); the address is refused at the start, with the flag named, when it is not lower-case `https://`, has a user part, a query, a fragment, an empty host, more than 256 bytes, or a prefix with a dot segment, an empty segment, an escape or a slash at its end (`https://example.com/git/` is refused, `https://example.com/git` is the form), so an operator whose value is one of those corrects it before upgrading; the chart passes it to the server as `-git-public-url` and refuses to render `git.enabled` without it. A pipeline is linked to a repository only by the address the server writes for the repository from this setting. With none set, no repository has an address, nothing can be linked, and every pipeline already linked is treated as unlinked: its pushes start no Flights and its secrets are withheld. The same address, prefix included, is the one a Station reads a repository at to push a mirror of it; without one, a held mirror push has no source and fails with no source.
- With `git.ssh.enabled`, set `git.ssh.publicAddress` to the host people reach Git over SSH at, with a port when it is not 22 (`git.example.com`, or `ssh.example.com:2222`); the chart passes it to the server as `-git-ssh-public-address`. A repository's SSH clone address is made of it (`git@git.example.com:organization/name.git`, or `ssh://git@ssh.example.com:2222/organization/name.git`). It is empty by default: the server does not guess the name, so no SSH address is shown until you set it. The HTTPS clone address is `git.publicURL` followed by `/organization/name.git`.
- The listener does not see your TLS, so authenticated Git over a proxy that ends TLS waits for the server to read the forwarded protocol from trusted proxies. Anonymous clone and fetch of public repositories work.
- SSH is planned. With `git.ssh.enabled: true` the chart renders a Service that maps port 22 to the container port 2222, and the traffic rule for it; the server has no SSH listener, so a connection is refused until one exists.

## Rolling out safely

A rollout is safe when the image is proven before the cluster sees it, a bad pod cannot hold the rollout, and nothing but the rollout stops the pod.

1. **Prove the images first.** Before you change the image digests in your values, run `deploy/image-tests/smoke.sh -s <server image> -g <Git role image> -t <Station image>` against the images as built (`-t` is optional). It starts each as the user it is built to run as, on a database that exists only for the test, with a scratch Git volume mounted where the chart mounts its own with no storage root in it, as a new installation has it, and requires the Git role to start there and make its root (mode 0700), and then the start, the liveness answer, a ready answer, and a clone and a push of a scratch repository. It contacts nothing but localhost, pulls nothing and holds no secret. `deploy/image-tests/selftest.sh` proves the smoke test itself: it builds images whose headers file and front page are unreadable (mode 000) and requires the smoke test to fail on each, and to pass on the images as given. A file an image holds that its own user cannot read was what stopped Git for 25 minutes: the program crash-looped, and the controller did not replace it.
2. **The program refuses an unreadable file, and says so.** At the start the server and the Git role open every file and directory they need as their own user: the headers file, the web directory, the secret files, the blob directory, the Git program (it must be executable) and the Git storage root (it must be writable). One they cannot use refuses the start with a sentence that names the file, the user and group, the file's mode and owner, and what to change. The same check is the `files` check of readiness, so a file that stops being readable later takes the pod out of service instead of leaving it ready.
3. **Readiness and liveness are two checks.** Readiness (`/v1/ready`) is 200 only when the database, the schema, the key service, the blob stores, the files above, the Git transport's own listener (and the SSH listener when it is on) answer. Liveness (`/v1/health`) says only that the process runs, so a database that is down never has the pod killed.
4. **A pod that is not Ready on the old revision is replaced.** The Git StatefulSet uses `podManagementPolicy: Parallel`. Under the default, OrderedReady, the controller does not replace a pod that is not Running and Ready, even to move it to a fixed revision, so a crash-looping pod stays on its old revision until you delete it by hand. Under Parallel the rolling update deletes the pod that is on the old revision whether or not it is healthy, and the new pod takes the volume once the old one has stopped. With one replica nothing else changes, because there is no order to keep; if the role is ever scaled, its pods start and stop together. This is proved here by a test of the rendered manifest (`TestChartTheGitRoleReplacesACrashLoopingPodWithoutAHand`); the chart has no cluster lane, so the controller's behavior is documented from Kubernetes' own, not run. After the first rollout of a fixed image on a real cluster, check it once: `kubectl rollout status statefulset/<release>-git`.
5. **Moving an installed StatefulSet to Parallel is a one-time step.** `podManagementPolicy` cannot be changed on an existing StatefulSet, so an upgrade that sets it fails at that object. Delete the StatefulSet and keep its pod and volume, then upgrade, which makes it again: `kubectl -n launchway delete statefulset <release>-git --cascade=orphan`, then `helm upgrade ...`. The volume claim has `whenDeleted: Retain`, so the repositories stay. Git is served by the orphaned pod until the upgrade adopts it, and the upgrade's rollout then replaces it with the new revision (the usual short stop).
6. **A budget keeps a drain from taking Git by surprise.** The server has a PodDisruptionBudget (`server.pdb`, one pod unavailable at a time). The Git role has one too (`git.pdb`, on by default, `minAvailable: 1`). With one Git pod, `minAvailable: 1` refuses every voluntary eviction of it: `kubectl drain` waits on the pod until you decide (delete the pod yourself, which is a planned stop, or set `git.pdb.enabled: false` for the length of the maintenance). It does not protect against a node that fails.

7. **Upgrade the Git role first when it gains the peer listener.** The release that brings the listener above changes both kinds of pod at once. A server pod of the new build that asks a Git pod of the old one is answered nothing, and says 503 until that pod is replaced; a server pod of the old build beside a new Git pod works as before. To avoid the short spell of 503, roll the Git role first: `helm upgrade` with `server.image` left as it is and `images.git` the new image, then upgrade again with the new server image.

If a rollout goes wrong anyway: `kubectl rollout undo statefulset/<release>-git` puts the old revision back, and the pod is replaced even though the new one never became Ready (see 4). `kubectl delete pod <release>-git-0` is the manual step that is no longer needed, and still works.

### Restore drill

Run this on a copy of the installation, once, before you need it, and again after a change to where the volume lives.

1. Stop writes: scale the Git role to zero (`kubectl scale statefulset/<release>-git --replicas=0`; the chart's own value stays 1, so a later `helm upgrade` starts it).
2. Take the copy: a snapshot of the volume claim `git-data-<release>-git-0` with your storage class's snapshot, or a copy of the directory from a pod that runs as the server's user (`tar` keeps modes), and a dump of the database from the same minute (`pg_dump` as the administrator).
3. Restore to a scratch namespace: a new volume from the snapshot, a new database from the dump, the same Secrets made again, the same values with a new release name.
4. Start the Git role there and read the start. A volume restored from before the database refuses to start with the storage-identity message (see "Which disk is this" in [Git hosting](../architecture/git/index.md)); a missing repository is named by the presence check. Neither is a failure of the drill: they are the checks working. End a refusal with `server storage-adopt` in the direction that is right, after you have checked that it is.
5. Prove it: clone a repository from the restored role, and compare `git for-each-ref` of the clone with the refs of the same repository on the live role. They must be equal for every ref the snapshot predates; a ref newer than the snapshot is missing, which is the measure of what the copy costs.
6. Write down the time each step took. That is the restore time you can promise.

A restore is not high availability. It brings back what the last copy held, after the time the steps take.

## Add a Station

Set `station.enabled: true` with the Station's image, the helper image, the server's public address, the Organization's slug, the Secret that holds a join code, the step namespace and where the Station may connect:

```yaml
station:
  enabled: true
  image: registry.internal.example/launchway/station@sha256:<digest>
  helperImage: registry.internal.example/launchway/helper:v0.1.0@sha256:<digest>
  server: {url: https://launchway.example.com, organization: acme}
  join: {enabled: true, codeSecret: {name: station-join, key: join-code}}
  executor:
    kubernetes:
      enabled: true
      namespace: launchway-steps
      stepNetwork:
        egress:
          - peers: [{cidr: 203.0.113.0/24}]
            ports: [{port: 443, protocol: TCP}]
  networkPolicy:
    serverPeers: [{namespace: ingress-nginx}]
    apiPeers: [{cidr: 192.0.2.1/32}]
```

The chart refuses to render with `executor.kubernetes.enabled: false`: `station run` takes work only with an executor, and the container executor needs a container runtime socket that a pod does not have. The container the chart starts runs `station run --executor=kubernetes --namespace=<namespace> --helper-image=<helperImage> --git=<gitProgram> --work-dir=/work`, with `--secret-stores` and `--ceiling` when `secretStores.enabled` is true, and `--no-secrets` otherwise (the Station then says its steps read no secret). It also passes the size of a step from `executor.kubernetes.stepMemoryMiB` (2048) and `stepCPUs` (2) as `--step-memory-mib` and `--step-cpus`, and `stepDiskMiB` as `--step-disk-mib` only when you set it (the Station's own default is 20480; a Station image older than the flag refuses it and does not start, so upgrade the image before you set it), and `stepMemoryMaxMiB`, `stepCPUsMax` and `servicesMemoryMiB` in the same way, as the most a step may ask for ([Services beside a step](run-a-station.md#services-beside-a-step)); `/tmp` counts as part of the memory, and [Running steps in Kubernetes](run-a-station.md#running-steps-in-kubernetes) says what each bounds. `gitProgram` is `/usr/bin/git`, where the image of this repository has it. `--work-dir` is an `emptyDir` mounted at `/work` whose size limit is `work.size` (2Gi): the workspaces of the steps, their logs and Git's scratch space, lost when the pod is replaced, and never the volume that holds the identity. Create the step namespace first with the labels `pod-security.kubernetes.io/enforce: restricted` and `launchway/steps: "true"`.

The Station's own traffic rule lets it reach the server's address, the Kubernetes API and DNS, and nothing else. The Kubernetes executor asks an image's registry for the digest a tag names (an anonymous request over https from the Station, not from the step pod), so a step that names its image by tag needs that registry reachable from the Station, which the chart does not allow today; name step images by digest.

**What `--no-secrets` turns off.** With `station.secretStores.enabled: false` the chart starts the Station with `--no-secrets`. The Station then reads no secret for a step and resolves no credential a pipeline names. A repository this installation hosts still clones, private or not, when the pipeline is linked to it: the server gives the Station a credential made for the item it holds ([STN-10](../architecture/pipelines/execution.md#invariants)). A private repository on another host needs `secretStores.enabled: true`, a `secretStores.secret` (the store file, which may hold the Git token inline or name a file or a Vault or Kubernetes store) and `secretStores.ceiling.rules` with a rule whose `uses` is `[git]` and whose `hosts` names the Git host; see [Run a Station](run-a-station.md).

**A private certificate authority.** With `station.ca.configMap` set, the chart passes the authority to the Station twice: `--ca-file` for the server and `--git-ca-file` for Git, which adds it to the system's authorities. The program refuses an authority file that others can read, and a ConfigMap is mounted readable by all, so the step that runs as the Station's user copies it with mode 0600 into the in-memory configuration volume that the Station reads.

**Memory.** The Station's container is limited to 256Mi by default (`resources.limits.memory`). Git checks every object it fetches (`transfer.fsckObjects`), and the code and tests say nothing of what a large repository needs, so size this setting to your largest repository; the secret matcher adds the amounts under Memory in [Run a Station](run-a-station.md).

**The image.** `make station-image` builds `deploy/images/station/Containerfile` from the committed tree, on an empty base: the `station` program at `/usr/local/bin/station` (the entry point), git 2.56.1 at `/usr/bin/git` (the Station refuses a git older than 2.55.1, which the stable Debian releases do not carry), the certificate authorities, and a user with the ids 10001:10001. Git, git-lfs (for `large_files: true`) and every package they need are named at an exact version in the definition, and the build fails if a package of that list has been replaced or another would be added. The image holds no package manager and no compiler. It does hold a minimal shell, pinned busybox with five links (`sh`, `basename`, `sed`, `uname` and `false`), because git's `submodule` command is a shell script and the Station runs it for every checkout; no other program of busybox is linked. The busybox binary itself is in the image, and it can still run any of its programs when called by name (`busybox wget`); only those five are linked, so nothing finds the others by `PATH`, and a pod that may not start other programs is the control that matters. Git is given no hooks, no credential helper and no pager. It runs with a read-only root file system; the pod's writable places are `/var/lib/station` (the identity), `/work` (workspaces, step logs and Git's scratch space) and `/tmp`. Scan it, push it to your own registry and put the digest it has there in `station.image`. The step namespace and the helper image are the two settings the Kubernetes executor adds (`station.executor.kubernetes`, `station.helperImage`).

Each replica is a pod with a volume of its own for its identity and private key, and each joins with the code, so the code must allow as many uses as there are replicas. `join` is safe to run at every start: a Station that has already joined this server and Organization does nothing and succeeds without reading the join code or reaching the server, so `join.enabled: true` can stay in every release (the code Secret must still exist while it is on). Set it to false once every replica has joined if you want the Secret gone. A lost volume is a Station that must join again with a new code.

A Station refuses a server address that is not `https`. Its traffic rule lets it reach the addresses in `networkPolicy.serverPeers`, the Kubernetes API in `networkPolicy.apiPeers` (with the executor) and DNS, and nothing reaches it.

**The files the Station reads.** The program refuses a join code file or a store file that the group or others can read, a file another user owns, and a configuration directory that the group or others can write. A secret volume is readable by its group, and an `emptyDir` is writable by it. The chart therefore copies the files in a step that runs as the Station's user: it makes `/run/station/cfg` with mode 0700 in a memory volume, copies the store file and the ceiling into it with mode 0600, and the Station mounts that memory read-only. The test `TestChartTheStationsFilesSatisfyItsRules` runs the rendered step and checks the modes it makes.

**The step namespace.** The Kubernetes executor makes a pod for each step. Where it may make pods matters: a Station that can create pods in the namespace the platform runs in could mount any Secret there (the owner login, the keyring) into a pod of its own. So `station.executor.kubernetes.namespace` has no default and must name a namespace for steps alone. The chart refuses, by the schema and by the templates, an empty name, a namespace of the cluster (`kube-system`, `kube-public`, `kube-node-lease`, `default`, and any name that starts with `kube-`), the release's own namespace, and any namespace in `executor.kubernetes.forbiddenNamespaces`. Installed with the launchway chart, the release's own namespace is refused automatically; installed alone, the chart cannot know where the platform runs, so list the platform's namespace and every namespace that holds secrets in `forbiddenNamespaces`.

You make the namespace and set two labels on it: `pod-security.kubernetes.io/enforce: restricted` (or `baseline`, see below), and `launchway/steps: "true"`, which is your word that the namespace is for steps (the chart lays a deny-all policy over every pod of the namespace it is given, and never over one that was not prepared). When the cluster can be asked (`helm install` and `helm upgrade` ask it), the chart refuses a namespace that does not exist yet and one that lacks either label, so make the namespace and label it first. `helm template` and tools that do not talk to the cluster cannot ask, so they render without the check; the two labels are required all the same. The chart makes no Namespace. The Role and its binding are rendered into that namespace and nowhere else.

**Installing packages.** With the default, `station.executor.kubernetes.stepPodSecurity: restricted`, **steps cannot install packages**: the restricted standard refuses the pod a package manager needs, so every step runs strict. Set the value to `baseline`, and the namespace's label with it, to let steps that are not strict be root in pods with users of their own ([what that needs](run-a-station.md#installing-packages-in-kubernetes)). `baseline` admits more than `restricted` to whoever may create pods in that namespace, so choose it on purpose.

The chart also renders the namespace's traffic rules (`executor.kubernetes.stepNetwork`, on by default). The policy selects every pod of the namespace, not only the pods the executor labels, because a Station that may create pods may create them without those labels. What the chart guarantees: nothing reaches a step pod; a step pod reaches DNS (the cluster's DNS only) and the places named in `stepNetwork.egress`, and nothing else; every network you list that contains a metadata or link-local address (169.254.0.0/16, 168.63.129.16, 100.100.100.200, `fd00:ec2::254`, `fe80::/10`: where the clouds' metadata services are) has it put in its `except`, whatever you wrote, and a network inside one of them is refused; a network shorter than /8 (IPv6: shorter than /16) is refused unless it carries an `except`. Any network that holds the cluster's own ranges (the private block most clusters use) reaches the pods, the services and the nodes, and listing it is your choice, not something the chart can see or stop. What it cannot guarantee: a wide rule, such as `0.0.0.0/0`, also reaches the nodes, the Kubernetes API server, the pods, the services and the database, unless your `except` holds their networks, which the chart does not know. Name the places a step needs where you can (a registry, a Git host) and keep wide rules for when you cannot. Set `stepNetwork.enabled: false` only when you make the rules of that namespace yourself. Which registries and hosts steps may reach by default, and a step namespace the server knows about, are planned in the executor.

**The rights of the Kubernetes executor.** With `station.executor.kubernetes.enabled: true` the chart renders a Role and a RoleBinding in the step namespace and mounts the service account token into the Station pod, and only then. The Role is what `station/kubernetes` calls:

| Resource | Verbs | Used for |
|---|---|---|
| `pods` | `create`, `get`, `list`, `delete` | Make a pod for a step, watch it start, find and remove the pods of this Station |
| `pods/exec` | `create`, `get` | The step's output and the copy of the workspace (the WebSocket stream opens with GET, the older stream with POST) |
| `pods/log` | `get` | The last lines of a service beside a step, when it did not start or the step failed. The step's own output never comes from there |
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

The Git role holds the erase login too, though it only serves Git: it is the same program as the server, and the program refuses to start without it (`errNoErase` in `cmd/server/serve.go`) and checks it in its readiness. A pod that held less would not start. The owner login is in the migrate Jobs alone, and the read login in no pod.

The four names must differ; the chart and `server migrate` both refuse equal names.

## Traffic rules

The chart renders a default deny for every pod of the namespace and the flows each part needs: the ingress controller or gateway to the API port, the database and the object store out, DNS, and the monitoring to the probe port when you name it. The migrate Jobs run as hooks before the rest of the release exists, so the rules that let them reach DNS and the database are hooks too, of the same phase with a lower weight, and the hook never deletes them: on a first install in a namespace that already denies everything the Job can start. They only allow, so keeping them opens nothing, and `helm uninstall` leaves them in place. The database peers and the Station's peers may not be every address (`/0`). `global.networkPolicy.provider` chooses one authority: `kubernetes` for standard NetworkPolicy, or `cilium` for CiliumNetworkPolicy. The chart never renders both. A peer is `{cidr: ...}` or `{namespace: ..., podLabels: {...}}`.

Without `networkPolicy.egress.database` the chart does not render, because a default deny with no database flow would stop the server. Set `global.networkPolicy.enabled: false` only when another system holds the rules.

## A public address

`ingress` and `gateway` are off by default and exclusive. TLS is required: an Ingress needs `ingress.tls.secretName`, and a gateway needs `gateway.listenerIsHttps: true`, which is your word that the parent listener ends TLS. `insecureDevelopment: true` turns both refusals off and prints a warning in the notes. The server itself still needs an `https` public origin.

## Uninstall

`helm uninstall` removes what the release owns and keeps the volumes: the blob volume, the volume of the backup sets and the volume of the Git bundles carry `helm.sh/resource-policy: keep`, and the StatefulSets keep their volume claims. It leaves the traffic rules of the migrate Jobs in place (`<release>-migrate` and `<release>-migrate-removing`), because they are hooks and Helm does not delete hooks. They only allow, to DNS and the database, for pods of the migrate component, so keeping them opens nothing; delete them by hand when you remove the installation for good. The step namespace's rules and the Station's Role and binding are release resources and are removed with it. Secrets, the namespace and the database are yours and are not touched. When you remove the installation for good, delete the kept volumes by hand. The volume of the Git bundles holds unencrypted copies of your repositories.

## What the gates check

| Check | What it refuses | Where |
|---|---|---|
| `helm lint --strict` of every values file | A chart that does not lint | `deploy/chart-tests/check.sh` |
| The schema (`values.schema.json`) and the templates | An image without a digest or with `latest`, a missing Secret reference, a Secret given as a value, more than one Git pod, a public address without TLS, an unconfirmed gateway, two traffic-rule authorities, a limit removed, a misspelled value, and the other cases in `deploy/chart-tests/refused` | `deploy/chart-tests/check.sh` |
| Committed renders equal to the chart | A change to a template that was not rendered again | `deploy/chart-tests/check.sh` |
| The hash of `deploy/chart` and `deploy/chart-tests` beside the renders | A change to a template, a value or the schema that was not rendered again (the tests recompute the hash, so `make check` fails without Helm) | `cmd/server/chart_test.go` |
| The tests that read the committed renders | Step pods in the platform's namespace, a migrate Job that can start before its rules exist, a Git volume that is not for one pod, a Role beyond what the executor calls, a pod that may run as root or write to its image, a container without limits, an image without a digest, a token that is mounted without a Role, a default deny that is missing, a pod no policy names, the owner login anywhere but the migrate Job, a secret in a ConfigMap, a command line the server does not read, a stop that does not fit the grace, a second Git pod, a Station file with the wrong mode | `cmd/server/chart_test.go` |

The tests run in `make check` because they read committed renders and need no Helm. `deploy/chart-tests/check.sh` needs Helm, which the check image does not have, so it is not part of `make check` yet.

## Done when

- `helm lint --strict` passes for your values file, and `helm template` renders without an error.
- The migrate Job has finished, and `kubectl -n launchway rollout status deployment/launchway-server` reports the rollout complete.
- The server's readiness answers 200 at `/v1/ready`, and the public address opens over HTTPS.
- The first operator is registered with a passkey.

## Known limits

- The chart does not install PostgreSQL, a certificate manager or an ingress controller.
- Authenticated Git over TLS that ends at a proxy, SSH for Git, `/metrics`, and the first Owner token are planned.
- The Git storage root has no identity yet: an empty or replaced volume looks like a new one. A marker in the root, recorded in the database, so the server refuses an empty or unknown root while repositories exist, is planned.
- The chart cannot tell that the older servers are gone before the removing migrations run (see step 9); the server refusing while an older build is alive is planned.
