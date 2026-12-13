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

The column "Where" names the branch that holds the control. `main` is the main branch. The branches `api` and `web-gates` hold code that is reviewed and not merged.

## Assets

| Asset | Where it lives | What protects it |
|---|---|---|
| The rows of each Organization | PostgreSQL, tables with an `org_id` column | The `org_wall` policy and the door; see [Wall](tenancy/wall.md). |
| The audit record of changes | `kernel.record_entries`, `kernel.cell_entries` | Written in the transaction of the change it records; the trail of the cell goes to `kernel.cell_entries` and the entries of an Organization to `kernel.record_entries`, both insert only by grant (see [Entry ledger](ledger/index.md)); neither is tamper-evident yet. |
| Credentials of the program | The database address and the cursor-signing keys, read from files by `cmd/server` | Not logged; the API logger receives no header and no body. |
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
| Script injected into the web page. | Any text that reaches the page. | `quality/web/csp.json` sets no inline script or style, trusted types with one policy and `default-src 'none'`, and the terminal runs in a frame with an opaque origin and `connect-src 'none'`. The policy is enforced only by the preview server of the browser gates; no deployed server sends it. | Gates `web-build`, `web-security`, `web-e2e` and `web-accessibility` (a policy violation fails the page view). | `web-gates` |

## Trust boundaries

```mermaid
%% alt: Each crossing between the browser, the terminal frame, the server, PostgreSQL and a Station is labeled with what crosses it.
flowchart LR
  B["browser: main document"]
  F["terminal frame: opaque origin"]
  S["kernel/api"]
  D["kernel/tenancy, kernel/data"]
  P[("PostgreSQL")]
  MG["Migrate"]
  NET["network"]
  ST["Station (next)"]
  B -- "HTTP + credential" --> S
  B -- "MessageChannel, transferred once" --> F
  F -. "refused: connect-src 'none'" .-> NET
  S -- "InOrg(scope), through door.Org" --> D
  D -- "application login or read login" --> P
  MG -- "owner login" --> P
  D -- "erase login: the ledger of an Organization being deleted" --> P
  ST -- "outbound session (next)" --> S
```

*Figure: Every crossing of a trust boundary is a labeled call or login, and the page's own network access is refused.*

| Crossing | What crosses | Control | Where |
|---|---|---|---|
| Browser to server | HTTP request with a credential | Authentication, authorization, limits; the page's `connect-src 'self'`. | `api`, `web-gates` |
| Page to terminal frame | A `MessageChannel` transferred once | The frame has `sandbox="allow-scripts"` only, so no cookies, storage or page access. | `web-gates` |
| Server to database | The application login, or the read login for read-only work | `CheckApplicationLogin` at start; `org_wall` on every row. | `main` |
| Deletion sweep to database | The erase login, for the ledger of an Organization being deleted | `OpenErase` refuses any other login with `ErrNotErase` and holds it to `CheckApplicationLogin`; its grants allow reading and deleting the ledger only; `org_wall` and the trigger `kernel.ledger_erasable` hold its deletes to the bound Organization while it is being deleted. | `main` |
| Migration runner to database | The owner login | `Migrate` refuses any other login with `ErrNotOwner` and an owner that can switch row-level security off with `ErrOwnerTooPowerful`; nothing else uses the owner login. | `main` |
| Station to server | An outbound session | Not built; see [Stations](../concepts/next/stations.md). | Next |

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
| No production server serves `quality/web/csp.json`. | Only the preview server of the browser gates sends the policy. | Until a server sends the policy, the policy is proved against the preview and not against a deployment. |
| Rate limits are in the memory of one server. | The limiter is a token bucket per server (`api`). | A client that spreads requests over servers gets each server's budget. |
| Organization limits other than `running_jobs` are stored and not enforced (`running_jobs` is read by the job queue). | `storage_bytes` and `requests_per_minute` have a default and a table row; no code reads them. | The API limiter uses its own buckets, not the Organization's `requests_per_minute`. |
| No Authenticator or Authorizer is implemented. | `kernel/access` holds no code; the seams exist in `api`, and the server of `cmd/server` wires none. | Every request that needs a credential is refused; see [Identity and access](../concepts/next/identity-and-access.md). |
| No encryption at rest is built. | Rows and the ledger are stored as PostgreSQL holds them; `kernel/keys` holds no code. | Protection at rest depends on the disk and the database of the deployment. |
| No classification of data is built. | No column or row carries a sensitivity class. | Every walled row is protected the same way. |
| No key custody. | `kernel/keys` holds no code. | The database address and cursor keys are read from files named on the command line. |
