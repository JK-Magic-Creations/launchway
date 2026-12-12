# Architecture overview

<Status s="built" />

Launchway is a Go program organized in four layers. A small **kernel** provides the parts every feature needs. **Modules** build product features on the kernel. **Commands** assemble kernel and modules into a running program. **Tools** and test helpers check the other layers and are never part of the product. The dependency rules between the layers are not conventions: a test fails the build when a rule is broken.

## The layers

```mermaid
%% alt: Four layers. Commands at the top wire kernel parts and modules. Modules sit on the kernel and never import each other. The kernel parts are access, api, data, events, expression, jobs, keys, module, observe, storage and tenancy. Tools and test helpers sit outside the product and check it.
flowchart TB
  CMD["cmd/server<br/>wires the program"]
  MOD["modules/*<br/>product features"]
  subgraph K["kernel/*"]
    direction LR
    API["api"] --- ACC["access"] --- TEN["tenancy"] --- DAT["data"]
    EVT["events"] --- JOB["jobs"] --- EXP["expression"] --- STO["storage"]
    KEY["keys"] --- MODP["module"] --- OBS["observe"]
  end
  TOOLS["tools/*, internal/testlib<br/>checks and test helpers"]
  CMD --> MOD
  CMD --> K
  MOD --> K
  TOOLS -.->|"inspect"| K
  TOOLS -.->|"inspect"| MOD
```

*Figure: The four layers and the direction of dependencies. Solid arrows are imports the product code may have; dotted arrows show what the checks inspect.*

| Layer | Directory | Responsibility |
|---|---|---|
| Kernel | `kernel/*` | The parts every module needs: `access`, `api`, `clock`, `data`, `events`, `expression`, `httpclient`, `invariant`, `jobs`, `keys`, `module`, `observe`, `proc`, `storage`, `tenancy`. It holds no product features. |
| Modules | `modules/*` | Product features. A module is built on the kernel and implements the interface defined in `kernel/module`. |
| Commands | `cmd/*` | The programs. `cmd/server` is the server; today it is a placeholder that prints a line and exits. |
| Tools | `tools/*`, `internal/testlib` | The checks, the generators and the helpers used by tests. Product code never imports them. |

## Maturity of the kernel parts

| Part | Maturity | What exists |
|---|---|---|
| Quality gates and judge | Available | The `make check` gates, the judge, the layout and ban rules. See [quality gates](quality-gates.md). |
| `data` | Available | Pool, transactions, three logins, migrations, generated queries, the migration checker. See [data layer](data-layer.md). |
| `tenancy` | Available | The Organization wall in the database. See [multi-tenancy](tenancy.md). |
| `expression` | In review | The expression language. See [expression language](expressions.md). |
| `jobs` | In review | The queue. See [job queue](job-queue.md). |
| Web application | In development | The web interface. See [web application](web-app.md). |
| `access`, `api`, `events`, `keys`, `module`, `observe`, `storage` | Next | A package with a documented purpose and no working code. |

## How a request is meant to travel

The sequence below is the design the layer rules and the data-layer code enforce. Only `tenancy` and `data` have working code in the request path today; the API and access steps are named parts without code and are marked "not written yet" in the diagram.

```mermaid
%% alt: A request enters through the API part, is identified by the access part, is given a handle bound to one Organization by the tenancy part, and the module runs generated queries in a transaction from the data layer against PostgreSQL. API and access are not written yet.
sequenceDiagram
  participant C as Client
  participant A as api, access (not written yet)
  participant M as Module
  participant T as tenancy
  participant D as data
  participant P as PostgreSQL
  C->>A: request
  A->>M: identified request
  M->>T: ask for a handle for one Organization
  T->>D: open a transaction
  D->>P: begin, then bind the Organization
  M->>P: generated queries, row-level security applies
  P-->>M: rows of that Organization only
  M-->>C: response
```

*Figure: The path of a request through the layers. The wall is applied inside the database, so a module cannot read another Organization's rows even by mistake.*

## Dependency rules and how they are enforced

The rules are in `tools/archtest/imports_test.go`. The test lists every package and its imports, follows chains of imports, and reports each violation with the chain that causes it.

| Rule | Meaning |
|---|---|
| Nothing imports a command | `cmd/*` is the top of the graph. |
| The kernel never imports a module | Modules depend on the kernel, never the reverse. |
| A module never imports another module | Modules cooperate through the kernel, not through each other. |
| Product code never imports the tools | `tools/*` is not part of the product. |
| Test helpers are for test files only | `internal/testlib` is imported only by tests, apart from its own packages. |
| A module gets its transactions from the tenancy part | A module never imports `kernel/data` directly. |
| Only a closed list imports the data layer | `kernel/data`, `kernel/tenancy`, `cmd/server`, `tools/migcheck` and `internal/testlib`. A test names every entry, so growing the list shows in review. |

Beyond imports, `quality/rules.json` carries 55 `bans`: each is a pattern the `arch` gate refuses in product code, such as `sql-text` (SQL written in Go), `database-driver` (a driver imported outside the data layer), `goroutine` (work started outside the job queue), `sleep`, `clock-real` and `expression-engines`. Every rule has a fixture that must be refused, checked by `TestEveryRuleHasAFixtureThatIsRefused`. The rules, the gates and the judge that runs them are described in [quality gates](quality-gates.md).

## Where to go next

- [Concepts](../concepts/index.md): a screenful per area.
- [Internals](../internals/index.md): schemas, SQL, algorithms and source links.
- [Roadmap](../roadmap.md): what is in development now and what comes next.
