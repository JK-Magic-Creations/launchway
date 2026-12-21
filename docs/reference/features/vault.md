---
title: "Feature ledger: Vault and secret connectors"
level: reference
status: next
question: "Which capabilities does the platform specify in vault and secret connectors, and where is each specified?"
---

# Feature ledger: Vault and secret connectors

**In short.** Rows of this area are built, building or planned, as each says. On the main branch a Station reads a secret through its store file and ceiling, hides it in a step's log, and the server grants a pipeline the use of a reference; the vault module keeps entries; naming an entry in a pipeline, bindings and the platform store are planned. The design notes and statuses are explained on the [feature ledger](../feature-ledger.md).

**Up:** [Feature ledger](../feature-ledger.md)

### Entries and bindings

| Capability | Design note | Specified in | Status |
|---|---|---|---|
| A secret entry has a name and a description, and the platform holds where its value is kept and never the value; the rotation date and the sealed version are planned | The vault module | [Vault](../../architecture/vault/index.md) | Building |
| An entry can be held by an Organization, a Project or a repository | - | [Vault](../../architecture/vault/index.md) | Planned |
| A binding limits an entry to named pipelines, refs, environments and target hosts; it is checked when a Flight is planned and checked again on the Station when the value is resolved | Today a grant to a repository or a pipeline and the ref rule are checked when a step is read, and the ref and the ceiling again on the Station | [Vault](../../architecture/vault/index.md) | Building |
| An agent cannot change a binding | Built for grants, the refs a secret may be used on, the credential of a pipeline and entries; bindings are planned | [Vault](../../architecture/vault/index.md) | Building |
| Every use of an entry is recorded with the Flight and the step, and never with the value | A secret withheld from a step is recorded today; the use of each attempt is planned | [Vault](../../architecture/vault/index.md) | Building |
| Variables that are not secret are set at the Organization, Project and repository levels, and each shows where its value comes from | - | [Pipeline definition: Variables and outputs](../../architecture/pipelines/definition.md#variables-and-outputs) | Planned |
| Masking covers multi-line values and the base64, URL and hex forms of a value | A one-pass matcher on the Station, bounded in memory | [Vault](../../architecture/vault/index.md) | Built |

### The platform store

| Capability | Design note | Specified in | Status |
|---|---|---|---|
| The platform store keeps only ciphertext, sealed to a site key, a key pair made on a Station host that only that Organization's Stations hold; the server never holds or sends a secret value | - | [Vault](../../architecture/vault/index.md) | Planned |
| An entry has versions, and a rotation keeps the last version until it is removed | - | [Vault](../../architecture/vault/index.md) | Planned |
| The site key and an offline Organization recovery key are backed up by the Organization and restored in a drill; the platform never holds either and cannot restore them | - | [Vault](../../architecture/vault/index.md) | Planned |

### Connectors to outside secret stores

| Capability | Design note | Specified in | Status |
|---|---|---|---|
| A connector to an outside secret manager reads values by path with that manager's own sign-in methods, on the Station | HashiCorp Vault and OpenBao key-value stores, version 1 and 2, with a token, the Kubernetes method or AppRole | [Vault](../../architecture/vault/index.md) | Built |
| A connector reads Kubernetes secrets in the cluster of the Station | One data key of a listed Secret, with the Pod's token; the chart does not yet grant the right to read | [Vault](../../architecture/vault/index.md) | Building |
| Connectors to the secret managers of the large cloud providers | - | [Vault](../../architecture/vault/index.md) | Planned |
| A Flight can sign in to a cloud with a short-lived identity token of its attempt, which names its Organization, repository and ref, so no cloud secret is stored | - | [Vault](../../architecture/vault/index.md) | Planned |
| Dynamic secrets are requested by the Station from an outside secret manager for one Flight and revoked when it ends | - | [Vault](../../architecture/vault/index.md) | Planned |
