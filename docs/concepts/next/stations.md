---
title: "Stations"
level: concepts
status: next
question: "What is a Station, and which parts of its design are decided?"
---

# Stations

**Question.** What is a Station, and which parts of its design are decided?

Nothing on this page is built. It states the design's fixed points; the mechanism is not chosen.

**Up:** [Product model](../product-model.md)  
**Down:** [Leases and fencing](../../architecture/jobs/leases-and-fencing.md) · [Streams](../../architecture/api/streams.md)

A **Station** is the program that runs on the customer's side and connects outbound only. It is the one component that reaches the customer's systems.

## What it is for

Delivery work touches systems that sit inside the customer's network: source hosts, build machines, deployment targets and the stores that hold secrets. The service cannot reach into that network, and the customer cannot be asked to open an inbound path to it. The work still has to run where those systems are, and the secrets it uses must not leave them.

## What is fixed

| Fixed point | Meaning |
|---|---|
| One program on the customer's side. | A Station is the only component that reaches the customer's systems. |
| It dials out only. | A Station opens every connection, so the customer opens no inbound path. |
| It carries the processing load. | A Station must carry the processing load of the work it runs. |
| It scales out. | Capacity must be added by adding Stations. |
| Secrets are resolved on the customer's side. | The service holds references to secrets. Secret values must be resolved on the customer's side and must not travel back to the platform. |

## What it builds on

| Existing part | Why a Station builds on it | Status of the part |
|---|---|---|
| Leases and fencing in [the job queue](../job-queue.md) | A Station's claim on work is a claimed job, so a Station that stalls loses its claim and cannot write after another has taken the work. | Exists. |
| The stream class of [the API](../api.md) ([streams](../../architecture/api/streams.md)) | A Station's long-lived connection is a session of the stream class, with its declared limits and its re-check of the caller. | In development. |
| Principals in the API ([identity and access](identity-and-access.md)) | A Station is to be a principal of its own, with its own identity. | In development. |

## What is decided and what is not

Decided: the fixed points above, and that claimed work and the stream class are the existing parts a Station uses.

Undecided: how a Station connects, how it is identified, the form of its messages, how work is routed to one Station rather than another, and the form of a secret reference. Nothing exists for any of them.
