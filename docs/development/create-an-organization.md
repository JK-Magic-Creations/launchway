---
title: "Create an Organization"
level: how-to
status: in-development
branch: access2
question: "How does an operator create an Organization and hand it to its first Owner?"
---

# Create an Organization

**Question.** How does an operator create an Organization and hand it to its first Owner?

**Up:** [Organizations and their people](../concepts/organization-people.md)

An operator signed in as on [First run of an installation](first-run.md) creates the Organization and passes one link to its first Owner.

**In the web application.** Open **Organizations**, then **Create an Organization**: give its name and slug, and confirm with your passkey when asked. The page then hands it over: **Show the link** gives the link for the person who will be its Owner, with **Copy the link**. If you are its Owner yourself, **Become its Owner yourself** asks first, then registers a second passkey in this browser, for you as a person, and opens its members. That uses the only invitation: the link stops working for anyone, and nobody else can join until its Owners can invite members, so the offer is gone once the link was shown. On an installation with no Organization yet, the first run goes on to these steps by itself. Each Organization's page (open it from the list) suspends and resumes it, issues the invitation again, shows its Owners' member ids for a recovery code, and deletes it once its slug is typed again.

**With the API.** Each step is a call from the operator's browser session, with the headers `Origin` and `X-Launchway-CSRF: 1`.

## Steps

1. Step up: `POST /v1/access/step-up/start`, pass the options to `navigator.credentials.get`, and send the result to `POST /v1/access/step-up/finish`. Every change below needs a step-up of the last 300 seconds.
2. Create the Organization: `POST /v1/operator/organizations` with `{"slug": "acme", "name": "Acme", "key": "create-acme-1"}`. The `key` makes a retry safe: the same key returns the same Organization and a new link, and voids the earlier link.
3. Read `invitation.link` from the answer. It is shown once and is not stored: the server keeps only a sealed verifier of it. It works once, for 72 hours (`InvitationLife`).
4. Give the link to the first Owner over a channel that both trust and that keeps no copy, such as a call or an end-to-end encrypted message. Whoever holds the link within its 72 hours becomes the Owner. The secret is after the `#`, so browsers do not send it to the server or in a referrer.
5. If the link is lost, leaked or expired before the Owner used it, issue a new one: `POST /v1/operator/organizations/{id}/invitation`. The earlier link stops working; the Organization's ledger records the new invitation and that it voided the earlier one. Once the Organization has a member the answer is `has_members`.
6. Check: `GET /v1/operator/organizations/{id}` shows the state `active`.

To suspend or resume, `POST /v1/operator/organizations/{id}/suspend` or `/resume` with a reason from the list on [People and Organizations reference](../reference/people-and-organizations.md#suspension-reasons). To delete, `POST /v1/operator/organizations/{id}/deletion` with `{"slug": "acme"}`; a refusal names its reason as `deletion_refused`, and `GET` on the same path says when the deletion is done.

## What the gates check

| Gate | Rule or test | Refuses |
|---|---|---|
| `test` | `TestAnOperatorCreatesAnOrganizationOnceWithItsInvitation` | A retry that makes a second Organization, or a creation the Organization's ledger does not record |
| `test` | `TestAFirstOwnersInvitationIsVoidedByTheNextAndNoneOnceThereIsAMember` | An earlier link that still works after a new one |
| `test` | `TestTheSecretOfAnInvitationIsNeverWrittenDown` | A link written to a log, the trail or a ledger |
| `arch` | `directory-org` | Any part but the identity part reaching an Organization's members |
| `web-test` | `web/src/pages/operator/organizations.test.tsx` | A retry with another key, a creation without the safety header, a deletion before the slug is typed again |
| `web-e2e` | the ceremonies of the Organization pages | A creation, suspension, Owners' view or deletion that does not complete in a real browser, with step-up |

## Done when

The Organization is `active`, the first Owner has the link, and `GET /v1/operator/organizations/{id}` is all the operator sees of it: its members are not on any operator route, except the member ids of its Owners, which `POST /v1/operator/organizations/{id}/owners` shows after a step-up so the host can issue a recovery code, recorded in the trail and in the Organization's ledger.
