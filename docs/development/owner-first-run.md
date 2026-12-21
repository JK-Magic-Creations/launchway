---
title: "First run of an Owner"
level: how-to
status: exists
question: "How does the first Owner of an Organization sign in, and keep access?"
---

# First run of an Owner

**Question.** How does the first Owner of an Organization sign in, and keep access?

**Up:** [Organizations and their people](../concepts/organization-people.md)

The first Owner has a link from the operator, as on [Create an Organization](create-an-organization.md).

**In the web application.** Open the link: the **Join an Organization** page takes the invitation out of the address and offers **Accept and register a passkey**. Then **Your account in the Organization**, in the Organization's part of the navigation, shows your passkeys and sessions, your member id under **Account details**, and the way back in under **Lost every passkey?**. Add a second passkey there. Later, **Sign in to an Organization** (`/organization/sign-in`) takes the slug (the page offers the one last used on this device) and your passkey; once signed in, no page asks for it again, and the top bar and the sidebar show the Organization's slug and your role; **Recover access with a host code** (`/recover`) takes a recovery code. The steps below are what the pages call.

**Warning.** A sole Owner who loses the only passkey cannot get back in from inside the product: no other member exists to help, and the operator cannot act inside the Organization. Only a recovery code printed by a command on the server's host restores access, so on a hosted installation this depends on the people who run the host. If the host cannot be reached either, there is no way back: the Organization stays as it is, and nobody can sign in to it. Steps 3 and 5 are not optional.

## Steps

1. Take the text after `#` in the link; it starts with `lwi_`. Send it once: `POST /v1/access/invitations/start` with `{"invitation": "lwi_..."}`. The browser keeps a ceremony cookie for 5 minutes.
2. Pass the `options` of the answer to `navigator.credentials.create`, and send the result to `POST /v1/access/invitations/finish`. The answer sets `__Host-lw_session`: the browser is signed in as the Owner. The link is used up.
3. Check: `GET /v1/access/member/me` answers the member, the Organization's id and slug, the role `owner` and `passkeys: 1`. Write down the `member` id, and the Organization's slug, somewhere you keep apart from your devices: it is what the host needs to issue you a recovery code once the Organization has more than one Owner.
4. Step up: `POST /v1/access/member/step-up/start`, then `navigator.credentials.get`, then `/finish`.
5. Add a second passkey on another device or a security key: `POST /v1/access/member/passkeys/start` and `/finish`. A client asks for this step until `passkeys` in `getMemberMe` is 2 or more.
6. Later sign-ins: `POST /v1/access/member/sign-in/start` with `{"organization": "acme"}`, then `navigator.credentials.get`, then `/finish`.

**Solo setup.** One person who runs both the installation and the Organization does these steps twice: once as operator ([First run of an installation](first-run.md)), once as Owner with the link they issued as operator. The two sessions use two cookies and do not stand in for each other; the same device may hold a passkey for each.

**If every passkey is lost.** Tell the people who run the host the Organization's slug. While the Organization has one Owner, someone with a shell on the host runs `server recovery-code -organization acme -owner -reason lost_passkeys` with the flags of `setup-code`; with more than one Owner the command refuses `-owner` and needs `-member MEMBER_ID`, the id you wrote down in step 3. An operator who lost it too can read the member ids of the Owners, and nothing else about the members, with `POST /v1/operator/organizations/{id}/owners`, after a step-up; both the installation's trail and the Organization's ledger record that look. The reason is one of `lost_passkeys`, `compromised_passkey` and `other`; `-note "..."` adds a note that is sealed with the code and goes with it. The code lives 10 minutes; `POST /v1/access/member/recovery/start` with `{"code": "lwc_..."}` and `/finish` register one new passkey, remove every earlier one and end every session of the person. The ledger of every Organization the person is a member of records the recovery.

## What the gates check

| Gate | Rule or test | Refuses |
|---|---|---|
| `test` | `TestAnInvitationMakesTheFirstOwnerOnce` | A link that works twice |
| `test` | `TestAMembersLastPasskeyStays` | Removing the last passkey |
| `test` | `TestAPersonRecoveryCodeReplacesThePasskeysAndEndsTheSessions` | A recovery that leaves an earlier passkey working, or that another Organization of the person does not record |
| `test` | `TestTheFirstOperatorSignsUpWithTheHostsCodeOnTheRealServer` | `-owner` for an Organization without exactly one Owner |
| `test` | `TestEachRouteReadsOnlyTheCookieOfItsKind` | An operator's cookie standing for an Owner, or the reverse |
| `web-test` | `web/src/pages/people.test.tsx` | An invitation left in the address or the markup, a refusal that says whether the Organization exists, a spent recovery code left in its box |
| `web-e2e` | the ceremonies of the person's pages | Joining, signing in, recovering or giving a role that does not complete in a real browser |

## Done when

`GET /v1/access/member/me` answers `owner` with `passkeys` of 2 or more, and a sign-in with either passkey works.
