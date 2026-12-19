---
title: "API tokens"
level: architecture
status: in-development
branch: tk1
question: "How does the kernel make an API token, check it on every use, and end it on every server within two seconds?"
---

# API tokens

**Question.** How does the kernel make an API token, check it on every use, and end it on every server within two seconds?

**Up:** [Identity and access](index.md) · [People and Organization operations](people.md)  
**Down:** [Data inventory](../../reference/data-inventory.md)

Status: building. The kernel can make, check and revoke tokens. No route accepts one yet, and no operation makes one: those come after this page's mechanism, and each says here when it is built.

## Problem and scope

A program has no passkey and no browser. A command line, an automation or an agent needs a credential of its own that can be made once, held in a secret store, limited to what its holder may do, and ended without ending anyone's session. It must never be a way for a program to keep working after the person behind it lost their rights, and a copy of the database must never be a copy of the credentials.

In scope: the text of a token, the rows that keep it, its expiry, how a server finds and checks it, and how a revocation reaches every server. Out of scope in this slice: the routes that accept a token, the operations that make and list tokens, service accounts as an operation, the credentials the host prints, tokens for the Git transport, and tokens limited to repositories or source ranges.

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

## Mechanism

### The text

The prefix names the kind (`lwp_`, a member's; `lws_`, a service account's or an agent's), so a person and a scanner can tell what a string is, and a secret scanner can look for the prefix. The body is 65 bytes: the version, the Organization's id, the token's id and the secret. It is written in base 62 (`0-9A-Za-z`) as one number, on the left padded with `0` to exactly 88 characters, so one token has one spelling and no text with a smaller or larger number is read. The last 6 characters are the CRC-32 of the prefix and the 88 characters. The checksum is not a secret and protects nothing: it lets a server refuse a string that is not a token, a mistyped one or one cut at a line end, without a read of the database, and lets a scanner of source code tell a token from a random string. The Organization's id is in the text so that the lookup is routed to its transaction before anything is read, and so no lookup ever spans Organizations. The Organization's id is a UUID of version 7, which holds the time its Organization was made; a token reveals that, and the design accepts it.

The token's id is random, not a time, so a token cannot be guessed from when it was made.

### The verifier

A token has no field to look it up by except its id, so the row's secret is not indexed. The verifier is the SHA-256 of the secret under the label `api token`, sealed under the Organization's data key with the token's row as the row. This is how an invitation and a join code are kept. A keyed index of the secret was the design's first form; the migration check refuses it, because a blind index must index a sealed column of its own table and a token has none, and a token whose secret is itself sealed would be recoverable. So tokens follow the code that exists.

### Checking a token

`verifyToken` parses the text, hashes the secret and asks `s.cache` and then the database. A server keeps a token in memory only while its feed is trusted (its last good read of the feed began less than 2 seconds ago) and the token was read less than 30 seconds ago. Otherwise a read through the capped places finds the row by the Organization's id and the token's id in a read-only transaction bound to the Organization, opens the verifier and compares it in constant time. A read that began before a feed row that ended the token, or before an epoch the holder's end bumped, is not kept. A token expired, revoked, or of the other prefix than its row says is refused after the same comparison.

A token that does not exist in an Organization that does is answered after sealing a verifier no token has, so it costs one use of the Organization's key as opening a real verifier does. An Organization that does not exist, or is being deleted, is answered after the hash and the comparison with that same verifier, with no use of a key. This is a difference a very fine measurement could see: it is not in the constant-time claim, which is between a missing id and a wrong secret in an Organization that exists. It is accepted because an Organization's id carries 74 random bits, so it cannot be guessed to learn whether an Organization exists, and because the edge in front of a cell is where the timing of a refusal across cells is made equal.

### Ending tokens

`RevokeToken` revokes one token and writes a `token_ended` row of the feed; `EndHolderTokens` revokes every live token of a holder and writes a `holder_changed` row, which also makes every server forget what it held of the holder's rights. Both run in the transaction the caller gives, which also records the entry, so the row of the feed, the revocation and the record commit together. A server drops the token or tokens when it reads the row, and remembers a token that ended so no read that began earlier brings it back.

### Rows

| Table | Holds | Notes |
|---|---|---|
| `kernel.service_accounts` | The service accounts and agents of an Organization: kind, name, the role that is the most their tokens may hold, state | Behind the wall. Names are addresses of lower-case words and dashes. |
| `kernel.tokens` | One row for each token: holder, scheme (`lwp` or `lws`), name, grant, the sealed verifier, when it was made, when it ends, when and why it was revoked, who made it | Behind the wall. The id is the only way in. |
| `kernel.token_use` | When a token was last used, how often in the hour, and from where (sealed) | Behind the wall; bookkeeping for the use of a token, written by a later slice. |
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
| Longest life the database allows | 366 days (the kind's maximum is held in code) | `tokens_expires_at_check` |

## Known limits

- The sealed verifier binds the column and the row's id, not the grant, the holder or the expiry (as an invitation's and a join code's do), so a writer to the database could change those without the seal noticing. The tables are behind the wall, and only the identity part's login writes them.
- An Organization that has been changed or ended (the feed said so) has none of its tokens kept in memory for as long as the server remembers the feed's word, so its tokens are read from the database each time.
- No route accepts a token and no operation makes one: the text is checked and the rows are kept, nothing more. Nothing in the product can use one yet.
- An Organization that does not exist is told from one that does by a measurement finer than the constant-time claim holds (see [Checking a token](#checking-a-token)).
- A token is checked by the secret's hash, so the SHA-256 of a long, random secret is all the verifier holds; the guarantee against a copy of the table rests on the sealing under the Organization's key.
- The most tokens a holder may hold, and a list of a holder's tokens, are not built: ending a holder's tokens revokes them all in one transaction and records one entry for each.
