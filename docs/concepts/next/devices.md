---
title: "Device management"
level: concepts
status: in-development
question: "How will the platform manage phones, tablets, laptops and desktop workstations, and keep a small office safe by default?"
---

# Device management

**In short.** Phones, tablets, laptops and desktop workstations will be enrolled as assets in the same software graph as servers and software, configured by versioned profiles rolled out in rings, and checked by compliance rules that never count a silent device as compliant. Actions that cannot be undone will always need a second person, a hold and a cap. A setup profile will turn on the controls an organization's rules expect, explain each one, and produce the evidence an audit asks for.

::: warning Planned
Nothing on this page is built. It states the design that the device management module is written against; the guarantees are planned.
:::

**Up:** [Product model](../product-model.md)  
**Down:** [Device management architecture](../../architecture/devices/index.md) · [Setup profiles](../../architecture/devices/setup-profiles.md) · [Set up devices for a small office](../../guide/small-office-devices.md)

A **device** is a phone, tablet, laptop or desktop workstation that an Organization manages or tracks. A **configuration profile** is a versioned set of settings, required apps and update rules for a group of devices. Laptops and desktops are reached by a device agent that dials out; phones and tablets through the device management protocols of their operating systems, spoken by a device server. The module runs on the same kernel as pipelines: walled per Organization, every action in the ledger, permissions scoped, devices in the software graph.

## The problem it solves

The person who runs IT for a small medical office usually has no training in the rules the office must follow. Laptops go unencrypted, screens stay unlocked in exam rooms, updates wait for months, and when a laptop is stolen nobody can show what was on it or whether its disk was encrypted. Larger organizations have the opposite problem: a device tool with so much reach that one stolen administrator login can erase every device they own.

## What a person does

| Step | A small office | An enterprise |
|---|---|---|
| Set up | Answer three questions; the profile turns on and explains its controls. | A stricter profile, rules on overrides, separation of duties. |
| Enroll | One command on each laptop, a link on each phone. | Automatic enrollment of organization-owned devices; personal devices with a work profile. |
| Configure | Change a setting on the page; it is recorded. | Profiles reviewed in pull requests, rings, windows per site. |
| Prove | Monthly evidence export, "as of" each device's report. | Readiness per audit, queries over the records. |

## Guarantees

| Guarantee | Meaning | Held by |
|---|---|---|
| No one erases alone | An irreversible action needs a second person, waits out a hold and counts against a cap, even in a one-person Organization. | [DEV-1, DEV-2, DEV-3](../../architecture/devices/index.md#invariants) |
| Silent is not compliant | A device that has not reported is unknown, and unknown never counts as compliant. | [DEV-4](../../architecture/devices/index.md#invariants) |
| Every fact says when | Each fact carries its source and the time it was seen. | [DEV-5](../../architecture/devices/index.md#invariants) |
| Personal devices stay personal | Only the work part of a personal device is managed or seen. | [DEV-7](../../architecture/devices/index.md#invariants) |
| The control plane cannot command an erase alone | The device agent obeys destructive instructions only when signed by a key held on the customer's side. | [DEV-8](../../architecture/devices/index.md#invariants) |
| Every control explains itself | Each control states what it does, why, and which rule it answers; every override is recorded. | [PRF-1, PRF-2](../../architecture/devices/setup-profiles.md#invariants) |
| Evidence, not certificates | Reports are labeled as evidence support and show the time of every fact. | [PRF-6](../../architecture/devices/setup-profiles.md#invariants) |

## How it fits

```mermaid
%% alt: People change profiles in the control plane; the device server speaks the operating systems' protocols to phones and tablets; laptops run a device agent that dials out; results become records in the software graph and the readiness view.
flowchart LR
  P["person or pull request"]
  C["control plane: devices module"]
  D["device server"]
  PH["phones and tablets"]
  L["laptops and desktops: device agent"]
  G["software graph, ledger, readiness"]
  P -- "profile version, Clearance" --> C
  C -- "assignments, cleared commands" --> D
  PH -- "check in, report" --> D
  L -- "dial out, report facts" --> C
  C -- "devices, versions, commands" --> G
```

*Figure: devices talk to the device server or dial out, and the control plane keeps the rules and the records.*

## What it is not

It does not force changes on phones and tablets: their vendors decide when a device acts, so results are "as of" the device's last report. It is not a classroom tool, a web filter or a remote-control tool. It does not certify compliance. Servers and virtual machines are on [Machines and images](machines.md).

## Go deeper

- [Device management architecture](../../architecture/devices/index.md), [Setup profiles](../../architecture/devices/setup-profiles.md).
- [Set up devices for a small office](../../guide/small-office-devices.md).
- [Feature ledger: Device management](../../reference/features/devices.md), the [roadmap](../../roadmap.md) and the decision on the device server in [decisions](../../open-decisions.md#questions-decided-later).
