---
title: "Container registry"
level: architecture
status: next
question: "How will the platform store and serve container images and other registry artifacts of each Organization, walled off, verified, kept and collected safely, and taken in from outside only after a scan and an approval?"
---

# Container registry

**Question.** How will the platform store and serve container images and other registry artifacts of each Organization, walled off, verified, kept and collected safely, and taken in from outside only after a scan and an approval?

**In short.** A registry module will serve the standard registry protocol at `/v2/` beside the API. Each image repository is a resource of a Project, and its address names the Organization first, so no address can reach another Organization's content. Layers and manifests are stored on blob storage, sealed and content-addressed inside one repository; their bytes never pass through PostgreSQL. An upload in chunks can be continued on any server, and a digest that does not match the bytes commits nothing. Garbage collection cannot remove anything a manifest of its repository needs, and retention never deletes an image a Launch uses or a tag a rule makes immutable. Outside images reach a Flight only after a Station has pulled them in, a stored scanner has scanned them and someone has approved them.

::: warning Mostly planned
The first slice is built: see [The first slice, as built](#the-first-slice-as-built). The rest of this page is the specification the registry module is written against: its invariants are planned, and a name in a code span there is a planned spelling, except where the text says a thing exists today. Some kernel seams the design needs do not exist yet; [Kernel seams](#kernel-seams) names each one and says which are built.
:::

**Up:** [Registry and packages](../../concepts/next/registry.md) · [Architecture](../index.md)  
**Down:** [Blob storage](../blob/index.md) · [Growing objects](../blob/growing.md) · [API tokens](../access/tokens.md) · [Stations: identity and claims](../access/stations.md) · [Feature ledger: Registry, Helm and packages](../../reference/features/registry-and-packages.md)

## Problem and scope

A pipeline builds an image, and the next step, a cluster and other teams pull it. The registry that holds it must keep every Organization's images apart, prove that what it serves is what was pushed, keep what is deployed, collect what nothing needs without ever collecting what something needs, and record who changed what. It must speak the protocol that container clients, Helm and the image builder already speak, so that nothing on the client side changes. And it must not become a way to run code nobody checked: an image from outside is pulled in, scanned, approved and stored before any Flight uses it, and the platform itself never fetches from a third party.

In scope: the OCI Distribution protocol (push, pull, chunked and resumable uploads, cross-repository mount, tags, referrers), Helm charts and other OCI artifacts, authentication and authorization at the protocol door, storage on blob storage, tag immutability, retention, quotas, garbage collection, the ledger entries, scan on push, signatures and attestations as referrers, intake of outside images, replication, limits, and the management operations of the API.

Out of scope: package formats other than OCI (npm, PyPI, Maven, Go modules, generic files), the Terraform module registry and state backend, and Ansible content; they are later formats of the same module or of the infrastructure module and keep their rows on the [ledger](../../reference/features/registry-and-packages.md). The image build itself, signing keys and the scanner are the pipeline's ([Pipeline execution: Images](../pipelines/execution.md#images), [Delivery: Security scans and findings](../pipelines/delivery.md#security-scans-and-findings)). Encryption of the stores' disks is the operator's.

| Who | What they get |
|---|---|
| One developer | `docker login` with an API token, then push and pull under `launchway.example.com/acme/api`; the repository is made by the first push into the default Project. An image step of a pipeline pushes to the platform's registry with no credential to set up. Default retention keeps everything; nothing to configure. |
| A team | Repositories in Projects, public repositories pulled anonymously, Helm charts pushed with `helm push oci://`, tags such as `v*` made immutable, a retention rule for untagged images, a quota per Project. |
| An enterprise | Immutability, retention and quota set at the Organization and narrowed per Project, intake of outside images with approvals, scan on push with results attached to each image, signatures and attestations stored as referrers and checked at Launch, replication by digest to its own outside registries through its Stations, every change on the ledger and pulls counted. |

## The first slice, as built

`modules/registry` serves push and pull of container images to standard clients at `/v2/`, inside one Organization, signed in with an access token as the password of Basic.

| Part | What it does today |
|---|---|
| Routes | The version check; blob `GET` and `HEAD`; uploads (whole, in chunks, resumed on any server, abandoned, mounted); manifests `GET`, `HEAD`, `PUT`, `DELETE`; the tag list. No token endpoint, catalog or referrers, and no anonymous pull, public repositories included: clients that expect these cannot use them yet. |
| Names | A repository is found by its name, everything after the Organization in the address, in as many segments as it has (the OCI grammar, at most 255 characters). The words `blobs`, `manifests`, `tags` and `uploads` are read from the end, so they may also be parts of a name. The first push makes the repository, in the default Project; its Project is a property of the record and no part of the address. |
| Sharing | A repository holds its own blobs. A blob is shared only by a mount from a repository of the same Organization by a caller who may read it; a mount that cannot be made starts an ordinary upload, whatever the reason. |
| Permissions | `registry.read` to pull and list, `registry.push` to push, mount and make a repository, `registry.delete` to delete manifests and tags. All are held in the Organization. The permission is asked again after a body has been read and just before the change is committed, so a caller removed during a long push makes nothing lasting; what remains is the time of that one commit. |
| Manifests and tags | OCI image manifests and indexes and the Docker version 2 pair. A manifest is taken only when the repository holds everything it names. The manifest and its tag are written in one unit, so a reader sees a tag on the old manifest or on the new one. A manifest that says a name it reads twice, or in another case, is refused. |
| Management operations | Under `/v1`, so the API, the command line and MCP have them: list repositories and read one, list its tags and its manifests with their sizes and who pushed each when (`registry.read`); delete a manifest with the tags that name it (`registry.delete`); delete a repository, confirmed with its name and a passkey of the last five minutes (`registry.delete`, a decision, so no agent makes it). No pages yet. |
| Deleting a repository | One recorded act: from then on nothing shows the repository and its name is free. A job then removes what it held, a batch at a time, and the collection gives the storage back after a day. What another repository mounted from it stays there. There is no restore. |
| Ledger | A repository made or deleted, a manifest pushed or deleted, a tag set, moved or deleted: each an entry in the unit of the change. The job that removes what a deleted repository held records each batch. Pulls are not counted yet. |
| Repair | A blob or manifest that blob storage has set apart is answered as not there, so a client sends it again, and the push puts the new bytes in its place. |
| Uploads | One caller has at most 100 blob uploads under way. A member with `registry.uploads` (Owner) lists the uploads of the Organization and ends one. A part is held in memory 1 MiB at a time, and whether the caller may still push is asked again with every MiB of a body. |
| Collection | A blob no manifest names is first hidden, a day after it was last asked about, and removed a day later; a manifest that arrives in between takes it back. An upload nobody writes goes after a day. Removing an object leaves blob storage's undo window of seven days. A full batch queues the next run at once. |
| Limits | Settings for the size of a blob and of a manifest, the descriptors of a manifest, the tags of a repository and the repositories of an Organization; blob storage's quota and upload limits; the door's rate limits, with a limit of its own for the many small requests of a push or a pull (100 a second, burst 3,000, for one access token), and one credential may have seven eighths of its Organization's requests in flight, past which it is answered 429 with `Retry-After`. |
| Erasure | The module's rows are removed with the Organization, the bytes by blob storage. |

Signatures, referrers and the artifact type and subject of a manifest come later; they are read from the stored bytes of the manifests already there.

A request that names an Organization the caller is not a member of is answered as one that names no Organization. The two differ by one read of the database, so their timing is not identical.

## Invariants

Each invariant is a property a test can fail. "Will be held by" names the planned mechanism; where it rests on a kernel part that exists, the kernel invariant is named.

| Id | Property | Will be held by | Test that must fail it | Status |
|---|---|---|---|---|
| REG-1 | One Organization cannot read, list, mount from, upload to, delete in or learn of anything in another Organization's registry: repositories, manifests, tags, links, uploads, rules. | The address names the Organization, which the door resolves before anything else and binds to every unit; every table of the module is registered with `kernel.wall`; bytes are held by blob storage (BLOB-1). | The wall suite over every `registry` table; a mount with `from=` naming another Organization's repository answers as a fresh upload (202) and links nothing; a pull of another Organization's digest with a valid credential of one's own answers as a missing one. | Planned |
| REG-2 | A missing Organization, a missing Project, a missing repository and a repository the caller may not read give the same answer, byte for byte apart from the date: to an anonymous caller the 401 challenge, to an authenticated one `NAME_UNKNOWN`. Only a caller who may read a repository is told that a write was refused (`DENIED`). | One decide function that resolves the name and asks the Authorizer in a read-only unit, as the Git door does (`decideTransport`). | The four cases compared byte for byte, anonymously and with a token; the mutation that answers `DENIED` to a caller who may not read must fail it. | Planned |
| REG-3 | A blob is linked under a digest only when the SHA-256 of the bytes received is that digest, and a manifest is stored only under the digest of its exact bytes. A mismatch links nothing, answers `DIGEST_INVALID` and abandons the upload. | The running hash of an upload, kept sealed in its row and carried from chunk to chunk on any server, compared before the growing object is committed; blob storage checks again when it makes the object (BLOB-25) and quarantines on a mismatch (BLOB-12). | Finish an upload with a wrong digest: no link row, the growing object abandoned; the mutation that skips the comparison must fail it. | Planned |
| REG-4 | What a pull returns is what its digest names: a blob or manifest whose stored bytes were changed is not served. | Blob storage opens sealed bytes only as they were sealed (BLOB-6); the manifest cache of a server is keyed by digest and checked when it is filled. | Change a stored chunk at the store: the pull fails with an error and serves no changed byte. | Planned |
| REG-5 | Content is shared between repositories only by an explicit mount from a repository of the same Organization that the caller may read. No lookup by digest crosses repositories otherwise. | A link row per repository and digest; a mount reads the source repository through the same decide function as a pull. | A caller who may not read repository A mounts a digest of A into B: 202, nothing linked, and a `HEAD` of the digest in B answers missing. | Planned |
| REG-6 | An upload takes a chunk only at its durable offset; a chunk at any other offset is refused with 416 and the range the upload holds. Any server can take the next chunk of an upload, and one upload has one writer at a time. | Growing objects: an append only at the end (BLOB-22) under a fenced lease (BLOB-23); the upload row holds the offset and the lease token. | Two chunks at the same offset sent to two servers at once: one is taken, the other is told 416 with the range; the mutation that drops the offset check must fail it. | Planned |
| REG-7 | A manifest commits only when every blob and every child manifest it names is linked in the same repository at the commit, with the size the manifest states; what it names is recorded in the same transaction. A `subject` need not exist. | `registry.manifest_needs` written in the transaction that writes the manifest, after a shared lock on each link it names. | Push a manifest naming a layer the repository does not have: `MANIFEST_BLOB_UNKNOWN`, no row. | Planned |
| REG-8 | Garbage collection never removes a link that a manifest of its repository needs, or one that an upload, a mount or a push-time `HEAD` touched within the grace. A collection and a manifest commit that needs the same link are serialized, so one sees the other. Bytes go only after the blob part's undo window (BLOB-17). | The collection deletes a link in one statement that requires no need row and an age past the grace, under the row lock the manifest commit takes in share mode; the link's reference on the object is removed in the same unit, and blob storage keeps the bytes through the undo window. | A collection and a manifest commit interleaved at a barrier, in both orders: never a manifest with a need whose link is gone; the mutations that drop the row lock or the need check must fail it. | Planned |
| REG-9 | Retention and collection never delete a manifest that is kept (a Launch uses it), carries a tag an immutable rule protects or a rule keeps, is listed by an index that stays, or is a referrer (signature, attestation, bill of materials, scan report) of a manifest that stays. A person's delete of a kept manifest is refused. | Retention computes candidates and deletes each in its own unit with the conditions in the delete statement, not only in the candidate list. | Retention with "keep none, untagged after 0 days" over a kept manifest, an immutable tag, an index's child and a signature: all stay. | Planned |
| REG-10 | A tag that an immutable rule matches, once it points at a manifest, is never moved or deleted, by any caller, an Owner, retention or an agent included. Rules accumulate from the Organization down: a Project or a repository cannot unprotect a pattern a wider level protects. Removing a rule is a recorded change. | The tag update is conditional on the effective rules read in its unit; the rule change writes an entry. | Push another digest to `v1.0` under `v*`: refused, the tag unchanged; set a Project rule without `v*` under an Organization rule with it: still refused. | Planned |
| REG-11 | The door reads a credential only from the `Authorization` header: Basic with an API token or an item credential as the password, or Bearer with a registry bearer. A request with a cookie, or a credential in the query, is refused before anything is read; a password over plain HTTP is refused except on loopback or a network the operator trusts. | The protocol door's authentication, the rule the Git door already holds. | A request with a cookie; one with `?token=`; one with Basic over plain HTTP from an untrusted network: each refused, nothing resolved. | Planned |
| REG-12 | A registry bearer lives at most its setting (5 minutes by default, 15 at most) and never past the credential it was made from, names its Organization and that credential, and only narrows: at every request the credential it came from must still be live (revocation within 2 seconds, IAM-41) and the Authorizer must allow the action now (IAM-45). | The bearer carries the id of its parent credential; the door checks the parent through the token feed and asks the Authorizer per request. | Revoke the API token a bearer came from: the bearer is refused within 2 seconds; demote the member: the next push is refused. | Planned |
| REG-13 | The registry credential of a Flight's step pulls only what the Flight's Project may pull and pushes only into that Project, only when the Flight may push (never a pull request or a draft), and ends with the item's lease and fence. | An item credential of the registry, made like the read credential of an item (a MAC under the Organization's key over the item, its fence, the Station and the scope) and checked with the item's state at every request. | Push to another Project; push from a pull-request Flight; use the credential after the item finished or after another Station claimed it: each refused. | Planned |
| REG-14 | An anonymous caller only pulls, and only from a repository that is public (its Project resource is public and the Organization allows public things, PROJ-11). It never pushes, deletes, starts an upload, mounts or lists the catalog. | The decide function; the door gives anonymous callers no write route. | Each write and the catalog, anonymously, against a public repository: refused. | Planned |
| REG-15 | Every change is an entry in the Organization's ledger in the transaction of the change: a repository made, renamed, deleted or restored; a manifest pushed or deleted; a tag moved or deleted; a rule changed; an image deleted by retention; an intake decided; a scan result recorded. A change whose entry cannot be written does not happen. A pull is counted, not entered; a refused write is entered. | Units of the module (MOD-5); pulls counted in memory and folded into bookkeeping rows. | Make the recorder fail: the push answers an error and the tag does not move; pull 1,000 times: no entry, the count says 1,000. | Planned |
| REG-16 | Nothing from outside is served by the platform's registry until a Station has pulled it in, a stored scanner has scanned it and it was approved. Until then its manifests answer as missing to every caller but the scanner's item credential. The platform's servers never open a connection to an outside registry. | Intake states on the manifest; pulls served only in state `live`; fetching and scanning are Station items; the module imports no outbound HTTP client (an import rule). | Request an intake and pull before the approval: missing; after: served. The import rule refuses an outbound client in `modules/registry`. | Planned |
| REG-17 | No request makes a server hold more than its bounds: a manifest over its limit is refused after at most the limit and one byte is read; a blob is refused at the chunk that passes its limit; a chunk is cut at a minimum rate; each credential, network and Organization has a rate bucket; the bytes a server buffers for uploads are bounded. | Settings of the module; a bounded reader on every body; the door's token bucket; a server-wide budget of buffered segment bytes. | A manifest of the limit plus one byte; a slow chunk under the minimum rate; uploads past the server budget answered 429 with `Retry-After`. | Planned |
| REG-18 | No byte of a blob or a manifest passes through PostgreSQL, and a pull or a push does a number of statements that does not grow with the size of the image or of the repository. | Bytes on blob storage only; each statement served by an index that leads with the Organization. | Count statements for a pull and a push of a three-layer image of 1 MiB and of 1 GiB: equal; the index test seeds 10,000 repositories and 100,000 tags and fails on a sequential scan. | Planned |
| REG-19 | No push takes the Organization past its blob quota or a Project past its registry quota; a push that would is refused with `QUOTA_EXCEEDED` and links nothing. | Blob storage's quota for every growing object (BLOB-7, BLOB-26); the Project's quota checked in the unit that links. | Pushes at the same time at the edge of the quota: the total never passes it. | Planned |
| REG-20 | The control plane parses only manifests (bounded in size and depth) and never opens a layer; scanning and unpacking run on Stations. | The module imports no archive or compression reader (an import rule); the manifest parser is fuzzed. | The import rule refuses `archive/tar` in `modules/registry`; the fuzz target over the parser. | Planned |
| REG-21 | When an Organization is deleted, an upload under way cannot commit, the module's rows go through its participant and the bytes through blob storage's erasure. | The tenancy door refuses an Organization being deleted (BLOB-16); the module's participant; BLOB-15. | Begin the deletion between two chunks: the next chunk and the final `PUT` are refused, and the erasure leaves nothing under the Organization's prefix. | Planned |
| REG-22 | The protocol is the standard one: the OCI Distribution conformance suite (pull, push, content discovery, content management) passes against a running server, with only the refusals this page lists. | The suite, pulled in, pinned and stored, run as a gate. | The gate run on every change of the module. | Planned |

## Components

| Component | Planned path | Responsibility |
|---|---|---|
| Registry module | `modules/registry` | The manifest of the module, its tables, units and jobs. |
| Protocol | `modules/registry/oci` | Names, digests, the error codes, manifest parsing, range parsing: plain protocol code with no storage. |
| Door handler | `modules/registry/door.go` | The `/v2/` routes, the token endpoint, the challenge, uploads, manifests, tags, referrers, catalog. |
| Storage | `modules/registry/store.go` | Links, manifests, tags and uploads over blob storage. |
| Rules and retention | `modules/registry/rules.go`, `retention.go`, `collect.go` | Immutability, retention, quota, collection. |
| Management API | `modules/registry/contract.yaml` | The `/v1` operations, separate from the protocol door. |
| Intake and scans | `modules/registry/intake.go` | The Station items that pull in, scan and copy. |
| Protocol door | `kernel/api` (missing today) | Mounts `/v2/`, authenticates, resolves the Organization, runs the module's short units. |

```mermaid
%% alt: Container clients reach the protocol door at /v2/, which authenticates, resolves the Organization and asks the registry module to decide; the module keeps rows in its schema and bytes in blob storage; Stations run intake, scans and replication as items.
flowchart LR
  CL["docker, containerd, helm,<br/>image builder"]
  D["protocol door /v2/<br/>(kernel/api)"]
  M["registry module"]
  PG[("registry schema<br/>in PostgreSQL")]
  B["blob storage<br/>(sealed objects)"]
  S["Station"]
  O["outside registry"]
  CL -- "OCI Distribution" --> D
  D -- "decide, short units" --> M
  M -- "rows only" --> PG
  M -- "bytes" --> B
  M -- "items: intake, scan, copy" --> S
  S -- "pull in or push out,<br/>customer's credential" --> O
```

*Figure: rows go to PostgreSQL and bytes to blob storage; only a Station ever talks to an outside registry.*

## Mechanism

### The model

A **repository** is a resource of a Project (`Manifest.Resources`, kind `registry_repository`). It holds **links**, **manifests** and **tags**. A **link** says that a blob, stored once as an object of blob storage, belongs to the repository under its digest. A **manifest** is an image manifest, an image index, or an artifact manifest (a Helm chart, a signature, a bill of materials, an attestation, a scan report); its own bytes are an object too. A manifest may name a **subject**, another manifest of the repository it is about: the **referrers** of a manifest are the manifests whose subject it is. A **tag** names one manifest of its repository and can move unless a rule forbids it. An **upload** is a blob being written in chunks. A **keep** is a record of another part (a Launch, a release) that a manifest must stay.

```mermaid
%% alt: A repository in a Project holds links, manifests and tags; a manifest needs links and child manifests and may have a subject; links and manifests hold objects in blob storage.
erDiagram
  PROJECT ||--o{ REPOSITORY : "resource"
  REPOSITORY ||--o{ LINK : "blob by digest"
  REPOSITORY ||--o{ MANIFEST : "by digest"
  REPOSITORY ||--o{ TAG : "name to manifest"
  MANIFEST ||--o{ MANIFEST_NEED : "layers, config, children"
  MANIFEST_NEED }o--|| LINK : "needs"
  MANIFEST |o--o{ MANIFEST : "subject of referrers"
  MANIFEST ||--o{ KEEP : "kept by a Launch"
  LINK }o--|| BLOB_OBJECT : "reference"
  MANIFEST }o--|| BLOB_OBJECT : "reference"
```

*Figure: rows say what belongs where; every byte is an object of blob storage, held by a reference from a link or a manifest.*

### Addresses

An address is `/v2/<organization>/<name>/...`: the Organization's slug first, then the name of the repository, which may have several segments (`acme/team/api`). The name is everything up to the last `blobs`, `manifests` or `tags` of the address, so the split is never ambiguous. It follows the OCI grammar (lower-case letters and digits with `.`, `_`, `__` or `-` between, in segments) and is at most 255 characters. The Project a repository belongs to is a property of it, so moving a repository to another Project changes no address.

### The protocol surface

| Route | Methods | Served |
|---|---|---|
| `/v2/` | `GET` | The version check: 200 for a caller with a credential, otherwise the challenge. |
| `/v2/token` | `GET`, `POST` | The token endpoint of the bearer flow (below). |
| `/v2/<name>/blobs/<digest>` | `GET`, `HEAD` | With a single byte range. `DELETE` is refused with `UNSUPPORTED`: blobs go by collection. |
| `/v2/<name>/blobs/uploads/` | `POST` | Starts an upload; with `digest=` it is a whole upload in one request; with `mount=` and `from=` it mounts (REG-5). |
| `/v2/<name>/blobs/uploads/<id>` | `GET`, `PATCH`, `PUT`, `DELETE` | Status (the `Range` held), a chunk at the offset, the final chunk and digest, abandon. |
| `/v2/<name>/manifests/<reference>` | `GET`, `HEAD`, `PUT`, `DELETE` | By tag or digest. `DELETE` by digest deletes the manifest and its tags; by tag removes the tag. |
| `/v2/<name>/tags/list` | `GET` | Paged with `n` and `last`. |
| `/v2/<name>/referrers/<digest>` | `GET` | An image index of the referrers, filtered by `artifactType`. |
| `/v2/_catalog` | `GET` | Only the repositories of the credential's Organization that it may read, paged; refused to anonymous callers. |

Manifest media types accepted: OCI image manifest and index, and the Docker schema 2 manifest and manifest list. Docker schema 1 is refused. Any OCI artifact type is accepted, so Helm charts (`application/vnd.cncf.helm.config.v1+json`), signatures, attestations and bills of materials need nothing special. The Helm classic repository index (`index.yaml`) is not served. Digests are SHA-256 first; SHA-512 is a later slice. Every answer carries `Docker-Distribution-API-Version: registry/2.0`, `X-Content-Type-Options: nosniff` and the digest it served; a manifest is served with its own media type and never as HTML.

The OCI Distribution conformance suite is the proof (REG-22). The real clients (`docker`, `podman`, `containerd` through `nerdctl` or `ctr`, `helm`, `oras`, `crane`) run against a server in a daily gate, each one required when its gate says so rather than skipped.

### Authentication

The door accepts three credentials, all in the `Authorization` header (REG-11).

| Credential | Who holds it | How it is sent | What it may do |
|---|---|---|---|
| API token (`lwp_`, `lws_`) | A member, a service account, an agent ([API tokens](../access/tokens.md)) | The password of Basic (any user name), or exchanged at `/v2/token` | What its grant allows within its holder's role now (IAM-45). |
| Item credential of the registry (planned prefix `lwr_`, [open decision](#open-decisions) 10) | A Station holding a Flight's item | The password of Basic, or exchanged | REG-13. |
| Registry bearer (planned prefix `lwo_`) | Anyone who exchanged one of the above | Bearer | Its scopes, narrowed by the live check of REG-12. |

**The bearer flow.** A request without a credential gets `401` with `WWW-Authenticate: Bearer realm="https://launchway.example.com/v2/token",service="launchway.example.com",scope="repository:acme/api:pull,push"`. The client asks the token endpoint with Basic and the scopes it wants; the endpoint answers a bearer that holds, of what was asked, only what the caller may do (asking for more is not an error, the bearer just holds less), as `token` and `access_token` with `expires_in`. A `POST` with `grant_type=password` is answered the same way; `refresh_token` is not issued. Basic on every request also works, for clients that never ask the endpoint. The bearer is a text the module makes: the Organization, the parent credential's id, the scopes as repository ids and actions, the expiry, and a MAC under the Organization's key with a label of this use (the way the read credential of an item is made). It is stored nowhere and checked at each request (REG-12).

**A pipeline step with no setup.** When a Station claims a Flight's step that uses the platform's registry (an `image` step, or a step that names it), the registry module makes the step an item credential (REG-13). The Station gives it to the image builder through the build's session, never to the step's environment or files, under the registry name `launchway`. A cluster that pulls uses a service account's token today; a token limited to some Projects is not built (see [Kernel seams](#kernel-seams)).

Deploy keys are SSH keys for Git and do not work at this door, which speaks HTTPS only.

### Authorization and the wall

The door reads the Organization from the address and resolves it like the Git door (`api.CellOrganizations`), before any lookup of the module. The module's decide function resolves the name in a read-only unit and asks the Authorizer, then answers allowed, denied (the caller may read, so may be told), or unknown (REG-2). The permissions are the module's, held in the Organization, as every permission is today:

| Permission | Lets a caller | Recommended roles |
|---|---|---|
| `registry.read` | Pull, list tags, referrers and the catalog, read the management views. | viewer, reporter, developer, maintainer, owner |
| `registry.push` | Push blobs, manifests and tags, mount, and make a repository by pushing to it. | developer, maintainer, owner |
| `registry.delete` | Delete manifests and tags, restore repositories. | maintainer, owner |
| `registry.admin` | Set rules (immutability, retention, quota, pull scopes), run retention, delete repositories. | maintainer, owner |
| `registry.intake` | Request an intake; approving one is `registry.approve`. | developer, maintainer, owner |
| `registry.approve` | Approve or refuse an intake, accept a scan exception. | owner |

A public repository is readable by anyone (REG-14). A mount reads its source through the same decide function as a pull, so the only content a caller can share is content it may already read (REG-5). Making a repository by pushing to it is on by default and an Organization can turn it off (`create_on_push`).

### Storage on blob storage

The module declares two kinds of object: `registry-blob` and `registry-manifest`, both customer content, sealed, kept until deleted, with an undo window of 7 days (`Manifest.Blobs`; the module's kinds start with its name, so the kernel's `image-layer` kind is not used). Every byte is sealed by blob storage under a key of its own (BLOB-5, BLOB-6) at a store the Organization's placement allows (BLOB-9).

**Deduplication scope.** A blob is stored once per repository. The same layer in two repositories is two objects unless it was mounted, in which case the second repository links the first object: two links, one object, two references. Nothing is shared across Organizations (BLOB-11), and nothing within one Organization is found by digest outside the repository named, so the existence of a blob never tells a caller anything about a repository it cannot read. The cost is storage, accepted as the platform's storage rulings accept it.

**Digests.** The digest of customer content tells what an Organization stores to anyone who reads the database (blob storage seals its digests for that reason). The module keeps a digest as a blind index for lookups and, where it must give the digest back (a tag's manifest), sealed. The blind-index form for modules is built ([Kernel seams](#kernel-seams)).

**An upload.** A `POST` makes an upload row and a growing object ([Growing objects](../blob/growing.md)), which takes chunks of unknown total size. Each `PATCH` is read into segments of at most the blob part's segment size, each appended at the durable offset with its own SHA-256 (BLOB-22, REG-6); the running SHA-256 of the whole upload is serialized after each segment, sealed and written to the upload row, so the next chunk may go to any server. The final `PUT` names the digest: the module compares it with the running hash (REG-3), commits the growing object with its size and digest, writes the link, and records nothing for a blob (the manifest push is the change on the ledger; the upload rows are bookkeeping). Blob storage then makes the ordinary object from the segments and checks the digest again (BLOB-25); until that is done a read is served from the segments (BLOB-24). A whole upload in one request (`POST` with `digest=` and a known length) goes the same way with one segment. An upload left alone for its idle time (24 hours) is abandoned by blob storage's sweep (BLOB-29), and its row goes with the next collection.

**A manifest.** A `PUT` reads at most the manifest limit, hashes the body, parses it (a bounded parser of the media types above), and in one write unit: takes a shared lock on the link of every blob and the row of every child manifest it names (REG-7), checks sizes, checks the tag against the effective immutable rules (REG-10), writes the manifest row, its needs and the tag, links the manifest's own object, and writes the entry `registry.manifest.pushed` with the repository, digest, tag, media type, total size and who pushed (REG-15). The manifest's bytes are uploaded as a one-part object before the unit and committed in it (BLOB-4).

**Collection.** A link is collected when no manifest of its repository needs it and it is older than the grace (1 hour) since it was linked or last touched by a `HEAD`, a mount or an upload of a caller who may push (REG-8). A manifest is collected only by a delete or by retention (REG-9). Collecting a link or a manifest removes its reference on the object; when the last reference goes, blob storage makes the object a tombstone and removes its bytes after the undo window (BLOB-17), so a mistaken collection can still be taken back for 7 days. Collection runs as a job of each Organization, queued by every delete and tag move (debounced) and by the kernel's schedule once one exists for modules.

### Rules: immutability, retention, quota

Rules are set at three levels: the Organization, a Project, a repository. The nearer level overrides a wider one, except immutable tag patterns, which accumulate (REG-10).

| Rule | What it says | Default |
|---|---|---|
| Immutable tags | Patterns (`v*`, `release-*`, or every tag except listed ones) whose tags, once set, never move or go. | None. |
| Retention | Keep the last N tagged images; keep images with tags matching patterns; delete untagged images older than N days. Nothing is deleted unless a rule says so. | Keep everything. |
| Quota | Bytes a Project's repositories may hold; a mounted blob counts in each repository that links it, while the Organization's blob quota counts the object once. | None beyond the Organization's blob quota. |
| Pull scopes | Which other Projects' Flights may pull this Project's repositories with an item credential. A Flight always pulls its own Project's. | Own Project only. |

Retention has a preview that changes nothing and a run that deletes, each candidate in its own unit with the conditions of REG-9 in the delete statement. Every deletion by retention is an entry naming the rule.

### Ledger and graph

The entry kinds: `registry.repository.created`, `.renamed`, `.deleted`, `.restored`, `.purged`; `registry.manifest.pushed`, `.deleted`; `registry.tag.moved`, `.deleted`; `registry.rule.changed`; `registry.retention.deleted`; `registry.push.refused`; `registry.intake.requested`, `.approved`, `.refused`; `registry.scan.recorded`. A pull is counted in memory on each server and folded into a bookkeeping row per repository and day; an Organization that must audit every pull turns on `audit_pulls`, and each pull of a private repository by a caller that is not an item credential is then an entry. The module sends the signal `registry.manifest_pushed` so that pipelines can start on a push and the software graph can learn the image, its digest, the Flight and the commit that made it; the graph's node kinds are declared when that part is ready.

### Scan on push, signatures and admission

A push of an image manifest queues a scan, which runs as a Station item (`registry.scan`): the scanner is the stored, approved one (decision 18 of [Decisions](../../open-decisions.md)), it reads the image through the scanner's item credential, and it pushes its report back as a referrer of the image (artifact type of a scan report) with the counts by severity as annotations; the module records `registry.scan.recorded`. Hosted Organizations use the platform's Station pool for scans; nothing parses a layer in the control plane (REG-20). Scans run again when the advisory database changes, as a job over images that are kept or recently pulled.

A signature, an attestation (provenance) and a bill of materials are referrers too, written by the Station that built the image with a key the step never sees. The registry accepts both the OCI referrers form and the tag form that `cosign` writes (`sha256-<digest>.sig`), and keeps them while their subject stays (REG-9). Verification against the Organization's trust list is a recorded fact on the manifest; a policy that only signed or scanned images may be launched is checked at Launch by delivery, which needs nothing of the client. An optional pull policy per repository (off by default) refuses a pull of an unsigned image or one above a severity.

### Intake of outside images

An outside image reaches a Flight only through intake (REG-16):

1. A person or a rule requests `docker.io/library/alpine:3.20` (an outside name the Organization turned on as a destination) into an intake repository of a Project.
2. A Station item pulls it, with a credential from the Organization's vault if the outside registry needs one, resolves the tag to a digest, and pushes it into the platform's registry with the item's credential. The manifests are stored in state `quarantined`: they answer as missing to every pull but the scanner's.
3. The scan runs as for a push.
4. Someone with `registry.approve` approves (or a rule the Organization set approves what passes it, recorded as the rule's decision); the manifests become `live`. A refusal deletes them.

A cache of outside images is this: intake repositories that a pull-through name maps to, such as `acme/mirror/docker.io/library/alpine`. A pull of a name not yet taken in is refused with the reason and the way to request it; the platform never fetches on a miss. A self-hosted installation fills its intake from its own Stations or from a bundle the platform signs.

### Replication

Replication copies by digest, preserving referrers, between the platform's registry and a registry the Organization runs or uses (its cloud registries, another installation): on push, on a schedule, or by hand, with filters on repository and tag pattern. It runs as Station items (`registry.copy`), so the outside credential is a vault entry opened only on the Station, bound to that host. Each copy is an entry. Promotion between Projects or environments is a mount (same registry) or a copy of one digest (another registry), recorded the same way.

### Limits and abuse

| Limit | Default | Setting |
|---|---|---|
| Manifest size | 4 MiB | `max_manifest_bytes` |
| Blob size | 10 GiB | `max_blob_bytes` (at most blob storage's object limit, 1 TiB) |
| Descriptors in a manifest | 1,000 | `max_manifest_descriptors` |
| Tags per repository | 10,000 | `max_tags` |
| Repositories per Organization | 100,000 | `max_repositories` |
| Uploads open per Organization | 1,000 | `max_open_uploads` |
| Upload idle time | 24 hours | blob storage's `IdleAfter` |
| Collection grace | 1 hour | `collect_grace_minutes` |
| Bearer life | 5 minutes, at most 15 | `bearer_seconds` |
| Minimum chunk rate | 64 KiB in each 30 seconds | `min_chunk_rate` |
| Requests per credential | the door's token bucket | the API's buckets |
| Anonymous pulls per network | 600 a minute | `anonymous_pulls_per_minute` |
| Buffered upload bytes per server | 512 MiB | a server flag |

Every limit is a setting of the module, never a constant (MOD-23). A server that is out of upload budget answers 429 with `Retry-After`, so a burst of pushes slows down instead of exhausting memory.

### Scale

A pull is one door decision (Organization by slug, Project by path, repository by name, one Authorizer question from memory), one indexed read for a tag, and a stream from blob storage. A manifest by digest never changes, so each server keeps recent manifests in a bounded cache keyed by Organization, repository and digest, filled after the decision; a tag is read from the database each time. A blob is streamed from the store through the server, opened chunk by chunk, with a bounded buffer; servers hold no state between requests, so pulls scale by adding servers.

Blob storage gives a signed URL only for content its client sealed, never for bytes the platform sealed (see the known limits of [Blob storage](../blob/index.md#known-limits)), so the registry cannot redirect a pull to the store: it proxies. The cost is that every byte crosses a server; the gain is that sealing stays on and no client ever holds a store URL. A large installation runs the door as its own [role server](../server-roles.md#catalog-of-roles) near the store (it meets the role test: internet-facing and a different load shape); an Organization that wants its bytes on its own side runs that role server itself, with its placement on its own store. The first slices serve the door from the main server program.

The scale targets are a million Organizations: every table leads with `org_id`, every statement is served by an index that leads with it (REG-18), collection and retention run per Organization in the job queue's fair share, and no job walks the installation.

### Kernel seams

What the design needs of the kernel, checked against the code. The three seams the module needed first are built; the rest are still missing.

| Seam | State | Notes |
|---|---|---|
| `Manifest.Blobs`, `Resources`, `Records`, `Jobs`, `Settings`, `Lookups`, `Signals`, `Items`, `Sealed`, `Participant` | Exist (`kernel/module/manifest.go`). | Used as declared above. |
| Growing objects, ranges, references, holds, quota | Exist in `kernel/blob`. | Used by uploads and pulls. |
| A module's way to blob storage | Built. `Kit.Blobs()` gives `Read` (a ranged read after the unit), `Release` (let go of a reference), and for uploads `StartUpload` and `Upload`: forms that decide in the unit, hold the Organization of the call and keep who made it, then `Create`, `Stream`, `Commit`, `TakeLease` and `Abandon` after the unit, which take the handler's context (the door puts the caller and the request in it) and refuse another caller's or none (`ErrCaller`), so the ledger names the caller of the unit (`kernel/blob/stream.go`). The forms that decide are the kernel's (`blob.UploadUnits`), reached by a module only through `Kit.Blobs`. | `Stream` reads a body into parts, appends each at the offset it belongs and runs a SHA-256 of the whole. The running state is the kernel's: it is sealed in the upload's row in the same statement that appends the part, so it always stands for exactly the bytes the row holds, no module supplies it, and no module can make a wrong digest verify. `Commit` compares the digest with the one declared and abandons the upload on a difference. A part at a wrong offset is an `OffsetError` that says where the upload stands. A body that fails in the middle of a part (a client that went away) is never a short last part: the part is not kept and the `TruncatedError` names the offset that was. The limit of the object is given by the module (`StreamParams.Max`, from a setting). Memory for parts is one budget of the server (`Config.MaxUploadBufferBytes`, 512 MiB by default), of which one Organization holds at most a share (`Config.MaxUploadBufferBytesPerOrg`, a quarter by default), taken once for each call of `Stream` for its one reused buffer; a call that finds none within the wait is told to try again (`ErrBusy`). An Organization may have `MaxOpenUploads` (1,000) uploads open at once (`ErrTooManyUploads`); the count and the creation are one transaction under a lock of the Organization, so uploads started at once cannot pass it. An upload resumed in a read-only unit carries no caller and changes nothing. Deduplication inside one Organization is the module's own (a blind index of the digest, below); blob storage looks nowhere across Organizations. An abandoned upload is removed by the blob sweep after its idle time and its room is given back; the kind is customer content, sealed under the Organization's key. Not built: a signed URL for bytes the platform sealed. |
| A protocol door | Built (`kernel/api/protocol.go`, `Kit.Protocol`, `api.Config.Protocols`, `cmd/server/protocol_doors.go`). | A door at `/v2/` with names of several segments (`{org}/{name...}/blobs/{digest}`), the routes and methods the module declares, its own refusal format and challenge, only an Authorization header (a cookie or a credential in the query is refused), a rate limit of each address, of the refused credentials of an address and of each token, bounds on the address, the headers and each route's body, an idle time renewed by each byte, short units on demand (`ProtocolCall.Read`, `Write`) and never one held while a body moves; a `GET` or `HEAD` writes only on a route that declares `ChangesData`, a `DELETE` is asked as destructive, and a route names only permissions its module's contract declares. A blob upload route sets its own `MaxDuration` (hours) and relies on the least rate. The Git door is unchanged and is not an instance of it. Missing for the registry: a way for the module's own bearer (`lwo_`) and item credential (`lwr_`) to be checked by the door (the door takes one `TransportAuthenticator`, which the server composes), and a route that names no Organization has no unit, so `/v2/_catalog` and the token endpoint need either the credential's Organization given to the door or the module's own way to it. |
| A blind index for a module's columns | Built (`Manifest.Blind`, `sealer.Units.BlindIn` and `BlindCandidatesIn`, rules `blind-declared` and `blind-undeclared` of the migration check). | A module may declare sealed columns and blind indexes of class `secret`, `personal` and `customer-content`, wherever the classification allows that class to be sealed or blind-indexed: a sealed digest of customer content is class `customer-content`. A blind index of a `secret` is refused (a secret is found by its reference), and a blind index has the class of the column it indexes. Never blind-index a value with few possibilities (a flag, a state, a short number): whoever holds the index can try every value. |
| An item credential that may push | **Missing.** `stations.Units.MintReadIn` makes a credential that reads one Git repository and is checked only by the Git door. | A credential of a module's own scope and actions (pull a set of Projects, push one), made and checked the same way. |
| A schedule of a module for each Organization | **Missing** (the Git page names the same gap). | Retention by age, rescans and collection on a schedule. Until it exists they are queued by the events that make work for them. |
| Permissions held in a Project | **Missing.** Every permission is held in the Organization or the installation. | A member who may push to one Project may today push to all. Enterprises need Project roles; the registry uses them when the kernel has them. |
| Tokens limited to Projects or repositories | **Missing**; the API tokens page lists them out of its scope. | A pull token for one cluster that reads only some Projects. |

## Data model

All tables are in the module's schema `registry`, start their keys with `org_id`, and are registered with `kernel.wall`.

| Planned table | Columns that matter | Class |
|---|---|---|
| `registry.repositories` | `id`, `resource_id` (the Project resource), `name`, `name_key`, `state` (`live`, `trashed`), `version`, times | operational: a name an administrator gives, as a Git repository's |
| `registry.links` | `repository_id`, `digest_bidx` (blind index), `object_id`, `size`, `linked_at`, `touched_at` | operational, with a blind index; touched times are bookkeeping |
| `registry.manifests` | `id`, `repository_id`, `digest_bidx`, `digest_sealed`, `object_id`, `media_type`, `artifact_type`, `subject_bidx`, `size`, `total_size`, `platforms`, `state` (`live`, `quarantined`), `pushed_by`, `pushed_at` | `digest_sealed` secret, sealed; the rest operational |
| `registry.manifest_needs` | `manifest_id`, `link_id` or `child_manifest_id`, `kind` | operational |
| `registry.tags` | `repository_id`, `name`, `name_key`, `manifest_id`, `moved_at`, `moved_by` | operational: tag names, as ref names are |
| `registry.uploads` | `id`, `repository_id`, `growing_id`, `lease_token`, `received`, `hash_state_sealed`, `started_by`, `touched_at` | bookkeeping; `hash_state_sealed` secret, sealed |
| `registry.rules` | `scope_kind`, `scope_id`, `immutable_patterns`, retention fields, `quota_bytes`, `pull_from` | operational |
| `registry.keeps` | `manifest_id`, `holder_kind`, `holder_id` | operational |
| `registry.pull_counts` | `repository_id`, `day`, `pulls` | bookkeeping |
| `registry.intakes` | `id`, `source` (the outside name), `state`, `digest_bidx`, `requested_by`, `decided_by`, `decided_at` | operational |
| `registry.scans` | `manifest_id`, `report_manifest_id`, counts by severity, `scanned_at`, `scanner_digest` | operational |

No annotation, label, file name or other free text of an image is copied into a row: it stays in the manifest's object.

## Contract operations

The management API is under `/v1/organizations/{organization}/registry/` and follows the contract's rules (permissions, safety marks, idempotency, lists with cursors). It is separate from the protocol door, which has no operations in the contract. Built today: `registryListRepositories`, `registryGetRepository`, `registryListTags`, `registryListManifests`, `registryDeleteManifest` and `registryDeleteRepository`, the last under `registry.delete` as a decision, with no restore. The table is the whole of it as designed.

| Operation | Permission | Safety |
|---|---|---|
| `registryListRepositories`, `registryGetRepository` | `registry.read` | read |
| `registryCreateRepository`, `registryRenameRepository` | `registry.push`, `registry.admin` | write |
| `registryDeleteRepository`, `registryRestoreRepository`, `registryPurgeRepository` | `registry.admin` | destructive (purge needs a recent passkey) |
| `registryListImages`, `registryGetImage` (tags, digest, platforms, size, who pushed, signed, scan counts, kept) | `registry.read` | read |
| `registryListTags`, `registryListReferrers` | `registry.read` | read |
| `registryDeleteImage`, `registryDeleteTag` | `registry.delete` | destructive |
| `registryGetRules`, `registrySetRules` | `registry.read`, `registry.admin` | write |
| `registryPreviewRetention`, `registryRunRetention` | `registry.admin` | read, destructive |
| `registryGetScan`, `registryRequestScan` | `registry.read`, `registry.push` | read, write |
| `registryListIntakes`, `registryRequestIntake`, `registryDecideIntake` | `registry.read`, `registry.intake`, `registry.approve` | read, write, write (no agent tool) |
| `registryUsage` | `registry.read` | read |

## Failure modes

| Situation | What happens |
|---|---|
| The store is down during a chunk | 503 with `Retry-After`; the upload keeps what is durable, and the client continues from the `Range` a `GET` of the upload reports. |
| A server dies during a chunk | The client retries; a repeat of a durable segment is answered with what is held (BLOB-22); the lease passes to the next server when it runs out (BLOB-23). |
| The digest of the final `PUT` is wrong | `DIGEST_INVALID`; the growing object is abandoned and nothing is linked (REG-3). |
| A manifest names a missing blob | `MANIFEST_BLOB_UNKNOWN`, naming the digest (REG-7). |
| A tag is immutable | `TAG_IMMUTABLE` with the rule and the level that set it (REG-10). |
| The quota is reached | `QUOTA_EXCEEDED` with the quota and its level (REG-19). |
| The key service fails | 503; nothing is sealed or opened without it (BLOB-5). |
| The ledger entry cannot be written | The change does not happen; 503 (REG-15). |
| The Organization is being deleted | Every request is refused as gone (REG-21). |
| The made object fails its digest check after commit | Blob storage quarantines it (BLOB-12); pulls of the blob fail and the module records the repository, for an operator to act. |
| A collection runs during a push | The manifest commit waits for, or is waited on by, the collection (REG-8); the push sees `MANIFEST_BLOB_UNKNOWN` at worst and pushes the blob again. |

## Trade-offs

| Decision | Rejected | Why | Cost accepted |
|---|---|---|---|
| A native module on the platform's own blob storage, database and permissions. | Embedding another registry program. | One permission model, one ledger, one quota, retention that knows what is deployed; the old product's registry did the same with no outside dependency. | The protocol is ours to keep conformant; the conformance suite is the check. |
| Deduplication inside one repository and by explicit mount. | Across an Organization, or across Organizations. | A blob's existence never tells a caller about a repository it cannot read. | Storage for the same layer in two repositories that were not mounted. |
| Proxy every byte. | Redirect to signed store URLs. | Blob storage never gives a URL for bytes the platform sealed. | Servers carry the traffic; they scale out. |
| Running hash kept sealed in the upload row. | Hash state in one server's memory. | Any server can take the next chunk. | One sealed write per chunk. |
| A repository name of any depth, the Project a property of it. | A Project path in the address. | The address is the one clients write and does not change when a Project is renamed or a repository moves. | A name alone does not say which Project a repository is in. |
| Intake, never a pull-through fetch. | A cache that fetches on a miss. | Nothing from a third party is fetched while a Flight runs. | A new outside image needs a request and an approval first. |

## Verification

Not built. Planned: the wall suite over every table; the byte-for-byte comparison of the unknown and the forbidden (REG-2); the concurrency tests of uploads and collection (REG-6, REG-8); the index test with a large seed (REG-18); a fuzz target over the manifest parser; the conformance suite as a gate; real clients in the daily gate.

## Known limits

- Package formats other than OCI, the Terraform registry and Ansible content are not on this page.
- SHA-512 digests, the Helm classic index, Docker schema 1 and the deletion of single blobs are not served.
- Until the kernel has Project permissions and Project-limited tokens, rights are Organization-wide.
- Until the kernel has a schedule for modules, retention by age and rescans run when other work queues them.

## Open decisions

For the lead, each with a recommendation.

| # | Question | Recommendation |
|---|---|---|
| 1 | A new protocol door in `kernel/api`, or widen `Kit.Transport` to take this protocol? | Decided and built: a new door beside the Git one (`Kit.Protocol`), sharing its refusals and Organization resolution; the Git door stays as it is. |
| 2 | Digests as blind indexes and sealed values, or in the clear like tag names? | Blind and sealed, for the reason blob storage seals its own; the module blind-index seam is built. |
| 3 | Is the Project part of a repository's address? | Decided: no. The name is the whole path after the Organization; the Project is a property. |
| 4 | Make a repository on the first push? | Yes by default, with `create_on_push` to turn it off. |
| 5 | Who may push? | developer and above (Git push is held by owner only today). |
| 6 | Keep `/v2/_catalog`? | Yes, inside the credential's Organization only, refused to anonymous callers (the old product served it). |
| 7 | Manifest bytes in blob storage or in a sealed column? | Blob storage, with each server's bounded cache, so no byte of the data path is in PostgreSQL. |
| 8 | A separate role server now? | No: the door runs in the main program first and moves to a role server with the same code. |
| 9 | A library for the protocol? | None in production: port the old product's own parsing, which uses only the standard library; take in the conformance suite and one client library for tests only. |
| 10 | Prefixes of the new credentials. | `lwo_` for the bearer (the old product's) and `lwr_` for the item credential of the registry; the join code and the read credential of an item both use `lwj_` today, which a scanner cannot tell apart. |
| 11 | The credentials of the door: who makes and checks them? | Decided: the kernel's access package mints and verifies the registry bearer and the pushing item credential. The door has one authenticator, which dispatches on the prefix of the credential; a module never verifies a credential and never holds a key. |
| 12 | Which routes of `/v2/` have a unit, and whose Organization? | Decided: `/v2/` itself is anonymous and has no unit. The token endpoint and the catalog get units whose Organization comes from the credential, not from the address; the name of that route mark is reserved (`OrganizationFromCredential`) and nothing declares it until the credential-bound units are built. |
| 13 | Who owns the bytes that are buffered for uploads? | Decided: the kernel (`blob.Service`), as one budget for the server, and not any module (built, see the seam above). |
| 14 | How are failed credentials limited? | Decided: by the address of the client after the trusted proxies are resolved, an IPv6 address grouped by its /64, the key the Git door uses as well (`addressOfPeer`, built); a refused credential counts against the address and its fingerprint. A global breaker over all addresses, to hold a spread of addresses, is recorded and not built. |
| 15 | May a route accept a narrowed credential (a deploy key, an item credential)? | Not today: the door refuses every narrowed credential with a forbidden answer on every route. The seam a route would use to take one is reserved by the name `ProtocolRoute.Narrowing` (a declared narrowing the route understands) and is not built. |
| 16 | May the digest state of an upload be the module's? | No: it is the kernel's, sealed in the growing row (see the seam above). |
| 17 | What does the server report of the door and of the upload buffers? | Follow-up, not built: the door takes `ProtocolMetrics`, which the server does not yet wire, and nothing counts the requests refused as busy or the bytes of the upload budget in use. Wire them before the registry serves traffic. |
