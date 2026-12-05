-- compat: additive
-- kind: online
-- existing: events
-- class: events grows
-- step: owner | build | CREATE INDEX CONCURRENTLY events_at ON events(at)
-- want: concurrently-in-migration
CREATE INDEX CONCURRENTLY events_run ON events(run_id);
