---
title: "Vault and secrets"
level: concepts
status: in-development
question: "How will the platform name, store and hand out secrets without ever holding a value it can read?"
---

# Vault and secrets

**In short.** A secret will be a named entry with bindings that say which pipelines, refs, environments and hosts may use it. The platform will keep only ciphertext sealed to a site key, which only that Organization's own Stations hold, and connectors will read values from outside secret managers on the Station. The server will never hold or send a secret value.

::: warning Partly built
A Station resolves a step's secret reference from its own store files or from Kubernetes Secrets, and its masker hides the value, in several encodings, from everything the step writes; an administrator grants references to pipelines. Named entries, bindings, the platform store and the connectors are planned.
:::

**Up:** [Product model](../product-model.md)  
**Down:** [Vault architecture](../../architecture/vault/index.md) · [Pipeline execution: Secrets](../../architecture/pipelines/execution.md#secrets) · [Feature ledger: Vault and secret connectors](../../reference/features/vault.md)

A **vault entry** is a named secret with a description and a rotation date. A **binding** limits it to named pipelines, refs, environments and target hosts. A **connector** reads values from an outside secret manager or from Kubernetes secrets in the cluster of the Station. The **platform store** is for teams that have no other store.

## The problem it solves

A secret kept where the server can read it is a secret the server can lose. A secret pasted into a pipeline file is a secret in every clone. The design keeps values on the customer's side: the pipeline names a reference, the Station will resolve it when a step needs it, and the server never sees the value.

## What a person does

| Step | One developer | An enterprise |
|---|---|---|
| Name | A reference in the pipeline names the store and key. | Entries with bindings at the Organization, Project or repository. |
| Store | A Kubernetes Secret in the Station's namespace. | A connected outside secret manager, or the platform store. |
| Limit | Bind an entry to one pipeline. | Bind to refs, environments and hosts; agents cannot change a binding. |
| Check | Masking of every resolved value. | Use of an entry recorded with the Flight and step, never the value. |

## Guarantees

| Guarantee | Meaning | Held by |
|---|---|---|
| The server never holds a value | A reference has no value field, and the server never sends a credential value to a Station. | [STN-5](../../architecture/pipelines/execution.md#invariants) |
| Masked everywhere | Every byte a step sends passes the masker of the values resolved for it. | [STN-6](../../architecture/pipelines/execution.md#invariants) |
| Platform store is ciphertext | Values sealed to a site key, made on a Station host, that the platform never holds. | [Vault ledger](../../reference/features/vault.md) |

## How it fits

```mermaid
%% alt: A pipeline names an entry; the platform answers with a reference; the Station reads the value from its store and masks it for the step.
flowchart LR
  P["pipeline names an entry"]
  C["platform: entry and binding"]
  S["Station: ceiling and masker"]
  K["store on the customer side"]
  P --> C
  C -- "reference only" --> S
  S -- "read" --> K
```

*Figure: the value travels from the store to the step on the Station and never through the platform.*

## What it is not

It is not a place where the platform reads your secrets for you. A value the platform can open would defeat the point.

## Go deeper

- [Vault architecture](../../architecture/vault/index.md), [Pipeline execution: Secrets](../../architecture/pipelines/execution.md#secrets) and the [Vault ledger](../../reference/features/vault.md).
- [Encryption at rest](../encryption-at-rest.md).
