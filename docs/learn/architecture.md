# How the kernel fits together

<Status s="built" />

The kernel is the small, stable base that every feature will stand on. This page shows which parts are built, which are in review and which have only a name.

```mermaid
%% alt: The kernel parts. Tenancy, jobs and expression sit on the data layer, which sits on PostgreSQL. Small home packages sit beside them. Blob storage, the API framework, keys, events, access, observability and the module interface are named and empty.
flowchart TB
  subgraph built["Built (on main)"]
    data["data<br/>connections, transactions,<br/>migrations, three logins"]
    homes["home packages<br/>wait, clock, proc, httpclient,<br/>spawn, invariant"]
  end
  subgraph review["In review"]
    tenancy["tenancy<br/>the wall between Organizations"]
    jobs["jobs<br/>the background queue"]
    expression["expression<br/>CEL"]
  end
  subgraph empty["Named, no code yet"]
    others["storage, api, keys, events,<br/>access, observe, module"]
  end
  tenancy --> data
  jobs --> tenancy
  data --> pg[("PostgreSQL")]
```

## What each part guarantees

| Part | Badge | What it guarantees |
|---|---|---|
| `data` | Built | Every connection has timeouts. Three logins with different rights. Migrations run in order and are recorded. Every query is generated from SQL. The data layer refuses to open under a login with too many rights. |
| `tenancy` | In review | An Organization's rows are visible only inside a transaction bound to that Organization. The database enforces it. |
| `jobs` | In review | Background work is saved with the change that asked for it, survives a restart and runs behind the same wall. |
| `expression` | In review | Expressions are checked when saved and run within limits. |
| `wait`, `clock`, `proc`, `httpclient`, `spawn`, `invariant` | Built | The only places allowed to wait, read the time, start a process, make an HTTP client, start background work and report an impossible state. |

## Layers

1. The kernel (`kernel/`) never imports a module.
2. A module (`modules/`) uses the kernel and never another module.
3. A command (`cmd/`) starts the kernel with its modules. Nothing imports a command.

Checks refuse an import that breaks these rules. See [the gates](../gates.md) and the [repository layout](../reference/repository-layout.md).
