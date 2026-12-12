-- name: A :many
SELECT id FROM probe.t WHERE org_id = @org_id AND ROW(probe.t.*) = ROW(@a::uuid, @b::uuid, 0, @g::bytea, NULL::bytea, NULL::bytea);
