-- name: PutName :exec
-- Sets the display name of the Organization, sealed by the caller; the row is the Organization's own, and is made on first use.
INSERT INTO kernel.organization_profiles (org_id, id, name_sealed)
VALUES (@org_id, @org_id, @name_sealed)
ON CONFLICT (org_id, id) DO UPDATE SET name_sealed = EXCLUDED.name_sealed, updated_at = now();

-- name: FindName :many
-- The sealed display name of one Organization (no row when none was set): the row is read by its primary key.
SELECT name_sealed FROM kernel.organization_profiles WHERE org_id = @org_id AND id = @org_id;
