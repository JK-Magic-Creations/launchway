---
title: "Members: inviting and removing"
level: architecture
status: in-development
question: "How does a person become a member of an Organization, what does removing them end, and who may do either?"
---

# Members: inviting and removing

**Question.** How does a person become a member of an Organization, what does removing them end, and who may do either?

**Up:** [People and Organization operations](people.md)  
**Down:** [Invite and remove members](../../guide/manage-members.md) · [People and Organizations reference](../../reference/people-and-organizations.md) · [Data inventory](../../reference/data-inventory.md)

Status: building. The API and the web application do all of it. The command line and MCP list members and invitations only; see [What the command line still needs](#what-the-command-line-still-needs).

## Problem and scope

An Owner must be able to let a person in without knowing anything secret about them, and to shut them out at once. A person can belong to several Organizations with the same passkeys, so what an Organization ends is only what the person had in it.

In scope: invitations of members, the name a member goes by, changes of role, removal, what a removed member leaves behind, and their name afterward. Out of scope: the first Owner's invitation and the recovery of a passkey ([People](people.md)), roles other than `owner`, `maintainer`, `developer` and `viewer`, and erasing a person.

Terms used exactly. A **person** has passkeys and SSH keys. A **member** is a person's place in one Organization, with an id, a role and a name of its own. A **former member** is one who was removed and whose name is still kept.

## Invariants

| Id | Property | Enforced by | Test |
|---|---|---|---|
| IAM-72 | A member is invited by a link that works once, for 72 hours. A wrong, used, withdrawn, replaced and ended link are refused alike. The secret is in the fragment of the link and then in the body of a request, never in an address; the server stores only its sealed verifier and shows the link once | Code (`InviteMember`, `readInvitation`); database (`kernel.member_invitations`) | `TestALinkThatEndedIsRefusedLikeAWrongOne`, `TestARetryOfAnInvitationIsAnsweredWithoutItsLink` |
| IAM-73 | Inviting, withdrawing, changing a role, removing and forgetting need `member.manage`, a session of a person, and a passkey used in the last 300 seconds. A provider's word is not a passkey, an API token is not a session, and an agent never decides | Contract (`x-launchway-step-up`, safety `decision`); code (`managesMembers`) | `TestOnlyAnOwnersPasskeyManagesInvitations`, `TestAProvidersWordInvitesNobody`, `TestWhoMayNotRemoveOrDemoteAMember` |
| IAM-74 | Nobody acts beyond their own role: the caller's role, read under the lock, must hold every right of the role they give, take or remove. The permission alone lets nobody make, demote or remove an Owner. Only an Owner has a former member's name forgotten | Code (`mayChange`, `inviter`) | `TestManagingMembersDoesNotReachBeyondTheCallersOwnRole` |
| IAM-75 | The last Owner is never removed, nor an Owner without whom no Owner could sign in. Two removals in one Organization run one after the other, and the second reads what the first left | Code (`RemoveMember`, `ownersKeepWayIn`); database (`LockOwners`, `FOR UPDATE`) | `TestTwoOwnersWhoRemoveEachOtherLeaveOne`, `TestAnOwnerIsNotRemovedWhenNobodyElseCouldSignIn` |
| IAM-76 | A removal ends, in one transaction, the member's sessions in the Organization, their API tokens, their links to accounts at its providers, the invitations they made, the join codes they issued, and the membership. Within 2 seconds no server serves them anything of it, and a Git transfer that is running stops, over HTTPS and over SSH. An open event stream, which carries no data of the Organization, ends within 45 seconds | Code (`RemoveMember`, `untie`, `watchAccess`) | `TestARemovedPersonOpensNothingWithinTwoSeconds`, `TestARemovedMemberOpensNothingOnAnyServer`, `TestATransferIsEndedWhenItsCallersAccessEnds`, `TestJoinCodesEndWithWhoIssuedThem` |
| IAM-77 | A removal in one Organization changes nothing in another. The person's passkeys and SSH keys are theirs and stay, until they have been in no Organization for 24 hours (IAM-36) | Code (`MarkUnattached`) | `TestARemovedMemberStaysInTheirOtherOrganizations` |
| IAM-78 | No entry of the audit trail holds a member's name. Names are in `kernel.member_names` alone, sealed. A former member's name goes after 365 days, sooner when an Owner asks, and with the Organization | Code (`SweepMembers`, `ForgetFormerMember`) | `TestAFormerMembersNameIsKeptAYearOrForgottenSooner` |
| IAM-79 | A member of the origin `host` is changed or removed by the host alone. In everything else they are an Owner like any other, and count as one | Code (`ErrHostMade`); database (`members_host_owner_only`) | `TestAnOwnerTheHostMadeDoesAllAnOwnerDoes` |
| IAM-80 | Nothing is made beside a removal or a demotion. The member who makes a change is read and held in its transaction, with their session or token, so the removal waits for it and ends what it made, or came first and refuses it | Code (`HoldCaller`, `byMember`); database (`HoldMember`, `FOR KEY SHARE`) | `TestWhatIsMadeBesideARemovalIsNotMade`, `TestTheHoldKnowsADemotionAndARemoval`, `TestTheHoldKnowsTheEndOfASessionAndOfAToken` |
| IAM-81 | The Organization that invites learns nothing of who the person was before: an acceptance leaves the same entries with a new passkey and with one they had | Code (`acceptIn`, `acceptHeld`) | `TestTheTrailDoesNotSayThatAPersonHadAPasskeyBefore` |
| IAM-82 | Nothing is done with a session that has ended: every change a member or an operator makes holds its session in its own transaction, so the end of the session waits for the change or refuses it. A step-up that ran out while the change waited is asked for again | Code (`HoldCaller`, `byMember`, `byOperator`, `HoldOperator`); database (`HoldPersonSession`, `HoldSession`, `FOR KEY SHARE`) | `TestWhatIsDoneBesideTheEndOfASessionIsNotDone`, `TestTheEndOfASessionWaitsForItsChange`, `TestSessionsEndBesideChangesWithoutADeadlock`, `TestAnOperatorWhoSignedOutChangesNothing` |

## Mechanism

**Joining.** The page `/join` takes the secret out of the address and sends it in a body. It shows the Organization, the role and the name (`readInvitation`), and offers three ways: a new passkey, a passkey the person has, and an account at a provider that is on. Each uses the invitation and makes the member in one transaction. A person who is a member already is refused, and the invitation stays open.

**Removing.** `RemoveMember` is the one place in the code that deletes a member. Its order matters:

1. Lock the Owners, then the member's row. Everything that changes a member, or makes something in their name, takes these locks in this order, so it either ends before the removal or finds no member.
2. Check the caller's role, the host's mark, the last Owner, and that an Owner who can sign in is left. The last is asked before anything is deleted, because afterward nobody could tell who had a way in.
3. End the tokens, the invitations, the open join codes and the links. A join code without a recorded maker stays open until it runs out, 7 days at most, and the question before the removal says when there is one.
4. Delete the membership, end the sessions of this Organization, and mark the person if it was their last one. The membership goes before the member: the database lets the application's login untie only a member it can see.
5. Delete the member, date the name, and record `access.member.removed` with the counts of what ended.

The feed of the identity part tells the other servers, as for a change of role (IAM-29).

**A running transfer.** The Git role asks every 500 milliseconds whether the caller may still do what the transfer does, and ends the transfer when they may not. A read of a public repository uses no right and is not watched.

When the question cannot be answered, because the database is out of reach or too busy, the transfer goes on for 25 to 30 seconds after the last good answer and is then ended, as if the answer were no. Each transfer draws its own time in that range, so that they do not all end, and start again, at one moment. A clear no ends it at once. A server that has lost the database trusts its memory for 2 seconds first. So on such a server the transfer of a person removed at that moment can go on for up to 33 seconds. A push that is being sent is also asked every 2 seconds whether the rules of the repository still allow it. One such question may take 10 seconds, and the end is looked at when it returns, so when the rules cannot be read a push can go on for up to about 42 seconds. It is then ended, never let through.

The answer comes from memory for a token this server read less than 30 seconds ago. For an older token, an SSH key and a deploy key, each question is one small read of the database, so 300 long clones make about 600 reads a second.

**The caller of a change.** The door asks what the caller may do three times: when the request comes in, once its body is read, and in the transaction of the change. The last answer comes from the database, not from memory, and locks the member's row for the length of the transaction. For a change of members or of identity providers it locks the Owners before that, in the order of a removal. A change a person makes to their own account does the same in its own transaction, and so does an operator's change with the operator's row.

**The session of a change.** The same transaction holds the session the change came with (`FOR KEY SHARE`), and refuses one that has ended or expired with `unauthenticated`, and a step-up that has run out with `step_up_required`. Everything that ends a session takes its row `FOR UPDATE`. So a sign-out, a session ended from another device, a recovery, a removal and a connection turned off each wait for a change that the session is making. Once the end of a session is answered, nothing more comes of that session.

**The order of the locks.** Every transaction takes what it needs in this order: the Owners, the member, the person, the connection the session came through, the session. For an operator it is the operator, the passkey, the session. A change that locks the Owners takes its caller's member `FOR UPDATE` from the start, because it may be the member it removes. What ends several sessions locks them in the order of their ids. The sweep of old sessions passes over a row that is held.

**A sign-in beside a change of members.** A person signs in with a browser that may still hold another person's session, which the sign-in ends: a shared browser. Whatever ends a session takes its person first, so the sign-in takes that person before its own, and beside a removal made with that session it waits holding nothing the removal needs. Two orders are left that can cross: two such sign-ins, each in the other's browser, and a removal made from one of a person's browsers beside a sign-in in another of them that holds the session of whom they remove. PostgreSQL ends one of the two for the deadlock. So every transaction that starts a session (a sign-in, a recovery, an acceptance, the end of a trip to a provider) is run again, up to 5 more times: it reads everything anew, and whoever signed in notices nothing but a wait of about a second. When PostgreSQL ends the removal instead, it is answered as `conflict`, nothing has changed, and trying again succeeds.

**A limit of its own.** A sign-out and the end of a session from another device are counted apart from the caller's other requests: 1 a second, a burst of 30, for each caller and server. A program that uses up what a person may do cannot keep them from ending its session.

**Many changes at once.** The end of a session waits for the changes that hold it. Changes that overlap without a gap, with one that starts before the last one ends, can keep it waiting until the request runs out of time (15 seconds). It is then answered as an error, never as done. This takes many programs that use one session at the same time.

**What stays.** Service accounts and their tokens, deploy keys, Station pools, Stations and connections to identity providers belong to the Organization and go on working. The question before a removal lists the ones the member made (`listMadeByMember`), because the person may know their secrets. A service account, a pool or a Station made before the maker was recorded has none: the list then says so and points to the audit trail. It never guesses.

A Station takes its maker from the join code it joined with. It does not stop because that member left: it is a machine of the Organization, and its work would stop with it. The question lists each one with a button that revokes it (`revokeStation`). A Station from before 0082, or from a code without a maker, is told as not recorded.

## Failure modes

| Situation | What happens | Error value |
|---|---|---|
| The last Owner, or the last who can sign in | Nothing changes | 409 `conflict` |
| A member the host's command made | Nothing changes | 422 `unprocessable` |
| A role beyond the caller's | Nothing changes | 422 `unprocessable` |
| No passkey used in the last 300 seconds | Nothing changes | `step_up_required` |
| Someone removed them already | Nothing changes | 404 `not_found` |

## Limits

| Limit | Value | Source |
|---|---|---|
| Invitations of an Organization at once | 100 | `access.MaxInvitations` |
| Length of a member's name | 80 characters | contract, `MemberInvite` |
| Keeping a former member's name | 365 days | `access.FormerNameKept` |
| Time between two checks of a running transfer | 500 milliseconds | `accessEvery` in `modules/git/role/stream.go` |
| Time a running transfer goes on without an answer | 25 to 30 seconds | `accessKept`, `accessSpread` in `modules/git/role/stream.go` |
| End of an open event stream | 30 seconds to the check, and up to 15 to the heartbeat that makes it | `recheck-ms`, `heartbeat-ms` of `watch` |

## Trade-offs

- **The name in a table of its own.** Rejected: a column of `kernel.members`, which every request reads, and a second table for those who left. One table means one place to delete a name from.
- **A person's keys stay for a day.** Rejected: deleting them with the last membership. A person invited again the same day keeps their passkey. They open nothing meanwhile.
- **The maker is an id with no reference.** Rejected: a foreign key to the member. What was made outlives its maker, and a reference would lock the table every request reads.

## What the command line still needs

Changing members needs a person who has just used a passkey. An API token cannot say that, so the command line cannot do it yet. The next piece is a sign-in of the command line through the browser:

- **A session of its own.** The command line opens the browser at a page of the installation. The person sees what asks, and on which computer, and allows it with a passkey. The command line receives a short session through a one-time code, bound to a secret it made itself (PKCE), so a copied address gives nobody a session.
- **A fresh passkey for a decision.** When the server answers `step_up_required`, the command line opens the page again for that one proof, as the web application does in place.
- **The same limits as a browser's session:** one Organization, listed and revocable in **Your account**, ended by a removal, never written to a log.
- **MCP uses the same session** when a person drives it. An agent with a token of its own is still refused every decision.

## Verification

Integration tests against PostgreSQL: `kernel/access/invitations_test.go`, `kernel/access/removal_test.go`. On the composed server, with the real Git and OpenSSH clients: `cmd/server/member_removal_test.go`, `cmd/server/host_owner_test.go`. Pages: `web/src/pages/organization/removal.test.tsx`.

## Known limits

- A member the host's command made cannot be removed; a command of the host for it is not built.
- A viewer cannot leave by themselves: they ask an Owner.
- What a removed person copied, a clone or the secret of a deploy key, they still have. Replace the secrets they knew.
