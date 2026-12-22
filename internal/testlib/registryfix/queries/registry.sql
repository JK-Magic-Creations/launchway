-- name: DueJobs :one
-- The jobs of the Organization that are running, or waiting and due by a time.
SELECT count(*) FROM kernel.jobs WHERE state = 'running' OR (state IN ('scheduled', 'pending') AND run_at <= @at::timestamptz);

-- name: HeldObjects :one
-- The objects of blob storage the Organization holds a reference to.
SELECT count(*) FROM kernel.blob_refs;

-- name: ContentsStartedBy :one
-- The contents the registry keeps for the Organization, and how many of them say this principal started them.
SELECT count(*) AS contents, count(*) FILTER (WHERE started_by::text = @started_by::text) AS theirs FROM registry.contents;

-- name: SetApart :execrows
-- Sets apart every object of a kind of the Organization, as blob storage does with one it cannot vouch for.
UPDATE kernel.blob_objects SET content_check = 'mismatch', quarantined_at = now() WHERE state = 'live' AND kind_name = @kind_name AND content_check = 'verified';

-- name: ContentsOf :one
-- The contents the registry keeps for the Organization.
SELECT count(*) FROM registry.contents;
