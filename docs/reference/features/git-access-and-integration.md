---
title: "Feature ledger: Git access and integration"
level: reference
status: next
question: "Which capabilities does the platform specify in git access and integration, and where is each specified?"
---

# Feature ledger: Git access and integration

**In short.** 136 capabilities in this area. Each row carries its own status: this area mixes rows that are built, being built and planned. The design notes and statuses are explained on the [feature ledger](../feature-ledger.md).

**Up:** [Feature ledger](../feature-ledger.md)

### Clone protocols

| Capability | Design note | Specified in | Status |
|---|---|---|---|
| Smart HTTP for ref advertisement, fetch and push under a clone address | - | [Git access and integration: Clone protocols](../../architecture/git/access.md#clone-protocols) | Planned |
| Browser visit to a clone address redirects to the repository page | - | [Git access and integration: Clone protocols](../../architecture/git/access.md#clone-protocols) | Planned |
| Dumb HTTP refused | - | [Git access and integration: Clone protocols](../../architecture/git/access.md#clone-protocols) | Planned |
| Protocol version 2 with the client header checked | - | [Git access and integration: Clone protocols](../../architecture/git/access.md#clone-protocols) | Planned |
| Partial clone with object filters, also accepted by the hosted server | - | [Git access and integration: Clone protocols](../../architecture/git/access.md#clone-protocols) | Planned |
| Shallow clone, deepen and unshallow, also accepted by the hosted server | - | [Git access and integration: Clone protocols](../../architecture/git/access.md#clone-protocols) | Planned |
| Rules for which object ids a client may request, kept under version 2 | Tested under protocol version 2 | [Git access and integration: Clone protocols](../../architecture/git/access.md#clone-protocols) | Planned |
| Bundle URIs so large clones come from stored bundles | Added | [Git access and integration: Clone protocols](../../architecture/git/access.md#clone-protocols) | Planned |
| Archive over SSH | Client input is capped | [Git access and integration: Clone protocols](../../architecture/git/access.md#clone-protocols) | Planned |
| Built-in SSH server that runs only fetch, push and archive, with no shell, terminal, agent or forwarding, and a greeting for the test command | - | [Git access and integration: Clone protocols](../../architecture/git/access.md#clone-protocols) | Planned |
| SSH server off until an address is configured | - | [Git access and integration: Clone protocols](../../architecture/git/access.md#clone-protocols) | Planned |
| SSH uses modern algorithms only: hybrid post-quantum key exchange, elliptic curves, authenticated ciphers, SHA-2 MACs, no SHA-1 | - | [Git access and integration: Clone protocols](../../architecture/git/access.md#clone-protocols) | Planned |
| SSH user name picks the Organization | Covered by the Organization named in the clone address | [Git access and integration: Clone protocols](../../architecture/git/access.md#clone-protocols) | Planned |
| SSH host keys with fingerprints shown on the keys page | - | [Git access and integration: Clone protocols](../../architecture/git/access.md#clone-protocols) | Planned |
| SSH connection limits: total, per address, authentication tries, bans after failures, grace, idle and longest session | Every limit is a visible setting | [Git access and integration: Clone protocols](../../architecture/git/access.md#clone-protocols) | Planned |
| Hosted shared SSH address and SSH on the standard port | Added when hosted customers arrive | [Git access and integration: Clone protocols](../../architecture/git/access.md#clone-protocols) | Planned |
| HTTPS credentials as Basic password, Basic user with empty password, and Bearer | - | [Git access and integration: Clone protocols](../../architecture/git/access.md#clone-protocols) | Planned |
| Credentials in the URL query refused | - | [Git access and integration: Clone protocols](../../architecture/git/access.md#clone-protocols) | Planned |
| Basic credentials refused over plain HTTP unless loopback or explicitly allowed | - | [Git access and integration: Clone protocols](../../architecture/git/access.md#clone-protocols) | Planned |
| Failed-credential limiter per source address that answers too many requests | Trusts forwarded addresses only from configured proxies | [Git access and integration: Clone protocols](../../architecture/git/access.md#clone-protocols) | Planned |
| Anonymous clone of public repositories, with a challenge for private and missing ones | - | [Git access and integration: Clone protocols](../../architecture/git/access.md#clone-protocols) | Planned |
| A Git request with no credential when sign-in is turned off | Sign-in cannot be turned off; no caller becomes the server actor | [Organizations and their people](../../concepts/organization-people.md) | Building |

### Keys and tokens

| Capability | Design note | Specified in | Status |
|---|---|---|---|
| Personal SSH keys with optional expiry, fingerprint, last used time and place, and delete | - | [Git access and integration: Keys and tokens](../../architecture/git/access.md#keys-and-tokens) | Planned |
| Key strength rules: weak RSA and obsolete key types refused | - | [Git access and integration: Keys and tokens](../../architecture/git/access.md#keys-and-tokens) | Planned |
| Deploy keys per repository, read-only unless push is allowed | Expiry on every deploy key | [Git access and integration: Keys and tokens](../../architecture/git/access.md#keys-and-tokens) | Planned |
| SSH user certificates from a trusted authority, with principals mapped to people | Works in every Organization | [Git access and integration: Keys and tokens](../../architecture/git/access.md#keys-and-tokens) | Planned |
| Personal API tokens with mandatory expiry, role cap, Project patterns, repository list, read or write access and source address ranges, shown once, recording the last address used and who minted them | Tokens are judged by the same rules as people and are shown with their scope | [Git access and integration: Keys and tokens](../../architecture/git/access.md#keys-and-tokens) | Planned |
| Tokens created only from a browser session | - | [Git access and integration: Keys and tokens](../../architecture/git/access.md#keys-and-tokens) | Planned |
| Repository-limited tokens bound by repository identity that lose a deleted repository | - | [Git access and integration: Keys and tokens](../../architecture/git/access.md#keys-and-tokens) | Planned |
| Administrators list and revoke everyone's tokens and set token limits | - | [Git access and integration: Keys and tokens](../../architecture/git/access.md#keys-and-tokens) | Planned |
| Repository credential: a repository administrator mints a read or write credential for that repository | Names never collide or get cut short | [Git access and integration: Keys and tokens](../../architecture/git/access.md#keys-and-tokens) | Planned |
| A Flight gets a run token for a repository only when whoever started it can read that repository | Run tokens judged by the same rules as people | [Git access and integration: Keys and tokens](../../architecture/git/access.md#keys-and-tokens) | Planned |
| Short-lived read-only credential for one repository and one Flight, minted at claim time | The Station signs requests with its own key; no bearer credential is stored | [Git access and integration: Keys and tokens](../../architecture/git/access.md#keys-and-tokens) | Planned |
| Short-lived deploy credential that pushes to the deployment branch and reads status | Judged by the same rules as people and tied to the Station | [Git access and integration: Keys and tokens](../../architecture/git/access.md#keys-and-tokens) | Planned |
| Credential kinds that reach Git: person token, limited token, repository credential, service account, agent, Flight, deploy, SSH key, deploy key, certificate | - | [Git access and integration: Keys and tokens](../../architecture/git/access.md#keys-and-tokens) | Planned |
| Who can reach this repository: people with roles, deploy keys, limited tokens and mirrors | Adds grant controls from the same page | [Git access and integration: Keys and tokens](../../architecture/git/access.md#keys-and-tokens) | Planned |
| Keys-for-scripts page for tokens and an access hub for identity, groups and sign-in | - | [Git access and integration: Keys and tokens](../../architecture/git/access.md#keys-and-tokens) | Planned |
| Store an API token from the command line by logging in to a server, with a credential helper and CLI browser sign-in for Git | Added credential helper and browser sign-in for short-lived tokens | [Git access and integration: Keys and tokens](../../architecture/git/access.md#keys-and-tokens) | Planned |
| A Git remote helper with its own address scheme | - | [Git access and integration: Keys and tokens](../../architecture/git/access.md#keys-and-tokens) | Planned |
| OAuth applications, application installations and fine-grained scopes | Added | [Git access and integration: Keys and tokens](../../architecture/git/access.md#keys-and-tokens) | Planned |
| Passkeys, directory sign-in, single sign-on, provisioning, groups and collaborators for Git access | Passkeys and one issuer, with the rest added | [Organizations and their people](../../concepts/organization-people.md) | Building |

### Service accounts and agents

| Capability | Design note | Specified in | Status |
|---|---|---|---|
| Service accounts that can be created, updated, disabled and deleted, with their tokens removed on delete | - | [Git access and integration: Service accounts and agents](../../architecture/git/access.md#service-accounts-and-agents) | Planned |
| Minting service-account tokens from a session or an administrator token | - | [Git access and integration: Service accounts and agents](../../architecture/git/access.md#service-accounts-and-agents) | Planned |
| Agent credentials accepted for Git like other tokens | Agents are principals with a stated expiry | [Git access and integration: Service accounts and agents](../../architecture/git/access.md#service-accounts-and-agents) | Planned |
| Agent reviews: show what agents said and let an agent post a review | - | [Git access and integration: Service accounts and agents](../../architecture/git/access.md#service-accounts-and-agents) | Planned |

### Webhooks

| Capability | Design note | Specified in | Status |
|---|---|---|---|
| Repository and owner webhooks with name, URL, secret shown once, event choice, active switch and active flag; turning one on clears its failure count and notice | - | [Git access and integration: Webhooks](../../architecture/git/access.md#webhooks) | Planned |
| Owner-wide webhooks as for a repository: list, add, change, delete, test, list deliveries and redeliver across every repository of an owner | - | [Git access and integration: Webhooks](../../architecture/git/access.md#webhooks) | Planned |
| Repository hooks page and owner hooks page | - | [Git access and integration: Webhooks](../../architecture/git/access.md#webhooks) | Planned |
| Hook events for push, create, delete, repository, pull request (opened, edited, synchronize, closed, reopened, merged, ready, draft, review requested, auto-merge on and off), review, work item and ping | - | [Git access and integration: Webhooks](../../architecture/git/access.md#webhooks) | Planned |
| Release, issue, status and fork events, and the list of changed files in pull request events | Added | [Git access and integration: Webhooks](../../architecture/git/access.md#webhooks) | Planned |
| Webhook signatures with a modern signature header | One modern signature; a payload is never sent unsigned | [Git access and integration: Webhooks](../../architecture/git/access.md#webhooks) | Planned |
| Webhook secrets stored encrypted | - | [Encryption at rest](../../concepts/encryption-at-rest.md) | Built |
| Delivery log with the newest deliveries, event, state, attempts, status, duration, error, response and request payload; redeliver one once and send a test ping with the state in words | - | [Git access and integration: Webhooks](../../architecture/git/access.md#webhooks) | Planned |
| Outgoing webhook deliveries queued with attempts, next try, claim time, duration, response, error, test flag and a link to the delivery they redeliver, keeping the newest per hook | - | [Git access and integration: Webhooks](../../architecture/git/access.md#webhooks) | Planned |
| Delivery workers with timeouts, retries with backoff, and disabling a hook after repeated failures with the reason shown and audited | - | [Job queue](../../concepts/job-queue.md) | Built |
| Delivery that stops retrying unreadable payloads and leases work correctly | Bad payloads fail once and are marked | [Job queue](../../concepts/job-queue.md) | Built |
| Outbound webhooks with a delivery log, also at Organization level | Signed webhooks and a cursor stream | [Git access and integration: Webhooks](../../architecture/git/access.md#webhooks) | Planned |
| Webhook rate limits are counted per Organization and checked after the signature | Counted per Organization | [Git access and integration: Webhooks](../../architecture/git/access.md#webhooks) | Planned |
| Push payload shape accepted by common GitOps tools | - | [Git access and integration: Webhooks](../../architecture/git/access.md#webhooks) | Planned |
| Inbound Git hook that triggers a poll, signed and de-duplicated | Covered by signed inbound events that start Flights directly | [Git access and integration: Webhooks](../../architecture/git/access.md#webhooks) | Planned |

### Mirroring

| Capability | Design note | Specified in | Status |
|---|---|---|---|
| Push and pull mirrors of hosted repositories run on an interval with direction, prune option, publish-releases option, failure count, last success and error, and a lease so one server runs each | - | [Git access and integration: Mirroring](../../architecture/git/access.md#mirroring) | Planned |
| Pull mirror, at most one per repository, where the repository takes no pushes | - | [Git access and integration: Mirroring](../../architecture/git/access.md#mirroring) | Planned |
| Pull mirror transport and object checks | HTTP only when allowed, and consistency checks ignore only what is needed | [Git access and integration: Mirroring](../../architecture/git/access.md#mirroring) | Planned |
| Push mirrors that run soon after each push | - | [Git access and integration: Mirroring](../../architecture/git/access.md#mirroring) | Planned |
| Mirror controls: interval, backoff, credential from an environment variable or file, prune, lag, sync now, pause, resume, remove | - | [Git access and integration: Mirroring](../../architecture/git/access.md#mirroring) | Planned |
| Stop mirroring to promote a mirror to primary after a final sync | - | [Git access and integration: Mirroring](../../architecture/git/access.md#mirroring) | Planned |
| Releases published to a mirror's outside host | - | [Git access and integration: Mirroring](../../architecture/git/access.md#mirroring) | Planned |
| Egress guard with allow lists and pinned addresses for mirrors and adapters | Allow by name works | [Git access and integration: Mirroring](../../architecture/git/access.md#mirroring) | Planned |
| List of every mirror in the Organization | A page, not only API | [Git access and integration: Mirroring](../../architecture/git/access.md#mirroring) | Planned |
| Mirror page under repository settings | - | [Git access and integration: Mirroring](../../architecture/git/access.md#mirroring) | Planned |
| Mirror of a release branch behind required checks | Added | [Git access and integration: Mirroring](../../architecture/git/access.md#mirroring) | Planned |

### Connecting outside hosts

| Capability | Design note | Specified in | Status |
|---|---|---|---|
| Connections to outside Git hosts (cloud, self-managed and plain Git) with a capability matrix, test, webhook set-up and re-key | - | [Git access and integration: Connecting outside hosts](../../architecture/git/access.md#connecting-outside-hosts) | Planned |
| Outside hosts stay the source of truth while Flights attach to their commits | - | [Git access and integration: Connecting outside hosts](../../architecture/git/access.md#connecting-outside-hosts) | Planned |
| Manage connections to outside Git hosts: kind, base address, authentication kind, credential as a reference never the token, webhook secret reference, allowed owners, event choice, enabled flag and capabilities | - | [Git access and integration: Connecting outside hosts](../../architecture/git/access.md#connecting-outside-hosts) | Planned |
| One connection model for outside hosts | The two models merge into one | [Git access and integration: Connecting outside hosts](../../architecture/git/access.md#connecting-outside-hosts) | Planned |
| Authentication to outside hosts beyond access tokens | Application and key-based sign-in added | [Git access and integration: Connecting outside hosts](../../architecture/git/access.md#connecting-outside-hosts) | Planned |
| Show what each kind of outside Git host can do, generated from the providers' own declarations | - | [Git access and integration: Connecting outside hosts](../../architecture/git/access.md#connecting-outside-hosts) | Planned |
| Connections page with host matrix and outside-host Project page | - | [Git access and integration: Connecting outside hosts](../../architecture/git/access.md#connecting-outside-hosts) | Planned |
| Test a connection read-only: the account, the token's expiry, and for each feature the permission it needs and whether the token has it | - | [Git access and integration: Connecting outside hosts](../../architecture/git/access.md#connecting-outside-hosts) | Planned |
| Remove a connection, refused while a Repository still keeps its code on it, and list the repositories a credential reaches, paged and searchable | - | [Git access and integration: Connecting outside hosts](../../architecture/git/access.md#connecting-outside-hosts) | Planned |
| Attach a Repository to a repository on a connection, choosing whether to report statuses and one pull request summary comment edited in place, show webhook state and what its host cannot do with a workaround, and detach keeping the Git address | - | [Git access and integration: Connecting outside hosts](../../architecture/git/access.md#connecting-outside-hosts) | Planned |
| Receive outside host webhooks verified by signature compared in constant time, size-capped, ignoring a delivery id seen before, with ids remembered per connection and bounded in number | - | [Git access and integration: Connecting outside hosts](../../architecture/git/access.md#connecting-outside-hosts) | Planned |
| List the webhooks made on a connection's repositories with state (active, waiting, polling, orphan), mode and reason when polled; recreate one or change its secret | - | [Git access and integration: Connecting outside hosts](../../architecture/git/access.md#connecting-outside-hosts) | Planned |
| Webhooks made on outside Git hosts record state, failure count, last check, rekey and verification times, and keep their secret sealed | - | [Git access and integration: Connecting outside hosts](../../architecture/git/access.md#connecting-outside-hosts) | Planned |
| Each connection keeps what it heard so "why did this push not start a Flight" has an answer | - | [Git access and integration: Connecting outside hosts](../../architecture/git/access.md#connecting-outside-hosts) | Planned |
| Poll fallback for an outside host after a quiet period | - | [Git access and integration: Connecting outside hosts](../../architecture/git/access.md#connecting-outside-hosts) | Planned |
| Commit status write-back to outside Git hosts through a provider interface, and Flights for their merge requests | - | [Git access and integration: Connecting outside hosts](../../architecture/git/access.md#connecting-outside-hosts) | Planned |
| GitOps write-back to outside hosts with a signed handle | - | [Git access and integration: Connecting outside hosts](../../architecture/git/access.md#connecting-outside-hosts) | Planned |
| Hosted repository picked from the connect-repository wizard and address check | - | [Git access and integration: Connecting outside hosts](../../architecture/git/access.md#connecting-outside-hosts) | Planned |
| Cut-over importer so a new repository replaces an outside one | Added | [Git access and integration: Connecting outside hosts](../../architecture/git/access.md#connecting-outside-hosts) | Planned |

### Large files and locking

| Capability | Design note | Specified in | Status |
|---|---|---|---|
| Git large files with batch transfers, signed transfers and quotas | Bytes in blob storage under the Organization quota, with no size cap fixed in code | [Git access and integration: Large files and locking](../../architecture/git/access.md#large-files-and-locking) | Planned |
| Large-file locking | Browser shows lock holders | [Git access and integration: Large files and locking](../../architecture/git/access.md#large-files-and-locking) | Planned |
| Large files, artifact store, registries and Git large-file parity | - | [Git access and integration: Large files and locking](../../architecture/git/access.md#large-files-and-locking) | Planned |

### Browsing and rendering

| Capability | Design note | Specified in | Status |
|---|---|---|---|
| Tree view with name, last commit, author and changed time, a parent row and a bounded last-commit cache | Partial last-commit columns are never cached | [Git access and integration: Browsing and rendering](../../architecture/git/access.md#browsing-and-rendering) | Planned |
| List a repository's branches and tags for ref pickers | - | [Git access and integration: Browsing and rendering](../../architecture/git/access.md#browsing-and-rendering) | Planned |
| Ref switcher for branches and tags with a find box, keyboard use and commit lookup | - | [Git access and integration: Browsing and rendering](../../architecture/git/access.md#browsing-and-rendering) | Planned |
| File view with line numbers, line ranges, jump to line, copy path, permalink, raw, blame and history | - | [Git access and integration: Browsing and rendering](../../architecture/git/access.md#browsing-and-rendering) | Planned |
| Large and binary files offer download, and symlinks and submodules are tagged | - | [Git access and integration: Browsing and rendering](../../architecture/git/access.md#browsing-and-rendering) | Planned |
| Syntax highlighting for common file types | - | [Git access and integration: Browsing and rendering](../../architecture/git/access.md#browsing-and-rendering) | Planned |
| Markdown renderer that never builds raw HTML, with suggestion blocks and safe links and images | - | [Git access and integration: Browsing and rendering](../../architecture/git/access.md#browsing-and-rendering) | Planned |
| Rendering of diagrams, math, CSV, PDF and notebooks, a document view and rendered document diffs | Added | [Git access and integration: Browsing and rendering](../../architecture/git/access.md#browsing-and-rendering) | Planned |
| File icons by extension and special names | - | [Git access and integration: Browsing and rendering](../../architecture/git/access.md#browsing-and-rendering) | Planned |
| README shown on the overview and under each folder, with a hint to add one | - | [Git access and integration: Browsing and rendering](../../architecture/git/access.md#browsing-and-rendering) | Planned |
| Commit list grouped by day, filtered by author, time and path | Paged without a fixed cap | [Git access and integration: Browsing and rendering](../../architecture/git/access.md#browsing-and-rendering) | Planned |
| Commit page with message, author, signature, Flights for the commit and changed files with diff | - | [Git access and integration: Browsing and rendering](../../architecture/git/access.md#browsing-and-rendering) | Planned |
| Unified and split diff with patch download | - | [Git access and integration: Browsing and rendering](../../architecture/git/access.md#browsing-and-rendering) | Planned |
| Blame per line with anchors and ranges | - | [Git access and integration: Browsing and rendering](../../architecture/git/access.md#browsing-and-rendering) | Planned |
| Compare page with base and head pick, commits, files, and a button to open a pull request | Commit subjects listed on compare | [Git access and integration: Browsing and rendering](../../architecture/git/access.md#browsing-and-rendering) | Planned |
| Branch list with default, protected, merged and stale chips, last Flight, open pull request and ahead and behind counts | Last Flight shown only to those who may read it | [Git access and integration: Browsing and rendering](../../architecture/git/access.md#browsing-and-rendering) | Planned |
| Create, rename and delete a branch, with the old commit returned as a way to bring it back | - | [Git access and integration: Browsing and rendering](../../architecture/git/access.md#browsing-and-rendering) | Planned |
| Clean up stale branches with a dry list of reasons and then a confirmation | - | [Git access and integration: Browsing and rendering](../../architecture/git/access.md#browsing-and-rendering) | Planned |
| Tags list, create and delete | Fewer Git processes per annotated tag | [Git access and integration: Browsing and rendering](../../architecture/git/access.md#browsing-and-rendering) | Planned |
| Archive download as tar and zip of any ref, capped and audited | The cap is a visible setting | [Git access and integration: Browsing and rendering](../../architecture/git/access.md#browsing-and-rendering) | Planned |
| Code page keyboard keys: go to file, next and previous, permalink, blame, edit | - | [Git access and integration: Browsing and rendering](../../architecture/git/access.md#browsing-and-rendering) | Planned |
| Empty repository help with the commands to push a first commit and a copy-all button | - | [Git access and integration: Browsing and rendering](../../architecture/git/access.md#browsing-and-rendering) | Planned |
| Create, edit and delete one file in the browser as a commit to a branch or a new branch with a pull request | A conflict check and signed edits on every branch | [Git access and integration: Browsing and rendering](../../architecture/git/access.md#browsing-and-rendering) | Planned |
| Upload several files in one commit, with overwrite choice and a direct or pull request path | - | [Git access and integration: Browsing and rendering](../../architecture/git/access.md#browsing-and-rendering) | Planned |
| Editor that asks before losing typed text | - | [Git access and integration: Browsing and rendering](../../architecture/git/access.md#browsing-and-rendering) | Planned |
| Multi-file editor with live preview | Added | [Git access and integration: Browsing and rendering](../../architecture/git/access.md#browsing-and-rendering) | Planned |
| Wiki and static pages with per-pull-request previews | Added | [Git access and integration: Browsing and rendering](../../architecture/git/access.md#browsing-and-rendering) | Planned |
| Branching-pattern recommender for a repository | Added | [Git access and integration: Browsing and rendering](../../architecture/git/access.md#browsing-and-rendering) | Planned |

### Search

| Capability | Design note | Specified in | Status |
|---|---|---|---|
| Code search inside one repository by text or pattern, match case, folder and extension, with grouped hits | Indexed, so it does not walk the tree each time | [Git access and integration: Search](../../architecture/git/access.md#search) | Planned |
| Search across every repository of an Organization, filtered by what the person may read | Added | [Git access and integration: Search](../../architecture/git/access.md#search) | Planned |
| Global search in the top bar for names of Projects, repositories, folders, Flights, pull requests, people and documentation | - | [Git access and integration: Search](../../architecture/git/access.md#search) | Planned |

### Import and export

| Capability | Design note | Specified in | Status |
|---|---|---|---|
| Import page that offers sources of every supported outside host kind | Not limited to two source kinds | [Git access and integration: Import and export](../../architecture/git/access.md#import-and-export) | Planned |
| Bulk import with connection, owner, mirror option, dry-run preview, copy with wait and verify, as a background job with progress | Runs as a background job and verify has a page | [Git access and integration: Import and export](../../architecture/git/access.md#import-and-export) | Planned |
| Verify an import: prove every source repository exists here with exactly the same branches, tags and notes at the same commits | - | [Git access and integration: Import and export](../../architecture/git/access.md#import-and-export) | Planned |
| Setup guide import with a pasted token, pick, copy and per-ref check, and retry | - | [Git access and integration: Import and export](../../architecture/git/access.md#import-and-export) | Planned |
| Guided connection that creates the token entry for an import | - | [Git access and integration: Import and export](../../architecture/git/access.md#import-and-export) | Planned |
| Issue and pull request archive: read-only lists and details with labels, milestone text and comments, with imported pull requests kept read-only | - | [Git access and integration: Import and export](../../architecture/git/access.md#import-and-export) | Planned |
| Import of issues, pull requests, labels, milestones, releases and wikis as live objects | Added | [Git access and integration: Import and export](../../architecture/git/access.md#import-and-export) | Planned |
| Repository export and a restore drill | Added | [Git access and integration: Import and export](../../architecture/git/access.md#import-and-export) | Planned |

### Secret scanning at push

| Capability | Design note | Specified in | Status |
|---|---|---|---|
| Secret push protection that refuses pushes containing secrets, with a purge flow | Added | [Git access and integration: Secret scanning at push](../../architecture/git/access.md#secret-scanning-at-push) | Planned |

### API compatibility

| Capability | Design note | Specified in | Status |
|---|---|---|---|
| Compatibility API of another Git host for common repository, branch and user calls | Covered by the platform's own API; no compatible one is offered (decided 2026-12-13) | [Git access and integration: API compatibility](../../architecture/git/access.md#api-compatibility) | Planned |
| Every hosting action available in the API, the command line and MCP tools | And every one has a page too | [Git access and integration: API compatibility](../../architecture/git/access.md#api-compatibility) | Planned |
| Infrastructure-as-code resources for repositories, hooks, deploy keys, protection, merge rules and settings | Added | [Git access and integration: API compatibility](../../architecture/git/access.md#api-compatibility) | Planned |
