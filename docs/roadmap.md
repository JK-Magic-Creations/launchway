---
title: Roadmap
level: frame
status: exists
question: What exists, and what is scheduled for the next four weeks?
---

# Roadmap

**Question.** What exists, and what is scheduled for the next four weeks?

The status of a part is one of **Built** (on the main branch, covered by the checks), **Building** (partly on the main branch or being written) and **Planned** (not built, or built only in part as stated).

<!-- status:counts -->
Of 34 parts of the platform, 16 are built, 15 are being built and 3 are planned. Updated 2026-12-21.
<!-- /status:counts -->

<!-- status:window -->
The scope below covers the next four weeks, to 2027-01-17.
<!-- /status:window -->
It is set again every Friday: what was finished moves to **Now**, and the scope is extended to four weeks ahead.

## In plain words

**What works today.** An Organization of people who sign in with passkeys, its Projects, repositories you can clone, fetch and push over HTTPS and SSH, and pipelines whose Flights a Station plans and runs when you push. Environments with their freezes (recorded, not enforced yet), the inventory of Products and Projects, and a command line and a tools endpoint for agents work against the same operations as the API. The web application shows the home page, the lists of repositories and pipelines, and keys.

**What is being built.** The pages of one repository, pipeline, run and Project on real data, pull requests, and the proof that stopping one machine stops nothing.

**What comes next.** In the four weeks: vault entries, the registry's first push and pull, and outside sign-in. After them, Launches and rollback. The tables below say where each part stands.

## What changed this week

<!-- status:changes -->
| Date | What changed |
|---|---|
| 2026-12-21 | Pull requests read Git and call the key service outside every lock; revisions that cannot be read for a reason of their own are given up on after eight tries and shown as unread, other causes only put them off; a repository's purge erases its pull requests a batch at a time across units; lists are read through an index for each narrowing. |
| 2026-12-21 | A private repository the platform hosts can be built: the Station is given a credential that reads that one repository for the item it holds; an API token starts and reads Flights; a Flight whose repository cannot be read says why; a pipeline made with no pool takes the Organization's only one. |
| 2026-12-21 | A pipeline's page and a run's page read the server: the runway drawn from the pipeline's file as the repository has it, the file as text, recent runs newest first and a way to start a run; and a run's steps in order, the log of a step read in pieces and followed while the step runs, and the run's artifacts with a download link. |
| 2026-12-21 | A Flight is read by the number of its pipeline, says who started it and whether a push or a person did, a pipeline says whether the caller may start a Flight of it, a pipeline file is checked without running it (the problems with their lines and the graph a Flight would run), and the text form of a step's log waits for new bytes as the bytes form does. |
| 2026-12-21 | A person signed in to an Organization is never asked which Organization it is: the answer of who-am-I names its slug, every page and the frame use it, and the top bar and the sidebar show the Organization and the person's role. The slug is typed only on the sign-in page, which offers the one last used on the device. |
| 2026-12-21 | A pipeline file may write its steps as a list that runs top to bottom, with blocks of steps that run in parallel. A file that uses a setting the platform does not run yet, such as caches, reports or a kind of step other than a script, is refused by name. |
| 2026-12-21 | The server checks at start-up that every file it was told to read is there and readable, and says which is not; readiness waits for those files and for the Git listener; the Git server has a disruption budget and its pods start in parallel. A push mirror is not enabled where the server has no address for the Station to read from,, and a malformed address of that kind is refused when the server starts. |
| 2026-12-21 | A step's log is sent to the server as the step runs and read through the API, the command line and the tools endpoint, and a step's artifacts are stored, listed and downloaded; removing a pipeline releases what its Flights stored, a page at a time. |
| 2026-12-21 | A pull request can be opened, read, listed, edited, closed and reopened, every push to its branches adds a revision, and its files, owners, patches and revisions can be read; reviews, approvals, comments and merging are not built. |
| 2026-12-21 | The toggles module keeps boolean toggles of a Project and their state in each environment by its id, and answers what a toggle serves for a context through the evaluator; a change in a production-like environment is a decision. |
| 2026-12-21 | A repository and an Organization have rules for branches and tags: a rule forbids deleting, forcing, pushing directly to or creating the refs its pattern covers, names who may bypass it, and is enforced on every push over HTTPS and SSH; where no rule covers a ref, a branch is not forced and a tag is not moved or deleted. |
| 2026-12-20 | The vault module keeps entries: a named pointer to a secret in a store, made, changed and removed as decisions of a signed-in person, with the secret itself never held by the server. |
| 2026-12-20 | The web application has a Stations page: an administrator sees each pool and its Stations, revokes a Station, and issues a join code that is shown once beside the commands that use it. |
| 2026-12-20 | A push to a hosted repository starts a Flight of the pipelines whose file lists a push, and a Station reads the file at that commit, runs each step in a container or a Kubernetes pod and reports how each step ended. |
| 2026-12-20 | A secret is given to a step only when an administrator granted it to the pipeline and the Flight's ref is the default branch or one the pipeline names, and the Station checks the ref again. |
| 2026-12-20 | The Station has an image and a Helm chart on the Kubernetes executor, takes a private certificate authority for Git, and reports a refusal by an image's registry as what it is. |
| 2026-12-20 | An Organization names its tiers and environments in promotion order, sets protection, windows and freezes, and asks whether a launch to an environment may go; nothing makes a production-like environment weaker by a guess. |
| 2026-12-20 | An Organization keeps Products, the facts of each Project (owner, support group, importance, tags and links), identifiers and fields of its own, and finds a Project in one searchable list. |
| 2026-12-20 | A repository can be copied to an outside Git host after every push by a Station that holds the credential; the server never does. |
| 2026-12-20 | A repository's branches, tags, commits, files, comparisons and blame are read through the API, the command line and the tools endpoint. |
| 2026-12-20 | The Git server checks at start-up that its storage root is the one the database records, and the server checks its public Git address at start-up and in the chart. |
| 2026-12-20 | The web application has a home page, lists of repositories and pipelines, pages for SSH and deploy keys and in-product lessons, and its design rules are enforced by the build. |
| 2026-12-20 | The container registry's design is written with its invariants; nothing of the registry is built. |
| 2026-12-19 | The `launchway` command line makes a command of each operation a token can reach, and a tools endpoint serves the same operations to agents; a decision is never a tool. |
| 2026-12-19 | A Helm chart installs the server, the Git role, a Station and the migrations, with network policies and no secret as a value. |
| 2026-12-19 | The Git transport answers at the address of the Organization and the repository, and a repository has an operation that sets its visibility. |
| 2026-12-19 | The Station's masker hides a secret in multi-line, base64, hex and percent forms, and a Flight can be started by hand, read and listed. |
| 2026-12-19 | A request that carries an API token is served on the routes whose contract says they accept one; the kernel makes, checks and revokes tokens. No operation makes a token yet. |
| 2026-12-19 | Role servers, replicas and join codes have a service in the kernel and routes that register a server, issue a code and confirm each replica by the fingerprint of its key. |
| 2026-12-19 | A Station secret resolver is on the main branch, with typed failure causes that carry no text from the store. |
| 2026-12-19 | The Station's Git client binds a credential to one host and path prefix, applies an address policy and checks the Git minimum version. |
| 2026-12-18 | API tokens can be made, checked and revoked in the kernel. No route accepts one yet. |
| 2026-12-18 | The server's start-up checks no longer depend on the application's statement timeout, and a steady stream of writers cannot keep an Organization's deletion waiting. |
| 2026-12-15 | A Station claims, runs and finishes work in one loop. |
<!-- /status:changes -->

## Now

<!-- status:now -->
| Area | Status | What it provides |
|---|---|---|
| [Organizations and isolation](concepts/tenancy.md) | Built | Organizations isolated by a row-level policy, with a lifecycle and deletion. |
| [Data layer](concepts/data-layer.md) | Built | Bounded connections and transactions, four logins, checked migrations, generated queries. |
| [Expression language](concepts/expressions.md) | Built | One expression language, checked on save and metered when run. |
| [Job queue](concepts/job-queue.md) | Built | Background work in the database, fair between Organizations. |
| [Encryption at rest](concepts/encryption-at-rest.md) | Building | Secrets and customer content sealed under a key of each Organization. |
| [Data classification](concepts/data-classification.md) | Built | Every column declares its class; the build refuses a protected value in the clear. |
| [API](concepts/api.md) | Built | One contract, one error shape, idempotency and the ledger entry in the effect's transaction. |
| [Web application](concepts/web-app.md) | Built | The frame, the generated client, the home page, the repository and pipeline lists, a repository's code, branches and commits, a pipeline's runway and runs, a run's steps, logs and artifacts, key pages, lessons, and design rules the build enforces; the Project pages wait for server operations. |
| [Entry ledger](concepts/ledger.md) | Built | One entry for each change, written with it and insert only. |
| [Audit trail](concepts/audit-trail.md) | Built | An Organization reads its own entries, and the operator the installation's, and every read is itself recorded. |
| [Trail pages](concepts/trail-pages.md) | Built | The browser pages that search a trail by one filter and a window, newest first, and say why a search was not answered. |
| [Blob storage](concepts/blob.md) | Built | The bytes of each Organization, sealed, under its own prefix, kept for the time its policy says and gone with it. |
| [Operator access](concepts/operator-access.md) | Built | The installation's operators sign in with passkeys, starting from a one-time code the host prints. |
| [Organizations and their people](concepts/organization-people.md) | Built | An operator creates an Organization and invites its first Owner; people sign in to it with passkeys as members with roles. |
| [Modules](concepts/modules.md) | Built | One manifest for what a feature adds, checked at start, and a unit of work that refuses a change with no entry. |
| [Projects](concepts/projects.md) | Built | The folders of an Organization, nested, moved with their old paths still leading to them, frozen when archived, and the one place each resource of a module lives. |
| [API explorer](concepts/api-explorer.md) | Built | Every operation of the served contract, each at its own address, and a form that sends it with the browser's session. |
| [Inventory](concepts/next/inventory.md) | Building | Products, Project facts, stars, identifier schemes, custom fields, level names and a searchable, paged list of Projects. |
| [Stations](concepts/next/stations.md) | Building | Join with a code, signed requests, leases with fencing, running a Flight's steps in a container or a Kubernetes pod, mirror pushes, an image and a Helm chart. |
| [Storage placement](concepts/next/storage-placement.md) | Building | Stored bytes behind one interface; per-kind placement planned. |
| [Records](concepts/next/records.md) | Building | The ledger of each Organization and the software graph's write path; reads of what depends on what planned. |
| [Identity and access](concepts/next/identity-and-access.md) | Building | Passkeys, SSH and deploy keys, API tokens, service accounts and Station identity under one permission check. |
| [Pipelines](concepts/next/pipelines.md) | Building | Pipeline records, a checked pipeline file, Flights started by a push or by hand, steps run by a Station, secret grants and ref rules. |
| [Git hosting](concepts/next/git-hosting.md) | Building | Repository records, visibility, trash and restore, clone, fetch and push over HTTPS and SSH, deploy keys, push mirrors and reads of refs, commits, files, comparisons and blame. |
| [Device management](concepts/next/devices.md) | Building | Device records and role-server records; enrollment, profiles and compliance planned. |
| [Vault and secrets](concepts/next/vault.md) | Building | Station-side secret resolution from store files, a secret manager and Kubernetes Secrets under a ceiling, a masker for multi-line, base64, hex and percent forms, grants of references to pipelines, and vault entries; bindings and the platform store planned. |
| [Registry and packages](concepts/next/registry.md) | Building | A first slice of the container registry is built: push and pull of images and Helm charts with standard clients, inside one Organization, signed in with an access token, with rights held in the whole Organization. Not built: the other package formats, the bearer token flow, referrers, anonymous pull, retention, scanning and taking in outside images. |
| [Delivery](concepts/next/delivery.md) | Building | Tiers, environments with protection settings, windows, freezes and the admission check, through the API and the command line. |
| [Feature toggles](architecture/toggles/index.md) | Building | Toggles of a Project, their state per environment (kept in the clear, not sealed) checked by the evaluator, production-like changes as decisions, and an evaluate operation. |
| [Install and operations](concepts/next/operations.md) | Building | A Helm chart with network policies, a migrate job, readiness with draining, a Station image and chart on the Kubernetes executor, and backup of the database, blob store and Git repositories with a restore drill; upgrade and offline bundles planned. |
| [Command line, MCP server and skills](concepts/next/interfaces.md) | Building | The launchway command and a tools endpoint, both made from the served contract and held to the same permission check; skills, streams and file transfer planned. |
<!-- /status:now -->

## The next four weeks

<!-- status:fourweeks -->
| Area | Scope | State |
|---|---|---|
| 1. Pipelines end to end | A Station connected through a Stations page in the web app, a Flight started by a push, step logs a person can read while a step runs, and artifacts. Then Launchway builds itself with its own pipeline. | Building. A push to a hosted repository starts a Flight of the pipelines whose file lists a push. A Station reads the pipeline file at that commit, plans the Flight, runs each step in a container or a Kubernetes pod, resolves the step's secrets on the Station, hides them in the output and reports how each step ended. An administrator grants a secret to a pipeline, and it is given only on the default branch or on the refs the pipeline names. The Station ships as an image with a Helm chart, and the Stations page of the web app lists pools and Stations, revokes a Station and issues a join code with the commands that use it. A step's log reaches the server every two seconds and is read through the API while the step runs, and a step's artifacts are stored, listed and downloaded. Not built: pages that show logs and artifacts, and Launchway building itself. See [Pipelines](concepts/next/pipelines.md), [Stations](concepts/next/stations.md) and [Pipeline execution](architecture/pipelines/execution.md). |
| 2. Web pages on real data | A pipeline's file editor; Projects with their inventory. | Building. The home page, the lists of repositories and pipelines, a repository's page (files, file text, branches, tags and commits), a pipeline's page (its runway drawn from its file, the file, recent runs and a button to start a run), a run's page (its steps, each step's log read in pieces and followed while it runs, and its artifacts) and the pages for SSH and deploy keys read the server. The server already answers what the Project pages need (Products and their facts). The pipeline file cannot be changed from the page until an operation writes a file, and the pages of one Project still show sample data in development builds only, and a production build leaves them out. See [Web application](concepts/web-app.md) and [Inventory](concepts/next/inventory.md). |
| 3. Git hosting | Pull requests with reviews and merge, protected branches and tags, and push mirrors to outside hosts. | Building. Clone, fetch and push work over HTTPS and SSH, with person keys, deploy keys and tokens. Push mirrors are built: a Station copies a repository to an outside host over HTTPS after every push, with retries, and the server never holds the credential. Rules for branches and tags are built: a rule of a repository or of the Organization forbids deleting, forcing, pushing directly to or creating the refs its pattern covers, with a list of who may bypass it and why, and every push over HTTPS and SSH is judged before it is applied. Pull requests are built as far as opening, reading, listing, editing, closing and reopening, with a revision for each push and the files and diffs of a pull request. Not built: reviews, approvals, comments, merge, a readiness gate, a merge queue, reviewers, assignees and labels, a close reason, forks, mergeability, notifications and linked checks; a merge the server makes, pull mirrors and mirrors over SSH. Importing a repository from another host is built in the command line (`launchway git import`, Linux only); it is not built on the API, the MCP server or the skills. See [Git hosting](concepts/next/git-hosting.md) and [Git hosting design](architecture/git/index.md). |
| 4. No single point of failure | Several Stations in a pool, with work handed over when one stops; Stations on other machines and in clouds; more than one Git server; several API servers. Each is proven by a test that stops one. | Building. Leases with fencing give a stopped Station's work to another, the Station runs in a Kubernetes pod or on a machine with a container engine, the Git server is a role with its own record and registration, and the chart installs readiness with draining. Not built: handing work back the moment a Station disconnects, a pool of Git servers that share repositories, and the tests that stop one part of each kind and watch the rest carry on. See [Scale](architecture/scale.md) and [Server roles](architecture/server-roles.md). |
| 5. The same operations everywhere | Each operation in the command line, the API, the tools endpoint for agents and the pages, including a way for the command line to act as a signed-in person for decisions. | Building. The `launchway` command and the tools endpoint are made from the served contract and held to the same permission check, so a new operation, such as environments, Products or repository reads, appears in both. A decision is never a tool. Not built: a command-line sign-in that lets a person make a decision, making a token by an operation, streams that follow, skills and the standard-input server. See [Using the command line](guide/command-line.md) and [Tools endpoint](reference/mcp.md). |
| 6. Vault, registry and outside sign-in | Vault entries and bindings; the registry's first push and pull, after its three kernel seams; sign-in through an outside identity provider (OpenID Connect) with group-to-role mapping. | Planned. Today a pipeline names a secret reference that a Station resolves from its own files or Kubernetes Secrets, and an administrator grants references to pipelines. The registry has a written design with invariants and nothing of it is built. Sign-in is by passkey; members can also sign in through an outside identity provider, and mapping its groups to roles is not built. See [Vault and secrets](concepts/next/vault.md), [Registry and packages](concepts/next/registry.md) and [Identity and access](concepts/next/identity-and-access.md). |
| Delivery | Environments, tiers, freezes and the admission check are built; Launches follow the pipeline work above. | Continuing. Environments in promotion order, tiers, protection, windows, freezes and the check of whether a launch may go are built. Launches, Clearances, promotion and rollback are not. See [Delivery](concepts/next/delivery.md). |
| Device management | Device records and the role-server foundation; desktop agent enrollment on Linux, macOS and Windows laptops. | Continuing. The device records and the role-server records (servers, replicas and join codes, with a service and the routes that enroll a replica) are built; the rest is planned. See [Device management](concepts/next/devices.md), [Devices design](architecture/devices/index.md) and [Server roles and placement](architecture/server-roles.md). |
| Kernel | Fixes as the work above needs them. | Continuing. The module interface is on `main`; see [Modules](concepts/modules.md). |
<!-- /status:fourweeks -->

The [feature ledger](reference/feature-ledger.md) lists these capabilities row by row, with their status. The questions that were open are decided on 2026-12-13 and recorded on [decisions](open-decisions.md).

## The order of the work

<!-- The order is a plan, not a promise of dates. Each item moves to Now when it is on the main branch and covered by the checks. -->

| When | What | Why it comes here |
|---|---|---|
| **Now** | Pipelines end to end: a push starts a Flight, a Station runs its steps, and secrets stay on the Station. Git hosting over HTTPS and SSH with push mirrors. Environments, freezes (recorded, not enforced yet) and the inventory of Projects. | These are on the main branch and covered by the checks. A developer or an agent can already create a repository, push to it, and see a Station run the steps of a pipeline, through the API, the command line or the tools endpoint. |
| **Next** | The web pages on real data, pull requests, removing every single point of failure, and then vault entries, the registry's first push and pull, and sign-in through an outside identity provider. | A person should connect a Station, push, and watch the result in the browser, and no one machine should stop the work. Launchway then builds itself with its own pipeline. |
| **After** | Launches and rollback, packages and the rest of the registry, the software graph's reads, device management for people's phones and laptops, AI help, compliance evidence and delivery to several clouds. | These build on pipelines and records that run end to end. |

Of the last two rows, only the device records, the environments and the registry's written design exist today. Later work appears in the tables above when it is scheduled.

Related pages that state what is fixed about who controls a pipeline: [your pipeline is yours](concepts/your-pipeline-is-yours.md) and [protected pipeline definitions](concepts/protected-pipeline-definitions.md).

**Up:** [Launchway](index.md)  
**Down:** [Concepts](concepts/index.md) · [Decisions](open-decisions.md)
