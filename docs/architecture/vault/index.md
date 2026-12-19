---
title: "Vault"
level: architecture
status: in-development
question: "How does the platform keep named secrets and their rules, while a value is opened only on a Station of the Organization?"
---

# Vault

**Question.** How does the platform keep named secrets and their rules, while a value is opened only on a Station of the Organization?

**In short.** A pipeline will name a vault entry. The platform keeps the entry (which store, which key, what it is used for, who may name it, where a credential may be sent) and never a value it can open. A Station asks for the entries a held step declared, the platform checks the rules and answers with references, and the Station reads the value, masks it, gives it to the step and forgets it. Three readers sit behind one interface: the Station's own store, an outside secret manager and Kubernetes secrets.

::: warning Partly built
On the main branch: the secret reference type, and the Station's resolver, which reads a value through a configured store, bounds its size and time, hides a reader's error text and checks that the value can be masked and returns it. Registering the value with the masker is the caller's job, and no step runs through the resolver on the main branch yet. The Station's store and ceiling files and the fuller masker are being built on branches. Entries, bindings, hand-out, the connectors and the platform's own store are planned. Each invariant below says which.
:::

**Up:** [Vault and secrets](../../concepts/next/vault.md) · [Architecture](../index.md)  
**Down:** [Secrets and keys](../keys/index.md) · [Pipeline execution: Secrets](../pipelines/execution.md#secrets) · [Encryption at rest](../crypt/index.md) · [Vault ledger](../../reference/features/vault.md)

## Problem and scope

A secret kept where the server can open it is a secret the server can lose. A secret pasted into a pipeline file is in every clone. A store configured only on each runner cannot be shown, tested or limited by the platform. The design keeps the value with the customer, gives the platform the catalog and the rules, and checks the rules twice: when a Flight is planned and again when the value is handed out.

In scope: vault entries and their bindings, the Station's store layer and ceiling, hand-out, masking, audit, the connectors, and the platform's own store. Out of scope: how a module names a secret ([Secrets and keys](../keys/index.md)), the sealing of the platform's own columns ([Encryption at rest](../crypt/index.md)), and cloud identity tokens ([Pipeline execution: Secrets](../pipelines/execution.md#secrets)).

| Who | What they get |
|---|---|
| One developer | A reference to a Kubernetes Secret in the Station's namespace, or an entry in the platform's own store, written from the command line. |
| An enterprise | Entries with bindings by Project, ref, event and host; connectors to the Organization's secret managers; a ceiling on each Station that the platform cannot widen; use recorded on every step attempt. |

## Invariants

| Id | Property | Held by | Status |
|---|---|---|---|
| VAULT-1 | A reference names a store, a key and optionally a field, and the type has no field that could hold a value. | `kernel/keys` `SecretRef`. | Built |
| VAULT-2 | A Station resolves a reference only through a configured store; an unknown store, an empty value, a value over the size bound or a value the masker cannot hide is refused with a fixed text. | `station/secrets` resolver. | Built |
| VAULT-3 | A reader's error text never reaches the caller, and one read is cut at a time limit after which the store counts as unavailable. | `station/secrets` resolver. | Built |
| VAULT-4 | Every resolved value is masked in every byte a step sends back. A value with a line break, and the base64, URL and hex forms of a value, are masked only after the fuller masker lands. | STN-6 and the masker. | Building |
| VAULT-5 | A Station has a ceiling it reads at start: the stores and keys it will ever read and, for a credential, the hosts it may go to. The platform cannot widen it, and a request outside it reads nothing. | The store layer of the Station. | Building |
| VAULT-6 | The platform holds no value in any form it can open: not in a row, an entry, a log, an error, an answer or a metric. A write is refused unless it is an envelope sealed to the fingerprint of a registered site key. The platform checks only the shape of the envelope, so it cannot prove that the content is ciphertext; the command line is the documented writer. | A schema with no value column, the shape check, and a test that searches every table and answer for a planted value. | Planned |
| VAULT-7 | A binding limits an entry by Project, ref, event and, for a credential, host, and it can only narrow. It is checked when a Flight is planned and again when the value is handed out; a step it refuses fails before its container starts. | The vault module and the planner. | Planned |
| VAULT-8 | A Station is handed only the entries a step it holds declared, under the item's fence. Another Organization's entry answers as a missing one. | The hand-out. | Planned |
| VAULT-9 | An agent cannot change a binding or write a value, and no operation that takes or returns a value is offered as an agent tool. | The contract's safety and agent marks. | Planned |
| VAULT-10 | The platform's own store keeps only ciphertext, sealed to a public key of a site, which is a pool of the Organization's Stations. Only a Station that holds the site's private key can open it. | Sealing on the customer's side, before the value reaches the platform. | Planned |
| VAULT-11 | Each change of an entry, a binding, a site key or a value version is one ledger entry. Each hand-out is written on the step attempt with the entry names and versions, never a value. | The ledger and the attempt record. | Planned |
| VAULT-12 | The outside secret manager and Kubernetes secrets are read through the same interface as the platform's own store, with equal standing. A Kubernetes reader stays in the Station's own namespace and cannot list or watch. | The Station's readers. | Planned |

## Components

| Component | Where | Responsibility |
|---|---|---|
| Reference | `kernel/keys` | The one type that names a secret. |
| Resolver | `station/secrets` | Reads, bounds, and masks. |
| Store layer and ceiling | `station/secrets` | Which stores exist on this Station and what they may read. |
| Vault module | planned `modules/vault` | Entries, bindings, site keys and sealed versions. |
| Readers | the Station | The platform's own store, an outside secret manager, Kubernetes secrets. |

```mermaid
%% alt: A pipeline names a vault entry; the platform checks the binding and answers with a reference; the Station reads the value from its store, masks it and gives it to the step.
flowchart LR
  PIPE["pipeline names an entry"]
  PLAT["platform: entry, binding, check"]
  ST["Station: ceiling, reader, masker"]
  STORE["store: own, outside manager, Kubernetes"]
  STEP["step"]
  PIPE --> PLAT
  PLAT -- "references, never a value" --> ST
  ST -- "read" --> STORE
  ST -- "masked value" --> STEP
```

*Figure: the platform's answer holds only references; the value moves from the store to the step on the Station.*

## Mechanism

**Entry.** An entry has a name, a store kind, a store name, a key, an optional field, a use (a step variable, a Git credential or a registry credential) and a description. It holds no value and no ciphertext.

**Binding.** The binding of an entry names the Projects, refs and events that may use it and, for a credential, the hosts it may be sent to. The check is repeated at hand-out, so a binding narrowed after planning refuses the step.

**Station.** The Station's store file names its stores; its ceiling file says which stores and keys it will read and where a credential may go. Both are read once at start and refused if others can write them. A credential goes only where the entry's list and the ceiling's list both allow.

**The platform's own store.** A site is a pool of Stations. Its key pair is made on a Station host; the public key is registered with the platform and shown at every write. A value version is sealed to each allowed site key on the writer's side, with the command line, before it is sent, so the platform stores `enc` and ciphertext only. A Station fetches the ciphertext of an entry it was handed, opens it locally and continues like any other reader. A person who loses a site's private key loses the values sealed only to it, so the write asks for a recovery copy sealed to an Organization recovery key kept offline, or a written refusal. The site key and the recovery key are never with the platform, and they are not the platform-held key of [Encryption at rest](../crypt/index.md).

**Connectors.** The outside secret manager reader signs in by token or by the cluster's own method and reads key-value paths; login tokens live in memory only and values are never cached. The Kubernetes reader reads one named Secret and one data key in the Station's namespace.

## Data model

| Planned table | Notes |
|---|---|
| `vault.entries` | Walled per Organization; a unique name per Organization; no value column. |
| `vault.bindings` | One per entry: Projects, refs, events, hosts. |
| `vault.site_keys` | Public key and fingerprint of a site. |
| `vault.sealed_versions` | Ciphertext of each version for each site key; old versions kept to a set number. |

## Failure modes

| Situation | What happens |
|---|---|
| Entry missing, or its binding refuses the pipeline | The Flight fails at planning, naming the entry. |
| Binding narrowed after planning | The step fails at hand-out, before its container starts. |
| Store unavailable | Told apart from not found; the Station retries for a short window (planned). |
| Value cannot be masked | Refused; the step does not get it. |
| Site private key lost | Values sealed only to it are unreadable, unless a recovery copy exists. |

## Limits

| Limit | Value |
|---|---|
| Size of a value the Station accepts | 64 KiB (built). |
| Time of one read | 10 seconds (built). |
| Entries per Organization | A setting, planned. |

## Trade-offs

| Decision | Rejected | Why | Cost accepted |
|---|---|---|---|
| The platform's own store is ciphertext it cannot open. | Values sealed under the platform-held Organization key in the control plane. | The platform would hold a value it can open. | The writer must seal on its side, and a lost site key is a lost value. |
| One record of use for each step attempt. | One ledger entry for each read. | The same facts at a fraction of the writes; the read happens on the Station. | No record of a read the Station did not report. |
| A pipeline names an entry only. | Also allowing a raw store and key. | A binding cannot protect a path nobody registered. | Every secret needs an entry first. |

## Verification

The resolver has tests for fixed refusals, the size bound, the time limit and the masker's agreement. Planned: a search of every table and answer for a planted value, a test that an agent cannot bind or write, and a proof run reading from all three stores with every value masked, including a base64 copy.

## Known limits

Rotation schedules, dynamic secrets, the secret managers of the large cloud providers and web pages for entries are not in the first version. A caller using the raw interface could send plaintext to the write operation; the command line is the documented writer, and the platform checks only the shape.
