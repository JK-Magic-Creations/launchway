-- name: StorageRoot :one
SELECT id, kind, holder, in_use, created_at, adopted_at FROM kernel.storage_roots WHERE kind = @kind AND holder = @holder;

-- name: ClaimStorageRoot :one
-- Records the root of a holder, once: a second claim of the same holder changes nothing and answers no row.
INSERT INTO kernel.storage_roots (id, kind, holder, created_at) VALUES (@id, @kind, @holder, @at)
ON CONFLICT (kind, holder) DO NOTHING
RETURNING id;

-- name: MarkStorageRootInUse :exec
UPDATE kernel.storage_roots SET in_use = true WHERE kind = @kind AND holder = @holder AND NOT in_use;

-- name: AdoptStorageRoot :one
-- An operator makes the database agree with a root: the root's id is the holder's, and the root is empty or not as the operator says.
UPDATE kernel.storage_roots SET id = @id, in_use = @in_use, adopted_at = @at WHERE kind = @kind AND holder = @holder
RETURNING id;
