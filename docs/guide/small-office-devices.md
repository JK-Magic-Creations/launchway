---
title: "Set up devices for a small office"
level: how-to
status: next
question: "How will the person who runs IT for a small medical office enroll its laptops and phones, turn on the controls its rules expect, and produce evidence?"
---

# Set up devices for a small office

::: warning Planned
Device management is not built yet. This guide is the worked example the device management module is built to match. Every file and key below is the **planned format**, and every result is written as what you will see once the module ships. Follow the [roadmap](../roadmap.md) for progress.
:::

## Goal

Set up a small medical office with four people: four laptops, one shared front-desk tablet and three work phones. Turn on the controls that the office's health-information privacy rules expect, read why each one is on, enroll the devices, change one setting for the front desk with a recorded reason, handle a lost laptop, and export the evidence an auditor will ask for.

## Before you start

- An Organization on a Launchway server, and the Owner role in it.
- A second person in the Organization who can approve destructive actions. In a small office this is usually the practice owner.
- For the phones and the tablet: the account with the phone vendor's business program that lets an organization manage its devices. The setup page shows the steps for each vendor and records who renews the credential and when.
- The device server runs beside the main server in the default installation; nothing to install.

## How it fits together

```mermaid
%% alt: The owner answers the setup questions and the profile turns on controls; laptops enroll with a command and phones with a link; devices report to the platform; readiness shows met, gaps and unknowns, and the evidence export lists every device as of its last report.
sequenceDiagram
  participant O as Office owner
  participant S as Launchway
  participant L as Laptops (device agent)
  participant P as Phones and tablet
  O->>S: setup: small team, health care, patient records
  S-->>O: profile small-medical-office, each control explained
  O->>L: run the enrollment command on each laptop
  O->>P: open the enrollment link on each phone and the tablet
  L->>S: facts: encryption, screen lock, updates (with times)
  P->>S: status reports through the device server
  S-->>O: readiness: met, gaps, unknown
  O->>S: monthly evidence export
```

*Figure: the office answers three questions and enrolls its devices, and the evidence follows from what the devices report.*

## Steps

1. **Answer the setup questions.** In the Organization's settings, open Setup and answer: size *a small team*, work *health care*, rules *health-information privacy*. The page shows the profile `small-medical-office` and a plan of every control it turns on. Each control has a line on what it does and why, for example:

   > **Disk encryption: required.** A lost laptop with an encrypted disk does not expose patient records. The recovery key is kept in your store, not on the laptop. Guidance, not legal advice; the rule's text is linked.

   Apply the profile. You will see the controls on, and the readiness view listing what is met, what is unknown and what the office completes itself (for example a written risk analysis and staff training).

2. **Enroll the laptops.** On the Devices page, create an enrollment code. On each laptop, run the one command the page shows:

   ```sh
   launchway-device enroll --code K7Q2-9WX4 --holder anna
   ```

   The device agent creates its own key on the laptop and dials out. You will see each laptop listed with its holder, its control level `agent`, and its facts with the time each was seen.

3. **Enroll the phones and the tablet.** Send the enrollment link from the Devices page to each phone, and open it on the front-desk tablet. Phones of the staff that are their own are enrolled with a work profile: only the work part is managed. You will see each device with its control level and the time of its first report.

4. **Change one setting, with a reason.** The front-desk tablet shows the day's schedule and needs a longer screen lock. Override it for that device:

   ```yaml
   # devices/overrides.yaml (planned format)
   profile: small-medical-office@3
   overrides:
     - control: screen-lock
       target: 'device.name == "front-desk-tablet"'
       value: 15m
       reason: "Schedule display at the front desk; the tablet faces staff only."
   ```

   Save it on the page, or commit it to the office's configuration repository where it is reviewed like code. You will see the override on the control's page with who, when and why, and a gap for that one device in readiness, with the reason beside it.

5. **Handle a lost laptop.** A laptop is left in a taxi. On the device's page, choose Lock and add a message with the office's phone number. Then request Erase with a reason. The erase waits for the practice owner to approve, then for a 30-minute hold during which anyone can cancel it; the laptop's holder and the owners are told at once. You will see the command move through `requested`, `cleared`, `held` and `sent`, and the ledger entry for each step.

6. **Export the evidence.** At month end, open Readiness and export. The report lists every device, its holder, whether its disk is encrypted, its screen lock, its operating system version and the date its last update arrived, each "as of" the device's last report, with the query that produced it and the label "Evidence support. Not a certification or attestation."

## What you should see

- Every device listed as an asset, with its holder and the time of every fact.
- Readiness showing each control met, a gap (the front-desk override, with its reason), or unknown.
- The erase recorded with the requester, the approver, the hold and the vendor's operation identifier.

## What can go wrong

| Symptom | Cause | Fix |
|---|---|---|
| You cannot approve your own erase request. | Irreversible actions always need a second person, even in a small Organization. | Ask the practice owner to approve ([DEV-1](../architecture/devices/index.md#invariants)). |
| A laptop shows as unknown in readiness. | It has not reported within 24 hours, perhaps because it is off. | Turn it on and connect it; it counts as not met until it reports ([DEV-4](../architecture/devices/index.md#invariants)). |
| Erase is not offered on a staff phone. | The phone is personal and enrolled with a work profile. | Remove the work profile instead; personal data stays the person's ([DEV-7](../architecture/devices/index.md#invariants)). |
| Phones stop reporting all at once. | The vendor credential expired. The warning was shown 30 days before. | Renew it with the account named on the binding's page ([DEV-10](../architecture/devices/index.md#invariants)). |
| Saving an override is refused. | No reason was given. | Add a reason ([PRF-2](../architecture/devices/setup-profiles.md#invariants)). |

## What an enterprise adds

The same objects, with layers on top: targets chosen by rules over facts, profiles reviewed in pull requests with Clearances and separation of duties, rings with bake times and windows in each site's time zone, rules that forbid overrides of named controls, the instruction-signing key in its own key service, and the device server run on its own side.

## Next

- [Device management](../concepts/next/devices.md): what the module guarantees.
- [Device management architecture](../architecture/devices/index.md) and [Setup profiles](../architecture/devices/setup-profiles.md): the design in full.
