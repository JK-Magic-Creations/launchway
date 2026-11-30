-- compat: additive
-- existing: events
-- class: events grows
-- want: large-index-not-concurrent
SELECT 1; CREATE INDEX events_at ON events(at);
