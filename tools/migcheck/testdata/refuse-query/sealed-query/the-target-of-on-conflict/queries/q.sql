-- name: A :exec
INSERT INTO probe.t (org_id, id, w_sealed) VALUES (@org_id, @id, @w_sealed) ON CONFLICT (w_sealed) DO NOTHING;
