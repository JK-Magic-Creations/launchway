---
title: "Schema"
level: reference
status: exists
question: "Which tables does the kernel own, and which are walled?"
---

# Schema

**Question.** Which tables does the kernel own, and which are walled?

**Up:** [Migrations](../architecture/data/migrations.md)

## Overview

The kernel's schema is the PostgreSQL schema `kernel`. It holds six tables made by four migrations in `kernel/data/migrations`, and four functions. Five tables are global; `kernel.organization_limits` is walled. A module's tables live in its own schema and are all walled.

```mermaid
%% alt: The six kernel tables with their primary keys; only organization_limits carries org_id and the wall; no foreign keys join them.
erDiagram
  SCHEMA_MIGRATIONS {
    uuid id PK
    text source
    integer version
    text checksum
  }
  ORGANIZATIONS {
    uuid id PK
    text slug
    text state
    text home_cell
  }
  RESERVED_SLUGS {
    uuid id PK
    text word
  }
  ORGANIZATION_CREATE_KEYS {
    uuid id PK
    uuid organization_id
  }
  AUDIT_OUTBOX {
    uuid id PK
    uuid subject_id
  }
  ORGANIZATION_LIMITS {
    uuid org_id PK
    uuid id PK
    text limit_key
  }
```

*Figure: the walled table is `organization_limits` (column `org_id`); the other five are global, listed in `migrations.global_tables` of `quality/rules.json`.*

| Table | Scope | Migration | Purpose |
|---|---|---|---|
| `kernel.schema_migrations` | Global | `0001_ledger_and_wall.sql` | The ledger of applied migrations |
| `kernel.organizations` | Global | `0002_organizations.sql` | One row per Organization |
| `kernel.reserved_slugs` | Global | `0002_organizations.sql` | Words no new Organization may take as a slug |
| `kernel.organization_create_keys` | Global | `0002_organizations.sql` | Idempotency keys of Organization creation |
| `kernel.audit_outbox` | Global | `0002_organizations.sql` | Retired: events of global work, replaced by `kernel.cell_entries`; nothing writes or reads it and it holds nothing new |
| `kernel.cell_entries` | Global, insert only | `0016_cell_entries.sql` | Entries about what the cell did |
| `kernel.directory_keys` | Global | `operators` | The directory's keys, wrapped by the key service; seal the operators' secrets |
| `kernel.peer_keys` | Global | `0097_peer_keys.sql` | The wrapped keys by which the servers of one cell know one another |
| `kernel.operators` | Global | `operators` | The installation's operators |
| `kernel.operator_passkeys` | Global | `operators` | Each operator's passkeys |
| `kernel.host_codes` | Global | `operators` | One-time codes the host prints, as sealed verifiers |
| `kernel.ceremonies` | Global | `operators` | Passkey ceremonies in progress, used once |
| `kernel.sessions` | Global | `operators` | Operators' sessions, as sealed verifiers |
| `kernel.access_feed` | Global | `operators` | Ended sessions, read by every server each second |
| `kernel.record_entries` | Walled, insert only | `0015_records.sql` | The entries of each Organization |
| `kernel.record_private` | Walled, insert only | `0015_records.sql` | Sealed private fields of entries; no writer yet |
| `kernel.organization_limits` | Walled | `0003_organization_limits.sql` | Per-Organization limits |

| Function | Migration | Purpose |
|---|---|---|
| `kernel.wall(target text)` | `0001` | Enables and forces row-level security and creates the policy `org_wall` |
| `kernel.organizations_guard()` | `0002` | Trigger function of `organizations_guard` |
| `kernel.bind_for_write(setting text, org uuid)` | `0004_sweep_batch.sql`, `0043_contract_bind_for_write_lock.sql` | Binds and holds the state still for a writer |
| `kernel.sweep_batch(target_schema text, target_table text, batch_size integer)` | `0004` | Deletes one batch of an Organization's rows |

All four functions are `SECURITY INVOKER` with `search_path = pg_catalog`. The trigger `organizations_guard` fires BEFORE ROW on `INSERT`, `UPDATE` and `DELETE` of `kernel.organizations`.

## Tables

### kernel.schema_migrations

| Column | Type | Null | Default | Constraint |
|---|---|---|---|---|
| `id` | uuid | no | | `schema_migrations_pkey` |
| `source` | text | no | | `schema_migrations_source_check`: `^[a-z][a-z0-9_]{0,39}$` |
| `version` | integer | no | | `schema_migrations_version_check`: `> 0` |
| `name` | text | no | | `schema_migrations_name_check`: `^[a-z][a-z0-9_]*$` |
| `checksum` | text | no | | `schema_migrations_checksum_check`: 64 hex characters |
| `is_transactional` | boolean | no | | |
| `applied_at` | timestamptz | no | `now()` | |
| `duration_ms` | bigint | no | | `schema_migrations_duration_ms_check`: `>= 0` |

Unique: `schema_migrations_source_version_key (source, version)`. The application login can read the table and cannot insert, update or delete.

### kernel.organizations

| Column | Type | Null | Default | Constraint |
|---|---|---|---|---|
| `id` | uuid | no | | `organizations_pkey` |
| `slug` | text | no | | `organizations_slug_key` unique; `organizations_slug_check`: grammar `^[a-z][a-z0-9]*(-[a-z0-9]+)*$`, 3 to 40 characters, not shaped like a UUID |
| `state` | text | no | `'active'` | `organizations_state_check`: `active`, `suspended`, `deleting`, `deleted` |
| `previous_state` | text | yes | | `organizations_previous_state_check`: null or one of the first three states |
| `home_cell` | text | no | | `organizations_home_cell_check`: slug grammar, at most 40 characters |
| `created_at` | timestamptz | no | `now()` | |
| `updated_at` | timestamptz | no | `now()` | |
| `erasers` | text[] | no | `'{}'` | `organizations_erasers_check`: each element in the slug grammar, at most 32 elements, the text of the list at most 1400 characters |

`organizations_transition_check` ties `previous_state` to `state`: no previous state and `active`; `active` then `suspended` or `deleting`; `suspended` then `active` or `deleting`; `deleting` then `deleted`.

| Index | Columns | Predicate |
|---|---|---|
| `organizations_home_cell_id_idx` | `(home_cell, id)` | |
| `organizations_home_cell_active_id_idx` | `(home_cell, id)` | `state = 'active'` |
| `organizations_home_cell_state_id_idx` | `(home_cell, state, id)` | `state <> 'active'` |

The trigger refuses, with a check violation that names one of these constraints:

| Constraint name | Refuses |
|---|---|
| `organizations_never_removed` | A `DELETE` |
| `organizations_slug_reserved` | An insert whose slug is in `kernel.reserved_slugs` |
| `organizations_new_active` | An insert whose state is not `active`, whose `previous_state` is set, or whose `erasers` is not empty |
| `organizations_immutable` | A change to `id`, `slug`, `home_cell` or `created_at` |
| `organizations_step` | A state that is not the next step of the line; it also sets `previous_state` from the state the row had |
| `organizations_erasers_fixed` | A change to `erasers` in any update but the step from `active` or `suspended` to `deleting` |

### kernel.reserved_slugs

| Column | Type | Null | Constraint |
|---|---|---|---|
| `id` | uuid | no | `reserved_slugs_pkey` |
| `word` | text | no | `reserved_slugs_word_key` unique; `reserved_slugs_word_check`: slug grammar, at most 40 characters |
| `reason` | text | no | `reserved_slugs_reason_check`: 1 to 200 characters |
| `added_at` | timestamptz | no | default `now()` |

### kernel.organization_create_keys

| Column | Type | Null | Constraint |
|---|---|---|---|
| `id` | uuid | no | `organization_create_keys_pkey` |
| `principal_ref` | uuid | yes | The identifier the identity part gives the caller; never a name or an address |
| `idem_key` | text | no | `organization_create_keys_idem_key_check`: 8 to 128 characters |
| `organization_id` | uuid | no | |
| `slug` | text | no | |
| `expires_at` | timestamptz | no | |
| `created_at` | timestamptz | no | default `now()` |

Unique: `organization_create_keys_principal_ref_idem_key_key (principal_ref, idem_key)`. Indexes: `organization_create_keys_expires_at_idx (expires_at)`, `organization_create_keys_organization_id_idx (organization_id)`.

### kernel.audit_outbox

Retired. Nothing writes or reads this table and it holds nothing new; `kernel.cell_entries` replaced it. It stays because a migration may not drop a table.

| Column | Type | Null | Constraint |
|---|---|---|---|
| `id` | uuid | no | `audit_outbox_pkey` |
| `recorded_at` | timestamptz | no | |
| `cell` | text | no | `audit_outbox_cell_check`: slug grammar, at most 40 characters |
| `reason` | text | no | `audit_outbox_reason_check`: 1 to 100 characters |
| `subject_id` | uuid | yes | |

### kernel.organization_limits (walled)

| Column | Type | Null | Default | Constraint |
|---|---|---|---|---|
| `org_id` | uuid | no | | `organization_limits_pkey (org_id, id)` |
| `id` | uuid | no | | |
| `limit_key` | text | no | | `organization_limits_limit_key_check`: `running_jobs`, `storage_bytes`, `requests_per_minute` |
| `amount` | bigint | no | | `organization_limits_amount_check`: `>= 0` |
| `created_at` | timestamptz | no | `now()` | |
| `updated_at` | timestamptz | no | `now()` | |

Unique: `organization_limits_org_id_limit_key_key (org_id, limit_key)`. Policy `org_wall`, created by `SELECT kernel.wall('kernel.organization_limits')`.

### Test-only tables

The schemas `fixture` (the data layer's and tenancy tests) and `example` (the wall suite's example module) exist only in test databases and are not part of the product schema.
