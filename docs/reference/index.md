# Reference

Exact descriptions of every file format, setting, command and API. The pipeline, configuration
and Helm values references are checked against the code by tests, so they cannot silently fall
behind it.

| Reference | What it lists |
|---|---|
| [Pipeline file](pipeline.md) | every key of `.launchway/pipeline.yaml` and of library templates |
| [Server configuration](server-config.md) | every setting of `launchway.yaml` |
| [runner configuration](runner-config.md) | every setting of `runner.yaml` |
| [Database engines](database-engines.md) | the `launchway-db` contract: verbs, flags, the result format, error kinds and exit codes, and what Alembic support covers |
| [Helm values](helm-values.md) | every value of the Helm chart |
| [Command line](cli.md) | every command and flag of `launchway` |
| [HTTP API](http-api.md) | every route, who may call it, and what it returns |
| [Configuration objects](config-objects.md) | the kinds of configuration kept in the database, their settings, and how the API, CLI, MCP and Terraform name them |
| [Toggle protocol](toggles-protocol.md) | the HTTP calls, ruleset format, evaluation rules, bucketing hash and test vectors an SDK implements |
| [Interface parity](interface-parity.md) | every API operation against its MCP tool, CLI command and Terraform resource |
| [Accessibility conformance](accessibility-conformance.md) | each WCAG 2.2 criterion: what is supported, partly supported or not, with remarks |
| [Archive format](archive-format.md) | the document that stores another server's issues and comments read-only in a repository |
| [Work formats](work-format.md) | the stories file, promoting an archive, and the settings that configure work at a level |
| [Work queries](work-queries.md) | the query language of work search, views and boards |
| [Events and audit actions](events.md) | the Flight (run) event log, the live stream and the audit log |
| [Expressions](expressions.md) | the two expression languages (CEL decides, expr produces values), the shared names and helpers, and the limits |
| [Roles and permissions](roles.md) | what viewers, operators and admins may do |
| [Policy rules](policy-rules.md) | the policy rule catalog |
| [Vocabulary](vocabulary.md) | the words Launchway uses for its own concepts, and the rules for using them |
| [Environment variables](environment-variables.md) | what Launchway reads, and what steps receive |
| [Metrics](metrics.md) | every metric the servers and runners serve: name, type, labels, meaning |
