---
title: "Git access and integration"
level: architecture
status: in-development
question: "How do people, machines and outside hosts reach repositories, and how are files browsed, searched, mirrored and imported?"
---

# Git access and integration

**Question.** How do people, machines and outside hosts reach repositories, and how are files browsed, searched, mirrored and imported?

The smart HTTP transport door is built for anonymous clone and fetch of a public repository, and for clone, fetch and push with an API token. The other credential, webhook, mirror, connection and browsing parts on this page are planned. Every invariant below is planned, and a name in a code span for those parts is a planned spelling, not an identifier that exists in the repository.

**Up:** [Git hosting](index.md)  
**Down:** [Pull requests and review](review.md) · [Identity and access](../../concepts/next/identity-and-access.md)

## Problem and scope

A repository is reached by Git clients, by machines with narrow credentials, by pipelines, by agents, and by other systems through webhooks and mirrors. An Organization may also keep its code on an outside Git host and still get the platform's features through a connection, with the outside host remaining the source of truth.

In scope: clone protocols, keys and tokens, service accounts and agents, webhooks, mirroring, connecting outside hosts, large files and locking, browsing and rendering, search, import and export, secret scanning at push, and the question of a compatible API.

| Who | What they get |
|---|---|
| One developer | HTTPS clone with a credential helper and browser sign-in from the command line, an SSH key, a token for a script; or a connection to the Git host they already use. |
| An enterprise | SSH certificates from their own authority, repository-limited and expiring tokens, service accounts, agent identities that narrow a person's rights, push and pull mirrors, audited reads, and an indexed search across the Organization filtered by permission. |

## Invariants

| Id | Property | Will be held by | Test that must fail it | Status |
|---|---|---|---|---|
| GIT-41 | Every credential that reaches Git has an expiry, a scope and an owner, is shown once at creation, and is recorded when used. | Credential types require all three. | Create a token without expiry. | Planned |
| GIT-42 | A Flight's clone token is read-only, valid for one repository and one item of the Flight, and ends with the item. | The read credential of an item; see [STN-10](../pipelines/execution.md#invariants). | Use the token after the item or on another repository. | Built |
| GIT-43 | A webhook delivery is always signed with the hook's secret; a delivery whose secret cannot be read is not sent and is recorded as failed. | Signing before send. | Break the secret; nothing unsigned leaves. | Planned |
| GIT-44 | A mirror's or connection's credential is a reference resolved where it is used; the platform stores no value. | Reference types. | Search stores for the value. | Planned |
| GIT-50 | A push mirror is pushed by a Station using a credential opened only there, and the server never holds that credential. | A vault entry of use git, bound to the target host ([Vault](../vault/index.md)). | Search the server's tables and logs for the credential after a push. | Planned |
| GIT-45 | An action on an outside host through a connection never exceeds what the person behind it may do on that host, and is attributed to that person. | The connection acts as its identity with the person recorded; outside permission checked. | A person without write access on the outside host asks for a write-back. | Planned |
| GIT-46 | Search results are filtered by read permission when the query runs; a repository the person cannot read contributes nothing, not even a count. | Permission filter in the query. | Search a term that exists only in an unreadable repository. | Planned |
| GIT-47 | A locked large file can be pushed only by the lock holder; a lock can be broken only by a person with the right, and the break is recorded. | Lock rows checked in the policy stage. | Another person pushes a locked path. | Planned |
| GIT-48 | Every read of repository content over Git and the API is recorded in the ledger with a retention the Organization chooses. | Read entries. | Clone and check the entry. | Planned |
| GIT-49 | An outside address the server must contact (for a pull mirror on a hosted installation) passes the egress guard: loopback, link-local, metadata and private ranges are refused unless allowed, checked again after name resolution. | Egress guard. | A mirror of a loopback address is refused. | Planned |

## Components

| Component | Planned path | Responsibility |
|---|---|---|
| Transport | `modules/git/role`, `modules/git/gitssh`, `kernel/api/transport.go` | Built for smart HTTP anonymous public clone and fetch, and for clone, fetch and push over SSH with a person's key. Authenticated fetch over HTTP and archive are planned. |
| Credentials | `kernel/access` | Keys, tokens, certificates, service accounts, agents. |
| Webhooks | `modules/git/hooks` | Repository and owner hooks, delivery, redelivery. |
| Mirrors | `modules/git/mirror` | Pull and push mirrors. |
| Git connection | `modules/gitconnect` | Outside hosts as connections. |
| Large files | `modules/git/lfs` | The large-file protocol and locks, bytes in blob storage. |
| Browse and search | `modules/git/browse`, `modules/git/search` | Tree, file, blame, history, compare, rendering, indexed search. |

```mermaid
%% alt: A connection to an outside host receives its webhooks through the server, while every call to the host, including write-back, goes through a Station.
sequenceDiagram
  participant H as outside Git host
  participant S as server
  participant T as Station
  H->>S: webhook: push to main
  S->>S: record event, plan from definition
  S->>T: task: read definition at commit
  T->>H: fetch file with resolved credential
  T-->>S: definition bytes
  S->>T: Flight steps
  T->>H: commit status and comment
```

*Figure: the outside host stays the source of truth, and only the Station, holding the credential, calls it.*

## Mechanism

### Clone protocols

Smart HTTP is built for anonymous public clone and fetch at `/{organization}/{name}.git`, the bare form: nothing stands in front of the Organization. The old server wrote its addresses with a `/git/` in front and also accepted the bare form, and one server serves both by configuration: the bare form always, and each prefix given with the repeatable flag `-git-address-prefix` (a deployment whose repositories are written with `/git/` adds `/git`). The door tries the longest prefix first. A word may begin a prefix only when no Organization can hold it (the kernel reserves `git`), or the server does not start; and the word of a prefix never begins the bare form, so `/git/acme/info/refs` is not the repository `acme` of an Organization named `git`. A path that is no address is not found: the root, a name with no route after it, and, when `/git` is not configured, the `/git/` form. A first segment too short or malformed to be an Organization (a reserved word of two characters, such as `v1`) answers 400 as a slug that is not canonical; a longer reserved word names no Organization, so it finds no repository and is answered as a missing one (401). The kernel's reserved words are tied to the product's top-level addresses by a test: a new top-level route or planned word that is not reserved fails it. A word can be reserved only while no Organization holds it, so a new top-level word needs a check against the existing Organizations when the server is upgraded; that check is not built. What an outsider can learn from an answer is whether an Organization name is taken (an Organization's name is public in its clone addresses); never whether a repository exists, because a missing repository and a private one in an existing Organization take the same path and give the same answer. A name the repository once had is answered through the old-name record. The notice line that tells a client the repository has moved is not built. The door authenticates only from the Authorization header and refuses every Cookie header, so a browser session never authorizes a transport request. Anonymous receive is refused. A private fetch and a push take an API token (`lwp_` for a person, `lws_` for a service account, see [tokens](../access/tokens.md)), sent as a Bearer credential or as the password of a Basic one with any user name. What the token may do is its grant within its holder's rights at the request (`git.read` for a fetch of a private repository, `git.push` for a push), and the door decides it again for every request: receive is open to every caller the Authorizer allows and to no one else, never switched on or off for the installation as a whole. A repository that is private and one that is missing are answered alike to a caller that may not read it: to a caller with no credential or a refused one, a request to sign in (401), and to one with a good token that holds no right to it, not found (404). Each token has a rate limit of its own on the transport (2 requests a second, a burst of 120) that each server instance keeps for itself and that is separate from the bucket the same token has at the API door; a request over it is answered 429 with `Retry-After`. The right `git.push` covers every ref of the repository, deletes and forced updates included, until branch protection is built, and it is judged once, at the start of a push: a right taken away while a push streams does not stop that push. A request with more than one Authorization header is refused (400), and the use of a token at this door is noted as it is at the API door: when it was last used and from which address (the client a trusted proxy names, or the peer), and the entry of its use in the Organization's ledger. The listener does not terminate TLS, and the server refuses a Basic credential on any request that did not arrive over TLS (400), with no exception for a loopback address or for a request that a proxy in front has already decrypted. So today a client sends the token as a Bearer credential (for the Git client, `git -c http.extraHeader=...`), and the listener is to be reached only through the operator's HTTPS front; the Basic form, which a credential helper uses, is accepted by the token check and waits for TLS on the listener itself. The transport's database unit ends before repository data streams, and a receive's acknowledged refs are recorded in a later short write unit.

Partial clone, shallow fetch, deepen and unshallow, and archive download (tar and zip, size bounded, recorded) remain planned. Protocol version 2 is served for fetch.

### SSH

The clone address over SSH is `git@host:organization/name.git` (or `ssh://git@host/organization/name.git`), with the same Organization and repository names as HTTPS, old names included. The user name is always `git`; who the caller is comes from the key.

- **Keys.** A person registers public keys under their account (`/v1/access/member/ssh-keys`: add with a name, list, remove). A key belongs to the person, so it works in every Organization they are a member of. Ed25519, ECDSA and RSA of at least 3072 bits are accepted; DSA, short RSA, certificates and keys with options are refused with the reason. A fingerprint (SHA256, as `ssh-keygen -l` shows it) is unique across the installation. Adding and removing a key need a recent passkey assertion and are recorded in the Organization's ledger with the key's id, its type and its fingerprint (never the key itself). A recovery of the person's sign-in removes their SSH keys with their passkeys. The last time a key was used is kept to the hour.
- **One decision.** The key finds the person; the person finds the member in the Organization of the address; and the same question the HTTPS door asks, through the same function (`transportDoor.ResolveNamed` ends where `resolve` ends), is put to the Authorizer for `git.read` or `git.push`. A push is held by the same switch as over HTTPS (`PushEnabled`), and the key is looked up again for every command, so a connection that was signed in with a key that has since been removed is refused at its next command; a transfer already running ends on its own. A person who is not a member is an anonymous caller there, so a private repository, a missing one and one in another Organization all answer alike. SSH and HTTPS cannot differ in who may do what.
- **Server.** The listener (`-git-ssh-listen`) presents a host key read from a file (`-git-ssh-host-key-file`). The server refuses to start when the file is missing, is not a private key, or can be read by other users, and never makes a key on its own in production (a development flag does). It accepts only the `git-upload-pack` and `git-receive-pack` commands for one repository address, and refuses a shell, a terminal, port forwarding, agent forwarding, subsystems and environment settings, except `GIT_PROTOCOL` for protocol version 2. A bare `ssh` login prints a one-line greeting and ends. Modern algorithms only. Connections are bounded per source address and per key, with a login grace time, an idle time and a maximum length, and a source that fails repeatedly, or that connects and leaves without signing in, is banned for a while. New connections are limited by rate per source, the key lookups one connection may cause and the sessions it may hold open are capped, and who a connection is travels with the connection itself. Failures are logged with the key's fingerprint and never with key material.
- **Limits and records.** A fetch or push is held to the limits of the HTTPS door (fetch bytes, push bytes, command bytes, idle time, duration, the Git process shares and the rates per address and per caller). A push is recorded as for HTTPS, and its entry also names the way (`way`: `ssh`) and the fingerprint of the key.
- **Difference from HTTPS.** Over HTTPS a push is held to a file before Git starts. Over SSH the commands are read and judged first, and the pack is then streamed to Git as it arrives, because the protocol has no end of input to wait for.
- **Not built.** Key expiry for a person's key, SSH certificates and `git-upload-archive`. Deploy keys are built, below.

The file may hold several private keys, one after the other, at most one of each type (Ed25519, ECDSA, RSA). The server presents every one, so a client that trusted any of them when the installation was hosted elsewhere keeps its trust after a move. The host key is shown to a person the first time they connect; they compare it with the fingerprint the installation publishes. The server logs the fingerprint at start.

### Keys and tokens

| Credential | Scope |
|---|---|
| Personal SSH key | A person; last use shown to the hour. Weak key types refused. Built; optional expiry is planned. |
| Deploy key | An Organization's, for the repositories it names; read-only unless write was asked for; optional expiry. Built, see [Deploy keys](#deploy-keys). |
| SSH certificate | Issued by the Organization's trusted authority; principals map to people. |
| Personal token | Mandatory expiry, a role ceiling, created only from a browser session with a recent passkey, shown once; Project patterns, a repository list (read or write) and allowed source address ranges are planned. |
| Repository credential | Minted by a repository administrator for one repository, read or write. |
| Flight clone token | GIT-42. |
| Launch write-back credential | The Launch's branch or a work branch; judged by every rule (GIT-6). |
| Agent credential | An agent identity narrowing a person's rights. |

Administrators list and revoke every token. A credential helper and browser sign-in let the command line obtain short-lived tokens. A page lists who can reach a repository: people with roles, deploy keys, tokens, mirrors.

### Deploy keys

A deploy key is an SSH public key that belongs to an Organization, not to a person, so a program can clone with a key that does not expire and that reaches only the repositories it names. Nothing about a person's account stands behind it: it keeps working when the people who set it up leave, and it is never a person's key or token in disguise.

- **What a key is.** A name, a SHA256 fingerprint, the ids of one to a hundred repositories of the Organization, an access level, and an optional end of life. The access level is `read` unless the request says `write`; write is never implied, and it obeys every rule a push obeys, as every writer does. Those rules are not built yet: branch protection and ref rules are planned, so until they exist a write key may push to every ref of its repositories, deletes and force pushes included. Prefer read-only keys, and make a write key only for a program that must push. A key has no end of life unless one is asked for. When it was last used is kept to the hour. A key of the same fingerprint cannot be a person's key and a deploy key, or two deploy keys, anywhere in the installation: the addition takes a lock on the fingerprint and looks at both tables, so two additions made at once cannot both succeed. A public key is no secret, so anyone who holds it can register it first as their own person key, and that blocks adding it as a deploy key; the key to add is one made for the program alone.
- **Live repositories only.** Each repository must be a live repository of the Organization when the key is added: an id that is not, whether another Organization's, mistyped, purged or in the trash, is refused with the id named. A repository that goes to the trash later keeps its id in the set and the list marks it; the key reaches it again if it is restored.
- **Repositories by id.** The set names repositories by their ids, so renaming a repository changes nothing about the key's access. A repository that is deleted answers as a missing one to everyone, the key included, and no repository outside the set is reachable: it is answered as a missing one, as are private repositories to a person who may not read them, and that holds for public repositories too.
- **Who may add one.** A member whose role holds `deploy_keys.manage` (maintainer and Owner). Adding a key needs a person's session and a recent passkey assertion, as a person's SSH key does; a token never adds a key. Listing and removing need the permission only, so a program with a maintainer-level token can list and remove them. `POST`, `GET` and `DELETE` on `/v1/organizations/{organization}/deploy-keys` (and `/{key}`) are the API; the command line and the MCP server offer the same three operations as `addDeployKey`, `listDeployKeys` and `removeDeployKey`. Adding and removing are recorded in the Organization's ledger with the key's id and fingerprint, never the key.
- **One decision.** The sign-in finds the key by its fingerprint, as it does a person's key, and the principal is the deploy key itself (the ledger's actor kind `deploy_key`). A fetch asks the Authorizer for `git.read` and a push for `git.push`, through the same function the HTTPS door and a person's key end in; the Authorizer holds the permission for a deploy key only in its own Organization, for the Git transport, and `git.push` only for a write key. The door then answers any repository outside the key's set as a missing one. The key is read again for every command, so a key that was removed, or has expired, since the connection signed in is refused at its next command; a transfer already running ends on its own. Deleting the Organization removes its keys.
- **Not the key of a repository.** A deploy key names a set, so one key can serve several repositories of an Organization. A key cannot be shared between Organizations.

#### Using a deploy key with a tool that deploys from Git

1. On the machine that runs the tool, make a key pair for it alone, with no passphrase if the tool cannot enter one: `ssh-keygen -t ed25519 -N "" -C "deploy tool" -f deploy_key`. The private half never leaves that machine.
2. Add the public half (`deploy_key.pub`) as a deploy key of the Organization, naming the repositories the tool reads, and leave the access level at `read`.
3. Give the tool the private key and the clone address `ssh://git@host/organization/name.git` (or `git@host:organization/name.git`). Most GitOps tools take an SSH private key and a known-hosts entry for the repository.
4. Give it the host key of the server as a known-hosts entry, taken from the fingerprint the installation publishes, so the tool checks whom it connects to (`ssh-keyscan -p PORT host` shows what the server presents; compare it with the published fingerprint before you trust it).
5. To rotate a key, add a new one, point the tool at it, and remove the old one: the next command on any connection of the old key is refused. A key with no end of life keeps working until it is removed, so the tool has no token to renew.

### Service accounts and agents

A service account is a non-person principal with its own tokens, created, disabled and deleted with them. An agent is a principal acting for a person with narrower rights, per-agent limits and quotas, and every commit, comment and pull request it makes is marked (GIT-30). See [identity and access](../../concepts/next/identity-and-access.md).

### Webhooks

Repository and owner hooks have a name, address, secret (shown once), events and an active flag. Events: push, branch and tag create and delete, repository, pull request (opened, edited, synchronized with the forced flag, closed, reopened, merged, ready, back to draft, review requested, auto-merge on and off), review, work item, release, check status, fork, and ping; pull-request events carry the changed file list. Deliveries are signed (GIT-43) with SHA-256, retried with backoff, disabled after repeated failures with the reason shown, and kept for redelivery and inspection. Chat-format deliveries are available.

### Mirroring

A pull mirror keeps a repository equal to an outside one and refuses pushes (GIT-13); stopping the mirror makes it a normal repository after a final sync. Push mirrors copy every push outward. Each has an interval, backoff, prune, lag and "fallen behind" state, sync now, pause, resume and remove. Releases may be published to a mirror's host. Credentials are references (GIT-44), and a push mirror is pushed by a Station that opens its credential (GIT-50). A page lists every mirror.

### Connecting outside hosts

A **connection** is one object that links an Organization to an outside Git host. The outside host stays the source of truth; the platform indexes and caches. Through a connection the platform receives webhooks (with set-up and re-keying), starts Flights, and writes commit statuses, pull-request comments and releases back, all through a Station (PIPE-16) and never beyond the person's rights (GIT-45). A capability matrix shows what each kind of host supports and states limits when the connection is set up. A poll is the fallback when no webhook arrives. Every major hosted and self-managed Git product, and plain Git over HTTPS or SSH, can be connected. Pipelines name the capability, never the product.

### Large files and locking

The large-file protocol (batch, objects, locks) stores bytes in blob storage under the Organization's quota, with no size cap as a code constant. Locks follow GIT-47, and the browser shows lock holders.

### Browsing and rendering

A tree view with last commit per entry; a ref switcher that finds branches, tags and commits; a file view with line ranges, jump to line, permalink, raw, blame and history; history with filters by author, time and path, and no fixed cap; a commit page with signature, Flights and diff; unified and split diffs with patch download; compare with commit subjects and a button to open a pull request; blame with ignored revisions. Rendering covers Markdown with diagrams and math, tables, CSV, PDF and notebooks, with rendered differences, never by building raw HTML from content. A web editor edits, uploads and deletes files and commits to the branch or to a new branch with a pull request, with a check that the file did not change meanwhile; a multi-file editor with live preview. Keyboard shortcuts can be turned off.

### Search

An index across every repository and branch of an Organization, with text and regular expressions, filters by path, language and repository, and definitions and references; results filtered by permission (GIT-46). The top bar and command palette find Projects, repositories, folders, Flights, pull requests, people and documentation by name.

### Import and export

Bulk import from another host or plain Git, with a dry-run preview, a mirror option and verification of every ref. Issues, pull requests, comments, labels, milestones and releases are imported as live objects, and review threads are kept. A repository, with its review history, can be exported in a documented format, and a restore drill proves an export restores.

### Secret scanning at push

New objects are scanned in quarantine before refs commit (GIT-12). A refused push names the file, line and kind of secret, and the person can bypass with a recorded reason or follow a purge flow.

### API compatibility

The platform offers no API compatible with another host's tools; this was [decided](../../open-decisions.md) on 2026-12-13. Renamed repositories keep redirecting from their earlier addresses.

## Data model

```mermaid
%% alt: Credentials, hooks, mirrors, connections and locks each belong to an Organization and point at repositories; all tables are walled.
erDiagram
  REPOSITORIES ||--o{ WEBHOOKS : "deliveries"
  REPOSITORIES ||--o{ MIRRORS : "pull or push"
  REPOSITORIES ||--o{ LFS_LOCKS : "one holder per path"
  CONNECTIONS ||--o{ CONNECTED_REPOSITORIES : "outside host"
  PRINCIPALS ||--o{ CREDENTIALS : "expiring"
```

*Figure: an outside repository is a row that points at its host through a connection; the platform keeps an index and a cache of it, never the authority.*

| Planned table | Notes |
|---|---|
| `git.webhooks`, `git.webhook_deliveries` | Secret sealed; deliveries kept for a visible count. |
| `git.mirrors` | Direction, interval, credential reference, lag. |
| `git.lfs_objects`, `git.lfs_locks` | Bytes are blob objects. |
| `gitconnect.connections`, `gitconnect.repositories` | Host kind, capability set, credential reference. |

## Failure modes

| Situation | What happens |
|---|---|
| Outside host unreachable | The poll backs off; write-back is retried; Flights show the reason. |
| Webhook endpoint failing | Retries with backoff, then the hook is disabled with the reason (recorded). |
| Mirror behind | Shown as fallen behind with the last error. |

## Limits

| Limit | Planned default |
|---|---|
| Token lifetime | 90 days default, 365 maximum, visible settings |
| Failed credentials per source | 20 a minute |
| Webhook attempts | 5 |
| Mirror interval | 60 seconds to 30 days |
| Archive size | 512 MiB |

## Trade-offs

| Decision | Rejected | Why | Cost accepted |
|---|---|---|---|
| Outside hosts stay the source of truth. | Importing everything into the platform. | Hosting with the platform is a choice, not a requirement. | Features on an outside repository depend on that host's API. |
| Every call to an outside host through a Station. | Server-side calls. | The server never reaches the customer's systems. | A connection needs a Station. |

## Verification

Built-door tests cover anonymous public clone and fetch, the end of the decide unit before streaming, private-versus-missing parity, cookie refusal, anonymous receive refusal, ledger recording by a test principal holding `git.push`, abnormal stream end and the decide deadline. Planned tests per invariant include a search permission test across two people and a webhook signature test against a receiver that verifies.

## Known limits

Wiki pages, static pages with previews per pull request, discussions and snippets are listed in the [feature ledger](../../reference/feature-ledger.md) as planned without a design on this page.
