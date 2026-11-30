-- compat: breaking
-- existing: events
-- class: events grows
-- class: events_new grows
-- want: large-table-rewrite
CREATE TABLE events_new (id {{ID}}, at {{BIG}} NOT NULL);
INSERT INTO events_new(id, at) SELECT id, at FROM events;
