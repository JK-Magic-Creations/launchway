---
title: "API tokens"
level: architecture
status: in-development
branch: tk2
question: "How does the kernel make an API token, check it on every use, and end it on every server within two seconds?"
---

# API tokens

**Question.** How does the kernel make an API token, check it on every use, and end it on every server within two seconds?

**Up:** [Identity and access](index.md) · [People and Organization operations](people.md)  
**Down:** [Data inventory](../../reference/data-inventory.md)

Status: building. The kernel can make, check and revoke tokens, and a request that carries one is served on the routes whose contract says they accept one. No operation makes one yet: that comes after this page's mechanism, and it says here when it is built.

## Problem and scope

A program has no passkey and no browser. A command line, an automation or an agent needs a credential of its own that can be made once, held in a secret store, limited to what its holder may do, and ended without ending anyone's session. It must never be a way for a program to keep working after the person behind it lost their rights, and a copy of the database must never be a copy of the credentials.

In scope: the text of a token, the rows that keep it, its expiry, how a server finds and checks it, how a revocation reaches every server, and how a request that carries one is let in. Out of scope: the operations that make and list tokens, service accounts as an operation, the credentials the host prints, tokens for the Git transport, and tokens limited to repositories or source ranges.

Terms used exactly. A **personal token** is held by a member and starts with `lwp_`. A **service token** is held by a **service account**, a principal of an Organization that is no member, or by an **agent**, a service account of the kind that is shorter-lived; it starts with `lws_`. The **grant** of a token is the built-in role that is the most it may do. A **holder** is the member or the service account.

## Invariants

| Id | Property | Enforced by | Test |
|---|---|---|---|
| IAM-37 | The text of a token is its prefix (`lwp_` or `lws_`), 88 base 62 characters that write the version (1), the Organization's id (a UUID of version 7), the token's id and a 32-byte secret as one fixed-width number, then 6 characters of the CRC-32 of the first two parts: 98 characters in all. A text of another length, a character outside the alphabet, an unknown prefix, a wrong checksum, another version, an Organization id that is nil or not of version 7 or a nil token id is refused before any read of the database and any use of a key | Code (`parseAPIToken`, `verifyToken`) | `TestATokenRoundTripsAndOneChangedCharacterIsRefused`, `TestATokenWithABadChecksumCostsNoDatabaseRead` |
| IAM-38 | Only a sealed verifier is kept: the SHA-256 of the secret under a label of this purpose, sealed under the Organization's key with the token's row as its binding. The text, the secret and the verifier appear in no row, no log line, no entry of the ledger and no error. A copy of the table is no token, and destroying the Organization's key makes every verifier of its tokens useless | Code (`MintToken`, `sealToken`); database (`tokens_verifier_sealed_check`) | `TestATokensSecretReachesNoRowLogOrLedger` |
| IAM-39 | A token has an expiry that no token lacks: a personal token lives from 1 day to 365 days, a service token from 1 day to 90 days and an agent's from 1 day to 30 days. A life outside its bounds is `ErrLife`, and the one who makes the token chooses a default within them (90 days for a personal token, 90 for a service account's, 30 for an agent's). A role that is not built in is `ErrTokenRole`; a holder that is not an active member or service account is `ErrHolder` | Code (`MintToken`, `holderBounds`); database (`tokens_expires_at_check`) | `TestATokenNeedsAnExpiryWithinItsKindsBounds`, `TestAnExpiredTokenAndTheWrongPrefixAreRefused` |
| IAM-40 | A token is found by the id its text carries, in the Organization its text names, and its secret is compared in constant time. A secret that is not the token's is never kept in memory and never answered from memory: each guess, at a token that exists or one that does not, costs one read of the Organization's row and one use of its key (an opening of the token's verifier, or a sealing of a verifier no token has), and gives the one refusal. Only a token whose secret matched is kept. An Organization that does not exist, or is being deleted, gives the same refusal after the hash and the comparison, and no use of a key. A key that was destroyed is that refusal; a key service that cannot be reached is the busy error | Code (`verifyToken`, `token`, `sameVerifier`) | `TestAMissingTokenIdAndAWrongSecretDoTheSameWork`, `TestAWrongSecretIsAlwaysAnsweredWithTheWorkOfAMissingId`, `TestAKeyThatIsGoneRefusesAndAKeyServiceThatIsDownIsBusy`, `BenchmarkATokenLookupTakesAsLongForAMissingIdAsForAWrongSecret` |
| IAM-41 | A token revoked, or whose holder's tokens ended, is refused on every server within 2 seconds of the commit: the change writes a row of `kernel.token_feed` in its own transaction, which every server reads once a second in the snapshot of the other two feeds. A server that cannot read the feed for 2 seconds reads every token from the database; one that has not for 5 seconds forgets every token. A token a server holds in memory is read again 30 seconds after it was read, whatever the feed says. A server that revokes a token refuses it at once, before the transaction commits, for 10 seconds (a revocation that rolls back lets the token in again when that time is over); when the feed says an Organization ended, the tokens held under it are forgotten and none is kept again. Tokens are read through places of their own, apart from the sessions', so neither starves the other | Code (`RevokeToken`, `EndHolderTokens`, `Poll`, `applyTokenRowLocked`, `putToken`); database (`token_feed_target_check`) | `TestARevokedTokenIsRefusedOnEveryServerWithinTwoSeconds`, `TestATokenInMemoryIsReadAgainAfterThirtySeconds`, `TestEndingAHoldersTokensEndsThemOnEveryServer`, `TestADeletedOrganizationsCachedTokensAreRefusedWithinTwoSeconds`, `TestATokenIsRefusedAtOnceOnTheRevokingServerAndReturnsOnRollback`, `TestASprayOfTokensCannotStarveSessionReads`, `TestAFloodOfSessionReadsCannotStarveTokenReads` |
| IAM-42 | A token of one Organization is never accepted through another's: every query names the Organization, runs in a transaction bound to it, and the tables are behind the wall; and a token a server holds in memory is returned only to a lookup that names the Organization it was read under, so the same id and secret under another Organization's id (with its checksum made again) is refused from memory as from the database. A revocation made through another Organization finds no token. The database also holds the grant to the built-in roles (a service token to those a service account may hold) and a life to 366 days | Database (`kernel.wall` on the three tables; `tokens_role_check`, `tokens_service_role_check`, `tokens_expires_at_check`); code (`tokendb`, `cache.token`) | `TestATokenIsFoundByItsIdInItsOwnOrganizationOnly`, `TestACachedTokenIsRefusedUnderAnotherOrganizationsId`, `TestTheWallSuitePassesTheTokenQueries`, `TestTheTableRefusesAGrantAndALifeTheCodeWouldRefuse` |
| IAM-43 | Making a token and revoking one are each recorded in the Organization's ledger in the transaction that makes the change, as `access.token.issued` and `access.token.revoked`, with ids, the grant, the prefix, the time the token ends and who made it. Ending a holder's tokens records one revocation for each. A revocation of a token already revoked changes and records nothing | Code (`MintToken`, `RevokeToken`, `EndHolderTokens`) | `TestATokensSecretReachesNoRowLogOrLedger`, `TestEndingAHoldersTokensEndsThemOnEveryServer` |
| IAM-44 | A route accepts a bearer token only when its contract says so (`x-launchway-bearer: true`); the contract lint allows the key only on a route that needs authentication and is no step of a ceremony, either a person's route inside an Organization or an operator's outside every Organization, never on a route that asks for a recent passkey as a person's (so no operation that makes a token accepts one), never on a route of the identity part (`/v1/access/`) or of the caller's own account (`/v1/me`), and never on an operation marked `x-launchway-issues-credential`, which hands out or registers a secret (a session, a passkey, a join code, an invitation, a Station's identity, a token): a credential never makes another, and the header against forged requests is optional on it. A request with an `Authorization` header on a route that does not say so, or one that is not exactly one `Bearer <token>`, or one that also carries a session cookie of either kind, is `unauthenticated`, the same answer as no credential. A bearer request needs no `Origin` and no CSRF header: they defend a cookie, which a browser sends by itself, and a token is sent only by the program that holds it | Contract lint (`bearer`, `csrf`); code (`Authenticate`, `authenticateBearer`, `api.Bearer`) | `TestTheLintAcceptsABearerOnlyWhereItMayBe`, `TestNoOperationThatMintsAcceptsABearer`, `TestABearerIsRefusedOnARouteThatDoesNotSayItAccepts`, `TestACookieAndABearerTogetherAreRefused`, `TestABearerNeedsNoOriginOrCSRFHeader` |
| IAM-45 | What a token may do is its grant within its holder's rights as they are at the request: the Authorizer allows a permission only when both the role the token was made with and the role its holder holds now (a member's, or an active service account's) hold it, and a token is never allowed what its grant alone holds. The check of the token itself (`verifyToken`) says nothing of its holder, so the Authorizer reads the holder's role at every request, from memory while the feed is trusted: a member demoted, or a service account disabled or ended, loses the token's rights on every server within 2 seconds. A token bound to one Organization is answered as a route of an Organization that does not exist on every other, the same body | Code (`authorizeToken`, `holderRole`, `grantOf`) | `TestATokensRightsAreItsGrantWithinItsHoldersRights`, `TestADisabledServiceAccountsTokensAreRefusedOnEveryServer`, `TestATokenOfAHolderThatIsNoLongerActiveIsRefusedByTheAuthorizer`, `TestAMembersTokenFollowsTheirRoleOnEveryServer`, `TestATokenOfAnotherOrganizationGetsTheSameNotFound` |
| IAM-46 | A token carries no passkey assertion, so every operation that asks for a recent passkey refuses it with `step_up_required` at the door, before anything is read or changed; and a token has a rate bucket of its own (2 requests a second, a burst of 120), apart from its holder's and asked first, so a request the token's bucket refuses spends nothing of its holder's allowance: one program that loops uses up neither another token of the same holder nor the holder's browser. What a token is allowed still counts against its holder's bucket (50 requests a second, a burst of 100), with the holder's other requests | Code (`pipe.stepUp`, `pipe.limitCaller`) | `TestEveryStepUpRouteRefusesEveryToken`, `TestEachTokenHasItsOwnRateBucket` |
| IAM-47 | The use of a token is bookkeeping, and a request that only proves a token is alive records nothing in the ledger: each server counts in memory when a token was last used, how many requests it made in the hour and from how many networks (an IPv6 address as its /64), and writes it once a minute to `kernel.token_use`, the address sealed under the Organization's key; when a token's hour has closed, one entry `access.token.used` says how many requests and from how many networks, counts only. The write has no entry of its own, the second documented exception to IAM-35. A server notes at most 100,000 tokens between two writes (then it writes at its next beat), at most 64 networks for a token in an hour, at most 1,000 tokens to a transaction, and a write that fails is carried to the next; the time and the address of a use only move forward (an older use written later changes the count and nothing else), and what is noted for an Organization that is gone is dropped with one line in the log, not tried again | Code (`FlushTokenUse`, `tokenUses`) | `TestATokensUseIsFlushedAndRecordedOncePerHour` |
| IAM-48 | No line of the server's log shows a token: the logger the server writes through replaces any text shaped like one of the platform's credentials (`lw` and a letter, `_`, and at least 8 characters of the alphabet, in either case; a typed host or recovery code with the spaces, tabs or dashes between its groups), in a message, an attribute, a group, an error, the headers of a request, or any value that holds one (a structure, a list, a map, a value that writes itself as JSON), and the value of any attribute named `authorization`, `cookie` or `set-cookie` | Code (`observe.Scrub`, wired in the server's and the host's loggers, the one that reports a failed start, the Station's loggers, and the error log of every `http.Server` the program starts) | `TestTheLogNeverShowsAToken`, `TestScrubHidesEveryCredentialFromTheLine` |

## Mechanism

### The text

The prefix names the kind (`lwp_`, a member's; `lws_`, a service account's or an agent's), so a person and a scanner can tell what a string is, and a secret scanner can look for the prefix. The body is 65 bytes: the version, the Organization's id, the token's id and the secret. It is written in base 62 (`0-9A-Za-z`) as one number, on the left padded with `0` to exactly 88 characters, so one token has one spelling and no text with a smaller or larger number is read. The last 6 characters are the CRC-32 of the prefix and the 88 characters. The checksum is not a secret and protects nothing: it lets a server refuse a string that is not a token, a mistyped one or one cut at a line end, without a read of the database, and lets a scanner of source code tell a token from a random string. The Organization's id is in the text so that the lookup is routed to its transaction before anything is read, and so no lookup ever spans Organizations. The Organization's id is a UUID of version 7, which holds the time its Organization was made; a token reveals that, and the design accepts it.

The token's id is random, not a time, so a token cannot be guessed from when it was made.

### The verifier

A token has no field to look it up by except its id, so the row's secret is not indexed. The verifier is the SHA-256 of the secret under the label `api token`, sealed under the Organization's data key with the token's row as the row. This is how an invitation and a join code are kept. A keyed index of the secret was the design's first form; the migration check refuses it, because a blind index must index a sealed column of its own table and a token has none, and a token whose secret is itself sealed would be recoverable. So tokens follow the code that exists.

### Checking a token

`verifyToken` parses the text, hashes the secret and asks `s.cache` and then the database. A server keeps a token in memory only while its feed is trusted (its last good read of the feed began less than 2 seconds ago) and the token was read less than 30 seconds ago. Otherwise a read through the capped places finds the row by the Organization's id and the token's id in a read-only transaction bound to the Organization, opens the verifier and compares it in constant time. A read that began before a feed row that ended the token, or before an epoch the holder's end bumped, is not kept. A token expired, revoked, or of the other prefix than its row says is refused after the same comparison.

A token that does not exist in an Organization that does is answered after sealing a verifier no token has, so it costs one use of the Organization's key as opening a real verifier does. An Organization that does not exist, or is being deleted, is answered after the hash and the comparison with that same verifier, with no use of a key. This is a difference a very fine measurement could see: it is not in the constant-time claim, which is between a missing id and a wrong secret in an Organization that exists. It is accepted because an Organization's id carries 74 random bits, so it cannot be guessed to learn whether an Organization exists, and because the edge in front of a cell is where the timing of a refusal across cells is made equal.

### A token at the door

A route that accepts a bearer token says so in its contract (`x-launchway-bearer: true`), and the door passes the key to the Authenticator beside the kind of credential the route accepts. A request with an `Authorization` header (not a Station's, which signs its own) takes this branch and no other: the header must be exactly one `Bearer <token>`, the route must accept a token, and the request must carry neither cookie of the identity part; any other case is the one refusal. The text is checked as under [Checking a token](#checking-a-token), and what comes back is a caller: a member's token is the member (kind person), a service account's the account (service, or agent) with the way in `token` and the token's id as the credential's. It carries no time of a passkey, so the step-up of an operation refuses it. The grant is not in the caller: the Authorizer reads the token's grant and the holder's role at each request, so a change of either takes effect with the feed. A person's token is a person's, and a person's routes outside an Organization (their own account) and every route of the identity part never take one.

The credential's refusals are counted before the token is checked, as a session's are: a client that keeps sending a token that is refused is not looked at again for a while, and the check of a token (the hash, a read and a use of the Organization's key) is not done for it.

### Routes that need a signed-in person

A route that accepts a bearer token says so in its contract; these do not, and each needs a person who is signed in with a session, because a program that holds a token must not be able to do them with it:

- Routes that hand out a secret, marked `x-launchway-issues-credential`: issuing a join code for a pool of Stations, joining a Station, creating an Organization, issuing an Owner's invitation again, every sign-in, recovery, setup, step-up and passkey registration. A token never makes another credential.
- Routes that ask for a recent passkey (roles, owners, deletion): a token carries none.
- `updateProjectSettings`: it can make a project public, which weakens its security.
- `gitPurgeRepository` and `pipelinesPurgePipeline`: the purge cannot be undone.
- `openAuditTrailEntryPrivate`: it opens personal data.

The contract has 66 routes that accept a token.

### The use of a token

Each server notes, in memory, the use of every token it serves: the time, the network the request came from (the same address the rate limits use), and how many requests the hour has had. Once a minute it writes what it noted in one transaction for each Organization: the time and the count of the hour into `kernel.token_use` (added to what another server wrote for the same hour), and the last network sealed under the Organization's key. When a token's hour has closed, the same transaction writes one entry to the Organization's ledger, in the name of the token's holder by the token, with the number of requests and of networks. A request is never an entry. A write that fails (the Organization is suspended, the key is out of reach) is not lost: what it carried goes into the next one, until a server that stops cannot. The check of a stream that is already open is no new use.

### Ending tokens

`RevokeToken` revokes one token and writes a `token_ended` row of the feed; `EndHolderTokens` revokes every live token of a holder and writes a `holder_changed` row, which also makes every server forget what it held of the holder's rights. Both run in the transaction the caller gives, which also records the entry, so the row of the feed, the revocation and the record commit together. A server drops the token or tokens when it reads the row, and remembers a token that ended so no read that began earlier brings it back.

### Rows

| Table | Holds | Notes |
|---|---|---|
| `kernel.service_accounts` | The service accounts and agents of an Organization: kind, name, the role that is the most their tokens may hold, state | Behind the wall. Names are addresses of lower-case words and dashes. |
| `kernel.tokens` | One row for each token: holder, scheme (`lwp` or `lws`), name, grant, the sealed verifier, when it was made, when it ends, when and why it was revoked, who made it | Behind the wall. The id is the only way in. |
| `kernel.token_use` | When a token was last used, how often in the hour, and from where (sealed) | Behind the wall; bookkeeping for the use of a token, written by each server once a minute. |
| `kernel.token_feed` | The token or holder that ended, with the Organization | Global, ids only, read by every server and swept after an hour. |

## Limits

| Limit | Value | Source |
|---|---|---|
| Life of a personal token | at least 1 day, at most 365; default 90 | `access.MinTokenLife`, `access.PersonalMaxLife`, `access.PersonalLife` |
| Life of a service account's token | at least 1 day, at most 90 | `access.ServiceLife` |
| Life of an agent's token | at least 1 day, at most 30 | `access.AgentLife` |
| Characters in a token's name | 1 to 60 | `access.MaxTokenName` |
| Characters in a token's text | 98 | `apiTokenChars` |
| A revoked token is refused on every server | within 2 seconds | `trustedFor` |
| A token in memory is read again | after 30 seconds | `maxAge` |
| Tokens one server keeps in memory | 65,536, and only tokens whose secret matched | `maxCachedTokens` |
| Places to read tokens from the database at once | 16, apart from the sessions' | `fallbackPlaces` |
| A feed's word that a token ended is remembered | 1 minute: longer than a request lives (30 seconds) and the feed's bound (2 seconds) | `tokenMarkFor` |
| A server refuses a token it is revoking, before the commit | 10 seconds | `localMarkFor` |
| Requests of one token | 2 a second, a burst of 120, per server | `api.DefaultBuckets` |
| Tokens one server notes the use of between two writes | 100,000 | `maxUsedTokens` |
| Tokens one transaction writes the use of | 1,000 | `maxUseBatch` |
| Networks counted for one token in one hour | 64 | `maxUseNetworks` |
| The use of tokens is written | once a minute | `tokenUseEvery` |
| Longest life the database allows | 366 days (the kind's maximum is held in code) | `tokens_expires_at_check` |

## Known limits

- The sealed verifier binds the column and the row's id, not the grant, the holder or the expiry (as an invitation's and a join code's do), so a writer to the database could change those without the seal noticing. The tables are behind the wall, and only the identity part's login writes them.
- An Organization that has been changed or ended (the feed said so) has none of its tokens kept in memory for as long as the server remembers the feed's word, so its tokens are read from the database each time.
- No operation makes a token yet, so nothing in the product can hand one out: the routes that accept one are built, the ones that mint it come next. A token whose holder is a service account is served only as a service account the tests make.
- The requests a token is allowed count against its holder's bucket too (50 requests a second, a burst of 100), so one token that is allowed 100 requests at once uses the holder's burst; only the requests its own bucket refuses cost the holder nothing. With the default limits a token's burst of 120 is therefore reached only when its holder has spent nothing else.
- The count of requests in an hour, and the time of the last use, are noted in the memory of a server: a server that stops between two writes loses up to a minute of them, and a count that spans the turn of an hour may be filed under the later hour for up to a minute.
- The Authorizer reads the holder's role again at every request: while the feed is trusted that is a read of memory, and otherwise one read of the database through the capped places.
- An Organization that does not exist is told from one that does by a measurement finer than the constant-time claim holds (see [Checking a token](#checking-a-token)).
- A token is checked by the secret's hash, so the SHA-256 of a long, random secret is all the verifier holds; the guarantee against a copy of the table rests on the sealing under the Organization's key.
- The most tokens a holder may hold, and a list of a holder's tokens, are not built: ending a holder's tokens revokes them all in one transaction and records one entry for each.
