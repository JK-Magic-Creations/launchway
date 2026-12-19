---
title: "Feature ledger: Vault and secret connectors"
level: reference
status: next
question: "Which capabilities does the platform specify in vault and secret connectors, and where is each specified?"
---

# Feature ledger: Vault and secret connectors

**In short.** 15 capabilities in this area. Every row is planned: a Station resolves a secret reference today, and nothing yet stores or names an entry. The design notes and statuses are explained on the [feature ledger](../feature-ledger.md).

**Up:** [Feature ledger](../feature-ledger.md)

### Entries and bindings

| Capability | Design note | Specified in | Status |
|---|---|---|---|
| A secret entry has a name, a description and a rotation date, and its value is sealed when it is entered and is never shown again | - | [Pipeline execution: Secrets](../../architecture/pipelines/execution.md#secrets) | Planned |
| An entry can be held by an Organization, a Project or a repository | - | [Pipeline execution: Secrets](../../architecture/pipelines/execution.md#secrets) | Planned |
| A binding limits an entry to named pipelines, refs, environments and target hosts; it is checked when a Flight is planned and checked again on the Station when the value is resolved | - | [Pipeline execution: Secrets](../../architecture/pipelines/execution.md#secrets) | Planned |
| An agent cannot change a binding | - | [Pipeline execution: Secrets](../../architecture/pipelines/execution.md#secrets) | Planned |
| Every use of an entry is recorded with the Flight and the step, and never with the value | - | [Pipeline execution: Secrets](../../architecture/pipelines/execution.md#secrets) | Planned |
| Variables that are not secret are set at the Organization, Project and repository levels, and each shows where its value comes from | - | [Pipeline definition: Variables and outputs](../../architecture/pipelines/definition.md#variables-and-outputs) | Planned |
| Masking covers multi-line values and the base64, URL and hex forms of a value | - | [Pipeline execution: Secrets](../../architecture/pipelines/execution.md#secrets) | Planned |

### The platform store

| Capability | Design note | Specified in | Status |
|---|---|---|---|
| The platform store keeps only ciphertext, sealed to a key of the Organization that only that Organization's Stations can open; the server never holds or sends a secret value | - | [Pipeline execution: Secrets](../../architecture/pipelines/execution.md#secrets) | Planned |
| An entry has versions, and a rotation keeps the last version until it is removed | - | [Pipeline execution: Secrets](../../architecture/pipelines/execution.md#secrets) | Planned |
| The Organization key is backed up by the Organization and restored in a drill; the platform cannot restore it | - | [Pipeline execution: Secrets](../../architecture/pipelines/execution.md#secrets) | Planned |

### Connectors to outside secret stores

| Capability | Design note | Specified in | Status |
|---|---|---|---|
| A connector to an outside secret manager reads values by path with that manager's own sign-in methods, on the Station | - | [Pipeline execution: Secrets](../../architecture/pipelines/execution.md#secrets) | Planned |
| A connector reads Kubernetes secrets in the cluster of the Station | - | [Pipeline execution: Secrets](../../architecture/pipelines/execution.md#secrets) | Planned |
| Connectors to the secret managers of the large cloud providers | - | [Pipeline execution: Secrets](../../architecture/pipelines/execution.md#secrets) | Planned |
| A Flight can sign in to a cloud with a short-lived identity token of its attempt, which names its Organization, repository and ref, so no cloud secret is stored | - | [Pipeline execution: Secrets](../../architecture/pipelines/execution.md#secrets) | Planned |
| Dynamic secrets are requested by the Station from an outside secret manager for one Flight and revoked when it ends | - | [Pipeline execution: Secrets](../../architecture/pipelines/execution.md#secrets) | Planned |
