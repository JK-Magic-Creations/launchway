-- name: A :exec
INSERT INTO probe.t (org_id, id, w_sealed) VALUES (@org_id, @id, @w_sealed) ON CONFLICT (org_id, id) DO UPDATE SET w_sealed = @other::bytea;
