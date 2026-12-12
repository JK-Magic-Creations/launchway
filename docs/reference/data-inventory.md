# The data inventory

<Status s="built" />

This page is generated from the declarations in the migrations (`make data-inventory`), and the `generated` gate fails when it differs from what they say. Do not edit it: change the `COMMENT` in the migration, as [the classification](../classification.md) describes. Every table and column of the kernel and of every module is here, with what it holds and how it is protected.

## Summary

15 tables and 117 columns.

| Class | Columns |
|---|---|
| secret | 1 |
| personal | 0 |
| customer-content | 0 |
| operational | 116 |
| public | 0 |

## Tables

| Table | Class | What it is for |
|---|---|---|
| `kernel.audit_outbox` | operational | the audit events of the kernel global work, waiting to be read and cleared |
| `kernel.job_count_changes` | operational | what each statement that changed jobs added to or took from the counts |
| `kernel.job_counts` | operational | how many jobs each Organization has in each state, folded from the changes |
| `kernel.job_orgs` | operational | the Organizations that have work, and whose turn it is |
| `kernel.job_schedules` | operational | the schedules of the whole cell and when each last fired |
| `kernel.job_servers` | operational | the servers of the cell that are alive |
| `kernel.job_singletons` | operational | the work that exactly one server of the cell does, and who holds it |
| `kernel.job_wakes` | operational | a note that an Organization has work or that a job at its limit ended |
| `kernel.jobs` | operational | the queue of background jobs of each Organization |
| `kernel.org_keys` | secret | the wrapped data keys and index keys of each Organization |
| `kernel.organization_create_keys` | operational | idempotency keys of requests that create an Organization, kept for a day |
| `kernel.organization_limits` | operational | a number for each named limit of an Organization |
| `kernel.organizations` | operational | the Organizations of the installation: the address, the display name, the state and the cell of each |
| `kernel.reserved_slugs` | operational | the words no Organization may take as its address |
| `kernel.schema_migrations` | operational | the ledger of the migrations that have been applied, with a checksum of each file |

## Columns

| Table | Column | Class | Protection | Purpose | Retention | Note |
|---|---|---|---|---|---|---|
| `kernel.audit_outbox` | `id` | operational | clear | - | - | - |
| `kernel.audit_outbox` | `recorded_at` | operational | clear | - | - | - |
| `kernel.audit_outbox` | `cell` | operational | clear | - | - | - |
| `kernel.audit_outbox` | `reason` | operational | clear | - | - | a reason from the kernel own list of reasons |
| `kernel.audit_outbox` | `subject_id` | operational | clear | - | - | the id of what the event is about, a random identifier and no attribute of anyone |
| `kernel.job_count_changes` | `id` | operational | clear | - | - | - |
| `kernel.job_count_changes` | `organization_id` | operational | clear | - | - | - |
| `kernel.job_count_changes` | `scheduled` | operational | clear | - | - | - |
| `kernel.job_count_changes` | `pending` | operational | clear | - | - | - |
| `kernel.job_count_changes` | `running` | operational | clear | - | - | - |
| `kernel.job_count_changes` | `failed` | operational | clear | - | - | - |
| `kernel.job_count_changes` | `parked` | operational | clear | - | - | - |
| `kernel.job_count_changes` | `joined_oldest_at` | operational | clear | - | - | - |
| `kernel.job_count_changes` | `left_oldest_at` | operational | clear | - | - | - |
| `kernel.job_count_changes` | `changed_at` | operational | clear | - | - | - |
| `kernel.job_counts` | `organization_id` | operational | clear | - | - | - |
| `kernel.job_counts` | `scheduled` | operational | clear | - | - | - |
| `kernel.job_counts` | `pending` | operational | clear | - | - | - |
| `kernel.job_counts` | `running` | operational | clear | - | - | - |
| `kernel.job_counts` | `failed` | operational | clear | - | - | - |
| `kernel.job_counts` | `parked` | operational | clear | - | - | - |
| `kernel.job_counts` | `oldest_ready_at` | operational | clear | - | - | - |
| `kernel.job_orgs` | `organization_id` | operational | clear | - | - | - |
| `kernel.job_orgs` | `is_ready` | operational | clear | - | - | - |
| `kernel.job_orgs` | `is_full` | operational | clear | - | - | - |
| `kernel.job_orgs` | `due_at` | operational | clear | - | - | - |
| `kernel.job_orgs` | `weight` | operational | clear | - | - | - |
| `kernel.job_schedules` | `id` | operational | clear | - | - | - |
| `kernel.job_schedules` | `name` | operational | clear | - | - | - |
| `kernel.job_schedules` | `period_ms` | operational | clear | - | - | - |
| `kernel.job_schedules` | `next_at` | operational | clear | - | - | - |
| `kernel.job_schedules` | `fence` | operational | clear | - | - | - |
| `kernel.job_schedules` | `last_fired_at` | operational | clear | - | - | - |
| `kernel.job_schedules` | `fired_by` | operational | clear | - | - | the name of a server |
| `kernel.job_schedules` | `running_until_at` | operational | clear | - | - | - |
| `kernel.job_schedules` | `last_finished_at` | operational | clear | - | - | - |
| `kernel.job_schedules` | `late_ms` | operational | clear | - | - | - |
| `kernel.job_schedules` | `missed_periods` | operational | clear | - | - | - |
| `kernel.job_schedules` | `late_reason` | operational | clear | - | - | why a run was late, in the kernel words |
| `kernel.job_servers` | `id` | operational | clear | - | - | - |
| `kernel.job_servers` | `name` | operational | clear | - | - | the name of a server |
| `kernel.job_servers` | `seen_at` | operational | clear | - | - | - |
| `kernel.job_servers` | `is_saturated` | operational | clear | - | - | - |
| `kernel.job_singletons` | `id` | operational | clear | - | - | - |
| `kernel.job_singletons` | `name` | operational | clear | - | - | - |
| `kernel.job_singletons` | `holder` | operational | clear | - | - | the name of a server |
| `kernel.job_singletons` | `fence` | operational | clear | - | - | - |
| `kernel.job_singletons` | `lease_expires_at` | operational | clear | - | - | - |
| `kernel.job_wakes` | `id` | operational | clear | - | - | - |
| `kernel.job_wakes` | `organization_id` | operational | clear | - | - | - |
| `kernel.job_wakes` | `is_ready` | operational | clear | - | - | - |
| `kernel.job_wakes` | `is_full_clear` | operational | clear | - | - | - |
| `kernel.job_wakes` | `due_at` | operational | clear | - | - | - |
| `kernel.jobs` | `org_id` | operational | clear | - | - | - |
| `kernel.jobs` | `id` | operational | clear | - | - | - |
| `kernel.jobs` | `topic` | operational | clear | - | - | - |
| `kernel.jobs` | `payload_version` | operational | clear | - | - | - |
| `kernel.jobs` | `payload` | operational | clear | - | - | the parameters of a job: identifiers and settings, JSON of at most 64 KiB, a job never carries a secret, personal data or customer content in its payload but a reference to where that is kept |
| `kernel.jobs` | `state` | operational | clear | - | - | - |
| `kernel.jobs` | `priority` | operational | clear | - | - | - |
| `kernel.jobs` | `run_at` | operational | clear | - | - | - |
| `kernel.jobs` | `dedup_key` | operational | clear | - | - | made from identifiers by the module that enqueues the job, never from personal data |
| `kernel.jobs` | `attempts` | operational | clear | - | - | - |
| `kernel.jobs` | `releases` | operational | clear | - | - | - |
| `kernel.jobs` | `max_attempts` | operational | clear | - | - | - |
| `kernel.jobs` | `timeout_ms` | operational | clear | - | - | - |
| `kernel.jobs` | `fence` | operational | clear | - | - | - |
| `kernel.jobs` | `lease_expires_at` | operational | clear | - | - | - |
| `kernel.jobs` | `leased_by` | operational | clear | - | - | the name of the server that holds the lease |
| `kernel.jobs` | `last_error` | operational | clear | - | - | the text of the error of the last failed run, cut to 2000 characters, and errors carry no values of protected data |
| `kernel.jobs` | `park_reason` | operational | clear | - | - | why a job was parked, in the kernel words |
| `kernel.jobs` | `created_at` | operational | clear | - | - | - |
| `kernel.jobs` | `updated_at` | operational | clear | - | - | - |
| `kernel.org_keys` | `org_id` | operational | clear | - | - | - |
| `kernel.org_keys` | `id` | operational | clear | - | - | - |
| `kernel.org_keys` | `purpose` | operational | clear | - | - | - |
| `kernel.org_keys` | `version` | operational | clear | - | - | - |
| `kernel.org_keys` | `state` | operational | clear | - | - | - |
| `kernel.org_keys` | `kek_ref` | operational | clear | - | - | the name of a key-encryption key at the key service, which holds the key itself |
| `kernel.org_keys` | `key_wrapped` | secret | wrapped | - | - | - |
| `kernel.org_keys` | `created_at` | operational | clear | - | - | - |
| `kernel.org_keys` | `rewrapped_at` | operational | clear | - | - | - |
| `kernel.org_keys` | `retired_at` | operational | clear | - | - | - |
| `kernel.organization_create_keys` | `id` | operational | clear | - | - | - |
| `kernel.organization_create_keys` | `principal` | operational | clear | - | - | an opaque identifier that the identity part gives the caller, never a name or an address (the key is a reference to the caller, not data about them) |
| `kernel.organization_create_keys` | `idem_key` | operational | clear | - | - | a random key the caller made up for the request |
| `kernel.organization_create_keys` | `organization_id` | operational | clear | - | - | - |
| `kernel.organization_create_keys` | `slug` | operational | clear | - | - | the Organization address, as in kernel.organizations |
| `kernel.organization_create_keys` | `name` | operational | clear | - | - | the display name the customer chose, as in kernel.organizations |
| `kernel.organization_create_keys` | `expires_at` | operational | clear | - | - | - |
| `kernel.organization_create_keys` | `created_at` | operational | clear | - | - | - |
| `kernel.organization_limits` | `org_id` | operational | clear | - | - | - |
| `kernel.organization_limits` | `id` | operational | clear | - | - | - |
| `kernel.organization_limits` | `limit_key` | operational | clear | - | - | - |
| `kernel.organization_limits` | `amount` | operational | clear | - | - | - |
| `kernel.organization_limits` | `created_at` | operational | clear | - | - | - |
| `kernel.organization_limits` | `updated_at` | operational | clear | - | - | - |
| `kernel.organizations` | `id` | operational | clear | - | - | - |
| `kernel.organizations` | `slug` | operational | clear | - | - | the Organization address, which appears in URLs |
| `kernel.organizations` | `name` | operational | clear | - | - | the display name the customer chose, shown to its members: a business name, never a place for personal or secret data |
| `kernel.organizations` | `state` | operational | clear | - | - | - |
| `kernel.organizations` | `previous_state` | operational | clear | - | - | - |
| `kernel.organizations` | `home_cell` | operational | clear | - | - | - |
| `kernel.organizations` | `created_at` | operational | clear | - | - | - |
| `kernel.organizations` | `updated_at` | operational | clear | - | - | - |
| `kernel.reserved_slugs` | `id` | operational | clear | - | - | - |
| `kernel.reserved_slugs` | `word` | operational | clear | - | - | - |
| `kernel.reserved_slugs` | `reason` | operational | clear | - | - | why a word is reserved, written by the operator |
| `kernel.reserved_slugs` | `added_at` | operational | clear | - | - | - |
| `kernel.schema_migrations` | `id` | operational | clear | - | - | - |
| `kernel.schema_migrations` | `source` | operational | clear | - | - | - |
| `kernel.schema_migrations` | `version` | operational | clear | - | - | - |
| `kernel.schema_migrations` | `name` | operational | clear | - | - | - |
| `kernel.schema_migrations` | `checksum` | operational | clear | - | - | a SHA-256 of the text of a migration file, which is public code |
| `kernel.schema_migrations` | `is_transactional` | operational | clear | - | - | - |
| `kernel.schema_migrations` | `applied_at` | operational | clear | - | - | - |
| `kernel.schema_migrations` | `duration_ms` | operational | clear | - | - | - |

## Stores of objects

No kind of store has registered in `quality/stores.json` yet.
