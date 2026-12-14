---
title: "Device management"
level: architecture
status: next
question: "How will the platform enroll, configure, check and act on phones, tablets, laptops and desktop workstations, and record each one as an asset?"
---

# Device management

**In short.** Every phone, tablet, laptop and desktop workstation will be enrolled as an asset in the same software graph as servers and software, with facts that each carry their source and the time they were seen. Configuration will be a versioned profile, reviewed like code where the customer wants it, rolled out to a target in rings inside windows, and checked by compliance rules in which "not reported" is never "compliant". Actions that cannot be undone, such as erasing a device, will always need a second person, a hold that can be canceled and a cap per hour and per day.

::: warning Planned
Nothing on this page is built. It is the specification that the device management module is written against. Every invariant on it is planned, and a name in a code span is a planned spelling, not an identifier that exists in the repository. "Device server" is a working name.
:::

**Up:** [Device management](../../concepts/next/devices.md) · [Architecture](../index.md)  
**Down:** [Setup profiles](setup-profiles.md) · [Set up devices for a small office](../../guide/small-office-devices.md)

## Problem and scope

A person's device is not a server. It is asleep, traveling or on a hotel network; it belongs to the organization, to the person, or to both; it holds personal data; and some actions on it cannot be undone. On phones and tablets, and for some settings on laptops, the operating system's vendor stands between the platform and the device: the platform can state what it wants and read what the device reports, sometimes hours later, but it cannot force a change or see in real time. A device management tool is also a weapon when it is taken over: one stolen administrator identity can erase every device of an organization.

A **device** is a phone, tablet, laptop or desktop workstation managed or tracked by an Organization. In scope: enrollment and its life cycle, configuration profiles, required apps and updates, compliance checks, actions on devices including lost-device actions, inventory in the software graph, the safety rules for destructive actions, and the device server. Setup profiles, the small-office example, teaching and audits are on [Setup profiles](setup-profiles.md). Servers and virtual machines are on [Machines and fleets](../machines/index.md).

The module runs on the same kernel as pipelines: its tables are behind [the wall](../tenancy/wall.md), its changes go through the [unit of work](../modules/index.md) and write their ledger entries in the same transaction, its permissions are scoped like every other, and Projects remain folders that can group devices' configuration repositories.

| Who | What they get |
|---|---|
| A small office | A setup profile that turns on the controls its rules expect and explains each one; laptops enrolled with one command, phones with a link; encryption, screen lock and updates checked; a lost-device action that asks a second person; an evidence report "as of" each device's last report. |
| An enterprise | Targets chosen by rules over facts, profiles reviewed in pull requests, rings with bake times and windows in each site's time zone, Clearances with separation of duties, caps on destructive actions, an instruction-signing key in its own key service, and the device server run on its own side. |

### Two ways to reach a device

| Way | For | What it can do |
|---|---|---|
| Device agent | Laptops and desktop workstations on the major desktop operating systems. | The device agent role of the Station program dials out, installs packages, applies settings and playbooks, reports facts on a schedule, and obeys only instructions its local ceiling allows. |
| The operating systems' device management protocols | Phones and tablets, and the settings on desktops that only those protocols reach. | The device server sends declarations and commands through the vendor's push channel and receives the device's status reports. The vendor decides delivery and timing. |

The two promise different things, and the product says which applies on every page: through the agent the platform acts; through a vendor protocol it requests and records the report.

## Invariants

| Id | Property | Will be held by | Test that must fail it | Status |
|---|---|---|---|---|
| DEV-1 | An action is irreversible when the driver's capability table says so, never when the caller says so. An irreversible action needs a Clearance by a person other than the requester, also in a one-person Organization. | The flag comes from the driver; the Clearance rule is evaluated by the core. | Request an erase and approve it as the same person: refused. | Planned |
| DEV-2 | An irreversible action is held for the hold time before it is sent, and can be canceled until it is sent. The device's holder and the Organization's owners are told at once. | Command states `cleared`, `held`, `sent`; a due time on the row. | Cancel during the hold: nothing is sent to the device. | Planned |
| DEV-3 | An Organization sends at most the cap of irreversible actions per hour and per day. Above the cap a new Clearance is needed. There is no emergency path to erase more than one device. | Counters per Organization in the command transaction. | Request erases above the hourly cap: the next one waits for a new Clearance. | Planned |
| DEV-4 | A device that has not reported within its window is `unknown`, and `unknown` is never counted as compliant. | Three-valued compliance results; the report counts every enrolled device. | Stop a device from reporting: it moves to unknown, never to compliant. | Planned |
| DEV-5 | Every fact about a device carries its source and the time it was seen; every view and export shows "as of". | Facts stored as value, source and time. | A fact without a time cannot be written. | Planned |
| DEV-6 | A device has several identifiers, unique per Organization per scheme, so a device that enrolls again, or is seen by the agent and by a protocol, is one asset. | Unique index on Organization, scheme and value. | Enroll the same serial number twice: one asset. | Planned |
| DEV-7 | What is collected and what may be asked depends on the device's control level. On a personal device, only the work part is managed: the whole device cannot be erased and apps outside the work part are not listed. Location is off unless the Organization turns it on, and the holder can see what is collected. | The driver's table per control level; the collection list per level. | Ask to erase a personal device: the action is not offered. | Planned |
| DEV-8 | The device agent runs a destructive or code-running instruction only if it carries the Organization's instruction signature, made with a key the platform operator does not hold. | The agent checks the signature against the key it trusted at enrollment; the key is held at the customer's side. | Send an erase from the control plane without the signature: the agent refuses. | Planned |
| DEV-9 | A rollout to devices does not wait for every device. A ring passes when the set share of reporting devices is healthy and no more than the set share is silent. | The ring's health rule has three answers: healthy, failed, not reported. | One silent device in a ring of ten does not hold the ring forever. | Planned |
| DEV-10 | Credentials that let the device server reach a vendor's channel have an expiry and a named person who renews them; the platform warns before expiry and never lets one lapse silently. | Expiry and renew-by columns; a scheduled check. | Set an expiry inside the warning period: a warning is shown and recorded. | Planned |
| DEV-11 | Making an administrator, or widening who may clear destructive actions, is itself a change that needs a second person. | Change control on role and rule changes. | One administrator makes another alone: refused. | Planned |
| DEV-12 | Every enrollment change and every command is a ledger entry with the vendor's operation identifier where there is one. | The unit of work of the command. | Send a lock: the entry names the device, the requester, the Clearance and the vendor's identifier. | Planned |
| DEV-13 | A vendor's rate limit slows a rollout; it never fails a ring. | The driver spreads calls within its declared quotas. | Exceed a quota in a test: the ring waits and continues. | Planned |
| DEV-14 | The device server and the control plane never share credentials. The device server holds the vendor credentials and the device certificate authority's key; the control plane holds neither. | Separate roles and secret scopes. | Search the control plane's stores for a vendor credential: none. | Planned |

## Components

| Component | Planned path | Responsibility |
|---|---|---|
| Devices module | `modules/devices` | Assets, identifiers, facts, enrollment life cycle, targets, profiles and their versions, assignments, commands, compliance results; ledger entries and graph nodes. |
| Drivers | `modules/devices/drivers` | One per way of reaching a platform, each with a capability table: actions, irreversible flags, control levels, report latency and quotas. |
| Device server (working name) | `cmd/device-server` | Speaks the device management protocols of the mobile and desktop operating systems; the only part devices talk to; holds vendor push credentials and the device certificate authority's keys; handles check-ins. |
| Device agent | a role of the Station program | Dials out from laptops and desktops; installs, applies, reports; checks instruction signatures. |
| Compliance | `modules/devices/compliance` | Rules over facts, results with "as of", evidence exports. |

```mermaid
%% alt: The control plane holds profiles, rules and records; the device server, placed by the customer, speaks the vendors' protocols to phones and tablets through their push channels; laptops run the device agent, which dials out to the control plane.
flowchart LR
  CP["control plane: devices module"]
  DS["device server (working name)"]
  V["vendor push channels"]
  PH["phones and tablets"]
  AG["laptops and desktops: device agent"]
  K["instruction-signing key (customer side)"]
  CP -- "profiles, assignments, cleared commands" --> DS
  DS -- "status reports, check-in results" --> CP
  DS -- "wake-up notices" --> V
  V -- "wake-up" --> PH
  PH -- "check in, fetch declarations, report" --> DS
  AG -- "dial out: claim instructions, report facts" --> CP
  K -- "signs destructive instructions after a Clearance" --> AG
```

*Figure: devices talk only to the device server or, for agents, dial out; the control plane holds rules and records but no vendor credential and no key the agent obeys.*

### The device server

The main server is the control plane: records, rules, the ledger, the software graph and permissions. A data plane that is heavy or exposed to the internet is its own server role with a placement and one protocol to the control plane, as the [Git server](../git/index.md#git-servers) is for Git hosting. The device server (working name) is such a role:

- It is the only part devices talk to, so it must be reachable by devices from wherever they are. The control plane does not need to be.
- It holds the vendors' push credentials and the device certificate authority's keys, which are among the most sensitive keys an Organization has.
- It carries check-in volume, sized for millions of devices, and scales on its own.

| Who runs the device server | Where the device keys are |
|---|---|
| The platform, for a hosted customer | On the platform's side, in the device server's own secret scope |
| The customer, beside a hosted main server | On the customer's side, inside their own network |
| The customer, who runs everything | On the customer's side, main server included |

The default installation runs one device server beside the main server, with no setup. A customer who must keep device keys on its own side runs the device server there. Like a Git server, the device server opens an outbound connection to the main server under its own identity, and the two roles never share credentials (DEV-14). Stations remain step runners that reach machines and networks for rollouts; they are not device endpoints. Whether the device server is a separate role is open; see [Decisions](../../open-decisions.md#open-questions).

## Mechanism

```mermaid
%% alt: A profile change is merged, the control plane plans a ring, the device server sends a wake-up through the vendor's channel, the device checks in, applies the declaration and reports; the ring passes on reported health without waiting for silent devices.
sequenceDiagram
  participant P as Person
  participant C as Control plane
  participant D as Device server
  participant V as Vendor channel
  participant X as Device
  P->>C: merge profile version 14 for target clinic-laptops
  C->>C: Launch: ring pilot, inside the window, Clearance if required
  C->>D: assignment: profile 14 for the ring's devices
  D->>V: wake-up notice
  V-->>X: wake-up
  X->>D: check in, fetch declarations
  X->>D: status report: applied, facts with times
  D->>C: results
  C->>C: ring health: healthy, failed or not reported, then next ring or stop
```

*Figure: the platform states and records; the device applies and reports, and a ring passes on what reported devices say.*

1. A person changes a profile, in a pull request or on the page, and it becomes a new profile version.
2. A Launch moves a target from one version to the next in rings, inside windows in each site's time zone, with a Clearance where the Organization requires one.
3. The driver translates the profile into what each platform understands: declarations and commands for a vendor protocol, or packages, settings and playbooks for the agent.
4. Reports arrive with their times. The ring's rule decides on reported health (DEV-9); late reports update the result afterwards.

### Enrollment

| State | Meaning |
|---|---|
| `invited` | An enrollment link, code or automatic enrollment entry exists. |
| `enrolling` | The device has started and not finished. |
| `enrolled` | Managed at its control level. |
| `unenrolled`, `lost`, `erased`, `retired` | Left management, reported lost, erased or taken out of service. |

Laptops and desktops enroll by running one command with a single-use enrollment code, which installs the device agent and creates its key on the device. Phones and tablets enroll through a link, a code, or the vendors' automatic enrollment programs for organization-owned devices. Every change of state is written to the device's history.

### Control levels

| Level | Who owns the device | What may be managed and seen |
|---|---|---|
| `agent` | The organization | Everything the agent's local ceiling allows. |
| `supervised` | The organization | Every setting and action the vendor protocol offers for owned devices. |
| `work-profile` | The person | Only the work part; no full erase; no list of personal apps. |
| `inventory-only` | Either | Facts only; no actions. |

### Configuration profiles

A **configuration profile** is a versioned set of settings, required apps and update rules for a target: disk encryption with its recovery key escrowed to the customer's store, screen lock, password or passcode rules, operating system update deadlines, required and forbidden apps, network and certificate settings. Profiles live in the platform or as files in a repository, reviewed in pull requests like code; either way, each version applied is recorded. A **target** is a rule over facts (a CEL expression such as every active laptop at two sites), evaluated again as facts change; the target states how many members it expects, and a large change in its size waits for a person.

### Apps and updates

Required apps come from the platform's own package store, or from the vendors' app stores with their licenses. Packages a device agent installs are pulled in, scanned and stored first, as for pipelines. Operating system updates have rings and deadlines; an update has no way back, so its rings are slower and gated.

### Compliance

A compliance rule is a CEL condition over facts (disk encrypted, screen lock at most five minutes, operating system at least a given version, no forbidden app). Each device is `compliant`, `not compliant` or `unknown` (DEV-4). Results carry "as of" (DEV-5). A compliance result can be required by a sign-in rule or by a Clearance.

### Actions

| Action | Can be undone | Rules |
|---|---|---|
| Lock, play a sound, show a message | Yes | Allowed roles; recorded. |
| Locate | Yes | Off unless turned on; the holder is told. |
| Restart, re-apply, re-run | Yes | Allowed roles; recorded. |
| Remove an app | The app can be reinstalled; its data may not return | Clearance by rule. |
| Operating system update | No | Rings and deadlines; Clearance by rule. |
| Erase, remove management | No | DEV-1, DEV-2, DEV-3: a second person, a hold, a cap. |

A lost-device action starts with lock and a message with a contact; erase follows only through its rules. A command has an expiry and a state: `requested`, `cleared`, `held`, `sent`, `acknowledged`, then `done`, `failed`, `expired` or `canceled`.

### Rollback per kind of change

| Change | Way back |
|---|---|
| Settings | The previous profile version, as of the next report. |
| An app on a device with the agent | The previous package version; the app's data may not survive. |
| An app removed from a phone | Install it again; its data may not return. |
| Operating system update | None. |
| Erase, removal of management | None. |

### In the software graph

Each device is a node with its holder, site, control level and lifecycle, and edges to the software installed on it with versions and times, to the profile version applied, and to licenses. "Which devices at this site run a version of this app with a known finding, as of when" is a query over these edges.

## Data model

```mermaid
%% alt: A device has identifiers, facts and enrollment history; profiles have versions assigned to targets; commands act on devices; all tables are walled.
erDiagram
  DEVICES ||--o{ DEVICE_IDENTIFIERS : "one per scheme"
  DEVICES ||--o{ DEVICE_FACTS : "value, source, seen_at"
  DEVICES ||--o{ ENROLLMENT_HISTORY : "state changes"
  PROFILES ||--o{ PROFILE_VERSIONS : "immutable versions"
  TARGETS ||--o{ ASSIGNMENTS : "which version"
  DEVICES ||--o{ COMMANDS : "requested, held, sent"
```

*Figure: every fact and command is a row with its own time and state, so a report says "as of" for each device; every table is walled.*

| Planned schema | Tables |
|---|---|
| `devices` | `devices`, `device_identifiers` (unique per Organization, scheme and value), `device_facts`, `enrollment_history`, `targets`, `profiles`, `profile_versions`, `assignments`, `commands`, `command_caps`, `compliance_rules`, `compliance_results`, `vendor_bindings` (expiry and renew-by, never the credential) |

## Failure modes

| Situation | What happens |
|---|---|
| A device does not report | It becomes `unknown` after its window and is counted as not compliant (DEV-4). |
| The device server is unreachable from the control plane | Assignments and cleared commands wait; devices keep their last configuration; nothing is lost. |
| A vendor credential expires | Devices on that platform cannot be reached; the warning was shown before (DEV-10); the binding's page names who renews it. |
| An instruction arrives without a valid signature | The agent refuses it and reports the refusal (DEV-8). |
| A target's size changes by more than its expected margin | The rollout waits for a person. |

## Limits

| Limit | Planned default |
|---|---|
| Hold before an irreversible action is sent | 30 minutes |
| Irreversible actions per Organization | 5 an hour, 20 a day |
| Report window before a device is `unknown` | 24 hours |
| Vendor credential warning | 30 days before expiry |
| Ring health | 95% of reporting devices healthy, at most 10% silent |

Every limit is a visible setting; a lower cap or a longer hold is always allowed.

## Trade-offs

| Decision | Rejected | Why | Cost accepted |
|---|---|---|---|
| Two people for irreversible actions, also in a one-person Organization. | Let the owner act alone. | One taken-over identity must not be able to erase devices. | A one-person office names a second person, or waits for one. |
| A separate device server role (proposed). | Device protocols inside the control plane. | An internet-facing endpoint, very sensitive keys and check-in volume do not belong in the control plane. | One more role to run, hidden in the default installation. |
| "Unknown" is its own state. | Count silent devices as their last result. | A silent device is how a finding in an audit is made. | Reports show more devices that need attention. |
| Desired state and reports. | Real-time control. | Vendor platforms allow only this. | Results are "as of", sometimes hours old. |

## Verification

Not built. The module will carry its wall suite; each driver a conformance suite against a simulated device; DEV-1 to DEV-3 an integration test that tries every path to an erase (page, API, MCP, command line, automated agent); the device agent a test that refuses unsigned instructions.

## Known limits

On vendor platforms the platform cannot force a change, see in real time, or undo an operating system update or an erase. On a platform whose vendor allows only a registered management vendor to call its management interface, the credential that can command those devices is held by that vendor registration, which the platform operator holds, not by the customer; the page for that platform says so, and the operator's own two-person rule and an audit the customer can read apply. Classroom tools, web filtering and remote control are not part of the design. App catalogs with automatic patching depend on content kept current by others; the platform does not promise a catalog it does not maintain.
