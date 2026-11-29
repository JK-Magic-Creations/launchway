-- Before upgrading to the release that records how each credential was made (schema 91): which sessions, API tokens and
-- personal SSH keys will be REFUSED afterwards, and why. Read-only; SQLite and PostgreSQL; run it against the database
-- of the server you are about to upgrade (any schema from 62 up). See docs/guide/built-in-accounts.md, "Before upgrading".
--
-- The upgrade sorts every credential that exists, once, with no guessing. A credential under a built-in account's name
-- stays that account's ("local") only if ALL of these hold; otherwise it is refused under that name (never deleted):
--   - the credential is not older than the account;
--   - no sign-in through the identity provider is on record under the name (no `users` row for it that is not exactly one
--     built-in role group, and no audit entry of a provider sign-in, action auth.sign_in);
--   - the audit trail reaches back to the account (if audit entries were ever pruned, the account is not older than the
--     oldest one left);
--   - for an SSH key, it was registered with exactly one built-in role group.
-- Times are Unix milliseconds. Run each section on its own; the part for keys has two forms (before schema 82 a key has no
-- base_id column).

-- ==== sessions and tokens (every schema from 62)
SELECT 'session' AS kind, s.base_id, s.username AS who, s.id_hash AS id, '' AS name, s.created_at
FROM sessions s JOIN local_accounts a ON a.base_id = s.base_id AND a.username = s.username
WHERE NOT (s.created_at >= a.created_at
  AND (NOT EXISTS (SELECT 1 FROM meta WHERE key = 'audit_anchor') OR a.created_at >= (SELECT min(at) FROM audit))
  AND NOT EXISTS (SELECT 1 FROM users u WHERE u.base_id = s.base_id AND u.username = s.username
        AND u.group_list NOT IN ('["launchway:local:admin"]', '["launchway:local:operator"]', '["launchway:local:viewer"]'))
  AND NOT EXISTS (SELECT 1 FROM audit x WHERE x.username = s.username AND x.action = 'auth.sign_in'))
UNION ALL
SELECT 'token', t.base_id, t.username, t.id, t.name, t.created_at
FROM api_tokens t JOIN local_accounts a ON a.base_id = t.base_id AND a.username = t.username
WHERE NOT (t.created_at >= a.created_at
  AND (NOT EXISTS (SELECT 1 FROM meta WHERE key = 'audit_anchor') OR a.created_at >= (SELECT min(at) FROM audit))
  AND NOT EXISTS (SELECT 1 FROM users u WHERE u.base_id = t.base_id AND u.username = t.username
        AND u.group_list NOT IN ('["launchway:local:admin"]', '["launchway:local:operator"]', '["launchway:local:viewer"]'))
  AND NOT EXISTS (SELECT 1 FROM audit x WHERE x.username = t.username AND x.action = 'auth.sign_in'))
ORDER BY 1, 3;

-- ==== SSH keys, schema 82 and later
SELECT 'ssh_key' AS kind, k.base_id, k.owner AS who, k.id, k.name, k.created_at
FROM ssh_keys k JOIN local_accounts a ON a.base_id = k.base_id AND a.username = k.owner
WHERE k.kind = 'user' AND NOT (k.created_at >= a.created_at
  AND (NOT EXISTS (SELECT 1 FROM meta WHERE key = 'audit_anchor') OR a.created_at >= (SELECT min(at) FROM audit))
  AND NOT EXISTS (SELECT 1 FROM users u WHERE u.base_id = k.base_id AND u.username = k.owner
        AND u.group_list NOT IN ('["launchway:local:admin"]', '["launchway:local:operator"]', '["launchway:local:viewer"]'))
  AND NOT EXISTS (SELECT 1 FROM audit x WHERE x.username = k.owner AND x.action = 'auth.sign_in')
  AND k.groups IN ('["launchway:local:admin"]', '["launchway:local:operator"]', '["launchway:local:viewer"]'))
ORDER BY 3;

-- ==== SSH keys, before schema 82 (one Organization, no base_id on keys)
SELECT 'ssh_key' AS kind, a.base_id, k.owner AS who, k.id, k.name, k.created_at
FROM ssh_keys k JOIN local_accounts a ON a.username = k.owner AND a.base_id = 'bs_default'
WHERE k.kind = 'user' AND NOT (k.created_at >= a.created_at
  AND (NOT EXISTS (SELECT 1 FROM meta WHERE key = 'audit_anchor') OR a.created_at >= (SELECT min(at) FROM audit))
  AND NOT EXISTS (SELECT 1 FROM users u WHERE u.base_id = a.base_id AND u.username = k.owner
        AND u.group_list NOT IN ('["launchway:local:admin"]', '["launchway:local:operator"]', '["launchway:local:viewer"]'))
  AND NOT EXISTS (SELECT 1 FROM audit x WHERE x.username = k.owner AND x.action = 'auth.sign_in')
  AND k.groups IN ('["launchway:local:admin"]', '["launchway:local:operator"]', '["launchway:local:viewer"]'))
ORDER BY 3;

-- ==== names that a built-in account and a provider person both hold (their latest sign-in is the provider's)
SELECT u.base_id, u.username, u.group_list FROM users u
JOIN local_accounts l ON l.base_id = u.base_id AND l.username = u.username
WHERE u.group_list NOT IN ('["launchway:local:admin"]', '["launchway:local:operator"]', '["launchway:local:viewer"]')
ORDER BY 1, 2;

-- ==== has the audit trail been pruned past the oldest built-in account?
-- If the first number is later than the second, no provider sign-in can be shown for that account, so its credentials are refused.
SELECT (SELECT min(at) FROM audit) AS oldest_audit_ms, (SELECT min(created_at) FROM local_accounts) AS oldest_account_ms,
       (SELECT count(*) FROM meta WHERE key = 'audit_anchor') AS audit_was_pruned;
