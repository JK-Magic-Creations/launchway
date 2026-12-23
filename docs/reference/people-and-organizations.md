---
title: "People and Organizations reference"
level: reference
status: exists
question: "Which operations, cookies, roles, permissions, ledger kinds and constants make up Organization operations and people?"
---

# People and Organizations reference

**Question.** Which operations, cookies, roles, permissions, ledger kinds and constants make up Organization operations and people?

The tables list the operations of `kernel/orgs/contract.yaml` and of the person routes of `kernel/access/contract.yaml`, and the cookies, roles, permissions, ledger kinds and constants of `kernel/access` and `kernel/orgs`.

**Up:** [People and Organization operations](../architecture/access/people.md)

## Operator operations

| Operation | Method and path | Permission | Step-up | Source |
|---|---|---|---|---|
| `beginOrganizationDeletion` | `POST /v1/operator/organizations/{id}/deletion` | `organization.manage` | 300 s | `kernel/orgs/contract.yaml` |
| `createOrganization` | `POST /v1/operator/organizations` | `organization.manage` | 300 s | `kernel/orgs/contract.yaml` |
| `getOrganization` | `GET /v1/operator/organizations/{id}` | `organization.read` | none | `kernel/orgs/contract.yaml` |
| `getOrganizationDeletion` | `GET /v1/operator/organizations/{id}/deletion` | `organization.read` | none | `kernel/orgs/contract.yaml` |
| `listOrganizationOwners` | `POST /v1/operator/organizations/{id}/owners` | `organization.manage` | 300 s | `kernel/orgs/contract.yaml` |
| `listOrganizations` | `GET /v1/operator/organizations` | `organization.read` | none | `kernel/orgs/contract.yaml` |
| `reissueOwnerInvitation` | `POST /v1/operator/organizations/{id}/invitation` | `organization.manage` | 300 s | `kernel/orgs/contract.yaml` |
| `resumeOrganization` | `POST /v1/operator/organizations/{id}/resume` | `organization.manage` | 300 s | `kernel/orgs/contract.yaml` |
| `suspendOrganization` | `POST /v1/operator/organizations/{id}/suspend` | `organization.manage` | 300 s | `kernel/orgs/contract.yaml` |

## Person operations

| Operation | Method and path | Credential | Step-up | Source |
|---|---|---|---|---|
| `createPersonalToken` | `POST /v1/organizations/{organization}/tokens` | person with a session, `tokens.manage` | 300 s | `kernel/access/contract.yaml` |
| `createServiceAccount` | `POST /v1/organizations/{organization}/service-accounts` | person, `service_accounts.manage` | none | `kernel/access/contract.yaml` |
| `createServiceAccountToken` | `POST /v1/organizations/{organization}/service-accounts/{account}/tokens` | person with a session, `service_accounts.manage` | 300 s | `kernel/access/contract.yaml` |
| `disableServiceAccount` | `POST /v1/organizations/{organization}/service-accounts/{account}/disable` | person, `service_accounts.manage` | none | `kernel/access/contract.yaml` |
| `addMemberSSHKey` | `POST /v1/access/member/ssh-keys` | person | 300 s | `kernel/access/contract.yaml` |
| `changeMemberRole` | `PUT /v1/organizations/{organization}/members/{member}/role` | person, `member.manage` | 300 s | `kernel/access/contract.yaml` |
| `finishInvitation` | `POST /v1/access/invitations/finish` | none (ceremony `invitation_finish`) | none | `kernel/access/contract.yaml` |
| `inviteMember` | `POST /v1/organizations/{organization}/invitations` | person with a session, `member.manage` | 300 s, a passkey | `kernel/access/contract.yaml` |
| `listInvitations` | `GET /v1/organizations/{organization}/invitations` | person, `member.manage` | none | `kernel/access/contract.yaml` |
| `reissueInvitation` | `POST /v1/organizations/{organization}/invitations/{invitation}/reissue` | person with a session, `member.manage` | 300 s, a passkey | `kernel/access/contract.yaml` |
| `withdrawInvitation` | `DELETE /v1/organizations/{organization}/invitations/{invitation}` | person with a session, `member.manage` | 300 s, a passkey | `kernel/access/contract.yaml` |
| `removeMember` | `DELETE /v1/organizations/{organization}/members/{member}` | person with a session, `member.manage` | 300 s, a passkey | `kernel/access/contract.yaml` |
| `listMadeByMember` | `GET /v1/organizations/{organization}/members/{member}/made` | person, `member.manage` | none | `kernel/access/contract.yaml` |
| `listFormerMembers` | `GET /v1/organizations/{organization}/former-members` | person, `member.manage` | none | `kernel/access/contract.yaml` |
| `forgetFormerMember` | `DELETE /v1/organizations/{organization}/former-members/{member}` | person with a session, `member.manage` and the role Owner | 300 s, a passkey | `kernel/access/contract.yaml` |
| `finishMemberPasskey` | `POST /v1/access/member/passkeys/finish` | person | 300 s | `kernel/access/contract.yaml` |
| `finishMemberRecovery` | `POST /v1/access/member/recovery/finish` | none (ceremony `member_recovery_finish`) | none | `kernel/access/contract.yaml` |
| `finishMemberSignIn` | `POST /v1/access/member/sign-in/finish` | none (ceremony `member_sign_in_finish`) | none | `kernel/access/contract.yaml` |
| `finishMemberStepUp` | `POST /v1/access/member/step-up/finish` | person | none | `kernel/access/contract.yaml` |
| `getMemberMe` | `GET /v1/access/member/me` | person | none | `kernel/access/contract.yaml` |
| `listMemberPasskeys` | `GET /v1/access/member/passkeys` | person | none | `kernel/access/contract.yaml` |
| `listMyTokens` | `GET /v1/organizations/{organization}/tokens` | person, `tokens.manage` | none | `kernel/access/contract.yaml` |
| `listServiceAccounts` | `GET /v1/organizations/{organization}/service-accounts` | person, `service_accounts.read` | none | `kernel/access/contract.yaml` |
| `listServiceAccountTokens` | `GET /v1/organizations/{organization}/service-accounts/{account}/tokens` | person, `service_accounts.read` | none | `kernel/access/contract.yaml` |
| `listMembers` | `GET /v1/organizations/{organization}/members` | person, `member.read` | none | `kernel/access/contract.yaml` |
| `listMemberSessions` | `GET /v1/access/member/sessions` | person | none | `kernel/access/contract.yaml` |
| `listMemberSSHKeys` | `GET /v1/access/member/ssh-keys` | person | none | `kernel/access/contract.yaml` |
| `renameMember` | `PUT /v1/access/member/name` | person | none | `kernel/access/contract.yaml` |
| `removeMemberPasskey` | `DELETE /v1/access/member/passkeys/{passkey}` | person | 300 s | `kernel/access/contract.yaml` |
| `revokeMyToken` | `POST /v1/organizations/{organization}/tokens/{token}/revoke` | person, `tokens.manage` | none | `kernel/access/contract.yaml` |
| `revokeServiceAccountToken` | `POST /v1/organizations/{organization}/service-accounts/{account}/tokens/{token}/revoke` | person, `service_accounts.manage` | none | `kernel/access/contract.yaml` |
| `removeMemberSSHKey` | `DELETE /v1/access/member/ssh-keys/{key}` | person | 300 s | `kernel/access/contract.yaml` |
| `revokeMemberSession` | `DELETE /v1/access/member/sessions/{session}` | person | none | `kernel/access/contract.yaml` |
| `signOutMember` | `POST /v1/access/member/sign-out` | person | none | `kernel/access/contract.yaml` |
| `readInvitation` | `POST /v1/access/invitations/read` | none (ceremony `invitation_read`) | none | `kernel/access/contract.yaml` |
| `startInvitationWithPasskey` | `POST /v1/access/invitations/passkey/start` | none (ceremony `invitation_passkey_start`) | none | `kernel/access/contract.yaml` |
| `finishInvitationWithPasskey` | `POST /v1/access/invitations/passkey/finish` | none (ceremony `invitation_passkey_finish`) | none | `kernel/access/contract.yaml` |
| `startInvitationWithProvider` | `POST /v1/access/invitations/provider/start` | none (ceremony `provider_invitation_start`) | none | `kernel/access/contract.yaml` |
| `startInvitation` | `POST /v1/access/invitations/start` | none (ceremony `invitation_start`) | none | `kernel/access/contract.yaml` |
| `startMemberPasskey` | `POST /v1/access/member/passkeys/start` | person | 300 s | `kernel/access/contract.yaml` |
| `startMemberRecovery` | `POST /v1/access/member/recovery/start` | none (ceremony `member_recovery_start`) | none | `kernel/access/contract.yaml` |
| `startMemberSignIn` | `POST /v1/access/member/sign-in/start` | none (ceremony `member_sign_in_start`) | none | `kernel/access/contract.yaml` |
| `startMemberStepUp` | `POST /v1/access/member/step-up/start` | person | none | `kernel/access/contract.yaml` |
| `addIdentityConnection` | `POST /v1/organizations/{organization}/identity-connections` | person with a session, `identity_connections.manage` | 300 s | `kernel/access/contract.yaml` |
| `finishProviderTrip` | `POST /v1/access/member/provider/finish` | none (ceremony `provider_finish`) | none | `kernel/access/contract.yaml` |
| `listIdentityConnections` | `GET /v1/organizations/{organization}/identity-connections` | person, `identity_connections.read` | none | `kernel/access/contract.yaml` |
| `listMemberIdentities` | `GET /v1/access/member/identities` | person | none | `kernel/access/contract.yaml` |
| `listSignInProviders` | `GET /v1/access/member/sign-in/providers` | none | none | `kernel/access/contract.yaml` |
| `removeIdentityConnection` | `DELETE /v1/organizations/{organization}/identity-connections/{connection}` | person with a session, `identity_connections.manage` | 300 s | `kernel/access/contract.yaml` |
| `removeMemberIdentity` | `DELETE /v1/access/member/identities/{identity}` | person | 300 s | `kernel/access/contract.yaml` |
| `replaceIdentityConnectionCredentials` | `PUT /v1/organizations/{organization}/identity-connections/{connection}/credentials` | person with a session, `identity_connections.manage` | 300 s | `kernel/access/contract.yaml` |
| `startIdentityLink` | `POST /v1/access/member/identities` | person | 300 s | `kernel/access/contract.yaml` |
| `startProviderSignIn` | `POST /v1/access/member/sign-in/provider/start` | none (ceremony `provider_sign_in_start`) | none | `kernel/access/contract.yaml` |
| `startProviderStepUp` | `POST /v1/access/member/step-up/provider/start` | person | none | `kernel/access/contract.yaml` |
| `turnOffIdentityConnection` | `PUT /v1/organizations/{organization}/identity-connections/{connection}/turn-off` | person with a session, `identity_connections.manage` | 300 s | `kernel/access/contract.yaml` |
| `turnOnIdentityConnection` | `PUT /v1/organizations/{organization}/identity-connections/{connection}/turn-on` | person with a session, `identity_connections.manage` | 300 s | `kernel/access/contract.yaml` |

## Cookies

| Name | Holds | Read by | Source |
|---|---|---|---|
| `__Host-lw_operator` | An operator's session | Routes with credential `operator` | `access.SessionCookie` |
| `__Host-lw_session` | A person's session, bound to one Organization and member | Routes with credential `person` | `access.PersonCookie` |
| `__Host-lw_ceremony` | An operator's ceremony under way | The operator's ceremony routes | `access.CeremonyCookie` |
| `__Host-lw_person_ceremony` | A person's ceremony under way | The person's ceremony routes | `access.PersonCeremonyCookie` |
| `__Host-lw_provider` | A person's trip to an identity provider under way | `finishProviderTrip` | `access.ProviderCookie` |

## Roles and permissions

| Name | Kind | Held by | Source |
|---|---|---|---|
| `identity_connections.manage` | Permission, Organization | `owner` | `kernel/access/contract.yaml` |
| `identity_connections.read` | Permission, Organization | `owner`, `auditor` | `kernel/access/contract.yaml` |
| `member.manage` | Permission, Organization | `owner`, `people_admin` | `kernel/access/contract.yaml` |
| `member.read` | Permission, Organization | `viewer`, `reporter`, `developer`, `maintainer`, `owner`, `people_admin`, `auditor` | `kernel/access/contract.yaml` |
| `service_accounts.manage` | Permission, Organization | `owner` | `kernel/access/contract.yaml` |
| `service_accounts.read` | Permission, Organization | `maintainer`, `owner`, `auditor` | `kernel/access/contract.yaml` |
| `tokens.manage` | Permission, Organization | every built-in role | `kernel/access/contract.yaml` |
| `organization.manage` | Permission, installation | operators | `kernel/orgs/contract.yaml` |
| `organization.read` | Permission, installation | operators | `kernel/orgs/contract.yaml` |
| `owner` | Role stored in `kernel.members` | the first member | `access.RoleOwner` |
| `maintainer` | Role stored in `kernel.members` | whom an Owner gives it | `access.RoleMaintainer` |
| `developer` | Role stored in `kernel.members` | whom an Owner gives it | `access.RoleDeveloper` |
| `viewer` | Role stored in `kernel.members` | whom an Owner gives it | `access.RoleViewer` |

## Service accounts

A service account is a principal of an Organization that is no member: a **service** (a program) or an **agent** (an AI that works on its own). It has no passkey and no session and holds API tokens only. Its role is the most any of its tokens can hold: one of `viewer`, `reporter`, `developer`, `maintainer`, `billing` and `auditor`, never `owner` or `people_admin`, and no more than its maker's. Only an Owner makes or disables one. Disabling one ends every token it holds. A token of a service account lives 90 days at most, an agent's 30. How a token is made, checked and ended is on [API tokens](../architecture/access/tokens.md). Status: building.

## Suspension reasons

| Reason | Source |
|---|---|
| `abuse` | `orgs.Reasons` |
| `billing` | `orgs.Reasons` |
| `legal` | `orgs.Reasons` |
| `maintenance` | `orgs.Reasons` |
| `owner_request` | `orgs.Reasons` |
| `resolved` | `orgs.Reasons` |
| `security` | `orgs.Reasons` |

## Ledger kinds

| Kind | Written when | Source |
|---|---|---|
| `access.identity_connection.created` | An Owner connects a provider | `kernel/access/identity.go` |
| `access.identity_connection.credentials_replaced` | An Owner replaces a connection's client id and secret; never what they are | `kernel/access/identity.go` |
| `access.identity_connection.removed` | An Owner removes a connection with its links, its sessions and the tokens made on its word | `kernel/access/identity.go` |
| `access.identity_connection.turned_off` | An Owner turns a connection off, which ends its sessions and the tokens made on its word | `kernel/access/identity.go` |
| `access.identity_connection.turned_on` | A provider passed the check and its connection is on | `kernel/access/identity.go` |
| `access.invitation.accepted` | An invitation is used; names the operator signed in in the same browser, if any | `kernel/access/people.go` |
| `access.invitation.issued` | An operator issues an invitation | `kernel/access/people.go` |
| `access.invitation.withdrawn` | An invitation of a member is withdrawn or replaced, or its maker may not make it any more | `kernel/access/invitations.go` |
| `access.members.swept` | The job of an Organization removes invitations that ran out and names of former members; how many | `kernel/access/members_sweep.go` |
| `access.member.created` | A member is made | `kernel/access/people.go` |
| `access.identity_trips.swept` | The job of an Organization removes trips to its providers that ended long ago; how many | `kernel/access/identity_sweep.go` |
| `access.member.identity_linked` | A member links their account at a provider; never which account | `kernel/access/identity.go` |
| `access.member.identity_signed_in` | A member signs in or steps up through a provider | `kernel/access/identity.go` |
| `access.member.identity_unlinked` | A link is removed, by the member or by a recovery | `kernel/access/identity.go` |
| `access.member.passkey_added` | A person registers a passkey, except with the one they join with: that is not told apart from joining with one they had | `kernel/access/people.go` |
| `access.member.passkey_removed` | A person removes a passkey, or a recovery removes them | `kernel/access/people.go` |
| `access.member.recovered` | A person recovery code is used, in every Organization of the person | `kernel/access/people.go` |
| `access.member.renamed` | A member changes the name they go by; never the name | `kernel/access/invitations.go` |
| `access.member.role_changed` | A member's role changes | `kernel/access/people.go` |
| `access.member.removed` | An Owner removes a member; the role, and how many sessions, tokens, links and invitations ended | `kernel/access/removal.go` |
| `access.member.name_forgotten` | An Owner has the name of a former member deleted; never the name | `kernel/access/removal.go` |
| `access.member.session_ended` | A person session bound to the Organization ends | `kernel/access/people.go` |
| `access.member.session_started` | A person session starts | `kernel/access/people.go` |
| `access.member.signed_in` | A member signs in | `kernel/access/people.go` |
| `access.member.stepped_up` | A member steps up | `kernel/access/people.go` |
| `access.owners.listed` | An operator is shown the member ids of the Owners | `kernel/access/people.go` |
| `access.service_account.created` | A service account or an agent is made | `kernel/access/service_accounts.go` |
| `access.service_account.disabled` | A service account is disabled and its tokens end | `kernel/access/service_accounts.go` |
| `access.token.issued` | An API token is made; never its text | `kernel/access/apitoken.go` |
| `access.token.revoked` | An API token ends before its expiry | `kernel/access/apitoken.go` |
| `access.token.used` | What a server counted of the use of a token in one hour | `kernel/access/apitoken.go` |
| `orgs.organization.created` | An operator creates the Organization | `kernel/orgs/orgs.go` |
| `orgs.organization.resumed` | An operator resumes it | `kernel/orgs/orgs.go` |
| `orgs.organization.suspended` | An operator suspends it | `kernel/orgs/orgs.go` |

## Host command

| Command | Flags | Prints | Source |
|---|---|---|---|
| `recovery-code` | `-organization SLUG`, then `-member ID` or `-owner` (only when the Organization has exactly one Owner), `-reason REASON` and optionally `-note TEXT`, with the flags of `setup-code` | One line starting with `lwc_`, a person recovery code for 10 minutes | `cmd/server/host.go` |

## Recovery reasons

| Reason | Source |
|---|---|
| `compromised_passkey` | `access.RecoveryReasons` |
| `lost_passkeys` | `access.RecoveryReasons` |
| `other` | `access.RecoveryReasons` |

## Constants

| Constant | Value | Source |
|---|---|---|
| `InvitationLife` | 72 hours | `kernel/access/people.go` |
| `UnattachedFor` | 24 hours | `kernel/access/feed.go` |
| `RightsBudget` | 4 MiB | `kernel/access/rights.go` |
| `eraseBatch` | 500 sessions | `kernel/access/participant.go` |
| `MaxInvitations` | 100 | `kernel/access/invitations.go` |
| `FormerNameKept` | 365 days | `kernel/access/members_sweep.go` |
| `ProviderSessionLife` | 8 hours | `kernel/access/identity_flow.go` |
| `MaxIdentityConnections` | 10 | `kernel/access/identity.go` |
