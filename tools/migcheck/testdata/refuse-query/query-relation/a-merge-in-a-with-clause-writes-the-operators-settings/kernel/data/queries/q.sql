-- name: A :many
WITH gone AS (MERGE INTO kernel.module_settings s USING kernel.organizations o ON s.org_id = o.id WHEN MATCHED THEN DELETE RETURNING s.id) SELECT id FROM gone;
