---
title: "Signing in through an identity provider"
level: architecture
status: in-development
question: "How does a member sign in through an OpenID Connect provider their Organization connected, and what stops anyone else from doing it?"
---

# Signing in through an identity provider

**Question.** How does a member sign in through an OpenID Connect provider their Organization connected, and what stops anyone else from doing it?

**Up:** [People and Organization operations](people.md) · [Operator access](index.md)  
**Down:** [Connect an identity provider](../../guide/connect-an-identity-provider.md) · [Data inventory](../../reference/data-inventory.md)

Status: building. The server's part works: an Owner connects a provider and turns it on, and a member links their account, signs in with it and proves again who they are. The pages of the web application are not built.

## Problem and scope

A company that has a sign-in system wants its people to use it. That system then decides who gets in, so Launchway must be exact about what it believes and from whom. An account at a provider is an additional way in for a member. It is not a source of members.

In scope: the connections of an Organization, the link between a member and an account, the trip of a browser to the provider and back, the session it ends in, and what can never be locked out. Out of scope: passwords, SAML, SCIM, roles taken from groups, making the provider the only way in, sign-in of a command line, and an operator's sign-in.

Terms used exactly. A **connection** is one provider an Organization connected: its issuer, a client id and a client secret. An **account** is one person at a provider, named by the issuer and the provider's `sub`. A **link** ties an account to a member. A **trip** is one journey of a browser to the provider and back.

## Invariants

| Id | Property | Enforced by | Test |
|---|---|---|---|
| IAM-55 | An account is found by the connection, the issuer and `sub` alone. An account no member linked is refused, no member is made for it, and its e-mail address, name and groups are neither used nor kept | Code (`signInByProvider`, `idprovider.Account`); database (unique `kernel.external_identities (org_id, connection_id, subject_index)`) | `TestAnAccountNobodyLinkedIsRefusedAndMakesNobody`, `TestTheDatabaseHoldsNoAccountInTheClear` |
| IAM-56 | A trip is ended once, within 5 minutes, by the browser that started it, on the page of the Organization that started it. It is marked used, and that is committed, before the provider is asked for anything | Code (`takeTrip`); cookie `__Host-lw_provider` (`HttpOnly`, `Secure`, `SameSite=Strict`) | `TestATripIsEndedOnceByTheBrowserThatStartedIt` |
| IAM-57 | An answer counts only with the PKCE verifier (S256), the nonce, the exact issuer and one audience of its own trip, a signature by one of the provider's published keys with an algorithm of the closed list, and times that hold with one minute of leeway. `none` and algorithms keyed with the client secret are never accepted | Code (`idprovider.Client.Exchange`) | `TestACodeOfAnotherTripSignsNobodyIn`, `TestAProviderThatMisbehavesSignsNobodyIn`, the tests of `idprovider` |
| IAM-58 | A connection of one Organization can end no trip of another: each Organization has its own return address, which must be the one of the trip, and the issuer a provider names in its answer (RFC 9207) must be the connection's | Code (`finishTrip`, `idprovider`) | `TestATripIsEndedOnceByTheBrowserThatStartedIt`, `TestAProviderThatMisbehavesSignsNobodyIn` |
| IAM-59 | The client secret, the subject and the trip's nonce and verifier are only in sealed columns. No answer, log line or ledger entry holds them, a code or a state | Code (`crypt.Seal`, `crypt.Blind`); contract (no field for them) | `TestTheDatabaseHoldsNoAccountInTheClear`, `TestTheLedgerSaysWhatHappenedAndNotWhoAtTheProvider`, `TestNoAnswerAboutAConnectionSaysAnythingOfItsSecret` |
| IAM-60 | The server asks a provider over https only, at an address that is public or that the operator allowed by name, within a time and a size, and follows no redirect | Code (`idprovider`, `kernel/httpclient`) | `TestAProviderInsideTheNetworkNeedsTheOperator`, the tests of `idprovider` |
| IAM-61 | A sign-in through a provider is a recent proof only from the time the provider says the person proved who they are (`auth_time`); with none it is no recent proof. A step-up asks for a new proof and is refused unless the provider shows one, of the member's own account | Code (`provenAt`, `stepUpByProvider`) | `TestASignInWithNoRecentProofIsNotRecent`, `TestAProviderProvesWhoSomeoneIsAgainOnlyIfItSaysWhen` |
| IAM-62 | A session that began at a provider ends 8 hours after it began, whatever is done in it | Code (`ProviderSessionLife`, `basisOfStepUp`) | `TestASessionThroughAProviderEndsAfterEightHours` |
| IAM-63 | A connection that is turned off or removed ends its sessions on every server within 2 seconds, those stepped up with a passkey included, and refuses the trips under way | Code (`TurnOffIdentityConnection`, `sameConnection`); feed `kernel.person_feed` | `TestTurningAConnectionOffEndsItsSessionsOnEveryServer` |
| IAM-64 | No change leaves a member, or an Organization's Owners, with no way in. A way in is a passkey, or a link on a connection that is on. The last passkey is never removed, linked account or not | Code (`haveWayIn`, under the lock of the Owners) | `TestTheLastWayInIsNeverRemoved`, `TestTwoConnectionsTurnedOffAtOnceLeaveOne` |
| IAM-65 | A recovery with the host's code removes the member's links, and a link made before it signs nobody in, in any Organization | Code (`recoverIdentities`, `people.recovered_at`) | `TestARecoveryUnlinksEveryAccount`, `TestALinkOlderThanARecoverySignsNobodyIn` |
| IAM-66 | Only an Owner's session with a recent proof connects, changes, turns on or off, or removes a provider, and only a member's session with one links. A program with a token can list connections and no more | Contract (`x-launchway-step-up`, no `x-launchway-bearer`) | `TestOnlyAnOwnersSessionManagesConnections`, `TestALinkNeedsALiveSessionAndAnAccountOfItsOwn` |
| IAM-67 | A refused return counts against the address it came from; a provider that is down does not, and passkeys work without it | Code (`finishTrip`) | `TestRefusedReturnsSlowTheirAddress`, `TestAProviderThatIsDownStopsNoPasskey` |

## Mechanism

```mermaid
%% alt: The browser starts a trip and gets a cookie and the provider's address; the provider sends it back to the Organization's return page with a code; the page posts the code; the server marks the trip used, exchanges the code at the provider, checks the answer, and starts a session in a second transaction.
sequenceDiagram
  participant B as browser
  participant S as access.Service
  participant P as provider
  B->>S: POST start {organization, connection}
  S-->>B: provider address, trip cookie
  B->>P: sign in
  P-->>B: /sign-in/return/ORGANIZATION?code&state
  B->>S: POST finish {organization, code, state}
  S->>S: mark the trip used, commit
  S->>P: code, PKCE verifier, client secret
  P-->>S: ID token
  S->>S: check it, find the link, start the session, record
  S-->>B: session cookie
```

*Figure: the browser carries the code and nothing else the server trusts; what the server believes, it got from the provider itself.*

1. **Start.** The server reads the provider's discovery document (kept 10 minutes), keeps a trip of 5 minutes with a sealed nonce and PKCE verifier, and gives the browser the provider's address and a cookie. `state` names the Organization and the trip. The cookie names the same trip and holds a secret of which the row keeps only a sealed hash.
2. **Return.** The provider sends the browser to `/sign-in/return/` and the Organization's id. That page posts what it was given from our own origin, so the session and trip cookies stay `SameSite=Strict`. It must take the code out of the address before it does anything else, and send no referrer.
3. **Finish.** The server compares the cookie, the `state` and the Organization, marks the trip used and commits. Only then does it ask the provider, with no transaction open. A trip is spent even when what follows fails.
4. **End.** A second transaction checks that the connection is still on and still the one the trip began with, does what the trip was for, and records it. A trip is for one of four things: to sign in, to link, to accept an invitation, or to prove again who the member is.

### What a provider is believed about

The issuer, the subject, and when the person proved who they are. The answer is checked by a maintained library (`go-oidc`), and by us where the library leaves a choice: the closed list of algorithms (RS, ES and PS with SHA-256, 384 or 512, and EdDSA), exactly one audience, `azp`, an RSA key of at least 2048 bits, the time it was issued and the length of the subject. No token of a provider is kept, so Launchway cannot act for a person there.

### A return address for each Organization

An installation has many Organizations, and any of them can connect a provider it runs itself. With one return address for all, a hostile provider could send a browser on to another Organization's provider and be handed that provider's code (the mix-up attack). The Organization's id in the return address closes this: a provider sends a code only to an address registered with it, and the server refuses a code that arrives at the page of another Organization. The id is not a secret.

### Refusals

Every refused return is the same 401, and the installation's trail records it under the step that was refused. The Organization's ledger does not: a refused return proves nobody, so it has no member to name. A provider that does not answer is a 503 that says to use a passkey.

### Later: operators

An operator cannot sign in through a provider in this slice. The design allows it. The provider client and the trip know nothing of Organizations beyond the row they were read from, so an operator's provider would be a connection of the installation with tables of its own and its own return address, set by whoever runs the host. An operator must never use a connection of an Organization, since its Owner controls it.

## Data model

| Table | Walled | What carries an invariant |
|---|---|---|
| `kernel.identity_connections` | yes | `client_secret_sealed` is an envelope; unique name; `state` is `off` or `on` |
| `kernel.external_identities` | yes | `subject_sealed` is an envelope and `subject_index` a blind index; one link for an account, and one for a member, at a connection |
| `kernel.identity_ceremonies` | yes | `binding_sealed` and `exchange_sealed` are envelopes; `used_at` is set once |
| `kernel.person_sessions` | no | `connection_id` names the connection a session began at |
| `kernel.people` | no | `recovered_at` is the last recovery |

## Failure modes

| Situation | What happens | Error value |
|---|---|---|
| The provider is down, slow, redirects or answers too much | The trip is spent; passkeys work | 503 `unavailable` |
| The provider refuses the code, or its answer does not hold | Nobody is signed in | 401 `unauthenticated` |
| An account nobody linked | Nobody is signed in and nobody is made | 401 `unauthenticated` |
| A connection turned on while its provider cannot be read, or signs with the client secret | It stays off, and the answer says why | 422 |
| The last way in would go | Nothing changes | 409 `conflict` |
| A person is disabled at the provider | They cannot sign in again; an open session lasts until its 8 hours end, unless the connection is turned off | none |

## Limits

| Limit | Value | Source |
|---|---|---|
| Life of a trip | 5 minutes | `access.CeremonyLife` |
| Life of a session that began at a provider | 8 hours | `access.ProviderSessionLife` |
| Connections of an Organization | 10 | `access.MaxIdentityConnections` |
| One request to a provider, and one step of a trip | 5 seconds, 8 seconds | `idprovider` |
| A document of a provider | 256 KiB, 32 keys | `idprovider` |
| Steps that talk to providers at once, on a server | 64, and 8 for one issuer | `idprovider` |

## Trade-offs

- **A page that posts the code, not a route the provider calls.** Rejected: a `GET` route that ends the trip, which needs cookies that travel from another site. Cost: a page between the provider and the session.
- **An account must be linked by a member, or come with an invitation.** Rejected: matching the e-mail address, which a provider may let its people choose. Cost: each member links once.
- **Sessions of 8 hours, and no provider token kept.** Rejected: keeping a refresh token to ask the provider again. Cost: the hours in which someone disabled at the provider keeps an open session.
- **The issuer of a connection is never changed.** The links belong to the accounts of that issuer. Cost: a new issuer is a new connection, and members link again.

## Verification

`kernel/access/identity_test.go` runs every flow against PostgreSQL and a provider in the test (`idprovidertest`) that misbehaves on request. `kernel/access/internal/idprovider/idprovider_test.go` holds the checks of the answer and the limits of the requests.

## Known limits

- The pages are not built, so the flow has no browser test yet.
- An invitation can be accepted with an account only below the API: no route starts it, because an Organization has no connection before its first Owner, and inviting others is not built.
- A provider with a certificate of a private authority cannot be connected.
