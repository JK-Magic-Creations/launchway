-- name: AddEcho :exec
-- One echo of the Organization: its length, made now (the time of the transaction).
INSERT INTO ping.echoes (org_id, id, message_length)
VALUES (@org_id, @id, @message_length);

-- name: GetEcho :one
SELECT * FROM ping.echoes WHERE org_id = @org_id AND id = @id;

-- name: EraseEchoes :execrows
-- A batch of an Organization's echoes, for its deletion.
DELETE FROM ping.echoes
WHERE ping.echoes.org_id = @org_id::uuid AND ping.echoes.id IN (
    SELECT e.id FROM ping.echoes e WHERE e.org_id = @org_id::uuid ORDER BY e.id LIMIT @batch::int
);
