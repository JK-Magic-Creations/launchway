-- compat: additive
-- existing: events
-- class: events grows
-- want: large-table-rewrite
UPDATE events SET kind = 'x' WHERE kind = '';
