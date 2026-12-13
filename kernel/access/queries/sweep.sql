-- name: SweepFeed :execrows
-- Removes the rows of the feed older than an hour.
DELETE FROM kernel.access_feed WHERE txn_at < now() - make_interval(secs => 3600);

-- name: SweepCeremonies :execrows
-- Removes the ceremonies that expired an hour ago or more.
DELETE FROM kernel.ceremonies WHERE expires_at < now() - make_interval(secs => 3600);

-- name: SweepCodes :execrows
-- Removes the codes that were made a day ago or more.
DELETE FROM kernel.host_codes WHERE created_at < now() - make_interval(secs => 86400);

-- name: SweepSessions :execrows
-- Removes the sessions that ended or expired a day ago or more.
DELETE FROM kernel.sessions WHERE coalesce(ended_at, expires_at) < now() - make_interval(secs => 86400);
