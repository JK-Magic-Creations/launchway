-- name: AddStationEcho :exec
-- One echo queued for a pool's Stations, queued until it ends.
INSERT INTO ping.station_echoes (org_id, id, pool_id)
VALUES (@org_id, @id, @pool_id);

-- name: FinishStationEcho :execrows
-- Ends a queued echo with the state its Station's outcome gives and the result code the Station reported.
UPDATE ping.station_echoes SET state = @state::text, result_code = @result_code::text, finished_at = @now::timestamptz
WHERE org_id = @org_id AND id = @id AND state = 'queued';

-- name: CancelStationEcho :execrows
-- Cancels a queued echo: it is final as canceled, with no result code.
UPDATE ping.station_echoes SET state = 'canceled', finished_at = @now::timestamptz
WHERE org_id = @org_id AND id = @id AND state = 'queued';

-- name: EraseStationEchoes :execrows
-- A batch of an Organization's station echoes, for its deletion.
DELETE FROM ping.station_echoes
WHERE ping.station_echoes.org_id = @org_id::uuid AND ping.station_echoes.id IN (
    SELECT e.id FROM ping.station_echoes e WHERE e.org_id = @org_id::uuid ORDER BY e.id LIMIT @batch::int
);

-- name: GetStationEcho :one
-- A station echo of the Organization: its state, its result code and when it ended.
SELECT id, state, result_code, finished_at FROM ping.station_echoes WHERE org_id = @org_id AND id = @id;
