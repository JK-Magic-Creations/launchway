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

In scope: invitations of members, the name a member goes by, changes of role, removal, what a removed member leaves behind, and their name afterward. Out of scope: the first Owner's invitation and the recovery of a passkey ([People](people.md)), roles other than `owner` and `viewer`, and erasing a person.

Terms used exactly. A **person** has passkeys and SSH keys. A **member** is a person's place in one Organization, with an id, a role and a name of its own. A **former member** is one who was removed and whose name is still kept.

## Invariants

| Id | Property | Enforced by | Test |
|---|---|---|---|
| IAM-72 | A member is invited by a link that works once, for 72 hours. A wrong, used, withdrawn, replaced and ended link are refused alike. The secret is in the fragment of the link and then in the body of a request, never in an address; the server stores only its sealed verifier and shows the link once | Code (`InviteMember`, `readInvitation`); database (`kernel.member_invitations`) | `TestALinkThatEndedIsRefusedLikeAWrongOne`, `TestARetryOfAnInvitationIsAnsweredWithoutItsLink` |
| IAM-73 | Inviting, withdrawing, changing a role, removing and forgetting need `member.manage`, a session of a person, and a passkey used in the last 300 seconds. A provider's word is not a passkey, an API token is not a session, and an agent never decides | Contract (`x-launchway-step-up`, safety `decision`); code (`managesMembers`) | `TestOnlyAnOwnersPasskeyManagesInvitations`, `TestAProvidersWordInvitesNobody`, `TestWhoMayNotRemoveOrDemoteAMember` |
| IAM-74 | Nobody acts beyond their own role: the caller's role, read under the lock, must hold every right of the role they give, take or remove. The permission alone lets nobody make, demote or remove an Owner. Only an Owner has a former member's name forgotten | Code (`mayChange`, `inviter`) | `TestManagingMembersDoesNotReachBeyondTheCallersOwnRole` |
| IAM-75 | The last Owner is never removed, nor an Owner without whom no Owner could sign in. Two removals in one Organization run one after the other, and the second reads what the first left | Code (`RemoveMember`, `ownersKeepWayIn`); database (`LockOwners`, `FOR UPDATE`) | `TestTwoOwnersWhoRemoveEachOtherLeaveOne`, `TestAnOwnerIsNotRemovedWhenNobodyElseCouldSignIn` |
| IAM-76 | A removal ends, in one transaction, the member's sessions in the Organization, their API tokens, their links to accounts at its providers, the invitations they made, and the membership. Within 2 seconds no server serves them anything of it, and a Git transfer that is running stops, over HTTPS and over SSH | Code (`RemoveMember`, `untie`, `watchAccess`) | `TestARemovedPersonOpensNothingWithinTwoSeconds`, `TestARemovedMemberOpensNothingOnAnyServer`, `TestATransferIsEndedWhenItsCallersAccessEnds` |
| IAM-77 | A removal in one Organization changes nothing in another. The person's passkeys and SSH keys are theirs and stay, until they have been in no Organization for 24 hours (IAM-36) | Code (`MarkUnattached`) | `TestARemovedMemberStaysInTheirOtherOrganizations` |
| IAM-78 | No entry of the audit trail holds a member's name. Names are in `kernel.member_names` alone, sealed. A former member's name goes after 365 days, sooner when an Owner asks, and with the Organization | Code (`SweepMembers`, `ForgetFormerMember`) | `TestAFormerMembersNameIsKeptAYearOrForgottenSooner` |
| IAM-79 | A member of the origin `host` is changed or removed by the host alone. In everything else they are an Owner like any other, and count as one | Code (`ErrHostMade`); database (`members_host_owner_only`) | `TestAnOwnerTheHostMadeDoesAllAnOwnerDoes` |

## Mechanism

**Joining.** The page `/join` takes the secret out of the address and sends it in a body. It shows the Organization, the role and the name (`readInvitation`), and offers three ways: a new passkey, a passkey the person has, and an account at a provider that is on. Each uses the invitation and makes the member in one transaction. A person who is a member already is refused, and the invitation stays open.

**Removing.** `RemoveMember` is the one place in the code that deletes a member. Its order matters:

1. Lock the Owners, then the member's row. Everything that changes a member, or makes something in their name, takes these locks in this order, so it either ends before the removal or finds no member.
2. Check the caller's role, the host's mark, the last Owner, and that an Owner who can sign in is left. The last is asked before anything is deleted, because afterward nobody could tell who had a way in.
3. End the tokens, the invitations and the links.
4. Delete the membership, end the sessions of this Organization, and mark the person if it was their last one. The membership goes before the member: the database lets the application's login untie only a member it can see.
5. Delete the member, date the name, and record `access.member.removed` with the counts of what ended.

The feed of the identity part tells the other servers, as for a change of role (IAM-29).

**A running transfer.** The Git role asks every 500 milliseconds whether the caller may still do what the transfer does, and ends the transfer when they may not. A read of a public repository uses no right and is not watched.

When the question cannot be answered, because the database is out of reach or too busy, the transfer goes on for 10 questions in a row and is then ended, as if the answer were no. That is 5 seconds when each question fails at once, and at most 15 when each takes its full second. A server that has lost the database trusts its memory for 2 seconds before that. So on a server that cannot read the database, a transfer of a person removed at that moment can go on for up to 17 seconds, not 2.

The answer comes from memory for a member's session or SSH key, and for a token this server read less than 30 seconds ago. For an older token, and for a deploy key, each question is one read of the database, so 300 long clones with tokens make about 600 small reads a second.

**What stays.** Service accounts, deploy keys and Station pools belong to the Organization and go on working. The question before a removal lists the ones the member made (`listMadeByMember`), because the person may know their secrets. A service account or a pool made before the maker was recorded has none: the list then says so and points to the audit trail. It never guesses.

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
- A person who removes only one of their SSH keys, and stays a member, does not stop a transfer that key had already started: the question asks for the member, not the key.
- A viewer cannot leave by themselves: they ask an Owner.
- What a removed person copied, a clone or the secret of a deploy key, they still have. Replace the secrets they knew.
