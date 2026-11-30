-- compat: additive
-- existing: events
-- class: events queue
-- want: large-index-not-concurrent
CREATE UNIQUE INDEX events_key ON events(key);
