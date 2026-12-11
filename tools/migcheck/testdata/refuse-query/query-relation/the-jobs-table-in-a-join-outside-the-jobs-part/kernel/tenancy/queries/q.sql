-- name: A :many
SELECT o.id FROM kernel.organizations o JOIN kernel.jobs j ON j.org_id = o.id;
