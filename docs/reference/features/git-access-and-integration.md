---
title: "Feature ledger: Git access and integration"
level: reference
status: next
question: "Which capabilities does the platform specify in git access and integration, and where is each specified?"
---

# Feature ledger: Git access and integration

**In short.** 20 capabilities in this area. Each row carries its own status: this area mixes rows that are built, being built and planned. The design notes and statuses are explained on the [feature ledger](../feature-ledger.md).

**Up:** [Feature ledger](../feature-ledger.md)

### Clone protocols

| Capability | Design note | Specified in | Status |
|---|---|---|---|
| Smart HTTP for ref advertisement, fetch and push under a clone address | - | [Git access and integration: Clone protocols](../../architecture/git/access.md#clone-protocols) | Planned |
| Browser visit to a clone address redirects to the repository page | - | [Git access and integration: Clone protocols](../../architecture/git/access.md#clone-protocols) | Planned |
| Dumb HTTP refused | - | [Git access and integration: Clone protocols](../../architecture/git/access.md#clone-protocols) | Planned |
| Protocol version 2 with the client header checked | - | [Git access and integration: Clone protocols](../../architecture/git/access.md#clone-protocols) | Planned |
| Shallow clone, deepen and unshallow, also accepted by the hosted server | - | [Git access and integration: Clone protocols](../../architecture/git/access.md#clone-protocols) | Planned |
| HTTPS credentials as Basic password, Basic user with empty password, and Bearer | - | [Git access and integration: Clone protocols](../../architecture/git/access.md#clone-protocols) | Planned |
| Credentials in the URL query refused | - | [Git access and integration: Clone protocols](../../architecture/git/access.md#clone-protocols) | Planned |
| Basic credentials refused over plain HTTP unless loopback or explicitly allowed | - | [Git access and integration: Clone protocols](../../architecture/git/access.md#clone-protocols) | Planned |
| Anonymous clone of public repositories, with a challenge for private and missing ones | - | [Git access and integration: Clone protocols](../../architecture/git/access.md#clone-protocols) | Planned |
| A Git request with no credential when sign-in is turned off | Sign-in cannot be turned off; no caller becomes the server actor | [Organizations and their people](../../concepts/organization-people.md) | Building |

### Keys and tokens

| Capability | Design note | Specified in | Status |
|---|---|---|---|
| Personal API tokens with mandatory expiry, role cap, Project patterns, repository list, read or write access and source address ranges, shown once, recording the last address used and who minted them | Tokens are made, checked and revoked in the kernel with a bounded life; no operation makes one, and project patterns, repository lists and address ranges are not built | [Git access and integration: Keys and tokens](../../architecture/git/access.md#keys-and-tokens) | Building |
| Tokens created only from a browser session | - | [Git access and integration: Keys and tokens](../../architecture/git/access.md#keys-and-tokens) | Planned |
| Repository-limited tokens bound by repository identity that lose a deleted repository | - | [Git access and integration: Keys and tokens](../../architecture/git/access.md#keys-and-tokens) | Planned |
| Repository credential: a repository administrator mints a read or write credential for that repository | Names never collide or get cut short | [Git access and integration: Keys and tokens](../../architecture/git/access.md#keys-and-tokens) | Planned |
| A Flight gets a run token for a repository only when whoever started it can read that repository | Run tokens judged by the same rules as people | [Git access and integration: Keys and tokens](../../architecture/git/access.md#keys-and-tokens) | Planned |
| Short-lived read-only credential for one repository and one Flight, minted at claim time | The Station signs requests with its own key; no bearer credential is stored | [Git access and integration: Keys and tokens](../../architecture/git/access.md#keys-and-tokens) | Planned |
| Passkeys, directory sign-in, single sign-on, provisioning, groups and collaborators for Git access | Passkeys and one issuer, with the rest added | [Organizations and their people](../../concepts/organization-people.md) | Building |

### Webhooks

| Capability | Design note | Specified in | Status |
|---|---|---|---|
| Webhook secrets stored encrypted | - | [Encryption at rest](../../concepts/encryption-at-rest.md) | Built |
| Delivery workers with timeouts, retries with backoff, and disabling a hook after repeated failures with the reason shown and audited | - | [Job queue](../../concepts/job-queue.md) | Built |
| Delivery that stops retrying unreadable payloads and leases work correctly | Bad payloads fail once and are marked | [Job queue](../../concepts/job-queue.md) | Built |
