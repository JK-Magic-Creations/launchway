---
title: "Operator access"
level: concepts
status: in-development
branch: access1
question: "How does the person who runs the installation sign in, and how is that kept safe?"
---

# Operator access

**Question.** How does the person who runs the installation sign in, and how is that kept safe?

**Up:** [Concepts](index.md)  
**Down:** [Operator access](../architecture/access/index.md) · [Reference](../reference/operator-access.md) · [First run](../development/first-run.md)

An **operator** runs the installation: only an operator creates, suspends, resumes or deletes Organizations. An operator belongs to no Organization and signs in with a **passkey** only. The first operator registers their passkey with a one-time **host code** that a command on the server's host prints.

## The problem it solves

An installation that ships with a default password, or lets an environment variable or a header stand for a person, is open to whoever reads its manual. A password that is phished or reused opens it too. A session that cannot be taken back keeps an attacker in after the operator noticed.

## Guarantees

| Guarantee | Meaning | Held by |
|---|---|---|
| Nobody gets in by default | With no operator, every route that needs authentication answers 401; no flag, variable or header authenticates | [IAM-2, IAM-20](../architecture/access/index.md#invariants) |
| The host proves the first operator | Only who can run a command on the host, with the database's address and the keyring, gets a code; it lives 10 minutes and works once; wrong tries slow it but cannot void it, and recovery with it removes the lost passkeys | [IAM-3, IAM-4](../architecture/access/index.md#invariants) |
| Passkeys only, user verified | A sign-in needs a passkey of this origin, with a PIN or biometric check | [IAM-6](../architecture/access/index.md#invariants) |
| Sessions end | After an hour idle, twelve hours in all, on sign-out, and on every server within 2 seconds of the commit of a revoke; an open stream at its next re-check | [IAM-9, IAM-13](../architecture/access/index.md#invariants) |
| Dangerous changes ask again | Adding or removing a passkey needs a passkey assertion of the last five minutes | [IAM-12](../architecture/access/index.md#invariants) |
| Everything is recorded | Every sign-in, refusal, code, passkey change and session end is in the installation's trail | [IAM-16, IAM-18](../architecture/access/index.md#invariants) |

## How it fits

```mermaid
%% alt: The host's command issues a code into the database; the browser registers a passkey with it and gets a session cookie; every later request carries the cookie, which the identity part checks for the API.
sequenceDiagram
  participant H as host command
  participant B as browser
  participant S as server
  H->>S: setup-code (prints a code)
  B->>S: code, then a new passkey
  S-->>B: session cookie
  B->>S: requests with the cookie
  S-->>B: answers as the operator
```

*Figure: the code is the only thing that crosses from the host to the browser, and it is used up by the first registration.*

## What it is not

It is not the sign-in of people inside an Organization, which is on [Organizations and their people](organization-people.md), nor of Stations or agents, which are on [Identity and access](next/identity-and-access.md). It does not decide what a member of an Organization may do.

## Go deeper

- [Operator access](../architecture/access/index.md): invariants, the WebAuthn steps, the feed of ended sessions.
- [Operator access reference](../reference/operator-access.md): operations, cookies, host commands.
- [First run of an installation](../development/first-run.md): the steps on a new installation.
