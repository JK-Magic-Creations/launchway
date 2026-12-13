---
title: "First run of an Owner"
level: how-to
status: in-development
branch: access2
question: "How does the first Owner of an Organization sign in, and keep access?"
---

# First run of an Owner

**Question.** How does the first Owner of an Organization sign in, and keep access?

**Up:** [Organizations and their people](../concepts/organization-people.md)

The first Owner has a link from the operator, as on [Create an Organization](create-an-organization.md). No web page reads the link: `/join` is not built, so each step is a call to the API from a browser at the installation's origin.

**Warning.** A sole Owner who loses the only passkey cannot get back in. Nothing inside the product restores access: no other member exists to help, and the operator cannot act inside the Organization. Only a recovery code printed by a command on the server's host restores access, so on a hosted installation this depends on the people who run the host. Step 5 is not optional.

## Steps

1. Take the text after `#` in the link; it starts with `lwi_`. Send it once: `POST /v1/access/invitations/start` with `{"invitation": "lwi_..."}`. The browser keeps a ceremony cookie for 5 minutes.
2. Pass the `options` of the answer to `navigator.credentials.create`, and send the result to `POST /v1/access/invitations/finish`. The answer sets `__Host-lw_session`: the browser is signed in as the Owner. The link is used up.
3. Check: `GET /v1/access/member/me` answers the member, the Organization, the role `owner` and `passkeys: 1`.
4. Step up: `POST /v1/access/member/step-up/start`, then `navigator.credentials.get`, then `/finish`.
5. Add a second passkey on another device or a security key: `POST /v1/access/member/passkeys/start` and `/finish`. A client asks for this step until `passkeys` in `getMemberMe` is 2 or more.
6. Later sign-ins: `POST /v1/access/member/sign-in/start` with `{"organization": "acme"}`, then `navigator.credentials.get`, then `/finish`.

**Solo setup.** One person who runs both the installation and the Organization does these steps twice: once as operator ([First run of an installation](first-run.md)), once as Owner with the link they issued as operator. The two sessions use two cookies and do not stand in for each other; the same device may hold a passkey for each.

**If every passkey is lost.** Someone with a shell on the host runs `server recovery-code -organization acme -member MEMBER_ID -reason "..."` with the flags of `setup-code`. The code lives 10 minutes; `POST /v1/access/member/recovery/start` with `{"code": "lwc_..."}` and `/finish` register one new passkey, remove every earlier one and end every session of the person. The Organization's ledger records the recovery.

## What the gates check

| Gate | Rule or test | Refuses |
|---|---|---|
| `test` | `TestAnInvitationMakesTheFirstOwnerOnce` | A link that works twice |
| `test` | `TestAMembersLastPasskeyStays` | Removing the last passkey |
| `test` | `TestAPersonRecoveryCodeReplacesThePasskeysAndEndsTheSessions` | A recovery that leaves an earlier passkey working |
| `test` | `TestEachRouteReadsOnlyTheCookieOfItsKind` | An operator's cookie standing for an Owner, or the reverse |

## Done when

`GET /v1/access/member/me` answers `owner` with `passkeys` of 2 or more, and a sign-in with either passkey works.
