---
title: "Security"
level: architecture
status: exists
question: "What are the threats, the trust boundaries and the defense at each?"
---

# Security

**Question.** What are the threats, the trust boundaries and the defense at each?

**Up:** [Security model](../concepts/security-model.md)  
**Down:** [Web security](web/security.md)

The column "Where" names the branch that holds the control. `main` is the main branch.

## Assets

| Asset | Where it lives | What protects it |
|---|---|---|
| The rows of each Organization | PostgreSQL, tables with an `org_id` column | The `org_wall` policy and the door; see [Wall](tenancy/wall.md). |
| The audit record of changes | `kernel.record_entries`, `kernel.cell_entries` | Written in the transaction of the change it records; the trail of the cell goes to `kernel.cell_entries` and the entries of an Organization to `kernel.record_entries`, both insert only by grant (see [Entry ledger](ledger/index.md)); neither is tamper-evident yet. |
| Credentials of the program | The database address, the cursor-signing keys and the keyring file that wraps the data keys of the Organizations, read from files by `cmd/server` | Files their owner alone may read; not logged; the API logger receives no header and no body. |
| Capacity of a cell | Connections, workers, request slots | Pool and queue limits; see [Scale](scale.md). |

## Threat model

The threats to this project's own build and review are described under [Developing Launchway](../development/gates/judge-threat-model.md); they concern how the code is produced and not how the platform runs.

Each row names an attacker position, the control that answers the threat, and a test or gate that fails when the control is removed. Test names are Go test functions unless a gate is named.

| Threat | Attacker position | Defense | Test or gate | Where |
|---|---|---|---|---|
| A query reads or writes another Organization's rows. | A module author or a defective handler. | `org_wall` is enabled and forced on every table with `org_id`; the binding `launchway.org` is set per transaction; a stale binding closes the connection; the check before commit refuses a rebinding. | `TestTheDoorShowsAnOrganizationOnlyItsOwnRows`, `TestTheDatabaseRefusesARowWithTheWrongOrganizationAndAMoveToAnother`, `TestAConnectionThatCarriesABindingIsRefusedAndClosed`, `TestACheckBeforeCommitCatchesATransactionThatRebindsItself` | `main` |
| A table is added without the policy. | A module author. | The migration check requires row-level security enabled and forced and a policy on `org_id`; the wall suite proves no query of the module crosses Organizations. | `TestTheRepositoryMigrationsFollowTheConventions`, `TestTheSuiteFailsOnALeakyModule`, `TestTheSuiteCatchesEachClassOfLeak` | `main` |
| A module acts on an Organization it was not given. | A module author. | Only `kernel/tenancy/admin` makes a `Scope` for an Organization; rules `tenancy-admin`, `global-work` and `scope-from-context` refuse the packages and calls that can name any Organization. | `TestTheDoorRefusesWhatIsNotAScope`, `TestEveryRuleHasAFixtureThatIsRefused` | `main` |
| The application's login can change the schema or escape the policy. | An operator wiring error. | `Open` refuses a login that is a superuser, bypasses row-level security, owns database objects, can create objects in a schema or belongs to another role; the read login stays read-only whatever the session sets. | `TestOpenRefusesToStartUnderTheOwnerLogin`, `TestTheCheckRefusesEveryWayToHoldMorePower`, `TestTheReadLoginGainsNothingByTurningOffReadOnly` | `main` |
| Code runs a statement of its own text. | A module author. | Rules `sql-text`, `database-driver`, `driver-paths` and `statement-call` confine statements to generated code; the handle runs one statement per call. | `TestOneCallCarriesOneStatement`, `TestEveryRuleHasAFixtureThatIsRefused` | `main` |
| Server code reaches an internal address. | A module author. | `kernel/httpclient` refuses loopback, private and other inside addresses and bounds redirects; rules `http-client`, `http-default` and `http-transport` refuse any other client. | `TestBlockedCoversTheInsideAddresses`, `TestTheLoopbackAddressIsRefusedUnlessARangeAllowsIt`, `TestRedirectsStayOnTheHostAndAreBounded` | `main` |
| Input reaches a shell. | A module author. | `proc.Run` needs an explicit environment and refuses a shell; a script is a constant or a file of the repository. | `TestRunRefusesAShellAndAnInterpreterThatRunsText`, `TestShellRefusesWhatIsNotAConstantScriptOrARepositoryFile` | `main` |
| An expression exhausts time or memory. | A user who writes an expression. | Length, depth, cost, memory, time, pattern and result limits, checked at save time and at run time. | `TestCheckTimeLimitsRefuse`, `TestRunTimeLimitsStop`, `TestTheMemoryOfARunIsCountedAndLimited`, `TestARegularExpressionIsBoundedBeforeItStarts` | `main` |
| A paused worker writes after another claimed its job. | A slow or partitioned server. | Every write of a running job matches `fence`; the effect and the completion are one transaction. | `TestAWorkerPausedPastItsLeaseCannotWrite`, `TestATakeoverOfASingletonWaitsForTheWriterUnderTheOldFence` | `main` |
| One Organization's backlog starves the others. | A heavy Organization. | The Round gives each ready Organization a turn whatever its backlog. | `TestSmallOrganizationsFinishWhileOneOrganizationHoldsAHundredThousandJobs` | `main` |
| A caller of one Organization acts in another. | An authenticated caller. | A credential bound to an Organization is refused elsewhere; the authorizer is asked even for a missing Organization; both answers are `not_found`. | `TestACredentialBoundToAnOrganizationActsOnlyInIt`, `TestACallerOfAnotherOrganizationAndAMissingOrganizationAreTheSameAnswer` | `main` |
| The API serves a request nobody authenticated or authorized. | An operator wiring error. | With no `Authenticator` every request that needs one is refused; with no `Authorizer` nothing is allowed. | `TestWithNoAuthenticatorEveryRequestThatNeedsOneIsRefused`, `TestWithNoAuthorizerNothingIsAllowed` | `main` |
| A handler changes data with no entry in the ledger, in another's name, or outside the bound transaction. | A module author. | The API part opens a request's transaction in one place, `door.Org`; rule `actor-context` leaves the door alone to say who is acting; the entry is written in the effect's transaction and a refused entry rolls the change back. | `TestEveryChangeHasItsEntryInTheSameTransactionAndNothingElseDoes`, `TestAChangeWhoseEntryIsRefusedIsNotCommitted`, `TestOrgEndsTheCallInItsTransactionAndOnlyThen` | `main` |
| A stored answer of an idempotency key is read from the database or a backup. | Anyone with a copy of the database. | The answer and the request's fingerprint are sealed under the Organization's key; the caller is a reference, not a name. | `TestTheStoredAnswerOfAKeyIsSealed` | `main` |
| Credential guessing and request floods. | An unauthenticated client. | Limits per address before anyone is known, per caller and per Organization; a backstop for addresses whose credentials are refused; caps on requests in flight. | `TestRequestsFromOneAddressAreLimitedBeforeAnyoneIsKnown`, `TestAnAddressWhoseCredentialsAreRefusedTooOftenIsNotAskedAgain`, `TestTheServerShedsRequestsPastTheCapsInsteadOfQueueingThem`, `TestRefusedCredentialsAreNeverLeftUncountedWhenTheTablesAreFull` | `main` |
| A forged cursor or a replayed idempotency key. | An authenticated caller. | Cursors are signed and expire; a key belongs to its caller and Organization. | `TestATamperedOrExpiredCursorIsRefused`, `TestAKeyBelongsToTheCallerAndTheOrganization` | `main` |
| A pipeline step does harm: reads the host, keeps a secret, takes another step's work. | Whoever writes a step, or what a step downloads. | A step runs in a container that is not privileged, has every capability dropped and cannot gain one, or in a pod that runs as a user that is not root and cannot escalate; its workspace is never a folder of the host; a secret is given only at a ref its grant names and is hidden in the log. The Station does not restrict a step's network. On Kubernetes the chart's network policy does by default, where the cluster enforces it; for container steps it is the deployment's to limit. | `TestTheWorkspaceIsNeverMountedFromTheHost`, `TestTheServiceAccountIsMountedOnlyWhenOneIsConfigured`, `TestASecretIsResolvedOnlyAtARefItsRefsName`, `TestTheLogOfAContainerStepHidesItsSecrets`, `TestALinkChainThatLeavesTheWorkspaceIsRefused` | `main` |
| A Station is imitated, keeps working after it is removed, or reaches another Organization's work. | Someone who copied a request or a join code, or runs a Station. | Each request is signed for its path and time and taken once; a join code expires and can be voided; a revoked Station is refused everywhere; work is claimed once, within one Organization; a finish under an old fence writes nothing. | `TestAStationsSignedRequestIsItsOwnOnceForItsPathAndTime`, `TestAJoinCodeIsRefusedVoidedExpiredOrOutsideItsLimits`, `TestARevokedStationIsRefusedOnEveryServer`, `TestAStationOfOneOrganizationNeverReachesAnothersItems`, `TestEightStationsClaimingAtOnceTakeEachItemOnce` | `main` |
| A Git push runs code on the server or moves what its sender may not. | Anyone who may push, or who sends a crafted repository. | A push takes `git.push` on that repository; Git runs with pinned settings that stop configured hooks and programs, and a repository configuration that would weaken them is refused; refused updates move nothing. | `TestTheTransportDecisionFollowsVisibilityAndThePermissionsOfTheCaller`, `TestThePinnedSettingsAloneStopConfiguredHooksAndProgramsEvenIfTheConfigurationWereServed`, `TestEachKindOfRepositoryConfigurationThatCouldWeakenGitIsRefused`, `TestEverythingButAGitCommandIsRefused` | `main` |
| Script injected into the web page. | Any text that reaches the page. | `web/security-headers.json` sets `default-src 'none'`, only `'self'` sources, no inline script or style, and Trusted Types with no policy. The server sends it with every file of the application, read from that file at start, and refuses a file whose policy, headers or caching rules differ from what it is built to send, by one directive, source or value. | Gates `web-build` (the policy and the page) and `web-e2e` (a violation fails the page view); the tests of `cmd/server` (the headers sent are those of the file). | `main` |

## Trust boundaries

```mermaid
%% alt: Each crossing between people, Git clients, Stations, the server, identity providers, stores and PostgreSQL is labeled with what crosses it.
flowchart LR
  B["browser, CLI, MCP client"]
  G["Git client"]
  ST["Station"]
  S["server"]
  P[("PostgreSQL")]
  OS[("object store")]
  IDP["identity provider"]
  H["host commands"]
  BK["backup job"]
  R["outside Git host"]
  B -- "HTTPS + credential" --> S
  G -- "Git over HTTPS or SSH" --> S
  ST -- "signed requests, outbound" --> S
  ST -- "mirror push" --> R
  S -- "OpenID Connect" --> IDP
  S -- "sealed or plain bytes" --> OS
  S -- "application login or read login" --> P
  S -- "erase login" --> P
  H -- "owner login" --> P
  BK -- "backup login: reads every Organization" --> P
```

*Figure: The crossings of a trust boundary, each with what crosses it.*

| Crossing | What crosses | Control | Where |
|---|---|---|---|
| Browser, command line or MCP client to server | HTTP request with a credential | Authentication, authorization, limits; the page's `connect-src 'self'`. | `main` |
| Git client to server, over HTTPS or SSH | A token or a key, and repository content | The same authorization, by repository; a public repository may be fetched with no sign-in while the Organization allows public resources. SSH takes a key the server knows and nothing but a Git command. | `main` |
| Station to server | Signed requests the Station opens; no connection is made towards it | A join code once, then a signature on every request; see [Stations](access/stations.md). | `main` |
| Station to an outside Git host | A push of a mirror, with a credential the Station resolves | The address is checked and pinned before the push; addresses that are not public are refused unless both the operator and the mirror name an inside one. | `main` |
| Server to an identity provider | The trip of a sign-in: a code, a client secret, a signed token | HTTPS, and the checks of [signing in through an identity provider](access/identity-providers.md). | `main` |
| Server to object store | Objects, sealed where their kind asks for it | The store's credential; see [Blobs](blob/index.md). | `main` |
| Server to database | The application login, or the read login for read-only work | `CheckApplicationLogin` at start; `org_wall` on every row. | `main` |
| Deletion sweep to database | The erase login, for the ledger of an Organization being deleted | `OpenErase` refuses any other login with `ErrNotErase` and holds it to `CheckApplicationLogin`; its grants allow reading and deleting the ledger only; `org_wall` and the trigger `kernel.ledger_erasable` hold its deletes to the bound Organization while it is being deleted. | `main` |
| Host commands to database | The owner login | `migrate`, `create-organization`, `owner-token` and `storage-adopt` take it, from the host, and no running server does; `Migrate` refuses any other login with `ErrNotOwner` and an owner that can switch row-level security off with `ErrOwnerTooPowerful`. | `main` |
| Backup job to database | The backup login | It reads every Organization's rows, and every database of the server it may connect to; see [Back up and restore](../guide/backup-and-restore.md). Sealed values stay sealed. | `main` |

```mermaid
%% alt: A caller of another Organization is stopped by the authorizer, and a defective query is stopped by the policy.
sequenceDiagram
  participant C as caller of Organization A
  participant S as kernel/api
  participant T as tenancy.InOrg
  participant P as PostgreSQL
  C->>S: GET object of Organization B
  S->>S: Authorizer asked, even for a missing Organization
  S-->>C: 404 not_found, the answer for a missing Organization
  Note over S,P: if a handler asked the database anyway
  S->>T: InOrg(scope of A)
  T->>P: set launchway.org = A, then query for a row of B
  P-->>T: no row, org_wall hides it
```

*Figure: The database policy answers for a row of another Organization even when the layers above it are wrong.*

## Known limits

| Limit | State | Consequence |
|---|---|---|
| Rate limits are in the memory of one server. | The limiter is a token bucket per server (`api`). | A client that spreads requests over servers gets each server's budget. |
| The Organization's `requests_per_minute` limit is stored and not read (`running_jobs` is held by the job queue, `storage_bytes` by the object store). | The API limiter uses buckets set for the whole server. | An Organization's own request limit changes nothing. |
| Only some data is encrypted at rest by the platform. | `kernel/crypt` seals database values classed secret, personal or customer content with a data key of their Organization; the identity part's values are sealed under the directory's key; the object store seals the bytes of the kinds that ask for it. Other columns and the ledger's facts are stored as PostgreSQL holds them. | Protection of everything else depends on the disks and the database of the deployment. |
| Git repositories on disk are not encrypted. | Git reads and writes plain files, and the platform does not seal them. | Encrypt the volume they are on; whoever can read that disk, or a copy of it, can read every repository on it. |
| The one key provider is a keyring file. | The keys that wrap the data keys are read from a file only its owner may read (`-keyring-file`); no outside key service is connected. | Whoever can read that file and the database can open the sealed values. |
