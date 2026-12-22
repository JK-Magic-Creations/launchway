-- name: DueJobs :one
-- The jobs of the Organization that are running, or waiting and due by a time.
SELECT count(*) FROM kernel.jobs WHERE state = 'running' OR (state IN ('scheduled', 'pending') AND run_at <= @at::timestamptz);

-- name: HeldObjects :one
-- The objects of blob storage the Organization holds a reference to.
SELECT count(*) FROM kernel.blob_refs;

-- name: ContentsStartedBy :one
-- The contents the registry keeps for the Organization, and how many of them say this principal started them.
SELECT count(*) AS contents, count(*) FILTER (WHERE started_by::text = @started_by::text) AS theirs FROM registry.contents;
