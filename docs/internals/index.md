---
title: "Internals"
level: internals
status: exists
question: "Which package holds which mechanism?"
---

# Internals

**In short.** Internals pages describe exactly how the built parts work: the algorithm, the state, the locks, the races and the tests that hold each property. They are written for engineers who review or change the code, and for architects who want to check a claim down to the source. Each page sits below the Architecture page of its part.

**Up:** [Architecture](../architecture/index.md)  
**Down:** [Reference](../reference/index.md)

Level 3 of the documentation describes mechanisms: algorithms, SQL statements, locks, races, constants and the tests that hold them. A reader has the source open beside the page. [Concepts](../concepts/index.md) and [Architecture](../architecture/index.md) come first.

## Code map

The table gives each package with its Internals pages and the status of its area.

| Area | Status | Package or path | Internals pages |
|---|---|---|---|
| Data layer | Exists | `kernel/data`, `kernel/data/setup` | [Transaction handle](data/transaction-handle.md), [Migration runner](data/migration-runner.md), [Setup and login check](data/setup-and-login-check.md) |
| Multi-tenancy | Exists | `kernel/tenancy`, `kernel/tenancy/admin`, `internal/testlib/wall` | [Binding](tenancy/binding.md), [Sweep](tenancy/sweep.md), [Wall suite](tenancy/wall-suite.md) |
| Expression language | Exists | `kernel/expression` | [Check](expressions/check.md), [Metering](expressions/metering.md) |
| Job queue | Exists | `kernel/jobs`, `kernel/jobs/operate` | [Claim path](jobs/claim-path.md), [Wakes and folds](jobs/wakes-and-folds.md), [Servers and saturation](jobs/servers-and-saturation.md), [Failure, schedules and singletons](jobs/failure-schedules-singletons.md) |
| Blob storage | In development | `kernel/blob`, `kernel/blob/store/...` | [Blob storage mechanisms](blob/index.md), [Growing objects](blob/growing.md) |
| API framework | In development | `kernel/api`, `kernel/api/contract`, `kernel/api/internal/door` | [Pipeline](api/pipeline.md), [Idempotency and audit](api/idempotency-and-audit.md), [Limits and cursors](api/limits-and-cursors.md), [Contract checks](api/contract-checks.md) |
| Web application | Exists | `web` | [Structure](web/structure.md) |

The packages that have no Internals page each hold one capability, described in the `doc.go` of the package.

| Package | Capability |
|---|---|
| `kernel/clock` | The clock, real or fake. |
| `kernel/wait` | Waiting with a reason, back-off and jitter. |
| `kernel/proc` | Running a process with an explicit environment and a timeout, buffered (`Run`, ten minutes) or streamed (`Stream`: input and output never held, group signals before the leader is reaped, bounded output draining, and every caller Read and Write joined before return). |
| `kernel/httpclient` | The HTTP client with timeouts, redirect limits, an egress guard and extra roots for a private certificate authority. |
| `kernel/spawn` | Goroutines with a name and a panic handler. |
| `kernel/invariant` | A state the code has made impossible. |
| `kernel/module` | The files of a module's migrations. |
| `kernel/access`, `events`, `keys`, `observe`, `storage` | A `doc.go` only; see [Concepts](../concepts/index.md#next) for the planned parts. |

## How these pages are checked

How these pages are checked is described in [This documentation site](../development/this-site.md).
