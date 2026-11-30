-- compat: additive
-- existing: events runs
-- class: events grows
-- class: runs small
-- want: large-constraint-one-step
ALTER TABLE events ADD COLUMN run TEXT REFERENCES runs(id);
