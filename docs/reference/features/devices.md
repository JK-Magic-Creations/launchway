---
title: "Feature ledger: Device management"
level: reference
status: next
question: "Which capabilities does the platform specify in device management, and where is each specified?"
---

# Feature ledger: Device management

**In short.** 10 capabilities in this area. Three rows are built, as records only: the enrollment life cycle and its history, identifiers, and facts with source and time. No device is reachable and nothing is sent to one. Every other row is planned: specified, not built. A row does not describe working software. The design notes and statuses are explained on the [feature ledger](../feature-ledger.md).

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
