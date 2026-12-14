---
title: "Machines and images"
level: concepts
status: next
question: "How will the platform deliver to virtual machines and physical servers, and build and roll out machine images, container images and image-based operating systems?"
---

# Machines and images

**In short.** Pipelines will deliver to virtual machines and physical servers as well as to clusters, through native steps that roll out to fleets in batches or rings with a drain, a health check and a way back. Images of every kind will be built once, scanned, signed and promoted by digest; an image-based operating system will be rolled out and returned like a container image. Existing machines will be taken under management by reading them first and proving the generated code changes nothing.

::: warning Planned
Nothing on this page is built. It states the design that the machines module is written against; the guarantees are planned.
:::

**Up:** [Product model](../product-model.md)  
**Down:** [Machines and fleets](../../architecture/machines/index.md) · [Images](../../architecture/machines/images.md) · [Adopt and convert machines](../../architecture/machines/adopt.md) · [Roll out an image to a fleet](../../guide/fleet-rollout.md)

A **fleet** is a named set of machines in an environment. A **machine image** is a disk image for a hypervisor, a cloud or bare metal. An **image-based operating system** is a whole operating system shipped as a container image a machine boots from, which a machine follows by digest and can return from. Machines and images are a module on the same kernel as pipelines: walled per Organization, recorded in the ledger, and present in the software graph.

## The problem it solves

A team that runs servers outside a cluster usually delivers with scripts and a long-lived SSH key on a build machine: the key reaches every server, a failed script leaves half a fleet changed, and nobody can say afterwards which version each server runs. Operating systems patched machine by machine drift apart. Machines set up by hand years ago cannot be put under code because the first run of a playbook written from memory changes things nobody intended.

## What a person does

| Step | One developer or a small office | An enterprise |
|---|---|---|
| Describe | Name a machine or two in an environment. | Fleets from inventories, hypervisors, clouds and infrastructure state. |
| Build | A starter pipeline builds, scans, signs and boot-tests an image. | Base images taken in and watched; rebuilds on new advisories. |
| Roll out | One step: drain, change, check, admit, or return. | Rings, bake times, Clearances per ring, windows, load-balancer weights. |
| Adopt | Discover a server and merge the generated code. | Baselines and differences across hundreds of machines; drift checks. |

## Guarantees

| Guarantee | Meaning | Held by |
|---|---|---|
| No standing key to machines | Each batch uses an SSH certificate that expires with it; the platform holds no key to a machine. | [FLT-1, FLT-2](../../architecture/machines/index.md#invariants) |
| Capacity kept, failures contained | A rollout never takes more members out than allowed, and a failed check returns every touched member. | [FLT-4, FLT-6](../../architecture/machines/index.md#invariants) |
| Refused before touched | A plan the environment cannot carry is refused before any change, naming what is missing. | [FLT-8](../../architecture/machines/index.md#invariants) |
| Unreachable is not healthy | A machine that does not answer is counted as not compliant, never left out. | [FLT-9](../../architecture/machines/index.md#invariants) |
| What was tested is what runs | Images are built once and promoted by digest; machines report the digest they booted. | [IMG-1, IMG-6](../../architecture/machines/images.md#invariants) |
| No untested operating system | An operating system image is offered to no machine before it boots in a throwaway virtual machine. | [IMG-3](../../architecture/machines/images.md#invariants) |
| Adoption changes nothing | A machine is managed only after generated code changes nothing twice in a row. | [ADP-1, ADP-4](../../architecture/machines/adopt.md#invariants) |
| Nothing fetched at run time | Images, packages and content come from the platform's store; an air-gapped site is refused a step whose inputs are missing. | [FLT-13](../../architecture/machines/index.md#invariants) |

## How it fits

```mermaid
%% alt: A Flight's native steps ask the machines module to plan; a Station in the customer's network reaches the machines and the load balancer; images, packages and state come from the platform's store; results become records in the software graph.
flowchart LR
  F["Flight with native steps"]
  MM["machines module"]
  ST["Station (customer network)"]
  M["virtual machines and servers"]
  S["platform store"]
  G["software graph and ledger"]
  F -- "fleet-rollout, image-switch, config-run" --> MM
  ST -- "claims batches, returns results" --> MM
  ST -- "SSH with a batch certificate" --> M
  M -- "images and packages by digest" --> S
  MM -- "machines, releases, commands" --> G
```

*Figure: the module plans and records, the Station is the only part that reaches the machines, and every input comes from the platform's store.*

## What it is not

It is not a mode that turns on "virtual machine deployments": each technique is a step in the native library, and a team may write its own. It does not create machines on every hypervisor and cloud by itself; creation is done by the customer's infrastructure code or a provider. Laptops, phones and tablets belong to device management, a separate module.

## Go deeper

- [Machines and fleets](../../architecture/machines/index.md), [Images](../../architecture/machines/images.md), [Adopt and convert machines](../../architecture/machines/adopt.md), [Delivery](../../architecture/pipelines/delivery.md).
- [Roll out an image to a fleet](../../guide/fleet-rollout.md).
- [Feature ledger: Machines and images](../../reference/features/machines-and-images.md) and the [roadmap](../../roadmap.md).
