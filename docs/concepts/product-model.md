---
title: "Product model"
level: concepts
status: in-development
branch: web-gates
question: "What are Organization, Project, repository, pull request, Flight, Launch, Clearance, Station and cell?"
---

# Product model

**Question.** What are Organization, Project, repository, pull request, Flight, Launch, Clearance, Station and cell?

**Up:** [Concepts](index.md)  
**Down:** [Organizations and isolation](tenancy.md) · [Scale model](scale-model.md) · [Stations](next/stations.md) · [Architecture](../architecture/index.md)

This page names the objects of the platform and says which of them exist as code. Two exist: the **Organization**, which owns every row, and the **cell**, which holds Organizations. The others are named by the web application, which is in development, and have no stored form.

## Ownership

An Organization owns everything stored for an Organization. It has an identifier, a slug, a name, a state and a home cell, and every row a customer owns carries the Organization's identifier.

A cell is one deployment unit with its own PostgreSQL database. An Organization has one home cell, and a cell serves only its own Organizations: a request for another cell's Organization is refused with the name of its home cell. Nothing sends a request to another cell.

```mermaid
%% alt: An Organization belongs to one cell and owns Projects, which hold repositories, which receive pull requests; only the Organization and its cell exist as stored data.
erDiagram
  CELL ||--o{ ORGANIZATION : "home cell"
  ORGANIZATION ||--o{ PROJECT : "owns"
  PROJECT ||--o{ REPOSITORY : "holds"
  REPOSITORY ||--o{ PULL_REQUEST : "receives"
```

*Figure: ownership runs from the cell to the Organization to its Projects; only the Organization is stored, and the web application names the rest.*

## Code

A **Project** is a folder of repositories inside an Organization. A **repository** is one Git repository. A **pull request** is a proposed change to a repository that is reviewed before it is merged. The web application shows these objects on preview data; nothing stores them.

## Delivery

A **pipeline** is the set of steps a person defines to build, test and deliver the code of a repository. A **Flight** is one run of a pipeline. A **Launch** is a deployment of a built version to an environment. A **Clearance** is an approval the platform requires before something proceeds: a Flight step, a Launch, or a change to a protected pipeline definition. The web application names all of them, and no server code implements them. What a pipeline definition is, and who controls it, is stated on [your pipeline is yours](your-pipeline-is-yours.md) and [protected pipeline definitions](protected-pipeline-definitions.md).

## Execution

A **Station** is the program that runs on the Organization's side and connects outbound only. It is not built. [Stations](next/stations.md) states what is fixed about it.

## What exists, by object

| Object | Exists as | More |
|---|---|---|
| Organization | Stored, with a lifecycle | [Organizations and isolation](tenancy.md) |
| Cell | A deployment unit the stored Organization names | [Scale model](scale-model.md) |
| Project, repository, pull request | Names in the web application | [Web application](web-app.md) |
| Pipeline, Flight, Launch, Clearance | Names in the web application | None |
| Station | Design only | [Stations](next/stations.md) |

## Go deeper

- [Organizations and isolation](tenancy.md): how Organizations are kept apart.
- [The wall](../architecture/tenancy/wall.md) and [Organization lifecycle](../architecture/tenancy/lifecycle.md): invariants, states and deletion.
- [Schema](../reference/schema.md): the stored form of an Organization.
