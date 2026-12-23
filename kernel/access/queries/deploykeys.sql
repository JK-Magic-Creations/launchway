-- name: LockSSHFingerprint :exec
-- Takes, for the rest of the transaction, the lock of one SSH fingerprint, so that two additions of the same key, a person's and a
-- deploy key's, run one after the other and the second finds the first.
SELECT pg_advisory_xact_lock(hashtextextended('launchway.ssh-fingerprint:' || sqlc.arg(fingerprint)::text, 0));

-- name: PersonHoldsSSHFingerprint :one
-- Whether a person's SSH key has the fingerprint.
SELECT EXISTS (SELECT 1 FROM kernel.person_ssh_keys WHERE key_sha256 = @key_sha256);

-- name: DeployKeyHoldsFingerprint :one
-- Whether a deploy key has the fingerprint.
SELECT EXISTS (SELECT 1 FROM kernel.deploy_keys WHERE key_sha256 = @key_sha256);

-- name: CountDeployKeys :one
-- How many deploy keys an Organization has.
SELECT count(*) FROM kernel.deploy_keys WHERE organization_id = @organization_id;

-- name: InsertDeployKey :exec
-- A deploy key of an Organization. Its fingerprint is unique among all deploy keys (a unique constraint).
INSERT INTO kernel.deploy_keys (id, organization_id, name, key_type, key_sha256, public_key, allow_write, created_by, expires_at)
VALUES (@id, @organization_id, @name, @key_type, @key_sha256, @public_key, @allow_write, @created_by, @expires_at);

-- name: InsertDeployKeyRepository :exec
-- A repository a deploy key names.
INSERT INTO kernel.deploy_key_repositories (key_id, repository_id) VALUES (@key_id, @repository_id);

-- name: GetDeployKeyByFingerprint :one
-- The deploy key a sign-in over SSH offers, and the Organization it belongs to.
SELECT id, organization_id, expires_at FROM kernel.deploy_keys WHERE key_sha256 = @key_sha256;

-- name: GetDeployKey :one
-- A deploy key as it is now: asked for every command a connection over SSH runs, so that a removed or expired key stops working at once.
SELECT id, organization_id, allow_write, expires_at FROM kernel.deploy_keys WHERE id = @id;

-- name: ListDeployKeyRepositoryIDs :many
-- The repositories a deploy key names.
SELECT repository_id FROM kernel.deploy_key_repositories WHERE key_id = @key_id ORDER BY repository_id LIMIT 100;

-- name: ListDeployKeys :many
-- The deploy keys of an Organization, oldest first: at most 100.
SELECT id, name, key_type, key_sha256, allow_write, created_at, expires_at, last_used_at
FROM kernel.deploy_keys
WHERE organization_id = @organization_id
ORDER BY created_at, id
LIMIT 100;

-- name: ListDeployKeysThatPush :many
-- The deploy keys of an Organization that may write and are not over, by id after the one given.
SELECT id FROM kernel.deploy_keys
WHERE organization_id = @organization_id AND id > @after AND allow_write AND (expires_at IS NULL OR expires_at > @now::timestamptz)
ORDER BY id LIMIT @page_size;

-- name: ListOrganizationDeployKeyRepositories :many
-- The repositories the deploy keys of an Organization name: at most 100 for each of at most 100 keys.
SELECT r.key_id, r.repository_id
FROM kernel.deploy_key_repositories r
JOIN kernel.deploy_keys k ON k.id = r.key_id
WHERE k.organization_id = @organization_id
ORDER BY r.key_id, r.repository_id
LIMIT 10000;

-- name: DeleteDeployKey :one
-- Removes a deploy key of the Organization, and says its fingerprint; a key of another Organization is not found.
DELETE FROM kernel.deploy_keys WHERE id = @id AND organization_id = @organization_id RETURNING key_sha256;

-- name: UseDeployKey :execrows
-- A sign-in with the key: its last use is moved on only when the one kept is older than the hour (before), so a busy key writes once an
-- hour.
UPDATE kernel.deploy_keys SET last_used_at = @used_at::timestamptz
WHERE id = @id AND (last_used_at IS NULL OR last_used_at <= @before::timestamptz);

-- name: DeleteOrganizationDeployKeys :many
-- Removes a batch of the deploy keys of an Organization that is being erased, and returns their ids.
DELETE FROM kernel.deploy_keys WHERE id IN (SELECT k.id FROM kernel.deploy_keys k WHERE k.organization_id = @organization_id LIMIT @row_limit::int8) RETURNING id;

-- name: LockDeployKeyCount :exec
-- Takes, for the rest of the transaction, the lock of the count of an Organization's deploy keys, so that two additions at once see each
-- other's key and the limit holds.
SELECT pg_advisory_xact_lock(hashtextextended('launchway.deploy-keys:' || sqlc.arg(organization_id)::uuid::text, 0));

-- name: ListDeployKeysMadeBy :many
-- The deploy keys of an Organization a member added, after a key id, in id order: at most row_limit.
SELECT id, name, created_at FROM kernel.deploy_keys
WHERE organization_id = @organization_id AND created_by = @created_by AND id > @after ORDER BY id LIMIT @row_limit;
