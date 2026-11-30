-- compat: breaking
-- existing: events other
-- class: events grows
-- class: other small
-- want: large-table-rewrite
REPLACE INTO other(id, at) SELECT id, at FROM events;
