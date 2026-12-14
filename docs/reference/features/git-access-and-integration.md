---
title: "Feature ledger: Git access and integration"
level: reference
status: next
question: "Which capabilities of the original Launchway in git access and integration does the rebuild keep, improve or replace, and where is each specified?"
---

# Feature ledger: Git access and integration

**In short.** 136 capabilities of the original in this area: 80 kept, 53 improved, 3 replaced by another capability. Each row carries its own status: this area mixes rows that are built, being built and planned. The outcomes and statuses are explained on the [feature ledger](../feature-ledger.md).

**Up:** [Feature ledger](../feature-ledger.md)

### Clone protocols

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Smart HTTP for ref advertisement, fetch and push under a clone address | Kept | [Git access and integration: Clone protocols](../../architecture/git/access.md#clone-protocols) | Planned |
| Browser visit to a clone address redirects to the repository page | Kept | [Git access and integration: Clone protocols](../../architecture/git/access.md#clone-protocols) | Planned |
| Dumb HTTP refused | Kept | [Git access and integration: Clone protocols](../../architecture/git/access.md#clone-protocols) | Planned |
| Protocol version 2 with the client header checked | Kept | [Git access and integration: Clone protocols](../../architecture/git/access.md#clone-protocols) | Planned |
| Partial clone with object filters, also accepted by the hosted server | Kept | [Git access and integration: Clone protocols](../../architecture/git/access.md#clone-protocols) | Planned |
| Shallow clone, deepen and unshallow, also accepted by the hosted server | Kept | [Git access and integration: Clone protocols](../../architecture/git/access.md#clone-protocols) | Planned |
| Rules for which object ids a client may request, kept under version 2 | Improved: tested under protocol version 2 | [Git access and integration: Clone protocols](../../architecture/git/access.md#clone-protocols) | Planned |
| Bundle URIs so large clones come from stored bundles | Improved: added | [Git access and integration: Clone protocols](../../architecture/git/access.md#clone-protocols) | Planned |
| Archive over SSH | Improved: client input is capped | [Git access and integration: Clone protocols](../../architecture/git/access.md#clone-protocols) | Planned |
| Built-in SSH server that runs only fetch, push and archive, with no shell, terminal, agent or forwarding, and a greeting for the test command | Kept | [Git access and integration: Clone protocols](../../architecture/git/access.md#clone-protocols) | Planned |
| SSH server off until an address is configured | Kept | [Git access and integration: Clone protocols](../../architecture/git/access.md#clone-protocols) | Planned |
| SSH uses modern algorithms only: hybrid post-quantum key exchange, elliptic curves, authenticated ciphers, SHA-2 MACs, no SHA-1 | Kept | [Git access and integration: Clone protocols](../../architecture/git/access.md#clone-protocols) | Planned |
| SSH user name picks the Organization | Replaced by the Organization named in the clone address | [Git access and integration: Clone protocols](../../architecture/git/access.md#clone-protocols) | Planned |
| SSH host keys with fingerprints shown on the keys page | Kept | [Git access and integration: Clone protocols](../../architecture/git/access.md#clone-protocols) | Planned |
| SSH connection limits: total, per address, authentication tries, bans after failures, grace, idle and longest session | Improved: every limit is a visible setting | [Git access and integration: Clone protocols](../../architecture/git/access.md#clone-protocols) | Planned |
| Hosted shared SSH address and SSH on the standard port | Improved: added when hosted customers arrive | [Git access and integration: Clone protocols](../../architecture/git/access.md#clone-protocols) | Planned |
| HTTPS credentials as Basic password, Basic user with empty password, and Bearer | Kept | [Git access and integration: Clone protocols](../../architecture/git/access.md#clone-protocols) | Planned |
| Credentials in the URL query refused | Kept | [Git access and integration: Clone protocols](../../architecture/git/access.md#clone-protocols) | Planned |
| Basic credentials refused over plain HTTP unless loopback or explicitly allowed | Kept | [Git access and integration: Clone protocols](../../architecture/git/access.md#clone-protocols) | Planned |
| Failed-credential limiter per source address that answers too many requests | Improved: trusts forwarded addresses only from configured proxies | [Git access and integration: Clone protocols](../../architecture/git/access.md#clone-protocols) | Planned |
| Anonymous clone of public repositories, with a challenge for private and missing ones | Kept | [Git access and integration: Clone protocols](../../architecture/git/access.md#clone-protocols) | Planned |
| A Git request with no credential when sign-in is turned off | Improved: sign-in cannot be turned off; no caller becomes the server actor | [Organizations and their people](../../concepts/organization-people.md) | Building |

### Keys and tokens

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Personal SSH keys with optional expiry, fingerprint, last used time and place, and delete | Kept | [Git access and integration: Keys and tokens](../../architecture/git/access.md#keys-and-tokens) | Planned |
| Key strength rules: weak RSA and obsolete key types refused | Kept | [Git access and integration: Keys and tokens](../../architecture/git/access.md#keys-and-tokens) | Planned |
| Deploy keys per repository, read-only unless push is allowed | Improved: expiry on every deploy key | [Git access and integration: Keys and tokens](../../architecture/git/access.md#keys-and-tokens) | Planned |
| SSH user certificates from a trusted authority, with principals mapped to people | Improved: works in every Organization | [Git access and integration: Keys and tokens](../../architecture/git/access.md#keys-and-tokens) | Planned |
| Personal API tokens with mandatory expiry, role cap, Project patterns, repository list, read or write access and source address ranges, shown once, recording the last address used and who minted them | Improved: tokens are judged by the same rules as people and are shown with their scope | [Git access and integration: Keys and tokens](../../architecture/git/access.md#keys-and-tokens) | Planned |
| Tokens created only from a browser session | Kept | [Git access and integration: Keys and tokens](../../architecture/git/access.md#keys-and-tokens) | Planned |
| Repository-limited tokens bound by repository identity that lose a deleted repository | Kept | [Git access and integration: Keys and tokens](../../architecture/git/access.md#keys-and-tokens) | Planned |
| Administrators list and revoke everyone's tokens and set token limits | Kept | [Git access and integration: Keys and tokens](../../architecture/git/access.md#keys-and-tokens) | Planned |
| Repository credential: a repository administrator mints a read or write credential for that repository | Improved: names never collide or get cut short | [Git access and integration: Keys and tokens](../../architecture/git/access.md#keys-and-tokens) | Planned |
| A Flight gets a run token for a repository only when whoever started it can read that repository | Improved: run tokens judged by the same rules as people | [Git access and integration: Keys and tokens](../../architecture/git/access.md#keys-and-tokens) | Planned |
| Short-lived read-only credential for one repository and one Flight, minted at claim time | Improved: the Station signs requests with its own key; no bearer credential is stored | [Git access and integration: Keys and tokens](../../architecture/git/access.md#keys-and-tokens) | Planned |
| Short-lived deploy credential that pushes to the deployment branch and reads status | Improved: judged by the same rules as people and tied to the Station | [Git access and integration: Keys and tokens](../../architecture/git/access.md#keys-and-tokens) | Planned |
| Credential kinds that reach Git: person token, limited token, repository credential, service account, agent, Flight, deploy, SSH key, deploy key, certificate | Kept | [Git access and integration: Keys and tokens](../../architecture/git/access.md#keys-and-tokens) | Planned |
| Who can reach this repository: people with roles, deploy keys, limited tokens and mirrors | Improved: adds grant controls from the same page | [Git access and integration: Keys and tokens](../../architecture/git/access.md#keys-and-tokens) | Planned |
| Keys-for-scripts page for tokens and an access hub for identity, groups and sign-in | Kept | [Git access and integration: Keys and tokens](../../architecture/git/access.md#keys-and-tokens) | Planned |
| Store an API token from the command line by logging in to a server, with a credential helper and CLI browser sign-in for Git | Improved: added credential helper and browser sign-in for short-lived tokens | [Git access and integration: Keys and tokens](../../architecture/git/access.md#keys-and-tokens) | Planned |
| A Git remote helper with its own address scheme | Kept | [Git access and integration: Keys and tokens](../../architecture/git/access.md#keys-and-tokens) | Planned |
| OAuth applications, application installations and fine-grained scopes | Improved: added | [Git access and integration: Keys and tokens](../../architecture/git/access.md#keys-and-tokens) | Planned |
| Passkeys, directory sign-in, single sign-on, provisioning, groups and collaborators for Git access | Improved: passkeys and one issuer, with the rest added | [Organizations and their people](../../concepts/organization-people.md) | Building |

### Service accounts and agents

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Service accounts that can be created, updated, disabled and deleted, with their tokens removed on delete | Kept | [Git access and integration: Service accounts and agents](../../architecture/git/access.md#service-accounts-and-agents) | Planned |
| Minting service-account tokens from a session or an administrator token | Kept | [Git access and integration: Service accounts and agents](../../architecture/git/access.md#service-accounts-and-agents) | Planned |
| Agent credentials accepted for Git like other tokens | Improved: agents are principals with a stated expiry | [Git access and integration: Service accounts and agents](../../architecture/git/access.md#service-accounts-and-agents) | Planned |
| Agent reviews: show what agents said and let an agent post a review | Kept | [Git access and integration: Service accounts and agents](../../architecture/git/access.md#service-accounts-and-agents) | Planned |

### Webhooks

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Repository and owner webhooks with name, URL, secret shown once, event choice, active switch and active flag; turning one on clears its failure count and notice | Kept | [Git access and integration: Webhooks](../../architecture/git/access.md#webhooks) | Planned |
| Owner-wide webhooks as for a repository: list, add, change, delete, test, list deliveries and redeliver across every repository of an owner | Kept | [Git access and integration: Webhooks](../../architecture/git/access.md#webhooks) | Planned |
| Repository hooks page and owner hooks page | Kept | [Git access and integration: Webhooks](../../architecture/git/access.md#webhooks) | Planned |
| Hook events for push, create, delete, repository, pull request (opened, edited, synchronize, closed, reopened, merged, ready, draft, review requested, auto-merge on and off), review, work item and ping | Kept | [Git access and integration: Webhooks](../../architecture/git/access.md#webhooks) | Planned |
| Release, issue, status and fork events, and the list of changed files in pull request events | Improved: added | [Git access and integration: Webhooks](../../architecture/git/access.md#webhooks) | Planned |
| Webhook signatures with a modern signature header | Improved: one modern signature; a payload is never sent unsigned | [Git access and integration: Webhooks](../../architecture/git/access.md#webhooks) | Planned |
| Webhook secrets stored encrypted | Kept | [Encryption at rest](../../concepts/encryption-at-rest.md) | Built |
| Delivery log with the newest deliveries, event, state, attempts, status, duration, error, response and request payload; redeliver one once and send a test ping with the state in words | Kept | [Git access and integration: Webhooks](../../architecture/git/access.md#webhooks) | Planned |
| Outgoing webhook deliveries queued with attempts, next try, claim time, duration, response, error, test flag and a link to the delivery they redeliver, keeping the newest per hook | Kept | [Git access and integration: Webhooks](../../architecture/git/access.md#webhooks) | Planned |
| Delivery workers with timeouts, retries with backoff, and disabling a hook after repeated failures with the reason shown and audited | Kept | [Job queue](../../concepts/job-queue.md) | Built |
| Delivery that stops retrying unreadable payloads and leases work correctly | Improved: bad payloads fail once and are marked | [Job queue](../../concepts/job-queue.md) | Built |
| Outbound webhooks with a delivery log, also at Organization level | Improved: signed webhooks and a cursor stream | [Git access and integration: Webhooks](../../architecture/git/access.md#webhooks) | Planned |
| Webhook rate limits are counted per Organization and checked after the signature | Improved: counted per Organization | [Git access and integration: Webhooks](../../architecture/git/access.md#webhooks) | Planned |
| Push payload shape accepted by common GitOps tools | Kept | [Git access and integration: Webhooks](../../architecture/git/access.md#webhooks) | Planned |
| Inbound Git hook that triggers a poll, signed and de-duplicated | Replaced by signed inbound events that start Flights directly | [Git access and integration: Webhooks](../../architecture/git/access.md#webhooks) | Planned |

### Mirroring

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Push and pull mirrors of hosted repositories run on an interval with direction, prune option, publish-releases option, failure count, last success and error, and a lease so one server runs each | Kept | [Git access and integration: Mirroring](../../architecture/git/access.md#mirroring) | Planned |
| Pull mirror, at most one per repository, where the repository takes no pushes | Kept | [Git access and integration: Mirroring](../../architecture/git/access.md#mirroring) | Planned |
| Pull mirror transport and object checks | Improved: HTTP only when allowed, and consistency checks ignore only what is needed | [Git access and integration: Mirroring](../../architecture/git/access.md#mirroring) | Planned |
| Push mirrors that run soon after each push | Kept | [Git access and integration: Mirroring](../../architecture/git/access.md#mirroring) | Planned |
| Mirror controls: interval, backoff, credential from an environment variable or file, prune, lag, sync now, pause, resume, remove | Kept | [Git access and integration: Mirroring](../../architecture/git/access.md#mirroring) | Planned |
| Stop mirroring to promote a mirror to primary after a final sync | Kept | [Git access and integration: Mirroring](../../architecture/git/access.md#mirroring) | Planned |
| Releases published to a mirror's outside host | Kept | [Git access and integration: Mirroring](../../architecture/git/access.md#mirroring) | Planned |
| Egress guard with allow lists and pinned addresses for mirrors and adapters | Improved: allow by name works | [Git access and integration: Mirroring](../../architecture/git/access.md#mirroring) | Planned |
| List of every mirror in the Organization | Improved: a page, not only API | [Git access and integration: Mirroring](../../architecture/git/access.md#mirroring) | Planned |
| Mirror page under repository settings | Kept | [Git access and integration: Mirroring](../../architecture/git/access.md#mirroring) | Planned |
| Mirror of a release branch behind required checks | Improved: added | [Git access and integration: Mirroring](../../architecture/git/access.md#mirroring) | Planned |

### Connecting outside hosts

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Connections to outside Git hosts (cloud, self-managed and plain Git) with a capability matrix, test, webhook set-up and re-key | Kept | [Git access and integration: Connecting outside hosts](../../architecture/git/access.md#connecting-outside-hosts) | Planned |
| Outside hosts stay the source of truth while Flights attach to their commits | Kept | [Git access and integration: Connecting outside hosts](../../architecture/git/access.md#connecting-outside-hosts) | Planned |
| Manage connections to outside Git hosts: kind, base address, authentication kind, credential as a reference never the token, webhook secret reference, allowed owners, event choice, enabled flag and capabilities | Kept | [Git access and integration: Connecting outside hosts](../../architecture/git/access.md#connecting-outside-hosts) | Planned |
| One connection model for outside hosts | Improved: the two models merge into one | [Git access and integration: Connecting outside hosts](../../architecture/git/access.md#connecting-outside-hosts) | Planned |
| Authentication to outside hosts beyond access tokens | Improved: application and key-based sign-in added | [Git access and integration: Connecting outside hosts](../../architecture/git/access.md#connecting-outside-hosts) | Planned |
| Show what each kind of outside Git host can do, generated from the providers' own declarations | Kept | [Git access and integration: Connecting outside hosts](../../architecture/git/access.md#connecting-outside-hosts) | Planned |
| Connections page with host matrix and outside-host Project page | Kept | [Git access and integration: Connecting outside hosts](../../architecture/git/access.md#connecting-outside-hosts) | Planned |
| Test a connection read-only: the account, the token's expiry, and for each feature the permission it needs and whether the token has it | Kept | [Git access and integration: Connecting outside hosts](../../architecture/git/access.md#connecting-outside-hosts) | Planned |
| Remove a connection, refused while a Repository still keeps its code on it, and list the repositories a credential reaches, paged and searchable | Kept | [Git access and integration: Connecting outside hosts](../../architecture/git/access.md#connecting-outside-hosts) | Planned |
| Attach a Repository to a repository on a connection, choosing whether to report statuses and one pull request summary comment edited in place, show webhook state and what its host cannot do with a workaround, and detach keeping the Git address | Kept | [Git access and integration: Connecting outside hosts](../../architecture/git/access.md#connecting-outside-hosts) | Planned |
| Receive outside host webhooks verified by signature compared in constant time, size-capped, ignoring a delivery id seen before, with ids remembered per connection and bounded in number | Kept | [Git access and integration: Connecting outside hosts](../../architecture/git/access.md#connecting-outside-hosts) | Planned |
| List the webhooks made on a connection's repositories with state (active, waiting, polling, orphan), mode and reason when polled; recreate one or change its secret | Kept | [Git access and integration: Connecting outside hosts](../../architecture/git/access.md#connecting-outside-hosts) | Planned |
| Webhooks made on outside Git hosts record state, failure count, last check, rekey and verification times, and keep their secret sealed | Kept | [Git access and integration: Connecting outside hosts](../../architecture/git/access.md#connecting-outside-hosts) | Planned |
| Each connection keeps what it heard so "why did this push not start a Flight" has an answer | Kept | [Git access and integration: Connecting outside hosts](../../architecture/git/access.md#connecting-outside-hosts) | Planned |
| Poll fallback for an outside host after a quiet period | Kept | [Git access and integration: Connecting outside hosts](../../architecture/git/access.md#connecting-outside-hosts) | Planned |
| Commit status write-back to outside Git hosts through a provider interface, and Flights for their merge requests | Kept | [Git access and integration: Connecting outside hosts](../../architecture/git/access.md#connecting-outside-hosts) | Planned |
| GitOps write-back to outside hosts with a signed handle | Kept | [Git access and integration: Connecting outside hosts](../../architecture/git/access.md#connecting-outside-hosts) | Planned |
| Hosted repository picked from the connect-repository wizard and address check | Kept | [Git access and integration: Connecting outside hosts](../../architecture/git/access.md#connecting-outside-hosts) | Planned |
| Cut-over importer so a new repository replaces an outside one | Improved: added | [Git access and integration: Connecting outside hosts](../../architecture/git/access.md#connecting-outside-hosts) | Planned |

### Large files and locking

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Git large files with batch transfers, signed transfers and quotas | Improved: bytes in blob storage under the Organization quota, with no size cap fixed in code | [Git access and integration: Large files and locking](../../architecture/git/access.md#large-files-and-locking) | Planned |
| Large-file locking | Improved: browser shows lock holders | [Git access and integration: Large files and locking](../../architecture/git/access.md#large-files-and-locking) | Planned |
| Large files, artifact store, registries and Git large-file parity | Kept | [Git access and integration: Large files and locking](../../architecture/git/access.md#large-files-and-locking) | Planned |

### Browsing and rendering

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Tree view with name, last commit, author and changed time, a parent row and a bounded last-commit cache | Improved: partial last-commit columns are never cached | [Git access and integration: Browsing and rendering](../../architecture/git/access.md#browsing-and-rendering) | Planned |
| List a repository's branches and tags for ref pickers | Kept | [Git access and integration: Browsing and rendering](../../architecture/git/access.md#browsing-and-rendering) | Planned |
| Ref switcher for branches and tags with a find box, keyboard use and commit lookup | Kept | [Git access and integration: Browsing and rendering](../../architecture/git/access.md#browsing-and-rendering) | Planned |
| File view with line numbers, line ranges, jump to line, copy path, permalink, raw, blame and history | Kept | [Git access and integration: Browsing and rendering](../../architecture/git/access.md#browsing-and-rendering) | Planned |
| Large and binary files offer download, and symlinks and submodules are tagged | Kept | [Git access and integration: Browsing and rendering](../../architecture/git/access.md#browsing-and-rendering) | Planned |
| Syntax highlighting for common file types | Kept | [Git access and integration: Browsing and rendering](../../architecture/git/access.md#browsing-and-rendering) | Planned |
| Markdown renderer that never builds raw HTML, with suggestion blocks and safe links and images | Kept | [Git access and integration: Browsing and rendering](../../architecture/git/access.md#browsing-and-rendering) | Planned |
| Rendering of diagrams, math, CSV, PDF and notebooks, a document view and rendered document diffs | Improved: added | [Git access and integration: Browsing and rendering](../../architecture/git/access.md#browsing-and-rendering) | Planned |
| File icons by extension and special names | Kept | [Git access and integration: Browsing and rendering](../../architecture/git/access.md#browsing-and-rendering) | Planned |
| README shown on the overview and under each folder, with a hint to add one | Kept | [Git access and integration: Browsing and rendering](../../architecture/git/access.md#browsing-and-rendering) | Planned |
| Commit list grouped by day, filtered by author, time and path | Improved: paged without a fixed cap | [Git access and integration: Browsing and rendering](../../architecture/git/access.md#browsing-and-rendering) | Planned |
| Commit page with message, author, signature, Flights for the commit and changed files with diff | Kept | [Git access and integration: Browsing and rendering](../../architecture/git/access.md#browsing-and-rendering) | Planned |
| Unified and split diff with patch download | Kept | [Git access and integration: Browsing and rendering](../../architecture/git/access.md#browsing-and-rendering) | Planned |
| Blame per line with anchors and ranges | Kept | [Git access and integration: Browsing and rendering](../../architecture/git/access.md#browsing-and-rendering) | Planned |
| Compare page with base and head pick, commits, files, and a button to open a pull request | Improved: commit subjects listed on compare | [Git access and integration: Browsing and rendering](../../architecture/git/access.md#browsing-and-rendering) | Planned |
| Branch list with default, protected, merged and stale chips, last Flight, open pull request and ahead and behind counts | Improved: last Flight shown only to those who may read it | [Git access and integration: Browsing and rendering](../../architecture/git/access.md#browsing-and-rendering) | Planned |
| Create, rename and delete a branch, with the old commit returned as a way to bring it back | Kept | [Git access and integration: Browsing and rendering](../../architecture/git/access.md#browsing-and-rendering) | Planned |
| Clean up stale branches with a dry list of reasons and then a confirmation | Kept | [Git access and integration: Browsing and rendering](../../architecture/git/access.md#browsing-and-rendering) | Planned |
| Tags list, create and delete | Improved: fewer Git processes per annotated tag | [Git access and integration: Browsing and rendering](../../architecture/git/access.md#browsing-and-rendering) | Planned |
| Archive download as tar and zip of any ref, capped and audited | Improved: the cap is a visible setting | [Git access and integration: Browsing and rendering](../../architecture/git/access.md#browsing-and-rendering) | Planned |
| Code page keyboard keys: go to file, next and previous, permalink, blame, edit | Kept | [Git access and integration: Browsing and rendering](../../architecture/git/access.md#browsing-and-rendering) | Planned |
| Empty repository help with the commands to push a first commit and a copy-all button | Kept | [Git access and integration: Browsing and rendering](../../architecture/git/access.md#browsing-and-rendering) | Planned |
| Create, edit and delete one file in the browser as a commit to a branch or a new branch with a pull request | Improved: a conflict check and signed edits on every branch | [Git access and integration: Browsing and rendering](../../architecture/git/access.md#browsing-and-rendering) | Planned |
| Upload several files in one commit, with overwrite choice and a direct or pull request path | Kept | [Git access and integration: Browsing and rendering](../../architecture/git/access.md#browsing-and-rendering) | Planned |
| Editor that asks before losing typed text | Kept | [Git access and integration: Browsing and rendering](../../architecture/git/access.md#browsing-and-rendering) | Planned |
| Multi-file editor with live preview | Improved: added | [Git access and integration: Browsing and rendering](../../architecture/git/access.md#browsing-and-rendering) | Planned |
| Wiki and static pages with per-pull-request previews | Improved: added | [Git access and integration: Browsing and rendering](../../architecture/git/access.md#browsing-and-rendering) | Planned |
| Branching-pattern recommender for a repository | Improved: added | [Git access and integration: Browsing and rendering](../../architecture/git/access.md#browsing-and-rendering) | Planned |

### Search

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Code search inside one repository by text or pattern, match case, folder and extension, with grouped hits | Improved: indexed, so it does not walk the tree each time | [Git access and integration: Search](../../architecture/git/access.md#search) | Planned |
| Search across every repository of an Organization, filtered by what the person may read | Improved: added | [Git access and integration: Search](../../architecture/git/access.md#search) | Planned |
| Global search in the top bar for names of Projects, repositories, folders, Flights, pull requests, people and documentation | Kept | [Git access and integration: Search](../../architecture/git/access.md#search) | Planned |

### Import and export

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Import page that offers sources of every supported outside host kind | Improved: not limited to two source kinds | [Git access and integration: Import and export](../../architecture/git/access.md#import-and-export) | Planned |
| Bulk import with connection, owner, mirror option, dry-run preview, copy with wait and verify, as a background job with progress | Improved: runs as a background job and verify has a page | [Git access and integration: Import and export](../../architecture/git/access.md#import-and-export) | Planned |
| Verify an import: prove every source repository exists here with exactly the same branches, tags and notes at the same commits | Kept | [Git access and integration: Import and export](../../architecture/git/access.md#import-and-export) | Planned |
| Setup guide import with a pasted token, pick, copy and per-ref check, and retry | Kept | [Git access and integration: Import and export](../../architecture/git/access.md#import-and-export) | Planned |
| Guided connection that creates the token entry for an import | Kept | [Git access and integration: Import and export](../../architecture/git/access.md#import-and-export) | Planned |
| Issue and pull request archive: read-only lists and details with labels, milestone text and comments, with imported pull requests kept read-only | Kept | [Git access and integration: Import and export](../../architecture/git/access.md#import-and-export) | Planned |
| Import of issues, pull requests, labels, milestones, releases and wikis as live objects | Improved: added | [Git access and integration: Import and export](../../architecture/git/access.md#import-and-export) | Planned |
| Repository export and a restore drill | Improved: added | [Git access and integration: Import and export](../../architecture/git/access.md#import-and-export) | Planned |

### Secret scanning at push

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Secret push protection that refuses pushes containing secrets, with a purge flow | Improved: added | [Git access and integration: Secret scanning at push](../../architecture/git/access.md#secret-scanning-at-push) | Planned |

### API compatibility

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Compatibility API of another Git host for common repository, branch and user calls | Replaced by the platform's own API; no compatible one is offered (decided 2026-12-13) | [Git access and integration: API compatibility](../../architecture/git/access.md#api-compatibility) | Planned |
| Every hosting action available in the API, the command line and MCP tools | Improved: and every one has a page too | [Git access and integration: API compatibility](../../architecture/git/access.md#api-compatibility) | Planned |
| Infrastructure-as-code resources for repositories, hooks, deploy keys, protection, merge rules and settings | Improved: added | [Git access and integration: API compatibility](../../architecture/git/access.md#api-compatibility) | Planned |
