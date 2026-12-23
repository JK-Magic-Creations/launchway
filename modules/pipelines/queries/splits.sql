-- name: GetSplit :one
-- How a step is divided in a Flight, without the items.
SELECT id, step, parts, items, items_key, dealt_by, created_at FROM pipelines.step_splits WHERE org_id = @org_id AND flight_id = @flight_id AND step = @step;

-- name: SplitDealt :one
-- The items of every part of a division.
SELECT dealt FROM pipelines.step_splits WHERE org_id = @org_id AND flight_id = @flight_id AND step = @step;

-- name: InsertSplit :exec
-- The division of a step in a Flight, once: no row when there is no such Flight.
INSERT INTO pipelines.step_splits (org_id, id, pipeline_id, flight_id, step, parts, items, items_key, dealt_by, dealt)
SELECT f.org_id, @id, f.pipeline_id, f.id, @step, @parts, @items, @items_key, @dealt_by, @dealt
FROM pipelines.flights f WHERE f.org_id = @org_id AND f.id = @flight_id;

-- name: ListSplits :many
-- The divisions of a Flight with the items of their parts. A Flight has fewer than its steps.
SELECT * FROM pipelines.step_splits WHERE org_id = @org_id AND flight_id = @flight_id ORDER BY step LIMIT 500;

-- name: LatestSplitDealt :one
-- The last division of a step in the Flights of a pipeline.
SELECT dealt FROM pipelines.step_splits WHERE org_id = @org_id AND pipeline_id = @pipeline_id AND step = @step ORDER BY id DESC LIMIT 1;

-- name: SplitSteps :many
-- The steps that are divided in a Flight.
SELECT step FROM pipelines.step_splits WHERE org_id = @org_id AND flight_id = @flight_id ORDER BY step LIMIT 500;

-- name: TakeOverSplit :execrows
-- The division of a step of an earlier Flight, for the Flight that repeats it.
INSERT INTO pipelines.step_splits (org_id, id, pipeline_id, flight_id, step, parts, items, items_key, dealt_by, dealt)
SELECT s.org_id, @id, s.pipeline_id, @flight_id, s.step, s.parts, s.items, s.items_key, s.dealt_by, s.dealt
FROM pipelines.step_splits s WHERE s.org_id = @org_id AND s.flight_id = @source_id AND s.step = @step;

-- name: ItemTimes :many
-- How long the items of a step take, for those that were timed.
SELECT item_key, mean_ms FROM pipelines.split_times
WHERE org_id = @org_id AND pipeline_id = @pipeline_id AND step = @step AND item_key = ANY(@item_keys::text[]);

-- name: KeepItemTimes :execrows
-- The times of a run, in the order of their keys so that two runs that end at once wait for each other and never both.
INSERT INTO pipelines.split_times (org_id, id, pipeline_id, step, item_key, mean_ms, runs)
SELECT p.org_id, t.id, p.id, @step::text, t.item_key, t.took_ms, 1
FROM pipelines.pipelines p, (SELECT unnest(@ids::uuid[]) AS id, unnest(@item_keys::text[]) AS item_key, unnest(@took_ms::bigint[]) AS took_ms) t
WHERE p.org_id = @org_id AND p.id = @pipeline_id
ORDER BY t.item_key
ON CONFLICT (org_id, pipeline_id, step, item_key) DO UPDATE
SET mean_ms = (pipelines.split_times.mean_ms * 3 + excluded.mean_ms) / 4, runs = LEAST(pipelines.split_times.runs + 1, 1000000), seen_at = now();

-- name: ForgetItemTimes :execrows
-- A batch of the times of a step that no run saw since the time given: the items are gone from its list.
DELETE FROM pipelines.split_times t
WHERE t.org_id = @org_id AND t.pipeline_id = @pipeline_id AND t.step = @step AND t.item_key IN (
    SELECT o.item_key FROM pipelines.split_times o
    WHERE o.org_id = @org_id AND o.pipeline_id = @pipeline_id AND o.step = @step AND o.seen_at < @since ORDER BY o.item_key LIMIT @batch::int
);

-- name: DeleteItemTimes :execrows
-- A batch of the times of a pipeline, for its removal.
DELETE FROM pipelines.split_times t
WHERE t.org_id = @org_id AND t.pipeline_id = @pipeline_id AND (t.step, t.item_key) IN (
    SELECT o.step, o.item_key FROM pipelines.split_times o
    WHERE o.org_id = @org_id AND o.pipeline_id = @pipeline_id ORDER BY o.step, o.item_key LIMIT @batch::int
);

-- name: EraseItemTimes :execrows
-- A batch of the times of an Organization, for its deletion.
DELETE FROM pipelines.split_times t
WHERE t.org_id = @org_id::uuid AND (t.pipeline_id, t.step, t.item_key) IN (
    SELECT o.pipeline_id, o.step, o.item_key FROM pipelines.split_times o
    WHERE o.org_id = @org_id::uuid ORDER BY o.pipeline_id, o.step, o.item_key LIMIT @batch::int
);

-- name: TestsOfLastAttempts :many
-- What the tests of the last attempt of each of the steps say, for the steps that have some.
SELECT DISTINCT ON (step) step, attempt, files, total, passed, failed, errored, skipped, flaky, duration_ms FROM pipelines.test_reports
WHERE org_id = @org_id AND flight_id = @flight_id AND step = ANY(@steps::text[])
ORDER BY step, attempt DESC
LIMIT 1000;
