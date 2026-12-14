---
title: "Images"
level: architecture
status: next
question: "How will container images, machine images and image-based operating systems be built, proved, signed and rolled out, with a way back?"
---

# Images

**In short.** Every image will be built once by a Flight, scanned, given a bill of materials and provenance, signed, and stored by digest; it will then be promoted through environments by that digest and never rebuilt per environment. An image-based operating system will be a container image a machine boots from: a machine stages it, reboots into it, reports the digest it booted, and keeps the previous deployment to return to. No operating system image will be offered to a machine until it has booted in a throwaway virtual machine and passed its checks.

::: warning Planned
Nothing on this page is built. It is the specification that the image steps and the machines module are written against. Every invariant on it is planned, and a name in a code span is a planned spelling, not an identifier that exists in the repository.
:::

**Up:** [Machines and fleets](index.md) · [Machines and images](../../concepts/next/machines.md)  
**Down:** [Adopt and convert machines](adopt.md) · [Pipeline execution: images](../pipelines/execution.md#images) · [Roll out an image to a fleet](../../guide/fleet-rollout.md)

## Problem and scope

An image that is rebuilt for each environment is a different image in each one: what was tested is not what runs. An operating system that is patched machine by machine drifts until no two machines are the same and nobody can say which fix reached which machine. A disk image with a baked SSH host key gives every machine built from it the same identity.

Three kinds of image are in scope, with one life: build, prove, sign, store, promote by digest, roll out, return.

| Kind | What it is | Built by |
|---|---|---|
| **Container image** | An image in the standard container image format, run by a container engine or a cluster. | The `image` step ([Pipeline execution: images](../pipelines/execution.md#images)). |
| **Image-based operating system** | A **container image a machine boots from**: the whole operating system, with the application or feature, in the standard container image format. A machine follows it by digest. | The `image` step with `os: bootable`, from a container build file whose base is an operating system base image. |
| **Machine image** | A disk image for a hypervisor, a cloud or bare metal (for example a virtual disk, a raw disk or an installer image). | The `disk-image` step from a container image a machine boots from, or the `machine-image` step that runs an image builder the customer chooses as a tool. |

Out of scope here: how fleets roll out (on [Machines and fleets](index.md)), and converting an installed server to an image-based operating system (on [Adopt and convert machines](adopt.md)).

| Who | What they get |
|---|---|
| One developer | A container build file in the repository and a starter pipeline that builds, scans, signs, makes a virtual disk, boots it in a throwaway virtual machine and stores it; one virtual machine that follows the image. |
| An enterprise | Base images taken in through intake and watched for new digests, rebuilds started by a new base or a new advisory, promotion by digest through environments with Clearances, signature policy carried in the image and enforced by every machine, and evidence of how long each fix took to reach each machine. |

## Invariants

| Id | Property | Will be held by | Test that must fail it | Status |
|---|---|---|---|---|
| IMG-1 | An image is built once. Promotion to another environment moves the same digest; nothing is rebuilt per environment. | Promotion takes a digest, not a source; the environment records the digest. | Promote to production: the digest equals the one tested in staging. | Planned |
| IMG-2 | An image is stored only after it is scanned, its bill of materials and provenance are recorded and it is signed. An unsigned or not scanned image cannot be promoted. | The `image` step's last stage; promotion checks the records. | Push an image to the store outside the step: promotion refuses it. | Planned |
| IMG-3 | An image-based operating system image is offered to no machine until it has booted in a throwaway virtual machine and passed its checks. | The boot test is a required step before `image-switch`; its result is recorded with the console log. | Skip the boot test: the rollout step refuses the digest. | Planned |
| IMG-4 | A boot test runs only with hardware virtualization. On a Station without it, the step fails and says so; software emulation is not accepted as proof. | The probe reports hardware virtualization ([FLT-8](index.md#invariants)). | Run the boot test on a Station without it: the step fails with that cause. | Planned |
| IMG-5 | Steps that need privileged access (making disk images, boot tests) run only on a Station pool of class `image-builder`, which takes only pipelines marked for it, has no route to production networks and holds no credential except the store's push credential by reference. | Pool class and accept rules ([STN-3](../pipelines/execution.md#invariants)). | Send a `disk-image` step to the default pool: no Station there accepts it. | Planned |
| IMG-6 | Machines are told a digest, never a tag. After a switch, the digest the machine reports as booted equals the digest promoted to its environment, or the member fails. | `image-switch` reads back the machine's status. | A machine that booted the previous digest is not admitted. | Planned |
| IMG-7 | A built image with a baked SSH host private key, a baked machine identifier, a baked Station or host agent identity, or files written under the persistent state directory that later images would never update, is refused or flagged at build time. The first two identity findings block by default. | Build-time findings over the image's file system; the operating system's own image lint run as a build step. | Bake a host key into an image: the build fails and names the file. | Planned |
| IMG-8 | Every machine of an image-based fleet enforces signatures with a policy the image itself carries. Rotating the signing key is a gated sequence: an image that trusts both keys reaches every machine before any image is signed only with the new key. | The rotation is a plan whose third step is refused while any machine runs an image that trusts only the old key. | Sign with the new key while one machine still trusts only the old one: refused. | Planned |
| IMG-9 | Image cleanup never removes a digest that an environment runs, that a rollback or a watch period needs, or that a person kept. | A hold on referenced digests, as for Flights ([PIPE-15](../pipelines/index.md#invariants)). | Run cleanup during a watch period: the previous digest stays. | Planned |
| IMG-10 | A machine that rolled itself back after failed boots is not offered the same digest again, and the wave it was in stops. | The host agent reports the local rollback; the planner marks the digest refused for that machine. | Make an image fail to boot: the wave halts after the first machine and the digest is not re-sent. | Planned |
| IMG-11 | A rebuild started by a new base image or a new advisory creates no release when its bill of materials does not differ from the deployed one. | Comparison of bills of materials before release. | A rebuild with an identical package set: no release, a recorded reason. | Planned |
| IMG-12 | Base images, image builder tools and scanner data come from the platform's store through intake; nothing is fetched from a third party at build time. | [STN-14](../pipelines/execution.md#invariants). | Point a build at an outside base image not taken in: the step is refused, naming it. | Planned |

## Components

| Component | Planned path | Responsibility |
|---|---|---|
| Image steps | the native library: `image`, `disk-image`, `machine-image`, `boot-test`, `image-switch` | Build, make disk images, boot test, switch machines. |
| Registry | `modules/registry` | Stores images, charts and disk images by digest in their standard protocols; intake of upstream images. |
| Findings | `modules/findings` | Scans, bills of materials, provenance, signatures, build-time image findings. |
| Image lifecycle | `modules/machines/images` | Promotions by digest, signature policy and key rotation plans, base-image watch, patch evidence. |

```mermaid
%% alt: A Flight builds an image on a build Station, the image-builder pool makes disk images and boot-tests them, the registry stores everything by digest with its findings, and promotion moves one digest to environments where machines switch to it.
flowchart LR
  F["Flight: image step"]
  B["build Station"]
  P["image-builder pool"]
  R["registry (platform store)"]
  FN["findings: scan, bill of materials, signature"]
  E["environment promotion"]
  M["machines"]
  F -- "build and scan" --> B
  B -- "push by digest" --> R
  B -- "scan results, provenance" --> FN
  R -- "digest to boot-test" --> P
  P -- "disk images and boot result" --> R
  R -- "signed, tested digest" --> E
  E -- "switch to digest" --> M
```

*Figure: one digest leaves the build and every later stage moves that digest, so what was tested is what runs.*

## Mechanism

```mermaid
%% alt: The life of an image-based operating system image: build, scan and sign, make a virtual disk, boot it in a throwaway virtual machine, then stage on every machine of a wave and reboot in batches, reading back the booted digest.
sequenceDiagram
  participant F as Flight
  participant B as Build Station
  participant P as image-builder Station
  participant R as Registry
  participant M as Machine
  F->>B: image step with os: bootable
  B->>B: build, lint, scan, bill of materials, sign
  B->>R: push by digest
  F->>P: disk-image and boot-test steps
  P->>R: pull digest, write virtual disk by digest
  P->>P: boot in a throwaway virtual machine, run checks, keep console log
  F->>M: image-switch: stage the digest on every machine of the wave
  M->>M: drain, reboot, report booted digest
  M-->>F: booted digest equals promoted digest, check passes, admitted
```

*Figure: a machine is admitted only when the digest it booted is the digest that passed the boot test.*

### Container images

The `image` step builds from a container build file with the Station's builder, scans before push, writes the bill of materials and provenance, signs, and pushes to the platform's registry or to the customer's own registry when the customer keeps it as the source of truth. A Launch to a cluster carries the digest.

### Image-based operating systems

A container image a machine boots from holds the operating system's read-only part. A machine that follows it:

1. **Stages** the new image: downloads and prepares it with no reboot. A failed download is found before any machine is down.
2. Is **drained**, **reboots** into the staged image, and reports the booted, staged and previous digests.
3. Is **checked**; on failure it **returns** to the previous deployment with a reboot, or rolls itself back after failed boots if the image includes a boot health check (IMG-10).

| Part of the file system | Behavior across images | What the plan decides |
|---|---|---|
| The read-only system part | Comes from the image. | Everything installed must be in the image. |
| Configuration | The image's defaults are merged with local changes on each update. | Which local changes become part of the image, and which stay per machine. |
| Persistent state | Kept across updates and returns; not rolled back with the operating system. | Data directories, container storage and logs; a database migration is not undone by a return. |

A fleet of image-based machines rolls out in rings: one machine, then a share, then the rest, each with a bake time ([FLT-11](index.md#invariants)). A fleet return is a promotion of the previous digest ([FLT-12](index.md#invariants)). The host agent reports drift of a machine's local configuration from the image's defaults, per machine and per fleet.

### Disk images and machine images

The `disk-image` step makes virtual disks, raw disks, installer images and cloud formats from a container image a machine boots from, with an image builder that runs as a step image on the `image-builder` pool (IMG-5). The `machine-image` step runs an image builder the customer chooses, as a tool in a step image; the platform drives its command line and does not include it. Every disk image is stored with its own digest and the digest of the image it came from, and receives the same scan, signature and evidence, so one query covers both kinds.

### Build-time configuration

Configuration-management playbooks that set up what is common to every machine run inside the image build, in a separate build stage, so the tool is not in the shipped image. A lint profile for build-time playbooks flags tasks that need a running system (starting services, changing the host name, writing persistent state, rebooting). Running configuration management against live image-based machines is refused by policy for those pools; a recorded override marks the machine as drifted.

### First boot

| Layer | When | What happens |
|---|---|---|
| Image build | Build | Everything common: packages, services, configuration defaults, trusted keys, the first-boot unit. |
| First boot, before user space | Provisioning | Disks, partitions, disk encryption and file systems, from a provisioning file the platform renders for the pool. |
| First boot, in user space | First boot | Host name, network, SSH host keys and machine identifier generated on the machine, enrollment, the machine's environment. |
| Day two | Always | A new image. Configuration the platform delivers is written only under the platform's own paths. |

A machine enrolls at first boot with a single-use enrollment code bound to a pool and an environment, or with a signed identity from its cloud. The environment is never claimed by the machine itself. Two machines presenting the same key are both quarantined.

### Signing and provenance

Signatures and provenance are made with no setup by the `image` step. Machines verify signatures with a policy carried in the image (IMG-8); a Launch verifies them before it moves a digest. Provenance names the base image by digest, so the base-image watch knows which images to rebuild.

### Patching with evidence

A schedule watches base images for new digests and advisory feeds for new advisories, and re-scans the bill of materials of every deployed digest daily. A rebuild with a changed package set produces a release candidate with a summary of packages changed and advisories fixed (IMG-11), which rolls out like any release. For each finding with a published fix, the platform records the date the fix was published and the date the fixed digest reached each machine. A report states, for an environment, which machines run an approved, signed, scanned image within the Organization's patch deadline, which are at risk, which are past it and which are unreachable; it carries the label "Evidence support. Not a certification or attestation."

## Data model

```mermaid
%% alt: An image has disk images derived from it, signatures, a bill of materials and promotions to environments; machines record the digest they booted.
erDiagram
  IMAGES ||--o{ DISK_IMAGES : "derived, by digest"
  IMAGES ||--o{ SIGNATURES : "signed by key"
  IMAGES ||--|| BILLS_OF_MATERIALS : "recorded at build"
  IMAGES ||--o{ PROMOTIONS : "to an environment"
  IMAGES ||--o{ MACHINE_DEPLOYMENTS : "booted, staged or previous"
```

*Figure: a machine's booted digest joins to the image's signatures, bill of materials and promotions, which is how one query proves what each machine runs; every table is walled.*

| Planned schema | Tables |
|---|---|
| `registry` | `images` (digest unique per repository), `disk_images`, `intake_requests` |
| `findings` | `bills_of_materials`, `signatures`, `image_findings` |
| `machines` | `promotions`, `machine_deployments`, `key_rotations`, `base_watches`, `fix_clocks` |

## Failure modes

| Situation | What happens |
|---|---|
| The boot test times out | The step fails with the console log attached; the digest is not offered (IMG-3). |
| A machine boots the previous digest after a switch | It is not admitted (IMG-6); the rollout stops. |
| A machine rolls itself back | The wave stops and the digest is refused for that machine (IMG-10). |
| The registry is unreachable from a machine | Staging fails before the machine is drained; no machine goes down. |
| A scan could not run | The result is "not run", never a pass ([DLV-10](../pipelines/delivery.md#invariants)); promotion is refused where a scan is required. |

## Limits

| Limit | Planned default |
|---|---|
| Boot test virtual machine | 1 processor, 1 GiB memory, 6 GiB disk |
| Boot test deadline | 10 minutes |
| Free disk on an `image-builder` Station | Three times the image size |
| Previous deployments kept on a machine | 1 |
| Daily re-scan of deployed digests | Once per day |

## Trade-offs

| Decision | Rejected | Why | Cost accepted |
|---|---|---|---|
| Container images that machines boot from are the primary operating system story. | Disk images only. | One digest identifies the whole system, the same tools build and scan it, and the machine keeps its way back. | Distribution coverage is narrower than for disk image builders. |
| A dedicated privileged pool. | Privileged steps on the shared pool. | Making disk images needs raw devices and privileges that must not sit beside ordinary builds. | Customers who make disk images run one more pool. |
| No emulated boot tests. | Accept software emulation. | It is too slow to be a check that runs on every change. | A boot test needs a Station with hardware virtualization. |
| Image builders are driven, not included. | Bundle a builder. | Customers choose their builder; licenses differ. | Each builder needs a step image and a test. |

## Verification

Not built. Tests will build a small operating system image, make a virtual disk, boot it, switch a virtual machine to a new digest, fail a check and watch the machine return by itself; a key rotation test runs the four-image sequence against a fleet of virtual machines.

## Known limits

Container images that machines boot from are most mature for some Linux families; other bases are labeled experimental, and other operating systems use machine images. A reboot is an outage for that machine. Updates without a reboot, sealed and integrity-protected images, and attestation of what a machine booted are not in the first release. A report proves what machines report, not what a compromised machine runs.
