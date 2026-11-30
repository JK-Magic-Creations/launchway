-- compat: additive
-- existing: events
-- class: events grows
-- want: large-table-rewrite additive-breaks-old-code
ALTER TABLE events ADD COLUMN a TEXT NOT NULL DEFAULT '', ALTER COLUMN at TYPE BIGINT;
