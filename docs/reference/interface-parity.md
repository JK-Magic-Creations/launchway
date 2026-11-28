---
title: Interface parity
---

# Interface parity

Everything Launchway can do is available through the HTTP API, the MCP server and the command line, with the same permissions and the same checks, and every kind of configuration is planned as a Terraform resource. This page is generated from the table the tests check (`internal/parity`): a route in the API without a row, a row naming an MCP tool or command that does not exist, or a growing number of gaps fails the build.

A gap is something an interface lacks today; the number may only go down. An exemption is an operation that is not for people or agents, with the reason.

| Operation | MCP tool | CLI command | Terraform | Status |
|---|---|---|---|---|
| `GET /.well-known/launchway/signing-key.pub` | `get_signing_installation_key` | `signing installation-key` | — | exempt: the same public key as a plain file at a fixed address, for allowed-signers files and anyone verifying without signing in |
| `GET /.well-known/oauth-protected-resource/mcp` | — | — | — | exempt: sign-in, health checks, the MCP endpoint itself, the runner enrolment handshake or hosted files: not an operation on configuration or runs |
| `GET /access/f/open/{token}` | — | — | — | exempt: the click-through that opens a pod's port in the browser: it needs the sign-in of the person who opened it and works once |
| `DELETE /access/f/s/{sid}/{path...}` | — | — | — | exempt: a pod's port in the browser: the session's own cookie is the permission, checked again every minute |
| `GET /access/f/s/{sid}/{path...}` | — | — | — | exempt: a pod's port in the browser: the session's own cookie is the permission, checked again every minute |
| `HEAD /access/f/s/{sid}/{path...}` | — | — | — | exempt: a pod's port in the browser: the session's own cookie is the permission, checked again every minute |
| `OPTIONS /access/f/s/{sid}/{path...}` | — | — | — | exempt: a pod's port in the browser: the session's own cookie is the permission, checked again every minute |
| `PATCH /access/f/s/{sid}/{path...}` | — | — | — | exempt: a pod's port in the browser: the session's own cookie is the permission, checked again every minute |
| `POST /access/f/s/{sid}/{path...}` | — | — | — | exempt: a pod's port in the browser: the session's own cookie is the permission, checked again every minute |
| `PUT /access/f/s/{sid}/{path...}` | — | — | — | exempt: a pod's port in the browser: the session's own cookie is the permission, checked again every minute |
| `GET /access/f/start/{token}` | — | — | — | exempt: the hand-over, on a session's own host, of the one-time click-through for that session's cookie; it works once |
| `POST /api/runner/v1/artifacts/begin` | — | — | — | exempt: the runner protocol: only runners call it, with their own credentials |
| `PUT /api/runner/v1/artifacts/chunk` | — | — | — | exempt: the runner protocol: only runners call it, with their own credentials |
| `POST /api/runner/v1/artifacts/commit` | — | — | — | exempt: the runner protocol: only runners call it, with their own credentials |
| `POST /api/runner/v1/artifacts/download` | — | — | — | exempt: the runner protocol: only runners call it, with their own credentials |
| `POST /api/runner/v1/caches/begin` | — | — | — | exempt: the runner protocol: only runners call it, with their own credentials |
| `PUT /api/runner/v1/caches/chunk` | — | — | — | exempt: the runner protocol: only runners call it, with their own credentials |
| `POST /api/runner/v1/caches/commit` | — | — | — | exempt: the runner protocol: only runners call it, with their own credentials |
| `POST /api/runner/v1/caches/discard` | — | — | — | exempt: the runner protocol: only runners call it, with their own credentials |
| `POST /api/runner/v1/caches/download` | — | — | — | exempt: the runner protocol: only runners call it, with their own credentials |
| `POST /api/runner/v1/caches/lookup` | — | — | — | exempt: the runner protocol: only runners call it, with their own credentials |
| `POST /api/runner/v1/config/state-credential` | — | — | — | exempt: the runner protocol: only runners call it, under a lease, to give a step its state credential |
| `POST /api/runner/v1/deploy/access-input` | — | — | — | exempt: the runner protocol: only runners call it, with their own credentials |
| `POST /api/runner/v1/deploy/command-done` | — | — | — | exempt: the runner protocol: only runners call it, with their own credentials |
| `POST /api/runner/v1/deploy/commands` | — | — | — | exempt: the runner protocol: only runners call it, with their own credentials |
| `POST /api/runner/v1/deploy/config-done` | — | — | — | exempt: the runner protocol: only runners call it, with their own credentials |
| `POST /api/runner/v1/deploy/config-jobs` | — | — | — | exempt: the runner protocol: only runners call it, with their own credentials |
| `POST /api/runner/v1/deploy/inspect` | — | — | — | exempt: the runner protocol: only runners call it, with their own credentials |
| `POST /api/runner/v1/deploy/inspect-chunk` | — | — | — | exempt: the runner protocol: only runners call it, with their own credentials |
| `POST /api/runner/v1/deploy/inspect-done` | — | — | — | exempt: the runner protocol: only runners call it, with their own credentials |
| `POST /api/runner/v1/deploy/lease` | — | — | — | exempt: the runner protocol: only runners call it, with their own credentials |
| `POST /api/runner/v1/deploy/observe` | — | — | — | exempt: the runner protocol: only runners call it, with their own credentials |
| `POST /api/runner/v1/deploy/pull-request` | — | — | — | exempt: the runner protocol: only runners call it, with their own credentials |
| `POST /api/runner/v1/deploy/verify/interval` | — | — | — | exempt: the runner protocol: only runners call it, with their own credentials |
| `POST /api/runner/v1/deploy/verify/lease` | — | — | — | exempt: the runner protocol: only runners call it, with their own credentials |
| `POST /api/runner/v1/deploy/watch` | — | — | — | exempt: the runner protocol: only runners call it, with their own credentials |
| `POST /api/runner/v1/finish` | — | — | — | exempt: the runner protocol: only runners call it, with their own credentials |
| `POST /api/runner/v1/heartbeat` | — | — | — | exempt: the runner protocol: only runners call it, with their own credentials |
| `POST /api/runner/v1/lease` | — | — | — | exempt: the runner protocol: only runners call it, with their own credentials |
| `POST /api/runner/v1/leave` | — | — | — | exempt: the runner protocol: only runners call it, with their own credentials |
| `POST /api/runner/v1/logs` | — | — | — | exempt: the runner protocol: only runners call it, with their own credentials |
| `POST /api/runner/v1/runs` | — | — | — | exempt: the runner protocol: only runners call it, with their own credentials |
| `POST /api/runner/v1/start` | — | — | — | exempt: the runner protocol: only runners call it, with their own credentials |
| `POST /api/runner/v1/warm` | — | — | — | exempt: the runner protocol: only runners call it, with their own credentials |
| `POST /api/runner/v2/join` | — | — | — | exempt: sign-in, health checks, the MCP endpoint itself, the runner enrolment handshake or hosted files: not an operation on configuration or runs |
| `POST /api/runner/v2/rotate` | — | — | — | exempt: sign-in, health checks, the MCP endpoint itself, the runner enrolment handshake or hosted files: not an operation on configuration or runs |
| `POST /api/runner/v2/token` | — | — | — | exempt: sign-in, health checks, the MCP endpoint itself, the runner enrolment handshake or hosted files: not an operation on configuration or runs |
| `OPTIONS /api/sdk/v1/evaluate` | — | — | — | exempt: the application protocol: SDKs call it with an SDK key, which only reads toggles; it is not an operation for people, agents or Terraform |
| `POST /api/sdk/v1/evaluate` | — | — | — | exempt: the application protocol: SDKs call it with an SDK key, which only reads toggles; it is not an operation for people, agents or Terraform |
| `GET /api/sdk/v1/ruleset` | — | — | — | exempt: the application protocol: SDKs call it with an SDK key, which only reads toggles; it is not an operation for people, agents or Terraform |
| `GET /api/sdk/v1/stream` | — | — | — | exempt: the application protocol: SDKs call it with an SDK key, which only reads toggles; it is not an operation for people, agents or Terraform |
| `POST /api/sdk/v1/telemetry` | — | — | — | exempt: the application protocol: SDKs call it with an SDK key, which only reads toggles; it is not an operation for people, agents or Terraform |
| `DELETE /api/state/v1/{project}/{workspace}` | — | — | — | exempt: the Terraform and OpenTofu http backend protocol: only those tools speak it |
| `GET /api/state/v1/{project}/{workspace}` | — | — | — | exempt: the Terraform and OpenTofu http backend protocol: only those tools speak it, with a run's state credential or a person's API token |
| `POST /api/state/v1/{project}/{workspace}` | — | — | — | exempt: the Terraform and OpenTofu http backend protocol: only those tools speak it |
| `PUT /api/state/v1/{project}/{workspace}` | — | — | — | exempt: the Terraform and OpenTofu http backend protocol: only those tools speak it |
| `LOCK /api/state/v1/{project}/{workspace}/lock` | — | — | — | exempt: the Terraform and OpenTofu http backend protocol: only those tools speak it (people lock with state lock) |
| `UNLOCK /api/state/v1/{project}/{workspace}/lock` | — | — | — | exempt: the Terraform and OpenTofu http backend protocol: only those tools speak it (people unlock with state unlock) |
| `GET /api/v1/access/grants` | — | — | — | exempt: the grants of access to running workloads are set in the server's configuration; this lists them for an administrator's page, and an agent has no use for them |
| `GET /api/v1/access/sessions` | — | — | — | exempt: the sessions of a person (everyone's for an administrator) for the web interface; the audit log is the record |
| `DELETE /api/v1/access/sessions/{sid}` | — | `exec`, `port-forward` | — | exempt: ends a person's own session |
| `POST /api/v1/access/sessions/{sid}/input` | — | `exec`, `port-forward` | — | exempt: what a person types in a session |
| `GET /api/v1/access/sessions/{sid}/recording` | — | — | — | exempt: a recording is read by an administrator, as a download; an agent never reads what a shell showed |
| `GET /api/v1/access/sessions/{sid}/stream` | — | `exec`, `port-forward` | — | exempt: the live output of a session, a server-sent event stream for a person at a terminal |
| `GET /api/v1/account` | — | — | — | exempt: a person changes their own password and second factor in the browser, proving who they are again; a token or agent acts as a token, not as the person |
| `POST /api/v1/account/password` | — | — | — | exempt: a person changes their own password and second factor in the browser, proving who they are again; a token or agent acts as a token, not as the person |
| `POST /api/v1/account/recovery-codes` | — | — | — | exempt: a person changes their own password and second factor in the browser, proving who they are again; a token or agent acts as a token, not as the person |
| `DELETE /api/v1/account/second-factor` | — | — | — | exempt: a person changes their own password and second factor in the browser, proving who they are again; a token or agent acts as a token, not as the person |
| `POST /api/v1/account/second-factor` | — | — | — | exempt: a person changes their own password and second factor in the browser, proving who they are again; a token or agent acts as a token, not as the person |
| `POST /api/v1/account/second-factor/confirm` | — | — | — | exempt: a person changes their own password and second factor in the browser, proving who they are again; a token or agent acts as a token, not as the person |
| `GET /api/v1/account/sessions` | `list_my_sessions` | `account sessions` | — | equal |
| `POST /api/v1/account/sessions/end-others` | `end_my_session` | `account revoke` | — | equal |
| `DELETE /api/v1/account/sessions/{id}` | `end_my_session` | `account revoke` | — | equal |
| `POST /api/v1/account/sign-out-everywhere` | — | — | — | exempt: a person changes their own password and second factor in the browser, proving who they are again; a token or agent acts as a token, not as the person |
| `GET /api/v1/account/summary` | `get_account_summary` | `account show` | — | equal |
| `DELETE /api/v1/activity` | — | `recent` | — | exempt: a person's own privacy control (launchway recent --clear); an agent must not erase the person's trail |
| `GET /api/v1/activity` | `recent` | `recent` | — | equal |
| `PUT /api/v1/activity` | — | — | — | exempt: the pages note what a person opened, in the background; a token or agent has no pages |
| `PUT /api/v1/activity/pause` | — | `recent` | — | exempt: a person's own privacy control (launchway recent --pause); an agent must not switch the person's trail off |
| `GET /api/v1/admin/tokens` | — | — | — | gap: API tokens are made in the UI today; an MCP token must not make tokens; CLI and provider resource planned |
| `DELETE /api/v1/admin/tokens/{id}` | — | — | — | gap: API tokens are made in the UI today; an MCP token must not make tokens; CLI and provider resource planned |
| `GET /api/v1/ai/models` | `list_config (kind models)` | `models` | `launchway_model` | equal |
| `GET /api/v1/approvals` | `list_approvals` | — | — | gap: launchway has no approvals command yet |
| `GET /api/v1/archive` | `search_runs` | `history archive list` | `not needed by terraform` | equal |
| `GET /api/v1/archive/{id}` | `get_archived_run` | `history archive show` | `not needed by terraform` | equal |
| `GET /api/v1/archive/{id}/bundle` | — | `history archive fetch` | `not needed by terraform` | exempt: the bundle is a large compressed file for download; an agent reads an archived run and its logs through get_archived_run |
| `GET /api/v1/archive/{id}/logs` | `get_archived_run` | `history archive logs` | `not needed by terraform` | equal |
| `GET /api/v1/artifact-store` | — | `blobs status` | — | gap: blobs status reads the database directly; no MCP tool |
| `GET /api/v1/attention` | `attention` | `attention` | — | equal |
| `POST /api/v1/attention/dismiss` | — | — | — | exempt: a personal preference of the person at the Home page (set aside until something newer replaces it); a token or agent has no Home page |
| `POST /api/v1/attention/restore` | — | — | — | exempt: a personal preference of the person at the Home page; a token or agent has no Home page |
| `GET /api/v1/audit` | — | — | — | gap: the audit trail is read in the UI; no MCP tool or CLI command yet |
| `GET /api/v1/audit/export` | — | `audit export` | `not needed by terraform` | exempt: the export is the whole audit trail as a stream for a file or a log system; the audit list is read a page at a time |
| `GET /api/v1/audit/verify` | `verify_audit` | `audit verify` | `not needed by terraform` | equal |
| `POST /api/v1/auth/link` | — | — | — | exempt: sign-in, first-run setup and one-time links: credential flows done in a browser; the console covers them as launchway users |
| `POST /api/v1/auth/link/begin` | — | — | — | exempt: sign-in, first-run setup and one-time links: credential flows done in a browser; the console covers them as launchway users |
| `POST /api/v1/auth/link/complete` | — | — | — | exempt: sign-in, first-run setup and one-time links: credential flows done in a browser; the console covers them as launchway users |
| `POST /api/v1/auth/local/second-factor` | — | — | — | exempt: sign-in, first-run setup and one-time links: credential flows done in a browser; the console covers them as launchway users |
| `POST /api/v1/auth/local/signin` | — | — | — | exempt: sign-in, first-run setup and one-time links: credential flows done in a browser; the console covers them as launchway users |
| `POST /api/v1/auth/setup-now` | — | — | — | exempt: asks an installation that runs with no sign-in for built-in accounts: a credential flow done from the warning on the page; the console covers it as launchway users setup-code and auth.mode |
| `GET /api/v1/cache-policy` | `get_cache_policy` | `caches policy get` | `not needed by terraform` | equal |
| `PUT /api/v1/cache-policy` | `set_cache_policy` | `caches policy set` | — | exempt: MCP and CLI manage the cache policy; it is held in a table of its own, so Terraform cannot yet (backlog: make it a configuration kind) |
| `GET /api/v1/change-calendar` | `get_change_calendar` | `change calendar` | `not needed by terraform` | equal |
| `GET /api/v1/change-freezes` | `list_change_freezes` | `change freezes list` | `not needed by terraform` | equal |
| `POST /api/v1/change-freezes` | `add_change_freeze` | `change freezes add` | `not needed by terraform` | equal |
| `DELETE /api/v1/change-freezes/{id}` | `delete_change_freeze` | `change freezes remove` | `not needed by terraform` | equal |
| `GET /api/v1/change-policy` | `get_change_policy` | `change policy show` | `not needed by terraform` | equal |
| `PUT /api/v1/change-policy` | `set_change_policy` | `change policy set` | `not needed by terraform` | equal |
| `GET /api/v1/change-templates` | `list_change_templates` | `change templates` | `not needed by terraform` | equal |
| `GET /api/v1/changes` | `list_changes` | `change list` | `not needed by terraform` | equal |
| `GET /api/v1/changes/{id}` | `get_change` | `change show` | `not needed by terraform` | equal |
| `POST /api/v1/changes/{id}/approve` | `approve_change` | `change approve` | `not needed by terraform` | equal |
| `POST /api/v1/changes/{id}/cancel` | `cancel_change` | `change cancel` | `not needed by terraform` | equal |
| `POST /api/v1/changes/{id}/emergency` | `declare_emergency_change` | `change emergency` | `not needed by terraform` | equal |
| `POST /api/v1/changes/{id}/reject` | `reject_change` | `change reject` | `not needed by terraform` | equal |
| `POST /api/v1/changes/{id}/review` | `review_change` | `change review` | `not needed by terraform` | equal |
| `GET /api/v1/components` | — | — | — | gap: the component inventory is UI only so far |
| `GET /api/v1/config` | `get_config_overview` | `config overview` | — | equal |
| `POST /api/v1/config/apply` | `apply_config` | `config apply` | — | equal |
| `POST /api/v1/config/check/repository` | `check_repository` | `config check-repository` | — | equal |
| `POST /api/v1/config/check/signin` | `check_signin` | `config check-signin` | — | equal |
| `GET /api/v1/config/effective/{project}` | `get_effective_config` | `config effective` | — | equal |
| `GET /api/v1/config/export` | `export_config` | `config export` | — | equal |
| `GET /api/v1/config/history` | `get_config_history` | `config history` | — | equal |
| `POST /api/v1/config/import` | `import_config` | `config import` | — | equal |
| `GET /api/v1/config/imports` | `list_config_imports` | `config imports` | — | equal |
| `POST /api/v1/config/validate` | `validate_config` | `config validate` | — | equal |
| `GET /api/v1/config/{kind}` | `list_config` | `config list` | `data sources and resources of every kind` | equal |
| `POST /api/v1/config/{kind}` | `put_config (version -1)` | `config create` | `one resource per kind (launchway_project`, `launchway_library`, `...)` | equal |
| `DELETE /api/v1/config/{kind}/{obj}` | `delete_config` | `config delete` | `destroy of the resource` | equal |
| `GET /api/v1/config/{kind}/{obj}` | `get_config` | `config get` | `terraform import by name` | equal |
| `PUT /api/v1/config/{kind}/{obj}` | `put_config` | `config set` | `create or update of the resource` | equal |
| `GET /api/v1/config/{kind}/{obj}/history` | `get_config_history` | `config history` | `not needed by terraform` | equal |
| `POST /api/v1/config/{kind}/{obj}/restore` | `restore_config` | `config restore` | `not needed by terraform` | equal |
| `GET /api/v1/connections` | `list_connections` | `repos connection list` | — | equal |
| `POST /api/v1/connections` | `add_connection` | `repos connection add` | — | equal |
| `POST /api/v1/connections/token` | — | `repos connection add` | — | exempt: pasting a token into a browser form is a human convenience; scripts and agents give a credential reference (an environment variable or file) with the same connection add |
| `DELETE /api/v1/connections/{name}` | `remove_connection` | `repos connection remove` | — | equal |
| `GET /api/v1/dashboard/custom-widgets` | `dashboard` | `dashboard` | — | equal |
| `POST /api/v1/dashboard/custom-widgets` | `dashboard` | `dashboard` | — | equal |
| `DELETE /api/v1/dashboard/custom-widgets/{id}` | `dashboard` | `dashboard` | — | equal |
| `PUT /api/v1/dashboard/custom-widgets/{id}` | `dashboard` | `dashboard` | — | equal |
| `GET /api/v1/dashboard/custom-widgets/{id}/data` | `dashboard` | `dashboard` | — | equal |
| `GET /api/v1/dashboard/widgets` | `dashboard` | `dashboard` | — | equal |
| `DELETE /api/v1/dashboards/roles/{role}` | `dashboard` | `dashboard` | — | equal |
| `GET /api/v1/dashboards/roles/{role}` | `dashboard` | `dashboard` | — | equal |
| `PUT /api/v1/dashboards/roles/{role}` | `dashboard` | `dashboard` | — | equal |
| `GET /api/v1/deployments` | `get_deployments` | — | — | gap: launchway has no deployments command yet |
| `GET /api/v1/encryption` | `get_encryption_status` | `encryption status` | — | exempt: a read-only report of the root key and sealing progress; nothing to configure, since the root key is a bootstrap setting held outside the database |
| `GET /api/v1/encryption/root-key-copy` | — | — | — | exempt: whether a recovery copy of the root key was taken is shown in the browser guide; the audit trail records it for every interface |
| `POST /api/v1/encryption/root-key-copy` | — | — | — | exempt: taking a copy of the root key asks a person to type their password and a code again; a token or agent must never be able to export the key (the server's own console has launchway encryption) |
| `GET /api/v1/environments` | `list_config (kind environments)` | `environments list` | `launchway_environment` | equal |
| `GET /api/v1/event-source-kinds` | `list_event_source_kinds` | `event-sources kinds` | `not needed by terraform` | equal |
| `GET /api/v1/events` | `list_events` | `events list` | `not needed by terraform` | equal |
| `GET /api/v1/events/{id}` | `get_event` | `events show` | `not needed by terraform` | equal |
| `POST /api/v1/events/{id}/replay` | `replay_event` | `events replay` | `not needed by terraform` | equal |
| `GET /api/v1/findings/summary` | — | — | — | exempt: a read model for the Security findings widget: the counts of the newest Flight of each Repository, narrowed by the dashboard's viewing; the findings themselves are on get_run |
| `GET /api/v1/graph` | `graph_summary` | `graph summary` | — | equal |
| `GET /api/v1/graph/contents` | `graph_contents` | `graph contents` | — | equal |
| `GET /api/v1/graph/impact` | `graph_impact` | `graph impact` | — | equal |
| `GET /api/v1/graph/needs` | `graph_requirements` | `graph needs` | — | equal |
| `GET /api/v1/graph/neighbours` | `get_graph_node` | `graph show` | — | equal: the node's edges are in the same answer as the node; the page's expansion asks for what is next to a node, to a depth |
| `GET /api/v1/graph/node` | `get_graph_node` | `graph show` | — | equal |
| `GET /api/v1/graph/order` | `graph_build_order` | `graph order` | — | equal |
| `GET /api/v1/graph/overrides` | `list_graph_overrides` | `graph overrides` | — | equal |
| `POST /api/v1/graph/overrides` | `add_graph_override` | `graph override add` | — | equal |
| `DELETE /api/v1/graph/overrides/{id}` | `remove_graph_override` | `graph override remove` | — | equal |
| `GET /api/v1/graph/path` | `graph_path` | `graph path` | — | equal |
| `GET /api/v1/graph/placement` | `graph_placement` | `graph placement` | — | equal |
| `GET /api/v1/graph/reach` | `graph_vulnerability_reach` | `graph reach` | — | equal |
| `POST /api/v1/graph/rebuild` | `rebuild_graph` | `graph rebuild` | — | equal |
| `GET /api/v1/graph/rebuild-set` | `graph_rebuild_set` | `graph rebuild-set` | — | equal |
| `POST /api/v1/graph/rescan` | `rescan_graph` | `graph rescan` | — | equal |
| `GET /api/v1/graph/search` | `search_graph` | `graph search` | — | equal |
| `GET /api/v1/graph/specification` | `graph_machine_specification` | `graph spec` | — | equal |
| `GET /api/v1/graph/where` | `graph_where_running` | `graph where` | — | equal |
| `GET /api/v1/health-sources` | `list_config (kind health-sources)` | `health-sources` | `launchway_health_source` | equal |
| `GET /api/v1/history/policy` | `get_history_policy` | `history policy get` | `the history section of launchway_installation` | equal |
| `PUT /api/v1/history/policy` | `set_history_policy` | `history policy set` | `the history section of launchway_installation` | equal |
| `GET /api/v1/history/preview` | `preview_history_prune` | `history preview` | `not needed by terraform` | equal |
| `GET /api/v1/home` | — | — | — | exempt: a read model for the Home page, worked out from the same rule as attention, plus runs and projects that list_runs and list_projects give in full |
| `GET /api/v1/hosting-settings` | `get_hosting_settings` | `repos settings` | — | equal |
| `PUT /api/v1/hosting-settings` | `set_hosting_settings` | `repos settings` | — | equal |
| `GET /api/v1/images` | `list_images` | — | — | gap: launchway has no images command yet |
| `POST /api/v1/import/pipeline` | `import_pipeline` | `import pipeline` | `not needed by terraform` | equal |
| `POST /api/v1/imports` | `import_repositories` | `repos import` | — | equal |
| `POST /api/v1/imports/verify` | `verify_repositories` | `repos verify` | — | equal |
| `GET /api/v1/inbox` | `get_inbox` | `inbox list` | `not needed by terraform` | equal |
| `GET /api/v1/inbox/count` | `get_inbox` | `inbox count` | `not needed by terraform` | equal |
| `PUT /api/v1/inbox/done` | `mark_inbox` | `inbox done` | `not needed by terraform` | equal |
| `PUT /api/v1/inbox/read` | `mark_inbox` | `inbox read` | `not needed by terraform` | equal |
| `GET /api/v1/incidents` | `list_incidents` | `incident list` | `not needed by terraform` | equal |
| `POST /api/v1/incidents` | `declare_incident` | `incident declare` | `not needed by terraform` | equal |
| `GET /api/v1/incidents/{id}` | `get_incident` | `incident show` | `not needed by terraform` | equal |
| `POST /api/v1/incidents/{id}/confirm` | `confirm_incident` | `incident confirm` | `not needed by terraform` | equal |
| `POST /api/v1/incidents/{id}/link` | `link_incident` | `incident link` | `not needed by terraform` | equal |
| `POST /api/v1/incidents/{id}/mitigate` | `mitigate_incident` | `incident mitigate` | `not needed by terraform` | equal |
| `POST /api/v1/incidents/{id}/resolve` | `resolve_incident` | `incident resolve` | `not needed by terraform` | equal |
| `POST /api/v1/incidents/{id}/rollback` | `roll_back_incident` | `incident rollback` | `not needed by terraform` | equal |
| `GET /api/v1/info` | — | — | — | exempt: sign-in, health checks, the MCP endpoint itself, the runner enrolment handshake or hosted files: not an operation on configuration or runs |
| `GET /api/v1/insights` | `get_insights` | `insights` | — | equal |
| `GET /api/v1/inventory` | `list_inventory` | `inventory list` | `not needed by terraform` | equal |
| `GET /api/v1/inventory/components` | `list_components` | `inventory components` | `not needed by terraform` | equal |
| `PUT /api/v1/inventory/components/{id}` | `set_component` | `inventory component set` | `not needed by terraform` | equal |
| `POST /api/v1/inventory/components/{id}/assign` | `assign_component` | `inventory assign` | `not needed by terraform` | equal |
| `POST /api/v1/inventory/components/{id}/confirm` | `confirm_component` | `inventory confirm` | `not needed by terraform` | equal |
| `GET /api/v1/inventory/components/{id}/suggestions` | `suggest_assignments` | `inventory suggest` | `not needed by terraform` | equal |
| `POST /api/v1/inventory/components/{id}/unassign` | `unassign_component` | `inventory unassign` | `not needed by terraform` | equal |
| `GET /api/v1/inventory/conflicts` | `list_cmdb_differences` | `inventory differences` | `not needed by terraform` | equal |
| `POST /api/v1/inventory/conflicts/{id}/resolve` | `resolve_cmdb_difference` | `inventory differences resolve` | `not needed by terraform` | equal |
| `GET /api/v1/inventory/connection` | `get_cmdb_connection` | `inventory connection get` | `not needed by terraform` | equal |
| `PUT /api/v1/inventory/connection` | `set_cmdb_connection` | `inventory connection set` | `not needed by terraform` | equal |
| `POST /api/v1/inventory/import` | `import_cmdb_service` | `inventory import` | `not needed by terraform` | equal |
| `POST /api/v1/inventory/incidents/{id}/close` | `close_incident` | `inventory incident close` | `not needed by terraform` | equal |
| `GET /api/v1/inventory/rules` | `list_assignment_rules` | `inventory rules list` | `not needed by terraform` | equal |
| `POST /api/v1/inventory/rules` | `add_assignment_rule` | `inventory rules add` | `not needed by terraform` | equal |
| `DELETE /api/v1/inventory/rules/{id}` | `delete_assignment_rule` | `inventory rules delete` | `not needed by terraform` | equal |
| `GET /api/v1/inventory/services` | `list_cmdb_services` | `inventory services` | `not needed by terraform` | equal |
| `POST /api/v1/inventory/sync` | `sync_inventory` | `inventory sync` | `not needed by terraform` | equal |
| `GET /api/v1/launch-lines` | — | — | — | exempt: a read model for the Home page, worked out from a run's steps and deployments, which list_runs, get_run and get_deployments already give in full |
| `GET /api/v1/layouts-export` | `organize` | `organize` | — | equal |
| `POST /api/v1/layouts-import` | `organize` | `organize` | — | equal |
| `DELETE /api/v1/layouts/{page}` | `organize` | `organize` | — | equal |
| `GET /api/v1/layouts/{page}` | `organize` | `organize` | — | equal |
| `PUT /api/v1/layouts/{page}` | `organize` | `organize` | — | equal |
| `GET /api/v1/libraries` | `list_config (kind libraries)` | `libraries list` | `launchway_library` | equal |
| `GET /api/v1/libraries/{library}/steps` | `list_steps` | `steps list` | `not needed by terraform` | equal |
| `GET /api/v1/libraries/{library}/steps/{step}` | `get_step` | `steps get` | `not needed by terraform` | equal |
| `GET /api/v1/libraries/{library}/templates` | `list_templates` | — | — | gap: launchway has no templates command yet |
| `GET /api/v1/log-search` | `search_logs` | `history search-logs` | `not needed by terraform` | equal |
| `GET /api/v1/mail` | `get_mail_status` | `notices mail` | `the mail section of launchway_installation` | equal |
| `POST /api/v1/mail/test` | `send_test_mail` | `notices mail-test` | `not needed by terraform` | equal |
| `GET /api/v1/me` | — | — | — | exempt: the caller's own identity: the token is the credential for MCP and the CLI |
| `DELETE /api/v1/me/dashboard` | `dashboard` | `dashboard` | — | equal |
| `GET /api/v1/me/dashboard` | `dashboard` | `dashboard` | — | equal |
| `PUT /api/v1/me/dashboard` | `dashboard` | `dashboard` | — | equal |
| `DELETE /api/v1/me/dashboard/shared` | `dashboard` | `dashboard` | — | equal |
| `POST /api/v1/me/dashboard/shared` | `dashboard` | `dashboard` | — | equal |
| `POST /api/v1/me/favorites` | — | — | — | exempt: a person's own favorites; a token or agent has no pages |
| `DELETE /api/v1/me/layouts` | — | — | — | exempt: a person's own arrangement of the pages they look at; a token or agent has no pages |
| `DELETE /api/v1/me/layouts/{page}` | — | — | — | exempt: a person's own arrangement of the pages they look at; a token or agent has no pages |
| `PUT /api/v1/me/layouts/{page}` | — | — | — | exempt: a person's own arrangement of the pages they look at; a token or agent has no pages |
| `GET /api/v1/mirrors` | `list_mirrors` | `repos mirror status` | — | equal |
| `GET /api/v1/notices/preferences` | `get_notice_preferences` | `notices prefs` | `not needed by terraform` | equal |
| `PUT /api/v1/notices/preferences` | `set_notice_preferences` | `notices set`, `notices watch`, `notices quiet`, `notices digest` | `not needed by terraform` | equal |
| `GET /api/v1/notifications` | `list_notifications` | `notifications` | — | equal |
| `DELETE /api/v1/organize/folders/{id}` | `organize` | `organize` | — | equal |
| `PATCH /api/v1/organize/folders/{id}` | `organize` | `organize` | — | equal |
| `GET /api/v1/organize/{area}` | `organize` | `organize` | — | equal |
| `POST /api/v1/organize/{area}/folders` | `organize` | `organize` | — | equal |
| `PUT /api/v1/organize/{area}/labels` | `organize` | `organize` | — | equal |
| `POST /api/v1/organize/{area}/move` | `organize` | `organize` | — | equal |
| `GET /api/v1/outside-host-matrix` | `get_outside_host_matrix` | `repos host matrix` | — | equal |
| `GET /api/v1/outside-hosts` | `list_outside_hosts` | `repos host list` | — | equal |
| `POST /api/v1/outside-hosts` | `add_outside_host` | `repos host add` | — | equal |
| `DELETE /api/v1/outside-hosts/{name}` | `remove_outside_host` | `repos host remove` | — | equal |
| `GET /api/v1/outside-hosts/{name}/repositories` | `list_outside_host_repositories` | `repos host repositories` | — | equal |
| `POST /api/v1/outside-hosts/{name}/test` | `test_outside_host` | `repos host test` | — | equal |
| `POST /api/v1/outside-hosts/{name}/webhook` | — | — | — | exempt: the outside Git host calls it, proving itself with the connection's webhook secret; a person or agent never does |
| `GET /api/v1/outside-hosts/{name}/webhooks` | `list_outside_host_webhooks` | `repos host webhooks` | — | equal |
| `GET /api/v1/owners/{owner}/activity` | `get_owner_activity` | `repos activity` | — | equal |
| `GET /api/v1/owners/{owner}/fork-settings` | `fork_settings` | `repos fork-settings` | — | equal |
| `PUT /api/v1/owners/{owner}/fork-settings` | `fork_settings` | `repos fork-settings` | — | equal |
| `GET /api/v1/owners/{owner}/hooks` | `list_webhooks` | `repos hooks list` | `planned: launchway_webhook` | equal |
| `POST /api/v1/owners/{owner}/hooks` | `add_webhook` | `repos hooks add` | `planned: launchway_webhook` | equal |
| `DELETE /api/v1/owners/{owner}/hooks/{id}` | `delete_webhook` | `repos hooks delete` | `planned: launchway_webhook` | equal |
| `PATCH /api/v1/owners/{owner}/hooks/{id}` | `update_webhook` | `repos hooks update` | `planned: launchway_webhook` | equal |
| `GET /api/v1/owners/{owner}/hooks/{id}/deliveries` | `list_webhook_deliveries` | `repos hooks deliveries` | `planned: launchway_webhook` | equal |
| `POST /api/v1/owners/{owner}/hooks/{id}/deliveries/{delivery}/redeliver` | `redeliver_webhook` | `repos hooks redeliver` | `planned: launchway_webhook` | equal |
| `POST /api/v1/owners/{owner}/hooks/{id}/test` | `test_webhook` | `repos hooks test` | `planned: launchway_webhook` | equal |
| `GET /api/v1/people/{name}` | `get_person_profile` | `account profile` | — | equal |
| `GET /api/v1/pipelines` | `list_pipelines` | `runs pipelines` | — | equal |
| `GET /api/v1/policies` | `list_config (kind policies)` | `policy list` | `launchway_policy` | equal |
| `GET /api/v1/project-candidates` | `list_project_candidates` | `squadrons candidates` | — | equal |
| `GET /api/v1/projects` | `list_projects` | `projects list` | — | equal |
| `GET /api/v1/projects/{name}` | `get_project` | `projects get` | — | equal |
| `GET /api/v1/projects/{name}/applications/{service}/config` | `list_app_config` | `config app list` | `planned: data source launchway_app_config` | equal |
| `GET /api/v1/projects/{name}/applications/{service}/config/compare` | `compare_app_config` | `config app compare` | `not needed by terraform` | equal |
| `GET /api/v1/projects/{name}/applications/{service}/config/delivery` | `app_config_delivery` | `config app delivery` | `not needed by terraform` | equal |
| `PUT /api/v1/projects/{name}/applications/{service}/config/delivery` | `configure_app_config_delivery` | `config app delivery-set` | `planned: resource launchway_app_config_delivery` | equal |
| `GET /api/v1/projects/{name}/applications/{service}/config/explain/{setting}` | `explain_app_config` | `config app explain` | `not needed by terraform` | equal |
| `GET /api/v1/projects/{name}/applications/{service}/config/history` | `app_config_history` | `config app history` | `not needed by terraform` | equal |
| `POST /api/v1/projects/{name}/applications/{service}/config/import` | `import_app_config` | `config app import` | `not needed by terraform` | equal |
| `GET /api/v1/projects/{name}/applications/{service}/config/keys` | `list_app_config_keys` | `config app keys` | `planned: data source launchway_app_config_keys` | equal |
| `POST /api/v1/projects/{name}/applications/{service}/config/keys` | — | `config app keys` | `planned: resource launchway_app_config_key (the secret as a write-only attribute)` | exempt: an application key is a secret and is shown once: it is made in the web page or with the CLI, never through an agent's context, which would keep it |
| `DELETE /api/v1/projects/{name}/applications/{service}/config/keys/{id}` | — | `config app keys` | `planned: resource launchway_app_config_key` | exempt: revoking a key is done in the web page or with the CLI (launchway config app keys revoke); the tool list leaves key handling out of an agent's reach altogether |
| `POST /api/v1/projects/{name}/applications/{service}/config/keys/{id}/rotate` | — | `config app keys` | `planned: resource launchway_app_config_key (the secret as a write-only attribute)` | exempt: an application key is a secret and is shown once: it is made in the web page or with the CLI, never through an agent's context, which would keep it |
| `GET /api/v1/projects/{name}/applications/{service}/config/render` | `render_app_config` | `config app render` | `not needed by terraform` | equal |
| `POST /api/v1/projects/{name}/applications/{service}/config/retreat/{setting}` | `retreat_app_config` | `config app retreat` | `not needed by terraform` | equal |
| `DELETE /api/v1/projects/{name}/applications/{service}/config/settings/{setting}` | `delete_app_config_setting` | `config app define` | `planned: resource launchway_app_config_setting` | equal |
| `PUT /api/v1/projects/{name}/applications/{service}/config/settings/{setting}` | `define_app_config` | `config app define` | `planned: resource launchway_app_config_setting` | equal |
| `PUT /api/v1/projects/{name}/applications/{service}/config/values/{setting}` | `set_app_config` | `config app set` | `planned: resource launchway_app_config_value` | equal |
| `GET /api/v1/projects/{name}/badges` | `get_flight_badges` | `release badges` | — | equal |
| `PUT /api/v1/projects/{name}/badges` | `set_flight_badges` | `release badges` | — | equal |
| `DELETE /api/v1/projects/{name}/cache-policy` | `set_cache_policy` | `caches policy clear` | — | exempt: MCP and CLI manage the cache policy; it is held in a table of its own, so Terraform cannot yet (backlog: make it a configuration kind) |
| `GET /api/v1/projects/{name}/cache-policy` | `get_cache_policy` | `caches policy get` | `not needed by terraform` | equal |
| `PUT /api/v1/projects/{name}/cache-policy` | `set_cache_policy` | `caches policy set` | — | exempt: MCP and CLI manage the cache policy; it is held in a table of its own, so Terraform cannot yet (backlog: make it a configuration kind) |
| `DELETE /api/v1/projects/{name}/caches` | `delete_cache` | `caches delete` | `not needed by terraform` | equal |
| `GET /api/v1/projects/{name}/caches` | `list_caches` | `caches list` | `not needed by terraform` | equal |
| `DELETE /api/v1/projects/{name}/caches/{id}` | `delete_cache` | `caches delete` | `not needed by terraform` | equal |
| `GET /api/v1/projects/{name}/config-changes` | `list_app_config_changes_waiting` | `config app waiting` | `not needed by terraform` | equal |
| `POST /api/v1/projects/{name}/config-changes/{id}/approve` | `approve_app_config_change` | `config app approve` | `not needed by terraform` | equal |
| `POST /api/v1/projects/{name}/config-changes/{id}/reject` | `reject_app_config_change` | `config app reject` | `not needed by terraform` | equal |
| `POST /api/v1/projects/{name}/config-changes/{id}/revert` | `revert_app_config_change` | `config app revert` | `not needed by terraform` | equal |
| `POST /api/v1/projects/{name}/config-changes/{id}/withdraw` | `withdraw_app_config_change` | `config app withdraw` | `not needed by terraform` | equal |
| `GET /api/v1/projects/{name}/configuration` | `get_configuration` | `configuration overview` | `not needed by terraform` | equal |
| `GET /api/v1/projects/{name}/coverage` | — | `runs coverage` | — | gap: no MCP tool reads coverage yet |
| `DELETE /api/v1/projects/{name}/dashboard` | `dashboard` | `dashboard` | — | equal |
| `GET /api/v1/projects/{name}/dashboard` | `dashboard` | `dashboard` | — | equal |
| `PUT /api/v1/projects/{name}/dashboard` | `dashboard` | `dashboard` | — | equal |
| `POST /api/v1/projects/{name}/draft-runs` | `start_run (pipeline_text)` | — | — | gap: launchway runs start has no flag for a draft run yet |
| `GET /api/v1/projects/{name}/event-sources` | `list_event_sources` | `event-sources list` | `not needed by terraform` | equal |
| `POST /api/v1/projects/{name}/event-sources` | — | `event-sources create` | — | exempt: the signing secret is shown once and must not enter an agent's context; the console and the web interface make and rotate sources (launchway event-sources) |
| `DELETE /api/v1/projects/{name}/event-sources/{source}` | `delete_event_source` | `event-sources delete` | `not needed by terraform` | equal |
| `POST /api/v1/projects/{name}/event-sources/{source}` | — | `event-sources change` | — | exempt: the signing secret is shown once and must not enter an agent's context; the console and the web interface make and rotate sources (launchway event-sources) |
| `POST /api/v1/projects/{name}/event-sources/{source}/test` | `test_event_source` | `event-sources test` | `not needed by terraform` | equal |
| `GET /api/v1/projects/{name}/findings` | `list_findings` | `findings list` | `not needed by terraform` | equal |
| `POST /api/v1/projects/{name}/findings/accept-path` | `accept_finding` | `findings accept` | `not needed by terraform` | equal |
| `GET /api/v1/projects/{name}/findings/export` | `export_findings` | `findings export` | `not needed by terraform` | equal |
| `GET /api/v1/projects/{name}/findings/history` | `list_findings` | `findings list` | `not needed by terraform` | equal |
| `GET /api/v1/projects/{name}/findings/{fingerprint}` | `list_findings` | `findings show` | `not needed by terraform` | equal |
| `POST /api/v1/projects/{name}/findings/{fingerprint}/accept` | `accept_finding` | `findings accept` | `not needed by terraform` | equal |
| `POST /api/v1/projects/{name}/findings/{fingerprint}/reopen` | `reopen_finding` | `findings reopen` | `not needed by terraform` | equal |
| `POST /api/v1/projects/{name}/git-hook` | — | — | — | exempt: called by Git hosts and other systems with their own proof, not by people |
| `GET /api/v1/projects/{name}/inputs` | `get_project` | `projects get` | — | equal |
| `POST /api/v1/projects/{name}/inputs/resolve` | `resolve_form` | `runs form` | — | equal |
| `GET /api/v1/projects/{name}/inputs/schema` | `get_form` | `runs form` | — | equal |
| `POST /api/v1/projects/{name}/inputs/validate` | `validate_form` | `runs form` | — | equal |
| `GET /api/v1/projects/{name}/lanes` | `list_lanes` | `runs lanes` | `not needed by terraform` | equal |
| `DELETE /api/v1/projects/{name}/outside` | `detach_project_outside` | `repos outside detach` | — | equal |
| `GET /api/v1/projects/{name}/outside` | `get_project_outside` | `repos outside show` | — | equal |
| `PUT /api/v1/projects/{name}/outside` | `set_project_outside` | `repos outside attach` | — | equal |
| `POST /api/v1/projects/{name}/outside/webhook` | `setup_project_outside_webhook` | `repos outside webhook` | — | equal |
| `GET /api/v1/projects/{name}/pipeline` | `get_project` | `config get projects` | — | equal |
| `POST /api/v1/projects/{name}/pipeline` | — | — | — | gap: the pipeline editor commits to Git; agents and the CLI edit the file in the repository and check it with validate_pipeline and launchway validate |
| `GET /api/v1/projects/{name}/pipelines` | `get_project` | `pipelines` | — | equal |
| `GET /api/v1/projects/{name}/refs` | — | — | — | exempt: branch and tag picker of the UI; start_run and runs start take the ref as text |
| `GET /api/v1/projects/{name}/registry` | `list_registry_images` | `registry list` | `not needed by terraform` | equal |
| `DELETE /api/v1/projects/{name}/registry/image` | `delete_registry_image` | `registry delete` | `not needed by terraform` | equal |
| `GET /api/v1/projects/{name}/registry/image` | `inspect_registry_image` | `registry inspect` | `not needed by terraform` | equal |
| `GET /api/v1/projects/{name}/registry/images` | `list_registry_images` | `registry list`, `registry tags` | `not needed by terraform` | equal |
| `GET /api/v1/projects/{name}/registry/policy` | `get_registry_policy` | `registry policy get` | `not needed by terraform` | equal |
| `PUT /api/v1/projects/{name}/registry/policy` | `set_registry_policy` | `registry policy set` | — | exempt: MCP and CLI manage the registry policy; it is held in a table of its own, so Terraform cannot yet (backlog: make it a configuration kind) |
| `GET /api/v1/projects/{name}/registry/retention` | `preview_registry_retention` | `registry retention` | `not needed by terraform` | equal |
| `POST /api/v1/projects/{name}/registry/retention` | `run_registry_retention` | `registry retention` | `not needed by terraform` | equal |
| `DELETE /api/v1/projects/{name}/registry/tag` | `delete_registry_image` | `registry delete` | `not needed by terraform` | equal |
| `GET /api/v1/projects/{name}/release-gates` | `get_release_settings` | `release gate` | — | equal |
| `PUT /api/v1/projects/{name}/release-gates/{airfield}` | `set_release_checklist` | `release gate` | — | equal |
| `POST /api/v1/projects/{name}/release-returns` | `return_to_base` | `release return` | — | equal |
| `GET /api/v1/projects/{name}/release-settings` | `get_release_settings` | `release settings` | — | equal |
| `PUT /api/v1/projects/{name}/release-settings` | `set_release_settings` | `release settings` | — | equal |
| `GET /api/v1/projects/{name}/releases` | `list_releases` | `release list` | — | equal |
| `POST /api/v1/projects/{name}/releases` | `create_release` | `release create` | — | equal |
| `GET /api/v1/projects/{name}/releases/compare` | `compare_releases` | `release compare` | — | equal |
| `GET /api/v1/projects/{name}/releases/next` | `propose_next_release_version` | `release next` | — | equal |
| `GET /api/v1/projects/{name}/releases/notes` | `preview_release_notes` | `release notes` | — | equal |
| `DELETE /api/v1/projects/{name}/releases/{version}` | `delete_draft_release` | `release delete` | — | equal |
| `GET /api/v1/projects/{name}/releases/{version}` | `get_release` | `release show` | — | equal |
| `PATCH /api/v1/projects/{name}/releases/{version}` | `edit_release` | `release edit` | — | equal |
| `POST /api/v1/projects/{name}/releases/{version}/assets` | `attach_release_assets` | `release assets` | — | equal |
| `DELETE /api/v1/projects/{name}/releases/{version}/assets/{asset}` | `remove_release_asset` | `release assets` | — | equal |
| `GET /api/v1/projects/{name}/releases/{version}/assets/{asset}` | — | `release assets` | — | exempt: a file download is a byte stream, not a tool result; get_release gives each asset's size, SHA-256 and provenance |
| `PUT /api/v1/projects/{name}/releases/{version}/assets/{asset}` | `upload_release_file` | `release assets` | — | equal |
| `POST /api/v1/projects/{name}/releases/{version}/candidate` | `make_release_candidate` | `release candidate` | — | equal |
| `POST /api/v1/projects/{name}/releases/{version}/changelog` | `propose_release_changelog` | `release changelog` | — | equal |
| `GET /api/v1/projects/{name}/releases/{version}/checklist` | `get_release_checklist` | `release checklist` | — | equal |
| `POST /api/v1/projects/{name}/releases/{version}/clearances` | `give_release_clearance` | `release clearance` | — | equal |
| `POST /api/v1/projects/{name}/releases/{version}/notes` | `edit_release` | `release edit` | — | equal |
| `POST /api/v1/projects/{name}/releases/{version}/outside/{mirror}/retry` | `retry_outside_release` | `release outside retry` | — | equal |
| `POST /api/v1/projects/{name}/releases/{version}/plan` | `plan_release_promotion` | `release plan` | — | equal |
| `POST /api/v1/projects/{name}/releases/{version}/promote` | `promote_release` | `release promote` | — | equal |
| `POST /api/v1/projects/{name}/releases/{version}/publish` | `publish_release` | `release publish` | — | equal |
| `POST /api/v1/projects/{name}/releases/{version}/yank` | `withdraw_release` | `release yank` | — | equal |
| `GET /api/v1/projects/{name}/rollback` | `get_rollback_options` | `deployments options` | — | equal |
| `POST /api/v1/projects/{name}/rollbacks` | `rollback_deployment` | `deployments rollback` | — | equal |
| `GET /api/v1/projects/{name}/run-trigger-allows` | `list_run_trigger_allows` | `run-triggers allowed` | `not needed by terraform` | equal |
| `POST /api/v1/projects/{name}/run-trigger-allows` | `allow_run_triggers` | `run-triggers allow` | `not needed by terraform` | equal |
| `DELETE /api/v1/projects/{name}/run-trigger-allows/{downstream}` | `revoke_run_triggers` | `run-triggers revoke` | `not needed by terraform` | equal |
| `GET /api/v1/projects/{name}/run-triggers` | `list_run_triggers` | `run-triggers list` | `not needed by terraform` | equal |
| `POST /api/v1/projects/{name}/run-triggers` | `create_run_trigger` | `run-triggers create` | `not needed by terraform` | equal |
| `GET /api/v1/projects/{name}/run-triggers/graph` | `get_graph_run_triggers` | `run-triggers graph` | `not needed by terraform` | equal |
| `POST /api/v1/projects/{name}/run-triggers/graph` | `follow_graph_with_run_triggers` | `run-triggers graph` | `not needed by terraform` | equal |
| `DELETE /api/v1/projects/{name}/run-triggers/{trigger}` | `delete_run_trigger` | `run-triggers delete` | `not needed by terraform` | equal |
| `POST /api/v1/projects/{name}/runs` | `start_run` | `runs start` | — | equal |
| `GET /api/v1/projects/{name}/schedules` | `get_project` | `projects get` | — | equal |
| `GET /api/v1/projects/{name}/security` | `get_security_findings` | — | — | gap: launchway has no findings command yet |
| `POST /api/v1/projects/{name}/sources/{source}` | — | — | — | exempt: the address other systems call, signed with the source's secret: not an operation for people or agents (the console tests it with launchway event-sources test) |
| `GET /api/v1/projects/{name}/standards` | `get_standards` | `standards show`, `standards explain` | `not needed by terraform` | equal |
| `GET /api/v1/projects/{name}/standards/file` | `get_standards` | `standards show` | `not needed by terraform` | equal |
| `GET /api/v1/projects/{name}/state` | `list_state` | `state list` | `not needed by terraform` | equal |
| `GET /api/v1/projects/{name}/state/{workspace}` | `show_state` | `state show` | `not needed by terraform` | equal |
| `DELETE /api/v1/projects/{name}/state/{workspace}/lock` | `unlock_state` | `state unlock` | `not needed by terraform` | equal |
| `POST /api/v1/projects/{name}/state/{workspace}/lock` | `lock_state` | `state lock` | `not needed by terraform` | equal |
| `GET /api/v1/projects/{name}/state/{workspace}/pull` | — | `state pull` | `not needed by terraform` | exempt: raw state holds secrets in clear text by design of its format: it leaves only through the API and the command line, with a reason and an audit record, and the MCP server never returns it |
| `PUT /api/v1/projects/{name}/state/{workspace}/push` | — | `state push` | `not needed by terraform` | exempt: raw state goes in only through the API and the command line (an import or a repair); an agent has no business writing a document that holds secrets |
| `POST /api/v1/projects/{name}/state/{workspace}/rollback` | `rollback_state` | `state rollback` | `not needed by terraform` | equal |
| `GET /api/v1/projects/{name}/state/{workspace}/versions` | `list_state_versions` | `state versions` | `not needed by terraform` | equal |
| `GET /api/v1/projects/{name}/tests` | `get_test_results` | `runs tests` | — | equal |
| `GET /api/v1/projects/{name}/tests/flaky` | `list_flaky_tests` | `tests flaky` | — | equal |
| `GET /api/v1/projects/{name}/tests/history` | `get_test_results` | `runs tests` | — | equal |
| `GET /api/v1/projects/{name}/tests/shards` | `split_tests` | `tests split` | — | equal |
| `GET /api/v1/projects/{name}/tests/timings` | `split_tests` | `tests timings` | — | equal |
| `POST /api/v1/projects/{name}/toggle-apply` | `apply_toggles_file` | `toggles apply` | `the file is the declarative form: toggles.yaml applied with launchway toggles apply` | equal |
| `GET /api/v1/projects/{name}/toggle-changes` | `list_toggle_changes_waiting` | `toggles waiting` | `not needed by terraform` | equal |
| `POST /api/v1/projects/{name}/toggle-changes/{id}/approve` | `approve_toggle_change` | `toggles approve` | `not needed by terraform` | equal |
| `POST /api/v1/projects/{name}/toggle-changes/{id}/reject` | `reject_toggle_change` | `toggles reject` | `not needed by terraform` | equal |
| `POST /api/v1/projects/{name}/toggle-changes/{id}/revert` | `revert_toggle_change` | `toggles revert` | `not needed by terraform` | equal |
| `POST /api/v1/projects/{name}/toggle-changes/{id}/withdraw` | `withdraw_toggle_change` | `toggles withdraw` | `not needed by terraform` | equal |
| `GET /api/v1/projects/{name}/toggle-file` | `export_toggles_file` | `toggles export` | `the file is the declarative form: toggles.yaml applied with launchway toggles apply` | equal |
| `GET /api/v1/projects/{name}/toggle-keys` | `list_toggle_keys` | `toggles keys` | `planned: data source launchway_toggle_keys` | equal |
| `POST /api/v1/projects/{name}/toggle-keys` | — | `toggles keys` | `planned: resource launchway_toggle_key (the secret as a write-only attribute)` | exempt: an SDK key is a secret and is shown once: it is made in the web page or with the CLI, never through an agent's context, which would keep it |
| `DELETE /api/v1/projects/{name}/toggle-keys/{id}` | `revoke_toggle_key` | `toggles keys` | `planned: resource launchway_toggle_key` | equal |
| `POST /api/v1/projects/{name}/toggle-keys/{id}/rotate` | — | `toggles keys` | `planned: resource launchway_toggle_key (the secret as a write-only attribute)` | exempt: an SDK key is a secret and is shown once: it is made in the web page or with the CLI, never through an agent's context, which would keep it |
| `POST /api/v1/projects/{name}/toggle-plan` | `plan_toggles_file` | `toggles plan` | `the file is the declarative form: toggles.yaml applied with launchway toggles apply` | equal |
| `POST /api/v1/projects/{name}/toggle-revert-since` | `revert_toggle_changes_since` | `toggles revert-since` | `not needed by terraform` | equal |
| `GET /api/v1/projects/{name}/toggle-safeguards` | `get_toggle_safeguards` | `toggles safeguards` | `planned: data source launchway_toggle_safeguards` | equal |
| `PUT /api/v1/projects/{name}/toggle-safeguards` | `set_toggle_safeguards` | `toggles safeguards` | `planned: resource launchway_toggle_safeguards` | equal |
| `GET /api/v1/projects/{name}/toggle-schedules` | `list_toggle_schedules` | `toggles schedules` | `planned: data source launchway_toggle_schedules` | equal |
| `DELETE /api/v1/projects/{name}/toggle-schedules/{id}` | `cancel_toggle_schedule` | `toggles schedules` | `not needed by terraform` | equal |
| `GET /api/v1/projects/{name}/toggle-segments` | `list_toggle_segments` | `toggles segments` | `planned: data source launchway_toggle_segments` | equal |
| `DELETE /api/v1/projects/{name}/toggle-segments/{segment}` | `delete_toggle_segment` | `toggles segments` | `planned: resource launchway_toggle_segment` | equal |
| `PUT /api/v1/projects/{name}/toggle-segments/{segment}` | `save_toggle_segment` | `toggles segments` | `planned: resource launchway_toggle_segment` | equal |
| `GET /api/v1/projects/{name}/toggle-timeline` | `toggle_timeline` | `toggles timeline` | `not needed by terraform` | equal |
| `GET /api/v1/projects/{name}/toggles` | `list_toggles` | `toggles list` | `planned: data source launchway_toggles` | equal |
| `POST /api/v1/projects/{name}/toggles` | `create_toggle` | `toggles create` | `planned: resource launchway_toggle` | equal |
| `DELETE /api/v1/projects/{name}/toggles/{key}` | `delete_toggle` | `toggles create` | `planned: resource launchway_toggle` | equal |
| `GET /api/v1/projects/{name}/toggles/{key}` | `get_toggle` | `toggles get` | `planned: data source launchway_toggle` | equal |
| `PATCH /api/v1/projects/{name}/toggles/{key}` | `update_toggle` | `toggles create` | `planned: resource launchway_toggle` | equal |
| `PUT /api/v1/projects/{name}/toggles/{key}/environments/{env}` | `set_toggle_state` | `toggles set` | `planned: resource launchway_toggle_environment` | equal |
| `POST /api/v1/projects/{name}/toggles/{key}/evaluate` | `evaluate_toggle` | `toggles evaluate` | `planned: data source launchway_toggle_evaluation` | equal |
| `GET /api/v1/projects/{name}/toggles/{key}/history` | `toggle_history` | `toggles history` | `not needed by terraform` | equal |
| `DELETE /api/v1/projects/{name}/toggles/{key}/lock` | `unlock_toggle` | `toggles unlock` | `planned: resource launchway_toggle (lock block)` | equal |
| `PUT /api/v1/projects/{name}/toggles/{key}/lock` | `lock_toggle` | `toggles lock` | `planned: resource launchway_toggle (lock block)` | equal |
| `GET /api/v1/projects/{name}/toggles/{key}/usage` | `get_toggle_usage` | `toggles usage` | `not needed by terraform` | equal |
| `GET /api/v1/projects/{name}/variables` | `get_effective_variables` | `variables effective` | `planned: data source launchway_effective_variables` | equal |
| `POST /api/v1/projects/{name}/waivers` | — | `waivers grant` | — | gap: no MCP tool grants waivers yet |
| `POST /api/v1/projects/{name}/waivers/{waiver}/revoke` | — | `waivers revoke` | — | gap: no MCP tool revokes waivers yet |
| `POST /api/v1/projects/{name}/webhooks/{trigger}` | — | — | — | exempt: called by Git hosts and other systems with their own proof, not by people |
| `GET /api/v1/pulls/inbox` | `get_pull_inbox` | `pr inbox` | — | equal |
| `GET /api/v1/queue` | `list_queue` | `runs queue` | `not needed by terraform` | equal |
| `GET /api/v1/registry` | `registry_status` | `registry status` | `not needed by terraform` | equal |
| `GET /api/v1/registry/gc` | `registry_gc` | `registry gc` | `not needed by terraform` | equal |
| `POST /api/v1/registry/gc` | `registry_gc` | `registry gc` | `not needed by terraform` | equal |
| `GET /api/v1/registry/policy` | `get_registry_policy` | `registry policy get` | `not needed by terraform` | equal |
| `PUT /api/v1/registry/policy` | `set_registry_policy` | `registry policy set` | — | exempt: MCP and CLI manage the registry policy; it is held in a table of its own, so Terraform cannot yet (backlog: make it a configuration kind) |
| `GET /api/v1/release-calendar` | `get_release_calendar` | `release calendar` | — | equal |
| `GET /api/v1/release-formations` | `get_release_formation` | `release formation` | — | equal |
| `POST /api/v1/release-formations` | `create_release_formation` | `release formation` | — | equal |
| `GET /api/v1/release-formations/{id}` | `get_release_formation` | `release formation` | — | equal |
| `POST /api/v1/release-formations/{id}/advance` | `advance_release_formation` | `release formation` | — | equal |
| `POST /api/v1/release-formations/{id}/promote` | `promote_release_formation` | `release formation` | — | equal |
| `GET /api/v1/release-freezes` | `list_release_freezes` | `release freeze` | — | equal |
| `POST /api/v1/release-freezes` | `create_release_freeze` | `release freeze` | — | equal |
| `POST /api/v1/release-freezes/{id}/cancel` | `cancel_release_freeze` | `release freeze` | — | equal |
| `GET /api/v1/release-installation` | `get_release_settings` | `release installation` | — | equal |
| `PUT /api/v1/release-installation` | `set_release_installation` | `release installation` | — | equal |
| `GET /api/v1/release-matrix` | `get_release_matrix` | `release matrix` | — | equal |
| `GET /api/v1/release-report` | `get_release_report` | `release report` | — | equal |
| `GET /api/v1/releases` | `list_releases` | `release list` | — | equal |
| `DELETE /api/v1/repos/{owner}/{name}` | — | — | — | exempt: a compatibility call that tools written for other Git hosts send; the same operations are the repository tools and commands |
| `GET /api/v1/repos/{owner}/{name}` | — | — | — | exempt: a compatibility call that tools written for other Git hosts send; the same operations are the repository tools and commands |
| `PATCH /api/v1/repos/{owner}/{name}` | — | — | — | exempt: a compatibility call that tools written for other Git hosts send; the same operations are the repository tools and commands |
| `GET /api/v1/repos/{owner}/{name}/branches/{branch}` | — | — | — | exempt: a compatibility call that tools written for other Git hosts send; the same operations are the repository tools and commands |
| `GET /api/v1/repositories` | `list_repositories` | `repos list` | `planned: launchway_repository` | equal |
| `POST /api/v1/repositories` | `create_repository` | `repos create` | `planned: launchway_repository` | equal |
| `DELETE /api/v1/repositories/{owner}/{name}` | `delete_repository` | `repos delete` | `planned: launchway_repository` | equal |
| `GET /api/v1/repositories/{owner}/{name}` | `get_repository` | `repos get` | `planned: launchway_repository` | equal |
| `PATCH /api/v1/repositories/{owner}/{name}` | `update_repository` | `repos update` | `planned: launchway_repository` | equal |
| `GET /api/v1/repositories/{owner}/{name}/activity` | `get_repository_activity` | `repos activity` | — | equal |
| `GET /api/v1/repositories/{owner}/{name}/archive/issues` | `list_archived_issues` | `repos archive list` | — | equal |
| `POST /api/v1/repositories/{owner}/{name}/archive/issues` | `import_archive` | `repos import-archive` | — | equal |
| `GET /api/v1/repositories/{owner}/{name}/archive/issues/{number}` | `get_archived_issue` | `repos archive show` | — | equal |
| `GET /api/v1/repositories/{owner}/{name}/blame` | `blame_repository_file` | `repos blame` | — | equal |
| `DELETE /api/v1/repositories/{owner}/{name}/branches` | `delete_repository_branch` | `repos branches delete` | — | equal |
| `GET /api/v1/repositories/{owner}/{name}/branches` | `list_repository_branches` | `repos branches` | — | equal |
| `POST /api/v1/repositories/{owner}/{name}/branches` | `create_repository_branch` | `repos branches create` | — | equal |
| `POST /api/v1/repositories/{owner}/{name}/branches/delete-stale` | `delete_stale_branches` | `repos branches stale` | — | equal |
| `POST /api/v1/repositories/{owner}/{name}/branches/from-item` | `start_branch_for_item` | `repos branches start` | — | equal |
| `POST /api/v1/repositories/{owner}/{name}/branches/rename` | `rename_repository_branch` | `repos branches rename` | — | equal |
| `GET /api/v1/repositories/{owner}/{name}/branches/suggest` | `suggest_branch_name` | `repos branches start` | — | equal |
| `GET /api/v1/repositories/{owner}/{name}/commits` | `list_repository_commits` | `repos commits` | — | equal |
| `GET /api/v1/repositories/{owner}/{name}/commits/{sha}` | `get_repository_commit` | `repos show` | — | equal |
| `GET /api/v1/repositories/{owner}/{name}/compare` | `compare_branches` | `repos compare` | — | equal |
| `GET /api/v1/repositories/{owner}/{name}/contributors` | `get_repository_contributors` | `repos contributors` | — | equal |
| `GET /api/v1/repositories/{owner}/{name}/credentials` | — | `service-accounts list` | — | exempt: the repository settings page's view of who reaches a repository and its one-step credential; deploy keys, mirrors and service accounts have their own commands, and an agent must not make credentials |
| `POST /api/v1/repositories/{owner}/{name}/credentials` | — | `service-accounts token` | — | exempt: the repository settings page's view of who reaches a repository and its one-step credential; deploy keys, mirrors and service accounts have their own commands, and an agent must not make credentials |
| `POST /api/v1/repositories/{owner}/{name}/decisions/export` | `export_decisions` | `work decisions export` | — | equal |
| `GET /api/v1/repositories/{owner}/{name}/dependencies` | `list_dependencies` | `deps list` | — | equal |
| `GET /api/v1/repositories/{owner}/{name}/deploy-keys` | `list_deploy_keys` | `repos deploy-keys list` | `planned: launchway_deploy_key` | equal |
| `POST /api/v1/repositories/{owner}/{name}/deploy-keys` | `add_deploy_key` | `repos deploy-keys add` | `planned: launchway_deploy_key` | equal |
| `DELETE /api/v1/repositories/{owner}/{name}/deploy-keys/{id}` | `delete_deploy_key` | `repos deploy-keys delete` | `planned: launchway_deploy_key` | equal |
| `GET /api/v1/repositories/{owner}/{name}/diff` | `get_repository_diff` | `repos show` | — | equal |
| `GET /api/v1/repositories/{owner}/{name}/diff/patch` | `get_repository_diff` | `repos show` | — | equal |
| `GET /api/v1/repositories/{owner}/{name}/download` | — | `repos download` | — | exempt: a snapshot of a ref is a byte stream (tar.gz or zip), not a tool result; list_repository_tags and the file tools give an agent the content it can read |
| `DELETE /api/v1/repositories/{owner}/{name}/files` | `delete_repository_file` | `repos delete-file` | — | equal |
| `GET /api/v1/repositories/{owner}/{name}/files` | `read_repository_file` | `repos files` | — | equal |
| `POST /api/v1/repositories/{owner}/{name}/files` | `upload_repository_files` | `repos upload` | — | equal |
| `PUT /api/v1/repositories/{owner}/{name}/files` | `write_repository_file` | `repos put-file` | — | equal |
| `GET /api/v1/repositories/{owner}/{name}/fork` | `get_fork_status` | `repos fork-status` | — | equal |
| `GET /api/v1/repositories/{owner}/{name}/forks` | `list_forks` | `repos forks` | — | equal |
| `POST /api/v1/repositories/{owner}/{name}/forks` | `fork_repository` | `repos fork` | — | equal |
| `POST /api/v1/repositories/{owner}/{name}/generate` | `use_template` | `repos template` | — | equal |
| `POST /api/v1/repositories/{owner}/{name}/graph/refresh` | `refresh_graph` | `graph refresh` | — | equal |
| `GET /api/v1/repositories/{owner}/{name}/hooks` | `list_webhooks` | `repos hooks list` | `planned: launchway_webhook` | equal |
| `POST /api/v1/repositories/{owner}/{name}/hooks` | `add_webhook` | `repos hooks add` | `planned: launchway_webhook` | equal |
| `DELETE /api/v1/repositories/{owner}/{name}/hooks/{id}` | `delete_webhook` | `repos hooks delete` | `planned: launchway_webhook` | equal |
| `PATCH /api/v1/repositories/{owner}/{name}/hooks/{id}` | `update_webhook` | `repos hooks update` | `planned: launchway_webhook` | equal |
| `GET /api/v1/repositories/{owner}/{name}/hooks/{id}/deliveries` | `list_webhook_deliveries` | `repos hooks deliveries` | `planned: launchway_webhook` | equal |
| `POST /api/v1/repositories/{owner}/{name}/hooks/{id}/deliveries/{delivery}/redeliver` | `redeliver_webhook` | `repos hooks redeliver` | `planned: launchway_webhook` | equal |
| `POST /api/v1/repositories/{owner}/{name}/hooks/{id}/test` | `test_webhook` | `repos hooks test` | `planned: launchway_webhook` | equal |
| `GET /api/v1/repositories/{owner}/{name}/inspections` | `get_repository_inspections` | `repos inspections` | — | equal |
| `POST /api/v1/repositories/{owner}/{name}/inspections` | `inspect_repository` | `repos inspect` | — | equal |
| `GET /api/v1/repositories/{owner}/{name}/languages` | `get_repository_languages` | `repos languages` | — | equal |
| `GET /api/v1/repositories/{owner}/{name}/merge-rules` | `get_pull_settings` | `pr rules` | `planned: launchway_merge_rule` | equal |
| `PUT /api/v1/repositories/{owner}/{name}/merge-rules` | `set_pull_settings` | `pr rules` | `planned: launchway_merge_rule` | equal |
| `GET /api/v1/repositories/{owner}/{name}/mirrors` | `list_mirrors` | `repos mirror status` | — | equal |
| `POST /api/v1/repositories/{owner}/{name}/mirrors` | `set_mirror` | `repos mirror add` | — | equal |
| `DELETE /api/v1/repositories/{owner}/{name}/mirrors/{id}` | `change_mirror` | `repos mirror remove` | — | equal |
| `PATCH /api/v1/repositories/{owner}/{name}/mirrors/{id}` | `change_mirror` | `repos mirror pause` | — | equal |
| `POST /api/v1/repositories/{owner}/{name}/mirrors/{id}/sync` | `sync_mirror` | `repos mirror sync` | — | equal |
| `POST /api/v1/repositories/{owner}/{name}/owners/check` | `check_owners_file` | `pr owners` | — | equal |
| `GET /api/v1/repositories/{owner}/{name}/protected-branches` | `get_protected_branches` | `repos protected-branches` | `planned: launchway_branch_protection` | equal |
| `PUT /api/v1/repositories/{owner}/{name}/protected-branches` | `set_protected_branches` | `repos protected-branches` | `planned: launchway_branch_protection` | equal |
| `GET /api/v1/repositories/{owner}/{name}/protected-tags` | `get_protected_tags` | `repos protected-tags` | — | equal |
| `PUT /api/v1/repositories/{owner}/{name}/protected-tags` | `set_protected_tags` | `repos protected-tags` | — | equal |
| `GET /api/v1/repositories/{owner}/{name}/pull-settings` | `get_pull_settings` | `pr settings` | `planned: launchway_repository_merge_settings` | equal |
| `PUT /api/v1/repositories/{owner}/{name}/pull-settings` | `set_pull_settings` | `pr settings` | `planned: launchway_repository_merge_settings` | equal |
| `GET /api/v1/repositories/{owner}/{name}/pull-template` | `get_pull_template` | `pr template` | — | equal |
| `GET /api/v1/repositories/{owner}/{name}/pulls` | `list_pull_requests` | `pr list` | `planned: launchway_pull_request` | equal |
| `POST /api/v1/repositories/{owner}/{name}/pulls` | `create_pull_request` | `pr create` | `planned: launchway_pull_request` | equal |
| `POST /api/v1/repositories/{owner}/{name}/pulls/from-fork` | `create_pull_request` | `pr create` | — | equal |
| `GET /api/v1/repositories/{owner}/{name}/pulls/{number}` | `get_pull_request` | `pr view` | — | equal |
| `PATCH /api/v1/repositories/{owner}/{name}/pulls/{number}` | `update_pull_request` | `pr edit` | — | equal |
| `POST /api/v1/repositories/{owner}/{name}/pulls/{number}/approve-run` | `approve_pull_run` | `pr approve-run` | — | equal |
| `GET /api/v1/repositories/{owner}/{name}/pulls/{number}/checks` | `get_pull_checks` | `pr checks` | — | equal |
| `POST /api/v1/repositories/{owner}/{name}/pulls/{number}/comments` | `comment_on_pull_request` | `pr comment` | — | equal |
| `DELETE /api/v1/repositories/{owner}/{name}/pulls/{number}/comments/{id}` | `update_pull_comment` | `pr comment` | — | equal |
| `PATCH /api/v1/repositories/{owner}/{name}/pulls/{number}/comments/{id}` | `update_pull_comment` | `pr comment` | — | equal |
| `POST /api/v1/repositories/{owner}/{name}/pulls/{number}/comments/{id}/apply` | `update_pull_comment` | `pr apply` | — | equal |
| `GET /api/v1/repositories/{owner}/{name}/pulls/{number}/commits` | `get_pull_request` | `pr view` | — | equal |
| `GET /api/v1/repositories/{owner}/{name}/pulls/{number}/conflicts` | `list_pull_conflicts` | `pr conflicts` | — | equal |
| `POST /api/v1/repositories/{owner}/{name}/pulls/{number}/conflicts/resolve` | `resolve_pull_conflicts` | `pr resolve` | — | equal |
| `GET /api/v1/repositories/{owner}/{name}/pulls/{number}/conversation` | `get_pull_request` | `pr view` | — | equal |
| `GET /api/v1/repositories/{owner}/{name}/pulls/{number}/files` | `get_pull_request` | `pr diff` | — | equal |
| `PUT /api/v1/repositories/{owner}/{name}/pulls/{number}/maintainer-edits` | `set_maintainer_edits` | `pr maintainer-edits` | — | equal |
| `POST /api/v1/repositories/{owner}/{name}/pulls/{number}/merge` | `merge_pull_request` | `pr merge` | — | equal |
| `GET /api/v1/repositories/{owner}/{name}/pulls/{number}/owners` | `get_pull_owners` | `pr owners` | — | equal |
| `GET /api/v1/repositories/{owner}/{name}/pulls/{number}/patch` | `get_pull_request` | `pr diff` | — | equal |
| `DELETE /api/v1/repositories/{owner}/{name}/pulls/{number}/queue` | `queue_pull_request` | `pr queue` | — | equal |
| `GET /api/v1/repositories/{owner}/{name}/pulls/{number}/queue` | `get_pull_queue` | `pr queue` | — | equal |
| `POST /api/v1/repositories/{owner}/{name}/pulls/{number}/queue` | `queue_pull_request` | `pr queue` | — | equal |
| `POST /api/v1/repositories/{owner}/{name}/pulls/{number}/revert` | `revert_pull_request` | `pr revert` | — | equal |
| `POST /api/v1/repositories/{owner}/{name}/pulls/{number}/review-requests` | `review_pull_request` | `pr review` | — | equal |
| `DELETE /api/v1/repositories/{owner}/{name}/pulls/{number}/review-requests/{reviewer}` | `review_pull_request` | `pr review` | — | equal |
| `POST /api/v1/repositories/{owner}/{name}/pulls/{number}/reviews` | `review_pull_request` | `pr review` | — | equal |
| `POST /api/v1/repositories/{owner}/{name}/pulls/{number}/reviews/{id}/dismiss` | `review_pull_request` | `pr review` | — | equal |
| `POST /api/v1/repositories/{owner}/{name}/pulls/{number}/suggestions/apply` | `update_pull_comment` | `pr apply` | — | equal |
| `POST /api/v1/repositories/{owner}/{name}/pulls/{number}/update-branch` | `update_pull_branch` | `pr update-branch` | — | equal |
| `GET /api/v1/repositories/{owner}/{name}/pulls/{number}/viewed` | `mark_pull_files_viewed` | `pr viewed` | — | equal |
| `PUT /api/v1/repositories/{owner}/{name}/pulls/{number}/viewed` | `mark_pull_files_viewed` | `pr viewed` | — | equal |
| `GET /api/v1/repositories/{owner}/{name}/raw` | `read_repository_file` | `repos cat` | — | equal |
| `POST /api/v1/repositories/{owner}/{name}/requirements/proposal` | `propose_requirements_file` | `graph propose-requirements` | — | equal |
| `GET /api/v1/repositories/{owner}/{name}/search` | `search_repository_code` | `repos search` | — | equal |
| `GET /api/v1/repositories/{owner}/{name}/signatures` | `verify_signatures` | `signing verify` | `not needed by terraform` | equal |
| `POST /api/v1/repositories/{owner}/{name}/stop-mirroring` | `stop_mirroring` | `repos mirror stop` | — | equal |
| `POST /api/v1/repositories/{owner}/{name}/sync` | `sync_fork` | `repos sync` | — | equal |
| `DELETE /api/v1/repositories/{owner}/{name}/tags` | `delete_repository_tag` | `repos tags delete` | — | equal |
| `GET /api/v1/repositories/{owner}/{name}/tags` | `list_repository_tags` | `repos tags` | — | equal |
| `POST /api/v1/repositories/{owner}/{name}/tags` | `create_repository_tag` | `repos tags create` | — | equal |
| `GET /api/v1/repositories/{owner}/{name}/template` | `get_template` | `repos template` | — | equal |
| `GET /api/v1/repositories/{owner}/{name}/updates/preview` | `preview_updates` | `updates preview` | — | equal |
| `GET /api/v1/repository-list` | `list_repository_summaries` | `repos summary` | — | equal |
| `GET /api/v1/repository-trash` | `list_repository_trash` | `repos trash` | — | equal |
| `DELETE /api/v1/repository-trash/{id}` | `purge_repository` | `repos purge` | — | equal |
| `POST /api/v1/repository-trash/{id}/restore` | `restore_repository` | `repos restore` | — | equal |
| `GET /api/v1/rollbacks/review` | `list_rollback_reviews` | `deployments review list` | — | equal |
| `GET /api/v1/run-limits` | `get_run_limits` | `run-limits get` | — | exempt: MCP and CLI manage the installation limits; they are held in a table of their own, so Terraform cannot yet (backlog: make them a configuration kind) |
| `PUT /api/v1/run-limits` | `set_run_limits` | `run-limits set` | — | exempt: MCP and CLI manage the installation limits; they are held in a table of their own, so Terraform cannot yet (backlog: make them a configuration kind) |
| `GET /api/v1/runner-join-tokens` | — | — | — | gap: join tokens are made from the UI wizard or the CLI; no MCP tool and no CLI list yet |
| `POST /api/v1/runner-join-tokens` | — | `runners join-token` | — | gap: no MCP tool makes join tokens yet |
| `POST /api/v1/runner-join-tokens/{id}/revoke` | — | `runners revoke-token` | — | gap: no MCP tool revokes join tokens yet |
| `GET /api/v1/runner-pools` | `list_config (kind runner-pools)` | `runner-pools list` | `launchway_runner_pool` | equal |
| `GET /api/v1/runners` | — | `runners list` | — | gap: no MCP tool lists runners yet |
| `GET /api/v1/runners/summary` | — | — | — | exempt: a read model for the Queue and Runners widget: Flights waiting by the dashboard's viewing and Runners answering; list_runners and list_runs give them in full |
| `POST /api/v1/runners/{id}/revoke` | — | `runners revoke` | — | gap: no MCP tool revokes runners yet |
| `POST /api/v1/runners/{id}/rotate` | — | `runners rotate` | — | gap: no MCP tool rotates runner keys yet |
| `GET /api/v1/runs` | `list_runs`, `search_runs` | `runs list` | — | equal |
| `GET /api/v1/runs/{id}` | `get_run` | `runs show` | — | equal |
| `GET /api/v1/runs/{id}/artifacts` | `list_artifacts`, `read_artifact_file` | — | — | gap: launchway has no artifacts command yet |
| `DELETE /api/v1/runs/{id}/artifacts/{artifact}` | — | — | — | gap: deleting an artifact is UI only so far |
| `GET /api/v1/runs/{id}/artifacts/{artifact}/archive` | — | — | — | gap: archive download is a browser download; no MCP tool or CLI yet |
| `GET /api/v1/runs/{id}/artifacts/{artifact}/file` | `list_artifacts`, `read_artifact_file` | — | — | gap: launchway has no artifacts command yet |
| `POST /api/v1/runs/{id}/cancel` | `cancel_run` | `runs cancel` | — | equal |
| `GET /api/v1/runs/{id}/config-reports` | `list_config_reports` | `configuration report` | `not needed by terraform` | equal |
| `GET /api/v1/runs/{id}/config-reports/{step}` | `get_config_report` | `configuration report` | `not needed by terraform` | equal |
| `POST /api/v1/runs/{id}/config-reports/{step}/rerun-failed` | `rerun_failed_hosts` | `configuration rerun-failed` | `not needed by terraform` | equal |
| `GET /api/v1/runs/{id}/coverage` | — | `runs coverage` | — | gap: no MCP tool reads coverage yet |
| `GET /api/v1/runs/{id}/coverage/files` | — | `runs coverage` | — | gap: no MCP tool reads coverage yet |
| `GET /api/v1/runs/{id}/debrief` | `get_debrief` | `debrief show` | — | equal |
| `GET /api/v1/runs/{id}/debrief/export` | `get_debrief` | `debrief export` | — | equal |
| `GET /api/v1/runs/{id}/debrief/summary` | `get_debrief` | `debrief summary` | — | equal |
| `POST /api/v1/runs/{id}/deployments/{dep}/abort` | `control_rollout` | `rollout abort` | — | equal |
| `GET /api/v1/runs/{id}/deployments/{dep}/access` | — | — | — | exempt: what the caller may do with a delivery's pods; the web interface and command line read it, and every refusal says what is needed |
| `POST /api/v1/runs/{id}/deployments/{dep}/access/sessions` | — | `exec`, `port-forward` | — | exempt: an interactive session is for a person at a terminal; tools and agents get no shell, debug container or port |
| `POST /api/v1/runs/{id}/deployments/{dep}/commands/{cmd}/withdraw` | `control_rollout` | — | — | gap: withdrawing a queued rollout command is UI only so far |
| `GET /api/v1/runs/{id}/deployments/{dep}/controls` | `get_deployments` | — | — | gap: launchway has no rollout commands yet |
| `GET /api/v1/runs/{id}/deployments/{dep}/inspect` | `get_delivery` | `rollout status`, `rollout tree` | — | equal |
| `POST /api/v1/runs/{id}/deployments/{dep}/inspect/control` | `control_delivery` | `rollout pause`, `rollout resume`, `rollout restart`, `rollout scale` | — | equal |
| `GET /api/v1/runs/{id}/deployments/{dep}/inspect/describe` | `describe_pod` | `pods describe` | — | equal |
| `GET /api/v1/runs/{id}/deployments/{dep}/inspect/events` | `get_delivery_events` | `pods events` | — | equal |
| `GET /api/v1/runs/{id}/deployments/{dep}/inspect/logs` | `get_delivery_logs` | `rollout logs` | — | equal |
| `GET /api/v1/runs/{id}/deployments/{dep}/inspect/logs/stream` | — | `rollout logs` | — | exempt: a followed log is a server-sent event stream for the browser and the command line (rollout logs --follow); an MCP call returns the tail with get_delivery_logs |
| `GET /api/v1/runs/{id}/deployments/{dep}/inspect/manifest` | `get_delivery_manifest` | `rollout manifest` | — | equal |
| `POST /api/v1/runs/{id}/deployments/{dep}/promote` | `control_rollout` | `rollout promote` | — | equal |
| `POST /api/v1/runs/{id}/deployments/{dep}/promote-full` | `control_rollout` | `rollout promote-full` | — | equal |
| `POST /api/v1/runs/{id}/deployments/{dep}/retry` | `control_rollout` | `rollout retry` | — | equal |
| `GET /api/v1/runs/{id}/events` | `wait_for_run` | `runs logs` | — | equal |
| `GET /api/v1/runs/{id}/findings` | `get_security_findings` | — | — | gap: launchway has no findings command yet |
| `GET /api/v1/runs/{id}/images` | `list_images` | — | — | gap: launchway has no images command yet |
| `GET /api/v1/runs/{id}/inspection` | `get_run_inspection` | `findings inspect` | `not needed by terraform` | equal |
| `PUT /api/v1/runs/{id}/keep` | `keep_run` | `history keep` | `not needed by terraform` | equal |
| `GET /api/v1/runs/{id}/log-search` | `search_run_logs` | `runs logs` | — | equal |
| `GET /api/v1/runs/{id}/pipeline-file` | `get_run` | — | — | gap: the pipeline text a run used is shown in the UI; get_run has the steps, the CLI has no command for the text |
| `GET /api/v1/runs/{id}/policy` | — | `policy run` | — | gap: no MCP tool shows a run's policy decisions yet |
| `POST /api/v1/runs/{id}/queue` | `queue_run` | `runs queue` | `not needed by terraform` | equal |
| `GET /api/v1/runs/{id}/reports` | — | `runs reports` | — | gap: no MCP tool lists hosted reports yet |
| `GET /api/v1/runs/{id}/rerun` | `retry_run` | — | — | gap: launchway has no runs retry command yet |
| `POST /api/v1/runs/{id}/rerun` | `retry_run` | — | — | gap: launchway has no runs retry command yet |
| `POST /api/v1/runs/{id}/resume` | `retry_run` | — | — | gap: launchway has no runs retry command yet |
| `POST /api/v1/runs/{id}/review` | `review_rollback` | `deployments review` | — | equal |
| `POST /api/v1/runs/{id}/steps/{step}/answer` | `answer_input` | `runs answer` | — | equal |
| `POST /api/v1/runs/{id}/steps/{step}/approve` | `decide_approval` | — | — | gap: launchway has no approvals command yet |
| `POST /api/v1/runs/{id}/steps/{step}/explain` | — | — | — | gap: AI explanations of a step are asked in the UI; no MCP tool or CLI yet |
| `GET /api/v1/runs/{id}/steps/{step}/explanations` | — | — | — | gap: AI explanations of a step are read in the UI; no MCP tool or CLI yet |
| `POST /api/v1/runs/{id}/steps/{step}/inputs/resolve` | `resolve_form` | `runs form` | — | equal |
| `GET /api/v1/runs/{id}/steps/{step}/logs` | `get_step_log` | `runs logs` | — | equal |
| `POST /api/v1/runs/{id}/steps/{step}/reject` | `decide_approval` | — | — | gap: launchway has no approvals command yet |
| `GET /api/v1/runs/{id}/steps/{step}/verify/controls` | `get_verification` | `verifications show` | — | equal |
| `POST /api/v1/runs/{id}/steps/{step}/verify/override` | `mark_verification` | `verifications mark` | — | equal |
| `GET /api/v1/runs/{id}/tests` | `get_test_results` | `runs tests` | — | equal |
| `GET /api/v1/runs/{id}/tests/cases` | `get_test_results` | `runs tests` | — | equal |
| `GET /api/v1/runs/{id}/tests/cases/{case}` | `get_test_results` | `runs tests` | — | equal |
| `GET /api/v1/runs/{id}/tests/cases/{case}/attachments/{n}` | `get_test_results` | `runs tests` | — | equal |
| `GET /api/v1/runs/{id}/tests/compare` | `get_test_results` | `runs tests` | — | equal |
| `POST /api/v1/runs/{id}/trust` | `trust_run` | `runs trust` | `not needed by terraform` | equal |
| `GET /api/v1/runs/{id}/usage` | `get_run_usage` | `runs usage` | — | equal |
| `GET /api/v1/runs/{id}/variables` | `get_run_variables` | `variables run` | `not needed by terraform` | equal |
| `GET /api/v1/runs/{id}/verifications` | `get_verification` | `verifications show` | — | equal |
| `GET /api/v1/search` | — | — | — | exempt: the finder in the top bar: list_projects, list_runs and the repositories commands list and filter the same things for agents and scripts |
| `GET /api/v1/service-accounts` | `list_service_accounts` | `service-accounts list` | — | equal |
| `POST /api/v1/service-accounts` | — | `service-accounts create` | — | exempt: the people and tokens of an installation are managed by an administrator through the API or the CLI: an agent must not make or manage credentials |
| `DELETE /api/v1/service-accounts/{name}` | — | `service-accounts delete` | — | exempt: the people and tokens of an installation are managed by an administrator through the API or the CLI: an agent must not make or manage credentials |
| `PATCH /api/v1/service-accounts/{name}` | — | `service-accounts update` | — | exempt: the people and tokens of an installation are managed by an administrator through the API or the CLI: an agent must not make or manage credentials |
| `GET /api/v1/service-accounts/{name}/tokens` | — | `service-accounts token` | — | exempt: the people and tokens of an installation are managed by an administrator through the API or the CLI: an agent must not make or manage credentials |
| `POST /api/v1/service-accounts/{name}/tokens` | — | `service-accounts token` | — | exempt: the people and tokens of an installation are managed by an administrator through the API or the CLI: an agent must not make or manage credentials; a token's value would pass through the agent's transcript |
| `GET /api/v1/settings/approvals` | — | — | — | exempt: a read of one installation setting (approvals.allow_self), which get_config and the installation configuration kind give in full; the page needs it as a signed-in person, not an administrator |
| `GET /api/v1/setup` | — | `users setup-code` | — | exempt: the first-run page asks it before anyone can sign in; the console command issues the code |
| `GET /api/v1/setup-guide` | — | `doctor security` | — | exempt: the first-run guide is a walk-through in the browser; its facts are the same ones the other interfaces already read (runners, hosting, connections, projects) and the security checklist is launchway doctor security |
| `POST /api/v1/setup/begin` | — | — | — | exempt: sign-in, first-run setup and one-time links: credential flows done in a browser; the console covers them as launchway users |
| `POST /api/v1/setup/complete` | — | — | — | exempt: sign-in, first-run setup and one-time links: credential flows done in a browser; the console covers them as launchway users |
| `GET /api/v1/signin/test` | — | — | — | exempt: the result of a provider test a person is doing in the browser; the same record is in the audit trail, which every interface reads |
| `POST /api/v1/signin/test` | — | — | — | exempt: testing an identity provider means a person completing the provider's own sign-in page in a second browser window; an API token or agent cannot and must not do that |
| `GET /api/v1/signing/installation-key` | `get_signing_installation_key` | `signing installation-key` | `not needed by terraform` | equal |
| `GET /api/v1/ssh` | `get_ssh_info` | `keys host` | — | equal |
| `GET /api/v1/standards/coverage` | `get_standards_coverage` | `standards coverage` | `not needed by terraform` | equal |
| `GET /api/v1/standards/profile` | `get_standards_profile` | `standards profile` | `not needed by terraform` | equal |
| `GET /api/v1/standards/settings` | `get_standards_settings` | `standards show` | `not needed by terraform` | equal |
| `PUT /api/v1/standards/settings` | — | `standards set` | — | exempt: settings can weaken what protects a repository, so they are changed by people who administer the level, in the interface, the API and the command line; the MCP tools only read them and accept findings, and the API refuses a value weaker than a lock above |
| `GET /api/v1/step-resources` | `get_step_resources` | `step-resources get` | `launchway_step_resources` | equal |
| `GET /api/v1/step-resources/defaults/{kind}` | `get_step_resources` | `step-resources get` | `launchway_step_resources` | equal |
| `PUT /api/v1/step-resources/defaults/{kind}` | `set_step_resource_default` | `step-resources set-default` | `launchway_step_resources` | equal |
| `GET /api/v1/step-resources/limits` | `get_step_resources` | `step-resources get` | `launchway_step_resources` | equal |
| `PUT /api/v1/step-resources/limits` | `set_step_resource_limits` | `step-resources set-limits` | `launchway_step_resources` | equal |
| `GET /api/v1/stream` | — | — | — | exempt: live updates for the browser (server-sent events); agents and the CLI poll or wait_for_run |
| `GET /api/v1/tokens` | — | — | — | gap: API tokens are made in the UI today; an MCP token must not make tokens; CLI and provider resource planned |
| `POST /api/v1/tokens` | — | — | — | gap: API tokens are made in the UI today; an MCP token must not make tokens; CLI and provider resource planned |
| `GET /api/v1/tokens/limits` | — | — | — | gap: API tokens are made in the UI today; an MCP token must not make tokens; CLI and provider resource planned |
| `DELETE /api/v1/tokens/{id}` | — | — | — | gap: API tokens are made in the UI today; an MCP token must not make tokens; CLI and provider resource planned |
| `POST /api/v1/unit-moves` | `move_projects` | `squadrons move` | `launchway_project unit (the same field; no change)` | equal |
| `POST /api/v1/unit-moves/preview` | `preview_project_move` | `squadrons move` | — | equal |
| `GET /api/v1/unit-organize` | `organize_into_units` | `squadrons organize` | — | equal |
| `POST /api/v1/unit-organize` | `organize_into_units` | `squadrons organize` | — | equal |
| `POST /api/v1/unit-organize/undo` | `organize_into_units` | `squadrons organize` | — | equal |
| `GET /api/v1/units` | `list_units` | `squadrons list` | — | equal |
| `POST /api/v1/units` | `create_unit` | `squadrons create` | `launchway_unit (the same object; no change)` | equal |
| `GET /api/v1/units/{name}` | `get_unit` | `squadrons show` | — | equal |
| `POST /api/v1/units/{name}/changes` | `record_change` | `inventory change add` | `not needed by terraform` | equal |
| `GET /api/v1/units/{name}/evidence` | — | `inventory evidence` | `not needed by terraform` | exempt: the pack is a file for an auditor (a zip, or a stream of lines); an agent reads the same facts through get_project_inventory and verify_audit |
| `POST /api/v1/units/{name}/incidents` | `record_incident` | `inventory incident add` | `not needed by terraform` | equal |
| `GET /api/v1/units/{name}/inventory` | `get_project_inventory` | `inventory show` | `not needed by terraform` | equal |
| `POST /api/v1/units/{name}/projects` | `create_project_in_unit` | `squadrons add-flight` | `launchway_project with unit (the same object; no change)` | equal |
| `PUT /api/v1/units/{name}/service` | `set_project_service` | `inventory set` | `not needed by terraform` | equal |
| `GET /api/v1/units/{name}/team` | `get_squadron_team` | `squadrons team` | — | equal |
| `GET /api/v1/user` | — | — | — | exempt: a compatibility call that tools written for other Git hosts send; the same operations are the repository tools and commands |
| `POST /api/v1/user/repos` | — | — | — | exempt: a compatibility call that tools written for other Git hosts send; the same operations are the repository tools and commands |
| `GET /api/v1/user/signing-keys` | `list_signing_keys` | `signing keys list` | `not needed by terraform` | equal |
| `POST /api/v1/user/signing-keys` | `add_signing_key` | `signing keys add` | `not needed by terraform` | equal |
| `DELETE /api/v1/user/signing-keys/{id}` | `delete_signing_key` | `signing keys delete` | `not needed by terraform` | equal |
| `POST /api/v1/user/signing-keys/{id}/revoke` | `revoke_signing_key` | `signing keys revoke` | `not needed by terraform` | equal |
| `GET /api/v1/user/ssh-keys` | `list_ssh_keys` | `keys list` | — | equal |
| `POST /api/v1/user/ssh-keys` | `add_ssh_key` | `keys add` | — | equal |
| `DELETE /api/v1/user/ssh-keys/{id}` | `delete_ssh_key` | `keys delete` | — | equal |
| `GET /api/v1/users` | `list_users` | `users list` | — | equal |
| `POST /api/v1/users` | — | — | — | exempt: sign-in and account recovery are done in the browser or at the server console, by the person concerned or an administrator at the keyboard; an API token or agent must not be able to create or recover people |
| `DELETE /api/v1/users/{name}` | — | — | — | exempt: sign-in and account recovery are done in the browser or at the server console, by the person concerned or an administrator at the keyboard; an API token or agent must not be able to create or recover people |
| `POST /api/v1/users/{name}` | — | — | — | exempt: sign-in and account recovery are done in the browser or at the server console, by the person concerned or an administrator at the keyboard; an API token or agent must not be able to create or recover people |
| `POST /api/v1/users/{name}/reset` | — | `users reset` | — | exempt: sign-in and account recovery are done in the browser or at the server console, by the person concerned or an administrator at the keyboard; an API token or agent must not be able to create or recover people |
| `POST /api/v1/users/{name}/sign-out` | — | — | — | exempt: sign-in and account recovery are done in the browser or at the server console, by the person concerned or an administrator at the keyboard; an API token or agent must not be able to create or recover people |
| `POST /api/v1/validate` | `validate_pipeline` | `validate` | — | equal |
| `GET /api/v1/variables` | `list_variables` | `variables list` | `planned: data source launchway_variables` | equal |
| `DELETE /api/v1/variables/{name}` | `delete_variable` | `variables delete` | `planned: resource launchway_variable` | equal |
| `PUT /api/v1/variables/{name}` | `set_variable` | `variables set` | `planned: resource launchway_variable` | equal |
| `DELETE /api/v1/variables/{name}/lock` | `unlock_variable` | `variables unlock` | `planned: resource launchway_variable (lock block)` | equal |
| `PUT /api/v1/variables/{name}/lock` | `lock_variable` | `variables lock` | `planned: resource launchway_variable (lock block)` | equal |
| `GET /api/v1/verifications` | `get_verification` | `verifications list` | — | equal |
| `GET /api/v1/waivers` | — | `waivers list` | — | gap: no MCP tool lists waivers yet |
| `POST /api/v1/work/agent/claim` | `claim_next_work` | `work agent claim` | — | equal |
| `POST /api/v1/work/agent/items/{ref}/hand-back` | `hand_back_work` | `work agent hand-back` | — | equal |
| `POST /api/v1/work/agent/items/{ref}/heartbeat` | `heartbeat_work` | `work agent heartbeat` | — | equal |
| `POST /api/v1/work/agent/items/{ref}/request-review` | `request_work_review` | `work agent request-review` | — | equal |
| `POST /api/v1/work/agent/items/{ref}/usage` | `report_work_usage` | `work agent usage` | — | equal |
| `GET /api/v1/work/agent/me` | `get_agent_identity` | `work agent me` | — | equal |
| `POST /api/v1/work/agent/pull-review` | `review_pull_request_as_agent` | `work agent pull-review` | — | equal |
| `GET /api/v1/work/agent/queue` | `get_work_queue` | `work agent queue` | — | equal |
| `GET /api/v1/work/agents` | `list_work_agents` | `work agents list` | — | equal |
| `POST /api/v1/work/agents` | `create_work_agent` | `work agents create` | — | equal |
| `DELETE /api/v1/work/agents/{name}` | `delete_work_agent` | `work agents delete` | — | equal |
| `GET /api/v1/work/agents/{name}` | `get_work_agent` | `work agents show` | — | equal |
| `PATCH /api/v1/work/agents/{name}` | `update_work_agent` | `work agents update` | — | equal |
| `GET /api/v1/work/agents/{name}/actions` | `get_work_agent_actions` | `work agents actions` | — | equal |
| `POST /api/v1/work/agents/{name}/rotate-token` | `rotate_agent_token` | `work agents rotate-token` | — | equal |
| `GET /api/v1/work/attachments/{id}` | `get_work_attachment` | `work items file` | — | equal |
| `POST /api/v1/work/autonomy/clear-pause` | `clear_autonomy_pause` | `work autonomy clear-pause` | — | equal |
| `GET /api/v1/work/board` | `list_work_board` | `work board` | — | equal |
| `GET /api/v1/work/by-code` | `find_work_by_code` | `work items by-code` | — | equal |
| `GET /api/v1/work/charts/flow` | `get_work_chart` | `work charts flow` | — | equal |
| `GET /api/v1/work/charts/times` | `get_work_chart` | `work charts times` | — | equal |
| `GET /api/v1/work/charts/velocity` | `get_work_chart` | `work charts velocity` | — | equal |
| `PATCH /api/v1/work/comments/{id}` | `edit_work_comment` | `work items comment` | — | equal |
| `GET /api/v1/work/comments/{id}/edits` | `get_work_comment_edits` | `work items history` | — | equal |
| `DELETE /api/v1/work/comments/{id}/reactions/{reaction}` | `react_to_work` | `work items react` | — | equal |
| `PUT /api/v1/work/comments/{id}/reactions/{reaction}` | `react_to_work` | `work items react` | — | equal |
| `GET /api/v1/work/decisions` | `list_decisions` | `work decisions list` | — | equal |
| `POST /api/v1/work/health` | `run_repository_health` | `work health` | — | equal |
| `GET /api/v1/work/home` | `get_work_home` | `work home` | — | equal |
| `POST /api/v1/work/import/archive` | `promote_archive` | `work import --format archive` | — | equal |
| `POST /api/v1/work/import/stories` | `import_work_stories` | `work import --format stories-json` | — | equal |
| `GET /api/v1/work/inbox` | `get_work_inbox` | `work inbox` | — | equal |
| `POST /api/v1/work/inbox/read` | `mark_work_inbox_read` | `work inbox --read` | — | equal |
| `GET /api/v1/work/items` | `list_work_items` | `work items list` | — | equal |
| `POST /api/v1/work/items` | `create_work_item` | `work items create` | — | equal |
| `GET /api/v1/work/items/{ref}` | `get_work_item` | `work items show` | — | equal |
| `PATCH /api/v1/work/items/{ref}` | `update_work_item` | `work items update` | — | equal |
| `GET /api/v1/work/items/{ref}/attachments` | `get_work_item` | `work items show` | — | equal |
| `POST /api/v1/work/items/{ref}/attachments` | `attach_work_file` | `work items attach` | — | equal |
| `GET /api/v1/work/items/{ref}/code` | `get_work_item` | `work items show` | — | equal |
| `POST /api/v1/work/items/{ref}/code` | `link_work_code` | `work items code-link` | — | equal |
| `GET /api/v1/work/items/{ref}/comments` | `get_work_item` | `work items show` | — | equal |
| `POST /api/v1/work/items/{ref}/comments` | `comment_on_work_item` | `work items comment` | — | equal |
| `GET /api/v1/work/items/{ref}/decision` | `get_decision` | `work decisions show` | — | equal |
| `POST /api/v1/work/items/{ref}/decision/accept` | `accept_decision` | `work decisions accept` | — | equal |
| `POST /api/v1/work/items/{ref}/decision/supersede` | `supersede_decision` | `work decisions supersede` | — | equal |
| `GET /api/v1/work/items/{ref}/delivery` | `get_work_item` | `work items show` | — | equal |
| `GET /api/v1/work/items/{ref}/history` | `get_work_history` | `work items history` | — | equal |
| `GET /api/v1/work/items/{ref}/links` | `get_work_item` | `work items show` | — | equal |
| `POST /api/v1/work/items/{ref}/links` | `link_work_items` | `work items link` | — | equal |
| `POST /api/v1/work/items/{ref}/move` | `move_work_item` | `work items move` | — | equal |
| `POST /api/v1/work/items/{ref}/rank` | `rank_work_item` | `work items rank` | — | equal |
| `DELETE /api/v1/work/items/{ref}/reactions/{reaction}` | `react_to_work` | `work items react` | — | equal |
| `PUT /api/v1/work/items/{ref}/reactions/{reaction}` | `react_to_work` | `work items react` | — | equal |
| `POST /api/v1/work/items/{ref}/take-over` | `take_over_work_item` | `work items take-over` | — | equal |
| `GET /api/v1/work/items/{ref}/time` | `get_work_time` | `work time show` | — | equal |
| `POST /api/v1/work/items/{ref}/time` | `log_work_time` | `work time log` | — | equal |
| `POST /api/v1/work/items/{ref}/timer` | `start_work_timer` | `work time start` | — | equal |
| `DELETE /api/v1/work/links/{id}` | `unlink_work_items` | `work items unlink` | — | equal |
| `GET /api/v1/work/milestones` | `list_work_milestones` | `work milestones list` | — | equal |
| `POST /api/v1/work/milestones` | `create_work_milestone` | `work milestones create` | — | equal |
| `PATCH /api/v1/work/milestones/{id}` | `update_work_milestone` | `work milestones update` | — | equal |
| `GET /api/v1/work/proposals` | `list_work_proposals` | `work proposals list` | — | equal |
| `POST /api/v1/work/proposals` | `propose_work` | `work propose` | — | equal |
| `POST /api/v1/work/proposals/accept` | `accept_work_proposals` | `work proposals accept` | — | equal |
| `POST /api/v1/work/proposals/dismiss` | `dismiss_work_proposals` | `work proposals dismiss` | — | equal |
| `POST /api/v1/work/proposals/merge` | `merge_work_proposals` | `work proposals merge` | — | equal |
| `GET /api/v1/work/pull-reviews` | `list_work_pull_reviews` | `work agents reviews` | — | equal |
| `GET /api/v1/work/release-notes` | `release_notes` | `work release-notes` | — | equal |
| `GET /api/v1/work/roadmap` | `get_work_roadmap` | `work roadmap` | — | equal |
| `GET /api/v1/work/samples` | `list_work_samples` | `work samples list` | — | equal |
| `POST /api/v1/work/samples/{id}/complete` | `complete_work_sample` | `work samples complete` | — | equal |
| `GET /api/v1/work/settings` | `get_work_settings`, `get_autonomy` | `work settings show` | — | equal |
| `PUT /api/v1/work/settings` | `set_work_settings` | `work settings set` | — | equal |
| `GET /api/v1/work/spend` | `get_work_spend` | `work spend` | — | equal |
| `GET /api/v1/work/sprints` | `list_work_sprints` | `work sprints list` | — | equal |
| `POST /api/v1/work/sprints` | `create_work_sprint` | `work sprints create` | — | equal |
| `GET /api/v1/work/sprints/{id}` | `get_work_sprint` | `work sprints show` | — | equal |
| `PATCH /api/v1/work/sprints/{id}` | `update_work_sprint` | `work sprints update` | — | equal |
| `GET /api/v1/work/sprints/{id}/burndown` | `get_work_burndown` | `work sprints burndown` | — | equal |
| `POST /api/v1/work/sprints/{id}/complete` | `complete_work_sprint` | `work sprints complete` | — | equal |
| `POST /api/v1/work/sprints/{id}/start` | `start_work_sprint` | `work sprints start` | — | equal |
| `GET /api/v1/work/time` | `get_work_time_report` | `work time report` | — | equal |
| `GET /api/v1/work/time/export` | `export_work_time` | `work time export` | — | equal |
| `DELETE /api/v1/work/time/{id}` | `delete_work_time` | `work time delete` | — | equal |
| `PATCH /api/v1/work/time/{id}` | `edit_work_time` | `work time edit` | — | equal |
| `GET /api/v1/work/timer` | `get_work_timer` | `work time running` | — | equal |
| `POST /api/v1/work/timer/stop` | `stop_work_timer` | `work time stop` | — | equal |
| `GET /api/v1/work/views` | `list_work_views` | `work views list` | — | equal |
| `POST /api/v1/work/views` | `save_work_view` | `work views save` | — | equal |
| `DELETE /api/v1/work/views/{id}` | `delete_work_view` | `work views delete` | — | equal |
| `GET /auth/callback` | — | — | — | exempt: sign-in, health checks, the MCP endpoint itself, the runner enrolment handshake or hosted files: not an operation on configuration or runs |
| `GET /auth/login` | — | — | — | exempt: sign-in, health checks, the MCP endpoint itself, the runner enrolment handshake or hosted files: not an operation on configuration or runs |
| `POST /auth/logout` | — | — | — | exempt: sign-in, health checks, the MCP endpoint itself, the runner enrolment handshake or hosted files: not an operation on configuration or runs |
| `GET /auth/signin-test` | — | — | — | exempt: the address the identity provider sends the test window back to; it is part of sign-in, not an operation |
| `GET /flagd/v1/flags` | — | — | — | exempt: the application protocol (OpenFeature): SDKs and flagd call it with an application key or a toggle SDK key, which only reads; it is not an operation for people, agents or Terraform |
| `POST /git/{owner}/{name}/git-receive-pack` | — | — | — | exempt: the Git smart-HTTP protocol: git clients speak it (clone, fetch, push), with their own token authentication |
| `POST /git/{owner}/{name}/git-upload-pack` | — | — | — | exempt: the Git smart-HTTP protocol: git clients speak it (clone, fetch, push), with their own token authentication |
| `GET /git/{owner}/{name}/info/refs` | — | — | — | exempt: the Git smart-HTTP protocol: git clients speak it (clone, fetch, push), with their own token authentication |
| `GET /healthz` | — | — | — | exempt: sign-in, health checks, the MCP endpoint itself, the runner enrolment handshake or hosted files: not an operation on configuration or runs |
| `GET /hosted/{link}/{path...}` | — | — | — | exempt: sign-in, health checks, the MCP endpoint itself, the runner enrolment handshake or hosted files: not an operation on configuration or runs |
| `DELETE /mcp` | — | — | — | exempt: sign-in, health checks, the MCP endpoint itself, the runner enrolment handshake or hosted files: not an operation on configuration or runs |
| `GET /mcp` | — | — | — | exempt: sign-in, health checks, the MCP endpoint itself, the runner enrolment handshake or hosted files: not an operation on configuration or runs |
| `POST /mcp` | — | — | — | exempt: sign-in, health checks, the MCP endpoint itself, the runner enrolment handshake or hosted files: not an operation on configuration or runs |
| `GET /notices/unsubscribe` | `set_notice_preferences` | `notices set` | — | exempt: the page behind the mute link in a message: for a person who is not signed in, signed so that it can only mute one kind of mail for the person it was made for; signed in, the preferences do the same and more |
| `POST /notices/unsubscribe` | `set_notice_preferences` | `notices set` | — | exempt: the mute link in a message (also what a mail program's one-click unsubscribe sends): signed, for a person who is not signed in |
| `GET /ofrep/v1/configuration` | — | — | — | exempt: the application protocol (OpenFeature): SDKs and flagd call it with an application key or a toggle SDK key, which only reads; it is not an operation for people, agents or Terraform |
| `OPTIONS /ofrep/v1/evaluate/flags` | — | — | — | exempt: the application protocol (OpenFeature): SDKs and flagd call it with an application key or a toggle SDK key, which only reads; it is not an operation for people, agents or Terraform |
| `POST /ofrep/v1/evaluate/flags` | — | — | — | exempt: the application protocol (OpenFeature): SDKs and flagd call it with an application key or a toggle SDK key, which only reads; it is not an operation for people, agents or Terraform |
| `OPTIONS /ofrep/v1/evaluate/flags/{key}` | — | — | — | exempt: the application protocol (OpenFeature): SDKs and flagd call it with an application key or a toggle SDK key, which only reads; it is not an operation for people, agents or Terraform |
| `POST /ofrep/v1/evaluate/flags/{key}` | — | — | — | exempt: the application protocol (OpenFeature): SDKs and flagd call it with an application key or a toggle SDK key, which only reads; it is not an operation for people, agents or Terraform |
| `GET /public/badges/{name}/release.svg` | — | — | — | exempt: the badge is an image for a README, served without sign-in only for a public repository or a Repository whose badges are on; the same version is in list_releases |
| `GET /public/badges/{name}/status.svg` | — | — | — | exempt: the badge is an image for a README, served without sign-in only for a public repository or a Repository whose badges are on; the same status is in list_runs |
| `GET /public/releases/{name}/{version}` | — | — | — | exempt: the public page of a release, for installations that allow public content: unauthenticated by design and a subset of what get_release returns; everything else is a not found |
| `GET /public/releases/{name}/{version}/{asset}` | — | — | — | exempt: the public download of a release file, for installations that allow public content: unauthenticated by design; everything else is a not found |
| `GET /readyz` | — | — | — | exempt: sign-in, health checks, the MCP endpoint itself, the runner enrolment handshake or hosted files: not an operation on configuration or runs |
| `GET /schema/pipeline.json` | — | — | — | exempt: sign-in, health checks, the MCP endpoint itself, the runner enrolment handshake or hosted files: not an operation on configuration or runs |
| `POST /{owner}/{name}/git-receive-pack` | — | — | — | exempt: the Git smart-HTTP protocol: git clients speak it (clone, fetch, push), with their own token authentication |
| `POST /{owner}/{name}/git-upload-pack` | — | — | — | exempt: the Git smart-HTTP protocol: git clients speak it (clone, fetch, push), with their own token authentication |
| `GET /{owner}/{name}/info/refs` | — | — | — | exempt: the Git smart-HTTP protocol: git clients speak it (clone, fetch, push), with their own token authentication |
