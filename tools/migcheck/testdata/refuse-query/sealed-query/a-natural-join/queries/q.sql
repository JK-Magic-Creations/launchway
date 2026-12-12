-- name: A :many
SELECT a.id FROM probe.t a NATURAL JOIN probe.t b WHERE a.org_id = @org_id;
