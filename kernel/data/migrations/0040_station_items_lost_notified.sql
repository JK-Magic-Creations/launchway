-- When the queue handed an item that a claim failed as lost to its module, as a job of the module's kind: set once, in the unit
-- that queues that job, so an item is handed on once. Null until then, and never set for an item of a kind no module asks to hear of.
ALTER TABLE kernel.station_items ADD COLUMN lost_notified_at timestamptz;

COMMENT ON COLUMN kernel.station_items.lost_notified_at IS 'class=operational';
