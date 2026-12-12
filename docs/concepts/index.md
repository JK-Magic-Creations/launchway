# Concepts

<Status s="built" />

Launchway is a build and delivery platform. The documentation has three levels, and every page links down to the next.

| Level | Section | Answers |
|---|---|---|
| 1 | **Concepts** (this section) | What an area is, why it exists and what it guarantees. One screenful and one diagram per area. |
| 2 | [Architecture](../architecture/index.md) | How it works: components, flows, state, invariants, failure modes, design decisions. |
| 3 | [Internals](../internals/index.md) and [Reference](../reference/index.md) | The mechanisms: schemas, SQL, algorithms, limits, errors and source files. |

## Areas

| Area | Maturity | In one sentence |
|---|---|---|
| [Quality gates and the judge](quality-gates.md) | Available | Every change passes the same checks, run with the main branch's rules. |
| [Data layer](data-layer.md) | Available | All database access goes through one layer with bounded time, least-privilege logins and checked migrations. |
| [Multi-tenancy](tenancy.md) | In review | Organizations are isolated by the database, not by application code. |
| [Expression language](expressions.md) | In review | One language for conditions and values, checked when saved and metered when run. |
| [Job queue](job-queue.md) | In review | Background work kept in the database, fair between Organizations. |
| [Web application](web-app.md) | In development | The web interface: a dashboard of cards, Projects, repositories and pull requests. |

Maturity labels mean: **Available**, on the main branch and covered by the checks. **In review**, written and on a branch. **In development**, being written now. **Next**, nothing written yet. The [roadmap](../roadmap.md) lists what is current. Terms are defined in the [glossary](../glossary.md).
