-- name: GetSplit :one
-- How a step is divided in a Flight, without the items.
SELECT id, step, parts, items, bytes, items_key, dealt_by, created_at FROM pipelines.step_splits WHERE org_id = @org_id AND flight_id = @flight_id AND step = @step;

-- name: SplitDealt :one
-- The items of every part of a division.
SELECT dealt FROM pipelines.step_splits WHERE org_id = @org_id AND flight_id = @flight_id AND step = @step;

-- name: InsertSplit :exec
-- The division of a step in a Flight, once: no row when there is no such Flight.
INSERT INTO pipelines.step_splits (org_id, id, pipeline_id, flight_id, step, parts, items, bytes, items_key, dealt_by, dealt, part_items, part_ms)
SELECT f.org_id, @id, f.pipeline_id, f.id, @step, @parts, @items, @bytes, @items_key, @dealt_by, @dealt, @part_items, @part_ms
FROM pipelines.flights f WHERE f.org_id = @org_id AND f.id = @flight_id;

-- name: SplitBytes :one
-- How long the lists of the divisions of a Flight are together.
SELECT COALESCE(sum(bytes), 0)::bigint FROM pipelines.step_splits WHERE org_id = @org_id AND flight_id = @flight_id;

-- name: ListSplits :many
-- The divisions of a Flight, with how many items each part has and how long it should take, in the order of the parts. The items stay where they
-- are. A Flight has fewer divisions than steps.
SELECT step, items, dealt_by, part_items, part_ms FROM pipelines.step_splits WHERE org_id = @org_id AND flight_id = @flight_id ORDER BY step LIMIT 500;

-- name: LatestSplitDealt :one
-- The last division of a step in the Flights of a pipeline.
SELECT dealt FROM pipelines.step_splits WHERE org_id = @org_id AND pipeline_id = @pipeline_id AND step = @step ORDER BY id DESC LIMIT 1;

-- name: SplitSteps :many
-- The steps that are divided in a Flight.
SELECT step FROM pipelines.step_splits WHERE org_id = @org_id AND flight_id = @flight_id ORDER BY step LIMIT 500;

-- name: TakeOverSplit :execrows
-- The division of a step of an earlier Flight, for the Flight that repeats it.
INSERT INTO pipelines.step_splits (org_id, id, pipeline_id, flight_id, step, parts, items, bytes, items_key, dealt_by, dealt, part_items, part_ms)
SELECT s.org_id, @id, s.pipeline_id, @flight_id, s.step, s.parts, s.items, s.bytes, s.items_key, s.dealt_by, s.dealt, s.part_items, s.part_ms
FROM pipelines.step_splits s WHERE s.org_id = @org_id AND s.flight_id = @source_id AND s.step = @step;

-- name: ItemTimes :many
-- How long the items of a step take, for those that were timed.
SELECT item_key, mean_ms FROM pipelines.split_times
WHERE org_id = @org_id AND pipeline_id = @pipeline_id AND step = @step AND item_key = ANY(@item_keys::text[]);

-- name: KeepItemTimes :execrows
-- The times of a run, in the order of their keys so that two runs that end at once wait for each other and never both.
INSERT INTO pipelines.split_times (org_id, id, pipeline_id, step, item_key, mean_ms, runs, seen_at)
SELECT p.org_id, t.id, p.id, @step::text, t.item_key, t.took_ms, 1, @seen_at::timestamptz
FROM pipelines.pipelines p, (SELECT unnest(@ids::uuid[]) AS id, unnest(@item_keys::text[]) AS item_key, unnest(@took_ms::bigint[]) AS took_ms) t
WHERE p.org_id = @org_id AND p.id = @pipeline_id
ORDER BY t.item_key
ON CONFLICT (org_id, pipeline_id, step, item_key) DO UPDATE
SET mean_ms = (pipelines.split_times.mean_ms * 3 + excluded.mean_ms) / 4, runs = LEAST(pipelines.split_times.runs + 1, 1000000), seen_at = excluded.seen_at;

-- name: ForgetItemTimes :execrows
-- A batch of the times of a pipeline that no run saw since the time given: the items are gone from its lists, or the step from its file. One that
-- another run is changing is left alone.
DELETE FROM pipelines.split_times t
WHERE t.org_id = @org_id AND t.pipeline_id = @pipeline_id AND t.id = ANY(ARRAY(
    SELECT o.id FROM pipelines.split_times o
    WHERE o.org_id = @org_id AND o.pipeline_id = @pipeline_id AND o.seen_at < @since ORDER BY o.seen_at LIMIT @batch::int FOR UPDATE SKIP LOCKED
));

-- name: CapItemTimes :execrows
-- A batch of the times of a step past the newest ones, whatever their age. One that another run is changing is left alone.
DELETE FROM pipelines.split_times t
WHERE t.org_id = @org_id AND t.pipeline_id = @pipeline_id AND t.step = @step AND t.id = ANY(ARRAY(
    SELECT o.id FROM pipelines.split_times o
    WHERE o.org_id = @org_id AND o.pipeline_id = @pipeline_id AND o.step = @step AND o.id = ANY(ARRAY(
        SELECT c.id FROM pipelines.split_times c
        WHERE c.org_id = @org_id AND c.pipeline_id = @pipeline_id AND c.step = @step ORDER BY c.seen_at DESC, c.id DESC OFFSET @kept::int LIMIT @batch::int
    )) ORDER BY o.id FOR UPDATE SKIP LOCKED
));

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
