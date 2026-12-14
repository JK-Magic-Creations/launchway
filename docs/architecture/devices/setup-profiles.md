---
title: "Setup profiles"
level: architecture
status: next
question: "How will a setup profile give a small office safe defaults with zero setup, explain each control, record every override, and produce evidence for audits?"
---

# Setup profiles

**In short.** When an Organization is set up, the platform will ask what kind of organization it is and which rules apply to it, and apply a setup profile: a named, versioned set of controls across devices, sign-in, approvals, retention and evidence. Every control will explain what it does, why, and which rule it answers, and every override will be recorded with who made it, when and why. Audits will be answered by queries over the records that the platform keeps anyway, labeled as evidence support and never as a certification.

::: warning Planned
Nothing on this page is built. It is the specification that setup profiles are written against. Every invariant on it is planned, and a name in a code span is a planned spelling, not an identifier that exists in the repository.
:::

**Up:** [Device management](index.md)  
**Down:** [Set up devices for a small office](../../guide/small-office-devices.md) · [Your pipeline is yours](../../concepts/your-pipeline-is-yours.md)

## Problem and scope

The person who runs IT for a small office is often an office manager or one technical employee with no training in the rules the office must follow. A small medical office handles patient records; a shop takes payment cards. Both have rules about encrypted devices, screen locks, who can see what, how long records are kept, and what evidence an auditor will ask for. The person has to learn the rules from their text, choose settings in tools that do not say which rule a setting serves, and assemble evidence by hand when an audit comes. Mistakes are found by an auditor or after a laptop is stolen.

A **setup profile** is a named, versioned set of defaults that an Organization starts from and may override. It already exists as an idea for pipelines ([Your pipeline is yours](../../concepts/your-pipeline-is-yours.md)); this page extends it to devices, sign-in, approvals, retention and evidence, and adds teaching and audits. One person with a small office gets safe defaults with zero setup; an enterprise starts from a stricter profile and layers its own rules, Clearances and separation of duties on the same objects.

## Invariants

| Id | Property | Will be held by | Test that must fail it | Status |
|---|---|---|---|---|
| PRF-1 | Every control a profile sets has an explanation: what it does, why, which rule or audit item it answers where one does, and what evidence it produces. A control without one cannot be published in a profile. | The profile schema requires the fields; publishing checks them. | Publish a profile with a control lacking its explanation: refused. | Planned |
| PRF-2 | Every override of a profile default is a recorded change with who, when and a reason, and is shown on the control's page and in the readiness view. | Overrides go through the unit of work with a required reason. | Override without a reason: refused. | Planned |
| PRF-3 | An override that falls below what a selected audit expects is shown as a gap in the readiness view until it is reverted or accepted as a risk by a person with that right; it is never hidden. | The readiness query joins overrides with the audit's items. | Lengthen the screen lock beyond the audit's expectation: the item shows a gap. | Planned |
| PRF-4 | A suggestion never applies itself. A new profile version, or a suggested control, is proposed and applied only by a person or a reviewed pull request. | Profiles are pinned by version; upgrades are proposals. | Publish a new profile version: Organizations on the old one are unchanged until someone applies it. | Planned |
| PRF-5 | Readiness counts an item as met only when its evidence exists and is fresh; missing or stale evidence is "not met", never "met". | Three-valued readiness results; DEV-4 for device facts. | Stop a device's reports: the encryption item for that device becomes "unknown, not met". | Planned |
| PRF-6 | Every evidence report carries the label "Evidence support. Not a certification or attestation.", the time of each fact, and the query that produced it. | The report generator. | Generate a report: the label and the times are present. | Planned |
| PRF-7 | The answers given at setup and the profile chosen are recorded, and changing them later is a recorded change that shows what it changes before it applies. | Setup is an operation with a plan and an entry. | Change the organization's kind: the plan lists every control that would change. | Planned |

## Components

| Component | Planned path | Responsibility |
|---|---|---|
| Profiles | `modules/profiles` | Profile definitions, versions, controls with explanations, overrides. |
| Setup | `modules/profiles/setup` | The setup questions, the plan of what a profile changes, applying it. |
| Readiness and evidence | `modules/profiles/readiness` | Audit items mapped to controls and records, readiness results, evidence exports. |
| Teaching | `modules/profiles/teaching` | The explanation shown beside each control, the lessons for each audit, the in-product help drawn from the same documentation tree as this site. |

```mermaid
%% alt: Setup answers choose a profile; the profile sets controls in devices, sign-in, approvals and retention; overrides are recorded; readiness reads controls, overrides and records to show met, gap or unknown, and exports evidence.
flowchart LR
  Q["setup questions"]
  P["setup profile, version N"]
  C["controls: devices, sign-in, approvals, retention"]
  O["overrides with reasons"]
  R["records: ledger, graph, facts"]
  RD["readiness view"]
  E["evidence export"]
  Q -- "kind of organization, rules that apply" --> P
  P -- "sets defaults" --> C
  O -- "recorded change to a default" --> C
  C -- "what is set" --> RD
  R -- "what happened, as of when" --> RD
  RD -- "met, gap, unknown, with times" --> E
```

*Figure: readiness is computed from what is set and what the records show, so an override or a silent device appears as a gap rather than disappearing.*

## Mechanism

```mermaid
%% alt: An owner answers the setup questions, reads the plan of controls with their explanations, applies the profile, overrides one control with a reason, and later exports evidence.
sequenceDiagram
  participant O as Owner
  participant S as Setup
  participant P as Profiles
  participant R as Readiness
  O->>S: size small, health care, patient records, no card payments
  S->>P: choose small-medical-office, version 3
  P-->>O: plan: each control, what it does, why, which rule
  O->>P: apply, then override screen lock for the front desk, with a reason
  P->>R: controls and overrides recorded
  O->>R: readiness view and evidence export
  R-->>O: met, gaps and unknowns, each with its time and query
```

*Figure: the owner sees every control and its reason before anything applies, and the override is visible in readiness afterwards.*

### Setup questions

| Question | Answers | What it chooses |
|---|---|---|
| How large is the organization? | One person, a small team, a mid-size organization, an enterprise. | Approvals by default: self-approval recorded for one person; separation of duties offered from a small team up. |
| What does it do? | Software, health care, retail, professional services, education, other. | The profile family. |
| Which rules or audits apply? | Health-information privacy rules, payment card rules, a service-organization audit, none, not sure. | The audit items readiness tracks. "Not sure" opens a short lesson for each. |

### The small medical office profile

| Control | Default | Why (the explanation shown) |
|---|---|---|
| Disk encryption on every laptop and desktop | Required, recovery key escrowed to the customer's store | A lost device with an encrypted disk does not expose patient records. |
| Screen lock | 5 minutes | An unattended screen in an exam room shows records to whoever walks in. |
| Operating system security updates | Within 14 days of release | Most attacks use flaws that already have a fix. |
| Forbidden apps | Remote-access tools not approved by the office | An unapproved remote-access tool is a common path into a small office. |
| Erase of a device | Second person required, 30-minute hold | One stolen login must not be able to erase the office's devices. |
| Sign-in | Passkeys for every person | A phished password cannot sign in. |
| Approvals | Self-approval recorded, with a weekly review list | A one- or two-person office cannot always find a second approver; the review shows what was approved alone. |
| Record retention | Audit trail kept for the period the profile states | Auditors ask who did what, and when. |
| Evidence | Monthly evidence export of devices, encryption and updates | The office has its evidence before the auditor asks. |

Each explanation links to the passage of the rule it answers, in plain words, and says it is guidance, not legal advice.

### Overrides

An owner may change any default. The front desk's shared tablet may need a longer screen lock; the change asks for a reason, records it, and if the new value is below what a selected audit expects, readiness shows a gap for that device with the reason beside it (PRF-3). An enterprise may forbid overrides of named controls by an Organization rule, which itself is a recorded change.

### Teaching

Every control, every Clearance rule and every record explains itself on the page where it appears: what it is, why it is on, what changes if it is turned off. Each audit has a short lesson: what the rule asks of a small organization, which controls answer which part, which records show it, and what the platform does not cover (for example, a written risk analysis or staff training, which readiness lists as items the office completes and attaches). Lessons come from the same documentation tree as this site.

### Audits and evidence

Readiness maps each audit item to controls and to queries over records: devices and their encryption state as of each report, updates reached by each device and when, people and their sign-in method, approvals and who gave them, the ledger's entries for erases and role changes. An evidence export is generated from those queries, never typed, with the label of PRF-6. Because records are written with each action, the evidence exists without anyone collecting it.

## Data model

```mermaid
%% alt: A profile has versions with controls; an Organization applies one version and records overrides; audit items map to controls and queries; readiness results hold met, gap or unknown with a time.
erDiagram
  PROFILES ||--o{ PROFILE_VERSIONS : "immutable versions"
  PROFILE_VERSIONS ||--o{ CONTROLS : "with explanations"
  CONTROLS ||--o{ OVERRIDES : "who, when, why"
  AUDIT_ITEMS ||--o{ CONTROLS : "answered by"
  AUDIT_ITEMS ||--o{ READINESS_RESULTS : "met, gap, unknown, as of"
```

*Figure: a readiness result always points to the control and the override that produced it; `profiles`, `profile_versions`, `controls` and `audit_items` of the native profiles are global, and an Organization's applied versions, overrides and results are walled.*

| Planned schema | Tables |
|---|---|
| `profiles` | `profiles`, `profile_versions`, `controls`, `audit_items` (global for native profiles), `applied_profiles`, `overrides`, `readiness_results`, `evidence_exports` (walled) |

## Failure modes

| Situation | What happens |
|---|---|
| A selected audit has an item no control or record answers | Readiness lists it as an item the Organization completes and attaches, never as met. |
| Evidence for an item is older than its freshness window | The item is "unknown, not met" (PRF-5). |
| A new profile version is published | The Organization is offered it with a plan of changes; nothing changes until someone applies it (PRF-4). |

## Limits

| Limit | Planned default |
|---|---|
| Evidence freshness for device facts | 24 hours, as [DEV-4](index.md#invariants) |
| Evidence export schedule in the small office profile | Monthly |

## Trade-offs

| Decision | Rejected | Why | Cost accepted |
|---|---|---|---|
| Explanations required for every control. | Settings with documentation elsewhere. | The person setting up a small office has no other place to learn. | Each control costs writing and review. |
| Evidence support, not certification. | Claim compliance. | Only an auditor certifies; a tool that claims more misleads the people it serves. | The product cannot say "compliant with" a rule. |
| Self-approval allowed for a one-person office, reviewed weekly. | Require two people everywhere. | A rule that cannot be followed gets turned off. | A one-person office approves its own work, on the record. |

## Verification

Not built. Tests will check that every control of every native profile has its explanation and mapping (PRF-1), that every override path records a reason (PRF-2), and that a readiness query over a fixture Organization with a silent device reports "unknown, not met".

## Known limits

Profiles do not make an organization compliant: written policies, risk analyses, staff training and agreements with suppliers are outside the platform, and readiness lists them for the organization to complete. Network layout and network equipment are not part of this design.
