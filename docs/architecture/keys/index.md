---
title: "Secrets and keys"
level: architecture
status: in-development
question: "How does the platform name a secret without holding its value, and what does a module share when it needs one?"
---

# Secrets and keys

**Question.** How does the platform name a secret without holding its value, and what does a module share when it needs one?

**Up:** [Architecture](../index.md)  
**Down:** [Encryption at rest](../crypt/index.md) · [Pipelines](../pipelines/index.md)

## Problem and scope

A module often needs a credential: a token that a Station uses to clone a repository, a password for a registry, a key for a git connection. The platform must not keep that value in its own tables, in its configuration or in an answer to a request, so each module names the secret and a Station resolves it when the value is used. The scope of `kernel/keys` is that naming: where a key is kept, who may use it and how it is rotated. Sealing stored values under a key of each Organization is [encryption at rest](../crypt/index.md), a different part.

Every module that needs a secret uses one reference type from this package, so a pipeline's credential, a git connection and a registry credential are written the same way and checked the same way.

## Mechanism

| Item | Built | Design |
|---|---|---|
| `SecretRef` | Yes, in `kernel/keys/secret.go`. Three fields: `store`, `key`, `field`. The field is optional. | A reference is the store that keeps the secret, the key in it and, when the store holds several values under one key, the field. |
| No value | Yes. The type has no field that can hold a value, and no module writes one. | A configuration, a row or an answer holds the reference, never the secret's text. A Station resolves the value at the moment of use and masks it in what it sends. |
| Wire form | Yes. The same JSON for every module: `store`, `key`, and `field` when set. | The contract shows the reference with the same three names. |
| Custody | No. | The operator chooses where each store keeps its values. |
| Rotation | No. | A reference stays the same when the value behind it is rotated. |
| Resolution on a Station | Yes, in `station/secrets`; the [vault](../vault/index.md) page says what is built and what is planned. | The Station looks up the value of a reference when a step needs it and never returns it to the server. |

Modules reach the package through the kernel's surface for modules (`tools/archtest`, the list of kernel packages a module may import). A module holds references only; a reference that names a value, or a field that holds one, is refused by the module's own checks.

## Invariants

| Invariant | Enforced by | Status |
|---|---|---|
| A reference holds no value. | The type has no value field; `TestASecretReferenceHoldsNoValue` names its fields. | Built |
| The reference's wire form is one form for every module. | `TestASecretReferenceHasOneWireForm`. | Built |
| A value that is a credential is refused where a reference is expected. | The module's checks on the reference shape (see [Pipelines](../pipelines/index.md)). | Built in the pipeline record |
| A value is resolved by a Station and never returned to the server. | Not yet built. | Planned |
