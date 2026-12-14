---
title: "Projects"
level: concepts
status: in-development
branch: perm1
question: "How does an Organization arrange what it keeps into folders?"
---

# Projects

**Question.** How does an Organization arrange what it keeps into folders?

**Up:** [Concepts](index.md) · [Product model](product-model.md)  
**Down:** [Projects](../architecture/projects/index.md) · [Projects reference](../reference/projects.md)

A **Project** is a folder of an Organization. Projects nest, each has a path made of the names from the top down (`platform/api/v1`), and everything a module keeps for the Organization (a repository, a pipeline, a package) lives in exactly one of them. The kernel keeps the folders and the register of what lives in each; it does not know what a module's resource is.

## The problem it solves

An Organization that keeps everything in one flat list cannot say "this team's work" or "everything under payments", cannot hand a part of its work to someone, and cannot move a group of things at once. A folder whose name is its only address breaks every link and script when it is renamed. A folder tree that the database walks row by row gets slower with every level and every member.

## What it is

- Every Organization has a **default Project** from its first moment, before anything is written: a solo developer never makes a folder and never sees an empty place to put things.
- A Project is made at the top or below another, to a depth the Organization sets (8 unless it says otherwise, never past the installation's ceiling).
- A Project is renamed and moved with everything below it. Its old path still leads to it until another Project takes that path.
- An archived Project is frozen with everything below it: nothing is made, moved, renamed or placed in it, and it is still read.
- A Project is deleted only when it holds nothing, or, when asked, with every empty Project below it in one recorded operation.
- A module declares the kinds of resource it keeps in its manifest. It places, moves and removes only its own kinds, and only through its unit of work, so every change is an entry in the Organization's ledger.
- Each resource has a visibility: private, the Organization, or public where the Organization allows public things.

```mermaid
%% alt: An Organization holds a tree of Projects. The default Project sits at the top beside platform. Platform holds api, which holds v1. Resources of two modules sit in the Projects: a repository in v1 and a package in the default Project.
flowchart TD
  ORG["Organization"] --> DEF["default"]
  ORG --> PLAT["platform"]
  PLAT --> API["platform/api"]
  API --> V1["platform/api/v1"]
  V1 -. "holds" .-> R1["repository (Git module)"]
  DEF -. "holds" .-> R2["package (packages module)"]
```

*Figure: Projects nest under the Organization, and each resource of a module lives in exactly one of them.*

## Guarantees

| Guarantee | Condition | Held by |
|---|---|---|
| One Organization cannot see, find or reach a Project or resource of another, not even whether a path exists. | None. | [Invariants](../architecture/projects/index.md#invariants) |
| The default Project exists, reads the same before and after it is first written, and is never deleted, archived or moved below another. | None. | [Invariants](../architecture/projects/index.md#invariants) |
| A path names one Project; an old path leads to the Project that had it until another takes it. | The Organization keeps at most its limit of old paths; the oldest go first. | [Moves and old paths](../architecture/projects/index.md#moves-and-old-paths) |
| Every change of a Project, a setting or a resource is an entry in the Organization's ledger, written with the change. | None. | [Invariants](../architecture/projects/index.md#invariants) |
| Finding a Project by path, listing a folder and checking where a resource lives take the same few index reads with ten thousand Projects and a million resources as with ten. | None. | [Scale](../architecture/projects/index.md#scale) |

## What it is not

- It is not who may do what. A Project is the place a grant applies at; the rights are a separate part.
- It does not delete a module's resources. A Project that holds anything is not deleted; the module removes its own things first.
- It does not store display names or descriptions. A path is an address of lowercase names; a module or the web application keeps the words people read.
