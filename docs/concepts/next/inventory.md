---
title: "Inventory"
level: concepts
status: in-development
question: "How does an Organization keep what it runs, who answers for each part, and how does it find the right Project?"
---

# Inventory

**In short.** A Product groups the Projects that make up something an Organization runs. Each Project carries facts: what it is for, who owns it, which group supports it, how important it is, its tags and links. An Organization can define identifiers and fields of its own, and name the levels as it likes. One searchable list finds a Project, and a person stars the ones they come back to.

::: warning Building
Built: Products, the facts of Projects, stars, the searchable and paged list of Projects, identifier schemes with the identifiers Products and Projects carry, custom fields with typed values, and the names an Organization gives the levels, all served by the API, the command line and the tools endpoint. Not built: health, components, runs and security results in the list, relationships, connections to other inventory systems, and evidence packs.
:::

**Up:** [Product model](../product-model.md) · [Projects](../projects.md)  
**Down:** [Inventory architecture](../../architecture/inventory/index.md) · [Software graph](../../architecture/graph/index.md)

A **Product** is the upper record of what an Organization runs: a name, a description, who answers for it for the business, and how important it is. A **Project** is the folder the kernel already keeps; the inventory adds facts to it and never makes a second kind of Project.

## The problem it solves

An Organization needs one place that says what it runs and who answers for each part. A list kept by hand in a spreadsheet drifts from the work, and a tool that demands a model of the whole company before it shows anything is not used by a team of two. The design lists every Project from the first moment, with no fact typed, and lets an Organization add as much structure as it needs.

## What a person does

| Step | One developer | An enterprise |
|---|---|---|
| Find | Every Project is listed at once; the default Project shows as "No project yet". | Search and filters over Products, owners, tags and fields, a page at a time. |
| Describe | Nothing to type. | Products, an owner and a support group for each Project, tags and links. |
| Identify | Nothing to define. | Identifier schemes the Organization defines, with a pattern and whether a value belongs to one record only, and fields of its own. |
| Name | The default level names. | Level names the Organization chooses, shown on every screen. |

## Guarantees

| Guarantee | Meaning | Held by |
|---|---|---|
| One kind of Project | Facts are kept by the kernel Project's id; the inventory never makes a Project. | [INV-1](../../architecture/inventory/index.md#invariants) |
| A Project nobody described is still listed | The list is read from the kernel's index and facts are added where there are any. | [INV-3](../../architecture/inventory/index.md#invariants) |
| A page costs the page | A search or a filter that matches a lot is never refused, and a call looks at a bounded number of entries. | [INV-5](../../architecture/inventory/index.md#invariants) |
| A person's value is never replaced | A fact a person wrote is marked as manual, and a later automatic fill does not replace it. | [INV-4](../../architecture/inventory/index.md#invariants) |

## How it fits

A Product groups Projects. Each Project is the kernel's folder with the inventory's facts, identifiers and fields added to it, and one searchable list reads the kernel's Projects together with those facts.

## What it is not

It is not a second list of Projects, and it does not fill in health or security on its own: the modules that see those will. Components, relationships and evidence packs are planned.

## Go deeper

- [Inventory architecture](../../architecture/inventory/index.md) and the [Projects concept](../projects.md).
