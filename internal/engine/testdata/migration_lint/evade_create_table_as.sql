-- compat: breaking
-- existing: events
-- class: events grows
-- class: events_copy grows
-- want: large-table-rewrite
CREATE TABLE events_copy AS SELECT id, at FROM events;
