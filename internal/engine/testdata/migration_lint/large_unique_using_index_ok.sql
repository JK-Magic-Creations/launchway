-- compat: additive
-- existing: events
-- class: events grows
-- want:
ALTER TABLE events ADD CONSTRAINT events_key UNIQUE USING INDEX events_key_idx;
