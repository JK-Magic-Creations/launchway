-- compat: additive
-- existing: events
-- class: events grows
-- want: large-table-rewrite
WITH x AS (SELECT id FROM events) UPDATE events SET kind = 'a' WHERE id IN (SELECT id FROM x);
