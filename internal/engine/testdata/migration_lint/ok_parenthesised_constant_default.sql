-- compat: additive
-- existing: events
-- class: events grows
-- want:
ALTER TABLE events ADD COLUMN base_id TEXT NOT NULL DEFAULT ('bs_default');
ALTER TABLE events ADD COLUMN n INTEGER NOT NULL DEFAULT (0);
