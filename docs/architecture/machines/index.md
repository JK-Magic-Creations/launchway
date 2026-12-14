---
title: "Machines and fleets"
level: architecture
status: next
question: "How will a pipeline deliver to virtual machines and physical servers, in fleets, with rollouts that can stop and return?"
---

# Machines and fleets

**In short.** A fleet will be a named set of machines in an environment, and a Launch to it will be a plan of batches or rings with a drain, a change, a health check and an admission for each machine, run by a Station inside the customer's network. The Station will reach machines over SSH with certificates that live for one batch, or through an outbound-only host agent, and the platform will hold no key to any machine. Every machine will be a node in the software graph, and every command run on it will be an entry in the Organization's ledger.

::: warning Planned
Nothing on this page is built. It is the specification that the machines module is written against. Every invariant on it is planned, and a name in a code span is a planned spelling of a key, a step, a table or a message, not an identifier that exists in the repository.
:::

**Up:** [Machines and images](../../concepts/next/machines.md) · [Architecture](../index.md)  
**Down:** [Images](images.md) · [Adopt and convert machines](adopt.md) · [Delivery](../pipelines/delivery.md) · [Roll out an image to a fleet](../../guide/fleet-rollout.md)

## Problem and scope

Much of what customers run does not run on Kubernetes: virtual machines, physical servers, appliances, servers at a branch office, sites with no route to the internet. Delivering to them has the same needs as delivering to a cluster: a known version, a change that can be watched and stopped, a way back, and a record of what ran where. It has different hazards: a machine can be unreachable, a reboot is an outage for that machine, and a long-lived SSH key on a build server is a key to every machine it can reach.

A **fleet** is a named set of machines in an [environment](../pipelines/delivery.md#environments), with groups, a load balancer membership and facts for each machine. A **machine** is one virtual machine or physical server. The module adds fleets, inventory, rollout plans, traffic control, an SSH certificate authority, configuration-management runs and infrastructure-as-code runs. It is a module on the kernel: its tables are behind [the wall](../tenancy/wall.md), its changes go through the [unit of work](../modules/index.md), and its objects are nodes of the software graph described on [Records](../../concepts/next/records.md).

**Delivery is steps, not modes.** The platform does not have a switch that turns on "virtual machine deployments" or "configuration-management deployments". A pipeline has steps and Clearances; the [native library](../library/index.md#native-library) provides a step for each technique (`fleet-rollout`, `image-switch`, `config-run`, `infra-plan`, `infra-apply`); and the platform stores everything those steps touch: images, packages, charts, configuration content, state and modules. A team that delivers in its own way writes its own step, and the same records, Clearances and rollback rules apply to it.

In scope: fleets and inventory, reaching machines, rollout strategies, traffic and draining, verification and rings, the capability probe, configuration-management runs and the controller role, infrastructure-as-code runs, air-gapped sites, and the three placements. Images (machine images, container images, image-based operating systems, signing) are on [Images](images.md). Taking an existing machine under management, and converting a server to an image-based operating system, are on [Adopt and convert machines](adopt.md). Laptops, phones and tablets are on [Device management](../devices/index.md).

| Who | What they get |
|---|---|
| One developer | One virtual machine named in an environment, reached by a Station on the same network; a native step that copies a release, restarts its service, checks it and returns to the previous release on failure; one Launch at a time; self-approval, recorded. |
| A small office | The same, for the office's few servers, with a setup profile that turns on SSH certificates, recorded commands and a nightly drift check by default. |
| An enterprise | Fleets of thousands of machines across sites and clouds, rings with bake times, Clearances per ring with separation of duties, change windows, an SSH certificate authority whose key stays in the customer's key service, a restricted command mode, load-balancer draining and weights, and evidence of what every machine runs. |

Nothing an enterprise adds changes the step a developer writes. The rings, windows and Clearances are layers on the same Launch.

## Invariants

Every invariant is planned. The "Will be held by" column names the mechanism the code must use; the test column states the test that must fail when the property breaks.

| Id | Property | Will be held by | Test that must fail it | Status |
|---|---|---|---|---|
| FLT-1 | The server never opens a connection to a machine. Only a Station, or the host agent role of the Station program on the machine, reaches a machine. | The server has no SSH client and no machine address it dials; [STN-1](../pipelines/execution.md#invariants). | A server build that can open an SSH session fails the dependency rule. | Planned |
| FLT-2 | No long-lived SSH key is used to reach a machine. Each batch uses a certificate signed by the Organization's SSH certificate authority, valid for at most the batch and at most the planned default, bound to the Flight and to the Station's address. | Certificates issued per batch; the authority's key held on the customer's side. | Reuse a certificate after its batch ends: the machine refuses it. | Planned |
| FLT-3 | A machine's identity is checked before any command: a host certificate from the same authority, or a host key pinned in the inventory. An unknown or changed key fails the step; nothing runs. | Strict host key checking with the pinned set; no "accept new" mode exists. | Change a machine's host key: the step fails before the first command. | Planned |
| FLT-4 | A rollout never takes more than `max_unavailable` members of a fleet out of service at once, and never fewer than the fleet's stated minimum stay in service. | The planner sizes batches from the inventory; a batch starts only when the previous batch's members are admitted or quarantined. | A fleet of 4 with `max_unavailable: 1`: at no moment are two members drained. | Planned |
| FLT-5 | A member is drained before it is changed, and admitted only after its health check passes, both directly and through the load balancer's own health check. | The per-member sequence drain, change, start, check, admit is one state machine. | A member whose check fails is never given weight. | Planned |
| FLT-6 | A failed health check stops the rollout. Every member already changed returns to its previous release, and the failed member stays drained and marked quarantined. Return is never blocked by a policy, a lock, a window or a Clearance requirement. | [DLV-6](../pipelines/delivery.md#invariants); the previous release is kept on each member. | A bad release on a fleet of 6 with batches of 2: after the first failure, the touched members run the previous release. | Planned |
| FLT-7 | Every command run on a machine is a ledger entry with the Flight, the step, the machine, the command text with secret references redacted, the exit status, the duration and the digest of its output, written in the transaction that records the step's result. | The unit of work of the step result. | Run a step; every command it ran has an entry; none holds a secret value. | Planned |
| FLT-8 | Before a plan touches any machine, the Station probes the environment (permissions held, capacity, reachable registries and stores, outbound internet, hardware virtualization). If no strategy fits, the plan is refused, naming the missing permission or capacity. A probe older than the Flight's start is never reused. | The probe result is a typed document stored on the step attempt. | Remove one permission the plan needs: the step is refused before the first change, and the refusal names the permission. | Planned |
| FLT-9 | A machine that does not answer is `unreachable`. It is counted as not compliant in every report and is never left out of a count. | Three-valued member state; reports count every member of the inventory. | Stop one machine of a fleet: the fleet report lists it as unreachable, not as healthy and not as absent. | Planned |
| FLT-10 | In a fleet set to restricted mode, the Station runs only the commands the plan declared. An ad hoc command, or a machine not in the pinned inventory, is refused. | The Station's accept rules ([STN-3](../pipelines/execution.md#invariants)) and the plan's command list. | Ask a restricted fleet to run a command not in the plan: refused and recorded. | Planned |
| FLT-11 | A ring starts only after the previous ring passed its verification and its bake time elapsed. | Ring state on the Launch; the bake time is a column, not a sleep in a step. | Shorten a bake by restarting the server: the ring still waits for the recorded time. | Planned |
| FLT-12 | A fleet rollback is a Launch of the previous version, by digest or release identifier, recorded as its own Launch with its reason. | Rollback is a promotion of a recorded version; [DLV-6](../pipelines/delivery.md#invariants). | Roll back: the environment's history shows two Launches, the second naming the first. | Planned |
| FLT-13 | Every input a machine step uses (an image, a package, configuration content, a module) comes from the platform's store or the customer's own store. Nothing is fetched from a third party when the step runs. At a site with no outbound internet, a step whose inputs are not in the store is refused before it starts, naming them. | [STN-14](../pipelines/execution.md#invariants); intake of upstream content before use. | Reference a package not taken in: the step is refused with the package's name. | Planned |
| FLT-14 | An infrastructure apply runs only the plan its Clearance approved. A plan whose content digest differs needs a new Clearance. | The Clearance binds to the plan's digest; [DLV-15](../pipelines/delivery.md#invariants) holds the state lock. | Change one resource between plan and apply: the apply is refused. | Planned |

## Components

| Component | Planned path | Responsibility |
|---|---|---|
| Fleets and inventory | `modules/machines` | Fleets, machines, groups, identifiers, facts with their source and time, the inventory providers' results. |
| Rollout planner | `modules/machines/rollout` | Strategies, batches, rings, bake times, member states, return and quarantine. |
| Providers | `modules/machines/providers` | Adapters run by a Station inside the environment: inventory, probe, create, replace, retire, import and publish images, health, for static machines, hypervisors, clouds and bare metal. |
| Traffic | `modules/machines/traffic` | Drain, admit and weights through a load balancer's runtime interface; weighted records between sites. |
| SSH certificate authority | `modules/machines/sshca` | Issues user certificates per batch and host certificates; the signing key is used where the Organization's placement says. |
| Infrastructure | `modules/infra` | Infrastructure-as-code state with locks, the module registry, configuration content, inventories and the controller role. |
| Native steps | the native library | `fleet-rollout`, `image-switch`, `config-run`, `infra-plan`, `infra-apply`, `discover`. |

```mermaid
%% alt: The rollout planner on the server sends batches to a Station inside the customer's network; the Station gets a certificate from the authority whose key is on the customer's side, drains members at the load balancer, changes machines and reports results that the planner records with ledger entries.
flowchart LR
  FL["Flight step fleet-rollout"]
  PL["rollout planner (server)"]
  RC["records and ledger"]
  ST["Station (customer network)"]
  CA["SSH certificate authority key (customer side)"]
  LB["load balancer"]
  M["machines of the fleet"]
  ST2["platform store"]
  FL -- "plan request with inventory" --> PL
  ST -- "claims a batch, returns results" --> PL
  PL -- "member states and command entries" --> RC
  ST -- "certificate for this batch" --> CA
  ST -- "drain, admit, weights" --> LB
  ST -- "SSH with certificate: stage, switch, restart, status" --> M
  M -- "images and packages by digest" --> ST2
```

*Figure: the server plans and records, and only the Station, holding a certificate that expires with the batch, touches the machines and the load balancer.*

## Mechanism

```mermaid
%% alt: A rolling rollout: the Station probes, gets a certificate, and for each batch drains members, changes them, checks them directly and through the load balancer, and admits them; a failed check returns every touched member.
sequenceDiagram
  participant S as Server (planner)
  participant T as Station
  participant L as Load balancer
  participant M as Machine
  T->>S: claim step fleet-rollout (outbound)
  S-->>T: plan: batches, strategy, release digest
  T->>T: probe permissions, capacity, stores, refuse if no strategy fits
  T->>T: obtain certificate for batch 1, bound to the Flight
  T->>L: drain member, wait for sessions to end or the drain maximum
  T->>M: stage release, switch, restart
  T->>M: health check directly
  T->>L: admit when the load balancer's check also passes
  T->>S: member result and command entries, with the fence
  S->>S: record member state, start next batch or return all touched members
```

*Figure: a member gets traffic back only after both health checks pass, and a failure returns every member already changed.*

1. A Flight reaches a step that uses `fleet-rollout` with an environment whose target is a fleet. The step takes the environment's lock ([DLV-7](../pipelines/delivery.md#invariants)) and passes the environment's Clearance and window checks.
2. The planner reads the inventory and writes a plan: the strategy, batches or rings, `max_unavailable`, the bake time and the version by digest or release identifier.
3. A Station of a pool that serves the fleet's network claims the step under a lease and a fence ([STN-4](../pipelines/execution.md#invariants)). It runs the probe (FLT-8) and refuses with a named reason if no strategy fits.
4. For each batch, the Station obtains a certificate (FLT-2), checks each machine's identity (FLT-3) and runs the per-member sequence (FLT-5).
5. The Station returns each member's result with its command entries. The planner records member states and decides: next batch, wait for the bake, or return.

### Reaching machines

| Way | When | What runs on the machine |
|---|---|---|
| SSH from a Station | The default: no software on the machine beyond SSH. The Station sits on or beside the fleet's network. | One least-privilege deploy account; elevation only for an allow-list of exact commands, installed as a file a person reviews. |
| Host agent | Machines behind address translation, image-based machines, and fleets where SSH is not wanted. | The host agent role of the Station program, which dials out and accepts only the verbs `stage`, `switch`, `restart`, `status` and `rollback`. |

Both ways run the same verbs, so a plan does not depend on how a machine is reached. Secrets reach a machine only as values resolved by the Station from references ([STN-5](../pipelines/execution.md#invariants)), passed on standard input or in a file in memory-backed storage, never in a command line.

### SSH certificate authority

Each Organization has its own authority. Machines trust it with one line of SSH configuration and a principals file naming the deploy account. A user certificate is issued for one batch, carries the Flight in its key identifier so that the machine's own log joins the ledger, and is bound to the Station's source address. Machines present host certificates signed by the same authority; until a machine has one, its host key is pinned in the inventory. The signing key is held where the Organization's placement says: in the Station's own secret store or in the customer's key service. A hosted service never holds it.

### Inventory

| Source | What it gives |
|---|---|
| The environment's settings | Name, address, port, groups, pinned host key. |
| A hypervisor or cloud provider | Machines read through the provider's interface, run by the Station inside the environment. |
| Configuration-management inventories | Hosts and groups from inventory files and dynamic inventory programs. |
| Infrastructure-as-code outputs | Machines created by an `infra-apply` step, read from the stored state's outputs. |

A discovered machine stays read-only until a way to reach it is added. Every machine has several identifiers (address, host key, machine identifier, provider identifier), unique per Organization per scheme, so a machine seen by two sources is one node. Every fact carries its source and the time it was seen.

### Strategies

| Strategy | How | Way back |
|---|---|---|
| Rolling, in place | Batches of a count or a percentage, with `max_unavailable` and an optional extra member first. | The previous release, kept on each member. |
| Canary weights | Two groups, stable and new, behind one load balancer; weights move in steps with verification between them. | One weight change. |
| Blue-green | A whole new group built from the new image, tested directly, then given the weight; the old group kept for the watch period. | Weights back to the old group. Needs capacity for two fleets. |
| Immutable replace | A new machine from the new image is created, tested and admitted, then the old one is drained and retired. | The old machine, kept until the watch period ends. |
| In-place image switch | An image-based machine stages the new image, is drained, reboots, is checked and admitted. See [Images](images.md#image-based-operating-systems). | The previous deployment, kept on the machine. A reboot is an outage for that machine. |

Immutable strategies are the default where the environment has capacity, because their way back does not change a machine. The probe (FLT-8) decides what fits: a quota too small for a blue-green fleet makes the planner choose a rolling update and say why.

### Traffic and draining

Draining stops new connections to a member and lets existing sessions finish, up to a drain maximum; long-lived connections still open at the maximum are closed and counted on the step. The traffic component drives a load balancer through its runtime interface (state and weight per member, and live session counts), so no configuration reload is needed. Weighted name records move traffic only between sites, because their changes take as long as the records' time to live; the probe warns when that time is long. A message consumer is drained by stopping new deliveries and letting acknowledged messages finish.

### Verification and rings

A `verify` step, or the checks inside `fleet-rollout`, compares the new members with the old members in the same window ([Verification and rollback](../pipelines/delivery.md#verification-and-rollback)). Rings are groups in the inventory (one machine, then a share, then the rest), each with a bake time (FLT-11). An enterprise may require a Clearance before each ring; a developer's rings proceed on verification alone.

### Configuration management

A `config-run` step runs configuration-management playbooks from the repository, or from content stored in the platform, against an inventory, in check mode or apply mode. Reports are parsed into changed, failed and unreachable machines per task ([Infrastructure as code](../pipelines/delivery.md#infrastructure-as-code)). The **controller role** is not a separate product: inventories, credentials by reference, schedules, surveys and Clearances on runs are pipelines, Stations and records. A scheduled check-mode run reports drift per machine, and a drifted machine is never corrected without a Flight that a person started or a schedule a person set. Image-based machines are an exception: on a pool of image-based machines, live configuration changes are refused by policy, and the same playbooks run at image build time instead (see [Images](images.md#build-time-configuration)).

### Infrastructure as code

The platform stores infrastructure-as-code state over the standard HTTP state protocol, with locks and fencing, sealed and classified as secret ([DLV-15](../pipelines/delivery.md#invariants)), and stores modules in a registry that speaks the module registry protocol. An `infra-plan` step writes a plan and a report of what would change; a Clearance binds to that plan's digest; an `infra-apply` step applies exactly that plan (FLT-14). Machines a plan creates join the inventory from the state's outputs. Creating a machine on a given hypervisor or cloud is the work of the customer's infrastructure code or a provider; the fleet model starts from the machines that exist.

### Air-gapped sites

A site with no outbound internet keeps working from the platform's store. Base images, operating system packages, tools and scanner data are mirrored by intake: pulled in by a Station that has a route, scanned, approved and stored. For a site with no route at all, an **offline bundle**, a signed archive of images, packages, the Station program and the plan's inputs, is carried across and verified by digest and signature on import; the import is a ledger entry. The probe reports that the site has no outbound internet, and the planner refuses any step whose inputs are not in the store (FLT-13).

### Placements

| Placement | What runs where |
|---|---|
| Hosted | The server, the store and the records are hosted. Stations run in the customer's network, because only they can reach the machines. |
| Hosted with the customer's content on their side | As above, and the store's content (images, packages, state, discovery documents) and the certificate authority's key are placed behind the customer's Station. |
| Self-hosted | Everything runs on the customer's side, including at an air-gapped site. |

In every placement the platform holds references to secrets, and the Station resolves them ([STN-5](../pipelines/execution.md#invariants)). The main server is the control plane: it holds the fleets, plans, rules, ledger entries and graph nodes. Machines need no server role of their own on the data side, because no machine connects in: the Station, a step runner, reaches them.

### In the software graph

Each fleet, machine, release and Launch is a node. Edges record which release each machine runs since when, which Flight built it from which commit, which image it was built from, and which findings that image has. "What runs where, built from what, with which findings" is a query over these edges, and the answer states the time each fact was seen.

## Data model

```mermaid
%% alt: A fleet has machines; a machine has several identifiers and facts; a rollout belongs to a Launch and has one member row per machine; all tables are walled.
erDiagram
  FLEETS ||--o{ MACHINES : "members"
  MACHINES ||--o{ MACHINE_IDENTIFIERS : "one per scheme"
  MACHINES ||--o{ MACHINE_FACTS : "value, source, seen_at"
  LAUNCHES ||--o| ROLLOUTS : "plan of a fleet Launch"
  ROLLOUTS ||--o{ ROLLOUT_MEMBERS : "state per machine"
  MACHINES ||--o{ ROLLOUT_MEMBERS : "takes part in"
```

*Figure: every member of a rollout is a row with its own state, so a report counts every machine, including the unreachable ones; every table is walled.*

| Planned schema | Tables |
|---|---|
| `machines` | `fleets`, `machines`, `machine_identifiers` (unique per Organization, scheme and value), `machine_facts`, `machine_groups`, `rollouts`, `rollout_members`, `probes`, `ssh_authorities`, `issued_certificates` (identifiers and validity only, never keys) |
| `infra` | `state_workspaces`, `state_versions`, `state_locks`, `modules`, `module_versions`, `config_content`, `inventories`, `config_reports` |

## Failure modes

| Situation | What happens |
|---|---|
| No Station of the fleet's pool is connected | The step waits with the reason up to its pickup time, then fails with cause `no_station`. No machine is touched. |
| A machine does not answer in a batch | It is marked `unreachable`, counted as not compliant (FLT-9), and the batch counts it against `max_unavailable`. |
| A member's health check fails | The rollout stops; touched members return; the member is quarantined (FLT-6). |
| The load balancer's interface is unreachable | No member is drained or changed; the step fails before the first change. |
| The certificate authority's key is unreachable | No certificate is issued; the step fails before the first command. |
| A return itself fails | The Launch ends as `rollback_failed`, the member stays drained, and the failure is shown on the environment. |

## Limits

| Limit | Planned default |
|---|---|
| User certificate lifetime | 5 minutes, or the batch if shorter |
| `max_unavailable` | 1 member |
| Drain maximum | 5 minutes |
| Bake time between rings | 10 minutes |
| Machines in one fleet | 10,000 |
| Kept releases on a member for return | 3 |

Every limit is a visible setting of the Organization or the environment.

## Trade-offs

| Decision | Rejected | Why | Cost accepted |
|---|---|---|---|
| Delivery techniques are native steps. | A product mode per tool. | A mode freezes one way of working; a step can be replaced, wrapped or written by the customer, with the same records. | Each technique needs a maintained native step. |
| SSH certificates per batch. | Long-lived keys stored on the platform. | A stored key is a standing path to every machine; a certificate that expires with the batch is not. | Machines must trust the authority, which is a one-time change per machine. |
| SSH by default, agent when needed. | Agent required everywhere. | Most fleets already allow SSH; an agent is one more program to install and update. | Machines behind address translation need the agent. |
| Immutable strategies preferred. | In place only. | Their way back does not change a machine. | They need spare capacity. |
| Refuse before touching. | Start and fail midway. | A half-changed fleet is the worst state. | The probe adds time to every rollout. |

## Verification

Not built. The module will carry its wall suite, and each provider and traffic adapter a conformance suite: the same plan run against a fake and, where possible, a real small environment, so that behavior is tested to be the same everywhere. FLT-4, FLT-5 and FLT-6 are held by an integration test that drives a fleet of container machines behind a load balancer under load and asserts zero failed requests across a rolling update and a return.

## Known limits

A reboot of an image-based machine is an outage for that machine; spare capacity hides it from users. An in-place strategy's way back is itself a second change to the machine. Creating machines on each hypervisor and cloud is per-platform work done through providers or the customer's infrastructure code. A machine's reports are what the machine says; a compromised machine can report falsely, and attestation of what it booted is not in the first release.
