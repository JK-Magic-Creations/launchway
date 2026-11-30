-- compat: additive
-- existing: events
-- class: events grows
-- want: large-table-rewrite
ALTER TABLE events ADD COLUMN token TEXT NOT NULL DEFAULT ({{RAND}});
