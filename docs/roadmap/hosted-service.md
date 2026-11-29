# The hosted service and sandboxed runners {#the-hosted-service-and-sandboxed-runners}

<p class="rm-crumbs"><a href="../roadmap.html">Roadmap</a> › Areas › Hosted service · <a href="../roadmap-list.html">as a list</a></p>

Launchway as a service, with the controls enterprises and regulated teams ask for. <!-- roadmap-status --> **Status.** As of 28 November 2026, 63 milestone items name this page: 0 available, 2 in progress and 61 planned (what is already in the Available today list is counted there). <!-- /roadmap-status --> **In short:** planned, in [Milestone 7](milestone-7.md), which also covers a protected demonstration that never shows the operator's own systems. The wall between Organizations is in progress: identity, configuration, keys, Git hosting, pull requests and Runner identities are already kept apart and tested, and the switch for a second Organization is still off. A local demo already runs from the [quick start](../start/quick-start.md).

## Two ways to run steps

```mermaid
flowchart TD
  Team["Your team"] --> Org["Your organization<br/>isolated from others"]
  Org --> Eng["Hosted engine"]
  Eng --> Sb["Sandboxed hosted runners"]
  Own["Runners on your machines"] -->|"outbound connection only"| Eng
```

With runners on your own servers or clusters, code and secrets stay inside your network.

## What stays with you, and what crosses

```mermaid
flowchart TD
  subgraph H["Hosted service"]
    Acc["Accounts and billing"]
    Conf["Configuration and approvals"]
    Coord["Coordination and status"]
  end
  subgraph C["Your side: the site agent"]
    Run["Runners"]
    Sec["Your secret store"]
    Net["Your clusters, metrics, logs, DNS"]
    Keep["Your logs and audit"]
  end
  C -->|"calls out only"| H
  Never["Never crosses: traffic, logs, code,<br/>database contents. Secrets cross only<br/>if you choose that placement"] -.-> H
```

The hosted service is the control plane: it remembers who you are, what you have configured and what should happen next. Your side does the work and holds the data. It sees names, states, counts and timings, and the pages you read are drawn in your browser from data fetched live from your site agent. It has no way to open a connection into your network.

### Where secrets live

In every setup secrets are encrypted at all times except the moment of use. What differs is where they are held:

- **Fully hosted:** secrets are held on the platform, sealed with the Organization's own key, and are never readable by the vendor console.
- **Hosted with your own Runners:** you may keep every secret in your own cloud secret manager or vault, or on your own premises. The Runner reads the value at the moment of use, and the hosted service then never holds the values.
- **Self-hosted:** everything stays on your side.

Today pipelines hold references and a Runner reads the value from a vault, the environment or a file; stored secrets and tokens are sealed under a key outside the database. A built-in secret store, secret stores as shared connections and keeping values at your site are planned.

## Your own Organization, and what the service sees {#your-own-base-and-what-the-service-sees}

```mermaid
flowchart TD
  V["Vendor console<br/>counts, plans, service health"] -.->|"sees the service only"| A
  A["Customer A's Organization<br/>complete and private"]
  B["Customer B's Organization<br/>complete and private"]
  Op["The operator's own Organization<br/>walled off"]
  A -. "no route" .- B
  A -. "no route" .- Op
  A -->|"you choose what to send"| T["Support ticket and bundle"]
  T --> V
```

Every customer has its own Organization, and the service operator’s own Organization is a separate Organization that no customer or demonstration visitor can see, list or guess. A suite of tests tries every route from one Organization into another and gates every release. The vendor console shows how many Organizations exist, plans, usage and the health of the hosted side, and never repositories, logs, secrets or traffic. Vendor access is a separate sign-in, entered on purpose with a reason and a time limit, and every vendor action appears in the customer’s own audit log. When something is wrong you open a ticket and choose what goes in a support bundle, with a preview of exactly what will be sent.

## Isolation layers for hosted steps

```mermaid
flowchart TB
  subgraph L1["Layer 1: the boundary"]
    VM["One isolated machine per run"]
  end
  subgraph L2["Layer 2: the network"]
    Net["No route to anything but the internet<br/>own source address, kill switch"]
  end
  subgraph L3["Layer 3: the supply"]
    Img["Images fetched through a checking proxy"]
  end
  subgraph L4["Layer 4: limits"]
    Q["Firm quotas: processors, memory, disk, time, bandwidth"]
  end
  subgraph L5["Layer 5: watching"]
    W["Metering, alerts, audit"]
  end
  L1 --> L2 --> L3 --> L4 --> L5
```

Each layer assumes the one before it can fail. The same profile is available to any self-hosted server that wants to run untrusted work.

## Sign up and go

The first customers are start-ups, freelancers and small teams, so the front door is short: an email address or an existing account, proof of the address, a strong second factor (a passkey, or an authenticator app, with recovery codes shown once), a name for your Organization, plain terms and a guided first Repository. Text-message codes are not offered on purpose, because they can be taken over. Recovery goes through your other factors or a waiting period with notices; staff cannot reset a second factor or let anyone in.

## Five ways to run, and easy moves between them

```mermaid
flowchart LR
  H["Shared hosted<br/>everything in your own Organization"]
  X["Dedicated hosted<br/>one installation per customer"]
  D["Hybrid<br/>your Runners in your datacentres and clouds"]
  S["Self-hosted<br/>including air-gapped"]
  C["One public cloud<br/>everything in one cloud account"]
  H <-->|"previewed, verified, reversible"| D
  X <--> D
  D <--> S
  H <--> S
  S <--> C
```

Shared hosted needs nothing installed, and the service says plainly that it then stores your code and secrets, encrypted in your own Organization. Dedicated hosted is the same product as one installation for one customer, run for them by the vendor. Hybrid keeps the control plane hosted (or self-hosted) and puts your Runners in your own datacentres and clouds. Self-hosted includes networks with no outside access. And everything can run in a single public cloud account. All five are planned unless a milestone item says otherwise. If you would rather keep your files, one command on your machine connects it outward to the service: nothing is opened and no tunnel is set up. In the smallest form, two people each enter that command and both reach the files through Launchway over an end-to-end encrypted session; the relay in the middle carries only ciphertext, and the hosted side keeps only accounts, who is on the team, which machines are online and opaque identifiers. With two machines every repository has a full copy on each; protected branches have one home at a time, and a true disagreement is kept visible, never overwritten.

Moving is one operation for one Repository or a whole Organization, in either direction. It shows a preview first, mirrors the repositories while you keep working, verifies every reference, switches in seconds, keeps the old address redirecting and offers a rollback window before the source is deleted. Secret values travel re-sealed to the destination, never in the clear.

## Limits, and never a place to park files

Each hosted Organization has a size ceiling. As an Organization approaches it you get plain notices and a guided move, and at the ceiling only the growing kind of data stops: reading, cloning, exporting and moving always work, and nothing is deleted for being over. The hosted service is also never somewhere to store arbitrary files: nothing is public or anonymous, there is no general file storage, quotas and identity checks are strict, and there is a published way to report abuse, with takedown and suspension. Plans have every feature on; a plan changes limits, never features, and the spend limit starts at zero. Prices and numeric limits are not decided.

## Opening in stages

```mermaid
flowchart LR
  A["1. Invited people"] --> B["2. Files on your own machines"] --> C["3. Fully hosted on rented capacity"] --> E["4. Hosted runners"]
```

Each stage opens only when its checks and all earlier ones are green, including the tests that try every route from one Organization into another, and an independent security test before the first public opening.

## Identity and audit

Organizations are isolated and tested for it. Directory groups, built-in accounts with passkeys, a tamper-evident audit log, retention and legal hold, encryption at rest and a PCI DSS and HIPAA evidence pack are in the same milestone. Launchway supports compliance work; it is not a certification.

Go back to the [Roadmap](../public/roadmap.html).
