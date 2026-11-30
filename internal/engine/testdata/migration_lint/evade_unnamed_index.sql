-- compat: additive
-- existing: events
-- class: events grows
-- want: large-index-not-concurrent
CREATE INDEX ON events(at);
