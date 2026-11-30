-- compat: breaking
-- existing: events
-- class: events grows
-- want: large-table-rewrite
ALTER TABLE events RENAME TO events_old;
