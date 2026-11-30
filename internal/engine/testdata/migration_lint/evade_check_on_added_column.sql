-- compat: additive
-- existing: events
-- class: events grows
-- want: large-constraint-one-step
ALTER TABLE events ADD COLUMN size INTEGER NOT NULL DEFAULT 0 CHECK (size >= 0);
