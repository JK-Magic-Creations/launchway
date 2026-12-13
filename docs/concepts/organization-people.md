---
title: "Organizations and their people"
level: concepts
status: in-development
branch: access2
question: "How does an operator open an Organization, and how do its people sign in to it?"
---

# Organizations and their people

**Question.** How does an operator open an Organization, and how do its people sign in to it?

**Up:** [Concepts](index.md)  
**Down:** [People and Organization operations](../architecture/access/people.md) · [Reference](../reference/people-and-organizations.md) · [Create an Organization](../development/create-an-organization.md) · [First run of an Owner](../development/owner-first-run.md)

An operator creates an **Organization** and receives one **invitation** link for its first **Owner**. A **person** is someone who signs in with passkeys; inside an Organization the person is a **member**, with an id and a **role** of its own. The person's passkeys belong to the installation, so one person can be a member of several Organizations with the same passkeys. The operator never reaches into an Organization's data: the operator opens it, suspends it, resumes it and deletes it.

## The problem it solves

If the operator who creates an Organization could also act inside it, every Organization would trust the installation's staff with its pipelines and secrets. If a person's account were a row inside one Organization, the same person would need one passkey per Organization and could not be told apart from a stranger. A link that grants ownership and lives forever is a key left under the doormat. A change of role that one server learns of and another does not lets a removed Owner keep acting.

## Guarantees

| Guarantee | Meaning | Held by |
|---|---|---|
| The operator stays outside | Operator routes are outside every Organization; an operator's session on an Organization's route is refused, and a person's session on an operator's route is refused | [IAM-22, IAM-24](../architecture/access/people.md#invariants) |
| Two credentials, two cookies | An operator's session lives in `__Host-lw_operator` and a person's in `__Host-lw_session`; each route reads only its own | [IAM-22](../architecture/access/people.md#invariants) |
| One link, once, for 72 hours | The first Owner's link works once, for 72 hours, is voided by the next one the operator issues, and never reaches a log or a record | [IAM-25, IAM-26, IAM-27](../architecture/access/people.md#invariants) |
| Sign-in tells nothing | A wrong Organization, a person who is no member and an unknown passkey are refused the same way | [IAM-28](../architecture/access/people.md#invariants) |
| Roles hold on every server | A role change reaches every server within 2 seconds; the last Owner keeps the role | [IAM-29, IAM-30](../architecture/access/people.md#invariants) |
| Deleting ends access | Once a deletion begins nobody signs in; the deletion ends every session and membership | [IAM-31, IAM-32](../architecture/access/people.md#invariants) |
| Everything is recorded | The operator's work is in the installation's trail; what the Organization must know is in its own ledger | [IAM-23, OPS-3](../architecture/access/people.md#invariants) |

## How it fits

```mermaid
%% alt: An operator creates an Organization and gets a link; the first Owner opens the link in a browser, registers a passkey and becomes a member with a session; later sign-ins name the Organization and use the same passkey.
sequenceDiagram
  participant O as operator
  participant S as server
  participant P as first Owner
  O->>S: create the Organization
  S-->>O: invitation link, once
  O-->>P: the link, by a channel they trust
  P->>S: the link, then a new passkey
  S-->>P: member, Owner, session cookie
  P->>S: later: sign in at the Organization
```

*Figure: the link is the only thing that crosses from the operator to the Owner, and the first registration uses it up.*

## What it is not

It does not invite further members, grant roles other than Owner and Viewer, or erase a person at once (a person with no membership left is removed a day later); those are on [Identity and access](next/identity-and-access.md). Passwords are not offered: a person signs in with passkeys only. The operator's own sign-in is on [Operator access](operator-access.md).

## Go deeper

- [People and Organization operations](../architecture/access/people.md): invariants, the invitation and the rights on every server.
- [People and Organizations reference](../reference/people-and-organizations.md): operations, cookies, roles, permissions and constants.
- [Create an Organization](../development/create-an-organization.md): the operator's steps.
- [First run of an Owner](../development/owner-first-run.md): the Owner's steps, and what happens if the only passkey is lost.
