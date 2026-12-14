---
title: "Adopt and convert machines"
level: architecture
status: next
question: "How will an existing machine be discovered, captured as configuration and brought under management without being changed, and how will a server be converted to an image-based operating system?"
---

# Adopt and convert machines

**In short.** Discovery will read a machine with a listed set of read-only commands, name its secrets without reading them, and store what it found as a document. From that document the platform will propose configuration code as a pull request, and the machine will count as managed only after that code, run in check mode, reports zero changes twice in a row. Converting a server to an image-based operating system will be a staged plan proved in a throwaway virtual machine, and its final switch will need a person's Clearance against a checklist.

::: warning Planned
Nothing on this page is built. It is the specification that the discovery and conversion steps are written against. Every invariant on it is planned, and a name in a code span is a planned spelling, not an identifier that exists in the repository.
:::

**Up:** [Machines and fleets](index.md)  
**Down:** [Images](images.md) · [Delivery: infrastructure as code](../pipelines/delivery.md#infrastructure-as-code)

## Problem and scope

Most customers arrive with machines that were set up by hand, over years, by people who may have left. Nobody can say exactly what is installed or changed on them, so nobody dares to manage them with code: the first run of a playbook written from memory changes things nobody intended. The same machines are the ones a team would most like to move to an image-based operating system, and the move is the riskiest change a server can take.

Two paths share one chain. **Adopt** takes a machine as it is and brings it under configuration management, with proof, without changing it. **Convert** takes the same understanding and turns the machine into an image-based one. Convert needs adopt's discovery; adopt does not need convert.

| Who | What they get |
|---|---|
| One developer or a small office | Discover the one server they have, read what is on it in plain words, receive a starter repository as a pull request, and turn on apply when the proof passes. |
| An enterprise | Discovery across hundreds of machines, a common baseline and each machine's differences, proposed groups, a drift check on a schedule, and conversion plans held to a checklist with a Clearance. |

## Invariants

| Id | Property | Will be held by | Test that must fail it | Status |
|---|---|---|---|---|
| ADP-1 | Discovery writes nothing to the machine. It runs only the commands it lists before it starts, as an unprivileged account, and elevates only for an allow-list of exact commands that a person installed. Any other elevated command is refused. | The `discover` step's fixed command list and the allow-list file it prints. | Change the step to run one more elevated command: the Station refuses it. | Planned |
| ADP-2 | A secret found by discovery is named, never read into the document: a private key, a password hash, a wireless key, a token file or a credentials file is recorded by path, mode and owner only. A file's content is read only if its path is on the content allow-list and it passes the secret scanner. | Detection by name and first line; the content allow-list is a reviewed setting. | Place a token in an allowed configuration file: the document lists the file as "content not read" and holds no value. | Planned |
| ADP-3 | Generated configuration is proposed as a pull request on a branch the person names. It is never pushed to a protected branch. | The generator writes through the same path as any writer; branch rules apply ([GIT-6](../git/index.md#invariants)). | Point the generator at a protected branch: refused. | Planned |
| ADP-4 | A machine counts as managed only after check mode reports zero changes on two consecutive runs. Until then, an apply step for that machine is refused. | Machine state `understood` set by the check results; `config-run` in apply mode checks it. | Apply to a machine with one zero-change run: refused. | Planned |
| ADP-5 | Drift found by a scheduled check is never corrected silently. The report offers an apply Flight or a pull request that updates the code. | The drift check runs in check mode only. | A drifted machine is unchanged after the drift check. | Planned |
| ADP-6 | A conversion's final switch needs a Clearance from a person, with the checklist attached and every item answered yes. It is never started by a schedule, an automated agent or a drift check. | The final switch step requires a Clearance whose rule names people; agents cannot decide Clearances. | Start a final switch from a schedule: refused. | Planned |
| ADP-7 | The assistant that explains a discovery document reads only the redacted document, applies nothing, and proposes changes only as pull requests. | Its permission set holds read on documents and propose on repositories. | Ask the assistant to apply: no operation exists for it. | Planned |
| ADP-8 | A discovery document is customer content. It is stored where the Organization's placement puts customer content, including behind the customer's Station. | Placement per content kind ([Storage placement](../../concepts/next/storage-placement.md)). | Under a customer-side placement, the hosted store holds no document bytes. | Planned |

## Components

| Component | Planned path | Responsibility |
|---|---|---|
| Discovery step | the native library: `discover` | The listed read-only commands, the allow-list file, redaction. |
| Documents | `modules/machines/adopt` | The current configuration document per machine, versioned by run; baseline and differences across machines. |
| Generator | `modules/machines/adopt/generate` | Starter repository, the not-managed list, the conversion's container build file and remaining configuration. |
| Proof | `modules/machines/adopt` | Check-mode results, the `understood` state, the drift schedule. |
| Conversion plan | `modules/machines/convert` | The staged plan, the state plan page, the checklist Clearance. |

```mermaid
%% alt: Discovery reads a machine through a Station and stores a redacted document; the generator proposes a pull request; check mode proves zero changes; only then is apply allowed, and conversion builds on the same document.
flowchart LR
  M["existing machine"]
  T["Station: discover step"]
  D["redacted document"]
  G["generator"]
  PR["pull request"]
  C["check mode run, twice"]
  A["apply allowed"]
  V["conversion plan"]
  T -- "listed read-only commands" --> M
  T -- "facts, names of secrets, no values" --> D
  D -- "baseline and differences" --> G
  G -- "starter repository" --> PR
  PR -- "merged code" --> C
  C -- "zero changes twice" --> A
  D -- "extra facts: boot, disks, modules" --> V
```

*Figure: nothing is applied to a machine until code generated from what it is has been shown to change nothing.*

## Mechanism

```mermaid
%% alt: A person starts discovery, the Station lists and runs read-only commands, the server stores the redacted document, the generator opens a pull request, and two check-mode runs with zero changes mark the machine understood.
sequenceDiagram
  participant P as Person
  participant S as Server
  participant T as Station
  participant M as Machine
  P->>S: start discover for machine, read the command list
  T->>S: claim the step
  T->>M: run listed read-only commands
  T->>T: detect secrets by name, redact, scan allowed content
  T->>S: store document version (placement applies)
  S->>S: generate starter repository, open pull request
  P->>S: review and merge
  T->>M: config-run in check mode, twice
  T->>S: zero changes on both runs
  S->>S: mark machine understood, allow apply
```

*Figure: the machine is only read until a person has reviewed the generated code and two check runs prove it describes the machine.*

### Discover

The discovery step reads facts (operating system, kernel, processor, memory, virtualization, image status), packages and their sources, enabled services and timers, listening ports and their owning services, accounts and groups (names and elevation rules, never password hashes), the SSH daemon's effective settings, storage (mounts, block devices, volumes), network (addresses, routes, name resolution, connection profiles without their keys), firewall rules, kernel parameters and modules, scheduled work, containers, files changed from their packages' defaults, and certificates (subject, issuer, expiry). Before it starts it shows how many commands will run and how many elevated: "41 read-only commands will run as `adopt`, 6 of them elevated."

### Understand

Each run stores a document per machine, versioned by run and redacted, shown as a page with one tab per area, the commands that produced it and what was not read and why. Across machines the platform computes the common baseline, each machine's differences from it, and proposed groups ("these three machines differ from the others only in the web packages"), which a person accepts or edits. The assistant may explain a document in plain words and point out oddities: a file anyone can write, an open port with no owning service, an expired certificate (ADP-7).

### Generate

The generator writes a starter repository: an inventory with host key fingerprints for pinning, variables per group and per machine, roles for packages, services, users, SSH, firewall, kernel parameters and changed files that passed the scanner, a pipeline whose apply step is off, and a not-managed list. Its rules: declarative and repeatable tasks; only differences from the distribution's defaults; no secrets (each secret-bearing file is listed with a pointer to add a secret reference); stable ordering so a new discovery gives a small difference; anything uncertain is a comment and an entry in the not-managed list, never a guess. Application data, databases and container volumes are listed, never captured.

### Prove and manage

Check mode runs the merged code against the machine with differences shown per task. A person fixes the code, accepts that the code is right and the machine is not (the difference becomes the first real change), or removes the task and lists it as not managed. Two consecutive runs with zero changes mark the machine `understood` (ADP-4). Apply then runs in batches with a health check between them, and with a Clearance in a protected environment, the check-mode difference attached. A scheduled check reports drift from then on (ADP-5).

### Convert to an image-based operating system

| Stage | What happens |
|---|---|
| 1. Discover | As above, plus boot mode, boot signature checking, disk layout, disk encryption, kernel modules built outside the kernel, drivers, fixed addresses and anything tied to the machine's identity. |
| 2. Express as an image | A container build file for what is the same on every machine and does not change at run time, and remaining configuration for what is per machine or secret, both in one pull request. |
| 3. Prove in a throwaway virtual machine | Build, scan, sign and boot the image; run the remaining configuration against it; run the machine's own checks, with a copy of its data where possible, never the original. |
| 4. Plan the state | For configuration, persistent state, data volumes, disk encryption, kernel modules (built into the image for a pinned kernel, or the image is not offered), drivers and the machine's identity. |
| 5. Switch over | Preferred: install to a spare disk and keep the old system able to boot. In place: only with an out-of-band console, a verified backup of the boot partitions and a rehearsed return. Either way, a Clearance with the checklist (ADP-6). |
| 6. Afterwards | Updates are image switches ([Images](images.md#image-based-operating-systems)); remaining configuration keeps per-machine state, and the drift check watches it. |

The checklist: discovery complete and no secret read; the image builds reproducibly, is scanned and signed, and its kernel is pinned with its modules; the image booted in a throwaway virtual machine with a copy of the data and passed the owner's checks; a state plan exists; a full backup exists and a restore was tested; an out-of-band console works; the old system can still boot or its boot entry is saved and the return rehearsed; a time box, a window and a named person who decides to go back; everyone who depends on the machine has accepted the downtime.

## Data model

```mermaid
%% alt: A machine has discovery documents per run; a baseline compares documents of a group; check results lead to the understood state; a conversion plan belongs to a machine and has checklist answers.
erDiagram
  MACHINES ||--o{ DISCOVERY_DOCUMENTS : "one per run"
  BASELINES ||--o{ DISCOVERY_DOCUMENTS : "compares"
  MACHINES ||--o{ CHECK_RESULTS : "changed count per run"
  MACHINES ||--o| CONVERSION_PLANS : "staged plan"
  CONVERSION_PLANS ||--o{ CHECKLIST_ANSWERS : "one per item"
```

*Figure: the `understood` state is derived from stored check results, not set by hand; every table is walled.*

| Planned schema | Tables |
|---|---|
| `machines` | `discovery_documents` (content placed per the Organization's policy), `baselines`, `check_results`, `not_managed_items`, `conversion_plans`, `checklist_answers` |

## Failure modes

| Situation | What happens |
|---|---|
| The elevation allow-list is not installed | Elevated facts are listed as not read, with the reason; discovery still completes. |
| Check mode never reaches zero changes | The machine stays not understood; apply stays off; the remaining differences are listed per task. |
| A conversion's boot test fails | The plan stops at stage 3; nothing touches the machine. |
| A kernel module cannot be built for the image's kernel | The image is not offered; the plan names the module. |

## Limits

| Limit | Planned default |
|---|---|
| Consecutive zero-change runs to be understood | 2 |
| Drift check schedule | Daily |
| Discovery documents kept per machine | 20 versions |

## Trade-offs

| Decision | Rejected | Why | Cost accepted |
|---|---|---|---|
| Prove zero changes before apply. | Apply generated code at once. | The first apply of untested code is the change nobody intended. | Adoption takes more runs. |
| Name secrets, never read them. | Capture secrets into the configuration. | A discovery document must be safe to store and show. | A person adds secret references by hand. |
| Spare disk preferred for conversion. | In place by default. | The old system can still boot. | A disk and a boot order change. |

## Verification

Not built. The acceptance test for adoption configures a container machine by hand, discovers it, generates code, runs check mode and expects zero changes. Conversion is tested end to end only on throwaway virtual machines.

## Known limits

Discovery does not manage secrets, application data, databases, container volumes or anything the configuration tool has no module for; it lists them. It does not read configuration inside applications. A document is a snapshot; a new discovery is a new version, and the difference between two versions is the machine's drift from itself. In-place conversion depends on the operating system's own installer for existing roots, which is newer than the spare-disk path; it is offered only behind a stronger warning.
