---
title: "Feature ledger: Machines and images"
level: reference
status: next
question: "Which capabilities in machines and images are agreed for the rebuild, and where is each specified?"
---

# Feature ledger: Machines and images

**In short.** 52 capabilities in this area, all new: none was a working capability of the original. What the original already did for fleets, images, configuration management and infrastructure state is on [Delivery](delivery.md#launches) and is not repeated here. Every row in this area is planned: specified, not built. A row does not describe working software. The outcomes and statuses are explained on the [feature ledger](../feature-ledger.md).

**Up:** [Feature ledger](../feature-ledger.md)

### Fleets and inventory

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Fleets: named sets of machines in an environment, with groups, load balancer membership and facts per machine | New | [Machines and fleets: Problem and scope](../../architecture/machines/index.md#problem-and-scope) | Planned |
| Inventory read from infrastructure-as-code state outputs, so machines an apply creates join the fleet | New | [Machines and fleets: Inventory](../../architecture/machines/index.md#inventory) | Planned |
| Several identifiers per machine, unique per Organization and scheme, so a machine seen by two sources is one node | New | [Machines and fleets: Inventory](../../architecture/machines/index.md#inventory) | Planned |
| Every machine fact carries its source and the time it was seen | New | [Machines and fleets: Inventory](../../architecture/machines/index.md#inventory) | Planned |
| Discovered machines stay read-only until a way to reach them is added | New | [Machines and fleets: Inventory](../../architecture/machines/index.md#inventory) | Planned |
| A machine that does not answer is counted as unreachable and not compliant, never left out | New | [Machines and fleets: Invariants](../../architecture/machines/index.md#invariants) | Planned |
| A conformance suite per provider and traffic adapter, run against a fake and a small real environment | New | [Machines and fleets: Components](../../architecture/machines/index.md#components) | Planned |

### Reaching machines

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Outbound-only host agent role of the Station program for machines behind address translation and image-based machines, with the same verbs as SSH | New | [Machines and fleets: Reaching machines](../../architecture/machines/index.md#reaching-machines) | Planned |
| SSH certificate authority per Organization; user certificates valid for one batch, bound to the Flight and the Station's address | New | [Machines and fleets: SSH certificate authority](../../architecture/machines/index.md#ssh-certificate-authority) | Planned |
| Host certificates signed by the same authority, replacing per-host pinned keys | New | [Machines and fleets: SSH certificate authority](../../architecture/machines/index.md#ssh-certificate-authority) | Planned |
| Certificate authority key held in the Station's secret store or the customer's key service, never by a hosted service | New | [Machines and fleets: SSH certificate authority](../../architecture/machines/index.md#ssh-certificate-authority) | Planned |
| One least-privilege deploy account with elevation only for an allow-list of exact commands | New | [Machines and fleets: Reaching machines](../../architecture/machines/index.md#reaching-machines) | Planned |
| Restricted fleet mode that runs only the commands a plan declared | New | [Machines and fleets: Invariants](../../architecture/machines/index.md#invariants) | Planned |

### Rollout

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Blue-green fleets with the old group kept for the watch period | New | [Machines and fleets: Strategies](../../architecture/machines/index.md#strategies) | Planned |
| Immutable replace: create from the new image, test, admit, then retire the old machine | New | [Machines and fleets: Strategies](../../architecture/machines/index.md#strategies) | Planned |
| Rings with bake times, and an optional Clearance per ring | New | [Machines and fleets: Verification and rings](../../architecture/machines/index.md#verification-and-rings) | Planned |
| Capability probe of permissions, capacity, stores and virtualization before a plan touches anything, with a refusal that names what is missing | New | [Machines and fleets: Invariants](../../architecture/machines/index.md#invariants) | Planned |
| The planner picks the safest strategy the environment's capacity allows and says why | New | [Machines and fleets: Strategies](../../architecture/machines/index.md#strategies) | Planned |
| Fleet rollback is a Launch of the previous version, recorded as its own Launch | New | [Machines and fleets: Invariants](../../architecture/machines/index.md#invariants) | Planned |
| Delivery techniques are native steps (fleet rollout, image switch, configuration run, infrastructure plan and apply), not product modes | New | [Machines and fleets: Problem and scope](../../architecture/machines/index.md#problem-and-scope) | Planned |

### Traffic and draining

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Admission only after the member's own check and the load balancer's check both pass | New | [Machines and fleets: Invariants](../../architecture/machines/index.md#invariants) | Planned |
| Long-lived connections still open at the drain maximum closed and counted on the step | New | [Machines and fleets: Traffic and draining](../../architecture/machines/index.md#traffic-and-draining) | Planned |
| Weighted name records between sites, with a warning on long record lifetimes | New | [Machines and fleets: Traffic and draining](../../architecture/machines/index.md#traffic-and-draining) | Planned |
| Message consumers drained by stopping new deliveries and finishing acknowledged ones | New | [Machines and fleets: Traffic and draining](../../architecture/machines/index.md#traffic-and-draining) | Planned |

### Images

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Image-based operating systems as container images that machines boot from, built from a container build file | New | [Images: Image-based operating systems](../../architecture/machines/images.md#image-based-operating-systems) | Planned |
| A machine that rolled itself back after failed boots is not offered the same digest again, and the wave stops | New | [Images: Invariants](../../architecture/machines/images.md#invariants) | Planned |
| Drift of a machine's local configuration from its image's defaults reported per machine and per fleet | New | [Images: Image-based operating systems](../../architecture/machines/images.md#image-based-operating-systems) | Planned |
| Disk images (virtual disks, raw disks, installer images, cloud formats) made from an operating system image on a dedicated privileged Station pool | New | [Images: Disk images and machine images](../../architecture/machines/images.md#disk-images-and-machine-images) | Planned |
| Machine images from an image builder the customer chooses, driven as a tool in a step | New | [Images: Disk images and machine images](../../architecture/machines/images.md#disk-images-and-machine-images) | Planned |
| Build-time findings for baked SSH host keys, machine identifiers, Station identities and writes to persistent state | New | [Images: Invariants](../../architecture/machines/images.md#invariants) | Planned |
| Image cleanup never removes a digest in use, needed for rollback or kept by a person | New | [Images: Invariants](../../architecture/machines/images.md#invariants) | Planned |

### Signing and provenance

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Scan, bill of materials, provenance and signature made by the image step with no setup | New | [Images: Signing and provenance](../../architecture/machines/images.md#signing-and-provenance) | Planned |
| Machines enforce signatures with a policy carried in the image | New | [Images: Signing and provenance](../../architecture/machines/images.md#signing-and-provenance) | Planned |
| Signing key rotation across a fleet as a gated sequence that refuses the new key while any machine trusts only the old one | New | [Images: Invariants](../../architecture/machines/images.md#invariants) | Planned |
| Base images watched for new digests and advisories; a rebuild with no package change creates no release | New | [Images: Patching with evidence](../../architecture/machines/images.md#patching-with-evidence) | Planned |
| Daily re-scan of every deployed digest's bill of materials | New | [Images: Patching with evidence](../../architecture/machines/images.md#patching-with-evidence) | Planned |
| Patch evidence: fix publication date against the date the fixed digest reached each machine, with compliant, at risk, past deadline and unreachable counts | New | [Images: Patching with evidence](../../architecture/machines/images.md#patching-with-evidence) | Planned |

### Configuration management and infrastructure as code

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Configuration-management content stored by the platform and served in its standard form | New | [Machines and fleets: Configuration management](../../architecture/machines/index.md#configuration-management) | Planned |
| Scheduled check-mode drift reports; a drifted machine is never corrected without a Flight a person started or scheduled | New | [Machines and fleets: Configuration management](../../architecture/machines/index.md#configuration-management) | Planned |
| Live configuration changes refused by policy on pools of image-based machines | New | [Machines and fleets: Configuration management](../../architecture/machines/index.md#configuration-management) | Planned |
| Machines created by an apply join the inventory from the state's outputs | New | [Machines and fleets: Infrastructure as code](../../architecture/machines/index.md#infrastructure-as-code) | Planned |

### Adopt and convert

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Secrets found by discovery named by path, mode and owner, never read | New | [Adopt and convert machines: Invariants](../../architecture/machines/adopt.md#invariants) | Planned |
| A versioned, redacted configuration document per machine, with what was not read and why | New | [Adopt and convert machines: Understand](../../architecture/machines/adopt.md#understand) | Planned |
| Common baseline, per-machine differences and proposed groups across machines | New | [Adopt and convert machines: Understand](../../architecture/machines/adopt.md#understand) | Planned |
| An assistant explains a discovery document and proposes changes only as pull requests | New | [Adopt and convert machines: Invariants](../../architecture/machines/adopt.md#invariants) | Planned |
| Conversion of an installed server to an image-based operating system as a staged plan proved in a throwaway virtual machine | New | [Adopt and convert machines: Convert to an image-based operating system](../../architecture/machines/adopt.md#convert-to-an-image-based-operating-system) | Planned |
| Conversion final switch needs a person's Clearance with a checklist; never started by a schedule or an agent | New | [Adopt and convert machines: Invariants](../../architecture/machines/adopt.md#invariants) | Planned |

### Sites and placement

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Air-gapped sites served from mirrors taken in through intake | New | [Machines and fleets: Air-gapped sites](../../architecture/machines/index.md#air-gapped-sites) | Planned |
| Signed offline bundles of images, packages, the Station program and a plan's inputs, verified on import | New | [Machines and fleets: Air-gapped sites](../../architecture/machines/index.md#air-gapped-sites) | Planned |
| A step whose inputs are not in the store is refused before it starts at a site with no outbound internet | New | [Machines and fleets: Invariants](../../architecture/machines/index.md#invariants) | Planned |
| Every capability in three placements: hosted, hosted with the customer's content on their side, or self-hosted | New | [Machines and fleets: Placements](../../architecture/machines/index.md#placements) | Planned |
| Fleets, machines, releases and Launches as nodes of the software graph: what runs where, built from what, with which findings | New | [Machines and fleets: In the software graph](../../architecture/machines/index.md#in-the-software-graph) | Planned |
