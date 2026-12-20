---
title: "Inventory"
level: architecture
status: in-development
question: "How does the platform keep the Products an Organization runs and the facts of each Project, and how does it list Projects so a person can find the right one?"
---

# Inventory

**Question.** How does the platform keep the Products an Organization runs and the facts of each Project, and how does it list Projects so a person can find the right one?

**In short.** A **Product** is the upper record of what an Organization runs: a name, a description, who is accountable for it for the business and how important it is. A **Project** is the kernel's folder; the inventory adds facts to it (what it is for, who owns it, which group supports it, how important it is, which Product it is part of, its tags and links) and never makes a second kind of Project. The Projects page reads one searchable list of Projects, filtered and paged, and a click on a Project reads its facts.

::: warning In development
The first part is built on `main`: Products, the facts of Projects, stars and the searchable list of Projects, served by the API with the permissions `inventory.read` and `inventory.manage`. Identifier schemes, custom fields and the names an Organization gives the levels are the second part of the same module and are described below as planned until they are built. Health, components, runs, security results and graph fields are not in the list yet: the list answers only what is true today.
:::

**Up:** [Architecture](../index.md)  
**Down:** [Projects](../projects/index.md) · [Modules](../modules/index.md) · [The software graph](../graph/index.md)

## Problem and scope

An Organization that runs software needs one place that says what it runs, who answers for each part and how the parts group. It must work with no setup for one person, and it must bend to the shape of a large company where an application service has an identifier and everything under it (repositories, environments, servers, service accounts, directory groups) is tied to that identifier. The inventory therefore keeps facts on the Projects the kernel already has, groups Projects under Products, and keeps lists of external identifiers that an Organization defines for itself.

In scope: Products, the facts of Projects, stars, the Projects list with its search and filters. Planned in the same module: identifier schemes and the identifiers on Products and Projects, definitions of custom fields and their values, and the names an Organization gives the levels. Out of scope here: the health, activity and security of a Project (they are filled in by the modules that see them), components and relationships, connections to other inventory systems, and evidence packs.

| Who | What they get |
|---|---|
| One person | Every Project is listed at once, with no Product and no facts to type. The default Project is listed as "No project yet". |
| A team | Products that group Projects, an owner and a support group on each Project, tags, links, stars for the Projects a person comes back to, and a search over all of it. |
| A large company | The same, with Products and Projects carrying the identifiers its other systems use, and fields of its own. |

## Invariants

| Id | Property | Held by | Test that must fail it | Status |
|---|---|---|---|---|
| INV-1 | There is one concept of Project: the kernel's. The inventory keeps facts keyed by the Project's id and never makes a Project. | Facts table keyed by the kernel Project id; the Project is read through the kernel's register on every call. | Ask for the facts of an id the kernel does not know: not found. | Building |
| INV-2 | Everything is walled per Organization: every table is behind the wall, every query names the Organization, and an id of another Organization names nothing. | `kernel.wall` on every table; the wall suite. | Read, change or star a Project or Product of another Organization: not found. | Building |
| INV-3 | A Project nobody described is still listed, under no Product, and the default Project is listed as "No project yet". | The list reads the kernel's index of paths and adds facts where there are any. | List an Organization that made nothing: the default Project is there. | Building |
| INV-4 | A fact a person wrote is marked as manual, and what the platform fills in on its own is marked as default, so a later automatic fill never replaces a person's value. | The `source` column of each fact row. | Describe a Project as a person: the facts are marked manual. | Building |
| INV-5 | A list is a page of the kernel's index of paths, whatever the Organization holds; a filter selects Projects by their facts first, at most the Organization's setting, and a filter that selects more is refused, never cut. | Keyset paging on the path; the setting `max_list_matches`. | Page through ten thousand Projects: none twice, none missed. | Building |
| INV-6 | A star is a person's own bookmark: only a person makes one, no one else sees it, and a person holds at most the setting's number of them. | The member id on each star; the setting `max_stars_per_person`. | Star as a service: refused. | Building |
| INV-7 | Every change leaves an entry in the ledger that names the fields, never the values, in the same transaction. | The unit of work and its end check. | Change the facts of a Project and read the entry: it names the fields only. | Building |

## Components

| Component | Path | Responsibility |
|---|---|---|
| Module | `modules/inventory` | The manifest, the contract, the records and the handlers. |
| Tables | `modules/inventory/migrations` | Products, facts of Projects, tags, stars. |
| The kernel's list | `kernel/projects` (`Units.ListIn`) | Reads the Projects of the Organization in the order of their paths, restricted to ids, or to a text in the path, or to a state. |

## Mechanism

The list takes the filters of the facts (Product, owner, tag, stars) and the search text. When any is given, the facts select Project ids first. The kernel's list then returns the page of Projects in the order of their paths, restricted to those ids, or to the paths that hold the text and the ids the facts found for it. The module reads the facts, tags, Products and the caller's stars of the page's Projects with one statement each, never one per Project.

The first person who describes a Project that has no facts and names no owner becomes its owner. A change is made at the version that was read: the answer of a read carries an ETag, the change sends it in `If-Match`, and a stale one is refused.

## Data model

| Table | Holds | Key |
|---|---|---|
| `inventory.products` | The Products of an Organization. | Organization, id; short name unique in the Organization. |
| `inventory.project_facts` | What the inventory says of a Project of the kernel. | Organization, Project id. |
| `inventory.project_tags` | The tags of a Project, one row each. | Organization, tag, Project id. |
| `inventory.stars` | The Projects a member starred. | Organization, member id, Project id. |

## Failure modes

| Failure | What happens |
|---|---|
| A filter or search selects more Projects than the Organization's setting | The list is refused with the reason, so it can be narrowed. |
| A Project is archived | Its facts are read and not changed. |
| A Product is archived | It keeps its record and its Projects and takes no more. |
| A Project is deleted in the kernel | Its facts and stars stay in the tables and are never listed; the Organization's deletion removes them. |

## Trade-offs

Facts are kept in a table of their own, not in the kernel's Project row, so the kernel stays small and a module can be left out. The price is that a filter by fact reads the facts first. The list is bounded by a setting for that reason, and the unfiltered list, which is the common case, reads only the kernel's index.

## Known limits

- The owner of a Project is the person who first described it, not the person who made it: the kernel does not tell modules when a Project is made.
- The module declares one kind of resource, for the components a person will add by hand to a Project, so that it is given the kernel's register of Projects. Nothing is placed under it yet.
- The list sorts by path only. Sorting by activity needs the activity records of the pipelines, which are not built.
