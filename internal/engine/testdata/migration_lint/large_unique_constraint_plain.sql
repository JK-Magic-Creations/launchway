-- compat: additive
-- existing: events
-- class: events grows
-- want: large-constraint-one-step
ALTER TABLE events ADD CONSTRAINT events_key UNIQUE (key);
