-- compat: additive
-- existing: events
-- class: events grows
-- want: concurrently-in-migration
CREATE INDEX CONCURRENTLY events_at ON events(at);
