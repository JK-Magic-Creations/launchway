<!--
Machine-checked convention (internal/api/docs_reference_test.go):
every route the server registers appears exactly once as a table row of the form

  | `METHOD /path` | `access-class` | `audit.action` | what it does |

with the access class name from the "Access classes" table and the audit action the
route records ("—" when it records none). The test fails when a route is missing,
when a row names a route that does not exist, or when its access class or audit
action differs from the route table in internal/api/api.go.
-->

# HTTP API

This page describes every HTTP endpoint a Launchway server serves: who may call it, what it takes and what it returns. It is for people who write scripts and integrations against Launchway, and for operators who put it behind a proxy or load balancer.

> **Verified** on 2026-11-19 against commit f717337: a representative call of every group was made with `curl` against a local server on `127.0.0.1` without sign-in (health, Repositories, runs, logs, events, tests, findings, artifacts, policies, waivers, validate, the live stream, the audit log, the CSRF refusal, the unknown-endpoint answer); then, with OpenID Connect sign-in on (a test provider), sign-in and sign-out, making API tokens (and the refusal to make one with a token, or with a role above the maker's), and the `401`, `403` and `404` refusals of each kind with tokens and session cookies; the route list is checked against the server's route table by a test. **Not verified:** deployment commands (they need Argo CD), image search with real images, the Git-host webhooks, and the runner API beyond a refused call.

The command line (`launchway runs`, `policy`, `waivers`) is a client of this API. See [the command-line reference](cli.md).

## Conventions

- **Base URL.** Every path is relative to the server, such as `https://launchway.example.com`. Only these paths exist: anything else under `/api/` answers `404` with `{"error": "no such API endpoint"}`, and any other path serves the web UI.
- **JSON.** Request and response bodies are JSON (`Content-Type: application/json`), except where a route says otherwise. Request bodies are limited to 16 MiB unless stated. A body that is not valid JSON answers `400`.
- **Times** are Unix milliseconds (`created_at`, `finished_at`, `expires_at`, …).
- **IDs** have a prefix: `run_…` for runs, `tok_…` for API tokens, `art_…` for artifacts, `wvr_…` for waivers, `dep_…` for deployments, `cmd_…` for deployment commands.
- **Path values** are URL-escaped. A step ID that contains `/` (a step from a template, such as `vars/show`) must be sent as `vars%2Fshow`; a looped step's brackets as `compat%5Balpine%3D3.21%5D` (or as they are, if your client allows).
- **Security headers.** Every response carries `X-Frame-Options: DENY`, `Content-Security-Policy: frame-ancestors 'none'`, `X-Content-Type-Options: nosniff` and `Referrer-Policy: same-origin`.

## Authentication

How a request is authenticated depends on the server's `auth.mode` and on the route's [access class](#access-classes).

| Server | Caller | How |
|---|---|---|
| Sign-in off (`auth.mode: none`) | anyone | No credentials. Every request acts as the configured `user`, with every right. An `Authorization` header is ignored. |
| Sign-in on (`auth.mode: oidc`) | a browser | The `launchway_session` cookie set by [`GET /auth/callback`](#sign-in). |
| Sign-in on | a script | `Authorization: Bearer lw_…`, an [API token](#api-tokens); `Authorization: token lw_…` and HTTP Basic with the token as the password are accepted too, for clients written for other Git hosts. A request that sends an `Authorization` header is judged by the token alone, never by a cookie. |
| Either | a runner | `Authorization: Bearer <runner token>`: the shared runner token, a launch (deploy) runner pool's token, or the short-lived access token of an enrolled runner. Only the [runner API](#runner-api) accepts these. |
| Either | a webhook caller | A secret the Repository's configuration names. See [Webhooks](#webhooks). |

A request without valid credentials answers `401` with `{"error": "sign in first, or send a valid API token"}`.

### CSRF header

A request that changes something (any method but `GET`, `HEAD` and `OPTIONS`) and is **not** authenticated by an API token must send:

```text
X-Launchway-CSRF: 1
```

If it also sends an `Origin` header, the host in it must be the server's own `Host`. Otherwise the server answers `403`:

```json
{"error": "this request did not come from Launchway's own pages (the X-Launchway-CSRF header is missing)"}
```

This applies to cookie sessions and to every request on a server with sign-in off, so that no web page can act on a Launchway running on `localhost`. Requests that carry an API token on a server with sign-in on need not send it.

> [!IMPORTANT]
> On a server with sign-in off, an `Authorization` header does not exempt a request from this rule. `launchway runs start`, `runs cancel`, `waivers grant` and `waivers revoke` do not send the header, so they fail with that `403` against such a server. Use the web UI, or `curl` with the header, there.

### Too many failures

An address that fails to authenticate 20 times within a minute (with API tokens, or with webhook secrets) is refused for the rest of that minute with `429 Too Many Requests` and a `Retry-After` header in seconds. Each server counts on its own. Behind a reverse proxy, the address is the last entry of `X-Forwarded-For` only with `server.trust_proxy: true`.

### Background requests

The web UI sends `X-Launchway-Background: 1` on requests it makes by itself, such as refreshing a list. They do not count as activity for the session's idle timeout. Scripts need not send it.

## Access classes

Every route belongs to one access class. The server checks it before the handler runs. A Flight (run) or Repository the caller may not see answers `404`, exactly as if it did not exist; one the caller may see but not change answers `403`. See [Roles and permissions](roles.md) for how roles are worked out.

| Class | Who may call | Refusal |
|---|---|---|
| `public` | Anyone. The handler decides (health checks, sign-in, webhooks). | — |
| `runner` | A runner, with the shared runner token, a runner pool's token or an enrolled runner's access token. | `401` |
| `signed-in` | Anyone signed in (any role, or none). Lists show only what the caller may see. | `401` |
| `any-viewer` | Someone with at least the viewer role on at least one Repository. | `403` |
| `project-viewer` | A viewer of the Repository in `{name}`. | `404` |
| `project-operator` | An operator of the Repository in `{name}`. | `404` if not a viewer, else `403` |
| `project-draft` | Whoever `drafts.allow` allows to start draft runs of the Repository in `{name}` (operator by default). | `404` if not a viewer, else `403` |
| `run-viewer` | A viewer of the Repository of the run in `{id}`. | `404` |
| `run-operator` | An operator of the Repository of the run in `{id}`. | `404` if not a viewer, else `403` |
| `repo-viewer` | A viewer of the repository `<owner>/<name>` (bindings name it by that path). | `404` (also when Git hosting is off, with `code: feature_off`) |
| `repo-operator` | An operator of the repository. | `404` if not a viewer, else `403` |
| `repo-admin` | An admin of the repository. | `404` if not a viewer, else `403` |
| `admin` | An admin of every Repository (from an `access` entry without `projects`). | `403` |

Some handlers check more after the class: deployment commands and approvals that name a deployment need the role on the environment, waivers need the role `policy.waivers.allow` names, saving with `force` needs admin on the Repository, and protected environments refuse the Flight's starter. Those refusals are `403`.

## Errors

Every error is a JSON object with an `error` string:

```json
{"error": "not found: run run_nope"}
```

Some carry more:

| Status | When | Extra fields |
|---|---|---|
| `400` | the request is malformed or a value is out of range | — |
| `401` | no valid credentials | — |
| `403` | not allowed, or the CSRF header is missing | — |
| `404` | not found, or not visible to the caller | — |
| `409` | the request conflicts with the current state (such as re-running a Flight that is still going) | an artifacts upload may add `received` |
| `410` | a runner's lease has ended | — |
| `413` | the body is too large | — |
| `422` | run inputs have problems | `fields`: an object of input name to problem |
| `422` | the pipeline has problems | `problems`: a list of `{line, column, path, message}` |
| `429` | too many failed authentications | `Retry-After` header |
| `500` | something went wrong on the server; the details are only in the server's log | — |
| `502` | the sign-in provider, or the Git server a save pushes to, could not be reached | — |
| `503` | the server is shutting down, or the database did not answer within the stall budget (`resilience.stall_budget`); nothing was lost and the request may be repeated | `Retry-After` header |

## Pagination

Lists return at most a fixed number of items. Ask for fewer or more with `limit`, up to the maximum:

| Route | Parameter | Default | Maximum | A larger value gives |
|---|---|---|---|---|
| `GET /api/v1/runs` | `limit` | 50 | 500 | the default |
| `GET /api/v1/runs/{id}/steps/{step}/logs` | `limit`, `after` | 5000 | 10000 | the default |
| `GET /api/v1/runs/{id}/steps/{step}/logs` | `stream` (`stdout`, `stderr`, `system` or `service`), `service` | all but `service` | | a name that is not one is refused |
| `GET /api/v1/runs/{id}/tests/cases` | `limit`, `offset` | 200 | 1000 | the maximum |
| `GET /api/v1/runs/{id}/findings` | `limit`, `offset` | 100 | 500 | the maximum |
| `GET /api/v1/projects/{name}/tests/history` | `limit` | 30 | 200 | the maximum |
| `GET /api/v1/projects/{name}/tests` | `runs` (how many Flights back) | 30 | 100 | the maximum |
| `GET /api/v1/projects/{name}/security` | `runs` (how many Flights back) | 30 | — | — |
| `GET /api/v1/components` | `limit` | 100 | 500 | the maximum |
| `GET /api/v1/images` | `limit` | 50 | 500 | the maximum |
| `GET /api/v1/waivers` | `limit` | 200 | 500 | the default |
| `GET /api/v1/audit` | `limit`, `before` | 100 | 500 | the default |

`GET /api/v1/runs/{id}/events` has no paging: it returns the whole log.

Logs page by sequence number: pass the `seq` of the last line you have as `after`. The audit log pages by entry ID: pass the `next_before` of the previous page as `before`. `next_before` is `0` when a page is shorter than `limit`; when the last page happens to be exactly `limit` long, the next call returns an empty page. Test cases and findings page by `offset`.

## Health

For load balancers and orchestrators. Neither needs credentials.

| Route | Access | Audit | What it does |
|---|---|---|---|
| `GET /healthz` | `public` | — | The process is up: `200 {"status": "ok"}`. |
| `GET /schema/pipeline.json` | `public` | — | The JSON Schema of the pipeline file, for editors to complete and check keys. Also published as `pipeline.schema.json` with the documentation. |
| `GET /readyz` | `public` | — | The server can do useful work: the database answered within 2 seconds, it can be written (not only reached), and the server is not shutting down. |

`GET /readyz` answers `200` with the database schema:

```json
{"schema": {"code": 21, "database": 21, "minimum": 7}, "status": "ok"}
```

The answer also has `database`: its `kind`, `writable`, `standby` (PostgreSQL in recovery) and, on PostgreSQL when the database user may see them (the `pg_monitor` or `pg_read_all_stats` role), `replication` (standbys streaming and synchronous, lag; on a standby the WAL receiver and replay lag) and `archiving`.

It answers `503` with `status` `stopping` while the server drains before it stops, `unavailable` when the database did not answer, `read_only` when the database answers but cannot be written (a standby, or set read-only), so that a load balancer drains a server attached to it, and `incompatible` when the database was migrated by a newer server that this one cannot work with. A runner started with `--health-listen` serves its own `/healthz` and `/readyz`; see [the command-line reference](cli.md#launchway-runner).

## Sign-in

These routes exist only with `auth.mode: oidc`; with sign-in off they answer `404` with `sign-in is off on this server (auth.mode: none)`.

| Route | Access | Audit | What it does |
|---|---|---|---|
| `GET /auth/login` | `public` | — | Starts sign-in: redirects (`302`) to the provider. `?next=/path` is where to return afterwards; only paths on this server are accepted. |
| `GET /auth/callback` | `public` | — | Where the provider returns. Checks the answer, sets the `launchway_session` cookie and redirects to `next`. A failure redirects to `/signin?error=<code>`. |
| `POST /auth/logout` | `public` | — | Ends the session on every server. Needs the [CSRF header](#csrf-header). Answers `204`. |

Sign-ins, failed sign-ins and sign-outs are recorded in the audit log as `auth.sign_in` and `auth.sign_out`. See [Events and audit log](events.md).

## Server and caller

| Route | Access | Audit | What it does |
|---|---|---|---|
| `GET /api/v1/info` | `public` | — | The server's version and schema, and whether sign-in is on. |
| `GET /api/v1/me` | `signed-in` | — | Who the caller is and what they may do. |
| `GET /api/v1/setup` | `public` | — | Whether this installation still waits for its first administrator, and when the setup code expires. |
| `POST /api/v1/auth/setup-now` | `admin` | `auth.setup_now` | Only on an installation that runs with no sign-in on an address others can reach: issues a one-time setup code (answered once) and records that the servers' next start runs with built-in accounts. `404` elsewhere; needs the [CSRF header](#csrf-header). |
| `POST /api/v1/setup/begin` | `public` | — | First-run step one: the one-time setup code, the administrator's name and password. Answers a second-factor secret (an `otpauth` address) and a sealed `pending` value. Needs the [CSRF header](#csrf-header). |
| `POST /api/v1/setup/complete` | `public` | — | First-run step two: the `pending` value and a code from the authenticator. Creates the administrator, signs them in and returns ten recovery codes once. |
| `POST /api/v1/auth/local/signin` | `public` | — | Built-in sign-in, step one: user name and password. Answers `signed_in`, or `second_factor` with a short-lived `ticket`. Locks an account with backoff after repeated failures (`429`, `Retry-After`). |
| `POST /api/v1/auth/local/second-factor` | `public` | — | Built-in sign-in, step two: the `ticket` and a TOTP `code` or a `recovery_code`. |
| `POST /api/v1/auth/link` | `public` | — | What a one-time link (invitation or reset) is for, without using it. `404` when it is unknown, used or expired. |
| `POST /api/v1/auth/link/begin` | `public` | — | Accepting a link, step one: the token and a new password. Answers the second-factor secret and a `pending` value. |
| `POST /api/v1/auth/link/complete` | `public` | — | Accepting a link, step two: `pending` and a code. Sets the password, signs the person in, returns recovery codes once. |
| `GET /api/v1/account` | `signed-in` | — | The caller's built-in account: second factor on, recovery codes left, whether a second factor is required for their role. |
| `POST /api/v1/account/password` | `signed-in` | `auth.local.password_changed` | Change the caller's password; asks for the current one (and a code). Other sessions end. |
| `POST /api/v1/account/second-factor` | `signed-in` | `auth.local.second_factor_begin` | Start adding an authenticator; answers the secret. |
| `POST /api/v1/account/second-factor/confirm` | `signed-in` | `auth.local.second_factor_added` | Prove the authenticator with a code; answers ten recovery codes once. |
| `DELETE /api/v1/account/second-factor` | `signed-in` | `auth.local.second_factor_removed` | Remove the second factor (refused where the role requires one). |
| `POST /api/v1/account/recovery-codes` | `signed-in` | `auth.local.recovery_codes_renewed` | Replace the recovery codes. |
| `GET /api/v1/account/summary` | `signed-in` | — | The account in one answer: `{profile: {user, display_name, email, groups, via, admin}, tokens: {items, max_days, default_days, your_role}, ssh_keys, second_factor: {available, enabled, required, recovery_codes_left}, sessions, features}`. `features` says which optional areas this installation has (`hosting`, `ssh_keys`, `tokens`, `sessions`, `local_accounts`, `second_factor`, `pull_requests`, `registry`, `graph`, `toggles`, `standards`, `settings`, `mcp`, `ai`, `work`); a client shows a link only for a feature that is true, and a part that does not apply is left out (no `tokens` without sign-in). The second factor is `available` only for a built-in account. |
| `GET /api/v1/account/sessions` | `signed-in` | — | Your signed-in browsers: `{items: [{id, created_at, last_seen, expires_at, current}]}` (milliseconds). The id is twelve characters of a hash and cannot be used to sign in. |
| `DELETE /api/v1/account/sessions/{id}` | `signed-in` | `auth.session_end` | Ends one of your sessions by its whole id: `{"ended": 1}`. `404` for a short prefix, another person's session or one that is gone. Ending the one you call from signs this browser out. |
| `POST /api/v1/account/sessions/end-others` | `signed-in` | `auth.session_end_others` | Ends every session of yours but the one you call from: `{"ended": n}`. With a token, which has no session, every session ends. |
| `GET /api/v1/people/{name}` | `signed-in` | — | A person's public profile: `{name, display_name, activity: {items, next}}`. The activity is what that person did (pushes, tags, pull requests, runs, releases) on repositories and Repositories the caller may read, in the pages and kinds of `GET .../activity`. No address, groups, roles, tokens or sign-in times; a repository the caller cannot read adds nothing. `404` for a person who never signed in. |
| `POST /api/v1/account/sign-out-everywhere` | `signed-in` | `auth.sign_out_everywhere` | End every session of the caller. |
| `GET /api/v1/users` | `admin` | — | The built-in accounts, with no secrets. |
| `POST /api/v1/users` | `admin` | `user.invite` | Invite a person with a role; answers a one-time link (shown once, valid 72 hours). |
| `POST /api/v1/users/{name}/reset` | `admin` | `user.reset` | A one-time reset link for a person who is locked out (valid 24 hours). |
| `POST /api/v1/users/{name}` | `admin` | `user.change` | Change role or turn the account off or on. The last administrator is protected. |
| `DELETE /api/v1/users/{name}` | `admin` | `user.delete` | Delete an account (not the last administrator). |
| `POST /api/v1/users/{name}/sign-out` | `admin` | `user.sign_out` | End every session of that person. |

`GET /api/v1/info` with sign-in off:

```json
{"actor": "dana", "auth_mode": "none", "projects": 2, "schema": {"code": 21, "database": 21, "minimum": 7}, "version": "f717337"}
```

With sign-in on it has only `auth_mode` (`oidc`), `version` and `schema`.

`GET /api/v1/me`:

```json
{"admin": true, "auth_mode": "none", "groups": [], "roles": {"demo-app": "admin", "demo-lib-app": "admin"}, "runners": true, "user": "dana", "via": "none"}
```

`via` is `none` (sign-in off), `session` or `token`. `roles` has the caller's role on each Repository they have one on, after any [token limits](#api-tokens). `admin` says whether they may read the audit log; `runners` whether they may see the runners.

## Repositories {#projects}

| Route | Access | Audit | What it does |
|---|---|---|---|
| `GET /api/v1/projects` | `signed-in` | — | The Repositories the caller may see. |
| `GET /api/v1/projects/{name}` | `project-viewer` | — | One Repository. |
| `GET /api/v1/projects/{name}/refs` | `project-viewer` | — | The Repository's branches and tags. |
| `GET /api/v1/projects/{name}/inputs` | `project-viewer` | — | The inputs the pipeline declares at `?ref=` (default: the default branch), for a start form. |
| `GET /api/v1/projects/{name}/inputs/schema` | `project-viewer` | — | A JSON Schema of the values of the start form at `?ref=` (and `?pipeline_file=`). |
| `POST /api/v1/projects/{name}/inputs/resolve` | `project-viewer` | — | Works the start form out for the answers so far (`inputs`): which fields are shown, what each holds, its options (`field`, `search`, `cursor` and `limit` page one field), problems, what is missing and what will run. Nothing is stored. |
| `POST /api/v1/projects/{name}/inputs/validate` | `project-viewer` | — | Checks answers as a start would, without starting: `valid`, the problems by input name and the values that would be used. |
| `GET /api/v1/projects/{name}/schedules` | `project-viewer` | — | The schedules read from the default branch, when each fires next, recent firings, and the Repository's webhook triggers. |
| `GET /api/v1/projects/{name}/lanes` | `project-viewer` | — | The Repository's [lanes](pipeline.md#lane) that have a Flight going or runs waiting: for each, its `name`, `key` and `label`, the Flight that holds it (`holder`) and the Flights waiting, in the order they start (`waiting`, each with its `position`). A Flight's own place is its `lane` block in the Flight JSON: `name`, `key`, `label`, `state` (`holding`, `waiting`, `replaced` or `skipped`), `position`, and `behind` (the run it waits behind, or that replaced it). `GET /api/v1/runs?lane=NAME` lists only runs in that lane. A waiting run is canceled with the Flight's cancel route. |

A Repository object has the configuration (`name`, `url` with credentials removed, `default_branch`, `poll_seconds`, `push`), the latest poll (`last_fetch`, `decisions`), its newest run as `last_run`, and `editor`, what the caller may do in the pipeline editor:

```json
"editor": {"drafts_allow": "operator", "may_draft": true, "draft_secrets": false, "may_save": true, "may_force": true}
```

A ref is `{"name", "kind" (branch or tag), "sha", "subject", "author", "committed_at"}`.

## Libraries

| Route | Access | Audit | What it does |
|---|---|---|---|
| `GET /api/v1/libraries` | `any-viewer` | — | The shared libraries pipelines may use, by `name`, with the time of the last fetch (`last_fetch`). The first is always `launchway`, marked `builtin: true`: the [starters](../guide/starters.md) that ship with Launchway. |
| `GET /api/v1/libraries/{library}/steps` | `any-viewer` | — | A library's custom steps at `?version=` (default: its newest tag, else its default branch), each with its inputs and outputs (types), what it may do (network hosts, secrets, writable paths) and an example, read from its `step.yaml`. `404` when no libraries are configured. |
| `GET /api/v1/libraries/{library}/steps/{step}` | `any-viewer` | — | One step's page at `?version=`: its manifest, its tagged versions with what changed in inputs, outputs and permissions (and whether a version asks for more), the Repositories the caller may see that use it with the update on offer for each, and the newest version's changes. |
| `GET /api/v1/libraries/{library}/templates` | `any-viewer` | — | A library's templates at `?version=` (default: its newest tag, else its default branch), with their parameters and outputs. `404` when no libraries are configured. For `launchway` (one version, `builtin`) each template also has its `kind` (`flight plan` or `step template`), an `example` pipeline file and the `graph` of steps that file runs. |

## Runs

| Route | Access | Audit | What it does |
|---|---|---|---|
| `POST /api/v1/projects/{name}/runs` | `project-operator` | `run.start` | Starts a Flight. Answers `201` with the Flight. |
| `GET /api/v1/runs` | `signed-in` | — | Runs of the Repositories the caller may see, newest first. |
| `GET /api/v1/runs/{id}` | `run-viewer` | — | One run in full. |
| `GET /api/v1/runs/{id}/events` | `run-viewer` | — | The Flight's event log. |
| `GET /api/v1/runs/{id}/pipeline-file` | `run-viewer` | — | The pipeline text the Flight ran. |
| `GET /api/v1/runs/{id}/steps/{step}/logs` | `run-viewer` | — | A step's log lines. |
| `GET /api/v1/projects/{name}/run-triggers` | `project-viewer` | — | The Repository's triggers on other Repositories' results: each with its `kind` (`run` or `launch`), `upstream_project`, `when`, `filter`, `ref` and `mapping`. See [Triggers on results](../guide/result-triggers.md). |
| `POST /api/v1/projects/{name}/run-triggers` | `project-operator` | `run_trigger.create` | Makes a trigger: `{"name", "upstream_project", "kind", "when", "upstream_pipeline", "filter", "ref", "mapping"}`. `409` if the upstream Repository has not allowed this one, or if it would make a cycle; `400` for an expression that cannot be read. The caller must be able to read the upstream Repository. |
| `GET /api/v1/projects/{name}/run-triggers/graph` | `project-viewer` | — | What the software graph says this Repository depends on, for starting it after them: the Repositories that build the repositories its repository depends on, in build order (`level` 0 first), each with whether it has allowed this Repository to trigger on its results (`allowed`), the trigger that already exists (`trigger`) and a plain `note`. Nothing is made. `404` when the graph is off. See [Triggers from the software graph](../guide/software-graph.md#start-dependents-after-a-push). |
| `POST /api/v1/projects/{name}/run-triggers/graph` | `project-operator` | `run_trigger.from_graph` | Makes the result triggers the plan shows, for the Repositories that have allowed this one: a trigger named `graph-<upstream>` that starts a run of this Repository when a run of the upstream ends well. Answers the plan with `created` set on each trigger made. A Repository that has not allowed it is left out, with the reason. Nothing is made until this is called. |
| `DELETE /api/v1/projects/{name}/run-triggers/{trigger}` | `project-operator` | `run_trigger.delete` | Removes a trigger. |
| `GET /api/v1/projects/{name}/run-trigger-allows` | `project-viewer` | — | The Repositories this Repository allows to trigger on its results, and whether each may read step outputs. |
| `POST /api/v1/projects/{name}/run-trigger-allows` | `project-operator` | `run_trigger.allow` | Allows `{"downstream_project", "share_outputs"}`. The caller is an operator of this (the upstream) Repository. |
| `GET /api/v1/units` | `signed-in` | — | The Projects (permanent name `unit`) with how many Repositories each holds and how many need attention, and the Repositories you may see that sit in none (`unfiled`). `may_manage` and `why` say whether you may make or change them. |
| `POST /api/v1/units` | `admin` | `unit.create` | Makes a Project from `{"name", "display_name", "description"}`; only the name is needed. `400` with a plain sentence for a bad name, `409` for one that exists. |
| `GET /api/v1/units/{name}` | `signed-in` | — | One Project: its `flights` with latest result and what needs attention (`needs`), and, for admins, its `people` and shared `settings`; `operations` lists pipelines nothing but a person starts. |
| `GET /api/v1/units/{name}/team` | `signed-in` | — | A Project's team: `{name, display_name, members: {admin, operator, viewer: [{who, role}]}, repositories: [{path, visibility}], flights}`. Members are the people and groups bound at the Project; repositories are the hosted ones behind its Repositories that the caller may read. For those who see at least one of the Project's Repositories (and administrators); `404` otherwise. |
| `POST /api/v1/units/{name}/projects` | `admin` | `project.create_in_unit` | Makes a Repository (permanent name `project`) in the Project from `{"repository"}` (a hosted repository's path) or `{"repo"}` (an address), with optional `name` and `branch`. The answer says whether the repository's pipeline file was found (`pipeline.state` `found`) or gives a starter. |
| `GET /api/v1/project-candidates` | `admin` | — | Repositories a Repository could be made from: `hosted` with those that have no Repository first, `connections` you can also search, and, with `?connection=NAME`, what that connection can see. `?q=` filters by path. |
| `POST /api/v1/unit-moves/preview` | `admin` | `project.move_preview` | For `{"flights": [...], "to"}` (`to` empty is Unfiled) says per Repository what a move changes: shared settings that stop or start applying, variables, secret store references (`same`, `different` or `none`), who gains or loses the ability to start runs, and whether it is `blocked`. Changes nothing. |
| `POST /api/v1/unit-moves` | `admin` | `project.move` | Moves the Repositories whose plan is not blocked, in one change; `homes` (Repository to Project) files each in its own. The answer lists `moved`, `blocked` and `undo` (send it as `homes` to put each back). One `project.moved` entry per Repository. |
| `GET /api/v1/unit-organize` | `admin` | — | For Repositories in no Project, a proposal from folders and name prefixes: `groups`, `leftover`. Changes nothing. |
| `POST /api/v1/unit-organize` | `admin` | `unit.organize` | Takes `{"groups": [{"name", "display_name", "description", "flights"}]}`; makes the Projects that do not exist and files the Repositories, as one change. The answer holds `undo` and `undo_delete`. |
| `POST /api/v1/unit-organize/undo` | `admin` | `unit.organize_undo` | Takes `{"homes", "delete_units"}` from that answer: puts each Repository back and removes the Projects the organize made if they are empty. |
| `DELETE /api/v1/projects/{name}/run-trigger-allows/{downstream}` | `project-operator` | `run_trigger.revoke` | Withdraws it; the downstream Repository's triggers stay and are refused, with the reason, until it is given again. |
| `GET /api/v1/event-source-kinds` | `signed-in` | — | What can feed an event source besides a signed call: each kind with its summary and its settings (`name`, `help`, `required`, `secret`, `default`). Reads no connection. |
| `GET /api/v1/projects/{name}/event-sources` | `project-viewer` | — | The Repository's event sources, each with its `url`, `mapping`, `filter`, `dedupe_key`, window and limits, and whether it has a secret (`has_secret`). The secret is never returned. See [Event sources](../guide/event-sources.md). |
| `POST /api/v1/projects/{name}/event-sources` | `project-operator` | `event_source.create` | Makes a source: `{"name", "mapping": {"input": "expression"}, "filter", "dedupe_key", "schema" (JSON Schema text), "ref", "debounce_seconds" or "batch_seconds", "max_body", "rate_per_minute"}`. Answers `201` with the source and its `secret`, **shown once**. Every expression is checked when it is saved (`400` says which). `409` with code `no_root_key` on a server with no root key. |
| `POST /api/v1/projects/{name}/event-sources/{source}` | `project-operator` | `event_source.change` | Changes the fields that are given, and with `"rotate_secret": true` makes a new secret (answered once). `"enabled": false` turns the source off. |
| `DELETE /api/v1/projects/{name}/event-sources/{source}` | `project-operator` | `event_source.delete` | Removes the source and what it remembers. |
| `POST /api/v1/projects/{name}/event-sources/{source}/test` | `project-operator` | `event_source.test` | Judges `{"body": {...}, "headers": {...}}` as a call would be (schema, filter, dedupe key, mapping, the pipeline's inputs) and records and starts nothing. Answers `status` (`ready`, `filtered`, `refused` or `error`), the `reason`, any `problems`, and the `inputs` the run would get. |
| `POST /api/v1/projects/{name}/sources/{source}` | `public` | — | The call itself: a JSON body up to the source's limit, signed with `X-Launchway-Timestamp` and `X-Launchway-Signature: sha256=<hex HMAC-SHA256 of "<timestamp>.<body>">` (five minutes, once). `201` started or held, `202` waiting in a window, `200` filtered or duplicate, `422` refused or error (with `problems`), `404` for a source that does not exist or cannot prove itself, `409` for a signature used before, `413` too large, `429` over the rate. Every answer but `404` for a missing source is an event, and the call is in the audit log as `event_source.call`. |
| `GET /api/v1/events` | `signed-in` | — | The event log: what the server received (pushes, pull requests, schedule firings, webhook calls, runs started by hand, other Repositories' results), newest first, limited to the Repositories the caller may read. Each event has its `id`, `project`, `at`, `source`, `verified`, `summary`, `payload` as kept (credential-looking values removed), and `decisions`: for each trigger judged, the `decision` (`started`, `held`, `waiting`, `filtered`, `superseded`, `skipped`, `duplicate`, `refused` or `error`), the `reason` in words and the `run_number` it started. Filters: `project`, `source`, `decision`, `verified` (`yes` or `no`), `ref`, `since` and `before` (Unix milliseconds or RFC 3339), `limit` (100 by default, at most 500). See [Events](../guide/events.md). |
| `GET /api/v1/events/{id}` | `signed-in` | — | One event with its decisions. An event of a Repository the caller cannot read is `404`. |
| `POST /api/v1/events/{id}/replay` | `signed-in` | `event.replay` | Starts the run the event asked for again, at the commit it was about and with the inputs it had, for an operator of its Repository (`403` otherwise). Answers `201` with the `run` and `replay_of`. A new event points back to the first. An event that was not verified is `409` with code `not_verified`; one with nothing to repeat is `409` with code `not_replayable`. |
| `GET /api/v1/queue` | `signed-in` | — | The Flights held back by a limit on concurrent Flights, or by an operator, in the order they will go, limited to the Repositories the caller may read (`?project=` for one): each with its `run`, `number`, `project`, `pipeline`, `class`, `position`, `code` (`automation_limit`, `kind_limit`, `pipeline_limit`, `project_limit` or `held_by_operator`), `reason`, the numbers of the runs it waits `behind`, and `actions`. See [Queues and limits](../guide/queues.md). |
| `POST /api/v1/runs/{id}/trust` | `run-operator` | `run.trust` | A maintainer's *Run with secrets* on a restricted run (`{"comment": "..."}`): the steps that have not started may read secrets and launch. Recorded in the Flight's events and the audit log. Refused for a Flight that is not restricted, or is over. The Flight's `restriction` block says whether it is restricted and why, and its `actions` list `run_with_secrets`. See [Pull-request trust](../guide/pull-request-trust.md) |
| `POST /api/v1/runs/{id}/queue` | `run-operator` | `run.queue` | Moves a Flight that waits in a queue: `{"action": "run_next"}` puts it at the front, `hold` keeps it waiting, `release` lets the limits decide again. Refused with a reason for a Flight that already goes. A Flight that is held lists these in its `actions`. |
| `POST /api/v1/runs/{id}/cancel` | `run-operator` | `run.cancel` | Cancels the Flight. |
| `POST /api/v1/runs/{id}/resume` | `run-operator` | `run.resume` | Resumes a failed or canceled run, from the steps that did not succeed. |
| `GET /api/v1/runs/{id}/rerun` | `run-viewer` | — | What re-running from `?from=<step>` (given once for each step) or `?failed=true` would run again and reuse. |
| `POST /api/v1/runs/{id}/rerun` | `run-operator` | `run.rerun` | Starts a new Flight that re-runs a finished one from a step, several steps or the failed ones. Answers `201` with the new Flight. |

**Start a Flight.** The body:

```json
{"ref": "main", "inputs": {"scan": "full", "alpine": ["3.21", "3.22"]}, "libraries": {"platform": "v2"}}
```

`ref` is a branch or tag; empty means the default branch. `inputs` gives values by name (a string, number, boolean or list of those; the others take their defaults). `libraries` overrides the version of a library the pipeline uses, by the pipeline's name for it. Values that do not fit answer `422` with `fields`.

```sh
curl -s -X POST -H 'X-Launchway-CSRF: 1' -H 'Content-Type: application/json' \
  -d '{"ref":"main","inputs":{"scan":"quick"}}' \
  http://127.0.0.1:8080/api/v1/projects/demo-app/runs
```

```json
{"id": "run_06gzdc4xkndxsbjw21eg", "project": "demo-app", "number": 1, "pipeline": "demo-app", "status": "queued", "event": "manual", "ref": "refs/heads/main", "branch": "main", "tag": "", "sha": "fa0b04cb…", "actor": "dana", "message": "Initial demo app", "created_at": 1795140132253, "steps": [{"id": "lint", "status": "queued"}, …], …}
```

**List runs.** `GET /api/v1/runs?project=demo-app&status=failed&limit=20`. `status` is one of `queued`, `running`, `succeeded`, `failed`, `canceled`.

**A Flight.** `GET /api/v1/runs/{id}` adds to the summary: `step_list` (each step's `status`, `attempt`, `error`, `exit_code`, `outputs`, `runner`, times, and `inputs`: what the attempt was given, without secret values), `graph` and `levels` (the pipeline as run), `trigger_detail` (inputs, schedule, webhook), `tests`, `findings`, `artifacts`, `deployments`, `policy`, `reruns`, `source` (credentials removed from addresses) and `draft`.

**Events.** `GET /api/v1/runs/{id}/events` is the Flight's log of what happened, in order: `[{"seq", "run_id", "type", "at", "data"}, …]`. The first event's pipeline, each `step.leased` event's inputs, and a draft run's text are left out (other routes return them). See [Run events](events.md#run-events).

**Pipeline file.** `{"text": "...", "draft": false}`; for a draft run also `hash`; for a pipeline the server configured, `origin`.

**Logs.** `GET /api/v1/runs/{id}/steps/{step}/logs?attempt=1&after=0&limit=1000`. `attempt` `0` (the default) is the latest:

```json
{"attempt": 1, "lines": [{"seq": 1, "at": 1795140132325, "stream": "system", "text": "Runner build-1, executor container (podman)"}]}
```

`stream` is `stdout`, `stderr` or `system` (what Launchway itself says). Secrets are masked before lines reach the server.

**Cancel and resume.** No body. Answers `{"ok": true}`. Resuming a draft run needs the right to start draft runs.

**Re-run.** `GET …/rerun?from=smoke-test` answers `{"from": ["smoke-test"], "run": ["smoke-test", …], "reuse": ["lint", …]}`, or `409` with why it cannot be re-run from there. `from=` may be repeated, and `failed=true` asks for the smallest set of steps that covers every failed and canceled step. `POST …/rerun` takes `{"from": "smoke-test"}`, `{"from": ["lint", "unit"]}` or `{"failed": true}`; the new Flight's JSON has `rerun_from` (the first step) and, for several, `rerun_froms`. The command line has `launchway runs resume` and `launchway runs rerun`, and the MCP tool `retry_run` takes `from_step`, `from_steps` and `failed_only`.

## Approvals

| Route | Access | Audit | What it does |
|---|---|---|---|
| `GET /api/v1/approvals` | `signed-in` | — | Approval steps waiting for a decision, in the Repositories the caller may see. |
| `GET /api/v1/notifications` | `signed-in` | — | The log of notifications sent or tried: channel, event, status, attempts and why a delivery failed, for the Repositories the caller may read. `limit` (at most 500). |
| `POST /api/v1/runs/{id}/steps/{step}/approve` | `run-operator` | `approval.approve` | Approves a waiting approval step. |
| `POST /api/v1/runs/{id}/steps/{step}/inputs/resolve` | `run-viewer` | — | `resolve` for an input step that waits: its fields, options and problems for the answers so far. |
| `POST /api/v1/runs/{id}/steps/{step}/answer` | `run-operator` | `input.answer` | Answers an input step that waits (`inputs`: field to value). Checked as a Flight's inputs are; only the people the step names may answer. |
| `POST /api/v1/runs/{id}/steps/{step}/reject` | `run-operator` | `approval.reject` | Rejects it. |

The body is optional: `{"comment": "Looks good"}`. Answers `{"ok": true}`. An approval that names a deployment also needs the operator role on that environment. With sign-in on, the person who started the run may not approve it unless `approvals.allow_self` is `true` (`403`).

## Pipeline editor

| Route | Access | Audit | What it does |
|---|---|---|---|
| `GET /api/v1/projects/{name}/pipeline` | `project-viewer` | — | The pipeline file at the tip of `?ref=` (default: the default branch). |
| `GET /api/v1/projects/{name}/pipelines` | `project-viewer` | — | Every pipeline file at the tip of `?ref=` (default: the default branch): key, path, name, kinds of trigger and the problem of a file that cannot be used. |
| `POST /api/v1/projects/{name}/pipeline` | `project-operator` | `pipeline.save` | Commits pipeline text to the Repository's repository, as the caller. |
| `POST /api/v1/projects/{name}/draft-runs` | `project-draft` | `run.draft` | Runs pipeline text that is not in Git against a branch. |
| `POST /api/v1/validate` | `any-viewer` | — | Checks pipeline text without running it. With `?project=NAME` it checks it for that Repository too, and a valid pipeline may come back with `warnings` (for example, a pull-request filter by target branch in a Repository with no forge connection). |
| `POST /api/v1/import/pipeline` | `any-viewer` | — | Reads the pipeline files of another system sent in the body (`{"format": "auto", "files": [{"path": ".github/workflows/ci.yml", "content": "..."}], "dry": false}`) and returns the proposed Launchway pipeline for each with a finding for every construct: converted exactly, converted with a difference, or not converted. Nothing is stored or run; the files are limited in size, depth and expansion. `dry: true` switches off the steps that deliver. See [Move your pipelines over](../guide/move-your-pipelines.md). |

**Read.** `{"ref", "kind", "sha", "subject", "author", "committed_at", "path", "exists", "configured", "text"}`.

**Save.** The body is `{"base_ref", "base_sha", "pipeline", "message", "branch", "force"}`. The Repository needs `push:` in the configuration. `force: true` saves text that has problems and needs the admin role on the Repository. Answers `201` with where it was saved (`path`, `branch`, `sha`, …); `409` if the branch moved since `base_sha`; `502` if the push failed.

**Draft run.** `{"ref": "main", "pipeline": "<YAML text>", "inputs": {…}, "libraries": {…}}`. Answers `201` with the Flight. Its steps may read secrets only if `drafts.secrets` is `true`. The pipeline text may be at most the size a pipeline file may be (`413` otherwise).

**Validate.** The body is the pipeline YAML itself, not JSON (at most 1 MiB). With `?project=NAME` (which the caller must be able to see) or `?expand=1`, templates are expanded from the libraries' current versions. It always answers `200`:

```sh
curl -s -X POST -H 'X-Launchway-CSRF: 1' --data-binary @.launchway/pipeline.yaml http://127.0.0.1:8080/api/v1/validate
```

```json
{"expanded": false, "ok": false, "problems": [{"line": 4, "path": "steps.b.needs", "message": "needs \"c\", but there is no step with that name"}]}
```

When the text is valid, `ok` is `true` and `graph` and `levels` describe it.

## Test results

| Route | Access | Audit | What it does |
|---|---|---|---|
| `GET /api/v1/runs/{id}/tests` | `run-viewer` | — | A Flight's test totals, step by step, with what stands out. |
| `GET /api/v1/runs/{id}/tests/cases` | `run-viewer` | — | A Flight's test results, failures first, then the slowest. |
| `GET /api/v1/runs/{id}/tests/cases/{case}` | `run-viewer` | — | One result in full, with its trace and captured output. |
| `GET /api/v1/projects/{name}/tests` | `project-viewer` | — | A Repository's tests over its last runs of a ref: totals, slowest, most failing, flaky. |
| `GET /api/v1/projects/{name}/tests/history` | `project-viewer` | — | One test's results in the Repository's last runs. |
| `GET /api/v1/runs/{id}/tests/compare` | `run-viewer` | — | A Flight's tests beside the previous run of the same ref: new failures, fixed tests and tests still failing. |
| `GET /api/v1/runs/{id}/tests/cases/{case}/attachments/{n}` | `run-viewer` | — | One attachment of a test result (a screenshot, video or trace), number `n` from 0. Supports `Range`, so videos can be played and sought. Served as a download or an image, never as a page. |
| `GET /api/v1/runs/{id}/coverage` | `run-viewer` | — | A Flight's coverage, step by step, with the previous run of its ref and the Repository's default branch to compare. |
| `GET /api/v1/runs/{id}/coverage/files` | `run-viewer` | — | A Flight's per-file coverage: `?step=`, `?q=`, `?sort=` (`path`, `lines` or `missed`), `?limit=` and `?offset=`. |
| `GET /api/v1/runs/{id}/debrief` | `run-viewer` | — | The test report of a Flight (run): summary, change against the default branch's last good run, failures with expected against actual values, where each first failed and whether it also fails on the default branch, flaky and quarantined tests, slowest tests, suites, grid, coverage including the coverage of a pull request's change, trend. |
| `GET /api/v1/runs/{id}/debrief/export` | `run-viewer` | — | The test report as a download: `?format=html` (one file, no network needed), `pdf`, `json` or `junit` (every result, merged). |
| `GET /api/v1/runs/{id}/debrief/summary` | `run-viewer` | — | The short Markdown form for a pull request comment; `?format=json` adds the headline and the annotations (failing assertions with a file and line). |
| `GET /api/v1/projects/{name}/tests/flaky` | `project-viewer` | — | The Repository's flaky tests from its history, with scores, affected branches, first seen and a quarantine entry to copy. `?limit=` (default 100, at most 500). |
| `GET /api/v1/projects/{name}/tests/timings` | `project-viewer` | — | Each test's typical duration from its statistics, slowest first. `?limit=` (at most 100000). |
| `GET /api/v1/projects/{name}/tests/shards` | `project-viewer` | — | A balanced split of the tests for `?count=` shards (1 to 256) by duration. |
| `GET /api/v1/projects/{name}/coverage` | `project-viewer` | — | A Repository's coverage over its last runs of a ref (`?ref=`, `?runs=`). |
| `GET /api/v1/runs/{id}/reports` | `run-viewer` | — | A Flight's hosted HTML reports, each with a fresh signed link. |
| `GET /hosted/{link}/{path...}` | `public` | — | A file of a hosted HTML report. It takes no session: the signed `link`, scoped to one report for a few hours and given only to people who may see the Flight, is the permission. Served with a sandboxing `Content-Security-Policy`, and from the separate origin `reports.origin` when one is configured. |

`…/tests/cases` takes `?status=failed|passed|skipped|flaky`, `?q=` (searched in the name, suite, file and message; at most 200 bytes), `?step=` (with `?attempt=`), `?limit=` and `?offset=`. `{case}` is a result's numeric `id`. The Repository routes take `?ref=` (a branch, a full ref, or `all`; default the default branch) and `?runs=`. `…/tests/history` needs `?key=`, the `key` of a result. See [test reports](../tutorials/tests-and-reports.md).

## Artifacts findings and SBOMs {#artifacts-findings-and-sboms}

| Route | Access | Audit | What it does |
|---|---|---|---|
| `GET /api/v1/runs/{id}/artifacts` | `run-viewer` | — | The artifacts a Flight kept, with their files. |
| `GET /api/v1/runs/{id}/artifacts/{artifact}/file` | `run-viewer` | — | Downloads one file, `?path=`. Supports `Range`. |
| `GET /api/v1/runs/{id}/artifacts/{artifact}/archive` | `run-viewer` | — | Downloads every file of the artifacts as a zip archive. |
| `DELETE /api/v1/runs/{id}/artifacts/{artifact}` | `run-operator` | `artifact.delete` | Deletes a kept artifacts. Answers with what was deleted. |
| `GET /api/v1/artifact-store` | `any-viewer` | — | Where this server keeps artifacts (`database`, `filesystem` or `s3`), why, and how full the store is. |
| `GET /api/v1/runs/{id}/findings` | `run-viewer` | — | A Flight's security findings. |
| `GET /api/v1/projects/{name}/security` | `project-viewer` | — | A Repository's findings over its last runs of a ref (`?ref=`, `?runs=`). |
| `GET /api/v1/components` | `signed-in` | — | The Flights whose SBOMs list a component: `?name=` (exact, ignoring case), `?version=`. |

Downloads are sent as `application/octet-stream` (or `application/zip`) with `Content-Disposition: attachment`, `Cache-Control: private, no-store`, a sandboxing `Content-Security-Policy`, and, for a file, `ETag` and `X-Launchway-SHA256` with its SHA-256.

`…/findings` takes `?severity=` (comma-separated: `critical`, `high`, `medium`, `low`, `unknown`), `?tool=`, `?status=new|existing|fixed`, `?q=`, `?step=`, `?limit=` and `?offset=`. Its answer has `counts`, `statuses`, `steps` and the findings. Secrets found by scanners are never returned.

## Images

| Route | Access | Audit | What it does |
|---|---|---|---|
| `GET /api/v1/runs/{id}/usage` | `run-viewer` | — | What each step of a Flight used and was given, attempt by attempt, and where its memory and CPU came from. `?step=` limits it to one step. `{"steps": [{"step", "attempts": [{"attempt", "measured", "method", "memory_peak_bytes", "cpu_peak_milli", "cpu_ms", "reserved_memory_bytes", "reserved_cpu_milli", "sizing", "sizing_runs", "sizing_text", "killed_for_memory", "note"}]}]}`. `sizing` is `declared` (written in the pipeline file), `learned` (from the step's earlier Flights), `default` (the installation's) or `raised` (doubled after a kill for memory) |
| `GET /api/v1/runs/{id}/images` | `run-viewer` | — | What a Flight's image steps built: digest, tags, platforms, signature, provenance, SBOM and scan. `{"images": […]}` |
| `GET /api/v1/images` | `signed-in` | — | Which run built a digest (`?digest=`), the latest image of a repository (`?repository=host/path`, with `?tag=`), or a Repository's images (`?project=`). `{"hits": […]}` |

`GET /api/v1/images` needs one of `digest`, `repository` or `project` (`400` otherwise). See [Build and sign an image](../tutorials/build-and-sign-image.md).

## Deployments

| Route | Access | Audit | What it does |
|---|---|---|---|
| `GET /api/v1/environments` | `signed-in` | — | The configured environments that list a Repository the caller may see, with what is deployed in each. |
| `GET /api/v1/deployments` | `signed-in` | — | Deployments, newest first: `?environment=`, `?project=`, `?service=`, `?limit=`. |
| `GET /api/v1/home` | `signed-in` | — | The home in one answer: what needs you (by the attention rule), the Flights running now (yours first, then your Project's, then the rest), the Repositories by Project with their health, favorites, and what finished lately. `?view=mine` or `all`. Only what the caller may see; counts never include anything else. Takes the dashboard's viewing: `?view=` (`mine`: the Flights and Launches you started or wrote, and the Clearances that wait on you; `team`: the Repositories of the Projects you are named on, where a role that covers every Repository does not count; `all`, the default: everything you may read), `?unit=` (a Project), `?project=` (a Repository), `?application=`, `?environment=`. It only narrows what you may read; a name you may not read is `404`, as one that does not exist. The old spellings `scope`, `flight` and `squadron` are `400`, and so is `pipeline` where the list has no pipeline (it narrows `GET /api/v1/runs`, `GET /api/v1/home` and `GET /api/v1/findings/summary`, and needs `project=`). `recent` includes canceled Flights; `running` carries `progress`; `setup` lists what needs a look that is not a Flight (an application that is unhealthy or differs from Git, a Runner that does not answer). |
| `GET /api/v1/findings/summary` | `signed-in` | — | The counts of security findings (critical, high, medium, low, total) in the newest Flight of each pipeline (the newest 500 pipelines; `truncated` says there may be more), narrowed by the dashboard's viewing: `?view=` (`mine`: the Flights and Launches you started or wrote, and the Clearances that wait on you; `team`: the Repositories of the Projects you are named on, where a role that covers every Repository does not count; `all`, the default: everything you may read), `?unit=` (a Project), `?project=` (a Repository), `?application=`, `?environment=`. It only narrows what you may read; a name you may not read is `404`, as one that does not exist. The old spellings `scope`, `flight` and `squadron` are `400`, and so is `pipeline` where the list has no pipeline (it narrows `GET /api/v1/runs`, `GET /api/v1/home` and `GET /api/v1/findings/summary`, and needs `project=`). |
| `GET /api/v1/runners/summary` | `signed-in` | — | How many Flights wait for a Runner (narrowed by the dashboard's viewing, see `GET /api/v1/findings/summary`) and how many Runners answer of all (`may_see_runners` says whether the caller may be told). |
| `GET /api/v1/attention` | `signed-in` | — | What needs a person: `needs` (each with `why` and `do`), `dismissed` (set aside by the caller), `retrying` (failures that a newer Flight of the same pipeline and branch or pull request is retrying) and `count`. The rule is in the guide page *What the home shows*. |
| `POST /api/v1/attention/dismiss` | `signed-in` | `prefs.attention.dismiss` | Sets one entry aside for the caller only: `{"key", "snooze_hours"}`; without snooze it returns when something newer replaces it. A personal preference, recorded in the audit log as such. |
| `POST /api/v1/attention/restore` | `signed-in` | `prefs.attention.restore` | Brings a set-aside entry back (`{"key"}`, or `*` for all). |
| `GET /api/v1/organize/{area}` | `signed-in` | — | How a list is organized: its folders (only those with something the caller can see in them, or at a level they may arrange), each item's folder and labels, the caller's favorites and the layout in effect. `area` is `pipelines`, `repositories`, `projects` or `runs`. |
| `POST /api/v1/organize/{area}/folders` | `signed-in` | `folder.create` | Makes a folder at a level (`scope`: `base`, `organization`, `unit:<name>` or `project:<name>`). Needs admin of everything at that level. |
| `PATCH /api/v1/organize/folders/{id}` | `signed-in` | `folder.update` | Renames, describes, reorders or moves a folder. A person who may not arrange its level gets 404. |
| `DELETE /api/v1/organize/folders/{id}` | `signed-in` | `folder.delete` | Deletes a folder; what was in it moves up to its parent. |
| `POST /api/v1/organize/{area}/move` | `signed-in` | `folder.move` | Files an item in a folder, or takes it out (`folder` empty). An item lives in one folder. Needs the right to arrange the folder's level. |
| `PUT /api/v1/organize/{area}/labels` | `signed-in` | `labels.set` | Replaces an item's labels (up to 20, lower case). Needs operator on the Repository. |
| `GET /api/v1/layouts/{page}` | `signed-in` | — | The layout of a page: each level's shared layout from the Organization down (a locked level stops the ones below), the caller's own, and the result in effect. `?scope=`. |
| `PUT /api/v1/layouts/{page}` | `signed-in` | `layout.set` | Sets the shared layout of a page at a level, and whether it is locked for the levels below. Needs the right to arrange that level. |
| `DELETE /api/v1/layouts/{page}` | `signed-in` | `layout.reset` | Removes a level's shared layout of a page (`?scope=`). |
| `GET /api/v1/dashboard/widgets` | `signed-in` | | Lists the widgets a Home dashboard holds: each one's id, title, the question it answers, sizes (s, m, l), levels, whether it follows the page's viewing and who may have it, with the roles and the longest dashboard. `?level=` (home, project, application, environment, repository or pipeline) lists only the widgets that level supports. |
| `GET /api/v1/me/dashboard` | `signed-in` | | The caller's Home dashboard: `layout` (their own, or the default of the role), the role's `default`, and whether it is `customized`; `?role=` picks the role (developer, team-lead, approver or administrator). `?level=` and `?id=` read, save (`PUT`) or reset (`DELETE`) the layout at a narrower level, such as `?level=project&id=web`. The layout also holds the page's `viewing` (`mine`, `team`, `all`; default `team`) and `period` (7, 30 or 90 days). |
| `PUT /api/v1/me/dashboard` | `signed-in` | `prefs.dashboard.set` | Saves the caller's own arrangement, `{"widgets":[{"id","size"}],"viewing","period"}`; known widgets only, each once, at most 24, with a size the widget supports. A body with no `widgets` keeps the arrangement and changes only the viewing or the period. |
| `DELETE /api/v1/me/dashboard` | `signed-in` | `prefs.dashboard.reset` | Takes the caller back to the default of their role. |
| `GET /api/v1/projects/{name}/dashboard` | `project-viewer` |  | The layout of Home that the lead of a Project shared with it (`shared`: its name, who shared it and when, and the widgets), and whether the caller may share one (`may_share`). |
| `PUT /api/v1/projects/{name}/dashboard` | `project-viewer` | `dashboard.project.share` | Shares a layout with the Project, `{"name","layout"}`; without `layout` the caller's own is shared. Needs the admin role on the Project. Checked like a person's own, and it may hold only widgets everyone of the Project can use. |
| `DELETE /api/v1/projects/{name}/dashboard` | `project-viewer` | `dashboard.project.unshare` | Stops sharing the Project's layout; people who adopted it keep their copy, followers go back to the default of their role. Needs the admin role on the Project. |
| `POST /api/v1/me/dashboard/shared` | `signed-in` | `prefs.dashboard.adopt` | Takes the layout a Project shares, `{"project","mode"}`: `adopt` copies it into the caller's own, `follow` shows it, kept in sync, until the caller arranges their own. Needs read access to the Project. |
| `DELETE /api/v1/me/dashboard/shared` | `signed-in` | `prefs.dashboard.unfollow` | Stops following a Project's layout; what the caller sees stays as their own. |
| `GET /api/v1/dashboard/custom-widgets` | `signed-in` |  | The custom widgets the caller may use (their own, their Projects' and the installation's), with the entities, filters and measures a source may name. |
| `POST /api/v1/dashboard/custom-widgets` | `signed-in` | `dashboard.widget.create` | Makes a custom widget from a definition: `title`, `view`, `sizes`, `audience` (person, project with the admin role on it, or organization for administrators), `settings` and a `source` that is a `query` (entity, filters, sort, limit up to 50), an `insights` measure or `code` (a lookup step of a Repository, which needs the operator role on it). Checked before it is kept. |
| `PUT /api/v1/dashboard/custom-widgets/{id}` | `signed-in` | `dashboard.widget.update` | Replaces a custom widget's definition; its audience does not change. |
| `DELETE /api/v1/dashboard/custom-widgets/{id}` | `signed-in` | `dashboard.widget.delete` | Deletes a custom widget; it leaves the layouts that held it. |
| `GET /api/v1/dashboard/custom-widgets/{id}/data` | `signed-in` |  | What a custom widget shows now: rows, a number or a series, read with the caller's own rights. A code widget answers `preparing` while its step runs; only a person with the operator role starts it. |
| `GET /api/v1/dashboards/roles/{role}` | `admin` | | The default dashboard of a role, and the built-in one it started from. |
| `PUT /api/v1/dashboards/roles/{role}` | `admin` | `dashboard.role.set` | Sets the default dashboard of a role, checked like a person's own. |
| `DELETE /api/v1/dashboards/roles/{role}` | `admin` | `dashboard.role.reset` | Puts a role's default back to the built-in one. |
| `PUT /api/v1/me/layouts/{page}` | `signed-in` | `prefs.layout.set` | Saves the caller's own arrangement of a page; it follows them across devices and never changes what others see. |
| `DELETE /api/v1/me/layouts/{page}` | `signed-in` | `prefs.layout.reset` | Resets the caller's own arrangement of a page to the shared default. |
| `DELETE /api/v1/me/layouts` | `signed-in` | `prefs.layout.reset_all` | Resets all of the caller's own arrangements (favorites stay). |
| `POST /api/v1/me/favorites` | `signed-in` | `prefs.favorite` | Adds or removes a favorite for the caller: `{"item":"project:<name>" or "repository:<path>","on":true}`. |
| `GET /api/v1/layouts-export` | `signed-in` | — | A level's layouts and folders as one document (`?scope=`), to keep in Git. Needs the right to arrange the level. |
| `POST /api/v1/layouts-import` | `signed-in` | `layout.import` | Applies such a document: adds and updates what it names and never deletes what it leaves out. `?dry_run=1` lists what it would do. |
| `GET /api/v1/search` | `signed-in` | — | One search over what the caller may see: Repositories, repositories, folders, labels and Flights (by number, commit or branch). `?q=`, `?limit=` (20, at most 50). Ranked: exact, prefix, word prefix, substring, then a typo. Each hit has a kind, a name, where it lives and a link. |
| `GET /api/v1/activity` | `signed-in` | — | The caller's own trail: `continue` (what they started or changed lately and the last things they looked at, with what changed since for a Flight), `recent` (newest first), `paused` and `retention_days`. It is the caller's alone: no route takes another user's name, so administrators cannot read it. Entries for Repositories the caller can no longer see are left out. `?limit=` (100, at most 200). |
| `PUT /api/v1/activity` | `signed-in` | — | Notes (or moves) an entry of the caller's trail, one for each thing they opened: `{kind, obj, project, title, href, action, state}`. Answers 204 and writes nothing while the trail is paused or when the caller cannot see the Repository. |
| `DELETE /api/v1/activity` | `signed-in` | `prefs.activity.clear` | Deletes the caller's whole trail. |
| `PUT /api/v1/activity/pause` | `signed-in` | `prefs.activity.pause` | Pauses or resumes writing the caller's trail: `{"paused": true}`. |
| `GET /api/v1/pipelines` | `signed-in` | — | A page of pipelines (a pipeline file of a Repository), each with its newest Flight (status, ref, commit, steps, times, starter), in the order of Repository then file: `?project=` (a Project's Repositories and the pipelines assigned to it in the inventory), `?repository=`, `?limit=` (50, at most 200), `?cursor=` (`next_cursor` of the page before). Only Repositories the caller may read. A Repository that has never run shows its default pipeline with `latest` null. |
| `GET /api/v1/runs/{id}/log-search` | `run-viewer` | — | The lines of every step's newest attempt that contain `?q=` (ignoring case, at most 200 bytes), streamed as lines of JSON: `{step, attempt, seq, text}` for each match, then `{"done":true,"truncated":…,"reason":…}`. Stops at 200 matches (`?limit=` lowers it), 256 KiB of text, 8 seconds or 2,000 matches in one step, and says which. |
| `GET /api/v1/launch-lines` | `signed-in` | — | Where each recent change is on its way, as stations worked out from a Flight's steps and deployments (commit, checks, tests, package, each environment, verified), each with a state and one plain sentence; a station that stands for several steps also has `parallel` (how many steps, how many can run together, how many are done, running, waiting, failed or skipped, and each step's state): `?project=`, `?limit=` (12, at most 50), or `?run=` for the line of one Flight (404 for a run of a Repository the caller may not see). Only Repositories the caller may see. |
| `GET /api/v1/settings/approvals` | `signed-in` | — | Whether the person who started a run may approve it here (`allow_self`), and whether people sign in. The approval cards use it to say exactly why someone cannot approve. |
| `GET /api/v1/runs/{id}/deployments/{dep}/controls` | `run-viewer` | — | Which commands the caller could give a deployment now, and why not the others. |
| `POST /api/v1/runs/{id}/deployments/{dep}/promote` | `run-operator` | `deployment.promote` | Promotes a paused rollout one step. |
| `POST /api/v1/runs/{id}/deployments/{dep}/promote-full` | `run-operator` | `deployment.promote_full` | Promotes a rollout fully, skipping its remaining steps. |
| `POST /api/v1/runs/{id}/deployments/{dep}/abort` | `run-operator` | `deployment.abort` | Aborts a rollout. |
| `POST /api/v1/runs/{id}/deployments/{dep}/retry` | `run-operator` | `deployment.retry` | Retries an aborted rollout. |
| `GET /api/v1/projects/{name}/rollback` | `project-viewer` | — | What a service can be rolled back to in an environment after its deployment succeeded: `?environment=` (required), `?service=`. Answers the plan: what runs now (`current`), the lock holder if any (`holder`), and the `rollback` action as the server reports it (`available`, or `reason`, `instead` and `would_help`; `targets`, the earlier successful deployments, each with the deployments it reverts, its `consequence` and `suggestions`; `queueable`, `emergency`, `requires_approval`). Without the operator role on the Repository (and the environment) the action says so and offers no targets. See [roll back (rollback) after success](../guide/rollback-after-success.md). |
| `POST /api/v1/projects/{name}/rollbacks` | `project-operator` | `deployment.rollback` | Rolls a service back: `{"environment", "service", "to", "reason", "queue"}`. `to` is a deployment ID or a version (default the previous successful deployment); `reason` is required; `break_glass` (administrators only) asks for it through a freeze; `queue` waits behind a deployment that holds the environment's lock. Answers `201` with the roll back run. Refused with the action's own `reason` (`409`) when the action is not available. Needs the operator role on the environment too. |
| `GET /api/v1/rollbacks/review` | `signed-in` | — | Aborts (emergency rolls back (rollbacks)) of protected environments that no approver has acknowledged, newest first, each with `acknowledge`: whether the caller may, and if not why. Only Repositories the caller may see. |
| `POST /api/v1/runs/{id}/review` | `run-operator` | `rollback.review` | Acknowledges an emergency rollback: `{"comment"}` (required). Refused for the person who asked unless `approvals.allow_self` is `true`, and for anyone the environment's `reviewers` leave out. Answers `{"ok": true}`. |
| `POST /api/v1/runs/{id}/deployments/{dep}/commands/{cmd}/withdraw` | `run-operator` | `deployment.withdraw` | Withdraws a command that no launch runner has taken yet. Answers `{"ok": true}`. |
| `GET /api/v1/runs/{id}/deployments/{dep}/inspect` | `run-viewer` | — | The live tree of what a deployment made, read by a launch runner of its environment: `tree` (nodes with health, role, replicas, events, what changed in this Launch; the rollout's steps and weights), `actions` (pause, resume, restart, scale, each `ok` or with `why`), and what the caller may do (`can_logs`, `can_control`). Answers 502 when the runner could not look, saying what to turn on, and 504 when none answered. Cached for 3 seconds. The view is recorded in the audit log once every few minutes per person |
| `GET /api/v1/runs/{id}/deployments/{dep}/inspect/manifest` | `run-viewer` | `deployment.manifest` | One object's live manifest as redacted YAML: `?object=Kind/namespace/name`. Refused for an object that is not in the delivery's tree |
| `GET /api/v1/runs/{id}/deployments/{dep}/inspect/logs` | `run-viewer` | `deployment.logs` | The end of the logs of a pod (`pod`, `container`), a ReplicaSet (`replica_set`), a role (`role`: stable, canary, preview, active) or a Job (`job`), merged by time, each line tagged with its source and redacted. `previous=true`, `tail` (at most 5000). At most 20 pods are read Needs the operator role on the environment, or a grant of `access.view` for it (see [Access to running workloads](../guide/access-to-workloads.md)) |
| `GET /api/v1/runs/{id}/deployments/{dep}/inspect/logs/stream` | `run-viewer` | `deployment.logs` | The same followed, as server-sent events: `lines` (a JSON list of `{t, src, line}`) and a last `end` event. At most 4 streams per person and 24 per environment, 8 MiB and 15 minutes each, and the runner stops when nobody reads Needs the operator role on the environment, or a grant of `access.view` for it (see [Access to running workloads](../guide/access-to-workloads.md)) |
| `POST /api/v1/runs/{id}/deployments/{dep}/inspect/control` | `run-operator` | `deployment.control` | Pause, resume, restart or scale the delivery's workload: `{action, object, replicas, reason}`; the reason is required. Answers `result` (`applied`, `already_applied`), or 409 with why it was not applied. The runner's outcome is recorded as `deployment.control_outcome` |
| `GET /api/v1/runs/{id}/deployments/{dep}/inspect/events` | `run-viewer` | `deployment.events` | The events of the pods of a delivery (`pod`, `replica_set`, `role` or `job`; `warnings=true` for warnings only), merged by time. Needs the operator role on the environment or a grant of `access.view` |
| `GET /api/v1/runs/{id}/deployments/{dep}/inspect/describe` | `run-viewer` | `deployment.describe` | One pod (`pod`) in words: status, containers, events, and its manifest with secrets hidden. Needs the operator role on the environment or a grant of `access.view` |
| `GET /api/v1/runs/{id}/deployments/{dep}/access` | `run-viewer` | — | What the caller may do with the pods of this delivery: `view`, `forward`, `shell`, `debug`, whether the environment counts as production, whether a reason is needed, whether sessions are recorded, the limits, and for each thing that is off what would turn it on |
| `POST /api/v1/runs/{id}/deployments/{dep}/access/sessions` | `run-operator` | `access.session_open` | Opens an interactive session in a pod of the delivery: `{kind: exec, debug or forward, pod, container, command, tty, cols, rows, read_only, reason, image, port, mode}`. Needs the operator role and a grant of `access.shell`, `access.debug` or `access.forward` for the environment (a production environment needs a grant that names it, and a `reason`). Answers `201` with the session's `id`, when it `expires_at`, whether it is `read_only` and `recorded`, and for a forward to the browser (`mode: http`) a signed `url`. The start and the end are in the audit log (`access.session_start`, `access.session_end`) |
| `GET /api/v1/access/grants` | `admin` | — | The grants of access to running workloads and the limits a session is held to, as the server was configured with them: who (a group or a person), which environments, which permissions, whether a shell is watch-only, and which of the environments are named exactly (the only ones a production environment accepts) |
| `GET /api/v1/access/sessions` | `signed-in` | — | Recent sessions: the caller's own, or everyone's for an admin |
| `GET /api/v1/access/sessions/{sid}/stream` | `signed-in` | — | A session's output as server-sent events: `frame` (a JSON object with `o` terminal bytes in base64, `e` a notice, `x` the exit code, `c` the debug container added) and a last `end`. Only the person who opened the session; leaving ends the session; the grant is checked again while it runs |
| `POST /api/v1/access/sessions/{sid}/input` | `signed-in` | — | What the person typed: `{i: bytes in base64, r: [columns, rows], n, fin, close}`. Dropped for a read-only session. Only the person who opened it |
| `DELETE /api/v1/access/sessions/{sid}` | `signed-in` | `access.session_close` | Ends the caller's own session |
| `GET /api/v1/access/sessions/{sid}/recording` | `admin` | `access.recording_read` | The recording of a shell or debug session as an asciicast (v2) download, found by the session's id for as long as recordings are kept |
| `GET /access/f/open/{token}` | `public` | — | The address a person follows to open a pod's port in the browser, valid two minutes and usable once. It needs the sign-in of the person who opened the port. With no `workload_access.forward_origin` it sets the port's cookie (HttpOnly, SameSite=Lax, scoped to the session's path) and redirects to the port; with one it redirects to the session's own host |
| `GET /access/f/start/{token}` | `public` | — | On the session's own host under `workload_access.forward_origin`: the one-time hand-over of the click-through for that host's cookie (HttpOnly, SameSite=Strict, host-only, scoped to the session's path). A second use is refused |
| `GET /access/f/s/{sid}/{path...}` | `public` | — | A pod's port in the browser, for the browser that holds the session's cookie: the cookie is the permission (with a forward origin, served only on the session's own host), and the grant is checked again at least every minute. The request is passed to the pod by a runner and the answer comes back the same way. Cookies, `Link`, `Refresh`, `Clear-Site-Data` and `Service-Worker-Allowed` of the pod's answer are dropped; the page is sandboxed |
| `HEAD /access/f/s/{sid}/{path...}` | `public` | — | A pod's port in the browser, for the browser that holds the session's cookie: the cookie is the permission (with a forward origin, served only on the session's own host), and the grant is checked again at least every minute. The request is passed to the pod by a runner and the answer comes back the same way. Cookies, `Link`, `Refresh`, `Clear-Site-Data` and `Service-Worker-Allowed` of the pod's answer are dropped; the page is sandboxed |
| `POST /access/f/s/{sid}/{path...}` | `public` | — | A pod's port in the browser, for the browser that holds the session's cookie: the cookie is the permission (with a forward origin, served only on the session's own host), and the grant is checked again at least every minute. The request is passed to the pod by a runner and the answer comes back the same way. Cookies, `Link`, `Refresh`, `Clear-Site-Data` and `Service-Worker-Allowed` of the pod's answer are dropped; the page is sandboxed |
| `PUT /access/f/s/{sid}/{path...}` | `public` | — | A pod's port in the browser, for the browser that holds the session's cookie: the cookie is the permission (with a forward origin, served only on the session's own host), and the grant is checked again at least every minute. The request is passed to the pod by a runner and the answer comes back the same way. Cookies, `Link`, `Refresh`, `Clear-Site-Data` and `Service-Worker-Allowed` of the pod's answer are dropped; the page is sandboxed |
| `PATCH /access/f/s/{sid}/{path...}` | `public` | — | A pod's port in the browser, for the browser that holds the session's cookie: the cookie is the permission (with a forward origin, served only on the session's own host), and the grant is checked again at least every minute. The request is passed to the pod by a runner and the answer comes back the same way. Cookies, `Link`, `Refresh`, `Clear-Site-Data` and `Service-Worker-Allowed` of the pod's answer are dropped; the page is sandboxed |
| `DELETE /access/f/s/{sid}/{path...}` | `public` | — | A pod's port in the browser, for the browser that holds the session's cookie: the cookie is the permission (with a forward origin, served only on the session's own host), and the grant is checked again at least every minute. The request is passed to the pod by a runner and the answer comes back the same way. Cookies, `Link`, `Refresh`, `Clear-Site-Data` and `Service-Worker-Allowed` of the pod's answer are dropped; the page is sandboxed |
| `OPTIONS /access/f/s/{sid}/{path...}` | `public` | — | A pod's port in the browser, for the browser that holds the session's cookie: the cookie is the permission (with a forward origin, served only on the session's own host), and the grant is checked again at least every minute. The request is passed to the pod by a runner and the answer comes back the same way. Cookies, `Link`, `Refresh`, `Clear-Site-Data` and `Service-Worker-Allowed` of the pod's answer are dropped; the page is sandboxed |
| `POST /api/runner/v1/deploy/access-input` | `runner` | — | A runner's long poll for what a person typed in a session it holds: `{runner, id, after, wait_seconds}`; answers `{frames, stop}` |

The command routes take an optional `{"comment": "..."}` and answer `201` with the command; a launch runner carries it out. They need the operator role on the deployment's environment too. On a `protected: true` environment, the person who started the run may not promote or retry (unless `approvals.allow_self` is `true`); anyone with the role may abort.

`…/controls` answers `{"environment", "protected", "controls": [{…, "available", "forbidden", "reason"}], "withdraw", "withdraw_reason"}`. See [Launch with approval](../tutorials/deploy-with-approval.md).

## Releases

Releases and release management (see [Making a release](../guide/releases.md)). Who may do what: a viewer reads published and withdrawn releases; an operator makes drafts, publishes, promotes and withdraws; an administrator of the Repository sets its release settings and checklists, freezes it and overrides what a checklist allows; an administrator of every Repository freezes every Repository and allows public downloads.

| Route | Access | Audit action | What it does |
|---|---|---|---|
| `GET /api/v1/projects/{name}/release-settings` | `project-viewer` | — | How the Repository's versions are written and ordered (`scheme`: `semver`, `calver`, `natural` or `created`), its `tag_prefix`, `changelog` file and `public` setting, whether the installation allows public downloads, and whether Launchway may write to its repository. |
| `PUT /api/v1/projects/{name}/release-settings` | `project-operator` | `release.settings` | Sets them: `{"scheme", "tag_prefix", "changelog", "public"}`. Needs the admin role on the Repository. The scheme cannot change once a release is a candidate, published or withdrawn. `public` is refused unless the installation allows public downloads. |
| `GET /api/v1/projects/{name}/releases` | `project-viewer` | — | The Repository's releases, newest first, without their notes: `?state=` draft, candidate, published or yanked. Drafts are shown only to operators. |
| `POST /api/v1/projects/{name}/releases` | `project-operator` | `release.create` | Makes a draft: `{"version", "from", "adopt", "title", "notes", "generate_notes", "run_id", "allow_lower", "attach_cargo", "publish", "public"}`. `from` is a branch, tag or commit (default the default branch); `adopt` names an existing annotated tag to release instead. `generate_notes` writes the notes from the merged pull requests and commits since the previous release; `run_id` is the Flight that built it, whose image digests are recorded. A version not higher than the highest so far is refused unless `allow_lower`. `attach_cargo` copies the files the Flight kept (the latest successful one at the commit when `run_id` is empty) into the release; `publish` then makes the annotated tag and publishes it in the same request (a cut), `public` as for publishing. If a later part fails the draft stands and the answer says so (`409`). Answers `201`. |
| `GET /api/v1/projects/{name}/releases/next` | `project-viewer` | — | The next version proposed from the changes since the last release, with the reason for each change: `?from=` (branch, tag or commit), `?pre=` (a pre-release label such as `rc`). Nothing is made. Also says the tag prefix, whether the repository is hosted here and Launchway can write the tag, and which files the latest successful Flight at that commit kept (`build`). |
| `GET /api/v1/projects/{name}/releases/notes` | `project-viewer` | — | Release notes generated for a version, not saved: `?to=`, `?version=`. |
| `GET /api/v1/projects/{name}/releases/compare` | `project-viewer` | — | What differs between two releases: `?a=`, `?b=`. The changes, the files and the deployment configuration changed, and the image digests of each. |
| `GET /api/v1/projects/{name}/releases/{version}` | `project-viewer` | — | One release with its notes, assets (SHA-256 and provenance), promotions, clearances and what the caller may do. `{version}` is a version, a tag, the release's id or `latest`: the newest published release that is not a pre-release (a withdrawn release, a draft and a candidate are never it; `404` when the Repository has none). `release.latest` is true for that release, `release.prerelease` for a pre-release, and each asset carries `downloads`, the number of completed downloads. |
| `PATCH /api/v1/projects/{name}/releases/{version}` | `project-operator` | `release.edit` | Changes the title or notes of a draft or candidate: `{"title", "notes"}`. A published release is refused with `409`. |
| `DELETE /api/v1/projects/{name}/releases/{version}` | `project-operator` | `release.delete` | Deletes a draft and its files. Anything else is refused with `409`. |
| `POST /api/v1/projects/{name}/releases/{version}/notes` | `project-operator` | `release.notes` | Writes the notes again from the changes since the previous release (a draft or candidate). |
| `PUT /api/v1/projects/{name}/releases/{version}/assets/{asset}` | `project-operator` | `release.asset.add` | Uploads a file: the request body is the file (up to 2 GiB). `X-Launchway-SHA256` may carry the checksum it must have. An asset is never replaced: a second file of the name is refused with `409`. |
| `POST /api/v1/projects/{name}/releases/{version}/assets` | `project-operator` | `release.asset.add` | Attaches what a Flight made: `{"run_id", "files": [{"artifact", "path", "name"}], "images"}`. The files are copied from the Flight's artifacts (checked against their checksums) and kept with the release; `images` records its image digests, SBOM and scan summaries. The Flight must have run at the release's commit. |
| `DELETE /api/v1/projects/{name}/releases/{version}/assets/{asset}` | `project-operator` | `release.asset.remove` | Removes an asset from a draft or candidate. |
| `GET /api/v1/projects/{name}/releases/{version}/assets/{asset}` | `project-viewer` | `release.asset.download` | Downloads a file of the release, signed in, streamed, with its checksum in `X-Launchway-SHA256`. Answers `Range` (a phone resumes a broken download). `latest` may stand for the version. A download counts when the whole file, or the range that ends at its last byte, was sent without a break: the rest of a broken download counts once, a `HEAD`, a part in the middle and a refusal not at all. The type is the file's own (`application/vnd.android.package-archive` for `.apk`, `application/zip`, `application/gzip`, and so on; anything else, and every page or script, is `application/octet-stream`), always with `Content-Disposition: attachment`. |
| `POST /api/v1/projects/{name}/releases/{version}/candidate` | `project-operator` | `release.candidate` | Moves a draft to candidate. |
| `POST /api/v1/projects/{name}/releases/{version}/publish` | `project-operator` | `release.publish` | Publishes a draft or candidate: makes the annotated tag (or adopts the one at the release's commit) and fixes the release. `{"public"}` asks for public downloads (admin, and only where the installation and Repository allow). Refused with `409` if the tag is at another commit or Launchway cannot write to the repository. |
| `POST /api/v1/projects/{name}/releases/{version}/yank` | `project-operator` | `release.yank` | Withdraws a candidate or published release: `{"reason"}` (required). |
| `POST /api/v1/projects/{name}/releases/{version}/outside/{mirror}/retry` | `project-operator` | `release.outside_retry` | Makes a published release on a push mirror's outside Git host again after it failed, or asks for it on a mirror whose `publish_releases` was turned on after the publish. `409` when the publish is pending or done, or the mirror does not publish releases; `404` for a mirror the Repository's repository has not. The release view lists each mirror's state under `outside`. |
| `POST /api/v1/projects/{name}/releases/{version}/changelog` | `project-operator` | `release.changelog` | Commits the notes at the top of the changelog file on a new branch and opens a pull request into the release's branch, never pushing to the branch itself: `{"base"}`. |
| `GET /public/releases/{name}/{version}/{asset}` | `public` | `release.asset.download` | A file of a release with no sign-in. Answers `404` unless the installation allows public downloads, the Repository asks for them, and the release is published and was made public. |
| `GET /public/releases/{name}/{version}` | `public` | — | The page of a public release with no sign-in, for the same three yeses as the file: its version, title, notes, tag, whether it is a pre-release or the latest, and each file with its size, SHA-256, download count and address. `{version}` may be `latest`, and the file by name is `/public/releases/{name}/latest/{asset}`. Anything else is `404`, including a latest release that was not made public. |
| `GET /api/v1/releases` | `signed-in` | — | Releases of every Repository the caller may see: `?project=`, `?state=`. |
| `GET /api/v1/release-matrix` | `signed-in` | — | Which release runs in which environment: for each Repository and environment the version, since when, who started it, its health and any launch in progress, and what the caller may promote. |
| `GET /api/v1/release-calendar` | `signed-in` | — | Planned, in-progress and done promotions and the freezes between `?from=` and `?to=`. |
| `GET /api/v1/insights` | `signed-in` | — | The Insights numbers over a period: `?project=` (a Repository) or `?unit=` (a Project) (neither: every Repository the caller may read), `?view=` (`team` or `mine`: the Repositories of the caller's Projects; the measures are the team's), `?application=`, `?environment=`, `?days=`, `?from=`, `?to=` (default 30 days), `?branch=`, `?bucket=` (`hour`, `day`, `week` or `month`), `?format=csv` for the series as a spreadsheet file. Counts only Repositories the caller may read; a Repository they may not read is `404`. |
| `GET /api/v1/release-report` | `signed-in` | — | What shipped and the four delivery measures over a period: `?project=`, `?from=`, `?to=` (default 90 days), `?format=html` for a self-contained page. |
| `GET /api/v1/release-installation` | `signed-in` | — | Whether this installation allows public downloads of releases. |
| `PUT /api/v1/release-installation` | `admin` | `release.installation` | Allows or forbids them: `{"public_downloads"}`. Administrators of every Repository. |
| `GET /api/v1/release-freezes` | `signed-in` | — | Freezes in force, coming, and over in the last 30 days. |
| `POST /api/v1/release-freezes` | `signed-in` | `release.freeze` | Makes a freeze: `{"project", "airfield", "from", "to", "reason"}`. Without `project` it freezes every Repository and needs the admin role everywhere; with one it needs the admin role on that Repository. |
| `POST /api/v1/release-freezes/{id}/cancel` | `signed-in` | `release.freeze.cancel` | Ends a freeze early, with the same rights as making it. |
| `GET /api/v1/projects/{name}/release-gates` | `project-viewer` | — | The checklists of the Repository, one per environment. |
| `PUT /api/v1/projects/{name}/release-gates/{airfield}` | `project-operator` | `release.gate` | Sets what a release must pass to reach an environment: `require_checks`, `require_notes`, `require_no_blocking_findings`, `soak_minutes`, `clearances`, `clearance_roles`, `previous_airfield`, `window` (`days`, `from`, `to`, `zone`). Admin on the Repository. |
| `GET /api/v1/projects/{name}/releases/{version}/checklist` | `project-viewer` | — | A release judged for an environment now: `?airfield=`. Each line passes, fails or waits, and whether an administrator may override what stops it. |
| `POST /api/v1/projects/{name}/releases/{version}/clearances` | `project-operator` | `release.clearance` | Gives clearance for an environment: `{"airfield", "comment"}`. The person who published the release may not. |
| `POST /api/v1/projects/{name}/releases/{version}/promote` | `project-operator` | `release.promote` | Promotes to an environment: `{"airfield", "override"}`. Starts the Repository's pipeline at the release's tag with the inputs `release`, `version`, `airfield`, `sha` and `digest`/`digests` it declares. `override` (a reason) is for administrators and only for lines that may be overridden. Answers `201` with the promotion and the Flight, or `409` with the checklist. |
| `POST /api/v1/projects/{name}/releases/{version}/plan` | `project-operator` | `release.plan` | Writes a promotion on the calendar: `{"airfield", "at", "note"}`. A reminder; Launchway does not start it. |
| `POST /api/v1/projects/{name}/release-returns` | `project-operator` | `release.return` | Returns an environment to base: `{"airfield", "to", "reason", "queue"}`, by the existing roll back (rollback). Answers `201` with the roll back run. |
| `GET /api/v1/release-formations` | `signed-in` | — | Release groups the caller may see. |
| `POST /api/v1/release-formations` | `signed-in` | `release.formation.create` | Makes a formation: `{"name", "note", "releases": ["project@version", ...], "order"}`, in promotion order; with `"order": "dependencies"` the [software graph](../guide/software-graph.md) puts the releases in dependency order instead (`409` with the reason when it cannot). Needs the operator role on every Repository in it. |
| `GET /api/v1/release-formations/{id}` | `signed-in` | — | A formation (by id or name) with the state of each member. A promoting formation moves on when it is read. |
| `POST /api/v1/release-formations/{id}/promote` | `signed-in` | `release.formation.promote` | Promotes it to an environment: `{"airfield", "override"}`. Nothing starts unless every member passes the checklist; then one member after another. |
| `POST /api/v1/release-formations/{id}/advance` | `signed-in` | `release.formation.advance` | Records which members launched or failed and starts the next. |

## Policies and waivers

| Route | Access | Audit | What it does |
|---|---|---|---|
| `GET /api/v1/policies` | `any-viewer` | — | The rule catalog, the policies in force with their sources and versions, and recent verdicts (`?recent=N` per policy, at most 100) of runs the caller may see. |
| `GET /api/v1/runs/{id}/policy` | `run-viewer` | — | A Flight's policy decisions, rule by rule, the waivers that could apply, and whether the caller may waive. |
| `GET /api/v1/waivers` | `signed-in` | — | Waivers of the Repositories the caller may see: `?project=`, `?active=1`, `?limit=`. |
| `POST /api/v1/projects/{name}/waivers` | `project-viewer` | `policy.waive` | Waives one rule of one policy. Answers `201` with the waiver. |
| `POST /api/v1/projects/{name}/waivers/{waiver}/revoke` | `project-viewer` | `policy.revoke_waiver` | Ends a waiver. Answers with the waiver. |

Granting and revoking also need the role `policy.waivers.allow` names (admin by default; `403` otherwise). The grant body:

```json
{"policy": "prod-evidence", "rule": "tests", "reason": "hotfix, tests run by hand", "expires_in_hours": 24, "run": "", "environment": "prod", "finding": ""}
```

`reason` and an expiry are required; instead of `expires_in_hours` you may send `expires_at` (Unix milliseconds). `run`, `environment` and `finding` narrow the waiver. The revoke body is optional: `{"reason": "..."}`. See [Policy rules](policy-rules.md).

## Configuration

Everything an administrator manages is a configuration object kept in the database, with a version
and a history: see [Configuration objects](config-objects.md) for the kinds, their settings, how
changes are checked and how a Terraform provider uses them. Reading and changing configuration
needs the admin role on every Repository, except the overview, which any signed-in person with a role
may read (the web UI names the levels from it). A change names the version it expects (`If-Match`
or `version` in the body); `412` says someone changed the object meanwhile. `X-Launchway-Manager:
terraform` (or `git`), sent with an API token, says a tool manages the object; only that
manager may change it afterwards, unless the caller sends `take_ownership: true`, which is audited. `{kind}` is one of `projects`, `libraries`,
`environments`, `runner-pools`, `role-bindings`, `policies`, `policy-sources`, `health-sources`,
`models`, `secret-stores`, `step-resources`, `units`, `installation` and `group` (the kind names are fixed, whatever the installation calls its levels; `organization` is accepted as an alias). `GET /api/v1/config` also returns the chosen `terms` (`set` and `overrides`) and the level names they give.

| Route | Access | Audit | What it does |
|---|---|---|---|
| `GET /api/v1/config` | `any-viewer` | — | The kinds, the names of the levels, the Projects, the revision this server runs with, and whether the caller is an administrator. `available` is false on a server limited to a schema before 23, which uses its file |
| `GET /api/v1/config/history` | `admin` | — | The changes of every object, newest first: who, when, the action, what changed. `kind`, `name`, `import`, `before` and `limit` narrow and page it |
| `GET /api/v1/config/export` | `admin` | — | Every object as configuration text (YAML), for backup, review or Git |
| `POST /api/v1/config/import` | `admin` | `config.import` | `{"text", "prune", "apply", "digest"}`. Without `apply`, plans the import: what would be created, changed or (with `prune`) deleted. With `apply` and the plan's `digest`, makes exactly those changes, recorded as one import |
| `GET /api/v1/config/imports` | `admin` | — | The imports so far, the first start's import of the configuration file among them |
| `POST /api/v1/config/validate` | `admin` | — | `{"changes": [...]}`: checks changes as `apply` would make them and stores nothing. The answer is `{"valid", "problems"}` and lists every problem. The wizards call it as people answer |
| `POST /api/v1/config/check/repository` | `admin` | `config.check_repository` | `{"repo", "branch"}`: reads a repository with the server's own Git credentials and keeps nothing. Internal addresses and local paths are refused (`blocked`, `blocked_host`; see Egress in the server settings). Audited and limited to a few a minute per caller. Answers `ok`, a plain `problem`, the `default_branch`, the `branches` and whether the branch has a pipeline file |
| `POST /api/v1/config/check/signin` | `admin` | `config.check_signin` | `{"issuer", "client_id", "redirect_url", "client_secret_env", "groups_claim", "admin_groups", "admin_users"}`: checks the answers against the identity provider and returns the `auth:` block for the configuration file (`snippet`). Sign-in stays in the file |
| `POST /api/v1/config/apply` | `admin` | `config.apply` | `{"changes": [{"kind", "name", "action", "unit", "spec", "version", "comment"}]}`, at most 200: all or none. `action` is `put` (the default), `delete` or `restore`; `version` -1 means the object must not exist yet |
| `GET /api/v1/config/effective/{project}` | `admin` | — | What applies to a Repository and where each part comes from: the Organization, the Group, a Project or the Repository |
| `GET /api/v1/config/{kind}` | `admin` | — | The objects of a kind; `?deleted=1` lists the deleted ones |
| `POST /api/v1/config/{kind}` | `admin` | `config.create` | `{"name", "unit", "spec", "comment"}`: creates an object; `409` if it exists |
| `GET /api/v1/config/{kind}/{obj}` | `admin` | — | One object: `spec`, `version` (also the `ETag`), `managed_by`, who created and last changed it, and `deleted` |
| `PUT /api/v1/config/{kind}/{obj}` | `admin` | `config.put` | Creates or replaces the object, declaratively: sending the same body twice changes nothing the second time (`changed` says so). `400` lists every problem the same checks as the configuration file find |
| `DELETE /api/v1/config/{kind}/{obj}` | `admin` | `config.delete` | Deletes the object; it is kept and can be restored. Refused if something still depends on it, if active runs use it (a Repository, an environment or a runner pool: the answer lists them; `{"force_in_use": true}` deletes it anyway, recorded in the object's history and the audit log) or if it would leave the configuration invalid |
| `POST /api/v1/config/{kind}/{obj}/restore` | `admin` | `config.restore` | Brings a deleted object back as it was |
| `GET /api/v1/config/{kind}/{obj}/history` | `admin` | — | The object's changes, newest first, each with the fields that changed |

## Step resources

The installation's [default CPU and memory](pipeline.md#resources) for each kind of step, and the most
any step may ask for. They are kept in the database. Anyone signed in may read them; changing them
needs an administrator, and every change is audited with the values before and after.

| Route | Access | Audit | What it does |
|---|---|---|---|
| `GET /api/v1/step-resources` | `signed-in` | — | Everything: `defaults` (each with `kind`, `cpu`, `cpu_limit`, `memory`, `memory_limit`, `updated_at`, `updated_by`), `limits` (`max_cpu`, `max_memory`, `memory_per_thread`) and `kinds`, the step kinds that have defaults. A value that is empty is not set. |
| `GET /api/v1/step-resources/limits` | `signed-in` | — | The limits alone. |
| `PUT /api/v1/step-resources/limits` | `admin` | `step_resources.set_limits` | Replaces the limits: `{"max_cpu", "max_memory", "memory_per_thread"}`. A value left out is not set. `400` for a quantity that does not read, a `memory_per_thread` under 64Mi, or a maximum below a default (lower the default first). |
| `GET /api/v1/step-resources/defaults/{kind}` | `signed-in` | — | One kind's default. `404` for a kind that has none. |
| `PUT /api/v1/step-resources/defaults/{kind}` | `admin` | `step_resources.set_default` | Replaces a kind's default: `{"cpu", "cpu_limit", "memory", "memory_limit"}`. A value left out is not set. `400` for a quantity that does not read, a limit below what is promised, or a value above the installation's limits. |

## Run limits

The installation's limits on pipelines, kept in the database: `max_run_timeout`, the longest
[`timeout`](pipeline.md#top-level-keys) a pipeline may ask for. Anyone signed in may read them; changing
them needs an administrator, and every change is audited with the values before and after. A pipeline
whose timeout is longer is refused when a Flight starts, when it is re-run or resumed (the limit may have been lowered since), and by `POST /api/v1/validate`, with the limit
in the message.

| Route | Access | Audit | What it does |
|---|---|---|---|
| `GET /api/v1/encryption` | `admin` | — | Encryption at rest: `{"encrypted", "dump_alone_cannot_reveal_secrets", "root_key_holder": {"kind", "where", "strength", "reachable"}, "keys", "columns", "secrets_sealed", "secrets_remaining", "migration": {"state", ...}, "warnings", "advice", "not_yet_encrypted", "summary"}`. Never any key material. Read-only: the root key is a bootstrap setting held outside the database, and `launchway encryption` rotates or replaces it where the key is. `409` with code `no_root_key` is what a request for something that stores secrets (a webhook with a secret) gets on a server with no root key |
| `GET /api/v1/run-limits` | `signed-in` | — | `{"max_run_timeout", "updated_at", "updated_by"}`. An empty `max_run_timeout` is not set: pipelines may ask for up to `720h`. |
| `PUT /api/v1/run-limits` | `admin` | `run_limits.set` | Replaces the limits: `{"max_run_timeout": "48h"}`; empty or left out removes the limit. `400` for a duration that does not read or is outside `1m` to `720h`. |
## Built-in artifacts (registry) {#built-in-registry}
Launchway serves an OCI registry for container images, Helm charts and other OCI artifacts. The artifacts
protocol itself is under `/v2/` (see [the artifacts guide](../guide/registry.md)); these routes manage what
is in it. A repository is `PROJECT/NAME`: the first path component is the Repository, and the Repository's roles
decide everything: viewer pulls and lists, operator pushes, admin deletes and sets policy. A repository
someone may not read is answered as one that does not exist. The artifacts is off (`404`, code `feature_off`)
when `registry.enabled` is false or the server has no artifacts store, and answers `503` (code
`needs_sign_in`) while sign-in is off: there is no anonymous artifacts.
| Route | Access | Audit | What it does |
|---|---|---|---|
| `GET /api/v1/registry` | `signed-in` | — | Whether the artifacts is on, its `address`, the `host` clients write before a repository, whether it is plain HTTP (`insecure`), the blob `store`, `limits`, the number of `repositories` the caller may see, how to log in, and `encryption`: `blobs_encrypted_by_launchway` is `false` in this release, with a note saying what protects blobs at rest. An administrator also gets `last_gc`. |
| `GET /api/v1/registry/gc` | `admin` | — | The report of the last garbage collection: `ran`, `at`, `report`. |
| `POST /api/v1/registry/gc` | `admin` | `registry.gc_run` | Collects garbage. Body `{"dry_run": true}` lists what would go (`blobs`, `bytes`, `links`, `uploads`, `strays`, the first `digests`) and removes nothing. `409` when another server is collecting. |
| `GET /api/v1/registry/policy` | `admin` | — | The installation's policy, or with `?scope=organization&name=` a Group's: `quota_bytes`, `retention`, `immutable_tags`. |
| `PUT /api/v1/registry/policy` | `admin` | `registry.policy` | Replaces it. Body `{"scope": "installation", "policy": {...}}`; an empty policy removes it. |
| `GET /api/v1/projects/{name}/registry` | `project-viewer` | — | The Repository's repositories (`images`, `tags`, `bytes`, `pushed_at`), `used_bytes` against `quota_bytes` (`-1`: none), the `policy` in force with where each part comes from, and how to push. |
| `GET /api/v1/projects/{name}/registry/images` | `project-viewer` | — | `?repository=` the images of one repository, newest first: `digest`, `tags`, `total_size`, `platforms`, `created_by` and `run_id`, `signed`, `has_sbom`, `vulnerabilities` (counts from an attached scan result), `attached` (signatures, SBOMs, scan results) and a copyable `pull` reference. |
| `GET /api/v1/projects/{name}/registry/image` | `project-viewer` | — | `?repository=&reference=` (a tag or a digest): one image as above and its `manifest`. |
| `DELETE /api/v1/projects/{name}/registry/image` | `project-operator` | `registry.image_delete` | `?repository=&reference=` deletes the image with its tags and attachments; the caller must be an admin of the Repository (an operator gets `403`). Refused with `409` for an immutable tag or an image a deployment uses. The bytes go at the next collection. |
| `DELETE /api/v1/projects/{name}/registry/tag` | `project-operator` | `registry.tag_delete` | `?repository=&tag=` deletes only the tag; Repository admin only; `409` for an immutable tag. |
| `GET /api/v1/projects/{name}/registry/policy` | `project-viewer` | — | The Repository's policy (with `?repository=` one repository's) and the `effective` values after the levels are combined. |
| `PUT /api/v1/projects/{name}/registry/policy` | `project-operator` | `registry.policy` | Replaces it; Repository admin only. A Repository admin may lower the quota but not raise it above the installation's. |
| `GET /api/v1/projects/{name}/registry/retention` | `project-viewer` | — | What the retention rules would delete now (`?repository=` for one repository): each `candidate` with its tags, size and reason. Deletes nothing. |
| `POST /api/v1/projects/{name}/registry/retention` | `project-operator` | `registry.retention_run` | Deletes them; Repository admin only. Answers what was `deleted`. |
### The artifacts protocol under `/v2/` {#the-registry-protocol-under-v2}
These endpoints speak the OCI Distribution API (version 1.1) and are not JSON-API routes: errors are the
protocol's (`{"errors": [{"code", "message"}]}`, with Launchway's `error`, `code` and `next` beside them).
Everything needs credentials: `GET /v2/` answers `401` with a `WWW-Authenticate: Bearer realm=".../v2/token"`
challenge. Clients send HTTP Basic with any user name and an API token as the password, either directly or to
`GET /v2/token` (which grants only what the caller may do, for five minutes); a pipeline's steps use a
credential made for their Flight (`lwi_...`), which pulls its own Repository's repositories and those a Repository's
policy shares with it, pushes only to its own Repository and never for a pull request or draft run, and stops
working when the Flight ends. Passwords and tokens are accepted over HTTPS, or over HTTP only on a loopback
listener or with `registry.allow_insecure_http`.
| Endpoint | Does |
|---|---|
| `GET /v2/` | version check (authenticated) |
| `GET /v2/_catalog` | the repositories the caller may pull |
| `GET /v2/{name}/tags/list?n=&last=` | tags, paginated with a `Link` header |
| `HEAD`, `GET`, `PUT`, `DELETE /v2/{name}/manifests/{reference}` | manifests by tag or digest; delete by tag removes the tag, by digest the image and its attachments |
| `HEAD`, `GET /v2/{name}/blobs/{digest}` | blobs, with `Range` reads; a blob is visible only in repositories it was pushed or mounted to |
| `POST /v2/{name}/blobs/uploads/` | start an upload; `?digest=` for a monolithic push, `?mount=&from=` for a cross-repository mount (inside one Group only) |
| `GET`, `PATCH`, `PUT`, `DELETE /v2/{name}/blobs/uploads/{id}` | status, chunk (with `Content-Range`), finish (`?digest=`), cancel; any server of a group may take any request |
| `GET /v2/{name}/referrers/{digest}?artifactType=` | manifests whose `subject` is the digest (signatures, SBOMs, attestations) as an image index |
## Policies {#standing-orders}
The same scans and best-practice checks for every repository, on by default (see [policies](../guide/repository-policies.md)). The routes serve what can run, the settings of each level, a repository's effective profile with where each value comes from, the findings the default branch has had and what people decided about them, and a Flight's security scan. A level's settings are changed by someone who administers the level (the Repository's admin at a Repository); a value weaker than a lock above is refused with `409` and the plain sentence that names the lock.
| Route | Access | Audit | What it does |
|---|---|---|---|
| `GET /api/v1/standards/profile` | `signed-in` | — | The profile: every check with what it looks for, why, its ecosystem, tool, the tool's license and image digest, default state, whether it can block, its time budget and what it needs from the network; the gate defaults and the setting keys. |
| `GET /api/v1/standards/settings` | `signed-in` | — | The settings one level has: `?level=` (`installation`, `organization`, `unit` or `project`: an Organization, a Group, a Project or a Repository) and `&scope=NAME`, with `version` (0 when none are stored). |
| `PUT /api/v1/standards/settings` | `signed-in` | `standards.settings_set` | Replaces one level's settings (`level`, `scope`, `settings`, and `version` as read: a different version is `409`). `400` with the plain problems for an invalid value; `409` for a value weaker than a lock above. Switching policies off needs a reason and is recorded as such. |
| `GET /api/v1/standards/coverage` | `signed-in` | — | For the Repositories of a level that the caller may read: whether policies are off, each check's state and whether it runs, open findings by severity. |
| `GET /api/v1/projects/{name}/standards` | `project-viewer` | — | The effective profile of a Repository at its default branch: each check, the gate, license lists, exemptions, where every value comes from and what a lock holds, notices, what was detected, and the repository's own file with its problems. |
| `GET /api/v1/projects/{name}/standards/file` | `project-viewer` | — | The repository's `.launchway/standards.yaml` as it is, its problems, and the file the Repository's own settings would make. |
| `GET /api/v1/projects/{name}/findings` | `project-viewer` | — | The findings the default branch has had: `?status=` open, fixed, accepted or all, `severity`, `check`, `q`, `sort=oldest`, `limit`, `offset`; with totals by severity and check. |
| `GET /api/v1/projects/{name}/findings/history` | `project-viewer` | — | Open findings by day, the mean days to fix, the oldest open finding. |
| `GET /api/v1/projects/{name}/findings/export` | `project-viewer` | — | The findings as `?format=` json, csv or sarif (`status` as above). SARIF carries the fingerprint as a partial fingerprint. |
| `GET /api/v1/projects/{name}/findings/{fingerprint}` | `project-viewer` | — | One finding with its decision. |
| `POST /api/v1/projects/{name}/findings/accept-path` | `project-operator` | `finding.accept_path` | The same decision for every open finding in a place, for "these are test vectors, not secrets": `path` (a glob of repository paths, `**` crosses folders; `docs/**` or `docs/assertion_vectors.json`), optionally `check` (such as `secrets`), and `status`, `reason` and `expires` as for one finding. Each finding gets its own decision with the same reason, person and end date, so each can be ended on its own. Answers `{"decided", "path", "status", "expires"}`; `404` when no open finding is in the path, so a misspelt path is never taken for success; `400` for a path outside the repository. |
| `POST /api/v1/projects/{name}/findings/{fingerprint}/accept` | `project-operator` | `finding.accept` | Accepts a risk or marks a false positive: `reason` (at least 10 characters), `expires` (`YYYY-MM-DD`, at most 365 days away), `status` (`accepted-risk` or `false-positive`). Audited with the reason. |
| `POST /api/v1/projects/{name}/findings/{fingerprint}/reopen` | `project-operator` | `finding.reopen` | Ends the decision in force, so the finding counts again. |
| `GET /api/v1/runs/{id}/inspection` | `run-viewer` | — | A Flight's security scan: the verdict and its sentence, the profile in force when the run was made, each check and whether it ran, and the findings with their standing (new, existing, accepted, false positive), filtered by `standing`, `check`, `severity`. |

## Custom steps in a Flight {#custom-steps-in-a-sortie}

A step of a Flight that came from a [custom step](step-manifest.md) has two more fields in `GET /api/v1/runs/{id}`:
`custom` (`name`, `library` (what the pipeline calls it; `self` for the repository's own), `repo` (the server's name for the library), `commit`, `contract`, `digest` of the manifest, `network`,
`write`, `secrets`, and `input_types` and `output_types`), which is what the Flight was made with and what the step
may do, and `notes`, the summary (Markdown) and the annotations (`level`, `file`, `line`, `text`) the step wrote in its
latest attempt. Its findings and test results are in the Flight's findings and tests as if a scanner or test tool
had reported them. Pipelines that use custom steps need schema 63.

## Build caches

A step's `cache:` key (see [the pipeline reference](pipeline.md#cache)) keeps directories between runs.
Runners look entries up, send them in chunks and restore them under a lease, with the routes in the
Runner API below. The request never says which scope an entry is in: the server works the scope out
from the run the lease belongs to (`default` for the default branch, `ref:<ref>` for another branch or
tag, `pull:<n>` for a pull request), so a runner cannot read or write an entry its Flight's scopes do not
reach. People and agents see a Repository's entries with the rights they have on the Repository and delete them
as an operator; the policy (whether caches are kept, and how much) is an administrator's, in the
database, as the installation's default with an override for a Repository.

| Route | Access | Audit | What it does |
|---|---|---|---|
| `GET /api/v1/projects/{name}/caches` | `project-viewer` | — | The Repository's entries, most recently used first: `id`, `name`, `key`, `scope`, `platform`, `bytes`, `files`, `status` (`kept` or `uploading`), `created_at`, `last_used_at`, `hits`, `pipeline`, `generation`, `sensitive`, and `run_id` and `run_number` of the Flight that wrote it; `totals` (`entries`, `bytes`, `quota_bytes`, `max_entry_bytes`, `idle_days`) and the `policy` that applies. |
| `DELETE /api/v1/projects/{name}/caches/{id}` | `project-operator` | `cache.delete` | Ends one entry; the next Flight that wanted it starts without it. Answers `{"ended", "bytes"}`; `404` for an entry that does not exist or is another Repository's. |
| `DELETE /api/v1/projects/{name}/caches` | `project-operator` | `cache.delete` | Ends every entry of the cache named by `?name=pip`, in every scope, key and platform. `404` if there is none. |
| `GET /api/v1/cache-policy` | `signed-in` | — | The installation's policy: `enabled`, `max_project_gib`, `max_entry_gib`, `idle_days`, `max_age_days`, and `source` (`default` until an administrator sets one). |
| `PUT /api/v1/cache-policy` | `admin` | `cache_policy.set` | Changes the installation's policy; a field left out keeps its value. `400` for a value out of range (an entry limit above the Repository's quota, idle days outside 1 to 3650). Audited with the policy before and after. |
| `GET /api/v1/projects/{name}/cache-policy` | `project-viewer` | — | The policy that applies to the Repository, with `source` `project` (its own override), `installation` or `default`. |
| `PUT /api/v1/projects/{name}/cache-policy` | `admin` | `cache_policy.set_project` | Overrides the policy for one Repository; a field left out keeps the value that applies to it now. |
| `DELETE /api/v1/projects/{name}/cache-policy` | `admin` | `cache_policy.clear_project` | Removes the override: the installation's policy applies again. |

## Variables

A variable is a name with a type, a value, an optional environment and an optional lock, set at a level: `installation`, `organization`, `unit` or `project`. A level and its scope (the Project's or the Repository's name) are given as `?level=&scope=` or in the body. The rule, the same sentence everywhere: **The nearest setting wins: what is given when a Flight starts, then the pipeline file's own `with:`, then the Repository, the Project, the Group, the Organization, then the template's own default; at the same level a variable set for the environment being deployed to beats the general one; and a lock set at a level beats everything below it.** Lists replace, never merge. Variables and locks never cross Groups. See the [guide](../guide/variables.md).

| Route | Who | Audit action | What it does |
|---|---|---|---|
| `GET /api/v1/variables` | `signed-in` | — | The variables at a level (`?level=&scope=&environment=&names=`) with what each inherits from above and whether this level may override it. `400` without a level; `404` for a Repository the caller cannot see |
| `PUT /api/v1/variables/{name}` | `signed-in` | `variable.set` | Sets a variable: `{level, scope, environment, type, of, value, description}`. Types: `string`, `number`, `boolean`, `list`, `map`, `secret` (a reference `{store, key, field}`, never text) and `connection` (a name, with `of`). A name keeps one type everywhere. Who: an operator of the Repository, or an admin of the Project's Repositories, or of every Repository for the Group and the installation. `409` when a lock above forbids it, naming the level and who can change it |
| `DELETE /api/v1/variables/{name}` | `signed-in` | `variable.delete` | Deletes a variable at a level (`?level=&scope=&environment=`); what it overrode applies again |
| `PUT /api/v1/variables/{name}/lock` | `signed-in` | `variable.lock` | Locks it: `{level, scope, environment, reason}`; a reason is required. Needs an admin at that level (of the Repository, at a Repository). Answers the variable and the nearer settings now ignored |
| `DELETE /api/v1/variables/{name}/lock` | `signed-in` | `variable.unlock` | Removes the lock |
| `GET /api/v1/projects/{name}/variables` | `project-viewer` | — | Every variable in effect for a Repository, optionally `?environment=`, each with its whole chain: the winning value, its level, each overridden value in order, the lock and why |
| `GET /api/v1/runs/{id}/variables` | `run-viewer` | — | The variables the Flight used, as recorded when it was created; a re-run shows the original's |

## Switches (feature toggles) {#feature-toggles}

A toggle is a value an application reads at run time, so that a feature can be turned on, off or rolled out to a share of users without a deployment. It belongs to a Repository, or is shared from a Project, the Group or the installation (the levels variables have). Each environment has its own state; safeguards (a reason, an approval in a protected environment) are on by default. See the [guide](../guide/feature-toggles.md). People and agents use the routes of the first table; applications use the SDK routes of the second, with an SDK key and nothing else.

| Route | Who | Audit action | What it does |
|---|---|---|---|
| `GET /api/v1/projects/{name}/toggles` | `project-viewer` | — | The Repository's toggles with their state in each environment (`environments`), stale mentions and changes waiting (`waiting`). A toggle defined at a level above the Repository shows with `inherited: true`. |
| `POST /api/v1/projects/{name}/toggles` | `project-operator` | `toggle.create` | Makes a toggle: `{key, type, kind, default, safe_value, description, owner, expires, client_visible, tags, level, scope, reason}`. Types `boolean`, `string`, `number`, `json`. It starts off in every environment. At a level above the Repository it needs an administrator of that level. `409` if the key exists, or is locked above. |
| `GET /api/v1/projects/{name}/toggles/{key}` | `project-viewer` | — | One toggle: its definition, each environment's state and rules, lock, stale mentions, when it was last evaluated. |
| `PATCH /api/v1/projects/{name}/toggles/{key}` | `project-operator` | `toggle.update` | Changes the definition (`description`, `owner`, `kind`, `expires`, `tags`, `default`, `safe_value`, `client_visible`); never the type or the key. `400` for a client-visible toggle that needs one that is not. |
| `DELETE /api/v1/projects/{name}/toggles/{key}` | `project-operator` | `toggle.delete` | Removes the toggle with its states; `?reason=` is required. The removal is kept in the history and can be reverted. |
| `PUT /api/v1/projects/{name}/toggles/{key}/lock` | `project-operator` | `toggle.lock` | Locks a toggle shared from a level above its Repositories: `{reason}`. Needs an administrator of that level. |
| `DELETE /api/v1/projects/{name}/toggles/{key}/lock` | `project-operator` | `toggle.unlock` | Removes the lock. |
| `PUT /api/v1/projects/{name}/toggles/{key}/environments/{env}` | `project-operator` | `toggle.set` | Sets what the toggle does in an environment: `{state: {on, off_value, prerequisites, rules, fallthrough}, reason, at}`. Needs the operator role in the environment. `400` without a reason when the safeguard asks for one; `202` with `waiting: true` when it needs approval first; with `at` (RFC 3339) `202` with the scheduled change. |
| `GET /api/v1/projects/{name}/toggles/{key}/history` | `project-viewer` | — | Every change to the toggle, newest first (`?environment=&limit=`): who, when, why, how, before and after, approvals, and what it reverted. |
| `GET /api/v1/projects/{name}/toggles/{key}/usage` | `project-viewer` | — | Evaluation counts per environment, per value, for the last `?days=`, and when it was last evaluated. Counts only, never who. |
| `POST /api/v1/projects/{name}/toggles/{key}/evaluate` | `project-viewer` | `toggle.evaluate` | Tries `{context, environment}` against the toggle as it is now in each environment; nothing is counted or stored. The audit entry never holds the context. |
| `GET /api/v1/projects/{name}/toggle-changes` | `project-viewer` | — | Changes that wait for approval. |
| `POST /api/v1/projects/{name}/toggle-changes/{id}/revert` | `project-operator` | `toggle.revert` | Goes back over a change: `{reason}` is required. A retreat: never held for approval. Says how many later changes it also undid (`also_undone`). `409` if already reverted. |
| `POST /api/v1/projects/{name}/toggle-changes/{id}/approve` | `project-operator` | `toggle.approve` | Approves a waiting change: `{comment}`. Needs the operator role in its environment, and not to be the person who asked (unless `approvals.allow_self`); if the environment names reviewers, one of them. With enough approvals the change is made. |
| `POST /api/v1/projects/{name}/toggle-changes/{id}/reject` | `project-operator` | `toggle.reject` | Turns a waiting change down. |
| `POST /api/v1/projects/{name}/toggle-changes/{id}/withdraw` | `project-operator` | `toggle.withdraw` | Takes back a change you asked for. |
| `GET /api/v1/projects/{name}/toggle-timeline` | `project-viewer` | — | The toggle changes of an environment (`?environment=` required; `?since=` Unix ms), newest first, for the environment's page beside its deployments. |
| `POST /api/v1/projects/{name}/toggle-revert-since` | `project-operator` | `toggle.revert_since` | Reverts every toggle change made in an environment since a time: `{environment, since, reason, dry_run}`. What a roll back page offers. |
| `GET /api/v1/projects/{name}/toggle-schedules` | `project-viewer` | — | Scheduled changes (`?toggle=`, `?all=true` for those that ran too). |
| `DELETE /api/v1/projects/{name}/toggle-schedules/{id}` | `project-operator` | `toggle.schedule_cancel` | Cancels a scheduled change that has not run. |
| `GET /api/v1/projects/{name}/toggle-segments` | `project-viewer` | — | The segments the Repository sees. |
| `PUT /api/v1/projects/{name}/toggle-segments/{segment}` | `project-operator` | `toggle.segment_set` | Makes or replaces a segment: `{included, excluded, rules: [{clauses}], description, reason}`. |
| `DELETE /api/v1/projects/{name}/toggle-segments/{segment}` | `project-operator` | `toggle.segment_delete` | Removes a segment (`?reason=` required); `409` while a rule names it. |
| `GET /api/v1/projects/{name}/toggle-safeguards` | `project-viewer` | — | The safeguards in each environment and which level set each. |
| `PUT /api/v1/projects/{name}/toggle-safeguards` | `project-operator` | `toggle.safeguards_set` | Sets safeguards at the Repository (or `level`/`scope`): `{environment, require_reason, require_approval, approvals, watch_minutes, locked, reason}`. Needs the admin role on the Repository (the level's admin above it). Turning one down needs a `reason`; `409` for one a level above locked. |
| `GET /api/v1/projects/{name}/toggle-keys` | `project-operator` | — | The SDK keys of the Repository (`?environment=`): kind, prefix, expiry, last use. Never a secret. |
| `POST /api/v1/projects/{name}/toggle-keys` | `project-operator` | `toggle.key_create` | Makes an SDK key: `{environment, kind (server or client), name, origins}`. Needs the admin role. The key's text is in `key`, shown once. |
| `POST /api/v1/projects/{name}/toggle-keys/{id}/rotate` | `project-operator` | `toggle.key_rotate` | Makes a new key like the old one: `{overlap_hours}`; the old one works until then (default 24 h). Needs the admin role. |
| `DELETE /api/v1/projects/{name}/toggle-keys/{id}` | `project-operator` | `toggle.key_revoke` | Ends a key at once. Needs the admin role. |
| `GET /api/v1/projects/{name}/applications/{service}/config` | `project-viewer` | — | An application's settings (type, mode, rules, safe value) and, with `?environment=` (and `?zone=`), each one's value there with the rule that decided it; changes waiting for approval. |
| `PUT /api/v1/projects/{name}/applications/{service}/config/settings/{setting}` | `project-operator` | `config.define` | Makes or changes a setting: `{type (string, number, bool, json, duration, secret), mode (static or live), description, rules, safe, reason}`. A secret holds a reference, never the secret. |
| `DELETE /api/v1/projects/{name}/applications/{service}/config/settings/{setting}` | `project-operator` | `config.undefine` | Removes a setting and its values (`?reason=` required); refused while a protected environment has a value. |
| `PUT /api/v1/projects/{name}/applications/{service}/config/values/{setting}` | `project-operator` | `config.set` | Sets a value, or removes it (`unset`): `{environment, zone, owner (application or repository), value, unset, reason}`. Checked against the rules. `202` and `waiting` when a protected environment holds an advance for approval. |
| `POST /api/v1/projects/{name}/applications/{service}/config/retreat/{setting}` | `project-operator` | `config.retreat` | Takes a value back to its safe value, or the one before its last change: `{environment, zone, reason}`. Never held for approval; always recorded. |
| `GET /api/v1/projects/{name}/applications/{service}/config/explain/{setting}` | `project-viewer` | — | Why a setting has its value in `?environment=` (and `?zone=`): the winning layer, the ones it shadowed, and the rule in one sentence. |
| `GET /api/v1/projects/{name}/applications/{service}/config/compare` | `project-viewer` | — | What differs between `?from=` and `?to=` environments. |
| `GET /api/v1/projects/{name}/applications/{service}/config/history` | `project-viewer` | — | Changes, newest first (`?setting=`, `?environment=`, `?limit=`): who, why, how, before and after, retreat, change record. |
| `POST /api/v1/projects/{name}/applications/{service}/config/import` | `project-operator` | `config.import` | `{environment, zone, format (env or configmap), text, apply, live, reason}` plans an import, or with `apply` makes it. Names that look like secrets are never imported as values. |
| `GET /api/v1/projects/{name}/applications/{service}/config/render` | `project-viewer` | — | The static settings as a file: `?environment=`, `?zone=`, `?format=` (env, properties, json, yaml); `{format, hash, body, step}` with a step template; `?raw=1` gives only the file. |
| `GET /api/v1/projects/{name}/applications/{service}/config/delivery` | `project-viewer` | — | Where the static settings are delivered, the state of each delivery, whether it is behind, and the drift the runner found. |
| `PUT /api/v1/projects/{name}/applications/{service}/config/delivery` | `project-operator` | `config.delivery_set` | Says how an environment receives them: `{environment, zone, spec: {runtime, kubernetes, host, serverless}}`. |
| `GET /api/v1/projects/{name}/applications/{service}/config/keys` | `project-operator` | — | The application keys (`?environment=`): name, prefix, expiry, last use. Never a secret. |
| `POST /api/v1/projects/{name}/applications/{service}/config/keys` | `project-operator` | `config.key_create` | Makes a key for OFREP and flagd: `{environment, name, kind (server, the default, or client)}`. A server key is refused a request with an `Origin` header; a client key sees only client-visible toggles. The key's text is in `key`, shown once; only its hash is kept. |
| `POST /api/v1/projects/{name}/applications/{service}/config/keys/{id}/rotate` | `project-operator` | `config.key_rotate` | Makes a new key like the old one: `{overlap_hours}`; the old one works until then (default 24 h). |
| `DELETE /api/v1/projects/{name}/applications/{service}/config/keys/{id}` | `project-operator` | `config.key_revoke` | Ends a key at once. |
| `GET /api/v1/projects/{name}/config-changes` | `project-viewer` | — | The configuration changes of the Repository that wait for approval. |
| `POST /api/v1/projects/{name}/config-changes/{id}/approve` | `project-operator` | `config.approve` | Approves a waiting change (not by the person who asked, with the operator role in that environment); with enough approvals it is made. |
| `POST /api/v1/projects/{name}/config-changes/{id}/reject` | `project-operator` | `config.reject` | Turns a waiting change down: `{comment}`. |
| `POST /api/v1/projects/{name}/config-changes/{id}/withdraw` | `project-operator` | `config.withdraw` | Takes back a change you asked for that still waits. |
| `POST /api/v1/projects/{name}/config-changes/{id}/revert` | `project-operator` | `config.revert` | Goes back over an applied change: `{comment}` is the reason. A retreat: never held. |
| `GET /api/v1/projects/{name}/toggle-file` | `project-viewer` | — | The Repository's own toggles and segments as a YAML file (`file`), conventionally `.launchway/toggles.yaml`. |
| `POST /api/v1/projects/{name}/toggle-plan` | `project-viewer` | `toggle.plan` | How a file differs from the live state: `{file}`. `drift` lists `add`, `change` and `only_live`. Changes nothing. |
| `POST /api/v1/projects/{name}/toggle-apply` | `project-operator` | `toggle.apply` | Makes the live state match the file: `{file, reason, origin}`. Each change goes through the safeguards; those that need approval wait (`waiting`). Never removes what the file leaves out. |

The routes for applications, which prove themselves with an SDK key (`Authorization: Bearer lwt_srv_...` or `lwt_cli_...`) and record nothing in the audit log (a context is never logged):

| Route | Who | Audit action | What it does |
|---|---|---|---|
| `GET /api/sdk/v1/ruleset` | `public` | — | With a server key: the environment's ruleset, with `ETag`; `304` for a matching `If-None-Match`. `401` for a key that is missing, unknown, revoked or expired, without saying which; `403` for a client key. Rate limited per key. See the [protocol](toggles-protocol.md). |
| `GET /api/sdk/v1/stream` | `public` | — | With a server key: server-sent events. `event: ruleset`, `id` the ETag, `data` the ruleset, on connection (unless `Last-Event-ID` is current) and whenever it changes; `: ping` comments in between. |
| `POST /api/sdk/v1/evaluate` | `public` | — | With a client or server key: `{context, toggles}` answers `{values: {key: {value, reason}}}`. A client key gets client-visible toggles only, never a rule, and only from the websites it names. |
| `OPTIONS /api/sdk/v1/evaluate` | `public` | — | The preflight of a browser's request; carries no key. |
| `POST /api/sdk/v1/telemetry` | `public` | — | With a server key: `{counts: [{toggle, value, reason, count}]}`, aggregated evaluation counts. No context. |
| `GET /ofrep/v1/configuration` | `public` | — | What the OpenFeature Remote Evaluation Protocol server supports. |
| `POST /ofrep/v1/evaluate/flags/{key}` | `public` | — | OFREP: one flag for `{context}` (`targetingKey` and attributes); `{key, value, reason, variant, metadata}`, or `404` `FLAG_NOT_FOUND`, `400` `TARGETING_KEY_MISSING`, `INVALID_CONTEXT` or `PARSE_ERROR`. A live setting is the flag `config.<name>`. Key: `Authorization: Bearer lwc_...` (an application key) or a toggle SDK key. |
| `POST /ofrep/v1/evaluate/flags` | `public` | — | OFREP: every flag the key may see, in key order, with `ETag`; `304` for a matching `If-None-Match`. |
| `OPTIONS /ofrep/v1/evaluate/flags` | `public` | — | The preflight of a browser's request; carries no key. |
| `OPTIONS /ofrep/v1/evaluate/flags/{key}` | `public` | — | The preflight of a browser's request; carries no key. |
| `GET /flagd/v1/flags` | `public` | — | The flags as flagd's flag definitions (`?zone=`), with `ETag`; for flagd's HTTP sync source and providers that read a flagd file. Same keys as OFREP. |

## Repositories (Git hosting)

Only with the Organization setting `forge.hosting` on (Configuration, Organization settings; a change applies when each server next restarts); otherwise every route answers `404` with `{"error": "feature_off: ...", "code": "feature_off"}` and the repositories are kept. A repository is `<owner>/<name>`; a bindings' Repository patterns match that path (`jkhunter/*`).

| Route | Access | Audit | What it does |
|---|---|---|---|
| `GET /api/v1/repositories` | `signed-in` | — | The repositories the caller may read: `{"items": [...]}`, each with `id`, `path`, `home`, `name`, `default_branch`, `visibility`, `archived` and `clone.https`. |
| `POST /api/v1/repositories` | `admin` | `repository.create` | Creates one: `{"owner", "name", "default_branch", "visibility"}`. The owner defaults to `forge.default_owner`, the branch to `main`, the visibility to `private`. `400` for a name that is not a plain name (traversal, `.git`, control characters, reserved words, more than 100 characters), `409` for a name in use or an owner at its limit, `429` when repositories are made too fast. |
| `GET /api/v1/repositories/{owner}/{name}` | `repo-viewer` | — | One repository. |
| `PATCH /api/v1/repositories/{owner}/{name}` | `repo-admin` | `repository.update` | Changes `visibility`, `default_branch`, `archived`, or renames with `owner` and `name`. The old address keeps working until another repository takes it: Git over HTTPS and SSH is served from where the repository is now and says so, the API and web pages answer `308` with the new address (only to someone who may read it there). Moving it to another owner needs the admin role on the new address too. Tokens, deploy keys, webhooks, mirrors, merge rules and Repositories follow it. |
| `DELETE /api/v1/repositories/{owner}/{name}` | `repo-admin` | `repository.delete` | Moves the repository to the trash: it is no longer served or listed, its data is kept, and its name can be used again. |


### Mirrors (Git hosting)

A **pull mirror** keeps a hosted repository an exact copy of an address on another server: every branch, tag and note, deletions followed, on a schedule and on demand. While it is a mirror the repository takes no pushes (`403`). A **push mirror** copies every accepted update of a hosted repository to an address elsewhere. Addresses are `https` or `http`; an internal address (loopback, private, link-local, cloud metadata) is refused with `400` unless the server's `forge.mirror_allow` lists it. A credential is a reference, `{"credential": {"env": "NAME"}}` (an environment variable of the server) or `{"credential": {"file": "/path"}}`, never a value, and is never stored in the repository's record, shown or logged; `username` goes with it (the token is sent as the password). Only with `forge.hosting` on.

A push mirror runs after every accepted update of the repository (a push, a pull mirror's sync, stopping mirroring), asynchronously, and again on its schedule; it pushes every branch, tag and note with force and prune, so the other side is an exact copy, and it never prunes the other side from a repository that has no refs at all. A failed run is retried after a minute, doubling up to an hour, and a push during the backoff does not cut it short. Each remote has its own status. A mirror that has waited more than 15 minutes (a pull mirror: more than two intervals and 15 minutes, or three failures in a row) is `behind`: that is shown here, logged at warning level, and recorded as a `mirror.behind` event in the connection's event log (`mirror.recovered` when it catches up). A repository may have up to 10 push mirrors.

A mirror is shown as `id`, `repository`, `direction`, `url`, `credential` (where it is read from), `interval_seconds`, `enabled`, `prune`, `state` (`pending`, `ok` or `error`), `running`, `last_attempt`, `last_success`, `last_error` (credentials removed), `failures`, `next_run`, `refs`, `lag_seconds` and `behind`.

| Route | Access | Audit | What it does |
|---|---|---|---|
| `GET /api/v1/mirrors` | `signed-in` | — | Every mirror of the repositories the caller may read; `?behind=true` lists only those that have fallen behind. |
| `GET /api/v1/repositories/{owner}/{name}/mirrors` | `repo-viewer` | — | The repository's mirrors with their status. |
| `POST /api/v1/repositories/{owner}/{name}/mirrors` | `repo-admin` | `mirror.create` | Sets a mirror up: `{"direction": "pull" (default), "url", "username", "credential", "interval_seconds" (at least 60; default 3600 for pull), "prune" (default true), "enabled", and for a push mirror `publish_releases` (default false) and `outside_api`}`. For a pull mirror the repository must have no branches or tags of its own (`400`: mirroring would replace them); posting again changes the existing pull mirror. The first sync starts at once. `409` when the repository already has that mirror. |
| `PATCH /api/v1/repositories/{owner}/{name}/mirrors/{id}` | `repo-admin` | `mirror.update` | Pauses or resumes (`enabled`), changes `interval_seconds` or `prune`; on a push mirror `publish_releases` (default off) and `outside_api` (the outside Git host's API address, for a self-hosted host) say whether published releases are also made on the outside host. |
| `DELETE /api/v1/repositories/{owner}/{name}/mirrors/{id}` | `repo-admin` | `mirror.delete` | Removes a push mirror. A pull mirror is ended with `stop-mirroring` (`400`). |
| `POST /api/v1/repositories/{owner}/{name}/mirrors/{id}/sync` | `repo-operator` | `mirror.sync` | Runs the mirror now and answers with its status. `409` when it is already running; `502` with `{"error", "mirror"}` when the Flight failed (the mirror's `last_error` says why). A pull mirror whose source suddenly lists no branches or tags refuses to delete everything. |
| `POST /api/v1/repositories/{owner}/{name}/stop-mirroring` | `repo-admin` | `mirror.promote` | Makes the repository the primary: the pull mirror is deleted and pushes are accepted. `{"final_sync": true}` runs the mirror once more first, and changes nothing if that fails. `409` when it is not a mirror. |

### Importing repositories (Git hosting)

Getting existing repositories into Launchway, safely, before anything is switched over. A **connection** names the server they are on: its `kind` (`gitea` or `forgejo`, whose REST API lists the repositories; or `plain`, a list of addresses you give), its `base_url` and a credential reference (`{"env": "NAME"}` or `{"file": "/path"}`, never a value). An **import** makes each repository here with the same owner, name and visibility, copies every branch, tag and note, checks the copy ref by ref, and by default leaves it a pull mirror (the staged move). It can be run again: a repository already made as a mirror of the same address is resumed, one that exists in any other state is left alone, so an import never overwrites a repository that has content of its own. The connection's credential is sent only to the connection's own host; an internal address is refused unless `forge.mirror_allow` lists it (the refusal says so). All of these need the admin role on every Repository, and a server with `forge.hosting` off answers `404 feature_off`.

| Route | Access | Audit | What it does |
|---|---|---|---|
| `GET /api/v1/connections` | `admin` | — | The connections to import from: `name`, `kind`, `base_url`, `credential` (where it is read from) and `enabled`. |
| `POST /api/v1/connections` | `admin` | `connection.create` | `{"name", "kind", "base_url", "credential"}`. `400` for another kind, an address that is internal and not allowed, or a credential that is a value. |
| `POST /api/v1/connections/token` | `admin` | `connection.create` | `{"name", "kind", "base_url", "token"}`. The setup guide's way to give the token of another Git server once: it is kept sealed under the root key (a meta row, covered by the encryption artifacts), the connection refers to it as `sealed:NAME`, and removing the connection removes it; it is never returned or audited. `409` (`unavailable`) when this server has no root key: create one, or give an environment variable instead. Otherwise as `POST /api/v1/connections`. |
| `GET /api/v1/outside-host-matrix` | `signed-in` | — | What each outside Git host kind can do, generated from the providers' own declarations (the page [What each outside host can do](../guide/outside-host-matrix.md) is generated from the same data): `features` (key and title, in a fixed order) and `kinds` (`kind`, `label`, `capabilities` by feature with `support` native, emulated or none plus `reason` and `workaround`, and `additions`). Open to any signed-in user because it holds no connection or secret. |
| `GET /api/v1/outside-hosts` | `admin` | — | The connections to outside Git hosts: `name`, `kind`, `base_url`, `credential` (where it is read from, never the token), `webhook_secret` (likewise), `owners`, `enabled` and `capabilities` (what the host can and cannot do, each with the reason and what to do instead). `404` `feature_off` when the server has none. |
| `POST /api/v1/outside-hosts` | `admin` | `outside_host.create` | `{"name", "kind": "github", "base_url", "upload_url", "credential", "webhook_secret", "owners"}`. A credential is a reference (`env`, `file` or `sealed:NAME`), never the token. `400` for another kind, an internal address that is not allowed, a credential that does not resolve or a value where a reference belongs. |
| `DELETE /api/v1/outside-hosts/{name}` | `admin` | `outside_host.delete` | Removes a connection; `400` while a Repository still keeps its code on it. |
| `POST /api/v1/outside-hosts/{name}/test` | `admin` | `outside_host.test` | Reads only. The account the credential is, the token's expiry when the host says it, and for each feature the permission it needs and whether the token has it (`checks`). `502` with the host's words when it refuses. |
| `GET /api/v1/outside-hosts/{name}/repositories` | `admin` | — | The repositories the credential reaches, narrowed to the allowed owners. `?q=` filters by path, `?cursor=` is the `next` of the last page. |
| `GET /api/v1/outside-hosts/{name}/webhooks` | `admin` | — | The webhooks Launchway made on the connection's repositories: `state` (`active`, `waiting`, `polling`, `orphan`), `mode` (`webhook` or `polling`), `reason` when polled, `events`, and the times it was made, first proved and last re-keyed. Never a secret. |
| `POST /api/v1/outside-hosts/{name}/webhook` | `public` | — | The host's webhook. Verified with the connection's webhook secret (HMAC-SHA256 of the body, compared in constant time); a delivery ID seen before is answered `202` and ignored; an unknown connection, no secret and a wrong signature all answer `404`. A push, tag push or pull request event makes the Repositories attached to that repository poll at once; a pull request from a fork runs under the restricted pull-request rule. Failed calls count against the caller's address, and each connection accepts at most 300 calls a minute (verified or not); the rest answer `429` with `Retry-After`. |
| `GET /api/v1/projects/{name}/outside` | `project-viewer` | — | The outside repository of a Repository (`connection`, `repository`, `report_statuses`, `report_comment`) and `unsupported`: what its host cannot do, with `reason` and `workaround`. `404` when the Repository is not attached. |
| `PUT /api/v1/projects/{name}/outside` | `admin` | `project.outside_attach` | `{"connection", "repository", "report_statuses", "report_comment"}`: attach a Repository to a repository on a connection (it must be visible to the credential and its owner allowed), and set its two report switches; a nil field is left as it is. |
| `POST /api/v1/projects/{name}/outside/webhook` | `admin` | `project.outside_webhook` | `{"rekey"}`: make the Repository's webhook on its outside host again, or with `rekey` change its secret now. Answers the webhook's status. |
| `DELETE /api/v1/projects/{name}/outside` | `admin` | `project.outside_detach` | Detaches the Repository; its Git address stays. |
| `DELETE /api/v1/connections/{name}` | `admin` | `connection.delete` | Removes a connection that no repository uses; Launchway's own is refused. |
| `POST /api/v1/imports` | `admin` | `repository.import` | `{"connection", "urls", "owner", "repository", "target_owner", "mirror" (default true), "interval_seconds", "username", "dry_run", "wait"}`. `owner` limits the listing to one user or Group of the source, `repository` (`owner/name`) to one; without them it brings in everything the credential can see. `dry_run` lists what would be created and changes nothing. `wait` copies and checks each repository before answering; without it the repositories are made and their mirrors left to run in the background. `mirror: false` makes each an ordinary repository once copied and checked (needs `wait`). Answers `{"dry_run", "items", "summary"}`; each item has `source`, `repository`, `url`, `visibility`, `action` (`create`, `resume`, `skip`), `state` (`planned`, `queued`, `verified`, `skipped`, `failed`), `reason`, `error` (credentials removed), `source_refs`, `hosted_refs`, `verified`, `differences` and `mirror_id`. One repository failing does not stop the others. |
| `POST /api/v1/imports/verify` | `admin` | `repository.verify` | `{"connection", "urls", "owner", "repository", "target_owner"}`. Proves, or fails to prove, that every repository of the source exists here with exactly the branches, tags and notes at exactly the commits the source has: `{"equal", "items", "summary"}`, each item `equal`, `different` (with the refs that differ), `missing` or `error`. It reads only. |

### The first-run guide

The browser's walk-through after the first administrator. It asks the server what can be done now (each step lists its `actions`, each `available` or not with a plain `reason`), so nothing is offered that cannot work. All need the admin role.

| Route | Access | Audit | What it does |
|---|---|---|---|
| `GET /api/v1/setup-guide` | `admin` | — | The steps of the guide (`sign-in`, `encryption`, `runner`, `git-hosting`, `import`, `pipeline`), each with `state` (`done`, `todo`, `unavailable`), a `summary` and its `actions`; and the plain security `checklist`. |
| `POST /api/v1/signin/test` | `admin` | `signin.test_begin` | The sign-in answers of a provider (`issuer`, `client_id`, `client_secret_env`, optional claims). Answers the address to open in a second window. Changes nothing about how people sign in. `400` lists what is wrong with the answers, `409` when the secret's environment variable is not set on this server. |
| `GET /api/v1/signin/test` | `admin` | — | How the last test ended: `tested`, `ok`, `at` and a `detail` naming who the provider said signed in. |
| `GET /auth/signin-test` | `public` | — | Where the provider sends the second window back. It checks the test this browser started, shows a page saying whether it worked, and records the result in the audit log as `signin.test_result`. |
| `GET /api/v1/encryption/root-key-copy` | `admin` | — | Whether a recovery copy of the root key was taken (`taken`, `taken_at`) and whether this person can take one now (`can_take`, and the `reason` if not). Never the key. |
| `POST /api/v1/encryption/root-key-copy` | `admin` | `encryption.root_key_copy` | `{"current_password", "code", "passphrase", "passphrase_again"}`. Re-checks the password and second factor, then answers the root key wrapped with the passphrase (scrypt, AES-256-GCM) as a file. `409` when no root key is configured or the account cannot prove itself; `422` for a passphrase under 12 characters or two that differ. Only the fact and time of the copy are recorded. |

### SSH keys, deploy keys and protected branches

[Git over SSH](../guide/git-over-ssh.md). A person's keys are theirs: another person's key answers `404` as if it did not exist. A key is ed25519, ECDSA or RSA of at least 3072 bits, one line in the OpenSSH format with no options; the answer to a refused key says why. Every key shows its `fingerprint` (SHA256), `last_used_at` and `last_used_from`. A key belongs to one owner: adding one that is registered already, as anyone's, answers `409`. With Git hosting off these answer `404 feature_off` (except `GET /api/v1/ssh`, which says SSH is off).

| Route | Access | Audit | What it does |
|---|---|---|---|
| `GET /api/v1/ssh` | `signed-in` | — | `{"enabled", "host", "port", "certificates", "host_keys": [{"algorithm", "type", "fingerprint", "public_key", "created_at"}]}`: whether Git over SSH is on, the address clone addresses name, and the server's host keys to verify. |
| `GET /api/v1/user/ssh-keys` | `signed-in` | — | The caller's keys: `{"items": [...]}`. |
| `POST /api/v1/user/ssh-keys` | `signed-in` | `ssh_key.add` | Adds one: `{"name", "public_key", "expires_at"}`; the expiry is RFC 3339 and optional, the name defaults to the key's comment. `400` says why a key is refused (DSA, RSA under 3072 bits, a private key, options, a certificate, an expiry in the past), `409` for a key in use. |
| `DELETE /api/v1/user/ssh-keys/{id}` | `signed-in` | `ssh_key.delete` | Deletes the caller's key; it stops working at once. |
| `GET /api/v1/user/signing-keys` | `signed-in` | — | The caller's registered signing keys, with their fingerprints, state (active, revoked, expired) and when each was added: `{"items": [...]}`. `404 feature_off` while verified commits are off. |
| `POST /api/v1/user/signing-keys` | `signed-in` | `signing_key.add` | Registers one public key for signing commits and tags: `{"name", "public_key"}`. A fingerprint is unique across the installation (`409` when taken); a private key or an unsupported kind is a `400` that says why. |
| `DELETE /api/v1/user/signing-keys/{id}` | `signed-in` | `signing_key.delete` | Deletes the caller's signing key. Signatures made with it show as not verified from then on. |
| `POST /api/v1/user/signing-keys/{id}/revoke` | `signed-in` | `signing_key.revoke` | Marks the caller's signing key revoked: commits and tags it signed before the revocation keep their history but show as made with a revoked key. |
| `GET /api/v1/repositories/{owner}/{name}/signatures` | `repo-viewer` | — | The verification result for commits and tags named in `?objects=` (up to 100 names): signed by whom, with which key, and the state (verified, unknown key, revoked, expired, bad signature, not signed, not checked). |
| `GET /api/v1/signing/installation-key` | `signed-in` | — | The public half of the installation's own signing key, which signs the merge commits Launchway makes; `404` when no root key exists or the feature is off. |
| `GET /.well-known/launchway/signing-key.pub` | `public` | — | The same public key as plain text, unauthenticated by design so that anyone can check a merge commit; a public key discloses nothing secret. `404` when there is none. |
| `GET /api/v1/inbox` | `signed-in` | — | The caller's inbox of notifications, newest first (`?unread=true`, `?kind=`, paging), with the unread count. |
| `GET /api/v1/inbox/count` | `signed-in` | — | The caller's unread count only, cheap enough for a badge. |
| `PUT /api/v1/inbox/read` | `signed-in` | — | Marks inbox entries read by id, or all of them: `{"ids": [...]}` or `{"all": true}`. |
| `PUT /api/v1/inbox/done` | `signed-in` | — | Marks inbox entries done (taken out of the list) by id. |
| `GET /api/v1/notices/preferences` | `signed-in` | — | The caller's notification preferences: for each kind, whether it lands in the inbox and whether it is mailed, and the mute list. |
| `PUT /api/v1/notices/preferences` | `signed-in` | — | Replaces the caller's notification preferences. A kind can be switched off for the inbox or for mail; mail is only ever sent when the installation has a mail sender. |
| `GET /api/v1/mail` | `admin` | — | Whether the installation's mail sender is configured and working, the number of messages waiting and the last error; with no sender configured it says so and nothing waits to be sent. |
| `POST /api/v1/mail/test` | `admin` | `mail.test` | Sends one test message to the caller's address through the configured sender; `409` when mail is off. |
| `GET /notices/unsubscribe` | `public` | — | The page behind the mute link in a message: a signed token (not a session) names the person and the kind; it shows what will be muted and asks for a confirmation. |
| `POST /notices/unsubscribe` | `public` | `notices.mute` | Mutes one kind of mail for the person the signed token was made for (also what a mail program's one-click unsubscribe sends). Unauthenticated by design; the signature is the only thing it accepts. |
| `GET /api/v1/repositories/{owner}/{name}/deploy-keys` | `repo-admin` | — | The repository's deploy keys: `{"items": [...]}`. |
| `POST /api/v1/repositories/{owner}/{name}/deploy-keys` | `repo-admin` | `deploy_key.add` | Adds one: `{"name", "public_key", "write", "expires_at"}`. Read-only unless `write` is true. |
| `DELETE /api/v1/repositories/{owner}/{name}/deploy-keys/{id}` | `repo-admin` | `deploy_key.delete` | Deletes a deploy key. |
| `GET /api/v1/repositories/{owner}/{name}/commits` | `repo-viewer` | — | The newest commits reachable from `?ref=` (a branch, tag or commit; default: the default branch), newest first, optionally only those that changed `?path=`; `?limit=` (default 30, at most 200). `{"ref", "items": [{"sha", "subject", "message", "author", "authored_at", "committer", "committed_at", "parents"}]}`. |
| `GET /api/v1/repositories/{owner}/{name}/files` | `repo-viewer` | — | What `?path=` is at `?ref=` (the root when empty): a directory (`type: dir`, `entries` with `name`, `path`, `type`, `size`, `sha`, and with `?last=1` the newest commit that changed each: `last`; `last_bounded` says some entries were last changed further back than the search reaches) or a file (`type: file`, `size`, `sha`, and `content` as `utf8`, or `base64` for binary; no content, `truncated: true`, above 1 MiB). |
| `PUT /api/v1/repositories/{owner}/{name}/files` | `repo-operator` | `repository.file_write` | One commit that adds or changes one file: `{"branch", "path", "content", "encoding" (utf8 or base64), "message", "expected_sha"}`. The branch must exist and the rules of protected branches apply as to a push; an empty `expected_sha` creates and refuses if the file exists, otherwise it must be the file's current `sha`. A mirror or archived repository takes none. Answers `{"branch", "path", "commit", "sha", "parent"}`. Webhooks, push mirrors and pull requests are told as for a push. |
| `DELETE /api/v1/repositories/{owner}/{name}/files` | `repo-operator` | `repository.file_delete` | One commit that removes one file: `{"branch", "path", "message", "expected_sha"}`; `expected_sha` (the file's current `sha`) is required, so a file changed in between is never removed by mistake. The same branch rules, follow-up and answer as `PUT`. The file stays in the history. |
| `POST /api/v1/repositories/{owner}/{name}/files` | `repo-operator` | `repository.files_upload` | One commit that adds several files, for an upload: `{"branch", "message", "replace", "files": [{"path", "content", "encoding"}]}`; `encoding` is `base64` (the default) or `utf8`. At most 100 files, 1 MiB each and 8 MiB in all (`400` otherwise). A file that exists is a `409` and nothing is written, unless `replace` is true. The branch must exist and the rules of protected branches apply as to a push, with the same refusal; a mirror or archived repository takes none. Answers 201 `{"branch", "paths", "commit", "parent"}`. Webhooks, push mirrors and pull requests are told as for a push. |
| `GET /api/v1/repositories/{owner}/{name}/inspections` | `repo-viewer` | — | Whether a security scan can be started now: `{"available", "reason", "project", "branch", "runs": [{"id", "number", "status", "sha", "created_at"}]}`. `reason` says in a sentence why not: Policies unavailable or switched off for the installation, no Repository watches the repository (a security scan is a Flight (run), and a Flight belongs to a Repository), no operator role on that Repository, or no runner online. `runs` are the latest security scans started by hand. Findings are the Repository's: `GET /api/v1/projects/{name}/findings`. |
| `POST /api/v1/repositories/{owner}/{name}/inspections` | `repo-operator` | `repository.inspect` | Starts a run of only the security scan (the checks policies call for and the verdict) at `{"ref"}` (a branch or tag; default: the default branch), whatever the repository's own pipeline says or whether it has one. Needs the operator role on the Repository that watches the repository. `409` with the reason when it cannot start (see `GET`), also when no check applies to what the repository holds. Answers 201 `{"run", "project"}`. |
| `GET /api/v1/repositories/{owner}/{name}/branches` | `repo-viewer` | — | The branches, newest first: `{"items": [{"name", "sha", "subject", "author", "committed_at", "ahead", "behind", "default", "protected", "open_pull"}], "total", "truncated"}`. `?base=` is the branch ahead and behind are counted against (default: the default branch; -1 when they could not be counted); `?q=` keeps names containing the text; `?limit=` at most 500 (default 100). |
| `POST /api/v1/repositories/{owner}/{name}/branches` | `repo-operator` | `repository.branch_create` | Make a branch: `{"name", "from"}` where `from` is a branch, tag or commit (default: the default branch). The branch rules of a push apply, so a protected name is for administrators; a mirror or archived repository takes none. Answers 201 `{"name", "commit"}`; 409 when the name or a part of it is taken. |
| `DELETE /api/v1/repositories/{owner}/{name}/branches` | `repo-operator` | `repository.branch_delete` | Delete the branch named by `?name=`. Never the default branch; protected branches are for administrators. Answers `{"name", "was", "undo"}`: the commit it pointed at and the command that brings it back. The audit detail holds the same commit. |
| `GET /api/v1/repositories/{owner}/{name}/branches/suggest` | `repo-viewer` | — | The branch name a work item's key and title make: `?item=PAY-12` gives `{"item", "name", "from"}`. Nothing is made. |
| `POST /api/v1/repositories/{owner}/{name}/branches/from-item` | `repo-operator` | `repository.branch_from_item` | Starts a branch for a work item: `{"item", "name" (default: the suggestion), "from" (default: the default branch)}`. The branch is made as `POST .../branches` makes one and the item gets a branch link; the answer has `linked`. The branch list names the item as `work_item`. |
| `POST /api/v1/repositories/{owner}/{name}/branches/delete-stale` | `repo-operator` | `repository.branch_delete_stale` | Removes merged stale branches: a branch merged into the default branch, with no commit for `stale_branch_days` (hosting settings), not protected and without an open pull request. `{"confirm": false}` only lists them as `candidates`; `{"confirm": true, "names": [...]}` deletes those of the names that are still candidates (at most 200) and answers with `deleted` and `skipped` (name to reason). The branch list (`GET .../branches`) carries `stale`, `merged` and `last_run` for each branch. |
| `POST /api/v1/repositories/{owner}/{name}/branches/rename` | `repo-operator` | `repository.branch_rename` | Rename a branch: `{"name", "new_name"}`. Never the default branch (`409`: make another the default first) and never onto a name that exists (`409`). The rules of a push apply to both names, so a protected name is for administrators. Pull requests and runs that name the old branch are not moved. Answers `{"name", "was", "commit", "note"}`. |
| `GET /api/v1/repository-list` | `signed-in` | — | The Repositories list in one answer: `{"items": [{"name", "path", "url", "host", "default_branch", "visibility", "archived", "language", "project", "project_name", "cmdb_id", "home_project", "projects", "last", "history", "running", "needs", "open_pulls", "updated_at", "mine", "starred", "error"}], "next"}`. Rows are ordered by name; `?limit=` is at most 500 (default 200) and `next` goes in `?cursor=` for the page after; `?path=OWNER/NAME` answers the one hosted repository's row. `cmdb_id`, `home_project` and `projects` come from the inventory and only for components the caller may see (`projects` lists every Project the component belongs to; one that is not `home_project` shares it). One row for each Repository the caller may see, joined with the hosted repository its address names, then the hosted repositories nothing runs for (no `name`). `project` is the Project (stored as unit) it is filed in; `last` is the newest Flight on the default branch (`id`, `number`, `status`, `created_at`); `history` is the results of the last ten; `open_pulls` counts open pull requests of a hosted repository; `language` is the leading one when the Overview has made it; `starred` is whether the caller follows it; `description` is what the Git host says the repository is for, when it says; `pipelines` counts the pipelines that have run for it and `failed_step` names the step that failed first in its last Flight when that failed, both read for the page of rows in one query each. |
| `GET /api/v1/repositories/{owner}/{name}/activity` | `repo-viewer` | — | What happened lately, newest first: `{"items": [{"id", "kind", "at", "actor", "repository", "title", "ref", "number", "project", "status", "version"}], "next"}`. Kinds: `push`, `tag`, `pull_opened`, `pull_merged`, `pull_closed`, `release` and `run` (the last two from the Repositories that watch the repository and that the caller may read). `?kind=` takes a comma-separated list (`pull` means the three pull request kinds), `?limit=` at most 100 (default 30); `next` goes in `?before=` for the page after. |
| `GET /api/v1/owners/{owner}/activity` | `signed-in` | — | The same feed over every repository of the owner that the caller may read; a repository the caller cannot read adds nothing and is not named. Same parameters. |
| `GET /api/v1/repositories/{owner}/{name}/languages` | `repo-viewer` | — | The languages by share of bytes at `?ref=` (default: the default branch): `{"commit", "languages": [{"name", "bytes", "files", "share"}], "total_bytes", "excluded_files", "unknown_files", "truncated", "rules", "cached"}`. A small built-in extension map names the languages; `vendor/`, `node_modules/`, lock files, minified and generated files are left out. A `.launchway/languages` file in the repository overrides: lines `PATTERN exclude`, `PATTERN include` or `PATTERN language=NAME`, the last matching line winning. The answer for the default branch is kept per head commit. |
| `GET /api/v1/repositories/{owner}/{name}/contributors` | `repo-viewer` | — | Commit counts per author on the default branch over `?period=` (`30d`, `90d` (default), `365d`, `all`), made by a background job keyed by head commit (and, for a window, the day), never inside the request: `{"state", "period", "commit", "contributors": [{"name", "email", "commits", "first", "last"}], "walked", "at_least", "error"}`. `state` is `done`, `computing` (ask again in a few seconds) or `failed`. The walk looks at no more than 50,000 commits; when it stopped there `at_least` is true and every count is a lower bound. Merge commits are not counted; people are told apart by author address. |
| `POST /api/v1/repositories/{owner}/{name}/decisions/export` | `repo-operator` | `repository.decisions_export` | Writes the accepted and superseded decision records the caller may see for the repository as Markdown files under `{folder}` (default `docs/decisions`) on a new branch and opens a pull request: `{changed, branch, commit, files, unchanged, pull}`. A file already on the default branch with the same text is left alone; when nothing differs, `{changed: 0, message}` and nothing is made. A branch rule that refuses the branch refuses the export. |
| `GET /api/v1/repositories/{owner}/{name}/tags` | `repo-viewer` | — | The tags, newest first: `{"items": [{"name", "commit", "subject", "annotated", "message", "tagger", "committed_at"}], "total", "truncated"}`; `?q=` and `?limit=` as for branches. |
| `POST /api/v1/repositories/{owner}/{name}/tags` | `repo-operator` | `repository.tag_create` | Make a lightweight tag: `{"name", "from"}` where `from` is a branch, tag or commit (default: the default branch). The rules of a push apply, so a protected name is for administrators; a mirror or archived repository takes none. A tag that exists is never moved (`409`). Answers 201 `{"name", "commit"}`. |
| `DELETE /api/v1/repositories/{owner}/{name}/tags` | `repo-operator` | `repository.tag_delete` | Delete the tag named by `?name=`. Answers `{"name", "was", "undo"}`: the object it pointed at and the command that brings it back. |
| `GET /api/v1/repositories/{owner}/{name}/commits/{sha}` | `repo-viewer` | — | One commit (a full or abbreviated name, branch or tag): `{"commit": {...as in the log, with "parent_shas", the whole "message"}, "runs": [...]}`; the Flights are those of Repositories the caller may see that were started for this commit. |
| `GET /api/v1/repositories/{owner}/{name}/diff` | `repo-viewer` | — | The files changed from `?from=` to `?to=` (commits, branches or tags; `from=root` is the empty tree): `{"files", "total", "additions", "deletions", "truncated", "next_offset"}`, paged by `?offset=` and `?limit=` (at most 500). Pinned to a full commit name, the answer is cacheable for ever. |
| `GET /api/v1/repositories/{owner}/{name}/diff/patch` | `repo-viewer` | — | The unified patch of one or more files (`?path=`, repeatable) between `?from=` and `?to=`, as for a pull request: a file over the size limits is held back (`held`) until `?full=1`. |
| `GET /api/v1/repositories/{owner}/{name}/blame` | `repo-viewer` | — | Who last changed each line of `?path=` at `?ref=`, for lines `?from=` to `?to=` (at most 1000 per answer; `next` is where the next range starts): `{"lines": [{"n", "sha", "text"}], "commits": {sha: {"author", "at", "subject", "previous", "previous_path"}}, "total"}`; `previous` is the commit before that change, for blaming the file as it was. A file over 1 MiB or a binary file is refused. Limited to 120 a minute per person. |
| `GET /api/v1/repositories/{owner}/{name}/search` | `repo-viewer` | — | Search the files at `?ref=` for `?q=` (literal; `regex=1` for a POSIX extended expression; `case=1` to match case; `in=content`, `path` or `both`; `dir=` a directory; `ext=go,ts`; `limit=` at most 500). `{"files": [{"path", "matches": [{"line", "text", "ranges"}]}], "matches", "partial", "reason", "millis"}`. It stops after 10 seconds or 4 MiB of matches and says so in `partial` and `reason`: the answer is never silently short. Limited to 30 a minute per person. |
| `GET /api/v1/repositories/{owner}/{name}/raw` | `repo-viewer` | — | A file's bytes at `?ref=`. Always a download (`Content-Disposition: attachment`, `application/octet-stream`, `nosniff`, a sandbox policy that forbids scripts and framing); `?inline=1` serves only a picture type (png, jpeg, gif, webp, avif, svg) as itself, still under the sandbox policy. A commit-pinned `ref` is cacheable for ever. Files up to 200 MiB. |
| `GET /api/v1/repositories/{owner}/{name}/archive/issues` | `repo-viewer` | — | The repository's imported issues, newest number first, without their text: `{"items": [...], "total", "open", "closed", "page", "per_page"}`. Query: `state` (`open`, `closed`, `all`), `q` (text in titles, bodies and comments, ignoring case), `page`, `per_page` (default 50, at most 200). Read-only history; see [the archive format](archive-format.md). |
| `POST /api/v1/repositories/{owner}/{name}/archive/issues` | `repo-admin` | `archive.import` | Stores a document of the archive format (`launchway-archive/1`: `source`, `issues` with their `comments`), at most 500 issues a call. Importing a number again replaces it. Answers `{"issues", "comments", "replaced", "total"}`. |
| `GET /api/v1/repositories/{owner}/{name}/archive/issues/{number}` | `repo-viewer` | — | One imported issue with its text and its comments in their original order. |
| `GET /api/v1/repositories/{owner}/{name}/protected-branches` | `repo-viewer` | — | `{"patterns": [...]}`: the branches that take a direct push only from the repository's administrators and cannot be deleted. |
| `PUT /api/v1/repositories/{owner}/{name}/protected-branches` | `repo-admin` | `repository.protect` | Replaces the patterns: `{"patterns": ["main", "release/*"]}`; `*` matches anything but a slash; an empty list removes the protection. |
| `GET /api/v1/repositories/{owner}/{name}/protected-tags` | `repo-viewer` | — | `{"rules": [...]}`: the tag patterns that are protected, each with who may make a matching tag (`create_role`: `admin` or `operator`), who may move or delete one (`change_role`: empty for nobody, or `admin`) and the Repositories (`pipelines`) whose own credential may make one. |
| `GET /api/v1/repository-trash` | `signed-in` | — | The deleted repositories you administer (everything for an administrator of every Repository): `{"items": [{"id", "path" (the address it had), "deleted_by", "deleted_at", "purge_at", "name_taken", "purging"}]}`. `purge_at` is the deletion plus the retention (`trash_retention_days` in the hosting settings). |
| `POST /api/v1/repository-trash/{id}/restore` | `signed-in` | `repository.restore` | Brings a deleted repository back (its administrators): `{"owner", "name"}` give another address, which `409` asks for when the old one was taken. Another owner needs an administrator of every Repository. Answers the repository. |
| `DELETE /api/v1/repository-trash/{id}` | `admin` | `repository.purge` | Removes a deleted repository for good, with its Git storage: `{"confirm": "owner/name"}` must be the address it had (`400` otherwise, nothing removed). Answers `{"path", "packs", "blobs_deleted", "blobs_kept", "bytes"}`. Cannot be undone. |
| `GET /api/v1/hosting-settings` | `signed-in` | — | The installation's hosting settings: `{"archive_max_mib": 512, "trash_retention_days": 30, "stale_branch_days": 90}`: the most a snapshot may hold, how many days a deleted repository can be restored and how many days without a commit make a branch stale. |
| `PUT /api/v1/hosting-settings` | `admin` | `hosting.settings` | Changes any setting (leave one out to keep it): `{"archive_max_mib": 1..65536, "trash_retention_days": 1..3650, "stale_branch_days": 1..3650}`. Answers with all. |
| `GET /api/v1/projects/{name}/badges` | `project-viewer` | — | Whether the Repository's badges are shown to anyone (`shown`: switched on, or its repository is public), their addresses (`links`) and the Markdown to paste (`markdown`). |
| `PUT /api/v1/projects/{name}/badges` | `project-operator` | `flight.badges` | Switches the badges on or off: `{"enabled": true}`. Only an administrator of the Repository may; the answer is the same as the read. |
| `GET /public/badges/{name}/status.svg` | `public` | — | An SVG badge for the last Flight of the Repository on `?branch=` (default `main`): passing, failing, running, waiting, canceled or no Flights. Answers `404` (the same for a Repository that does not exist) unless the Repository's repository is public or its badges are on. Holds only the status word. Cacheable for a minute, with an `ETag`. |
| `GET /public/badges/{name}/release.svg` | `public` | — | An SVG badge with the version of the Repository's latest release (the newest published one that is not a pre-release), or none. The same three rules as the status badge. |
| `GET /api/v1/repositories/{owner}/{name}/download` | `repo-viewer` | `repository.archive` | A snapshot of a ref as an archive: `?ref=` (a branch, tag or commit; default the default branch) and `?format=` `tar.gz` (the default) or `zip`. Streamed, under a folder named for the repository and the ref, with the commit in `X-Launchway-Commit`. Refused with `413` before the first byte when the files add up to more than the hosting setting `archive_max_mib`, with `404` for a ref that is not there and `400` for another format; limited to a few a minute per person. |
| `GET /api/v1/repositories/{owner}/{name}/pull-template` | `repo-viewer` | — | The description a pull request starts with, read at `?ref=` (the target branch; default the default branch): `{"path", "template", "commit"}` from `.launchway/pull_request_template.md`, else a top-level `pull_request_template.md` or `PULL_REQUEST_TEMPLATE.md`. A repository with none answers with an empty template, not an error. |
| `PUT /api/v1/repositories/{owner}/{name}/protected-tags` | `repo-admin` | `repository.protect_tags` | Replaces the rules: `{"rules": [{"pattern": "v*", "create_role": "admin", "change_role": "", "pipelines": []}]}`; `*` matches anything but a slash; an empty list removes the protection. A push over HTTPS or SSH, the tag routes and a release that would make, move or delete a matching tag the caller may not are refused in plain words. |
| `GET /api/v1/repositories/{owner}/{name}/pulls` | `repo-viewer` | — | The repository's pull requests, newest first: `?state=` open (the default), closed, merged or all, `author`, `assignee`, `reviewer` (`@me` is the caller), `label`, `source`, `target`, `q` (title), `limit`, `offset`. `{"items": [...], "total"}`. |
| `POST /api/v1/repositories/{owner}/{name}/pulls` | `repo-operator` | `pull.create` | Opens a pull request from a branch of this repository: `{"title", "body", "source_branch", "target_branch" (default: the default branch), "draft", "labels", "assignees", "requested_reviewers"}`. Answers with the pull request view. Its head is kept as `refs/pull/N/head`. |
| `GET /api/v1/repositories/{owner}/{name}/pulls/{number}` | `repo-viewer` | — | One pull request with `mergeability` (clean, conflicts with the files, checking), `readiness` (whether it can merge, and `why` in one sentence, the blockers, the checks and approvals), and `actions`: what the caller may do now, each with the reason when it may not. |
| `PATCH /api/v1/repositories/{owner}/{name}/pulls/{number}` | `repo-viewer` | `pull.update` | Changes a pull request: any of `{"title", "body", "draft", "labels", "assignees", "target_branch", "state" (closed or open), "auto_merge" (merge, squash, rebase or "")}`. The author or an operator. |
| `POST /api/v1/repositories/{owner}/{name}/pulls/{number}/merge` | `repo-operator` | `pull.merge` | Merges: `{"method" (merge, squash, rebase), "message", "delete_branch", "expect_head", "bypass_reason"}`. Made on the server through the ledger's compare-and-swap, so a push that arrives meanwhile is never lost: the merge is made again on the new tip. 409 `not_ready` with the sentence when the rules are not met. |
| `POST /api/v1/repositories/{owner}/{name}/pulls/{number}/revert` | `repo-operator` | `pull.revert` | Opens a new pull request that undoes a merged one. |
| `GET /api/v1/repositories/{owner}/{name}/pulls/{number}/files` | `repo-viewer` | — | The files changed (merge base to head) with status, additions, deletions, renames and binary flags, paged (`offset`, `limit`); `?since=N` compares with the head of revision N (changes since a review); `?from=&to=` compares two commits. |
| `GET /api/v1/repositories/{owner}/{name}/pulls/{number}/patch` | `repo-viewer` | — | The unified patch: of one file (`?path=`, twice for a rename) or of everything, bounded; a file over the limits is held back until `?full=1` (load anyway). Takes the same `since`, `from` and `to`. |
| `GET /api/v1/repositories/{owner}/{name}/pulls/{number}/commits` | `repo-viewer` | — | The commits of the pull request, oldest first: `{"items": [...]}`. |
| `GET /api/v1/repositories/{owner}/{name}/pulls/{number}/conversation` | `repo-viewer` | — | Conversation comments, review threads (anchored to a line, outdated or resolved), reviews and revisions. |
| `POST /api/v1/repositories/{owner}/{name}/pulls/{number}/comments` | `repo-viewer` | `pull.comment` | Comments: `{"body"}` for the conversation, or with `{"path", "line", "start_line", "side", "commit"}` on a line or range, or `{"reply_to"}` in a thread. A ```suggestion block is a suggested change. Markdown, kept as written. |
| `PATCH /api/v1/repositories/{owner}/{name}/pulls/{number}/comments/{id}` | `repo-viewer` | `pull.comment_update` | Edits a comment's text (its author) or resolves or reopens its thread: `{"body", "resolved"}`. |
| `DELETE /api/v1/repositories/{owner}/{name}/pulls/{number}/comments/{id}` | `repo-viewer` | `pull.comment_delete` | Deletes a comment (its author or an administrator). |
| `POST /api/v1/repositories/{owner}/{name}/pulls/{number}/comments/{id}/apply` | `repo-operator` | `pull.suggestion_apply` | Applies a suggestion as a commit on the source branch (someone with push access); fails, saying why, when the code under it changed or the branch moved. |
| `POST /api/v1/repositories/{owner}/{name}/pulls/{number}/reviews` | `repo-viewer` | `pull.review` | Submits a review: `{"verdict": "comment", "approve" or "request_changes", "body", "comments": [...]}`. The reviewer's role is recorded with it; a rule may count only approvals of a role. |
| `POST /api/v1/repositories/{owner}/{name}/pulls/{number}/reviews/{id}/dismiss` | `repo-operator` | `pull.review_dismiss` | Dismisses a review: `{"reason"}` is required. |
| `POST /api/v1/repositories/{owner}/{name}/pulls/{number}/review-requests` | `repo-operator` | `pull.review_request` | Asks people to review: `{"reviewers": [...], "groups": [...]}`: people, and groups any of whose members may answer. |
| `DELETE /api/v1/repositories/{owner}/{name}/pulls/{number}/review-requests/{reviewer}` | `repo-operator` | `pull.review_unrequest` | Takes one person (or a group, written `group:name`) off the list of those asked to review (a review they already gave stays); `404` if they were not asked, `409` if the pull request is not open. Answers with the pull request. |
| `GET /api/v1/repositories/{owner}/{name}/dependencies` | `repo-viewer` | — | What a hosted repository's default branch depends on, read from its manifests and lock files (Go modules, npm, Python, container images, workflow references): per dependency the version in use, the newest, the version the policy would move to, its age, known vulnerabilities (advisory, severity, fixed version) and why nothing is proposed. Also the settings that apply (`policy`, with which level locked what), files read, files that could not be read, and the ecosystems that are coming. Reads the default branch only, changes nothing; answers are kept for five minutes per branch tip. `404 feature_off` without Git hosting, `409` for a repository with no default branch, `502 report_failed` when the artifacts (registries) or the vulnerability data cannot be reached. |
| `POST /api/v1/repositories/{owner}/{name}/pulls/{number}/suggestions/apply` | `repo-operator` | `pull.suggestion_apply` | Applies several suggestions as one commit on the source branch: `{"comment_ids": [...]}`. All or none: two that change the same lines are refused, naming both (`409`); the branch's rules apply as to a push. |
| `GET /api/v1/repositories/{owner}/{name}/pulls/{number}/checks` | `repo-viewer` | — | What each pipeline said about the head commit, in the words of the Flight page: `{"head", "target_branch", "checks", "policy_verdict", "deployments", "annotations"}`. A check has `sentence`, `tests` (totals, tests newly failing against the target branch's last Flight), `coverage` and its change, `findings` (counts, the new ones apart) and `policy_verdict`; `annotations` are findings and failed tests that name a file (and line). A pipeline of a Repository the caller may not read shows only its status and sentence (`detail` false). |
| `GET /api/v1/repositories/{owner}/{name}/pulls/{number}/queue` | `repo-viewer` | — | The branch's merge queue and this pull request's place in it: `{"enabled", "branch", "entry", "queue"}`; a removed entry keeps its `reason`. |
| `POST /api/v1/repositories/{owner}/{name}/pulls/{number}/queue` | `repo-operator` | `pull.queue` | Adds a ready pull request to the merge queue of its target branch: `{"method", "priority"}` (priority needs the repository admin role). `409` with the sentence of what is missing; `400` when the branch has no queue. |
| `DELETE /api/v1/repositories/{owner}/{name}/pulls/{number}/queue` | `repo-viewer` | `pull.dequeue` | Takes it out of the merge queue; the author or an operator (`403` otherwise), `404` when it is not queued. |
| `POST /api/v1/repositories/{owner}/{name}/forks` | `repo-viewer` | `repository.fork` | Forks a repository you can read: `{"owner", "name", "visibility"}` (all optional: your own space, the parent's name, the parent's visibility). `403` when forks are off for the repository (the default for one that is not public) or the visibility is wider than the parent's; `409` for a name in use; `429` after 20 forks an hour by one person. A token limited to repositories is refused. Answers the new repository with its `fork` block. |
| `GET /api/v1/repositories/{owner}/{name}/forks` | `repo-viewer` | — | The forks made directly from the repository that you may read, each with who made it and the commit it was made at. |
| `GET /api/v1/repositories/{owner}/{name}/fork` | `repo-viewer` | — | The repository's place among forks: `parent`, `root`, `parent_deleted`, `fork_point`, `forks`, `allow_forks` with the reason, `template`, and for a fork `standing` (`ahead` and `behind` of the default branch against the parent's). `GET /api/v1/repositories/{owner}/{name}?standing=true` gives the same block with the repository. |
| `POST /api/v1/repositories/{owner}/{name}/sync` | `repo-operator` | `repository.sync` | Brings a fork's branch up to date with its parent's: `{"branch", "upstream", "mode": "fast-forward" or "merge"}`. `200` with `result.status` `up_to_date`, `fast_forwarded`, `merged` or `created`; `409` with `diverged` (the branch has commits of its own and the mode was fast-forward) or `conflicts` (the merge conflicts: `conflicting_files`; nothing changed). Needs read access to the parent; refused when the fork is more visible than the parent. |
| `GET /api/v1/repositories/{owner}/{name}/template` | `repo-viewer` | — | Whether the repository is a template and the variables its manifest `.launchway/template.yaml` declares (`name`, `description`, `pattern`, `default`). |
| `POST /api/v1/repositories/{owner}/{name}/generate` | `repo-viewer` | `repository.from_template` | Makes a repository from a template: `{"owner", "name", "visibility", "values": {name: value}, "include_branches"}`. The tree of the default branch (and, if asked, of every branch) becomes one commit with no history; only the declared `{{name}}` tokens are replaced. `400` for a value that fails the manifest, `409` when the repository is no template. |
| `GET /api/v1/owners/{owner}/fork-settings` | `admin` | — | The owner's switch for forks of all its repositories: `on`, `off` or `default`. |
| `PUT /api/v1/owners/{owner}/fork-settings` | `admin` | `owner.fork_settings` | Sets it: `{"allow_forks": "on"}` (or `"off"`, `"default"`). A repository's own switch (`PATCH /api/v1/repositories/{owner}/{name}` with `allow_forks`, and `template` to mark a template; repository administrators) wins over the owner's. |
| `POST /api/v1/repositories/{owner}/{name}/pulls/from-fork` | `repo-viewer` | `pull.create` | Opens a pull request into this repository from a branch of a fork of it, of its parent or of another fork of the same root: `{"head": "owner:branch" or "owner/name:branch", "title", "body", "target_branch", "draft", "labels", "allow_maintainer_edits"}`. Needs read access to both; a branch of a fork that is less visible than the target needs write access to the fork. The head is copied into this repository under `refs/pull/N/head`, only that branch's commits. |
| `PUT /api/v1/repositories/{owner}/{name}/pulls/{number}/maintainer-edits` | `repo-viewer` | `pull.maintainer_edits` | `{"allow": true}`: the people who may write to this repository may update the pull request's branch in the fork. The author or a repository administrator. |
| `POST /api/v1/repositories/{owner}/{name}/pulls/{number}/approve-run` | `repo-operator` | `pull.approve_run` | Lets the pipeline of a pull request from a fork run for its current head, when its author has no pull request merged here. The Flight is still restricted: no secrets, no launches. |
| `GET /api/v1/repositories/{owner}/{name}/pulls/{number}/conflicts` | `repo-viewer` | — | What stops the target from merging into the pull request's branch: `conflicts.files`, each with its three sides (`base`, `ours` = the branch, `theirs` = the target), `merged` text with markers, `regions`, `kind` and `choices`; `conflicts.head` and `conflicts.target` are what a resolution names. Also `may_resolve` and, when not, `why_not`. |
| `POST /api/v1/repositories/{owner}/{name}/pulls/{number}/conflicts/resolve` | `repo-viewer` | `pull.resolve_conflicts` | Resolves them: `{"expect_head", "expect_target", "files": [{"path", "take": "ours", "theirs", "both" or "delete"} or {"path", "content"} or {"path", "regions": [{"index", "take", "text"}]}, "keep_markers"], "message"}`. Every conflicting file needs an answer. Makes the merge commit of the target into the branch, by you, and moves the branch (in the fork, for a pull request from one). `400` for markers left in, a binary file given text, a file missing; `403` when the branch is protected against you or the fork does not allow maintainer edits; `409` when either tip moved. |
| `POST /api/v1/repositories/{owner}/{name}/pulls/{number}/update-branch` | `repo-operator` | `pull.update_branch` | Merges the target into the source branch (`{"method": "merge"}`, or `"rebase"`, which rewrites it). A push: protected source branches are refused to non-administrators. Answers `{"head"}`. |
| `GET /api/v1/repositories/{owner}/{name}/pulls/{number}/viewed` | `repo-viewer` | — | The files the caller marked viewed that have not changed since. |
| `PUT /api/v1/repositories/{owner}/{name}/pulls/{number}/viewed` | `repo-viewer` | — | Marks files viewed or not for the caller only: `{"paths": [...], "viewed": true}`. A mark remembers the file's content and lapses when it changes. |
| `GET /api/v1/pulls/inbox` | `signed-in` | — | The open pull requests that wait on the caller, in repositories they may read: review asked of them or their groups, changes asked on their own, their own taken out of a merge queue, each with `why`. |
| `GET /api/v1/repositories/{owner}/{name}/pulls/{number}/owners` | `repo-viewer` | — | Who owns each changed file, read from `.launchway/owners` on the target branch, and the file's problems. |
| `POST /api/v1/repositories/{owner}/{name}/owners/check` | `repo-viewer` | `pull.owners_check` | Checks the text of an owners file (`{"text"}`) and says what is wrong, by line; stores nothing. |
| `GET /api/v1/repositories/{owner}/{name}/updates/preview` | `repo-viewer` | — | What the dependency updater would do now, ignoring its schedule: `decisions`, each a pull request to `open`, update in place, `close` or `keep`, or one that is `queued` behind a limit with the reason; security fixes first. Opens nothing: the updater runs as a pipeline step (`launchway updates run`). Same answer shape as `/dependencies`. |
| `GET /api/v1/repositories/{owner}/{name}/compare` | `repo-viewer` | — | What a pull request from `?head=` into `?base=` (default: the default branch) would contain: commits, files, ahead and behind, mergeability, and the number of an open pull request between them. |
| `GET /api/v1/repositories/{owner}/{name}/pull-settings` | `repo-viewer` | — | The repository's merge settings: which methods are allowed, the default, delete the branch after a merge, dismiss stale approvals, the message templates. |
| `PUT /api/v1/repositories/{owner}/{name}/pull-settings` | `repo-admin` | `repository.pull_settings` | Sets them; what the request leaves out stays. At least one method must stay allowed. |
| `GET /api/v1/repositories/{owner}/{name}/merge-rules` | `repo-viewer` | — | The merge rules of the protected branches: approvals (count, role), required checks, up to date, resolved threads, no self-approval, administrator bypass. Also `actions`: `edit_rules` and `edit_settings` (available to administrators of the repository, with the reason when not) and `require_signed_commits` (never available yet), so an interface offers only what can work. |
| `PUT /api/v1/repositories/{owner}/{name}/merge-rules` | `repo-admin` | `repository.merge_rules` | Sets rules: `{"rules": [{"pattern", "required_approvals", "approval_role", "required_checks", ...}]}`. A rule protects its branch pattern. Signed commits are reserved and refused. |

### Webhooks

[Webhooks and events](../guide/webhooks.md) of one repository (`repositories/{owner}/{name}/hooks`, its administrators) or of an owner (`owners/{owner}/hooks`, an administrator): the same seven routes under each Organization. The secret is write-only: it is never in an answer, except one Launchway made because none was given, which the answer that creates the hook carries once as `secret`. A hook of another repository or owner answers `404`.

| Route | Access | Audit | What it does |
|---|---|---|---|
| `GET /api/v1/repositories/{owner}/{name}/hooks` | `repo-admin` | — | `{"items": [{"id", "scope", "repository", "name", "url", "events", "active", "has_secret", "failures", "disabled_reason", "created_at"}], "events": [...]}`. |
| `POST /api/v1/repositories/{owner}/{name}/hooks` | `repo-admin` | `webhook.add` | Adds one: `{"name", "url", "events", "active", "secret"}`; `events` are `push`, `create`, `delete`, `repository` and `work_item` (`pull_request` and `pull_request_review` are reserved). `201` with `{"hook", "secret", "secret_note"}`; `400` for an address that is not `http(s)://`, carries a password, or an unknown event. |
| `PATCH /api/v1/repositories/{owner}/{name}/hooks/{id}` | `repo-admin` | `webhook.update` | Changes any of `name`, `url`, `events`, `active`, `secret`; turning a hook on clears its failure count and notice. |
| `DELETE /api/v1/repositories/{owner}/{name}/hooks/{id}` | `repo-admin` | `webhook.delete` | Deletes the hook and its log. |
| `POST /api/v1/repositories/{owner}/{name}/hooks/{id}/test` | `repo-admin` | `webhook.test` | Sends a `ping` now, once, and answers with the delivery (state, status, error in words). |
| `GET /api/v1/repositories/{owner}/{name}/hooks/{id}/deliveries` | `repo-admin` | — | The newest 50 deliveries: `event`, `state`, `attempts`, `status`, `duration_ms`, `error`, `response` (the start of the answer) and `payload` (the request). |
| `POST /api/v1/repositories/{owner}/{name}/hooks/{id}/deliveries/{delivery}/redeliver` | `repo-admin` | `webhook.redeliver` | Sends that delivery's request again, now, once, as a new delivery. |
| `GET /api/v1/owners/{owner}/hooks` | `admin` | — | As for a repository, for every repository of the owner. |
| `POST /api/v1/owners/{owner}/hooks` | `admin` | `webhook.add` | |
| `PATCH /api/v1/owners/{owner}/hooks/{id}` | `admin` | `webhook.update` | |
| `DELETE /api/v1/owners/{owner}/hooks/{id}` | `admin` | `webhook.delete` | |
| `POST /api/v1/owners/{owner}/hooks/{id}/test` | `admin` | `webhook.test` | |
| `GET /api/v1/owners/{owner}/hooks/{id}/deliveries` | `admin` | — | |
| `POST /api/v1/owners/{owner}/hooks/{id}/deliveries/{delivery}/redeliver` | `admin` | `webhook.redeliver` | |

### Gitea-style repository calls

The few calls tools that create and inspect repositories send to a Gitea server, so they work unchanged against Launchway. This is the start of the compatibility layer, not all of it: there are no issues, pull requests or webhooks here. Answers carry `name`, `full_name`, `owner.login`, `private`, `archived`, `empty`, `default_branch` and `clone_url`.

| Route | Access | Audit | What it does |
|---|---|---|---|
| `GET /api/v1/user` | `signed-in` | — | The caller: `login`, `username`, `full_name`, `email`. |
| `POST /api/v1/user/repos` | `admin` | `repository.create` | Creates a repository under the caller's own name: `{"name", "private", "default_branch"}`. `private` is true unless given as false. |
| `GET /api/v1/repos/{owner}/{name}` | `repo-viewer` | — | One repository. |
| `PATCH /api/v1/repos/{owner}/{name}` | `repo-admin` | `repository.update` | Changes `name`, `private`, `archived` or `default_branch`; other fields are ignored. |
| `DELETE /api/v1/repos/{owner}/{name}` | `repo-admin` | `repository.delete` | Moves the repository to the trash. |
| `GET /api/v1/repos/{owner}/{name}/branches/{branch}` | `repo-viewer` | — | `{"name", "commit": {"id"}}`, or `404` when there is no such branch (yet): a push may take a moment to show. |

### Git over HTTP

Clone, fetch and push with the real `git`. Every address has two forms: `/git/<owner>/<name>.git/...` and the form other Git hosts use, `/<owner>/<name>.git/...`, so a remote moves to Launchway by changing its host. `.git` may be left off. A browser that opens `/<owner>/<name>` (no `.git`) and may read the repository is redirected to `/repositories/<owner>/<name>`, the repository's screen; anyone else gets the web UI's own answer. Owner names Launchway keeps for its own paths (`api`, `git`, `projects`, `runs` and others) cannot be used, so the second form never collides with the web UI. Only the smart protocol is served (protocol version 2 for fetch, gzip request bodies).

These routes do not use cookies. They take HTTP Basic (the password is a Launchway API token, the user name is ignored; a token alone as the user name works too), `Authorization: Bearer <token>`, `Authorization: token <token>`, or a Flight's read-only credential. A token in the query string is refused with `400`. Basic over plain HTTP is refused with `403` unless the listener is loopback or `forge.allow_insecure_http` is on. A failure answers `401` with `WWW-Authenticate: Basic`; a repository that does not exist, one the caller may not read and, without credentials, a private one are told apart by nobody. Anonymous clones work only on a repository whose visibility is `public`. A push to an archived or mirror repository answers `403`. With Git hosting off every route answers `404 feature_off`.

| Route | Access | Audit | What it does |
|---|---|---|---|
| `GET /git/{owner}/{name}/info/refs` | `repo-viewer` | — | The ref advertisement (`?service=git-upload-pack`, or `git-receive-pack`, which needs push rights). The dumb protocol is not served. |
| `POST /git/{owner}/{name}/git-upload-pack` | `repo-viewer` | — | Fetch and clone. The request body is limited to 32 MiB. |
| `POST /git/{owner}/{name}/git-receive-pack` | `repo-operator` | `git.push` | Push. The body is limited by `forge.max_push_mib`; the audit entry names the refs and the token. |
| `GET /{owner}/{name}/info/refs` | `repo-viewer` | — | The same, at the address other Git hosts use. |
| `POST /{owner}/{name}/git-upload-pack` | `repo-viewer` | — | The same. |
| `POST /{owner}/{name}/git-receive-pack` | `repo-operator` | `git.push` | The same. |

## The software graph

One graph from code to what is built from it to what it needs and where it runs: repositories, packages, components, requirements, images and what was built, pipelines, environments, deployments, machines and platforms. It lives in the server's own database. Every answer is for the caller alone: a node, an edge or a count that the caller may not read in its own place is not in it, and a path that would run through something unreadable is not shown. A node is named `kind:key`, for example `repository:team/app`, `package:go:example.com/lib`, `image:registry.example/team/app` or `deployment:prod/shop/api`. Traversals take `depth` (default 8, at most 64), `nodes` (default 2000, at most 50000) and `timeout_ms` (default 5000, at most 60000), and say `truncated` with `truncated_reason` (`depth`, `nodes` or `time`) when they stopped short. `as_of` (RFC 3339) or `commit` with `repository` answers as the graph stood then. See [the guide](../guide/software-graph.md).

| Route | Access | Audit | What it does |
|---|---|---|---|
| `GET /api/v1/graph` | `signed-in` | — | What the caller may read of the graph: nodes by kind, edges, and when each source last read. |
| `GET /api/v1/graph/search` | `signed-in` | — | `?q=` a part of a name or key, optionally `kind=` (repeat), `limit=`: `{"items", "more"}`. |
| `GET /api/v1/graph/node` | `signed-in` | — | `?ref=`: the node and the edges directly around it (`edges`, `more_edges`), each edge with its constraint, resolved version, source, commit and confidence. `404` for a node that does not exist or that the caller may not read: the two look the same. |
| `GET /api/v1/graph/neighbours` | `signed-in` | — | `?ref=&direction=` (`downstream` or `upstream`) `&depth=`: what is reached, each with its depth and the path to it. |
| `GET /api/v1/graph/path` | `signed-in` | — | `?from=&to=`: the shortest way between two nodes, going with a change (`affects`) or against it (`affected-by`); `found` false when there is none the caller may see. |
| `GET /api/v1/graph/impact` | `signed-in` | — | `?ref=`: what is affected if it changes: `total`, `by_kind`, `by_owner` (each item with its `path`, the why), the affected `repositories`, and `deployments` that run affected digests with their environment, digest and version. |
| `GET /api/v1/graph/where` | `signed-in` | — | `?ref=`: the deployments a repository, package, commit or image reaches, with `airfields`; each says whether the digest itself contains the thing (`exact`). |
| `GET /api/v1/graph/contents` | `signed-in` | — | `?ref=`: what is in a deployment, image or component: `images`, `base_images`, `packages` (with resolved versions on the edges), `commits`, `repositories`. |
| `GET /api/v1/graph/order` | `signed-in` | — | `?repository=` (repeat; none means every repository with a dependency), `upstream=true`: the build `order`, parallel `levels`, the `edges` (each with the packages and images that make it so, and any override), `cycles` (each with its closing path and a suggestion) and the `overrides` in force. |
| `GET /api/v1/graph/rebuild-set` | `signed-in` | — | `?repository=`: what must be built again after a push to it, in order, each with the way it depends on it; dependencies a person pinned or ignored are listed as `skipped`. |
| `GET /api/v1/graph/overrides` | `signed-in` | — | The corrections to the build order the caller may see. |
| `POST /api/v1/graph/overrides` | `signed-in` | `graph.override.add` | `{"kind", "from", "to", "value", "reason"}` where `kind` is `before`, `ignore` or `pin`, with repositories as `owner/name`. A reason is required; the caller needs the operator role on both repositories. |
| `DELETE /api/v1/graph/overrides/{id}` | `signed-in` | `graph.override.remove` | Withdraws an override (the row is kept, marked removed); needs the operator role on both repositories. |
| `GET /api/v1/graph/needs` | `signed-in` | — | `?ref=` a component or a repository: what each component needs, each fact with its `source` (`declared` in `.launchway/requirements.yaml` or `inferred`, with the `evidence`) and `advice` where an inferred fact differs from a declared one. |
| `GET /api/v1/graph/placement` | `signed-in` | — | `?ref=`: the machines and platforms that satisfy each component (`fits`), near misses with what is missing, and `gaps`. |
| `GET /api/v1/graph/specification` | `signed-in` | — | `?ref=` (repeat for components that run on one machine), `headroom=` percent (default 25), `format=yaml`: a neutral machine specification with totals, headroom, provenance and conflicts. An export; nothing is provisioned. |
| `GET /api/v1/graph/reach` | `signed-in` | — | `?ref=` a package: the versions in use that have known advisories, what uses each, and the deployments that run them. Needs vulnerability data on the server; `note` says when there is none. |
| `POST /api/v1/graph/rescan` | `admin` | `graph.rescan` | Reads every repository, Repository and the installation again. |
| `POST /api/v1/graph/rebuild` | `admin` | `graph.rebuild` | Clears the graph and reads everything again; the result equals what incremental updates built. Overrides are kept. |
| `POST /api/v1/repositories/{owner}/{name}/graph/refresh` | `repo-operator` | `graph.refresh` | Reads the repository again now (pushes do this by themselves). |
| `POST /api/v1/repositories/{owner}/{name}/requirements/proposal` | `repo-operator` | `graph.requirements.propose` | `{"content", "title"}`: opens a pull request that makes `.launchway/requirements.yaml` what `content` says; the file is checked first (`422` with what is wrong), and nothing lands until a person merges it. `404 feature_off` without Git hosting. |

## API tokens

These routes need sign-in on: with sign-in off they answer `404` with `API tokens need sign-in, which is off on this server (auth.mode: none)`.

| Route | Access | Audit | What it does |
|---|---|---|---|
| `GET /api/v1/tokens` | `signed-in` | — | The caller's own tokens, without their values. |
| `POST /api/v1/tokens` | `signed-in` | `token.create` | Makes a token. Only from a signed-in browser session, never with another token (`403`). Body: `name`, `expires_in_days`, `role`, `projects` (Repository patterns), and the limits that make it narrow: `repositories` (`owner/name` or `owner/*`, hosted repositories) with `repo_access` (`read` or `write`), which make a token that can do nothing else (not combined with `projects`), and `source_ranges` (CIDR ranges or single addresses it may be used from; a request from elsewhere is refused with `403` and recorded). |
| `DELETE /api/v1/tokens/{id}` | `signed-in` | `token.revoke` | Revokes one of the caller's tokens. Answers `204`. |
| `GET /api/v1/tokens/limits` | `signed-in` | — | The longest a new token may last and the highest role it may have. |
| `GET /api/v1/service-accounts` | `admin` | — | The service accounts: non-person accounts that own tokens for automation. |
| `POST /api/v1/service-accounts` | `admin` | `service_account.create` | Makes one: `name`, `role` (`viewer`, the default, `operator` or `admin`), `description`. It has no password and no sign-in. Answers `201`. |
| `PATCH /api/v1/service-accounts/{name}` | `admin` | `service_account.update` | Changes `role` or switches it off or on (`disabled`); its tokens stop working while it is off. |
| `DELETE /api/v1/service-accounts/{name}` | `admin` | `service_account.delete` | Removes it and every token it owns. Answers `204`. |
| `GET /api/v1/service-accounts/{name}/tokens` | `admin` | — | The account's tokens, without their values. |
| `POST /api/v1/service-accounts/{name}/tokens` | `admin` | `token.create` | Makes a token for the account (the body is that of `POST /api/v1/tokens`; its role is at most the account's). From an administrator's signed-in session; from an administrator's API token only if `auth.tokens.service_accounts_from_tokens` is on (`403` otherwise); never from a service account's or an agent's token. |
| `GET /api/v1/repositories/{owner}/{name}/credentials` | `repo-admin` | — | Who can reach the repository: `people` (the access bindings that cover its path, with their roles) and `tokens` (unexpired tokens, service-account tokens included, limited to repositories whose list includes it). Deploy keys and mirrors have their own calls. |
| `POST /api/v1/repositories/{owner}/{name}/credentials` | `repo-admin` | `token.create` | One step: makes a token limited to this repository alone, `read` or `write` (`access`), with optional `source_ranges` and `expires_in_days`, for a service account made for the purpose (`repo-<owner>-<name>-<access>`). Shown once. From a signed-in session; from an administrator's API token only where `auth.tokens.service_accounts_from_tokens` is on. |
| `GET /api/v1/admin/tokens` | `admin` | — | Everyone's tokens. |
| `DELETE /api/v1/admin/tokens/{id}` | `admin` | `token.revoke` | Revokes anyone's token. Answers `204`. |

The create body:

```json
{"name": "deploy-script", "expires_in_days": 30, "role": "viewer", "projects": ["pay-*"]}
```

`name` is 1 to 100 characters. `expires_in_days` defaults to 90 and may be at most `auth.tokens.max_days` (default 365). `role` (`viewer`, `operator` or `admin`) and `projects` (at most 20 names or patterns) limit the token; see [Roles and permissions](roles.md#api-token-limits). The answer (`201`, `Cache-Control: no-store`) is the only time the value is shown:

```json
{"id": "tok_06gzddzevx4hx1awkvyg", "name": "deploy-script", "created_at": 1795140611807, "expires_at": 1797732611807, "last_used": 0, "role": "viewer", "projects": ["pay-*"], "token": "lw_…"}
```

`GET /api/v1/tokens/limits` answers `{"max_days": 365, "default_days": 90, "your_role": "operator"}`.

## Runners {#runners}

| Route | Access | Audit | What it does |
|---|---|---|---|
| `GET /api/v1/runners` | `any-viewer` | — | The runners that have contacted the server: `id`, `name`, `executor`, `version`, `last_seen`, `online`, their pool, labels and whether they are enrolled (with the key's fingerprint and age), and for launch runners their targets. |
| `GET /api/v1/runner-pools` | `any-viewer` | — | The runner pools (`runner_pools` in the configuration, and the default pool): name, kind, Repositories, events and whether the pool requires identity. When the [built-in runner pool autoscaler](../guide/scaling-runners.md) looks after a pool, a `scaling` object holds its target, replicas now and wanted, waiting steps, busy runners, the reason and whether this server is the one that changes the count. |
| `GET /api/v1/runner-join-tokens` | `signed-in` | — | The join tokens that are still usable, never their values. Needs the role `runner_admin` names. |
| `POST /api/v1/runner-join-tokens` | `signed-in` | `runner.join_token.create` | Makes a join token for a pool: `{"pool", "labels", "description", "max_uses", "ttl", "ephemeral"}` (`ttl` such as `1h`, the default; at most 7 days). Answers `201` with the value (`lwj_…`) in `token`, shown once: only its hash is stored. Needs the role `runner_admin` names. |
| `POST /api/v1/runner-join-tokens/{id}/revoke` | `signed-in` | `runner.join_token.revoke` | Revokes a join token. |
| `POST /api/v1/runners/{id}/revoke` | `signed-in` | `runner.revoke` | Revokes an enrolled runner: every server refuses it from then on, and the steps it held are queued again. |
| `POST /api/v1/runners/{id}/rotate` | `signed-in` | `runner.rotate` | Asks an enrolled runner to move to a new key at its next request. |

Making and revoking join tokens, and revoking and rotating runners, need the role that `runner_admin` names on every Repository (admin by default); the handlers check it after the access class. See [runners on other machines and clusters](../guide/runner-identity.md).

## Verifications and AI

| Route | Access | Audit | What it does |
|---|---|---|---|
| `GET /api/v1/runs/{id}/verifications` | `run-viewer` | — | A Flight's verifications: each interval's readings, the verdict and its reason in words, log clusters, and any explanation. |
| `GET /api/v1/verifications` | `signed-in` | — | Recent verifications of the Repositories the caller may see: `?environment=`, `?project=`, `?service=`, `?limit=`. |
| `GET /api/v1/runs/{id}/steps/{step}/verify/controls` | `run-viewer` | — | Whether the caller could mark the verification passed or failed now, and why not, in plain words. |
| `POST /api/v1/runs/{id}/steps/{step}/verify/override` | `run-operator` | `verification.override` | Marks a running or paused verification passed or failed, with a reason: `{"outcome", "reason"}` where `outcome` is `passed` or `failed`. On a protected environment the person who started the run may not mark it passed. |
| `GET /api/v1/health-sources` | `signed-in` | — | The health sources the caller's Repositories may use, by name, type and Repositories; never where they are or how they are reached. |
| `GET /api/v1/ai/models` | `signed-in` | — | The configured models the caller may use: name, limits and today's use, never endpoints or keys; and `server_can_explain`. |
| `GET /api/v1/runs/{id}/steps/{step}/explanations` | `run-viewer` | — | The explanations models gave of a failed step. |
| `POST /api/v1/runs/{id}/steps/{step}/explain` | `run-operator` | `step.explain` | Asks a configured model (`{"model"}`) to explain a failed step from its log tail, failed tests and findings, redacted. `409` when the server has no model or no key store for it. |

## Work tracking

Items, boards, sprints, charts, settings, the inbox and agents. Who may do what is decided by the store, not
by the route class: seeing work needs the viewer role on the Repository, changing it the operator role, and
settings, agent registration and imports the admin role (see [Roles and permissions](roles.md#work-tracking)).
A Project's work is open to people who may act on any of its Repositories; a Group's and the Organization's to people who
may act on any Repository. Scopes are written `project:owner/name`, `unit:name`, `organization` or `installation`.
Routes under `/api/v1/work/agent/` are the calls an agent makes with its `lwa_` token; the rest are for people (an agent
token is offered the item routes only for the work it holds). The guides are [tracking work](../guide/tracking-work.md),
[boards and sprints](../guide/boards-and-sprints.md), [work and code](../guide/work-and-code.md) and
[working with agents](../guide/working-with-agents.md).

| Route | Access | Audit | What it does |
|---|---|---|---|
| `GET /api/v1/work/items` | `signed-in` | — | Lists items you may see. `?scope=`, `?q=` (the [query language](work-queries.md)), `?sort=`, `?desc=true`, `?limit=`, `?offset=`, `?parent=`, `?repository=OWNER/NAME` (the repository's own work and the work tied to its code; the query term `repo:OWNER/NAME` does the same). Answers `{items, total, limit, offset}`; each item has `reactions` (`[{reaction, count, mine}]`). |
| `POST /api/v1/work/items` | `signed-in` | `work.create` | Creates an item: `{scope, type, title, body, state, priority, estimate, labels, assignees, parent, milestone, sprint, criteria, custom, confidential, …}`..  `201`. |
| `GET /api/v1/work/items/{ref}` | `signed-in` | — | One item with its comments count, links, code, criteria, claim and, once merged, [where the fix is running](../guide/work-and-code.md#where-the-fix-is-running). `{ref}` is `PAY-12`. `404` for one you may not see. |
| `PATCH /api/v1/work/items/{ref}` | `signed-in` | `work.update` | Changes fields, labels, assignees, criteria, state, parent, milestone, sprint, or watching. `expected_version` makes it fail with `409` if the item changed. The workflow and the agent rules apply. |
| `POST /api/v1/work/items/{ref}/rank` | `signed-in` | `work.rank` | Puts the item `top`, `bottom`, `before` or `after` another item of the same Repository (`{where, other}`). Not for agents. |
| `POST /api/v1/work/items/{ref}/move` | `signed-in` | `work.move` | Moves a card: `{state, before}`. The same call the drag, the menu and the keyboard make. |
| `POST /api/v1/work/items/{ref}/take-over` | `signed-in` | `work.take_over` | A person takes the item from an agent: the lease ends, the person is the assignee, the agent's branch stays. |
| `GET /api/v1/work/items/{ref}/history` | `signed-in` | — | The item's history, oldest first: who (person, agent or system), how, what changed. |
| `GET /api/v1/work/items/{ref}/comments` | `signed-in` | — | Comments, oldest first. |
| `POST /api/v1/work/items/{ref}/comments` | `signed-in` | `work.comment` | Adds a comment (`{body}`, up to 64 KiB); `@name` tells that person. |
| `PUT /api/v1/work/items/{ref}/reactions/{reaction}` | `signed-in` | `work.react` | Makes your reaction to an item; `{reaction}` is `thumbs_up`, `thumbs_down`, `laugh`, `hooray`, `confused`, `heart`, `rocket` or `eyes`. One of each per person; again is no change. Anyone who can see the item may; an agent may not. Answers `{reactions: [{reaction, count, mine}]}`. |
| `DELETE /api/v1/work/items/{ref}/reactions/{reaction}` | `signed-in` | `work.react` | Takes your reaction back. |
| `PUT /api/v1/work/comments/{id}/reactions/{reaction}` | `signed-in` | `work.react` | The same for a comment. Comments carry `reactions` in their list. |
| `DELETE /api/v1/work/comments/{id}/reactions/{reaction}` | `signed-in` | `work.react` | Takes your reaction to a comment back. |
| `GET /api/v1/work/items/{ref}/time` | `signed-in` | — | The time logged on an item: `{entries, total_minutes, by_person, running, estimate, estimate_unit, remaining_hours, note}`. `remaining_hours` is the estimate less the logged time when the level's estimate is in hours (negative: over); with points there is none and `note` says why. Whoever can see the item sees it. |
| `POST /api/v1/work/items/{ref}/time` | `signed-in` | `work.time_log` | Adds an entry for you: `{minutes (1 to 1440), day (default today, not a day to come), note (500 bytes)}`. `201`. Needs the right to change work in the item's scope; an agent does not log. |
| `POST /api/v1/work/items/{ref}/timer` | `signed-in` | `work.timer_start` | Starts your timer on the item. One running timer per person: a second is `409` naming the first. `201`. |
| `GET /api/v1/work/timer` | `signed-in` | — | Your running timer: `{"timer": {item, started_at, seconds}}`, or `{"timer": null}`. |
| `POST /api/v1/work/timer/stop` | `signed-in` | `work.timer_stop` | Stops your timer (`{note}` optional) and keeps whole minutes, at least one and at most a day; a timer left longer counts for a day and the entry says `capped`. `404` when none runs. |
| `PATCH /api/v1/work/time/{id}` | `signed-in` | `work.time_edit` | Changes `minutes`, `day` or `note` of your own finished entry. `403` for another person's. |
| `DELETE /api/v1/work/time/{id}` | `signed-in` | `work.time_delete` | Deletes your own entry, or discards your running timer. |
| `GET /api/v1/work/time` | `signed-in` | — | Logged time over the items you may see: `?person=` (a name, or `me`), `?from=` and `?to=` (days, inclusive), `?scope=`. Answers `{entries, total_minutes, people: [{who, minutes, items}], truncated}`; at most 20,000 entries. |
| `GET /api/v1/work/time/export` | `signed-in` | — | The same entries as `text/csv` (`day,person,item,title,minutes,hours,kind,note`), as an attachment; a cell a spreadsheet could read as a formula starts with an apostrophe. |
| `GET /api/v1/work/items/{ref}/decision` | `signed-in` | — | A decision record (an item of type `decision`): `{item, title, status (proposed, accepted or superseded), answer, decided_by, decided_at, superseded_by, supersedes, decides, pulls, blocks}`. `400` for an item of another type. |
| `POST /api/v1/work/items/{ref}/decision/accept` | `signed-in` | `work.decision_accept` | A person who may change work at the level answers a proposed decision: `{answer}` (1 to 4000 bytes). The answer, who and when are kept and the item is finished. `409` when it is already decided; an agent is refused. |
| `POST /api/v1/work/items/{ref}/decision/supersede` | `signed-in` | `work.decision_supersede` | Says an accepted decision is replaced by another accepted one: `{by}`. Never itself, never a proposal, never a loop. |
| `GET /api/v1/work/decisions` | `signed-in` | — | The decision records you may see: `?scope=`, `?repository=OWNER/NAME`, `?status=`. Answers `{items: [{item, title, status, answer, decided_by, decided_at, superseded_by}]}`. |
| `PATCH /api/v1/work/comments/{id}` | `signed-in` | `work.comment_edit` | The author edits a comment; the earlier text is kept. |
| `GET /api/v1/work/comments/{id}/edits` | `signed-in` | — | The earlier texts of a comment, oldest first. |
| `GET /api/v1/work/items/{ref}/links` | `signed-in` | — | Links to other items (blocks, relates, duplicates), both directions, hiding items you may not see. |
| `POST /api/v1/work/items/{ref}/links` | `signed-in` | `work.link` | Adds a link `{kind, to}`. `400` for a cycle of `blocks`, which names the chain; `409` for a link that exists. |
| `DELETE /api/v1/work/links/{id}` | `signed-in` | `work.unlink` | Removes a link. |
| `GET /api/v1/work/items/{ref}/code` | `signed-in` | — | The commits, branches, pull requests and runs tied to the item. |
| `POST /api/v1/work/items/{ref}/code` | `signed-in` | `work.code_link` | Ties a `{kind, repo, ref, title, state}` to the item; the same kind, repository and reference updates it. |
| `GET /api/v1/work/items/{ref}/delivery` | `signed-in` | — | Where the item's merged change is running, per environment, from real deployments, with a sentence. `null` before anything merged. |
| `GET /api/v1/work/items/{ref}/attachments` | `signed-in` | — | The files on the item (name, type, size, SHA-256, kind, who, when). |
| `POST /api/v1/work/items/{ref}/attachments` | `signed-in` | `work.attach` | Adds a file (up to 10 MB; 50 an item). `kind` is `file`, `transcript` or `evidence`. |
| `GET /api/v1/work/attachments/{id}` | `signed-in` | — | One file, as a download (PNG, JPEG, GIF, WebP and plain text may be shown in a page; `?download=1` forces a download). Sniffing is off. |
| `GET /api/v1/work/views` | `signed-in` | — | Saved queries you may use: yours, and shared ones. |
| `POST /api/v1/work/views` | `signed-in` | `work.view_save` | Saves a query under a name `{scope, name, query, shared}`. |
| `DELETE /api/v1/work/views/{id}` | `signed-in` | `work.view_delete` | Deletes a view of yours. |
| `GET /api/v1/work/by-code` | `signed-in` | — | The items tied to a commit, pull request or branch: `?kind=&repo=&ref=`. |
| `GET /api/v1/work/board` | `signed-in` | — | The board of a scope: a column for each state, items in backlog order, over-limit warnings. `?scope=`, `?q=`, `?lanes=assignee, epic or priority`, `?sprint=` (a name, or `active`). |
| `GET /api/v1/work/milestones` | `signed-in` | — | Milestones of a scope with their progress. |
| `POST /api/v1/work/milestones` | `signed-in` | `work.milestone_create` | Creates a milestone `{scope, title, description, due_at}`. |
| `PATCH /api/v1/work/milestones/{id}` | `signed-in` | `work.milestone_update` | Changes a milestone, or closes it. |
| `GET /api/v1/work/sprints` | `signed-in` | — | Sprints of a scope, newest first, with committed, completed and added work and capacity advice. |
| `POST /api/v1/work/sprints` | `signed-in` | `work.sprint_create` | Plans a sprint `{scope, name, goal, start_at, end_at, capacity}`. |
| `GET /api/v1/work/sprints/{id}` | `signed-in` | — | One sprint with its numbers. |
| `PATCH /api/v1/work/sprints/{id}` | `signed-in` | `work.sprint_update` | Changes a planned or active sprint's name, goal, dates or capacity. |
| `POST /api/v1/work/sprints/{id}/start` | `signed-in` | `work.sprint_start` | Starts a planned sprint and records what it committed to. One sprint of a scope is active. Not for agents. |
| `POST /api/v1/work/sprints/{id}/complete` | `signed-in` | `work.sprint_complete` | Completes the active sprint; `{carry_to}` names the sprint unfinished items move to (none returns them to the backlog). Not for agents. |
| `GET /api/v1/work/sprints/{id}/burndown` | `signed-in` | — | The burndown of a sprint, day by day. |
| `GET /api/v1/work/charts/velocity` | `signed-in` | — | What the last completed sprints committed to and completed, and the average. |
| `GET /api/v1/work/charts/flow` | `signed-in` | — | The cumulative flow: items in each state each day (`?days=`, 30 by default). |
| `GET /api/v1/work/charts/times` | `signed-in` | — | Lead and cycle time of the work finished in the last `?days=` (90 by default): median, 85th percentile, mean, a histogram and each item. |
| `GET /api/v1/work/roadmap` | `signed-in` | — | Epics, milestones and sprints of a scope with dates and progress (draw them as bars, or read them as a table). |
| `GET /api/v1/work/release-notes` | `signed-in` | — | The work finished between `?since=` and `?until=`, grouped by type, with a Markdown text. |
| `GET /api/v1/work/settings` | `signed-in` | — | The settings of a level, those in force after inheritance, the autonomy policy and where it comes from, and whether you may change them. See the [work format](work-format.md#settings). |
| `PUT /api/v1/work/settings` | `signed-in` | `work.settings` | Replaces the settings of one level `{scope, settings}`. Needs a person who maintains it; loosening what agents may do needs a reason. |
| `GET /api/v1/work/inbox` | `signed-in` | — | Your inbox entries, newest first (`?unread=true`), and the unread count. |
| `POST /api/v1/work/inbox/read` | `signed-in` | `work.inbox_read` | Marks entries read by id, or all of them. |
| `GET /api/v1/work/home` | `signed-in` | — | What Home shows about work: yours, and what agents did for you and what waits for your review. |
| `GET /api/v1/work/agents` | `signed-in` | — | The agents you may see, with what each holds, took today and has waiting. |
| `POST /api/v1/work/agents` | `signed-in` | `work.agent_create` | Registers an agent and answers its token **once**. Needs a person who maintains the scope; `403` for anyone else. `201`. |
| `GET /api/v1/work/agents/{name}` | `signed-in` | — | One agent. |
| `PATCH /api/v1/work/agents/{name}` | `signed-in` | `work.agent_update` | Changes an agent's Repositories, types, labels, limits, budgets, model, class or owner, or switches it off (`disabled`): its token stops working at once and what it holds returns to Ready. |
| `DELETE /api/v1/work/agents/{name}` | `signed-in` | `work.agent_delete` | Deletes an agent. |
| `POST /api/v1/work/agents/{name}/rotate-token` | `signed-in` | `work.agent_rotate` | Replaces the token and answers the new one once; the old one stops working. |
| `GET /api/v1/work/agents/{name}/actions` | `signed-in` | — | What the agent did lately: claims, heartbeats, hand-backs, reviews. |
| `GET /api/v1/work/spend` | `signed-in` | — | What agents reported spending: each agent over 24 hours against its budget, each Repository over all time, and the costliest items. |
| `POST /api/v1/work/autonomy/clear-pause` | `signed-in` | `work.autonomy_clear_pause` | A person who maintains the scope lets autonomy resume `{scope, reason}`. |
| `GET /api/v1/work/samples` | `signed-in` | — | Merges an agent approved that were flagged for a person to look at, those not yet looked at unless `?all=true`. |
| `POST /api/v1/work/samples/{id}/complete` | `signed-in` | `work.sample_complete` | Records that a maintainer looked at a flagged merge. |
| `GET /api/v1/work/agent/me` | `signed-in` | — | For an agent token: who the agent is, its limits and what it holds. |
| `GET /api/v1/work/agent/queue` | `signed-in` | — | For an agent token: what waits for it, in order (`?limit=`). |
| `POST /api/v1/work/agent/claim` | `signed-in` | `work.agent_claim` | For an agent token: takes the named item, or the next, on a lease (`{item, lease_seconds, note}`). `409` when a limit or a budget is reached or the item is held. |
| `POST /api/v1/work/agent/items/{ref}/heartbeat` | `signed-in` | `work.agent_heartbeat` | For an agent token: extends the lease; `409` when it has run out. |
| `POST /api/v1/work/agent/items/{ref}/hand-back` | `signed-in` | `work.agent_hand_back` | For an agent token: gives the item back to Ready with a reason (required). |
| `POST /api/v1/work/agent/items/{ref}/request-review` | `signed-in` | `work.agent_request_review` | For an agent token: moves the item to In review, ends the lease and tells the people concerned. It never finishes the item. |
| `POST /api/v1/work/agent/items/{ref}/usage` | `signed-in` | `work.agent_usage` | For an agent token: reports tokens, cents and seconds used; the answer says when a budget is used up. |
| `POST /api/v1/work/agent/pull-review` | `signed-in` | `work.agent_pull_review` | For an agent token: stores a structured review of a pull request; whether it counts as an approval depends on the policy and the reviewer's independence. |
| `GET /api/v1/work/pull-reviews` | `signed-in` | — | The agents' reviews of a pull request (`?repo=&pull=`), each with whether it counts and, if not, why. |
| `POST /api/v1/work/import/stories` | `signed-in` | `work.import_stories` | Imports epics and stories from the [stories JSON](work-format.md#stories-json) shape; `preview` and `update`. |
| `POST /api/v1/work/import/archive` | `signed-in` | `work.import_archive` | Promotes a repository's read-only archive into live items; `preview` counts only. |
| `GET /api/v1/work/proposals` | `signed-in` | — | The groups of findings analyzers proposed at a scope (`?scope=&state=`), each with its state, severity, open count, item and occurrences. |
| `POST /api/v1/work/proposals` | `signed-in` | `work.propose` | An analyzer's batch (`{scope, source, run_id, report_url, complete, proposals}`): grouped by group key, capped, and held for a review unless the level lets the source file without one. Not for agent tokens. |
| `POST /api/v1/work/proposals/accept` | `signed-in` | `work.proposal_accept` | Opens the items of proposed groups (`{scope, source, groups, edits}`), each with a checklist; `edits` changes a title, body or priority first. |
| `POST /api/v1/work/proposals/dismiss` | `signed-in` | `work.proposal_dismiss` | Dismisses proposed groups with a reason (required); the findings are remembered and not proposed again. |
| `POST /api/v1/work/proposals/merge` | `signed-in` | `work.proposal_merge` | Joins proposed groups of one source into the group named in `into`. |
| `POST /api/v1/work/health` | `signed-in` | `work.health` | Checks a hosted repository (`{repository}`) for a README, license, owners file, pipeline file, protected default branch and tests, and proposes what is missing as one group. |

## Projects and the inventory {#squadrons-and-the-inventory}

Projects as application services, their components, the CMDB connection, changes, incidents and the evidence pack; see [Projects as application services](../guide/projects.md).

| Route | Access | Audit | What it does |
|---|---|---|---|
| `GET /api/v1/inventory` | `signed-in` | — | The Projects as application services: owner, support group, business application, CMDB id, PCI scope, how many Repositories and components, health; the business applications; the CMDB connection; how many components no Project holds and how many differences wait. Makes the built-in inventory first when it is over ten minutes old. |
| `GET /api/v1/units/{name}/inventory` | `signed-in` | — | One Project's inventory: facts, components (those of Repositories the caller may read), the table of what is launched in each environment and where a component may not launch, Flights in the air, Clearances, changes, incidents, the change failure rate and the delivery measures of the last 90 days. |
| `PUT /api/v1/units/{name}/service` | `signed-in` | `inventory.service.set` | Sets `owner`, `support_group`, `business_application`, `cmdb_id`, `pci_scope` and `organization` (a field left out stays). An administrator or the Project's owner; only an administrator changes `pci_scope`; `409` if another Project has the application service id. |
| `GET /api/v1/inventory/components` | `signed-in` | — | The components with their Projects, home, CMDB id and allowed environments; `project` limits to one Project, `unassigned=1` to those no Project holds, `pending=1` to the links waiting for confirmation (with `project`, one Project's). A caller sees only components of repositories they may read. |
| `PUT /api/v1/inventory/components/{id}` | `signed-in` | `inventory.component.set` | Sets `cmdb_id` and `allowed_environments` (names or patterns; an empty list removes the limit). An administrator or the owner of its home Project. A Launch of its Repository to another environment fails at the deploy step. |
| `POST /api/v1/inventory/components/{id}/assign` | `signed-in` | `inventory.component.assign` | `{"project", "home"}` puts a component under a Project. An administrator or that Project's owner. |
| `POST /api/v1/inventory/components/{id}/confirm` | `signed-in` | `inventory.component.confirm` | `{"project"}` counts a link that a repository's file or a rule proposed; until then it waits. An administrator or the Project's owner, who must be able to read the repository. |
| `POST /api/v1/inventory/components/{id}/unassign` | `signed-in` | `inventory.component.unassign` | `{"project"}` takes it out and keeps rules and files from putting it back. |
| `GET /api/v1/inventory/components/{id}/suggestions` | `signed-in` | — | The Projects a component might belong to, best first, each with its reason. |
| `GET /api/v1/inventory/rules` | `signed-in` | — | The assignment rules. |
| `POST /api/v1/inventory/rules` | `admin` | `inventory.rule.add` | `{"kind": cmdb, topic or name, "pattern", "project"}`; evaluated at once. Answers the rule and what the refresh did. |
| `DELETE /api/v1/inventory/rules/{id}` | `admin` | `inventory.rule.delete` | Stops a rule; what it assigned stays. |
| `GET /api/v1/inventory/connection` | `admin` | — | The provider in charge, its settings (never its credentials), whether credentials are kept, and the last sync. |
| `PUT /api/v1/inventory/connection` | `admin` | `inventory.connection.set` | `{"provider": builtin, servicenow, rest or code, "config", "secret"}`. Checked before it is saved (transforms compile, the address passes the egress allow-list); the secret is sealed under the root key. |
| `POST /api/v1/inventory/sync` | `admin` | `inventory.sync` | Refreshes the built-in inventory and, with a CMDB in charge, reads it and creates what it lacks. Never overwrites; answers counts, notes and the differences left. |
| `GET /api/v1/inventory/services` | `admin` | — | The application services the CMDB holds, each with the Project it is bound to. |
| `POST /api/v1/inventory/import` | `admin` | `inventory.import` | `{"cmdb_id", "name"}` makes a Project from an application service and binds it. |
| `GET /api/v1/inventory/conflicts` | `admin` | — | The differences a sync left alone (`all=1` includes the dealt-with). |
| `POST /api/v1/inventory/conflicts/{id}/resolve` | `admin` | `inventory.conflict.resolve` | Marks a difference as dealt with. |
| `POST /api/v1/units/{name}/changes` | `signed-in` | `inventory.change.add` | Ties a change record to the Project; `file: true` opens it in the CMDB in charge. An administrator or the owner. |
| `POST /api/v1/units/{name}/incidents` | `signed-in` | `inventory.incident.add` | Ties an incident to the Project, a component and the change it was likely caused by; `file: true` opens it in the CMDB in charge. |
| `POST /api/v1/inventory/incidents/{id}/close` | `signed-in` | `inventory.incident.close` | Closes an incident. An administrator or the owner of its Project. |
| `POST /api/v1/changes/{id}/approve` | `signed-in` | `change.approve` | Gives a Clearance on a change that waits for one (`{"comment"}` is optional). The caller needs the operator role on the change's Repository in its Environment, must be one the policy names for the stage (the approvers, or the board for a high risk), and must not be the person who made the change: its starter or any commit author, matched by name or e-mail, unless the Organization has one person and the Project is not in card-data scope. A person decides once. The answer says how many Clearances it has and whether it is done; the last one lets the Launch go on. |
| `POST /api/v1/changes/{id}/reject` | `signed-in` | `change.reject` | Refuses the Clearance; the Launch ends and the change is cancelled with the result `rejected`. Same people as `approve`, and the author may refuse. |
| `POST /api/v1/changes/{id}/cancel` | `signed-in` | `change.cancel` | `{"reason"}` withdraws a change that waits for a Clearance; its Launch ends. |
| `POST /api/v1/changes/{id}/emergency` | `signed-in` | `change.emergency` | `{"reason"}` (required) makes a change that waits (for a Clearance, a window or a freeze) an emergency: the Launch goes on at once and a review must follow. Only an administrator may (`403` for anyone else); who declared it is recorded, and lifting a freeze is told through the `change.break_glass` notification event. `409` for a change that is not waiting. |
| `POST /api/v1/changes/{id}/review` | `signed-in` | `change.review` | `{"note"}` records the review an emergency change needs, by someone who did not make it. `GET /api/v1/changes?overdue_review=1` lists the emergency changes nobody reviewed within the policy's time. |
| `GET /api/v1/change-policy` | `signed-in` | — | The Organization's change policy: its risk rules (each a name, a weight and a CEL condition), the thresholds (30 and 60 by default), who may give a Clearance, the board, and the names a condition may use, with the defaults filled in. |
| `PUT /api/v1/change-policy` | `admin` | `change.policy.set` | Replaces the policy. Every condition is checked as CEL before it is saved; a weight is 0 to 100; `medium_at` is below `high_at`. |
| `GET /api/v1/change-templates` | `signed-in` | — | The standard changes (pre-approved kinds of change) as last read from Git. |
| `GET /api/v1/change-calendar` | `signed-in` | — | Changes by day with the Environments' windows and freezes: `from` and `to` (dates; default the last week and the next 30 days, at most 400 days), `environment` and `project` narrow it. It holds each Environment with its tier, change setting, window and whether a Launch could go there now (`hold`), the freezes that overlap, and the changes made in the span or still going on, of Repositories the caller may read. |
| `GET /api/v1/change-freezes` | `signed-in` | — | The freezes that have not ended. |
| `POST /api/v1/change-freezes` | `admin` | `change.freeze.add` | `{"environment" (empty: every one), "starts_at", "ends_at", "reason"}` (dates or times): Launches to the Environment wait while it lasts. |
| `DELETE /api/v1/change-freezes/{id}` | `admin` | `change.freeze.delete` | Lifts a freeze; the Launches it held go on at once. |
| `GET /api/v1/incidents` | `signed-in` | — | Incidents, newest first. `project`, `repository`, `state` (`open`, `mitigated`, `resolved`), `open=1`, `drafts=1`, `from`, `to` and `limit` narrow it. A caller sees the incidents of Repositories they may read. See [Incidents](../guide/incidents.md). |
| `POST /api/v1/incidents` | `signed-in` | `incident.declare` | `{"project" or "repository", "title", "severity" (P1 to P4, P3 by default), "environment", "detail"}` declares an incident and looks for its likely cause at once. The operator role on the Repository, or the Project's owner or an administrator. |
| `GET /api/v1/incidents/{id}` | `signed-in` | — | One incident with its timeline, the changes suggested or tied as its cause (each with a score), the time to restore once resolved, and under `rollback` what one tap of rolling back would do. `404` for an incident that is not there and for one the caller may not read. |
| `POST /api/v1/incidents/{id}/confirm` | `signed-in` | `incident.confirm` | Makes a draft incident real. |
| `POST /api/v1/incidents/{id}/link` | `signed-in` | `incident.link` | `{"change"}` confirms a change as the likely cause. It must be a Launch of the same Repository made before the incident opened; it counts as a failure. |
| `POST /api/v1/incidents/{id}/mitigate` | `signed-in` | `incident.mitigate` | Says the harm has stopped. |
| `POST /api/v1/incidents/{id}/resolve` | `signed-in` | `incident.resolve` | `{"note"}` ends the incident; the time from its opening is its time to restore. |
| `POST /api/v1/incidents/{id}/rollback` | `signed-in` | `incident.rollback` | Starts a rollback to the Launch before the change that caused the incident, when that change is what its Environment runs now; answers the rollback's run. It needs the operator role on the Environment and goes through the same checks as `POST /api/v1/projects/{name}/rollbacks`. It is never started by itself. |
| `GET /api/v1/units/{name}/evidence` | `signed-in` | `inventory.evidence.export` | An evidence pack for `from` and `to` (dates; at most 400 days, default 90): a zip with a manifest of hashes (default) or `format=ndjson`. An administrator or the Project's owner. |
| `GET /api/v1/changes` | `signed-in` | — | Change records, newest first, each with its Project, Repository, Environment, version, type, state, risk and result. `project`, `repository`, `environment`, `state`, `open=1`, `from` and `to` (milliseconds) and `limit` narrow it. A caller sees the changes of Repositories they may read. See [Changes](../guide/changes.md). |
| `GET /api/v1/changes/{id}` | `signed-in` | — | One change with its evidence, the reasons for its risk and its timeline. `404` for a change that is not there and for one the caller may not read. |

## MCP

| Route | Access | Audit | What it does |
|---|---|---|---|
| `POST /mcp` | `public` | — | The [MCP](../guide/agents.md) endpoint (Streamable HTTP, stateless). The handler checks the `Origin`, the token (`Authorization: Bearer lw_…`, or the sign-in provider's access token when `mcp.oauth` is set) and the per-token limits; session cookies are not accepted. Changes made through a tool are audited under the tool's own action, with `via MCP` in the detail. `404` when `mcp.enabled` is false. |
| `GET /mcp` | `public` | — | Answers `405`: the server keeps no sessions and has no event stream. |
| `DELETE /mcp` | `public` | — | Answers `405`: there is no session to end. |
| `GET /.well-known/oauth-protected-resource/mcp` | `public` | — | OAuth 2.0 Protected Resource Metadata (RFC 9728) for `/mcp`. `404` unless `mcp.oauth.resource` is set. |

## Audit log {#audit-trail}

| Route | Access | Audit | What it does |
|---|---|---|---|
| `GET /api/v1/audit` | `admin` | — | The audit log, newest first. |
| `GET /api/v1/archive` | `any-viewer` | — | Archived runs (pruned runs kept as a bundle) of the Repositories the caller may see, newest first; filters `project`, `status`, `branch`, `tag`, `actor`, `commit` (prefix), `pipeline_file`, `from`, `to`, `before`, `limit`. |
| `GET /api/v1/archive/{id}` | `any-viewer` | — | One archived run read from its bundle: the Flight (run), events, test summaries, audit entries and the log line counts per step. |
| `GET /api/v1/archive/{id}/logs` | `any-viewer` | — | A step's log lines from the bundle: `step`, `attempt`, `after`, `limit`, `q`. |
| `GET /api/v1/archive/{id}/bundle` | `any-viewer` | — | The bundle as NDJSON (the audit log entries about the Flight only as their IDs and hashes, unless the caller is an administrator), or with `raw=1`, for administrators, the gzip file as stored; the header `X-Bundle-Digest` has its SHA-256. |
| `PUT /api/v1/runs/{id}/keep` | `run-operator` | `run.keep` | Keeps a run for good so it is never pruned (`{"kept": false}` stops). |
| `GET /api/v1/log-search` | `any-viewer` | — | Streams, as NDJSON, the lines of recent Flights' logs that contain `q`, bounded by `days`, `max_runs` and `max_matches`; the last line has the totals. |
| `GET /api/v1/history/preview` | `admin` | — | Says what pruning would remove now (Flights past their retention that nothing protects, audit entries past theirs) and why nothing would be, without removing anything. |
| `GET /api/v1/history/policy` | `admin` | — | How long runs and audit entries are kept, whether runs are archived, and the Repositories that keep runs longer. |
| `PUT /api/v1/history/policy` | `admin` | `history.policy.set` | Changes it: `run_days`, `archive`, `audit_days`, `pruning`; with `project`, only `run_days`, longer than the installation's (0 removes). |
| `GET /api/v1/audit/export` | `admin` | — | Streams the audit log as NDJSON, oldest first, each entry with its hash and the hash before it; `from` and `to` bound it. |
| `GET /api/v1/audit/verify` | `admin` | — | Checks the audit log's hash chain and names the first entry that breaks it. |

Filter with `?user=`, `?project=`, `?action=`, `?from=` and `?to=` (Unix milliseconds); page with `?before=` and `?limit=`:

```json
{"entries": [{"id": 11, "at": 1795140189526, "user": "dana", "source": "127.0.0.1", "action": "run.draft", "project": "demo-lib-app", "target": "run_06gzdcbxc5pnfzy16300", "outcome": "ok", "detail": "draft run #1 of main at 029559c9, pipeline sha256:3384…"}], "next_before": 0}
```

The **Audit** column of the tables on this page names the action each call records. Calls in the [Access classes](#access-classes) other than `public` and `runner` that change something are recorded whether they are allowed, refused (`denied`) or fail (`failed`). Every action is described in [Events and audit log](events.md).

## Live stream

| Route | Access | Audit | What it does |
|---|---|---|---|
| `GET /api/v1/stream` | `signed-in` | — | Live changes, as server-sent events. |

The answer is `text/event-stream`. It starts with `retry: 2000` and the comment `: connected`, sends `: ping` every 15 seconds, and one event per change:

```text
event: run
data: {"id":"run_…","project":"demo-app","number":3,"status":"running",…}
```

Without parameters it sends `run` events (test reports) of the Repositories the caller may see. With `?run=<id>` it sends only that run's changes, including its log lines. With sign-in on, the session or token is checked again at every ping, and the stream ends when it is no longer valid. A client that falls behind is disconnected: reconnect and fetch again. Proxies must not buffer this route (the server sends `X-Accel-Buffering: no`). The message types are listed in [Events and audit log](events.md).

```sh
curl -N http://127.0.0.1:8080/api/v1/stream
```

## Webhooks

Webhook routes need no session or token. A caller proves itself with a secret the Repository's configuration names (an environment variable or a file). A caller that cannot prove itself, a Repository without the hook, and an unknown Repository all get the same answer, `404 {"error": "not found"}`. Refused calls count towards the [failure limit](#too-many-failures) and are recorded in the audit log.

| Route | Access | Audit | What it does |
|---|---|---|---|
| `POST /api/v1/projects/{name}/git-hook` | `public` | — | A Git host's push or pull-request webhook: makes the server poll the Repository at once. Recorded as `webhook.git`. |
| `POST /api/v1/projects/{name}/webhooks/{trigger}` | `public` | — | Starts a run of a pipeline's webhook trigger, with inputs mapped from the JSON body. Recorded as `webhook.run`. |

**Git hook.** Configure `git_webhook: { kind, secret_env }` on the Repository. The server checks each call the way its host signs it:

| `kind` | Checked header | Delivery ID |
|---|---|---|
| `github` (default) | `X-Hub-Signature-256: sha256=<HMAC-SHA256 of the body>` | `X-GitHub-Delivery` |
| `gitea`, `forgejo` | `X-Gitea-Signature` or `X-Forgejo-Signature`: hex HMAC-SHA256 of the body | `X-Gitea-Delivery` or `X-Forgejo-Delivery` |
| `gitlab` | `X-Gitlab-Token` equal to the secret | `X-Gitlab-Event-UUID` or `X-Gitlab-Webhook-UUID` |

It answers `202` with `{"status": "polling"}`; `{"status": "already received"}` for a delivery ID seen before; `{"status": "ignored", "event": "…"}` for an event that cannot move a ref. The body may be up to 25 MiB. The poll stays the source of truth: a call only makes it happen sooner.

**Webhook trigger.** The pipeline declares the trigger, and the Repository's configuration names its secret under `webhooks: { <trigger>: { token_env } }` or `{ hmac_secret_env }`. A caller sends either:

- `Authorization: Bearer <token>`, or
- `X-Launchway-Timestamp: <Unix seconds>` and `X-Launchway-Signature: sha256=<hex HMAC-SHA256 of "<timestamp>.<body>">`, with a timestamp within five minutes. A signed request is accepted once; a repeat answers `409`.

The body is JSON of at most 64 KiB. `Idempotency-Key: <up to 200 printable characters>` makes a repeated call answer `200` with the run the first call started, and the header `Idempotent-Replayed: true`. A new Flight answers `201` with the Flight. See [Pipeline reference](pipeline.md).

## Runner API {#runner-api}

The routes under `/api/runner/v1/` are for Launchway runners only. People and scripts never call them. They are authenticated by `Authorization: Bearer <token>`: the shared runner token (`LAUNCHWAY_RUNNER_TOKEN`, or the token the server keeps in its database), or a launch runner pool's own token (`runner_pools` in the server configuration). Any other token answers `401 {"error": "a valid runner token is required"}`. All runner connections are outbound from the runner to the server.

In outline, a runner long-polls for work (`lease`), says the step started (`start`), reports while it runs (`heartbeat`, `logs`; the answer says whether the step was canceled), uploads and fetches artifacts in chunks, and reports how the step ended (`finish`). A runner that stops says so (`leave`), so that others can take over its work at once. Launch runners, which hold a pool's token, take only launch and roll back work, watch the deployments of their targets and report what they observe, and carry out people's deployment commands. The shared token cannot take launch work, and a pool's token can take nothing else (`403`).

| Route | Access | Audit | What it does |
|---|---|---|---|
| `POST /api/runner/v1/lease` | `runner` | — | Waits up to 50 seconds for a step to run; `204` if none. |
| `POST /api/runner/v1/start` | `runner` | — | The leased step has started. |
| `POST /api/runner/v1/heartbeat` | `runner` | — | The step is still running; answers whether it was canceled. A lost lease answers `410`. |
| `POST /api/runner/v1/logs` | `runner` | — | Appends log lines. With `offset` (how many lines of the step attempt came before the batch) it is safe to repeat: lines the server has are skipped, and a batch that starts beyond what the server has is answered `409` with `received`, the count it has. |
| `POST /api/runner/v1/finish` | `runner` | — | How the step ended, with its outputs and report files (`413` if larger than the server accepts). Safe to repeat: a result sent again for a lease that already finished answers success and records nothing more. |
| `POST /api/runner/v1/runs` | `runner` | — | The state of runs the runner holds work for (at most 5000 per call). |
| `POST /api/runner/v1/warm` | `runner` | — | The images worth keeping ready on a runner that has `warm.images` on: `{"images": [{"ref", "why"}]}`, those that waiting steps need (`why`: `queued` or `upcoming`) and its pool's most used (`popular`), at most the `limit` it sends. See [Fast start](../guide/fast-start.md). |
| `POST /api/runner/v1/leave` | `runner` | — | The runner is shutting down. |
| `POST /api/runner/v1/artifacts/begin` | `runner` | — | Starts uploading an artifacts. A call carrying an `Idempotency-Key` header (as do the begin and commit calls of artifacts and caches, the finish call and `deploy/command-done`) that is made again with the same key gets the first answer, marked `Idempotent-Replayed: true`, and nothing is done twice; the answer is kept for seven days. |
| `PUT /api/runner/v1/artifacts/chunk` | `runner` | — | Uploads one chunk of a file. |
| `POST /api/runner/v1/artifacts/commit` | `runner` | — | Finishes an artifacts upload. |
| `POST /api/runner/v1/artifacts/download` | `runner` | — | Fetches a file of an artifacts for a step's `fetch:`. |
| `POST /api/runner/v1/caches/lookup` | `runner` | — | Asks for the entry a step with a `cache:` should restore: the exact key in the Flight's own scope and then the default scope, or with `fallback: latest` the newest entry of the name and platform. Answers `{"entry"}` or nothing, with a `reason` when caching is off. |
| `POST /api/runner/v1/caches/begin` | `runner` | — | Declares an entry to save (name, key, platform, size, SHA-256). `{"exists": true}` when an entry with that key is kept already (entries are never changed) or being saved by another Flight; `403` when the policy or the Flight's scope forbids saving, `413` when the entry is over the limits or does not fit the Repository's quota. The entry's bytes count against the quota from here, ending the Repository's least recently used entries to make room (those of pull requests and branches first) and reported as `evicted`. |
| `PUT /api/runner/v1/caches/chunk` | `runner` | — | Uploads one chunk of an entry. It is its own route, not the artifacts', because an entry is one archive with rows and limits of its own. |
| `POST /api/runner/v1/caches/commit` | `runner` | — | Keeps an entry whose bytes have all arrived. |
| `POST /api/runner/v1/caches/download` | `runner` | — | Restores an entry the step's lookup may return, from an offset. |
| `POST /api/runner/v1/caches/discard` | `runner` | — | Ends an entry the runner proved damaged (its bytes are not what they were saved as, or not an archive Launchway made), so that the next Flight saves a good one. Entries are never changed, so without it a damaged one would fail every restore until it fell idle. Only an entry the step's own lookup may return. |
| `POST /api/runner/v1/deploy/lease` | `runner` | — | A launch runner waits for launch or roll back work for its targets. |
| `POST /api/runner/v1/deploy/watch` | `runner` | — | A launch runner learns which deployments to watch. |
| `POST /api/runner/v1/deploy/observe` | `runner` | — | A launch runner reports what it observes of them. |
| `POST /api/runner/v1/deploy/commands` | `runner` | — | A launch runner waits for people's deployment commands. |
| `POST /api/runner/v1/deploy/command-done` | `runner` | — | A launch runner reports how a command went. |
| `POST /api/runner/v1/deploy/config-jobs` | `runner` | — | A deploy runner asks for application configuration to deliver to one of its targets, or, with none waiting, for a look at what a cluster holds (to find drift); `204` when there is none. |
| `POST /api/runner/v1/deploy/config-done` | `runner` | — | A deploy runner reports a delivery (or a look) and what the cluster holds. |
| `POST /api/runner/v1/deploy/verify/lease` | `runner` | — | A launch runner waits for a verification of its targets to run. |
| `POST /api/runner/v1/deploy/pull-request` | `runner` | — | A launch runner opens, or asks about, the pull request of a deployment that writes back by pull request, with the launch credential the server gave it for that deployment. |
| `POST /api/runner/v1/deploy/verify/interval` | `runner` | — | A launch runner reports one interval's readings of a verification; the answer says whether to go on. |
| `POST /api/runner/v2/join` | `public` | — | A runner enrols with a join token: `{"join_token", "public_key", "proof", "hostname", "facts"}`. Answers its `runner_id`, pool, kind and labels. The join token is checked in the handler; refusals are audited as `runner.refused`. |
| `POST /api/runner/v2/token` | `public` | — | An enrolled runner gets an access token (valid 15 minutes) for an assertion it signed with its key (valid 60 seconds, accepted once). A revoked or unknown runner, or a bad assertion, answers `401`; a skewed clock answers `401` with `server_time` and `skew: true`. |
| `POST /api/runner/v2/rotate` | `public` | — | An enrolled runner moves to a new key, proving it holds both. |
| `POST /api/runner/v1/deploy/inspect` | `runner` | — | A launch runner waits for a request to look into a delivery (the tree, a manifest, logs, a workload control). |
| `POST /api/runner/v1/deploy/inspect-chunk` | `runner` | — | A launch runner sends lines of a followed log; the answer says whether to stop (the viewer left). |
| `POST /api/runner/v1/deploy/inspect-done` | `runner` | — | A launch runner answers a request to look into a delivery, or says why it could not. |

The request and response bodies of these routes are internal to Launchway and may change between releases; runners and servers of mismatched versions are handled by the schema checks described in [Backup, restore and upgrade](../howto/backup-restore-upgrade.md).

## Configuration as code

Reports of Ansible and plan steps, the Repository's Configuration page, and the built-in Terraform/OpenTofu state. The tools run in step containers; these routes keep and serve what they produced. A step keeps its report files as the artifacts `launchway-config`; the server reads them once, redacts them again, and stores the parsed report with the Flight. State holds secrets in clear text by design of its format: it is sealed in the database, a server with no root key refuses it (`503` on the protocol, `409` elsewhere), and only `pull` returns it, with a reason.

| Route | Access | Audit | What it does |
|---|---|---|---|
| `GET /api/v1/runs/{id}/config-reports` | `run-viewer` | — | The Flight's reports: `step`, `kind` (`ansible` or `plan`), `status`, `recap` (for Ansible `12 hosts: 9 changed, 3 ok, 0 failed`; in check mode `would change`), `check`, `environment`, `commit`. |
| `GET /api/v1/runs/{id}/config-reports/{step}` | `run-viewer` | — | One report with its `summary` (failure, hosts to run again, drift) and `document` (plays, tasks and hosts; or the plan's resources with attribute differences and risk). `?kind=` picks one when a step has both. No secret value is ever in it: `no_log` results, sensitive plan values and credential-like text are removed before it is stored. |
| `POST /api/v1/runs/{id}/config-reports/{step}/rerun-failed` | `run-operator` | `config.rerun_failed` | Starts a run of the same Repository and branch with the input `limit` set to the hosts that failed or were unreachable. `409` if none did. |
| `GET /api/v1/projects/{name}/configuration` | `project-viewer` | — | The Configuration page: per environment the last apply, the last check-mode run (drift), the last plan, and the state workspaces. |
| `GET /api/v1/projects/{name}/state` | `project-viewer` | — | The state workspaces: `name`, `serial`, `version`, `lock`; and whether this server can seal state (`sealed`). |
| `GET /api/v1/projects/{name}/state/{workspace}` | `project-viewer` | — | Resources (address, provider, instances) and output names (with `sensitive`) of the newest version, or of `?version=`. Never a value. |
| `GET /api/v1/projects/{name}/state/{workspace}/versions` | `project-viewer` | — | Every kept version (50 by default): serial, size, resource count, `source` (`write`, `push`, `rollback`), who, which run, when. |
| `GET /api/v1/projects/{name}/state/{workspace}/pull` | `project-operator` | `state.pull` | The raw state document. `?reason=` is required and goes to the audit log with the caller; `?version=` picks a version. |
| `PUT /api/v1/projects/{name}/state/{workspace}/push` | `project-operator` | `state.push` | Stores a state document as the next version (an import or a repair). `409` for another lineage unless `?adopt=true`, or a serial older than the stored one. |
| `POST /api/v1/projects/{name}/state/{workspace}/lock` | `project-operator` | `state.lock` | Locks the workspace by hand: `{"reason"}`. `423` if it is locked. |
| `DELETE /api/v1/projects/{name}/state/{workspace}/lock` | `project-operator` | `state.unlock` | Releases a lock whoever holds it; `?reason=` is required. `409` while the Flight that holds it is still going. |
| `POST /api/v1/projects/{name}/state/{workspace}/rollback` | `project-operator` | `state.rollback` | `{"version", "reason"}`: stores that version as the newest, with a higher serial. Changes the stored state only; no real resource changes. `423` while locked. |
| `GET /api/state/v1/{project}/{workspace}` | `public` | — | The Terraform/OpenTofu `http` backend: the current state, `404` if none. HTTP basic credentials: the password is a Flight's state credential (`lwst_...`, one workspace of one Repository, until the Flight ends) or an API token with the viewer role. |
| `POST /api/state/v1/{project}/{workspace}` | `public` | — | Stores the state (`?ID=` the lock id). `409` for an older serial, another lineage or the same serial with other content; `423` under another's lock; operator role or a read-write run credential. |
| `PUT /api/state/v1/{project}/{workspace}` | `public` | — | The same as `POST`. |
| `DELETE /api/state/v1/{project}/{workspace}` | `public` | — | Removes the workspace and its versions; refused while locked. |
| `LOCK /api/state/v1/{project}/{workspace}/lock` | `public` | — | Takes the lock with the client's lock document (an `ID`), audited as `state.lock`. `423` answers with the holder's document. A lock whose run has ended is released first. |
| `UNLOCK /api/state/v1/{project}/{workspace}/lock` | `public` | — | Releases the lock the client holds under its `ID`, audited as `state.unlock`. |
| `POST /api/runner/v1/config/state-credential` | `runner` | — | A runner, under a lease, asks for the credential of one workspace of the lease's Repository: valid for that run only, read-only for pull request and draft runs. |

## What next

- [Roles and permissions](roles.md): who may call what.
- [Events and audit log](events.md): the event log, the live stream and the audit actions.
- [Command-line reference](cli.md): the client built on this API.
