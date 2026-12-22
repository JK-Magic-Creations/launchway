-- name: ListRefRules :many
-- The rules of the Organization (repository none) or of one repository, in the order of their ids, after a cursor.
SELECT * FROM git.ref_rules
WHERE org_id = @org_id AND repository_id IS NOT DISTINCT FROM sqlc.narg(repository_id)::uuid AND id > @after::uuid
ORDER BY id LIMIT @size;

-- name: RefRulesOf :many
-- Every rule that can cover a ref of a repository: the Organization's and the repository's own.
SELECT * FROM git.ref_rules
WHERE org_id = @org_id AND (repository_id IS NULL OR repository_id = @repository_id::uuid)
ORDER BY repository_id NULLS FIRST, pattern
LIMIT @cap;

-- name: RefRuleByID :one
-- A rule of the Organization (repository none) or of one repository.
SELECT * FROM git.ref_rules
WHERE org_id = @org_id AND id = @id AND repository_id IS NOT DISTINCT FROM sqlc.narg(repository_id)::uuid;

-- name: LockRefRules :one
-- The count of the rules of a place, taken with a lock on the repository's row (or none for the Organization's) so two makers do not both pass the bound.
SELECT count(*) FROM git.ref_rules WHERE org_id = @org_id AND repository_id IS NOT DISTINCT FROM sqlc.narg(repository_id)::uuid;

-- name: LockOrgRefRules :exec
-- The lock the makers of the Organization's rules take, which no row of a repository stands for: two makers do not both pass the bound.
SELECT pg_advisory_xact_lock(hashtextextended(@key::text, 0));

-- name: CreateRefRule :one
-- A new rule.
INSERT INTO git.ref_rules (org_id, id, repository_id, pattern, allow_delete, allow_force, allow_direct, allow_create, creator_ids, bypass_ids, bypass_reason, is_default, created_at, made_by,
    approval_asks, required_approvals, required_checks, merge_asks)
VALUES (@org_id, @id, sqlc.narg(repository_id)::uuid, @pattern, @allow_delete, @allow_force, @allow_direct, @allow_create, @creator_ids::uuid[], @bypass_ids::uuid[], @bypass_reason, @is_default, @now::timestamptz, @made_by,
    @approval_asks::text[], @required_approvals::int, @required_checks::text[], @merge_asks::text[])
RETURNING *;

-- name: UpdateRefRule :one
-- A rule changed; a rule a person changes is no longer the default one.
UPDATE git.ref_rules
SET pattern = @pattern, allow_delete = @allow_delete, allow_force = @allow_force, allow_direct = @allow_direct, allow_create = @allow_create,
    creator_ids = @creator_ids::uuid[], bypass_ids = @bypass_ids::uuid[], bypass_reason = @bypass_reason, is_default = false,
    approval_asks = @approval_asks::text[], required_approvals = @required_approvals::int, required_checks = @required_checks::text[], merge_asks = @merge_asks::text[]
WHERE org_id = @org_id AND id = @id AND repository_id IS NOT DISTINCT FROM sqlc.narg(repository_id)::uuid
RETURNING *;

-- name: DeleteRefRule :execrows
-- A rule removed.
DELETE FROM git.ref_rules WHERE org_id = @org_id AND id = @id AND repository_id IS NOT DISTINCT FROM sqlc.narg(repository_id)::uuid;
