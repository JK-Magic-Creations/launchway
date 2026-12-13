---
title: "Audit trail"
level: concepts
status: in-development
branch: trail1
question: "How does an Organization read who did what, and how does the operator read what was done to the installation?"
---

# Audit trail

**Question.** How does an Organization read who did what, and how does the operator read what was done to the installation?

**Up:** [Concepts](index.md)  
**Down:** [Entry ledger](../architecture/ledger/index.md) · [Audit trail operations](../reference/audit-trail.md) · [Trail pages](trail-pages.md)

The **audit trail** of an Organization is its [ledger](ledger.md) as it reads it: the entries of what happened in it, newest first by the time the ledger recorded them, searched by that time and by one of kind, actor, thing or request. The **installation's trail** is the record of the work done on the installation as a whole, such as making, suspending and deleting Organizations; only an operator reads it.

## The problem it solves

A record that cannot be read when someone asks is of little use, and a record that anyone can read, or that can be read without trace, is a risk of its own. The trail is read through the platform's API like any other data, inside the Organization's wall, with a permission of its own, and every read of it is itself written into it.

## Guarantees

| Guarantee | Meaning | Held by |
|---|---|---|
| An Organization reads its own trail and nobody else's. | No list, id, cursor or filter reaches another Organization's entries; a caller who may not read an Organization's trail is told the Organization does not exist. | [REC-19](../architecture/ledger/index.md#invariants), [REC-20](../architecture/ledger/index.md#invariants) |
| Only an operator reads the installation's trail. | The permission is the operator's, and the tenancy part refuses any other caller even if it were granted. | [REC-21](../architecture/ledger/index.md#invariants) |
| Reading the trail leaves a trace. | Each read that answers is recorded with it, before the answer: the first reads of a caller in a minute one by one with what was searched, the rest as one count; every opening of personal data on its own. A read that cannot be recorded is not answered, and a refused attempt is recorded as a denial. | [REC-22](../architecture/ledger/index.md#invariants) |
| Pages are whole. | A page continues where the last ended, across a month and while entries are written, without skipping or repeating an entry recorded before the first page; an entry of a transaction that was still running then can land below a page already read, by at most as long as that transaction ran, and shows on a new first page. A cursor that was changed, moved or is too old is refused. | [REC-23](../architecture/ledger/index.md#invariants) |
| What is settled is said. | Each page says when entries became final: those recorded before `settled_before` will never be joined by another or change order, because no write lasts longer than 60 seconds; a copy or a follower of the trail keeps only those, reading window after window up to it, and reads the rest again later; the newest-first pages of an open window are a view, not a feed. | [REC-31](../architecture/ledger/index.md#invariants) |
| Thirteen months can be searched, and the rest is said to be archived. | A search that starts earlier is refused as archived, never answered as if nothing happened. | [REC-24](../architecture/ledger/index.md#invariants) |
| The cost of a search does not grow with the trail. | Each month of the window is read by one walk of the index that holds the filter and the order, for the rows the page still needs and one more, and the walk stops when the page is full: at most (page + 1) rows from each of at most 14 months, whatever the filter, its value and the statistics. A page is full unless the search has no more entries. | [REC-25](../architecture/ledger/index.md#invariants), [REC-26](../architecture/ledger/index.md#invariants), [REC-30](../architecture/ledger/index.md#invariants) |
| Personal data in an entry is opened, not listed. | Private fields are never in a list or an entry; opening them needs a permission of its own, is recorded, and checks them against the entry. Fields that were erased, or whose key was destroyed, cannot be opened by anyone, and each says so. | [REC-27](../architecture/ledger/index.md#invariants) |

## How it fits

The trail adds reads to the ledger and nothing else: the entries are those the parts write. An entry names who acted by an opaque id, never by a name, so an entry stays readable and says nothing more about a person after the person is erased. A suspended Organization can still read its trail; one that is being deleted, or is deleted, is gone, its trail with it. The installation's trail keeps the record that an Organization was deleted.

## What it is not

- It is not an export: the months older than thirteen are kept, and are not yet readable, because the export of archived months is a later piece of work.
- It is not a full-text search: a search filters by time and by one exact kind, actor, thing or request.
- It does not show private fields in a list, and no part writes private fields yet: the reads and the opening are built and tested, the writing side is not.
- It does not prove that no entry was removed: the ledger is not sealed yet.

## Go deeper

- Architecture: [invariants, failure modes and limits](../architecture/ledger/index.md).
- Reference: [the operations, their parameters and their answers](../reference/audit-trail.md), [ledger API](../reference/ledger-api.md).
- Related: [Entry ledger](ledger.md), [API](api.md), [Organizations and isolation](tenancy.md).
