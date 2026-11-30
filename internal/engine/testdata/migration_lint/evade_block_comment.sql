-- compat: additive
-- existing: events
-- class: events grows
-- want: large-index-not-concurrent
/* a note; with a semicolon */ CREATE INDEX events_at ON events(at);
