# Architecture

This page describes the shape Launchway is being built to. Parts that are not merged yet are marked, and the [status page](status.md) has the full list.

## Three layers

1. **The kernel** holds the few things every feature needs. It is small and stable.
2. **Modules** are features. Each one is a folder that uses the kernel and nothing else. A module never uses another module.
3. **Commands** are the programs that start the kernel with its modules. Nothing uses a command.

The checks enforce these rules. A kernel part that imports a module, or a module that imports a module, fails the build.

## What each kernel part guarantees

| Part | What it guarantees | State |
|---|---|---|
| Data | Connections and transactions with timeouts, three database logins with different rights, ordered migrations, and every query written as SQL and generated into typed code. The data layer refuses to open under a login that has too many rights. | merged |
| Tenancy | An Organization owns its data, and no Organization can see or change another's rows. The wall is enforced in the database, so a mistake in the code above it cannot open it. | in review |
| Expression | The one expression language, CEL. An expression is checked on save and evaluated within limits, and gives the same answer for the same values. | in review |
| Jobs | Background work is a job saved with the change that asked for it. It survives a restart and runs behind the same wall. | in review |
| Blob storage | Large files kept outside the database, addressed by what they contain. | planned |
| API framework | One way to describe and serve an endpoint, with sign-in, limits and errors handled once. | planned |
| Keys and secrets | One place that holds keys and secret values, with no secret in a log or a record. | planned |
| Events and audit | Every change announced once and recorded once. | planned |
| Module interface | How a module plugs in: its tables, its interface description and its code. | planned |
| Web shell | The frame of the web interface that modules add pages to. | in review (first piece) |

Alongside these, a few small packages are the only places allowed to do dangerous things: wait, tell the time, start a process, make an HTTP client, start background work, read configuration. Everywhere else is refused by a check. [The gates](gates.md) lists them.

## Modules sit behind an interface

A module adds one feature by plugging into the kernel through the module interface. It owns its tables, its interface description and its code. Modules are admitted one at a time. Git hosting is planned to be the first.

## Extensions run out of process

Code that is not part of Launchway, such as an extension written by someone else, does not run inside the server. It runs in a process of its own and talks to the platform over a defined interface. It reaches only what it was given, and it comes in through the intake path in the [principles](principles.md): fetched once, scanned, approved and stored.

## Cells are the unit of scale

A cell is a complete, independent copy of the platform with its own database. An Organization lives in one cell. To grow, you add cells and place Organizations in them. Cells are created and managed through an API, and so can be driven from Terraform. In the tenancy work that is in review, the record of an Organization names the cell that holds it.

## PostgreSQL per cell, Kubernetes as the target

Each cell uses one PostgreSQL database. There is no second database engine. Kubernetes is the target platform, for self-hosting and for the service. The repository holds a placeholder for the chart and no working deployment yet.
