-- compat: breaking
-- existing: events
-- class: events grows
-- want: large-table-rewrite
ALTER TABLE events ALTER COLUMN at TYPE BIGINT;
