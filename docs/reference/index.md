---
title: "Reference"
level: reference
status: exists
question: "Which reference page holds the value I need?"
---

# Reference

**Question.** Which reference page holds the value I need?

**Up:** [How to read these docs](../how-to-read.md)

A reference page holds tables, one row for each identifier, each with its source path. The last column names the source the page is written from. Only the expression reference is checked by a test; the others are written from the source named.

## By lookup need

| I need | Page | Source |
|---|---|---|
| A configuration field, flag or environment variable and its default | [Configuration](configuration.md) | The configuration structs and `cmd/server`. |
| What the server needs, the steps to run it, and what it does not do yet | [Run the server](run-the-server.md) | `cmd/server`, `deploy/`. |
| A numeric limit and where it is defined | [Limits](limits.md) | The constants, migrations and `core.yaml`. |
| What an error value or a problem code means | [Errors](errors.md) | The error declarations and `kernel/api/core.yaml`. |
| A table, its columns and whether it is walled | [Schema](schema.md) | The migrations in `kernel/data/migrations`. |
| An exported function of `kernel/tenancy` | [Tenancy API](tenancy-api.md) | `go doc`. |
| An exported function of `kernel/jobs` and its options | [Jobs API](jobs-api.md) | `go doc`. |
| An exported function of `kernel/records` and its types | [Ledger API](ledger-api.md) | `go doc`. |
| An operation of the audit trail or of the installation's trail, its parameters and answers | [Audit trail operations](audit-trail.md) | `kernel/records/trail/contract.yaml`. |
| A kind, default, error, ledger entry or job of blob storage | [Blob storage reference](blob.md) | `kernel/blob`. |
| An operation, setting, limit, error or ledger entry of Projects | [Projects reference](projects.md) | `kernel/projects`. |
| An operation that enrolls, confirms or revokes a replica of a role server | [Role server operations](role-servers.md) | `kernel/access/contract.yaml`. |
| An operation, route class, stream field or contract extension | [API contract](api-contract.md) | `kernel/api/core.yaml` and `api/openapi.yaml`. |
| A command, flag or exit code of the `launchway` command line | [Command-line reference](cli.md) | `api/openapi.yaml` and `kernel/api/faces`. |
| A protocol version, tool rule, limit or refusal of the tools endpoint (MCP) | [Tools endpoint](mcp.md) | `kernel/api/mcp` and `kernel/api/core.yaml`. |
| An address, control, state or constant of the API explorer | [Using the API explorer](api-explorer.md) | `web/src/pages/explorer`. |
| A function or a limit of the expression language | [Expressions](expressions.md) | Tables generated from the code and checked by `TestReferenceInTheDocumentIsCurrent`. |
| A key, limit or problem code of the pipeline definition file | [Pipeline file reference](pipeline-file.md) | `modules/pipelines/definition`, checked by `TestTheReferencePageListsTheParser`. |
| Which capabilities the platform specifies, with their status, and where each is specified | [Feature ledger](feature-ledger.md) | The design pages, written by hand; planned rows describe no working software. |

This project's own gates, rules and make targets are in [Developing Launchway](../development/index.md); they bind no one who uses the platform.
