---
title: "Device management"
level: architecture
status: in-development
branch: devices0
question: "How will the platform enroll, configure, check and act on phones, tablets, laptops and desktop workstations, and record each one as an asset?"
---

# Device management

**In short.** Every phone, tablet, laptop and desktop workstation will be enrolled as an asset in the same software graph as servers and software, with facts that each carry their source and the time they were seen. Configuration will be a versioned profile, reviewed like code where the customer wants it, rolled out to a target in rings inside windows, and checked by compliance rules in which "not reported" is never "compliant". Actions that cannot be undone, such as erasing a device, will always need a second person, a hold that can be canceled and a cap per hour and per day.

::: warning Planned
Only the records of the first slice are built, on branch `devices0`: devices with their identifiers, facts (each with its source and the time it was seen) and enrollment history, configuration profiles with immutable versions, targets kept as the rule was written, and the assignment of profile versions to targets, served by the API with the permissions `devices.read` and `devices.manage` and erased with their Organization. No device is reachable and nothing is sent to one. The rest of this page is the specification that the device management module is written against: no device server, agent, driver, command, compliance rule, vendor binding or enrollment code exists, and a name in a code span outside the built records is a planned spelling, not an identifier that exists in the repository. "Device server" is a working name.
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
| Device agent | Laptops and desktop workstations on the major desktop operating systems. | The device agent role of the Station program dials out to the device server, installs packages, applies settings and playbooks, reports facts on a schedule, and obeys only instructions its local ceiling allows. |
| The operating systems' device management protocols | Phones and tablets, and the settings on desktops that only those protocols reach. | The device server sends declarations and commands through the vendor's push channel and receives the device's status reports. The vendor decides delivery and timing. |

The two promise different things, and the product says which applies on every page: through the agent the platform acts; through a vendor protocol it requests and records the report.

## Invariants

| Id | Property | Will be held by | Test that must fail it | Status |
|---|---|---|---|---|
| DEV-1 | An action is irreversible when the driver's capability table says so, never when the caller says so. An irreversible action needs a Clearance by a person other than the requester, also in a one-person Organization. | The flag comes from the driver; the Clearance rule is evaluated by the core. | Request an erase and approve it as the same person: refused. | Planned |
| DEV-2 | An irreversible action is held for the hold time before it is sent, and can be canceled until its dispatch is authorized, which is one transaction that also checks the Clearance and the caps; a cancel that commits after it is refused. The device's holder and the Organization's owners are told at once. | Command states `cleared`, `held`, `dispatching`, `sent`; a due time on the row; the dispatch authorization of [ROLE-10](../server-roles.md#invariants). | Cancel during the hold: nothing is sent to the device. | Planned |
| DEV-3 | An Organization sends at most the cap of irreversible actions per hour and per day. Above the cap a new Clearance is needed. There is no emergency path to erase more than one device. | Counters per Organization in the transaction of the dispatch authorization ([ROLE-10](../server-roles.md#invariants)), which counts each authorization against the hourly and daily caps. | Request erases above the hourly cap: the next one waits for a new Clearance. | Planned |
| DEV-4 | A device that has not reported within its window is `unknown`, and `unknown` is never counted as compliant. | Three-valued compliance results; the report counts every enrolled device. | Stop a device from reporting: it moves to unknown, never to compliant. | Building |
| DEV-5 | Every fact about a device carries its source and the time it was seen; every view and export shows "as of". | Facts stored as value, source and time. | A fact without a time cannot be written. | Building |
| DEV-6 | A device has several identifiers, unique per Organization per scheme, so a device that enrolls again, or is seen by the agent and by a protocol, is one asset. | Unique index on Organization, scheme and value. | Enroll the same serial number twice: one asset. | Building |
| DEV-7 | What is collected and what may be asked depends on the device's control level. On a personal device, only the work part is managed: the whole device cannot be erased and apps outside the work part are not listed. Location is off unless the Organization turns it on, and the holder can see what is collected. | The driver's table per control level; the collection list per level. | Ask to erase a personal device: the action is not offered. | Building |
| DEV-8 | The device agent runs a destructive or code-running instruction only if it carries the Organization's instruction signature, made with a key the platform operator does not hold. | The agent checks the signature against the key it trusted at enrollment; the key is held at the customer's side. | Send an erase from the control plane without the signature: the agent refuses. | Planned |
| DEV-9 | A rollout to devices does not wait for every device. A ring passes when the set share of reporting devices is healthy and no more than the set share is silent. | The ring's health rule has three answers: healthy, failed, not reported. | One silent device in a ring of ten does not hold the ring forever. | Planned |
| DEV-10 | Credentials that let the device server reach a vendor's channel have an expiry and a named person who renews them; the platform warns before expiry and never lets one lapse silently. | Expiry and renew-by columns; a scheduled check. | Set an expiry inside the warning period: a warning is shown and recorded. | Planned |
| DEV-11 | Making an administrator, or widening who may clear destructive actions, is itself a change that needs a second person. | Change control on role and rule changes. | One administrator makes another alone: refused. | Planned |
| DEV-12 | Every enrollment change and every command is a ledger entry with the vendor's operation identifier where there is one. | The unit of work of the command. | Send a lock: the entry names the device, the requester, the Clearance and the vendor's identifier. | Building |
| DEV-13 | A vendor's rate limit slows a rollout; it never fails a ring. | The driver spreads calls within its declared quotas. | Exceed a quota in a test: the ring waits and continues. | Planned |
| DEV-14 | The device server and the control plane never share credentials. The device server holds the vendor credentials and the device certificate authority's key; the control plane holds neither. | Separate roles and secret scopes. | Search the control plane's stores for a vendor credential: none. | Planned |

## Components

| Component | Planned path | Responsibility |
|---|---|---|
| Devices module | `modules/devices` | Assets, identifiers, facts, enrollment life cycle, targets, profiles and their versions, assignments, commands, compliance results; ledger entries and graph nodes. |
| Drivers | `modules/devices/drivers` | One per way of reaching a platform, each with a capability table: actions, irreversible flags, control levels, report latency and quotas. |
| Device server (working name) | `modules/devices/role`, started by the server program in the device role | A [role server](../server-roles.md): speaks the device management protocols of the mobile and desktop operating systems and the device agent's protocol; the only part devices talk to; holds vendor push credentials and the device certificate authority's keys; handles check-ins. |
| Device agent | an [agent role](../server-roles.md#catalog-of-roles) of the Station program | Dials out from laptops and desktops to the device server; installs, applies, reports; checks instruction signatures. |
| Compliance | `modules/devices/compliance` | Rules over facts, results with "as of", evidence exports. |

```mermaid
%% alt: The control plane holds profiles, rules and records; the device server, placed by the customer, speaks the vendors' protocols to phones and tablets through their push channels and serves the device agents of laptops, which dial out to it; the device server dials out to the control plane.
flowchart LR
  CP["control plane: devices module"]
  DS["device server (working name)"]
  V["vendor push channels"]
  PH["phones and tablets"]
  AG["laptops and desktops: device agent"]
  K["instruction-signing key (customer side)"]
  DS -- "claims assignments and cleared commands, sends reports (outbound)" --> CP
  DS -- "wake-up notices" --> V
  V -- "wake-up" --> PH
  PH -- "check in, fetch declarations, report" --> DS
  AG -- "dial out: claim instructions, report facts" --> DS
  K -- "signs destructive instructions after a Clearance" --> AG
```

*Figure: devices and agents talk only to the device server, which dials out to the control plane; the control plane holds rules and records but no vendor credential and no key the agent obeys.*

### The device server

The main server is the control plane: records, rules, the ledger, the software graph and permissions. The device server (working name) is a [role server](../server-roles.md): a part that meets the [role test](../server-roles.md#the-role-test) and so runs as its own server, with its own placement and one protocol to the control plane, as the [Git server](../git/index.md#git-servers) does for Git hosting. It was decided on 2026-12-14 that the device protocols run in a separate server ([decisions](../../open-decisions.md)). It meets all three tests:

- It is internet-facing: the only part devices talk to, reachable by devices from wherever they are. The control plane does not need to be.
- It holds the vendors' push credentials and the device certificate authority's keys, which are among the most sensitive keys an Organization has.
- It carries check-in volume, sized for millions of devices, and scales on its own.

The device server is placed like every role: run by the platform for a hosted customer, run by the customer beside a hosted main server, or run by the customer who runs everything; the Organization's placement record says which. The default installation runs it in the same process as the main server with no setup, and with its own key, secrets and store login (single-process mode). A customer who must keep device keys on its own side runs it there. It joins with a join code, signs every request and only dials out; the control plane never dials in, and the two never share credentials (DEV-14, [ROLE-5](../server-roles.md#invariants)). Stations remain step runners that reach machines and networks for rollouts; they are not device endpoints.

What each side holds:

| Control plane | Device server |
|---|---|
| Profiles and their versions, targets, assignments, commands and their clearances, compliance rules and results, facts with source and time, the ledger, graph nodes | Vendor push credentials, the device certificate authority's keys (one authority per Organization), device and push tokens, the vendors' command queues, check-in state |

The device server answers check-ins from the assignments it last synced and reports results up. With the link down, devices keep their last configuration, irreversible commands are not sent, and reports queue and replay ([the protocol](../server-roles.md#the-protocol-to-the-control-plane)).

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
  D->>C: claim the assignment: profile 14 for the ring's devices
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

The records allow these steps and no others. A device that left management or was erased enrolls again as the same asset; a device reported lost is found again as enrolled; a retired device never changes. A change to `lost` or `retired` says why.

| From | To |
|---|---|
| `invited` | `enrolling`, `retired` |
| `enrolling` | `enrolled`, `invited`, `retired` |
| `enrolled` | `unenrolled`, `lost`, `erased`, `retired` |
| `unenrolled`, `erased` | `invited`, `enrolling`, `retired` |
| `lost` | `enrolled`, `erased`, `retired` |
| `retired` | none |

A person, through the API, reports a device lost or found and retires it. The other steps say that the device itself enrolled, left management or was erased, which only the device server may say: a person who could say them could make a device count as managed, or as erased, with nothing behind it. Retiring a record sends nothing to the device.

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

A lost-device action starts with lock and a message with a contact; erase follows only through its rules. A command has an expiry and a state: `requested`, `cleared`, `held`, `dispatching`, `sent`, `acknowledged`, then `done`, `failed`, `expired`, `canceled` or `uncertain`. A command is `uncertain` when it was dispatched and its outcome cannot be known, as after a sender stops; a person resolves it with a new request and a new Clearance, and nothing sends it again by itself.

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

*Figure: every fact and command is a row with its own time and state, so a report says "as of" for each device; every table is walled. The commands table is not built.*

| Schema | Tables | Status |
|---|---|---|
| `devices` | `devices`, `device_identifiers` (unique per Organization, scheme and value), `device_facts` (a row for each fact and source), `enrollment_history`, `profiles`, `profile_versions`, `targets`, `assignments` | Building |
| `devices` | `commands`, `command_caps`, `compliance_rules`, `compliance_results`, `vendor_bindings` (expiry and renew-by, never the credential) | Planned |

What the built records hold, where the design left the choice open:

- **Ownership and control level.** Ownership is `organization`, `personal` or `shared`. The control level must fit it: `work-profile` is a personal device's level and nothing else, `agent` and `supervised` are for organization-owned or shared devices, and `inventory-only` fits any. A device recorded with a name, a platform and a form alone is the organization's and inventory-only.
- **Open words.** The platform, the identifier scheme, a fact's source and the channel of a change of state are lower-case words checked by shape, so a new platform or scheme needs no migration. The module names no platform: the driver that reaches a device does. It knows four forms: phone, tablet, laptop and desktop.
- **Facts.** One row for each device, fact name and source, with the time seen. A report older than the row changes nothing; a time in the future is refused; a person writes as `manual` or `import`, and any other source is a channel of the device itself, which only a caller that is not a person may report under. A time later than the server's clock is refused, with no allowance, so a device whose clock runs ahead reports the time it has seen; a report holds at most 100 facts. Location is never collected, and a personal device (by its ownership, whatever its control level) lists only the apps of its work part (`apps.work.*`). The module holds the NAME of a fact, read in lower case with an underscore or a dash as a dot, and never looks at a value: a value can carry what the name of its fact does not allow, and the module promises nothing about it.
- **Reporting.** A device shows `reporting` when a fact was seen within the Organization's window (the setting `report_window_hours`, 24 by default), `silent` after it, and `never` before the first. Silent and never are unknown to compliance, not compliant.
- **Profile versions.** Numbered from one, never changed, with the SHA-256 of the content with its keys in order and each number as written, kept and shown as exactly that text, nothing after the one object allowed, an origin (`platform`, or `repository` with where it was read) and a note. A profile's content holds no secret: a setting that needs one names it by reference.
- **Targets.** The rule is kept as written. It is not checked or evaluated, and a target holds no list of members.
- **Assignments.** A target has at most one live assignment of a profile; a version that a live assignment names, a profile or a target that has one, is not retired.
- **Classification and the identifying fields.** Every column is operational, because the module cannot seal a value yet, and each of these can identify a person: the device's name and site; the holder; a serial number or any other identifier; a fact's value; the actor id of each row of the history, and the reason in it. Copies of them are in the ledger: the entry of a change of name, site or holder holds the value before and after, the entry of an added identifier holds it, and the entry of a change of state holds its reason. So D0 must not receive data of a real device or a real person until sealed columns, a sealing facility the module can use, and Organization quotas exist; they are dependencies of D2. The holder is an opaque identifier in D0: it is kept as given and not checked against the Organization's members.
- **Profile content.** It holds no secret. A setting that needs one names it by reference; nothing yet checks it.
- **A target's rule.** Its earlier text is not kept: the entry of a change holds a checksum of the rule before and after.

Left open on purpose, each an addition that needs no change to what is built: a mode (`observe` or `enforce`) on an assignment and on a control, so a control can be measured without being applied; a version of the profile's schema on each version; the source of an enrollment, such as a device that arrives from another management service; a view across several Organizations for a provider who runs many, which reads each Organization through its own wall; and a count of each device's use of the platform, which facts, history rows and ledger entries already allow.

## Failure modes

| Situation | What happens |
|---|---|
| A device does not report | It becomes `unknown` after its window and is counted as not compliant (DEV-4). |
| The device server cannot reach the control plane | The device server answers check-ins from the assignments it last synced; new enrollments and irreversible commands wait (ROLE-10); reports go to its outbox and are replayed in order; devices keep their last configuration; nothing is lost. |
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
| A separate device server role (decided 2026-12-14). | Device protocols inside the control plane. | An internet-facing endpoint, very sensitive keys and check-in volume do not belong in the control plane. | One more role to run, hidden in the default installation. |
| "Unknown" is its own state. | Count silent devices as their last result. | A silent device is how a finding in an audit is made. | Reports show more devices that need attention. |
| Desired state and reports. | Real-time control. | Vendor platforms allow only this. | Results are "as of", sometimes hours old. |

## Verification

The records carry their wall suite, the end check that refuses a write with no entry, tests of the state machine, the identifiers, the facts and the assignments, and a plan test that holds every list and lookup to one range of one index among many records. The rest is not built: the module will carry, for its role, the conformance suite of the [role test harness](../server-roles.md#verification), including a cut link; each driver a conformance suite against a simulated device; DEV-1 to DEV-3 an integration test that tries every path to an erase (page, API, MCP, command line, automated agent); the device agent a test that refuses unsigned instructions.

## Known limits

The records of D0 have no quota for an Organization: nothing limits how many devices, facts, history rows or profiles one Organization holds, or how fast it reports (a report holds at most 100 facts, and a device at most the setting `max_facts_per_device`, and that is all). This is a must-have before D2, when real devices report.

On vendor platforms the platform cannot force a change, see in real time, or undo an operating system update or an erase. On a platform whose vendor allows only a registered management vendor to call its management interface, the credential that can command those devices is held by that vendor registration, which the platform operator holds, not by the customer; the page for that platform says so, and the operator's own two-person rule and an audit the customer can read apply. Classroom tools, web filtering and remote control are not part of the design. App catalogs with automatic patching depend on content kept current by others; the platform does not promise a catalog it does not maintain.

## Build order

The module is built in slices. Each slice states what it builds, which kernel pieces it waits on, and what "done" proves. The kernel pieces are: the module runtime (manifest, migrations, settings and the Kit; in development); Station identity and signed requests (in development) and the [role foundation](../server-roles.md#build-order) built on them; blob storage; the software graph; and scoped permissions with Projects. Two further pieces the invariants need are not on that list: the second-person approval that DEV-1 names (a Clearance) and the ring and window machinery of a Launch from [delivery](../pipelines/delivery.md).

```mermaid
%% alt: Device management slices: records first, then the device server role, then desktop and mobile enrollment in parallel; profiles and compliance after a first enrolled device; apps and rings after those; actions after command authorization and one working driver; the graph and setup profiles last.
flowchart LR
  D0["D0 records"]
  D1["D1 role skeleton"]
  D2["D2 desktop agent"]
  D3["D3 mobile protocols"]
  D4a["D4a profiles and compliance"]
  D4b["D4b apps and rings"]
  D5["D5 actions"]
  D6["D6 graph and evidence"]
  D7["D7 setup profiles"]
  D0 -- "records and operations" --> D1
  D1 -- "a joined device server" --> D2
  D1 -- "a joined device server" --> D3
  D2 -- "devices that report" --> D4a
  D3 -- "devices that report" --> D4a
  D4a -- "profiles and results" --> D4b
  D2 -- "a working driver" --> D5
  D3 -- "a working driver" --> D5
  D4a -- "facts and versions" --> D6
  D6 -- "evidence as of a time" --> D7
```

*Figure: only D0 needs nothing from the role foundation, everything after D1 needs a joined device server, and D5 needs one working driver and command authorization, not profiles.*

| Slice | Builds | Waits on | Implementation can start | Real customer devices can enroll |
|---|---|---|---|---|
| D0 | The module's records in the control plane | The module runtime | The day the module runtime merges | No device is reachable |
| D1 | The device server skeleton | D0; role slices R1 to R3 | When R3 is done | No device is reachable |
| D2 | Desktop enrollment through the device agent | D1; Station identity | When D1 is done | After role slice R4 (production gating) |
| D3 | Mobile enrollment and check-in through the vendor protocols, with push | D1; the vendors' registrations | When D1 is done; the registrations start as soon as eligibility is known | After R4 and the registrations |
| D4a | Basic profiles and compliance | D2 or D3; scoped permissions | After the first of D2 and D3 | With the device slice it rides on |
| D4b | Blob-backed app distribution, packages, rings and windows | D4a; blob storage; the delivery module | After D4a and those pieces | With D4a |
| D5 | Actions with a second person, a hold and caps | D2 or D3 (one working driver); command authorization (role slice R5 and the Clearance); the customer's key service | After one driver and R5 | After R5, and the open single-send contract is settled |
| D6 | Devices in the graph and evidence export | D4a; the software graph; blob storage | After D4a | With D4a |
| D7 | Setup profiles for a small office | D4a and D6 | After D4a and D6 | With D6 |

Implementation and real use are separate. The device slices after D1 can be built and tested against simulated devices as soon as D1 is done. A real customer's device is enrolled only after R4, because a role server must be able to erase an Organization's data before it holds any, and the contract for that is [open](../server-roles.md#open-before-r2-r4-and-r5).

**D0 starts first.** It needs no Station identity, no role foundation, no blob storage and no graph, and it can start the day the module runtime merges. **D1 does not start on that merge alone:** it needs the role slices R1 to R3, which include the API contract accepting a role credential, a role permission, a role actor in the ledger and the trail, and a claim that holds no transaction while it waits; merging the module runtime and Station identity is not enough. D0's operations are written as those of the Git record are, on pieces already merged: the wall, the unit of work and the ledger. Parts of D0 that import only the expression language, which exists, such as the state machines and the compliance rule evaluation, can be written inside the module's package as soon as it exists; nothing registers until the runtime lands.

### D0: records

**Builds.** The `devices` module's tables behind the wall: devices, their identifiers (DEV-6), facts with source and time (DEV-5), enrollment states and their history, profiles and immutable versions, targets, and assignments. A target is stored with its rule as written; nothing evaluates it. The command table with its states and dispatch ids, and vendor bindings with expiry and renew-by (DEV-10), are not part of this slice: they come with D5 and D3. The operations to create, read and change what is built, each with its ledger entry (DEV-12). No device is reachable and nothing is sent.

**Depends on.** The module runtime. The wall, the unit of work and the ledger, which exist. The expression language, which exists. Not Station identity, blob, the graph or scoped permissions: the operations use the authorizer the Git record uses.

**Status.** In development, on branch `devices0`. Built: the tables `devices`, `device_identifiers`, `device_facts`, `enrollment_history`, `profiles`, `profile_versions`, `targets` and `assignments`, the operations to make, read, change and retire them (a profile version is made and retired, never changed), and their ledger entries. Left to the slice that needs it: the command table and its states (D5), vendor bindings (D3), compliance rules and results (D4a), the enrollment code or link, whose verifier must be sealed, which the module surface cannot do yet (D2 and D3), and the evaluation of a target with the hold of a large change in its size, which needs the expression language on the module surface. A target is kept as the rule was written, and no member list exists.

**Done proves.** The wall suite passes over every table. Enrolling the same serial number twice yields one asset (DEV-6). A fact without a time cannot be written (DEV-5). Every change has an entry. A target re-evaluates when facts change, and a large change in its size waits for a person: this one is not proved yet.

### D1: the device server role skeleton

**Builds.** The device server skeleton, which is the integration deliverable of role slice R3: one synthetic device role that exercises the real signed call, the item queue, the unit of work and the outbox. Declared in the module's manifest, it joins by a join code, is confirmed, reports a self-check, claims one item and finishes it once, reports one synthetic fact through a module operation, and has an empty secret scope and its own store login. It runs in one process with no setup and as its own process. It speaks no device protocol yet and holds no real customer's device.

**Depends on.** D0, for the operations it calls. Role slices R1 to R3, which wait on Station identity and the module runtime.

**Done proves.** ROLE-1 to ROLE-9, ROLE-12 to ROLE-15 and ROLE-17 for the first role, and DEV-14: the control plane holds no secret of the device role, a credential of another role is refused on a device route, a report whose reply was lost and which is retried a day later through another replica has one effect, and a cut link loses nothing. The same suite passes in one process and across two.

### D2: desktop enrollment through the device agent

**Builds.** The device agent as an agent role of the Station program, for the major desktop operating systems: one command with a single-use enrollment code installs it and makes its key on the device; it signs every request to the device server; it reports facts on a schedule; it claims instructions; it applies a small set of settings; it checks the instruction signature before any destructive or code-running instruction (DEV-8) and refuses what is unsigned. The device server verifies the agent's signed requests against public keys the control plane records at enrollment, and authenticates the device itself ([enrolled devices](../server-roles.md#enrolled-devices)).

**Depends on.** D1. Station identity, whose assertions and rotation the agent reuses. Sealed columns with a sealing facility a module can use, and Organization quotas on what the device records hold (see D0's known limits): D0 may not receive data of a real device until both exist. Blob storage is not needed yet: package installs come with D4b.

**Done proves.** A laptop enrolls, appears as an asset with its facts "as of" a time, and goes `unknown` when it stops reporting (DEV-4). An erase without the instruction signature is refused by the agent (DEV-8). A retired device's requests are refused.

### D3: mobile enrollment and check-in through the vendor protocols, with push

**Builds.** In the device server: the enrollment flows of the vendors' protocols, including automatic enrollment of organization-owned devices; the check-in and command loop; the push channel that wakes a device; declarations and status reports where the platform has them; one certificate authority per Organization; and the vendor credentials as expiring bindings with a named renewer (DEV-10). It starts with one platform and adds the others, in this order: the platform whose schema is open and whose server a customer can host first, then the platform whose management interface only a registered vendor may call, then the desktop operating system's own protocol.

**Depends on.** D1. The vendors' registrations: a vendor-signed request for the push certificate of the first platform, and the registration of the second. Their eligibility, fees and lead times are outside the project, so the registrations start as soon as eligibility is known, not when D1 is done, and D3 waits on them. The second platform's vendor allows only a registered management vendor to call its interface, so the credential that commands those devices is held by that registration, which the platform operator holds, and not by the customer; the page for that platform says so (see [Known limits](#known-limits)). Real devices for conformance, beside a simulated device for CI. Blob storage only for app installs, which come with D4b.

**Done proves.** A phone and a tablet enroll automatically and by link, and appear as assets with facts and the control level of their enrollment. A lock reaches a device through the push channel and its result comes back as a ledger entry with the vendor's operation identifier (DEV-12). A vendor's rate limit slows a rollout and fails no ring (DEV-13). A push certificate renewal is rehearsed.

### D4a: profiles and compliance

**Builds.** Profile versions translated by the drivers into declarations and commands or into the agent's settings; assignment of a version to a whole target; compliance rules over facts with three answers (DEV-4); disk encryption with the recovery key escrowed to the customer's store. No rings, no app distribution and no packages.

**Depends on.** D0, and D2 or D3 for devices that report. Scoped permissions for who may change a profile.

**Done proves.** A profile change reaches a target and its results come back "as of". A silent device is `unknown` and never compliant.

### D4b: apps, packages, rings and windows

**Builds.** Required apps from the platform's package store, packages the agent installs, and rollouts of a profile version in rings inside windows, with a ring passing on reported health without waiting for a silent device (DEV-9).

**Depends on.** D4a. Blob storage for packages and app assets. The delivery module for rings and windows.

**Done proves.** A ring passes when the set share of reporting devices is healthy and no more than the set share is silent; a package is pulled in, scanned and stored before a device installs it.

### D5: actions with a second person, a hold and caps

**Builds.** The command states `requested`, `cleared`, `held`, `dispatching`, `sent`, `acknowledged` and their end states, `uncertain` included; the driver's irreversible flags and capability to deduplicate (DEV-1, [ROLE-10](../server-roles.md#invariants)); the hold and its cancel (DEV-2); the caps per hour and per day (DEV-3); the rule that making an administrator needs a second person (DEV-11); the instruction-signing key held on the customer's side, used only after a Clearance (DEV-8).

**Depends on.** One working driver (D2 or D3). Command authorization: the dispatch authorization of role slice R5 and the Clearance, the second-person approval of the platform, which is a kernel piece not on the list above. The customer's key service. It does not wait for profiles.

**Done proves.** An erase requested and approved by the same person is refused. A cancel before the dispatch is authorized sends nothing, and a cancel after it is refused, including with the link cut around the dispatch. A crash around a dispatch ends in an `uncertain` command, never a second erase, until the single-send contract of the role foundation is settled. Erases above the cap wait for a new Clearance. Every path to an erase (page, API, command line, automated agent) is tried and every one is held to these rules.

### D6: devices in the graph and evidence export

**Builds.** Each device as a node of the software graph with its holder, site, control level and lifecycle, and edges to installed software, the profile version applied and licenses; the evidence report "as of" each device's last report, exported as a file.

**Depends on.** D4a. The software graph's write path. Blob storage for the export.

**Done proves.** "Which devices at this site run a version of this app with a known finding, as of when" is answered by a query. The report counts every enrolled device, the silent ones as `unknown`.

### D7: setup profiles

**Builds.** The setup profiles, controls, overrides and teaching of [Setup profiles](setup-profiles.md), starting from the small office.

**Depends on.** D4a, and D6 for the evidence.

**Done proves.** A small office turns on the controls its rules expect, sees each one explained, and exports evidence labeled as support, not as a certificate (PRF-6).
