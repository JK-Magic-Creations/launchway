# Every table has an owner; every query has a scope

Launchway is being built so that several customers, each in its own **Organization**, can share one
installation without being able to see, infer or affect each other. This page is the rule that
makes that cheap to keep and impossible to forget, and what to do when you add a table, a query
or a background job. It is a contributor page; nothing here changes how an installation with one
Organization behaves, and every installation today has exactly one.

**Where it stands.** In progress. Stage 1 is built: the identity area (accounts, memberships,
sessions, API tokens, one-time links, recovery codes) lives in `internal/store` and is walled. Stage 4 has
moved the configuration (objects, history, imports, revisions), the variables and their audit, and the keys
(data keys, and a key-encryption key for each Organization under the root key). Stage 3 has moved the Git hosting
core (connections, repositories, events, delivery keys, the hooks on outside hosts, old addresses, the trash and SSH
keys), stage 3 has since moved the rules of a repository (protected branches and their merge rules, pipeline writers,
protected tags) and its webhooks with their deliveries, stage 3 has also moved pull requests (with their comments, reviews, merge queue and settings) and the rest of the Git hosting
(mirrors, the storage ledger of a repository's refs and packs, imported issues, languages, contributors and an owner's
fork switch), which completes stage 3, and stage 5 the Runners' identities (join tokens, identities, access tokens, used assertions), an
Organization's limits, the Runners' roster and the build caches (their usage and policy too); stage 4 has also moved the first part of work tracking (work items with their labels, assignees, watchers and acceptance criteria, the numbering and settings of each project's work, comments and their edits, links between items and to code, reactions, time entries and decision records); the rest is registered as pending and moves stage by stage. A request is now resolved to its Organization from its host name (or the
`/b/<label>/` path form) before anything else is read, and the routes that are not yet Organization-scoped
answer not-found for any Organization but the server's own. The server still refuses to start with
`multi_base: true`, until every route is scoped.

## The words

- **Installation**: one running deployment, with its servers, database and root key.
- **Organization**: a customer's top level inside an installation; the highest thing that customer can
  see or name. Every installation has the **default Organization** (`bs_default`), and until the switch is
  on it is the only one. The settings level that is stored as `installation` is that Organization's top
  level.
- **Group, Project, Repository**: the levels inside an Organization, as before. A Group is what the code calls
  an `org`.
- **Scope**: a value (`store.Scope`) that says which Organization an operation is for.

## The rule

1. **Every table has an owner.** It is global (the installation's own: the schema marker, the
   list of Organizations, the keyring's root-wrapped keys), or it is an Organization table (it carries `base_id`,
   and every key begins with it), or it is pending (it will be an Organization table in a named stage).
   (Each line also says how the table grows and what limits it: [Growth classes and the migration lint](/development/growth-classes).)
   The list is `store.Tables` in `internal/store/tables.go`, and a test fails if a table exists
   that is not in it.
2. **Every query has a scope.** SQL for an Organization table is written in `internal/store`, in a method
   whose first parameter after the context is a `store.Scope`, and the statement says `base_id`.
   A test fails if a statement in the store names an Organization table without `base_id`.
3. **No new SQL outside the store.** The files that held SQL before the wall are on a baseline
   (`quality/wall-baseline.json`) with the number of statements in each. A file may not gain
   statements and a new file may not hold any; the numbers only fall (`make wall-update` lowers
   them after you move code).
4. **A scope comes from somewhere trustworthy.** A `store.Scope` cannot be written as a literal.
   The only ways to get one are the doors of `store.Registry`: `ScopeForHost` and
   `ScopeForHandle` (the router, from the address a request came to), `ServiceScope` and
   `ForEachBase` (a background job), and `DefaultScope` (the single-Base code that predates all
   this). A test lists the files that may call each door.
5. **The database is the second lock.** On PostgreSQL, with several Organizations on, every Organization table has
   row-level security on `base_id`, and every scoped call is one transaction that begins by
   setting `app.base_id` for that transaction only. A query that forgot its predicate finds
   nothing instead of everything. The application connects as a role that owns no tables and has
   no `BYPASSRLS`; the role that owns the tables is for migrations.

## Adding a table

1. Write the migration as usual (a new number; additive; see [migrations](migrations.md)).
2. Add a line to `store.Tables`. Decide:
   - **Global** only if the row belongs to the installation and no Organization should ever read it. Say
     why in the `Why` field.
   - **Scoped** if it holds anything a customer created, owns or could infer. Give it a
     `base_id TEXT NOT NULL` column, begin its primary key and every unique index with `base_id`,
     and begin every index that serves a lookup with it. Names that were unique across the
     installation (a Repository name, a token's hash, a repository path) are unique per Organization now.
   - **Pending** only when you cannot do the above in this change. Name the stage (S2 to S6) and
     say what the rows are keyed by today. Every pending table is a promise; the list is checked
     and only shrinks.
3. Put the SQL in a method of a store type in `internal/store`, taking a `store.Scope`.
   `Env.Do(ctx, scope, write, func(q *Q) error { ... })` gives the statement a transaction with the
   Organization set; bind `q.Base()` to `base_id`.
4. Add two Organizations to your test and ask for one's things from the other. The isolation tests in
   `internal/engine/wall_test.go` are the pattern: the same names in both Organizations, a third Organization that
   is empty as the control, and the same answer from "belongs to another Organization" as from "exists
   nowhere" (a not-found with the same words).
5. Run `go test ./internal/engine ./internal/store ./internal/archtest` on SQLite and with
   `LAUNCHWAY_TEST_POSTGRES` set.

## Adding a query to something already walled

Use the existing store type and pass the scope you were given. Do not call `DefaultScope` to make
a compile error go away: the request or job you are in already has a scope, or it should (a
background job iterates with `ForEachBase`, which gives each Organization its own scope and its own
error).

## One binding per transaction {#one-binding}

Every transaction of the engine is begun for one Organization and stays bound to it. The Organization is a parameter of
`beginFor(scope)`, so a transaction that acts for none cannot be made by accident; the few that act on tables no
Organization owns say so by name (`beginGlobal`), and the files that may call it are listed in `internal/archtest`. The
entry points of the engine that a Runner, a person or the API calls take the `store.Scope` they act for (`Lease`, `Start`,
`Heartbeat`, `Finish`, `Release`, `CreateRun`, `Cancel`, `RequestCommand` and the rest), and a command (`cmd`) carries it:
`runTx(scope, runID, ...)` begins its transaction for it, and the store is used on that transaction without asking for
another Organization. A second Organization on one transaction is `store.ErrScopeConflict`.

A Runner's Organization (`RunnerInfo.Scope`) is set by the server and never read from what the Runner sends: an enrolled
Runner has the one its identity was found in, and the shared and the pools' tokens have the default Organization's.
Every call that hands out work (`Lease`, `LeaseDeploy`, `LeaseVerify`, `TakeCommand`, `TakeInspect`) refuses a Runner with none, with an error (`ErrInvalid`), never with "no work".

On PostgreSQL the binding (`app.base_id`, for the transaction only) travels with the transaction's first statement, so
`BEGIN`, the setting and the statement are one exchange with the database (`internal/store/pgpipe`, a driver that wraps the
PostgreSQL one); a read that is one statement is one complete transaction in one exchange (`store.BoundConn.Bound`). A
connection that was not opened through `pgpipe` cannot carry a binding and the call is refused (`store.ErrNotBound`), never
run without its Organization.

Two things are held by `internal/archtest` (`engine_scope_test.go`): no new package-level `sync.Map` in `internal/engine` or
`internal/api` (state that lives in the package is shared by every Organization; the list of those that remain only
shrinks), and the files that may begin a transaction that binds no Organization.

## What an Organization must not be able to learn {#what-a-base-must-not-be-able-to-learn}

Not only rows. An Organization must not learn that another exists, how many there are, what they are
called, whether a name is taken, how busy they are, or how long a lookup took because of them:

- A thing in another Base and a thing that exists nowhere give the **same error** (`ErrNotFound`,
  same words).
- A name that is unique **within** an Organization (a user, a Repository, a token's name) is free in every
  other Organization. The only global names are Organization labels (host names), and a label that is taken,
  reserved or malformed is refused with the same message.
- A router answers an unknown host and a suspended Organization identically.
- Ids that an Organization sees are opaque and random. A raw auto-increment value (an event sequence, an
  audit id) is never shown across Organizations.
- Nothing is deduplicated across Organizations (identical files are stored twice), because existence is
  information.

## Turning several Organizations on {#turning-several-bases-on}

`multi_base: true` in the bootstrap file (the default is `false`). The wall is built once, by the owner of the tables, and every start after that only checks it (see the end of this section). The build does two things:

1. It makes the keys of the identity tables and of the configuration, variable, key, Git hosting (the rules, webhooks, pull requests, mirrors and storage ledger too) and Runner identity tables begin with `base_id`, once, in one transaction (the
   migration only added the column beside the old keys, so that upgrading never takes away the
   ability to go back to the previous build). This cannot be undone except from a backup, and it
   raises the lowest schema a build may run against to 93 (the identity tables, then the configuration, variable and key tables, then the Git hosting, rule, webhook, pull request, mirror, storage ledger, imported issue, language, contributor and fork setting tables, the Runner identity tables, the Runners' roster and the cache tables, and the first part of the work tracking tables, are rebuilt in the same step, the last by `store.ContractWorkKeys`).
   While it runs, the rebuild stops every write to the tables of the group it is working on (PostgreSQL's EXCLUSIVE lock, taken
   on the whole group before the first table is copied) and, for each table, every read too, from the moment that table is
   rebuilt until the group commits. A table is copied aside and back, so the time is that of two copies of the group's data:
   measured on a busy workstation, a million narrow rows took about four seconds, and a large group of work items and comments
   would take minutes. Each try waits for its locks at most 15 seconds and the whole step is tried again up to five times, so
   that a transaction that has been open for hours cannot stall it (and, with it, the writers already waiting behind it); when
   it gives up the server does not start, and the message says which group and what to look for in `pg_stat_activity`. Row-level
   security that was on for a table (enabled and forced) is put back before the step commits; a table with it enabled but not
   forced has it off until the next `EnsureRLS`, which the build runs. Turn several Organizations on in a quiet hour for now:
   a form that swaps the rebuilt table in under a short lock is planned.
2. On PostgreSQL it puts row-level security on every Organization table. For the second lock to bind, the
   server must connect as a role that owns no tables and has no `BYPASSRLS`; the server logs a
   warning when it does not.

**Opening checks the wall and never builds it.** On PostgreSQL, opening the engine with the switch on reads the catalog (not the
markers the rebuilds leave in `meta`) and asks, for each of the tables above, whether its primary key begins with `base_id` and
`base_id` has no default, and, for each Organization table, whether row-level security is on and forced and both policies read as
this build writes them (`store.Env.WallState`). When all of it is there the open runs no statement that changes a table, so the
role it connects as needs no right to change tables. When something is missing and the role owns every table the build would
change (or is a superuser) the open builds what is missing, as it always did. When something is missing and the role does not,
the open is refused, naming the command that builds it: `launchway bases build-wall`, run as the owner of the tables (the role
that migrates). It needs `multi_base: true` in the bootstrap file, builds only what is missing, and changes nothing in a database
whose wall is whole. Ownership is decided over every table the build would change, never over one of them. SQLite is unchanged:
it makes the keys composite at open, and has no row-level security.

The restrictive policy compares `base_id` with `NULLIF(current_setting('app.base_id', true), '')`: a pooled connection reads the
empty string, not NULL, once a transaction that bound an Organization has ended, and the empty string matches nothing.

With the switch on, `launchway bases create LABEL` makes a second Organization, and `launchway bases list`,
`suspend` and `resume` manage them. The server itself refuses to start while the switch is on, so
nothing can answer a request from the wrong Organization.

## Which Organization a request is for {#which-base}

With `multi_base` on, `bases.host` (a wildcard domain, `*.example.com`) or `bases.path_prefix: true` (the path form
`/b/<label>/...`) says how an address names an Organization. `store.Router` resolves it first of all, in
`internal/api/base_routing.go`, and the Scope travels in the request's context (`store.ScopeFrom`); a handler gets it
with `s.baseScope(r)`. An address that names no active Organization (unknown, suspended, reserved, malformed, the
bare domain) gets one answer, after one lookup. Sessions and tokens are looked up inside the resolved Organization,
so another Organization's credential is as unknown as one that never existed. A route is **Organization-aware** only
when it is listed in `baseAware` and every statement it makes goes through a Scope; every other route answers
not-found for an Organization other than the server's own (the default one), so it cannot show the installation's one
set of tables. Moving a stage means making its routes aware in the same change. Who may do what in an Organization other
than the server's own is decided by the policy `Server.BasePolicy` gives for it; without one, nobody has any role
there (the bootstrap file's bindings are the default Organization's, never another's). **The path form shares one
origin** (cookies, `Origin` checks and the browser's storage are common to every Organization), so it is for
development and single-customer trials only; hosted installations use one host name for each Organization.
A host name an Organization is given by name must be a plain domain name outside the wildcard domain (the label alone
decides under it), and punycode (`xn--`) labels need an explicit `AllowIDN`. The reserved labels are
`store.ReservedHandles()`.

## Git hosting {#git}

A repository belongs to the Organization whose address it was made at. Its ID is random and opaque, and its path (the
owner and name) is unique within the Organization, so two Organizations can both have `ops/web`. Git over HTTP finds the
repository in the Organization the host name (or the `/b/<label>/` path) names, and a clone, fetch, push or ref listing
for another Organization's repository answers as one that does not exist, byte for byte. Git over SSH has no host name to
route by, so the **user name** says which Organization: `git` is the default Organization (as it always was) and
`git+<label>` is the one with that label. A key is looked up in that Organization only (the same public key can be
registered in two, as two rows), an unknown, suspended or reserved label is refused as an unknown key is, and
certificates from the installation's authorities are accepted for the default Organization only. The packs of an
Organization other than the default one are stored under `bases/<its id>/` in the blob store, so that what an
Organization stores can be listed, measured, exported and shredded by prefix, and nothing is shared between two.

The rules of a repository (protected branches, their merge rules, the pipeline writers and the protected tags) and its
webhooks (a repository's or an owner's) with their log of deliveries are Organization tables. A rule or a hook is only
written for a repository the Organization has, a webhook's secret and address are sealed bound to the Organization, and the
background delivery walks every Organization. A push to, or the creation, renaming or deletion of, a repository of any Organization
queues deliveries for that Organization's own hooks (the repository's and its owner's) and no other's.

The storage ledger of a repository (its generation, refs, packs and maintenance lease), its mirrors, the issues imported
from outside with their comments, its languages and contributors, and an owner's fork switch are Organization tables too
(schema 89). A push is the same one transaction it was, with `base_id` in each key and predicate; the pack objects live
under `bases/<id>/`, so a blob is in use by one Organization's rows only. The mirror sync loop, the storage maintenance and
the webhook and pull request sweeps walk every Organization (`ForEachBase`) and list, lease and run each job under the
Organization that holds it; a job started by a request (contributors) keeps that request's Organization. A mirror's
credential is a reference to a variable, a file or a sealed token of the server itself, so only the default Organization
may name one until credentials are kept per Organization; the mirror of any other Organization has none. What a push sets
off beyond the repository is done for the default Organization only until the engine moves: watching Projects, closing work
items and the graph (they read the installation's one set of Projects, work items and graph, stage S2).

A suspended Organization gets no mirror syncs and no storage maintenance (the loops walk the active Organizations only);
its address answers as an unknown one, so nothing of it is served. The commit point of a push is bound
by the push's context (`Env.DoCtx`): the transaction begins with it, on PostgreSQL it sets `statement_timeout` and
`lock_timeout` to what is left of the bound, and on SQLite the wait for the writer honours it, so a commit that waits for a
row lock or on a dead connection is cut off and keeps nothing. A repository shows the clone addresses of the Organization
that asks, on that Organization's own host (the router's `CloneHost`), not the address stored when it was made. Import
connections follow the mirror's rule for credentials: only the default Organization may name a variable, file or sealed
token of the server. The server's outbound proxy settings (the egress policy) are shared by every Organization's mirror and
webhook traffic; an Organization cannot set its own. The repository cache directory and its lock are keyed by the repository
ID only, which is safe while IDs are random and globally unique; they should move under the Organization's ID (follow-up).

Upgrade note: migration 89 is one transaction. It adds a column and builds indexes on the repository ledger tables
(`repo_refs`, `repo_packs`, `repo_generation`, `repo_maintenance`) and on the mirror and import tables, and on PostgreSQL the
exclusive locks it takes on them are held until the last index is built. Fetches wait behind them as well as pushes. On a large
installation, plan a short maintenance window for the upgrade.

### Follow-ups before a second Organization is allowed

- Row-level security binds a table owner that is not a superuser (`FORCE ROW LEVEL SECURITY`; only a superuser or a role with
  `BYPASSRLS` is exempt). Any migration or contraction run as such an owner with no `app.base_id` set sees no rows: an UPDATE
  changes nothing, and a copy-and-drop contraction (`CREATE TABLE x_old AS SELECT * FROM x`, `DROP TABLE x`, copy back) would
  copy no rows and lose the table's data. The credential source migration turns row security off for its own transaction
  (`{{RLSOFF}}`, which is `SET LOCAL row_security = off` on PostgreSQL) so that it fails with an error for such a role; the
  Contract* steps do not, and need the same treatment (or a documented requirement to run them as a superuser) before
  they are run by a non-superuser owner.

- Outside hosts: `Service.Add` in `internal/forge/hosts/hosts.go` (lines 123 to 157, `POST /api/v1/outside-hosts`) accepts
  environment variable, file and sealed credential references and webhook-secret references from any Organization, and
  resolves them. It must get the same rule as import connections (only the default Organization may name one). It is used by
  `internal/release/outside` too.
- The guided connection flow (`guide_connection.go`, line 76) cannot be used by a non-default Organization until credentials
  are kept per Organization.
- The per-server cache directory and the repository lock are keyed by the repository ID only; they should sit under the
  Organization's ID.
- On PostgreSQL, send BEGIN, `set_config`, the statement and COMMIT as one batch, to bring a scoped read from 4 round trips
  to 1. The transaction is not to be skipped: it is what makes the Organization setting local to the call.
- Engine stage, costs to remove: `markAliveTx` revives the roster in one transaction for each Organization, which is fine today and
  unbounded at 10,000 Organizations (make it one maintenance statement, or pipelined batches). On PostgreSQL a heartbeat that
  writes costs 4 round trips about every interval (30 s; it used to be 1 about every 15 s, but wrong under row-level security), and
  an enrolled Runner's idle poll costs one identity read (1 statement, 4 round trips); both go away when BEGIN, `set_config`, the
  statement and COMMIT travel as one round trip. A label change made at one server takes effect for a poll's reads at once, but
  a server that holds the old facts may take up to one interval to write its own view of them.
- Caches: an Organization's administrator can raise its own cache quota (`PUT /api/v1/cache-policy`) with no installation-wide
  ceiling; `base_limits` needs a cap that the policy is checked against.
- Caches: `ForEachBase` skips suspended Organizations, so their caches are not expired or trimmed while suspended. Open decision:
  whether a suspended Organization's caches should still age out (and its bytes be freed), or be kept as they are for the day it
  is resumed.
- The Runners' engine stage must make the Organization part of the roster map's key (done in `rosterGate`), of the
  `leaseAllowed` check, and of `RevokeRunner` and `RunnerLeft`, which act for the default Organization now; the remaining
  engine joins on `runners` (configstore, control, observe) are unscoped reads of the default Organization's roster.

## Runners {#runners}

A join token, a runner's identity, its access tokens and the assertions it signed belong to the Organization whose
address they were made at: another Organization's address does not know them, a join token cannot enrol a runner
anywhere else, and the shared runner token and the pools' tokens (the installation's file) serve the default
Organization only. A runner enrolled in an Organization leases that Organization's work only. The Flights (runs), steps and leases
are the default Organization's until the Flight engine moves (stage S2), so another Organization's runner is known and is
told there is no work, however much the default Organization has waiting. `base_limits` holds an Organization's weight in
the share of the Runners, a ceiling on its running steps and one on its repositories (the repository ceiling is enforced
now); `store.FairShare` divides places by weight, never gives an Organization more than it wants or than its ceiling, and
leaves nothing idle while another waits.

The roster (`runners`: which runners were seen lately and what they say they are and accept) is the same Organization's
own. A runner is listed to, counted by, forgotten by and told why a step waits by its own Organization only, and the
sweeps that forget the long-gone and revive the roster after a database outage walk every Organization (`ForEachBase`).
What is still shared is only what joins the roster to the Flight engine: the lease queries read a runner by its id beside
the leases and runs, which are the default Organization's until stage S2, and keep the SQL they had.

## Build caches {#caches}

An entry (`caches`), what a project of the Organization has charged against its quota (`cache_usage`) and the policy
(`cache_policy`, whose row for the project `""` is the Organization's own default) belong to the Organization whose Flight
saved them. Two Organizations can have a project of one name, an entry of one key, even an entry of one ID: each lookup,
charge, eviction, expiry, trim and removal names its Organization, so an entry of another Organization is not found (the
answer is the one a missing entry gets), is not charged to the same-named project, and is never ended by this Organization's
pruner. The pruner walks every Organization; the bytes of an Organization other than the default one are under
`bases/<id>/caches/` in the blob store (the default Organization's stay under `caches/`, where they always were, so nothing
is copied; a cache entry's object key is built from that prefix when it is begun, and the stray sweep of an Organization lists its
own prefix only, so it never deletes another's). A cache entry is saved and charged in the same transaction that checks the
lease of its step, so until the Flight engine moves the cache statements run on that transaction: it is bound to the Scope of
its Organization when the store first uses it (`store.Env.Bind`, which takes a transaction, never a pool, and always sets
`app.base_id` on PostgreSQL), and a second Organization on the same transaction is refused (`store.ErrScopeConflict`). The quota is per Organization by construction (each has its own usage rows and policy) and the Organization's
`base_limits` still say how many steps it may run.

## Keys {#keys}

Each Organization other than the default one has its own key-encryption key (`encryption_base_keks`), wrapped by the
installation's root key; its data keys are wrapped by that key and its sealed values bind the Organization (the `Org`
slot of a `keyring.Binding`, `store.BindingOrg(scope)`; `""` for the default Organization, so what was sealed before
Organizations existed still opens). A value sealed for one Organization does not open for another. `sealing.Service`
can rotate one Organization's key (`RotateBase`) and shred it (`ShredBase`, only for a suspended Organization).
**What shredding does and does not defeat.** It deletes the Organization's key-encryption key and data keys from the
database. From then on its sealed values cannot be opened from the database as it is, nor from a copy made after the
shred; nothing makes new keys for a suspended or shredded Organization, and other servers drop what they cached within
30 seconds. It does **not** defeat a copy of the database made *before* the shred, used together with the root key:
the Organization's key-encryption key is wrapped only by the root key, which the operator holds. Proof against that
needs a part of the Organization's key held outside the database (a key the customer holds); that is not built, and
until it is, shredding is not a promise of destruction in backups. Key operations (rotation, root-key replacement, the
orphan search, the restore drill) walk every Organization whatever its status. A registered secret column in an Organization table names its Organization column (`BaseCol`), so
the sealing passes walk it by Organization and key.

## What is still ahead

The stages and their sizes are in the design notes; in short, the Flight (run) engine and its tables (S2),
Git hosting and pull requests (S3), the rest of settings (feature toggles, policies, the
Group views, Terraform state) in S4, runners, caches,
blobs and the built-in registry (the rest of S5), events, webhooks, notifications and audit (S6), row-level security
everywhere with the full isolation suite as a release gate (S7), creating, exporting and deleting
an Organization with host-name routing (S8), the vendor console (S9) and sign-up (S10). Each leaves a
single-Base installation unchanged, and each is finished when its files are off the baseline and
its tables are Scoped.

## Pull requests {#pull-requests}

A pull request belongs to the Organization of its repository, and a repository belongs to the Organization whose address
it was made at. A pull request's number is its repository's own (`pull_counters`), so `ops/web` can have a pull request
number 1 in two Organizations, and neither number says anything about the other. Comments, reviews, review requests,
revisions, viewed marks, merge queue entries and a repository's pull request settings carry `base_id` and are only ever
written for a pull request (or repository) that the Organization has, so an ID of another Organization's is refused as
one that does not exist. A pull request from a fork needs the fork to be a repository of the same Organization. The
periodic sweep (merge queues and auto-merge) walks the Organizations with `ForEachBase`, and handles each pull request
under the context of the Organization its row was found in. A merge queue's entries are numbered per Organization.

The link from a pull request to a Flight (`pull_runs`) is an ID only: the Flight tables move in stage S2, so the link is kept
and listed back to the Organization that made it, and nothing checks that the Flight is the Organization's. Until the Flight
engine, the work items, the notification rules, the projects and the signing keys move, a pull request of an Organization
other than the server's own shows no checks, sends no notifications, polls no project, takes no agent's change, and its
commits are not signed, so a branch that requires verified commits takes none there. The checks route of a pull request
answers not-found for such an Organization until then.
