-- name: StorageRoot :one
SELECT id, holds AS kind, holder, has_data AS in_use, created_at, adopted_at FROM kernel.storage_roots WHERE holds = @kind AND holder = @holder;

-- name: ClaimStorageRoot :one
-- Records the root of a holder, once: a second claim of the same holder changes nothing and answers no row.
INSERT INTO kernel.storage_roots (id, holds, holder, created_at) VALUES (@id, @kind, @holder, @at)
ON CONFLICT (holds, holder) DO NOTHING
RETURNING id;

-- name: MarkStorageRootInUse :exec
UPDATE kernel.storage_roots SET has_data = true WHERE holds = @kind AND holder = @holder AND NOT has_data;

-- name: AdoptStorageRoot :one
-- An operator makes the database agree with a root: the root's id is the holder's, and the root is empty or not as the operator says.
UPDATE kernel.storage_roots SET id = @id, has_data = @in_use, adopted_at = @at WHERE holds = @kind AND holder = @holder
RETURNING id;

-- name: CountStorageRootsOfKind :one
-- How many holders have a root of this kind: a first claim is refused when another holder has one.
SELECT count(*)::bigint FROM kernel.storage_roots WHERE holds = @kind;

-- name: StorageRootInUse :one
-- Whether any holder of this kind has a root that data was put on.
SELECT EXISTS (SELECT 1 FROM kernel.storage_roots WHERE holds = @kind AND has_data);
