-- name: A :many
SELECT j.id FROM kernel.jobs j JOIN kernel.job_orgs o ON o.organization_id = j.org_id;
