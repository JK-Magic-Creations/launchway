---
title: "People and Organization operations"
level: architecture
status: exists
question: "How does an operator open and close an Organization, and how do its people sign in and get rights in it?"
---

# People and Organization operations

**Question.** How does an operator open and close an Organization, and how do its people sign in and get rights in it?

**Up:** [Organizations and their people](../../concepts/organization-people.md)  
**Down:** [People and Organizations reference](../../reference/people-and-organizations.md) · [Create an Organization](../../development/create-an-organization.md) · [First run of an Owner](../../development/owner-first-run.md) · [Signing in through an identity provider](identity-providers.md)

## Problem and scope

In scope: the operator's operations on Organizations (`kernel/orgs`), and the people of an Organization in the identity part (`kernel/access`): the first Owner's invitation, person sign-in, person sessions, the person's own account, the permission catalog, the `Authorizer` for members, the host's recovery code for a person, and the deletion participant `access`.

Out of scope: inviting members other than the first Owner, roles other than `owner` and `viewer` in the database, the erasure of a person, passwords, Stations and agents. The operator's own sign-in is on [Operator access](index.md).

The callers are the API server, for every request; the server's wiring, which makes the services; and the host command `recovery-code`.

## Invariants

| Id | Property | Enforced by | Test |
|---|---|---|---|
| IAM-22 | Every route that needs a credential names one kind, `operator` or `person`. A route of an operator reads only `__Host-lw_operator`, a route of a person only `__Host-lw_session`; a session of the other kind under the right name is no session, and every refusal is the same 401 as no cookie. A request with both cookies acts as the kind the route names. A request with an `Authorization` header is not read as a cookie request at all: it is a bearer token's, served only where the route says so and never beside a session cookie, and its kind is the route's person (IAM-44). A person's ceremony is bound by `__Host-lw_person_ceremony`, an operator's by `__Host-lw_ceremony`, so starting one never cancels the other | Contract lint (`credential`); code (`api.Credential`, `Authenticate`, `session`, `PersonCeremonyCookie`) | `TestEachRouteReadsOnlyTheCookieOfItsKind`, `TestLintRefusesEachWayTheDocumentIsNotGoodEnough`, `TestAnOperatorsCeremonyDoesNotCancelAPersonsInTheSameBrowser` |
| IAM-23 | Every change to a member or an invitation of an Organization, and every passkey and session change a person makes through it, is recorded in that Organization's ledger in the same transaction, naming the member (`ActorPerson`, the member's id) or the operator; a transaction that changes and records nothing is refused. A session of another Organization that a new sign-in replaces in the same browser, and a recovery (IAM-34), are recorded in the other Organization through a notice in the same transaction. A person's passkey added or removed through one Organization is recorded there only, though the passkey signs in to all of them | Code (`inOrg`, `errUnrecorded`, `Recorder.Record`, `startPersonSession`, `Notify`); database (`kernel.refuse_unrecorded` on people, passkeys and memberships, added by a removing migration after the rollout of the build that makes the tables; a new installation has it from the start) | `TestAnInvitationMakesTheFirstOwnerOnce`, `TestAPersonRecoveryCodeReplacesThePasskeysAndEndsTheSessions`, `TestASessionReplacedFromAnotherOrganizationIsRecordedInItsOwn` |
| IAM-24 | The `Authorizer` allows an operator's session only on a route outside every Organization that names a permission; a person's session only on a route outside every Organization that names none, or on a route of the session's own Organization whose permission the member's role holds in the catalog; a session bound to another Organization holds nothing, whatever member id it carries; an API token, on a route of the Organization it is bound to, only a permission both its grant and its holder's current role hold (IAM-45), and never a route outside an Organization. Anything else is refused: `not_found` inside an Organization, `forbidden` outside | Code (`Authorize`, `authorizeMember`, `authorizeToken`); contract lint (`permission`, `permissions`) | `TestTheAuthorizerHoldsAPersonToTheirOrganizationAndRole`, `TestTheAuthorizerHoldsASessionToItsOrganization` |
| IAM-25 | An invitation is used once, by the first registration that finishes, also when two finish at once; the next invitation the operator issues voids the live one; once the Organization has a member, no first Owner's invitation is issued or accepted. When the browser that accepts holds a valid operator's session, the ledger's entry of the acceptance names that operator | Code (`issueIn`, `acceptIn`, `useInvitation`, `operatorOf`); database (`GetInvitation` `FOR UPDATE`, `UseInvitation` needs `live`, unique `live`) | `TestAnInvitationMakesTheFirstOwnerOnce`, `TestAFirstOwnersInvitationIsVoidedByTheNextAndNoneOnceThereIsAMember`, `TestTwoFinishesOfOneInvitationAtOnceMakeOneMember`, `TestAnOperatorWhoAcceptsAnInvitationThemselvesIsNamed` |
| IAM-26 | An expired, wrong, voided or unknown invitation, or one of an Organization that does not exist, is refused with the same 401 after the same work; wrong tries never void it; each address has `CodeTriesFree` (5) tries, then one each `CodeAddressEvery` (10 seconds); an invitation takes `InvitationTries` (50) wrong tries in all, from any address, then even its secret is refused; it lives `InvitationLife` (72 hours) | Code (`checkInvitation`, `checkIn`, `inviteTries`); database (`invitations.attempts`) | `TestAnInvitationIsRefusedTheSameWayWhateverIsWrong`, `TestAnInvitationTakesABoundedNumberOfWrongTriesInAll` |
| IAM-27 | The secret of an invitation reaches no log, no trail entry and no ledger entry, and only its sealed verifier is stored, under the Organization's key | Code (`issueIn` seals with `keys.Seal`); database (`verifier_sealed` check) | `TestTheSecretOfAnInvitationIsNeverWrittenDown` |
| IAM-28 | A member's sign-in names the Organization; an Organization that does not exist, a person who is not its member, an unknown passkey and an assertion whose user handle is not the passkey's person's are refused the same way, after the same work: the passkey is looked up and verified (against a key nobody holds when it does not exist) and the membership looked up, in a transaction of the installation, before the Organization's transaction is opened for a member only. A refused finish spends a try of its address (`CodeTriesFree`, then one each `CodeAddressEvery`, as for host codes); a finish beyond them is refused without a comparison, and a sign-in that succeeds spends nothing. A passkey's counter must grow | Code (`StartMemberSignIn`, `FinishMemberSignIn`, `verifyPerson`, `membershipOf`, `signInTries`); benchmark (`BenchmarkAMemberSignInTakesAsLongWhetherTheOrganizationExists`, run before changing the sign-in) | `TestAMemberSignsInToTheirOrganizationOnly`, `TestAMemberSignInWithAnotherUserHandleIsRefused`, `TestAMemberSignInIsSlowedAddressByAddress`, `TestAMemberSignInNeedsAGrowingCounter` |
| IAM-29 | A change of a member's role writes a row of `kernel.person_feed` in its transaction; every server forgets the member's rights within 2 seconds of the commit, and a right read from the database is kept only while the feed is trusted, for at most `maxAge` (30 seconds), not when a drop happened while it was read, and within `RightsBudget` (4 MiB), the least recently used going first | Code (`ChangeRole`, `applyRowLocked`, `rights`) | `TestARoleChangeReachesEveryServerAndTheLastOwnerStays`, `TestTheMemoryOfRightsKeepsItsBudget` |
| IAM-30 | The last Owner of an Organization keeps the role: the change is `conflict`, and two changes at once run one after the other | Code (`ChangeRole`); database (`LockOwners`, `FOR UPDATE`) | `TestARoleChangeReachesEveryServerAndTheLastOwnerStays` |
| IAM-31 | A suspended Organization is read and not changed (`organization_suspended`), and its members sign in; the step that begins its deletion writes a row of `kernel.person_feed` in its own transaction, so from its commit no member signs in, every session bound to it is refused on every server within 2 seconds, and every route of its members' accounts is 401 | Code (`OrganizationGoneIn` through `admin.Cell.BeginDeletionAlso`, `caller`, `roleOf`); door (`directory.Door.Org` serves no Organization being deleted) | `TestASuspendedOrganizationIsReadAndADeletedOneEndsItsSessions` |
| IAM-32 | The deletion participant `access` ends every person session bound to the Organization and removes its memberships before the sweep finishes; a person left a member of no Organization is marked in the same transaction | Code (`Participant`, `Erase`, `MarkUnattached`) | `TestASuspendedOrganizationIsReadAndADeletedOneEndsItsSessions`, `TestAPersonWithNoMembershipIsRemovedADayLater` |
| IAM-33 | A person keeps at least one passkey: the removal of the last is `conflict`; adding or removing one needs a step-up of the last 300 seconds; a removed passkey signs in no more, and a revoked session is refused on every server within 2 seconds | Code (`RemoveMemberPasskey` locks the person's row); contract (`x-launchway-step-up`) | `TestAMembersLastPasskeyStays`, `TestAMemberAddsAPasskeyAndRemovesTheFirst`, `TestAMemberRevokesAnotherSessionAndSignsOut` |
| IAM-34 | A person recovery code, printed by `recovery-code -organization SLUG -member ID -reason REASON` (or `-owner` in place of `-member` when the Organization has exactly one Owner) on the host as one line that starts with `lwc_`, registers one passkey. Its prefix is that of every code the host prints; it is told from a first-operator code by its length, because it carries its own id. Each person has their own live code: a new one voids only that person's, and wrong tries slow only that code. The reason is one of `lost_passkeys`, `compromised_passkey` and `other`; a note, when given, is sealed with the code and reaches no record. Its use removes every passkey the person had and ends every session of the person, and is recorded in the ledger of every Organization the person is a member of, in the same transaction: in each other one by a notice that names only that Organization's member. Each entry counts the passkeys removed and only the sessions that ended in its own Organization | Code (`IssuePersonRecoveryCode`, `recoveryIn`, `recoverIn`, `noticeElsewhere`, `SoleOwner`); database (unique `(person_id, live)`) | `TestAPersonRecoveryCodeReplacesThePasskeysAndEndsTheSessions`, `TestRecoveryCodesArePerPersonAndWrongTriesSlowOnlyTheirOwn`, `TestTheFirstOperatorSignsUpWithTheHostsCodeOnTheRealServer`, `TestAPersonRecoveryCodeStartsWithLwc` |
| IAM-35 | Only the identity part opens an Organization's transaction of the directory's door (`Door.Org`), and every write in it records, but two: the count of a wrong try of an invitation (`CountInvitationAttempt`), which is counted, not recorded one by one, as other refused steps are, and the use of an API token (`FlushTokenUse`), noted in memory and written once a minute to `kernel.token_use`, which is bookkeeping and records one counted entry when an hour closes (IAM-47); within the identity part only `kernel/access/internal/actor` puts an actor in the context, and only the delivery of notices (`kernel/access/internal/notice`) names an operator or the system without a session, with the name stored with the notice | Rules `directory-org`, `actor-context`, `actor-queued`; code (`inOrg`) | `TestBannedCallsHoldInRepository`, `TestDataBansRefuseViolationsAndPassCompliantCode`, `TestANoticeIsRecordedOnceInTheNameItWasQueuedIn`, `TestAnOrganizationsTransactionServesItWhileActiveOrSuspendedAndNoLonger`, `TestTheHomesOfTheDoorsOutOfTheWallArePinned` |
| IAM-36 | A person who is a member of no Organization any more is removed, with every passkey, session and recovery code, `UnattachedFor` (24 hours) after their last membership went, unless a membership arrives first; the removal is recorded in the installation's trail | Code (`RemoveUnattached`, run by `Sweep` once a minute); database (`ListUnattachedPeople` lists only people with no membership) | `TestAPersonWithNoMembershipIsRemovedADayLater` |
| OPS-1 | An Organization is created once for an idempotency key: a retry with the key returns the same Organization and a new invitation link, and its ledger says `orgs.organization.created` once; the key with another slug is `conflict` | Code (`Create`, `admin.CreateParams.Key`, `Also` runs on the insert only) | `TestAnOperatorCreatesAnOrganizationOnceWithItsInvitation` |
| OPS-2 | A suspension or a resumption takes a reason from `Reasons()` and refuses any other before anything changes | Code (`step`) | `TestASuspensionTakesAReasonFromTheListAndTellsTheOrganization` |
| OPS-3 | Creation, suspension and resumption are entries of the installation's trail in the operator's name and, through a notice written in the same transaction as the change, of the Organization's ledger: no change commits without its notice, and each notice is recorded once, in the operator's name, by whichever server delivers it first, also after a crash before any delivery | Code (`admin.CreateParams.Also`, `SuspendAlso`, `ResumeAlso`, `access.Notify`, `DeliverNotices`); database (`TakeOrgNotice` deletes the notice in the transaction that records it) | `TestEveryChangeOfAnOrganizationCommitsWithItsNoticeOrNotAtAll`, `TestANoticeCommittedBeforeACrashIsRecordedOnceLater`, `TestASuspensionTakesAReasonFromTheListAndTellsTheOrganization` |
| OPS-4 | A deletion a participant refuses changes nothing and answers `deletion_refused` with the participant's reason; a deletion that begins stops the members' sessions in the same transaction (IAM-31); its status is done only once the sweep finished | Code (`BeginDeletion`, `DeletionStatus`) | `TestADeletionIsRefusedWhileAParticipantRefusesAndFollowedToItsEnd`, `TestEveryChangeOfAnOrganizationCommitsWithItsNoticeOrNotAtAll`, `TestTheOperatorsRoutesChangeTheStateOfAnOrganization` |
| OPS-5 | The operator issues the first Owner's invitation again only while the Organization has no member; otherwise `has_members` | Code (`ReissueInvitation`) | `TestTheFirstOwnersInvitationIsIssuedAgainOnlyWithoutMembers` |
| OPS-6 | An operator, after a step-up, is shown the member ids of an Organization's Owners and nothing else about its members; the installation's trail records it in the operator's name, and the Organization's ledger through a notice in the same transaction | Code (`Owners`, `access.Service.Owners`); contract (`listOrganizationOwners`, `x-launchway-step-up`) | `TestAnOperatorSeesOnlyTheOwnersAndBothRecordsSaySo`, `TestTheOperatorsRoutesChangeTheStateOfAnOrganization` |
| OPS-7 | A notice whose delivery fails does not hold back the others: it is tried again after those that never failed, and after `NoticeTries` (10) failed tries it is parked: kept, counted, and not tried again until an operator acts. The ledger receives entries in the order they are delivered, which is the order of the changes unless a delivery failed; each delivered entry carries `changed_at`, the time of the change. The count of notices waiting, the age of the oldest and the count parked are told to the `Backlog` hook once a minute, logged as a warning when one is parked or the oldest waited `NoticeLateAfter` (5 minutes), and shown by `-check` | Code (`DeliverNotices`, `failed`, `Notices`, `watchNotices`); database (`ListOrgNotices` orders by `tries, id` and skips parked rows) | `TestANoticeThatFailsDoesNotHoldBackTheOthers`, `TestANoticeThatWaitsTooLongIsReportedLate`, `TestTheLoopParksANoticeThatFailsAndCountsIt` |

## Components

| Component | Path | Responsibility |
|---|---|---|
| `orgs.Service` | `kernel/orgs/orgs.go` | Create, list, suspend, resume and delete Organizations; issue the first Owner's invitation again |
| Operator handlers | `kernel/orgs/module.go`, `contract.yaml` | The operator's routes under `/v1/operator/organizations` |
| People | `kernel/access/people.go` | Invitations, acceptance, member sign-in, person sessions |
| Members | `kernel/access/member.go` | Recovery, the person's account, step-up, passkeys, roles |
| Rights | `kernel/access/rights.go` | The `Authorizer` and the bounded memory of members' rights |
| Participant | `kernel/access/participant.go` | Ends sessions and memberships of a deleted Organization |
| Notice delivery | `kernel/access/internal/notice` | Takes a queued notice and records it in its Organization's ledger in the name it was queued in |
| Feed | `kernel/access/feed.go` | Reads `kernel.access_feed` and `kernel.person_feed` every second |
| `directory.Door.Org` | `kernel/tenancy/directory` | One transaction over the global tables and one Organization's walled tables |

```mermaid
%% alt: The operator's routes call the Organization service, which creates the Organization in the cell, seals its key and asks the identity part for the invitation; the identity part opens the directory's door for one Organization, records in its ledger, and seals with the key service.
flowchart LR
  API["api.Server"] -- "operator routes" --> O["orgs.Service"]
  API -- "person routes, Authorize" --> A["access.Service"]
  O -- "Create, Suspend, BeginDeletion" --> C["admin.Cell"]
  O -- "Provision" --> K["crypt.Service"]
  O -- "IssueFirstOwnerInvitation, Notify, OrganizationGoneIn, Owners" --> A
  A -- "Org, Write, Read" --> D["directory.Door"]
  A -- "Seal, SealDirectory" --> K
  A -- "Record" --> R["records.Recorder"]
  C -- "Erase" --> P["access participant"]
```

*Figure: the Organization service never reads a member or a person: it asks the identity part, which alone opens the directory's door for an Organization (rule `directory-org`).*

## Mechanism

```mermaid
%% alt: The browser posts the link to start, receives a ceremony cookie and options, creates a passkey, and posts it to finish; the server checks the invitation under the Organization's key and makes the person, passkey, member, membership and session in one transaction with their ledger entries.
sequenceDiagram
  participant B as browser
  participant S as access.Service
  participant D as directory.Door
  B->>S: POST invitations/start {invitation}
  S->>D: Org(read): ReadInvitation, verifier
  S-->>B: options, ceremony cookie
  B->>S: POST invitations/finish {credential}
  S->>D: Org(write): UseInvitation, InsertPerson, InsertMember, InsertMembership
  D-->>S: ledger entries in the same transaction
  S-->>B: 204, __Host-lw_session
```

*Figure: the link travels once, in a request body; the finish needs only the ceremony cookie.*

1. `orgs.Service.Create` runs `admin.Cell.Create` with the idempotency key and, in its transaction, `access.Service.Notify` queues `orgs.organization.created` in `kernel.org_notices`; then `crypt.Service.Provision` makes the Organization's key, the name is set, the notices are delivered, and `access.Service.IssueFirstOwnerInvitation` issues the link. A suspension and a resumption queue their notice the same way; the identity part's loop delivers what is left every second.
2. `issueIn` voids the live invitation, stores the new one with `verifier_sealed` sealed under the Organization's key, and records `access.invitation.issued` naming the operator. The text is `lwi_` and 86 characters; the operator gets the link `ORIGIN/join#TEXT`.
3. The browser reads the text from the fragment, which no request carries, and posts it once to `startInvitation`. `checkInvitation` takes a try of the address, reads the invitation and compares its verifier; every refusal is `ErrUnauthenticated`.
4. `finishInvitation` takes the ceremony (`takePersonCeremony`), verifies the registration, and `acceptIn` uses the invitation and makes the person, the passkey, the member (`owner`), the membership and the session, recording each.
5. `startMemberSignIn` names the Organization by slug; `signInIn` verifies the assertion, finds the membership with `memberOf`, and starts a session bound to the Organization and the member.
6. `Authorize` reads the role through `rights.get`; a miss reads `GetMember` through `Door.Org` read-only, through at most the fallback places.
7. `ChangeRole` locks the Owners, refuses the last, sets the role, writes a `member_changed` feed row and records `access.member.role_changed`.

## Data model

```mermaid
%% alt: People, their passkeys, sessions, codes and ceremonies and the memberships are global; members and invitations are walled by org_id; a membership links a person to one member of one Organization.
erDiagram
  people ||--o{ person_passkeys : "person_id"
  people ||--o{ person_sessions : "person_id"
  people ||--o{ memberships : "person_id"
  memberships }o--|| members : "organization_id, member_id"
  members ||--o{ invitations : "org_id, member_id"
  people ||--o{ person_codes : "person_id"
```

*Figure: `members` and `invitations` are walled; the only link from a person to a member is the global `memberships`, by random ids.*

| Table | Walled | Constraint that carries an invariant |
|---|---|---|
| `kernel.people` | no | `handle_sealed` is an envelope; `unattached_at` marks a person with no membership |
| `kernel.person_passkeys` | no | unique `credential` |
| `kernel.person_ssh_keys` | no | unique `key_sha256` (the key's SHA256 fingerprint, unique among all people); a key's `key_type` from a closed list; adding or removing a row records an entry |
| `kernel.memberships` | no | primary key `(person_id, organization_id)`; unique `(organization_id, member_id)` |
| `kernel.person_sessions` | no | `verifier_sealed` is an envelope |
| `kernel.person_codes` | no | unique `(person_id, live)`: one live code per person; `reason` from a closed list; `note_sealed` is an envelope |
| `kernel.org_notices` | no | `kind` from a closed list; an operator's notice names the operator, the system's names nobody |
| `kernel.person_feed` | no | `txid` of the writing transaction |
| `kernel.members` | yes | `role IN ('owner', 'viewer')` |
| `kernel.invitations` | yes | unique `live`; `verifier_sealed` is an envelope; `attempts` counts wrong tries in all |

## Failure modes

| Situation | What happens | Error value | Test |
|---|---|---|---|
| A wrong, expired or used invitation | Refused, the invitation is not voided | 401 `unauthenticated` | `TestAnInvitationIsRefusedTheSameWayWhateverIsWrong` |
| A sixth refused member sign-in from one address within 10 seconds | Refused without a comparison, even with the right passkey | 401 `unauthenticated` | `TestAMemberSignInIsSlowedAddressByAddress` |
| A sixth wrong try from one address within 10 seconds | Refused without a comparison | 401 `unauthenticated` | `TestAnInvitationIsRefusedTheSameWayWhateverIsWrong` |
| An invitation tried wrong 50 times in all | Refused even with its secret; the operator issues a new one | 401 `unauthenticated` | `TestAnInvitationTakesABoundedNumberOfWrongTriesInAll` |
| A server stops after a change and before its notice is delivered | Another server, or the same one when it starts, records it once | none | `TestANoticeCommittedBeforeACrashIsRecordedOnceLater` |
| A notice whose facts cannot be read, or that the ledger refuses | Tried again after the others; parked after 10 failed tries, with a warning that names its kind and Organization; the others are delivered | none | `TestANoticeThatFailsDoesNotHoldBackTheOthers` |
| `recovery-code -owner` for an Organization with no Owner or more than one | No code; the host names the member with `-member` | exit 1 | `TestTheFirstOperatorSignsUpWithTheHostsCodeOnTheRealServer` |
| The last Owner made a viewer | Nothing changes | 409 `conflict` | `TestARoleChangeReachesEveryServerAndTheLastOwnerStays` |
| A change in a suspended Organization | Nothing changes | 409 `organization_suspended` | `TestASuspendedOrganizationIsReadAndADeletedOneEndsItsSessions` |
| A participant refuses a deletion | Nothing changes | 409 `deletion_refused` | `TestADeletionIsRefusedWhileAParticipantRefusesAndFollowedToItsEnd` |
| A first Owner's invitation for an Organization with members | None is issued | 409 `has_members` | `TestTheFirstOwnersInvitationIsIssuedAgainOnlyWithoutMembers` |
| The removal of the last passkey | Nothing changes | 409 `conflict` | `TestAMembersLastPasskeyStays` |

## Limits

| Limit | Value | Source |
|---|---|---|
| Life of an invitation | 72 hours | `access.InvitationLife` |
| Free tries of an address (invitations, recovery codes, refused member sign-ins) | 5, then one each 10 seconds | `CodeTriesFree`, `CodeAddressEvery` |
| Memory of rights on a server | 4 MiB | `access.RightsBudget` |
| Life of a right in memory | 30 seconds | `maxAge` |
| Sessions ended per batch of the participant | 500 | `eraseBatch` |
| Live recovery codes of a person | 1 | unique `kernel.person_codes (person_id, live)` |
| Wrong tries of an invitation in all | 50 | `access.InvitationTries` |
| Keeping a person with no membership | 24 hours | `access.UnattachedFor` |
| Notices delivered per pass | 100 | `noticeBatch` |
| Failed tries of a notice before it is parked | 10 | `access.NoticeTries` |
| Wait of the oldest notice before a warning | 5 minutes | `access.NoticeLateAfter` |
| People removed per sweep | 100 | `peopleBatch` |

## Trade-offs

- **A global table of memberships.** Rejected: a blind index of the person inside each Organization's walled rows. The sign-in must find the member from the passkey before the Organization's transaction, and an index sealed per Organization cannot be searched across them. Cost: the installation knows which random person id is a member of which Organization, with no name or address.
- **The link in the fragment.** Rejected: a query parameter or a path segment, which a server log, a proxy and a referrer keep. Cost: the link needs a page that reads the fragment and posts it once.
- **Owner and Viewer only.** The catalog names more roles, and the database allows these two. Cost: further roles need a migration.
- **A notice queue for the Organization's ledger.** Rejected: writing the Organization's ledger in the transaction of the state change, which is global work and cannot bind an Organization; and writing it in the next transaction, which a crash between the two loses. The notice is a row written with the change and deleted in the transaction that records it. Cost: the ledger can be up to a second behind the trail when the immediate delivery fails, and an entry whose delivery failed arrives after later ones, so the entry says when the change was made (`changed_at`).
- **Person ids kept operational.** The person id is a primary and a foreign key, and the classification rule never lets a key be personal: it travels into every index and plan. Each person id column says, in its note, that it is a pseudonymous reference to a person with no name or address beside it. Cost: an export of personal data finds the person through `kernel.people`, not through every table that names the id.

## Verification

Integration tests against PostgreSQL: `kernel/access/people_test.go`, `kernel/orgs/orgs_test.go`, `kernel/orgs/module_test.go` (the operator's routes through the API server, with a stand-in for the operator's sign-in), `kernel/tenancy/directory/directory_test.go`. Unit: `kernel/api/contract/lint_test.go`, `kernel/access/rights_test.go`. Rules: `tools/archtest` (`directory-door`, `directory-org`). Not tested: a browser driving the link page, which does not exist.

## Known limits

- No web page reads the link: `/join` is not built, so the steps of [First run of an Owner](../../development/owner-first-run.md) are API calls.
- Only the first Owner is invited. A second member, and a role change other than between `owner` and `viewer`, is not offered.
- A sole Owner who loses the only passkey cannot get back in from inside the product: only a recovery code printed on the host restores access.
- A person whose last membership ends is removed a day later (IAM-36); erasing a person at once, as an operation of its own, is not built.
- An operator who accepts a first Owner's invitation from a browser where they are not signed in is not seen: the ledger cannot tell that acceptance from anyone else's.
- An Organization whose only Owner lost every passkey, and whose host cannot be reached, has no way back.
- A parked notice is tried again only when an operator clears its `parked_at` and `tries` in the database, once the cause is fixed; no command does it yet.
- That a slug exists cannot be told from the time of a sign-in only as far as the benchmark measures: it is run by hand, not by the gate, because time on a shared machine is noisy.
