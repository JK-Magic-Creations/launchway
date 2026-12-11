-- name: A :many
SELECT n.id FROM example.notes n JOIN kernel.organizations o ON o.id = n.org_id;
