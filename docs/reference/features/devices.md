---
title: "Feature ledger: Device management"
level: reference
status: next
question: "Which capabilities does the platform specify in device management, and where is each specified?"
---

# Feature ledger: Device management

**In short.** 19 capabilities in this area. Three rows are built, as records only: the enrollment life cycle and its history, identifiers, and facts with source and time. No device is reachable and nothing is sent to one. Every other row is planned: specified, not built. A row does not describe working software. The design notes and statuses are explained on the [feature ledger](../feature-ledger.md).

**Up:** [Feature ledger](../feature-ledger.md)

### Enrollment and inventory

| Capability | Design note | Specified in | Status |
|---|---|---|---|
| Every phone, tablet, laptop and desktop workstation enrolled as an asset in the software graph with servers and software | - | [Device management: In the software graph](../../architecture/devices/index.md#in-the-software-graph) | Planned |
| Enrollment life cycle from invited to enrolled, unenrolled, lost, erased or retired, with every change in the device's history | - | [Device management: Enrollment](../../architecture/devices/index.md#enrollment) | Built |
| Laptops and desktops enroll with one command and a single-use code; the device agent creates its own key | - | [Device management: Enrollment](../../architecture/devices/index.md#enrollment) | Planned |
| Several identifiers per device, unique per Organization and scheme, so a re-enrolled device is one asset | - | [Device management: Invariants](../../architecture/devices/index.md#invariants) | Built |
| Every device fact carries its source and the time it was seen | - | [Device management: Invariants](../../architecture/devices/index.md#invariants) | Built |
| Every device view says "as of" | - | [Device management: Invariants](../../architecture/devices/index.md#invariants) | Planned |

### Reaching devices

| Capability | Design note | Specified in | Status |
|---|---|---|---|
| Device agent role of the Station program for the major desktop operating systems, dialing out | - | [Device management: Two ways to reach a device](../../architecture/devices/index.md#two-ways-to-reach-a-device) | Planned |
| A device server (working name) as its own role: the only part devices talk to, holding push credentials and the device certificate authority's keys, sized for millions of devices | - | [Device management: The device server](../../architecture/devices/index.md#the-device-server) | Planned |
| The device server runs beside the main server by default, or on the customer's side to keep device keys there | - | [Device management: The device server](../../architecture/devices/index.md#the-device-server) | Planned |
| The device server and the control plane never share credentials | - | [Device management: Invariants](../../architecture/devices/index.md#invariants) | Planned |

### Phones, tablets and actions

| Capability | Design note | Specified in | Status |
|---|---|---|---|
| A phone or tablet from the Apple vendor enrolls through its device management protocol, with automated enrollment for devices the Organization bought | - | [Device management: Enrollment](../../architecture/devices/index.md#enrollment) | Planned |
| A phone or tablet running Android enrolls through the Android enterprise program, as a work profile or a fully managed device | - | [Device management: Enrollment](../../architecture/devices/index.md#enrollment) | Planned |
| A configuration profile sets settings, required apps and update rules for a group of devices, and a new version replaces the old one | - | [Device management: Configuration profiles](../../architecture/devices/index.md#configuration-profiles) | Planned |
| Install and remove apps and packages on a device, with the result reported back | - | [Device management: Apps and updates](../../architecture/devices/index.md#apps-and-updates) | Planned |
| Update rings promote an operating system update from a few devices to all, with a check between rings | - | [Device management: Apps and updates](../../architecture/devices/index.md#apps-and-updates) | Planned |
| A compliance rule, written as an expression, marks a device compliant or not and shows the reason | - | [Device management: Compliance](../../architecture/devices/index.md#compliance) | Planned |
| Lock a device from the platform, with the command and who sent it recorded | - | [Device management: Actions](../../architecture/devices/index.md#actions) | Planned |
| Wipe a device, which needs a second person and a hold before the command is sent | - | [Device management: Actions](../../architecture/devices/index.md#actions) | Planned |
| Retire a device so that the Organization data is removed and the device keeps its owner data | - | [Device management: Actions](../../architecture/devices/index.md#actions) | Planned |
