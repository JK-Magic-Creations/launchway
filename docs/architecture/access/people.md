---
title: "People and Organization operations"
level: architecture
status: in-development
branch: access2
question: "How does an operator open and close an Organization, and how do its people sign in and get rights in it?"
---

# People and Organization operations

**Question.** How does an operator open and close an Organization, and how do its people sign in and get rights in it?

**Up:** [Organizations and their people](../../concepts/organization-people.md)  
**Down:** [People and Organizations reference](../../reference/people-and-organizations.md) · [Create an Organization](../../development/create-an-organization.md) · [First run of an Owner](../../development/owner-first-run.md)

## Problem and scope

In scope: the operator's operations on Organizations (`kernel/orgs`), and the people of an Organization in the identity part (`kernel/access`): the first Owner's invitation, person sign-in, person sessions, the person's own account, the permission catalog, the `Authorizer` for members, the host's recovery code for a person, and the deletion participant `access`.

Out of scope: inviting members other than the first Owner, roles other than `owner` and `viewer` in the database, the erasure of a person, passwords, Stations and agents. The operator's own sign-in is on [Operator access](index.md).

The callers are the API server, for every request; the server's wiring, which makes the services; and the host command `recovery-code`.

## Invariants

| Id | Property | Enforced by | Test |
|---|---|---|---|
| IAM-22 | Every route that needs a credential names one kind, `operator` or `person`. A route of an operator reads only `__Host-lw_operator`, a route of a person only `__Host-lw_session`; a session of the other kind under the right name is no session, and every refusal is the same 401 as no cookie. A request with both cookies acts as the kind the route names | Contract lint (`credential`); code (`api.Credential`, `Authenticate`, `session`) | `TestEachRouteReadsOnlyTheCookieOfItsKind`, `TestLintRefusesEachWayTheDocumentIsNotGoodEnough` |
| IAM-23 | Every change to a member, an invitation or a person session of an Organization is recorded in that Organization's ledger in the same transaction, naming the member (`ActorPerson`, the member's id) or the operator; a transaction that changes and records nothing is refused | Code (`inOrg`, `errUnrecorded`, `Recorder.Record`); database (`kernel.refuse_unrecorded` on people, passkeys and memberships) | `TestAnInvitationMakesTheFirstOwnerOnce`, `TestAPersonRecoveryCodeReplacesThePasskeysAndEndsTheSessions` |
| IAM-24 | The `Authorizer` allows an operator's session only on a route outside every Organization that names a permission; a person's session only on a route outside every Organization that names none, or on a route of the session's own Organization whose permission the member's role holds in the catalog. Anything else is refused: `not_found` inside an Organization, `forbidden` outside | Code (`Authorize`, `authorizeMember`); contract lint (`permission`, `permissions`) | `TestTheAuthorizerHoldsAPersonToTheirOrganizationAndRole` |
| IAM-25 | An invitation is used once, by the first registration that finishes; the next invitation the operator issues voids the live one; once the Organization has a member, no first Owner's invitation is issued or accepted | Code (`issueIn`, `acceptIn`); database (`UseInvitation` needs `live`, unique `live`) | `TestAnInvitationMakesTheFirstOwnerOnce`, `TestAFirstOwnersInvitationIsVoidedByTheNextAndNoneOnceThereIsAMember` |
| IAM-26 | An expired, wrong, voided or unknown invitation, or one of an Organization that does not exist, is refused with the same 401 after the same work; wrong tries never void it; each address has `CodeTriesFree` (5) tries, then one each `CodeAddressEvery` (10 seconds); it lives `InvitationLife` (72 hours) | Code (`checkInvitation`, `inviteTries`) | `TestAnInvitationIsRefusedTheSameWayWhateverIsWrong` |
| IAM-27 | The secret of an invitation reaches no log, no trail entry and no ledger entry, and only its sealed verifier is stored, under the Organization's key | Code (`issueIn` seals with `keys.Seal`); database (`verifier_sealed` check) | `TestTheSecretOfAnInvitationIsNeverWrittenDown` |
| IAM-28 | A member's sign-in names the Organization; an Organization that does not exist, a person who is not its member and an unknown passkey are refused the same way, after a verification against a key nobody holds | Code (`StartMemberSignIn`, `signInIn`, `assertPerson`) | `TestAMemberSignsInToTheirOrganizationOnly` |
| IAM-29 | A change of a member's role writes a row of `kernel.person_feed` in its transaction; every server forgets the member's rights within 2 seconds of the commit, and a right read from the database is kept only while the feed is trusted, for at most `maxAge` (30 seconds), not when a drop happened while it was read, and within `RightsBudget` (4 MiB), the least recently used going first | Code (`ChangeRole`, `applyRowLocked`, `rights`) | `TestARoleChangeReachesEveryServerAndTheLastOwnerStays`, `TestTheMemoryOfRightsKeepsItsBudget` |
| IAM-30 | The last Owner of an Organization keeps the role: the change is `conflict`, and two changes at once run one after the other | Code (`ChangeRole`); database (`LockOwners`, `FOR UPDATE`) | `TestARoleChangeReachesEveryServerAndTheLastOwnerStays` |
| IAM-31 | A suspended Organization is read and not changed (`organization_suspended`), and its members sign in; once its deletion begins, no member signs in, every session bound to it is refused on every server within 2 seconds, and every route of its members' accounts is 401 | Code (`OrganizationGone`, `caller`, `roleOf`); door (`directory.Door.Org` serves no Organization being deleted) | `TestASuspendedOrganizationIsReadAndADeletedOneEndsItsSessions` |
| IAM-32 | The deletion participant `access` ends every person session bound to the Organization and removes its memberships before the sweep finishes | Code (`Participant`, `Erase`) | `TestASuspendedOrganizationIsReadAndADeletedOneEndsItsSessions` |
| IAM-33 | A person keeps at least one passkey: the removal of the last is `conflict`; adding or removing one needs a step-up of the last 300 seconds; a removed passkey signs in no more, and a revoked session is refused on every server within 2 seconds | Code (`RemoveMemberPasskey` locks the person's row); contract (`x-launchway-step-up`) | `TestAMembersLastPasskeyStays`, `TestAMemberAddsAPasskeyAndRemovesTheFirst`, `TestAMemberRevokesAnotherSessionAndSignsOut` |
| IAM-34 | A person recovery code, printed by `recovery-code -organization SLUG -member ID -reason TEXT` on the host, registers one passkey; its use removes every passkey the person had and ends every session of the person, and the Organization's ledger records the recovery | Code (`IssuePersonRecoveryCode`, `recoverIn`) | `TestAPersonRecoveryCodeReplacesThePasskeysAndEndsTheSessions` |
| IAM-35 | Only the identity part opens an Organization's transaction of the directory's door (`Door.Org`), and every write in it records | Rule `directory-org`; code (`inOrg`) | `TestBannedCallsHoldInRepository`, `TestAnOrganizationsTransactionServesItWhileActiveOrSuspendedAndNoLonger` |
| OPS-1 | An Organization is created once for an idempotency key: a retry with the key returns the same Organization and a new invitation link; the key with another slug is `conflict` | Code (`Create`, `admin.CreateParams.Key`) | `TestAnOperatorCreatesAnOrganizationOnceWithItsInvitation` |
| OPS-2 | A suspension or a resumption takes a reason from `Reasons()` and refuses any other before anything changes | Code (`step`) | `TestASuspensionTakesAReasonFromTheListAndTellsTheOrganization` |
| OPS-3 | Creation, suspension and resumption are entries of the installation's trail in the operator's name and of the Organization's ledger | Code (`admin.Operate`, `Recorder.Record`) | `TestAnOperatorCreatesAnOrganizationOnceWithItsInvitation`, `TestASuspensionTakesAReasonFromTheListAndTellsTheOrganization` |
| OPS-4 | A deletion a participant refuses changes nothing and answers `deletion_refused` with the participant's reason; a deletion that begins stops the members' sessions; its status is done only once the sweep finished | Code (`BeginDeletion`, `DeletionStatus`) | `TestADeletionIsRefusedWhileAParticipantRefusesAndFollowedToItsEnd`, `TestTheOperatorsRoutesChangeTheStateOfAnOrganization` |
| OPS-5 | The operator issues the first Owner's invitation again only while the Organization has no member; otherwise `has_members` | Code (`ReissueInvitation`) | `TestTheFirstOwnersInvitationIsIssuedAgainOnlyWithoutMembers` |

## Components

| Component | Path | Responsibility |
|---|---|---|
| `orgs.Service` | `kernel/orgs/orgs.go` | Create, list, suspend, resume and delete Organizations; issue the first Owner's invitation again |
| Operator handlers | `kernel/orgs/module.go`, `contract.yaml` | The operator's routes under `/v1/operator/organizations` |
| People | `kernel/access/people.go` | Invitations, acceptance, member sign-in, person sessions |
| Members | `kernel/access/member.go` | Recovery, the person's account, step-up, passkeys, roles |
| Rights | `kernel/access/rights.go` | The `Authorizer` and the bounded memory of members' rights |
| Participant | `kernel/access/participant.go` | Ends sessions and memberships of a deleted Organization |
| Feed | `kernel/access/feed.go` | Reads `kernel.access_feed` and `kernel.person_feed` every second |
| `directory.Door.Org` | `kernel/tenancy/directory` | One transaction over the global tables and one Organization's walled tables |

```mermaid
%% alt: The operator's routes call the Organization service, which creates the Organization in the cell, seals its key and asks the identity part for the invitation; the identity part opens the directory's door for one Organization, records in its ledger, and seals with the key service.
flowchart LR
  API["api.Server"] -- "operator routes" --> O["orgs.Service"]
  API -- "person routes, Authorize" --> A["access.Service"]
  O -- "Create, Suspend, BeginDeletion" --> C["admin.Cell"]
  O -- "Provision" --> K["crypt.Service"]
  O -- "IssueFirstOwnerInvitation, OrganizationGone" --> A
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

1. `orgs.Service.Create` runs `admin.Cell.Create` with the idempotency key, `crypt.Service.Provision` for the Organization's key, records `orgs.organization.created`, then `access.Service.IssueFirstOwnerInvitation`.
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
| `kernel.people` | no | `handle_sealed` is an envelope |
| `kernel.person_passkeys` | no | unique `credential` |
| `kernel.memberships` | no | primary key `(person_id, organization_id)`; unique `(organization_id, member_id)` |
| `kernel.person_sessions` | no | `verifier_sealed` is an envelope |
| `kernel.person_codes` | no | unique `live`: one live code |
| `kernel.person_feed` | no | `txid` of the writing transaction |
| `kernel.members` | yes | `role IN ('owner', 'viewer')` |
| `kernel.invitations` | yes | unique `live`; `verifier_sealed` is an envelope |

## Failure modes

| Situation | What happens | Error value | Test |
|---|---|---|---|
| A wrong, expired or used invitation | Refused, the invitation is not voided | 401 `unauthenticated` | `TestAnInvitationIsRefusedTheSameWayWhateverIsWrong` |
| A sixth wrong try from one address within 10 seconds | Refused without a comparison | 401 `unauthenticated` | `TestAnInvitationIsRefusedTheSameWayWhateverIsWrong` |
| The last Owner made a viewer | Nothing changes | 409 `conflict` | `TestARoleChangeReachesEveryServerAndTheLastOwnerStays` |
| A change in a suspended Organization | Nothing changes | 409 `organization_suspended` | `TestASuspendedOrganizationIsReadAndADeletedOneEndsItsSessions` |
| A participant refuses a deletion | Nothing changes | 409 `deletion_refused` | `TestADeletionIsRefusedWhileAParticipantRefusesAndFollowedToItsEnd` |
| A first Owner's invitation for an Organization with members | None is issued | 409 `has_members` | `TestTheFirstOwnersInvitationIsIssuedAgainOnlyWithoutMembers` |
| The removal of the last passkey | Nothing changes | 409 `conflict` | `TestAMembersLastPasskeyStays` |

## Limits

| Limit | Value | Source |
|---|---|---|
| Life of an invitation | 72 hours | `access.InvitationLife` |
| Free tries of an address | 5, then one each 10 seconds | `CodeTriesFree`, `CodeAddressEvery` |
| Memory of rights on a server | 4 MiB | `access.RightsBudget` |
| Life of a right in memory | 30 seconds | `maxAge` |
| Sessions ended per batch of the participant | 500 | `eraseBatch` |
| Live person recovery codes in the installation | 1 | unique `kernel.person_codes.live` |

## Trade-offs

- **A global table of memberships.** Rejected: a blind index of the person inside each Organization's walled rows. The sign-in must find the member from the passkey before the Organization's transaction, and an index sealed per Organization cannot be searched across them. Cost: the installation knows which random person id is a member of which Organization, with no name or address.
- **The link in the fragment.** Rejected: a query parameter or a path segment, which a server log, a proxy and a referrer keep. Cost: the link needs a page that reads the fragment and posts it once.
- **Owner and Viewer only.** The catalog names more roles, and the database allows these two. Cost: further roles need a migration.
- **Ledger notes after the state change.** The trail entry of a suspension is in the transaction of the change; the Organization's ledger note is written in the next one. Cost: a crash between them leaves the note out until the operator repeats the step.

## Verification

Integration tests against PostgreSQL: `kernel/access/people_test.go`, `kernel/orgs/orgs_test.go`, `kernel/orgs/module_test.go` (the operator's routes through the API server, with a stand-in for the operator's sign-in), `kernel/tenancy/directory/directory_test.go`. Unit: `kernel/api/contract/lint_test.go`, `kernel/access/rights_test.go`. Rules: `tools/archtest` (`directory-door`, `directory-org`). Not tested: a browser driving the link page, which does not exist.

## Known limits

- No web page reads the link: `/join` is not built, so the steps of [First run of an Owner](../../development/owner-first-run.md) are API calls.
- Only the first Owner is invited. A second member, and a role change other than between `owner` and `viewer`, is not offered.
- A sole Owner who loses the only passkey cannot get back in from inside the product: only a recovery code printed on the host restores access.
- A person whose last membership ends keeps their passkeys; erasing a person is not built.
- One live person recovery code exists in the whole installation at a time.
