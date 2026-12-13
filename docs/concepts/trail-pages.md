---
title: "Trail pages"
level: concepts
status: in-development
branch: web3
question: "How does a person read an audit trail in the browser, and what does each answer of a search mean?"
---

# Trail pages

**Question.** How does a person read an audit trail in the browser, and what does each answer of a search mean?

**Up:** [Audit trail](audit-trail.md) · [Web application](web-app.md)  
**Down:** [Web application architecture](../architecture/web/index.md#the-trail-pages) · [Audit trail operations](../reference/audit-trail.md)

The **trail pages** are the two pages of the [web application](web-app.md) that read an [audit trail](audit-trail.md): the **Audit trail** of an Organization (`/o/{slug}/trail`), for a member whose role holds the right to read it, and the **Installation trail** (`/operator/trail`), for the operator. Both show the entries newest first, a page at a time, and search them the way the server does.

## What it is for

Someone who asks "who changed this, and when" needs an answer they can trust, and needs to know where the answer stops. The pages show only what the server answered, say which entries are final and which may still be joined by others, and say plainly why a search could not be answered, so that an empty page is never mistaken for "nothing happened".

## The model

- **One filter at a time.** A search takes at most one filter: on an Organization's trail its kind, its actor, its target or its request; on the installation's its kind, its Organization or its operator. Each filter reads an index of its own, which is what keeps a search fast however large the trail grows. Once one is filled in, the others are turned off, and each says why and what to do: clear the one in use first. Clearing it searches again without it. A kind is chosen from the trail's catalog; a kind the catalog does not list, in a link, is said and not searched.
- **A window of time.** The last hour, day, 7 days or 30 days, everything that can be searched (13 months), or between two moments, to the second, in the reader's own time zone; an end that is not after its start is refused on its field. A window is on the time the database recorded each entry. A span such as "the last day" is counted from the moment the search starts, and fixed then: its older pages read exactly the same span.
- **Newest first, then older.** The first page holds the newest 50 entries; "Show older" reads the next 50 from where the page before ended, with the server's cursor. The page says how many are shown, and whether there are older ones.
- **What may still arrive.** Each page shows the server's `settled_before` moment: entries newer than it may still be joined by an entry of work that is still under way. What is older is final.
- **Times.** Every time is written to the second, with its zone named, so two entries of the same minute read apart; an opened entry also shows its times in UTC, and "searchable from" is said in UTC, since the months that can be searched start in UTC.
- **After a search.** The focus moves to the results, and a screen reader hears what the search found.
- **An entry opened.** Each entry shows its kind, when it was recorded, who acted and, on an Organization's trail, how it ended. Its details hold every field the entry has: the sentence that explains its kind, both of its times, the actor, the target, the operation and request that wrote it, its facts, its id and its checksum. From there one click narrows the search to the same actor, the same target or the same request.
- **Sealed private fields.** An entry that holds private fields, such as what it says about a person, shows them as **sealed**: they are kept apart from the entry, are never shown in the list, and opening them needs a permission of its own and is itself recorded. The pages do not open them.
- **The search is the address.** The filter and the window are kept in the address of the page, so Back returns to the search before, and a link to a search opens the same search for anyone who may read it.

## What each answer means

| The page says | Why | What to do |
|---|---|---|
| No entry yet | The trail has no entry in what can be searched. | Nothing; each change is recorded as it happens. |
| No entry matches this search | The filter or the window matched none. | Widen the window, or clear the filter. |
| This search is not ready yet | A search by kind or by request reads an index that is built, a month at a time, after an upgrade. | Search by time or by another filter meanwhile; the server looks again every 30 seconds. |
| This search cannot be served now | An index this search needs is not valid, and the server refuses the search rather than read every month whole. | Try again later; the operator rebuilds the index. Other searches may still work. |
| The search took too long | The search ran past its time limit. Nothing was changed. | Narrow the window, or search by a filter. |
| The window starts before what can be searched | The start is older than the thirteen months that can be searched. | Choose a later start. |
| The trail of this Organization is not open to you | The person's role does not hold the right to read the trail, or the slug is not that of the person's Organization. The server answers both the same way, so that it never says which Organizations exist. | Check the slug; ask an Owner. |
| Your role does not read the trail | The person is a Viewer, and a Viewer reads no Organization's trail. | Ask an Owner for the role that reads it. |
| This trail has no kind named … | A link named a kind the trail's catalog does not list. It was not searched. | Choose a kind from the list. |

Each refusal also shows the request id, which finds the request in the server's log.

## Guarantees

| Guarantee | Condition | Held by |
|---|---|---|
| A search sends at most one filter, and a value the server would refuse is not sent: an id that is not one, a kind the catalog does not list, a window whose end is not after its start. | The kind is checked when the catalog could be read. | [WEB-16](../architecture/web/index.md#invariants) |
| Back and a shared link return the same search. | The address was not changed by hand; a filter or window that cannot be read is dropped, never sent. | [WEB-16](../architecture/web/index.md#invariants) |
| Older entries are read from where the last page ended, never by an offset, and a span's older pages read exactly the same span. | None. | [WEB-13](../architecture/web/index.md#invariants), [WEB-17](../architecture/web/index.md#invariants) |
| Private fields are shown as sealed and never opened by the pages. | None. | [WEB-17](../architecture/web/index.md#invariants) |
| Every time names its zone and its second; the months that can be searched are said in UTC. | None. | [WEB-17](../architecture/web/index.md#invariants) |
| After a search, the focus is on the results and what was found is announced. | The search was started on the page or by Back, not by loading the page. | [WEB-18](../architecture/web/index.md#invariants) |

## What it does not do

- It does not read oldest first: the server offers only newest first.
- It does not open private fields, nor read an entry by its id on a page of its own: the list already holds every other field.
- It does not tell a person beforehand whether they may read the trail. No operation says which permissions a member holds, so the page asks and words the answer; a Viewer is told the role is the reason.
- It does not search text: a search is by time and one exact value.

## Go deeper

- Architecture: [web application](../architecture/web/index.md#the-trail-pages).
- Reference: [audit trail operations](../reference/audit-trail.md).
- Related: [Audit trail](audit-trail.md), [Entry ledger](ledger.md).
