---
title: "Feature ledger: Device management"
level: reference
status: next
question: "Which capabilities in device management are agreed for the rebuild, and where is each specified?"
---

# Feature ledger: Device management

**In short.** 46 capabilities in this area, all new: none was a working capability of the original. Setup profiles and audit teaching for pipelines, which the original had, are on [Delivery](delivery.md#policies-and-standing-checks); the rows here extend them to devices, sign-in and evidence. Every row in this area is planned: specified, not built. A row does not describe working software. The outcomes and statuses are explained on the [feature ledger](../feature-ledger.md).

**Up:** [Feature ledger](../feature-ledger.md)

### Enrollment and inventory

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Every phone, tablet, laptop and desktop workstation enrolled as an asset in the software graph with servers and software | New | [Device management: In the software graph](../../architecture/devices/index.md#in-the-software-graph) | Planned |
| Enrollment life cycle from invited to enrolled, unenrolled, lost, erased or retired, with every change in the device's history | New | [Device management: Enrollment](../../architecture/devices/index.md#enrollment) | Planned |
| Laptops and desktops enroll with one command and a single-use code; the device agent creates its own key | New | [Device management: Enrollment](../../architecture/devices/index.md#enrollment) | Planned |
| Phones and tablets enroll by link, code or the vendors' automatic enrollment programs for organization-owned devices | New | [Device management: Enrollment](../../architecture/devices/index.md#enrollment) | Planned |
| Several identifiers per device, unique per Organization and scheme, so a re-enrolled device is one asset | New | [Device management: Invariants](../../architecture/devices/index.md#invariants) | Planned |
| Every device fact carries its source and the time it was seen, and every view says "as of" | New | [Device management: Invariants](../../architecture/devices/index.md#invariants) | Planned |
| Edges from each device to installed software with versions, to the applied profile version and to licenses | New | [Device management: In the software graph](../../architecture/devices/index.md#in-the-software-graph) | Planned |
| Control levels (agent, supervised, work profile, inventory only) decide what may be managed and seen | New | [Device management: Control levels](../../architecture/devices/index.md#control-levels) | Planned |
| Personal devices: only the work part managed, no full erase, no list of personal apps; location off unless turned on | New | [Device management: Invariants](../../architecture/devices/index.md#invariants) | Planned |

### Reaching devices

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Device agent role of the Station program for the major desktop operating systems, dialing out | New | [Device management: Two ways to reach a device](../../architecture/devices/index.md#two-ways-to-reach-a-device) | Planned |
| The device management protocols of the mobile and desktop operating systems, through the vendors' push channels | New | [Device management: Two ways to reach a device](../../architecture/devices/index.md#two-ways-to-reach-a-device) | Planned |
| A device server (working name) as its own role: the only part devices talk to, holding push credentials and the device certificate authority's keys, sized for millions of devices | New | [Device management: The device server](../../architecture/devices/index.md#the-device-server) | Planned |
| The device server runs beside the main server by default, or on the customer's side to keep device keys there | New | [Device management: The device server](../../architecture/devices/index.md#the-device-server) | Planned |
| The device server and the control plane never share credentials | New | [Device management: Invariants](../../architecture/devices/index.md#invariants) | Planned |
| A driver per platform with a capability table: actions, irreversible flags, control levels, report latency and quotas | New | [Device management: Components](../../architecture/devices/index.md#components) | Planned |
| Vendor rate limits slow a rollout and never fail a ring | New | [Device management: Invariants](../../architecture/devices/index.md#invariants) | Planned |
| Vendor credentials with expiry, a named person who renews them, and a warning before expiry | New | [Device management: Invariants](../../architecture/devices/index.md#invariants) | Planned |

### Profiles and rollout

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Configuration profiles: encryption with recovery key escrow, screen lock, passcode rules, update deadlines, required and forbidden apps, network and certificate settings | New | [Device management: Configuration profiles](../../architecture/devices/index.md#configuration-profiles) | Planned |
| Profiles kept in the platform or as files in a repository, reviewed in pull requests like code | New | [Device management: Configuration profiles](../../architecture/devices/index.md#configuration-profiles) | Planned |
| Targets as CEL rules over facts, evaluated again as facts change, with an expected size that holds a large change for a person | New | [Device management: Configuration profiles](../../architecture/devices/index.md#configuration-profiles) | Planned |
| Profile versions rolled out as Launches in rings, inside windows in each site's time zone, with Clearances where required | New | [Device management: Mechanism](../../architecture/devices/index.md#mechanism) | Planned |
| Rings pass on the share of reporting devices that are healthy and the share that is silent, never waiting for every device | New | [Device management: Invariants](../../architecture/devices/index.md#invariants) | Planned |
| Required apps from the platform's own package store or the vendors' stores with licenses; packages taken in and scanned first | New | [Device management: Apps and updates](../../architecture/devices/index.md#apps-and-updates) | Planned |
| Operating system updates in slower, gated rings with deadlines | New | [Device management: Apps and updates](../../architecture/devices/index.md#apps-and-updates) | Planned |
| A stated way back for each kind of change, and none claimed where none exists | New | [Device management: Rollback per kind of change](../../architecture/devices/index.md#rollback-per-kind-of-change) | Planned |

### Compliance

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Compliance rules as CEL conditions over facts | New | [Device management: Compliance](../../architecture/devices/index.md#compliance) | Planned |
| Compliant, not compliant and unknown; unknown never counts as compliant | New | [Device management: Invariants](../../architecture/devices/index.md#invariants) | Planned |
| Compliance results usable by sign-in rules and Clearances | New | [Device management: Compliance](../../architecture/devices/index.md#compliance) | Planned |

### Actions and safety

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Lock, message, locate, restart, re-apply and remove an app, each recorded | New | [Device management: Actions](../../architecture/devices/index.md#actions) | Planned |
| Lost-device action: lock with a contact message first, erase only through its rules | New | [Device management: Actions](../../architecture/devices/index.md#actions) | Planned |
| Irreversible actions decided by the driver's table, always needing a second person, also in a one-person Organization | New | [Device management: Invariants](../../architecture/devices/index.md#invariants) | Planned |
| A hold before an irreversible action is sent, can be canceled until sent, with the holder and owners told at once | New | [Device management: Invariants](../../architecture/devices/index.md#invariants) | Planned |
| Caps per hour and per day on irreversible actions, and no emergency path to erase more than one device | New | [Device management: Invariants](../../architecture/devices/index.md#invariants) | Planned |
| Commands with expiry and states from requested to done, failed, expired or canceled | New | [Device management: Actions](../../architecture/devices/index.md#actions) | Planned |
| Destructive instructions obeyed by the agent only with a signature from a key the platform operator does not hold | New | [Device management: Invariants](../../architecture/devices/index.md#invariants) | Planned |
| Making an administrator or widening who may clear destructive actions needs a second person | New | [Device management: Invariants](../../architecture/devices/index.md#invariants) | Planned |
| Every enrollment change and command in the ledger with the vendor's operation identifier | New | [Device management: Invariants](../../architecture/devices/index.md#invariants) | Planned |

### Setup profiles, teaching and audits

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Setup questions on size, kind of work and the rules that apply, choosing a profile | New | [Setup profiles: Setup questions](../../architecture/devices/setup-profiles.md#setup-questions) | Planned |
| A small medical office profile that turns on the controls its rules expect | New | [Setup profiles: The small medical office profile](../../architecture/devices/setup-profiles.md#the-small-medical-office-profile) | Planned |
| Every control explains what it does, why and which rule it answers | New | [Setup profiles: Invariants](../../architecture/devices/setup-profiles.md#invariants) | Planned |
| Overrides recorded with who, when and why, and shown as gaps where they fall below a selected audit | New | [Setup profiles: Overrides](../../architecture/devices/setup-profiles.md#overrides) | Planned |
| Rules that forbid overrides of named controls, for an enterprise | New | [Setup profiles: Overrides](../../architecture/devices/setup-profiles.md#overrides) | Planned |
| New profile versions proposed, never applied by themselves | New | [Setup profiles: Invariants](../../architecture/devices/setup-profiles.md#invariants) | Planned |
| A lesson per audit: what it asks, which controls and records answer it, what the organization completes itself | New | [Setup profiles: Teaching](../../architecture/devices/setup-profiles.md#teaching) | Planned |
| Readiness per audit item: met, gap or unknown, from controls, overrides and records | New | [Setup profiles: Audits and evidence](../../architecture/devices/setup-profiles.md#audits-and-evidence) | Planned |
| Evidence exports generated from queries, with the time of every fact and the label "evidence support, not a certification" | New | [Setup profiles: Audits and evidence](../../architecture/devices/setup-profiles.md#audits-and-evidence) | Planned |
