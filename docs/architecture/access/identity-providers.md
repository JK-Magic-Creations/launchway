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

Status: building. The server's part works: an Owner connects a provider and turns it on, and a member links their account, signs in with it and proves again who they are. The web application has the pages for all of it.

## Problem and scope

A company that has a sign-in system wants its people to use it. That system then decides who gets in, so Launchway must be exact about what it believes and from whom. An account at a provider is an additional way in for a member. It is not a source of members.

In scope: the connections of an Organization, the link between a member and an account, the trip of a browser to the provider and back, the session it ends in, and what can never be locked out. Out of scope: passwords, SAML, SCIM, roles taken from groups, making the provider the only way in, sign-in of a command line, and an operator's sign-in.

Terms used exactly. A **connection** is one provider an Organization connected: its issuer, a client id and a client secret. An **account** is one person at a provider, named by the issuer and the provider's `sub`. A **link** ties an account to a member. A **trip** is one journey of a browser to the provider and back.

## Invariants

| Id | Property | Enforced by | Test |
|---|---|---|---|
| IAM-55 | An account is found by the connection, the issuer and `sub` alone. An account no member linked is refused, and so is one whose link is removed while its sign-in is under way (the link is read again under the person's lock), no member is made for it, and its e-mail address, name and groups are neither used nor kept | Code (`signInByProvider`, `idprovider.Account`); database (unique `kernel.external_identities (org_id, connection_id, subject_index)`) | `TestAnAccountNobodyLinkedIsRefusedAndMakesNobody`, `TestTheDatabaseHoldsNoAccountInTheClear`, `TestASignInBesideAnUnlinkThatCameFirstGetsNoSession`, `TestAnUnlinkBesideASignInThatCameFirstEndsItsSession`, `TestASignInBesideARemovalThatCameFirstLeavesNoSession`, `TestARemovalBesideASignInThatCameFirstEndsItsSession` |
| IAM-56 | A trip is ended once, within 5 minutes, by the browser that started it, on the page of the Organization and the connection it began with. It is marked used, and that is committed, before the provider is asked for anything; a place to ask it in is taken before that, so a person told there is none still has their trip | Code (`takeTrip`, `placeForReturn`); cookie `__Host-lw_provider` (`HttpOnly`, `Secure`, `SameSite=Strict`) | `TestATripIsEndedOnceByTheBrowserThatStartedIt`, `TestAPersonToldBusyCanTryAgainWithTheSameTrip` |
| IAM-57 | An answer counts only with the PKCE verifier (S256), the nonce, the exact issuer and one audience of its own trip, a signature by one of the provider's published keys with an algorithm of the closed list, and times that hold with one minute of leeway: not expired, and issued in the last 10 minutes. `none` and algorithms keyed with the client secret are never accepted | Code (`idprovider.Client.Exchange`) | `TestACodeOfAnotherTripSignsNobodyIn`, `TestAProviderThatMisbehavesSignsNobodyIn`, the tests of `idprovider` |
| IAM-58 | A connection can end no trip of another, of another Organization or of the same one: each has its own return address, which must be the one of the trip, and the issuer a provider names in its answer (RFC 9207) must be the connection's | Code (`finishTrip`, `idprovider`) | `TestATripIsEndedOnceByTheBrowserThatStartedIt`, `TestAProviderThatMisbehavesSignsNobodyIn` |
| IAM-59 | The client secret, the subject and the trip's nonce and verifier are only in sealed columns. No answer, log line or ledger entry holds them, a code or a state | Code (`crypt.Seal`, `crypt.Blind`); contract (no field for them) | `TestTheDatabaseHoldsNoAccountInTheClear`, `TestTheLedgerSaysWhatHappenedAndNotWhoAtTheProvider`, `TestNoAnswerAboutAConnectionSaysAnythingOfItsSecret` |
| IAM-60 | The server asks a provider over https only, at a public address, within a time and a size, and follows no redirect. An inside address is reached only at the host and port of the connection's own issuer, when the operator allowed that host and port, to that Organization | Code (`idprovider.reach`, `kernel/httpclient`) | `TestAProviderInsideTheNetworkNeedsTheOperator`, `TestAnInsideProviderIsForItsPortAndItsOrganizations`, `TestAPublicProviderPointsNowhereInside` |
| IAM-61 | A sign-in through a provider is a recent proof only from the time the provider says the person proved who they are (`auth_time`); with none it is no recent proof. A step-up, a link and the acceptance of an invitation ask for a new sign-in and are refused unless the provider shows one, made during the trip; a step-up, of the member's own account | Code (`basis`, `proveFresh`) | `TestASignInWithNoRecentProofIsNotRecent`, `TestAProviderProvesWhoSomeoneIsAgainOnlyIfItSaysWhen`, `TestALinkNeedsAFreshSignInAtTheProvider`, `TestAnAcceptanceNeedsAFreshSignInAtTheProvider` |
| IAM-62 | A session that began at a provider ends 8 hours after it began, whatever is done in it | Code (`ProviderSessionLife`, `basisOfStepUp`) | `TestASessionThroughAProviderEndsAfterEightHours` |
| IAM-63 | A connection that is turned off or removed ends its sessions on every server within 2 seconds, those stepped up with a passkey included, and refuses the trips under way. A step-up with a passkey holds the connection, so it starts no session beside the turning-off | Code (`TurnOffIdentityConnection`, `sameConnection`, `basisOfStepUp`); feed `kernel.person_feed` | `TestTurningAConnectionOffEndsItsSessionsOnEveryServer`, `TestAStepUpDoesNotOutliveTheConnection` |
| IAM-64 | No change leaves a member, or an Organization's Owners, with no way in. A way in is a passkey, or a link on a connection that is on. The last passkey is never removed, linked account or not | Code (`haveWayIn`, under the lock of the Owners) | `TestTheLastWayInIsNeverRemoved`, `TestTwoConnectionsTurnedOffAtOnceLeaveOne` |
| IAM-65 | A recovery with the host's code removes the member's links, and a link made before it signs nobody in, in any Organization | Code (`recoverIdentities`, `people.recovered_at`) | `TestARecoveryUnlinksEveryAccount`, `TestALinkOlderThanARecoverySignsNobodyIn` |
| IAM-66 | Only an Owner's session with a recent proof connects, changes, turns on or off, or removes a provider, and only a member's session with one links. A program with a token can list connections and no more | Contract (`x-launchway-step-up`, no `x-launchway-bearer`) | `TestOnlyAnOwnersSessionManagesConnections`, `TestALinkNeedsALiveSessionAndAnAccountOfItsOwn` |
| IAM-67 | A refused return counts against the address it came from; a provider that is down does not, and passkeys work without it | Code (`finishTrip`) | `TestRefusedReturnsSlowTheirAddress`, `TestAProviderThatIsDownStopsNoPasskey` |
| IAM-68 | A provider's word adds or removes no passkey or SSH key, adds no deploy key, links no account, issues no join code of a Station or a server role, and confirms no replica: they ask for the proof of a passkey. One exception: a person with no passkey adds their first, or links an account, while they belong to this one Organization and the connection is on. Unlinking an account only takes a way in away, so any proof will do | Code (`provedByPasskey`, `mayAddWayIn`); column `person_sessions.proved_by` | `TestAProvidersWordMakesNoLastingCredential`, `TestAProvidersWordLetsNoMachineJoin`, `TestAFirstPasskeyNeedsOneOrganization`, `TestAFirstPasskeyNeedsTheConnectionOn` |
| IAM-69 | An API token made on a provider's word, for the member or for a service account, names the connection and ends with the maker's link to it, and with turning off or removing the connection | Code (`holdLink`, `endLinkTokens`, `closeConnection`); column `tokens.connection_id` | `TestNothingMadeThroughAProviderOutlivesItsConnection`, `TestATokenAndTheEndOfItsLinkDoNotPassEachOther` |
| IAM-70 | An Organization can fill only its own places for talking to providers, whatever issuers it types, one client address holds two of a connection's places, and an Organization learns nothing of the installation's network from a provider that cannot be reached | Code (`idprovider.enter`, `noAnswer`) | `TestAnOrganizationFillsOnlyItsOwnPlaces`, `TestOneAddressHoldsTwoOfAConnectionsPlaces`, `TestJunkFromOneAddressLeavesAnotherPersonsSignInWorking`, `TestFewStepsWaitForAPlace`, `TestAFullConnectionLeavesOtherOrganizationsTheirSignIn`, `TestAnInsideAddressNeedsTheOperator` |
| IAM-71 | A connection is turned on only when the ledger of migrations holds the last removing migration of this feature. The operator runs those once every server of the older release has stopped; such a server takes a provider's word for a passkey, and a token made there would not end with the connection | Code (`TurnOnIdentityConnection`, `olderBuildsGone`) | `TestNoConnectionIsTurnedOnBeforeTheOlderBuildIsGone` |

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
  P-->>B: /sign-in/return/ORGANIZATION/CONNECTION?code&state
  B->>S: POST finish {organization, connection, code, state}
  S->>S: mark the trip used, commit
  S->>P: code, PKCE verifier, client secret
  P-->>S: ID token
  S->>S: check it, find the link, start the session, record
  S-->>B: session cookie
```

*Figure: the browser carries the code and nothing else the server trusts; what the server believes, it got from the provider itself.*

1. **Start.** The server reads the provider's discovery document (kept 10 minutes; that there was none is remembered for 5 seconds), keeps a trip of 5 minutes with a sealed nonce and PKCE verifier, and gives the browser the provider's address and a cookie. `state` names the Organization and the trip. The cookie names the same trip and holds a secret of which the row keeps only a sealed hash.
2. **Return.** The provider sends the browser to `/sign-in/return/`, the Organization's id and the connection's. The web application takes the parameters out of the address and its history entry before it draws or asks anything, refuses one that came twice, and posts them once from our own origin, so the session and trip cookies stay `SameSite=Strict`. The Organization and the connection come from the path only. No page sends a referrer. What the provider says went wrong is neither shown nor sent on. The page it goes on to is one of our own.
3. **Finish.** The server takes a place to ask the provider in, waiting up to 2 seconds for one if few others wait; with none the answer is a 503 and the trip is as it was. Then it compares the cookie, the `state`, the Organization and the connection, marks the trip used and commits. Only then does it ask the provider, with no transaction open. A trip is spent even when what follows fails.
4. **End.** A second transaction checks that the connection is still on and still the one the trip began with, does what the trip was for, and records it. A trip is for one of four things: to sign in, to link, to accept an invitation, or to prove again who the member is.

### What a provider is believed about

The issuer, the subject, and when the person proved who they are. The answer is checked by a maintained library (`go-oidc`), and by us where the library leaves a choice: the closed list of algorithms (RS, ES and PS with SHA-256, 384 or 512, and EdDSA), exactly one audience, `azp`, an RSA key of at least 2048 bits, the time it was issued and the length of the subject. No token of a provider is kept, so Launchway cannot act for a person there.

### What a provider's word is not enough for

A person is one person in every Organization they belong to. Their passkeys and SSH keys let them in to all of them. Whoever runs the provider of one Organization can speak for its members, so a session remembers how its person last proved who they are: with a passkey, or on a provider's word. On a provider's word the person works in that Organization, and can make API tokens there, which end with the connection. What would outlive the connection, or reach another Organization, asks for a passkey: a key, a link, and whatever lets a machine join, since a Station and a server hold keys of their own.

A person who came with an account and has no passkey needs some way to a first one. They get it on the provider's word, while this is the only Organization they belong to. That passkey is then theirs and stays when the connection goes. The check is made again, under the person's lock, when the passkey is stored.

What such a member does for the Organization with their role stays, as it does for any member: a service account, a pool of Stations or a changed role is the Organization's, and the ledger says who made it.

### What the ledger holds when a connection ends

Turning a connection off, or removing it, writes one entry: it names the connection and counts the sessions and tokens that ended. There is no entry for each token. Each token's row and the entry of its issue name the connection, so the tokens that ended with it can still be found. Unlinking one member's account writes an entry for each token it ends.

A passkey or an SSH key a person added stays when the connection goes: it is theirs, and lets them in for as long as they are a member.

### A return address for each connection

An installation has many Organizations, and any of them can connect a provider it runs itself. With one return address for all, a hostile provider could send a browser on to another provider and be handed that provider's code (the mix-up attack). The ids of the Organization and the connection in the return address close this: a provider sends a code only to an address registered with it, and the server refuses a code that arrives at the page of another connection. Neither id is a secret.

### Refusals

Every refused return is the same 401, and the installation's trail records it under the step that was refused. The Organization's ledger does not: a refused return proves nobody, so it has no member to name. A provider that does not answer is a 503 that says to use a passkey. A link or a step-up without a fresh sign-in at the provider is a 422 that says so, and is in the trail like the others.

A provider that is down and one on an inside address the operator did not allow get the same words. The server's log names the reason, the issuer, the Organization and the connection.

A slug that no Organization has is looked up in the database like one that exists, and is answered the same way.

### Later: operators

An operator cannot sign in through a provider in this slice. The design allows it. The provider client and the trip know nothing of Organizations beyond the row they were read from, so an operator's provider would be a connection of the installation with tables of its own and its own return address, set by whoever runs the host. An operator must never use a connection of an Organization, since its Owner controls it.

## Data model

| Table | Walled | What carries an invariant |
|---|---|---|
| `kernel.identity_connections` | yes | `client_secret_sealed` is an envelope; unique name; `state` is `off` or `on` |
| `kernel.external_identities` | yes | `subject_sealed` is an envelope and `subject_index` a blind index; one link for an account, and one for a member, at a connection |
| `kernel.identity_ceremonies` | yes | `binding_sealed` and `exchange_sealed` are envelopes; `used_at` is set once; a trip goes with its connection |
| `kernel.person_sessions` | no | `connection_id` names the connection a session began at; `proved_by` says how its person last proved who they are |
| `kernel.tokens` | yes | `connection_id` names the connection a token ends with; the reason is then `revoked` |
| `kernel.people` | no | `recovered_at` is the last recovery |

## Failure modes

| Situation | What happens | Error value |
|---|---|---|
| The provider is down, slow, redirects or answers too much | The trip is spent; passkeys work | 503 `unavailable` |
| No place to ask the provider in comes free in 2 seconds, or enough others wait for one | The trip is as it was and can be ended again | 503 `unavailable` |
| The provider refuses the code, or its answer does not hold | Nobody is signed in | 401 `unauthenticated` |
| A link or a step-up without a fresh sign-in at the provider | Nothing changes | 422 `unprocessable` |
| A change to passkeys, keys or links on a provider's word | Nothing changes | 401 `step_up_required` |
| An account nobody linked | Nobody is signed in and nobody is made | 401 `unauthenticated` |
| A connection turned on while its provider cannot be read, or signs with the client secret | It stays off, and the answer says why | 422 |
| A connection turned on before the removing migrations of the upgrade have run | It stays off, and the answer says what to wait for | 422 |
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
| Steps that talk to providers at once, on a server | 64; 8 for one Organization, 4 for one connection, 2 of those 4 for one client address | `idprovider` |
| Wait for a place | 2 seconds | `idprovider` |
| Steps that wait for a place at once, on a server | 2; 1 for one connection; whoever comes after them is told at once that there is none | `idprovider` |
| An ended trip is kept | about an hour, then a job of the Organization removes it | `access.SweepTrips` |

## Trade-offs

- **A page that posts the code, not a route the provider calls.** Rejected: a `GET` route that ends the trip, which needs cookies that travel from another site. Cost: a page between the provider and the session.
- **An account must be linked by a member, or come with an invitation.** Rejected: matching the e-mail address, which a provider may let its people choose. Cost: each member links once.
- **A link refuses a provider that sends no `auth_time`.** Rejected: asking the person to confirm. Whoever sits at a browser left signed in at the provider would confirm as well, and their link would last. OpenID Connect obliges a provider that is asked with `max_age` to send `auth_time`. Cost: a provider that does not cannot be used for linking.
- **Sessions of 8 hours, and no provider token kept.** Rejected: keeping a refresh token to ask the provider again. Cost: the hours in which someone disabled at the provider keeps an open session.
- **The issuer of a connection is never changed.** The links belong to the accounts of that issuer. Cost: a new issuer is a new connection, and members link again.

## Verification

`kernel/access/identity_test.go` runs every flow against PostgreSQL and a provider in the test (`idprovidertest`) that misbehaves on request. `kernel/access/internal/idprovider/idprovider_test.go` holds the checks of the answer and the limits of the requests. The browser gate walks the pages and goes through a sign-in, a link and a step-up.

## Known limits

- A provider with a certificate of a private authority cannot be connected.
- People behind one client address (an office behind one router, an IPv6 /64) are served two at a time by each connection on each server. With a slow provider and many at once, some are told to try again.
- An IPv6 client address is counted by its /64, so whoever holds a larger block, such as a /48, is as many addresses as they like and can fill a connection's places from one machine.
- Places bound one address and not many: two addresses that send junk returns at once can still fill a connection's places on a server.
- A step that asks a provider with no credential holds one of the server's few places for such requests, which the program's default sets at 6, while an Organization has 8 places with providers. Two slow connections can therefore take all 6, and sign-ins of every Organization are then told to try again.
- The return page sends a return once. A person told there is no place starts again from the sign-in page, although their trip is still good.
- A recovery cannot reach the tokens made on a provider's word in another Organization. The link there signs nobody in, and its tokens live until they expire, are revoked, or the connection there is turned off.
