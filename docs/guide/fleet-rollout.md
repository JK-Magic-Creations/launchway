---
title: "Roll out an image to a fleet"
level: how-to
status: next
question: "How will a person build an image-based operating system image and roll it out to a fleet of servers, canary first, with a way back?"
---

# Roll out an image to a fleet

::: warning Planned
Machines and images are not built yet. This guide is the worked example the machines module is built to match. Every file and key below is the **planned format**, and every result is written as what you will see once the module ships. Follow the [roadmap](../roadmap.md) for progress.
:::

## Goal

Build an image-based operating system image with a small web service in it, prove it boots, and roll it out to a fleet of six servers behind a load balancer: one canary server first, then the rest one at a time, with a health check before each server gets traffic back. Then roll back.

## Before you start

- An Organization with the machines module turned on, and a role that may create environments and pipelines.
- A [Station](../glossary.md#station) on the servers' network, in the default pool, that can reach the servers over SSH and the load balancer's runtime interface.
- A second Station in a pool of class `image-builder`, on a machine with hardware virtualization and no route to production networks. It makes disk images and runs boot tests.
- Six servers already running an image-based operating system, each trusting the Organization's SSH certificate authority (step 1), behind one load balancer.
- The base image taken in to the platform's registry. Nothing is fetched from outside when a step runs.

## How the rollout runs

```mermaid
%% alt: A push builds the image, the image-builder Station boots it in a throwaway virtual machine, then the deployment Station switches the canary server, waits for the bake time, asks for a Clearance and switches the remaining servers one at a time.
sequenceDiagram
  participant D as Developer
  participant S as Launchway server
  participant B as image-builder Station
  participant T as Station (servers' network)
  participant W as Servers web-1 to web-6
  D->>S: push to main
  S->>B: build, sign, make a virtual disk, boot test
  B-->>S: digest passed its boot test
  S->>T: image-switch, ring canary
  T->>W: drain web-1, stage, reboot, check, admit
  S->>S: bake 10 minutes, then wait for a Clearance
  S->>T: ring rest, one server at a time
  T->>W: drain, stage, reboot, check, admit web-2 to web-6
  T-->>S: every server reports the promoted digest
```

*Figure: no server gets the new image before it boots in a throwaway virtual machine, and no server gets traffic back before its check passes.*

## Steps

1. **Trust the certificate authority on each server.** The machines page shows the Organization's SSH certificate authority's public key and a two-line drop-in. Install it once on each server, for example in the image itself:

   ```text
   # /etc/ssh/sshd_config.d/50-launchway.conf (planned format)
   TrustedUserCAKeys /etc/ssh/launchway-ca.pub
   AuthorizedPrincipalsFile /etc/ssh/principals/%u
   ```

   The principals file for the `deploy` account names the one principal the Station's certificates carry. No key is stored on the platform, and every certificate expires with its batch.

2. **Describe the fleet.** On the environment `production`, add the fleet, or commit it to the repository that holds the environment's configuration:

   ```yaml
   # fleets/web.yaml (planned format)
   fleet: web
   environment: production
   reach:
     ssh: { user: deploy, authority: organization }
   machines:
     - { name: web-1, address: web-1.internal.example, group: canary }
     - { name: web-2, address: web-2.internal.example }
     - { name: web-3, address: web-3.internal.example }
     - { name: web-4, address: web-4.internal.example }
     - { name: web-5, address: web-5.internal.example }
     - { name: web-6, address: web-6.internal.example }
   load_balancer: { address: lb.internal.example, backend: web }
   rollout:
     rings:
       - { name: canary, group: canary, bake: 10m }
       - { name: rest, max_unavailable: 1, clearance: required }
     health:
       http: { path: /readyz, port: 8080, within: 3m }
   ```

   You will see the six servers listed as reachable, each with its pinned host key and the digest it booted.

3. **Write the image.** Commit a container build file whose base is the operating system base image taken in to the registry:

   ```dockerfile
   # os/Containerfile
   FROM registry.example/base/bootable-os@sha256:4f1c0a9e
   COPY web /usr/bin/web
   COPY web.service /usr/lib/systemd/system/web.service
   RUN systemctl enable web.service
   ```

4. **Add the pipeline.** Commit `.launchway/pipeline.yaml`:

   ```yaml
   # .launchway/pipeline.yaml (planned format)
   pipeline: web-os
   on:
     push:
       branches: [main]
   steps:
     os:
       kind: image
       file: os/Containerfile
       os: bootable
       tags: [registry.example/acme/web-os]
       push: true
     disk:
       needs: os
       uses: disk-image
       with:
         image: { output: os.digest }
         formats: [virtual-disk]
     boot:
       needs: disk
       uses: boot-test
       with:
         disk: { output: disk.virtual-disk }
         check: { http: { path: /readyz, port: 8080 } }
     production:
       needs: boot
       uses: image-switch
       with:
         environment: production
         fleet: web
         image: { output: os.digest }
   ```

   Scanning, the bill of materials, provenance and the signature are part of `kind: image`; nothing extra is written for them. `disk` and `boot` run only on the `image-builder` pool.

5. **Check it before you push.**

   ```sh
   launchway validate .launchway/pipeline.yaml
   ```

   You will see the planned steps in order (`checkout`, `os`, `disk`, `boot`, `production`) and the rings of `production`: `canary` (1 server), then `rest` (5 servers, one at a time, after a Clearance).

6. **Push and watch.** The Flight page shows the build, the boot test's console log, and for `production` one row per server with its state: drained, staged, rebooting, checked, admitted. The load balancer's weights and session counts are shown beside each row.

7. **Give the Clearance.** After the canary's bake time, `production` waits for a Clearance. Compare the canary's checks with the old servers' on the page, then approve. In an Organization with separation of duties, the person who pushed cannot approve.

8. **Roll back.** On the environment, choose Roll back and give a reason. The rollback is a new Launch of the previous digest: each server is drained, returns to its previous deployment, reboots and is checked. A rollback is never held by a window, a freeze or a Clearance.

## What you should see

- Every server of `web` reports the promoted digest as booted, and the environment shows which Flight and commit built it.
- At no moment were two servers out of the load balancer at once.
- The ledger lists every command run on every server, with the Flight, the exit status and no secret value.
- The software graph answers "which servers run this digest, built from which commit, with which findings".

## What can go wrong

| Symptom | Cause | Fix |
|---|---|---|
| `boot` fails at once with "no hardware virtualization". | The `image-builder` Station's machine has none. Emulation is not accepted. | Run that Station on a machine with hardware virtualization ([IMG-4](../architecture/machines/images.md#invariants)). |
| `production` is refused before any server is touched. | The probe found a missing permission, capacity or store; the refusal names it. | Fix what is named and start again ([FLT-8](../architecture/machines/index.md#invariants)). |
| A server fails with "host key changed". | The server's host key differs from the pinned one. | Confirm the change is expected, then update the pinned key on the fleet ([FLT-3](../architecture/machines/index.md#invariants)). |
| A server is not admitted after reboot. | It booted another digest, or its check failed. The rollout stops and touched servers return. | Read the server's console and check results ([IMG-6](../architecture/machines/images.md#invariants), [FLT-6](../architecture/machines/index.md#invariants)). |
| A server shows as unreachable. | It did not answer. It counts as not compliant, never as healthy. | Bring it back; the next rollout includes it ([FLT-9](../architecture/machines/index.md#invariants)). |
| The build is refused with a baked host key. | The image contains an SSH host private key. | Remove it; host keys are generated on first boot ([IMG-7](../architecture/machines/images.md#invariants)). |

## What an enterprise adds

The same pipeline, with layers on top: more rings with bake times and a Clearance per ring, change windows in the site's time zone, a restricted command mode, the certificate authority's key in the customer's key service, inventories read from hypervisors and clouds, base images watched for new digests with rebuilds started by new advisories, and patch evidence per server.

## Next

- [Machines and images](../concepts/next/machines.md): what the module guarantees.
- [Machines and fleets](../architecture/machines/index.md) and [Images](../architecture/machines/images.md): the design in full.
- [Adopt and convert machines](../architecture/machines/adopt.md): bring an existing server under management first.
