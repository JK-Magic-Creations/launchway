-- compat: additive
-- existing: events
-- class: events queue
-- want: large-table-rewrite
WITH old AS (SELECT id FROM events) DELETE FROM events WHERE id IN (SELECT id FROM old);
