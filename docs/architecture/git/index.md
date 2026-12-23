---
title: "Git hosting"
level: architecture
status: next
question: "How are repositories stored, and how does a push become committed refs under one set of rules for every writer?"
---

# Git hosting

**In short.** Repositories will be stored as immutable packs in blob storage, with refs and the pack manifest as rows in the database, so any server can take any push. A push will be received into quarantine, judged against every rule in one call, stored and verified, then committed with its ledger entry before it is acknowledged. Protection, signatures, size and path rules and the secret scan will all run on that one path, for people and machines alike.

::: warning Planned
The repository record and the record of the Git servers that hold repositories exist on main: create, find by name or old name, rename, visibility, default branch, archive, trash, restore, purge, list and search, served by the API and erased with its Organization. The transport core of a Git server is built too, in `modules/git/role`: repositories on disk under the ids of their Organization and their own, smart HTTP for clone, fetch and push (protocol version 2 for fetch; a push uses the version 0 framing), the callbacks it asks before and tells after, and the safe way it runs Git, with a configuration it writes itself and does not trust a repository's own (see [Git server transport](transport.md)). The transport core is not served by the running server: nothing starts it, and no record names a directory on disk. Built beside it is the disk lifecycle of a repository on a platform Git server, when the server runs the transport. The record commits first, and in the same unit a job (`git.disk_sync`) is queued that makes the repository on disk or, for a purge, removes it. The job is safe to repeat and to stop at any step. A removal reads the record again, in the unit that removes, and removes nothing when a record exists in any state, the trash included; it records a refusal instead, so safety does not rest on ids never being reused. A job that makes a repository whose record is gone meanwhile queues a removal of its own. A restore from the trash needs no disk work, since a trashed repository keeps its directory.

**A repository needs a disk on the platform's Git server.** A server that runs the Git module with no disk (no transport) refuses to create a repository on the platform's own Git server. Records without directories exist only for a Git server the customer runs, which holds its own repositories. So a record on the platform's server always has a directory or a queued job that makes it, in the same unit that made the record.

**Removed repositories are kept, not erased.** A removal moves the directory to `.removed/<day>/<repository id>-<random>` in the storage root, where `<day>` is the date of the removal in UTC, flushes the directories to disk, and stops. The directory is whole there for the retention (`-git-removed-retention`, seven days by default and at least one day). To recover one, an operator moves the directory back to `repositories/<organization id>/<last two characters of the id>/<repository id>.git` and the repository is served again. A day's directory is erased only when the whole day, the retention and one more day (the clock margin below) have passed, so an entry is kept between the retention plus one day and the retention plus two. The sweep reads the few day directories and, inside one, no more than a call may erase (1,024 names), so a large `.removed` never makes a job slow; the disk jobs that make more removals run it a few entries at a time, and it runs once when the server starts. The deletion of an Organization is the exception: it erases the Organization's directories at once, in bounded steps before its rows, and looks once more afterward, because a deleted Organization holds nothing (LIFE-22); a directory that a cut-short erasure left is under `.erasing`, which is emptied when the server starts.

**A wrong clock cannot erase early.** What is erased depends on the clock, so the storage does not trust the clock alone. It keeps a high-water mark in `.highwater` in the storage root, the latest time it trusted, written whole beside the old file, flushed, renamed over it and the directory flushed. The rules, in plain words:

- A removal is dated with the later of the clock and the mark, so a clock set back never dates a repository as older.
- Inside one running server the mark moves forward by no more than the time the server itself has counted since it started (plus five minutes), so a clock that is stepped forward again and again cannot carry the mark with it. Only a restart can move it further, and a restart goes through the checks below.
- A sweep erases nothing, logs a warning and leaves the server running when the clock is more than five minutes behind the mark, when a removal is dated after the clock, or when the clock is more than a day ahead of the mark.
- When the mark file is missing and `.removed` holds removals, the root was restored or the file was lost: the mark is set to the end of the newest removal's day and the sweep refuses. When the mark file is not a time, the server still starts and the sweep refuses in the same way. A root with nothing under `.removed` has nothing to erase early, so there a missing mark is set from the clock.
- The operator ends a refusal with `-git-removed-trust-clock=YYYY-MM-DD`, naming today's date in UTC. It sets the mark to the clock, and it works only on that day: on any other day it is ignored and the start logs a warning, so a setting left in a manifest does not trust the clock for good.
- A day of removals is erased only after the whole day, the retention and one more day have passed, so a clock that is wrong by less than a day, which none of these checks can see, still erases nothing before its retention is over.

Refusing to erase is always safe, because the directories stay. **After restoring a volume**, start the server, read the warning, check the machine's clock against a trusted source, and restart with `-git-removed-trust-clock` set to that day's date; remove the setting afterward. What it does not cover: a restored volume whose removals are all older than the retention is erased by the first sweep after the operator confirms the clock, as it should be.

**Durability.** A repository acknowledged as made has its files, its directory and every directory above it flushed to disk before the job ends, and a repeated job flushes again, so a completed job survives a power cut.

**One process per storage root, on a local volume.** The storage root directory itself is locked exclusively, not a file in it that could be deleted and made again; a second server on the same volume refuses to start with an error that names the lock. A deployment must therefore not run two Git server pods on one volume: use the Recreate strategy, or one volume for each replica. The root needs a local or block volume. A network or user-space file system (NFS, SMB, FUSE, 9p, Ceph, AFS and Lustre) cannot hold the lock reliably, and the server refuses to start with the root on one when it can tell.

**Which disk is this.** The database cannot see a volume that was swapped for an empty one, restored from an old copy or mounted wrong, so each Git root and the database each hold half of one proof. The root holds a marker file, `.storage-id` (the id, the kind `git`, the holder, the time it was made and a format version), written once with the file and its directory flushed and never rewritten except by the operator's adopt. The database holds the same id in `kernel.storage_roots`, one row for each holder of a kind (a handful of rows in all), with a flag that data has been put on the root. A holder is the identity under which a server keeps its disk: the flag `-git-holder` names it, and it defaults to `platform`. Servers that share one volume share the holder; a server with a root of its own gives it another, and a second root claimed for a holder that already has one is refused.

At start the server compares the two. **The first start of a new installation, with no repository listed, is the only trusted claim.** On it both halves are made: the marker first, then the row, so a row always has a marker behind it. A claim is refused when another holder of the kind already has a row (a new holder goes only through the adopt), and when the database lists any repository for this server that the root does not hold (see the presence check below). A marker with no row on an empty root is taken as the root's (a crash between the two) on the same condition; on a root that holds repositories it is refused (the database was restored from before the claim). A row with no marker, a marker of another id, kind or holder, or a root that holds no repository while the row says data was put on it, is refused with the reason, and the server does not start. The flag is set after the first repository is put on the root, so a root that is new is never a fault, and a root whose repositories were all deleted on purpose is refused until the operator says so; a start that finds data on a root whose row says none sets the flag. The check for an occupied root looks for one repository directory and stops, so it never walks a million.

**The presence check.** The marker and the row prove which disk this is; they do not prove the disk holds what the database lists. So at every start, and before every claim, the server checks that every repository the database lists on the platform's Git server is on the root as a directory that is a repository the server made. The records are behind the wall, so the check walks the Organizations of the cell in the order they were made (a hundred at a time, listed without a trail entry), and each one's repositories in id order, a thousand a transaction, each transaction that Organization's own and read-only, looking for each directory outside the transaction. The walk looks only for repositories whose records stood for more than an hour before it began, and only in Organizations made before that: a record made later, or in the hour before (its directory may still wait for the job that makes it, which runs only after the check), is left to its own job, so a repository made while the check runs cannot fail it. While the storage is not verified the API refuses to make a repository on the platform's server (503, "Storage not verified"), so no record is made without a directory behind it. A repository lost within an hour of being made is therefore not caught by this check. It keeps one page of ids in memory and logs where it is every ten seconds (Organizations, repositories, missing, the Organization it is at), and at the end the result, the first five missing repositories by Organization and id, and the time it took. The cost is one lookup of a directory for each repository and one short transaction for each thousand: for a million repositories a thousand transactions and a million lookups, minutes on a warm disk and not hours; no measurement of that size has been made yet, only of the walk's rules on small installations. While it runs, and for good if it fails, the Git transport answers every request with 503 and "Storage not verified" and reads nothing from the root; the Git module is given the disk only after the check passes, so no job of the module can make a missing repository's directory and make the check pass. A failed check keeps the transport at 503 until an operator has looked and the server is started again; one that runs past `-git-verify-budget` (default 30 minutes) is a failure, never a pass on part of the list: a cut walk is refused whatever it had found. A claim needs the walk to finish within the budget and find nothing missing, and the walk is made before the short transaction that makes the claim, never inside it; an installation with so many repositories that it cannot is claimed through the adopt. The walk is batched, ordered and holds no state worth keeping across a restart (a restart begins again, and the log says how far a cut run got); a persisted place to resume from, and a sampled check in the background in place of a full one at the start, are not built.

**What this does not protect.** An older snapshot of the right disk, with the same marker and without the newer pushes, passes: the marker says which disk, not how recent it is, and the check looks for directories, not for the refs inside them. It is not detected until the ref ledger exists to compare with the refs on disk (planned: at each start, compare the database's ref ledger with the refs on disk).


The operator ends a refusal with `server storage-adopt -owner-database-url-file file -owner-login name -git-root dir (-trust-root | -trust-database) [-root-is-empty] [-i-have-verified reason]`. The direction is always named and never guessed: `-trust-root` writes the root's id into the database, `-trust-database` writes the database's id into the root's marker. It refuses unless `-i-have-verified` gives a reason whenever the ids differ or a marker or a record is missing and either side holds data, and whenever the mark that data was put on the root would be cleared, `-root-is-empty` included; the reason is printed with the ids. A holder that has no root yet is made by `-trust-root` over its own root. It runs as the database's owner login, and the database enforces that: a trigger on `kernel.storage_roots` refuses a change of a record's id, kind or holder, of the time of an adopt, or taking the in-use mark back, and refuses a delete, from any login but the owner, so whoever could run the server's code cannot tell it that another disk is the right one. The application login can only make the row at a first start and mark the root in use. The command holds the root's lock, so it cannot run while a server runs on the root, and it prints the ids before and after. **After restoring the database or the volume, run it in the direction of the side that is right.** Not built yet: a record of the adopt, with the reason, on the installation's trail (the command prints both ids and the reason), and the same check for the blob store, which would use the same table with the kind `blob:<placement>` and a marker at the placement's root.

**Which server runs the work.** The servers share one job queue and only the Git role has the disk and a Git to read it. The kinds that touch a repository (`git.disk_sync`, `git.reconcile`, `git.maintain`, the reads of a pull request's history and the settling of a commit) say so (`NeedsRepositories`), and only a server whose disk is verified claims them. With no Git role running they wait, with all their attempts, and the log says so ([What a server has](../jobs/fairness.md#what-a-server-has)).

**Deleting and purging from a server without the disk.** Any server may carry on the deletion of an Organization (`tenancy.sweep`) or be asked to purge a repository. A purge records the job that removes the directory, which waits for the Git role. The deletion prefers the Git role while it is alive. On another server the module erases nothing while any repository was ever put on a platform root, or the Organization still has a repository recorded on the platform's Git server: the deletion fails that run with the reason (`ErrDiskElsewhere`, in the log once a minute), the records stay, and it goes on by itself when the Git role runs. So an Organization is reported deleted only after its directories left the disk.

**Directories no record names.** After every start's check the Git role lists the disk and compares it with the records, beside the traffic. What it finds it looks at again after a minute, because the removal of a repository that was purged while the Git role was away runs only once the role is back. A directory of a deleted or unknown Organization, or of a live one with no record of the repository, is reported as a warning with a count and the first twenty (`repositories are on the Git disk that no record names`). It is never removed by itself: it may be left over from an earlier build, or belong to a record a restored database lost. `gitReconcileDisk` reports the same for one live Organization.

**Reconciling.** `gitReconcileDisk` (permission `git.admin`) starts a pass for one Organization, a page of records a job, that queues the making of every repository on the platform's Git server that has a record and no directory, and reports in the ledger how many directories have no record and the first ids. It never removes anything. Nothing starts it on a schedule: the kernel has no schedule a module can bind for each Organization, so an operator calls it for the Organizations that need it. **A job that fails ten times** gives up in the open: an entry in the ledger (`git.disk_job_gave_up`) and a line in the log, and the directory is left as it is. A creation that gave up queues the reconciler for the Organization, an hour later and once however many gave up, which makes what is still missing; a removal that gave up is not looked for again. Alerting counts the ledger entries `git.disk_job_gave_up` and `git.disk_removal_refused` (the kernel gives a module no counters yet). A give-up does not make the server not ready, since a failing health check removes the whole server from service, which a stuck repository must not. A repository made while the transport was off has no directory until the reconciler runs. Everything else on this page is the planned specification that the Git hosting module is written against: no role connection, ref ledger, pack storage or push rules exist, and a name in a code span outside the built parts is a planned spelling.
:::

**Up:** [Git hosting](../../concepts/next/git-hosting.md) · [Architecture](../index.md)  
**Down:** [Git server transport](transport.md) · [Pull requests and review](review.md) · [Git access and integration](access.md) · [Using Git hosting](../../guide/git-hosting.md)

## Problem and scope

The platform hosts Git repositories as a built-in choice, and connects to outside Git hosts as an equal choice (see [connecting outside hosts](access.md#connecting-outside-hosts)). A hosted repository must take any push on any server, with no shared disk and no manual failover, at the largest size class: tens of thousands of repositories in one Organization and many pushes a second. Every writer, whether a person, a token, a pipeline, an agent or the server itself merging a pull request, must be judged by the same rules.

In scope: repositories and their lifecycle, storage, the push path, ref rules, branch and tag protection, signed commits and forks. Pull requests and review are on [Pull requests and review](review.md). Transport, credentials, webhooks, mirrors, outside hosts, large files, browsing, search, import and the compatibility question are on [Git access and integration](access.md).

| Who | What they get |
|---|---|
| One developer | Create a repository, push over HTTPS or SSH, and the default branch is already protected against force push and deletion; no rules to write. |
| An enterprise | Organization-wide rules with an evaluate-only mode, bypass lists that are recorded, signed-commit requirements, push size and path rules, secret refusal at push, and audit of reads as well as writes. |

### Defects designed out

Six defects that Git hosts have shown are designed out. Each becomes an invariant with a test.

| Defect | Design |
|---|---|
| Force push is accepted although the code says it is refused. | Refused on every branch by default (GIT-2). |
| The default branch can be deleted by a push. | Never deletable by a push (GIT-3). |
| Deploy and pipeline tokens bypass branch protection and the verified-only rule. | One judge for every writer (GIT-6). |
| The repository settings help names the wrong owners file. | One owners file name, and help generated from the code (GIT-23 on [review](review.md#invariants)). |
| A push of several refs without the atomic option can commit some refs and not others. | Every push is one transaction (GIT-1). |
| With sign-in off, every Git caller becomes the server. | No such mode exists (GIT-7). |

## Invariants

| Id | Property | Will be held by | Test that must fail it | Status |
|---|---|---|---|---|
| GIT-1 | A push is acknowledged only after every ref update in it commits in one database transaction; either all of its refs move or none does, whether or not the client asked for an atomic push. | The ref ledger commits all updates of a push together. | A two-ref push where the second update loses a race moves neither ref. | Planned |
| GIT-2 | A non-fast-forward update of a branch is refused unless a rule for that branch pattern allows it; the allowance and every use of it are recorded. | Ancestry check in the policy stage. | A force push to any unprotected branch is refused. | Building |
| GIT-3 | No push deletes the repository's default branch. | The one judge of a push compares each deleted ref with the default branch of the record, for everybody; Git's receive holds the branch `HEAD` names. | `TestNobodyDeletesTheDefaultBranch` | Building |
| GIT-4 | A push may write any name under `refs/` except the server's own, `refs/launchway/`, which the server alone writes (the merge a pull request run checks lives there) and which no push, delete, commit through the API or import writes. So a mirror push brings the review refs of another host. Names outside `refs/heads/` and `refs/tags/` start no pipeline and are never a secret ref; they take the write permission of the repository. An agent writes branches, tags and notes only. | The server's namespace is hidden from `receive-pack`; an atomic push that names it is refused whole; the judge refuses an agent the rest. | Push `refs/pull/1/head` (taken), `refs/launchway/x` (refused), and as an agent `refs/custom/x` (refused). | Built |
| GIT-5 | A tag cannot be moved or deleted unless a tag rule allows it. | Policy for tags. | Move an existing tag by push. | Building |
| GIT-6 | Every writer is judged by the same policy: people, tokens of every kind, deploy keys, pipelines, agents, and moves the server makes (merge, auto-merge, merge queue, web edits, suggestion apply, branch update). No credential kind skips a rule. | One `judge` function called by the push path and by every server-made move. | A pipeline credential pushes to a protected branch; a web edit lands an unsigned commit on a verified-only branch. | Planned |
| GIT-7 | There is no configuration in which Git requests are served without authentication as a privileged actor. A request with no credential is anonymous and reads only public repositories. | The authenticator has no "off" branch. | Start the server with every sign-in setting off; a push is refused. | Planned |
| GIT-8 | A ref update compares and swaps against the pusher's old value. A push that lost a race changes nothing and says so. | Ledger statement with the expected old value. | Two concurrent pushes to one branch: one wins, one is told. | Planned |
| GIT-9 | A pack is stored in object storage and verified by its digest before any ref that needs it commits. No server's disk is the only copy of anything. | Pack upload before the ref transaction. | Kill a server after acknowledgement; another server serves the commit. | Planned |
| GIT-10 | Every Git table, including signing keys, notices, releases, pull-request checks and the ref ledger, is walled per Organization. | `kernel.wall` on every table. | The wall suite over every table of the module. | Building |
| GIT-11 | After a rename or transfer, the old address keeps working for clone, fetch, push, the web and the API, with a notice, and no other repository may take it, until someone who may rename the repository releases it or it ends after the days the installation sets. | Alias rows. | Clone the old address after a rename. | Building |
| GIT-12 | A push that adds a detected secret is refused, naming the file and line, unless a person with the right bypasses it with a recorded reason. | Secret scan of new objects in quarantine. | Push a known token pattern. | Planned |
| GIT-13 | An archived repository and a pull mirror refuse every push. | Policy stage. | Push to each. | Planned |
| GIT-51 | Moving or making the default branch by a push or a commit through the API, making a name that stands in its place, and naming another branch as the default one, needs `git.push_default` besides `git.push`, unless an Owner opened the default branch of that repository. A bypass of a rule does not give the right. A right that cannot be read refuses the push. The right is asked for again while a push lasts. | The one judge of a push (`heldFrom`), over HTTPS, over SSH and through the API; `mayNameDefault`. | `TestTheDefaultBranchAsksForARightOfItsOwn`, `TestARightToTheDefaultBranchThatCannotBeReadRefusesThePush`, `TestTheDefaultBranchIsHeldOverSSH`, `TestANameBesideTheDefaultBranchAsksForItsRight`, `TestAPushThatIsHeldBackIsJudgedByWhatIsTrueWhenItEnds` | Building |
| GIT-14 | When rules cannot be read, the push is refused. | Fail closed. | Make the rule read fail. | Building |

## Components

| Component | Planned path | Responsibility |
|---|---|---|
| Git module | `modules/git` | Repositories, refs, packs, rules, the push path, housekeeping. |
| Transport | `modules/git/role` (built: smart HTTP, protocol version 2 for fetch, storage on disk; see [Git server transport](transport.md)); the SSH server in `modules/git/gitssh` is built for clone, fetch and push, see [Git access](access.md#ssh) | Smart HTTP and the SSH server; protocol version 2. |
| Policy | `modules/git/policy` | The one `judge` for every writer. |
| Storage | `modules/git/storage` | Packs in blob storage, refs in a database ledger, a disposable cache per server. |
| Pull requests | `modules/git/pulls` | See [Pull requests and review](review.md). |

```mermaid
%% alt: A push passes connect, authenticate, authorize, policy, pack storage and one ref transaction, then the after-commit work.
flowchart LR
  C["connect: HTTPS or SSH"]
  A["authenticate"]
  Z["authorize: role, archive, mirror"]
  P["policy: judge"]
  S["store pack, verified"]
  R["commit refs, one transaction"]
  AF["after commit: ledger, hooks, Flights"]
  C -- "credential" --> A
  A -- "principal" --> Z
  Z -- "allowed to write" --> P
  P -- "every ref update allowed" --> S
  S -- "pack live" --> R
  R -- "acknowledged" --> AF
```

*Figure: a push is acknowledged only after its single ref transaction commits, and the policy stage judges every writer with one function.*

## Mechanism

### Repositories

A repository belongs to an Organization and sits in a Project, which is a folder of repositories. It has a name, a description, topics, an avatar, a website, a visibility (private, internal or public), a default branch, and a template flag. A repository can be created empty, from a template, or with a first README; renamed and transferred with old addresses kept (GIT-11); archived; and deleted to a trash with a visible retention, from which it can be restored (under a new name if needed) or purged after typing its path. The overview shows the README, languages, contributors, activity, latest Flight, open pull requests, releases, tests, findings and Launches. People can star and watch a repository. Limits on repository count and size are visible settings per Organization, with no size cap as a code constant.

Built so far is the record, with the Git server that holds it, without its Project, description, topics, avatar, website, template flag, count limit or timed purge. A name is at most `MaxNameLength` characters (a setting, 100 by default and at most) of letters, digits, `.`, `_` and `-`, starting with a letter or digit; it cannot end in `.git` or `.lock`, hold `..`, or be one of the reserved words of the addresses or a Windows device name (`con`, `prn`, `aux`, `nul`, `com1` to `com9`, `lpt1` to `lpt9`). A name is unique among the live repositories of an Organization in any letter case, and is matched in any case. A default branch is a branch name Git itself accepts, up to `MaxBranchLength` bytes (a setting, 200 by default and at most), and never a full ref or an option. Every change is its own ledger entry in the transaction of the change (created, renamed, visibility changed, default branch changed, archived, taken out of the archive, trashed, restored, purged, old name released, old name ended), and every change, a restore and a purge included, carries the version read, so a change made from an old read is refused; `If-Match: *` skips that check.

**Visibility is its own operation.** A repository is made private, and creation accepts no other value. Changing a repository (`gitUpdateRepository`, permission `git.admin`) no longer touches its visibility. `gitSetRepositoryVisibility` sets it to private, internal or public, under its own permission, `git.visibility`, which owners hold, because it is the one change that can show a repository's code to people who were never given it. It takes the repository's version like any change and refuses `If-Match: *`, because a blind change is never made to who may read the code. A repository restored from the trash comes back private whatever it was before, and when it was not private the same unit records the change to private on the trail, so restoring (a power of `git.manage`) never shows a repository again. It does nothing when the value is already so, and records the change (`git.repository_visibility_changed`, with what it was and what it is). Not built: a rule that blocks making a repository public while a protected branch or a mark on a branch stands (that decision waits for branch rules), and a per-Organization setting that forbids public repositories.

After a rename the old name leads reads to the repository and is reserved for it: no other repository is made, renamed or restored at that name, so the address cannot be taken over to receive what was meant for the renamed repository. A change addressed by an old name is refused with the repository's current name, so a script never changes a repository it did not mean without seeing it. An old name ends only when someone who may rename the repository releases it, recorded on the repository, or after the days of the setting `OldNameDays` (never by default), recorded on the repository when another repository takes the name; a rename back to an old name leaves no old name behind. A restore whose name is taken is refused and asks for another name; a purge needs the exact name typed. The list, the search by name prefix and the trash each read one range of one index, page by page.

### Git servers

Git hosting is two servers. The main server keeps the records: repositories, their names and old names, the trash, rules, pull requests and the ledger. A Git server keeps the repository data: it runs Git, serves clone and push, and runs whatever reads the content. The Git server is a [role server](../server-roles.md): it meets the [role test](../server-roles.md#the-role-test) by facing the internet, holding code and carrying a load of long transfers. How it runs, is placed, joins and talks to the main server is on [Server roles and placement](../server-roles.md). The two servers are the same in every case; only who runs the Git server changes:

| Who runs the Git server | Where the code is |
|---|---|
| The platform, for a hosted customer | On the platform's side |
| The customer, beside a hosted main server | On the customer's side, inside their own network |
| The customer, who runs everything | On the customer's side, main server included |

The default installation runs one Git server in the same process as the main server, with no setup and with its own credentials ([single-process mode](../server-roles.md#single-process-mode)). Every repository names the Git server that holds it. An Organization has a default Git server, run by the platform and made with its first repository, so a person who starts out chooses nothing. A Git server the customer runs is registered by name and waits until it connects; a repository is refused on a Git server that is not ready, or not registered with the Organization, with the reason in words. There is no special case for either side in the record or the contract.

Built for the Git server is its transport core: it keeps repositories on disk by the ids of their Organization and of the repository, serves clone, fetch and push over smart HTTP, asks a callback whether each request may go on, and tells another after each push ([Git server transport](transport.md)). Planned for the Git server: it opens an outbound connection to the main server, as a Station does, under its own [identity](../server-roles.md#identity-of-a-role-server); each repository has one writer at a time on it; its data is replicated and backed up. It runs receive and upload for clone and push, the hooks and the protection checks, browsing, search and the indexing of the code graph. The main server runs no Git program. A Station is never a Git server: it stays stateless and is only ever a Git client.

### What a safe rollout gives, and what it does not

The Git server is one pod on one volume, so Git is down whenever that pod is: a restart, a rollout, a node that fails. The first step toward a Git hosting with no single point of failure (a separate plan, not built) does not change that, and does not make Git highly available. It makes the one pod less likely to be the cause of a long outage:

- **Given.** The program refuses to start, in words, when a file or directory it needs cannot be used by its own user, and its readiness fails on the same check while it runs; readiness and liveness are separate checks, and readiness includes the Git listener. The Git StatefulSet is `Parallel`, so a pod that crash-loops on the old revision is replaced by the fixed one without a hand. A PodDisruptionBudget keeps a node drain from evicting the one pod unplanned. A smoke test of the built images (`deploy/image-tests/smoke.sh`) runs before a rollout: start, health, readiness, a clone and a push.
- **Not given.** A second server to take the traffic when the first stops; a copy of any repository anywhere but the one volume; a failover; a push that survives the loss of its server. Each of those needs one writer at a time for each repository (a lease and a fence in the database), a replica that has each push before it is acknowledged, and a router that sends a request to a server that holds the repository. They are the later steps, in that order. Until then the protection of the data is the restore drill of [Install on Kubernetes](../../guide/install-on-kubernetes.md#rolling-out-safely), and the honest figure for an outage is the stop time of one pod plus the time to schedule a new one.

### Storage

Refs and the pack manifest are rows in a database ledger; packs are immutable objects in blob storage; each server keeps a disposable cache it rebuilds from the ledger. Any server can take any push (GIT-9). Housekeeping consolidates packs, collects retired ones after a grace period, verifies packs and runs a consistency check on a schedule, and evicts caches by least recent use. A store marker refuses to host on the wrong store. Reachability bitmaps, commit graphs and bundle addresses for large clones are part of the scale design. The design keeps SHA-256 object format support in view, so repositories can move to it when clients do.

### Import

An import brings a whole repository onto the platform's own disk from outside, for example the move from an earlier system. It is written by the server and not by a push, so that its branches, tags, pull request heads and notes arrive in one step with their checks. It is built as three steps, because a pack can be gigabytes and a unit of work is short. `ImportTarget` runs in a unit and names the live repository that receives it. `ImportToDisk` writes it with no transaction open. `RecordImport` runs in a second unit and records a `git.repository_imported` entry, and it refuses a proof in which any ref was left not compared.

The disk writes in a fixed order. The input is checked before anything is touched: at most a million refs, each name valid and under `refs/heads/`, `refs/tags/`, `refs/pull/`, `refs/imported/` or `refs/notes/`, no ref twice, each object id valid for the repository's hash, and a head that is one of the imported branches. The pack goes through Git's own indexer with its strict check, under a bound (8 GiB unless the caller sets one). Every ref's object is looked for, and a branch, a pull request head or a note ref must point at a commit. The refs are written in one Git transaction, the refs on disk are read back and compared with the refs given, and Git's full check of the repository runs. A mismatch or a failed check takes away only the refs the import wrote, each deleted under the id the import gave it, in one transaction, so a ref that someone else wrote or changed in the meantime is never deleted; the repository is as it was and the import can be tried again. The import holds the repository alone from its start to its end: it is refused, with nothing changed, while a push, a fetch or another import holds the repository, and a request that arrives during it is told to try again. HEAD is read back after it is set. When no head is given, the branch HEAD already names must be one of the branches imported. The record's default branch follows the head given. A failed pack leaves no pack file or temporary pack behind. Every command that writes is told to flush its files before it answers, because the imported data is in no other copy.

An import into a repository that already holds exactly the refs given only proves them again, which is what a retry after a crash needs. Other refs already there refuse the import and change nothing. The root is marked in use once an import has written.

Built: the disk operation, the module's three steps, and the proof record. Not built: the reader that takes packs and refs from the earlier system and drives these steps, a ledger of refs against which a later start compares the disk, and an import onto a Git server the customer runs.

**One repository from a person's machine.** `launchway git import <source-url> <name>` uses the person's own Git and the ordinary doors: it makes a mirror clone in a temporary folder, makes the repository, pushes every ref without forcing any, compares the refs of both sides by name and id, and sets the default branch. The source is read with what the person's Git already has; an address that carries a secret is refused, and the token of the session goes to Git in its environment, never in an argument or an address. Refs under `refs/launchway/` and files stored with Git LFS are not carried, and it says so; a ref the server refuses, as it does of an agent ([GIT-4](#invariants)), is named as missing. A run that stopped is finished by running it again; a repository that holds anything the source does not is left alone.

**Many repositories from a connected host (planned, not built).** An operation gives the fetch of each repository to a Station, which reaches private hosts and keeps the server from fetching addresses that strangers choose.
The Station pushes through the ordinary Git door, and each repository's refs are compared by name and id with the source's. The same mechanism serves pull mirrors.
The disk import above stays only if this uses it; otherwise it is removed with it.

### Push mirrors

A push mirror copies a repository to a place outside the platform, as the production system copies its repositories to another Git host. A mirror holds the address to push to (https or ssh, never a password or token), a reference to the credential (a store, a key and a field), the pool of Stations that pushes, and the ref prefixes to copy (branches, tags and notes unless the person gives others). A repository has at most 16 mirrors unless the installation sets less or more.

The server never holds the credential's value. The push is work for a Station: the server queues an item of kind `git.mirror_push` for the mirror's pool, a Station claims it, asks the server what to push (the repository's name, the address, the credential reference and the refs), reads the repository from the server, resolves the credential in its own stores, pushes with force and prune, and reports an outcome and a short result code. The server keeps the state, the schedule and the record: a mirror is `idle` (the target has what the repository has), `due` (it has not, and the push waits) or `queued` (a Station has the item). Every push the Git door records marks the repository's enabled mirrors out of date in the same transaction, and queues each one that may be pushed now, so a recorded push is a push every mirror hears of. A change that arrives while an item is out is not lost: the mirror is due again as soon as that item ends. A failed push, or an item the queue lost, keeps its result code and waits out a backoff that starts at 30 seconds, doubles with each failure in a row and stops at an hour; a job queues the next try when the time comes. A person may push now, which ignores the wait, or disable or remove the mirror, which takes back the item that is out. Each change is an entry in the ledger; none holds the credential reference's key.

An address is https, with a public host and no user part: a token written as the user would be kept in the record, shown by the API and written to the ledger, none of which may hold a credential. An ssh address and Git's short ssh form are refused, because a Station pushes over https only today, and so is a field of a credential (a Station sends a whole value of a store). The host must be public: a loopback, link-local, private, shared (100.64.0.0/10), reserved, multicast or unspecified address, an address written in another form than four decimal parts (hexadecimal, octal or one whole number), NAT64, IPv4-compatible and 6to4 addresses and IPv4 written in IPv6, a name with no dot, and names under `.svc`, `.cluster.local`, `.local`, `.internal` and `.localhost` are refused, and so is a host that starts with a dash. A mirror copies refs under `refs/heads/`, `refs/tags/` and `refs/notes/` or narrower prefixes, never `refs/` alone. Its `prune` setting is `off` by default; `on` makes a push take away the refs the source no longer has, but never on the mirror's first push, and a push that would take away every ref under a prefix is refused by the Station unless the mirror says `on_even_if_all`, which is recorded in its entries. A mirror whose repository goes to the trash is turned off, with an entry that says why, and a restore does not turn it on again. Making a mirror, and giving one another address, another credential or another pool, decides where the repository and a credential of a store go, and which Stations are given the credential: these are decisions that need a passkey of the last five minutes, and so is the choice of an address inside a network. A sign-in through an identity provider is not enough, because whoever runs the provider can sign in as a member: a member with no passkey adds one first. So are copying refs the mirror did not copy and starting a stopped mirror again: a token holds no passkey, and neither is its to do. Copying fewer refs asks for none. The entry of a change holds the address, the pool and the refs from before and the refs now (cut to 256 characters each, with whether they widened), and says whether another credential was named. Mirrors made before this rule were not held to it, so an administrator should review the existing push mirrors once after the upgrade. A change names the address and the credential together, so no credential stays named for a place it was not named for. Stopping a mirror and changing how it copies need none, so nobody is kept from stopping one. A change of the address, the credential, the pool or the refs while a push is out takes that push back and queues another for the new settings. A mirror may have an interval (60 seconds to 30 days) that pushes it again that long after its last push whether or not anything was pushed to the repository; it has one schedule, a due time and the one job that names it, set again when a push ends well. Every change of a mirror takes its locks in one order, the settings row before the state, and a push takes them in the same order, so a push and a change of one mirror never wait for each other.

The Station's side is `station/mirror`, started with `station run --mirror-git PATH --mirror-work-dir DIR`. It asks the server what to push, reads the repository from the address the server names (the installation's own Git transport, with the read credential the server made for this push: one repository, read only, good while the Station holds the item, see [Read credentials of an item](../access/stations.md#read-credentials-of-an-item)), and pushes to the mirror's address with force, reporting an outcome and one of a few codes: `pushed`, `no_source`, `credential_refused`, `unsupported_address`, `address_refused`, `unresolved`, `source_empty`, `would_delete_all`, `read_failed` and `push_failed`. No text of Git or of the target is sent to the server; the Station logs it, with the credential masked and every address redacted. Each credential goes only to its own address. A read that gives no ref under the prefixes pushes nothing (`source_empty`), so a new empty repository can never empty a place that already has branches and tags. A push takes away refs only when the server says to (`prune`, never on the first push), and one that would take away every ref the target has under a prefix is refused (`would_delete_all`) unless the mirror says so.

The Station checks the address of the mirror itself, as the server's check cannot see what a name resolves to: the host is resolved, every address it gives must be public (no loopback, private, link-local including 169.254.169.254, shared 100.64.0.0/10, 0.0.0.0/8, multicast, NAT64, IPv4-mapped or IPv4-compatible address), and git is made to connect to the addresses that were checked and to no other (`http.curloptResolve`), so a name that answers differently a moment later cannot lead the push elsewhere. An operator may name hosts that are let through although they are not public (`--mirror-allow-host`), such as an in-house Git host; the list is empty by default. A Station that was stopped in the middle of a copy removes what it left in its scratch directory when it starts.

Built: the records and the API, command line and MCP operations to make, list, read, change, push now and remove a mirror, the trigger on a recorded push, the interval, the state machine with its retry and backoff, the Station routes, the entries, and the Station's handler and the copy it runs. Not built: a read credential bound to one repository and one item for the Station to read with (the installation names one reference, `MirrorSourceCredential`, which the Station resolves in its own stores and which reads every repository it is allowed, until that credential exists), a check that the pool of a mirror is a pool of the Organization (a module cannot read the kernel's table of pools), the Station's call to a module's route (the client method for it arrives with the pipeline work on the Station), pushes over ssh, pull mirrors, and publishing releases to a mirror's host.

### Reading a repository

Seven read operations answer what a repository page shows: the refs (branches or tags, by name, with the commit each ends at, and for a branch how far it is ahead of and behind the default branch), the log of a ref, one commit with the files it changed, a directory at a ref, a file at a ref, the comparison of two refs and the blame of a file. All need `git.read`, are of safety `read`, record nothing, and have an API, a command-line and an MCP face from the contract. A repository of another Organization is not found, as it is not by the transport.

Each read is one or a few Git processes run by the Git role with the same hardened invocation as a fetch (fixed environment, no hooks, no pager, no lazy fetch, `--literal-pathspecs`). A ref, a commit id and a path are checked before Git sees them: no leading dash, no range, no revision expression, no pattern, no `.git` part, no path that leaves the repository; each follows `--end-of-options` or `--`. Nothing walks a whole history or a whole tree: every answer stops at a bound and says that it did.

| Read | Bound (default) | When it is reached |
|---|---|---|
| A Git command | 10 seconds, 8 MiB of output | The read is refused as too large |
| A page of refs | 100 refs; ahead and behind counted up to 1000 commits and within 5 seconds | `counts_bounded` is true and the numbers are at least these; a branch not counted in time has -1 |
| A log | 100 commits a page; a page starts no deeper than 50000 commits | The read is refused, and says to give a path or a newer commit |
| A commit, a comparison | 300 files; 250 commits of a comparison | `files_truncated`, `commits_truncated` |
| A directory | 5000 entries; the last commit of each entry found within 4000 commits and 6 seconds | `truncated`, `last_bounded` |
| A file | 512 KiB (a patch 256 KiB) | `truncated`; a binary file over the bound has no content |
| A blame | A file of 1 MiB; 500 lines an answer | The read is refused; the answer gives the lines it holds |

Pages of a log are read from the commit the first page was read from, with how many commits to skip, both in the cursor, so a branch that moves does not shift a page. The last commit of the entries of a directory never changes for a directory at a commit, so it is kept in a cache of 512 directories (by repository, commit and directory) and read again at no cost.

A read takes two slots: one of the share of the reads (a quarter of the server's concurrent requests, and 2 for one caller) and then one of the slots that fetches and pushes use. Reads can therefore fill their own share and never every slot, and a server that is serving as many transfers as it will refuses a read as busy, with a retry hint.

Built: the seven operations. Not built: a download of a file as a stream with its own content type (the contract has no bytes class yet, so a file is given in the answer up to its bound, as text or base64, and a larger file cannot be had), a read that holds no transaction while Git runs (a route of the API runs in its unit, so a read holds a short read-only transaction for the length of its Git command, which the time bound keeps short), the overview and the status of a branch (they need pipelines, scans and coverage), search, rendering Markdown on the server (the page renders it) and an archive download. An archive would be a `git archive` of a ref streamed through the same bytes class, with the same bounds and slot, and a cap on the size of the repository it serves.

### Committing files through the API

`gitCommitFiles` (`PUT /repositories/{repository}/commits`, also a command and a tool of an agent) makes one commit that adds, changes, deletes or renames up to 100 text files (1 MiB each, 5 MiB together), on a branch or on a new branch, and opens a pull request with it when asked. The page that edits a pipeline file saves with it. It is a push in every respect: its permission is `git.push`, the rules of the refs judge it, Git receives its objects with the checks and the gate of any push, and the record, the pull requests that follow the branch, the mirrors and the Flights are those of a push. There is no second way round a rule.

**What the caller may do is asked twice.** A body arrives as slowly as its sender likes, and Git takes seconds to put a commit together. So once the commit is ready the repository is read again, and just before Git is given the commit the server asks again whether the caller may push, and may open the pull request that was asked for. A token that was revoked meanwhile, a holder who is gone or whose role was lowered and a repository that was archived or deleted end the request, and no branch moves. The questions are asked while no transaction is open, and a commit waits five seconds at most for a place at Git after them.

**What the caller read.** The caller names the commit it read (`base`) or the version of each file (`blob`). If the branch moved and none of the files of the request changed, the commit goes on the new tip and the answer says `base_moved`. If one did, nothing is written, and the conflict says where the branch is and what each file is now. A new branch starts at the commit that was read.

**The same request again.** Two requests are the same when the caller, the branch, the base, the message and the changes are. The second is answered with the commit the first made, so an answer that was lost is asked for again without harm. Two people who send the same change make two requests: the author is part of the commit.

**Who made it.** The author and the committer are the caller, named by the kind of principal and the start of its id, with the address `<id>@users.noreply.<host>`, which takes no mail. No address of a person is ever written. For an agent the message ends with an `On-behalf-of` line that names the member it acts for. That line is the server's to write: a message whose last paragraph holds one is refused. A name in a commit stays in the history after its person is removed or forgotten, as with any Git server: history is not rewritten.

**A crash leaves nothing half done.** The commit is made in three steps, and no transaction is open while the branch moves:

1. One unit has Git put the commit together beside the repository, asks the rules, and writes the *intent* (`git.commit_intents`: the branch, the two commit ids and who asks, no text of a file) with the job that settles it. No lock is taken before Git is done, and a commit has ten seconds to be put together.
2. The server asks again what the caller may do, and Git receives the commit as a push and moves the branch, if it is where it was.
3. A second unit marks the intent as recorded, records the push and opens the pull request. The caller leaving does not end it. A pull request that cannot be opened is said in the answer (`problem`) and undoes nothing.

Of several intents for one move (the same request sent twice in a second makes one commit) one is recorded and the others are removed. A marked intent stays until its job has looked, so a request that comes late finds that the move is recorded.

| It ends | What is left |
|---|---|
| Before step 2 | The branch did not move. The job finds no such commit after two minutes and removes the intent; what was staged is swept. |
| Git refuses the commit in step 2, or has no place for it | The branch did not move. The third step removes the intent and gives the answer. |
| Between 2 and 3 | The branch moved. The job asks Git, records the push for the one who made it, and its entry says when a pull request was asked for and not opened (`pull_not_opened`). What the caller held is not known by then, so the push is marked so and starts no Flight; the pipeline says why. |
| Git says nothing in step 2 | The answer is `unavailable` and says that it is not known. The same request again answers with the commit, or makes it. |
| Git cannot be asked for a day | One entry, `git.commit_unsettled`, says so, with the commit and who made it. |

**Bounds.** A server puts four commits together at once, two for an Organization, and answers the next with "try again" at once and no wait: each holds a connection of the database meanwhile, so slow Git cannot use them up. That is also the bound on unfinished commits on the Git disk. Text files only: a file that is not UTF-8 text, or is larger, is pushed with Git.

**Known limit.** It needs a server that stops between step 2 and step 3. A commit that is then forced off its branch, or whose branch is deleted, before the job looks is not found, and gets no entry of its own. The entry of the push that forced it off, or that deleted the branch, names it as the old commit. When the same request was sent twice in that second, the second one answers with the commit and leaves its record to the job of the first, so the same limit holds for both.

Two more cases need a server that stops there, and a branch that makes the same move (from the same commit to the same commit) twice within the two minutes before the job looks, with a push that moved it back in between. When the server stops during the second move, that move is taken for the first, which is recorded, and gets no entry of its own. When it stops during the first, the job of the first can settle the second while it is still being recorded, and one entry stands for both.

### Push path

1. **Connect.** Smart HTTP or SSH. The plain-HTTP "dumb" protocol is refused. A token in a URL is refused. Basic authentication over plain HTTP is refused except on loopback.
2. **Authenticate.** A failure limiter goes first. The credential kinds are on [keys and tokens](access.md#keys-and-tokens). No credential means anonymous (GIT-7).
3. **Authorize.** Not found and not readable answer the same. Pushing needs a write role. Archived repositories and pull mirrors refuse pushes (GIT-13). Repository-limited tokens are checked by repository id. A refusal is a ledger entry.
4. **Admit.** A concurrency slot per server and per caller, time limits and the visible push size limit; large pushes stream to object storage.
5. **Receive.** The cache is made current from the ledger; Git receives the pack into quarantine with push options.
6. **Judge.** One call with every ref update: the server's own namespace (GIT-4), fast-forward (GIT-2), default branch (GIT-3), tags (GIT-5), branch rules, signed commits, path and size rules, and the secret scan (GIT-12). Unreadable rules refuse (GIT-14).
7. **Store.** The pack is uploaded and verified (GIT-9).
8. **Commit.** One transaction locks the repository's generation, compares and swaps every ref (GIT-8), makes the pack live and writes the ledger entry. The push is acknowledged after this (GIT-1).
9. **After commit.** Webhooks, pull-request heads and revisions, mirrors, work-item links, the software graph, Flights to start, and pull requests asked for by push options. Moves the server makes run the same after-commit work.

Push options open a pull request from the terminal (`pr.create`, `pr.title`, `pr.target`), and the push prints the address of a pull request.

### Ref rules

The server's own namespace (GIT-4), the fast-forward rule (GIT-2), the default branch guard (GIT-3) and immutable tags by default (GIT-5) apply to every repository with no setup. The server-only `refs/launchway/pulls/<n>/head` and `refs/launchway/pulls/<n>/rev/<k>` let anyone with read access fetch a pull request and each of its revisions.

### Branch and tag protection

A branch rule matches a pattern and may: forbid deletion, restrict direct pushes, allow force push (recorded), require signed commits, require linear history, limit push size, file types and paths, require the author to match the pusher, and carry the merge rules of [review](review.md#merging). A tag rule says who may create and change matching tags, and which pipelines may create them. Writer rules limit a pipeline's credential to a branch and to file globs. Organization rules apply across repositories, may run in evaluate-only mode (record what would be refused), and have bypass lists whose every use is recorded. Rules may also be kept in a reviewed file in the repository.

### Signed commits

People register SSH and OpenPGP signing keys; revoking a key marks later reads of its commits as signed by a revoked key. Commits show their verification with an explanation. A verified-only rule refuses unverified commits from every writer, administrators included (GIT-6). Commits the platform makes (merges, web edits) are signed with a key of the Organization, published for verification.

### Forks

A fork shares packs through the ledger with no copy. Forking is allowed per owner and per repository. A pull request from a fork runs restricted Flights with the target branch's definition, and a first-time contributor's Flight waits for a person (see [isolation and egress](../pipelines/execution.md#isolation-and-egress)). Maintainers may be allowed to edit a fork's branch. A fork can be synced with its parent.

## Data model

```mermaid
%% alt: A repository has refs and a generation in the ledger, packs as blob objects, aliases for old names and rules; all tables are walled.
erDiagram
  REPOSITORIES ||--o{ REFS : "current values"
  REPOSITORIES ||--|| GENERATIONS : "one row locked per push"
  REPOSITORIES ||--o{ PACKS : "manifest"
  PACKS ||--|| BLOB_OBJECTS : "bytes"
  REPOSITORIES ||--o{ ALIASES : "old names"
  REPOSITORIES ||--o{ RULES : "branch and tag"
```

*Figure: one generation row per repository serializes ref transactions, so two pushes to one repository commit one after the other and never interleave.*

| Planned table | Notes |
|---|---|
| `git.repositories` | Built: `org_id`, `id`, `name`, `name_key` (the name in lower case, as bytes, so order and prefix do not depend on the database collation), `visibility`, `default_branch`, `is_archived`, `git_server_id`, `state` (`live`, `trashed`), `version`, `trashed_at`. Planned: `project_id`, `parent_id`. |
| `git.refs` | `org_id`, `repository_id`, `name`, `target` |
| `git.generations` | `org_id`, `repository_id`, `generation` |
| `git.packs` | `org_id`, `repository_id`, `object_id`, `state` (`pending`, `live`, `retired`, `orphan`) |
| `git.aliases` | Built: an old name of a repository, unique in the Organization. |
| `git.commit_intents` | Built: a commit of files made through the API until it is recorded, for seconds; see [committing files](#committing-files-through-the-api). |
| `git.servers` | Built: `org_id`, `id`, `name`, `name_key`, `run_by` (`platform`, `customer`), `state` (`pending`, `ready`), `is_default` (one per Organization). |
| `git.push_mirrors` | Built: `org_id`, `id`, `repository_id`, `target_url`, the credential reference (`credential_store`, `credential_key`, `credential_field`), `pool_id`, `interval_ms`, `refs_filter`, `is_enabled`, `created_at`. At most 16 rows for a repository by default. |
| `git.push_mirror_states` | Built: one row for each mirror: `state` (`idle`, `due`, `queued`), `due_gen` and `queued_gen`, `item_id`, `attempts`, `next_due_at`, `last_success_at`, `last_result`. |
| `git.push_mirror_schedules` | Built: one row for each mirror with an interval: `org_id`, `id` (the mirror's), `due_at`. |
| `git.branch_rules`, `git.tag_rules`, `git.org_rules`, `git.signing_keys` | |

## Failure modes

| Situation | What happens | Planned message |
|---|---|---|
| Lost race | Nothing changes; the client is told the ref moved. | `ref changed while pushing` |
| Database timeout at commit | The outcome is reported as unknown; the ledger decides on recovery. | `outcome unknown` |
| Policy refusal | The ref and the rule are named. | `refused by rule <name>` |
| Store unavailable | The push is refused before any ref moves. | `storage unavailable` |

## Limits

| Limit | Planned default |
|---|---|
| Push size | built in the transport core as a setting of the Git server, 2 GiB by default, held in a file and read to its end before Git runs; planned as a visible setting per Organization |
| Git processes per server, per caller | built in the transport core: 32, half |
| SSH connections, per address, auth tries | 256, 20, 6 |
| Trash retention | 30 days |
| Old names of a renamed repository | built: kept until released (`OldNameDays`, zero) |
| Name, default branch | built: 100 and 200 bytes (`MaxNameLength`, `MaxBranchLength`, at most these) |
| Stale branch age | 90 days |

## Trade-offs

| Decision | Rejected | Why | Cost accepted |
|---|---|---|---|
| Refs in the database, packs in object storage. | A shared file system; replicated disks with failover. | Any server takes any push; no manual failover. | Each push writes a pack object; housekeeping consolidates. |
| Defaults protect every repository. | No protection until a rule is written. | Unprotected defaults allow history loss. | A developer who wants force push writes one rule. |
| One judge for every writer. | Separate policies per credential kind. | Separate paths drifted and let pipeline tokens skip rules. | Server-made moves pay the policy cost. |

## Verification

The repository record is tested in `modules/git`: the wall suite runs over `git.servers`, `git.repositories` and `git.aliases` with the module's generated call table (`TestTheWallSuitePassesTheGitModule`), which is all GIT-10 holds today; an old name finds the repository and is reserved for it until it is released or its days end (`TestAnOldNameLeadsToTheRepositoryAndIsReservedForIt`, `TestAnOldNameEndsWhenItIsReleasedAndTheReleaseIsRecorded`, `TestAnOldNameEndsAfterTheDaysSetAndItsEndIsRecorded`, `TestTheChangeOperationNeedsTheVersionReadAndKeepsTheOldName`), which is all GIT-11 holds today, with no Git transport to clone over yet; the Organization's deletion erases the three tables in batches and leaves another Organization's rows (`TestTheModuleErasesWhatItKeepsOfADeletedOrganization`); the list, the search and the trash each read one index range (`TestTheListTheSearchAndTheTrashReadOneIndexRange`). The transport core is tested with the real `git` program against a test HTTP server, and its own invariants and tests are on [Git server transport](transport.md#invariants); none of GIT-1 to GIT-14 above is held by it yet, since they need the push path. Every other invariant has a planned test; the six defects each have a test that reproduces the defect and expects a refusal.

## Known limits

The packaging of package stores, a wiki and static pages beside repositories are listed in the [feature ledger](../../reference/feature-ledger.md) and are not specified on this page.
